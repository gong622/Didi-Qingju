# bike-service 测试用例
> 路标：[design.md](design.md) · 运行：`go test ./app/bike-service/...`

## 1. 已有自动化测试

测试位于 `app/bike-service/test/`（biz/service 层，内存仓储）与 `app/bike-service/internal/data/mqtt_consumer_test.go`（MQTT 消息解析层）；`helper_test.go` 仅提供 `newTestLogger()`/`adminCtx()` 等辅助，不含测试用例。函数与行号已用 `grep -n "^func Test"` 核对。

| 用例 ID | 测试函数 | 文件位置 | 覆盖点 |
|---|---|---|---|
| BIKE-TC-001 | `TestReportStatusAndScan` | app/bike-service/test/bike_test.go:56 | Create 注册车辆、gRPC 路径 ReportStatus 置骑行中、Scan 回读状态一致 |
| BIKE-TC-002 | `TestScanUnknownBike` | app/bike-service/test/bike_test.go:77 | 扫码不存在的车辆编号返回错误 |
| BIKE-TC-003 | `TestReportLockStatusRejectsRidingWhenIdle` | app/bike-service/test/bike_test.go:85 | MQTT 守卫本地规则：空闲车辆拒绝锁上报「骑行中」（保持空闲）、骑行中跟随刷新、骑行中上报空闲放行 |
| BIKE-TC-004 | `TestReportLockStatusWithOrderClient` | app/bike-service/test/bike_test.go:141 | 接入 order-client 后严格校验：有骑行中订单放行（自愈）、无订单拒绝、查询失败拒绝（fail-safe），且确认调用了 HasActiveOrder("BJ001") |
| BIKE-TC-005 | `TestInOperationArea` | app/bike-service/test/operation_test.go:94 | 圆形围栏内/约 1km 边界内/约 3km 外、矩形围栏内/外的判定 |
| BIKE-TC-006 | `TestParkable` | app/bike-service/test/operation_test.go:120 | 还车点半径内可还车并返回最近点名称/距离；约 100m 外不可还车但仍返回最近点信息 |
| BIKE-TC-007 | `TestValidateLocation` | app/bike-service/test/operation_test.go:145 | ValidateLocation 组合结果：区内+可停、区外均 false |
| BIKE-TC-008 | `TestFenceCRUDAndDisabledFiltering` | app/bike-service/test/operation_test.go:172 | 非管理员建围栏拒绝、admin 新建、circle 缺半径/rect min≥max 参数校验、停用后 C 端列表过滤、删除 |
| BIKE-TC-009 | `TestParkPointCRUDAndDisabledFiltering` | app/bike-service/test/operation_test.go:225 | 还车点 CRUD、缺半径拒绝、停用后列表过滤 |
| BIKE-TC-010 | `TestListBikesAdminOnly` | app/bike-service/test/operation_test.go:257 | ListBikes 非管理员拒绝、admin 放行 |
| BIKE-TC-011 | `TestCreateBikeAdminOnlyAtService` | app/bike-service/test/service_test.go:14 | service 层 CreateBike：普通用户拒绝、admin 放行、未登录拒绝 |
| BIKE-TC-012 | `TestParseLockStatus` | app/bike-service/internal/data/mqtt_consumer_test.go:55 | MQTT JSON payload 正常解析 bike_no/status/lat/lng |
| BIKE-TC-013 | `TestParseLockStatusInvalid` | app/bike-service/internal/data/mqtt_consumer_test.go:75 | 非法 JSON 解析报错 |
| BIKE-TC-014 | `TestBikeNoFromTopic` | app/bike-service/internal/data/mqtt_consumer_test.go:81 | 从 topic `bike/lock/{no}/status` 提取车辆编号及短 topic/空串兜底 |
| BIKE-TC-015 | `TestOnMessageFallsBackToTopic` | app/bike-service/internal/data/mqtt_consumer_test.go:98 | payload 无 bike_no 时从 topic 兜底并正确透传 status/lat/lng 给 reporter |

## 2. 覆盖缺口与建议补充用例

以下均为**建议**（尚未实现），基于接口面与 design.md 已知限制推导：

| 用例 ID | 场景 | 前置 | 步骤 | 预期 | 优先级 |
|---|---|---|---|---|---|
| BIKE-TC-S01 | GetNearbyBikes 默认参数与 GEO 降级 | Redis 未配置（data.redis=nil） | 调用 Nearby(lat,lng,0,0) | 半径/数量取默认 2km/20；GEO 查询返回空且不报错（降级） | 高 |
| BIKE-TC-S02 | MQTT broker 不可达不阻断启动 | data.mqtt.addr 指向不可达地址 | NewMQTTConsumer + Start | Start 返回 nil，仅告警日志，服务正常启动 | 高 |
| BIKE-TC-S03 | 围栏/还车点管理接口鉴权一致性 | service 层 | 以普通用户 JWT 调 UpdateFence/DeleteFence/CreateParkPoint/UpdateParkPoint/DeleteParkPoint | 全部 403（当前仅 biz 层校验，service 层行为待确认） | 中 |
| BIKE-TC-S04 | MQTT 上报 battery 字段更新 | 空闲车辆收到 payload 含 battery=86.5 | onMessage → ReportLockStatus | 车辆电量同步更新（当前实现 battery 未落库，需先确认预期行为） | 中 |
| BIKE-TC-S05 | ReportBikeStatus 对不存在车辆报错 | 空 repo | gRPC 入口上报未知 bike_no | 返回 BikeNotFound，不写库不写 GEO | 低 |
| BIKE-TC-S06 | 启动 reconcileGeo 自愈 | 真库含车辆坐标 + Redis 已清空 GEO | 重启 NewData | 全部车辆坐标重新写入 `bike:geo:v1`，GetNearbyBikes 可查到 | 低 |
