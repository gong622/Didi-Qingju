// Package data 数据访问层：订单仓储。
package data

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/go-kratos/kratos/v2/log"
	"gorm.io/gorm"

	"qingju-bike/app/order-service/internal/biz"
	"qingju-bike/app/order-service/internal/conf"
	pkgmysql "qingju-bike/pkg/database/mysql"
)

// OrderPO 订单表模型（表 orders）
type OrderPO struct {
	ID              int64  `gorm:"primaryKey"`
	UserID          int64  `gorm:"index"`
	BikeNo          string `gorm:"size:32;index:idx_orders_bike_no_status,priority:1"` // 与 status 组成复合索引：MQTT 守卫高频按 bike_no+status 查询
	Status          int32  `gorm:"index;index:idx_orders_bike_no_status,priority:2"`
	StartLatitude   float64
	StartLongitude  float64
	EndLatitude     float64
	EndLongitude    float64
	StartTime       time.Time
	EndTime         *time.Time // 骑行结束时间；未完成为 NULL（避免零值 time.Time 写库报错）
	DurationMinutes int64
	FeeCent         int64
	DiscountCent    int64 // 优惠券/骑行卡抵扣金额（分，0=无抵扣）
	UserCouponID    int64 // 使用的用户券 ID（0=未用券）
	RideCardID      int64 // 使用的用户骑行卡 ID（0=未用卡；与优惠券互斥）
	HandlingFeeCent int64 // 挪车费（分，强制还车时收取，0=正常还车）
	PayStatus       int32 // 0=待支付 1=已支付
	PaymentID       int64 // 关联支付单 ID（未创建时为 0）
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

func (OrderPO) TableName() string { return "orders" }

// Data 数据层依赖集合
type Data struct {
	db  *gorm.DB
	log *log.Helper
}

// NewData 打开 MySQL 连接并建表（订单服务暂不直接依赖 Redis）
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
	if err := db.AutoMigrate(&OrderPO{}, &OperationSettingPO{}); err != nil {
		return nil, func() {}, fmt.Errorf("auto migrate orders: %w", err)
	}
	cleanup := func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	}
	return &Data{db: db, log: logHelper}, cleanup, nil
}

// --- OrderRepo 实现 ---

type orderRepository struct {
	data *Data
}

// NewOrderRepo 构造订单仓储
func NewOrderRepo(data *Data) biz.OrderRepo {
	return &orderRepository{data: data}
}

func toOrderPO(o *biz.Order) *OrderPO {
	po := &OrderPO{
		ID:              o.ID,
		UserID:          o.UserID,
		BikeNo:          o.BikeNo,
		Status:          o.Status,
		StartLatitude:   o.StartLatitude,
		StartLongitude:  o.StartLongitude,
		EndLatitude:     o.EndLatitude,
		EndLongitude:    o.EndLongitude,
		StartTime:       o.StartTime,
		DurationMinutes: o.DurationMinutes,
		FeeCent:         o.FeeCent,
		DiscountCent:    o.DiscountCent,
		UserCouponID:    o.UserCouponID,
		RideCardID:      o.RideCardID,
		HandlingFeeCent: o.HandlingFeeCent,
		PayStatus:       o.PayStatus,
		PaymentID:       o.PaymentID,
	}
	if !o.EndTime.IsZero() {
		po.EndTime = &o.EndTime
	}
	return po
}

func toOrder(po *OrderPO) *biz.Order {
	o := &biz.Order{
		ID:              po.ID,
		UserID:          po.UserID,
		BikeNo:          po.BikeNo,
		Status:          po.Status,
		StartLatitude:   po.StartLatitude,
		StartLongitude:  po.StartLongitude,
		EndLatitude:     po.EndLatitude,
		EndLongitude:    po.EndLongitude,
		StartTime:       po.StartTime,
		DurationMinutes: po.DurationMinutes,
		FeeCent:         po.FeeCent,
		DiscountCent:    po.DiscountCent,
		UserCouponID:    po.UserCouponID,
		RideCardID:      po.RideCardID,
		HandlingFeeCent: po.HandlingFeeCent,
		PayStatus:       po.PayStatus,
		PaymentID:       po.PaymentID,
	}
	if po.EndTime != nil {
		o.EndTime = *po.EndTime
	}
	return o
}

func (r *orderRepository) Save(ctx context.Context, o *biz.Order) error {
	return r.data.db.WithContext(ctx).Create(toOrderPO(o)).Error
}

func (r *orderRepository) FindByID(ctx context.Context, id int64) (*biz.Order, error) {
	var po OrderPO
	if err := r.data.db.WithContext(ctx).First(&po, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return toOrder(&po), nil
}

func (r *orderRepository) orderUpdates(o *biz.Order) map[string]interface{} {
	return map[string]interface{}{
		"status":            o.Status,
		"end_latitude":      o.EndLatitude,
		"end_longitude":     o.EndLongitude,
		"end_time":          o.EndTime,
		"duration_minutes":  o.DurationMinutes,
		"fee_cent":          o.FeeCent,
		"discount_cent":     o.DiscountCent,
		"user_coupon_id":    o.UserCouponID,
		"ride_card_id":      o.RideCardID,
		"handling_fee_cent": o.HandlingFeeCent,
		"pay_status":        o.PayStatus,
		"payment_id":        o.PaymentID,
	}
}

func (r *orderRepository) Update(ctx context.Context, o *biz.Order) error {
	return r.data.db.WithContext(ctx).Model(&OrderPO{}).
		Where("id = ?", o.ID).
		Updates(r.orderUpdates(o)).Error
}

// UpdateWithStatusCheck 带前置订单状态的 CAS 更新，防并发还车双结算
func (r *orderRepository) UpdateWithStatusCheck(ctx context.Context, o *biz.Order, fromStatus int32) (bool, error) {
	res := r.data.db.WithContext(ctx).Model(&OrderPO{}).
		Where("id = ? AND status = ?", o.ID, fromStatus).
		Updates(r.orderUpdates(o))
	return res.Error == nil && res.RowsAffected > 0, res.Error
}

// UpdateWithPayStatusCheck 带前置支付状态的 CAS 更新，防并发支付回调覆盖
func (r *orderRepository) UpdateWithPayStatusCheck(ctx context.Context, o *biz.Order, fromStatus int32) (bool, error) {
	res := r.data.db.WithContext(ctx).Model(&OrderPO{}).
		Where("id = ? AND pay_status = ?", o.ID, fromStatus).
		Updates(r.orderUpdates(o))
	return res.Error == nil && res.RowsAffected > 0, res.Error
}

func (r *orderRepository) ListByUser(ctx context.Context, userID int64, offset, limit int) ([]*biz.Order, int64, error) {
	var total int64
	if err := r.data.db.WithContext(ctx).Model(&OrderPO{}).
		Where("user_id = ?", userID).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var pos []OrderPO
	if err := r.data.db.WithContext(ctx).
		Where("user_id = ?", userID).
		Order("start_time DESC").
		Offset(offset).Limit(limit).
		Find(&pos).Error; err != nil {
		return nil, 0, err
	}
	out := make([]*biz.Order, 0, len(pos))
	for i := range pos {
		out = append(out, toOrder(&pos[i]))
	}
	return out, total, nil
}

// ListStaleRiding 超时未还的骑行中订单（自动结算清扫用）
func (r *orderRepository) ListStaleRiding(ctx context.Context, before time.Time, limit int) ([]*biz.Order, error) {
	var pos []OrderPO
	if err := r.data.db.WithContext(ctx).
		Where("status = ? AND start_time < ?", biz.OrderStatusRiding, before).
		Order("start_time ASC").Limit(limit).
		Find(&pos).Error; err != nil {
		return nil, err
	}
	out := make([]*biz.Order, 0, len(pos))
	for i := range pos {
		out = append(out, toOrder(&pos[i]))
	}
	return out, nil
}

// FindActiveByBikeNo 车辆的骑行中订单（bike-service MQTT 守卫用）；无则返回 nil
func (r *orderRepository) FindActiveByBikeNo(ctx context.Context, bikeNo string) (*biz.Order, error) {
	var po OrderPO
	err := r.data.db.WithContext(ctx).
		Where("status = ? AND bike_no = ?", biz.OrderStatusRiding, bikeNo).
		Order("start_time DESC").First(&po).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return toOrder(&po), nil
}
