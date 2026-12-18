# 管理端功能补齐（角色鉴权 + 运营配置 CRUD + 工单联动 + 配置化）

- 日期: 2026-12-18
- 作者: 未知
- 分类: feature
- 项目: qingju-bike
- tags: admin, rbac, jwt-role, operation-config, workorder-linkage

## 功能概述

补齐管理端四块能力：① JWT Claims 加 role（admin/user），user-service 种子管理员 13800000000/admin123；② bike-service 围栏/还车点/车辆管理端 CRUD（`/api/v1/operation/fences`、`/api/v1/operation/park-points`、`POST|GET /api/v1/bikes`）；③ operation-service 报修工单联动车辆状态（创建置故障、完成恢复 idle）+ 工单列表 reporter_id 服务端过滤；④ order-service 节假日/挪车费配置化（`operation_settings` 表 + `/api/v1/order-configs` 管理接口 + 热更新）。

## 关键设计决策

- 管理接口鉴权用 service 层显式 `auth.IsAdmin(ctx)` 检查而非全局中间件：实现简单、单测可注入、不影响 gRPC 内网免鉴权路径。
- 节假日/挪车费保持包级状态 + 持久化仓储，`CalculateFee` 纯函数签名不变；order-service 配置仓储经 `AttachSettings` 注入避免改动 14 处测试构造调用。
- 工单联动复用 bike proto 现有 `ReportBikeStatus`，operation-service 仿 order-service 的 data/grpc.go 模式新增客户端，空地址自动降级。

## 踩坑点

- users.open_id 空串撞唯一索引：admin 种子插入 panic，改 `*string` 可空映射修复（见 bugs/2026-12-18-users-openid-unique-empty-string.md）。
- Windows Git Bash curl 请求体含中文会按本地编码发送导致 proto 解码报 invalid UTF-8，冒烟脚本避免中文或走文件。

## 注意事项

- 管理端角色检查分散在各 service 方法内，服务增多后可升级为按 operation 前缀的中间件。
- order-configs 走 nginx 新路由（已加 `/api/v1/order-configs` → 8102），改 nginx.conf 后需 `docker restart qingju-nginx`。
- k8s 环境覆盖文件已补 `activity_addr`（config.test/prod.yaml）。
- 2026-12-18 用户确认：admin 演示账号保留；工单联动"失败仅记日志"最终一致方案接受；改动暂不提交。

## 证据与验证

- 状态：已验证
- 证据位置：`docs/design-2026-12-18-管理端功能补齐.md`；`go test ./...` 全绿（bike/order/operation/user 四服务新增用例）
- 验证：本地起 user/bike/order/operation 四服务 + 网关实测：admin 建围栏→ValidateLocation 生效；CreateBike→扫码可用；报修→车辆故障→完成→恢复 idle；reporter_id 过滤生效；挪车费 1000→1500 下单实付 1650 热更新生效；非 admin 全部 403；网关 /api/v1/order-configs 200
- 适用范围：骨架期本地/dev；admin 演示账号仅联调用
