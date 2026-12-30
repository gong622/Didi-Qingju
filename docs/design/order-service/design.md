# order-service 模块设计
> 路标：[PRD 总地图](../../prd/README.md) · [架构总览](../../architecture.md) · [测试用例](test-cases.md)

## 1. 职责与边界

order-service（HTTP :8102 / gRPC :9102，kratos 应用名 `order-service`）是骑行订单的编排方：开单前经 gRPC 校验 bike-service 车辆可用性与运营区，还车时完成计费、券/卡抵扣、向 payment-service 建支付单，并回写车辆状态。同时承担超时骑行订单自动结算（auto_settle 后台清扫）与运营配置（法定节假日、强制还车挪车费）的管理。用户侧接口需 JWT 鉴权，管理端接口需 admin 角色；服务间 gRPC 回调/查询接口免鉴权（`pkg/auth.InternalGRPCSkip`）。

## 2. 对外接口

来自 `api/order/v1/order.proto`，service 名 `OrderService`（按 proto 顺序）：

| RPC 名 | HTTP | 说明 |
| --- | --- | --- |
| CreateOrder | POST /api/v1/orders | 开锁骑行后创建订单（userID 取自 JWT）；bike 校验车辆空闲 + 位置在运营区内 |
| GetOrder | GET /api/v1/orders/{order_id} | 查询订单；用户 ID 优先取 JWT，兼容内部 gRPC 传入 |
| FinishOrder | POST /api/v1/orders/{order_id}/finish | 结束骑行，返回计费；`user_coupon_id>0` 用券结算，`force=true` 强制还车加收挪车费 |
| ListUserOrders | GET /api/v1/users/{user_id}/orders | 用户订单列表（分页） |
| ApplyRideCard | POST /api/v1/orders/{order_id}/apply-ride-card | 结算时应用骑行卡抵扣（与优惠券互斥）；全额免单直接置已支付，部分抵扣重建支付单 |
| EnsureOrderPayment | POST /api/v1/orders/{order_id}/payments | 补建支付单自愈入口（已完成、待支付且未关联支付单时）；已有时幂等返回 |
| ConfirmOrderPaid | 无（仅 gRPC） | 支付成功回调，payment-service 回写订单支付状态，幂等 |
| HasActiveOrder | 无（仅 gRPC） | 查询车辆是否存在骑行中订单，供 bike-service MQTT 车锁上报守卫使用 |
| GetOrderConfig | GET /api/v1/order-configs | 查询运营配置（admin） |
| SetHolidayDates | PUT /api/v1/order-configs/holiday-dates | 配置法定节假日 YYYY-MM-DD（admin，空数组清空） |
| SetForceReturnFee | PUT /api/v1/order-configs/force-return-fee | 配置强制还车挪车费（分，admin，≥0） |

## 3. 内部结构

kratos 单体分层（目录 `app/order-service/`）：

- **biz 业务层**
  - `internal/biz/order.go`：`OrderUseCase` 与领域模型 `Order`；`Create` / `Finish` / `ApplyRideCard` / `EnsurePayment` / `ConfirmPaid` 等用例；计费纯函数 `CalculateFee`（工作日 1.5 元含 30 分钟、超出每 15 分钟 1 元封顶 15 元；周末/节假日 1.8 元/18 元，按开锁时刻档位）与最低收费 `MinChargeCent=50` 分；`PayAmount()` 计算实付金额。
  - `internal/biz/auto_settle.go`：`SweepStaleOrders` 清扫超时骑行中订单（复用 `Finish` 全语义），`AutoSettleService` 为 kratos 生命周期后台服务（默认间隔 300s、上限 720 分钟、单轮 100 单）。
  - `internal/biz/settings.go`：运营配置（`holiday_dates` / `force_return_fee_cent` 两个键）读写、启动加载 `InitSettings`、admin 校验。
- **service 接口层**：`internal/service/order.go`，实现 proto 定义，`pkgauth.UserID(ctx)` 防越权，`GetOrder`/`ListUserOrders` 兼容内部 gRPC 传入 userID（如 ai-service 工具查询）。
- **data 数据层**
  - `internal/data/data.go`：GORM 连接与 `orders` 表仓储。
  - `internal/data/settings.go`：`operation_settings` key/value 表仓储。
  - `internal/data/grpc.go`：`NewBikeClient` / `NewPaymentClient` / `NewActivityClient`，地址取自配置 `clients.*`，为空返回 nil（业务层跳过跨服务调用）。
- **server 层**：`internal/server/server.go`：注册 HTTP/gRPC 服务器与 `/healthz`；中间件链 `pkgmiddleware.DefaultChain` + `pkgauth.ServerMiddleware`（`CombineSkip(pkgauth.InternalGRPCSkip())`，服务间 gRPC 免 JWT）。
- **入口**：`cmd/main.go`：加载 `configs/config.yaml` 并按 `APP_ENV` 叠加 `config.<env>.yaml`；`auto_settle.enabled=true` 时注册清扫服务；装配 `AttachSettings` 并 `InitSettings`。

## 4. 数据模型

基于 GORM（`AutoMigrate`，库 `qingju_order`）：

- **orders**（`internal/data/data.go` `OrderPO`）：`id`(主键，雪花 ID `idgen.Next`)、`user_id`(索引)、`bike_no`、`status`(索引：0=骑行中 1=已完成 2=已取消)、起/终点坐标、`start_time`、`end_time`(*time.Time，未完成为 NULL)、`duration_minutes`、`fee_cent`(券/卡抵扣前计费)、`discount_cent`(券或卡抵扣)、`user_coupon_id`、`ride_card_id`(与优惠券互斥)、`handling_fee_cent`(挪车费，默认 1000 分=10 元)、`pay_status`(0=待支付 1=已支付)、`payment_id`、`created_at`/`updated_at`。
  - 状态机：`status` 骑行中→已完成（`Finish`/自动结算；状态校验保证幂等，重复 Finish 报「not riding」）；`pay_status` 待支付→已支付（`ConfirmOrderPaid` 回写，已支付时幂等返回）。
  - 实付金额 = `fee_cent - discount_cent`（不足最低收费按 0.5 元）`+ handling_fee_cent`；卡权益全额免单且无挪车费时应收 0 不建支付单。
- **operation_settings**（`internal/data/settings.go` `OperationSettingPO`）：`key`(主键)+`value`(text)+`updated_at`；键 `holiday_dates`(JSON 数组)、`force_return_fee_cent`(十进制整数)。运行时由 biz 包内存态（RWMutex 保护的 map/变量）承载，启动加载、管理端写入后热更新。

## 5. 依赖关系

**下游（客户端实现在 `internal/data/grpc.go`，地址来自 `configs/config.yaml` clients 段，空则降级）**：

| 依赖 | 地址 | 用途 | 失败策略 |
| --- | --- | --- | --- |
| MySQL `qingju_order` | `127.0.0.1:3306` | orders / operation_settings | 强依赖 |
| bike-service gRPC | `127.0.0.1:9101`（`bike_addr`） | GetBike、ReportBikeStatus（置骑行中/恢复空闲）、ValidateLocation | 弱依赖，nil 时跳过校验 |
| payment-service gRPC | `127.0.0.1:9103`（`payment_addr`） | CreatePayment（mock 渠道建单）、ClosePayment（卡抵扣后作废旧支付单） | 弱依赖，建单失败记日志，可用 EnsureOrderPayment 自愈 |
| activity-service gRPC | `127.0.0.1:9106`（`activity_addr`） | UseCoupon（结算核销）、ApplyRideCardBenefit（选卡+扣次） | 弱依赖，未配置时用券/用卡直接报错 |
| Redis | `127.0.0.1:6379` db 2（配置段存在） | 订单服务当前不直接依赖 Redis（`NewData` 未使用） | 待确认 |

**上游（经 Grep 各服务 configs 与 `internal/data/grpc.go` 确认）**：

- payment-service：支付成功后回调 `ConfirmOrderPaid`（`clients.order_addr`，`app/payment-service/internal/data/grpc.go`）。
- bike-service：MQTT 车锁上报守卫调用 `HasActiveOrder`（`clients.order_addr`，`app/bike-service/internal/data/grpc.go:30`）。
- ai-service：`clients.order_addr` 查询订单（`app/ai-service/internal/data/grpc.go:39`）。

## 6. 关键流程

**开单 → 骑行 → 还车 → 结算 → 支付 全链路**：

1. 用户扫码开锁：`POST /api/v1/orders`（JWT）→ `Create` → gRPC `GetBike` 校验车辆 status=0（空闲）→ `ValidateLocation` 校验开锁位置在运营区内（`InArea=false` 报 OutOfFence）→ 落库 `orders`（status=骑行中）→ gRPC `ReportBikeStatus` 置车辆为骑行中（失败仅告警）。
2. 还车结算：`POST /api/v1/orders/{id}/finish` → `Finish` → `ValidateLocation` 判定还车点（不在还车点：`force=false` 拒绝并提示最近还车点距离；`force=true` 加收 `force_return_fee_cent` 挪车费）→ `CalculateFee`（按开锁时刻档位计费）→ `user_coupon_id>0` 时经 activity-service `UseCoupon` 核销并抵扣（封顶为计费金额）→ 写订单终态 → `PayAmount()>0` 时 gRPC `CreatePayment`（mock 渠道、biz_type=order、待支付）→ gRPC `ReportBikeStatus` 恢复车辆空闲并回写还车坐标（失败仅告警）。
3. 支付闭环：前端凭 `payment_id` 调 payment-service `POST /api/v1/payments/{id}/mock/confirm` → payment 回调本服务 `ConfirmOrderPaid` → 订单置 `pay_status=已支付`（幂等）。
4. 兜底：骑行超 720 分钟由 auto_settle 扫单按车辆最后位置自动 `Finish`（不在还车点则强制还车）；还车建支付单失败可走 `EnsureOrderPayment` 补建。

**骑行卡抵扣（与优惠券互斥）**：`ApplyRideCard` → 校验订单（已还车/未支付/未用券未用卡）→ 按套餐免费时长 120 分钟算 `fee_free_cent`，gRPC `ApplyRideCardBenefit`（activity 选卡+算抵扣+原子扣次）→ 全额免单：订单直接置已支付并 `ClosePayment` 作废旧支付单；部分抵扣：按卡后应付重建支付单、关闭旧单（关闭失败仅记日志可人工对账）。

## 7. 扩展点与已知限制

- 真实支付渠道：当前仅 mock 渠道两段式支付，真实渠道接入后由渠道回调层替代 `MockConfirmPayment`。
- `activity` 为 nil（未配置地址）时用券结算直接报错、卡抵扣不可用；`payment` 为 nil 时不建支付单，依赖 EnsureOrderPayment 自愈。
- 节假日日历与挪车费默认内存态 + operation_settings 持久化，缺省节假日为空、挪车费默认 1000 分。
- `AutoSettleService` 为单实例内存定时器，多副本部署下会重复扫单，依赖 `Finish` 状态校验兜底幂等；分布式锁为待确认项。
- 计费参数已配置化（2026-12-28）：`FeePlan` 快照（两档起步/封顶、起步时长、计费周期、周期费、最低收费）经 `operation_settings` 键 `fee_plan` 持久化，`PUT /api/v1/order-configs/fee-plan`（admin）下发热更新，非法快照整体拒绝；内置常量仅作缺省。订单取消（status=2 无创建入口）仍为待确认项。
- 订单与支付为最终一致：`ConfirmOrderPaid` 回调失败依赖 payment 侧查询接口对账补偿。
