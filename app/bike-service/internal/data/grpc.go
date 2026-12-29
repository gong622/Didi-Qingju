// gRPC 跨服务客户端实现：将 biz 层的 OrderClient 接口对接到 order-service。
// 地址来自配置 clients.order_addr；为空表示未启用该依赖（返回 nil，MQTT 守卫退化为本地规则）。
package data

import (
	"context"

	kratosgrpc "github.com/go-kratos/kratos/v2/transport/grpc"

	orderv1 "qingju-bike/api/order/v1"
	"qingju-bike/app/bike-service/internal/biz"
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

func (c *grpcOrderClient) HasActiveOrder(ctx context.Context, bikeNo string) (bool, error) {
	reply, err := c.client.HasActiveOrder(ctx, &orderv1.HasActiveOrderRequest{BikeNo: bikeNo})
	if err != nil {
		return false, err
	}
	return reply.Active, nil
}
