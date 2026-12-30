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

// 非管理员工单列表强制按登录用户过滤 reporter_id：请求参数中的 reporter_id 被忽略，防越权列举全量工单
func TestListWorkOrdersForcesReporterForNonAdmin(t *testing.T) {
	repo := &memoryWorkOrderRepo{orders: map[int64]*biz.WorkOrder{}}
	uc := biz.NewWorkOrderUseCase(repo, nil, newTestLogger())
	svc := service.NewOperationService(uc)
	ctx := context.Background()

	w9, err := uc.Create(ctx, "BJ001", biz.WorkOrderTypeRepair, 9, "用户9上报")
	if err != nil {
		t.Fatalf("create work order 9: %v", err)
	}
	if _, err := uc.Create(ctx, "BJ002", biz.WorkOrderTypeRepair, 10, "用户10上报"); err != nil {
		t.Fatalf("create work order 10: %v", err)
	}
	_ = w9

	// 普通用户 9：只看到本人工单；即使请求参数伪造 reporter_id=10 也不生效
	reply, err := svc.ListWorkOrders(auth.WithTestUser(ctx, 9, auth.RoleUser), &v1.ListWorkOrdersRequest{
		ReporterId: 10,
	})
	if err != nil {
		t.Fatalf("list as user 9: %v", err)
	}
	if len(reply.Orders) != 1 || reply.Orders[0].ReporterId != 9 {
		t.Fatalf("user 9 should only see own orders, got %+v", reply.Orders)
	}

	// 普通用户 8（无工单）：即使伪造 reporter_id=9 也看不到他人工单
	reply, err = svc.ListWorkOrders(auth.WithTestUser(ctx, 8, auth.RoleUser), &v1.ListWorkOrdersRequest{
		ReporterId: 9,
	})
	if err != nil {
		t.Fatalf("list as user 8: %v", err)
	}
	if len(reply.Orders) != 0 {
		t.Fatalf("user 8 should see nothing, got %+v", reply.Orders)
	}

	// 管理员：不受强制过滤，可按 reporter_id 查询
	reply, err = svc.ListWorkOrders(auth.WithTestUser(ctx, 1, auth.RoleAdmin), &v1.ListWorkOrdersRequest{
		ReporterId: 9,
	})
	if err != nil {
		t.Fatalf("list as admin: %v", err)
	}
	if len(reply.Orders) != 1 || reply.Orders[0].ReporterId != 9 {
		t.Fatalf("admin filtered by reporter 9 should see 1, got %+v", reply.Orders)
	}
	reply, err = svc.ListWorkOrders(auth.WithTestUser(ctx, 1, auth.RoleAdmin), &v1.ListWorkOrdersRequest{})
	if err != nil {
		t.Fatalf("list as admin all: %v", err)
	}
	if len(reply.Orders) != 2 {
		t.Fatalf("admin should see all orders, got %+v", reply.Orders)
	}
}
