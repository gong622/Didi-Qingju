// Package test 超时骑行订单自动结算单元测试。
package test

import (
	"context"
	"testing"
	"time"

	"qingju-bike/app/order-service/internal/biz"
)

// newStaleRidingOrder 构造一条开始于 ago 的骑行中订单
func newStaleRidingOrder(id int64, bikeNo string, ago time.Duration) *biz.Order {
	return &biz.Order{
		ID:        id,
		UserID:    1,
		BikeNo:    bikeNo,
		Status:    biz.OrderStatusRiding,
		StartTime: time.Now().Add(-ago),
	}
}

// TestSweepStaleOrders 超时订单按车辆最后位置结算，新订单与已完结订单不受影响
func TestSweepStaleOrders(t *testing.T) {
	ctx := context.Background()
	repo := &memoryOrderRepo{orders: map[int64]*biz.Order{}}
	bike := &fakeBikeClient{bikes: map[string]*biz.BikeInfo{
		"BJ-OK": {BikeNo: "BJ-OK", Status: 1, Latitude: 34.786302, Longitude: 113.687333},
	}}
	uc := biz.NewOrderUseCase(repo, bike, nil, nil, newTestLogger())

	stale := newStaleRidingOrder(1, "BJ-OK", 13*time.Hour) // 超过 720 分钟
	fresh := newStaleRidingOrder(2, "BJ-OK", time.Hour)    // 未超时
	repo.orders[stale.ID] = stale
	repo.orders[fresh.ID] = fresh

	settled, err := uc.SweepStaleOrders(ctx, 720, 100)
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if settled != 1 {
		t.Fatalf("settled = %d, want 1", settled)
	}
	if repo.orders[1].Status != biz.OrderStatusFinished {
		t.Fatalf("stale order status = %d, want finished", repo.orders[1].Status)
	}
	if repo.orders[1].EndTime.IsZero() {
		t.Fatal("stale order end_time not set")
	}
	if repo.orders[1].HandlingFeeCent != 0 {
		t.Fatalf("handling fee = %d, want 0 (bike at park point)", repo.orders[1].HandlingFeeCent)
	}
	if repo.orders[2].Status != biz.OrderStatusRiding {
		t.Fatalf("fresh order status = %d, want riding (untouched)", repo.orders[2].Status)
	}
	if len(bike.parked) != 1 || bike.parked[0] != "BJ-OK" {
		t.Fatalf("SetBikeStatusAt calls = %v, want [BJ-OK] (bike released)", bike.parked)
	}
}

// TestSweepStaleOrdersForce 车辆不在还车点时强制还车并加收挪车费
func TestSweepStaleOrdersForce(t *testing.T) {
	ctx := context.Background()
	repo := &memoryOrderRepo{orders: map[int64]*biz.Order{}}
	bike := &fakeBikeClient{
		bikes: map[string]*biz.BikeInfo{
			"BJ-OUT": {BikeNo: "BJ-OUT", Status: 1, Latitude: 34.8, Longitude: 113.7},
		},
		check: &biz.LocationCheck{InArea: false, Parkable: false, NearestName: "远处还车点", NearestDistM: 900},
	}
	uc := biz.NewOrderUseCase(repo, bike, nil, nil, newTestLogger())
	repo.orders[1] = newStaleRidingOrder(1, "BJ-OUT", 13*time.Hour)

	if _, err := uc.SweepStaleOrders(ctx, 720, 100); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if repo.orders[1].Status != biz.OrderStatusFinished {
		t.Fatalf("status = %d, want finished (force fallback)", repo.orders[1].Status)
	}
	if repo.orders[1].HandlingFeeCent != biz.CurrentForceReturnFeeCent() {
		t.Fatalf("handling fee = %d, want %d", repo.orders[1].HandlingFeeCent, biz.CurrentForceReturnFeeCent())
	}
}

// TestSweepStaleOrdersNoBikeClient 未配置 bike-service 时退化为按 (0,0) 非强制结算
func TestSweepStaleOrdersNoBikeClient(t *testing.T) {
	ctx := context.Background()
	repo := &memoryOrderRepo{orders: map[int64]*biz.Order{}}
	uc := biz.NewOrderUseCase(repo, nil, nil, nil, newTestLogger())
	repo.orders[1] = newStaleRidingOrder(1, "BJ-OK", 13*time.Hour)

	settled, err := uc.SweepStaleOrders(ctx, 720, 100)
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if settled != 1 || repo.orders[1].Status != biz.OrderStatusFinished {
		t.Fatalf("settled=%d status=%d, want 1/finished", settled, repo.orders[1].Status)
	}
}

// TestSweepSkipsUnknownBike 车辆坐标拉取失败时跳过该单，留待下一轮
func TestSweepSkipsUnknownBike(t *testing.T) {
	ctx := context.Background()
	repo := &memoryOrderRepo{orders: map[int64]*biz.Order{}}
	bike := &fakeBikeClient{bikes: map[string]*biz.BikeInfo{}}
	uc := biz.NewOrderUseCase(repo, bike, nil, nil, newTestLogger())
	repo.orders[1] = newStaleRidingOrder(1, "BJ-GONE", 13*time.Hour)

	settled, err := uc.SweepStaleOrders(ctx, 720, 100)
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if settled != 0 || repo.orders[1].Status != biz.OrderStatusRiding {
		t.Fatalf("settled=%d status=%d, want 0/riding (skipped)", settled, repo.orders[1].Status)
	}
}

// TestSweepIdempotent 重复清扫不重复结算（Finish 状态校验保证）
func TestSweepIdempotent(t *testing.T) {
	ctx := context.Background()
	repo := &memoryOrderRepo{orders: map[int64]*biz.Order{}}
	uc := biz.NewOrderUseCase(repo, nil, nil, nil, newTestLogger())
	repo.orders[1] = newStaleRidingOrder(1, "BJ-OK", 13*time.Hour)

	if _, err := uc.SweepStaleOrders(ctx, 720, 100); err != nil {
		t.Fatalf("first sweep: %v", err)
	}
	settled, err := uc.SweepStaleOrders(ctx, 720, 100)
	if err != nil {
		t.Fatalf("second sweep: %v", err)
	}
	if settled != 0 {
		t.Fatalf("second settled = %d, want 0 (already finished)", settled)
	}
}

// TestHasActiveOrderBiz 骑行中订单查询
func TestHasActiveOrderBiz(t *testing.T) {
	ctx := context.Background()
	repo := &memoryOrderRepo{orders: map[int64]*biz.Order{}}
	uc := biz.NewOrderUseCase(repo, nil, nil, nil, newTestLogger())
	repo.orders[1] = newStaleRidingOrder(1, "BJ-OK", time.Hour)

	active, id, err := uc.HasActiveOrder(ctx, "BJ-OK")
	if err != nil || !active || id != 1 {
		t.Fatalf("active=%v id=%d err=%v, want true/1/nil", active, id, err)
	}

	repo.orders[1].Status = biz.OrderStatusFinished
	active, id, err = uc.HasActiveOrder(ctx, "BJ-OK")
	if err != nil || active || id != 0 {
		t.Fatalf("active=%v id=%d err=%v, want false/0/nil", active, id, err)
	}
}
