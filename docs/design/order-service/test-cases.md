# order-service 测试用例
> 路标：[design.md](design.md) · 运行：`go test ./app/order-service/...`

## 1. 已有自动化测试

测试位于 `app/order-service/test/`（`order_test.go`、`auto_settle_test.go`、`settings_test.go`、`helper_test.go`，helper 提供用例内 fake repo/client 装配）。以下用例 ID 为本文档编号，函数与文件均真实存在（`Grep ^func Test` 核对）：

| 用例 ID | 测试函数 | 文件位置 | 覆盖点 |
| --- | --- | --- | --- |
| ORDER-TC-001 | TestCreateAndFinish | app/order-service/test/order_test.go:156 | 开单到还车全流程主路径 |
| ORDER-TC-002 | TestCreateValidatesBikeViaGRPC | app/order-service/test/order_test.go:186 | 开单经 gRPC 校验车辆状态 |
| ORDER-TC-003 | TestCreateRejectsOutOfFence | app/order-service/test/order_test.go:241 | 开锁位置不在运营区拒绝 |
| ORDER-TC-004 | TestFinishRejectsNonParkable | app/order-service/test/order_test.go:260 | 不在还车点且非强制时拒绝还车 |
| ORDER-TC-005 | TestFinishForceReturn | app/order-service/test/order_test.go:284 | 强制还车加收挪车费 |
| ORDER-TC-006 | TestFinishRejectsWrongOwner | app/order-service/test/order_test.go:344 | 订单归属校验防越权 |
| ORDER-TC-007 | TestCalculateFee | app/order-service/test/order_test.go:356 | 计费纯函数（档位/封顶/向上取整） |
| ORDER-TC-008 | TestFinishNonRidingOrder | app/order-service/test/order_test.go:401 | 非骑行中订单不可还车（状态机） |
| ORDER-TC-009 | TestConfirmPaidAndIdempotent | app/order-service/test/order_test.go:411 | 支付回调回写及幂等 |
| ORDER-TC-010 | TestFinishRecordsPaymentID | app/order-service/test/order_test.go:453 | 还车时建支付单并回填 payment_id |
| ORDER-TC-011 | TestFinishWithCouponDiscount | app/order-service/test/order_test.go:473 | 用券结算抵扣 |
| ORDER-TC-012 | TestFinishCouponCappedAtFee | app/order-service/test/order_test.go:501 | 券抵扣封顶为计费金额 |
| ORDER-TC-013 | TestFinishCouponServiceFailureKeepsRiding | app/order-service/test/order_test.go:526 | 券服务失败不污染订单状态（保持骑行中） |
| ORDER-TC-014 | TestEnsurePaymentCreatesForUnpaidOrder | app/order-service/test/order_test.go:574 | 补建支付单自愈入口 |
| ORDER-TC-015 | TestEnsurePaymentIdempotent | app/order-service/test/order_test.go:601 | 已有支付单/已支付时幂等返回 |
| ORDER-TC-016 | TestEnsurePaymentRejectsInvalidStates | app/order-service/test/order_test.go:622 | 非法状态（骑行中/已支付等）拒绝补建 |
| ORDER-TC-017 | TestFinishNoLongerAutoAppliesCard | app/order-service/test/order_test.go:664 | 还车时不再自动用卡（改由结算页显式选择） |
| ORDER-TC-018 | TestApplyRideCardFreeRideMarksPaid | app/order-service/test/order_test.go:684 | 卡全额免单：订单直接置已支付并关闭旧支付单 |
| ORDER-TC-019 | TestApplyRideCardPartialRecreatesPayment | app/order-service/test/order_test.go:731 | 卡部分抵扣：按卡后应付重建支付单 |
| ORDER-TC-020 | TestApplyRideCardToleratesCloseFailure | app/order-service/test/order_test.go:782 | 关闭旧支付单失败不影响抵扣主流程 |
| ORDER-TC-021 | TestApplyRideCardRejectsCouponOrderAndRidingOrder | app/order-service/test/order_test.go:808 | 与优惠券互斥、骑行中订单拒绝用卡 |
| ORDER-TC-022 | TestApplyRideCardWithoutActiveCardFails | app/order-service/test/order_test.go:837 | 无生效骑行卡时报错 |
| ORDER-TC-023 | TestPayAmountRideCardWithHandlingFee | app/order-service/test/order_test.go:853 | 卡免单 + 挪车费组合下的应付金额 |
| ORDER-TC-024 | TestSweepStaleOrders | app/order-service/test/auto_settle_test.go:24 | 超时骑行中订单自动结算 |
| ORDER-TC-025 | TestSweepStaleOrdersForce | app/order-service/test/auto_settle_test.go:62 | 车辆不在还车点时自动结算走强制还车 |
| ORDER-TC-026 | TestSweepStaleOrdersNoBikeClient | app/order-service/test/auto_settle_test.go:86 | 未配置 bike client 时按 (0,0) 非强制结算 |
| ORDER-TC-027 | TestSweepSkipsUnknownBike | app/order-service/test/auto_settle_test.go:102 | 车辆坐标不可得时跳过本单留待下轮 |
| ORDER-TC-028 | TestSweepIdempotent | app/order-service/test/auto_settle_test.go:119 | 扫单幂等（已结算订单不再处理） |
| ORDER-TC-029 | TestHasActiveOrderBiz | app/order-service/test/auto_settle_test.go:138 | 车辆骑行中订单查询（MQTT 守卫） |
| ORDER-TC-030 | TestSettingsRoundTripAndInit | app/order-service/test/settings_test.go:36 | 运营配置落库/读取/启动加载 |
| ORDER-TC-031 | TestSettingsRejectNonAdmin | app/order-service/test/settings_test.go:76 | 非 admin 访问配置接口拒绝 |
| ORDER-TC-032 | TestSettingsValidateInput | app/order-service/test/settings_test.go:87 | 节假日日期格式与挪车费 ≥0 校验 |
| ORDER-TC-033 | TestSettingsDefaultsWhenNoRepo | app/order-service/test/settings_test.go:98 | 未注入配置仓储时返回默认值 |

## 2. 覆盖缺口与建议补充用例

以下均为**建议**用例（当前仓库无对应自动化测试），基于接口面与已知限制推导：

| 用例 ID | 场景 | 前置 | 步骤 | 预期 | 优先级 |
| --- | --- | --- | --- | --- | --- |
| ORDER-TC-S01（建议） | 节假日费率档 | `SetHolidayDates` 配置当日为节假日 | 工作日配置节假日后调用 `CalculateFee` | 起步 1.8 元/封顶 18 元；周末档与配置互不覆盖 | 中 |
| ORDER-TC-S02（建议） | 最低收费兜底 | 构造计费+大额券后应付 < 50 分的订单并 Finish | 检查建支付单金额 | 应付按 `MinChargeCent=50` 分收取（卡全额免单除外） | 中 |
| ORDER-TC-S03（建议） | 车辆状态回写失败容忍 | bike client `SetBikeStatus` 返回错误 | Create / Finish 成功路径 | 订单仍创建/完成，仅记 Warn 日志（弱依赖降级） | 中 |
| ORDER-TC-S04（建议） | 并发 Finish 与扫单竞争 | 同一骑行中订单 | 用户还车与 SweepStaleOrders 并发执行 | 仅一方成功，另一方因状态校验失败仅日志 | 中 |
| ORDER-TC-S05（建议） | ListUserOrders 分页 | 已创建多笔订单 | 分页参数 pageNum/pageSize 边界（0/负数/超大页） | 缺省回落 1/20，返回 PageResponse total 正确 | 低 |
| ORDER-TC-S06（建议） | 建支付单失败后 EnsureOrderPayment 自愈 | payment client CreatePayment 首次失败 | Finish 后调 EnsureOrderPayment | 补建成功且回填 payment_id；二次调用幂等 | 高 |
