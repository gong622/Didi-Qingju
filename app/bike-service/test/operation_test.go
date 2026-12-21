// Package test bike-service 运营区围栏与还车点判定单元测试。
package test

import (
	"context"
	"testing"

	"github.com/go-kratos/kratos/v2/log"

	"qingju-bike/app/bike-service/internal/biz"
	"qingju-bike/pkg/auth"
)

// memoryOperationRepo 内存版运营配置仓储
type memoryOperationRepo struct {
	fences []*biz.OperationFence
	points []*biz.ParkPoint
}

func (m *memoryOperationRepo) ListFences(ctx context.Context) ([]*biz.OperationFence, error) {
	return m.fences, nil
}

func (m *memoryOperationRepo) ListParkPoints(ctx context.Context) ([]*biz.ParkPoint, error) {
	return m.points, nil
}

func (m *memoryOperationRepo) SaveFence(ctx context.Context, f *biz.OperationFence) error {
	m.fences = append(m.fences, f)
	return nil
}

func (m *memoryOperationRepo) UpdateFence(ctx context.Context, f *biz.OperationFence) error {
	for i, e := range m.fences {
		if e.ID == f.ID {
			m.fences[i] = f
		}
	}
	return nil
}

func (m *memoryOperationRepo) DeleteFence(ctx context.Context, id int64) error {
	out := m.fences[:0]
	for _, e := range m.fences {
		if e.ID != id {
			out = append(out, e)
		}
	}
	m.fences = out
	return nil
}

func (m *memoryOperationRepo) SaveParkPoint(ctx context.Context, p *biz.ParkPoint) error {
	m.points = append(m.points, p)
	return nil
}

func (m *memoryOperationRepo) UpdateParkPoint(ctx context.Context, p *biz.ParkPoint) error {
	for i, e := range m.points {
		if e.ID == p.ID {
			m.points[i] = p
		}
	}
	return nil
}

func (m *memoryOperationRepo) DeleteParkPoint(ctx context.Context, id int64) error {
	out := m.points[:0]
	for _, e := range m.points {
		if e.ID != id {
			out = append(out, e)
		}
	}
	m.points = out
	return nil
}

// testFences 与 seed.go 演示数据同构的围栏/还车点
func testFences() []*biz.OperationFence {
	return []*biz.OperationFence{
		{ID: 1, Name: "核心区", FenceType: biz.FenceTypeCircle, CenterLat: 34.786302, CenterLng: 113.687333, RadiusM: 1500, Status: 0},
		{ID: 2, Name: "东侧区", FenceType: biz.FenceTypeRect, MinLat: 34.780000, MinLng: 113.692000, MaxLat: 34.793000, MaxLng: 113.705000, Status: 0},
		{ID: 3, Name: "停用区", FenceType: biz.FenceTypeCircle, CenterLat: 34.786302, CenterLng: 113.687333, RadiusM: 1500, Status: 1},
	}
}

func testPoints() []*biz.ParkPoint {
	return []*biz.ParkPoint{
		{ID: 1, Name: "省汇中心", Latitude: 34.786302, Longitude: 113.687333, RadiusM: 50, Status: 0},
		{ID: 2, Name: "停用点", Latitude: 34.786302, Longitude: 113.687333, RadiusM: 50, Status: 1},
	}
}

func TestInOperationArea(t *testing.T) {
	uc := biz.NewOperationUseCase(&memoryOperationRepo{fences: testFences()}, nopLogger{})
	ctx := context.Background()

	// 交叉口中心 → 在圆形围栏内
	if ok, _ := uc.InOperationArea(ctx, 34.786302, 113.687333); !ok {
		t.Fatal("want in area at fence center")
	}
	// 距中心约 1km（纬度差约 0.009）→ 仍在核心区内
	if ok, _ := uc.InOperationArea(ctx, 34.795300, 113.687333); !ok {
		t.Fatal("want in area ~1km from center")
	}
	// 距中心约 3km → 区外
	if ok, _ := uc.InOperationArea(ctx, 34.813300, 113.687333); ok {
		t.Fatal("want out of area ~3km from center")
	}
	// 矩形围栏内部
	if ok, _ := uc.InOperationArea(ctx, 34.786000, 113.698000); !ok {
		t.Fatal("want in rect fence")
	}
	// 矩形围栏外
	if ok, _ := uc.InOperationArea(ctx, 34.775000, 113.698000); ok {
		t.Fatal("want out of rect fence")
	}
}

func TestParkable(t *testing.T) {
	uc := biz.NewOperationUseCase(&memoryOperationRepo{fences: testFences(), points: testPoints()}, nopLogger{})
	ctx := context.Background()

	// 还车点坐标 → 可还车
	ok, name, dist, err := uc.Parkable(ctx, 34.786302, 113.687333)
	if err != nil || !ok {
		t.Fatalf("want parkable, ok=%v err=%v", ok, err)
	}
	if name != "省汇中心" || dist > 1 {
		t.Fatalf("nearest = %s %.1fm, want 省汇中心 <1m", name, dist)
	}
	// 距还车点约 100m（经度差约 0.0011）→ 不可还车，返回最近点信息
	ok, name, dist, err = uc.Parkable(ctx, 34.786302, 113.688433)
	if err != nil {
		t.Fatalf("parkable err: %v", err)
	}
	if ok {
		t.Fatal("want not parkable ~100m away")
	}
	if name != "省汇中心" || dist < 90 || dist > 130 {
		t.Fatalf("nearest = %s %.1fm, want 省汇中心 ~100m", name, dist)
	}
}

func TestValidateLocation(t *testing.T) {
	uc := biz.NewOperationUseCase(&memoryOperationRepo{fences: testFences(), points: testPoints()}, nopLogger{})
	ctx := context.Background()

	// 区内且可停
	check, err := uc.ValidateLocation(ctx, 34.786302, 113.687333)
	if err != nil || !check.InArea || !check.Parkable {
		t.Fatalf("want in_area+parkable, got %+v err=%v", check, err)
	}
	// 区外
	check, err = uc.ValidateLocation(ctx, 34.700000, 113.600000)
	if err != nil {
		t.Fatalf("validate err: %v", err)
	}
	if check.InArea || check.Parkable {
		t.Fatalf("want outside area, got %+v", check)
	}
}

type nopLogger struct{}

func (nopLogger) Log(log.Level, ...interface{}) error { return nil }

func adminCtx() context.Context {
	return auth.WithRole(context.Background(), auth.RoleAdmin)
}

func TestFenceCRUDAndDisabledFiltering(t *testing.T) {
	repo := &memoryOperationRepo{fences: testFences(), points: testPoints()}
	uc := biz.NewOperationUseCase(repo, nopLogger{})

	// 非管理员拒绝
	if _, err := uc.CreateFence(context.Background(), &biz.OperationFence{
		Name: "新围栏", FenceType: biz.FenceTypeCircle, CenterLat: 34.78, CenterLng: 113.68, RadiusM: 500,
	}); err == nil {
		t.Fatal("non-admin create fence should be denied")
	}

	// admin 新建围栏 → C 端列表可见
	f, err := uc.CreateFence(adminCtx(), &biz.OperationFence{
		Name: "新围栏", FenceType: biz.FenceTypeCircle, CenterLat: 34.78, CenterLng: 113.68, RadiusM: 500,
	})
	if err != nil {
		t.Fatalf("create fence: %v", err)
	}
	if f.ID == 0 || f.Status != 0 {
		t.Fatalf("unexpected created fence: %+v", f)
	}

	// 参数校验：circle 缺半径
	if _, err := uc.CreateFence(adminCtx(), &biz.OperationFence{
		Name: "坏围栏", FenceType: biz.FenceTypeCircle, CenterLat: 34.78, CenterLng: 113.68,
	}); err == nil {
		t.Fatal("circle fence without radius should be rejected")
	}
	// 参数校验：rect min >= max
	if _, err := uc.CreateFence(adminCtx(), &biz.OperationFence{
		Name: "坏围栏", FenceType: biz.FenceTypeRect, MinLat: 34.79, MinLng: 113.68, MaxLat: 34.78, MaxLng: 113.69,
	}); err == nil {
		t.Fatal("rect fence with min >= max should be rejected")
	}

	// 停用后 C 端列表不再返回
	f.Status = 1
	if _, err := uc.UpdateFence(adminCtx(), f); err != nil {
		t.Fatalf("update fence: %v", err)
	}
	list, _ := uc.ListFences(context.Background())
	for _, e := range list {
		if e.ID == f.ID {
			t.Fatal("disabled fence should be filtered from C-end list")
		}
	}

	// 删除
	if err := uc.DeleteFence(adminCtx(), f.ID); err != nil {
		t.Fatalf("delete fence: %v", err)
	}
}

func TestParkPointCRUDAndDisabledFiltering(t *testing.T) {
	repo := &memoryOperationRepo{fences: testFences(), points: testPoints()}
	uc := biz.NewOperationUseCase(repo, nopLogger{})

	p, err := uc.CreateParkPoint(adminCtx(), &biz.ParkPoint{Name: "新P点", Latitude: 34.79, Longitude: 113.69, RadiusM: 50})
	if err != nil {
		t.Fatalf("create park point: %v", err)
	}
	if p.ID == 0 || p.Status != 0 {
		t.Fatalf("unexpected created park point: %+v", p)
	}
	// 缺半径拒绝
	if _, err := uc.CreateParkPoint(adminCtx(), &biz.ParkPoint{Name: "坏P点", Latitude: 34.79, Longitude: 113.69}); err == nil {
		t.Fatal("park point without radius should be rejected")
	}

	p.Status = 1
	if _, err := uc.UpdateParkPoint(adminCtx(), p); err != nil {
		t.Fatalf("update park point: %v", err)
	}
	list, _ := uc.ListParkPoints(context.Background())
	for _, e := range list {
		if e.ID == p.ID {
			t.Fatal("disabled park point should be filtered from C-end list")
		}
	}

	if err := uc.DeleteParkPoint(adminCtx(), p.ID); err != nil {
		t.Fatalf("delete park point: %v", err)
	}
}

func TestListBikesAdminOnly(t *testing.T) {
	repo := &memoryBikeRepo{bikes: map[string]*biz.Bike{}}
	uc := biz.NewBikeUseCase(repo, nopLogger{})
	if _, _, err := uc.ListBikes(context.Background(), 1, 20); err == nil {
		t.Fatal("non-admin list bikes should be denied")
	}
	if _, _, err := uc.ListBikes(adminCtx(), 1, 20); err != nil {
		t.Fatalf("admin list bikes: %v", err)
	}
}
