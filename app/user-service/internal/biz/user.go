// Package biz 业务逻辑层：用户领域模型与用例。
package biz

import (
	"context"
	"time"

	"github.com/go-kratos/kratos/v2/log"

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
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// UserRepo 数据访问接口（由 data 层实现）
type UserRepo interface {
	Save(ctx context.Context, u *User) error
	FindByID(ctx context.Context, id int64) (*User, error)
	FindByPhone(ctx context.Context, phone string) (*User, error)
	Update(ctx context.Context, u *User) error
}

// UserUseCase 用户用例
type UserUseCase struct {
	repo UserRepo
	log  *log.Helper
}

// NewUserUseCase 构造用例
func NewUserUseCase(repo UserRepo, logger log.Logger) *UserUseCase {
	return &UserUseCase{repo: repo, log: log.NewHelper(log.With(logger, "module", "biz/user"))}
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
	salt, err := utils.RandomToken(8)
	if err != nil {
		return 0, errors.Internal("gen salt: %v", err)
	}
	u := &User{
		ID:           idgen.Next(),
		Phone:        phone,
		Salt:         salt,
		PasswordHash: utils.HashPassword(password, salt),
		Nickname:     nickname,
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
