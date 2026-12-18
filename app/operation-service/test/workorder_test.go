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

func (m *memoryWorkOrderRepo) List(ctx context.Context, status int32, reporterID int64, offset, limit int) ([]*biz.WorkOrder, int64, error) {
	out := make([]*biz.WorkOrder, 0)
	for _, w := range m.orders {
		if status >= 0 && w.Status != status {
			continue
		}
		if reporterID > 0 && w.ReporterID != reporterID {
			continue
		}
		out = append(out, w)
	}
	return out, int64(len(out)), nil
}

// fakeBikeStatusClient 记录联动调用的车辆状态客户端
type fakeBikeStatusClient struct {
	calls []struct {
		bikeNo string
		status int32
	}
	err error
}

func (f *fakeBikeStatusClient) ReportBikeStatus(ctx context.Context, bikeNo string, status int32) error {
	f.calls = append(f.calls, struct {
		bikeNo string
		status int32
	}{bikeNo, status})
	return f.err
}

func newUseCase(repo biz.WorkOrderRepo, bike biz.BikeStatusClient) *biz.WorkOrderUseCase {
	return biz.NewWorkOrderUseCase(repo, bike, newTestLogger())
}

func TestCreateAndUpdateWorkOrder(t *testing.T) {
	uc := newUseCase(&memoryWorkOrderRepo{orders: map[int64]*biz.WorkOrder{}}, nil)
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

func TestRepairWorkOrderSyncsBikeFaultAndRestore(t *testing.T) {
	repo := &memoryWorkOrderRepo{orders: map[int64]*biz.WorkOrder{}}
	bike := &fakeBikeStatusClient{}
	uc := newUseCase(repo, bike)
	ctx := context.Background()

	w, err := uc.Create(ctx, "BJ001", biz.WorkOrderTypeRepair, 9, "刹车失灵")
	if err != nil {
		t.Fatalf("create work order: %v", err)
	}
	// 报修联动置故障
	if len(bike.calls) != 1 || bike.calls[0].bikeNo != "BJ001" || bike.calls[0].status != 2 {
		t.Fatalf("unexpected bike calls after create: %+v", bike.calls)
	}

	// 完成工单恢复可骑行
	if _, err := uc.Update(ctx, w.ID, biz.WorkOrderStatusDone, 8, "已修复"); err != nil {
		t.Fatalf("update work order: %v", err)
	}
	if len(bike.calls) != 2 || bike.calls[1].status != 0 {
		t.Fatalf("unexpected bike calls after done: %+v", bike.calls)
	}
}

func TestNonRepairWorkOrderDoesNotSyncBike(t *testing.T) {
	bike := &fakeBikeStatusClient{}
	uc := newUseCase(&memoryWorkOrderRepo{orders: map[int64]*biz.WorkOrder{}}, bike)
	ctx := context.Background()

	if _, err := uc.Create(ctx, "BJ002", biz.WorkOrderTypeDispatch, 9, "调度补车"); err != nil {
		t.Fatalf("create work order: %v", err)
	}
	if len(bike.calls) != 0 {
		t.Fatalf("non-repair work order should not sync bike: %+v", bike.calls)
	}
}

func TestBikeSyncFailureDoesNotBlockWorkOrder(t *testing.T) {
	bike := &fakeBikeStatusClient{err: errNotFound{}}
	uc := newUseCase(&memoryWorkOrderRepo{orders: map[int64]*biz.WorkOrder{}}, bike)
	ctx := context.Background()

	w, err := uc.Create(ctx, "BJ003", biz.WorkOrderTypeRepair, 9, "车铃损坏")
	if err != nil {
		t.Fatalf("bike sync failure should not block create: %v", err)
	}
	if w.Status != biz.WorkOrderStatusPending {
		t.Fatalf("status = %d, want pending", w.Status)
	}
}

func TestListWorkOrdersFilterByReporter(t *testing.T) {
	repo := &memoryWorkOrderRepo{orders: map[int64]*biz.WorkOrder{}}
	uc := newUseCase(repo, nil)
	ctx := context.Background()

	if _, err := uc.Create(ctx, "BJ001", biz.WorkOrderTypeRepair, 9, "a"); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := uc.Create(ctx, "BJ002", biz.WorkOrderTypeRepair, 10, "b"); err != nil {
		t.Fatalf("create: %v", err)
	}
	list, total, err := uc.List(ctx, -1, 9, 1, 20)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if total != 1 || len(list) != 1 || list[0].ReporterID != 9 {
		t.Fatalf("reporter filter failed: total=%d list=%+v", total, list)
	}
}
