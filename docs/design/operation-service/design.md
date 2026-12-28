# operation-service 模块设计
> 路标：[PRD 总地图](../../prd/README.md) · [架构总览](../../architecture.md) · [测试用例](test-cases.md)

## 1. 职责与边界

operation-service 是运维服务，负责车辆检修工单（`OperationService`，定义于 `api/operation/v1/operation.proto`）的全生命周期管理：创建报修/调度/巡检工单、工单列表查询、接单与完成/关闭。工单与车辆状态联动：故障维修类工单创建时经 gRPC 通知 bike-service 将车辆置为故障态，工单到达终态时恢复车辆可骑行；联动失败不阻断工单流程。工单的接单/完成/关闭等管理操作仅限 admin 角色。

## 2. 对外接口

服务 `OperationService`（HTTP 端口 8105 / gRPC 端口 9105，MySQL 库 `qingju_operation`）：

| RPC 名 | HTTP | 说明 |
| --- | --- | --- |
| CreateWorkOrder | POST `/api/v1/work-orders` | 创建检修工单；`bike_no` 必填，type：0=故障维修 1=车辆调度 2=日常巡检，创建后状态为待处理（0）；repair 类工单联动车辆置故障（status=2） |
| ListWorkOrders | GET `/api/v1/work-orders` | 工单列表；`status`=-1 表示全部，`reporter_id`>0 时仅返回该上报人的工单，分页返回 |
| UpdateWorkOrder | PUT `/api/v1/work-orders/{work_order_id}` | 更新工单状态（接单=1/完成=2/关闭=3），仅 admin 可调用；repair 类工单到达 done/closed 终态时联动车辆恢复 idle（status=0） |

关键字段（`WorkOrder`）：`work_order_id`、`bike_no`、`type`、`status`、`reporter_id`、`handler_id`、`description`、`created_at`、`updated_at`。

## 3. 内部结构

标准 go-kratos 四层结构，位于 `app/operation-service/internal/`：

- **service 层** `internal/service/operation.go`：`OperationService` 实现 3 个 RPC；`UpdateWorkOrder` 内通过 `pkgauth.IsAdmin(ctx)` 做管理员校验，非 admin 返回 `PermissionDeniedErr`。
- **biz 层** `internal/biz/workorder.go`：`WorkOrderUseCase` 承载工单领域逻辑；定义工单类型/状态常量（0-3）、`WorkOrderRepo` 仓储接口与 `BikeStatusClient` 车辆联动接口；`syncBikeStatus` 联动失败仅记 Warn 日志，不阻断工单流程。
- **data 层** `internal/data/data.go`：`WorkOrderPO`（表 `work_orders`）GORM 模型与 `workOrderRepository` 实现（Save/FindByID/Update/List，列表按 `created_at DESC` 排序）；启动时 AutoMigrate 建表。
- **data 层跨服务客户端** `internal/data/grpc.go`：`NewBikeStatusClient` 将 `BikeStatusClient` 对接 bike-service gRPC（`ReportBikeStatus`）；`clients.bike_addr` 为空返回 nil，业务层自动跳过联动。
- **server 层** `internal/server/server.go`：HTTP/gRPC 服务器注册，`/healthz` 健康检查；HTTP 与 gRPC 均挂 JWT 鉴权中间件（gRPC 服务间回调经 `InternalGRPCSkip` 免鉴权——本服务当前无 gRPC 回调豁免外的内部调用方）。

装配入口在 `app/operation-service/cmd/main.go`（wire 注入）。

## 4. 数据模型

核心表（GORM 模型 `WorkOrderPO`，`app/operation-service/internal/data/data.go`）：

**work_orders** — 运维工单表：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | int64 (primaryKey) | 工单 ID，由 `pkg/idgen.Next()` 雪花式生成 |
| bike_no | varchar(32), index | 车辆编号 |
| type | int32 | 0=故障维修 1=车辆调度 2=日常巡检 |
| status | int32, index | 0=待处理 1=处理中 2=已完成 3=已关闭 |
| reporter_id | int64 | 上报人用户 ID |
| handler_id | int64 | 处理人 ID（接单时写入） |
| description | varchar(512) | 故障/工单描述 |
| created_at / updated_at | time | 创建/更新时间 |

## 5. 依赖关系

**下游依赖：**

- bike-service（gRPC，`clients.bike_addr`，默认 `127.0.0.1:9101`）：`ReportBikeStatus` 车辆状态联动；地址为空则跳过联动（不报错）。
- MySQL（`data.database.source`，库 `qingju_operation`）；配置中另含 Redis 段（db=5），当前代码未使用（待确认预留用途）。

**上游调用方：**

- ai-service（gRPC，`app/ai-service/internal/data/grpc.go` 的 `grpcOperationClient.CreateWorkOrder`）：LLM 助手的 `create_work_order` 工具调用本服务创建 type=0 报修工单，`reporter_id` 由 ai-service 从 JWT 注入。这是仓库内唯一调用 operation-service gRPC 的服务（已 Grep 全部服务 configs 确认，其余服务 configs 均未配置 operation_addr）。
- 管理端经 8088 nginx 访问 HTTP 接口进行工单管理（UpdateWorkOrder 仅 admin）。

## 6. 关键流程

### 报修工单创建 → 置车辆故障 → 修复 → 恢复

```
用户/管理端/ai-service
  → POST /api/v1/work-orders（CreateWorkOrder）
  → WorkOrderUseCase.Create：bike_no 非空校验 → 生成工单 ID、状态=待处理 → Save 入库
  → bikeStatusForCreated(type)：type=repair(0) → 联动状态=故障(2)；其余类型 → -1 不联动
  → syncBikeStatus → bike-service ReportBikeStatus(bike_no, status=2)
      ├─ 成功：车辆置为故障，不可被租用
      └─ 失败：仅记 Warn 日志，工单创建照常返回（不阻塞）
  → 检修员接单：PUT /api/v1/work-orders/{id}（status=1，admin）→ 记录 handler_id
  → 修复完成：PUT（status=2 done）或误报关闭：PUT（status=3 closed）
      → 仅当 type=repair 且到达 done/closed 终态 → syncBikeStatus(status=0 idle) 恢复车辆可骑行
      → closed 为保守恢复，车辆可再次被报修置故障
```

### 工单列表查询

```
GET /api/v1/work-orders?status=-1&reporter_id=9&page.page_num=1&page.page_size=20
  → WorkOrderUseCase.List（pageNum/pageSize 缺省 1/20）
  → workOrderRepository.List：status>=0 时按状态过滤；reporter_id>0 时按上报人过滤
  → Count 总数 + created_at DESC 分页查询 → ListWorkOrdersReply{orders, page}
```

## 7. 扩展点与已知限制

- **依赖可插拔**：`BikeStatusClient` 为接口注入，`bike_addr` 为空即整体停用车辆联动，便于本地开发与测试降级。
- **无删除/取消工单接口**：工单只能通过 Update 推进状态，无物理删除；类型枚举固定 3 种，新增工单类型需扩展 `bikeStatusForCreated` 联动规则。
- **联动非事务**：工单入库与车辆状态联动为两步操作，联动失败时会出现「工单待处理但车辆仍可骑行」的中间态，仅靠日志告警，无补偿任务（待确认是否需异步对账）。
- **列表无 bike_no 过滤**：List 仅支持 status/reporter_id 过滤，暂不支持按车辆编号或处理人筛选。
- **UpdateWorkOrder 仅 admin**：普通用户无法查询本人工单详情（List 需传 reporter_id，接口未强制 reporter_id=当前用户，依赖调用方规范，待确认是否收紧）。
