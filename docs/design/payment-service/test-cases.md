# payment-service 测试用例
> 路标：[design.md](design.md) · 运行：`go test ./app/payment-service/...`

## 1. 已有自动化测试

测试位于 `app/payment-service/test/`（`payment_test.go`、`helper_test.go`，helper 提供用例内 fake repo/client 装配）。以下用例 ID 为本文档编号，函数与文件均真实存在（`Grep ^func Test` 核对）：

| 用例 ID | 测试函数 | 文件位置 | 覆盖点 |
| --- | --- | --- | --- |
| PAY-TC-001 | TestCreatePendingPayment | app/payment-service/test/payment_test.go:50 | 建单为待支付状态 |
| PAY-TC-002 | TestMockConfirmFlow | app/payment-service/test/payment_test.go:64 | mock 确认：待支付置成功并回调订单 |
| PAY-TC-003 | TestMockConfirmIdempotent | app/payment-service/test/payment_test.go:84 | 已成功支付单重复确认幂等返回 |
| PAY-TC-004 | TestMockConfirmOrderCallbackFailureNotBlocking | app/payment-service/test/payment_test.go:106 | 回调订单失败不阻断支付确认结果 |
| PAY-TC-005 | TestMockConfirmWrongChannel | app/payment-service/test/payment_test.go:122 | 非 mock 渠道拒绝 mock 确认 |
| PAY-TC-006 | TestRefundFlow | app/payment-service/test/payment_test.go:133 | 已成功支付单退款置已退款 |
| PAY-TC-007 | TestRefundPendingFails | app/payment-service/test/payment_test.go:151 | 待支付支付单不可退款 |
| PAY-TC-008 | TestClosePendingPayment | app/payment-service/test/payment_test.go:166 | 待支付支付单可关闭 |
| PAY-TC-009 | TestClosePaidPaymentFails | app/payment-service/test/payment_test.go:194 | 已成功支付单不可关闭 |
| PAY-TC-010 | TestMockConfirmRoutesRideCardToActivity | app/payment-service/test/payment_test.go:224 | biz_type=ride_card 回调路由至 activity |
| PAY-TC-011 | TestMockConfirmEmptyBizTypeDefaultsToOrder | app/payment-service/test/payment_test.go:245 | biz_type 为空兼容按 order 路由 |

## 2. 覆盖缺口与建议补充用例

以下均为**建议**用例（当前仓库无对应自动化测试），基于接口面与已知限制推导：

| 用例 ID | 场景 | 前置 | 步骤 | 预期 | 优先级 |
| --- | --- | --- | --- | --- | --- |
| PAY-TC-S01（建议） | 退款金额校验 | 存在已成功支付单（amount_cent=1000） | `Refund` 传 refund_amount_cent=1001 | 报错「refund amount exceeds paid amount」，状态不变 | 高 |
| PAY-TC-S02（建议） | 已关闭支付单再确认 | 已 Close 的待支付单 | 再调 `MockConfirm` | 报错不可确认，状态保持已关闭 | 中 |
| PAY-TC-S03（建议） | 关闭幂等 | 已 Close 的支付单 | 再次 `ClosePayment` | 幂等返回已关闭支付单，不报错 | 中 |
| PAY-TC-S04（建议） | ride_card 回调失败不阻断 | activity client 回调返回错误 | mock 确认 ride_card 支付单 | 确认成功返回已支付，仅记日志 | 高 |
| PAY-TC-S05（建议） | 建 pay 单非法参数 | 无 | `Create` 传 amount_cent=0 或负数、order_id/user_id<=0 | BadRequest 拒绝，不落库 | 中 |
| PAY-TC-S06（建议） | 客户端未配置降级 | order/activity client 均为 nil | mock 确认 order 与 ride_card 支付单各一笔 | 支付单置成功，记 Error 日志（业务侧不获知），不 panic | 中 |
