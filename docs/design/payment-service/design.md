# payment-service 模块设计
> 路标：[PRD 总地图](../../prd/README.md) · [架构总览](../../architecture.md) · [测试用例](test-cases.md)

## 1. 职责与边界

payment-service（HTTP :8103 / gRPC :9103，kratos 应用名 `payment-service`）统一承接支付单生命周期：建单（待支付）、查询、退款、关闭，并提供 mock 渠道两段式模拟支付（建单待支付 → `MockConfirmPayment` 触发渠道回调置成功）。支付成功后按 `biz_type` 路由回调：`order` 回写 order-service 订单支付状态，`ride_card` 回调 activity-service 激活骑行卡（空值按 order 兼容历史数据）。微信/支付宝为占位渠道，尚未接入。

## 2. 对外接口

来自 `api/payment/v1/payment.proto`，service 名 `PaymentService`（按 proto 顺序）：

| RPC 名 | HTTP | 说明 |
| --- | --- | --- |
| CreatePayment | POST /api/v1/payments | 创建支付单（微信/支付宝占位），channel 空默认 mock；biz_type 决定回调目标（空=order） |
| QueryPayment | GET /api/v1/payments/{payment_id} | 查询支付状态 |
| Refund | POST /api/v1/payments/{payment_id}/refund | 发起退款（支持部分退款多次；`ApplyRefund` 原子扣减防并发超退，退满置已退款；流水落 `payment_refunds` 表） |
| MockConfirmPayment | POST /api/v1/payments/{payment_id}/mock/confirm | 模拟渠道回调：待支付置成功并按 biz_type 回调业务方；仅 mock 渠道支持，幂等 |
| ClosePayment | POST /api/v1/payments/{payment_id}/close | 关闭待支付支付单（业务侧放弃支付）；仅待支付可关，已关闭幂等返回 |

`Payment` 实体关键字段：`payment_id`、`order_id`（业务单据 ID，骑行订单或购卡单）、`user_id`、`channel`（wechat/alipay/mock）、`amount_cent`、`status`（0=待支付 1=成功 2=失败 3=已退款 4=已关闭）、`transaction_id`（渠道流水号，mock 为 `MOCK{id}`）、`biz_type`（order/ride_card）、`created_at`/`paid_at`。

## 3. 内部结构

kratos 单体分层（目录 `app/payment-service/`）：

- **biz 业务层**：`internal/biz/payment.go`：`PaymentUseCase` 与领域模型 `Payment`；状态常量 `PayStatusPending/Success/Failed/Refunded/Closed` 与业务类型 `BizTypeOrder`/`BizTypeRideCard`；用例 `Create` / `MockConfirm` / `Query` / `Refund` / `Close`；回调目标以 `OrderClient` / `ActivityClient` 接口抽象。
- **service 接口层**：`internal/service/payment.go`：proto 实现与 PB 转换。
- **data 数据层**
  - `internal/data/data.go`：GORM 连接与 `payments` 表仓储（`Update` 仅更新 status/transaction_id/paid_at，未支付单跳过 paid_at 列以规避 MySQL 严格模式）。
  - `internal/data/grpc.go`：`NewOrderClient` / `NewActivityClient`，地址取自配置 `clients.*`，为空返回 nil（回调降级为仅记日志）。
- **server 层**：`internal/server/server.go`：HTTP/gRPC 注册与 `/healthz`；中间件链 + JWT 鉴权（`pkgauth.InternalGRPCSkip` 使服务间 gRPC 免鉴权）。
- **入口**：`cmd/main.go`：配置加载（APP_ENV 叠加覆盖）、依赖装配。
- **测试**：`test/payment_test.go` + `test/helper_test.go`（fake repo/client 装配）。

## 4. 数据模型

基于 GORM（`AutoMigrate`，库 `qingju_payment`）：

- **payments**（`internal/data/data.go` `PaymentPO`）：`id`(主键，雪花 ID `idgen.Next`)、`order_id`(索引)、`user_id`(索引)、`channel`(size 16)、`amount_cent`、`status`、`transaction_id`(size 64)、`biz_type`(size 16，default `order`)、`created_at`、`paid_at`(*time.Time，未支付为 NULL)、`updated_at`。
- 状态机（`biz/payment.go`）：待支付(0) → 成功(1)（`MockConfirm`，已成功幂等）/ 已关闭(4)（`Close`，已关闭幂等）；成功 → 已退款(3)（`Refund`）；成功/已退款/已失败/已关闭不可确认或关闭。存量数据 `biz_type` 为空按 `order` 处理（`normalizePOBizType`）。
- 幂等/一致性要点：`MockConfirm` CAS 防并发覆盖；回调成功即标记 `callback_confirmed`，失败由补偿扫描（`biz/callback_sweep.go`，默认 300s 周期/5min stale）重发，业务侧幂等（订单 `ConfirmOrderPaid` / 购卡 `ConfirmCardPaid` 含「已支付缺卡补偿激活」）。

## 5. 依赖关系

**下游（客户端实现在 `internal/data/grpc.go`，地址来自 `configs/config.yaml` clients 段，空则降级）**：

| 依赖 | 地址 | 用途 | 失败策略 |
| --- | --- | --- | --- |
| MySQL `qingju_payment` | `127.0.0.1:3306` | payments 表 | 强依赖 |
| order-service gRPC | `127.0.0.1:9102`（`order_addr`） | order 类型支付成功后回调 `ConfirmOrderPaid` | 弱依赖，失败仅记日志 |
| activity-service gRPC | `127.0.0.1:9106`（`activity_addr`） | ride_card 类型支付成功后回调 `ConfirmCardPaid` | 弱依赖，失败仅记日志 |
| Redis | `127.0.0.1:6379` db 3（配置段存在） | 支付服务当前不直接依赖 Redis（`NewData` 未使用） | 待确认 |

**上游（经 Grep 各服务 configs 与 `internal/data/grpc.go` 确认）**：

- order-service：还车结算/补建支付单时调用 `CreatePayment`，卡抵扣后调用 `ClosePayment`（`clients.payment_addr`）。
- activity-service：购卡时调用 `CreatePayment`（biz_type=ride_card，`clients.payment_addr`）。
- ai-service：`clients.payment_addr`（`app/ai-service/internal/data/grpc.go:48`）。

## 6. 关键流程

**骑行订单支付（建单 → mock 确认 → 回调通知业务方）**：

1. 建单：order-service 还车后 gRPC `CreatePayment`（channel=mock、biz_type=order、金额=订单实付）→ 落库待支付，返回 `payment_id` 与 `pay_params`（`mock://pay/{id}` 占位）。
2. mock 确认：前端调 `POST /api/v1/payments/{id}/mock/confirm` → `MockConfirm` 校验 channel=mock、状态待支付 → 置成功、写 `transaction_id=MOCK{id}` 与 `paid_at` → 按 biz_type=order gRPC `ConfirmOrderPaid`（order-service 幂等回写订单已支付）；回调失败仅记日志不阻断确认结果。
3. 分支：退款 `Refund`（仅成功态、金额封顶）置已退款；业务侧放弃支付 `ClosePayment`（如骑行卡全额抵扣后作废原待支付单）置已关闭。

**购卡支付路由（biz_type=ride_card）**：activity-service 购卡 gRPC `CreatePayment`（biz_type=ride_card）→ 前端 mock confirm → `MockConfirm` 按 biz_type 路由 gRPC `ConfirmCardPaid`（activity-service CAS 激活骑行卡，幂等）→ 回调失败仅记日志，activity 侧可对账补偿。

## 7. 扩展点与已知限制

- 真实渠道（微信/支付宝）：当前 `pay_params` 为占位字符串，`MockConfirmPayment` 在真实渠道接入后应由渠道回调层替代；渠道异步回调/签名验签/重试机制为待确认项。
- 回调无自动重试已解决（2026-12-28）：新增回调补偿后台服务（`CallbackCompensateService`），未确认支付单周期性重发回调。
- `Refund` 已支持部分退款多次与流水追溯（`payment_refunds` 表 + `payments.refunded_cent`，2026-12-28）；渠道退款执行层（真实渠道）仍未实现，流水 status=处理中/成功（mock 即时成功）。
- 回调路由仅支持 order / ride_card 两类，未知 biz_type 落入 default（按 order 处理）。
- 回调目标客户端地址为空时，支付单照常成功但业务方不获知（记 Error 日志），需对账补偿。
