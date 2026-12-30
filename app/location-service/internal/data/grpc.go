// gRPC 跨服务客户端实现：order-service 归属校验客户端。
// 地址来自配置 clients.order_addr；为空表示未启用（返回 nil，归属校验自动降级跳过）。
package data

import (
	"context"

	kratosgrpc "github.com/go-kratos/kratos/v2/transport/grpc"

	orderv1 "qingju-bike/api/order/v1"
	"qingju-bike/app/location-service/internal/biz"
	"qingju-bike/pkg/grpcx"
)

// NewOrderClient 连接 order-service gRPC；addr 为空返回 (nil, cleanup, nil)。
func NewOrderClient(ctx context.Context, addr string) (biz.OrderClient, func(), error) {
	if addr == "" {
		return nil, func() {}, nil
	}
	conn, err := kratosgrpc.DialInsecure(ctx, append([]kratosgrpc.ClientOption{kratosgrpc.WithEndpoint(addr)}, grpcx.DialOptions()...)...)
	if err != nil {
		return nil, func() {}, err
	}
	return &grpcOrderClient{client: orderv1.NewOrderServiceClient(conn)}, func() { _ = conn.Close() }, nil
}

type grpcOrderClient struct {
	client orderv1.OrderServiceClient
}

// GetOrder 查询订单归属（userID>0 时 order-service 侧自带归属校验，非本人订单返回错误）
func (c *grpcOrderClient) GetOrder(ctx context.Context, orderID, userID int64) (int64, error) {
	o, err := c.client.GetOrder(ctx, &orderv1.GetOrderRequest{OrderId: orderID, UserId: userID})
	if err != nil {
		return 0, err
	}
	return o.UserId, nil
}
