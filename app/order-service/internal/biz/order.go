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

// 订单支付状态
const (
	OrderPayStatusUnpaid int32 = 0 // 待支付
	OrderPayStatusPaid   int32 = 1 // 已支付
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
	PayStatus       int32 // 0=待支付 1=已支付
	PaymentID       int64 // 关联支付单 ID（未创建时为 0）
}

// OrderRepo 数据访问接口
type OrderRepo interface {
	Save(ctx context.Context, o *Order) error
	FindByID(ctx context.Context, id int64) (*Order, error)
	Update(ctx context.Context, o *Order) error
	ListByUser(ctx context.Context, userID int64, offset, limit int) ([]*Order, int64, error)
}

// BikeInfo 跨服务拉取的车辆摘要
type BikeInfo struct {
	BikeNo string
	Status int32
}

// LocationCheck 跨服务位置校验结果（bike-service 返回）
type LocationCheck struct {
	InArea       bool    // 是否在运营区内
	Parkable     bool    // 是否可还车（在还车点半径内）
	NearestName  string  // 最近还车点名称
	NearestDistM float64 // 距最近还车点距离（米）
}

// BikeClient bike-service gRPC 客户端接口（data 层实现；nil 表示未配置、跳过跨服务调用）
type BikeClient interface {
	GetBike(ctx context.Context, bikeNo string) (*BikeInfo, error)
	SetBikeStatus(ctx context.Context, bikeNo string, status int32) error
	SetBikeStatusAt(ctx context.Context, bikeNo string, status int32, lat, lng float64) error
	ValidateLocation(ctx context.Context, lat, lng float64) (*LocationCheck, error)
}

// PaymentClient payment-service gRPC 客户端接口
type PaymentClient interface {
	CreatePayment(ctx context.Context, orderID, userID int64, channel string, amountCent int64) (paymentID int64, payParams string, err error)
}

// OrderUseCase 订单用例
type OrderUseCase struct {
	repo    OrderRepo
	bike    BikeClient    // 可为 nil（弱依赖）
	payment PaymentClient // 可为 nil（弱依赖）
	log     *log.Helper
}

// NewOrderUseCase 构造用例
func NewOrderUseCase(repo OrderRepo, bike BikeClient, payment PaymentClient, logger log.Logger) *OrderUseCase {
	return &OrderUseCase{
		repo:    repo,
		bike:    bike,
		payment: payment,
		log:     log.NewHelper(log.With(logger, "module", "biz/order")),
	}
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

// Create 开锁骑行后创建订单；通过 gRPC 向 bike-service 校验车辆可用性与运营区
func (uc *OrderUseCase) Create(ctx context.Context, userID int64, bikeNo string, lat, lng float64) (*Order, error) {
	if userID <= 0 || bikeNo == "" {
		return nil, errors.BadRequest("user_id and bike_no are required")
	}
	// 跨服务校验车辆（未配置 bike-service 时跳过，便于单服务联调）
	if uc.bike != nil {
		info, err := uc.bike.GetBike(ctx, bikeNo)
		if err != nil {
			return nil, errors.BadRequest("bike %s unavailable: %v", bikeNo, err)
		}
		if info.Status != 0 { // 0=可骑行，其余状态拒绝开单
			return nil, errors.BadRequest("bike %s is not idle (status=%d)", bikeNo, info.Status)
		}
		// 开锁位置必须在运营区内
		check, err := uc.bike.ValidateLocation(ctx, lat, lng)
		if err != nil {
			return nil, errors.Internal("validate location: %v", err)
		}
		if !check.InArea {
			return nil, errors.OutOfFence("当前位置不在运营区内，无法开锁")
		}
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
	// 通知 bike-service 进入骑行中状态
	if uc.bike != nil {
		if err := uc.bike.SetBikeStatus(ctx, bikeNo, 1); err != nil {
			uc.log.WithContext(ctx).Warnf("grpc set bike %s riding: %v", bikeNo, err)
		}
	}
	uc.log.WithContext(ctx).Infof("order created, id=%d user=%d bike=%s", o.ID, userID, bikeNo)
	return o, nil
}

// Get 查询订单（userID>0 时校验归属）
func (uc *OrderUseCase) Get(ctx context.Context, id int64, userID int64) (*Order, error) {
	o, err := uc.repo.FindByID(ctx, id)
	if err != nil {
		return nil, errors.OrderNotFound("order %d", id)
	}
	if userID > 0 && o.UserID != userID {
		return nil, errors.TokenInvalid("order %d not owned by user %d", id, userID)
	}
	return o, nil
}

// Finish 结束骑行：校验还车点、写终态并计费
func (uc *OrderUseCase) Finish(ctx context.Context, id int64, userID int64, lat, lng float64) (*Order, error) {
	o, err := uc.repo.FindByID(ctx, id)
	if err != nil {
		return nil, errors.OrderNotFound("order %d", id)
	}
	if userID > 0 && o.UserID != userID {
		return nil, errors.TokenInvalid("order %d not owned by user %d", id, userID)
	}
	if o.Status != OrderStatusRiding {
		return nil, errors.OrderStateInvalid("order %d not riding", id)
	}
	// 还车位置必须在还车点判定半径内（未配置 bike-service 时跳过）
	if uc.bike != nil {
		check, err := uc.bike.ValidateLocation(ctx, lat, lng)
		if err != nil {
			return nil, errors.Internal("validate location: %v", err)
		}
		if !check.Parkable {
			return nil, errors.OutOfFence("不在还车点范围内，距最近还车点「%s」约 %.0f 米，请挪车后重试",
				check.NearestName, check.NearestDistM)
		}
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
	o.PayStatus = OrderPayStatusUnpaid
	// 先向 payment-service 创建支付单（两段式模拟支付：mock 渠道建单为待支付，
	// 用户再经 /payments/{id}/mock/confirm 触发渠道回调），成功则把支付单 ID 落到订单上
	if uc.payment != nil && o.FeeCent > 0 {
		payID, _, err := uc.payment.CreatePayment(ctx, o.ID, o.UserID, "mock", o.FeeCent)
		if err != nil {
			uc.log.WithContext(ctx).Errorf("grpc create payment for order %d: %v", o.ID, err)
		} else {
			o.PaymentID = payID
			uc.log.WithContext(ctx).Infof("payment %d created(pending) for order %d (fee=%d)", payID, o.ID, o.FeeCent)
		}
	}
	if err := uc.repo.Update(ctx, o); err != nil {
		return nil, errors.Internal("finish order: %v", err)
	}
	// 跨服务收尾：通知 bike-service 车辆恢复可骑行（坐标回写还车点位置），弱依赖失败仅记日志
	if uc.bike != nil {
		if err := uc.bike.SetBikeStatusAt(ctx, o.BikeNo, 0, lat, lng); err != nil {
			uc.log.WithContext(ctx).Warnf("grpc set bike %s idle: %v", o.BikeNo, err)
		}
	}
	uc.log.WithContext(ctx).Infof("order finished, id=%d fee=%d payment_id=%d", o.ID, o.FeeCent, o.PaymentID)
	return o, nil
}

// ConfirmPaid 支付成功回调（payment-service 经 gRPC 调用）：回写订单支付状态。
// 幂等：订单已支付时直接返回当前订单；未找到订单返回错误，由支付侧记录日志补偿。
func (uc *OrderUseCase) ConfirmPaid(ctx context.Context, orderID, paymentID int64) (*Order, error) {
	o, err := uc.repo.FindByID(ctx, orderID)
	if err != nil {
		return nil, errors.OrderNotFound("order %d", orderID)
	}
	if o.PayStatus == OrderPayStatusPaid {
		uc.log.WithContext(ctx).Infof("order %d already paid (payment_id=%d), confirm idempotent", o.ID, o.PaymentID)
		return o, nil
	}
	o.PayStatus = OrderPayStatusPaid
	o.PaymentID = paymentID
	if err := uc.repo.Update(ctx, o); err != nil {
		return nil, errors.Internal("confirm order paid: %v", err)
	}
	uc.log.WithContext(ctx).Infof("order %d marked paid, payment_id=%d", orderID, paymentID)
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
