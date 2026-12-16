// Package test order-service 单元测试。
package test

import (
	"context"
	"testing"

	"qingju-bike/app/order-service/internal/biz"
)

type errNotFound struct{}

func (errNotFound) Error() string { return "not found" }

type memoryOrderRepo struct {
	orders map[int64]*biz.Order
}

func (m *memoryOrderRepo) Save(ctx context.Context, o *biz.Order) error {
	m.orders[o.ID] = o
	return nil
}

func (m *memoryOrderRepo) FindByID(ctx context.Context, id int64) (*biz.Order, error) {
	if o, ok := m.orders[id]; ok {
		return o, nil
	}
	return nil, errNotFound{}
}

func (m *memoryOrderRepo) Update(ctx context.Context, o *biz.Order) error {
	m.orders[o.ID] = o
	return nil
}

func (m *memoryOrderRepo) ListByUser(ctx context.Context, userID int64, offset, limit int) ([]*biz.Order, int64, error) {
	return nil, 0, nil
}

// fakeBikeClient 内存版 bike-service 客户端，记录 SetBikeStatus 调用
type fakeBikeClient struct {
	bikes  map[string]*biz.BikeInfo
	called []string
	parked []string
	check  *biz.LocationCheck // ValidateLocation 固定返回值；nil 时默认区内且可还车
}

func (f *fakeBikeClient) GetBike(ctx context.Context, bikeNo string) (*biz.BikeInfo, error) {
	if b, ok := f.bikes[bikeNo]; ok {
		return b, nil
	}
	return nil, errNotFound{}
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

// fakePaymentClient 记录创建支付单调用
type fakePaymentClient struct {
	payments map[int64]int64 // orderID -> paymentID
	next     int64
}

func (f *fakePaymentClient) CreatePayment(ctx context.Context, orderID, userID int64, channel string, amountCent int64) (int64, string, error) {
	f.next++
	f.payments[orderID] = f.next
	return f.next, "mock://pay/x", nil
}

func TestCreateAndFinish(t *testing.T) {
	uc := biz.NewOrderUseCase(&memoryOrderRepo{orders: map[int64]*biz.Order{}}, nil, nil, newTestLogger())
	ctx := context.Background()

	o, err := uc.Create(ctx, 1, "BJ001", 39.99, 116.47)
	if err != nil {
		t.Fatalf("create order: %v", err)
	}
	if o.Status != biz.OrderStatusRiding {
		t.Fatalf("status = %d, want riding", o.Status)
	}

	finished, err := uc.Finish(ctx, o.ID, 0, 39.995, 116.475)
	if err != nil {
		t.Fatalf("finish order: %v", err)
	}
	if finished.Status != biz.OrderStatusFinished {
		t.Fatalf("status = %d, want finished", finished.Status)
	}
	if finished.FeeCent < biz.BaseFeeCent {
		t.Fatalf("fee = %d, want >= %d", finished.FeeCent, biz.BaseFeeCent)
	}
}

func TestCreateValidatesBikeViaGRPC(t *testing.T) {
	repo := &memoryOrderRepo{orders: map[int64]*biz.Order{}}
	bike := &fakeBikeClient{bikes: map[string]*biz.BikeInfo{
		"BJ-OK":  {BikeNo: "BJ-OK", Status: 0},
		"BJ-RID": {BikeNo: "BJ-RID", Status: 1},
	}}
	uc := biz.NewOrderUseCase(repo, bike, nil, newTestLogger())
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
	pay := &fakePaymentClient{payments: map[int64]int64{}}
	uc = biz.NewOrderUseCase(repo, bike, pay, newTestLogger())
	finished, err := uc.Finish(ctx, o.ID, 0, 0, 0)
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
	uc := biz.NewOrderUseCase(repo, bike, nil, newTestLogger())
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
	pay := &fakePaymentClient{payments: map[int64]int64{}}
	uc := biz.NewOrderUseCase(repo, bike, pay, newTestLogger())
	ctx := context.Background()

	o, err := uc.Create(ctx, 1, "BJ-OK", 34.786, 113.687)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := uc.Finish(ctx, o.ID, 0, 34.787, 113.688); err == nil {
		t.Fatal("expected finish outside park point to fail")
	}
	// 挪到还车点后成功
	bike.check = nil
	if _, err := uc.Finish(ctx, o.ID, 0, 34.786302, 113.687333); err != nil {
		t.Fatalf("finish at park point: %v", err)
	}
}

func TestFinishRejectsWrongOwner(t *testing.T) {
	uc := biz.NewOrderUseCase(&memoryOrderRepo{orders: map[int64]*biz.Order{}}, nil, nil, newTestLogger())
	ctx := context.Background()
	o, _ := uc.Create(ctx, 1, "BJ001", 0, 0)
	if _, err := uc.Finish(ctx, o.ID, 2, 0, 0); err == nil {
		t.Fatal("expected finish by other user to fail")
	}
	if _, err := uc.Finish(ctx, o.ID, 1, 0, 0); err != nil {
		t.Fatalf("finish by owner should pass: %v", err)
	}
}

func TestCalculateFee(t *testing.T) {
	if got := biz.CalculateFee(10); got != 150 {
		t.Fatalf("fee(10min) = %d, want 150", got)
	}
	if got := biz.CalculateFee(16); got != 250 {
		t.Fatalf("fee(16min) = %d, want 250", got)
	}
	if got := biz.CalculateFee(31); got != 350 {
		t.Fatalf("fee(31min) = %d, want 350", got)
	}
}

func TestFinishNonRidingOrder(t *testing.T) {
	uc := biz.NewOrderUseCase(&memoryOrderRepo{orders: map[int64]*biz.Order{}}, nil, nil, newTestLogger())
	ctx := context.Background()
	o, _ := uc.Create(ctx, 1, "BJ001", 0, 0)
	_, _ = uc.Finish(ctx, o.ID, 0, 0, 0)
	if _, err := uc.Finish(ctx, o.ID, 0, 0, 0); err == nil {
		t.Fatal("expected finish finished order to fail")
	}
}

func TestConfirmPaidAndIdempotent(t *testing.T) {
	repo := &memoryOrderRepo{orders: map[int64]*biz.Order{}}
	uc := biz.NewOrderUseCase(repo, nil, nil, newTestLogger())
	ctx := context.Background()

	o, err := uc.Create(ctx, 1, "BJ001", 0, 0)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	finished, err := uc.Finish(ctx, o.ID, 1, 0, 0)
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
	pay := &fakePaymentClient{payments: map[int64]int64{}}
	uc := biz.NewOrderUseCase(repo, bike, pay, newTestLogger())
	ctx := context.Background()

	o, _ := uc.Create(ctx, 1, "BJ-OK", 0, 0)
	finished, err := uc.Finish(ctx, o.ID, 1, 0, 0)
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
