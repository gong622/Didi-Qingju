// Package test payment-service 单元测试。
package test

import (
	"context"
	"testing"

	"qingju-bike/app/payment-service/internal/biz"
)

type errNotFound struct{}

func (errNotFound) Error() string { return "not found" }

type memoryPaymentRepo struct {
	payments map[int64]*biz.Payment
}

func (m *memoryPaymentRepo) Save(ctx context.Context, p *biz.Payment) error {
	m.payments[p.ID] = p
	return nil
}

func (m *memoryPaymentRepo) FindByID(ctx context.Context, id int64) (*biz.Payment, error) {
	if p, ok := m.payments[id]; ok {
		return p, nil
	}
	return nil, errNotFound{}
}

func (m *memoryPaymentRepo) Update(ctx context.Context, p *biz.Payment) error {
	m.payments[p.ID] = p
	return nil
}

// fakeOrderClient 记录支付成功回调调用；fail=true 模拟回调失败（不影响确认成功）
type fakeOrderClient struct {
	calls [][2]int64 // orderID, paymentID
	fail  bool
}

func (f *fakeOrderClient) ConfirmOrderPaid(ctx context.Context, orderID, paymentID int64) error {
	if f.fail {
		return errNotFound{}
	}
	f.calls = append(f.calls, [2]int64{orderID, paymentID})
	return nil
}

func TestCreatePendingPayment(t *testing.T) {
	uc := biz.NewPaymentUseCase(&memoryPaymentRepo{payments: map[int64]*biz.Payment{}}, nil, newTestLogger())
	p, params, err := uc.Create(context.Background(), 100, 1, "mock", 300)
	if err != nil {
		t.Fatalf("create payment: %v", err)
	}
	if p.Status != biz.PayStatusPending {
		t.Fatalf("mock payment status = %d, want pending(0)", p.Status)
	}
	if params == "" {
		t.Fatal("pay params should not be empty")
	}
}

func TestMockConfirmFlow(t *testing.T) {
	repo := &memoryPaymentRepo{payments: map[int64]*biz.Payment{}}
	order := &fakeOrderClient{}
	uc := biz.NewPaymentUseCase(repo, order, newTestLogger())
	ctx := context.Background()

	p, _, _ := uc.Create(ctx, 100, 1, "mock", 300)

	confirmed, err := uc.MockConfirm(ctx, p.ID)
	if err != nil {
		t.Fatalf("mock confirm: %v", err)
	}
	if confirmed.Status != biz.PayStatusSuccess || confirmed.TransactionID == "" {
		t.Fatalf("unexpected payment: %+v", confirmed)
	}
	if len(order.calls) != 1 || order.calls[0] != [2]int64{100, p.ID} {
		t.Fatalf("order callback calls = %v, want [[100 %d]]", order.calls, p.ID)
	}
}

func TestMockConfirmIdempotent(t *testing.T) {
	repo := &memoryPaymentRepo{payments: map[int64]*biz.Payment{}}
	order := &fakeOrderClient{}
	uc := biz.NewPaymentUseCase(repo, order, newTestLogger())
	ctx := context.Background()
	p, _, _ := uc.Create(ctx, 100, 1, "mock", 300)

	if _, err := uc.MockConfirm(ctx, p.ID); err != nil {
		t.Fatalf("first confirm: %v", err)
	}
	again, err := uc.MockConfirm(ctx, p.ID)
	if err != nil {
		t.Fatalf("second confirm should be idempotent: %v", err)
	}
	if again.Status != biz.PayStatusSuccess {
		t.Fatalf("status = %d, want success", again.Status)
	}
	if len(order.calls) != 1 {
		t.Fatalf("order callback called %d times, want 1", len(order.calls))
	}
}

func TestMockConfirmOrderCallbackFailureNotBlocking(t *testing.T) {
	// 回调 order 失败：支付确认本身仍应成功（弱依赖，靠对账补偿）
	repo := &memoryPaymentRepo{payments: map[int64]*biz.Payment{}}
	uc := biz.NewPaymentUseCase(repo, &fakeOrderClient{fail: true}, newTestLogger())
	ctx := context.Background()
	p, _, _ := uc.Create(ctx, 100, 1, "mock", 300)

	confirmed, err := uc.MockConfirm(ctx, p.ID)
	if err != nil {
		t.Fatalf("confirm should succeed despite callback failure: %v", err)
	}
	if confirmed.Status != biz.PayStatusSuccess {
		t.Fatalf("status = %d, want success", confirmed.Status)
	}
}

func TestMockConfirmWrongChannel(t *testing.T) {
	repo := &memoryPaymentRepo{payments: map[int64]*biz.Payment{}}
	uc := biz.NewPaymentUseCase(repo, nil, newTestLogger())
	ctx := context.Background()
	p, _, _ := uc.Create(ctx, 100, 1, "wechat", 300)

	if _, err := uc.MockConfirm(ctx, p.ID); err == nil {
		t.Fatal("expected wechat channel mock confirm to fail")
	}
}

func TestRefundFlow(t *testing.T) {
	repo := &memoryPaymentRepo{payments: map[int64]*biz.Payment{}}
	uc := biz.NewPaymentUseCase(repo, nil, newTestLogger())
	ctx := context.Background()
	p, _, _ := uc.Create(ctx, 100, 1, "mock", 300)
	if _, err := uc.MockConfirm(ctx, p.ID); err != nil {
		t.Fatalf("confirm: %v", err)
	}

	refunded, err := uc.Refund(ctx, p.ID, 300, "test refund")
	if err != nil {
		t.Fatalf("refund: %v", err)
	}
	if refunded.Status != biz.PayStatusRefunded {
		t.Fatalf("status = %d, want refunded", refunded.Status)
	}
}

func TestRefundPendingFails(t *testing.T) {
	repo := &memoryPaymentRepo{payments: map[int64]*biz.Payment{}}
	uc := biz.NewPaymentUseCase(repo, nil, newTestLogger())
	ctx := context.Background()
	p, _, _ := uc.Create(ctx, 100, 1, "mock", 300) // 待支付，未 confirm

	if _, err := uc.Refund(ctx, p.ID, 300, "refund pending"); err == nil {
		t.Fatal("expected refund on pending payment to fail")
	}
	if _, _, err := uc.Create(ctx, p.OrderID, p.UserID, "wechat", -1); err == nil {
		t.Fatal("expected negative amount to fail")
	}
}
