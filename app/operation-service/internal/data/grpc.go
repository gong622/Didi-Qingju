// gRPC 跨服务客户端实现：将 biz 层的 BikeStatusClient 接口对接到真实 bike-service。
// 地址来自配置 clients.bike_addr；为空表示未启用该依赖（返回 nil，业务层自动跳过联动）。
package data

import (
	"context"

	kratosgrpc "github.com/go-kratos/kratos/v2/transport/grpc"

	bikev1 "qingju-bike/api/bike/v1"
	"qingju-bike/app/operation-service/internal/biz"
	"qingju-bike/pkg/grpcx"
)

// NewBikeStatusClient 连接 bike-service gRPC；addr 为空返回 (nil, cleanup, nil)。
func NewBikeStatusClient(ctx context.Context, addr string) (biz.BikeStatusClient, func(), error) {
	if addr == "" {
		return nil, func() {}, nil
	}
	conn, err := kratosgrpc.DialInsecure(ctx, append([]kratosgrpc.ClientOption{kratosgrpc.WithEndpoint(addr)}, grpcx.DialOptions()...)...)
	if err != nil {
		return nil, func() {}, err
	}
	return &grpcBikeStatusClient{client: bikev1.NewBikeServiceClient(conn)}, func() { _ = conn.Close() }, nil
}

type grpcBikeStatusClient struct {
	client bikev1.BikeServiceClient
}

func (c *grpcBikeStatusClient) ReportBikeStatus(ctx context.Context, bikeNo string, status int32) error {
	_, err := c.client.ReportBikeStatus(ctx, &bikev1.ReportBikeStatusRequest{
		BikeNo: bikeNo,
		Status: status,
	})
	return err
}
