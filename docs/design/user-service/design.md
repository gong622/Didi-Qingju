# user-service 模块设计
> 路标：[PRD 总地图](../../prd/README.md) · [架构总览](../../architecture.md) · [测试用例](test-cases.md)

## 1. 职责与边界

user-service 负责用户身份域：手机号+密码注册、密码登录、微信小程序登录（code2session）以及用户资料的查询与更新，登录成功后签发全仓通用的 JWT（`auth.secret` 与其它服务一致，各服务本地验签，不回查本服务）。不管订单、车辆、支付等业务数据；也不提供登出/改密/找回密码等接口（当前 proto 未定义，属已知缺口）。

## 2. 对外接口

来源：`api/user/v1/auth.proto`（AuthService）与 `api/user/v1/user.proto`（UserService）。

| RPC 名 | HTTP | 说明 |
|---|---|---|
| AuthService.Register | POST `/api/v1/auth/register` | 手机号+密码注册，返回 `user_id` |
| AuthService.Login | POST `/api/v1/auth/login` | 密码登录，签发 JWT（token/user_id/nickname/expires_at/role） |
| AuthService.WxLogin | POST `/api/v1/auth/wx-login` | 微信 code 换 openid，首次登录自动注册并签发 JWT |
| UserService.GetUser | GET `/api/v1/users/{user_id}` | 查询用户信息（仅本人或 admin） |
| UserService.UpdateUser | PUT `/api/v1/users/{user_id}` | 更新昵称/头像（仅本人或 admin） |

## 3. 内部结构

标准 go-kratos 分层，目录 `app/user-service/internal/`：

- **biz**：`biz/user.go` 定义 `User` 领域实体、`UserRepo`/`WxClient` 接口与 `UserUseCase`（Register/Login/WechatLogin/GetProfile/UpdateProfile，含手机号校验、密码长度校验、盐+哈希存密、微信用户 `wx_` 前缀占位手机号）；`biz/wx.go` 为真实模式 `WechatClient`（调 `https://api.weixin.qq.com/sns/jscode2session`，5 秒超时）。
- **data**：`data/data.go` 打开 MySQL/Redis 连接、AutoMigrate `UserPO`（表 users）、实现 `userRepository`；`data/seed.go` 启动时无 admin 用户则种子创建 `13800000000/admin123`。Redis 为弱依赖（连接失败仅告警降级，当前业务未实际使用）。
- **service**：`service/auth.go` 实现注册/登录并经 `pkg/auth` 签发 JWT（claims 含 role）；`service/user.go` 实现资料读写并做 `ownershipGuard`（JWT uid 必须等于目标 uid，admin 豁免，防水平越权）。
- **server**：`server/server.go` 注册 HTTP（:8100，含 `/healthz`）与 gRPC（:9100）服务；中间件链 = `pkgmiddleware.DefaultChain` + JWT 鉴权，Register/Login/WxLogin 三个 operation 跳过鉴权。

装配入口 `cmd/main.go`：`APP_ENV` 叠加 `config.<env>.yaml` 增量配置。

## 4. 数据模型

库 `qingju_user`（无正式迁移 SQL，表由 GORM `AutoMigrate` 创建）：

- **users**（`data/data.go` `UserPO`）：`id`(主键)、`phone`(uniqueIndex, size:16)、`password_hash`(size:64)、`salt`(size:32)、`nickname`(size:64)、`avatar`(size:256)、`open_id`(uniqueIndex, size:64, 非微信用户为 NULL)、`role`(size:16, default:user，取值 user/admin)、`created_at`、`updated_at`。

## 5. 依赖关系

- **下游**：MySQL（qingju_user）、Redis（弱依赖，db 0，当前未实际使用）、微信 jscode2session HTTP API（配置 `wechat.appid/app_secret` 均为空时进入演示模式：openid = `mock_<code>`）。
- **上游**：
  - 微信小程序前端（`miniapp/services/api.js` 直接调 `/auth/*`、`/users/*` HTTP 接口）。
  - 服务间：无服务在 configs 中配置本服务 gRPC 地址（`app/operation-service/configs/config.yaml` 有 `user_addr: ""` 空值项，未启用）。其它服务通过共享 `auth.secret` 本地验签 JWT，不调用本服务。

## 6. 关键流程

- **注册登录签发 JWT**：客户端 POST `/api/v1/auth/register` → service 层委托 `UserUseCase.Register`（校验手机号/密码长度 → 查重 → 生成 8 字节随机盐 → 哈希存密 → 默认昵称「骑客+手机尾号」→ 落库 users）→ 客户端 POST `/api/v1/auth/login` → `UserUseCase.Login` 按手机号查用户并 `VerifyPassword` → `service/auth.go` `issueToken` 用 `auth.Sign` 签发含 role 的 JWT（默认过期 86400 秒）→ 返回 token/expires_at/role。
- **微信登录自动注册**：POST `/api/v1/auth/wx-login`（携带 wx.login 的 code）→ 配置了 appid/secret 则 `WechatClient.Code2Session` 换 openid，否则演示模式派生 `mock_<code>` → `FindByOpenID` 命中直接返回老用户 → 未命中则以 `wx_<openid 后 8 位>` 作占位手机号自动注册 → 签发 JWT。

## 7. 扩展点与已知限制

- **扩展点**：`UserRepo` / `WxClient` 均为接口注入，可替换存储或新增第三方登录；`auth.Options` 由 `auth` 配置段驱动，换 secret/issuer 即可独立环境。
- **已知限制**：
  - 密码明文传输（proto 注释声明骨架阶段依赖 HTTPS），且无修改密码、登出、refresh token 接口。
  - JWT 过期时间在 `service/auth.go` 构造时默认 3600 秒、仅当 `expire_seconds > 0` 才覆盖为配置值（当前配置 86400 生效）。
  - 注册查重「先查后插」非原子，并发同手机号注册依赖 phone uniqueIndex 兜底（此时返回的是内部错误而非 UserExists，待确认是否需友好化）。
  - 无正式迁移 SQL，表结构完全依赖启动时 AutoMigrate。
  - Redis 连接建立但无业务使用，属预留能力。
