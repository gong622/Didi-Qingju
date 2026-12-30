// Package server 营销服务 HTTP / gRPC 服务器注册。
package server

import (
	"context"
	"time"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/go-kratos/kratos/v2/middleware"
	"github.com/go-kratos/kratos/v2/transport/grpc"
	"github.com/go-kratos/kratos/v2/transport/http"

	v1 "qingju-bike/api/activity/v1"
	"qingju-bike/app/activity-service/internal/conf"
	"qingju-bike/app/activity-service/internal/service"
	pkgauth "qingju-bike/pkg/auth"
	pkgmiddleware "qingju-bike/pkg/middleware"
)

// NewHTTPServer 创建 HTTP 服务器
func NewHTTPServer(c *conf.Server, authC *conf.Auth, svc *service.ActivityService, logger log.Logger) *http.Server {
	var opts []http.ServerOption
	if c.Http != nil {
		opts = append(opts, http.Address(c.Http.Addr))
		if c.Http.Timeout > 0 {
			opts = append(opts, http.Timeout(time.Duration(c.Http.Timeout)*time.Second))
		}
	}
	opts = append(opts, http.Middleware(chain(logger, authC)))

	srv := http.NewServer(opts...)
	v1.RegisterActivityServiceHTTPServer(srv, svc)

	route := srv.Route("/")
	route.GET("/healthz", func(ctx http.Context) error {
		return ctx.JSON(200, map[string]string{"status": "UP"})
	})

	// 进程内请求指标（仅内网服务端口，网关不转发 /metrics）
	route.GET("/metrics", func(ctx http.Context) error {
		return ctx.JSON(200, pkgmiddleware.MetricsSnapshot())
	})
	return srv
}

// NewGRPCServer 创建 gRPC 服务器
func NewGRPCServer(c *conf.Server, authC *conf.Auth, svc *service.ActivityService, logger log.Logger) *grpc.Server {
	var opts []grpc.ServerOption
	if c.Grpc != nil {
		opts = append(opts, grpc.Address(c.Grpc.Addr))
		if c.Grpc.Timeout > 0 {
			opts = append(opts, grpc.Timeout(time.Duration(c.Grpc.Timeout)*time.Second))
		}
	}
	opts = append(opts, grpc.Middleware(chain(logger, authC)))
	srv := grpc.NewServer(opts...)
	v1.RegisterActivityServiceServer(srv, svc)
	return srv
}

// chain 通用中间件 + JWT 鉴权（券列表允许未登录浏览，领取/创建需登录；服务间 gRPC 内网调用免鉴权）
func chain(logger log.Logger, authC *conf.Auth) middleware.Middleware {
	mws := pkgmiddleware.DefaultChain(logger)
	authOpts := pkgauth.Options{
		Secret:     authC.Secret,
		Issuer:     authC.Issuer,
		HeaderName: "Authorization",
	}
	if authC.ExpireSeconds > 0 {
		authOpts.Expire = time.Duration(authC.ExpireSeconds) * time.Second
	}
	skip := func(ctx context.Context, operation string) bool {
		switch operation {
		case "/activity.v1.ActivityService/ListCoupons",
			"/activity.v1.ActivityService/ListRideCardProducts":
			return true
		default:
			return false
		}
	}
	mws = append(mws, pkgauth.ServerMiddleware(authOpts,
		pkgauth.CombineSkip(skip, pkgauth.InternalGRPCSkipWithToken(authC.GetInternalToken()))))
	return middleware.Chain(mws...)
}
