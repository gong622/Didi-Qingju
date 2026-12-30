// 骑行卡数据访问：套餐 / 购卡单 / 用户持卡三表及种子数据。
package data

import (
	"context"
	stderrors "errors"
	"time"

	"gorm.io/gorm"

	"qingju-bike/app/activity-service/internal/biz"
)

// RideCardProductPO 骑行卡套餐表（表 ride_card_products）
type RideCardProductPO struct {
	ID                  int64  `gorm:"primaryKey"`
	Code                string `gorm:"size:32;uniqueIndex"`
	Title               string `gorm:"size:64"`
	PriceCent           int64
	OriginalPriceCent   int64
	ValidDays           int64
	RideCount           int64 // 0=不限次
	FreeMinutes         int64
	OvertimeDiscountPct int64
	Description         string `gorm:"size:128"`
	Tag                 string `gorm:"size:16"`
	Status              int32  // 0=在售 1=下架
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

func (RideCardProductPO) TableName() string { return "ride_card_products" }

// CardOrderPO 购卡单表（表 card_orders）
type CardOrderPO struct {
	ID         int64 `gorm:"primaryKey"`
	UserID     int64 `gorm:"index"`
	ProductID  int64
	AmountCent int64
	Status     int32 `gorm:"index"` // 0=待支付 1=已支付 2=已取消
	PaymentID  int64 `gorm:"index"`
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

func (CardOrderPO) TableName() string { return "card_orders" }

// UserRideCardPO 用户持卡表（表 user_ride_cards）
type UserRideCardPO struct {
	ID          int64 `gorm:"primaryKey"`
	UserID      int64 `gorm:"index"`
	ProductID   int64
	CardOrderID int64
	RideCount   int64 // 总次数，0=不限次
	RemainCount int64
	Status      int32 `gorm:"index"` // 0=生效 1=次数用尽 2=已过期
	StartAt     time.Time
	ExpireAt    time.Time
}

func (UserRideCardPO) TableName() string { return "user_ride_cards" }

// seedRideCardProducts 幂等种子：按 code 唯一键补齐演示套餐（重复启动跳过）
func seedRideCardProducts(db *gorm.DB) error {
	seeds := []RideCardProductPO{
		{Code: "monthly", Title: "30 天畅骑卡", PriceCent: 2500, OriginalPriceCent: 4500,
			ValidDays: 30, RideCount: 0, FreeMinutes: 120, OvertimeDiscountPct: 50,
			Description: "有效期 30 天 · 不限次使用", Tag: "推荐", Status: 0},
		{Code: "weekly_count", Title: "7 次周卡", PriceCent: 990, OriginalPriceCent: 1400,
			ValidDays: 7, RideCount: 7, FreeMinutes: 120, OvertimeDiscountPct: 50,
			Description: "有效期 7 天 · 共 7 次骑行机会", Tag: "", Status: 0},
		{Code: "single", Title: "单次骑行券", PriceCent: 150, OriginalPriceCent: 0,
			ValidDays: 30, RideCount: 1, FreeMinutes: 120, OvertimeDiscountPct: 50,
			Description: "单次使用 · 前 2 小时免费", Tag: "", Status: 0},
	}
	for _, s := range seeds {
		var count int64
		if err := db.Model(&RideCardProductPO{}).Where("code = ?", s.Code).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			continue
		}
		if err := db.Create(&s).Error; err != nil {
			return err
		}
	}
	return nil
}

// --- RideCardRepo 实现 ---

type rideCardRepository struct {
	data *Data
}

// NewRideCardRepo 构造骑行卡仓储
func NewRideCardRepo(data *Data) biz.RideCardRepo {
	return &rideCardRepository{data: data}
}

func toProductPO(p *biz.RideCardProduct) *RideCardProductPO {
	return &RideCardProductPO{
		ID: p.ID, Code: p.Code, Title: p.Title,
		PriceCent: p.PriceCent, OriginalPriceCent: p.OriginalPriceCent,
		ValidDays: p.ValidDays, RideCount: p.RideCount,
		FreeMinutes: p.FreeMinutes, OvertimeDiscountPct: p.OvertimeDiscountPct,
		Description: p.Description, Tag: p.Tag, Status: p.Status,
	}
}

func toProduct(po *RideCardProductPO) *biz.RideCardProduct {
	return &biz.RideCardProduct{
		ID: po.ID, Code: po.Code, Title: po.Title,
		PriceCent: po.PriceCent, OriginalPriceCent: po.OriginalPriceCent,
		ValidDays: po.ValidDays, RideCount: po.RideCount,
		FreeMinutes: po.FreeMinutes, OvertimeDiscountPct: po.OvertimeDiscountPct,
		Description: po.Description, Tag: po.Tag, Status: po.Status,
	}
}

func toCardOrderPO(o *biz.CardOrder) *CardOrderPO {
	return &CardOrderPO{
		ID: o.ID, UserID: o.UserID, ProductID: o.ProductID,
		AmountCent: o.AmountCent, Status: o.Status, PaymentID: o.PaymentID,
	}
}

func toCardOrder(po *CardOrderPO) *biz.CardOrder {
	return &biz.CardOrder{
		ID: po.ID, UserID: po.UserID, ProductID: po.ProductID,
		AmountCent: po.AmountCent, Status: po.Status, PaymentID: po.PaymentID,
		CreatedAt: po.CreatedAt,
	}
}

func toUserCard(po *UserRideCardPO, p *biz.RideCardProduct) *biz.UserRideCard {
	return &biz.UserRideCard{
		ID: po.ID, ProductID: po.ProductID, UserID: po.UserID, CardOrderID: po.CardOrderID,
		RideCount: po.RideCount, RemainCount: po.RemainCount, Status: po.Status,
		StartAt: po.StartAt, ExpireAt: po.ExpireAt, Product: p,
	}
}

func (r *rideCardRepository) ListProducts(ctx context.Context) ([]*biz.RideCardProduct, error) {
	var pos []RideCardProductPO
	if err := r.data.db.WithContext(ctx).Order("price_cent ASC").Find(&pos).Error; err != nil {
		return nil, err
	}
	out := make([]*biz.RideCardProduct, 0, len(pos))
	for i := range pos {
		out = append(out, toProduct(&pos[i]))
	}
	return out, nil
}

func (r *rideCardRepository) FindProduct(ctx context.Context, id int64) (*biz.RideCardProduct, error) {
	var po RideCardProductPO
	if err := r.data.db.WithContext(ctx).First(&po, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return toProduct(&po), nil
}

func (r *rideCardRepository) SaveProduct(ctx context.Context, p *biz.RideCardProduct) error {
	return r.data.db.WithContext(ctx).Create(toProductPO(p)).Error
}

func (r *rideCardRepository) UpdateProductStatus(ctx context.Context, id int64, status int32) error {
	return r.data.db.WithContext(ctx).Model(&RideCardProductPO{}).
		Where("id = ?", id).UpdateColumn("status", status).Error
}

func (r *rideCardRepository) SaveCardOrder(ctx context.Context, o *biz.CardOrder) error {
	return r.data.db.WithContext(ctx).Create(toCardOrderPO(o)).Error
}

func (r *rideCardRepository) SetCardOrderPayment(ctx context.Context, id, paymentID int64) error {
	return r.data.db.WithContext(ctx).Model(&CardOrderPO{}).
		Where("id = ?", id).UpdateColumn("payment_id", paymentID).Error
}

func (r *rideCardRepository) FindCardOrder(ctx context.Context, id int64) (*biz.CardOrder, error) {
	var po CardOrderPO
	if err := r.data.db.WithContext(ctx).First(&po, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return toCardOrder(&po), nil
}

// MarkCardOrderPaid CAS 置为已支付（WHERE status=待支付），并发回调只有一个成功
func (r *rideCardRepository) MarkCardOrderPaid(ctx context.Context, id, paymentID int64) (bool, error) {
	res := r.data.db.WithContext(ctx).Model(&CardOrderPO{}).
		Where("id = ? AND status = ?", id, biz.CardOrderStatusPending).
		Updates(map[string]interface{}{"status": biz.CardOrderStatusPaid, "payment_id": paymentID})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

func (r *rideCardRepository) SaveUserCard(ctx context.Context, c *biz.UserRideCard) error {
	return r.data.db.WithContext(ctx).Create(&UserRideCardPO{
		ID: c.ID, UserID: c.UserID, ProductID: c.ProductID, CardOrderID: c.CardOrderID,
		RideCount: c.RideCount, RemainCount: c.RemainCount, Status: c.Status,
		StartAt: c.StartAt, ExpireAt: c.ExpireAt,
	}).Error
}

// FindUserCardByCardOrder 按购卡单查卡；无卡返回 (nil, nil)（回调自愈判断用）
func (r *rideCardRepository) FindUserCardByCardOrder(ctx context.Context, cardOrderID int64) (*biz.UserRideCard, error) {
	var po UserRideCardPO
	err := r.data.db.WithContext(ctx).First(&po, "card_order_id = ?", cardOrderID).Error
	if err != nil {
		if stderrors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return toUserCard(&po, nil), nil
}

func (r *rideCardRepository) productMap(ctx context.Context) (map[int64]*biz.RideCardProduct, error) {
	products, err := r.ListProducts(ctx)
	if err != nil {
		return nil, err
	}
	m := make(map[int64]*biz.RideCardProduct, len(products))
	for _, p := range products {
		m[p.ID] = p
	}
	return m, nil
}

func (r *rideCardRepository) ListUserCardsWithProduct(ctx context.Context, userID int64) ([]*biz.UserRideCard, error) {
	var pos []UserRideCardPO
	if err := r.data.db.WithContext(ctx).
		Where("user_id = ?", userID).Order("expire_at DESC").Find(&pos).Error; err != nil {
		return nil, err
	}
	m, err := r.productMap(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*biz.UserRideCard, 0, len(pos))
	for i := range pos {
		out = append(out, toUserCard(&pos[i], m[pos[i].ProductID]))
	}
	return out, nil
}

func (r *rideCardRepository) ListActiveCardsWithProduct(ctx context.Context, userID int64) ([]*biz.UserRideCard, error) {
	var pos []UserRideCardPO
	if err := r.data.db.WithContext(ctx).
		Where("user_id = ? AND status = ? AND expire_at > ?", userID, biz.UserRideCardStatusActive, time.Now()).
		Order("expire_at ASC").Find(&pos).Error; err != nil {
		return nil, err
	}
	m, err := r.productMap(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*biz.UserRideCard, 0, len(pos))
	for i := range pos {
		out = append(out, toUserCard(&pos[i], m[pos[i].ProductID]))
	}
	return out, nil
}

// DecrRemainCount CAS 扣次：生效中 + 有限次 + 剩余>0 + 未过期才扣减；扣到 0 同步置为次数用尽
func (r *rideCardRepository) DecrRemainCount(ctx context.Context, cardID int64) (bool, error) {
	res := r.data.db.WithContext(ctx).Model(&UserRideCardPO{}).
		Where("id = ? AND status = ? AND ride_count > 0 AND remain_count > 0 AND expire_at > ?",
			cardID, biz.UserRideCardStatusActive, time.Now()).
		Updates(map[string]interface{}{
			"remain_count": gorm.Expr("remain_count - 1"),
			"status":       gorm.Expr("CASE WHEN remain_count - 1 <= 0 THEN ? ELSE status END", biz.UserRideCardStatusExhausted),
		})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}
