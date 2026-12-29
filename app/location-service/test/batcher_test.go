// Package test location-service 批量写入器与削峰降级单元测试。
package test

import (
	"context"
	"sync"
	"testing"
	"time"

	"qingju-bike/app/location-service/internal/biz"
	"qingju-bike/app/location-service/internal/data"
)

// waitFor 轮询等待条件成立（异步刷盘无通知，用短轮询收口）
func waitFor(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not met within timeout")
}

func TestBatcherFlushBySize(t *testing.T) {
	repo := &memoryLocationRepo{}
	var mu sync.Mutex
	var batches [][]int
	batcher := biz.NewBatcher(biz.BatcherConfig{BufferSize: 64, FlushSize: 5, FlushInterval: time.Hour},
		func(ctx context.Context, points []*biz.LocationPoint) error {
			mu.Lock()
			batches = append(batches, []int{len(points)})
			mu.Unlock()
			return repo.SaveBatch(ctx, points)
		}, newTestLogger())
	defer batcher.Close()

	uc := biz.NewLocationUseCase(repo, newTestLogger()).AttachSink(batcher)
	ctx := context.Background()
	for i := 0; i < 5; i++ {
		if err := uc.Upload(ctx, 0, 1, 39.99+float64(i)*0.001, 116.47); err != nil {
			t.Fatalf("upload: %v", err)
		}
	}
	waitFor(t, time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(batches) > 0
	})
	if repo.count() != 5 {
		t.Fatalf("flushed points = %d, want 5", repo.count())
	}

	track, err := uc.Track(ctx, 0, 1, time.Time{}, time.Time{})
	if err != nil || len(track) != 5 {
		t.Fatalf("track = %d err=%v, want 5", len(track), err)
	}
}

func TestBatcherFlushByIntervalAndClose(t *testing.T) {
	repo := &memoryLocationRepo{}
	batcher := biz.NewBatcher(biz.BatcherConfig{BufferSize: 64, FlushSize: 100, FlushInterval: 20 * time.Millisecond},
		repo.SaveBatch, newTestLogger())

	if err := batcher.Append(context.Background(), &biz.LocationPoint{OrderID: 7, Latitude: 1, Longitude: 2, ReportedAt: time.Now()}); err != nil {
		t.Fatalf("append: %v", err)
	}
	// 定时刷盘兜底
	waitFor(t, time.Second, func() bool { return repo.count() == 1 })

	// Close 后 Append 拒绝
	if err := batcher.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if err := batcher.Append(context.Background(), &biz.LocationPoint{OrderID: 7}); err != biz.ErrSinkClosed {
		t.Fatalf("append after close = %v, want ErrSinkClosed", err)
	}
}

func TestBatcherRetainsPointsOnFlushFailure(t *testing.T) {
	repo := &memoryLocationRepo{}
	calls := 0
	batcher := biz.NewBatcher(biz.BatcherConfig{BufferSize: 64, FlushSize: 3, FlushInterval: 15 * time.Millisecond},
		func(ctx context.Context, points []*biz.LocationPoint) error {
			calls++
			if calls < 2 { // 首次刷盘失败，验证点被保留重试
				return context.DeadlineExceeded
			}
			return repo.SaveBatch(ctx, points)
		}, newTestLogger())
	defer batcher.Close()

	for i := 0; i < 3; i++ {
		if err := batcher.Append(context.Background(), &biz.LocationPoint{OrderID: 1}); err != nil {
			t.Fatalf("append: %v", err)
		}
	}
	waitFor(t, time.Second, func() bool { return repo.count() == 3 })
}

func TestUploadWithoutSinkFallsBackToSyncSave(t *testing.T) {
	repo := &memoryLocationRepo{}
	uc := biz.NewLocationUseCase(repo, newTestLogger())
	if err := uc.Upload(context.Background(), 0, 9, 39.99, 116.47); err != nil {
		t.Fatalf("upload: %v", err)
	}
	if repo.count() != 1 {
		t.Fatalf("points = %d, want 1 (sync path)", repo.count())
	}
}

func TestKafkaSinkDisabledFallsBackToBatcher(t *testing.T) {
	repo := &memoryLocationRepo{}
	batcher := biz.NewBatcher(biz.BatcherConfig{BufferSize: 16, FlushSize: 2, FlushInterval: 15 * time.Millisecond},
		repo.SaveBatch, newTestLogger())
	defer batcher.Close()

	// 未启用 Kafka（producer=nil）时 sink 直连降级通道
	sink := data.NewKafkaSink(nil, batcher)
	uc := biz.NewLocationUseCase(repo, newTestLogger()).AttachSink(sink)
	for i := 0; i < 2; i++ {
		if err := uc.Upload(context.Background(), 0, 3, 39.99, 116.47); err != nil {
			t.Fatalf("upload: %v", err)
		}
	}
	waitFor(t, time.Second, func() bool { return repo.count() == 2 })
}
