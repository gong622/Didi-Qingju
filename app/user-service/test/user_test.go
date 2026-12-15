// Package test user-service 单元测试。
package test

import (
	"context"
	"testing"

	"qingju-bike/app/user-service/internal/biz"
)

// errNotFound 模拟仓储未找到错误
type errNotFound struct{}

func (errNotFound) Error() string { return "not found" }

// memoryUserRepo 内存版仓储（无 DB 依赖的纯 biz 单测）
type memoryUserRepo struct {
	users map[string]*biz.User // key: phone
}

func (m *memoryUserRepo) Save(ctx context.Context, u *biz.User) error {
	m.users[u.Phone] = u
	return nil
}

func (m *memoryUserRepo) FindByID(ctx context.Context, id int64) (*biz.User, error) {
	for _, u := range m.users {
		if u.ID == id {
			return u, nil
		}
	}
	return nil, errNotFound{}
}

func (m *memoryUserRepo) FindByPhone(ctx context.Context, phone string) (*biz.User, error) {
	if u, ok := m.users[phone]; ok {
		return u, nil
	}
	return nil, errNotFound{}
}

func (m *memoryUserRepo) Update(ctx context.Context, u *biz.User) error {
	m.users[u.Phone] = u
	return nil
}

func newUseCase(t *testing.T) *biz.UserUseCase {
	t.Helper()
	return biz.NewUserUseCase(&memoryUserRepo{users: map[string]*biz.User{}}, newTestLogger())
}

func TestRegisterAndLogin(t *testing.T) {
	uc := newUseCase(t)
	ctx := context.Background()

	uid, err := uc.Register(ctx, "13800001111", "secret123", "")
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if uid <= 0 {
		t.Fatalf("invalid uid: %d", uid)
	}

	// 重复注册应报错
	if _, err := uc.Register(ctx, "13800001111", "secret123", ""); err == nil {
		t.Fatal("expected duplicate register to fail")
	}

	// 正确密码登录
	u, err := uc.Login(ctx, "13800001111", "secret123")
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	if u.ID != uid {
		t.Fatalf("uid mismatch: got %d want %d", u.ID, uid)
	}

	// 错误密码
	if _, err := uc.Login(ctx, "13800001111", "wrong-password"); err == nil {
		t.Fatal("expected wrong password to fail")
	}
}

func TestRegisterInvalidPhone(t *testing.T) {
	uc := newUseCase(t)
	if _, err := uc.Register(context.Background(), "12345", "secret123", ""); err == nil {
		t.Fatal("expected invalid phone to fail")
	}
}

func TestUpdateProfile(t *testing.T) {
	uc := newUseCase(t)
	ctx := context.Background()
	uid, _ := uc.Register(ctx, "13900002222", "secret123", "老王")

	u, err := uc.UpdateProfile(ctx, uid, "新王", "http://avatar.example/a.png")
	if err != nil {
		t.Fatalf("update profile: %v", err)
	}
	if u.Nickname != "新王" || u.Avatar != "http://avatar.example/a.png" {
		t.Fatalf("profile not updated: %+v", u)
	}
}
