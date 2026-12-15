// Package test activity-service 单元测试。
package test

import (
	"context"
	"testing"

	"qingju-bike/app/activity-service/internal/biz"
)

type errNotFound struct{}

func (errNotFound) Error() string { return "not found" }

type memoryActivityRepo struct {
	coupons     map[int64]*biz.Coupon
	userCoupons map[int64]*biz.UserCoupon
}

func (m *memoryActivityRepo) SaveCoupon(ctx context.Context, c *biz.Coupon) error {
	m.coupons[c.ID] = c
	return nil
}

func (m *memoryActivityRepo) FindCoupon(ctx context.Context, id int64) (*biz.Coupon, error) {
	if c, ok := m.coupons[id]; ok {
		return c, nil
	}
	return nil, errNotFound{}
}

func (m *memoryActivityRepo) ListCoupons(ctx context.Context, offset, limit int) ([]*biz.Coupon, int64, error) {
	return nil, 0, nil
}

func (m *memoryActivityRepo) DecrCouponStock(ctx context.Context, id int64) (bool, error) {
	if c, ok := m.coupons[id]; ok && c.Stock > 0 {
		c.Stock--
		return true, nil
	}
	return false, nil
}

func (m *memoryActivityRepo) SaveUserCoupon(ctx context.Context, uc *biz.UserCoupon) error {
	m.userCoupons[uc.ID] = uc
	return nil
}

func (m *memoryActivityRepo) ListUserCoupons(ctx context.Context, userID int64, offset, limit int) ([]*biz.UserCoupon, int64, error) {
	return nil, 0, nil
}

func TestClaimCoupon(t *testing.T) {
	repo := &memoryActivityRepo{coupons: map[int64]*biz.Coupon{}, userCoupons: map[int64]*biz.UserCoupon{}}
	uc := biz.NewActivityUseCase(repo, newTestLogger())
	ctx := context.Background()

	coupon, err := uc.CreateCoupon(ctx, "新人5元券", 500, 300, 30, 2)
	if err != nil {
		t.Fatalf("create coupon: %v", err)
	}

	uc1, err := uc.ClaimCoupon(ctx, coupon.ID, 1)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if uc1.Status != biz.UserCouponStatusUnused {
		t.Fatalf("status = %d, want unused", uc1.Status)
	}

	// 库存 2：领 2 张后第 3 张应失败
	_, _ = uc.ClaimCoupon(ctx, coupon.ID, 2)
	if _, err := uc.ClaimCoupon(ctx, coupon.ID, 3); err == nil {
		t.Fatal("expected sold out to fail")
	}
}

func TestCreateCouponValidation(t *testing.T) {
	uc := biz.NewActivityUseCase(&memoryActivityRepo{coupons: map[int64]*biz.Coupon{}, userCoupons: map[int64]*biz.UserCoupon{}}, newTestLogger())
	if _, err := uc.CreateCoupon(context.Background(), "", 500, 0, 30, 10); err == nil {
		t.Fatal("expected empty title to fail")
	}
	if _, err := uc.CreateCoupon(context.Background(), "券", 0, 0, 30, 10); err == nil {
		t.Fatal("expected zero amount to fail")
	}
}
