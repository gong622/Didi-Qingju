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
	refunds  []*biz.Refund
}

func newMemoryPaymentRepo() *memoryPaymentRepo {
	return &memoryPaymentRepo{payments: map[int64]*biz.Payment{}}
}

// 以值拷贝模拟数据库行语义：FindByID 返回副本，写入存副本，
// 避免 biz 层先改实体字段导致 CAS 比较到被污染的状态
func (m *memoryPaymentRepo) Save(ctx context.Context, p *biz.Payment) error {
	cp := *p
	m.payments[p.ID] = &cp
	return nil
}

func (m *memoryPaymentRepo) FindByID(ctx context.Context, id int64) (*biz.Payment, error) {
	if p, ok := m.payments[id]; ok {
		cp := *p
		return &cp, nil
	}
	return nil, errNotFound{}
}

func (m *memoryPaymentRepo) Update(ctx context.Context, p *biz.Payment) error {
	cp := *p
	m.payments[p.ID] = &cp
	return nil
}

// UpdateWithStatusCheck 内存版 CAS：仅当库中当前 status == fromStatus 时写入
func (m *memoryPaymentRepo) UpdateWithStatusCheck(ctx context.Context, p *biz.Payment, fromStatus int32) (bool, error) {
	cur, ok := m.payments[p.ID]
	if !ok || cur.Status != fromStatus {
		return false, nil
	}
	cp := *p
	m.payments[p.ID] = &cp
	return true, nil
}

// ApplyRefund 内存版原子退款：仅当已成功且累计退款不超额时累加，退满置已退款
func (m *memoryPaymentRepo) ApplyRefund(ctx context.Context, paymentID, refundCent int64) (bool, error) {
	cur, ok := m.payments[paymentID]
	if !ok || cur.Status != biz.PayStatusSuccess || cur.RefundedCent+refundCent > cur.AmountCent {
		return false, nil
	}
	cp := *cur
	cp.RefundedCent += refundCent
	if cp.RefundedCent >= cp.AmountCent {
		cp.Status = biz.PayStatusRefunded
	}
	m.payments[paymentID] = &cp
	return true, nil
}

func (m *memoryPaymentRepo) SaveRefund(ctx context.Context, rf *biz.Refund) error {
	cp := *rf
	m.refunds = append(m.refunds, &cp)
	return nil
}

func (m *memoryPaymentRepo) UpdateRefundStatus(ctx context.Context, refundID int64, status int32) error {
	for _, r := range m.refunds {
		if r.ID == refundID {
			r.Status = status
		}
	}
	return nil
}

func (m *memoryPaymentRepo) ListRefunds(ctx context.Context, paymentID int64) ([]*biz.Refund, error) {
	out := make([]*biz.Refund, 0)
	for _, r := range m.refunds {
		if r.PaymentID == paymentID {
			cp := *r
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (m *memoryPaymentRepo) ListStalePaid(ctx context.Context, cutoff time.Time, limit int) ([]*biz.Payment, error) {
	out := make([]*biz.Payment, 0)
	for _, p := range m.payments {
		if p.Status == biz.PayStatusSuccess && !p.CallbackConfirmed &&
			(p.BizType == biz.BizTypeOrder || p.BizType == biz.BizTypeRideCard) &&
			p.PaidAt.Before(cutoff) {
			cp := *p
			out = append(out, &cp)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func (m *memoryPaymentRepo) MarkCallbackConfirmed(ctx context.Context, paymentID int64) error {
	if p, ok := m.payments[paymentID]; ok {
		p.CallbackConfirmed = true
	}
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

// --- 状态机 CAS（读-改-写竞态防护） ---

// raceRepo 模拟「读取到旧值、写入前状态已被并发修改」的窗口：首次 FindByID 返回
// 旧状态快照（Pending），此后返回库中真实状态，使 CAS 分支真正被触发。
type raceRepo struct {
	*memoryPaymentRepo
	staleFirst bool
}

func (r *raceRepo) FindByID(ctx context.Context, id int64) (*biz.Payment, error) {
	p, err := r.memoryPaymentRepo.FindByID(ctx, id)
	if err != nil {
		return p, err
	}
	if r.staleFirst {
		r.staleFirst = false
		stale := *p
		stale.Status = biz.PayStatusPending
		return &stale, nil
	}
	return p, nil
}

// 支付单在读取后被并发关闭：CAS 失败复查到 Closed，MockConfirm 应拒绝且不得覆盖关闭态
func TestMockConfirmCASRejectsStateChange(t *testing.T) {
	repo := &memoryPaymentRepo{payments: map[int64]*biz.Payment{}}
	order := &fakeOrderClient{}
	uc := biz.NewPaymentUseCase(&raceRepo{memoryPaymentRepo: repo, staleFirst: true}, order, nil, newTestLogger())
	ctx := context.Background()
	p, _, _ := uc.Create(ctx, 100, 1, "mock", "order", 300)

	// 模拟并发窗口：读取后、写入前，另一请求已将支付单关闭
	repo.payments[p.ID].Status = biz.PayStatusClosed

	if _, err := uc.MockConfirm(ctx, p.ID); err == nil {
		t.Fatal("expected mock confirm on concurrently-closed payment to fail")
	}
	if got := repo.payments[p.ID].Status; got != biz.PayStatusClosed {
		t.Fatalf("status = %d, want closed preserved(4)", got)
	}
	if len(order.calls) != 0 {
		t.Fatalf("order callback should not fire on stale confirm, calls = %v", order.calls)
	}
}

// CAS 失败后复查到已成功（另一并发确认先赢）：按幂等返回且回调不重复触发
func TestMockConfirmCASIdempotentReturnsSuccess(t *testing.T) {
	repo := &memoryPaymentRepo{payments: map[int64]*biz.Payment{}}
	order := &fakeOrderClient{}
	uc := biz.NewPaymentUseCase(&raceRepo{memoryPaymentRepo: repo, staleFirst: true}, order, nil, newTestLogger())
	ctx := context.Background()
	p, _, _ := uc.Create(ctx, 100, 1, "mock", "order", 300)

	// 模拟并发窗口：另一请求已把支付单置为成功
	winner := *repo.payments[p.ID]
	winner.Status = biz.PayStatusSuccess
	winner.TransactionID = "MOCK-CONCURRENT"
	repo.payments[p.ID] = &winner

	confirmed, err := uc.MockConfirm(ctx, p.ID)
	if err != nil {
		t.Fatalf("concurrent confirm should be idempotent: %v", err)
	}
	if confirmed.Status != biz.PayStatusSuccess {
		t.Fatalf("status = %d, want success", confirmed.Status)
	}
	if len(order.calls) != 0 {
		t.Fatalf("order callback should not fire on idempotent path, calls = %v", order.calls)
	}
}

// 已退款支付单不可再退款（CAS 拒绝），押金退还依赖该约束防止重复退款
func TestRefundTwiceFails(t *testing.T) {
	repo := &memoryPaymentRepo{payments: map[int64]*biz.Payment{}}
	uc := biz.NewPaymentUseCase(repo, nil, nil, newTestLogger())
	ctx := context.Background()
	p, _, _ := uc.Create(ctx, 100, 1, "mock", "order", 300)
	if _, err := uc.MockConfirm(ctx, p.ID); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	if _, err := uc.Refund(ctx, p.ID, 300, "first"); err != nil {
		t.Fatalf("first refund: %v", err)
	}
	if _, err := uc.Refund(ctx, p.ID, 300, "second"); err == nil {
		t.Fatal("expected second refund on refunded payment to fail")
	}
}

// 待支付单被并发关闭后（CAS 失败复查到 Closed），Close 幂等路径应返回成功
func TestCloseConcurrentIdempotent(t *testing.T) {
	repo := &memoryPaymentRepo{payments: map[int64]*biz.Payment{}}
	uc := biz.NewPaymentUseCase(&raceRepo{memoryPaymentRepo: repo, staleFirst: true}, nil, nil, newTestLogger())
	ctx := context.Background()
	p, _, _ := uc.Create(ctx, 100, 1, "mock", "order", 300)

	// 模拟并发窗口：另一请求已关闭
	repo.payments[p.ID].Status = biz.PayStatusClosed

	closed, err := uc.Close(ctx, p.ID, "concurrent duplicate")
	if err != nil {
		t.Fatalf("concurrent close should be idempotent: %v", err)
	}
	if closed.Status != biz.PayStatusClosed {
		t.Fatalf("status = %d, want closed(4)", closed.Status)
	}
}

// --- 退款流水（部分退款可追溯） ---

// 部分退款：支付单保持已支付、流水落成功、累计金额正确；退满后支付单置为已退款
func TestRefundPartialThenFull(t *testing.T) {
	repo := newMemoryPaymentRepo()
	uc := biz.NewPaymentUseCase(repo, nil, nil, newTestLogger())
	ctx := context.Background()
	p, _, _ := uc.Create(ctx, 100, 1, "mock", "order", 1000)
	if _, err := uc.MockConfirm(ctx, p.ID); err != nil {
		t.Fatalf("confirm: %v", err)
	}

	// 第一笔部分退款 300
	r1, err := uc.Refund(ctx, p.ID, 300, "partial 1")
	if err != nil {
		t.Fatalf("partial refund: %v", err)
	}
	if r1.Status != biz.PayStatusSuccess {
		t.Fatalf("status after partial refund = %d, want success", r1.Status)
	}
	if r1.RefundedCent != 300 {
		t.Fatalf("refunded_cent = %d, want 300", r1.RefundedCent)
	}

	// 第二笔部分退款 700：退满置已退款
	r2, err := uc.Refund(ctx, p.ID, 700, "partial 2")
	if err != nil {
		t.Fatalf("full refund: %v", err)
	}
	if r2.Status != biz.PayStatusRefunded {
		t.Fatalf("status after full refund = %d, want refunded", r2.Status)
	}

	// 再退：拒绝
	if _, err := uc.Refund(ctx, p.ID, 100, "over"); err == nil {
		t.Fatal("expected refund on fully refunded payment to fail")
	}

	// 流水三笔（2 成功 1 无），累计 = 1000
	records, err := uc.ListRefunds(ctx, p.ID)
	if err != nil {
		t.Fatalf("list refunds: %v", err)
	}
	if len(records) != 2 {
		t.Fatalf("refund records = %d, want 2", len(records))
	}
	for _, r := range records {
		if r.Status != biz.RefundStatusSuccess {
			t.Fatalf("refund %d status = %d, want success", r.ID, r.Status)
		}
	}
}

// 超额退款拒绝：累计 + 本次不得超过支付金额
func TestRefundRejectsOverRefund(t *testing.T) {
	repo := newMemoryPaymentRepo()
	uc := biz.NewPaymentUseCase(repo, nil, nil, newTestLogger())
	ctx := context.Background()
	p, _, _ := uc.Create(ctx, 100, 1, "mock", "order", 500)
	if _, err := uc.MockConfirm(ctx, p.ID); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	if _, err := uc.Refund(ctx, p.ID, 600, "over"); err == nil {
		t.Fatal("expected over-refund to fail")
	}
	if _, err := uc.Refund(ctx, p.ID, 0, "zero"); err == nil {
		t.Fatal("expected zero refund to fail")
	}
}

// 待支付单不可退款
func TestRefundPendingFailsLedger(t *testing.T) {
	repo := newMemoryPaymentRepo()
	uc := biz.NewPaymentUseCase(repo, nil, nil, newTestLogger())
	ctx := context.Background()
	p, _, _ := uc.Create(ctx, 100, 1, "mock", "order", 500)
	if _, err := uc.Refund(ctx, p.ID, 100, "pending"); err == nil {
		t.Fatal("expected refund on pending payment to fail")
	}
	if records, _ := uc.ListRefunds(ctx, p.ID); len(records) != 0 {
		t.Fatalf("failed refund should not persist ledger, records = %d", len(records))
	}
}

// --- 回调补偿扫描 ---

// MockConfirm 回调成功后标记 callback_confirmed，补偿扫描跳过已确认单
func TestCallbackSweepSkipsConfirmed(t *testing.T) {
	repo := newMemoryPaymentRepo()
	order := &fakeOrderClient{}
	uc := biz.NewPaymentUseCase(repo, order, nil, newTestLogger())
	ctx := context.Background()
	p, _, _ := uc.Create(ctx, 100, 1, "mock", "order", 300)
	if _, err := uc.MockConfirm(ctx, p.ID); err != nil {
		t.Fatalf("confirm: %v", err)
	}

	// 刚支付（未过 stale 窗口）：扫描不到
	healed, err := uc.SweepStaleCallbacks(ctx, 5*time.Minute, 100)
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if healed != 0 {
		t.Fatalf("fresh payment should not be swept, healed = %d", healed)
	}
	if len(order.calls) != 1 {
		t.Fatalf("order callback calls = %d, want 1 (from confirm only)", len(order.calls))
	}
}

// 已成功但回调未确认的旧支付单：补偿重发回调并标记确认
func TestCallbackSweepHealsStalePaid(t *testing.T) {
	repo := newMemoryPaymentRepo()
	order := &fakeOrderClient{}
	uc := biz.NewPaymentUseCase(repo, order, nil, newTestLogger())
	ctx := context.Background()
	p, _, _ := uc.Create(ctx, 100, 1, "mock", "order", 300)
	// 直接置为已成功且回调未确认（模拟 MockConfirm 成功后回调丢失）
	cur := repo.payments[p.ID]
	cur.Status = biz.PayStatusSuccess
	cur.TransactionID = "MOCK-X"
	cur.PaidAt = time.Now().Add(-10 * time.Minute)

	healed, err := uc.SweepStaleCallbacks(ctx, 5*time.Minute, 100)
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if healed != 1 {
		t.Fatalf("healed = %d, want 1", healed)
	}
	if len(order.calls) != 1 || order.calls[0] != [2]int64{100, p.ID} {
		t.Fatalf("order callback calls = %v, want [[100 %d]]", order.calls, p.ID)
	}
	if !repo.payments[p.ID].CallbackConfirmed {
		t.Fatal("healed payment should be marked callback confirmed")
	}
	// 二次扫描：已确认不再重发
	healed, err = uc.SweepStaleCallbacks(ctx, 5*time.Minute, 100)
	if err != nil || healed != 0 {
		t.Fatalf("second sweep healed = %d err = %v, want 0/nil", healed, err)
	}
	if len(order.calls) != 1 {
		t.Fatalf("order callback calls = %d, want 1 (no duplicate)", len(order.calls))
	}
}

// 回调持续失败：补偿扫描不标记确认，下一轮继续重试
func TestCallbackSweepRetriesOnFailure(t *testing.T) {
	repo := newMemoryPaymentRepo()
	order := &fakeOrderClient{fail: true}
	uc := biz.NewPaymentUseCase(repo, order, nil, newTestLogger())
	ctx := context.Background()
	p, _, _ := uc.Create(ctx, 100, 1, "mock", "order", 300)
	cur := repo.payments[p.ID]
	cur.Status = biz.PayStatusSuccess
	cur.TransactionID = "MOCK-X"
	cur.PaidAt = time.Now().Add(-10 * time.Minute)

	if healed, _ := uc.SweepStaleCallbacks(ctx, 5*time.Minute, 100); healed != 0 {
		t.Fatalf("failed callback should not count as healed, healed = %d", healed)
	}
	if repo.payments[p.ID].CallbackConfirmed {
		t.Fatal("failed callback must not be marked confirmed")
	}
}
