// Package service gRPC/HTTP 接口实现层，委托 biz 层完成业务。
package service

import (
	"context"
	"time"

	v1 "qingju-bike/api/user/v1"
	"qingju-bike/app/user-service/internal/biz"
	"qingju-bike/app/user-service/internal/conf"
	"qingju-bike/pkg/auth"
	"qingju-bike/pkg/errors"
)

// AuthService 认证服务实现
type AuthService struct {
	v1.UnimplementedAuthServiceServer

	uc    *biz.UserUseCase
	authO auth.Options
}

// NewAuthService 构造认证服务
func NewAuthService(uc *biz.UserUseCase, c *conf.Auth) *AuthService {
	opts := auth.Options{
		Secret:     c.Secret,
		Expire:     3600 * time.Second,
		Issuer:     c.Issuer,
		HeaderName: "Authorization",
	}
	if c.ExpireSeconds > 0 {
		opts.Expire = time.Duration(c.ExpireSeconds) * time.Second
	}
	return &AuthService{uc: uc, authO: opts}
}

// Register 用户注册
func (s *AuthService) Register(ctx context.Context, req *v1.RegisterRequest) (*v1.RegisterReply, error) {
	uid, err := s.uc.Register(ctx, req.Phone, req.Password, req.Nickname)
	if err != nil {
		return nil, err
	}
	return &v1.RegisterReply{UserId: uid}, nil
}

// Login 登录并签发 JWT
func (s *AuthService) Login(ctx context.Context, req *v1.LoginRequest) (*v1.LoginReply, error) {
	u, err := s.uc.Login(ctx, req.Phone, req.Password)
	if err != nil {
		return nil, err
	}
	return s.issueToken(u)
}

// WxLogin 微信小程序登录：code 换 openid 并签发 JWT
func (s *AuthService) WxLogin(ctx context.Context, req *v1.WxLoginRequest) (*v1.LoginReply, error) {
	u, err := s.uc.WechatLogin(ctx, req.Code)
	if err != nil {
		return nil, err
	}
	return s.issueToken(u)
}

// issueToken 签发 JWT
func (s *AuthService) issueToken(u *biz.User) (*v1.LoginReply, error) {
	claims := auth.NewClaims(u.ID, u.Nickname, s.authO.Issuer, s.authO.Expire)
	claims.Role = u.Role
	token, err := auth.Sign(s.authO, claims)
	if err != nil {
		return nil, errors.Internal("sign token: %v", err)
	}
	return &v1.LoginReply{
		Token:     token,
		UserId:    u.ID,
		Nickname:  u.Nickname,
		ExpiresAt: claims.ExpiresAt.Unix(),
		Role:      u.Role,
	}, nil
}
