// Package service 支付服务 gRPC/HTTP 接口实现。
package service

import (
	"context"

	v1 "qingju-bike/api/payment/v1"
	"qingju-bike/app/payment-service/internal/biz"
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

// CreatePayment 创建支付单
func (s *PaymentService) CreatePayment(ctx context.Context, req *v1.CreatePaymentRequest) (*v1.CreatePaymentReply, error) {
	p, params, err := s.uc.Create(ctx, req.OrderId, req.UserId, req.Channel, req.BizType, req.AmountCent)
	if err != nil {
		return nil, err
	}
	return &v1.CreatePaymentReply{
		PaymentId: p.ID,
		PayParams: params,
	}, nil
}

// QueryPayment 查询支付状态
func (s *PaymentService) QueryPayment(ctx context.Context, req *v1.QueryPaymentRequest) (*v1.Payment, error) {
	p, err := s.uc.Query(ctx, req.PaymentId)
	if err != nil {
		return nil, err
	}
	return toPaymentPB(p), nil
}

// Refund 退款
func (s *PaymentService) Refund(ctx context.Context, req *v1.RefundRequest) (*v1.Payment, error) {
	p, err := s.uc.Refund(ctx, req.PaymentId, req.RefundAmountCent, req.Reason)
	if err != nil {
		return nil, err
	}
	return toPaymentPB(p), nil
}

// MockConfirmPayment 模拟渠道回调：mock 支付单置为已支付并回调订单服务
func (s *PaymentService) MockConfirmPayment(ctx context.Context, req *v1.MockConfirmPaymentRequest) (*v1.Payment, error) {
	p, err := s.uc.MockConfirm(ctx, req.PaymentId)
	if err != nil {
		return nil, err
	}
	return toPaymentPB(p), nil
}

// ClosePayment 关闭待支付支付单（业务侧放弃支付）
func (s *PaymentService) ClosePayment(ctx context.Context, req *v1.ClosePaymentRequest) (*v1.Payment, error) {
	p, err := s.uc.Close(ctx, req.PaymentId, req.Reason)
	if err != nil {
		return nil, err
	}
	return toPaymentPB(p), nil
}
