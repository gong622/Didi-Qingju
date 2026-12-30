// Package grpcx 各服务 gRPC 客户端的通用 Dial 选项：出站超时兜底 + 连接级重试 + 服务间内部凭证。
// 使用方：kratosgrpc.DialInsecure(ctx, append([]kratosgrpc.ClientOption{kratosgrpc.WithEndpoint(addr)}, grpcx.DialOptions()...)...)
package grpcx

import (
	"sync"
	"time"

	kratosgrpc "github.com/go-kratos/kratos/v2/transport/grpc"

	pkgmw "qingju-bike/pkg/middleware"
)

// 超时与重试默认值（单次出站调用 3s；Unavailable 重试 2 次）
const (
	DefaultTimeout = 3 * time.Second
	DefaultRetries = 2
)

// internalToken 服务间内部凭证（进程级单次设置，main 在创建客户端前调用 SetInternalToken）
var internalToken struct {
	mu     sync.RWMutex
	token  string
	frozen bool
}

// SetInternalToken 设置服务间出站内部凭证；须在创建 gRPC 客户端前调用（仅首次生效）。
func SetInternalToken(token string) {
	internalToken.mu.Lock()
	defer internalToken.mu.Unlock()
	if internalToken.frozen {
		return
	}
	internalToken.token = token
	internalToken.frozen = true
}

// InternalToken 当前进程的服务间内部凭证
func InternalToken() string {
	internalToken.mu.RLock()
	defer internalToken.mu.RUnlock()
	return internalToken.token
}

// DialOptions 返回通用客户端选项；caller 可按需追加自定义选项。
func DialOptions() []kratosgrpc.ClientOption {
	return []kratosgrpc.ClientOption{
		kratosgrpc.WithMiddleware(
			pkgmw.ClientTimeout(DefaultTimeout),
			pkgmw.ClientRetry(DefaultRetries),
			pkgmw.ClientInternalToken(InternalToken()),
		),
	}
}
