# 架构总览 · qingju-bike

> 路标链条第 3 级：`AGENTS.md` → [PRD 总地图](prd/README.md) → **本文件（架构总览）** → [模块 design.md](design/) → 测试用例（在各 design 同目录 `test-cases.md`）
>
> 本文件描述全局架构事实；单服务内部细节下钻到各模块 design.md，本文件不重复。架构/通信/端口/部署问题**读完本层即可**，只有讨论具体模块开发才继续进 [design/](design/)。

## 1. 架构风格

单体仓库内的**逻辑微服务**：8 个服务进程独立部署（各自 cmd / configs / internal 分层 / Dockerfile），共享公共组件 `pkg/` 与统一 proto 定义 `api/`。骨架期可按需只启动部分服务（跨服务依赖空地址自动降级）。

```
微信小程序 (miniapp/)
        │  HTTP, baseURL http://127.0.0.1:8088
        ▼
nginx 统一网关 (deploy/docker/nginx/nginx.conf)
        │  按路径前缀分发
        ├─ /api/v1/auth|users   → user-service     :8100
        ├─ /api/v1/bikes        → bike-service     :8101
        ├─ /api/v1/orders       → order-service    :8102
        ├─ /api/v1/payments     → payment-service  :8103
        ├─ /api/v1/locations    → location-service :8104
        ├─ /api/v1/assistant    → ai-service       :8107 (读超时放宽 60s)
        │
智能锁 ── MQTT (EMQX) ──────────→ bike-service（锁状态消费）
        │
服务间（gRPC，内部凭证校验 pkg/auth.InternalGRPCSkipWithToken，空 token 回退免鉴权）
        order → bike / payment（骑行编排）
        order → activity（优惠券/骑行卡权益）
        payment → order / activity（支付回调分发）
        operation → bike（工单联动车辆故障）
        ai → user / bike / order / payment / activity / operation（只读查询 + 报修写）
```

## 2. 服务与资源一览

| 服务 | HTTP | gRPC | 数据库 | 下游依赖 | 上游调用方 |
|---|---|---|---|---|---|
| user-service | 8100 | 9100 | qingju_user | MySQL | ai-service |
| bike-service | 8101 | 9101 | qingju_bike | MySQL、Redis(GEO)、MQTT(EMQX) | order、operation、ai |
| order-service | 8102 | 9102 | qingju_order | MySQL、gRPC(bike/payment/activity) | payment(回调)、ai |
| payment-service | 8103 | 9103 | qingju_payment | MySQL、gRPC(order/activity) | order、activity、ai |
| location-service | 8104 | 9104 | qingju_location | MySQL、Redis、Kafka(可选批量通道) | 小程序（经网关上报） |
| operation-service | 8105 | 9105 | qingju_operation | MySQL、gRPC(bike) | ai（报修工具） |
| activity-service | 8106 | 9106 | qingju_activity | MySQL | order、payment(回调)、ai |
| ai-service | 8107 | 9107 | qingju_ai | MySQL、LLM(OpenAI 兼容)、gRPC(order/payment/bike/activity/operation) | 小程序（经 8088） |

以各服务 `configs/config.yaml` 的 `clients` 段为准：**地址为空 = 未启用该依赖，业务自动降级**。

## 3. 通信契约

- **对外 HTTP**：RESTful，路径由 proto 的 `google.api.http` 注解生成；统一响应与分页在 `api/common/v1/common.proto`；统一错误码在 `pkg/errors/`。
- **服务间 gRPC**：biz 层定义客户端接口，data 层 `kratos grpc.DialInsecure` 实现（`app/<svc>/internal/data/grpc.go`）；内部凭证校验（`auth.internal_token` 一致才放行，空回退免鉴权）。
- **异步**：MQTT（EMQX）承接智能锁状态上报 → bike-service；Kafka 为弱依赖封装（location 轨迹批量通道，未部署不影响启动）。
- **新增跨服务依赖模式**：目标服务 proto 加 RPC → 依赖方 `internal/data/grpc.go` 加客户端 → biz 层注入接口 → `clients` 段填地址。

## 4. 数据架构

- 每服务独立 MySQL 库（`qingju_*`），服务内 GORM AutoMigrate 建表；正式迁移 SQL 放 `deploy/sql/<svc>/*.sql`（目前仅 bike 已有），经 `scripts/migrate.sh` 执行。
- Redis：bike 的 GEO 附近车辆、location 位置缓存、分布式锁（`pkg/database/redis/`）。
- ID：全局雪花算法（`pkg/idgen/`）；鉴权 JWT 全服务共用 `auth.secret`。
- 关键一致性策略：支付回调幂等（重复确认不二次生效）、支付回调业务方失败不阻塞、车辆同步失败不阻塞工单、超时订单扫单自动结算。

## 5. 横切关注点

| 关注点 | 落点 |
|---|---|
| 鉴权 | `pkg/auth/`（JWT 签发在 user-service，校验中间件全服务装配；管理接口 Admin 权限在 service 层校验） |
| 中间件 | `pkg/middleware/` |
| 错误码 | `pkg/errors/` |
| 分页 | `api/common/v1` PageRequest/PageResponse |
| 配置 | `configs/config.yaml` 基础 + `config.<APP_ENV>.yaml` 增量覆盖（APP_ENV 默认 dev） |
| 部署 | `deploy/docker/`（compose + nginx + 建库脚本）、`deploy/k8s/`（base + services） |

## 6. 关键端到端时序（主闭环）

```
用户扫码 → bike.ScanBike(校验可骑行)
        → order.CreateOrder ──gRPC──▶ bike(置骑行中)
骑行中 → location.UploadLocation(批量落库) ; 锁状态 ──MQTT──▶ bike
还车   → order.FinishOrder(围栏/停车点校验 → 计费 → 优惠/骑行卡抵扣)
       ──gRPC──▶ bike(恢复可骑行) + payment.CreatePayment(mock 支付单)
支付   → payment.MockConfirmPayment → 回调 order.ConfirmOrderPaid(幂等) / activity.ConfirmCardPaid(骑行卡)
超时   → order 扫单自动结算(TestSweepStaleOrders 语义)
售后   → operation.CreateWorkOrder(repair) ──gRPC──▶ bike(置故障/恢复)
客服   → ai.Chat(LLM 工具循环，只读查询 + 代客报修)
```

## 7. 已知限制与演进方向

- mock 支付渠道，真实渠道与退款执行为后续迭代。
- Kafka 未部署不阻塞；真实锁与 EMQX 生产拓扑待接入。
- JWT 密钥全服务共用，正式部署须经 K8s Secret 注入并替换。
- 单服务内部细节、数据模型、测试覆盖见各模块：[docs/design/](design/)。
