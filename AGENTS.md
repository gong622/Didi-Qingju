# AGENTS.md · 项目总路标

本文件是 qingju-bike（青桔共享单车）的**渐进式披露入口**，同时服务人与 Agent。这套分层文档是项目的**静态知识库导航目录**：它不要求每次对话加载全部文档，原则是——**需要哪一层，才切入哪一层**。文档路标链条（由总到细）：

```
AGENTS.md（项目总路标） → docs/prd/README.md（PRD 总地图） → docs/architecture.md（架构总览）
    → docs/design/<service>/design.md（模块设计） → docs/design/<service>/test-cases.md（测试用例）
```

### 按需加载路由（什么时候往下翻哪一份）

| 你在做什么 | 加载哪些文档 | 到此为止 |
|---|---|---|
| 了解项目、评估方案、需求讨论 | 本文件 + [docs/prd/README.md](docs/prd/README.md) | ✅ 通常到此即可 |
| 架构 / 服务通信 / 端口 / 部署问题 | 再加载 [docs/architecture.md](docs/architecture.md) | ✅ 到此即可 |
| 具体模块开发、接口契约、表结构、Bug 定位 | 对应 [docs/design/](docs/design/)`<svc>-service/design.md` | 继续看同目录 test-cases.md |
| 改代码 / 写测试 / 验收 | 该模块 design.md + test-cases.md（先读已有用例，避免重复造用例） | — |
| Agent 开发 / 修 Bug | 另须按 [.agent/AGENT.md](.agent/AGENT.md)「任务前置规则」拉起对应技能，文档按上表切入 | — |

下钻纪律：**默认只读本文件**；每次最多往下一层，当前层能回答就不继续翻；跨模块问题只并行打开涉及的几个 design.md，不加载全量。

所有深层细节以链接指向为准，本文件不重复维护；修改下层文档后只需同步这里的链接与一句话描述。

> 阅读约定：每层末尾都有「继续深入」指引，读者按需停留，不必读完全文。
> Agent / AI 协作者：任何开发或修 Bug 任务动手前，必须先读 [.agent/AGENT.md](.agent/AGENT.md) 并按任务类型拉起 `.agent/skills/` 本地技能，详见其「任务前置规则」。

---

## 第 0 层 · 项目是什么（30 秒）

- **目标**：共享单车出行平台的完整后端（Go 微服务单体仓库）+ 微信小程序前端，覆盖用户、车辆、骑行订单、支付、定位、运维检修、运营活动与 AI 骑行助手。
- **边界**：管理后端后台、真实支付渠道对接、运营数据分析不在当前范围；范围与阶段变化时同步 [docs/prd/README.md](docs/prd/README.md)「需求状态与演进」。
- **技术栈**：Go >= 1.26 + go-kratos v2；GORM + MySQL（每服务独立库）、Redis（GEO）、Kafka（弱依赖）、JWT、雪花 ID；前端为原生微信小程序。
- **当前阶段**：骨架 + 业务迭代期，部分逻辑为最小实现（mock 支付、简单计费），留有清晰扩展点。
- **读者是谁**：新成员看第 1 层跑起来；协作者看第 2 层改对代码；维护者看第 3 层管好体系。

---

## 第 1 层 · 新成员：先跑起来

唯一权威入口是 [README.md](README.md)（环境要求、快速开始、联调 curl 示例）。最小路径：

```bash
make infra          # mysql/redis/kafka 基础设施，自动建库
make proto          # 生成 proto 代码（生成物已 gitignore）
make build && make test
make run SVC=user-service   # HTTP 8100 / gRPC 9100，健康检查 /healthz
```

小程序：微信开发者工具导入 `miniapp/`，默认经统一网关 `http://127.0.0.1:8088` 访问后端（nginx 路由见 `deploy/docker/nginx/`）。

**继续深入**：想理解服务怎么分工 → 第 2 层；遇到环境/端口问题 → README「服务端口约定」。

---

## 第 2 层 · 协作者：架构、约定与协作流程

### 2.1 架构与模块划分

| 模块 | 位置 | 职责 |
|---|---|---|
| 接口定义 | `api/<service>/v1/*.proto` | 全服务 proto 统一管理，含 `common/v1` 公共消息体 |
| 服务实现 | `app/<service>/` | 8 个服务（user / bike / order / payment / location / operation / activity / ai），各自独立：cmd + internal(conf·biz·data·service·server) + configs + test |
| 公共组件 | `pkg/` | auth（JWT）、middleware、mysql/redis 封装、kafka、idgen、geo、errors、utils——**无业务逻辑** |
| 前端 | `miniapp/` | 原生小程序骨架，配置在 `miniapp/config/env.js`，请求统一走 `services/request.js` |
| 部署 | `deploy/` | docker（compose + nginx + 建库脚本）/ k8s（base + services） |
| 脚本 | `scripts/` | proto-gen.sh、migrate.sh |

关键架构约定（详情见 README 对应章节）：

- 服务端口：HTTP 8100~8107 / gRPC 9100~9107 / 每服务独立数据库 `qingju_*`（表见 README）。
- 服务间通信统一 gRPC：biz 层定义客户端接口，data 层实现，地址来自 `configs` 的 `clients` 段，**空地址=未启用自动降级**；内部凭证校验（`pkg/auth.InternalGRPCSkipWithToken`，各服务 `auth.internal_token` 须一致；置空回退免鉴权）。
- 配置分层：`config.yaml` 基础 + `config.<APP_ENV>.yaml` 增量覆盖。
- 跨服务编排现状：order-service 开单/还车联动 bike-service 与 payment-service；ai-service 以 Function Calling 查询各业务服务。

### 2.2 关键约定与规范（协作者必须知道）

| 主题 | 规则文件 | 要点 |
|---|---|---|
| 代码规范 | [.agent/common/coding.md](.agent/common/coding.md) | 函数 ≤50 行、文件 ≤300 行、嵌套 ≤3 层等硬约束 |
| Git 提交 | [.agent/common/git-commit.md](.agent/common/git-commit.md) | `<type>(scope): <summary>`，中文摘要 ≤50 字 |
| 需求编号 | [.agent/common/commit-convention.md](.agent/common/commit-convention.md) | 提交需关联需求编号，缺失时先确认 |
| Bug 修改 | [.agent/common/bug-fix.md](.agent/common/bug-fix.md) | 先根因后修复，附回归证据 |
| 单元测试 | [.agent/common/unit-testing.md](.agent/common/unit-testing.md) | 覆盖关键路径/边界/错误路径，expected 在前 |
| 代码审查 | [.agent/common/code-review.md](.agent/common/code-review.md) | 提交前审查暂存差异 |
| 敏感文件 | [.agent/common/sensitive-files.md](.agent/common/sensitive-files.md) | Schema、根配置、CI、密钥等改动需先确认 |

### 2.3 协作与贡献流程

按任务类型走对应技能（入口均为 `SKILL.md`）：

| 任务类型 | 技能 | 关联规则 |
|---|---|---|
| 新功能 / 技术方案 | [.agent/skills/design-review/SKILL.md](.agent/skills/design-review/SKILL.md) | [design-review.md](.agent/common/design-review.md) |
| 修 Bug / 排查 | [.agent/skills/bug-triage/SKILL.md](.agent/skills/bug-triage/SKILL.md) | [bug-fix.md](.agent/common/bug-fix.md) |
| 需求评审 / 澄清 | [.agent/skills/requirement-review/SKILL.md](.agent/skills/requirement-review/SKILL.md) | [requirement-review-custom.md](.agent/common/requirement-review-custom.md) |
| 规范 / 规则变更 | [.agent/skills/sync-standards/SKILL.md](.agent/skills/sync-standards/SKILL.md) | [sync-standards.md](.agent/common/sync-standards.md) |

改动落点速查：

- **改接口**：改 `api/<service>/v1/*.proto` → `make proto` → service 层补实现。
- **新增跨服务依赖**：目标服务 proto 加 RPC → 依赖方 `internal/data/grpc.go` 加客户端 → biz 层注入接口 → `clients` 段填地址。
- **数据库演进**：骨架期 GORM AutoMigrate；正式迁移 SQL 放 `deploy/sql/<service>/*.sql`（0001_xxx.up/down.sql），经 `scripts/migrate.sh` 执行；Schema 变更需先确认。

**继续深入**：改具体服务前读该服务 `app/<service>/internal/` 各层与 `configs/`；AI 助手细节见 README「AI 骑行助手」章节。

---

## 第 3 层 · 维护者：深层文档与知识沉淀

### 3.1 文档地图（分级导航）

| 层级 | 位置 | 内容 | 更新时机 |
|---|---|---|---|
| 入口 | 本文件 + [README.md](README.md) | 总路标 / 运行与接口事实 | 结构变化、接口/端口变化时 |
| PRD 总地图 | [docs/prd/README.md](docs/prd/README.md) | 产品定位、角色、核心用户旅程、各服务需求要点索引 | 需求/业务流程变化时 |
| 架构总览 | [docs/architecture.md](docs/architecture.md) | 全局架构、服务/端口/依赖、通信与数据架构、端到端时序 | 架构/通信/部署拓扑变化时 |
| 模块设计 | `docs/design/<service>/design.md` | 单服务职责、接口、数据模型、依赖、关键流程（8 个服务） | 该服务设计变化时 |
| 测试用例 | `docs/design/<service>/test-cases.md` | 单服务已有自动化测试清单 + 覆盖缺口与建议用例 | 新增/变更用例时 |
| Agent 规则 | [.agent/AGENT.md](.agent/AGENT.md) | 代理工作方式、指令优先级、授权边界 | 工作方式变化时 |
| 公共规则 | `.agent/common/*.md` | 各专项规范唯一维护源 | 规则变更时（走 sync-standards） |
| 技能流程 | `.agent/skills/*/SKILL.md` | 四类任务的标准流程 | 流程演进时 |
| 学习沉淀 | `.agent/learning/{bugs,decision,features,quality,tips}/` | 有证据的经验记录，不能自动覆盖公共规则 | 出现可复用经验时 |
| 模板 | `.agent/templates/*.md` | 规则/学习/方案/评审模板 | 模板调整时 |
| 任务进度 | `docs/task-progress/*.md` | 按日期记录阶段性交付 | 阶段完成时 |
| 技术方案 | `docs/*.md`（如 `2026-12-22-ai-service-技术方案.md`） | 专项方案全文 | 新方案立项时 |
| 部署运维 | `deploy/`、`Makefile`、`scripts/` | 环境与发布事实 | 部署拓扑变化时 |

### 3.2 维护原则

- **单一事实源**：同一约定只在一处维护；本文件只放「一句话描述 + 链接」，与下层文档冲突时以下层为准并回改本文件。
- **变更纪律**：改规则/流程走 `sync-standards` 技能，检查 `common/` 与本文件一致性；学习记录按 `auto-learning` 规则沉淀到 `learning/`。
- **文档门槛**：仅在用户要求、规范要求或具长期协作价值时新增文档，避免过程流水账（见 `.agent/AGENT.md`「文档与交付」）。
- **验证事实**：需求与验证命令以 README 和 Makefile 为准，不虚构运行结果。

---

*本文件结构变化时请同步更新第 3.1 节地图；发现链接失效或描述过期，按第 3.2 节纪律修正。*
