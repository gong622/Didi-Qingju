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

	if err := uc.Upload(ctx, 1, 39.99, 116.47); err != nil {
		t.Fatalf("upload: %v", err)
	}
	if err := uc.Upload(ctx, 1, 39.995, 116.475); err != nil {
		t.Fatalf("upload: %v", err)
	}

	track, err := uc.Track(ctx, 1, time.Time{}, time.Time{})
	if err != nil {
		t.Fatalf("track: %v", err)
	}
	if len(track) != 2 {
		t.Fatalf("track points = %d, want 2", len(track))
	}
}
