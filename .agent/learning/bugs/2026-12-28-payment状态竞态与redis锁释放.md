# payment 状态机读-改-写竞态与 redis 锁 Release 失效赋值

- 日期: 2026-12-28
- 作者: 未知
- 分类: bug
- 项目: qingju-bike
- tags: 并发, CAS, redis, 支付, 信息泄露

## 问题描述

① payment-service 的 `MockConfirm` / `Refund` / `Close` 均为「FindByID → 内存改状态 → Update」三步且 `Update` 的 WHERE 只有 `id`，两个并发请求可同时通过状态检查，后写者覆盖前写者（如退款覆盖并发支付成功、重复退款）。② `pkg/database/redis` 的 `Lock.Release` 中 `l = nil` 只改局部变量，是无效赋值，锁句柄释放后仍可重复操作。③ payment biz 层多处 `errors.Internal("...: %v", err)` 把内部错误细节（含 SQL 信息）作为客户端可见 message。

## 根因

- 状态机：骨架期最小实现无乐观锁约束；`Update` 不带 `status` 前置条件，并发窗口内读到的状态过期后照样写入（lost update）。
- redis 锁：`l = nil` 是 Go 参数局部变量赋值，不影响调用方持有的结构体字段，属写法错误。
- 信息泄露：`errors.Internal` 直接格式化内部 err 到 message，kratos HTTP 编码会把 message 透给客户端。

## 修复方式

- `PaymentRepo` 新增 `UpdateWithStatusCheck(ctx, p, fromStatus)`（data 层 `WHERE id=? AND status=?` + `RowsAffected` 判定）；`MockConfirm`/`Refund`/`Close` 改走 CAS：失败后复查状态，已到目标终态按幂等返回，否则拒绝；`Update` 与 CAS 共用 `paymentUpdates` 字段映射。`ReleaseDeposit` 原有「失败复查已退款→幂等」路径与 CAS 语义兼容，未改动。
- `Lock.Release`：释放成功后清空 `l.key/l.value`，重复 Release 立即返回 `ErrLockNotHeld`；`AcquireLock` 锁值从可预测的 `UnixNano` 改为 `crypto/rand` 16 字节 hex。
- payment biz 的 5 处 `Internal` 调用改为：细节 `uc.log.Errorf` 进日志，客户端只见通用文案 `payment operation failed, try later`。

## 影响范围

payment-service 全部支付状态流转（mock 确认 / 退款 / 关闭 / 押金退还）；`pkg/database/redis` 分布式锁（当前 app 层尚无调用方，能力修复后可供开锁竞态等场景使用）。

## 预防措施

- 内存 mock 仓储必须按值拷贝模拟数据库行语义，否则 CAS 逻辑在单测中会因指针别名出现假通过/假失败（本次首跑即因此暴露：biz 先改共享对象字段导致 CAS 比较恒不相等）。
- 状态机类更新一律走「带前置状态的 CAS 更新」，禁止无条件的读-改-写全量 Update。
- 面向客户端的错误 message 不得拼接内部 err 详情；细节只进服务端日志。

## 证据与验证

- 状态：已验证（单测层面；真实 MySQL/Redis 服务级回归未运行，说明见下）
- 证据位置：`app/payment-service/internal/biz/payment.go`、`app/payment-service/internal/data/data.go`、`pkg/database/redis/redis.go`、`app/payment-service/test/payment_test.go`（新增 raceRepo 夹具与 4 个 CAS 用例）、`pkg/database/redis/redis_lock_test.go`（锁生命周期/跨持有者防护 2 个用例）
- 验证：`go build ./...`、`go vet ./...`、`go test ./...` 全部通过（payment 13 用例含新增 4 个、redis 锁 2 个用例直连本地 6379 实测）。未运行 payment-service 进程级回归（启动服务走真实 DB 的双并发确认属人工验证步骤）。
- 适用范围：payment 状态机全部入口；redis 锁语义。内存 mock 的行拷贝语义仅用于单测夹具。

## 复现与确认

- 环境与触发步骤：① 对同一 mock 支付单并发调 `POST /payments/{id}/mock/confirm` 与退款/关闭接口；② 待补充真实服务级复现（P0 探索阶段静态定位）。
- 期望结果：并发操作只有一方生效，状态不被覆盖；重复释放锁返回 ErrLockNotHeld；客户端错误响应不含 SQL/内部细节。
- 实际结果：修复前 CAS 缺失，并发写入后者覆盖前者；修复后单测确认覆盖被拒绝/幂等。
- 用户确认：待确认（路线图内已知问题加固，非用户报障）
- 关联 PRD：未知
