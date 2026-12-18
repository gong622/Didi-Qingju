# users.open_id 空串撞唯一索引导致 admin 种子插入失败

- 日期: 2026-12-18
- 作者: 未知
- 分类: bug
- 项目: qingju-bike
- tags: gorm, mysql, unique-index, user-service, seed

## 问题描述

user-service 启动时种子管理员插入报 `Error 1062 (23000): Duplicate entry '' for key 'users.idx_users_open_id'`，服务 panic 无法启动。

## 根因

`UserPO.OpenID` 为 string 类型且带 uniqueIndex：非微信注册用户（手机号注册、admin 种子）OpenID 为空串 `''`，MySQL 唯一索引不允许多个 `''`（与多个 NULL 不同），任一存量行 `open_id=''` 或第二个非微信用户插入即冲突。

## 修复方式

`app/user-service/internal/data/data.go`：`UserPO.OpenID` 改为 `*string`（NULL 表示非微信用户）；`toPO` 在 `OpenID == ""` 时写 nil，`toBiz` 反向解引用。空串不再落库。

## 影响范围

仅 user-service 数据层（data.go）；`FindByOpenID` 行为不变（空 openid 仍直接返回未找到）。

## 预防措施

可空业务唯一键一律用指针类型映射，不用空串占位。

## 证据与验证

- 状态：已验证
- 证据位置：`.tmp-run-user.log`（修复前 panic 堆栈，已清理）；`app/user-service/internal/data/data.go`
- 验证：重启 user-service 后 `seed admin user` 日志正常、8100 healthz UP；admin/普通用户登录均返回正确 role
- 适用范围：qingju_user.users 表结构下有效；若未来迁移 SQL 显式建表需保留 open_id 可空

## 复现与确认

- 环境与触发步骤：本地 dev 库已有用户数据 + 启动 user-service 触发 seedAdminUser
- 期望结果：种子幂等插入成功
- 实际结果（修复前）：Duplicate entry '' panic
- 用户确认：待确认
- 关联 PRD：无
