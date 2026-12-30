// Package test order-service 单元测试。
package test

import (
	"context"
	"testing"
	"time"

	kratoserrors "github.com/go-kratos/kratos/v2/errors"

	"qingju-bike/app/order-service/internal/biz"
	"qingju-bike/pkg/errors"
)

type errNotFound struct{}

func (errNotFound) Error() string { return "not found" }

type memoryOrderRepo struct {
	orders map[int64]*biz.Order
}

// 以值拷贝模拟数据库行语义，避免 biz 层修改内存对象导致 CAS 假失败
func (m *memoryOrderRepo) Save(ctx context.Context, o *biz.Order) error {
	cp := *o
	m.orders[o.ID] = &cp
	return nil
}

func (m *memoryOrderRepo) FindByID(ctx context.Context, id int64) (*biz.Order, error) {
	if o, ok := m.orders[id]; ok {
		cp := *o
		return &cp, nil
	}
	return nil, errNotFound{}
}

func (m *memoryOrderRepo) Update(ctx context.Context, o *biz.Order) error {
	cp := *o
	m.orders[o.ID] = &cp
	return nil
}

// UpdateWithStatusCheck 内存版 CAS：按值拷贝模拟数据库行语义，仅库中 status == fromStatus 时写入
func (m *memoryOrderRepo) UpdateWithStatusCheck(ctx context.Context, o *biz.Order, fromStatus int32) (bool, error) {
	cur, ok := m.orders[o.ID]
	if !ok || cur.Status != fromStatus {
		return false, nil
	}
	cp := *o
	m.orders[o.ID] = &cp
	return true, nil
}

// UpdateWithPayStatusCheck 内存版 CAS：仅库中 pay_status == fromStatus 时写入
func (m *memoryOrderRepo) UpdateWithPayStatusCheck(ctx context.Context, o *biz.Order, fromStatus int32) (bool, error) {
	cur, ok := m.orders[o.ID]
	if !ok || cur.PayStatus != fromStatus {
		return false, nil
	}
	cp := *o
	m.orders[o.ID] = &cp
	return true, nil
}

func (m *memoryOrderRepo) ListByUser(ctx context.Context, userID int64, offset, limit int) ([]*biz.Order, int64, error) {
	return nil, 0, nil
}

func (m *memoryOrderRepo) ListStaleRiding(ctx context.Context, before time.Time, limit int) ([]*biz.Order, error) {
	out := make([]*biz.Order, 0)
	for _, o := range m.orders {
		if o.Status == biz.OrderStatusRiding && o.StartTime.Before(before) {
			out = append(out, o)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func (m *memoryOrderRepo) FindActiveByBikeNo(ctx context.Context, bikeNo string) (*biz.Order, error) {
	var found *biz.Order
	for _, o := range m.orders {
		if o.BikeNo == bikeNo && o.Status == biz.OrderStatusRiding {
			if found == nil || o.StartTime.After(found.StartTime) {
				found = o
			}
		}
	}
	return found, nil
}

// fakeBikeClient 内存版 bike-service 客户端，记录 SetBikeStatus 调用
type fakeBikeClient struct {
	bikes    map[string]*biz.BikeInfo
	called   []string
	parked   []string
	check    *biz.LocationCheck // ValidateLocation 固定返回值；nil 时默认区内且可还车
	lockFail bool               // true 模拟车辆已被并发抢占
}

func (f *fakeBikeClient) GetBike(ctx context.Context, bikeNo string) (*biz.BikeInfo, error) {
	if b, ok := f.bikes[bikeNo]; ok {
		return b, nil
	}
	return nil, errNotFound{}
}

func (f *fakeBikeClient) TryLockBike(ctx context.Context, bikeNo string, fromStatus, toStatus int32) (bool, error) {
	if f.lockFail {
		return false, nil
	}
	b, ok := f.bikes[bikeNo]
	if !ok || b.Status != fromStatus {
		return false, nil
	}
	b.Status = toStatus
	f.called = append(f.called, bikeNo)
	return true, nil
}

func (f *fakeBikeClient) SetBikeStatus(ctx context.Context, bikeNo string, status int32) error {
	if b, ok := f.bikes[bikeNo]; ok {
		b.Status = status
	}
	f.called = append(f.called, bikeNo)
	return nil
}

func (f *fakeBikeClient) SetBikeStatusAt(ctx context.Context, bikeNo string, status int32, lat, lng float64) error {
	if b, ok := f.bikes[bikeNo]; ok {
		b.Status = status
	}
	f.parked = append(f.parked, bikeNo)
	return nil
}

func (f *fakeBikeClient) ValidateLocation(ctx context.Context, lat, lng float64) (*biz.LocationCheck, error) {
	if f.check != nil {
		return f.check, nil
	}
	return &biz.LocationCheck{InArea: true, Parkable: true, NearestName: "测试还车点", NearestDistM: 10}, nil
}

// fakePaymentClient 记录创建支付单调用（含金额）
type fakePaymentClient struct {
	payments   map[int64]int64 // orderID -> paymentID
	amounts    map[int64]int64 // orderID -> amountCent
	next       int64
	closed     []int64 // 已关闭的 paymentID（按调用顺序）
	closeErr   error   // 模拟关闭失败（弱依赖降级路径）
	noDeposit  bool    // true 模拟用户未缴押金（默认已缴，兼容存量用例）
	depositErr error   // 模拟押金查询失败（强拦截路径）
	released   []int64 // 已退还押金的 userID（按调用顺序）
}

func (f *fakePaymentClient) CreatePayment(ctx context.Context, orderID, userID int64, channel, bizType string, amountCent int64) (int64, string, error) {
	f.next++
	f.payments[orderID] = f.next
	f.amounts[orderID] = amountCent
	return f.next, "mock://pay/x", nil
}

func (f *fakePaymentClient) ClosePayment(ctx context.Context, paymentID int64, reason string) error {
	if f.closeErr != nil {
		return f.closeErr
	}
	f.closed = append(f.closed, paymentID)
	return nil
}

func (f *fakePaymentClient) QueryDeposit(ctx context.Context, userID int64) (bool, error) {
	if f.depositErr != nil {
		return false, f.depositErr
	}
	return !f.noDeposit, nil
}

func (f *fakePaymentClient) ReleaseDeposit(ctx context.Context, userID int64, reason string) error {
	f.released = append(f.released, userID)
	return nil
}

// fakeActivityClient 内存版 activity-service 客户端：核销返回固定券信息，记录调用。
// ApplyRideCardBenefit 返回 benefit 指定的骑行卡权益（nil=无卡权益）。
type fakeActivityClient struct {
	info          *biz.CouponInfo
	benefit       *biz.CardBenefit
	used          []int64 // 成功核销的 userCouponID
	called        int     // 总调用次数（含失败）
	benefitCalled int     // ApplyRideCardBenefit 调用次数
}

func (f *fakeActivityClient) UseCoupon(ctx context.Context, userCouponID, userID, orderAmountCent int64) (*biz.CouponInfo, error) {
	f.called++
	if f.info == nil {
		return nil, errNotFound{}
	}
	f.used = append(f.used, userCouponID)
	return f.info, nil
}

func (f *fakeActivityClient) ApplyRideCardBenefit(ctx context.Context, userID, orderID, minutes, feeCent int64, feeParams *biz.RideFeeParams) (*biz.CardBenefit, error) {
	f.benefitCalled++
	if f.benefit == nil {
		return &biz.CardBenefit{Applied: false}, nil
	}
	return f.benefit, nil
}

func TestCreateAndFinish(t *testing.T) {
	uc := biz.NewOrderUseCase(&memoryOrderRepo{orders: map[int64]*biz.Order{}}, nil, nil, nil, newTestLogger())
	ctx := context.Background()

	o, err := uc.Create(ctx, 1, "BJ001", 39.99, 116.47)
	if err != nil {
		t.Fatalf("create order: %v", err)
	}
	if o.Status != biz.OrderStatusRiding {
		t.Fatalf("status = %d, want riding", o.Status)
	}

	finished, err := uc.Finish(ctx, o.ID, 0, 39.995, 116.475, 0, false)
	if err != nil {
		t.Fatalf("finish order: %v", err)
	}
	if finished.Status != biz.OrderStatusFinished {
		t.Fatalf("status = %d, want finished", finished.Status)
	}
	if finished.FeeCent < 150 { // 两个档位起步价的最小值
		t.Fatalf("fee = %d, want >= 150", finished.FeeCent)
	}
	if finished.DiscountCent != 0 || finished.UserCouponID != 0 {
		t.Fatalf("discount = %d coupon = %d, want 0/0 (no coupon)", finished.DiscountCent, finished.UserCouponID)
	}
	if finished.PayAmount() != finished.FeeCent {
		t.Fatalf("pay amount = %d, want %d", finished.PayAmount(), finished.FeeCent)
	}
}

func TestCreateValidatesBikeViaGRPC(t *testing.T) {
	repo := &memoryOrderRepo{orders: map[int64]*biz.Order{}}
	bike := &fakeBikeClient{bikes: map[string]*biz.BikeInfo{
		"BJ-OK":  {BikeNo: "BJ-OK", Status: 0},
		"BJ-RID": {BikeNo: "BJ-RID", Status: 1},
	}}
	uc := biz.NewOrderUseCase(repo, bike, nil, nil, newTestLogger())
	ctx := context.Background()

	// 可骑行车辆 → 开单成功且通知 bike 置为骑行中
	o, err := uc.Create(ctx, 1, "BJ-OK", 0, 0)
	if err != nil {
		t.Fatalf("create with idle bike: %v", err)
	}
	if len(bike.called) != 1 || bike.called[0] != "BJ-OK" {
		t.Fatalf("SetBikeStatus calls = %v, want [BJ-OK]", bike.called)
	}
	if bike.bikes["BJ-OK"].Status != 1 {
		t.Fatalf("bike status = %d, want riding(1)", bike.bikes["BJ-OK"].Status)
	}

	// 骑行中车辆 → 拒绝
	if _, err := uc.Create(ctx, 1, "BJ-RID", 0, 0); err == nil {
		t.Fatal("expected create on riding bike to fail")
	}

	// 未知车辆 → 拒绝
	if _, err := uc.Create(ctx, 1, "NOPE", 0, 0); err == nil {
		t.Fatal("expected create on unknown bike to fail")
	}

	// 还车 → 车辆恢复可骑行（坐标回写）+ 自动创建支付单
	pay := &fakePaymentClient{payments: map[int64]int64{}, amounts: map[int64]int64{}}
	uc = biz.NewOrderUseCase(repo, bike, pay, nil, newTestLogger())
	finished, err := uc.Finish(ctx, o.ID, 0, 0, 0, 0, false)
	if err != nil {
		t.Fatalf("finish: %v", err)
	}
	if bike.bikes["BJ-OK"].Status != 0 {
		t.Fatalf("bike status after finish = %d, want idle(0)", bike.bikes["BJ-OK"].Status)
	}
	if len(bike.parked) != 1 || bike.parked[0] != "BJ-OK" {
		t.Fatalf("SetBikeStatusAt calls = %v, want [BJ-OK]", bike.parked)
	}
	if _, ok := pay.payments[o.ID]; !ok {
		t.Fatal("expected payment created on finish")
	}
	if pay.amounts[o.ID] != finished.FeeCent {
		t.Fatalf("payment amount = %d, want %d", pay.amounts[o.ID], finished.FeeCent)
	}
	if finished.FeeCent <= 0 {
		t.Fatalf("fee = %d, want > 0", finished.FeeCent)
	}
}

func TestCreateRejectsOutOfFence(t *testing.T) {
	repo := &memoryOrderRepo{orders: map[int64]*biz.Order{}}
	bike := &fakeBikeClient{
		bikes: map[string]*biz.BikeInfo{"BJ-OK": {BikeNo: "BJ-OK", Status: 0}},
		check: &biz.LocationCheck{InArea: false, Parkable: false, NearestName: "省汇中心", NearestDistM: 1200},
	}
	uc := biz.NewOrderUseCase(repo, bike, nil, nil, newTestLogger())
	ctx := context.Background()

	if _, err := uc.Create(ctx, 1, "BJ-OK", 34.0, 113.0); err == nil {
		t.Fatal("expected create outside operation area to fail")
	}
	// 区内但不在还车点 → 仍可开锁
	bike.check = &biz.LocationCheck{InArea: true, Parkable: false, NearestName: "省汇中心", NearestDistM: 300}
	if _, err := uc.Create(ctx, 1, "BJ-OK", 34.786, 113.687); err != nil {
		t.Fatalf("create inside area should pass: %v", err)
	}
}

func TestFinishRejectsNonParkable(t *testing.T) {
	repo := &memoryOrderRepo{orders: map[int64]*biz.Order{}}
	bike := &fakeBikeClient{
		bikes: map[string]*biz.BikeInfo{"BJ-OK": {BikeNo: "BJ-OK", Status: 0}},
		check: &biz.LocationCheck{InArea: true, Parkable: false, NearestName: "省汇中心", NearestDistM: 320},
	}
	pay := &fakePaymentClient{payments: map[int64]int64{}, amounts: map[int64]int64{}}
	uc := biz.NewOrderUseCase(repo, bike, pay, nil, newTestLogger())
	ctx := context.Background()

	o, err := uc.Create(ctx, 1, "BJ-OK", 34.786, 113.687)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := uc.Finish(ctx, o.ID, 0, 34.787, 113.688, 0, false); err == nil {
		t.Fatal("expected finish outside park point to fail")
	}
	// 挪到还车点后成功
	bike.check = nil
	if _, err := uc.Finish(ctx, o.ID, 0, 34.786302, 113.687333, 0, false); err != nil {
		t.Fatalf("finish at park point: %v", err)
	}
}

func TestFinishForceReturn(t *testing.T) {
	repo := &memoryOrderRepo{orders: map[int64]*biz.Order{}}
	bike := &fakeBikeClient{
		bikes: map[string]*biz.BikeInfo{"BJ-OK": {BikeNo: "BJ-OK", Status: 0}},
		check: &biz.LocationCheck{InArea: true, Parkable: false, NearestName: "省汇中心", NearestDistM: 320},
	}
	pay := &fakePaymentClient{payments: map[int64]int64{}, amounts: map[int64]int64{}}
	uc := biz.NewOrderUseCase(repo, bike, pay, nil, newTestLogger())
	ctx := context.Background()

	// 区内但不在还车点：force=false 拒绝
	o, err := uc.Create(ctx, 1, "BJ-OK", 34.786, 113.687)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := uc.Finish(ctx, o.ID, 1, 34.787, 113.688, 0, false); err == nil {
		t.Fatal("expected non-force finish outside park point to fail")
	}
	// force=true：强制还车成功并加收挪车费，支付单金额含挪车费
	finished, err := uc.Finish(ctx, o.ID, 1, 34.787, 113.688, 0, true)
	if err != nil {
		t.Fatalf("force finish: %v", err)
	}
	if finished.HandlingFeeCent != biz.ForceReturnFeeCent {
		t.Fatalf("handling fee = %d, want %d", finished.HandlingFeeCent, biz.ForceReturnFeeCent)
	}
	if finished.PayAmount() != finished.FeeCent+biz.ForceReturnFeeCent {
		t.Fatalf("pay amount = %d, want fee %d + handling %d", finished.PayAmount(), finished.FeeCent, biz.ForceReturnFeeCent)
	}
	if pay.amounts[o.ID] != finished.PayAmount() {
		t.Fatalf("payment amount = %d, want %d", pay.amounts[o.ID], finished.PayAmount())
	}
	// 骑到还车点还车：不加收挪车费
	o2, err := uc.Create(ctx, 1, "BJ-OK", 34.786, 113.687)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	bike.check = nil
	finished2, err := uc.Finish(ctx, o2.ID, 1, 34.786302, 113.687333, 0, true)
	if err != nil {
		t.Fatalf("finish at park point with force flag: %v", err)
	}
	if finished2.HandlingFeeCent != 0 {
		t.Fatalf("handling fee = %d, want 0 at park point", finished2.HandlingFeeCent)
	}
	// 运营区外：允许强制还车并加收挪车费
	o3, err := uc.Create(ctx, 1, "BJ-OK", 34.786, 113.687)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	bike.check = &biz.LocationCheck{InArea: false, Parkable: false, NearestName: "省汇中心", NearestDistM: 1200}
	finished3, err := uc.Finish(ctx, o3.ID, 1, 34.8, 113.7, 0, true)
	if err != nil {
		t.Fatalf("force finish out of fence: %v", err)
	}
	if finished3.HandlingFeeCent != biz.ForceReturnFeeCent {
		t.Fatalf("handling fee = %d, want %d", finished3.HandlingFeeCent, biz.ForceReturnFeeCent)
	}
}

func TestFinishRejectsWrongOwner(t *testing.T) {
	uc := biz.NewOrderUseCase(&memoryOrderRepo{orders: map[int64]*biz.Order{}}, nil, nil, nil, newTestLogger())
	ctx := context.Background()
	o, _ := uc.Create(ctx, 1, "BJ001", 0, 0)
	if _, err := uc.Finish(ctx, o.ID, 2, 0, 0, 0, false); err == nil {
		t.Fatal("expected finish by other user to fail")
	}
	if _, err := uc.Finish(ctx, o.ID, 1, 0, 0, 0, false); err != nil {
		t.Fatalf("finish by owner should pass: %v", err)
	}
}

func TestCalculateFee(t *testing.T) {
	// 2026-12-16 周三（工作日）、2026-12-19 周六（周末）
	cst := time.FixedZone("CST", 8*3600)
	weekday := time.Date(2026, 12, 16, 10, 0, 0, 0, cst)
	weekend := time.Date(2026, 12, 19, 10, 0, 0, 0, cst)

	// 工作日：1.5 元含 30 分钟，超后每 15 分钟 1 元，封顶 15 元
	if got := biz.CalculateFee(weekday, 10); got != 150 {
		t.Fatalf("fee(wd,10min) = %d, want 150", got)
	}
	if got := biz.CalculateFee(weekday, 30); got != 150 {
		t.Fatalf("fee(wd,30min) = %d, want 150", got)
	}
	if got := biz.CalculateFee(weekday, 31); got != 250 {
		t.Fatalf("fee(wd,31min) = %d, want 250 (ceil to period)", got)
	}
	if got := biz.CalculateFee(weekday, 45); got != 250 {
		t.Fatalf("fee(wd,45min) = %d, want 250", got)
	}
	if got := biz.CalculateFee(weekday, 46); got != 350 {
		t.Fatalf("fee(wd,46min) = %d, want 350", got)
	}
	if got := biz.CalculateFee(weekday, 600); got != 1500 {
		t.Fatalf("fee(wd,600min) = %d, want 1500 (cap)", got)
	}

	// 周末：1.8 元含 30 分钟，封顶 18 元
	if got := biz.CalculateFee(weekend, 10); got != 180 {
		t.Fatalf("fee(we,10min) = %d, want 180", got)
	}
	if got := biz.CalculateFee(weekend, 45); got != 280 {
		t.Fatalf("fee(we,45min) = %d, want 280", got)
	}
	if got := biz.CalculateFee(weekend, 600); got != 1800 {
		t.Fatalf("fee(we,600min) = %d, want 1800 (cap)", got)
	}

	// 法定节假日（工作日日期配置后按节假日档计费）
	biz.SetHolidayDates([]string{"2026-12-16"})
	defer biz.SetHolidayDates(nil)
	if got := biz.CalculateFee(weekday, 10); got != 180 {
		t.Fatalf("fee(holiday,10min) = %d, want 180", got)
	}
}

func TestFinishNonRidingOrder(t *testing.T) {
	uc := biz.NewOrderUseCase(&memoryOrderRepo{orders: map[int64]*biz.Order{}}, nil, nil, nil, newTestLogger())
	ctx := context.Background()
	o, _ := uc.Create(ctx, 1, "BJ001", 0, 0)
	_, _ = uc.Finish(ctx, o.ID, 0, 0, 0, 0, false)
	if _, err := uc.Finish(ctx, o.ID, 0, 0, 0, 0, false); err == nil {
		t.Fatal("expected finish finished order to fail")
	}
}

func TestConfirmPaidAndIdempotent(t *testing.T) {
	repo := &memoryOrderRepo{orders: map[int64]*biz.Order{}}
	uc := biz.NewOrderUseCase(repo, nil, nil, nil, newTestLogger())
	ctx := context.Background()

	o, err := uc.Create(ctx, 1, "BJ001", 0, 0)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	finished, err := uc.Finish(ctx, o.ID, 1, 0, 0, 0, false)
	if err != nil {
		t.Fatalf("finish: %v", err)
	}
	// 无 payment 客户端时：还车后待支付、无支付单
	if finished.PayStatus != biz.OrderPayStatusUnpaid || finished.PaymentID != 0 {
		t.Fatalf("pay status = %d payment_id = %d, want unpaid/0", finished.PayStatus, finished.PaymentID)
	}

	// 支付成功回调 → 已支付 + 支付单 ID 落库
	paid, err := uc.ConfirmPaid(ctx, o.ID, 999)
	if err != nil {
		t.Fatalf("confirm paid: %v", err)
	}
	if paid.PayStatus != biz.OrderPayStatusPaid || paid.PaymentID != 999 {
		t.Fatalf("pay status = %d payment_id = %d, want paid/999", paid.PayStatus, paid.PaymentID)
	}

	// 幂等：重复回调（即使 payment_id 不同）不覆盖既有支付状态
	again, err := uc.ConfirmPaid(ctx, o.ID, 1000)
	if err != nil {
		t.Fatalf("idempotent confirm: %v", err)
	}
	if again.PaymentID != 999 {
		t.Fatalf("payment_id = %d, want 999 (idempotent)", again.PaymentID)
	}

	// 未知订单 → 报错
	if _, err := uc.ConfirmPaid(ctx, 12345, 1); err == nil {
		t.Fatal("expected confirm on unknown order to fail")
	}
}

func TestFinishRecordsPaymentID(t *testing.T) {
	repo := &memoryOrderRepo{orders: map[int64]*biz.Order{}}
	bike := &fakeBikeClient{bikes: map[string]*biz.BikeInfo{"BJ-OK": {BikeNo: "BJ-OK", Status: 0}}}
	pay := &fakePaymentClient{payments: map[int64]int64{}, amounts: map[int64]int64{}}
	uc := biz.NewOrderUseCase(repo, bike, pay, nil, newTestLogger())
	ctx := context.Background()

	o, _ := uc.Create(ctx, 1, "BJ-OK", 0, 0)
	finished, err := uc.Finish(ctx, o.ID, 1, 0, 0, 0, false)
	if err != nil {
		t.Fatalf("finish: %v", err)
	}
	if finished.PaymentID == 0 {
		t.Fatal("expected payment_id recorded on order after finish")
	}
	if finished.PayStatus != biz.OrderPayStatusUnpaid {
		t.Fatalf("pay status = %d, want unpaid(0) before user pays", finished.PayStatus)
	}
}

func TestFinishWithCouponDiscount(t *testing.T) {
	repo := &memoryOrderRepo{orders: map[int64]*biz.Order{}}
	bike := &fakeBikeClient{bikes: map[string]*biz.BikeInfo{"BJ-OK": {BikeNo: "BJ-OK", Status: 0}}}
	pay := &fakePaymentClient{payments: map[int64]int64{}, amounts: map[int64]int64{}}
	// 100 分券、无门槛
	activity := &fakeActivityClient{info: &biz.CouponInfo{CouponID: 1, Title: "立减1元", AmountCent: 100}}
	uc := biz.NewOrderUseCase(repo, bike, pay, activity, newTestLogger())
	ctx := context.Background()

	o, _ := uc.Create(ctx, 1, "BJ-OK", 0, 0)
	finished, err := uc.Finish(ctx, o.ID, 1, 0, 0, 88, false)
	if err != nil {
		t.Fatalf("finish with coupon: %v", err)
	}
	if finished.UserCouponID != 88 || finished.DiscountCent != 100 {
		t.Fatalf("coupon = %d discount = %d, want 88/100", finished.UserCouponID, finished.DiscountCent)
	}
	if finished.PayAmount() != finished.FeeCent-100 {
		t.Fatalf("pay amount = %d, want %d", finished.PayAmount(), finished.FeeCent-100)
	}
	if pay.amounts[o.ID] != finished.PayAmount() {
		t.Fatalf("payment amount = %d, want discounted %d", pay.amounts[o.ID], finished.PayAmount())
	}
	if len(activity.used) != 1 || activity.used[0] != 88 {
		t.Fatalf("used coupons = %v, want [88]", activity.used)
	}
}

func TestFinishCouponCappedAtFee(t *testing.T) {
	repo := &memoryOrderRepo{orders: map[int64]*biz.Order{}}
	bike := &fakeBikeClient{bikes: map[string]*biz.BikeInfo{"BJ-OK": {BikeNo: "BJ-OK", Status: 0}}}
	pay := &fakePaymentClient{payments: map[int64]int64{}, amounts: map[int64]int64{}}
	// 500 分券 > 起步价 → 抵扣封顶为计费金额，实付走最低收费 0.5 元
	activity := &fakeActivityClient{info: &biz.CouponInfo{CouponID: 2, Title: "5元大券", AmountCent: 500}}
	uc := biz.NewOrderUseCase(repo, bike, pay, activity, newTestLogger())
	ctx := context.Background()

	o, _ := uc.Create(ctx, 1, "BJ-OK", 0, 0)
	finished, err := uc.Finish(ctx, o.ID, 1, 0, 0, 77, false)
	if err != nil {
		t.Fatalf("finish with big coupon: %v", err)
	}
	if finished.PayAmount() != biz.MinChargeCent {
		t.Fatalf("pay amount = %d, want %d (min charge after full coupon)", finished.PayAmount(), biz.MinChargeCent)
	}
	if finished.DiscountCent != finished.FeeCent {
		t.Fatalf("discount = %d, want capped %d", finished.DiscountCent, finished.FeeCent)
	}
	if pay.amounts[o.ID] != biz.MinChargeCent {
		t.Fatalf("payment amount = %d, want %d", pay.amounts[o.ID], biz.MinChargeCent)
	}
}

func TestFinishCouponServiceFailureKeepsRiding(t *testing.T) {
	repo := &memoryOrderRepo{orders: map[int64]*biz.Order{}}
	bike := &fakeBikeClient{bikes: map[string]*biz.BikeInfo{"BJ-OK": {BikeNo: "BJ-OK", Status: 0}}}
	activity := &fakeActivityClient{} // info 为空 → 核销报错（券无效）
	uc := biz.NewOrderUseCase(repo, bike, nil, activity, newTestLogger())
	ctx := context.Background()

	o, _ := uc.Create(ctx, 1, "BJ-OK", 0, 0)
	if _, err := uc.Finish(ctx, o.ID, 1, 0, 0, 66, false); err == nil {
		t.Fatal("expected finish with invalid coupon to fail")
	}
	// 订单仍是骑行中（未写终态），可不用券重试
	o2, err := repo.FindByID(ctx, o.ID)
	if err != nil {
		t.Fatalf("find order: %v", err)
	}
	if o2.Status != biz.OrderStatusRiding {
		t.Fatalf("status = %d, want riding after failed coupon settle", o2.Status)
	}
	// 不用券重试成功
	if _, err := uc.Finish(ctx, o.ID, 1, 0, 0, 0, false); err != nil {
		t.Fatalf("finish without coupon: %v", err)
	}
}

// --- 补建支付单（EnsurePayment）测试 ---

// finishWithoutPayment 用无支付客户端的用例完成一单，模拟还车时建单失败留下的
// 「待支付且 payment_id=0」订单，再用带支付客户端的用例补建
func finishWithoutPayment(t *testing.T, repo *memoryOrderRepo) (*biz.Order, *fakePaymentClient, *biz.OrderUseCase) {
	t.Helper()
	uc := biz.NewOrderUseCase(repo, nil, nil, nil, newTestLogger())
	ctx := context.Background()
	o, err := uc.Create(ctx, 1, "BJ001", 0, 0)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	finished, err := uc.Finish(ctx, o.ID, 1, 0, 0, 0, false)
	if err != nil {
		t.Fatalf("finish: %v", err)
	}
	if finished.PaymentID != 0 || finished.PayStatus != biz.OrderPayStatusUnpaid {
		t.Fatalf("payment_id = %d pay_status = %d, want 0/unpaid (no payment client)", finished.PaymentID, finished.PayStatus)
	}
	pay := &fakePaymentClient{payments: map[int64]int64{}, amounts: map[int64]int64{}}
	return finished, pay, biz.NewOrderUseCase(repo, nil, pay, nil, newTestLogger())
}

func TestEnsurePaymentCreatesForUnpaidOrder(t *testing.T) {
	repo := &memoryOrderRepo{orders: map[int64]*biz.Order{}}
	finished, pay, uc := finishWithoutPayment(t, repo)
	ctx := context.Background()

	ensured, err := uc.EnsurePayment(ctx, finished.ID, 1)
	if err != nil {
		t.Fatalf("ensure payment: %v", err)
	}
	if ensured.PaymentID == 0 {
		t.Fatal("expected payment_id set after ensure")
	}
	if pay.amounts[finished.ID] != ensured.PayAmount() {
		t.Fatalf("payment amount = %d, want %d", pay.amounts[finished.ID], ensured.PayAmount())
	}
	if ensured.PayStatus != biz.OrderPayStatusUnpaid {
		t.Fatalf("pay status = %d, want unpaid until user pays", ensured.PayStatus)
	}
	saved, err := repo.FindByID(ctx, finished.ID)
	if err != nil {
		t.Fatalf("find order: %v", err)
	}
	if saved.PaymentID != ensured.PaymentID {
		t.Fatalf("saved payment_id = %d, want %d", saved.PaymentID, ensured.PaymentID)
	}
}

func TestEnsurePaymentIdempotent(t *testing.T) {
	repo := &memoryOrderRepo{orders: map[int64]*biz.Order{}}
	finished, pay, uc := finishWithoutPayment(t, repo)
	ctx := context.Background()

	first, err := uc.EnsurePayment(ctx, finished.ID, 1)
	if err != nil {
		t.Fatalf("ensure payment: %v", err)
	}
	again, err := uc.EnsurePayment(ctx, finished.ID, 1)
	if err != nil {
		t.Fatalf("ensure payment again: %v", err)
	}
	if again.PaymentID != first.PaymentID {
		t.Fatalf("payment_id = %d, want %d (idempotent)", again.PaymentID, first.PaymentID)
	}
	if len(pay.amounts) != 1 {
		t.Fatalf("payment create calls = %d, want 1", len(pay.amounts))
	}
}

func TestEnsurePaymentRejectsInvalidStates(t *testing.T) {
	repo := &memoryOrderRepo{orders: map[int64]*biz.Order{}}
	finished, pay, uc := finishWithoutPayment(t, repo)
	ctx := context.Background()

	// 非本人订单 → 拒绝
	if _, err := uc.EnsurePayment(ctx, finished.ID, 2); err == nil {
		t.Fatal("expected ensure payment by other user to fail")
	}
	// 骑行中订单 → 拒绝
	riding, _ := uc.Create(ctx, 1, "BJ001", 0, 0)
	if _, err := uc.EnsurePayment(ctx, riding.ID, 1); err == nil {
		t.Fatal("expected ensure payment on riding order to fail")
	}
	// 已支付订单 → 幂等返回，不新建支付单
	if _, err := uc.ConfirmPaid(ctx, finished.ID, 999); err != nil {
		t.Fatalf("confirm paid: %v", err)
	}
	paid, err := uc.EnsurePayment(ctx, finished.ID, 1)
	if err != nil {
		t.Fatalf("ensure payment on paid order: %v", err)
	}
	if paid.PaymentID != 999 {
		t.Fatalf("payment_id = %d, want 999 (keep original)", paid.PaymentID)
	}
	if len(pay.amounts) != 0 {
		t.Fatalf("payment create calls = %d, want 0", len(pay.amounts))
	}
}

// --- 骑行卡结算权益测试 ---

// backdateOrder 把订单开锁时间回退 minutes 分钟，模拟长时骑行
func backdateOrder(t *testing.T, repo *memoryOrderRepo, id int64, minutes int) {
	t.Helper()
	o, err := repo.FindByID(context.Background(), id)
	if err != nil {
		t.Fatalf("find order: %v", err)
	}
	o.StartTime = time.Now().Add(-time.Duration(minutes) * time.Minute)
	if err := repo.Update(context.Background(), o); err != nil {
		t.Fatalf("update backdated order: %v", err)
	}
}

func TestFinishNoLongerAutoAppliesCard(t *testing.T) {
	repo := &memoryOrderRepo{orders: map[int64]*biz.Order{}}
	bike := &fakeBikeClient{bikes: map[string]*biz.BikeInfo{"BJ-OK": {BikeNo: "BJ-OK", Status: 0}}}
	activity := &fakeActivityClient{benefit: &biz.CardBenefit{Applied: true, UserRideCardID: 10, DiscountCent: 350}}
	uc := biz.NewOrderUseCase(repo, bike, nil, activity, newTestLogger())
	ctx := context.Background()

	o, _ := uc.Create(ctx, 1, "BJ-OK", 0, 0)
	finished, err := uc.Finish(ctx, o.ID, 1, 0, 0, 0, false)
	if err != nil {
		t.Fatalf("finish: %v", err)
	}
	if activity.benefitCalled != 0 {
		t.Fatalf("apply benefit called %d times, want 0 (card applies only on user request)", activity.benefitCalled)
	}
	if finished.RideCardID != 0 || finished.DiscountCent != 0 {
		t.Fatalf("card=%d discount=%d, want 0/0", finished.RideCardID, finished.DiscountCent)
	}
}

func TestApplyRideCardFreeRideMarksPaid(t *testing.T) {
	repo := &memoryOrderRepo{orders: map[int64]*biz.Order{}}
	bike := &fakeBikeClient{bikes: map[string]*biz.BikeInfo{"BJ-OK": {BikeNo: "BJ-OK", Status: 0}}}
	pay := &fakePaymentClient{payments: map[int64]int64{}, amounts: map[int64]int64{}}
	activity := &fakeActivityClient{benefit: &biz.CardBenefit{Applied: true, UserRideCardID: 10, CardTitle: "30 天畅骑卡", DiscountCent: 350}}
	uc := biz.NewOrderUseCase(repo, bike, pay, activity, newTestLogger())
	ctx := context.Background()

	o, _ := uc.Create(ctx, 1, "BJ-OK", 0, 0)
	// 30 分钟起步价档（工作日 150 / 周末 180）：卡权益 350 分必能全覆盖，保证走全额免单路径
	backdateOrder(t, repo, o.ID, 30)
	stored, err := repo.FindByID(ctx, o.ID)
	if err != nil {
		t.Fatalf("find order: %v", err)
	}
	fee := biz.CalculateFee(stored.StartTime, 30)
	if _, err := uc.Finish(ctx, o.ID, 1, 0, 0, 0, false); err != nil {
		t.Fatalf("finish: %v", err)
	}

	applied, err := uc.ApplyRideCard(ctx, o.ID, 1)
	if err != nil {
		t.Fatalf("apply ride card: %v", err)
	}
	if applied.DiscountCent != fee || applied.RideCardID != 10 {
		t.Fatalf("discount=%d card=%d, want %d/10", applied.DiscountCent, applied.RideCardID, fee)
	}
	if applied.PayAmount() != 0 {
		t.Fatalf("pay amount = %d, want 0 (fully covered)", applied.PayAmount())
	}
	if applied.PayStatus != biz.OrderPayStatusPaid {
		t.Fatalf("pay status = %d, want paid (no payment needed)", applied.PayStatus)
	}
	// 还车时预建的支付单应被关闭作废（订单不再指向它），且不为免单重建支付单
	if applied.PaymentID != 0 {
		t.Fatalf("payment id = %d, want 0 (stale pending payment abandoned)", applied.PaymentID)
	}
	if len(pay.amounts) != 1 {
		t.Fatalf("payment create calls = %d, want 1 (only finish-time)", len(pay.amounts))
	}
	// 全额免单：原待支付支付单必须被关闭（status 置已关闭），不得残留待支付
	staleID := pay.payments[o.ID]
	if len(pay.closed) != 1 || pay.closed[0] != staleID {
		t.Fatalf("closed payments = %v, want [%d] (finish-time payment)", pay.closed, staleID)
	}
}

func TestApplyRideCardPartialRecreatesPayment(t *testing.T) {
	repo := &memoryOrderRepo{orders: map[int64]*biz.Order{}}
	bike := &fakeBikeClient{bikes: map[string]*biz.BikeInfo{"BJ-OK": {BikeNo: "BJ-OK", Status: 0}}}
	pay := &fakePaymentClient{payments: map[int64]int64{}, amounts: map[int64]int64{}}
	activity := &fakeActivityClient{benefit: &biz.CardBenefit{Applied: true, UserRideCardID: 11, DiscountCent: 850}}
	uc := biz.NewOrderUseCase(repo, bike, pay, activity, newTestLogger())
	ctx := context.Background()

	o, _ := uc.Create(ctx, 1, "BJ-OK", 0, 0)
	backdateOrder(t, repo, o.ID, 150) // 150 分钟：工作日 fee=950、周末 fee=980，按实际开锁时刻计费
	stored, err := repo.FindByID(ctx, o.ID)
	if err != nil {
		t.Fatalf("find order: %v", err)
	}
	fee := biz.CalculateFee(stored.StartTime, 150)
	wantPay := fee - 850
	if wantPay < biz.MinChargeCent {
		wantPay = biz.MinChargeCent
	}
	if _, err := uc.Finish(ctx, o.ID, 1, 0, 0, 0, false); err != nil {
		t.Fatalf("finish: %v", err)
	}
	stalePayment := pay.payments[o.ID] // 还车时预建的支付单

	applied, err := uc.ApplyRideCard(ctx, o.ID, 1)
	if err != nil {
		t.Fatalf("apply ride card: %v", err)
	}
	if applied.DiscountCent != 850 || applied.PayAmount() != wantPay {
		t.Fatalf("discount=%d pay=%d, want 850/%d", applied.DiscountCent, applied.PayAmount(), wantPay)
	}
	if applied.PayStatus != biz.OrderPayStatusUnpaid {
		t.Fatalf("pay status = %d, want unpaid", applied.PayStatus)
	}
	if pay.amounts[o.ID] != wantPay {
		t.Fatalf("latest payment amount = %d, want %d", pay.amounts[o.ID], wantPay)
	}
	// 卡后应付重建支付单：订单必须指向新的、非零支付单
	if applied.PaymentID == 0 {
		t.Fatal("payment should be recreated (non-zero payment_id)")
	}
	// 重建后原待支付单必须被关闭，订单不得再指向它
	if applied.PaymentID == stalePayment {
		t.Fatal("order should point to recreated payment, not the stale one")
	}
	if len(pay.closed) != 1 || pay.closed[0] != stalePayment {
		t.Fatalf("closed payments = %v, want [%d] (finish-time payment)", pay.closed, stalePayment)
	}
}

// 关闭旧支付单失败（弱依赖降级）：抵扣主流程不受影响，订单正常结清/重建
func TestApplyRideCardToleratesCloseFailure(t *testing.T) {
	repo := &memoryOrderRepo{orders: map[int64]*biz.Order{}}
	bike := &fakeBikeClient{bikes: map[string]*biz.BikeInfo{"BJ-OK": {BikeNo: "BJ-OK", Status: 0}}}
	pay := &fakePaymentClient{payments: map[int64]int64{}, amounts: map[int64]int64{}, closeErr: errors.Internal("payment service down")}
	activity := &fakeActivityClient{benefit: &biz.CardBenefit{Applied: true, UserRideCardID: 10, DiscountCent: 350}}
	uc := biz.NewOrderUseCase(repo, bike, pay, activity, newTestLogger())
	ctx := context.Background()

	o, _ := uc.Create(ctx, 1, "BJ-OK", 0, 0)
	backdateOrder(t, repo, o.ID, 30)
	if _, err := uc.Finish(ctx, o.ID, 1, 0, 0, 0, false); err != nil {
		t.Fatalf("finish: %v", err)
	}

	applied, err := uc.ApplyRideCard(ctx, o.ID, 1)
	if err != nil {
		t.Fatalf("apply ride card should tolerate close failure: %v", err)
	}
	if applied.PayStatus != biz.OrderPayStatusPaid || applied.PaymentID != 0 {
		t.Fatalf("pay status=%d payment=%d, want paid/0 (free ride)", applied.PayStatus, applied.PaymentID)
	}
	if len(pay.closed) != 0 {
		t.Fatalf("closed payments = %v, want empty (close failed)", pay.closed)
	}
}

func TestApplyRideCardRejectsCouponOrderAndRidingOrder(t *testing.T) {
	repo := &memoryOrderRepo{orders: map[int64]*biz.Order{}}
	bike := &fakeBikeClient{bikes: map[string]*biz.BikeInfo{"BJ-OK": {BikeNo: "BJ-OK", Status: 0}}}
	activity := &fakeActivityClient{
		info:    &biz.CouponInfo{CouponID: 1, Title: "立减1元", AmountCent: 100},
		benefit: &biz.CardBenefit{Applied: true, UserRideCardID: 10, DiscountCent: 350},
	}
	uc := biz.NewOrderUseCase(repo, bike, nil, activity, newTestLogger())
	ctx := context.Background()

	// 用券结算的订单：拒绝再用卡
	o, _ := uc.Create(ctx, 1, "BJ-OK", 0, 0)
	if _, err := uc.Finish(ctx, o.ID, 1, 0, 0, 5, false); err != nil {
		t.Fatalf("finish with coupon: %v", err)
	}
	if _, err := uc.ApplyRideCard(ctx, o.ID, 1); err == nil {
		t.Fatal("expected apply card on coupon order to fail")
	}
	if activity.benefitCalled != 0 {
		t.Fatalf("apply benefit called %d times, want 0 (coupon excludes card)", activity.benefitCalled)
	}

	// 骑行中的订单：拒绝（还没还车）
	o2, _ := uc.Create(ctx, 1, "BJ-OK", 0, 0)
	if _, err := uc.ApplyRideCard(ctx, o2.ID, 1); err == nil {
		t.Fatal("expected apply card on riding order to fail")
	}
}

func TestApplyRideCardWithoutActiveCardFails(t *testing.T) {
	repo := &memoryOrderRepo{orders: map[int64]*biz.Order{}}
	bike := &fakeBikeClient{bikes: map[string]*biz.BikeInfo{"BJ-OK": {BikeNo: "BJ-OK", Status: 0}}}
	activity := &fakeActivityClient{benefit: &biz.CardBenefit{Applied: false}}
	uc := biz.NewOrderUseCase(repo, bike, nil, activity, newTestLogger())
	ctx := context.Background()

	o, _ := uc.Create(ctx, 1, "BJ-OK", 0, 0)
	if _, err := uc.Finish(ctx, o.ID, 1, 0, 0, 0, false); err != nil {
		t.Fatalf("finish: %v", err)
	}
	if _, err := uc.ApplyRideCard(ctx, o.ID, 1); err == nil {
		t.Fatal("expected apply card without active card to fail")
	}
}

func TestPayAmountRideCardWithHandlingFee(t *testing.T) {
	o := &biz.Order{FeeCent: 350, DiscountCent: 350, RideCardID: 10, HandlingFeeCent: 1000}
	if o.PayAmount() != biz.MinChargeCent+o.HandlingFeeCent {
		t.Fatalf("pay amount = %d, want %d (min charge + handling)", o.PayAmount(), biz.MinChargeCent+o.HandlingFeeCent)
	}
}

// --- 押金强校验与自动退还测试 ---

// 未缴押金：建单被 DEPOSIT_REQUIRED 拦截；已缴放行
func TestCreateRequiresDeposit(t *testing.T) {
	repo := &memoryOrderRepo{orders: map[int64]*biz.Order{}}
	bike := &fakeBikeClient{bikes: map[string]*biz.BikeInfo{"BJ-OK": {BikeNo: "BJ-OK", Status: 0}}}
	ctx := context.Background()

	pay := &fakePaymentClient{payments: map[int64]int64{}, amounts: map[int64]int64{}, noDeposit: true}
	uc := biz.NewOrderUseCase(repo, bike, pay, nil, newTestLogger())
	_, err := uc.Create(ctx, 1, "BJ-OK", 0, 0)
	if err == nil {
		t.Fatal("expected create without deposit to fail")
	}
	if kratoserrors.Reason(err) != errors.ReasonDepositRequired {
		t.Fatalf("reason = %s, want %s", kratoserrors.Reason(err), errors.ReasonDepositRequired)
	}
	// 拦截时不得落库
	if len(repo.orders) != 0 {
		t.Fatal("order should not be saved when deposit check fails")
	}
}

// 押金查询失败（payment-service 不可用）：强拦截，不放行
func TestCreateBlocksWhenDepositQueryFails(t *testing.T) {
	repo := &memoryOrderRepo{orders: map[int64]*biz.Order{}}
	bike := &fakeBikeClient{bikes: map[string]*biz.BikeInfo{"BJ-OK": {BikeNo: "BJ-OK", Status: 0}}}
	pay := &fakePaymentClient{payments: map[int64]int64{}, amounts: map[int64]int64{}, depositErr: errors.Internal("payment down")}
	uc := biz.NewOrderUseCase(repo, bike, pay, nil, newTestLogger())
	ctx := context.Background()

	if _, err := uc.Create(ctx, 1, "BJ-OK", 0, 0); err == nil {
		t.Fatal("expected create to fail when deposit query fails")
	}
}

// 已缴押金：建单放行
func TestCreatePassesWithDeposit(t *testing.T) {
	repo := &memoryOrderRepo{orders: map[int64]*biz.Order{}}
	bike := &fakeBikeClient{bikes: map[string]*biz.BikeInfo{"BJ-OK": {BikeNo: "BJ-OK", Status: 0}}}
	pay := &fakePaymentClient{payments: map[int64]int64{}, amounts: map[int64]int64{}}
	uc := biz.NewOrderUseCase(repo, bike, pay, nil, newTestLogger())
	ctx := context.Background()

	o, err := uc.Create(ctx, 1, "BJ-OK", 0, 0)
	if err != nil {
		t.Fatalf("create with deposit: %v", err)
	}
	_ = o
}

// 车费支付成功回调 → 自动退还押金；幂等回调不重复退
func TestConfirmPaidReleasesDepositOnce(t *testing.T) {
	repo := &memoryOrderRepo{orders: map[int64]*biz.Order{}}
	pay := &fakePaymentClient{payments: map[int64]int64{}, amounts: map[int64]int64{}}
	uc := biz.NewOrderUseCase(repo, nil, pay, nil, newTestLogger())
	ctx := context.Background()

	o, _ := uc.Create(ctx, 1, "BJ001", 0, 0)
	if _, err := uc.Finish(ctx, o.ID, 1, 0, 0, 0, false); err != nil {
		t.Fatalf("finish: %v", err)
	}
	if len(pay.released) != 0 {
		t.Fatalf("deposit released before fee paid, calls = %v", pay.released)
	}
	if _, err := uc.ConfirmPaid(ctx, o.ID, 999); err != nil {
		t.Fatalf("confirm paid: %v", err)
	}
	if len(pay.released) != 1 || pay.released[0] != 1 {
		t.Fatalf("released users = %v, want [1]", pay.released)
	}
	// 幂等回调：不重复退还
	if _, err := uc.ConfirmPaid(ctx, o.ID, 1000); err != nil {
		t.Fatalf("idempotent confirm: %v", err)
	}
	if len(pay.released) != 1 {
		t.Fatalf("released users after idempotent confirm = %v, want [1]", pay.released)
	}
}

// 骑行卡全额免单直接结清的订单同样自动退押金
func TestApplyRideCardFreeRideReleasesDeposit(t *testing.T) {
	repo := &memoryOrderRepo{orders: map[int64]*biz.Order{}}
	bike := &fakeBikeClient{bikes: map[string]*biz.BikeInfo{"BJ-OK": {BikeNo: "BJ-OK", Status: 0}}}
	pay := &fakePaymentClient{payments: map[int64]int64{}, amounts: map[int64]int64{}}
	activity := &fakeActivityClient{benefit: &biz.CardBenefit{Applied: true, UserRideCardID: 10, DiscountCent: 350}}
	uc := biz.NewOrderUseCase(repo, bike, pay, activity, newTestLogger())
	ctx := context.Background()

	o, _ := uc.Create(ctx, 1, "BJ-OK", 0, 0)
	backdateOrder(t, repo, o.ID, 30)
	if _, err := uc.Finish(ctx, o.ID, 1, 0, 0, 0, false); err != nil {
		t.Fatalf("finish: %v", err)
	}
	if _, err := uc.ApplyRideCard(ctx, o.ID, 1); err != nil {
		t.Fatalf("apply ride card: %v", err)
	}
	if len(pay.released) != 1 || pay.released[0] != 1 {
		t.Fatalf("released users = %v, want [1]", pay.released)
	}
}
