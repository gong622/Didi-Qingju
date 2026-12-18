# 轨迹异步批量写入与 Kafka 削峰（location-service）

- 日期: 2026-12-18
- 作者: 未知
- 分类: feature
- 项目: qingju-bike
- tags: location, batch-write, kafka, backpressure, performance

## 功能概述

轨迹点上报从逐点同步 INSERT 改为进程内批量写入器（`biz.Batcher`：缓冲通道 + 定量 100 条/定时 500ms 刷盘 → `repo.SaveBatch` 单条多行 INSERT），并预留 Kafka 削峰链路（conf `kafka.enable` 开启时 Upload → producer → consumer → batcher），发布失败自动降级回 batcher。

## 关键设计决策

- 进程内 batcher 是唯一落库通道，Kafka 只是削峰缓冲：未启用/发布失败均降级直连 batcher，测试与降级路径简单。
- 缓冲满用阻塞发送（请求侧反压）而非丢弃：轨迹完整性优先；刷盘失败保留批次下轮重试（最终一致）。
- sink 经 `AttachSink` 注入（沿用 order-service `AttachSettings` 模式），`NewLocationUseCase` 签名不变、`repo.Save` 保留为兼容路径。

## 踩坑点

- 轨迹可见性变为异步（≤ 刷盘间隔）：上传后立即 `latest` 可能 404，轮询/延迟约 500ms 后可见——e2e 实测确认，前端查询侧需容忍。
- 本地 Kafka 镜像（bitnami/kafka:3.7）拉取被 registry 拒绝，真实 broker 链路未 e2e 验证；已用单测覆盖"未启用/空 brokers→nil+静默降级"路径。

## 注意事项

- `biz.LocationRepo` 新增 `SaveBatch`，内存 fake 仓储必须同步实现（否则编译失败）。
- conf.proto `Bootstrap` 新增 `kafka`（enable/brokers）与 `batch`（buffer_size/flush_size/flush_interval_ms）段，configs/config.yaml 有默认值。
- Kafka 启用时消费者与服务同进程；跨进程部署时消费侧需独立扩容。
- 服务退出经 `defer batcher.Close()` 兜底刷出存量点。

## 证据与验证

- 状态：已验证（Kafka 启用链路未验证）
- 证据位置：`docs/design-2026-12-18-轨迹批量写入与削峰.md`；`app/location-service/internal/biz/batcher.go`、`internal/data/mq.go`
- 验证：`go test ./...` 全绿（新增 batcher 5 用例 + pkg/geo、pkg/idgen、pkg/mq/kafka 单测）；本地起 8104 实测上报 3 点→刷盘窗口内 latest 404→约 1s 后可见→track 3 点完整有序
- 适用范围：单机骨架期；Kafka 真实链路待 broker 可用后补 e2e
