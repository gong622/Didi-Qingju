// Package service 支付服务 gRPC/HTTP 接口实现。
package service

import (
	"context"

	v1 "qingju-bike/api/payment/v1"
	"qingju-bike/app/payment-service/internal/biz"
	pkgauth "qingju-bike/pkg/auth"
	pkgerrors "qingju-bike/pkg/errors"
)

// 押金状态常量（DepositStatus.status 取值）
const (
	DepositStatusNone = "NONE" // 未缴押金
	DepositStatusHeld = "HELD" // 押金已缴（在存）
)

// PaymentService 支付服务实现
type PaymentService struct {
	v1.UnimplementedPaymentServiceServer

	uc *biz.PaymentUseCase
}

// NewPaymentService 构造支付服务
func NewPaymentService(uc *biz.PaymentUseCase) *PaymentService {
	return &PaymentService{uc: uc}
}

func toPaymentPB(p *biz.Payment) *v1.Payment {
	return &v1.Payment{
		PaymentId:     p.ID,
		OrderId:       p.OrderID,
		UserId:        p.UserID,
		Channel:       p.Channel,
		AmountCent:    p.AmountCent,
		Status:        p.Status,
		TransactionId: p.TransactionID,
		BizType:       p.BizType,
		CreatedAt:     p.CreatedAt.Unix(),
		PaidAt:        p.PaidAt.Unix(),
	}
}

func toRefundPB(r *biz.Refund) *v1.RefundRecord {
	return &v1.RefundRecord{
		RefundId:   r.ID,
		PaymentId:  r.PaymentID,
		AmountCent: r.AmountCent,
		Status:     r.Status,
		Reason:     r.Reason,
		CreatedAt:  r.CreatedAt.Unix(),
	}
}

// requireInternalOrAdmin 管理端修改类操作仅允许内网 gRPC 调用或管理员。
func requireInternalOrAdmin(ctx context.Context) error {
	if pkgauth.InternalGRPCCall(ctx) || pkgauth.IsAdmin(ctx) {
		return nil
	}
	return pkgauth.PermissionDeniedErr()
}

// requirePaymentOwner 校验外部 HTTP 请求的支付单归属；管理员与内网 gRPC 放行。
// 非属主统一返回 404，避免泄露他人支付单存在性。
func (s *PaymentService) requirePaymentOwner(ctx context.Context, paymentID int64) error {
	if pkgauth.InternalGRPCCall(ctx) || pkgauth.IsAdmin(ctx) {
		return nil
	}
	uid := pkgauth.UserID(ctx)
	if uid <= 0 {
		return pkgauth.PermissionDeniedErr()
	}
	p, err := s.uc.Query(ctx, paymentID)
	if err != nil || p.UserID != uid {
		return pkgerrors.NotFound("payment %d not found", paymentID)
	}
	return nil
}

// httpUserID 返回 HTTP 请求强制绑定的登录用户 ID；内网调用返回 0（由调用方显式传参）。
func httpUserID(ctx context.Context) int64 {
	if pkgauth.InternalGRPCCall(ctx) {
		return 0
	}
	return pkgauth.UserID(ctx)
}

// ListRefunds 查询支付单退款流水（含部分退款明细与累计退款金额）
func (s *PaymentService) ListRefunds(ctx context.Context, req *v1.ListRefundsRequest) (*v1.ListRefundsReply, error) {
	if err := s.requirePaymentOwner(ctx, req.PaymentId); err != nil {
		return nil, err
	}
	refunds, err := s.uc.ListRefunds(ctx, req.PaymentId)
	if err != nil {
		return nil, err
	}
	total := int64(0)
	list := make([]*v1.RefundRecord, 0, len(refunds))
	for _, r := range refunds {
		if r.Status == biz.RefundStatusSuccess {
			total += r.AmountCent
		}
		list = append(list, toRefundPB(r))
	}
	return &v1.ListRefundsReply{Refunds: list, RefundedTotalCent: total}, nil
}

// CreatePayment 创建支付单；HTTP 普通用户仅可创建固定金额押金单，
// 车费/购卡支付单须由 order/activity 服务经内网 gRPC 按真实计费金额创建。
func (s *PaymentService) CreatePayment(ctx context.Context, req *v1.CreatePaymentRequest) (*v1.CreatePaymentReply, error) {
	if uid := httpUserID(ctx); uid > 0 {
		// HTTP 路径以 JWT 主体为唯一属主，忽略请求中伪造的 user_id
		req.UserId = uid
		if !pkgauth.IsAdmin(ctx) {
			if req.BizType != biz.BizTypeDeposit || req.AmountCent != biz.DepositAmountCent {
				return nil, pkgauth.PermissionDeniedErr()
			}
		}
	}
	p, params, err := s.uc.Create(ctx, req.OrderId, req.UserId, req.Channel, req.BizType, req.AmountCent)
	if err != nil {
		return nil, err
	}
	return &v1.CreatePaymentReply{
		PaymentId: p.ID,
		PayParams: params,
	}, nil
}

// QueryPayment 查询支付状态（非属主不可查询他人支付单）
func (s *PaymentService) QueryPayment(ctx context.Context, req *v1.QueryPaymentRequest) (*v1.Payment, error) {
	if err := s.requirePaymentOwner(ctx, req.PaymentId); err != nil {
		return nil, err
	}
	p, err := s.uc.Query(ctx, req.PaymentId)
	if err != nil {
		return nil, err
	}
	return toPaymentPB(p), nil
}

// Refund 退款（仅管理员或内网 gRPC 调用）
func (s *PaymentService) Refund(ctx context.Context, req *v1.RefundRequest) (*v1.Payment, error) {
	if err := requireInternalOrAdmin(ctx); err != nil {
		return nil, err
	}
	p, err := s.uc.Refund(ctx, req.PaymentId, req.RefundAmountCent, req.Reason)
	if err != nil {
		return nil, err
	}
	return toPaymentPB(p), nil
}

// MockConfirmPayment 模拟渠道回调：mock 支付单置为已支付并回调订单服务（属主本人或管理员）
func (s *PaymentService) MockConfirmPayment(ctx context.Context, req *v1.MockConfirmPaymentRequest) (*v1.Payment, error) {
	if err := s.requirePaymentOwner(ctx, req.PaymentId); err != nil {
		return nil, err
	}
	p, err := s.uc.MockConfirm(ctx, req.PaymentId)
	if err != nil {
		return nil, err
	}
	return toPaymentPB(p), nil
}

// ClosePayment 关闭待支付支付单（仅管理员或内网 gRPC 调用）
func (s *PaymentService) ClosePayment(ctx context.Context, req *v1.ClosePaymentRequest) (*v1.Payment, error) {
	if err := requireInternalOrAdmin(ctx); err != nil {
		return nil, err
	}
	p, err := s.uc.Close(ctx, req.PaymentId, req.Reason)
	if err != nil {
		return nil, err
	}
	return toPaymentPB(p), nil
}

// QueryDeposit 查询用户押金状态（HTTP 强制取自 JWT，内网 gRPC 可显式传 user_id）
func (s *PaymentService) QueryDeposit(ctx context.Context, req *v1.QueryDepositRequest) (*v1.DepositStatus, error) {
	userID := req.UserId
	if uid := httpUserID(ctx); uid > 0 {
		userID = uid
	}
	p, err := s.uc.QueryDeposit(ctx, userID)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return &v1.DepositStatus{Status: DepositStatusNone}, nil
	}
	return &v1.DepositStatus{
		Status:     DepositStatusHeld,
		PaymentId:  p.ID,
		AmountCent: p.AmountCent,
	}, nil
}

// ReleaseDeposit 退还押金（仅管理员或内网 gRPC 调用，幂等）
func (s *PaymentService) ReleaseDeposit(ctx context.Context, req *v1.ReleaseDepositRequest) (*v1.DepositStatus, error) {
	if err := requireInternalOrAdmin(ctx); err != nil {
		return nil, err
	}
	p, err := s.uc.ReleaseDeposit(ctx, req.UserId, req.Reason)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return &v1.DepositStatus{Status: DepositStatusNone}, nil
	}
	return &v1.DepositStatus{Status: DepositStatusNone, PaymentId: p.ID, AmountCent: p.AmountCent}, nil
}
