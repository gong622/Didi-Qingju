// Package test order-service 单元测试。
package test

import (
	"context"
	"testing"

	"qingju-bike/app/order-service/internal/biz"
)

type errNotFound struct{}

func (errNotFound) Error() string { return "not found" }

type memoryOrderRepo struct {
	orders map[int64]*biz.Order
}

func (m *memoryOrderRepo) Save(ctx context.Context, o *biz.Order) error {
	m.orders[o.ID] = o
	return nil
}

func (m *memoryOrderRepo) FindByID(ctx context.Context, id int64) (*biz.Order, error) {
	if o, ok := m.orders[id]; ok {
		return o, nil
	}
	return nil, errNotFound{}
}

func (m *memoryOrderRepo) Update(ctx context.Context, o *biz.Order) error {
	m.orders[o.ID] = o
	return nil
}

func (m *memoryOrderRepo) ListByUser(ctx context.Context, userID int64, offset, limit int) ([]*biz.Order, int64, error) {
	return nil, 0, nil
}

func TestCreateAndFinish(t *testing.T) {
	uc := biz.NewOrderUseCase(&memoryOrderRepo{orders: map[int64]*biz.Order{}}, newTestLogger())
	ctx := context.Background()

	o, err := uc.Create(ctx, 1, "BJ001", 39.99, 116.47)
	if err != nil {
		t.Fatalf("create order: %v", err)
	}
	if o.Status != biz.OrderStatusRiding {
		t.Fatalf("status = %d, want riding", o.Status)
	}

	finished, err := uc.Finish(ctx, o.ID, 39.995, 116.475)
	if err != nil {
		t.Fatalf("finish order: %v", err)
	}
	if finished.Status != biz.OrderStatusFinished {
		t.Fatalf("status = %d, want finished", finished.Status)
	}
	if finished.FeeCent < biz.BaseFeeCent {
		t.Fatalf("fee = %d, want >= %d", finished.FeeCent, biz.BaseFeeCent)
	}
}

func TestCalculateFee(t *testing.T) {
	if got := biz.CalculateFee(10); got != 150 {
		t.Fatalf("fee(10min) = %d, want 150", got)
	}
	if got := biz.CalculateFee(16); got != 250 {
		t.Fatalf("fee(16min) = %d, want 250", got)
	}
	if got := biz.CalculateFee(31); got != 350 {
		t.Fatalf("fee(31min) = %d, want 350", got)
	}
}

func TestFinishNonRidingOrder(t *testing.T) {
	uc := biz.NewOrderUseCase(&memoryOrderRepo{orders: map[int64]*biz.Order{}}, newTestLogger())
	ctx := context.Background()
	o, _ := uc.Create(ctx, 1, "BJ001", 0, 0)
	_, _ = uc.Finish(ctx, o.ID, 0, 0)
	if _, err := uc.Finish(ctx, o.ID, 0, 0); err == nil {
		t.Fatal("expected finish finished order to fail")
	}
}
