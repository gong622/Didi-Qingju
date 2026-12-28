# activity-service 测试用例
> 路标：[design.md](design.md) · 运行：`go test ./app/activity-service/...`

## 1. 已有自动化测试

测试位于 `app/activity-service/test/`（`activity_test.go`、`ride_card_test.go`、`helper_test.go`，helper 提供用例内 fake repo/client 装配）。以下用例 ID 为本文档编号，函数与文件均真实存在（`Grep ^func Test` 核对）：

| 用例 ID | 测试函数 | 文件位置 | 覆盖点 |
| --- | --- | --- | --- |
| ACT-TC-001 | TestClaimCoupon | app/activity-service/test/activity_test.go:71 | 领取优惠券生成待使用用户券 |
| ACT-TC-002 | TestCreateCouponValidation | app/activity-service/test/activity_test.go:96 | 建券参数校验（title/amount） |
| ACT-TC-003 | TestUseCoupon | app/activity-service/test/activity_test.go:106 | 核销成功返回券模板与已使用状态 |
| ACT-TC-004 | TestUseExpiredCoupon | app/activity-service/test/activity_test.go:149 | 过期券不可核销 |
| ACT-TC-005 | TestUseCouponAmountExceedsOrderAmount | app/activity-service/test/activity_test.go:163 | 券面额超订单金额不可使用 |
| ACT-TC-006 | TestPurchaseCreatesPendingCardOrderAndPayment | app/activity-service/test/ride_card_test.go:142 | 购卡建待支付购卡单并关联支付单 |
| ACT-TC-007 | TestPurchaseOfflineProductFails | app/activity-service/test/ride_card_test.go:164 | 下架套餐不可购买 |
| ACT-TC-008 | TestConfirmPaidActivatesCardIdempotent | app/activity-service/test/ride_card_test.go:175 | 支付回调激活骑行卡，重复回调幂等 |
| ACT-TC-009 | TestApplyBenefitFreeWithinTwoHours | app/activity-service/test/ride_card_test.go:211 | 骑行时长在免费时长内全额抵扣 |
| ACT-TC-010 | TestApplyBenefitOvertimeHalfPrice | app/activity-service/test/ride_card_test.go:227 | 超时部分按折扣（五折）计算抵扣 |
| ACT-TC-011 | TestApplyBenefitPriorityCountedFirstThenExpiry | app/activity-service/test/ride_card_test.go:240 | 多卡优先级：有限次优先、剩余少优先、先到期优先 |
| ACT-TC-012 | TestApplyBenefitExhaustedCardSkipped | app/activity-service/test/ride_card_test.go:261 | 次数用尽的卡被跳过换下一张 |
| ACT-TC-013 | TestApplyBenefitUnlimitedCardNotConsumed | app/activity-service/test/ride_card_test.go:276 | 不限次卡核销不扣次数 |
| ACT-TC-014 | TestListUserCardsMarksExpiredLazily | app/activity-service/test/ride_card_test.go:293 | 过期状态惰性计算展示 |

## 2. 覆盖缺口与建议补充用例

以下均为**建议**用例（当前仓库无对应自动化测试），基于接口面与已知限制推导：

| 用例 ID | 场景 | 前置 | 步骤 | 预期 | 优先级 |
| --- | --- | --- | --- | --- | --- |
| ACT-TC-S01（建议） | 库存售罄防超发 | 券 stock=1 | 两个用户并发 ClaimCoupon | 仅一人成功，另一人报售罄（`DecrCouponStock` CAS） | 高 |
| ACT-TC-S02（建议） | 并发重复核销 | 用户持有可用券 | 并发两次 `UseCoupon` | 仅一次 CAS 成功，另一报「already used」 | 高 |
| ACT-TC-S03（建议） | 门槛校验 | 券 threshold_cent=500 | `UseCoupon` 传 order_amount_cent=400 | 报错不满足使用门槛，券保持未使用 | 中 |
| ACT-TC-S04（建议） | 回调 payment_id 不匹配 | 购卡单已绑定 payment_id=A | `ConfirmCardPaid` 传 payment_id=B | 报错 payment mismatch，购卡单保持待支付 | 中 |
| ACT-TC-S05（建议） | 无支付服务时购卡降级 | payment client 为 nil | `PurchaseRideCard` | 报「payment service unavailable」，购卡单残留待支付（待确认清理机制） | 中 |
| ACT-TC-S06（建议） | 过期卡不参与核销 | 用户持卡已过 expire_at | `ApplyRideCardBenefit` | applied=false（`ListActiveCardsWithProduct` 按 expire_at 过滤） | 高 |
