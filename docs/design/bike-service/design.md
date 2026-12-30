# bike-service 模块设计
> 路标：[PRD 总地图](../../prd/README.md) · [架构总览](../../architecture.md) · [测试用例](test-cases.md)

## 1. 职责与边界

bike-service 负责车辆域：扫码查车、车辆状态上报（gRPC 与 MQTT 车锁两条入口）、基于 Redis GEO 的附近车辆查询，以及运营区围栏/还车点的管理与位置校验（供订单服务与前端判定「是否在运营区内、是否可还车」）。不管订单本身、计费与支付；车辆位置的真实轨迹落库也不在本服务（轨迹归 location-service）。

## 2. 对外接口

来源：`api/bike/v1/bike.proto`（BikeService）。

| RPC 名 | HTTP | 说明 |
|---|---|---|
| ScanBike | GET `/api/v1/bikes/scan/{bike_no}` | 扫码获取车辆信息 |
| ReportBikeStatus | POST `/api/v1/bikes/{bike_no}/status` | 上报车辆状态（开锁/关锁/故障，gRPC 入口供 order-service 下单/还车回写） |
| GetNearbyBikes | GET `/api/v1/bikes/nearby` | 附近可用车辆（Redis GEO，radius_km 默认 2、limit 默认 20） |
| GetBike | GET `/api/v1/bikes/{bike_no}` | 车辆详情 |
| ListOperationFences | GET `/api/v1/operation/fences` | 运营区围栏列表（仅启用项，登录前可访问） |
| ListParkPoints | GET `/api/v1/operation/park-points` | 还车点列表（仅启用项，登录前可访问） |
| ValidateLocation | POST `/api/v1/operation/validate` | 位置校验：in_area + parkable + 最近还车点名称/距离 |
| CreateFence | POST `/api/v1/operation/fences` | 新建围栏（admin） |
| UpdateFence | PUT `/api/v1/operation/fences/{id}` | 更新围栏含启停（admin） |
| DeleteFence | DELETE `/api/v1/operation/fences/{id}` | 删除围栏（admin） |
| CreateParkPoint | POST `/api/v1/operation/park-points` | 新建还车点（admin） |
| UpdateParkPoint | PUT `/api/v1/operation/park-points/{id}` | 更新还车点含启停（admin） |
| DeleteParkPoint | DELETE `/api/v1/operation/park-points/{id}` | 删除还车点（admin） |
| CreateBike | POST `/api/v1/bikes` | 注册新车辆（admin，service 层 `auth.IsAdmin` 校验） |
| ListBikes | GET `/api/v1/bikes` | 车辆全量分页列表（admin，biz 层校验） |

车辆状态：0=可骑行 1=骑行中 2=故障 3=维护中；围栏类型 circle/rect；围栏与还车点 status：0=启用 1=停用。

## 3. 内部结构

标准 go-kratos 分层，目录 `app/bike-service/internal/`：

- **biz**：`biz/bike.go` 定义 `Bike`/`NearbyBike`、状态常量、`BikeRepo`（含 GeoUpsert/GeoRemove/GeoNearby）与 `OrderClient` 接口；`BikeUseCase` 的 `ReportStatus`（gRPC 入口，不守卫）与 `ReportLockStatus`（MQTT 入口，带「空闲车辆锁上报骑行中须 order-service 确认」守卫，fail-safe）、`Nearby`、`Create`、`ListBikes`。`biz/operation.go` 定义 `OperationFence`/`ParkPoint`/`OperationRepo` 与 `OperationUseCase`（ListFences/ListParkPoints 仅返回启用项、InOperationArea 圆形/矩形围栏判定、Parkable 还车点半径判定、ValidateLocation，管理端 CRUD 均校验 admin）。
- **data**：`data/data.go` MySQL+Redis 连接、AutoMigrate `BikePO`/`OperationFencePO`/`ParkPointPO`、`bikeRepository` 实现（GEO key `bike:geo:v1`，Redis 未配置时 GEO 功能静默降级）；`data/operation.go` 围栏/还车点仓储；`data/mqtt_consumer.go` MQTT 车锁上报消费者（paho，topic `bike/lock/+/status`，QoS 1，OnConnect 内订阅支持断线重连，broker 不可达仅告警不阻断启动）；`data/grpc.go` 将 `OrderClient` 对接 order-service gRPC（`HasActiveOrder`，地址为空返回 nil）；`data/seed.go` 空表种子数据 + 启动时 `reconcileGeo` 把库中车辆坐标重刷 Redis GEO。
- **service**：`service/bike.go` 实现全部 15 个 RPC；`CreateBike` 在 service 层校验 admin。
- **server**：`server/server.go` 注册 HTTP（:8101，含 `/healthz`）与 gRPC（:9101）；鉴权中间件带公开接口白名单（fences/park-points/nearby，HTTP 路径模板与 gRPC operation 两套登记）+ `InternalGRPCSkip`（服务间 gRPC 免鉴权）。

装配入口 `cmd/main.go`。

## 4. 数据模型

库 `qingju_bike`。表由 GORM AutoMigrate 创建；**本服务是全仓唯一有正式迁移 SQL 的服务**，位置 `deploy/sql/bike-service/`（内容为运营配置数据的幂等迁移，非建表 DDL）：

- **bikes**（`data/data.go` `BikePO`）：`id`(主键)、`bike_no`(uniqueIndex, size:32)、`status`(int32)、`battery`(float64)、`latitude`、`longitude`、`updated_at`。
- **operation_fences**（`data/operation.go` `OperationFencePO`）：`id`、`name`、`fence_type`(circle/rect)、`center_lat`/`center_lng`/`radius_m`（圆形）、`min_lat`/`min_lng`/`max_lat`/`max_lng`（矩形）、`status`。
- **park_points**（`data/operation.go` `ParkPointPO`）：`id`、`name`、`latitude`、`longitude`、`radius_m`、`status`。
- 迁移 SQL：`deploy/sql/bike-service/0001_add_zoo_area_fences_parkpoints.{up,down}.sql`（动物园商圈补充围栏 id 4/5 与还车点 id 9-13）、`0002_fences_per_park_point.{up,down}.sql`（停用原 5 个大围栏，改为以每个还车点为中心的 13 个 500 米圆形围栏 id 101-113）。另维护 Redis GEO 集合 `bike:geo:v1`（member=bike_no）。

## 5. 依赖关系

- **下游**：MySQL（qingju_bike）、Redis（db 1，GEO 附近车辆）、MQTT/EMQX broker（`data.mqtt.addr`，默认 `127.0.0.1:11883`，弱依赖）、order-service gRPC（`clients.order_addr`，本地 `127.0.0.1:9102`；为空时 MQTT 守卫退化为本地规则：空闲车辆一律拒绝锁上报的「骑行中」）。
- **上游**（据各服务 configs 与 data/grpc.go 确认）：
  - order-service：`app/order-service/configs/config.yaml` `bike_addr: 127.0.0.1:9101`（下单/还车回写车辆状态）。
  - operation-service：`app/operation-service/configs/config.yaml` `bike_addr: 127.0.0.1:9101`（工单与车辆状态联动）。
  - ai-service：`app/ai-service/configs/config.yaml` `bike_addr: 127.0.0.1:9101`。
  - 微信小程序前端：扫码、附近车辆、围栏/还车点、位置校验（`miniapp/services/api.js`）。

## 6. 关键流程

- **扫码开锁（配合 order-service）**：前端 GET `/api/v1/bikes/scan/{bike_no}` → `Scan` 查 bikes 返回车辆信息（含状态/电量）→ 前端携 JWT 向 order-service 下单 → order-service 经 gRPC `ReportBikeStatus` 将车辆置为骑行中（写 bikes 并刷新 GEO 坐标）。
- **MQTT 锁状态上报 → 同步订单状态**：车锁发布 JSON（`bike_no/status/lat/lng/battery`）到 `bike/lock/{no}/status` → `MQTTConsumer.onMessage` 解析（bike_no 缺失时从 topic 兜底提取）→ `ReportLockStatus`：若车辆空闲且锁上报「骑行中」，调 order-service `HasActiveOrder` 确认存在骑行中订单才放行（覆盖下单后 gRPC 回写失败的自愈）；无订单/查询失败/未配置 order-service 一律拒绝写库并记日志（fail-safe，源自 2026-12-19 QJ0001 事故：无订单上报把车锁死导致扫码提示不可骑）→ 放行后走 `ReportStatus` 更新 bikes 状态与坐标 + GEO upsert。骑行中→其他状态（还车/故障）不拦截。

## 7. 扩展点与已知限制

- **扩展点**：`BikeRepo`/`OperationRepo`/`OrderClient` 均为接口注入，便于替换存储或 mock；MQTT topic、client_id 可由 `data.mqtt` 配置覆盖；GEO key 集中在 `data/data.go` 常量。
- **已知限制**：
  - 电量（battery）仅在 Create 时写入，MQTT payload 中的 battery 字段解析后未更新库（待确认是否有意为之）。
  - `GeoRemove` 在 BikeRepo 接口中定义但 `BikeUseCase` 当前无删除车辆用例调用它。
  - 附近车辆未过滤状态（故障/维护中车辆也会出现在 GEO 结果中，判定依赖 `GeoNearby` 返回后无状态过滤，待确认）。
  - 围栏/还车点管理接口 admin 校验在 biz 层（fence/park-point）与 service 层（CreateBike）/biz 层（ListBikes）分散实现，风格不统一。
  - 无车辆删除/退役接口；启动时 seedDemoData 会在空表插入演示数据。
