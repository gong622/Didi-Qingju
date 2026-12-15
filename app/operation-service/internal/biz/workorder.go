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

// WorkOrderRepo 数据访问接口
type WorkOrderRepo interface {
	Save(ctx context.Context, w *WorkOrder) error
	FindByID(ctx context.Context, id int64) (*WorkOrder, error)
	Update(ctx context.Context, w *WorkOrder) error
	List(ctx context.Context, status int32, offset, limit int) ([]*WorkOrder, int64, error)
}

// WorkOrderUseCase 运维用例
type WorkOrderUseCase struct {
	repo WorkOrderRepo
	log  *log.Helper
}

// NewWorkOrderUseCase 构造用例
func NewWorkOrderUseCase(repo WorkOrderRepo, logger log.Logger) *WorkOrderUseCase {
	return &WorkOrderUseCase{repo: repo, log: log.NewHelper(log.With(logger, "module", "biz/operation"))}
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
	return w, nil
}

// Update 更新工单状态（接单/完成）
func (uc *WorkOrderUseCase) Update(ctx context.Context, id int64, status int32, handlerID int64, description string) (*WorkOrder, error) {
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
	return w, nil
}

// List 工单列表（status < 0 表示全部）
func (uc *WorkOrderUseCase) List(ctx context.Context, status int32, pageNum, pageSize int) ([]*WorkOrder, int64, error) {
	if pageNum <= 0 {
		pageNum = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	return uc.repo.List(ctx, status, (pageNum-1)*pageSize, pageSize)
}
