// Package auth 提供 JWT 签发 / 校验与 Kratos HTTP/gRPC 鉴权中间件。
package auth

import (
	"context"
	"strings"
	"time"

	kratoserr "github.com/go-kratos/kratos/v2/errors"
	"github.com/go-kratos/kratos/v2/middleware"
	"github.com/go-kratos/kratos/v2/transport"
	"github.com/golang-jwt/jwt/v5"
)

// 用户角色
const (
	RoleUser  = "user"  // 普通用户
	RoleAdmin = "admin" // 管理员
)

// Claims JWT 载荷
type Claims struct {
	UserID   int64  `json:"uid"`
	Username string `json:"username,omitempty"`
	Role     string `json:"role,omitempty"` // 角色；空视为普通用户（兼容存量 token）
	jwt.RegisteredClaims
}

// Options JWT 配置（由服务 conf 注入）
type Options struct {
	Secret     string        // 签名密钥
	Expire     time.Duration // 有效期
	Issuer     string
	HeaderName string // 默认 Authorization
}

func (o *Options) header() string {
	if o.HeaderName == "" {
		return "Authorization"
	}
	return o.HeaderName
}

// NewClaims 签发载荷
func NewClaims(userID int64, username, issuer string, expire time.Duration) *Claims {
	now := time.Now()
	return &Claims{
		UserID:   userID,
		Username: username,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    issuer,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(expire)),
		},
	}
}

// Sign 签发 token 字符串
func Sign(o Options, claims *Claims) (string, error) {
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString([]byte(o.Secret))
}

// Parse 解析并校验 token
func Parse(o Options, tokenStr string) (*Claims, error) {
	claims := &Claims{}
	token, err := jwt.ParseWithClaims(tokenStr, claims, func(t *jwt.Token) (interface{}, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, kratoserr.New(500, "AUTH", "unexpected signing method")
		}
		return []byte(o.Secret), nil
	})
	if err != nil {
		return nil, err
	}
	if !token.Valid {
		return nil, kratoserr.Unauthorized("AUTH", "invalid token")
	}
	return claims, nil
}

type authKey struct{}

// UserID 从 context 取当前登录用户 ID
func UserID(ctx context.Context) int64 {
	if v, ok := ctx.Value(authKey{}).(*Claims); ok {
		return v.UserID
	}
	return 0
}

// Role 从 context 取当前登录用户角色；空/未登录返回 RoleUser
func Role(ctx context.Context) string {
	if v, ok := ctx.Value(authKey{}).(*Claims); ok && v.Role != "" {
		return v.Role
	}
	return RoleUser
}

// IsAdmin 判断当前登录用户是否管理员
func IsAdmin(ctx context.Context) bool {
	return Role(ctx) == RoleAdmin
}

// WithRole 向 context 注入角色（仅用于单测构造登录态；生产代码禁止调用，评审需核查）
func WithRole(ctx context.Context, role string) context.Context {
	return WithTestUser(ctx, 0, role)
}

// WithTestUser 向 context 注入用户 ID 与角色（仅用于单测构造登录态；生产代码禁止调用，评审需核查）
func WithTestUser(ctx context.Context, userID int64, role string) context.Context {
	return context.WithValue(ctx, authKey{}, &Claims{UserID: userID, Role: role})
}

// PermissionDeniedErr 当前登录用户非管理员时返回的统一错误
func PermissionDeniedErr() error {
	return kratoserr.Forbidden("AUTH", "admin permission required")
}

// SkipFunc 判断当前请求是否跳过鉴权（如登录、健康检查）
type SkipFunc func(ctx context.Context, operation string) bool

// InternalGRPCCall 判断当前请求是否来自服务间 gRPC 内网调用（信任边界内，无登录态）。
// 用于业务侧区分「内网服务调用」与「外部 HTTP 用户请求」的越权防护放行。
func InternalGRPCCall(ctx context.Context) bool {
	if tr, ok := transport.FromServerContext(ctx); ok && tr.Kind() == transport.KindGRPC {
		return true
	}
	return false
}

// InternalGRPCSkip 服务间 gRPC 调用跳过 JWT 鉴权（内网信任边界；HTTP 仍需登录）。
func InternalGRPCSkip() SkipFunc {
	return func(ctx context.Context, operation string) bool {
		return InternalGRPCCall(ctx)
	}
}

// MetadataInternalToken 服务间 gRPC 内部凭证的 metadata/header key
const MetadataInternalToken = "x-internal-token"

// InternalGRPCSkipWithToken 服务间 gRPC 鉴权跳过 + 内部凭证校验：
// token 非空时，gRPC 请求必须携带匹配的 x-internal-token 才放行（防外部直连 gRPC 冒充内网调用）；
// token 为空时保持旧信任模式（同机内网 gRPC 直连放行），便于单服务联调平滑过渡。
func InternalGRPCSkipWithToken(token string) SkipFunc {
	return func(ctx context.Context, operation string) bool {
		tr, ok := transport.FromServerContext(ctx)
		if !ok || tr.Kind() != transport.KindGRPC {
			return false
		}
		if token == "" {
			return true
		}
		return tr.RequestHeader().Get(MetadataInternalToken) == token
	}
}

// CombineSkip 任一 skip 命中即跳过鉴权。
func CombineSkip(skips ...SkipFunc) SkipFunc {
	return func(ctx context.Context, operation string) bool {
		for _, s := range skips {
			if s != nil && s(ctx, operation) {
				return true
			}
		}
		return false
	}
}

// ServerMiddleware 鉴权中间件：校验 Authorization: Bearer <token>，成功后将 Claims 注入 context。
// skip 返回 true 的 operation 不校验。
func ServerMiddleware(o Options, skip SkipFunc) middleware.Middleware {
	return func(handler middleware.Handler) middleware.Handler {
		return func(ctx context.Context, req interface{}) (interface{}, error) {
			if tr, ok := transport.FromServerContext(ctx); ok {
				if skip != nil && skip(ctx, tr.Operation()) {
					return handler(ctx, req)
				}
				raw := tr.RequestHeader().Get(o.header())
				tokenStr := strings.TrimPrefix(raw, "Bearer ")
				if tokenStr == "" {
					return nil, kratoserr.Unauthorized("AUTH", "missing token")
				}
				claims, err := Parse(o, tokenStr)
				if err != nil {
					return nil, kratoserr.Unauthorized("AUTH", "invalid token")
				}
				ctx = context.WithValue(ctx, authKey{}, claims)
			}
			return handler(ctx, req)
		}
	}
}
