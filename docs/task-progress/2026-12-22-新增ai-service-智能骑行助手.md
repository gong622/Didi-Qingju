# 2026-12-22 新增 ai-service · AI 骑行助手

## 目标

为青桔共享单车新增第 8 个微服务 `ai-service`（HTTP 8107 / gRPC 9107，库 `qingju_ai`）：C 端骑行助手/智能客服，工具调用（Function Calling）模式，LLM 走 OpenAI 兼容协议（可配置，未配置走内置 FAQ 兜底）。小程序新增对话页与入口。技术方案见 `docs/2026-12-22-ai-service-技术方案.md`。

## 改动清单

- **新增**：`api/ai/v1/ai.proto`（Chat/ListConversations/ListMessages）、`app/ai-service/`（cmd / internal 四层 / configs / Dockerfile）。
  - biz：`assistant.go`（会话 + 工具循环主流程）、`tools.go`（9 个工具：查订单/订单详情/支付状态/附近车辆/还车点/优惠券/骑行卡/计费配置/故障报修）、`llm.go`（LLM 抽象）、`clients.go`（5 个服务客户端接口）。
  - data：`data.go`（conversations/messages 两表 AutoMigrate + 仓储）、`llm.go`（net/http 手写 OpenAI 兼容客户端）、`grpc.go`（5 个 DialInsecure 客户端，空地址降级）。
  - 测试：`internal/biz/assistant_test.go`（fake 全套：直答/工具循环/userID 注入/降级/轮数上限/未知工具/归属校验）、`internal/data/llm_test.go`（httptest 模拟 OpenAI 协议）。
- **修改**（对既有系统的唯一行为变更，向后兼容）：
  - `api/order/v1/order.proto`：`GetOrderRequest` 新增 `user_id` 字段。
  - `app/order-service/internal/service/order.go`：`GetOrder`/`ListUserOrders` 改为"JWT 优先、请求 user_id 兜底"（对齐 activity-service 既有先例），使内部 gRPC 调用方（ai-service）能携带用户身份查询；JWT 存在时行为不变。
  - `pkg/errors/errors.go`：新增 `AI_UNAVAILABLE` 错误码。
  - `Makefile`：SERVICES 追加 `ai-service`。
  - `deploy/docker/nginx/nginx.conf`：upstream qingju_ai + `location ^/api/v1/assistant`（读超时 60s）。
  - `deploy/docker/initdb/01-create-databases.sql`：建库 `qingju_ai`。
  - `README.md`：目录树、端口表、AI 骑行助手章节。
- **小程序**：`pages/assistant/` 四件套（气泡对话 + 快捷问题）、`app.json` 登记、`services/api.js` assistant 模块、我的页菜单入口。

## 关键设计决策

1. **userID 服务端注入**：工具执行时强制使用 JWT 解出的用户，模型参数不可指定 user_id —— 越权核心防线；单测覆盖。
2. **LLM 未配置即降级**：`base_url/api_key/model` 任一为空 → llm 客户端为 nil → 兜底回复 + `degraded=true`，无 Key 也能完整演示与联调。
3. **不引 SDK**：OpenAI 兼容协议手写最小客户端（tools/tool_calls/tool 消息全支持），零新依赖。
4. **非流式**：骨架阶段 wx.request + nginx 最简组合，流式留扩展点。

## 验证结果

- `go build ./...`、`go vet ./app/ai-service/...` 全部通过。
- `go test ./app/ai-service/... ./app/order-service/...` 全部通过（含 order-service 回归）。
- 端到端联调已执行（2026-12-22 日检会话）：`qingju_ai` 库补建后拉起 ai-service（bin/ai-service.exe，-conf app/ai-service/configs），经网关 8088 → nginx → 8107 实测 `POST /api/v1/assistant/chat`（兜底回复 + `degraded=true`，文案为 `defaultFallbackReply`）、`GET /api/v1/assistant/conversations`、`GET /api/v1/assistant/conversations/{id}/messages` 全部 200，会话与消息落库正常；直连 8107 同样通过。日检脚本已纳入 ai=8107 与 assistant 路由（9/9 PASS）。

## 遗留事项

- [x] 配置真实 LLM Key 后做端到端联调（2026-12-22 完成，见下）。
- [x] 未配 Key 时的运行态兜底链路联调（2026-12-22 已完成，见验证结果）。
- [ ] 小程序 pages/assistant 在微信开发者工具中实测一轮。
- [ ] 上线前评估：对话接口限流、内容安全、LLM 用量统计（见技术方案自检报告）。

## 真实 LLM 端到端联调（2026-12-22 补充）

- Key 配置：`app/ai-service/configs/config.yaml` 的 `llm` 段（base_url `https://api.deepseek.com/v1`、model `deepseek-flash`、api_key 本地填入**未提交**，勿提交密钥）。该 Key 下可用模型仅 `deepseek-flash` / `deepseek-v4-pro`（无 `deepseek-chat`）。
- 运行态：8100~8107 七服务（bin/ 下二进制后台运行）健康检查全部 UP，测试账号 13800001111/secret123 登录。
- 实测结果（直连 8107）：
  1. 查订单 → `get_my_orders` 真实调用 order-service，返回 10 条真实订单，模型组织为金额换算后的中文表格（4.2s）。
  2. 附近找车（带经纬度）→ `get_nearby_bikes` 两轮调用（默认 2km → 自主扩 5km），无车时正确给出建议而非编造。
  3. 未登录请求 → 401。
  4. 同会话追问"查还车点" → 上下文延续正确，`list_park_points` 返回 14 个真实还车点并结合上文位置分析。
  5. `GET /api/v1/assistant/conversations` 会话列表与标题截断正常。
