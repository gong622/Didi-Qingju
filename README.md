# Didi-Qingju · 青桔共享单车

青桔共享单车后端微服务单体仓库（Go + go-kratos v2）+ 微信小程序前端占位。

## 目录结构

```
qingju-bike/
├── api/                  # 全服务 Proto 接口定义（统一管理）
│   ├── common/v1/        # 公共消息体（分页、通用响应）
│   ├── user/v1/          # 用户服务（注册/登录/资料）
│   ├── bike/v1/          # 车辆服务（扫码/状态/附近车辆）
│   ├── order/v1/         # 订单服务（创建/完成/计费）
│   ├── payment/v1/       # 支付服务
│   ├── location/v1/      # 定位服务（轨迹上报/查询）
│   ├── operation/v1/     # 运维服务（检修工单）
│   ├── activity/v1/      # 运营活动服务（优惠券）
│   └── ai/v1/            # AI 骑行助手服务（对话 + 工具调用）
├── app/                  # 微服务业务实现层（每个服务完全独立）
│   ├── user-service/     # cmd / internal(conf·biz·data·service·server) / configs / test / Dockerfile
│   ├── bike-service/
│   ├── order-service/
│   ├── payment-service/
│   ├── location-service/
│   ├── operation-service/
│   ├── activity-service/
│   └── ai-service/       # AI 骑行助手（LLM + Function Calling）
├── pkg/                  # 公共基础组件（无业务逻辑）
│   ├── auth/             # JWT 鉴权与中间件
│   ├── middleware/       # 通用中间件装配
│   ├── database/mysql/   # GORM 连接与分页
│   ├── database/redis/   # Redis 连接、分布式锁、GEO
│   ├── mq/kafka/         # Kafka 生产/消费封装
│   ├── idgen/            # 雪花算法分布式 ID
│   ├── geo/              # haversine 距离、电子围栏
│   ├── errors/           # 统一错误码
│   └── utils/            # 通用工具
├── miniapp/              # 微信小程序前端（骨架占位）
│   ├── app.js|json|wxss
│   ├── config/env.js     # HTTP 基址 / amapKey 等配置
│   ├── services/request.js
│   └── pages/            # index / scan / order / me
├── deploy/
│   ├── docker/           # docker-compose dev/prod + 建库脚本
│   └── k8s/              # base + services 部署模板
├── scripts/
│   ├── proto-gen.sh      # proto 代码统一生成
│   └── migrate.sh        # 数据库迁移（golang-migrate）
├── third_party/          # vendored google/api 等公共 proto
├── go.mod
├── Makefile
└── README.md
```

## 环境要求

- Go >= 1.26
- protoc（生成 pb 代码）+ 插件 `protoc-gen-go` / `protoc-gen-go-grpc` / `protoc-gen-go-http`（缺失时脚本自动 go install）
- Docker & Docker Compose（本地基础设施）
- 微信开发者工具（导入 `miniapp/` 目录）

## 快速开始

```bash
# 1. 启动本地基础设施（mysql:3306 / redis:6379 / kafka:9092，自动建库）
make infra

# 1.1 可选：启动小程序统一网关（8088 → 宿主机 8100~8104，nginx.conf 见 deploy/docker/nginx/）
docker compose -f deploy/docker/docker-compose.dev.yaml up -d nginx

# 2. 生成 proto 代码（生成物已 gitignore，不随仓库提交）
make proto

# 3. 编译 & 测试
make build
make test

# 4. 运行单个服务（如 user-service，HTTP 8100 / gRPC 9100）
go run ./app/user-service/cmd -conf app/user-service/configs
# 健康检查: curl http://127.0.0.1:8100/healthz

# 5. 快速联调
curl -X POST http://127.0.0.1:8100/api/v1/auth/register \
  -H 'Content-Type: application/json' \
  -d '{"phone":"13800001111","password":"secret123"}'
curl -X POST http://127.0.0.1:8100/api/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"phone":"13800001111","password":"secret123"}' 
# 返回的 token 用于其他服务的 Authorization: Bearer <token>
```

## 服务端口约定

| 服务 | HTTP | gRPC | 数据库 |
|---|---|---|---|
| user-service | 8100 | 9100 | qingju_user |
| bike-service | 8101 | 9101 | qingju_bike |
| order-service | 8102 | 9102 | qingju_order |
| payment-service | 8103 | 9103 | qingju_payment |
| location-service | 8104 | 9104 | qingju_location |
| operation-service | 8105 | 9105 | qingju_operation |
| activity-service | 8106 | 9106 | qingju_activity |
| ai-service | 8107 | 9107 | qingju_ai |

## 配置分层

每个服务 `configs/` 下：`config.yaml` 为基础默认配置；`config.dev.yaml` / `config.test.yaml` / `config.prod.yaml` 为环境增量覆盖。启动时通过环境变量 `APP_ENV`（默认 dev）选择叠加 `config.<APP_ENV>.yaml`，后加载项覆盖前者。

## 小程序

`miniapp/` 为原生微信小程序骨架：用微信开发者工具导入该目录即可编译预览。HTTP 基址与高德 Key 在 `miniapp/config/env.js` 中配置；请求统一走 `services/request.js`（自动带 token）。页面与后端接口的联调逻辑为占位，待业务迭代填充。

小程序默认通过统一网关访问后端：`baseURL = http://127.0.0.1:8088`（nginx 按路径转发到 user/bike/order/payment/location 各服务，路由规则见 `deploy/docker/nginx/nginx.conf`）。开发者工具需勾选「不校验合法域名」。

## AI 骑行助手（ai-service）

C 端智能客服/骑行助手：小程序「我的 → AI 骑行助手」对话页，后端 `ai-service` 以工具调用（Function Calling）模式经 gRPC 查询各业务服务后组织回答。

- 接口：`POST /api/v1/assistant/chat`（发消息）、`GET /api/v1/assistant/conversations`（会话列表）、`GET /api/v1/assistant/conversations/{id}/messages`（会话消息），均需 JWT。
- 工具：查订单/订单详情/支付状态、附近车辆、还车点、优惠券（含模板联表）、骑行卡套餐、计费配置、故障报修工单（唯一写操作）；用户身份一律由服务端从 JWT 注入，模型不可指定。
- LLM 接入：OpenAI 兼容协议（`app/ai-service/configs/config.yaml` 的 `llm` 段填 `base_url`/`api_key`/`model`，如 DeepSeek `https://api.deepseek.com/v1` + `deepseek-chat`）。三者任一为空即视为未接入：接口仍可用，回复走内置 FAQ 兜底（`degraded=true`）。
- 网关：小程序经 8088 nginx 转发 `/api/v1/assistant` → 8107，该 location 读超时放宽到 60s（LLM 回复较慢）。

## 服务间 gRPC 通信

服务间调用统一走 gRPC：**biz 层定义客户端接口，data 层用 `kratos grpc.DialInsecure` 实现，地址来自配置 `clients` 段**（空地址表示未启用该依赖，业务自动降级跳过，便于单服务联调）。

当前已接通：order-service 作为骑行编排方
- 开单前经 gRPC 调 bike-service 校验车辆存在且可骑行，成功后通知其置为「骑行中」
- 还车后经 gRPC 通知 bike-service 恢复「可骑行」，并调 payment-service 自动创建支付单（mock 渠道）

鉴权约定：HTTP 面向用户需 `Authorization: Bearer <JWT>`；服务间 gRPC 内网调用走内部凭证：各服务 `auth.internal_token` 配置一致时，出站自动携带 `x-internal-token`、服务端校验匹配才放行（`pkg/auth.InternalGRPCSkipWithToken`），置空回退旧免鉴权信任模式。

```yaml
# app/order-service/configs/config.yaml
clients:
  bike_addr: "127.0.0.1:9101"
  payment_addr: "127.0.0.1:9103"
```

新增跨服务依赖的模式：在目标服务 proto 增加 RPC → 依赖方 `internal/data/grpc.go` 加客户端实现 → biz 层注入接口 → 配置填地址。

## 数据库迁移

```bash
# 迁移 SQL 放 deploy/sql/<service>/*.sql（命名 0001_xxx.up.sql / .down.sql）
QINGJU_MYSQL_DSN='mysql://root:root123@tcp(127.0.0.1:3306)/qingju_user' \
  bash scripts/migrate.sh user up
```

骨架阶段各服务启动时由 GORM AutoMigrate 自动建表，迁移脚本用于后续正式演进。

## 说明

- 骨架阶段业务逻辑为最小实现：mock 支付、简单计费、Redis GEO 附近车辆等，均留有清晰扩展点
- Kafka 为弱依赖封装，服务启动不依赖 Kafka
- JWT 密钥全服务共用（`auth.secret`），正式部署请替换并通过 K8s Secret 注入
