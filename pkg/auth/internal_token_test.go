// Package auth 服务间 gRPC 内部凭证校验单元测试。
package auth

import (
	"context"
	"testing"

	"github.com/go-kratos/kratos/v2/transport"
)

// fakeTokenTransport 服务端 transport 测试桩
type fakeTokenTransport struct {
	transport.Transporter
	kind   transport.Kind
	header transport.Header
}

func (f *fakeTokenTransport) Kind() transport.Kind            { return f.kind }
func (f *fakeTokenTransport) RequestHeader() transport.Header { return f.header }

type tokenHeader map[string]string

func (h tokenHeader) Get(k string) string          { return h[k] }
func (h tokenHeader) Set(k, v string)              { h[k] = v }
func (h tokenHeader) Add(k, v string)              { h[k] = v }
func (h tokenHeader) Keys() []string               { return nil }
func (h tokenHeader) Values(k string) []string     { return []string{h[k]} }
func (h tokenHeader) Range(f func(string, string)) {}

// newSrvCtx 构造指定协议与 header 的服务端 transport context
func newSrvCtx(kind transport.Kind, header tokenHeader) context.Context {
	return transport.NewServerContext(context.Background(), &fakeTokenTransport{kind: kind, header: header})
}

func TestInternalGRPCSkipWithTokenMatching(t *testing.T) {
	skip := InternalGRPCSkipWithToken("tok-1")
	ctx := newSrvCtx(transport.KindGRPC, tokenHeader{MetadataInternalToken: "tok-1"})
	if !skip(ctx, "/pkg.OrderService/ConfirmOrderPaid") {
		t.Fatal("matching internal token must skip auth")
	}
}

func TestInternalGRPCSkipWithTokenMismatch(t *testing.T) {
	skip := InternalGRPCSkipWithToken("tok-1")
	ctx := newSrvCtx(transport.KindGRPC, tokenHeader{MetadataInternalToken: "wrong"})
	if skip(ctx, "/pkg.OrderService/ConfirmOrderPaid") {
		t.Fatal("mismatched internal token must not skip auth")
	}
	if skip(newSrvCtx(transport.KindGRPC, tokenHeader{}), "/pkg.OrderService/ConfirmOrderPaid") {
		t.Fatal("missing internal token must not skip auth when configured")
	}
}

// 未配置 token（空）回退旧信任模式：任何 gRPC 内网调用放行
func TestInternalGRPCSkipWithEmptyTokenLegacy(t *testing.T) {
	skip := InternalGRPCSkipWithToken("")
	if !skip(newSrvCtx(transport.KindGRPC, tokenHeader{}), "/pkg.OrderService/ConfirmOrderPaid") {
		t.Fatal("empty token must fall back to legacy trust mode")
	}
}

// HTTP 请求永不因内部凭证跳过鉴权
func TestInternalGRPCSkipRejectsHTTP(t *testing.T) {
	ctx := newSrvCtx(transport.KindHTTP, tokenHeader{MetadataInternalToken: "tok-1"})
	if InternalGRPCSkipWithToken("tok-1")(ctx, "/api/v1/orders") {
		t.Fatal("HTTP requests must never skip auth via internal token")
	}
}
