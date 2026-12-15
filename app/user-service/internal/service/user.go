package service

import (
	"context"

	v1 "qingju-bike/api/user/v1"
	"qingju-bike/app/user-service/internal/biz"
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
	}
}

// GetUser 查询用户
func (s *UserService) GetUser(ctx context.Context, req *v1.GetUserRequest) (*v1.User, error) {
	u, err := s.uc.GetProfile(ctx, req.UserId)
	if err != nil {
		return nil, err
	}
	return toPB(u), nil
}

// UpdateUser 更新用户资料
func (s *UserService) UpdateUser(ctx context.Context, req *v1.UpdateUserRequest) (*v1.User, error) {
	u, err := s.uc.UpdateProfile(ctx, req.UserId, req.Nickname, req.Avatar)
	if err != nil {
		return nil, err
	}
	return toPB(u), nil
}
