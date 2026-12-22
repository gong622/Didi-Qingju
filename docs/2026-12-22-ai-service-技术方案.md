# ai-service（AI 骑行助手）技术方案

> 2026-12-22 评审记录。需求：为青桔共享单车新增 C 端 AI 智能体（定位/接入方式/落地形态已经用户确认：C 端骑行助手 + OpenAI 兼容真实 LLM API + 新增微服务）。实现按本文档落地，与代码不一致处以代码为准。

## 1. 需求覆盖度

| 需求点 | 实现 |
|---|---|
| 对话问答 | `POST /api/v1/assistant/chat`（非流式），会话与消息持久化 |
| 查订单/支付 | 工具 get_my_orders / get_order_detail / query_payment |
| 找车/还车点 | 工具 get_nearby_bikes / list_park_points |
| 优惠券/骑行卡 | 工具 get_my_coupons（模板联表）/ list_ride_cards |
| 计费答疑 | 工具 get_order_config + 系统提示词内计费规则说明 |
| 故障上报 | 工具 create_work_order（唯一写操作） |
| 小程序入口 | pages/assistant 四件套 + 我的页菜单项 |
| LLM 可配置 | conf.LLM（base_url/api_key/model/超时/轮数/窗口/提示词/兜底） |

## 2. 需求偏离度

- 追加 `degraded` 字段与兜底回复：骨架阶段无 Key 也能演示（用户未要求，属可用性增强）。
- order-service `GetOrderRequest` 增加 `user_id` 字段（向后兼容增量字段）、`GetOrder/ListUserOrders` 增加"JWT 优先、请求兜底"逻辑（对齐 activity-service 既有先例）：否则 ai-service 经内部 gRPC 无法携带用户身份查询订单。

## 3. 架构设计

第 8 个微服务，完全复用 order-service 骨架（biz 定义接口 + data 层 `kratosgrpc.DialInsecure` + 空地址降级；pkgauth/pkgmiddleware/pkgerrors/idgen/mysql 直接复用）。LLM 客户端为 data 层 net/http 手写 OpenAI 兼容实现（约 200 行，不引新依赖；不支持流式——骨架阶段不需要，留扩展点）。工具注册表在 biz 层，9 个工具 = JSON Schema + 执行函数，数据源为 5 个 gRPC 客户端。

## 4. 业务流程&状态设计

正常流：用户消息 → 建会话（或校验归属）→ 持久化 user 消息 → [LLM 补全 →（tool_calls? 执行工具→结果回填→循环，最多 5 轮）→ 文本回复] → 持久化 assistant 消息 → 返回。
异常流：LLM 出错/超时/未配置 → 兜底回复 + degraded=true；未知工具/工具执行失败 → `{"error":...}` 回填模型自行处理；轮数耗尽 → 固定话术；会话不存在/非本人 → 404。
无状态机（会话无生命周期流转），无幂等/卡死风险点（写操作仅建工单，重复提交产生多条工单，可接受）。

## 5. 数据模型设计

- `qingju_ai.conversations`：id(snowflake PK)、user_id(idx)、title(128)、created_at、updated_at。
- `qingju_ai.messages`：id(PK)、conversation_id(idx)、role(16)、content(text)、created_at。
- GORM AutoMigrate 建表（骨架阶段约定）；正式迁移 SQL 可后补 `deploy/sql/ai/`。

## 6. 数据库性能评估

单用户消息量小（对话轮次级别），总数据量 = 用户数 × 轮次，远低于分表阈值；查询模式固定（按 conversation_id / user_id 索引取最近 N 条）；无慢 SQL / 写热点。[需人工确认] 线上真实 DAU 下的量级预估。

## 7. 分布式设计

跨服务调用均为只读（除建工单），无一致性要求；工具失败以错误 JSON 回填、不重试（LLM 侧可自行换参数重试）；归属校验统一在服务端（会话 Find 带 user_id、支付单比对 UserID、订单查询由 order-service biz 二次校验）。

## 8. 外部依赖

LLM（OpenAI 兼容）：超时 20s、不重试、失败降级 FAQ；[需人工确认] 供应商 SLA。5 个内部服务：空地址自动降级，无强依赖。

## 9. 定时任务&异步处理

不涉及（无后台任务、无消息队列）。

## 10. 系统可用性（重点）

ai-service 单点无状态、可水平扩展；LLM 不可用不影响其余服务（兜底回复）；任一业务服务下线仅对应工具降级。熔断未做（骨架阶段），LLM 超时即熔断粒度。

## 11. 接口设计

首版 `/api/v1/assistant/*`，全量需 JWT；字段 snake_case（`httpjson.EnableProtoNames`）；gRPC 端口走 `InternalGRPCSkip` 与既有约定一致。无版本号（与全仓约定一致）。

## 12. 可观测性

kratos 默认 access log + biz/data 模块日志（LLM 失败、工具失败均有 Warn）；监控/告警未接入（与全仓现状一致）。

## 13. 安全性

JWT 鉴权；userID 服务端注入、模型参数不可传（越权核心防线）；工具白名单无资金操作；LLM 响应仅作文本返回、不入库执行；系统提示词明确禁止泄露他人信息。防刷未做（[需人工确认] 上线前建议加限流）。

## 14. 版本兼容（重点）

对既有系统唯一变更是 order-service：GetOrderRequest 新增 user_id 字段（proto3 新增字段向后兼容）、service 层"JWT 优先、请求兜底"（JWT 存在时行为完全不变，HTTP 用户不可伪造）。其余全部为新增文件。

## 15. 测试策略

- biz 层：fake LLM/仓库/客户端覆盖直答、工具循环、userID 注入、降级、轮数上限、未知工具、归属校验（`assistant_test.go`）。
- data 层：httptest 模拟 OpenAI 协议覆盖直答/工具调用/协议往返/错误映射/配置缺失（`llm_test.go`）。
- 回归：`go test ./app/order-service/...`（service 层改动）+ 全仓 build/vet。
- 联调：make infra + 逐服务拉起后 curl（见任务进度记录）。

## 16. 数据迁移&灰度策略

不涉及存量数据；新库 `qingju_ai` 由 AutoMigrate/建库脚本创建。回滚 = 下线 ai-service（其余服务零依赖它）。

## 17. 技术债务评估

已知债务：非流式（体验受限）、无限流、无 LLM 用量统计、订单详情工具内部走 ListUserOrders 过滤（低效但正确）、工具中间态消息不入库（跨轮上下文依赖最终回复文本）。均为骨架阶段有意取舍，扩展点清晰。

## 自检报告

- ✅ 通过 6 项：需求功能点均有实现、异常分支覆盖、接口符合项目约定（不强制版本号）、回滚方案明确、不涉及维度已标注、工具循环异常路径有单测。
- ⚠️ 需人工确认 3 项：
  - [ ] 数据量/性能：预估对话量级远低于分表阈值，请确认
  - [ ] LLM 供应商 SLA 与费用预算
  - [ ] 上线前是否需要对话接口限流与内容安全审核（骨架阶段未做）
- ⏳ 待验证 1 项：
  - [ ] 端到端联调（需用户配置 LLM Key 或先走兜底模式验证）
