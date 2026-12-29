// Package test activity-service 单元测试。
package test

import (
	"context"
	"testing"
	"time"

	v1 "qingju-bike/api/activity/v1"
	"qingju-bike/app/activity-service/internal/biz"
	"qingju-bike/app/activity-service/internal/service"
	"qingju-bike/pkg/auth"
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

func (m *memoryActivityRepo) FindUserCoupon(ctx context.Context, id int64) (*biz.UserCoupon, error) {
	if uc, ok := m.userCoupons[id]; ok {
		return uc, nil
	}
	return nil, errNotFound{}
}

// MarkUserCouponUsed 模拟 CAS：仅未使用状态可核销
func (m *memoryActivityRepo) MarkUserCouponUsed(ctx context.Context, id, userID int64) (bool, error) {
	uc, ok := m.userCoupons[id]
	if !ok || uc.UserID != userID || uc.Status != biz.UserCouponStatusUnused {
		return false, nil
	}
	uc.Status = biz.UserCouponStatusUsed
	return true, nil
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

func TestUseCoupon(t *testing.T) {
	repo := &memoryActivityRepo{coupons: map[int64]*biz.Coupon{}, userCoupons: map[int64]*biz.UserCoupon{}}
	uc := biz.NewActivityUseCase(repo, newTestLogger())
	ctx := context.Background()

	// 满减券：满 300 分可用，抵 200 分
	coupon, err := uc.CreateCoupon(ctx, "满3减2", 200, 300, 30, 10)
	if err != nil {
		t.Fatalf("create coupon: %v", err)
	}
	ucn, err := uc.ClaimCoupon(ctx, coupon.ID, 1)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}

	// 门槛不足
	if _, _, err := uc.UseCoupon(ctx, ucn.ID, 1, 100); err == nil {
		t.Fatal("expected threshold check to fail")
	}

	// 他人使用（归属校验）
	if _, _, err := uc.UseCoupon(ctx, ucn.ID, 2, 500); err == nil {
		t.Fatal("expected ownership check to fail")
	}

	// 正常核销
	used, tpl, err := uc.UseCoupon(ctx, ucn.ID, 1, 500)
	if err != nil {
		t.Fatalf("use coupon: %v", err)
	}
	if used.Status != biz.UserCouponStatusUsed {
		t.Fatalf("status = %d, want used", used.Status)
	}
	if tpl.AmountCent != 200 {
		t.Fatalf("amount = %d, want 200", tpl.AmountCent)
	}

	// 重复核销（并发防护）
	if _, _, err := uc.UseCoupon(ctx, ucn.ID, 1, 500); err == nil {
		t.Fatal("expected double use to fail")
	}
}

func TestUseExpiredCoupon(t *testing.T) {
	repo := &memoryActivityRepo{coupons: map[int64]*biz.Coupon{}, userCoupons: map[int64]*biz.UserCoupon{}}
	uc := biz.NewActivityUseCase(repo, newTestLogger())
	ctx := context.Background()

	repo.coupons[9] = &biz.Coupon{ID: 9, Title: "过期券", AmountCent: 100, ThresholdCent: 0, ValidDays: 30, Stock: 10}
	repo.userCoupons[9] = &biz.UserCoupon{ID: 9, CouponID: 9, UserID: 1, Status: biz.UserCouponStatusUnused,
		ExpireAt: time.Now().Add(-time.Hour)}

	if _, _, err := uc.UseCoupon(ctx, 9, 1, 500); err == nil {
		t.Fatal("expected expired coupon to fail")
	}
}

func TestUseCouponAmountExceedsOrderAmount(t *testing.T) {
	repo := &memoryActivityRepo{coupons: map[int64]*biz.Coupon{}, userCoupons: map[int64]*biz.UserCoupon{}}
	uc := biz.NewActivityUseCase(repo, newTestLogger())
	ctx := context.Background()

	// 10 元无门槛券，订单仅 150 分（1.5 元）：面额超过订单金额应拒绝
	big, err := uc.CreateCoupon(ctx, "10元无门槛券", 1000, 0, 7, 10)
	if err != nil {
		t.Fatalf("create big coupon: %v", err)
	}
	bigUcn, err := uc.ClaimCoupon(ctx, big.ID, 1)
	if err != nil {
		t.Fatalf("claim big coupon: %v", err)
	}
	if _, _, err := uc.UseCoupon(ctx, bigUcn.ID, 1, 150); err == nil {
		t.Fatal("expected coupon amount exceeding order amount to fail")
	}
	// 被拒的券不能被误置为已使用
	if repo.userCoupons[bigUcn.ID].Status != biz.UserCouponStatusUnused {
		t.Fatal("rejected coupon must stay unused")
	}

	// 边界：面额等于订单金额（1.5 元券 vs 1.5 元订单）可正常核销
	eq, err := uc.CreateCoupon(ctx, "1.5元无门槛券", 150, 0, 7, 10)
	if err != nil {
		t.Fatalf("create equal coupon: %v", err)
	}
	eqUcn, err := uc.ClaimCoupon(ctx, eq.ID, 1)
	if err != nil {
		t.Fatalf("claim equal coupon: %v", err)
	}
	if _, _, err := uc.UseCoupon(ctx, eqUcn.ID, 1, 150); err != nil {
		t.Fatalf("coupon amount equal to order amount should pass: %v", err)
	}
}

// 服务层 CreateCoupon 仅 admin 可调用（防任意用户无限发券）
func TestCreateCouponAdminOnlyAtService(t *testing.T) {
	repo := &memoryActivityRepo{coupons: map[int64]*biz.Coupon{}, userCoupons: map[int64]*biz.UserCoupon{}}
	svc := service.NewActivityService(biz.NewActivityUseCase(repo, newTestLogger()), nil)
	ctx := context.Background()
	req := &v1.CreateCouponRequest{Title: "运营券", AmountCent: 500, ThresholdCent: 300, ValidDays: 30, Stock: 10}

	// 普通用户 → 拒绝
	if _, err := svc.CreateCoupon(auth.WithTestUser(ctx, 1, auth.RoleUser), req); err == nil {
		t.Fatal("non-admin create coupon should be denied")
	}
	// admin → 放行
	c, err := svc.CreateCoupon(auth.WithTestUser(ctx, 1, auth.RoleAdmin), req)
	if err != nil {
		t.Fatalf("admin create coupon should pass: %v", err)
	}
	if c.Title != "运营券" {
		t.Fatalf("coupon title = %q, want 运营券", c.Title)
	}
}
