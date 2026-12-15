// Package biz 业务逻辑层：订单领域模型与用例。
package biz

import (
	"context"
	"time"

	"github.com/go-kratos/kratos/v2/log"

	"qingju-bike/pkg/errors"
	"qingju-bike/pkg/idgen"
)

// 订单状态
const (
	OrderStatusRiding    int32 = 0 // 骑行中
	OrderStatusFinished  int32 = 1 // 已完成
	OrderStatusCancelled int32 = 2 // 已取消
)

// Order 订单领域实体
type Order struct {
	ID              int64
	UserID          int64
	BikeNo          string
	Status          int32
	StartLatitude   float64
	StartLongitude  float64
	EndLatitude     float64
	EndLongitude    float64
	StartTime       time.Time
	EndTime         time.Time
	DurationMinutes int64
	FeeCent         int64
}

// OrderRepo 数据访问接口
type OrderRepo interface {
	Save(ctx context.Context, o *Order) error
	FindByID(ctx context.Context, id int64) (*Order, error)
	Update(ctx context.Context, o *Order) error
	ListByUser(ctx context.Context, userID int64, offset, limit int) ([]*Order, int64, error)
}

// OrderUseCase 订单用例
type OrderUseCase struct {
	repo OrderRepo
	log  *log.Helper
}

// NewOrderUseCase 构造用例
func NewOrderUseCase(repo OrderRepo, logger log.Logger) *OrderUseCase {
	return &OrderUseCase{repo: repo, log: log.NewHelper(log.With(logger, "module", "biz/order"))}
}

// 计费规则（骨架占位）：起步价 150 分（含 15 分钟），之后每 15 分钟 100 分
const (
	BaseFeeCent        = 150
	baseDurationMinute = 15
	unitFeeCent        = 100
	unitDurationMinute = 15
)

// CalculateFee 按骑行时长计费（分）
func CalculateFee(minutes int64) int64 {
	if minutes <= baseDurationMinute {
		return BaseFeeCent
	}
	extra := minutes - baseDurationMinute
	units := (extra + unitDurationMinute - 1) / unitDurationMinute
	return BaseFeeCent + units*unitFeeCent
}

// Create 开锁骑行后创建订单
func (uc *OrderUseCase) Create(ctx context.Context, userID int64, bikeNo string, lat, lng float64) (*Order, error) {
	if userID <= 0 || bikeNo == "" {
		return nil, errors.BadRequest("user_id and bike_no are required")
	}
	o := &Order{
		ID:             idgen.Next(),
		UserID:         userID,
		BikeNo:         bikeNo,
		Status:         OrderStatusRiding,
		StartLatitude:  lat,
		StartLongitude: lng,
		StartTime:      time.Now(),
	}
	if err := uc.repo.Save(ctx, o); err != nil {
		return nil, errors.Internal("save order: %v", err)
	}
	uc.log.WithContext(ctx).Infof("order created, id=%d user=%d bike=%s", o.ID, userID, bikeNo)
	return o, nil
}

// Get 查询订单
func (uc *OrderUseCase) Get(ctx context.Context, id int64) (*Order, error) {
	o, err := uc.repo.FindByID(ctx, id)
	if err != nil {
		return nil, errors.OrderNotFound("order %d", id)
	}
	return o, nil
}

// Finish 结束骑行：写终态并计费
func (uc *OrderUseCase) Finish(ctx context.Context, id int64, lat, lng float64) (*Order, error) {
	o, err := uc.repo.FindByID(ctx, id)
	if err != nil {
		return nil, errors.OrderNotFound("order %d", id)
	}
	if o.Status != OrderStatusRiding {
		return nil, errors.OrderStateInvalid("order %d not riding", id)
	}
	o.Status = OrderStatusFinished
	o.EndLatitude = lat
	o.EndLongitude = lng
	o.EndTime = time.Now()
	o.DurationMinutes = int64(o.EndTime.Sub(o.StartTime).Minutes())
	if o.DurationMinutes < 1 {
		o.DurationMinutes = 1
	}
	o.FeeCent = CalculateFee(o.DurationMinutes)
	if err := uc.repo.Update(ctx, o); err != nil {
		return nil, errors.Internal("finish order: %v", err)
	}
	uc.log.WithContext(ctx).Infof("order finished, id=%d fee=%d", o.ID, o.FeeCent)
	return o, nil
}

// ListByUser 用户订单列表
func (uc *OrderUseCase) ListByUser(ctx context.Context, userID int64, pageNum, pageSize int) ([]*Order, int64, error) {
	if pageNum <= 0 {
		pageNum = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	return uc.repo.ListByUser(ctx, userID, (pageNum-1)*pageSize, pageSize)
}
