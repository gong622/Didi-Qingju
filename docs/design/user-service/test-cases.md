# user-service 测试用例
> 路标：[design.md](design.md) · 运行：`go test ./app/user-service/...`

## 1. 已有自动化测试

测试位于 `app/user-service/test/`，为无 DB 依赖的纯 biz/service 层单测（内存仓储）；`helper_test.go` 仅提供 `newTestLogger()` 等辅助函数，不含测试用例。函数与行号已用 `grep -n "^func Test"` 核对。

| 用例 ID | 测试函数 | 文件位置 | 覆盖点 |
|---|---|---|---|
| USER-TC-001 | `TestRegisterAndLogin` | app/user-service/test/user_test.go:61 | 注册成功返回 uid、重复注册报错、正确密码登录成功、错误密码登录失败 |
| USER-TC-002 | `TestRegisterInvalidPhone` | app/user-service/test/user_test.go:93 | 非法手机号（"12345"）注册被拒绝 |
| USER-TC-003 | `TestUpdateProfile` | app/user-service/test/user_test.go:100 | 更新昵称与头像生效 |
| USER-TC-004 | `TestWechatLoginMockMode` | app/user-service/test/user_test.go:114 | 演示模式 openid=`mock_<code>`、同 code 幂等返回同一用户、不同 code 生成新用户 |
| USER-TC-005 | `TestWechatLoginRequiresCode` | app/user-service/test/user_test.go:149 | 空 code 请求被拒绝 |
| USER-TC-006 | `TestWechatLoginWithClient` | app/user-service/test/user_test.go:165 | 注入 fake WxClient 后走真实 code2session 路径，二次登录命中 FindByOpenID |
| USER-TC-007 | `TestUserOwnershipGuard` | app/user-service/test/ownership_test.go:13 | 资料归属校验：本人读/写放行、他人读/写拒绝、admin 更新他人放行、未登录拒绝（防水平越权） |

## 2. 覆盖缺口与建议补充用例

以下均为**建议**（尚未实现），基于接口面与 design.md 已知限制推导：

| 用例 ID | 场景 | 前置 | 步骤 | 预期 | 优先级 |
|---|---|---|---|---|---|
| USER-TC-S01 | 密码过短拒绝注册 | 已构造 UserUseCase | 以 5 位密码调用 Register | 返回 BadRequest，不落库 | 高 |
| USER-TC-S02 | JWT 签发与 role 写入 | 已注册普通用户与 admin 用户 | 调 service 层 Login，解析返回 token 的 claims（role/expires_at） | role 分别为 user/admin，expires_at ≈ now+86400 | 高 |
| USER-TC-S03 | 微信 code2session 失败传导 | 注入返回错误的 fake WxClient | WechatLogin 携带合法 code | 返回 BadRequest（code2session 失败），不创建用户 | 中 |
| USER-TC-S04 | 并发同手机号注册 | 内存仓储/真库 | 两个 goroutine 同时注册同一手机号 | 仅一个成功；另一个得到友好错误而非 Internal（依赖 uniqueIndex 兜底的行为待确认） | 中 |
| USER-TC-S05 | 更新资料空字段不覆盖 | 已有昵称/头像的用户 | UpdateProfile 仅传昵称、头像传空串 | 头像保持原值不被清空（biz 层仅非空才更新） | 中 |
| USER-TC-S06 | HTTP 端到端鉴权 | 启动 HTTP server + 真库 | 未带/携带过期 JWT 请求 GET `/api/v1/users/{id}` | 401/403；Register/Login/WxLogin 免鉴权可达 | 低 |
