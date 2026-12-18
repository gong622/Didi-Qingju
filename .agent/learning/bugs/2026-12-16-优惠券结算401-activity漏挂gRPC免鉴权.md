# 2026-12-16 优惠券结算抵扣 401 missing token（activity-service 漏挂 gRPC 免鉴权）

## 状态

已验证（API 级 e2e 全链路实测通过）

## 现象

优惠券 e2e 联调（带券还车）时，`POST /api/v1/orders/{id}/finish` 带 `user_coupon_id` 返回 401：

```json
{"code":401, "reason":"AUTH", "message":"missing token", "metadata":{}}
```

而同一 JWT 下：创建订单 200、GetOrder/ListUserOrders 200、不带券的还车 200；垃圾 token 调 finish 返回 "invalid token"（非 missing）。

## 定位过程（二分记录）

1. 先怀疑网关/PowerShell 层 → 绕过 nginx 直连 8102 仍 401，curl 复现一致，排除。
2. 垃圾 token → "invalid token"，说明请求头已到达 order-service 鉴权层且能被解析；real token 却 "missing token" → 401 不是 order-service 自身鉴权发出，而是**下游透传**。
3. 带 `user_coupon_id` 才触发、无券还车正常 → 唯一带券才走的调用是 order→activity 的 `UseCoupon` gRPC。
4. 检查 activity-service `internal/server/server.go` chain()：skip 白名单只放行 `/activity.v1.ActivityService/ListCoupons`，**未挂 `pkgauth.InternalGRPCSkip()`** → 内网 gRPC 调用被当作用户请求鉴权，DialInsecure 客户端不带 JWT → 401 missing token 透传回调用方。

全仓核对：只有 bike/order/payment 三个服务挂了 `InternalGRPCSkip()`（order-service/server.go:67 同款写法），activity-service 漏挂。单测 mock 了 `biz.ActivityClient`，所以单测全绿未暴露；这正是当日 feature 记录中「未做端到端联调」的缺口。

## 修复

`app/activity-service/internal/server/server.go` chain()（修改一行 + 注释）：

```go
mws = append(mws, pkgauth.ServerMiddleware(authOpts,
    pkgauth.CombineSkip(skip, pkgauth.InternalGRPCSkip())))
```

重新编译 `go build -o bin/activity-service ./app/activity-service/cmd` 并重启（cwd=仓库根，`bin\activity-service -conf app/activity-service/configs`）。

## 验证（2026-12-16 21:5x 实测，网关 8088）

- 种子：运营侧 `POST /api/v1/coupons` 建 2 张券（¥1/¥10），`claim` 领取成功。
- 单 1（QJ0006，¥1 券）：fee=150，discount=100，pay=50，payment_id 已建，handling=0 ✓
- 单 2（QJ0007，¥10 券）：fee=150，discount=**150（1000 被封顶截断）**，pay=50（0.5 元保底），payment_id 已建 ✓
- 落库：orders status=1、discount_cent/user_coupon_id 正确；user_coupons 两条 status=1（已使用）；QJ0006/QJ0007 复位可骑行 ✓
- 防重：直连 8106 重复核销已用券 → 409 `COUPON_EXPIRED` "already used"（CAS 生效）✓

## 注意事项

- `pay_amount_cent` 无落库列：PO 不持久化该字段，响应由 biz `PayAmount()` 现算（fee−discount+handling，下限 50 分），GetOrder 重载后仍正确。当日 feature 记录「AutoMigrate 加列 pay_amount_cent」说法不准确，实际加列只有 discount_cent/user_coupon_id。
- 网关 nginx 缺 `^/api/v1/user-coupons(/|$)` 路由（直连 8106 才能调 HTTP `/use`）。小程序核销走 order 结算的 gRPC，不受影响；如需开放直调需补路由（同日「网关缺路由」bug 同族）。
- user/location/operation 三服务也未挂 `InternalGRPCSkip`，当前无跨服务 gRPC 调用方故未暴露；**任何服务新增被 gRPC 调用的 RPC 时必须同步补挂**，否则复现同款 401。

## 预防措施

- 新服务/新被调 RPC 检查清单加一条：被跨服务 gRPC 调用的服务，鉴权中间件必须 `CombineSkip(业务白名单, pkgauth.InternalGRPCSkip())`（项目约定：服务间内网调用免鉴权）。
- 跨服务路径（如结算带券）单测 mock 掉依赖后，必须补 API 级 e2e；「mock 全绿」不等于链路通。
