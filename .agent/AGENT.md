# 青桔共享单车（qingju-bike）Agent 规则体系

本规则体系服务于 `D:/codebudd/is/Didi-Qingju-main`（qingju-bike）项目，约束代理在当前项目中的默认工作方式，Superpowers 按任务需要启用，不默认进入完整流程。

## 任务前置规则（最高优先级）

对本项目进行任何开发或修 Bug 任务时，必须在开始动手前依次完成：

1. 先读取并遵守本文件（`.agent/AGENT.md`）及其引用的相关公共规则（`common/` 下对应条目）。
2. 再按任务类型拉起 `.agent/skills/` 下的本地技能（读取对应 `SKILL.md` 并执行）：
   - 修 Bug / 问题排查 → [skills/bug-triage/SKILL.md](skills/bug-triage/SKILL.md)
   - 新功能 / 技术方案 → [skills/design-review/SKILL.md](skills/design-review/SKILL.md)
   - 需求评审 / 需求澄清 → [skills/requirement-review/SKILL.md](skills/requirement-review/SKILL.md)
   - 规范或规则变更 → [skills/sync-standards/SKILL.md](skills/sync-standards/SKILL.md)
3. 同时按需调用会话中可用的用户级技能（Skill 工具，如 dev-expert / dev-god 等）：与本地技能叠加执行，用户技能负责通用工程方法，本地技能负责项目流程，二者不互斥。
4. 无法归入以上类别的任务，至少完成第 1 步并在回复中说明所用技能或未适用的原因。

未完成前置读取即开始改代码视为违反本规则；只读咨询类问答可豁免。

## 项目概览

- 项目名称：qingju-bike（青桔共享单车），Git 单体仓库，当前主开发分支以仓库实际状态为准（曾在 `test` 分支开发）。
- 技术栈：Go >= 1.26 + go-kratos v2 微服务；GORM + MySQL（每服务独立库）、Redis（GEO 附近车辆）、Kafka（弱依赖封装，启动不依赖）、JWT 鉴权（全服务共用 `auth.secret`）、雪花 ID。
- 前端：`miniapp/` 原生微信小程序骨架（微信开发者工具导入，配置在 `miniapp/config/env.js`）。
- 服务与端口（HTTP / gRPC / 数据库）：

  | 服务 | HTTP | gRPC | 数据库 |
  |---|---|---|---|
  | user-service | 8100 | 9100 | qingju_user |
  | bike-service | 8101 | 9101 | qingju_bike |
  | order-service | 8102 | 9102 | qingju_order |
  | payment-service | 8103 | 9103 | qingju_payment |
  | location-service | 8104 | 9104 | qingju_location |
  | operation-service | 8105 | 9105 | qingju_operation |
  | activity-service | 8106 | 9106 | qingju_activity |

- 目录约定：`api/` 全服务 proto 统一管理；`app/<service>/` 每服务独立（cmd / internal(conf·biz·data·service·server) / configs / test / Dockerfile）；`pkg/` 公共基础组件（无业务逻辑）；`deploy/`（docker/k8s）；`scripts/`；`third_party/` vendored proto。
- 服务间通信：统一 gRPC，biz 层定义客户端接口、data 层 `kratos grpc.DialInsecure` 实现，地址来自配置 `clients` 段（空地址=未启用，业务自动降级）。HTTP 面向用户需 `Authorization: Bearer <JWT>`；服务间 gRPC 内网调用免鉴权（`pkg/auth.InternalGRPCSkip`）。
- 配置分层：每服务 `configs/` 下 `config.yaml` 为基础，`config.<APP_ENV>.yaml` 增量覆盖（APP_ENV 默认 dev）。
- 骨架阶段业务为最小实现（mock 支付、简单计费等），留有清晰扩展点。

## 常用命令

```bash
make infra                     # 启动本地基础设施（mysql:3306 / redis:6379 / kafka:9092，自动建库）
make proto                     # 生成 proto 代码（生成物已 gitignore，不随仓库提交）
make build                     # 编译全部服务到 bin/
make test                      # 全部单元测试（等价 go test ./...）
make run SVC=user-service      # 本地运行单个服务
go test ./app/user-service/... # 单服务定向测试
# 健康检查: curl http://127.0.0.1:8100/healthz
# 数据库迁移: QINGJU_MYSQL_DSN=... bash scripts/migrate.sh <service> up
```

## 规则体系入口

目录采用 `common`、`learning`、`skills`、`templates`；规则模板统一放在 `templates`，不另建重复的 `rule` 目录。

- `common/`：公共规则的唯一维护源，执行相关任务前按需读取下表。
- `learning/`：已发生且有证据的 AI 学习记录，按主题分类，不能自动覆盖公共规则。
- `skills/`：项目执行流程，每个技能以 `SKILL.md` 为入口。
- `templates/`：规则、学习记录、技术方案和需求评审模板。

### 公共规则

- [Git 提交规则](common/git-commit.md)
- [需求编号约定](common/commit-convention.md)
- [代码审查规则](common/code-review.md)
- [Bug 修改规则](common/bug-fix.md)
- [单元测试生成规则](common/unit-testing.md)
- [经验自动沉淀规则](common/auto-learning.md)
- [编码规范](common/coding.md)
- [技术方案审核规则](common/design-review.md)
- [语言设置](common/language.md)
- [敏感文件修改提醒](common/sensitive-files.md)
- [规范同步规则](common/sync-standards.md)

### 学习记录

- [bugs](learning/bugs/README.md)：同类型 Bug 的触发条件、根因、修复方法和回归证据。
- [decision](learning/decision/README.md)：重要技术决策的背景、选项、取舍及后续复核条件。
- [features](learning/features/README.md)：新功能的目标、实现边界、关键入口和验收结果。
- [quality](learning/quality/README.md)：审查或修复中发现的可复用质量问题、识别方法及预防措施。
- [tips](learning/tips/README.md)：值得分享的 AI 参与方式、适用场景、效果与人工核验方法。

### 项目技能

- [Bug 修复流程](skills/bug-triage/SKILL.md)
- [技术方案生成与自检](skills/design-review/SKILL.md)
- [需求评审](skills/requirement-review/SKILL.md)
- [规范同步流程](skills/sync-standards/SKILL.md)

### 模板

- [规则模板](templates/rule.md)
- [学习记录模板](templates/learning.md)
- [Bug 模板](templates/bug.md)
- [功能模板](templates/feature.md)
- [技术决策模板](templates/decision.md)
- [质量模板](templates/quality.md)
- [协作技巧模板](templates/tip.md)
- [技术方案模板](templates/design.md)
- [需求评审模板](templates/requirement-review.md)

### 加载与维护

`.agent/AGENT.md` 是本项目自定义入口，不能假定工具会自动发现。使用时由会话明确引用本文件，或在工具支持的项目入口中引用；本次不修改工具配置或个人全局规则。项目技能位于自定义目录，按上述链接读取，不假定已安装到技能发现目录。

入口下方保留原有全局约束；专项细则维护在 `common/`，变更时按规范同步流程检查一致性。轻量文档任务做结构与引用验证，不强制进入完整实现流程。

## 指令优先级

1. 当前会话中用户的明确要求
2. 仓库自身规则、文档与约定
3. 本文件（含「任务前置规则」：开发/修 Bug 任务必须先读本文件并拉起 `.agent/skills/` 本地技能）
4. 相关 Superpowers / Skill 流程定义

## 工作原则

- 默认使用简体中文沟通，代码标识符使用英文，注释优先使用简洁中文。
- 采用满足质量要求的最短路径，优先局部修改，避免无关扩张。
- 开始前阅读相关代码、文档与项目规则，明确目标、边界、风险和验证方式。
- 只读分析可直接处理；轻量任务使用简短计划，不强制生成独立设计或计划文件。
- 中大型实现按需使用 brainstorming、writing-plans 和 implementation 流程。
- 问题排查先确认根因，再实施修复，优先使用 systematic-debugging。
- 用户明确要求持续推进时，执行到满足验收标准或出现真实阻塞。
- 多步任务维护清晰进度，同一时间仅保留一个进行中的步骤。
- 使用技能前阅读对应 SKILL.md，并在回复中说明所用技能。

## 修改与授权边界

- 默认可修改当前分支内与任务直接相关的应用代码、测试和局部文档，并新增少量配套文件。
- 删除文件、大规模重构、共享接口或类型、Schema、根配置、CI、依赖、环境模板、数据库与持久化变更，须先确认。
- Git 历史与远程操作、基础设施变更及超出任务范围的改动，须先确认。
- 不覆盖用户已有改动，不运行未经明确授权的破坏性命令。
- 不使用非 Git 工具操作 `.git`，不终止非当前任务启动的进程。
- 不将密钥或凭证硬编码进源码；数据库使用参数化查询，不用不可信输入拼接 Shell 或 SQL。

## 工程与验证

- 遵循 SOLID、DRY、关注点分离和 YAGNI，命名清晰，显式处理边界条件。
- 函数不超过 50 行，文件不超过 300 行，嵌套不超过 3 层，位置参数不超过 3 个，圈复杂度不超过 10，禁止魔法数字。
- 重构先保持行为不变，再改进结构；较大重构先拆分计划。
- 按行为影响、共享范围和回归风险选择定向验证、回归测试或 TDD。
- 测试覆盖关键路径、边界与错误路径；断言优先 expected 在前、actual 在后。
- 完成前执行相关验证与质量检查；遵循仓库要求的更严格门禁。
- 不虚构运行过的命令、退出码或测试结果；无法验证时说明原因，不声称通过、可提交或可合并。
- 提交信息采用 `<type>(scope): <summary>`；摘要用中文、动词开头、不超过 50 字、不加句号。

## 并行协作

- 先判断是否存在可独立验证、边界清晰且没有同文件写冲突的子任务，再决定是否并行。
- 共享类型、Schema、根配置、依赖、CI、迁移和应用总入口统一串行处理。
- 子任务遇到越界修改、依赖或写入冲突时停止并上报。
- 未获明确要求，子任务不得自行 merge、rebase、push 或清理 worktree。
- 子任务结束后统一检查冲突与依赖，完成整合验证，再判断整体任务是否完成。

## 文档与交付

- 仅在用户要求、项目规范要求或具有长期协作价值时新增文档，避免过程流水账。
- 当前仓库尚无 `docs/` 目录：项目文档默认放 `docs/`（新建时先告知用户）；任务进度类记录放 `docs/task-progress/`，学习记录统一放 `.agent/learning/`，不依赖个人机器绝对路径。
- 交付先给结论，再说明改动、验证结果、风险与下一步；文件引用使用绝对路径。
- 对反复有效的项目经验，按标题、触发信号、根因或约束、正确做法、验证方式和适用范围沉淀。

## 项目适配与触发

- 需求与验证命令以 `README.md` 和 `Makefile` 为准；需求编号缺少或版本歧义时请用户确认，不编造需求。
- 改 proto 的流程：改 `api/<service>/v1/*.proto` → `make proto` 重新生成 → service 层补实现；新增跨服务依赖：目标服务 proto 加 RPC → 依赖方 `internal/data/grpc.go` 加客户端 → biz 层注入接口 → 配置 `clients` 段填地址。
- 数据库演进：骨架阶段 GORM AutoMigrate 自动建表；正式迁移 SQL 放 `deploy/sql/<service>/*.sql`（0001_xxx.up.sql / .down.sql），经 `scripts/migrate.sh` 执行；涉及 Schema 变更按「修改与授权边界」先确认。
- 单服务联调时优先利用 `clients` 空地址自动降级，不强求启动全量服务；联调用 mock 支付渠道。
- Bug 排查加载 bug-triage；需求评审加载 requirement-review；技术方案加载 design-review；规则变更加载 sync-standards。
- 提交前审查暂存差异并检查规范一致性；阶段完成时按经验规则记录。此处是代理执行约定，不等同安装了工具 hooks。
- 项目额外评审要求放在 [需求补充](common/requirement-review-custom.md) 和 [方案补充](common/design-review-custom.md)，迁移时重新核实。
