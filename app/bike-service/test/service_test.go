// Package test bike-service 管理端 service 层鉴权单元测试。
package test

import (
	"context"
	"testing"

	v1 "qingju-bike/api/bike/v1"
	"qingju-bike/app/bike-service/internal/biz"
	"qingju-bike/app/bike-service/internal/service"
	"qingju-bike/pkg/auth"
)

func TestCreateBikeAdminOnlyAtService(t *testing.T) {
	uc := biz.NewBikeUseCase(&memoryBikeRepo{bikes: map[string]*biz.Bike{}}, nopLogger{})
	svc := service.NewBikeService(uc, biz.NewOperationUseCase(&memoryOperationRepo{}, nopLogger{}))
	ctx := context.Background()

	// 普通用户 → 拒绝
	if _, err := svc.CreateBike(auth.WithTestUser(ctx, 1, auth.RoleUser), &v1.CreateBikeRequest{BikeNo: "QJDENY"}); err == nil {
		t.Fatal("non-admin create bike should be denied")
	}
	// admin → 放行
	if _, err := svc.CreateBike(auth.WithTestUser(ctx, 1, auth.RoleAdmin), &v1.CreateBikeRequest{BikeNo: "QJOK", Battery: 90}); err != nil {
		t.Fatalf("admin create bike should pass: %v", err)
	}
	// 未登录（无 Claims）→ 拒绝
	if _, err := svc.CreateBike(ctx, &v1.CreateBikeRequest{BikeNo: "QJANON"}); err == nil {
		t.Fatal("unauthenticated create bike should be denied")
	}
}
