// Package server 车辆服务 HTTP / gRPC 服务器注册。
package server

import (
	"context"
	"time"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/go-kratos/kratos/v2/middleware"
	"github.com/go-kratos/kratos/v2/transport/grpc"
	"github.com/go-kratos/kratos/v2/transport/http"

	v1 "qingju-bike/api/bike/v1"
	"qingju-bike/app/bike-service/internal/conf"
	"qingju-bike/app/bike-service/internal/service"
	pkgauth "qingju-bike/pkg/auth"
	pkgmiddleware "qingju-bike/pkg/middleware"
)

// NewHTTPServer 创建 HTTP 服务器
func NewHTTPServer(c *conf.Server, authC *conf.Auth, svc *service.BikeService, logger log.Logger) *http.Server {
	var opts []http.ServerOption
	if c.Http != nil {
		opts = append(opts, http.Address(c.Http.Addr))
		if c.Http.Timeout > 0 {
			opts = append(opts, http.Timeout(time.Duration(c.Http.Timeout)*time.Second))
		}
	}
	opts = append(opts, http.Middleware(chain(logger, authC)))

	srv := http.NewServer(opts...)
	v1.RegisterBikeServiceHTTPServer(srv, svc)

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
func NewGRPCServer(c *conf.Server, authC *conf.Auth, svc *service.BikeService, logger log.Logger) *grpc.Server {
	var opts []grpc.ServerOption
	if c.Grpc != nil {
		opts = append(opts, grpc.Address(c.Grpc.Addr))
		if c.Grpc.Timeout > 0 {
			opts = append(opts, grpc.Timeout(time.Duration(c.Grpc.Timeout)*time.Second))
		}
	}
	opts = append(opts, grpc.Middleware(chain(logger, authC)))
	srv := grpc.NewServer(opts...)
	v1.RegisterBikeServiceServer(srv, svc)
	return srv
}

// publicOperations 未登录可访问的公开接口：运营区围栏与还车点为静态运营配置，
// 登录前也需要在首页地图展示运营范围。
// kratos HTTP 的 operation 是路径模板，gRPC 是完整方法名，两套都登记。
var publicOperations = map[string]bool{
	"/api/v1/operation/fences":      true,
	"/api/v1/operation/park-points": true,
	// 附近车辆同属公开数据：登录前首页需展示可骑车辆，扫码开锁才要求登录
	"/api/v1/bikes/nearby":                         true,
	"/api.bike.v1.BikeService/GetNearbyBikes":      true,
	"/bike.v1.BikeService/GetNearbyBikes":          true,
	"/api.bike.v1.BikeService/ListOperationFences": true,
	"/api.bike.v1.BikeService/ListParkPoints":      true,
	"/bike.v1.BikeService/ListOperationFences":     true,
	"/bike.v1.BikeService/ListParkPoints":          true,
}

// chain 通用中间件 + JWT 鉴权（公开接口白名单 + 服务间 gRPC 免鉴权）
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
	mws = append(mws, pkgauth.ServerMiddleware(authOpts,
		pkgauth.CombineSkip(pkgauth.InternalGRPCSkipWithToken(authC.GetInternalToken()), func(ctx context.Context, operation string) bool {
			return publicOperations[operation]
		})))
	return middleware.Chain(mws...)
}
