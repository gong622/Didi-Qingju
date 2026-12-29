// Package redis 分布式锁集成测试：需要本地 Redis（127.0.0.1:6379），不可用时跳过。
package redis_test

import (
	"context"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	pkgredis "qingju-bike/pkg/database/redis"
)

func newRedis(t *testing.T) *redis.Client {
	cli, err := pkgredis.New(pkgredis.Config{Addr: "127.0.0.1:6379"})
	if err != nil {
		t.Skipf("redis unavailable, skip lock tests: %v", err)
	}
	t.Cleanup(func() { _ = cli.Close() })
	return cli
}

func TestLockAcquireReleaseCycle(t *testing.T) {
	cli := newRedis(t)
	ctx := context.Background()

	lock, err := pkgredis.AcquireLock(ctx, cli, "test:lock:cycle", 5*time.Second)
	if err != nil {
		t.Fatalf("acquire lock: %v", err)
	}
	if lock == nil {
		t.Fatal("expected lock acquired on free key")
	}

	// 二次获取同 key 应失败
	second, err := pkgredis.AcquireLock(ctx, cli, "test:lock:cycle", 5*time.Second)
	if err != nil {
		t.Fatalf("second acquire: %v", err)
	}
	if second != nil {
		t.Fatal("expected second acquire to fail while held")
	}

	// 首次释放成功
	if err := lock.Release(ctx); err != nil {
		t.Fatalf("release: %v", err)
	}

	// 释放后重复释放：必须返回 ErrLockNotHeld（而非误删他人锁或空操作成功）
	if err := lock.Release(ctx); err != pkgredis.ErrLockNotHeld {
		t.Fatalf("double release err = %v, want ErrLockNotHeld", err)
	}

	// 释放后锁可被重新获取
	third, err := pkgredis.AcquireLock(ctx, cli, "test:lock:cycle", 5*time.Second)
	if err != nil || third == nil {
		t.Fatalf("re-acquire after release: lock=%v err=%v", third, err)
	}
	_ = third.Release(ctx)
}

// 跨持有者误释放防护：A 释放锁并重复释放时，不得删除他人持有的锁
func TestLockReleaseDoesNotDeleteOthersLock(t *testing.T) {
	cli := newRedis(t)
	ctx := context.Background()

	a, err := pkgredis.AcquireLock(ctx, cli, "test:lock:owner", 5*time.Second)
	if err != nil || a == nil {
		t.Fatalf("acquire A: lock=%v err=%v", a, err)
	}
	// A 正常释放后 B 抢到锁
	if err := a.Release(ctx); err != nil {
		t.Fatalf("release A: %v", err)
	}
	b, err := pkgredis.AcquireLock(ctx, cli, "test:lock:owner", 5*time.Second)
	if err != nil || b == nil {
		t.Fatalf("acquire B: lock=%v err=%v", b, err)
	}
	// A 再次（重复）释放：不得影响 B 持有的锁
	if err := a.Release(ctx); err != pkgredis.ErrLockNotHeld {
		t.Fatalf("stale release err = %v, want ErrLockNotHeld", err)
	}
	if err := b.Release(ctx); err != nil {
		t.Fatalf("release B: %v", err)
	}
}
