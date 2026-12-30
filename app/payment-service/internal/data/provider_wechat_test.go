// Package data 微信支付渠道适配器测试：httptest 模拟微信 V3 API。
package data

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"qingju-bike/app/payment-service/internal/biz"
)

// newWechatTestServer 起本地假微信 API，返回 Provider 与请求记录
func newWechatTestServer(t *testing.T, handler http.HandlerFunc) (*WechatProvider, *[]recordedRequest) {
	t.Helper()
	var got []recordedRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = append(got, recordedRequest{path: r.URL.Path, body: string(body)})
		if handler != nil {
			handler(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	p := NewWechatProvider(&WechatConfig{
		AppID: "wx-app", MchID: "mch-1", APIV3Key: "k",
		NotifyURL: "http://cb.example/pay", BaseURL: srv.URL,
	})
	return p, &got
}

type recordedRequest struct {
	path string
	body string
}

func TestWechatPrepayReturnsCodeURL(t *testing.T) {
	p, reqs := newWechatTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code_url":"weixin://wxpay/bitz"}`))
	})
	pay := &biz.Payment{ID: 42, AmountCent: 990, Channel: "wechat"}
	params, err := p.Prepay(context.Background(), pay)
	if err != nil || params != "weixin://wxpay/bitz" {
		t.Fatalf("expected code_url, got params=%q err=%v", params, err)
	}
	if len(*reqs) != 1 || !strings.HasSuffix((*reqs)[0].path, "/v3/pay/transactions/native") {
		t.Fatalf("unexpected requests: %+v", *reqs)
	}
	body := (*reqs)[0].body
	for _, want := range []string{`"out_trade_no":"42"`, `"total":990`, `"mchid":"mch-1"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("request body missing %s: %s", want, body)
		}
	}
}

func TestWechatPrepayServerError(t *testing.T) {
	p, _ := newWechatTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"code":"INVALID_REQUEST"}`))
	})
	if _, err := p.Prepay(context.Background(), &biz.Payment{ID: 1, AmountCent: 1}); err == nil {
		t.Fatal("expected prepay error on http 400")
	}
}

func TestWechatPrepayNotConfigured(t *testing.T) {
	p := NewWechatProvider(&WechatConfig{})
	if _, err := p.Prepay(context.Background(), &biz.Payment{ID: 1}); err == nil {
		t.Fatal("expected not-configured error")
	}
	if err := p.ExecuteRefund(context.Background(), &biz.Payment{ID: 1}, &biz.Refund{ID: 2}); err == nil {
		t.Fatal("expected not-configured error on refund")
	}
}

func TestWechatParseCallback(t *testing.T) {
	p := NewWechatProvider(&WechatConfig{})
	res, err := p.ParseCallback([]byte(`{"out_trade_no":"42","transaction_id":"wx-txn-9"}`))
	if err != nil || res.PaymentID != 42 || res.TransactionID != "wx-txn-9" {
		t.Fatalf("unexpected result: %+v err=%v", res, err)
	}
	if _, err := p.ParseCallback([]byte(`{"out_trade_no":"not-numeric"}`)); err == nil {
		t.Fatal("expected error on non-numeric out_trade_no")
	}
	if _, err := p.ParseCallback([]byte(`broken`)); err == nil {
		t.Fatal("expected error on broken payload")
	}
}

func TestWechatExecuteRefund(t *testing.T) {
	p, reqs := newWechatTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"refund_id":"wx-ref-1"}`))
	})
	pay := &biz.Payment{ID: 42, AmountCent: 990}
	if err := p.ExecuteRefund(context.Background(), pay, &biz.Refund{ID: 7, AmountCent: 300}); err != nil {
		t.Fatalf("refund: %v", err)
	}
	body := (*reqs)[0].body
	for _, want := range []string{`"out_trade_no":"42"`, `"out_refund_no":"7"`, `"refund":300`, `"total":990`} {
		if !strings.Contains(body, want) {
			t.Fatalf("refund body missing %s: %s", want, body)
		}
	}
}

// 渠道标识与默认官方地址
func TestWechatDefaults(t *testing.T) {
	p := NewWechatProvider(nil)
	if p.Channel() != "wechat" {
		t.Fatalf("unexpected channel %s", p.Channel())
	}
	if p.cfg.BaseURL != wechatDefaultBaseURL {
		t.Fatalf("expected default base url, got %s", p.cfg.BaseURL)
	}
}
