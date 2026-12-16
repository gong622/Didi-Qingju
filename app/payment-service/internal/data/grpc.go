// gRPC 跨服务客户端实现：将 biz 层 OrderClient 接口对接到 order-service。
// 地址来自配置 clients.order_addr；为空表示未启用（返回 nil，支付回调降级为仅记日志）。
package data

import (
	"context"

	kratosgrpc "github.com/go-kratos/kratos/v2/transport/grpc"

	orderv1 "qingju-bike/api/order/v1"
	"qingju-bike/app/payment-service/internal/biz"
)

// NewOrderClient 连接 order-service gRPC；addr 为空返回 (nil, cleanup, nil)。
func NewOrderClient(ctx context.Context, addr string) (biz.OrderClient, func(), error) {
	if addr == "" {
		return nil, func() {}, nil
	}
	conn, err := kratosgrpc.DialInsecure(ctx, kratosgrpc.WithEndpoint(addr))
	if err != nil {
		return nil, func() {}, err
	}
	return &grpcOrderClient{client: orderv1.NewOrderServiceClient(conn)}, func() { _ = conn.Close() }, nil
}

type grpcOrderClient struct {
	client orderv1.OrderServiceClient
}

func (c *grpcOrderClient) ConfirmOrderPaid(ctx context.Context, orderID, paymentID int64) error {
	_, err := c.client.ConfirmOrderPaid(ctx, &orderv1.ConfirmOrderPaidRequest{
		OrderId:   orderID,
		PaymentId: paymentID,
	})
	return err
}
