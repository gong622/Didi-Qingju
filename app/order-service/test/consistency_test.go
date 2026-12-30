// Package test order-service 并发一致性回归用例。
package test

import (
	"context"
	"testing"

	kratoserr "github.com/go-kratos/kratos/v2/errors"

	"qingju-bike/app/order-service/internal/biz"
	pkgerrors "qingju-bike/pkg/errors"
)

// racingOrderRepo 在 CAS 写入前模拟另一并发请求已修改订单状态
type racingOrderRepo struct {
	*memoryOrderRepo
	finishRace bool
	payRace    bool
}

func (r *racingOrderRepo) UpdateWithStatusCheck(ctx context.Context, o *biz.Order, fromStatus int32) (bool, error) {
	if r.finishRace {
		r.finishRace = false
		other := *o
		other.Status = biz.OrderStatusFinished
		r.Update(ctx, &other)
	}
	// 显式委托内层实现：去掉嵌入选择器会变成无限递归
	return r.memoryOrderRepo.UpdateWithStatusCheck(ctx, o, fromStatus) //nolint:staticcheck // SA5007/QF1008 误报，见上
}

func (r *racingOrderRepo) UpdateWithPayStatusCheck(ctx context.Context, o *biz.Order, fromStatus int32) (bool, error) {
	if r.payRace {
		r.payRace = false
		other := *o
		other.PayStatus = biz.OrderPayStatusPaid
		r.Update(ctx, &other)
	}
	return r.memoryOrderRepo.UpdateWithPayStatusCheck(ctx, o, fromStatus) //nolint:staticcheck // SA5007/QF1008 误报，见上
}

func newConsistencyFixture() (*memoryOrderRepo, *fakeBikeClient, *fakePaymentClient) {
	repo := &memoryOrderRepo{orders: map[int64]*biz.Order{}}
	bike := &fakeBikeClient{bikes: map[string]*biz.BikeInfo{
		"BJ-LOCK": {BikeNo: "BJ-LOCK", Status: 0},
	}}
	pay := &fakePaymentClient{payments: map[int64]int64{}, amounts: map[int64]int64{}}
	return repo, bike, pay
}

func TestCreateRejectsWhenBikeLockContended(t *testing.T) {
	repo, bike, pay := newConsistencyFixture()
	bike.lockFail = true
	uc := biz.NewOrderUseCase(repo, bike, pay, nil, newTestLogger())

	if _, err := uc.Create(context.Background(), 1, "BJ-LOCK", 0, 0); err == nil {
		t.Fatal("create should fail when bike lock is contended")
	}
	if len(repo.orders) != 0 {
		t.Fatalf("orders saved = %d, want 0", len(repo.orders))
	}
	if bike.bikes["BJ-LOCK"].Status != 0 {
		t.Fatalf("bike status = %d, want idle(0)", bike.bikes["BJ-LOCK"].Status)
	}
}

func TestFinishCASRejectsConcurrentSettle(t *testing.T) {
	base, bike, pay := newConsistencyFixture()
	uc := biz.NewOrderUseCase(base, bike, pay, nil, newTestLogger())
	o, err := uc.Create(context.Background(), 1, "BJ-LOCK", 0, 0)
	if err != nil {
		t.Fatalf("create order: %v", err)
	}

	repo := &racingOrderRepo{memoryOrderRepo: base, finishRace: true}
	uc = biz.NewOrderUseCase(repo, bike, pay, nil, newTestLogger())
	if _, err := uc.Finish(context.Background(), o.ID, 0, 0, 0, 0, false); kratoserr.FromError(err).Code != pkgerrors.CodeConflict {
		t.Fatalf("concurrent finish code = %d, want %d (CAS conflict)", kratoserr.FromError(err).Code, pkgerrors.CodeConflict)
	}
	if len(pay.closed) != 1 {
		t.Fatalf("closed payments on CAS failure = %v, want 1 orphan payment closed", pay.closed)
	}
}

func TestConfirmPaidCASIdempotentOnConcurrentCallback(t *testing.T) {
	base, bike, pay := newConsistencyFixture()
	uc := biz.NewOrderUseCase(base, bike, pay, nil, newTestLogger())
	o, err := uc.Create(context.Background(), 1, "BJ-LOCK", 0, 0)
	if err != nil {
		t.Fatalf("create order: %v", err)
	}
	if _, err := uc.Finish(context.Background(), o.ID, 0, 0, 0, 0, false); err != nil {
		t.Fatalf("finish order: %v", err)
	}

	repo := &racingOrderRepo{memoryOrderRepo: base, payRace: true}
	uc = biz.NewOrderUseCase(repo, bike, pay, nil, newTestLogger())
	confirmed, err := uc.ConfirmPaid(context.Background(), o.ID, 12345)
	if err != nil {
		t.Fatalf("confirm paid should be idempotent on concurrent callback: %v", err)
	}
	if confirmed.PayStatus != biz.OrderPayStatusPaid {
		t.Fatalf("pay status = %d, want paid(1)", confirmed.PayStatus)
	}
}
