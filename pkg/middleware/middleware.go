// Package middleware 装配通用 server 中间件：日志、recover（kratos v2.9 已无独立 timeout 包，超时可经 selector/validate 扩展）。
package middleware

import (
	"github.com/go-kratos/kratos/v2/log"
	"github.com/go-kratos/kratos/v2/middleware"
	"github.com/go-kratos/kratos/v2/middleware/logging"
	"github.com/go-kratos/kratos/v2/middleware/recovery"
)

// DefaultChain 返回通用中间件链：recover → logging。
func DefaultChain(logger log.Logger) []middleware.Middleware {
	return []middleware.Middleware{
		recovery.Recovery(),
		logging.Server(logger),
	}
}
