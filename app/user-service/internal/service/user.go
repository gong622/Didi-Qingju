package service

import (
	"context"

	v1 "qingju-bike/api/user/v1"
	"qingju-bike/app/user-service/internal/biz"
	"qingju-bike/pkg/auth"
)

// UserService 用户资料服务实现
type UserService struct {
	v1.UnimplementedUserServiceServer

	uc *biz.UserUseCase
}

// NewUserService 构造用户服务
func NewUserService(uc *biz.UserUseCase) *UserService {
	return &UserService{uc: uc}
}

func toPB(u *biz.User) *v1.User {
	return &v1.User{
		UserId:    u.ID,
		Phone:     u.Phone,
		Nickname:  u.Nickname,
		Avatar:    u.Avatar,
		CreatedAt: u.CreatedAt.Unix(),
		UpdatedAt: u.UpdatedAt.Unix(),
		Role:      u.Role,
	}
}

// GetUser 查询用户（仅本人或 admin，防水平越权读取他人手机号）
func (s *UserService) GetUser(ctx context.Context, req *v1.GetUserRequest) (*v1.User, error) {
	if err := ownershipGuard(ctx, req.UserId); err != nil {
		return nil, err
	}
	u, err := s.uc.GetProfile(ctx, req.UserId)
	if err != nil {
		return nil, err
	}
	return toPB(u), nil
}

// UpdateUser 更新用户资料（仅本人或 admin）
func (s *UserService) UpdateUser(ctx context.Context, req *v1.UpdateUserRequest) (*v1.User, error) {
	if err := ownershipGuard(ctx, req.UserId); err != nil {
		return nil, err
	}
	u, err := s.uc.UpdateProfile(ctx, req.UserId, req.Nickname, req.Avatar)
	if err != nil {
		return nil, err
	}
	return toPB(u), nil
}

// ownershipGuard 资料归属校验：JWT uid 必须与目标一致，admin 豁免
func ownershipGuard(ctx context.Context, targetUID int64) error {
	if auth.IsAdmin(ctx) {
		return nil
	}
	if auth.UserID(ctx) != targetUID {
		return auth.PermissionDeniedErr()
	}
	return nil
}
