// Package test location-service 单元测试。
package test

import (
	"context"
	"sync"
	"testing"
	"time"

	"qingju-bike/app/location-service/internal/biz"
)

type errNotFound struct{}

func (errNotFound) Error() string { return "not found" }

type memoryLocationRepo struct {
	mu     sync.Mutex // flush goroutine 与测试主协程并发访问，须加锁（-race 下无锁必报）
	points []biz.LocationPoint
}

func (m *memoryLocationRepo) Save(ctx context.Context, p *biz.LocationPoint) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.points = append(m.points, *p)
	return nil
}

func (m *memoryLocationRepo) SaveBatch(ctx context.Context, points []*biz.LocationPoint) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range points {
		m.points = append(m.points, *p)
	}
	return nil
}

// count 返回当前落库点数（加锁快照）
func (m *memoryLocationRepo) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.points)
}

func (m *memoryLocationRepo) Latest(ctx context.Context, orderID int64) (*biz.LocationPoint, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var found *biz.LocationPoint
	for i := range m.points {
		if m.points[i].OrderID == orderID {
			found = &m.points[i]
		}
	}
	if found == nil {
		return nil, errNotFound{}
	}
	p := *found
	return &p, nil
}

func (m *memoryLocationRepo) Track(ctx context.Context, orderID int64, from, to time.Time) ([]*biz.LocationPoint, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []*biz.LocationPoint{}
	for i := range m.points {
		if m.points[i].OrderID == orderID {
			p := m.points[i]
			out = append(out, &p)
		}
	}
	return out, nil
}

func TestUploadAndTrack(t *testing.T) {
	uc := biz.NewLocationUseCase(&memoryLocationRepo{}, newTestLogger())
	ctx := context.Background()

	if err := uc.Upload(ctx, 0, 1, 39.99, 116.47); err != nil {
		t.Fatalf("upload: %v", err)
	}
	if err := uc.Upload(ctx, 0, 1, 39.995, 116.475); err != nil {
		t.Fatalf("upload: %v", err)
	}

	track, err := uc.Track(ctx, 0, 1, time.Time{}, time.Time{})
	if err != nil {
		t.Fatalf("track: %v", err)
	}
	if len(track) != 2 {
		t.Fatalf("track points = %d, want 2", len(track))
	}
}

// --- 订单归属校验（越权防护） ---

// fakeOrderClient 内存版订单归属表：orderID → ownerUserID；missing=true 模拟订单不存在
type fakeOrderClient struct {
	owners  map[int64]int64
	missing map[int64]bool
}

func (f *fakeOrderClient) GetOrder(ctx context.Context, orderID, userID int64) (int64, error) {
	if f.missing[orderID] {
		return 0, errNotFound{}
	}
	return f.owners[orderID], nil
}

func newOwnershipUC(repo *memoryLocationRepo, client biz.OrderClient) *biz.LocationUseCase {
	return biz.NewLocationUseCase(repo, newTestLogger()).AttachOrderClient(client)
}

// 本人订单：上传/查询轨迹放行
func TestOwnershipAllowsOrderOwner(t *testing.T) {
	repo := &memoryLocationRepo{}
	uc := newOwnershipUC(repo, &fakeOrderClient{owners: map[int64]int64{100: 7}})
	ctx := context.Background()

	if err := uc.Upload(ctx, 7, 100, 39.99, 116.47); err != nil {
		t.Fatalf("owner upload should pass: %v", err)
	}
	if _, err := uc.Track(ctx, 7, 100, time.Time{}, time.Time{}); err != nil {
		t.Fatalf("owner track should pass: %v", err)
	}
}

// 非本人订单：上传与查询均拒绝，且不落库
func TestOwnershipRejectsNonOwner(t *testing.T) {
	repo := &memoryLocationRepo{}
	uc := newOwnershipUC(repo, &fakeOrderClient{owners: map[int64]int64{100: 7}})
	ctx := context.Background()

	if err := uc.Upload(ctx, 8, 100, 39.99, 116.47); err == nil {
		t.Fatal("non-owner upload should be rejected")
	}
	if repo.count() != 0 {
		t.Fatalf("rejected upload should not persist, points = %d", repo.count())
	}
	if _, err := uc.Track(ctx, 8, 100, time.Time{}, time.Time{}); err == nil {
		t.Fatal("non-owner track should be rejected")
	}
}

// 订单不存在：拒绝且返回 NotFound 语义（错误中不区分存在性）
func TestOwnershipRejectsMissingOrder(t *testing.T) {
	uc := newOwnershipUC(&memoryLocationRepo{}, &fakeOrderClient{owners: map[int64]int64{}, missing: map[int64]bool{100: true}})
	ctx := context.Background()

	if err := uc.Upload(ctx, 7, 100, 39.99, 116.47); err == nil {
		t.Fatal("upload for missing order should be rejected")
	}
	if _, err := uc.Latest(ctx, 7, 100); err == nil {
		t.Fatal("latest for missing order should be rejected")
	}
}

// 未配置 order 依赖（降级）或内网调用（userID=0）：跳过校验，保持原行为
func TestOwnershipSkippedWhenDisabledOrInternal(t *testing.T) {
	repo := &memoryLocationRepo{}
	uc := biz.NewLocationUseCase(repo, newTestLogger()) // 未 AttachOrderClient
	ctx := context.Background()

	if err := uc.Upload(ctx, 8, 100, 39.99, 116.47); err != nil {
		t.Fatalf("upload without order client should degrade to pass: %v", err)
	}

	uc2 := newOwnershipUC(&memoryLocationRepo{}, &fakeOrderClient{owners: map[int64]int64{}})
	if err := uc2.Upload(ctx, 0, 100, 39.99, 116.47); err != nil {
		t.Fatalf("internal call (userID=0) should skip ownership check: %v", err)
	}
}
