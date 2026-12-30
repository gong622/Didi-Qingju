// Package test 订单状态机非法流转测试。
package test

import (
	"context"
	"testing"

	"qingju-bike/app/order-service/internal/biz"
)

// 已取消订单不可再结算（非法流转：cancelled → finished 必须拒绝）
func TestFinishCancelledOrderRejected(t *testing.T) {
	repo := &memoryOrderRepo{orders: map[int64]*biz.Order{}}
	uc := biz.NewOrderUseCase(repo, nil, nil, nil, newTestLogger())
	ctx := context.Background()

	o, err := uc.Create(ctx, 1, "BJ001", 0, 0)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	o.Status = biz.OrderStatusCancelled
	if err := repo.Update(ctx, o); err != nil {
		t.Fatalf("mark cancelled: %v", err)
	}
	if _, err := uc.Finish(ctx, o.ID, 1, 0, 0, 0, false); err == nil {
		t.Fatal("expected finish cancelled order to be rejected")
	}
	if cur, _ := uc.Get(ctx, o.ID, 1); cur.Status != biz.OrderStatusCancelled {
		t.Fatalf("cancelled order must stay cancelled, got %d", cur.Status)
	}
}

// 不存在的订单不可结算
func TestFinishUnknownOrderRejected(t *testing.T) {
	uc := biz.NewOrderUseCase(&memoryOrderRepo{orders: map[int64]*biz.Order{}}, nil, nil, nil, newTestLogger())
	if _, err := uc.Finish(context.Background(), 99999, 1, 0, 0, 0, false); err == nil {
		t.Fatal("expected finish unknown order to fail")
	}
}

// 状态流转合法性：created→riding→finished 单向，finished 后不再回到 riding 语义
// （Finish 幂等拒绝已覆盖；此处补充已完成订单确认支付仍保持已完成状态）
func TestConfirmPaidKeepsFinishedStatus(t *testing.T) {
	repo := &memoryOrderRepo{orders: map[int64]*biz.Order{}}
	uc := biz.NewOrderUseCase(repo, nil, nil, nil, newTestLogger())
	ctx := context.Background()

	o, _ := uc.Create(ctx, 1, "BJ001", 0, 0)
	finished, err := uc.Finish(ctx, o.ID, 1, 0, 0, 0, false)
	if err != nil {
		t.Fatalf("finish: %v", err)
	}
	paid, err := uc.ConfirmPaid(ctx, finished.ID, 555)
	if err != nil {
		t.Fatalf("confirm paid: %v", err)
	}
	if paid.Status != biz.OrderStatusFinished || paid.PayStatus != biz.OrderPayStatusPaid {
		t.Fatalf("expected finished+paid, got status=%d pay=%d", paid.Status, paid.PayStatus)
	}
}
