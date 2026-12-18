// Package biz 业务逻辑层：运维工单领域模型与用例。
package biz

import (
	"context"
	"time"

	"github.com/go-kratos/kratos/v2/log"

	"qingju-bike/pkg/errors"
	"qingju-bike/pkg/idgen"
)

// 工单类型
const (
	WorkOrderTypeRepair   int32 = 0 // 故障维修
	WorkOrderTypeDispatch int32 = 1 // 车辆调度
	WorkOrderTypeInspect  int32 = 2 // 日常巡检
)

// 工单状态
const (
	WorkOrderStatusPending    int32 = 0 // 待处理
	WorkOrderStatusProcessing int32 = 1 // 处理中
	WorkOrderStatusDone       int32 = 2 // 已完成
	WorkOrderStatusClosed     int32 = 3 // 已关闭
)

// WorkOrder 运维工单
type WorkOrder struct {
	ID          int64
	BikeNo      string
	Type        int32
	Status      int32
	ReporterID  int64
	HandlerID   int64
	Description string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// BikeStatusClient 车辆状态联动客户端（main 装配；nil 表示未启用依赖，自动跳过联动）
type BikeStatusClient interface {
	ReportBikeStatus(ctx context.Context, bikeNo string, status int32) error
}

// WorkOrderRepo 数据访问接口
type WorkOrderRepo interface {
	Save(ctx context.Context, w *WorkOrder) error
	FindByID(ctx context.Context, id int64) (*WorkOrder, error)
	Update(ctx context.Context, w *WorkOrder) error
	List(ctx context.Context, status int32, reporterID int64, offset, limit int) ([]*WorkOrder, int64, error)
}

// WorkOrderUseCase 运维用例
type WorkOrderUseCase struct {
	repo WorkOrderRepo
	bike BikeStatusClient
	log  *log.Helper
}

// NewWorkOrderUseCase 构造用例
func NewWorkOrderUseCase(repo WorkOrderRepo, bike BikeStatusClient, logger log.Logger) *WorkOrderUseCase {
	return &WorkOrderUseCase{repo: repo, bike: bike, log: log.NewHelper(log.With(logger, "module", "biz/operation"))}
}

// Create 创建工单
func (uc *WorkOrderUseCase) Create(ctx context.Context, bikeNo string, typ int32, reporterID int64, description string) (*WorkOrder, error) {
	if bikeNo == "" {
		return nil, errors.BadRequest("bike_no is required")
	}
	w := &WorkOrder{
		ID:          idgen.Next(),
		BikeNo:      bikeNo,
		Type:        typ,
		Status:      WorkOrderStatusPending,
		ReporterID:  reporterID,
		Description: description,
	}
	if err := uc.repo.Save(ctx, w); err != nil {
		return nil, errors.Internal("save work order: %v", err)
	}
	uc.log.WithContext(ctx).Infof("work order created, id=%d bike=%s type=%d", w.ID, bikeNo, typ)
	uc.syncBikeStatus(ctx, w, bikeStatusForCreated(typ))
	return w, nil
}

// syncBikeStatus 工单状态联动车辆（失败仅记日志，不阻断工单流程）
func (uc *WorkOrderUseCase) syncBikeStatus(ctx context.Context, w *WorkOrder, status int32) {
	if status < 0 || uc.bike == nil {
		return
	}
	if err := uc.bike.ReportBikeStatus(ctx, w.BikeNo, status); err != nil {
		uc.log.WithContext(ctx).Warnf("sync bike %s status=%d for work order %d: %v", w.BikeNo, status, w.ID, err)
	}
}

// Update 更新工单状态（接单/完成/关闭）。status 必须为合法工单状态值。
// 故障维修工单到达终态（done/closed）时恢复车辆为可骑行：done=修复完成；
// closed（误报/无效工单）保守恢复 idle，车辆可再次被报修置故障。
func (uc *WorkOrderUseCase) Update(ctx context.Context, id int64, status int32, handlerID int64, description string) (*WorkOrder, error) {
	if status < WorkOrderStatusPending || status > WorkOrderStatusClosed {
		return nil, errors.BadRequest("invalid work order status: %d", status)
	}
	w, err := uc.repo.FindByID(ctx, id)
	if err != nil {
		return nil, errors.NotFound("work order %d", id)
	}
	w.Status = status
	if handlerID != 0 {
		w.HandlerID = handlerID
	}
	if description != "" {
		w.Description = description
	}
	w.UpdatedAt = time.Now()
	if err := uc.repo.Update(ctx, w); err != nil {
		return nil, errors.Internal("update work order: %v", err)
	}
	if (status == WorkOrderStatusDone || status == WorkOrderStatusClosed) && w.Type == WorkOrderTypeRepair {
		uc.syncBikeStatus(ctx, w, bikeStatusIdle)
	}
	return w, nil
}

// List 工单列表（status < 0 表示全部；reporterID > 0 时按上报人过滤）
func (uc *WorkOrderUseCase) List(ctx context.Context, status int32, reporterID int64, pageNum, pageSize int) ([]*WorkOrder, int64, error) {
	if pageNum <= 0 {
		pageNum = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	return uc.repo.List(ctx, status, reporterID, (pageNum-1)*pageSize, pageSize)
}

// 车辆状态联动值（对齐 bike-service biz 常量：0=可骑行 2=故障）
const (
	bikeStatusIdle  int32 = 0
	bikeStatusFault int32 = 2
)

// bikeStatusForCreated 工单创建时的车辆联动状态；-1 表示不联动
func bikeStatusForCreated(typ int32) int32 {
	if typ == WorkOrderTypeRepair {
		return bikeStatusFault
	}
	return -1
}
