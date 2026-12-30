// Package middleware 客户端出站中间件单元测试。
package middleware

import (
	"context"
	"testing"
	"time"

	kratoserr "github.com/go-kratos/kratos/v2/errors"
)

func TestClientTimeoutInjectsDeadline(t *testing.T) {
	var hasDeadline bool
	handler := ClientTimeout(time.Second)(func(ctx context.Context, req interface{}) (interface{}, error) {
		_, hasDeadline = ctx.Deadline()
		return "ok", nil
	})
	out, err := handler(context.Background(), nil)
	if err != nil || out != "ok" {
		t.Fatalf("handler err=%v out=%v", err, out)
	}
	if !hasDeadline {
		t.Fatal("expected deadline injected for deadline-less context")
	}
}

func TestClientTimeoutRespectsExistingDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	want, _ := ctx.Deadline()
	var got time.Time
	handler := ClientTimeout(time.Millisecond)(func(ctx context.Context, req interface{}) (interface{}, error) {
		got, _ = ctx.Deadline()
		return nil, nil
	})
	if _, err := handler(ctx, nil); err != nil {
		t.Fatalf("handler: %v", err)
	}
	if !got.Equal(want) {
		t.Fatal("existing deadline must not be overridden")
	}
}

// 仅 Unavailable（连接未建立）重试；业务错误与超时不重试
func TestClientRetryOnlyOnUnavailable(t *testing.T) {
	calls := 0
	handler := ClientRetry(2)(func(ctx context.Context, req interface{}) (interface{}, error) {
		calls++
		if calls < 3 {
			return nil, kratoserr.New(503, "TEST", "conn refused")
		}
		return "ok", nil
	})
	out, err := handler(context.Background(), nil)
	if err != nil || out != "ok" {
		t.Fatalf("expected success after retries, err=%v out=%v", err, out)
	}
	if calls != 3 {
		t.Fatalf("calls = %d, want 3", calls)
	}

	// 业务错误（400）不重试
	calls = 0
	handler = ClientRetry(2)(func(ctx context.Context, req interface{}) (interface{}, error) {
		calls++
		return nil, kratoserr.BadRequest("TEST", "bad input")
	})
	if _, err := handler(context.Background(), nil); err == nil {
		t.Fatal("expected business error to propagate")
	}
	if calls != 1 {
		t.Fatalf("business error must not retry, calls = %d", calls)
	}

	// 超时不重试（写操作不可盲目重放）
	calls = 0
	handler = ClientRetry(2)(func(ctx context.Context, req interface{}) (interface{}, error) {
		calls++
		return nil, context.DeadlineExceeded
	})
	if _, err := handler(context.Background(), nil); err == nil {
		t.Fatal("expected deadline error to propagate")
	}
	if calls != 1 {
		t.Fatalf("timeout must not retry, calls = %d", calls)
	}
}
