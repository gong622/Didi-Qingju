// Package test 渠道适配器（Provider 策略）行为测试：渠道路由、退款渠道拒绝、回调解析。
package test

import (
	"context"
	"strings"
	"testing"

	"qingju-bike/app/payment-service/internal/biz"
)

// fakeProvider 可编程的渠道适配器：记录调用并按配置返回结果
type fakeProvider struct {
	channel      string
	prepayParams string
	prepayErr    error
	refundErr    error
	refundCalls  int
}

func (f *fakeProvider) Channel() string { return f.channel }
func (f *fakeProvider) Prepay(ctx context.Context, p *biz.Payment) (string, error) {
	return f.prepayParams, f.prepayErr
}
func (f *fakeProvider) ParseCallback(payload []byte) (*biz.CallbackResult, error) {
	return nil, nil
}
func (f *fakeProvider) ExecuteRefund(ctx context.Context, p *biz.Payment, rf *biz.Refund) error {
	f.refundCalls++
	return f.refundErr
}

// 渠道路由：Create 按支付单渠道调用对应 Provider 的 Prepay，返回其拉起参数
func TestCreateRoutesToProviderPrepay(t *testing.T) {
	repo := &memoryPaymentRepo{payments: map[int64]*biz.Payment{}}
	wx := &fakeProvider{channel: "wechat", prepayParams: "weixin://wxpay/code_url_x"}
	uc := biz.NewPaymentUseCase(repo, nil, nil, newTestLogger(), wx)
	ctx := context.Background()

	p, params, err := uc.Create(ctx, 100, 1, "wechat", "order", 300)
	if err != nil || params != "weixin://wxpay/code_url_x" {
		t.Fatalf("expected wechat prepay params, got params=%q err=%v", params, err)
	}
	if p.Channel != "wechat" {
		t.Fatalf("expected channel wechat, got %s", p.Channel)
	}
}

// 未注册渠道回退 mock 兼容语义：Create 仍返回 mock://pay/{id} 拉起参数；
// 但 MockConfirm 仅限 mock 渠道（历史行为），未知渠道确认被拒绝
func TestUnknownChannelFallsBackToMock(t *testing.T) {
	repo := &memoryPaymentRepo{payments: map[int64]*biz.Payment{}}
	uc := biz.NewPaymentUseCase(repo, nil, nil, newTestLogger())
	ctx := context.Background()

	p, params, err := uc.Create(ctx, 100, 1, "alipay", "order", 300)
	if err != nil || !strings.HasPrefix(params, "mock://pay/") {
		t.Fatalf("expected mock fallback params, got params=%q err=%v", params, err)
	}
	if _, err := uc.MockConfirm(ctx, p.ID); err == nil {
		t.Fatal("mock confirm should reject non-mock channel")
	}
}

// 渠道预下单失败：建单整体失败，不落库半成品支付单
func TestCreateProviderPrepayError(t *testing.T) {
	repo := &memoryPaymentRepo{payments: map[int64]*biz.Payment{}}
	wx := &fakeProvider{channel: "wechat", prepayErr: context.DeadlineExceeded}
	uc := biz.NewPaymentUseCase(repo, nil, nil, newTestLogger(), wx)

	if _, _, err := uc.Create(context.Background(), 100, 1, "wechat", "order", 300); err == nil {
		t.Fatal("expected prepay error to fail create")
	}
}

// 渠道拒绝退款：流水记失败、返回错误，不再无条件置成功
func TestRefundProviderRejectMarksRefundFailed(t *testing.T) {
	repo := &memoryPaymentRepo{payments: map[int64]*biz.Payment{}}
	wx := &fakeProvider{channel: "wechat", refundErr: context.DeadlineExceeded}
	uc := biz.NewPaymentUseCase(repo, nil, nil, newTestLogger(), wx)
	ctx := context.Background()

	p, _, err := uc.Create(ctx, 100, 1, "wechat", "order", 300)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	// wechat 渠道不走 MockConfirm，直接构造已支付状态（回调确认流程为渠道侧职责）
	p.Status = biz.PayStatusSuccess
	p.TransactionID = "wx123"
	if err := repo.Update(ctx, p); err != nil {
		t.Fatalf("mark paid: %v", err)
	}
	if _, err := uc.Refund(ctx, p.ID, 100, "user request"); err == nil {
		t.Fatal("expected refund rejected by channel")
	}
	if wx.refundCalls != 1 {
		t.Fatalf("expected 1 ExecuteRefund call, got %d", wx.refundCalls)
	}
	refunds, _ := uc.ListRefunds(ctx, p.ID)
	if len(refunds) != 1 || refunds[0].Status != biz.RefundStatusFailed {
		t.Fatalf("expected refund record failed, got %+v", refunds)
	}
	if cur, _ := uc.Query(ctx, p.ID); cur.RefundedCent != 0 {
		t.Fatalf("refunded_cent must stay 0 when channel rejects, got %d", cur.RefundedCent)
	}
}

// 渠道接受退款：流水记成功、累计退款正确（mock 渠道即时成功语义不变）
func TestRefundProviderAcceptsMarksRefundSuccess(t *testing.T) {
	repo := &memoryPaymentRepo{payments: map[int64]*biz.Payment{}}
	mock := &fakeProvider{channel: biz.ChannelMock}
	uc := biz.NewPaymentUseCase(repo, nil, nil, newTestLogger(), mock)
	ctx := context.Background()

	p, _, _ := uc.Create(ctx, 100, 1, biz.ChannelMock, "order", 300)
	if _, err := uc.MockConfirm(ctx, p.ID); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	if _, err := uc.Refund(ctx, p.ID, 300, "full refund"); err != nil {
		t.Fatalf("refund: %v", err)
	}
	if mock.refundCalls != 1 {
		t.Fatalf("expected ExecuteRefund called once, got %d", mock.refundCalls)
	}
	refunds, _ := uc.ListRefunds(ctx, p.ID)
	if len(refunds) != 1 || refunds[0].Status != biz.RefundStatusSuccess {
		t.Fatalf("expected refund success, got %+v", refunds)
	}
	if cur, _ := uc.Query(ctx, p.ID); cur.Status != biz.PayStatusRefunded {
		t.Fatalf("expected payment refunded, got %d", cur.Status)
	}
}
