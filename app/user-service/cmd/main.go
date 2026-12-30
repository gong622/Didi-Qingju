package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/go-kratos/kratos/v2"
	"github.com/go-kratos/kratos/v2/config"
	"github.com/go-kratos/kratos/v2/log"
	"qingju-bike/pkg/configx"
	"qingju-bike/pkg/grpcx"

	"qingju-bike/app/user-service/internal/biz"
	"qingju-bike/app/user-service/internal/conf"
	"qingju-bike/app/user-service/internal/data"
	"qingju-bike/app/user-service/internal/server"
	"qingju-bike/app/user-service/internal/service"
	"qingju-bike/pkg/httpjson"
)

var flagconf string

func init() {
	flag.StringVar(&flagconf, "conf", "../../configs", "config path, eg: -conf ../../configs")
}

// loadConfig 加载基础配置并按 APP_ENV 叠加增量覆盖（后加载的 Source 覆盖前者）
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
		"service.name", "user-service",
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

	var wxClient biz.WxClient
	if bc.Wechat != nil && bc.Wechat.Appid != "" {
		wxClient = &biz.WechatClient{AppID: bc.Wechat.Appid, AppSecret: bc.Wechat.AppSecret}
	}
	useCase := biz.NewUserUseCase(data.NewUserRepo(dataLayer), wxClient, logger)
	authSvc := service.NewAuthService(useCase, bc.Auth)
	userSvc := service.NewUserService(useCase)

	httpSrv := server.NewHTTPServer(bc.Server, bc.Auth, authSvc, userSvc, logger)
	grpcSrv := server.NewGRPCServer(bc.Server, bc.Auth, authSvc, userSvc, logger)

	app := kratos.New(
		kratos.Name("user-service"),
		kratos.Version("v0.1.0"),
		kratos.Logger(logger),
		kratos.Server(httpSrv, grpcSrv),
	)

	if err := app.Run(); err != nil {
		panic(err)
	}
}
