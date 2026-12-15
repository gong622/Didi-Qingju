// Package biz 业务逻辑层：支付领域模型与用例。
package biz

import (
	"context"
	"fmt"
	"time"

	"github.com/go-kratos/kratos/v2/log"

	"qingju-bike/pkg/errors"
	"qingju-bike/pkg/idgen"
)

// 支付状态
const (
	PayStatusPending  int32 = 0 // 待支付
	PayStatusSuccess  int32 = 1 // 成功
	PayStatusFailed   int32 = 2 // 失败
	PayStatusRefunded int32 = 3 // 已退款
)

// Payment 支付单领域实体
type Payment struct {
	ID            int64
	OrderID       int64
	UserID        int64
	Channel       string // wechat / alipay / mock
	AmountCent    int64
	Status        int32
	TransactionID string
	CreatedAt     time.Time
	PaidAt        time.Time
}

// PaymentRepo 数据访问接口
type PaymentRepo interface {
	Save(ctx context.Context, p *Payment) error
	FindByID(ctx context.Context, id int64) (*Payment, error)
	Update(ctx context.Context, p *Payment) error
}

// PaymentUseCase 支付用例
type PaymentUseCase struct {
	repo PaymentRepo
	log  *log.Helper
}

// NewPaymentUseCase 构造用例
func NewPaymentUseCase(repo PaymentRepo, logger log.Logger) *PaymentUseCase {
	return &PaymentUseCase{repo: repo, log: log.NewHelper(log.With(logger, "module", "biz/payment"))}
}

// Create 创建支付单，返回支付参数（渠道拉起参数）
func (uc *PaymentUseCase) Create(ctx context.Context, orderID, userID int64, channel string, amountCent int64) (*Payment, string, error) {
	if orderID <= 0 || userID <= 0 {
		return nil, "", errors.BadRequest("order_id and user_id are required")
	}
	if amountCent <= 0 {
		return nil, "", errors.BadRequest("amount must be positive")
	}
	if channel == "" {
		channel = "mock"
	}
	p := &Payment{
		ID:         idgen.Next(),
		OrderID:    orderID,
		UserID:     userID,
		Channel:    channel,
		AmountCent: amountCent,
		Status:     PayStatusPending,
	}
	if err := uc.repo.Save(ctx, p); err != nil {
		return nil, "", errors.Internal("save payment: %v", err)
	}
	// 骨架阶段：mock 渠道直接标记成功；真实渠道接入后由回调驱动
	if channel == "mock" {
		p.Status = PayStatusSuccess
		p.TransactionID = fmt.Sprintf("MOCK%d", p.ID)
		p.PaidAt = time.Now()
		if err := uc.repo.Update(ctx, p); err != nil {
			return nil, "", errors.Internal("confirm mock payment: %v", err)
		}
	}
	uc.log.WithContext(ctx).Infof("payment created, id=%d order=%d amount=%d channel=%s", p.ID, orderID, amountCent, channel)
	return p, fmt.Sprintf("mock://pay/%d", p.ID), nil
}

// Query 查询支付单
func (uc *PaymentUseCase) Query(ctx context.Context, id int64) (*Payment, error) {
	p, err := uc.repo.FindByID(ctx, id)
	if err != nil {
		return nil, errors.PaymentFailed("payment %d not found", id)
	}
	return p, nil
}

// Refund 发起退款（骨架阶段直接置为已退款）
func (uc *PaymentUseCase) Refund(ctx context.Context, id int64, refundAmountCent int64, reason string) (*Payment, error) {
	p, err := uc.repo.FindByID(ctx, id)
	if err != nil {
		return nil, errors.PaymentFailed("payment %d not found", id)
	}
	if p.Status != PayStatusSuccess {
		return nil, errors.PaymentFailed("payment %d not paid, cannot refund", id)
	}
	if refundAmountCent > p.AmountCent {
		return nil, errors.PaymentFailed("refund amount exceeds paid amount")
	}
	p.Status = PayStatusRefunded
	if err := uc.repo.Update(ctx, p); err != nil {
		return nil, errors.Internal("refund payment: %v", err)
	}
	uc.log.WithContext(ctx).Infof("payment refunded, id=%d amount=%d reason=%s", p.ID, refundAmountCent, reason)
	return p, nil
}
