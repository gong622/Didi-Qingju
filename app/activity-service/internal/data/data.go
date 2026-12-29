// Package data 数据访问层：优惠券仓储。
package data

import (
	"context"
	"fmt"
	"time"

	"github.com/go-kratos/kratos/v2/log"
	"gorm.io/gorm"

	"qingju-bike/app/activity-service/internal/biz"
	"qingju-bike/app/activity-service/internal/conf"
	pkgmysql "qingju-bike/pkg/database/mysql"
)

// CouponPO 优惠券模板表（表 coupons）
type CouponPO struct {
	ID            int64  `gorm:"primaryKey"`
	Title         string `gorm:"size:64"`
	AmountCent    int64
	ThresholdCent int64
	ValidDays     int64
	Stock         int64
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

func (CouponPO) TableName() string { return "coupons" }

// UserCouponPO 用户持有券表（表 user_coupons）
type UserCouponPO struct {
	ID       int64 `gorm:"primaryKey"`
	CouponID int64 `gorm:"index"`
	UserID   int64 `gorm:"index;index:idx_user_coupons_user_status,priority:1"` // 用户券列表按 user_id+status 过滤
	Status   int32 `gorm:"index:idx_user_coupons_user_status,priority:2"`
	ExpireAt time.Time
}

func (UserCouponPO) TableName() string { return "user_coupons" }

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
	if err := db.AutoMigrate(&CouponPO{}, &UserCouponPO{},
		&RideCardProductPO{}, &CardOrderPO{}, &UserRideCardPO{}); err != nil {
		return nil, func() {}, fmt.Errorf("auto migrate activity tables: %w", err)
	}
	if err := seedRideCardProducts(db); err != nil {
		return nil, func() {}, fmt.Errorf("seed ride card products: %w", err)
	}
	cleanup := func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	}
	return &Data{db: db, log: logHelper}, cleanup, nil
}

// --- ActivityRepo 实现 ---

type activityRepository struct {
	data *Data
}

// NewActivityRepo 构造营销仓储
func NewActivityRepo(data *Data) biz.ActivityRepo {
	return &activityRepository{data: data}
}

func (r *activityRepository) SaveCoupon(ctx context.Context, c *biz.Coupon) error {
	return r.data.db.WithContext(ctx).Create(&CouponPO{
		ID:            c.ID,
		Title:         c.Title,
		AmountCent:    c.AmountCent,
		ThresholdCent: c.ThresholdCent,
		ValidDays:     c.ValidDays,
		Stock:         c.Stock,
	}).Error
}

func (r *activityRepository) FindCoupon(ctx context.Context, id int64) (*biz.Coupon, error) {
	var po CouponPO
	if err := r.data.db.WithContext(ctx).First(&po, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &biz.Coupon{
		ID:            po.ID,
		Title:         po.Title,
		AmountCent:    po.AmountCent,
		ThresholdCent: po.ThresholdCent,
		ValidDays:     po.ValidDays,
		Stock:         po.Stock,
		CreatedAt:     po.CreatedAt,
	}, nil
}

func (r *activityRepository) ListCoupons(ctx context.Context, offset, limit int) ([]*biz.Coupon, int64, error) {
	var total int64
	if err := r.data.db.WithContext(ctx).Model(&CouponPO{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var pos []CouponPO
	if err := r.data.db.WithContext(ctx).Order("created_at DESC").Offset(offset).Limit(limit).Find(&pos).Error; err != nil {
		return nil, 0, err
	}
	out := make([]*biz.Coupon, 0, len(pos))
	for _, po := range pos {
		out = append(out, &biz.Coupon{
			ID:            po.ID,
			Title:         po.Title,
			AmountCent:    po.AmountCent,
			ThresholdCent: po.ThresholdCent,
			ValidDays:     po.ValidDays,
			Stock:         po.Stock,
			CreatedAt:     po.CreatedAt,
		})
	}
	return out, total, nil
}

// DecrCouponStock 原子扣减库存（WHERE stock > 0），返回 false 表示售罄
func (r *activityRepository) DecrCouponStock(ctx context.Context, id int64) (bool, error) {
	res := r.data.db.WithContext(ctx).Model(&CouponPO{}).
		Where("id = ? AND stock > 0", id).
		UpdateColumn("stock", gorm.Expr("stock - 1"))
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

func (r *activityRepository) SaveUserCoupon(ctx context.Context, uc *biz.UserCoupon) error {
	return r.data.db.WithContext(ctx).Create(&UserCouponPO{
		ID:       uc.ID,
		CouponID: uc.CouponID,
		UserID:   uc.UserID,
		Status:   uc.Status,
		ExpireAt: uc.ExpireAt,
	}).Error
}

func (r *activityRepository) FindUserCoupon(ctx context.Context, id int64) (*biz.UserCoupon, error) {
	var po UserCouponPO
	if err := r.data.db.WithContext(ctx).First(&po, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &biz.UserCoupon{
		ID:       po.ID,
		CouponID: po.CouponID,
		UserID:   po.UserID,
		Status:   po.Status,
		ExpireAt: po.ExpireAt,
	}, nil
}

// MarkUserCouponUsed 原子核销（WHERE status=0 未使用），返回 false 表示已被使用或不属于该用户
func (r *activityRepository) MarkUserCouponUsed(ctx context.Context, id, userID int64) (bool, error) {
	res := r.data.db.WithContext(ctx).Model(&UserCouponPO{}).
		Where("id = ? AND user_id = ? AND status = ?", id, userID, biz.UserCouponStatusUnused).
		UpdateColumn("status", biz.UserCouponStatusUsed)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

func (r *activityRepository) ListUserCoupons(ctx context.Context, userID int64, offset, limit int) ([]*biz.UserCoupon, int64, error) {
	var total int64
	if err := r.data.db.WithContext(ctx).Model(&UserCouponPO{}).
		Where("user_id = ?", userID).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var pos []UserCouponPO
	if err := r.data.db.WithContext(ctx).
		Where("user_id = ?", userID).
		Order("id DESC").
		Offset(offset).Limit(limit).
		Find(&pos).Error; err != nil {
		return nil, 0, err
	}
	out := make([]*biz.UserCoupon, 0, len(pos))
	for _, po := range pos {
		out = append(out, &biz.UserCoupon{
			ID:       po.ID,
			CouponID: po.CouponID,
			UserID:   po.UserID,
			Status:   po.Status,
			ExpireAt: po.ExpireAt,
		})
	}
	return out, total, nil
}
