package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/go-kratos/kratos/v2"
	"github.com/go-kratos/kratos/v2/config"
	"github.com/go-kratos/kratos/v2/log"
	"qingju-bike/pkg/configx"
	"qingju-bike/pkg/grpcx"

	"qingju-bike/app/payment-service/internal/biz"
	"qingju-bike/app/payment-service/internal/conf"
	"qingju-bike/app/payment-service/internal/data"
	"qingju-bike/app/payment-service/internal/server"
	"qingju-bike/app/payment-service/internal/service"
	"qingju-bike/pkg/httpjson"
)

var flagconf string

func init() {
	flag.StringVar(&flagconf, "conf", "../../configs", "config path, eg: -conf ../../configs")
}

// loadConfig 加载基础配置并按 APP_ENV 叠加增量覆盖
func loadConfig() (*conf.Bootstrap, error) {
	env := strings.ToLower(os.Getenv("APP_ENV"))
	if env == "" {
		env = "dev"
	}
	sources := []config.Source{configx.NewFileSource(flagconf + "/config.yaml")}
	overlay := fmt.Sprintf("%s/config.%s.yaml", flagconf, env)
	if _, err := os.Stat(overlay); err == nil {
		sources = append(sources, configx.NewFileSource(overlay))
	}
	c := config.New(config.WithSource(sources...))
	defer func() { _ = c.Close() }()
	if err := c.Load(); err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}
	bc := &conf.Bootstrap{}
	if err := c.Scan(bc); err != nil {
		return nil, fmt.Errorf("scan config: %w", err)
	}
	if err := configx.ValidateProdSecret(bc.Auth.Secret); err != nil {
		return nil, err
	}
	return bc, nil
}

// wechatConfig 从启动配置抽取微信支付渠道参数（未配置时适配器快速失败，不影响 mock 渠道）
func wechatConfig(bc *conf.Bootstrap) *data.WechatConfig {
	if bc == nil || bc.Payment == nil || bc.Payment.Wechat == nil {
		return &data.WechatConfig{}
	}
	w := bc.Payment.Wechat
	return &data.WechatConfig{
		AppID:     w.AppId,
		MchID:     w.MchId,
		APIV3Key:  w.ApiV3Key,
		NotifyURL: w.NotifyUrl,
		BaseURL:   w.BaseUrl,
	}
}

func main() {
	httpjson.EnableProtoNames() // HTTP JSON 输出统一为 proto 原生 snake_case 字段名
	flag.Parse()

	logger := log.With(log.NewStdLogger(os.Stdout),
		"ts", log.DefaultTimestamp,
		"caller", log.DefaultCaller,
		"service.name", "payment-service",
	)

	bc, err := loadConfig()
	if err != nil {
		panic(err)
	}

	// 服务间 gRPC 内部凭证：须在创建任何 gRPC 客户端前设置（仅首次生效）
	grpcx.SetInternalToken(bc.Auth.GetInternalToken())

	dataLayer, cleanup, err := data.NewData(bc.Data, logger)
	if err != nil {
		panic(err)
	}
	defer cleanup()

	// 服务间 gRPC 依赖：支付成功按业务类型回调 order-service / activity-service（地址为空时降级为仅记日志）
	ctx := context.Background()
	var orderAddr, activityAddr string
	if bc.Clients != nil {
		orderAddr = bc.Clients.OrderAddr
		activityAddr = bc.Clients.ActivityAddr
	}
	orderClient, orderCleanup, err := data.NewOrderClient(ctx, orderAddr)
	if err != nil {
		panic(err)
	}
	defer orderCleanup()
	activityClient, activityCleanup, err := data.NewActivityClient(ctx, activityAddr)
	if err != nil {
		panic(err)
	}
	defer activityCleanup()

	useCase := biz.NewPaymentUseCase(data.NewPaymentRepo(dataLayer), orderClient, activityClient, logger,
		data.NewMockProvider(), data.NewWechatProvider(wechatConfig(bc)))
	svc := service.NewPaymentService(useCase)

	// 回调补偿后台服务：已成功未确认的支付单周期性重发业务回调（业务侧幂等，重发安全）
	compensate := biz.NewCallbackCompensateService(useCase, biz.CallbackSweepOptions{}, logger)

	httpSrv := server.NewHTTPServer(bc.Server, bc.Auth, svc, logger)
	grpcSrv := server.NewGRPCServer(bc.Server, bc.Auth, svc, logger)

	app := kratos.New(
		kratos.Name("payment-service"),
		kratos.Version("v0.1.0"),
		kratos.Logger(logger),
		kratos.Server(httpSrv, grpcSrv, compensate),
	)

	if err := app.Run(); err != nil {
		panic(err)
	}
}
