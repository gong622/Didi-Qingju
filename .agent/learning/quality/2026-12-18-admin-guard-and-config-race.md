# 新增公开接口的鉴权收口与包级可变配置的并发安全

- 日期: 2026-12-18
- 作者: 未知
- 分类: quality
- 项目: qingju-bike
- tags: authz, admin-guard, idor, data-race, code-review

## 问题模式

审查两轮交付时发现的共性质量缺陷（非单点 bug）：

1. **管理面鉴权遗漏**：bike-service 围栏/还车点 6 个 CRUD 均有 adminGuard，但同批新增的 `CreateBike` 复用了无鉴权的 `biz.Create` 而漏配守卫——同批接口鉴权不一致正是漏点高发区。
2. **IDOR（存量）**：`GetUser/UpdateUser` 直接透传路径 user_id，无 JWT uid 归属校验，可越权读他人手机号/改他人资料。
3. **包级可变配置并发写**：`holidayDates` map"先赋值后填充"+ 读者并发 → Go runtime fatal（不可 recover，进程崩溃）；裸 int64/int 配置读写为内存模型意义 data race。

## 识别方法

- 逐个列出新增公开 RPC 清单，与鉴权点一一对照（代理审查按清单核对，比通读更可靠）。
- 审查"复用已有 biz 方法暴露新 RPC"的入口：旧方法可能从未假设面向公网。
- 包级 `var` 可变状态 + HTTP 热更新接口 → 必查并发读写；map 尤其注意"构建过程可见"问题。

## 正确做法

- 管理接口守卫集中在 service 层 HTTP 入口（biz 方法可能被内部流程复用，不宜内嵌角色检查时）；新增管理 RPC 时先列清单再逐个配守卫。
- 资料类接口统一 `ownershipGuard`（本人或 admin 豁免）。
- 包级配置：RWMutex 串行化 + "局部构建完整快照再整体替换"；测试与生产同路径验证。

## 验证方式

- 每个守卫配 service 层单测（非 admin/admin/未登录三分支）。
- `-race` 是此类问题收口门槛（本机缺 gcc/CGO 未跑成，已列为缺口；有 gcc 环境补跑）。

## 适用范围

qingju-bike 及同构 go-kratos 项目；admin 角色鉴权体系（pkg/auth role）建立后新增接口均适用。
