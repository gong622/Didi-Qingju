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
	ID            int64  `gorm:"primaryKey"`
	OrderID       int64  `gorm:"index"`
	UserID        int64  `gorm:"index"`
	Channel       string `gorm:"size:16"`
	AmountCent    int64
	Status        int32
	TransactionID string `gorm:"size:64"`
	BizType       string `gorm:"size:16;default:order"` // order=骑行订单 ride_card=购卡
	CreatedAt     time.Time
	PaidAt        *time.Time // 支付完成时间；未支付为 NULL（避免零值 time.Time 写库报错）
	UpdatedAt     time.Time
}

func (PaymentPO) TableName() string { return "payments" }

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
	if err := db.AutoMigrate(&PaymentPO{}); err != nil {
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
	updates := map[string]interface{}{
		"status":         p.Status,
		"transaction_id": p.TransactionID,
	}
	// 未支付单（如关闭作废）PaidAt 为零值，写 0000-00-00 会被 MySQL 严格模式拒绝，跳过该列
	if !p.PaidAt.IsZero() {
		updates["paid_at"] = p.PaidAt
	}
	return r.data.db.WithContext(ctx).Model(&PaymentPO{}).
		Where("id = ?", p.ID).
		Updates(updates).Error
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
