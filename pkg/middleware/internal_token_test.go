// Package middleware 客户端内部凭证注入单元测试。
package middleware

import (
	"context"
	"testing"

	"github.com/go-kratos/kratos/v2/transport"

	pkgauth "qingju-bike/pkg/auth"
)

// token 非空：出站请求必须携带 x-internal-token
func TestClientInternalTokenInjectsHeader(t *testing.T) {
	h := fakeHeader{}
	ctx := transport.NewClientContext(context.Background(), &fakeTransport{reqHeader: h})
	handler := ClientInternalToken("tok-1")(func(ctx context.Context, req interface{}) (interface{}, error) {
		return "ok", nil
	})
	if _, err := handler(ctx, struct{}{}); err != nil {
		t.Fatalf("handler: %v", err)
	}
	if got := h.Get(pkgauth.MetadataInternalToken); got != "tok-1" {
		t.Fatalf("internal token = %q, want %q", got, "tok-1")
	}
}

// token 为空：不注入（保持报文干净，对端走旧信任模式）
func TestClientInternalTokenEmptyNoInject(t *testing.T) {
	h := fakeHeader{}
	ctx := transport.NewClientContext(context.Background(), &fakeTransport{reqHeader: h})
	handler := ClientInternalToken("")(func(ctx context.Context, req interface{}) (interface{}, error) {
		return "ok", nil
	})
	if _, err := handler(ctx, struct{}{}); err != nil {
		t.Fatalf("handler: %v", err)
	}
	if got := h.Get(pkgauth.MetadataInternalToken); got != "" {
		t.Fatalf("no header expected for empty token, got %q", got)
	}
}
