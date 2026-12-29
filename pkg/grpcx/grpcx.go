// Package grpcx 各服务 gRPC 客户端的通用 Dial 选项：出站超时兜底 + 连接级重试。
// 使用方：kratosgrpc.DialInsecure(ctx, append([]kratosgrpc.ClientOption{kratosgrpc.WithEndpoint(addr)}, grpcx.DialOptions()...)...)
package grpcx

import (
	"time"

	kratosgrpc "github.com/go-kratos/kratos/v2/transport/grpc"

	pkgmw "qingju-bike/pkg/middleware"
)

// 超时与重试默认值（单次出站调用 3s；Unavailable 重试 2 次）
const (
	DefaultTimeout = 3 * time.Second
	DefaultRetries = 2
)

// DialOptions 返回通用客户端选项；caller 可按需追加自定义选项。
func DialOptions() []kratosgrpc.ClientOption {
	return []kratosgrpc.ClientOption{
		kratosgrpc.WithMiddleware(
			pkgmw.ClientTimeout(DefaultTimeout),
			pkgmw.ClientRetry(DefaultRetries),
		),
	}
}
