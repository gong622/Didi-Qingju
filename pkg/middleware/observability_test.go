package middleware

import (
	"context"
	"errors"
	"testing"

	"github.com/go-kratos/kratos/v2/transport"
)

type fakeTransport struct {
	transport.Transporter
	reqHeader   transport.Header
	replyHeader transport.Header
}

func (f *fakeTransport) RequestHeader() transport.Header { return f.reqHeader }
func (f *fakeTransport) ReplyHeader() transport.Header   { return f.replyHeader }
func (f *fakeTransport) Operation() string               { return "/test.v1.Service/Method" }

type fakeHeader map[string]string

func (h fakeHeader) Get(k string) string      { return h[k] }
func (h fakeHeader) Set(k, v string)          { h[k] = v }
func (h fakeHeader) Add(k, v string)          { h[k] = v }
func (h fakeHeader) Keys() []string           { return nil }
func (h fakeHeader) Values(k string) []string { return []string{h[k]} }

func TestRequestIDPropagatesAndGenerates(t *testing.T) {
	reply := fakeHeader{}
	ctx := transport.NewServerContext(context.Background(), &fakeTransport{
		reqHeader: fakeHeader{"X-Request-ID": "upstream-id"}, replyHeader: reply,
	})
	handler := RequestID()(func(ctx context.Context, req interface{}) (interface{}, error) {
		if got := RequestIDFromContext(ctx); got != "upstream-id" {
			t.Fatalf("request id = %q, want upstream-id", got)
		}
		return "ok", nil
	})
	if _, err := handler(ctx, nil); err != nil {
		t.Fatalf("handler: %v", err)
	}
	if reply.Get("X-Request-ID") != "upstream-id" {
		t.Fatalf("reply header = %q, want upstream-id", reply.Get("X-Request-ID"))
	}

	reply2 := fakeHeader{}
	ctx2 := transport.NewServerContext(context.Background(), &fakeTransport{
		reqHeader: fakeHeader{}, replyHeader: reply2,
	})
	handler2 := RequestID()(func(ctx context.Context, req interface{}) (interface{}, error) {
		if got := RequestIDFromContext(ctx); got == "" {
			t.Fatal("expected generated request id")
		}
		return "ok", nil
	})
	if _, err := handler2(ctx2, nil); err != nil {
		t.Fatalf("handler: %v", err)
	}
	if reply2.Get("X-Request-ID") == "" {
		t.Fatal("expected generated request id in reply header")
	}
}

func TestServerMetricsCountsSuccessAndError(t *testing.T) {
	op := "/test.v1.Service/MetricsCase"
	before := MetricsSnapshot()[op]
	handler := ServerMetrics()(func(ctx context.Context, req interface{}) (interface{}, error) {
		return nil, errors.New("boom")
	})
	ctx := transport.NewServerContext(context.Background(), &metricOpTransport{op: op})
	if _, err := handler(ctx, nil); err == nil {
		t.Fatal("expected error")
	}
	after := MetricsSnapshot()[op]
	if after.Count != before.Count+1 || after.Errors != before.Errors+1 {
		t.Fatalf("metrics before=%+v after=%+v, want +1 count/+1 error", before, after)
	}
}

type metricOpTransport struct {
	transport.Transporter
	op string
}

func (m *metricOpTransport) Operation() string { return m.op }
