// Package service 订单服务 gRPC/HTTP 接口实现。
package service

import (
	"context"

	common "qingju-bike/api/common/v1"
	v1 "qingju-bike/api/order/v1"
	"qingju-bike/app/order-service/internal/biz"
	pkgauth "qingju-bike/pkg/auth"
	"qingju-bike/pkg/errors"
)

// OrderService 订单服务实现
type OrderService struct {
	v1.UnimplementedOrderServiceServer

	uc *biz.OrderUseCase
}

// NewOrderService 构造订单服务
func NewOrderService(uc *biz.OrderUseCase) *OrderService {
	return &OrderService{uc: uc}
}

func toOrderPB(o *biz.Order) *v1.Order {
	return &v1.Order{
		OrderId:         o.ID,
		UserId:          o.UserID,
		BikeNo:          o.BikeNo,
		Status:          o.Status,
		StartLocation:   &common.GeoPoint{Latitude: o.StartLatitude, Longitude: o.StartLongitude},
		EndLocation:     &common.GeoPoint{Latitude: o.EndLatitude, Longitude: o.EndLongitude},
		StartTime:       o.StartTime.Unix(),
		EndTime:         o.EndTime.Unix(),
		DurationMinutes: o.DurationMinutes,
		FeeCent:         o.FeeCent,
		DiscountCent:    o.DiscountCent,
		UserCouponId:    o.UserCouponID,
		RideCardId:      o.RideCardID,
		HandlingFeeCent: o.HandlingFeeCent,
		PayAmountCent:   o.PayAmount(),
		PayStatus:       o.PayStatus,
		PaymentId:       o.PaymentID,
	}
}

// CreateOrder 创建订单（userID 取自 JWT，防越权）
func (s *OrderService) CreateOrder(ctx context.Context, req *v1.CreateOrderRequest) (*v1.Order, error) {
	o, err := s.uc.Create(ctx, pkgauth.UserID(ctx), req.BikeNo, req.Latitude, req.Longitude)
	if err != nil {
		return nil, err
	}
	return toOrderPB(o), nil
}

// GetOrder 查询订单（用户 ID 优先取 JWT，兼容内部 gRPC 调用传入）
func (s *OrderService) GetOrder(ctx context.Context, req *v1.GetOrderRequest) (*v1.Order, error) {
	userID := pkgauth.UserID(ctx)
	if userID == 0 {
		userID = req.UserId
	}
	o, err := s.uc.Get(ctx, req.OrderId, userID)
	if err != nil {
		return nil, err
	}
	return toOrderPB(o), nil
}

// FinishOrder 结束骑行（user_coupon_id>0 时用券结算抵扣）
func (s *OrderService) FinishOrder(ctx context.Context, req *v1.FinishOrderRequest) (*v1.Order, error) {
	o, err := s.uc.Finish(ctx, req.OrderId, pkgauth.UserID(ctx), req.Latitude, req.Longitude, req.UserCouponId, req.Force)
	if err != nil {
		return nil, err
	}
	return toOrderPB(o), nil
}

// ApplyRideCard 结算时应用骑行卡抵扣（用户在结算页自主选择）
func (s *OrderService) ApplyRideCard(ctx context.Context, req *v1.ApplyRideCardRequest) (*v1.Order, error) {
	o, err := s.uc.ApplyRideCard(ctx, req.OrderId, pkgauth.UserID(ctx))
	if err != nil {
		return nil, err
	}
	return toOrderPB(o), nil
}

// ConfirmOrderPaid 支付成功回调（payment-service 经 gRPC 调用，免 JWT）
func (s *OrderService) ConfirmOrderPaid(ctx context.Context, req *v1.ConfirmOrderPaidRequest) (*v1.Order, error) {
	o, err := s.uc.ConfirmPaid(ctx, req.OrderId, req.PaymentId)
	if err != nil {
		return nil, err
	}
	return toOrderPB(o), nil
}

// HasActiveOrder 查询车辆骑行中订单（bike-service MQTT 守卫经 gRPC 调用，免 JWT）
func (s *OrderService) HasActiveOrder(ctx context.Context, req *v1.HasActiveOrderRequest) (*v1.HasActiveOrderReply, error) {
	active, orderID, err := s.uc.HasActiveOrder(ctx, req.BikeNo)
	if err != nil {
		return nil, err
	}
	return &v1.HasActiveOrderReply{Active: active, OrderId: orderID}, nil
}

// EnsureOrderPayment 补建支付单（还车时建单失败的自愈入口，幂等）
func (s *OrderService) EnsureOrderPayment(ctx context.Context, req *v1.EnsureOrderPaymentRequest) (*v1.Order, error) {
	o, err := s.uc.EnsurePayment(ctx, req.OrderId, pkgauth.UserID(ctx))
	if err != nil {
		return nil, err
	}
	return toOrderPB(o), nil
}

// ListUserOrders 用户订单列表
func (s *OrderService) ListUserOrders(ctx context.Context, req *v1.ListUserOrdersRequest) (*v1.ListUserOrdersReply, error) {
	pageNum, pageSize := int32(1), int32(20)
	if req.Page != nil {
		if req.Page.PageNum > 0 {
			pageNum = req.Page.PageNum
		}
		if req.Page.PageSize > 0 {
			pageSize = req.Page.PageSize
		}
	}
	// 用户 ID 优先取 JWT，兼容内部 gRPC 调用传入（如 ai-service 工具查询）
	userID := pkgauth.UserID(ctx)
	if userID == 0 {
		userID = req.UserId
	}
	orders, total, err := s.uc.ListByUser(ctx, userID, int(pageNum), int(pageSize))
	if err != nil {
		return nil, err
	}
	list := make([]*v1.Order, 0, len(orders))
	for _, o := range orders {
		list = append(list, toOrderPB(o))
	}
	return &v1.ListUserOrdersReply{
		Orders: list,
		Page: &common.PageResponse{
			Total:    total,
			PageNum:  pageNum,
			PageSize: pageSize,
		},
	}, nil
}

// toConfigPB 运营配置转 PB
func toConfigPB(cfg *biz.OperationSettings) *v1.OrderConfig {
	return &v1.OrderConfig{
		HolidayDates:       cfg.HolidayDates,
		ForceReturnFeeCent: cfg.ForceReturnFeeCent,
		FeePlan:            toFeePlanPB(cfg.FeePlan),
	}
}

func toFeePlanPB(p biz.FeePlan) *v1.FeePlan {
	return &v1.FeePlan{
		WeekdayBaseFeeCent:  p.WeekdayBaseFeeCent,
		WeekdayCapCent:      p.WeekdayCapCent,
		HolidayBaseFeeCent:  p.HolidayBaseFeeCent,
		HolidayCapCent:      p.HolidayCapCent,
		BaseDurationMinutes: int32(p.BaseDurationMinute),
		UnitDurationMinutes: int32(p.UnitDurationMinute),
		UnitFeeCent:         p.UnitFeeCent,
		MinChargeCent:       p.MinChargeCent,
	}
}

// GetOrderConfig 查询运营配置（admin）
func (s *OrderService) GetOrderConfig(ctx context.Context, req *v1.GetOrderConfigRequest) (*v1.OrderConfig, error) {
	cfg, err := s.uc.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	return toConfigPB(cfg), nil
}

// SetHolidayDates 配置法定节假日（admin）
func (s *OrderService) SetHolidayDates(ctx context.Context, req *v1.SetHolidayDatesRequest) (*v1.OrderConfig, error) {
	cfg, err := s.uc.SetHolidayDates(ctx, req.Dates)
	if err != nil {
		return nil, err
	}
	return toConfigPB(cfg), nil
}

// SetForceReturnFee 配置强制还车挪车费（admin）
func (s *OrderService) SetForceReturnFee(ctx context.Context, req *v1.SetForceReturnFeeRequest) (*v1.OrderConfig, error) {
	cfg, err := s.uc.SetForceReturnFee(ctx, req.FeeCent)
	if err != nil {
		return nil, err
	}
	return toConfigPB(cfg), nil
}

// SetFeePlan 配置计费参数（admin）
func (s *OrderService) SetFeePlan(ctx context.Context, req *v1.SetFeePlanRequest) (*v1.OrderConfig, error) {
	if req.FeePlan == nil {
		return nil, errors.BadRequest("fee_plan is required")
	}
	plan := biz.FeePlan{
		WeekdayBaseFeeCent: req.FeePlan.WeekdayBaseFeeCent,
		WeekdayCapCent:     req.FeePlan.WeekdayCapCent,
		HolidayBaseFeeCent: req.FeePlan.HolidayBaseFeeCent,
		HolidayCapCent:     req.FeePlan.HolidayCapCent,
		BaseDurationMinute: int64(req.FeePlan.BaseDurationMinutes),
		UnitDurationMinute: int64(req.FeePlan.UnitDurationMinutes),
		UnitFeeCent:        req.FeePlan.UnitFeeCent,
		MinChargeCent:      req.FeePlan.MinChargeCent,
	}
	cfg, err := s.uc.SetFeePlan(ctx, plan)
	if err != nil {
		return nil, err
	}
	return toConfigPB(cfg), nil
}
