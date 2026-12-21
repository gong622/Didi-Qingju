// Package test operation-service 管理端 service 层鉴权与状态校验单元测试。
package test

import (
	"context"
	"testing"

	v1 "qingju-bike/api/operation/v1"
	"qingju-bike/app/operation-service/internal/biz"
	"qingju-bike/app/operation-service/internal/service"
	"qingju-bike/pkg/auth"
)

func TestUpdateWorkOrderAdminOnlyAtService(t *testing.T) {
	repo := &memoryWorkOrderRepo{orders: map[int64]*biz.WorkOrder{}}
	uc := biz.NewWorkOrderUseCase(repo, nil, newTestLogger())
	svc := service.NewOperationService(uc)
	ctx := context.Background()

	w, err := uc.Create(ctx, "BJ001", biz.WorkOrderTypeRepair, 9, "故障")
	if err != nil {
		t.Fatalf("create work order: %v", err)
	}

	// 普通用户 → 拒绝
	if _, err := svc.UpdateWorkOrder(auth.WithTestUser(ctx, 1, auth.RoleUser), &v1.UpdateWorkOrderRequest{
		WorkOrderId: w.ID, Status: biz.WorkOrderStatusDone,
	}); err == nil {
		t.Fatal("non-admin update work order should be denied")
	}
	// admin → 放行
	if _, err := svc.UpdateWorkOrder(auth.WithTestUser(ctx, 1, auth.RoleAdmin), &v1.UpdateWorkOrderRequest{
		WorkOrderId: w.ID, Status: biz.WorkOrderStatusDone, HandlerId: 1,
	}); err != nil {
		t.Fatalf("admin update work order should pass: %v", err)
	}
	// 非法状态值 → 拒绝
	if _, err := svc.UpdateWorkOrder(auth.WithTestUser(ctx, 1, auth.RoleAdmin), &v1.UpdateWorkOrderRequest{
		WorkOrderId: w.ID, Status: 99,
	}); err == nil {
		t.Fatal("invalid status should be rejected")
	}
}

func TestClosedRepairWorkOrderRestoresBike(t *testing.T) {
	repo := &memoryWorkOrderRepo{orders: map[int64]*biz.WorkOrder{}}
	bike := &fakeBikeStatusClient{}
	uc := biz.NewWorkOrderUseCase(repo, bike, newTestLogger())
	ctx := context.Background()

	w, err := uc.Create(ctx, "BJ001", biz.WorkOrderTypeRepair, 9, "误报")
	if err != nil {
		t.Fatalf("create work order: %v", err)
	}
	if len(bike.calls) != 1 || bike.calls[0].status != 2 {
		t.Fatalf("unexpected bike calls after create: %+v", bike.calls)
	}
	// 直接关闭（未经过 done）也应恢复车辆可骑行
	if _, err := uc.Update(ctx, w.ID, biz.WorkOrderStatusClosed, 1, "误报关闭"); err != nil {
		t.Fatalf("close work order: %v", err)
	}
	if len(bike.calls) != 2 || bike.calls[1].status != 0 {
		t.Fatalf("unexpected bike calls after close: %+v", bike.calls)
	}
}
