// Package idgen 雪花 ID 生成器单元测试。
package idgen

import (
	"sync"
	"testing"
)

func TestNextUniqueUnderConcurrency(t *testing.T) {
	const goroutines = 16
	const perGoroutine = 500

	var mu sync.Mutex
	seen := make(map[int64]bool, goroutines*perGoroutine)
	var wg sync.WaitGroup
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			local := make([]int64, 0, perGoroutine)
			for i := 0; i < perGoroutine; i++ {
				local = append(local, Next())
			}
			mu.Lock()
			for _, id := range local {
				if seen[id] {
					mu.Unlock()
					t.Errorf("duplicate id %d", id)
					return
				}
				seen[id] = true
			}
			mu.Unlock()
		}()
	}
	wg.Wait()
	if len(seen) != goroutines*perGoroutine {
		t.Fatalf("generated %d ids, want %d", len(seen), goroutines*perGoroutine)
	}
}

func TestNextMonotonicWithinGoroutine(t *testing.T) {
	prev := Next()
	for i := 0; i < 1000; i++ {
		cur := Next()
		if cur <= prev {
			t.Fatalf("id not increasing: prev=%d cur=%d", prev, cur)
		}
		prev = cur
	}
}

func TestInitIdempotent(t *testing.T) {
	// Init 使用 sync.Once，重复调用幂等且返回相同结果
	if err := Init(0); err != nil {
		t.Fatalf("init: %v", err)
	}
	if err := Init(1); err != nil {
		t.Fatalf("second init should be no-op without error: %v", err)
	}
	// 初始化后 Next 正常
	if Next() <= 0 {
		t.Fatal("next id should be positive")
	}
}

// InitFromEnv 环境变量校验：非法值必须在生成 ID 前报错（once 之前完成校验，不受初始化时序影响）
func TestInitFromEnvValidation(t *testing.T) {
	cases := map[string]bool{
		"":      true,  // 缺省合法（按 0 初始化）
		"7":     true,  // 合法
		"1023":  true,  // 边界合法
		"1024":  false, // 超上限
		"-1":    false, // 负数
		"abc":   false, // 非数字
		"1.5":   false, // 非整数
	}
	for val, wantOK := range cases {
		t.Setenv(EnvWorkerID, val)
		err := InitFromEnv()
		if wantOK && err != nil {
			t.Fatalf("QINGJU_WORKER_ID=%q should be valid, got err=%v", val, err)
		}
		if !wantOK && err == nil {
			t.Fatalf("QINGJU_WORKER_ID=%q should be invalid", val)
		}
	}
}
