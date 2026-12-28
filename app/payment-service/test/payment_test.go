// Package test payment-service 单元测试。
package test

import (
	"context"
	"testing"
	"time"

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

func (m *memoryPaymentRepo) FindLatestDeposit(ctx context.Context, userID int64) (*biz.Payment, error) {
	var latest *biz.Payment
	for _, p := range m.payments {
		if p.UserID == userID && p.BizType == biz.BizTypeDeposit && p.Status == biz.PayStatusSuccess {
			// 内存夹具 CreatedAt 为零值，用雪花 ID（单调递增）近似「最新」语义
			if latest == nil || p.ID > latest.ID {
				latest = p
			}
		}
	}
	if latest == nil {
		return nil, biz.ErrDepositNotFound
	}
	return latest, nil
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
	uc := biz.NewPaymentUseCase(&memoryPaymentRepo{payments: map[int64]*biz.Payment{}}, nil, nil, newTestLogger())
	p, params, err := uc.Create(context.Background(), 100, 1, "mock", "order", 300)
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
	uc := biz.NewPaymentUseCase(repo, order, nil, newTestLogger())
	ctx := context.Background()

	p, _, _ := uc.Create(ctx, 100, 1, "mock", "order", 300)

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
	uc := biz.NewPaymentUseCase(repo, order, nil, newTestLogger())
	ctx := context.Background()
	p, _, _ := uc.Create(ctx, 100, 1, "mock", "order", 300)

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
	uc := biz.NewPaymentUseCase(repo, &fakeOrderClient{fail: true}, nil, newTestLogger())
	ctx := context.Background()
	p, _, _ := uc.Create(ctx, 100, 1, "mock", "order", 300)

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
	uc := biz.NewPaymentUseCase(repo, nil, nil, newTestLogger())
	ctx := context.Background()
	p, _, _ := uc.Create(ctx, 100, 1, "wechat", "order", 300)

	if _, err := uc.MockConfirm(ctx, p.ID); err == nil {
		t.Fatal("expected wechat channel mock confirm to fail")
	}
}

func TestRefundFlow(t *testing.T) {
	repo := &memoryPaymentRepo{payments: map[int64]*biz.Payment{}}
	uc := biz.NewPaymentUseCase(repo, nil, nil, newTestLogger())
	ctx := context.Background()
	p, _, _ := uc.Create(ctx, 100, 1, "mock", "order", 300)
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
	uc := biz.NewPaymentUseCase(repo, nil, nil, newTestLogger())
	ctx := context.Background()
	p, _, _ := uc.Create(ctx, 100, 1, "mock", "order", 300) // 待支付，未 confirm

	if _, err := uc.Refund(ctx, p.ID, 300, "refund pending"); err == nil {
		t.Fatal("expected refund on pending payment to fail")
	}
	if _, _, err := uc.Create(ctx, p.OrderID, p.UserID, "wechat", "order", -1); err == nil {
		t.Fatal("expected negative amount to fail")
	}
}

// 关闭待支付支付单（骑行卡抵扣后作废原支付单场景）
func TestClosePendingPayment(t *testing.T) {
	repo := &memoryPaymentRepo{payments: map[int64]*biz.Payment{}}
	uc := biz.NewPaymentUseCase(repo, nil, nil, newTestLogger())
	ctx := context.Background()
	p, _, _ := uc.Create(ctx, 100, 1, "mock", "order", 300)

	closed, err := uc.Close(ctx, p.ID, "fully covered by ride card")
	if err != nil {
		t.Fatalf("close pending payment: %v", err)
	}
	if closed.Status != biz.PayStatusClosed {
		t.Fatalf("status = %d, want closed(4)", closed.Status)
	}
	// 幂等：重复关闭直接返回
	again, err := uc.Close(ctx, p.ID, "duplicate close")
	if err != nil {
		t.Fatalf("duplicate close should be idempotent: %v", err)
	}
	if again.Status != biz.PayStatusClosed {
		t.Fatalf("status = %d, want closed(4)", again.Status)
	}
	// 关闭后不可再 mock 支付
	if _, err := uc.MockConfirm(ctx, p.ID); err == nil {
		t.Fatal("expected mock confirm on closed payment to fail")
	}
}

// 已成功/已退款支付单不可关闭，避免误关有效支付单
func TestClosePaidPaymentFails(t *testing.T) {
	repo := &memoryPaymentRepo{payments: map[int64]*biz.Payment{}}
	uc := biz.NewPaymentUseCase(repo, nil, nil, newTestLogger())
	ctx := context.Background()
	p, _, _ := uc.Create(ctx, 100, 1, "mock", "order", 300)
	if _, err := uc.MockConfirm(ctx, p.ID); err != nil {
		t.Fatalf("confirm: %v", err)
	}

	if _, err := uc.Close(ctx, p.ID, "close paid"); err == nil {
		t.Fatal("expected close on paid payment to fail")
	}
	if _, err := uc.Refund(ctx, p.ID, 300, "refund"); err != nil {
		t.Fatalf("refund: %v", err)
	}
	if _, err := uc.Close(ctx, p.ID, "close refunded"); err == nil {
		t.Fatal("expected close on refunded payment to fail")
	}
}

// fakeActivityClient 记录购卡支付回调调用
type fakeActivityClient struct {
	calls [][2]int64 // cardOrderID, paymentID
}

func (f *fakeActivityClient) ConfirmCardPaid(ctx context.Context, cardOrderID, paymentID int64) error {
	f.calls = append(f.calls, [2]int64{cardOrderID, paymentID})
	return nil
}

func TestMockConfirmRoutesRideCardToActivity(t *testing.T) {
	repo := &memoryPaymentRepo{payments: map[int64]*biz.Payment{}}
	activity := &fakeActivityClient{}
	uc := biz.NewPaymentUseCase(repo, nil, activity, newTestLogger())
	ctx := context.Background()

	p, _, err := uc.Create(ctx, 500, 1, "mock", biz.BizTypeRideCard, 2500)
	if err != nil {
		t.Fatalf("create ride card payment: %v", err)
	}
	if p.BizType != biz.BizTypeRideCard {
		t.Fatalf("biz type = %q, want ride_card", p.BizType)
	}
	if _, err := uc.MockConfirm(ctx, p.ID); err != nil {
		t.Fatalf("mock confirm: %v", err)
	}
	if len(activity.calls) != 1 || activity.calls[0] != [2]int64{500, p.ID} {
		t.Fatalf("activity callback calls = %v, want [[500 %d]]", activity.calls, p.ID)
	}
}

func TestMockConfirmEmptyBizTypeDefaultsToOrder(t *testing.T) {
	repo := &memoryPaymentRepo{payments: map[int64]*biz.Payment{}}
	order := &fakeOrderClient{}
	activity := &fakeActivityClient{}
	uc := biz.NewPaymentUseCase(repo, order, activity, newTestLogger())
	ctx := context.Background()

	// 空 biz_type 兼容历史调用 → 走 order 回调
	p, _, _ := uc.Create(ctx, 100, 1, "mock", "", 300)
	if _, err := uc.MockConfirm(ctx, p.ID); err != nil {
		t.Fatalf("mock confirm: %v", err)
	}
	if len(order.calls) != 1 {
		t.Fatalf("order callback called %d times, want 1", len(order.calls))
	}
	if len(activity.calls) != 0 {
		t.Fatalf("activity callback called %d times, want 0", len(activity.calls))
	}
}

// --- 押金用例 ---

func newPaidDeposit(t *testing.T, uc *biz.PaymentUseCase, ctx context.Context, userID int64) *biz.Payment {
	t.Helper()
	p, _, err := uc.Create(ctx, 0, userID, "mock", biz.BizTypeDeposit, 9900)
	if err != nil {
		t.Fatalf("create deposit payment: %v", err)
	}
	if p.OrderID != 0 {
		t.Fatalf("deposit payment order_id = %d, want 0", p.OrderID)
	}
	confirmed, err := uc.MockConfirm(ctx, p.ID)
	if err != nil {
		t.Fatalf("mock confirm deposit: %v", err)
	}
	return confirmed
}

// 押金缴纳无需关联订单（建单前缴纳）
func TestCreateDepositPaymentWithoutOrder(t *testing.T) {
	repo := &memoryPaymentRepo{payments: map[int64]*biz.Payment{}}
	order := &fakeOrderClient{}
	uc := biz.NewPaymentUseCase(repo, order, nil, newTestLogger())
	ctx := context.Background()

	p := newPaidDeposit(t, uc, ctx, 1)
	// 押金支付成功不触发订单回调
	if len(order.calls) != 0 {
		t.Fatalf("deposit payment should not callback order, calls = %v", order.calls)
	}
	_ = p
}

// 押金状态三态：未缴 NONE / 已缴 HELD / 退还后 NONE
func TestQueryDepositStates(t *testing.T) {
	repo := &memoryPaymentRepo{payments: map[int64]*biz.Payment{}}
	uc := biz.NewPaymentUseCase(repo, nil, nil, newTestLogger())
	ctx := context.Background()

	if p, _ := uc.QueryDeposit(ctx, 1); p != nil {
		t.Fatalf("expected no deposit for fresh user, got %+v", p)
	}
	held := newPaidDeposit(t, uc, ctx, 1)
	p, err := uc.QueryDeposit(ctx, 1)
	if err != nil || p == nil || p.ID != held.ID {
		t.Fatalf("expected held deposit %d, got p=%v err=%v", held.ID, p, err)
	}
	if _, err := uc.ReleaseDeposit(ctx, 1, "order settled"); err != nil {
		t.Fatalf("release deposit: %v", err)
	}
	if p, _ := uc.QueryDeposit(ctx, 1); p != nil {
		t.Fatalf("deposit should be NONE after release, got %+v", p)
	}
}

// 押金单与订单支付单互不影响：订单支付单不占用押金态
func TestQueryDepositIgnoresOrderPayments(t *testing.T) {
	repo := &memoryPaymentRepo{payments: map[int64]*biz.Payment{}}
	uc := biz.NewPaymentUseCase(repo, nil, nil, newTestLogger())
	ctx := context.Background()

	p, _, _ := uc.Create(ctx, 100, 1, "mock", "order", 300)
	if _, err := uc.MockConfirm(ctx, p.ID); err != nil {
		t.Fatalf("confirm order payment: %v", err)
	}
	if dp, _ := uc.QueryDeposit(ctx, 1); dp != nil {
		t.Fatalf("order payment should not count as deposit, got %+v", dp)
	}
}

// 多笔押金支付单取最新一笔已成功单
func TestQueryDepositReturnsLatest(t *testing.T) {
	repo := &memoryPaymentRepo{payments: map[int64]*biz.Payment{}}
	uc := biz.NewPaymentUseCase(repo, nil, nil, newTestLogger())
	ctx := context.Background()

	first := newPaidDeposit(t, uc, ctx, 1)
	time.Sleep(2 * time.Millisecond)
	second := newPaidDeposit(t, uc, ctx, 1)
	p, err := uc.QueryDeposit(ctx, 1)
	if err != nil || p == nil || p.ID != second.ID {
		t.Fatalf("expected latest deposit %d, got %+v err=%v (first=%d)", second.ID, p, err, first.ID)
	}
}

// ReleaseDeposit 幂等：无押金可退时返回成功；退还后重复调用不报错
func TestReleaseDepositIdempotent(t *testing.T) {
	repo := &memoryPaymentRepo{payments: map[int64]*biz.Payment{}}
	uc := biz.NewPaymentUseCase(repo, nil, nil, newTestLogger())
	ctx := context.Background()

	// 无押金：幂等返回 nil
	if p, err := uc.ReleaseDeposit(ctx, 1, "no deposit"); err != nil || p != nil {
		t.Fatalf("release without deposit should be (nil,nil), got (%v,%v)", p, err)
	}
	newPaidDeposit(t, uc, ctx, 1)
	if _, err := uc.ReleaseDeposit(ctx, 1, "order settled"); err != nil {
		t.Fatalf("first release: %v", err)
	}
	// 第二次：押金已退，无在存押金，幂等成功
	if p, err := uc.ReleaseDeposit(ctx, 1, "duplicate"); err != nil || p != nil {
		t.Fatalf("duplicate release should be idempotent, got (%v,%v)", p, err)
	}
}
