// Package test operation-service 单元测试。
package test

import (
	"context"
	"testing"

	"qingju-bike/app/operation-service/internal/biz"
)

type errNotFound struct{}

func (errNotFound) Error() string { return "not found" }

type memoryWorkOrderRepo struct {
	orders map[int64]*biz.WorkOrder
}

func (m *memoryWorkOrderRepo) Save(ctx context.Context, w *biz.WorkOrder) error {
	m.orders[w.ID] = w
	return nil
}

func (m *memoryWorkOrderRepo) FindByID(ctx context.Context, id int64) (*biz.WorkOrder, error) {
	if w, ok := m.orders[id]; ok {
		return w, nil
	}
	return nil, errNotFound{}
}

func (m *memoryWorkOrderRepo) Update(ctx context.Context, w *biz.WorkOrder) error {
	m.orders[w.ID] = w
	return nil
}

func (m *memoryWorkOrderRepo) List(ctx context.Context, status int32, offset, limit int) ([]*biz.WorkOrder, int64, error) {
	return nil, 0, nil
}

func TestCreateAndUpdateWorkOrder(t *testing.T) {
	uc := biz.NewWorkOrderUseCase(&memoryWorkOrderRepo{orders: map[int64]*biz.WorkOrder{}}, newTestLogger())
	ctx := context.Background()

	w, err := uc.Create(ctx, "BJ001", biz.WorkOrderTypeRepair, 9, "刹车失灵")
	if err != nil {
		t.Fatalf("create work order: %v", err)
	}
	if w.Status != biz.WorkOrderStatusPending {
		t.Fatalf("status = %d, want pending", w.Status)
	}

	updated, err := uc.Update(ctx, w.ID, biz.WorkOrderStatusProcessing, 8, "")
	if err != nil {
		t.Fatalf("update work order: %v", err)
	}
	if updated.Status != biz.WorkOrderStatusProcessing || updated.HandlerID != 8 {
		t.Fatalf("unexpected work order: %+v", updated)
	}
}
