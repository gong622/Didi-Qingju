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

// DepositAmountCent 押金固定金额（分），与小程序 DEPOSIT_AMOUNT_CENT 保持一致；
// HTTP 建单路径校验该金额，防客户端伪造 1 分押金获得骑行资格。
const DepositAmountCent = 9900

// normalizeBizType 业务类型规范化（空串兼容旧调用方）
func normalizeBizType(t string) string {
	if t == "" {
		return BizTypeOrder
	}
	return t
}

// 退款流水状态
const (
	RefundStatusProcessing int32 = 0 // 处理中（已落流水、渠道执行前）
	RefundStatusSuccess    int32 = 1 // 成功（mock 渠道即时成功）
	RefundStatusFailed     int32 = 2 // 失败（CAS 竞争失败或渠道拒绝）
)

// Refund 退款流水实体
type Refund struct {
	ID         int64
	PaymentID  int64
	AmountCent int64
	Status     int32
	Reason     string
	CreatedAt  time.Time
}

// Payment 支付单领域实体
type Payment struct {
	ID                int64
	OrderID           int64
	UserID            int64
	Channel           string // wechat / alipay / mock
	AmountCent        int64
	Status            int32
	TransactionID     string
	BizType           string // order / ride_card
	RefundedCent      int64  // 累计已退款（分，0=未退款）
	CallbackConfirmed bool   // 支付成功回调已被业务方确认（补偿扫描跳过）
	CreatedAt         time.Time
	PaidAt            time.Time
}

// PaymentRepo 数据访问接口
type PaymentRepo interface {
	Save(ctx context.Context, p *Payment) error
	FindByID(ctx context.Context, id int64) (*Payment, error)
	Update(ctx context.Context, p *Payment) error
	// UpdateWithStatusCheck 带状态前置条件的乐观更新：仅当库中当前 status == fromStatus 时写入；
	// 返回 updated=false 表示状态已被并发修改（本次未写入），用于消除读-改-写竞态
	UpdateWithStatusCheck(ctx context.Context, p *Payment, fromStatus int32) (updated bool, err error)
	// ApplyRefund 原子退款：仅当支付单已成功且累计退款不超额时累加 refunded_cent（退满置已退款）；
	// applied=false 表示并发竞争失败（超额或状态已变）
	ApplyRefund(ctx context.Context, paymentID, refundCent int64) (applied bool, err error)
	// SaveRefund 落退款流水；UpdateRefundStatus 流转流水状态（处理中→成功/失败）
	SaveRefund(ctx context.Context, rf *Refund) error
	UpdateRefundStatus(ctx context.Context, refundID int64, status int32) error
	// ListRefunds 支付单退款流水明细
	ListRefunds(ctx context.Context, paymentID int64) ([]*Refund, error)
	// ListStalePaid 已成功但回调未确认的支付单（补偿扫描；押金无回调不在列）
	ListStalePaid(ctx context.Context, cutoff time.Time, limit int) ([]*Payment, error)
	// MarkCallbackConfirmed 标记支付成功回调已被业务方确认（补偿扫描不再重发）
	MarkCallbackConfirmed(ctx context.Context, paymentID int64) error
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
	repo      PaymentRepo
	order     OrderClient    // 可为 nil（弱依赖）
	activity  ActivityClient // 可为 nil（弱依赖）
	providers map[string]PaymentProvider
	log       *log.Helper
}

// NewPaymentUseCase 构造用例；providers 为已注册渠道适配器（可空，仅剩 mock 兜底语义）
func NewPaymentUseCase(repo PaymentRepo, order OrderClient, activity ActivityClient, logger log.Logger, providers ...PaymentProvider) *PaymentUseCase {
	reg := make(map[string]PaymentProvider, len(providers)+1)
	for _, p := range providers {
		if p != nil {
			reg[p.Channel()] = p
		}
	}
	if _, ok := reg[ChannelMock]; !ok {
		reg[ChannelMock] = legacyMockProvider{}
	}
	return &PaymentUseCase{
		repo:      repo,
		order:     order,
		activity:  activity,
		providers: reg,
		log:       log.NewHelper(log.With(logger, "module", "biz/payment")),
	}
}

// providerFor 按渠道取适配器；未注册渠道回退 mock（兼容历史数据与未接入渠道）
func (uc *PaymentUseCase) providerFor(channel string) PaymentProvider {
	if p, ok := uc.providers[channel]; ok {
		return p
	}
	return uc.providers[ChannelMock]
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
		channel = ChannelMock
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
		// 内部错误细节（含 SQL 信息）只进日志，不透给客户端
		uc.log.WithContext(ctx).Errorf("save payment: %v", err)
		return nil, "", errors.Internal("payment operation failed, try later")
	}
	// 渠道预下单：拉起参数由渠道适配器生成（mock 返回 mock://pay/{id}，真实渠道返回其拉起参数）
	params, err := uc.providerFor(channel).Prepay(ctx, p)
	if err != nil {
		uc.log.WithContext(ctx).Errorf("prepay via channel %s for payment %d: %v", channel, p.ID, err)
		return nil, "", errors.PaymentFailed("payment channel %s unavailable: %v", channel, err)
	}
	uc.log.WithContext(ctx).Infof("payment created(pending), id=%d order=%d amount=%d channel=%s", p.ID, orderID, amountCent, channel)
	return p, params, nil
}

// MockConfirm 模拟支付渠道回调：mock 渠道支付单由待支付置为成功，成功后经 gRPC 回调
// order-service 回写订单支付状态（回调失败仅记日志，可经查询接口对账补偿）。幂等：已成功直接返回。
func (uc *PaymentUseCase) MockConfirm(ctx context.Context, id int64) (*Payment, error) {
	p, err := uc.repo.FindByID(ctx, id)
	if err != nil {
		return nil, errors.PaymentFailed("payment %d not found", id)
	}
	if p.Channel != ChannelMock {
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
	// CAS：仅当仍是待支付时写入，避免与退款/关闭并发时覆盖状态
	updated, err := uc.repo.UpdateWithStatusCheck(ctx, p, PayStatusPending)
	if err != nil {
		uc.log.WithContext(ctx).Errorf("confirm mock payment %d: %v", id, err)
		return nil, errors.Internal("payment operation failed, try later")
	}
	if !updated {
		// 状态已被并发请求修改：复查后幂等返回或拒绝
		if cur, qerr := uc.repo.FindByID(ctx, id); qerr == nil && cur.Status == PayStatusSuccess {
			uc.log.WithContext(ctx).Infof("payment %d confirmed by concurrent request, mock confirm idempotent", id)
			return cur, nil
		}
		return nil, errors.PaymentFailed("payment %d state changed by concurrent operation", id)
	}
	// 按业务类型路由支付成功回调（弱依赖：失败仅记日志，回调补偿服务会周期性重发）
	// 回调成功（或无回调目标）即标记 callback_confirmed，补偿扫描跳过已确认单
	switch p.BizType {
	case BizTypeDeposit:
		// 押金支付无业务回调：押金状态由支付单本身表达，订单结算后经 ReleaseDeposit 退还
		uc.markCallbackConfirmed(ctx, p.ID)
	case BizTypeRideCard:
		if uc.activity != nil {
			if err := uc.activity.ConfirmCardPaid(ctx, p.OrderID, p.ID); err != nil {
				uc.log.WithContext(ctx).Errorf("grpc confirm card order %d paid (payment %d): %v", p.OrderID, p.ID, err)
			} else {
				uc.log.WithContext(ctx).Infof("card order %d confirmed paid via payment %d", p.OrderID, p.ID)
				uc.markCallbackConfirmed(ctx, p.ID)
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
				uc.markCallbackConfirmed(ctx, p.ID)
			}
		} else {
			// 回调目标未配置：无补偿语义，直接标记避免补偿扫描空转
			uc.markCallbackConfirmed(ctx, p.ID)
		}
	}
	uc.log.WithContext(ctx).Infof("payment %d paid via mock confirm, amount=%d", p.ID, p.AmountCent)
	return p, nil
}

// markCallbackConfirmed 标记回调已确认（失败仅记日志，补偿扫描下一轮重试标记）
func (uc *PaymentUseCase) markCallbackConfirmed(ctx context.Context, paymentID int64) {
	if err := uc.repo.MarkCallbackConfirmed(ctx, paymentID); err != nil {
		uc.log.WithContext(ctx).Warnf("mark callback confirmed for payment %d: %v", paymentID, err)
	}
}

// Query 查询支付单
func (uc *PaymentUseCase) Query(ctx context.Context, id int64) (*Payment, error) {
	p, err := uc.repo.FindByID(ctx, id)
	if err != nil {
		return nil, errors.PaymentFailed("payment %d not found", id)
	}
	return p, nil
}

// ListRefunds 查询支付单退款流水（含部分退款明细）
func (uc *PaymentUseCase) ListRefunds(ctx context.Context, paymentID int64) ([]*Refund, error) {
	return uc.repo.ListRefunds(ctx, paymentID)
}

// Refund 发起退款：支持部分退款（流水可追溯），累计退满置支付单为已退款。
// 幂等防护：ApplyRefund 原子扣减防并发超退；流水先落「处理中」，CAS/渠道结果回写成功或失败。
func (uc *PaymentUseCase) Refund(ctx context.Context, id int64, refundAmountCent int64, reason string) (*Payment, error) {
	if refundAmountCent <= 0 {
		return nil, errors.BadRequest("refund amount must be positive")
	}
	p, err := uc.repo.FindByID(ctx, id)
	if err != nil {
		return nil, errors.PaymentFailed("payment %d not found", id)
	}
	if p.Status != PayStatusSuccess && p.Status != PayStatusRefunded {
		return nil, errors.PaymentFailed("payment %d not paid, cannot refund", id)
	}
	if p.Status == PayStatusRefunded {
		return nil, errors.PaymentFailed("payment %d fully refunded", id)
	}
	if refundAmountCent > p.AmountCent-p.RefundedCent {
		return nil, errors.PaymentFailed("refund exceeds refundable amount (refunded=%d)", p.RefundedCent)
	}
	// 先落流水（处理中），保证退款意图可追溯；后续按执行结果回写状态
	r := &Refund{
		ID:         idgen.Next(),
		PaymentID:  id,
		AmountCent: refundAmountCent,
		Status:     RefundStatusProcessing,
		Reason:     reason,
	}
	if err := uc.repo.SaveRefund(ctx, r); err != nil {
		uc.log.WithContext(ctx).Errorf("save refund record for payment %d: %v", id, err)
		return nil, errors.Internal("payment operation failed, try later")
	}
	// 先渠道执行、后本地记账：渠道拒绝时台账未动，避免已扣台账无法回滚的不一致
	if err := uc.providerFor(p.Channel).ExecuteRefund(ctx, p, r); err != nil {
		_ = uc.repo.UpdateRefundStatus(ctx, r.ID, RefundStatusFailed)
		uc.log.WithContext(ctx).Errorf("execute refund %d on channel %s for payment %d: %v", r.ID, p.Channel, id, err)
		return nil, errors.PaymentFailed("payment %d refund rejected by channel", id)
	}
	// 原子扣减：单条 UPDATE 完成累计校验 + 退满置已退款，并发部分退款不会超退
	applied, err := uc.repo.ApplyRefund(ctx, id, refundAmountCent)
	if err != nil {
		uc.log.WithContext(ctx).Errorf("apply refund for payment %d: %v", id, err)
		_ = uc.repo.UpdateRefundStatus(ctx, r.ID, RefundStatusFailed)
		return nil, errors.Internal("payment operation failed, try later")
	}
	if !applied {
		// 并发竞争失败（已被并发退款占满）：渠道已受理但本地超额，流水记失败待人工对账
		uc.log.WithContext(ctx).Errorf("refund %d for payment %d lost concurrent race after channel accepted, manual reconcile needed", r.ID, id)
		_ = uc.repo.UpdateRefundStatus(ctx, r.ID, RefundStatusFailed)
		return nil, errors.PaymentFailed("payment %d refundable amount exhausted by concurrent operation", id)
	}
	if err := uc.repo.UpdateRefundStatus(ctx, r.ID, RefundStatusSuccess); err != nil {
		// 扣减已生效、流水状态回写失败：记录日志，退款金额以 payments.refunded_cent 为准
		uc.log.WithContext(ctx).Errorf("mark refund %d success for payment %d: %v", r.ID, id, err)
	}
	uc.log.WithContext(ctx).Infof("payment refunded, id=%d amount=%d refunded_total=%d reason=%s", p.ID, refundAmountCent, p.RefundedCent+refundAmountCent, reason)
	// 重新读取返回最新累计
	if cur, qerr := uc.repo.FindByID(ctx, id); qerr == nil {
		return cur, nil
	}
	p.RefundedCent += refundAmountCent
	if p.RefundedCent >= p.AmountCent {
		p.Status = PayStatusRefunded
	}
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
	// CAS：仅当仍是待支付时写入，避免并发关闭/支付成功互踩
	updated, err := uc.repo.UpdateWithStatusCheck(ctx, p, PayStatusPending)
	if err != nil {
		uc.log.WithContext(ctx).Errorf("close payment %d: %v", id, err)
		return nil, errors.Internal("payment operation failed, try later")
	}
	if !updated {
		// 状态已被并发修改：复查后幂等返回或拒绝
		if cur, qerr := uc.repo.FindByID(ctx, id); qerr == nil && cur.Status == PayStatusClosed {
			uc.log.WithContext(ctx).Infof("payment %d closed by concurrent request, close idempotent", id)
			return cur, nil
		}
		return nil, errors.PaymentFailed("payment %d state changed by concurrent operation", id)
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
		uc.log.WithContext(ctx).Errorf("find deposit for user %d: %v", userID, err)
		return nil, errors.Internal("payment operation failed, try later")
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
