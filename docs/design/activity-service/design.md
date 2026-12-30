# activity-service 模块设计
> 路标：[PRD 总地图](../../prd/README.md) · [架构总览](../../architecture.md) · [测试用例](test-cases.md)

## 1. 职责与边界

activity-service（HTTP :8106 / gRPC :9106，kratos 应用名 `activity-service`）承载两类运营资产：**优惠券**（运营建券、用户领取、结算核销）与**骑行卡**（套餐售卖、购买支付、支付回调激活、骑行结算核销权益）。对外提供 HTTP 用户接口与 gRPC 内部接口（order-service 结算核销券/卡、payment-service 购卡回调）；服务间 gRPC 免鉴权（`pkg/auth.InternalGRPCSkip`），券列表与骑行卡套餐列表两个接口允许未登录浏览（operation 白名单跳过 JWT）。

## 2. 对外接口

来自 `api/activity/v1/activity.proto`，service 名 `ActivityService`（按 proto 顺序）：

| RPC 名                | HTTP                                           | 说明                                                       |
|----------------------|------------------------------------------------|----------------------------------------------------------|
| CreateCoupon         | POST /api/v1/coupons                           | 创建优惠券模板（运营侧）：抵扣金额/门槛/领取后有效天数/库存                          |
| ListCoupons          | GET /api/v1/coupons                            | 优惠券列表（分页，免 JWT 浏览）                                       |
| ClaimCoupon          | POST /api/v1/coupons/{coupon_id}/claim         | 用户领取：CAS 扣库存防超发，生成待使用用户券                                 |
| ListUserCoupons      | GET /api/v1/users/{user_id}/coupons            | 用户持有优惠券（分页）                                              |
| UseCoupon            | POST /api/v1/user-coupons/{user_coupon_id}/use | 核销（order-service 结算经 gRPC 调用）：校验归属/状态/有效期/门槛/面额，CAS 置已使用 |
| ListRideCardProducts | GET /api/v1/ride-cards                         | 骑行卡套餐售卖列表（免 JWT，仅返回在售）                                   |
| PurchaseRideCard     | POST /api/v1/ride-cards/{product_id}/purchase  | 购买：建购卡单（待支付）并经 payment-service 建支付单，返回 payment_id        |
| ListUserRideCards    | GET /api/v1/users/{user_id}/ride-cards         | 用户持有骑行卡（过期状态惰性计算展示，不改库）                                  |
| ConfirmCardPaid      | 无（仅 gRPC）                                      | 购卡支付成功回调（payment-service 调用）：CAS 置购卡单已支付并激活骑行卡，幂等        |
| ApplyRideCardBenefit | 无（仅 gRPC）                                      | 结算应用骑行卡权益（order-service 调用）：选卡+算抵扣+原子扣次                  |

关键字段：`Coupon`（amount_cent 抵扣、threshold_cent 门槛、valid_days、stock）；`RideCardProduct`（code 唯一编码 monthly/weekly_count/single、ride_count 0=不限次、free_minutes 免费时长、overtime_discount_pct 超时折扣）；`ApplyRideCardBenefitRequest`（minutes 骑行时长、fee_cent 无卡计费、fee_free_cent 免费时长节点计费）。

## 3. 内部结构

kratos 单体分层（目录 `app/activity-service/`）：

- **biz 业务层**
  - `internal/biz/activity.go`：`ActivityUseCase`（优惠券）：`CreateCoupon` / `ListCoupons` / `ClaimCoupon`（CAS 扣库存）/ `UseCoupon`（归属/状态/有效期/门槛/面额校验 + CAS 核销）。
  - `internal/biz/ride_card.go`：`RideCardUseCase`（骑行卡）：`Purchase`（建购卡单+支付单）、`ConfirmPaid`（CAS 激活，幂等）、`ApplyBenefit`（优先级选卡 + `cardDiscount` 计算抵扣 + CAS 扣次）、`sortCardsByPriority`（有限次卡优先、剩余次数少者优先、先到期者优先）。权益规则：每次骑行前 `free_minutes` 分钟免费，超出按 `overtime_discount_pct` 折收取。
- **service 接口层**：`internal/service/activity.go`：proto 实现；`PurchaseRideCard`/`ListUserRideCards` 用户 ID 优先取 JWT，兼容请求体传入。
- **data 数据层**
  - `internal/data/data.go`：GORM 连接、`coupons` / `user_coupons` 表仓储（`DecrCouponStock`、`MarkUserCouponUsed` 原子操作）。
  - `internal/data/ride_card.go`：`ride_card_products` / `card_orders` / `user_ride_cards` 三表仓储与幂等种子数据（monthly/weekly_count/single 三个演示套餐）；`MarkCardOrderPaid`、`DecrRemainCount` CAS 实现。
  - `internal/data/grpc.go`：`NewPaymentClient`（地址取自 `clients.payment_addr`，为空返回 nil，购卡报「payment service unavailable」）。
- **server 层**：`internal/server/server.go`：HTTP/gRPC 注册与 `/healthz`；JWT 中间件，operation 白名单（`ListCoupons`、`ListRideCardProducts`）+ `InternalGRPCSkip` 免鉴权。
- **入口**：`cmd/main.go`：配置加载与依赖装配。
- **测试**：`test/activity_test.go`、`test/ride_card_test.go`、`test/helper_test.go`（fake repo/client 装配）。

## 4. 数据模型

基于 GORM（`AutoMigrate`，库 `qingju_activity`）：

- **coupons**（`data.go` `CouponPO`）：`id`(主键，雪花 ID)、`title`、`amount_cent`、`threshold_cent`、`valid_days`、`stock`（领取时 `WHERE stock>0` 原子减 1）、`created_at`/`updated_at`。
- **user_coupons**（`UserCouponPO`）：`id`、`coupon_id`(索引)、`user_id`(索引)、`status`(0=未使用 1=已使用 2=已过期)、`expire_at`（领取时刻 + valid_days，缺省 30 天）。核销为 CAS：`WHERE id+user_id+status=未使用` 置已使用，防并发重复核销。
- **ride_card_products**（`ride_card.go` `RideCardProductPO`）：`id`、`code`(唯一索引)、`title`、`price_cent`、`original_price_cent`、`valid_days`、`ride_count`(0=不限次)、`free_minutes`、`overtime_discount_pct`、`description`、`tag`、`status`(0=在售 1=下架)；启动时按 code 幂等种子（30 天畅骑卡 2500 分不限次、7 次周卡 990 分 7 次、单次骑行券 150 分）。
- **card_orders**（`CardOrderPO`）：`id`、`user_id`(索引)、`product_id`、`amount_cent`、`status`(0=待支付 1=已支付 2=已取消)、`payment_id`(索引)。状态机：待支付 → 已支付（`MarkCardOrderPaid` CAS `WHERE status=待支付`，并发回调只有一个成功，幂等）。
- **user_ride_cards**（`UserRideCardPO`）：`id`、`user_id`(索引)、`product_id`、`card_order_id`、`ride_count`(0=不限次)、`remain_count`、`status`(0=生效 1=次数用尽 2=已过期)、`start_at`、`expire_at`。扣次为 CAS：`WHERE id+status=生效+ride_count>0+remain_count>0+expire_at>now`，扣到 0 同步置次数用尽；过期状态在查询时惰性计算，不改库。

## 5. 依赖关系

**下游（客户端实现在 `internal/data/grpc.go`）**：

| 依赖                      | 地址                               | 用途                                                                          | 失败策略           |
|-------------------------|----------------------------------|-----------------------------------------------------------------------------|----------------|
| MySQL `qingju_activity` | `127.0.0.1:3306`                 | coupons / user_coupons / ride_card_products / card_orders / user_ride_cards | 强依赖            |
| payment-service gRPC    | `127.0.0.1:9103`（`payment_addr`） | 购卡建支付单（biz_type=ride_card）                                                  | 弱依赖，未配置时购卡直接报错 |
| Redis                   | `127.0.0.1:6379` db 6（配置段存在）     | 营销服务当前不直接依赖 Redis（`NewData` 未使用）                                            | 待确认            |

**上游（经 Grep 各服务 configs 与 `internal/data/grpc.go` 确认）**：

- payment-service：购卡支付成功后回调 `ConfirmCardPaid`（`clients.activity_addr`，`app/payment-service/internal/data/grpc.go:55`）。
- order-service：结算时调用 `UseCoupon`（核销券）与 `ApplyRideCardBenefit`（选卡+扣次）（`clients.activity_addr`，`app/order-service/internal/data/grpc.go:133`/`150`）。
- ai-service：`clients.activity_addr`（`app/ai-service/internal/data/grpc.go:66`）。

## 6. 关键流程

**购买骑行卡 → 激活 → 核销**：

1. 购买：`POST /api/v1/ride-cards/{product_id}/purchase`（JWT）→ `Purchase` 校验套餐在售 → 落库 `card_orders`（待支付）→ gRPC `CreatePayment`（mock 渠道、biz_type=ride_card）→ 回填 `payment_id` → 返回 `card_order_id` / `payment_id` / `amount_cent`。
2. 支付激活：前端凭 payment_id 调 payment-service mock confirm → payment 按 biz_type 路由 gRPC `ConfirmCardPaid` → `ConfirmPaid` 校验 payment_id 匹配后 CAS 置购卡单已支付 → 生成 `user_ride_cards`（status=生效、start_at=now、expire_at=now+valid_days、次数=ride_count）；重复回调返回 activated=false（幂等）。
3. 结算核销：还车后用户在结算页选卡 → order-service gRPC `ApplyRideCardBenefit` → `ApplyBenefit` 拉取生效持卡并按优先级排序（有限次卡优先、剩余次数少者优先、先到期者优先）→ `cardDiscount` 计算抵扣（时长 ≤ free_minutes 全免；超时按超出部分 × pct/100 四舍五入，抵扣=计费−应付）→ 有限次卡 CAS 扣次（失败换下一张卡）→ 返回 applied / user_ride_card_id / discount_cent。卡与优惠券互斥（order 侧保证用券结算不再调本接口）。

**优惠券链路**：运营建券 → 用户领取（CAS 扣库存）→ 结算时 order-service 调 `UseCoupon`：校验归属、未使用、未过期、订单金额达门槛且不小于面额 → CAS 置已使用并返回券模板抵扣金额。

## 7. 扩展点与已知限制

- 套餐管理接口已开放（2026-12-28）：`CreateRideCardProduct`（POST /api/v1/ride-cards/products）与 `SetRideCardProductStatus`（PUT /api/v1/ride-cards/products/{id}/status），均需 admin 角色；code 唯一索引冲突返回 409。删除套餐仍不支持。
- 优惠券接口未接 admin 鉴权细分（`CreateCoupon` 为运营侧但当前无 admin 校验，依赖网关/调用方约束，待确认）。
- 用户券过期状态（status=2）无后台翻转任务，仅在查询/核销时按 `expire_at` 即时判断；已过期券不改库。
- 免费时长以卡套餐 `free_minutes` 为唯一事实源（2026-12-28 收敛）：`ApplyRideCardBenefitRequest` 新增 `fee_params`（order 当前订单档位计费参数），activity 按每张卡的 free_minutes 自行计算免费节点费用，order 侧 `RideCardFreeMinutes` 硬编码已删除；`fee_params` 缺省时（历史调用方）回落旧字段 `fee_free_cent`。
- 抵扣计算依赖调用方（order-service）传入的 `fee_cent` / `fee_free_cent`，本服务不做计费复核。
- 回调激活失败已闭环（2026-12-28）：`ConfirmPaid` 对「已支付但卡缺失」的购卡单补偿补建卡（幂等：卡已存在直接返回），配合 payment 侧回调补偿扫描（未确认则周期重发）形成自愈闭环。
