// Package service 运维服务 gRPC/HTTP 接口实现。
package service

import (
	"context"

	common "qingju-bike/api/common/v1"
	v1 "qingju-bike/api/operation/v1"
	"qingju-bike/app/operation-service/internal/biz"
	pkgauth "qingju-bike/pkg/auth"
)

// OperationService 运维服务实现
type OperationService struct {
	v1.UnimplementedOperationServiceServer

	uc *biz.WorkOrderUseCase
}

// NewOperationService 构造运维服务
func NewOperationService(uc *biz.WorkOrderUseCase) *OperationService {
	return &OperationService{uc: uc}
}

func toWorkOrderPB(w *biz.WorkOrder) *v1.WorkOrder {
	return &v1.WorkOrder{
		WorkOrderId: w.ID,
		BikeNo:      w.BikeNo,
		Type:        w.Type,
		Status:      w.Status,
		ReporterId:  w.ReporterID,
		HandlerId:   w.HandlerID,
		Description: w.Description,
		CreatedAt:   w.CreatedAt.Unix(),
		UpdatedAt:   w.UpdatedAt.Unix(),
	}
}

// CreateWorkOrder 创建工单
func (s *OperationService) CreateWorkOrder(ctx context.Context, req *v1.CreateWorkOrderRequest) (*v1.WorkOrder, error) {
	w, err := s.uc.Create(ctx, req.BikeNo, req.Type, req.ReporterId, req.Description)
	if err != nil {
		return nil, err
	}
	return toWorkOrderPB(w), nil
}

// ListWorkOrders 工单列表。
// 越权防护：非管理员强制按登录用户过滤 reporter_id，只能看到本人工单（忽略请求参数中的 reporter_id）；
// 管理员与服务间 gRPC 内网调用（无登录态）保持原行为。
func (s *OperationService) ListWorkOrders(ctx context.Context, req *v1.ListWorkOrdersRequest) (*v1.ListWorkOrdersReply, error) {
	pageNum, pageSize := int32(1), int32(20)
	if req.Page != nil {
		if req.Page.PageNum > 0 {
			pageNum = req.Page.PageNum
		}
		if req.Page.PageSize > 0 {
			pageSize = req.Page.PageSize
		}
	}
	reporterID := req.ReporterId
	if !pkgauth.IsAdmin(ctx) && !pkgauth.InternalGRPCCall(ctx) {
		reporterID = pkgauth.UserID(ctx)
	}
	orders, total, err := s.uc.List(ctx, req.Status, reporterID, int(pageNum), int(pageSize))
	if err != nil {
		return nil, err
	}
	list := make([]*v1.WorkOrder, 0, len(orders))
	for _, w := range orders {
		list = append(list, toWorkOrderPB(w))
	}
	return &v1.ListWorkOrdersReply{
		Orders: list,
		Page: &common.PageResponse{
			Total:    total,
			PageNum:  pageNum,
			PageSize: pageSize,
		},
	}, nil
}

// UpdateWorkOrder 更新工单（接单/完成/关闭，运维操作，仅 admin）
func (s *OperationService) UpdateWorkOrder(ctx context.Context, req *v1.UpdateWorkOrderRequest) (*v1.WorkOrder, error) {
	if !pkgauth.IsAdmin(ctx) {
		return nil, pkgauth.PermissionDeniedErr()
	}
	w, err := s.uc.Update(ctx, req.WorkOrderId, req.Status, req.HandlerId, req.Description)
	if err != nil {
		return nil, err
	}
	return toWorkOrderPB(w), nil
}
