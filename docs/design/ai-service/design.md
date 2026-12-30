# ai-service 模块设计
> 路标：[PRD 总地图](../../prd/README.md) · [架构总览](../../architecture.md) · [测试用例](test-cases.md)

## 1. 职责与边界

ai-service 是 LLM 骑行助手服务（`AssistantService`，定义于 `api/ai/v1/ai.proto`）：面向小程序用户提供自然语言对话，内部以 OpenAI 兼容协议调用大模型，并通过 Function Calling 经 gRPC 查询各业务服务（订单/支付/车辆/营销/运维），在服务端完成多轮工具调用后一次性返回非流式回复。用户身份一律由服务端从 JWT 注入（`pkgauth.UserID(ctx)`），请求体不可指定 user_id，杜绝越权；LLM 未配置或调用失败时返回内置 FAQ 兜底回复（`degraded=true`），接口永远可用。

## 2. 对外接口

服务 `AssistantService`（HTTP 端口 8107 / gRPC 端口 9107，MySQL 库 `qingju_ai`；小程序经 8088 nginx 以 `proxy_read_timeout 60s` 转发 `/api/v1/assistant`）：

| RPC 名 | HTTP | 说明 |
| --- | --- | --- |
| Chat | POST `/api/v1/assistant/chat` | 发送一条用户消息（`conversation_id`=0 表示新建会话），返回 `ChatReply{conversation_id, reply, tool_traces[], degraded}`；服务端内部完成最多 `max_tool_rounds`（默认 5）轮工具调用 |
| ListConversations | GET `/api/v1/assistant/conversations` | 当前用户历史会话列表，按 updated_at 倒序分页 |
| ListMessages | GET `/api/v1/assistant/conversations/{conversation_id}/messages` | 会话内消息列表（仅 user/assistant 文本，工具中间态不入库），仅会话归属人可查 |

关键字段：`ChatRequest{conversation_id, message}`（message 非空）；`ToolTrace{name, arguments, ok}`；`degraded=true` 表示返回的是兜底回复。需登录（JWT），gRPC 服务间回调免鉴权（本服务 gRPC 面当前无内部调用方）。

## 3. 内部结构

标准 go-kratos 四层结构，位于 `app/ai-service/internal/`：

- **service 层** `internal/service/assistant.go`：`AssistantService` 实现 3 个 RPC；`Chat` 的 userID 取自 `pkgauth.UserID(ctx)`（JWT），分页参数缺省 1/20。
- **biz 层用例** `internal/biz/assistant.go`：`AssistantUseCase` 会话管理 + 工具调用主循环 `runToolLoop`（最多 MaxToolRounds=5 轮，无工具调用即结束）；会话标题取首条消息前 32 个字符；历史窗口 `MaxHistoryMessages=20`；内置系统提示词（金额单位分→元换算、只依据工具数据回答、不做资金操作）与兜底回复常量。
- **biz 层工具注册表** `internal/biz/tools.go`：`buildTools()` 固定顺序注册全部 9 个工具（JSON Schema + 执行函数）；依赖客户端为 nil 的工具执行时返回「xx-service 未配置，功能未启用」。
- **biz 层客户端抽象** `internal/biz/clients.go`：`OrderClient` / `PaymentClient` / `BikeClient` / `ActivityClient` / `OperationClient` 五个接口与 DTO（`OrderSummary`、`PaymentInfo`、`NearbyBikeInfo`、`ParkPointInfo`、`UserCouponInfo`、`CouponTemplate`、`RideCardProductInfo`、`OrderConfigInfo`）。
- **biz 层 LLM 抽象** `internal/biz/llm.go`：`LLMClient` 接口与 OpenAI 兼容消息/工具协议结构（`LLMMessage`/`LLMToolCall`/`LLMTool`/`LLMRequest`/`LLMResponse`）。
- **data 层** `internal/data/data.go`：`ConversationPO`（表 `conversations`）与 `MessagePO`（表 `messages`）GORM 模型及 `conversationRepository`（Create/Find（按 id+user_id 归属校验）/ListByUser/AppendMessage/ListMessages）；AutoMigrate 建表；ai-service 暂不依赖 Redis。
- **data 层 gRPC 客户端** `internal/data/grpc.go`：`dial` 通用建连（地址为空返回 nil），五个客户端分别对接 order/payment/bike/activity/operation 服务。
- **data 层 LLM 实现** `internal/data/llm.go`：`openaiClient` 用 net/http 手写最小实现，仅 `{base_url}/chat/completions` 非流式；`base_url/api_key/model` 任一为空返回 nil（走兜底）；默认单次请求超时 20s，响应体限读 4MB。
- **server 层** `internal/server/server.go`：HTTP/gRPC 注册，`/healthz` 健康检查；HTTP 面向用户需 JWT 登录，gRPC 免鉴权（`InternalGRPCSkip`）。

装配入口在 `app/ai-service/cmd/main.go`（wire 注入）。

### Function Calling 工具清单（全部 9 个）

| 工具名 | 下游服务 | 下游 gRPC 方法 | 说明 |
| --- | --- | --- | --- |
| get_my_orders | order-service | ListUserOrders | 查询本人订单列表，可按状态过滤（0=骑行中 1=已完成 2=已取消） |
| get_order_detail | order-service | GetOrder | 按订单 ID 查详情（仅本人订单） |
| get_order_config | order-service | GetOrderConfig | 计费运营配置（节假日、强制还车挪车费） |
| query_payment | payment-service | QueryPayment | 查支付状态，工具层校验支付单归属（UserID 不符即返回无权查看） |
| get_nearby_bikes | bike-service | GetNearbyBikes | 按经纬度查附近可用车辆（radius_km 默认 2） |
| list_park_points | bike-service | ListParkPoints | 还车点（P 点）列表，仅返回启用（status=0）的点 |
| get_my_coupons | activity-service | ListUserCoupons + ListCoupons | 本人优惠券，工具层联表补模板标题/抵扣金额/门槛 |
| list_ride_cards | activity-service | ListRideCardProducts | 在售骑行卡套餐 |
| create_work_order | operation-service | CreateWorkOrder | **唯一写操作**：提交故障检修工单（type=0），reporter_id 为 JWT 用户 |

## 4. 数据模型

核心表（GORM 模型，`app/ai-service/internal/data/data.go`）：

**conversations** — 会话表：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | int64 (primaryKey) | 会话 ID，`pkg/idgen.Next()` 生成 |
| user_id | int64, index | 归属用户（查询均按 user_id 过滤） |
| title | varchar(128) | 首条消息前 32 字符截断 |
| created_at / updated_at | time | 创建/更新时间 |

**messages** — 消息表（仅持久化 user/assistant 文本，工具中间态不入库）：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | int64 (primaryKey) | 消息 ID |
| conversation_id | int64, index | 所属会话 |
| role | varchar(16) | user / assistant |
| content | text | 消息文本 |
| created_at | time | 创建时间 |

## 5. 依赖关系

**下游依赖（`clients.*` 为空即该依赖停用，对应工具自动降级）：**

- order-service（gRPC `127.0.0.1:9102`）、payment-service（9103）、bike-service（9101）、activity-service（9106）、operation-service（9105）。
- LLM：OpenAI 兼容协议（`llm.base_url/api_key/model`，自动拼接 `/chat/completions`；示例 DeepSeek/通义见 `app/ai-service/configs/config.yaml` 注释），三配置任一为空即未接入，走内置 FAQ 兜底。
- MySQL（库 `qingju_ai`）。

**上游调用方：**

- 小程序经 8088 nginx：`deploy/docker/nginx/nginx.conf` 将 `^/api/v1/assistant(/|$)` 转发到 `qingju_ai`（`server host.docker.internal:8107`），读超时放宽 60s；HTTP 需 JWT 登录。
- 仓库内无其他服务调用 ai-service gRPC（已 Grep 全部服务 configs 确认，无 `ai_addr` 配置）。

## 6. 关键流程

### chat → 工具循环 → 兜底降级

```
小程序 POST /api/v1/assistant/chat（JWT）
  → AssistantService.Chat：userID = pkgauth.UserID(ctx)（服务端注入，请求体无 user_id）
  → AssistantUseCase.Chat：
      message 去重空校验（空 → BadRequest）
      → ensureConversation：conversation_id=0 则新建会话（标题=首条消息前 32 字）；
        >0 则 repo.Find(id, userID) 归属校验（不属于本人 → NotFound）
      → AppendMessage(user) 入库 → ListMessages 取最近 20 条历史
      → runToolLoop（最多 5 轮）：
          ├─ llm == nil（三配置任一为空）→ 直接返回兜底回复，degraded=true
          ├─ LLMClient.ChatCompletion（OpenAI 兼容 /chat/completions，tool_choice=auto）
          ├─ 无 ToolCalls → 返回正文，degraded=false，循环结束
          └─ 有 ToolCalls → 逐个 execTool：
                未知工具 → 结构化错误 JSON（ok=false）
                执行失败 → 错误 JSON 供模型理解（ok=false）
                成功 → 结果 JSON（ok=true），userID 一律由服务端注入
                结果以 role=tool 消息回填，进入下一轮
          超过轮数上限 → 固定话术「问题比较复杂…」提示换问法（degraded=false）
      → runToolLoop 出错/空回复 → FallbackReply，degraded=true
      → AppendMessage(assistant) 入库（失败仅 Warn，不影响返回）
  → 返回 ChatReply{conversation_id, reply, tool_traces, degraded}
```

### 故障报修写操作（唯一写工具）

```
用户描述车辆故障 → 模型按系统提示词先向用户确认车辆编号与故障描述
  → 模型发起 create_work_order{bike_no, description}
  → toolCreateWorkOrder：operation-service 未配置则 errDisabled；已配置则
     gRPC CreateWorkOrder{bike_no, type=0, reporter_id=JWT userID, description}
  → operation-service 落库 work_orders 并联动 bike-service 置车辆故障
  → 返回 {work_order_id, message:"工单已提交"} 给模型组织最终回复
```

## 7. 扩展点与已知限制

- **依赖可插拔**：五个业务客户端与 LLM 均可独立为空，接口不报错、对应工具/回复自动降级，天然支持本地最小化启动。
- **非流式回复**：仅实现 `/chat/completions` 非流式，长回复全靠 HTTP 超时放宽（nginx 60s / HTTP server 30s / LLM 单次 20s）；无 SSE/流式输出。
- **工具循环上限**：单次对话最多 5 轮工具调用，超限返回固定提示，模型无法继续深挖。
- **写操作面窄**：助手仅能创建报修工单，不做任何转账/退款/改价等资金操作（系统提示词明确禁止）；涉及资金纠纷引导拨打客服热线 400-000-0000。
- **LLM 响应体限读 4MB**：超长响应截断解析失败 → 兜底降级。
- **工具结果仅作为中间态**：tool_traces 仅回传给前端展示，不落库；messages 表无外键关联校验（待确认是否需要清理策略，历史消息目前无过期/归档机制）。
- **会话归属依赖 Find 双条件**：跨用户访问他人会话返回 NotFound，已由单测覆盖；但 ListConversations 无标题模糊搜索，会话多时检索不便。
