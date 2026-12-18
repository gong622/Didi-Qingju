# 小程序补齐功能（扫码/轨迹/工单/优惠券/资料）

- 日期: 2026-12-16
- 作者: luyunxiang
- 分类: feature
- 项目: qingju-bike
- tags: miniapp, scan, track, work-order, coupon, profile, pagination

## 功能概述

补齐 miniapp 前端对后端 7 个服务已有能力但未接入的功能：扫码页真实化（扫码/手输开锁）、订单页分页与下拉刷新、骑行轨迹地图页（track）、故障上报页（report，运维工单 type=0）、优惠券页（coupon，可领取+我的券）、我的页资料查看与昵称编辑（GetUser/UpdateUser）与注册面板；开锁流程抽为共享模块 services/ride.js。

## 关键设计决策

- 复用后端既有 HTTP 契约，前端零后端改动；`CreateOrderRequest` 无券字段，优惠券止步于「领取/持有展示」，下单抵扣需后端扩展，前端不做假流程。
- 分页参数用点号扁平格式 `page.page_num`/`page.page_size`（kratos form 编码对嵌套 message 的绑定方式），替代 wx.request 嵌套对象序列化（可能变成 `page[page_num]` 后端收不到）。
- 开锁/登录拦截/二维码解析抽到 `services/ride.js`，首页与扫码页共用，避免逻辑分叉。
- 工单列表接口无上报人过滤参数，前端取第一页后按 `reporter_id` 筛选展示「我上报的」。

## 踩坑点

- 优惠券 `UserCoupon` 不含模板信息（标题/金额），必须同页拉 `GET /coupons` 模板列表做联表映射。
- `ListWorkOrdersRequest.status=-1` 才是全部，不能省略该参数。

## 注意事项

- 轨迹页地图 marker 未设置 iconPath（仓库无图片资源），依赖基础库默认 pin 渲染；如需自定义图标需补 assets。
- 订单页 `hasMore` 以 `page.total` 为准，total 缺失时按「满页可能还有」兜底。
- 优惠券库存/状态在领取后整页 reload，无局部更新。

## 证据与验证

- 状态：部分验证
- 证据位置：miniapp/（services/api.js、services/ride.js、pages/scan、pages/track、pages/report、pages/coupon、pages/order、pages/me、app.json）
- 验证：`node --check` 全部 13 个 JS 通过；所有 .json 可解析；WXML bindtap/bindinput 处理器与页面方法逐一比对无缺失。未在微信开发者工具中运行（本会话无法启动模拟器），真机/模拟器联调未验证。
- 适用范围：后端网关 127.0.0.1:8088 契约不变时有效；优惠券抵扣、轨迹自定义图标、工单上报人服务端过滤为后续扩展点。

## 2026-12-16 追加：优惠券结算抵扣已打通（限制解除）

原「CreateOrderRequest 无券字段、只做领取/持有」的限制已修复。设计取舍：本域费用在还车结算（FinishOrder）才产生，抵扣不挂下单而挂结算——

- 契约：`FinishOrderRequest.user_coupon_id`（结算带券）；`Order` 新增 `discount_cent/user_coupon_id/pay_amount_cent`；activity 服务新增 `UseCoupon` RPC（POST /api/v1/user-coupons/{id}/use，gRPC 供 order-service 调用）。
- activity-service：`UseCoupon` 校验归属/状态/有效期/门槛，`MarkUserCouponUsed` CAS（WHERE status=未使用）防并发重复核销，返回券模板（含 amount_cent）。
- order-service：biz 新增 `ActivityClient` 接口 + `Order.PayAmount()`；Finish 先算费、核销券（封顶 fee）、再写终态并按实付金额建支付单；券无效报错时订单保持骑行中可不用券重试。orders 表经 AutoMigrate 加列 discount_cent/user_coupon_id。
- 前端：riding 页选券（联表模板展示，券后价预估）、结算传券、弹窗展示原价/券抵/实付；订单列表展示实付与券抵明细。
- 踩坑：① 抵扣未封顶就落库（单测抓出，discount>fee 时未截断）；② 券校验放在写终态之后，失败时内存实体已被污染（重排为「先校验后写终态」）；③ proto 生成物 gitignore，`bash scripts/proto-gen.sh` 同时覆盖 api 与各服务 conf.proto。
- 验证：全仓 `go build ./...` 通过；`go test ./...` 8 个包全绿（新增 activity UseCoupon 3 用例、order 抵扣 3 用例：正常抵扣/封顶不建支付单/券失败保持骑行中）；前端改动 `node --check` 通过。未做端到端联调（需起全部服务+微信开发者工具）。

## 2026-12-16 追加 2：API 级 e2e 已打通（发现并修复 activity gRPC 鉴权缺口）

- 联调发现带券还车 401 missing token：activity-service 鉴权 skip 白名单漏挂 `InternalGRPCSkip()`，order 结算的 UseCoupon gRPC 被拦截，详见 `.agent/learning/bugs/2026-12-16-优惠券结算401-activity漏挂gRPC免鉴权.md`（已修复并验证）。
- e2e 实测（网关 8088）：正常抵扣（fee=150/discount=100/pay=50）、封顶（¥10 券 discount 截断到 150）、券核销 CAS 防重（重复核销 409）、车辆复位均通过。
- 勘误：AutoMigrate 实际只加列 discount_cent/user_coupon_id；`pay_amount_cent` 无落库列，响应由 biz `PayAmount()` 现算，GetOrder 重载正确。
