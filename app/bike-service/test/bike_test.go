// Package test bike-service 单元测试。
package test

import (
	"context"
	"testing"

	"qingju-bike/app/bike-service/internal/biz"
)

type errNotFound struct{}

func (errNotFound) Error() string { return "not found" }

type memoryBikeRepo struct {
	bikes map[string]*biz.Bike
}

func (m *memoryBikeRepo) Save(ctx context.Context, b *biz.Bike) error {
	m.bikes[b.BikeNo] = b
	return nil
}

func (m *memoryBikeRepo) FindByNo(ctx context.Context, bikeNo string) (*biz.Bike, error) {
	if b, ok := m.bikes[bikeNo]; ok {
		return b, nil
	}
	return nil, errNotFound{}
}

func (m *memoryBikeRepo) UpdateStatus(ctx context.Context, bikeNo string, status int32, lat, lng float64) error {
	if b, ok := m.bikes[bikeNo]; ok {
		b.Status = status
		b.Latitude = lat
		b.Longitude = lng
	}
	return nil
}

func (m *memoryBikeRepo) TryLockStatus(ctx context.Context, bikeNo string, fromStatus, toStatus int32) (bool, int32, error) {
	b, ok := m.bikes[bikeNo]
	if !ok {
		return false, -1, errNotFound{}
	}
	if b.Status != fromStatus {
		return false, b.Status, nil
	}
	b.Status = toStatus
	return true, toStatus, nil
}

func (m *memoryBikeRepo) List(ctx context.Context, offset, limit int) ([]*biz.Bike, int64, error) {
	out := make([]*biz.Bike, 0)
	for _, b := range m.bikes {
		out = append(out, b)
	}
	return out, int64(len(out)), nil
}

func (m *memoryBikeRepo) ListByStatus(ctx context.Context, status int32) ([]*biz.Bike, error) {
	out := make([]*biz.Bike, 0)
	for _, b := range m.bikes {
		if b.Status == status {
			out = append(out, b)
		}
	}
	return out, nil
}

func (m *memoryBikeRepo) GeoUpsert(ctx context.Context, bikeNo string, lat, lng float64) error {
	return nil
}
func (m *memoryBikeRepo) GeoRemove(ctx context.Context, bikeNo string) error { return nil }
func (m *memoryBikeRepo) GeoNearby(ctx context.Context, lat, lng, radiusKm float64, limit int) ([]biz.NearbyBike, error) {
	return nil, nil
}

func TestReportStatusAndScan(t *testing.T) {
	uc := biz.NewBikeUseCase(&memoryBikeRepo{bikes: map[string]*biz.Bike{}}, newTestLogger())
	ctx := context.Background()

	if _, err := uc.Create(ctx, "BJ001", 88.5, 39.99, 116.47); err != nil {
		t.Fatalf("create bike: %v", err)
	}

	if err := uc.ReportStatus(ctx, "BJ001", biz.StatusRiding, 39.995, 116.475); err != nil {
		t.Fatalf("report status: %v", err)
	}

	b, err := uc.Scan(ctx, "BJ001")
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if b.Status != biz.StatusRiding {
		t.Fatalf("status = %d, want %d", b.Status, biz.StatusRiding)
	}
}

func TestScanUnknownBike(t *testing.T) {
	uc := biz.NewBikeUseCase(&memoryBikeRepo{bikes: map[string]*biz.Bike{}}, newTestLogger())
	if _, err := uc.Scan(context.Background(), "NOPE"); err == nil {
		t.Fatal("expected scan unknown bike to fail")
	}
}

// 锁上报守卫：空闲车辆拒绝 MQTT 上报的「骑行中」，防止无订单上报把车锁死（2026-12-19 QJ0001）
func TestReportLockStatusRejectsRidingWhenIdle(t *testing.T) {
	ctx := context.Background()
	repo := &memoryBikeRepo{bikes: map[string]*biz.Bike{}}
	uc := biz.NewBikeUseCase(repo, newTestLogger())
	if _, err := uc.Create(ctx, "BJ001", 88.5, 39.99, 116.47); err != nil {
		t.Fatalf("create bike: %v", err)
	}

	// 空闲(0)收到锁上报 riding(1)：应拒绝写库，状态保持 0
	if err := uc.ReportLockStatus(ctx, "BJ001", biz.StatusRiding, 39.995, 116.475); err != nil {
		t.Fatalf("lock report riding should be ignored without error: %v", err)
	}
	b, err := uc.Scan(ctx, "BJ001")
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if b.Status != biz.StatusIdle {
		t.Fatalf("status = %d, want idle(%d)", b.Status, biz.StatusIdle)
	}

	// 骑行中(经 gRPC ReportStatus 开始)收到锁上报 riding：跟随刷新，允许
	if err := uc.ReportStatus(ctx, "BJ001", biz.StatusRiding, 39.995, 116.475); err != nil {
		t.Fatalf("grpc report riding: %v", err)
	}
	if err := uc.ReportLockStatus(ctx, "BJ001", biz.StatusRiding, 39.996, 116.476); err != nil {
		t.Fatalf("lock report riding while riding: %v", err)
	}
	b, _ = uc.Scan(ctx, "BJ001")
	if b.Status != biz.StatusRiding {
		t.Fatalf("status = %d, want riding(%d)", b.Status, biz.StatusRiding)
	}

	// 骑行中收到锁上报空闲(0)：放行（还车/锁止上报不应被拦截）
	if err := uc.ReportLockStatus(ctx, "BJ001", biz.StatusIdle, 39.996, 116.476); err != nil {
		t.Fatalf("lock report idle while riding: %v", err)
	}
	b, _ = uc.Scan(ctx, "BJ001")
	if b.Status != biz.StatusIdle {
		t.Fatalf("status = %d, want idle(%d)", b.Status, biz.StatusIdle)
	}
}

// fakeOrderClient 内存版 order-service 客户端（MQTT 守卫/启动自愈测试用）
type fakeOrderClient struct {
	active     bool            // 全局兜底答案（activeByNo 未命中时使用）
	activeByNo map[string]bool // 按车辆编号的答案；nil 表示不启用
	err        error
	queries    []string
}

func (f *fakeOrderClient) HasActiveOrder(ctx context.Context, bikeNo string) (bool, error) {
	f.queries = append(f.queries, bikeNo)
	if f.activeByNo != nil {
		return f.activeByNo[bikeNo], f.err
	}
	return f.active, f.err
}

// TestReportLockStatusWithOrderClient 接入 order-service 后的守卫严格校验：
// 有骑行中订单放行（自愈下单后回写失败场景），无订单或查询失败拒绝（fail-safe）。
func TestReportLockStatusWithOrderClient(t *testing.T) {
	ctx := context.Background()
	newUC := func(c biz.OrderClient) *biz.BikeUseCase {
		repo := &memoryBikeRepo{bikes: map[string]*biz.Bike{}}
		uc := biz.NewBikeUseCase(repo, newTestLogger())
		uc.AttachOrderClient(c)
		if _, err := uc.Create(ctx, "BJ001", 88.5, 39.99, 116.47); err != nil {
			t.Fatalf("create bike: %v", err)
		}
		return uc
	}

	// 空闲 + order-service 确认存在骑行中订单：放行（自愈）
	oc := &fakeOrderClient{active: true}
	uc := newUC(oc)
	if err := uc.ReportLockStatus(ctx, "BJ001", biz.StatusRiding, 39.995, 116.475); err != nil {
		t.Fatalf("lock report with active order: %v", err)
	}
	if b, _ := uc.Scan(ctx, "BJ001"); b.Status != biz.StatusRiding {
		t.Fatalf("status = %d, want riding(%d)", b.Status, biz.StatusRiding)
	}
	if len(oc.queries) != 1 || oc.queries[0] != "BJ001" {
		t.Fatalf("order queries = %v, want [BJ001]", oc.queries)
	}

	// 空闲 + 无骑行中订单：拒绝
	uc2 := newUC(&fakeOrderClient{active: false})
	if err := uc2.ReportLockStatus(ctx, "BJ001", biz.StatusRiding, 39.995, 116.475); err != nil {
		t.Fatalf("lock report without active order should be ignored: %v", err)
	}
	if b, _ := uc2.Scan(ctx, "BJ001"); b.Status != biz.StatusIdle {
		t.Fatalf("status = %d, want idle(%d)", b.Status, biz.StatusIdle)
	}

	// 空闲 + order-service 查询失败：拒绝（fail-safe）
	uc3 := newUC(&fakeOrderClient{err: errNotFound{}})
	if err := uc3.ReportLockStatus(ctx, "BJ001", biz.StatusRiding, 39.995, 116.475); err != nil {
		t.Fatalf("lock report with order client error should be ignored: %v", err)
	}
	if b, _ := uc3.Scan(ctx, "BJ001"); b.Status != biz.StatusIdle {
		t.Fatalf("status = %d, want idle(%d)", b.Status, biz.StatusIdle)
	}
}

func TestTryLockStatusAtomicPreventsDoubleOpen(t *testing.T) {
	repo := &memoryBikeRepo{bikes: map[string]*biz.Bike{}}
	uc := biz.NewBikeUseCase(repo, newTestLogger())
	ctx := context.Background()
	if err := repo.Save(ctx, &biz.Bike{BikeNo: "BJ-LOCK", Status: biz.StatusIdle}); err != nil {
		t.Fatalf("save bike: %v", err)
	}

	locked, status, err := uc.TryLock(ctx, "BJ-LOCK", biz.StatusIdle, biz.StatusRiding)
	if err != nil || !locked || status != biz.StatusRiding {
		t.Fatalf("first lock = (%v, %d, %v), want (true, 1, nil)", locked, status, err)
	}
	locked, status, err = uc.TryLock(ctx, "BJ-LOCK", biz.StatusIdle, biz.StatusRiding)
	if err != nil || locked || status != biz.StatusRiding {
		t.Fatalf("second lock = (%v, %d, %v), want (false, 1, nil)", locked, status, err)
	}
	if _, _, err := uc.TryLock(ctx, "NOPE", biz.StatusIdle, biz.StatusRiding); err == nil {
		t.Fatal("lock on unknown bike should fail")
	}
}

// 启动自愈：无进行中订单的「骑行中」脏状态车辆复位为空闲；
// 有订单/查询失败/客户端未配置时不动作（fail-safe）。
func TestRepairStuckRiding(t *testing.T) {
	ctx := context.Background()
	newRepo := func() *memoryBikeRepo {
		return &memoryBikeRepo{bikes: map[string]*biz.Bike{
			"BJ-STUCK":  {BikeNo: "BJ-STUCK", Status: biz.StatusRiding},  // 脏状态：无订单
			"BJ-RIDING": {BikeNo: "BJ-RIDING", Status: biz.StatusRiding}, // 真实骑行中：有订单
			"BJ-IDLE":   {BikeNo: "BJ-IDLE", Status: biz.StatusIdle},
		}}
	}
	statusOf := func(t *testing.T, repo *memoryBikeRepo, no string) int32 {
		t.Helper()
		b, err := repo.FindByNo(ctx, no)
		if err != nil {
			t.Fatalf("find %s: %v", no, err)
		}
		return b.Status
	}

	// 无订单脏状态 → 复位空闲；有订单 → 保持骑行中
	repo := newRepo()
	uc := biz.NewBikeUseCase(repo, newTestLogger())
	uc.AttachOrderClient(&fakeOrderClient{activeByNo: map[string]bool{"BJ-RIDING": true}})
	if err := uc.RepairStuckRiding(ctx); err != nil {
		t.Fatalf("repair: %v", err)
	}
	if got := statusOf(t, repo, "BJ-STUCK"); got != biz.StatusIdle {
		t.Fatalf("BJ-STUCK status = %d, want idle(%d)", got, biz.StatusIdle)
	}
	if got := statusOf(t, repo, "BJ-RIDING"); got != biz.StatusRiding {
		t.Fatalf("BJ-RIDING status = %d, want riding(%d)", got, biz.StatusRiding)
	}
	if got := statusOf(t, repo, "BJ-IDLE"); got != biz.StatusIdle {
		t.Fatalf("BJ-IDLE status = %d, want idle(%d)", got, biz.StatusIdle)
	}

	// order-service 查询失败：全部保持原状态，返回错误供启动重试
	repo2 := newRepo()
	uc2 := biz.NewBikeUseCase(repo2, newTestLogger())
	uc2.AttachOrderClient(&fakeOrderClient{err: errNotFound{}})
	if err := uc2.RepairStuckRiding(ctx); err == nil {
		t.Fatal("repair should return error when order client fails")
	}
	if got := statusOf(t, repo2, "BJ-STUCK"); got != biz.StatusRiding {
		t.Fatalf("BJ-STUCK status = %d, want riding untouched on error", got)
	}

	// 客户端未配置：跳过自愈，不报错、不改动
	repo3 := newRepo()
	uc3 := biz.NewBikeUseCase(repo3, newTestLogger())
	if err := uc3.RepairStuckRiding(ctx); err != nil {
		t.Fatalf("repair without order client should skip silently: %v", err)
	}
	if got := statusOf(t, repo3, "BJ-STUCK"); got != biz.StatusRiding {
		t.Fatalf("BJ-STUCK status = %d, want riding untouched when client missing", got)
	}
}
