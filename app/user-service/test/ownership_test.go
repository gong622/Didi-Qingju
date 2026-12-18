// Package test user-service 用户资料归属校验单元测试（防水平越权）。
package test

import (
	"context"
	"testing"

	v1 "qingju-bike/api/user/v1"
	"qingju-bike/app/user-service/internal/service"
	"qingju-bike/pkg/auth"
)

func TestUserOwnershipGuard(t *testing.T) {
	uc := newUseCase(t)
	uid, err := uc.Register(context.Background(), "13900003333", "pass123456", "owner")
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	svc := service.NewUserService(uc)
	ctx := context.Background()

	// 本人查询 → 放行
	if _, err := svc.GetUser(auth.WithTestUser(ctx, uid, auth.RoleUser), &v1.GetUserRequest{UserId: uid}); err != nil {
		t.Fatalf("self get should pass: %v", err)
	}
	// 他人查询 → 拒绝
	if _, err := svc.GetUser(auth.WithTestUser(ctx, uid+1, auth.RoleUser), &v1.GetUserRequest{UserId: uid}); err == nil {
		t.Fatal("other user's get should be denied")
	}
	// 他人更新 → 拒绝
	if _, err := svc.UpdateUser(auth.WithTestUser(ctx, uid+1, auth.RoleUser), &v1.UpdateUserRequest{UserId: uid, Nickname: "hack"}); err == nil {
		t.Fatal("other user's update should be denied")
	}
	// admin 更新他人 → 放行
	if _, err := svc.UpdateUser(auth.WithTestUser(ctx, 0, auth.RoleAdmin), &v1.UpdateUserRequest{UserId: uid, Nickname: "renamed"}); err != nil {
		t.Fatalf("admin update should pass: %v", err)
	}
	// 未登录（无 Claims，Role 回落 user、UserID=0 ≠ target）→ 拒绝
	if _, err := svc.GetUser(ctx, &v1.GetUserRequest{UserId: uid}); err == nil {
		t.Fatal("unauthenticated get should be denied")
	}
}
