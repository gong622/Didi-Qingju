package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/go-kratos/kratos/v2"
	"github.com/go-kratos/kratos/v2/config"
	"github.com/go-kratos/kratos/v2/log"
	"qingju-bike/pkg/configx"
	"qingju-bike/pkg/grpcx"

	"qingju-bike/app/location-service/internal/biz"
	"qingju-bike/app/location-service/internal/conf"
	"qingju-bike/app/location-service/internal/data"
	"qingju-bike/app/location-service/internal/server"
	"qingju-bike/app/location-service/internal/service"
	"qingju-bike/pkg/httpjson"
	pkgkafka "qingju-bike/pkg/mq/kafka"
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

func main() {
	httpjson.EnableProtoNames() // HTTP JSON 输出统一为 proto 原生 snake_case 字段名
	flag.Parse()

	logger := log.With(log.NewStdLogger(os.Stdout),
		"ts", log.DefaultTimestamp,
		"caller", log.DefaultCaller,
		"service.name", "location-service",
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

	// 轨迹批量写入器：唯一落库通道（定量/定时刷盘，退出前兜底刷出存量）
	repo := data.NewLocationRepo(dataLayer)
	batchCfg := biz.BatcherConfig{}
	if bc.Batch != nil {
		batchCfg = biz.BatcherConfig{
			BufferSize:    int(bc.Batch.BufferSize),
			FlushSize:     int(bc.Batch.FlushSize),
			FlushInterval: time.Duration(bc.Batch.FlushIntervalMs) * time.Millisecond,
		}
	}
	batcher := biz.NewBatcher(batchCfg, repo.SaveBatch, logger)
	defer func() { _ = batcher.Close() }()

	// 轨迹写入通道：Kafka 启用时走削峰链路（发布失败降级回 batcher），否则直连
	sink := batcher
	if bc.Kafka != nil && bc.Kafka.Enable {
		if len(bc.Kafka.Brokers) == 0 {
			log.NewHelper(log.With(logger, "module", "main")).
				Warnf("kafka enabled but brokers empty, fallback to in-process batcher")
		} else {
			producer, err := pkgkafka.NewProducer(pkgkafka.Config{Enable: true, Brokers: bc.Kafka.Brokers})
			if err != nil {
				panic(err)
			}
			defer func() { _ = producer.Close() }()
			consumer, err := pkgkafka.NewConsumer(pkgkafka.Config{Enable: true, Brokers: bc.Kafka.Brokers}, "location-service", data.LocationTopic)
			if err != nil {
				panic(err)
			}
			if consumer != nil {
				defer func() { _ = consumer.Close() }()
			}
			consumeCtx, cancelConsume := context.WithCancel(context.Background())
			defer cancelConsume()
			data.StartKafkaConsume(consumeCtx, consumer, batcher, logger)
			sink = data.NewKafkaSink(producer, batcher)
		}
	}

	useCase := biz.NewLocationUseCase(repo, logger).AttachSink(sink)

	// 归属校验依赖：order-service gRPC（地址为空时返回 nil，校验自动降级跳过）
	clientsCtx := context.Background()
	var orderAddr string
	if bc.Clients != nil {
		orderAddr = bc.Clients.OrderAddr
	}
	orderClient, orderCleanup, err := data.NewOrderClient(clientsCtx, orderAddr)
	if err != nil {
		panic(err)
	}
	defer orderCleanup()
	if orderClient != nil {
		useCase = useCase.AttachOrderClient(orderClient)
	}

	svc := service.NewLocationService(useCase)

	httpSrv := server.NewHTTPServer(bc.Server, bc.Auth, svc, logger)
	grpcSrv := server.NewGRPCServer(bc.Server, bc.Auth, svc, logger)

	app := kratos.New(
		kratos.Name("location-service"),
		kratos.Version("v0.1.0"),
		kratos.Logger(logger),
		kratos.Server(httpSrv, grpcSrv),
	)

	if err := app.Run(); err != nil {
		panic(err)
	}
}
