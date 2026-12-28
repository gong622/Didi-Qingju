# ai-service 测试用例
> 路标：[design.md](design.md) · 运行：`go test ./app/ai-service/...`

## 1. 已有自动化测试

测试位于 `app/ai-service/internal/biz/assistant_test.go`（用例层，mock 各客户端与 LLM）与 `app/ai-service/internal/data/llm_test.go`（OpenAI 兼容客户端，httptest mock server）。

| 用例 ID | 测试函数 | 文件位置 | 覆盖点 |
| --- | --- | --- | --- |
| AI-TC-001 | TestChatDirectReply | app/ai-service/internal/biz/assistant_test.go:128 | 无工具调用的直答流程：保存 user/assistant 消息、返回正文、degraded=false |
| AI-TC-002 | TestChatToolLoopInjectsUserID | app/ai-service/internal/biz/assistant_test.go:145 | 工具循环：查询类工具执行时 userID 由服务端注入（非模型参数），traces 记录 ok 状态 |
| AI-TC-003 | TestChatWorkOrderUsesJWTUser | app/ai-service/internal/biz/assistant_test.go:177 | 唯一写工具 create_work_order：reporter_id 使用 JWT 用户而非模型参数，防越权 |
| AI-TC-004 | TestChatLLMErrorDegradesToFallback | app/ai-service/internal/biz/assistant_test.go:194 | LLM 调用报错 → 返回内置兜底回复，degraded=true |
| AI-TC-005 | TestChatLLMNilDegrades | app/ai-service/internal/biz/assistant_test.go:211 | LLMClient 为 nil（三配置任一为空）→ 直接兜底降级 |
| AI-TC-006 | TestChatMaxRoundsExceeded | app/ai-service/internal/biz/assistant_test.go:219 | 模型连续发起工具调用超过 MaxToolRounds → 返回「问题复杂」固定提示，不再调用 LLM |
| AI-TC-007 | TestChatUnknownTool | app/ai-service/internal/biz/assistant_test.go:235 | 模型调用未注册工具 → 返回结构化错误 JSON（ok=false），循环不中断 |
| AI-TC-008 | TestChatEmptyMessageRejected | app/ai-service/internal/biz/assistant_test.go:247 | 空消息/空白消息 → BadRequest，不入库 |
| AI-TC-009 | TestListMessagesOwnership | app/ai-service/internal/biz/assistant_test.go:254 | 非会话归属人查询消息被拒（Find 按 id+user_id 归属校验） |
| AI-TC-010 | TestToolResultJSONSerializable | app/ai-service/internal/biz/assistant_test.go:265 | 工具结果 JSON 序列化失败返回占位错误串，不中断工具循环 |
| AI-TC-011 | TestLLMClientDirectReply | app/ai-service/internal/data/llm_test.go:37 | OpenAI 兼容客户端直答：POST {base_url}/chat/completions，解析 choices[0].message |
| AI-TC-012 | TestLLMClientToolCalls | app/ai-service/internal/data/llm_test.go:57 | 响应携带 tool_calls 时解析出 LLMToolCall{id,name,arguments} |
| AI-TC-013 | TestLLMClientToolResultRoundTrip | app/ai-service/internal/data/llm_test.go:78 | 第二轮请求中 assistant.tool_calls 与 role=tool（tool_call_id）消息按协议正确序列化 |
| AI-TC-014 | TestLLMClientAPIError | app/ai-service/internal/data/llm_test.go:110 | 响应体含 error.message → 返回 llm api error |
| AI-TC-015 | TestLLMClientBadStatus | app/ai-service/internal/data/llm_test.go:120 | 非 200 状态码 → 返回 unexpected status 错误 |
| AI-TC-016 | TestLLMClientIncompleteConfigReturnsNil | app/ai-service/internal/data/llm_test.go:129 | base_url/api_key/model 任一为空 → NewLLMClient 返回 nil（上层走兜底） |

运行命令：`go test ./app/ai-service/...`（16 个用例覆盖 biz 用例层与 LLM 客户端；未覆盖 service 层 HTTP 注册、data 层 GORM 仓储与各业务 gRPC 客户端真实链路）。

## 2. 覆盖缺口与建议补充用例

以下用例为**建议**，当前仓库尚无对应实现：

| 用例 ID | 场景 | 前置 | 步骤 | 预期 | 优先级 |
| --- | --- | --- | --- | --- | --- |
| AI-TC-017（建议） | 依赖客户端为空时对应工具降级 | 构造 UseCase 时某客户端传 nil | 触发对应工具（如 order 为 nil 调 get_my_orders） | 返回「xx-service 未配置，功能未启用」错误 JSON，ok=false，对话不中断 | 高 |
| AI-TC-018（建议） | query_payment 归属校验 | mock PaymentClient 返回他人支付单（UserID 不符） | 模型调用 query_payment | 返回「支付单不存在或无权查看」，不泄露他人支付信息 | 高 |
| AI-TC-019（建议） | conversation_id 归属校验（Chat 路径） | 用用户 B 的 JWT 传用户 A 的 conversation_id | 调用 `Chat(ctx, userID_B, convID_A, msg)` | repo.Find 双条件查询返回 NotFound，不写入 B 的消息 | 高 |
| AI-TC-020（建议） | 会话标题截断与多字节字符 | 首条消息超过 32 个字符（含 emoji/中文） | 新建会话（conversation_id=0） | 标题取前 32 个 rune，中文/emoji 按字符截断不乱码 | 中 |
| AI-TC-021（建议） | LLM 响应体超 4MB 截断 | mock server 返回 >4MB 响应体 | ChatCompletion 调用 | 读取被 LimitReader 截断 → 解析失败返回错误 → 上层兜底降级（degraded=true） | 中 |
| AI-TC-022（建议） | 端到端：nginx 超时与全链路降级 | 仅启动 ai-service + MySQL，其余服务与 LLM 均不配置 | POST /api/v1/assistant/chat（带合法 JWT） | 接口在 60s 内返回兜底回复（degraded=true），tool_traces 为空，服务不 panic | 中 |
