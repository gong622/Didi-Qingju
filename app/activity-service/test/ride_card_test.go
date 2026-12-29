// Package test 骑行卡单元测试：购卡/激活幂等/权益选卡与扣次。
package test

import (
	"context"
	"testing"
	"time"

	"qingju-bike/app/activity-service/internal/biz"
)

// memoryRideCardRepo 内存版骑行卡仓储
type memoryRideCardRepo struct {
	products   map[int64]*biz.RideCardProduct
	cardOrders map[int64]*biz.CardOrder
	userCards  map[int64]*biz.UserRideCard
}

func newMemoryRideCardRepo() *memoryRideCardRepo {
	return &memoryRideCardRepo{
		products:   map[int64]*biz.RideCardProduct{},
		cardOrders: map[int64]*biz.CardOrder{},
		userCards:  map[int64]*biz.UserRideCard{},
	}
}

func (m *memoryRideCardRepo) ListProducts(ctx context.Context) ([]*biz.RideCardProduct, error) {
	out := make([]*biz.RideCardProduct, 0, len(m.products))
	for _, p := range m.products {
		out = append(out, p)
	}
	return out, nil
}

func (m *memoryRideCardRepo) FindProduct(ctx context.Context, id int64) (*biz.RideCardProduct, error) {
	if p, ok := m.products[id]; ok {
		return p, nil
	}
	return nil, errNotFound{}
}

func (m *memoryRideCardRepo) SaveCardOrder(ctx context.Context, o *biz.CardOrder) error {
	m.cardOrders[o.ID] = o
	return nil
}

func (m *memoryRideCardRepo) SetCardOrderPayment(ctx context.Context, id, paymentID int64) error {
	m.cardOrders[id].PaymentID = paymentID
	return nil
}

func (m *memoryRideCardRepo) FindCardOrder(ctx context.Context, id int64) (*biz.CardOrder, error) {
	if o, ok := m.cardOrders[id]; ok {
		return o, nil
	}
	return nil, errNotFound{}
}

func (m *memoryRideCardRepo) MarkCardOrderPaid(ctx context.Context, id, paymentID int64) (bool, error) {
	o, ok := m.cardOrders[id]
	if !ok || o.Status != biz.CardOrderStatusPending {
		return false, nil
	}
	o.Status = biz.CardOrderStatusPaid
	o.PaymentID = paymentID
	return true, nil
}

func (m *memoryRideCardRepo) SaveUserCard(ctx context.Context, c *biz.UserRideCard) error {
	m.userCards[c.ID] = c
	return nil
}

func (m *memoryRideCardRepo) ListUserCardsWithProduct(ctx context.Context, userID int64) ([]*biz.UserRideCard, error) {
	out := make([]*biz.UserRideCard, 0)
	for _, c := range m.userCards {
		if c.UserID == userID {
			c.Product = m.products[c.ProductID]
			out = append(out, c)
		}
	}
	return out, nil
}

func (m *memoryRideCardRepo) ListActiveCardsWithProduct(ctx context.Context, userID int64) ([]*biz.UserRideCard, error) {
	out := make([]*biz.UserRideCard, 0)
	for _, c := range m.userCards {
		if c.UserID == userID && c.Status == biz.UserRideCardStatusActive && time.Now().Before(c.ExpireAt) {
			c.Product = m.products[c.ProductID]
			out = append(out, c)
		}
	}
	return out, nil
}

func (m *memoryRideCardRepo) DecrRemainCount(ctx context.Context, cardID int64) (bool, error) {
	c, ok := m.userCards[cardID]
	if !ok || c.Status != biz.UserRideCardStatusActive || c.RideCount <= 0 || c.RemainCount <= 0 || time.Now().After(c.ExpireAt) {
		return false, nil
	}
	c.RemainCount--
	if c.RemainCount <= 0 {
		c.Status = biz.UserRideCardStatusExhausted
	}
	return true, nil
}

// fakeRidePaymentClient 记录建支付单调用
type fakeRidePaymentClient struct {
	bizTypes []string
	next     int64
}

func (f *fakeRidePaymentClient) CreatePayment(ctx context.Context, orderID, userID int64, channel, bizType string, amountCent int64) (int64, string, error) {
	f.next++
	f.bizTypes = append(f.bizTypes, bizType)
	return f.next, "mock://pay/x", nil
}

func seedProduct(t *testing.T, repo *memoryRideCardRepo, id int64, code string, rideCount int64) *biz.RideCardProduct {
	t.Helper()
	p := &biz.RideCardProduct{
		ID: id, Code: code, Title: code, PriceCent: 100, OriginalPriceCent: 0,
		ValidDays: 30, RideCount: rideCount, FreeMinutes: 120, OvertimeDiscountPct: 50,
		Status: biz.RideCardProductOnSale,
	}
	repo.products[id] = p
	return p
}

func seedUserCard(repo *memoryRideCardRepo, id, userID, productID int64, rideCount, remainCount int64, expireIn time.Duration) *biz.UserRideCard {
	now := time.Now()
	c := &biz.UserRideCard{
		ID: id, ProductID: productID, UserID: userID, CardOrderID: id,
		RideCount: rideCount, RemainCount: remainCount,
		Status: biz.UserRideCardStatusActive, StartAt: now, ExpireAt: now.Add(expireIn),
	}
	repo.userCards[id] = c
	return c
}

func TestPurchaseCreatesPendingCardOrderAndPayment(t *testing.T) {
	repo := newMemoryRideCardRepo()
	p := seedProduct(t, repo, 1, "monthly", 0)
	pay := &fakeRidePaymentClient{}
	uc := biz.NewRideCardUseCase(repo, pay, newTestLogger())
	ctx := context.Background()

	co, err := uc.Purchase(ctx, 7, p.ID)
	if err != nil {
		t.Fatalf("purchase: %v", err)
	}
	if co.Status != biz.CardOrderStatusPending || co.AmountCent != p.PriceCent {
		t.Fatalf("card order = %+v, want pending with price %d", co, p.PriceCent)
	}
	if co.PaymentID == 0 {
		t.Fatal("payment id should be bound to card order")
	}
	if len(pay.bizTypes) != 1 || pay.bizTypes[0] != "ride_card" {
		t.Fatalf("payment biz types = %v, want [ride_card]", pay.bizTypes)
	}
}

func TestPurchaseOfflineProductFails(t *testing.T) {
	repo := newMemoryRideCardRepo()
	p := seedProduct(t, repo, 1, "monthly", 0)
	p.Status = biz.RideCardProductOffline
	uc := biz.NewRideCardUseCase(repo, &fakeRidePaymentClient{}, newTestLogger())

	if _, err := uc.Purchase(context.Background(), 7, p.ID); err == nil {
		t.Fatal("expected purchase of offline product to fail")
	}
}

func TestConfirmPaidActivatesCardIdempotent(t *testing.T) {
	repo := newMemoryRideCardRepo()
	p := seedProduct(t, repo, 1, "weekly_count", 7)
	uc := biz.NewRideCardUseCase(repo, &fakeRidePaymentClient{}, newTestLogger())
	ctx := context.Background()
	co, _ := uc.Purchase(ctx, 7, p.ID)

	activated, err := uc.ConfirmPaid(ctx, co.ID, co.PaymentID)
	if err != nil || !activated {
		t.Fatalf("confirm paid: activated=%v err=%v", activated, err)
	}
	cards, _ := uc.ListUserCards(ctx, 7)
	if len(cards) != 1 {
		t.Fatalf("user cards = %d, want 1", len(cards))
	}
	c := cards[0]
	if c.Status != biz.UserRideCardStatusActive || c.RemainCount != 7 || c.RideCount != 7 {
		t.Fatalf("card = %+v, want active with 7 remains", c)
	}
	if time.Until(c.ExpireAt) <= 6*24*time.Hour {
		t.Fatalf("expire_at too early: %s", c.ExpireAt)
	}
	// 幂等：重复回调返回 false 且不重复发卡
	again, err := uc.ConfirmPaid(ctx, co.ID, co.PaymentID)
	if err != nil {
		t.Fatalf("second confirm: %v", err)
	}
	if again {
		t.Fatal("second confirm should not activate again")
	}
	cards, _ = uc.ListUserCards(ctx, 7)
	if len(cards) != 1 {
		t.Fatalf("user cards after idempotent confirm = %d, want 1", len(cards))
	}
}

func TestApplyBenefitFreeWithinTwoHours(t *testing.T) {
	repo := newMemoryRideCardRepo()
	p := seedProduct(t, repo, 1, "monthly", 0)
	seedUserCard(repo, 10, 7, p.ID, 0, 0, 30*24*time.Hour)
	uc := biz.NewRideCardUseCase(repo, nil, newTestLogger())

	// 60 分钟、计费 150 分（起步价内）→ 全免
	b, err := uc.ApplyBenefit(context.Background(), 7, 100, 60, 150, defaultFeeAt)
	if err != nil {
		t.Fatalf("apply benefit: %v", err)
	}
	if !b.Applied || b.DiscountCent != 150 || b.UserRideCardID != 10 {
		t.Fatalf("benefit = %+v, want applied discount 150 card 10", b)
	}
}

func TestApplyBenefitOvertimeHalfPrice(t *testing.T) {
	repo := newMemoryRideCardRepo()
	p := seedProduct(t, repo, 1, "monthly", 0)
	seedUserCard(repo, 10, 7, p.ID, 0, 0, 30*24*time.Hour)
	uc := biz.NewRideCardUseCase(repo, nil, newTestLogger())

	// 150 分钟：fee=950（150 起步 + 8*100），fee(120)=750 → 超出 200，五折应付 100，抵扣 850
	b, _ := uc.ApplyBenefit(context.Background(), 7, 100, 150, 950, defaultFeeAt)
	if !b.Applied || b.DiscountCent != 850 {
		t.Fatalf("discount = %d, want 850 (overtime half price)", b.DiscountCent)
	}
}

func TestApplyBenefitPriorityCountedFirstThenExpiry(t *testing.T) {
	repo := newMemoryRideCardRepo()
	single := seedProduct(t, repo, 1, "single", 1)
	weekly := seedProduct(t, repo, 2, "weekly_count", 7)
	seedUserCard(repo, 10, 7, single.ID, 1, 1, 30*24*time.Hour)
	seedUserCard(repo, 11, 7, weekly.ID, 7, 7, 7*24*time.Hour)
	uc := biz.NewRideCardUseCase(repo, nil, newTestLogger())

	// 单次券剩余 1 < 周卡剩余 7 → 先用单次券
	b, _ := uc.ApplyBenefit(context.Background(), 7, 100, 60, 150, defaultFeeAt)
	if b.UserRideCardID != 10 {
		t.Fatalf("card = %d, want single ticket 10", b.UserRideCardID)
	}
	if repo.userCards[10].Status != biz.UserRideCardStatusExhausted {
		t.Fatalf("single ticket status = %d, want exhausted", repo.userCards[10].Status)
	}
	if repo.userCards[11].RemainCount != 7 {
		t.Fatalf("weekly remain = %d, want untouched 7", repo.userCards[11].RemainCount)
	}
}

func TestApplyBenefitExhaustedCardSkipped(t *testing.T) {
	repo := newMemoryRideCardRepo()
	p := seedProduct(t, repo, 1, "weekly_count", 7)
	seedUserCard(repo, 10, 7, p.ID, 7, 0, 7*24*time.Hour) // 次数已用尽
	uc := biz.NewRideCardUseCase(repo, nil, newTestLogger())

	b, err := uc.ApplyBenefit(context.Background(), 7, 100, 60, 150, defaultFeeAt)
	if err != nil {
		t.Fatalf("apply benefit: %v", err)
	}
	if b.Applied {
		t.Fatalf("exhausted card should not apply, got %+v", b)
	}
}

func TestApplyBenefitUnlimitedCardNotConsumed(t *testing.T) {
	repo := newMemoryRideCardRepo()
	p := seedProduct(t, repo, 1, "monthly", 0)
	seedUserCard(repo, 10, 7, p.ID, 0, 0, 30*24*time.Hour)
	uc := biz.NewRideCardUseCase(repo, nil, newTestLogger())

	for i := 0; i < 3; i++ {
		b, _ := uc.ApplyBenefit(context.Background(), 7, 100+int64(i), 60, 150, defaultFeeAt)
		if !b.Applied {
			t.Fatalf("ride %d: unlimited card should apply", i)
		}
	}
	if repo.userCards[10].Status != biz.UserRideCardStatusActive {
		t.Fatal("unlimited card should stay active")
	}
}

func TestListUserCardsMarksExpiredLazily(t *testing.T) {
	repo := newMemoryRideCardRepo()
	p := seedProduct(t, repo, 1, "monthly", 0)
	c := seedUserCard(repo, 10, 7, p.ID, 0, 0, -time.Hour) // 已过期
	uc := biz.NewRideCardUseCase(repo, nil, newTestLogger())

	cards, _ := uc.ListUserCards(context.Background(), 7)
	if len(cards) != 1 || cards[0].Status != biz.UserRideCardStatusExpired {
		t.Fatalf("card status = %d, want expired", c.Status)
	}
}

// defaultFeeAt 与默认计费参数一致的计费函数（工作日档：起步 150/30min，每 15 分钟 100，封顶 1500）
func defaultFeeAt(m int64) int64 {
	if m <= 30 {
		return 150
	}
	units := (m - 30 + 14) / 15
	fee := 150 + units*100
	if fee > 1500 {
		fee = 1500
	}
	return fee
}

// 免费时长以卡套餐 free_minutes 为唯一事实源：free=60 的卡骑行 90 分钟，
// 超时部分 = fee(90)-fee(60) = 550-350 = 200，五折应付 100，抵扣 450
func TestApplyBenefitUsesCardFreeMinutes(t *testing.T) {
	repo := newMemoryRideCardRepo()
	p := seedProduct(t, repo, 1, "monthly", 0)
	p.FreeMinutes = 60 // 覆盖套餐免费时长为 60 分钟
	seedUserCard(repo, 10, 7, p.ID, 0, 0, 30*24*time.Hour)
	uc := biz.NewRideCardUseCase(repo, nil, newTestLogger())

	b, err := uc.ApplyBenefit(context.Background(), 7, 100, 90, 550, defaultFeeAt)
	if err != nil {
		t.Fatalf("apply benefit: %v", err)
	}
	if !b.Applied || b.DiscountCent != 450 {
		t.Fatalf("benefit = %+v, want applied discount 450 (card free_minutes=60)", b)
	}
}

// 回调自愈：购卡单已支付但卡缺失（历史激活失败）时，重发回调补建卡
func TestConfirmPaidHealsMissingCard(t *testing.T) {
	repo := newMemoryRideCardRepo()
	p := seedProduct(t, repo, 1, "monthly", 0)
	co := &biz.CardOrder{ID: 500, UserID: 7, ProductID: p.ID, AmountCent: p.PriceCent, Status: biz.CardOrderStatusPaid, PaymentID: 900}
	repo.cardOrders[co.ID] = co
	uc := biz.NewRideCardUseCase(repo, nil, newTestLogger())
	ctx := context.Background()

	activated, err := uc.ConfirmPaid(ctx, co.ID, 900)
	if err != nil {
		t.Fatalf("confirm paid (heal): %v", err)
	}
	if !activated {
		t.Fatal("missing-card confirm should activate card (compensation)")
	}
	cards, _ := uc.ListUserCards(ctx, 7)
	if len(cards) != 1 {
		t.Fatalf("user cards after heal = %d, want 1", len(cards))
	}
	// 再次回调：卡已存在，幂等返回
	activated, err = uc.ConfirmPaid(ctx, co.ID, 900)
	if err != nil || activated {
		t.Fatalf("second confirm should be idempotent (activated=%v err=%v)", activated, err)
	}
	if len(cards) != 1 {
		t.Fatalf("duplicate heal should not create another card, cards = %d", len(cards))
	}
}

// 套餐管理：创建（校验）与上/下架
func TestProductAdminLifecycle(t *testing.T) {
	repo := newMemoryRideCardRepo()
	uc := biz.NewRideCardUseCase(repo, nil, newTestLogger())
	ctx := context.Background()

	if _, err := uc.CreateProduct(ctx, &biz.RideCardProduct{Code: "", Title: "x", PriceCent: 100, ValidDays: 30}); err == nil {
		t.Fatal("empty code should be rejected")
	}
	if _, err := uc.CreateProduct(ctx, &biz.RideCardProduct{Code: "m1", Title: "月卡", PriceCent: 0, ValidDays: 30}); err == nil {
		t.Fatal("zero price should be rejected")
	}
	p, err := uc.CreateProduct(ctx, &biz.RideCardProduct{
		Code: "m1", Title: "月卡", PriceCent: 2500, OriginalPriceCent: 3000,
		ValidDays: 30, RideCount: 0, FreeMinutes: 90, OvertimeDiscountPct: 50,
		Description: "新套餐", Tag: "新",
	})
	if err != nil {
		t.Fatalf("create product: %v", err)
	}
	if p.Status != biz.RideCardProductOnSale {
		t.Fatalf("new product status = %d, want on sale", p.Status)
	}

	// 下架后不在售列表消失，购买被拒
	if _, err := uc.SetProductStatus(ctx, p.ID, biz.RideCardProductOffline); err != nil {
		t.Fatalf("offline product: %v", err)
	}
	products, _ := uc.ListProducts(ctx)
	for _, lp := range products {
		if lp.ID == p.ID {
			t.Fatal("offline product should not be listed")
		}
	}
	if _, err := uc.Purchase(ctx, 7, p.ID); err == nil {
		t.Fatal("purchase offline product should fail")
	}

	// 非法状态值拒绝
	if _, err := uc.SetProductStatus(ctx, p.ID, 99); err == nil {
		t.Fatal("invalid status should be rejected")
	}
}

func (m *memoryRideCardRepo) SaveProduct(ctx context.Context, p *biz.RideCardProduct) error {
	cp := *p
	m.products[p.ID] = &cp
	return nil
}

func (m *memoryRideCardRepo) UpdateProductStatus(ctx context.Context, id int64, status int32) error {
	if p, ok := m.products[id]; ok {
		p.Status = status
	}
	return nil
}

func (m *memoryRideCardRepo) FindUserCardByCardOrder(ctx context.Context, cardOrderID int64) (*biz.UserRideCard, error) {
	for _, c := range m.userCards {
		if c.CardOrderID == cardOrderID {
			cp := *c
			return &cp, nil
		}
	}
	return nil, nil
}
