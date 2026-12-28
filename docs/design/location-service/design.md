# location-service 模块设计
> 路标：[PRD 总地图](../../prd/README.md) · [架构总览](../../architecture.md) · [测试用例](test-cases.md)

## 1. 职责与边界

location-service 负责骑行轨迹域：接收客户端上报的轨迹点（`UploadLocation`）、查询订单最新位置（`GetLatestLocation`）与完整轨迹（`GetTrack`）。核心设计是削峰：轨迹点先进入写入通道（Kafka 可选 → 进程内 Batcher → 批量落库），不在请求路径上直接写库。不管车辆状态、订单状态与围栏判定（分别归 bike-service / order-service）。

## 2. 对外接口

来源：`api/location/v1/location.proto`（LocationService）。

| RPC 名 | HTTP | 说明 |
|---|---|---|
| UploadLocation | POST `/api/v1/locations` | 上报骑行轨迹点（order_id/latitude/longitude， ReportedAt 由服务端取 now） |
| GetLatestLocation | GET `/api/v1/locations/orders/{order_id}/latest` | 查询订单最新位置 |
| GetTrack | GET `/api/v1/locations/orders/{order_id}/track` | 查询订单完整轨迹（from_time/to_time 可选，Unix 秒过滤） |

## 3. 内部结构

标准 go-kratos 分层，目录 `app/location-service/internal/`：

- **biz**：`biz/location.go` 定义 `LocationPoint`、`LocationRepo` 与 `LocationUseCase`（Upload 有 sink 时异步批量、无 sink 时同步逐点 Save 兼容路径；Latest/Track）；`biz/batcher.go` 定义 `PointSink` 接口与进程内批量写入器 `batcher`（缓冲通道 + 定量/定时刷盘、刷盘失败保留批次下轮重试、Close 幂等并刷出存量、单次刷盘 5 秒超时防反压雪崩）。
- **data**：`data/data.go` MySQL 连接、AutoMigrate `LocationPO`（表 location_points）、`locationRepository`（`SaveBatch` 按 500 行分块多行 INSERT）；`data/mq.go` Kafka 削峰链路：`kafkaSink`（topic `location-points-v1`，key=orderID 保证同订单分区有序；发布失败或未启用时降级回 batcher）与 `StartKafkaConsume`（消费 goroutine → sink.Append）。
- **service**：`service/location.go` 实现 3 个 RPC，时间戳转 Unix 秒。
- **server**：`server/server.go` 注册 HTTP（:8104，含 `/healthz`）与 gRPC（:9104）；中间件链 = DefaultChain + JWT 鉴权（无 skip 白名单，所有接口需登录）。

装配入口 `cmd/main.go`：构造 batcher（参数来自 `batch` 配置段）→ Kafka `enable=true` 且 brokers 非空时构建 producer/consumer 并启动消费、sink 换成 KafkaSink；否则 sink 直连 batcher。

## 4. 数据模型

库 `qingju_location`（无正式迁移 SQL，表由 GORM AutoMigrate 创建）：

- **location_points**（`data/data.go` `LocationPO`）：`id`(主键自增)、`order_id`(联合索引 idx_order_time)、`latitude`、`longitude`、`reported_at`(联合索引 idx_order_time)。查询按 `order_id + reported_at` 走索引。
- Kafka topic `location-points-v1`（消息体为 LocationPoint JSON）。

## 5. 依赖关系

- **下游**：MySQL（qingju_location）、Redis（配置了 db 4 连接，当前 data 层未使用，属预留，待确认）、Kafka（`kafka.enable=false` 默认关闭，弱依赖，启用后为削峰通道）。
- **上游**：
  - 微信小程序前端：骑行页定时 POST `/api/v1/locations` 上报，轨迹页 GET track/latest（`miniapp/services/api.js`）。
  - 服务间：全仓无任何服务在 configs 中配置本服务 gRPC 地址（grep `location_addr|9104` 仅命中自身配置与文档）；`docs/architecture.md` 中标注 ai-service 为其上游，但 ai-service 配置里无对应地址（待确认）。

## 6. 关键流程

- **轨迹上报批量落库**：骑行页 POST `/api/v1/locations` → `LocationUseCase.Upload` 校验 order_id>0 → `sink.Append` 进入通道 →（Kafka 启用时先发布到 `location-points-v1`，失败降级；消费端 `StartKafkaConsume` 收回 batcher）→ batcher 攒满 `flush_size`（默认 100）或到达 `flush_interval_ms`（默认 500ms）→ `repo.SaveBatch` 按 500 行分块批量 INSERT location_points → 刷盘失败保留批次下轮重试（最终一致）。缓冲满时 Append 阻塞，形成请求侧反压。
- **轨迹查询**：GET `/api/v1/locations/orders/{order_id}/latest` → `Latest` 按 `order_id` 取 `reported_at DESC` 第一条；GET `.../track` → `Track` 按时间窗过滤返回全量点。二者直接读库，不经过写入通道。

## 7. 扩展点与已知限制

- **扩展点**：`PointSink` 为统一写入通道抽象，可替换为其它削峰实现；`LocationRepo` 接口化便于替换存储；batch 参数（buffer_size/flush_size/flush_interval_ms）可配置。
- **已知限制**：
  - Close 瞬间与 Append 并发的极小窗口内，在途点可能滞留 channel 丢失（代码注释声明遥测场景可接受）。
  - GetTrack 无分页/条数上限，长行程可能返回超大结果集。
  - Upload 不校验订单归属与订单存在性（依赖 JWT 登录，order_id 为任意值都会落库，防篡改依赖前端自律，待确认是否需与 order-service 联检）。
  - 未启用 Kafka 时所有削峰都在本进程内，多副本部署下各副本独立 batcher（水平扩展时 DB 写入压力线性叠加）。
  - Redis 连接建立但无业务使用。
