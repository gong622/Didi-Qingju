// gRPC 跨服务客户端实现：将 biz 层的 BikeClient / PaymentClient / ActivityClient 接口对接到真实 gRPC 服务。
// 地址来自配置 clients.*；为空表示未启用该依赖（返回 nil，业务层自动跳过跨服务调用）。
package data

import (
	"context"

	kratosgrpc "github.com/go-kratos/kratos/v2/transport/grpc"

	activityv1 "qingju-bike/api/activity/v1"
	bikev1 "qingju-bike/api/bike/v1"
	paymentv1 "qingju-bike/api/payment/v1"
	"qingju-bike/app/order-service/internal/biz"
	"qingju-bike/pkg/grpcx"
)

// NewBikeClient 连接 bike-service gRPC；addr 为空返回 (nil, cleanup, nil)。
func NewBikeClient(ctx context.Context, addr string) (biz.BikeClient, func(), error) {
	if addr == "" {
		return nil, func() {}, nil
	}
	conn, err := kratosgrpc.DialInsecure(ctx, append([]kratosgrpc.ClientOption{kratosgrpc.WithEndpoint(addr)}, grpcx.DialOptions()...)...)
	if err != nil {
		return nil, func() {}, err
	}
	return &grpcBikeClient{client: bikev1.NewBikeServiceClient(conn)}, func() { _ = conn.Close() }, nil
}

type grpcBikeClient struct {
	client bikev1.BikeServiceClient
}

func (c *grpcBikeClient) GetBike(ctx context.Context, bikeNo string) (*biz.BikeInfo, error) {
	b, err := c.client.GetBike(ctx, &bikev1.GetBikeRequest{BikeNo: bikeNo})
	if err != nil {
		return nil, err
	}
	return &biz.BikeInfo{
		BikeNo:    b.BikeNo,
		Status:    b.Status,
		Latitude:  b.Latitude,
		Longitude: b.Longitude,
	}, nil
}

func (c *grpcBikeClient) TryLockBike(ctx context.Context, bikeNo string, fromStatus, toStatus int32) (bool, error) {
	reply, err := c.client.TryLockBike(ctx, &bikev1.TryLockBikeRequest{
		BikeNo:     bikeNo,
		FromStatus: fromStatus,
		ToStatus:   toStatus,
	})
	if err != nil {
		return false, err
	}
	return reply.Locked, nil
}

func (c *grpcBikeClient) SetBikeStatus(ctx context.Context, bikeNo string, status int32) error {
	_, err := c.client.ReportBikeStatus(ctx, &bikev1.ReportBikeStatusRequest{
		BikeNo: bikeNo,
		Status: status,
	})
	return err
}

func (c *grpcBikeClient) SetBikeStatusAt(ctx context.Context, bikeNo string, status int32, lat, lng float64) error {
	_, err := c.client.ReportBikeStatus(ctx, &bikev1.ReportBikeStatusRequest{
		BikeNo:    bikeNo,
		Status:    status,
		Latitude:  lat,
		Longitude: lng,
	})
	return err
}

func (c *grpcBikeClient) ValidateLocation(ctx context.Context, lat, lng float64) (*biz.LocationCheck, error) {
	reply, err := c.client.ValidateLocation(ctx, &bikev1.ValidateLocationRequest{
		Latitude:  lat,
		Longitude: lng,
	})
	if err != nil {
		return nil, err
	}
	return &biz.LocationCheck{
		InArea:       reply.InArea,
		Parkable:     reply.Parkable,
		NearestName:  reply.NearestPointName,
		NearestDistM: reply.NearestDistM,
	}, nil
}

// NewPaymentClient 连接 payment-service gRPC；addr 为空返回 (nil, cleanup, nil)。
func NewPaymentClient(ctx context.Context, addr string) (biz.PaymentClient, func(), error) {
	if addr == "" {
		return nil, func() {}, nil
	}
	conn, err := kratosgrpc.DialInsecure(ctx, append([]kratosgrpc.ClientOption{kratosgrpc.WithEndpoint(addr)}, grpcx.DialOptions()...)...)
	if err != nil {
		return nil, func() {}, err
	}
	return &grpcPaymentClient{client: paymentv1.NewPaymentServiceClient(conn)}, func() { _ = conn.Close() }, nil
}

type grpcPaymentClient struct {
	client paymentv1.PaymentServiceClient
}

func (c *grpcPaymentClient) CreatePayment(ctx context.Context, orderID, userID int64, channel, bizType string, amountCent int64) (int64, string, error) {
	reply, err := c.client.CreatePayment(ctx, &paymentv1.CreatePaymentRequest{
		OrderId:    orderID,
		UserId:     userID,
		Channel:    channel,
		BizType:    bizType,
		AmountCent: amountCent,
	})
	if err != nil {
		return 0, "", err
	}
	return reply.PaymentId, reply.PayParams, nil
}

func (c *grpcPaymentClient) ClosePayment(ctx context.Context, paymentID int64, reason string) error {
	_, err := c.client.ClosePayment(ctx, &paymentv1.ClosePaymentRequest{
		PaymentId: paymentID,
		Reason:    reason,
	})
	return err
}

// QueryDeposit 查询用户押金是否在存（开锁建单前置强校验）
func (c *grpcPaymentClient) QueryDeposit(ctx context.Context, userID int64) (bool, error) {
	reply, err := c.client.QueryDeposit(ctx, &paymentv1.QueryDepositRequest{UserId: userID})
	if err != nil {
		return false, err
	}
	return reply.Status == "HELD", nil
}

// ReleaseDeposit 退还用户押金（订单正常结算后调用）
func (c *grpcPaymentClient) ReleaseDeposit(ctx context.Context, userID int64, reason string) error {
	_, err := c.client.ReleaseDeposit(ctx, &paymentv1.ReleaseDepositRequest{
		UserId: userID,
		Reason: reason,
	})
	return err
}

// NewActivityClient 连接 activity-service gRPC；addr 为空返回 (nil, cleanup, nil)。
func NewActivityClient(ctx context.Context, addr string) (biz.ActivityClient, func(), error) {
	if addr == "" {
		return nil, func() {}, nil
	}
	conn, err := kratosgrpc.DialInsecure(ctx, append([]kratosgrpc.ClientOption{kratosgrpc.WithEndpoint(addr)}, grpcx.DialOptions()...)...)
	if err != nil {
		return nil, func() {}, err
	}
	return &grpcActivityClient{client: activityv1.NewActivityServiceClient(conn)}, func() { _ = conn.Close() }, nil
}

type grpcActivityClient struct {
	client activityv1.ActivityServiceClient
}

func (c *grpcActivityClient) UseCoupon(ctx context.Context, userCouponID, userID, orderAmountCent int64) (*biz.CouponInfo, error) {
	reply, err := c.client.UseCoupon(ctx, &activityv1.UseCouponRequest{
		UserCouponId:    userCouponID,
		UserId:          userID,
		OrderAmountCent: orderAmountCent,
	})
	if err != nil {
		return nil, err
	}
	return &biz.CouponInfo{
		CouponID:      reply.Coupon.CouponId,
		Title:         reply.Coupon.Title,
		AmountCent:    reply.Coupon.AmountCent,
		ThresholdCent: reply.Coupon.ThresholdCent,
	}, nil
}

func (c *grpcActivityClient) ApplyRideCardBenefit(ctx context.Context, userID, orderID, minutes, feeCent int64, feeParams *biz.RideFeeParams) (*biz.CardBenefit, error) {
	req := &activityv1.ApplyRideCardBenefitRequest{
		UserId:  userID,
		OrderId: orderID,
		Minutes: minutes,
		FeeCent: feeCent,
	}
	if feeParams != nil {
		req.FeeParams = &activityv1.RideFeeParams{
			BaseFeeCent:         feeParams.BaseFeeCent,
			CapCent:             feeParams.CapCent,
			BaseDurationMinutes: int32(feeParams.BaseDurationMinute),
			UnitDurationMinutes: int32(feeParams.UnitDurationMinute),
			UnitFeeCent:         feeParams.UnitFeeCent,
		}
	}
	reply, err := c.client.ApplyRideCardBenefit(ctx, req)
	if err != nil {
		return nil, err
	}
	return &biz.CardBenefit{
		Applied:        reply.Applied,
		UserRideCardID: reply.UserRideCardId,
		CardTitle:      reply.CardTitle,
		DiscountCent:   reply.DiscountCent,
	}, nil
}
