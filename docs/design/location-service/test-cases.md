# location-service 测试用例
> 路标：[design.md](design.md) · 运行：`go test ./app/location-service/...`

## 1. 已有自动化测试

测试位于 `app/location-service/test/`，为无 DB 依赖的 biz/data 层单测（内存仓储 + 短轮询 `waitFor` 收口异步刷盘）；`helper_test.go` 仅提供 `newTestLogger()` 等辅助函数，不含测试用例。函数与行号已用 `grep -n "^func Test"` 核对。

| 用例 ID | 测试函数 | 文件位置 | 覆盖点 |
|---|---|---|---|
| LOC-TC-001 | `TestBatcherFlushBySize` | app/location-service/test/batcher_test.go:27 | 攒满 flush_size（5 点）立即刷盘落库，Track 查回 5 个点 |
| LOC-TC-002 | `TestBatcherFlushByIntervalAndClose` | app/location-service/test/batcher_test.go:62 | 定时刷盘兜底（20ms）；Close 后 Append 返回 `biz.ErrSinkClosed` |
| LOC-TC-003 | `TestBatcherRetainsPointsOnFlushFailure` | app/location-service/test/batcher_test.go:82 | 首次刷盘失败时批次保留、下轮重试成功（最终一致） |
| LOC-TC-004 | `TestUploadWithoutSinkFallsBackToSyncSave` | app/location-service/test/batcher_test.go:103 | 未注入 sink 时 Upload 退化为同步逐点 Save |
| LOC-TC-005 | `TestKafkaSinkDisabledFallsBackToBatcher` | app/location-service/test/batcher_test.go:114 | producer=nil（未启用 Kafka）时 kafkaSink 直连降级通道 batcher |
| LOC-TC-006 | `TestUploadAndTrack` | app/location-service/test/location_test.go:74 | 同一订单上报 2 个轨迹点后 Track 查回 2 点 |

## 2. 覆盖缺口与建议补充用例

以下均为**建议**（尚未实现），基于接口面与 design.md 已知限制推导：

| 用例 ID | 场景 | 前置 | 步骤 | 预期 | 优先级 |
|---|---|---|---|---|---|
| LOC-TC-S01 | service 层时间窗转换 | 已构造 LocationService + Track 支持过滤的仓储 | GetTrack 传 from_time/to_time（Unix 秒） | 正确转为 time.Time 并过滤点；0 值表示不限制 | 高 |
| LOC-TC-S02 | order_id 非法拒绝 | 已构造 LocationUseCase | Upload 传 order_id=0 或负数 | 返回 BadRequest，不进入 sink | 高 |
| LOC-TC-S03 | Kafka 发布失败降级 | producer 返回错误（或启用 Kafka 但 broker 不可达） | Upload 正常轨迹点 | 不报错，点经 fallback batcher 最终落库 | 中 |
| LOC-TC-S04 | 缓冲满时反压 | buffer_size 极小（如 2）、flush 极慢 | 并发 Append 超过容量 | Append 阻塞（请求侧反压）而非丢点；ctx 取消后返回 ctx.Err() | 中 |
| LOC-TC-S05 | 最新位置无记录报错 | 空仓储 | GetLatestLocation 查询无轨迹的 order_id | 返回 NotFound（no location for order） | 低 |
| LOC-TC-S06 | SaveBatch 大批次分块 | 真库或 mock | 单批传入 >500 点 | CreateInBatches 按 500 行分块全部落库，无 SQL 超长错误 | 低 |
