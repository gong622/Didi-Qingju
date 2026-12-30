// Package data 数据访问层：支付仓储。
package data

import (
	"context"
	stderrors "errors"
	"fmt"
	"time"

	"github.com/go-kratos/kratos/v2/log"
	"gorm.io/gorm"

	"qingju-bike/app/payment-service/internal/biz"
	"qingju-bike/app/payment-service/internal/conf"
	pkgmysql "qingju-bike/pkg/database/mysql"
)

// PaymentPO 支付单表模型（表 payments）
type PaymentPO struct {
	ID                int64  `gorm:"primaryKey"`
	OrderID           int64  `gorm:"index"`
	UserID            int64  `gorm:"index;index:idx_payments_user_biz_status,priority:1"` // 押金在存查询（FindLatestDeposit）高频路径
	Channel           string `gorm:"size:16"`
	AmountCent        int64
	Status            int32  `gorm:"index:idx_payments_user_biz_status,priority:3"`
	TransactionID     string `gorm:"size:64"`
	BizType           string `gorm:"size:16;default:order;index:idx_payments_user_biz_status,priority:2"` // order=骑行订单 ride_card=购卡
	RefundedCent      int64  // 累计已退款金额（分，0=未退款；退款经 ApplyRefund 原子累加）
	CallbackConfirmed bool   // 支付成功回调已被业务方确认（补偿扫描跳过已确认单）
	CreatedAt         time.Time
	PaidAt            *time.Time // 支付完成时间；未支付为 NULL（避免零值 time.Time 写库报错）
	UpdatedAt         time.Time
}

func (PaymentPO) TableName() string { return "payments" }

// PaymentRefundPO 退款流水表模型（表 payment_refunds；部分退款明细可追溯）
type PaymentRefundPO struct {
	ID         int64 `gorm:"primaryKey"`
	PaymentID  int64 `gorm:"index"`
	AmountCent int64
	Status     int32  `gorm:"index"` // 0=处理中 1=成功 2=失败
	Reason     string `gorm:"size:255"`
	CreatedAt  time.Time
}

func (PaymentRefundPO) TableName() string { return "payment_refunds" }

// Data 数据层依赖集合
type Data struct {
	db  *gorm.DB
	log *log.Helper
}

// NewData 打开 MySQL 连接并建表
func NewData(c *conf.Data, logger log.Logger) (*Data, func(), error) {
	logHelper := log.NewHelper(log.With(logger, "module", "data"))
	if c == nil || c.Database == nil || c.Database.Source == "" {
		return nil, func() {}, fmt.Errorf("data.database.source is empty, check configs")
	}
	db, err := pkgmysql.New(pkgmysql.Config{
		DSN:             c.Database.Source,
		MaxOpenConns:    int(c.Database.MaxOpenConns),
		MaxIdleConns:    int(c.Database.MaxIdleConns),
		ConnMaxLifetime: time.Hour,
		Debug:           c.Database.Debug,
	})
	if err != nil {
		return nil, func() {}, err
	}
	if err := db.AutoMigrate(&PaymentPO{}, &PaymentRefundPO{}); err != nil {
		return nil, func() {}, fmt.Errorf("auto migrate payments: %w", err)
	}
	cleanup := func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	}
	return &Data{db: db, log: logHelper}, cleanup, nil
}

// --- PaymentRepo 实现 ---

type paymentRepository struct {
	data *Data
}

// NewPaymentRepo 构造支付仓储
func NewPaymentRepo(data *Data) biz.PaymentRepo {
	return &paymentRepository{data: data}
}

func toPaymentPO(p *biz.Payment) *PaymentPO {
	po := &PaymentPO{
		ID:            p.ID,
		OrderID:       p.OrderID,
		UserID:        p.UserID,
		Channel:       p.Channel,
		AmountCent:    p.AmountCent,
		Status:        p.Status,
		TransactionID: p.TransactionID,
		BizType:       p.BizType,
		RefundedCent:  p.RefundedCent,
		CreatedAt:     p.CreatedAt,
	}
	if !p.PaidAt.IsZero() {
		po.PaidAt = &p.PaidAt
	}
	return po
}

func toPayment(po *PaymentPO) *biz.Payment {
	p := &biz.Payment{
		ID:            po.ID,
		OrderID:       po.OrderID,
		UserID:        po.UserID,
		Channel:       po.Channel,
		AmountCent:    po.AmountCent,
		Status:        po.Status,
		TransactionID: po.TransactionID,
		BizType:       normalizePOBizType(po.BizType),
		RefundedCent:  po.RefundedCent,
		CreatedAt:     po.CreatedAt,
	}
	if po.PaidAt != nil {
		p.PaidAt = *po.PaidAt
	}
	return p
}

// normalizePOBizType 兼容历史数据：biz_type 为空的存量支付单按 order 处理
func normalizePOBizType(t string) string {
	if t == "" {
		return biz.BizTypeOrder
	}
	return t
}

func (r *paymentRepository) Save(ctx context.Context, p *biz.Payment) error {
	return r.data.db.WithContext(ctx).Create(toPaymentPO(p)).Error
}

func (r *paymentRepository) FindByID(ctx context.Context, id int64) (*biz.Payment, error) {
	var po PaymentPO
	if err := r.data.db.WithContext(ctx).First(&po, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return toPayment(&po), nil
}

func (r *paymentRepository) Update(ctx context.Context, p *biz.Payment) error {
	return r.data.db.WithContext(ctx).Model(&PaymentPO{}).
		Where("id = ?", p.ID).
		Updates(paymentUpdates(p)).Error
}

func (r *paymentRepository) UpdateWithStatusCheck(ctx context.Context, p *biz.Payment, fromStatus int32) (bool, error) {
	// 未支付单（如关闭作废）PaidAt 为零值，写 0000-00-00 会被 MySQL 严格模式拒绝，跳过该列
	res := r.data.db.WithContext(ctx).Model(&PaymentPO{}).
		Where("id = ? AND status = ?", p.ID, fromStatus).
		Updates(paymentUpdates(p))
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

// paymentUpdates 状态更新字段集（Update / UpdateWithStatusCheck 共用）
func paymentUpdates(p *biz.Payment) map[string]interface{} {
	updates := map[string]interface{}{
		"status":         p.Status,
		"transaction_id": p.TransactionID,
	}
	if !p.PaidAt.IsZero() {
		updates["paid_at"] = p.PaidAt
	}
	return updates
}

// FindLatestDeposit 查询用户最新一笔已成功的押金支付单（押金在存）；无记录返回 biz.ErrDepositNotFound
func (r *paymentRepository) FindLatestDeposit(ctx context.Context, userID int64) (*biz.Payment, error) {
	var po PaymentPO
	err := r.data.db.WithContext(ctx).
		Where("user_id = ? AND biz_type = ? AND status = ?", userID, biz.BizTypeDeposit, biz.PayStatusSuccess).
		Order("created_at DESC").
		First(&po).Error
	if err != nil {
		if stderrors.Is(err, gorm.ErrRecordNotFound) {
			return nil, biz.ErrDepositNotFound
		}
		return nil, err
	}
	return toPayment(&po), nil
}

// --- 退款流水与补偿扫描 ---

// ApplyRefund 原子退款：仅当支付单已成功且累计退款不超额时累加 refunded_cent，
// 累计退满同步置为已退款（单条 UPDATE 内原子完成，并发部分退款不会超退）。
// 返回 applied=false 表示并发竞争失败（超额或状态已变）。
func (r *paymentRepository) ApplyRefund(ctx context.Context, paymentID, refundCent int64) (bool, error) {
	res := r.data.db.WithContext(ctx).Model(&PaymentPO{}).
		Where("id = ? AND status = ?", paymentID, biz.PayStatusSuccess).
		Where("refunded_cent + ? <= amount_cent", refundCent).
		Updates(map[string]interface{}{
			"refunded_cent": gorm.Expr("refunded_cent + ?", refundCent),
			"status":        gorm.Expr("IF(refunded_cent + ? >= amount_cent, ?, status)", refundCent, biz.PayStatusRefunded),
		})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

func (r *paymentRepository) SaveRefund(ctx context.Context, rf *biz.Refund) error {
	return r.data.db.WithContext(ctx).Create(&PaymentRefundPO{
		ID:         rf.ID,
		PaymentID:  rf.PaymentID,
		AmountCent: rf.AmountCent,
		Status:     rf.Status,
		Reason:     rf.Reason,
	}).Error
}

func (r *paymentRepository) UpdateRefundStatus(ctx context.Context, refundID int64, status int32) error {
	return r.data.db.WithContext(ctx).Model(&PaymentRefundPO{}).
		Where("id = ?", refundID).
		Update("status", status).Error
}

func toRefundBiz(po *PaymentRefundPO) *biz.Refund {
	return &biz.Refund{
		ID:         po.ID,
		PaymentID:  po.PaymentID,
		AmountCent: po.AmountCent,
		Status:     po.Status,
		Reason:     po.Reason,
		CreatedAt:  po.CreatedAt,
	}
}

// ListRefunds 支付单退款流水（按创建时间倒序）
func (r *paymentRepository) ListRefunds(ctx context.Context, paymentID int64) ([]*biz.Refund, error) {
	var pos []PaymentRefundPO
	err := r.data.db.WithContext(ctx).
		Where("payment_id = ?", paymentID).
		Order("created_at DESC").
		Find(&pos).Error
	if err != nil {
		return nil, err
	}
	out := make([]*biz.Refund, 0, len(pos))
	for i := range pos {
		out = append(out, toRefundBiz(&pos[i]))
	}
	return out, nil
}

// ListStalePaid 已成功但回调未确认的支付单（补偿扫描；押金无回调不在列）
func (r *paymentRepository) ListStalePaid(ctx context.Context, cutoff time.Time, limit int) ([]*biz.Payment, error) {
	var pos []PaymentPO
	err := r.data.db.WithContext(ctx).
		Where("status = ? AND biz_type IN ? AND paid_at < ? AND callback_confirmed = ?", biz.PayStatusSuccess, []string{biz.BizTypeOrder, biz.BizTypeRideCard}, cutoff, false).
		Order("paid_at ASC").
		Limit(limit).
		Find(&pos).Error
	if err != nil {
		return nil, err
	}
	out := make([]*biz.Payment, 0, len(pos))
	for i := range pos {
		out = append(out, toPayment(&pos[i]))
	}
	return out, nil
}

// MarkCallbackConfirmed 标记支付成功回调已被业务方确认（补偿扫描不再重发）
func (r *paymentRepository) MarkCallbackConfirmed(ctx context.Context, paymentID int64) error {
	return r.data.db.WithContext(ctx).Model(&PaymentPO{}).
		Where("id = ?", paymentID).
		Update("callback_confirmed", true).Error
}
