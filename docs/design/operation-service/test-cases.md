# operation-service 测试用例
> 路标：[design.md](design.md) · 运行：`go test ./app/operation-service/...`

## 1. 已有自动化测试

测试位于 `app/operation-service/test/`（包 `test`），使用内存仓储 `memoryWorkOrderRepo` 与假车辆客户端 `fakeBikeStatusClient`（`workorder_test.go`），日志辅助 `newTestLogger()` 在 `helper_test.go`。

| 用例 ID | 测试函数 | 文件位置 | 覆盖点 |
| --- | --- | --- | --- |
| OPERATION-TC-001 | TestCreateAndUpdateWorkOrder | app/operation-service/test/workorder_test.go:71 | 创建报修工单初始状态=待处理；接单更新（status=processing）写入 handler_id |
| OPERATION-TC-002 | TestRepairWorkOrderSyncsBikeFaultAndRestore | app/operation-service/test/workorder_test.go:92 | repair 工单创建联动车辆置故障(status=2)；完成(done)联动恢复可骑行(status=0) |
| OPERATION-TC-003 | TestNonRepairWorkOrderDoesNotSyncBike | app/operation-service/test/workorder_test.go:116 | 非报修类工单（dispatch/巡检）创建不触发车辆状态联动 |
| OPERATION-TC-004 | TestBikeSyncFailureDoesNotBlockWorkOrder | app/operation-service/test/workorder_test.go:129 | 车辆联动失败仅记日志，不阻塞工单创建，状态仍为待处理 |
| OPERATION-TC-005 | TestListWorkOrdersFilterByReporter | app/operation-service/test/workorder_test.go:143 | 按 reporter_id 过滤工单列表，只返回该上报人的工单 |
| OPERATION-TC-006 | TestUpdateWorkOrderAdminOnlyAtService | app/operation-service/test/service_test.go:14 | service 层鉴权：普通用户更新工单被拒、admin 放行、非法状态值(99)被拒 |
| OPERATION-TC-007 | TestClosedRepairWorkOrderRestoresBike | app/operation-service/test/service_test.go:45 | 报修工单直接关闭(closed，未经 done)同样恢复车辆可骑行 |

运行命令：`go test ./app/operation-service/...`（当前 7 个用例全部为 biz/service 层单元测试，未覆盖 data 层 GORM 与 gRPC 客户端真实链路）。

## 2. 覆盖缺口与建议补充用例

以下用例为**建议**，当前仓库尚无对应实现：

| 用例 ID | 场景 | 前置 | 步骤 | 预期 | 优先级 |
| --- | --- | --- | --- | --- | --- |
| OPERATION-TC-008（建议） | 创建工单 bike_no 为空被拒 | 无 | 调用 `WorkOrderUseCase.Create(ctx, "", repair, ...)` | 返回 BadRequest（`bike_no is required`），不入库、不联动车辆 | 高 |
| OPERATION-TC-009（建议） | 更新不存在/非法 ID 的工单 | 内存仓储为空 | `Update(ctx, id=999, status=done, ...)` | 返回 NotFound（`work order %d`），不触发车辆联动 | 高 |
| OPERATION-TC-010（建议） | 列表按状态过滤与分页默认值 | 预置多种状态工单多页数据 | `List(ctx, status=0, 0, 0, 0)`（pageNum/pageSize 非法） | 缺省页 1/页大小 20，仅返回待处理工单，total 正确 | 中 |
| OPERATION-TC-011（建议） | ai-service 经 gRPC 创建报修工单端到端 | 本地启动 operation+bike（bike_addr 可用） | ai 助手 `create_work_order` 工具调用 operation gRPC `CreateWorkOrder`（type=0, reporter_id=JWT 用户） | 返回 work_order_id，bike-service 中该车辆状态置故障（status=2） | 中 |
| OPERATION-TC-012（建议） | bike_addr 为空时整体降级 | `clients.bike_addr: ""` 启动服务 | 创建 repair 工单 | 工单创建成功，无 gRPC 连接建立、无联动日志报错 | 中 |
| OPERATION-TC-013（建议） | 非法工单类型值创建 | 无 | `Create(ctx, "BJ001", type=99, ...)` | 当前实现未校验 type 合法性（待确认预期行为），明确应拒绝或忽略联动 | 低 |
