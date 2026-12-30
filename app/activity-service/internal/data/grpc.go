// gRPC 跨服务客户端实现：将 biz 层的 PaymentClient 接口对接到 payment-service。
// 地址来自配置 clients.payment_addr；为空表示未启用（返回 nil，购卡降级为报错提示）。
package data

import (
	"context"

	kratosgrpc "github.com/go-kratos/kratos/v2/transport/grpc"

	paymentv1 "qingju-bike/api/payment/v1"
	"qingju-bike/app/activity-service/internal/biz"
	"qingju-bike/pkg/grpcx"
)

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
