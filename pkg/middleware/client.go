// 客户端出站中间件：超时兜底 + 连接级失败重试 + 服务间内部凭证注入。
package middleware

import (
	"context"
	stderrors "errors"
	"time"

	kratoserr "github.com/go-kratos/kratos/v2/errors"
	"github.com/go-kratos/kratos/v2/middleware"
	"github.com/go-kratos/kratos/v2/transport"

	pkgauth "qingju-bike/pkg/auth"
)

// ClientTimeout 出站调用超时兜底：ctx 尚无 deadline 时注入默认超时，
// 防止下游抖动经无限等待传染整条上游链路（已有 deadline 的调用不覆盖）。
func ClientTimeout(timeout time.Duration) middleware.Middleware {
	return func(handler middleware.Handler) middleware.Handler {
		return func(ctx context.Context, req interface{}) (interface{}, error) {
			if _, ok := ctx.Deadline(); !ok {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, timeout)
				defer cancel()
			}
			return handler(ctx, req)
		}
	}
}

// ClientRetry 连接级失败重试：仅对 Unavailable（连接未建立，请求必然未达对端）按固定次数
// 指数退避重试；业务错误与超时不重试（写操作不可盲目重放）。
func ClientRetry(retries int) middleware.Middleware {
	return func(handler middleware.Handler) middleware.Handler {
		return func(ctx context.Context, req interface{}) (interface{}, error) {
			var reply interface{}
			var err error
			backoff := 100 * time.Millisecond
			for i := 0; i <= retries; i++ {
				reply, err = handler(ctx, req)
				if err == nil || !isUnavailable(err) {
					return reply, err
				}
				if i < retries {
					select {
					case <-time.After(backoff):
					case <-ctx.Done():
						return reply, ctx.Err()
					}
					backoff *= 2
				}
			}
			return reply, err
		}
	}
}

// isUnavailable 仅连接不可用（503 Unavailable / 网络级连接失败）可安全重试
func isUnavailable(err error) bool {
	if stderrors.Is(err, context.DeadlineExceeded) || stderrors.Is(err, context.Canceled) {
		return false
	}
	return kratoserr.FromError(err).Code == 503
}

// ClientInternalToken 服务间 gRPC 出站注入内部凭证 metadata：
// token 非空时每个出站请求附带 x-internal-token，与对端 InternalGRPCSkipWithToken 配对校验。
func ClientInternalToken(token string) middleware.Middleware {
	return func(handler middleware.Handler) middleware.Handler {
		return func(ctx context.Context, req interface{}) (interface{}, error) {
			if token != "" {
				if tr, ok := transport.FromClientContext(ctx); ok {
					tr.RequestHeader().Set(pkgauth.MetadataInternalToken, token)
				}
			}
			return handler(ctx, req)
		}
	}
}
