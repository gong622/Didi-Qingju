// Package biz 业务逻辑层：支付领域模型与用例。
package biz

import (
	"context"
	stderrors "errors"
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
	PayStatusClosed   int32 = 4 // 已关闭（业务侧放弃支付）
)

// 支付业务类型（决定支付成功后的回调目标；空按 order 兼容历史调用）
const (
	BizTypeOrder    = "order"     // 骑行订单支付：回调 order-service ConfirmOrderPaid
	BizTypeRideCard = "ride_card" // 购卡支付：回调 activity-service ConfirmCardPaid
	BizTypeDeposit  = "deposit"   // 押金支付：无回调，押金在用户侧长期持有，订单结算后经 ReleaseDeposit 退还
)

// normalizeBizType 业务类型规范化（空串兼容旧调用方）
func normalizeBizType(t string) string {
	if t == "" {
		return BizTypeOrder
	}
	return t
}

// Payment 支付单领域实体
type Payment struct {
	ID            int64
	OrderID       int64
	UserID        int64
	Channel       string // wechat / alipay / mock
	AmountCent    int64
	Status        int32
	TransactionID string
	BizType       string // order / ride_card
	CreatedAt     time.Time
	PaidAt        time.Time
}

// PaymentRepo 数据访问接口
type PaymentRepo interface {
	Save(ctx context.Context, p *Payment) error
	FindByID(ctx context.Context, id int64) (*Payment, error)
	Update(ctx context.Context, p *Payment) error
	// FindLatestDeposit 查询用户最新一笔已成功的押金支付单（biz_type=deposit 且 status=成功）；
	// 无记录返回 gorm.ErrRecordNotFound
	FindLatestDeposit(ctx context.Context, userID int64) (*Payment, error)
}

// OrderClient order-service gRPC 客户端接口（支付成功后回写订单；nil 表示未配置、跳过回调）
type OrderClient interface {
	ConfirmOrderPaid(ctx context.Context, orderID, paymentID int64) error
}

// ActivityClient activity-service gRPC 客户端接口（购卡支付成功后激活骑行卡；nil 表示未配置、跳过回调）
type ActivityClient interface {
	ConfirmCardPaid(ctx context.Context, cardOrderID, paymentID int64) error
}

// PaymentUseCase 支付用例
type PaymentUseCase struct {
	repo     PaymentRepo
	order    OrderClient    // 可为 nil（弱依赖）
	activity ActivityClient // 可为 nil（弱依赖）
	log      *log.Helper
}

// NewPaymentUseCase 构造用例
func NewPaymentUseCase(repo PaymentRepo, order OrderClient, activity ActivityClient, logger log.Logger) *PaymentUseCase {
	return &PaymentUseCase{
		repo:     repo,
		order:    order,
		activity: activity,
		log:      log.NewHelper(log.With(logger, "module", "biz/payment")),
	}
}

// Create 创建支付单，返回支付参数（渠道拉起参数）。
// 两段式模拟支付：所有渠道建单均为「待支付」，mock 渠道经 MockConfirm 触发渠道回调置为成功。
// bizType 决定支付成功后的回调目标（order=骑行订单 / ride_card=购卡；空按 order 兼容）。
func (uc *PaymentUseCase) Create(ctx context.Context, orderID, userID int64, channel, bizType string, amountCent int64) (*Payment, string, error) {
	// 押金在建单（开锁）前缴纳，与骑行订单无关，orderID 不要求
	if bizType == BizTypeDeposit {
		if userID <= 0 {
			return nil, "", errors.BadRequest("user_id is required")
		}
	} else if orderID <= 0 || userID <= 0 {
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
		BizType:    normalizeBizType(bizType),
	}
	if err := uc.repo.Save(ctx, p); err != nil {
		return nil, "", errors.Internal("save payment: %v", err)
	}
	uc.log.WithContext(ctx).Infof("payment created(pending), id=%d order=%d amount=%d channel=%s", p.ID, orderID, amountCent, channel)
	return p, fmt.Sprintf("mock://pay/%d", p.ID), nil
}

// MockConfirm 模拟支付渠道回调：mock 渠道支付单由待支付置为成功，成功后经 gRPC 回调
// order-service 回写订单支付状态（回调失败仅记日志，可经查询接口对账补偿）。幂等：已成功直接返回。
func (uc *PaymentUseCase) MockConfirm(ctx context.Context, id int64) (*Payment, error) {
	p, err := uc.repo.FindByID(ctx, id)
	if err != nil {
		return nil, errors.PaymentFailed("payment %d not found", id)
	}
	if p.Channel != "mock" {
		return nil, errors.PaymentFailed("payment %d channel %s does not support mock confirm", id, p.Channel)
	}
	switch p.Status {
	case PayStatusSuccess:
		uc.log.WithContext(ctx).Infof("payment %d already paid, mock confirm idempotent", p.ID)
		return p, nil
	case PayStatusRefunded, PayStatusFailed, PayStatusClosed:
		return nil, errors.PaymentFailed("payment %d in state %d, cannot confirm", p.ID, p.Status)
	}
	p.Status = PayStatusSuccess
	p.TransactionID = fmt.Sprintf("MOCK%d", p.ID)
	p.PaidAt = time.Now()
	if err := uc.repo.Update(ctx, p); err != nil {
		return nil, errors.Internal("confirm mock payment: %v", err)
	}
	// 按业务类型路由支付成功回调（弱依赖：失败仅记日志，业务侧可经查询对账补偿）
	switch p.BizType {
	case BizTypeDeposit:
		// 押金支付无业务回调：押金状态由支付单本身表达，订单结算后经 ReleaseDeposit 退还
	case BizTypeRideCard:
		if uc.activity != nil {
			if err := uc.activity.ConfirmCardPaid(ctx, p.OrderID, p.ID); err != nil {
				uc.log.WithContext(ctx).Errorf("grpc confirm card order %d paid (payment %d): %v", p.OrderID, p.ID, err)
			} else {
				uc.log.WithContext(ctx).Infof("card order %d confirmed paid via payment %d", p.OrderID, p.ID)
			}
		} else {
			uc.log.WithContext(ctx).Errorf("activity client not configured, card order %d (payment %d) paid but not activated", p.OrderID, p.ID)
		}
	default: // BizTypeOrder 及历史空值
		if uc.order != nil {
			if err := uc.order.ConfirmOrderPaid(ctx, p.OrderID, p.ID); err != nil {
				uc.log.WithContext(ctx).Errorf("grpc confirm order %d paid (payment %d): %v", p.OrderID, p.ID, err)
			} else {
				uc.log.WithContext(ctx).Infof("order %d confirmed paid via payment %d", p.OrderID, p.ID)
			}
		}
	}
	uc.log.WithContext(ctx).Infof("payment %d paid via mock confirm, amount=%d", p.ID, p.AmountCent)
	return p, nil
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

// Close 关闭待支付支付单（业务侧放弃支付，如骑行卡抵扣后作废原支付单）。
// 仅待支付可关闭；已关闭幂等返回；已成功/已退款/已失败拒绝，避免误关有效支付单。
func (uc *PaymentUseCase) Close(ctx context.Context, id int64, reason string) (*Payment, error) {
	p, err := uc.repo.FindByID(ctx, id)
	if err != nil {
		return nil, errors.PaymentFailed("payment %d not found", id)
	}
	switch p.Status {
	case PayStatusClosed:
		uc.log.WithContext(ctx).Infof("payment %d already closed, close idempotent", p.ID)
		return p, nil
	case PayStatusPending:
		// 可关闭
	default:
		return nil, errors.PaymentFailed("payment %d in state %d, cannot close", p.ID, p.Status)
	}
	p.Status = PayStatusClosed
	if err := uc.repo.Update(ctx, p); err != nil {
		return nil, errors.Internal("close payment: %v", err)
	}
	uc.log.WithContext(ctx).Infof("payment %d closed, amount=%d reason=%s", p.ID, p.AmountCent, reason)
	return p, nil
}

// ErrDepositNotFound 用户无在存押金支付单（data 层将 gorm.ErrRecordNotFound 翻译为该哨兵错误）
var ErrDepositNotFound = errors.NotFound("deposit not found")

// QueryDeposit 查询用户押金状态：存在已成功未退还的押金支付单即为「押金在存」（HELD）。
// userID<=0 视为未缴（登录态由 service 层保证）。
func (uc *PaymentUseCase) QueryDeposit(ctx context.Context, userID int64) (*Payment, error) {
	if userID <= 0 {
		return nil, nil
	}
	p, err := uc.repo.FindLatestDeposit(ctx, userID)
	if err != nil {
		if stderrors.Is(err, ErrDepositNotFound) {
			return nil, nil
		}
		return nil, errors.Internal("find deposit: %v", err)
	}
	return p, nil
}

// ReleaseDeposit 退还押金：退还用户最新一笔已成功的押金支付单（全额退款）。
// 无已缴押金时幂等返回 nil；并发重复退还时复查支付单状态，已退款按幂等成功处理。
func (uc *PaymentUseCase) ReleaseDeposit(ctx context.Context, userID int64, reason string) (*Payment, error) {
	if userID <= 0 {
		return nil, errors.BadRequest("user_id is required")
	}
	p, err := uc.QueryDeposit(ctx, userID)
	if err != nil {
		return nil, err
	}
	if p == nil {
		uc.log.WithContext(ctx).Infof("no held deposit for user %d, release idempotent", userID)
		return nil, nil
	}
	refunded, err := uc.Refund(ctx, p.ID, p.AmountCent, reason)
	if err != nil {
		// 并发下另一调用已完成退还：复查支付单状态后按幂等成功处理
		if cur, qerr := uc.repo.FindByID(ctx, p.ID); qerr == nil && cur.Status == PayStatusRefunded {
			uc.log.WithContext(ctx).Infof("deposit payment %d already refunded for user %d, release idempotent", p.ID, userID)
			return p, nil
		}
		return nil, err
	}
	uc.log.WithContext(ctx).Infof("deposit %d released for user %d, amount=%d reason=%s", p.ID, userID, p.AmountCent, reason)
	return refunded, nil
}
