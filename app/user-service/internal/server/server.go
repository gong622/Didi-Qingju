// Package server 服务初始化：HTTP / gRPC 服务器与中间件注册。
package server

import (
	"context"
	"time"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/go-kratos/kratos/v2/middleware"
	"github.com/go-kratos/kratos/v2/transport/grpc"
	"github.com/go-kratos/kratos/v2/transport/http"

	v1 "qingju-bike/api/user/v1"
	"qingju-bike/app/user-service/internal/conf"
	"qingju-bike/app/user-service/internal/service"
	pkgauth "qingju-bike/pkg/auth"
	pkgmiddleware "qingju-bike/pkg/middleware"
)

// NewHTTPServer 创建 HTTP 服务器
func NewHTTPServer(c *conf.Server, authC *conf.Auth, as *service.AuthService, us *service.UserService, logger log.Logger) *http.Server {
	var opts []http.ServerOption
	if c.Http != nil {
		opts = append(opts, http.Address(c.Http.Addr))
		if c.Http.Timeout > 0 {
			opts = append(opts, http.Timeout(time.Duration(c.Http.Timeout)*time.Second))
		}
	}
	opts = append(opts, http.Middleware(chain(logger, authC)))

	srv := http.NewServer(opts...)
	v1.RegisterAuthServiceHTTPServer(srv, as)
	v1.RegisterUserServiceHTTPServer(srv, us)

	// 健康检查（供 k8s probe / compose healthcheck 使用）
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

// NewGRPCServer 创建 gRPC 服务器（kratos 内置 health service）
func NewGRPCServer(c *conf.Server, authC *conf.Auth, as *service.AuthService, us *service.UserService, logger log.Logger) *grpc.Server {
	var opts []grpc.ServerOption
	if c.Grpc != nil {
		opts = append(opts, grpc.Address(c.Grpc.Addr))
		if c.Grpc.Timeout > 0 {
			opts = append(opts, grpc.Timeout(time.Duration(c.Grpc.Timeout)*time.Second))
		}
	}
	opts = append(opts, grpc.Middleware(chain(logger, authC)))
	srv := grpc.NewServer(opts...)
	v1.RegisterAuthServiceServer(srv, as)
	v1.RegisterUserServiceServer(srv, us)
	return srv
}

// chain 组装中间件：通用链 + 鉴权（登录/注册接口跳过）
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
		case "/user.v1.AuthService/Register", "/user.v1.AuthService/Login", "/user.v1.AuthService/WxLogin":
			return true
		default:
			return false
		}
	}
	mws = append(mws, pkgauth.ServerMiddleware(authOpts, skip))
	return middleware.Chain(mws...)
}
