// Package biz 业务逻辑层：营销活动领域模型与用例（优惠券）。
package biz

import (
	"context"
	"time"

	"github.com/go-kratos/kratos/v2/log"

	"qingju-bike/pkg/errors"
	"qingju-bike/pkg/idgen"
)

// 用户券状态
const (
	UserCouponStatusUnused  int32 = 0 // 未使用
	UserCouponStatusUsed    int32 = 1 // 已使用
	UserCouponStatusExpired int32 = 2 // 已过期
)

// Coupon 优惠券模板
type Coupon struct {
	ID            int64
	Title         string
	AmountCent    int64 // 抵扣金额（分）
	ThresholdCent int64 // 使用门槛（分）
	ValidDays     int64 // 领取后有效天数
	Stock         int64 // 剩余库存
	CreatedAt     time.Time
}

// UserCoupon 用户持有的券
type UserCoupon struct {
	ID       int64
	CouponID int64
	UserID   int64
	Status   int32
	ExpireAt time.Time
}

// ActivityRepo 数据访问接口
type ActivityRepo interface {
	SaveCoupon(ctx context.Context, c *Coupon) error
	FindCoupon(ctx context.Context, id int64) (*Coupon, error)
	ListCoupons(ctx context.Context, offset, limit int) ([]*Coupon, int64, error)
	DecrCouponStock(ctx context.Context, id int64) (bool, error) // CAS 扣库存，false 表示售罄
	SaveUserCoupon(ctx context.Context, uc *UserCoupon) error
	FindUserCoupon(ctx context.Context, id int64) (*UserCoupon, error)
	// MarkUserCouponUsed CAS 核销：WHERE id+user_id+status=未使用，false 表示已被使用/不属于该用户
	MarkUserCouponUsed(ctx context.Context, id, userID int64) (bool, error)
	ListUserCoupons(ctx context.Context, userID int64, offset, limit int) ([]*UserCoupon, int64, error)
}

// ActivityUseCase 营销用例
type ActivityUseCase struct {
	repo ActivityRepo
	log  *log.Helper
}

// NewActivityUseCase 构造用例
func NewActivityUseCase(repo ActivityRepo, logger log.Logger) *ActivityUseCase {
	return &ActivityUseCase{repo: repo, log: log.NewHelper(log.With(logger, "module", "biz/activity"))}
}

// CreateCoupon 创建优惠券
func (uc *ActivityUseCase) CreateCoupon(ctx context.Context, title string, amountCent, thresholdCent, validDays, stock int64) (*Coupon, error) {
	if title == "" {
		return nil, errors.BadRequest("title is required")
	}
	if amountCent <= 0 {
		return nil, errors.BadRequest("amount must be positive")
	}
	c := &Coupon{
		ID:            idgen.Next(),
		Title:         title,
		AmountCent:    amountCent,
		ThresholdCent: thresholdCent,
		ValidDays:     validDays,
		Stock:         stock,
	}
	if err := uc.repo.SaveCoupon(ctx, c); err != nil {
		return nil, errors.Internal("save coupon: %v", err)
	}
	return c, nil
}

// ListCoupons 优惠券列表
func (uc *ActivityUseCase) ListCoupons(ctx context.Context, pageNum, pageSize int) ([]*Coupon, int64, error) {
	if pageNum <= 0 {
		pageNum = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	return uc.repo.ListCoupons(ctx, (pageNum-1)*pageSize, pageSize)
}

// ClaimCoupon 领取优惠券（CAS 扣库存防超发）
func (uc *ActivityUseCase) ClaimCoupon(ctx context.Context, couponID, userID int64) (*UserCoupon, error) {
	c, err := uc.repo.FindCoupon(ctx, couponID)
	if err != nil {
		return nil, errors.NotFound("coupon %d", couponID)
	}
	if c.Stock <= 0 {
		return nil, errors.CouponExpired("coupon %d sold out", couponID)
	}
	ok, err := uc.repo.DecrCouponStock(ctx, couponID)
	if err != nil {
		return nil, errors.Internal("decr stock: %v", err)
	}
	if !ok {
		return nil, errors.CouponExpired("coupon %d sold out", couponID)
	}
	validDays := c.ValidDays
	if validDays <= 0 {
		validDays = 30
	}
	ucn := &UserCoupon{
		ID:       idgen.Next(),
		CouponID: couponID,
		UserID:   userID,
		Status:   UserCouponStatusUnused,
		ExpireAt: time.Now().Add(time.Duration(validDays) * 24 * time.Hour),
	}
	if err := uc.repo.SaveUserCoupon(ctx, ucn); err != nil {
		return nil, errors.Internal("save user coupon: %v", err)
	}
	uc.log.WithContext(ctx).Infof("coupon %d claimed by user %d", couponID, userID)
	return ucn, nil
}

// ListUserCoupons 用户持有优惠券
func (uc *ActivityUseCase) ListUserCoupons(ctx context.Context, userID int64, pageNum, pageSize int) ([]*UserCoupon, int64, error) {
	if pageNum <= 0 {
		pageNum = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	return uc.repo.ListUserCoupons(ctx, userID, (pageNum-1)*pageSize, pageSize)
}

// UseCoupon 核销优惠券（订单结算抵扣）：
// 校验归属、状态、有效期、使用门槛，CAS 置为已使用防并发重复核销，
// 成功返回券模板（含抵扣金额）。订单侧拿 amount 与自己的计费做实际抵扣。
func (uc *ActivityUseCase) UseCoupon(ctx context.Context, userCouponID, userID, orderAmountCent int64) (*UserCoupon, *Coupon, error) {
	ucn, err := uc.repo.FindUserCoupon(ctx, userCouponID)
	if err != nil {
		return nil, nil, errors.NotFound("user coupon %d", userCouponID)
	}
	if ucn.UserID != userID {
		return nil, nil, errors.TokenInvalid("user coupon %d not owned by user %d", userCouponID, userID)
	}
	if ucn.Status != UserCouponStatusUnused {
		return nil, nil, errors.CouponExpired("user coupon %d already used", userCouponID)
	}
	if time.Now().After(ucn.ExpireAt) {
		return nil, nil, errors.CouponExpired("user coupon %d expired at %s", userCouponID, ucn.ExpireAt.Format(time.RFC3339))
	}
	c, err := uc.repo.FindCoupon(ctx, ucn.CouponID)
	if err != nil {
		return nil, nil, errors.NotFound("coupon %d", ucn.CouponID)
	}
	if c.ThresholdCent > 0 && orderAmountCent < c.ThresholdCent {
		return nil, nil, errors.BadRequest("coupon %d requires order amount >= %d, got %d",
			ucn.CouponID, c.ThresholdCent, orderAmountCent)
	}
	// 面额超过订单金额不允许使用：超出部分不产生找零，避免大额券浪费在小额订单
	if c.AmountCent > orderAmountCent {
		return nil, nil, errors.BadRequest("coupon %d amount %d exceeds order amount %d",
			ucn.CouponID, c.AmountCent, orderAmountCent)
	}
	ok, err := uc.repo.MarkUserCouponUsed(ctx, userCouponID, userID)
	if err != nil {
		return nil, nil, errors.Internal("mark user coupon used: %v", err)
	}
	if !ok {
		return nil, nil, errors.CouponExpired("user coupon %d already used", userCouponID)
	}
	ucn.Status = UserCouponStatusUsed
	uc.log.WithContext(ctx).Infof("user coupon %d (coupon %d) used by user %d, order amount=%d",
		userCouponID, ucn.CouponID, userID, orderAmountCent)
	return ucn, c, nil
}
