package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/go-kratos/kratos/v2"
	"github.com/go-kratos/kratos/v2/config"
	"qingju-bike/pkg/configx"
	"github.com/go-kratos/kratos/v2/log"
	"github.com/go-kratos/kratos/v2/transport"

	"qingju-bike/app/bike-service/internal/biz"
	"qingju-bike/app/bike-service/internal/conf"
	"qingju-bike/app/bike-service/internal/data"
	"qingju-bike/app/bike-service/internal/server"
	"qingju-bike/app/bike-service/internal/service"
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
	defer c.Close()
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

func main() {
	httpjson.EnableProtoNames() // HTTP JSON 输出统一为 proto 原生 snake_case 字段名
	flag.Parse()

	logger := log.With(log.NewStdLogger(os.Stdout),
		"ts", log.DefaultTimestamp,
		"caller", log.DefaultCaller,
		"service.name", "bike-service",
	)

	bc, err := loadConfig()
	if err != nil {
		panic(err)
	}

	dataLayer, cleanup, err := data.NewData(bc.Data, logger)
	if err != nil {
		panic(err)
	}
	defer cleanup()

	useCase := biz.NewBikeUseCase(data.NewBikeRepo(dataLayer), logger)
	opUseCase := biz.NewOperationUseCase(data.NewOperationRepo(dataLayer), logger)

	// order-service 客户端（MQTT 守卫严格校验骑行中订单用；clients.order_addr 为空则跳过注入）
	ctx := context.Background()
	var orderAddr string
	if bc.Clients != nil {
		orderAddr = bc.Clients.OrderAddr
	}
	orderClient, orderCleanup, err := data.NewOrderClient(ctx, orderAddr)
	if err != nil {
		panic(err)
	}
	defer orderCleanup()
	if orderClient != nil {
		useCase.AttachOrderClient(orderClient)
	}

	svc := service.NewBikeService(useCase, opUseCase)

	httpSrv := server.NewHTTPServer(bc.Server, bc.Auth, svc, logger)
	grpcSrv := server.NewGRPCServer(bc.Server, bc.Auth, svc, logger)

	// MQTT 车锁上报消费者（弱依赖：data.mqtt.addr 为空则不启用）
	services := []transport.Server{httpSrv, grpcSrv}
	mqttConsumer, err := data.NewMQTTConsumer(bc.Data, useCase, logger)
	if err != nil {
		panic(err)
	}
	if mqttConsumer != nil {
		services = append(services, mqttConsumer)
	}

	app := kratos.New(
		kratos.Name("bike-service"),
		kratos.Version("v0.1.0"),
		kratos.Logger(logger),
		kratos.Server(services...),
	)

	if err := app.Run(); err != nil {
		panic(err)
	}
}
