// gRPC 跨服务客户端实现：将 biz 层的 Order/Payment/Bike/Activity/OperationClient 接口对接到真实 gRPC 服务。
// 地址来自配置 clients.*；为空表示未启用该依赖（返回 nil，对应工具自动降级）。
package data

import (
	"context"
	"time"

	kratosgrpc "github.com/go-kratos/kratos/v2/transport/grpc"
	"google.golang.org/grpc"

	activityv1 "qingju-bike/api/activity/v1"
	common "qingju-bike/api/common/v1"
	bikev1 "qingju-bike/api/bike/v1"
	orderv1 "qingju-bike/api/order/v1"
	operationv1 "qingju-bike/api/operation/v1"
	paymentv1 "qingju-bike/api/payment/v1"
	"qingju-bike/app/ai-service/internal/biz"
	"qingju-bike/pkg/grpcx"
)

// dial 通用建连；addr 为空返回 (nil, cleanup, nil)
func dial(ctx context.Context, addr string) (*grpc.ClientConn, func(), error) {
	if addr == "" {
		return nil, func() {}, nil
	}
	conn, err := kratosgrpc.DialInsecure(ctx, append([]kratosgrpc.ClientOption{kratosgrpc.WithEndpoint(addr)}, grpcx.DialOptions()...)...)
	if err != nil {
		return nil, func() {}, err
	}
	return conn, func() { _ = conn.Close() }, nil
}

// NewOrderClient 连接 order-service gRPC
func NewOrderClient(ctx context.Context, addr string) (biz.OrderClient, func(), error) {
	conn, cleanup, err := dial(ctx, addr)
	if err != nil || conn == nil {
		return nil, cleanup, err
	}
	return &grpcOrderClient{client: orderv1.NewOrderServiceClient(conn)}, cleanup, nil
}

// NewPaymentClient 连接 payment-service gRPC
func NewPaymentClient(ctx context.Context, addr string) (biz.PaymentClient, func(), error) {
	conn, cleanup, err := dial(ctx, addr)
	if err != nil || conn == nil {
		return nil, cleanup, err
	}
	return &grpcPaymentClient{client: paymentv1.NewPaymentServiceClient(conn)}, cleanup, nil
}

// NewBikeClient 连接 bike-service gRPC
func NewBikeClient(ctx context.Context, addr string) (biz.BikeClient, func(), error) {
	conn, cleanup, err := dial(ctx, addr)
	if err != nil || conn == nil {
		return nil, cleanup, err
	}
	return &grpcBikeClient{client: bikev1.NewBikeServiceClient(conn)}, cleanup, nil
}

// NewActivityClient 连接 activity-service gRPC
func NewActivityClient(ctx context.Context, addr string) (biz.ActivityClient, func(), error) {
	conn, cleanup, err := dial(ctx, addr)
	if err != nil || conn == nil {
		return nil, cleanup, err
	}
	return &grpcActivityClient{client: activityv1.NewActivityServiceClient(conn)}, cleanup, nil
}

// NewOperationClient 连接 operation-service gRPC
func NewOperationClient(ctx context.Context, addr string) (biz.OperationClient, func(), error) {
	conn, cleanup, err := dial(ctx, addr)
	if err != nil || conn == nil {
		return nil, cleanup, err
	}
	return &grpcOperationClient{client: operationv1.NewOperationServiceClient(conn)}, cleanup, nil
}

// --- order-service ---

type grpcOrderClient struct {
	client orderv1.OrderServiceClient
}

func (c *grpcOrderClient) ListUserOrders(ctx context.Context, userID int64, limit int) ([]*biz.OrderSummary, error) {
	reply, err := c.client.ListUserOrders(ctx, &orderv1.ListUserOrdersRequest{
		UserId: userID,
		Page:   &common.PageRequest{PageNum: 1, PageSize: int32(limit)},
	})
	if err != nil {
		return nil, err
	}
	out := make([]*biz.OrderSummary, 0, len(reply.Orders))
	for _, o := range reply.Orders {
		out = append(out, orderSummaryFromPB(o))
	}
	return out, nil
}

func (c *grpcOrderClient) GetOrder(ctx context.Context, orderID, userID int64) (*biz.OrderSummary, error) {
	o, err := c.client.GetOrder(ctx, &orderv1.GetOrderRequest{OrderId: orderID, UserId: userID})
	if err != nil {
		return nil, err
	}
	return orderSummaryFromPB(o), nil
}

func (c *grpcOrderClient) GetOrderConfig(ctx context.Context) (*biz.OrderConfigInfo, error) {
	cfg, err := c.client.GetOrderConfig(ctx, &orderv1.GetOrderConfigRequest{})
	if err != nil {
		return nil, err
	}
	return &biz.OrderConfigInfo{HolidayDates: cfg.HolidayDates, ForceReturnFeeCent: cfg.ForceReturnFeeCent}, nil
}

// orderSummaryFromPB 订单 PB → 摘要（金额字段直传，pay_amount 由服务端已算好则用实付）
func orderSummaryFromPB(o *orderv1.Order) *biz.OrderSummary {
	s := &biz.OrderSummary{
		OrderID: o.OrderId, BikeNo: o.BikeNo, Status: o.Status,
		DurationMinutes: o.DurationMinutes, FeeCent: o.FeeCent, DiscountCent: o.DiscountCent,
		PayAmountCent: o.PayAmountCent, PayStatus: o.PayStatus,
		StartTime: time.Unix(o.StartTime, 0),
	}
	if o.EndTime > 0 {
		s.EndTime = time.Unix(o.EndTime, 0)
	}
	return s
}

// --- payment-service ---

type grpcPaymentClient struct {
	client paymentv1.PaymentServiceClient
}

func (c *grpcPaymentClient) QueryPayment(ctx context.Context, paymentID int64) (*biz.PaymentInfo, error) {
	p, err := c.client.QueryPayment(ctx, &paymentv1.QueryPaymentRequest{PaymentId: paymentID})
	if err != nil {
		return nil, err
	}
	info := &biz.PaymentInfo{
		PaymentID: p.PaymentId, OrderID: p.OrderId, UserID: p.UserId,
		Channel: p.Channel, AmountCent: p.AmountCent, Status: p.Status, BizType: p.BizType,
		CreatedAt: time.Unix(p.CreatedAt, 0),
	}
	if p.PaidAt > 0 {
		info.PaidAt = time.Unix(p.PaidAt, 0)
	}
	return info, nil
}

// --- bike-service ---

type grpcBikeClient struct {
	client bikev1.BikeServiceClient
}

func (c *grpcBikeClient) NearbyBikes(ctx context.Context, lat, lng, radiusKM float64, limit int) ([]*biz.NearbyBikeInfo, error) {
	req := &bikev1.GetNearbyBikesRequest{Latitude: lat, Longitude: lng, Limit: int32(limit)}
	if radiusKM > 0 {
		req.RadiusKm = radiusKM
	}
	reply, err := c.client.GetNearbyBikes(ctx, req)
	if err != nil {
		return nil, err
	}
	out := make([]*biz.NearbyBikeInfo, 0, len(reply.Bikes))
	for _, b := range reply.Bikes {
		out = append(out, &biz.NearbyBikeInfo{BikeNo: b.BikeNo, DistanceKM: b.DistanceKm, Latitude: b.Latitude, Longitude: b.Longitude})
	}
	return out, nil
}

func (c *grpcBikeClient) ParkPoints(ctx context.Context) ([]*biz.ParkPointInfo, error) {
	reply, err := c.client.ListParkPoints(ctx, &bikev1.ListParkPointsRequest{})
	if err != nil {
		return nil, err
	}
	out := make([]*biz.ParkPointInfo, 0, len(reply.Points))
	for _, p := range reply.Points {
		out = append(out, &biz.ParkPointInfo{ID: p.Id, Name: p.Name, Latitude: p.Latitude, Longitude: p.Longitude, RadiusM: p.RadiusM, Status: p.Status})
	}
	return out, nil
}

// --- activity-service ---

type grpcActivityClient struct {
	client activityv1.ActivityServiceClient
}

func (c *grpcActivityClient) UserCoupons(ctx context.Context, userID int64) ([]*biz.UserCouponInfo, error) {
	reply, err := c.client.ListUserCoupons(ctx, &activityv1.ListUserCouponsRequest{
		UserId: userID,
		Page:   &common.PageRequest{PageNum: 1, PageSize: 50},
	})
	if err != nil {
		return nil, err
	}
	out := make([]*biz.UserCouponInfo, 0, len(reply.Coupons))
	for _, uc := range reply.Coupons {
		info := &biz.UserCouponInfo{UserCouponID: uc.UserCouponId, CouponID: uc.CouponId, Status: uc.Status}
		if uc.ExpireAt > 0 {
			info.ExpireAt = time.Unix(uc.ExpireAt, 0)
		}
		out = append(out, info)
	}
	return out, nil
}

func (c *grpcActivityClient) CouponTemplates(ctx context.Context) ([]*biz.CouponTemplate, error) {
	reply, err := c.client.ListCoupons(ctx, &activityv1.ListCouponsRequest{
		Page: &common.PageRequest{PageNum: 1, PageSize: 50},
	})
	if err != nil {
		return nil, err
	}
	out := make([]*biz.CouponTemplate, 0, len(reply.Coupons))
	for _, cp := range reply.Coupons {
		out = append(out, &biz.CouponTemplate{CouponID: cp.CouponId, Title: cp.Title, AmountCent: cp.AmountCent, ThresholdCent: cp.ThresholdCent})
	}
	return out, nil
}

func (c *grpcActivityClient) RideCardProducts(ctx context.Context) ([]*biz.RideCardProductInfo, error) {
	reply, err := c.client.ListRideCardProducts(ctx, &activityv1.ListRideCardProductsRequest{})
	if err != nil {
		return nil, err
	}
	out := make([]*biz.RideCardProductInfo, 0, len(reply.Products))
	for _, p := range reply.Products {
		out = append(out, &biz.RideCardProductInfo{
			ProductID: p.ProductId, Code: p.Code, Title: p.Title,
			PriceCent: p.PriceCent, OriginalPriceCent: p.OriginalPriceCent,
			ValidDays: p.ValidDays, RideCount: p.RideCount, FreeMinutes: p.FreeMinutes,
			OvertimeDiscountPct: p.OvertimeDiscountPct, Description: p.Description, Tag: p.Tag,
		})
	}
	return out, nil
}

// --- operation-service ---

type grpcOperationClient struct {
	client operationv1.OperationServiceClient
}

func (c *grpcOperationClient) CreateWorkOrder(ctx context.Context, userID int64, bikeNo, description string) (int64, error) {
	reply, err := c.client.CreateWorkOrder(ctx, &operationv1.CreateWorkOrderRequest{
		BikeNo: bikeNo, Type: 0, ReporterId: userID, Description: description,
	})
	if err != nil {
		return 0, err
	}
	return reply.WorkOrderId, nil
}
