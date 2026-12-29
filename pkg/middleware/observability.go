// Package middleware 观测性中间件：请求 ID 注入与进程内请求计数/耗时统计。
package middleware

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"

	"github.com/go-kratos/kratos/v2/middleware"
	"github.com/go-kratos/kratos/v2/transport"
)

const requestIDHeader = "X-Request-ID"

type requestIDKey struct{}

// RequestID 从入站请求读取或生成 X-Request-ID，并写入上下文与响应头。
func RequestID() middleware.Middleware {
	return func(handler middleware.Handler) middleware.Handler {
		return func(ctx context.Context, req interface{}) (interface{}, error) {
			id := ""
			if tr, ok := transport.FromServerContext(ctx); ok {
				id = tr.RequestHeader().Get(requestIDHeader)
			}
			if id == "" {
				id = newRequestID()
			}
			if tr, ok := transport.FromServerContext(ctx); ok {
				tr.ReplyHeader().Set(requestIDHeader, id)
			}
			ctx = context.WithValue(ctx, requestIDKey{}, id)
			return handler(ctx, req)
		}
	}
}

func newRequestID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return time.Now().Format("20060102150405")
	}
	return hex.EncodeToString(b)
}

// RequestIDFromContext 从上下文取当前请求 ID，便于业务日志关联。
func RequestIDFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(requestIDKey{}).(string); ok {
		return v
	}
	return ""
}

type opMetrics struct {
	Count   int64 `json:"count"`
	Errors  int64 `json:"errors"`
	TotalMs int64 `json:"total_ms"`
	MaxMs   int64 `json:"max_ms"`
}

var (
	metricsMu sync.Mutex
	metrics   = map[string]*opMetrics{}
)

// ServerMetrics 统计按操作维度聚合的请求数、错误数与耗时。
func ServerMetrics() middleware.Middleware {
	return func(handler middleware.Handler) middleware.Handler {
		return func(ctx context.Context, req interface{}) (interface{}, error) {
			op := "unknown"
			if tr, ok := transport.FromServerContext(ctx); ok {
				op = tr.Operation()
			}
			start := time.Now()
			reply, err := handler(ctx, req)
			elapsed := time.Since(start).Milliseconds()
			recordMetrics(op, elapsed, err != nil)
			return reply, err
		}
	}
}

func recordMetrics(op string, elapsedMs int64, failed bool) {
	metricsMu.Lock()
	defer metricsMu.Unlock()
	m, ok := metrics[op]
	if !ok {
		m = &opMetrics{}
		metrics[op] = m
	}
	m.Count++
	if failed {
		m.Errors++
	}
	m.TotalMs += elapsedMs
	if elapsedMs > m.MaxMs {
		m.MaxMs = elapsedMs
	}
}

// MetricsSnapshot 返回当前进程内指标快照（JSON 序列化）。
func MetricsSnapshot() map[string]opMetrics {
	metricsMu.Lock()
	defer metricsMu.Unlock()
	out := make(map[string]opMetrics, len(metrics))
	for op, m := range metrics {
		out[op] = *m
	}
	return out
}
