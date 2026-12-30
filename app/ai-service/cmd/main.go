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

	"qingju-bike/app/ai-service/internal/biz"
	"qingju-bike/app/ai-service/internal/conf"
	"qingju-bike/app/ai-service/internal/data"
	"qingju-bike/app/ai-service/internal/server"
	"qingju-bike/app/ai-service/internal/service"
	"qingju-bike/pkg/configx"
	"qingju-bike/pkg/grpcx"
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

func main() {
	httpjson.EnableProtoNames() // HTTP JSON 输出统一为 proto 原生 snake_case 字段名
	flag.Parse()

	logger := log.With(log.NewStdLogger(os.Stdout),
		"ts", log.DefaultTimestamp,
		"caller", log.DefaultCaller,
		"service.name", "ai-service",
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

	// LLM 客户端（base_url/api_key/model 未配置时为 nil，走内置 FAQ 兜底回复）
	var llm biz.LLMClient
	if bc.Llm != nil {
		timeout := time.Duration(bc.Llm.TimeoutSeconds) * time.Second
		llm = data.NewLLMClient(bc.Llm.BaseUrl, bc.Llm.ApiKey, bc.Llm.Model, timeout)
	}

	// 服务间 gRPC 依赖：地址来自 configs clients 段，空则跳过该依赖（对应工具降级）
	ctx := context.Background()
	orderAddr, paymentAddr, bikeAddr, activityAddr, operationAddr := clients(bc)
	orderClient, orderCleanup, err := data.NewOrderClient(ctx, orderAddr)
	if err != nil {
		panic(err)
	}
	defer orderCleanup()
	paymentClient, paymentCleanup, err := data.NewPaymentClient(ctx, paymentAddr)
	if err != nil {
		panic(err)
	}
	defer paymentCleanup()
	bikeClient, bikeCleanup, err := data.NewBikeClient(ctx, bikeAddr)
	if err != nil {
		panic(err)
	}
	defer bikeCleanup()
	activityClient, activityCleanup, err := data.NewActivityClient(ctx, activityAddr)
	if err != nil {
		panic(err)
	}
	defer activityCleanup()
	operationClient, operationCleanup, err := data.NewOperationClient(ctx, operationAddr)
	if err != nil {
		panic(err)
	}
	defer operationCleanup()

	opts := biz.UseCaseOptions{SystemPrompt: "", FallbackReply: ""}
	if bc.Llm != nil {
		opts.MaxToolRounds = int(bc.Llm.MaxToolRounds)
		opts.MaxHistoryMessages = int(bc.Llm.MaxHistoryMessages)
		opts.SystemPrompt = bc.Llm.SystemPrompt
		opts.FallbackReply = bc.Llm.FallbackReply
	}
	useCase := biz.NewAssistantUseCase(data.NewConversationRepo(dataLayer), llm,
		orderClient, paymentClient, bikeClient, activityClient, operationClient, opts, logger)
	svc := service.NewAssistantService(useCase)

	httpSrv := server.NewHTTPServer(bc.Server, bc.Auth, svc, logger)
	grpcSrv := server.NewGRPCServer(bc.Server, bc.Auth, svc, logger)

	app := kratos.New(
		kratos.Name("ai-service"),
		kratos.Version("v0.1.0"),
		kratos.Logger(logger),
		kratos.Server(httpSrv, grpcSrv),
	)

	if err := app.Run(); err != nil {
		panic(err)
	}
}

func clients(bc *conf.Bootstrap) (orderAddr, paymentAddr, bikeAddr, activityAddr, operationAddr string) {
	if bc.Clients == nil {
		return
	}
	return bc.Clients.OrderAddr, bc.Clients.PaymentAddr, bc.Clients.BikeAddr,
		bc.Clients.ActivityAddr, bc.Clients.OperationAddr
}
