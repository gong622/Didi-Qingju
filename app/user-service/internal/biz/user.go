// Package biz 业务逻辑层：用户领域模型与用例。
package biz

import (
	"context"
	"time"

	"github.com/go-kratos/kratos/v2/log"

	"qingju-bike/pkg/auth"
	"qingju-bike/pkg/errors"
	"qingju-bike/pkg/idgen"
	"qingju-bike/pkg/utils"
)

// User 用户领域实体
type User struct {
	ID           int64
	Phone        string
	PasswordHash string
	Salt         string
	Nickname     string
	Avatar       string
	OpenID       string // 微信小程序 openid（微信登录用户）
	Role         string // 角色：user 普通用户 / admin 管理员（空视为 user）
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// UserRepo 数据访问接口（由 data 层实现）
type UserRepo interface {
	Save(ctx context.Context, u *User) error
	FindByID(ctx context.Context, id int64) (*User, error)
	FindByPhone(ctx context.Context, phone string) (*User, error)
	FindByOpenID(ctx context.Context, openID string) (*User, error)
	Update(ctx context.Context, u *User) error
}

// WxClient 微信 code 换 openid 客户端（main 装配；nil 表示演示模式：openid 由 code 直接派生）
type WxClient interface {
	Code2Session(ctx context.Context, code string) (openID string, err error)
}

// UserUseCase 用户用例
type UserUseCase struct {
	repo UserRepo
	wx   WxClient
	log  *log.Helper
}

// NewUserUseCase 构造用例
func NewUserUseCase(repo UserRepo, wx WxClient, logger log.Logger) *UserUseCase {
	return &UserUseCase{repo: repo, wx: wx, log: log.NewHelper(log.With(logger, "module", "biz/user"))}
}

// Register 注册新用户，返回用户 ID
func (uc *UserUseCase) Register(ctx context.Context, phone, password, nickname string) (int64, error) {
	if !utils.ValidatePhone(phone) {
		return 0, errors.BadRequest("invalid phone: %s", phone)
	}
	if len(password) < 6 {
		return 0, errors.BadRequest("password too short")
	}
	if _, err := uc.repo.FindByPhone(ctx, phone); err == nil {
		return 0, errors.UserExists("phone %s already registered", phone)
	}
	salt, err := utils.RandomToken(16)
	if err != nil {
		return 0, errors.Internal("gen salt: %v", err)
	}
	u := &User{
		ID:           idgen.Next(),
		Phone:        phone,
		Salt:         salt,
		PasswordHash: utils.HashPassword(password, salt),
		Nickname:     nickname,
		Role:         auth.RoleUser,
	}
	if u.Nickname == "" {
		u.Nickname = "骑客" + phone[len(phone)-4:]
	}
	if err := uc.repo.Save(ctx, u); err != nil {
		return 0, errors.Internal("save user: %v", err)
	}
	uc.log.WithContext(ctx).Infof("user registered, id=%d phone=%s", u.ID, phone)
	return u.ID, nil
}

// Login 登录校验，成功返回用户实体（token 签发由 service 层完成）
func (uc *UserUseCase) Login(ctx context.Context, phone, password string) (*User, error) {
	u, err := uc.repo.FindByPhone(ctx, phone)
	if err != nil {
		return nil, errors.UserNotFound("phone %s", phone)
	}
	if !utils.VerifyPassword(password, u.Salt, u.PasswordHash) {
		return nil, errors.PasswordWrong("phone %s", phone)
	}
	return u, nil
}

// WechatLogin 微信登录：code 换 openid，已绑定则直接返回，否则自动注册
// （手机号列沿用 uniqueIndex，微信注册用户以 wx_ 前缀合成占位手机号）
func (uc *UserUseCase) WechatLogin(ctx context.Context, code string) (*User, error) {
	if code == "" {
		return nil, errors.BadRequest("code is required")
	}
	var openID string
	if uc.wx != nil {
		var err error
		openID, err = uc.wx.Code2Session(ctx, code)
		if err != nil {
			return nil, errors.BadRequest("code2session: %v", err)
		}
	} else {
		openID = "mock_" + code // 演示模式
	}
	if u, err := uc.repo.FindByOpenID(ctx, openID); err == nil {
		return u, nil
	}
	suffix := openID
	if len(suffix) > 8 {
		suffix = suffix[len(suffix)-8:]
	}
	u := &User{
		ID:       idgen.Next(),
		Nickname: "骑客" + suffix[len(suffix)-4:],
		OpenID:   openID,
		Role:     auth.RoleUser,
	}
	u.Phone = "wx_" + suffix
	if err := uc.repo.Save(ctx, u); err != nil {
		return nil, errors.Internal("save wx user: %v", err)
	}
	uc.log.WithContext(ctx).Infof("wx user registered, id=%d openid=%s", u.ID, openID)
	return u, nil
}

// GetProfile 查询用户资料
func (uc *UserUseCase) GetProfile(ctx context.Context, id int64) (*User, error) {
	u, err := uc.repo.FindByID(ctx, id)
	if err != nil {
		return nil, errors.UserNotFound("id %d", id)
	}
	return u, nil
}

// UpdateProfile 更新昵称 / 头像
func (uc *UserUseCase) UpdateProfile(ctx context.Context, id int64, nickname, avatar string) (*User, error) {
	u, err := uc.repo.FindByID(ctx, id)
	if err != nil {
		return nil, errors.UserNotFound("id %d", id)
	}
	if nickname != "" {
		u.Nickname = nickname
	}
	if avatar != "" {
		u.Avatar = avatar
	}
	if err := uc.repo.Update(ctx, u); err != nil {
		return nil, errors.Internal("update user: %v", err)
	}
	return u, nil
}
