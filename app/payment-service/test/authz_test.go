// Package test payment-service service 层鉴权与归属校验单元测试。
package test

import (
	"context"
	"testing"

	kratoserr "github.com/go-kratos/kratos/v2/errors"
	"github.com/go-kratos/kratos/v2/transport"

	v1 "qingju-bike/api/payment/v1"
	"qingju-bike/app/payment-service/internal/biz"
	"qingju-bike/app/payment-service/internal/service"
	pkgauth "qingju-bike/pkg/auth"
	pkgerrors "qingju-bike/pkg/errors"
)

type fakeGRPCTransport struct{ transport.Transporter }

func (fakeGRPCTransport) Kind() transport.Kind { return transport.KindGRPC }

func internalGRPCContext() context.Context {
	return transport.NewServerContext(context.Background(), fakeGRPCTransport{})
}

func newAuthzFixture() (*service.PaymentService, *memoryPaymentRepo, *biz.PaymentUseCase) {
	repo := newMemoryPaymentRepo()
	uc := biz.NewPaymentUseCase(repo, nil, nil, newTestLogger())
	return service.NewPaymentService(uc), repo, uc
}

func TestCreatePaymentForcesJWTUserAndDepositAmount(t *testing.T) {
	svc, _, _ := newAuthzFixture()
	ctx := context.Background()
	userCtx := pkgauth.WithTestUser(ctx, 7, pkgauth.RoleUser)

	// 普通用户 HTTP 不可自建车费支付单（金额由订单服务按真实计费创建）
	if _, err := svc.CreatePayment(userCtx, &v1.CreatePaymentRequest{
		OrderId: 100, UserId: 8, Channel: "mock", AmountCent: 300, BizType: biz.BizTypeOrder,
	}); err == nil {
		t.Fatal("non-admin HTTP order payment creation should be denied")
	}
	// 押金金额不可由 HTTP 客户端自定义
	if _, err := svc.CreatePayment(userCtx, &v1.CreatePaymentRequest{
		UserId: 7, Channel: "mock", AmountCent: 1, BizType: biz.BizTypeDeposit,
	}); err == nil {
		t.Fatal("HTTP deposit payment with arbitrary amount should be rejected")
	}
	// 伪造 user_id=8 建押金单，实际属主应为 JWT 主体 7
	reply, err := svc.CreatePayment(userCtx, &v1.CreatePaymentRequest{
		UserId: 8, Channel: "mock", AmountCent: biz.DepositAmountCent, BizType: biz.BizTypeDeposit,
	})
	if err != nil {
		t.Fatalf("create deposit payment: %v", err)
	}
	p, err := svc.QueryPayment(userCtx, &v1.QueryPaymentRequest{PaymentId: reply.PaymentId})
	if err != nil {
		t.Fatalf("query own payment: %v", err)
	}
	if p.UserId != 7 {
		t.Fatalf("payment user_id = %d, want 7 (JWT subject)", p.UserId)
	}
}

func TestPaymentOwnershipForHTTPRequests(t *testing.T) {
	svc, _, uc := newAuthzFixture()
	p, _, err := uc.Create(context.Background(), 100, 7, "mock", biz.BizTypeOrder, 300)
	if err != nil {
		t.Fatalf("create payment: %v", err)
	}
	owner := pkgauth.WithTestUser(context.Background(), 7, pkgauth.RoleUser)
	other := pkgauth.WithTestUser(context.Background(), 8, pkgauth.RoleUser)
	admin := pkgauth.WithTestUser(context.Background(), 1, pkgauth.RoleAdmin)

	// 非属主查询/退款确认/列退款流水 → 404，不泄露存在性
	if _, err := svc.QueryPayment(other, &v1.QueryPaymentRequest{PaymentId: p.ID}); kratoserr.FromError(err).Code != pkgerrors.CodeNotFound {
		t.Fatalf("non-owner query payment code = %d, want %d", kratoserr.FromError(err).Code, pkgerrors.CodeNotFound)
	}
	if _, err := svc.MockConfirmPayment(other, &v1.MockConfirmPaymentRequest{PaymentId: p.ID}); err == nil {
		t.Fatal("non-owner mock confirm should be denied")
	}
	if _, err := svc.ListRefunds(other, &v1.ListRefundsRequest{PaymentId: p.ID}); err == nil {
		t.Fatal("non-owner list refunds should be denied")
	}
	// 属主与管理员可查询
	if _, err := svc.QueryPayment(owner, &v1.QueryPaymentRequest{PaymentId: p.ID}); err != nil {
		t.Fatalf("owner query should pass: %v", err)
	}
	if _, err := svc.QueryPayment(admin, &v1.QueryPaymentRequest{PaymentId: p.ID}); err != nil {
		t.Fatalf("admin query should pass: %v", err)
	}
	// 属主可确认自己的 mock 支付单
	if _, err := svc.MockConfirmPayment(owner, &v1.MockConfirmPaymentRequest{PaymentId: p.ID}); err != nil {
		t.Fatalf("owner mock confirm should pass: %v", err)
	}
}

func TestPaymentAdminOnlyMutations(t *testing.T) {
	svc, _, uc := newAuthzFixture()
	p, _, err := uc.Create(context.Background(), 100, 7, "mock", biz.BizTypeOrder, 300)
	if err != nil {
		t.Fatalf("create payment: %v", err)
	}
	user := pkgauth.WithTestUser(context.Background(), 7, pkgauth.RoleUser)
	admin := pkgauth.WithTestUser(context.Background(), 1, pkgauth.RoleAdmin)

	if _, err := svc.Refund(user, &v1.RefundRequest{PaymentId: p.ID, RefundAmountCent: 100}); err == nil {
		t.Fatal("non-admin refund should be denied")
	}
	if _, err := svc.ClosePayment(user, &v1.ClosePaymentRequest{PaymentId: p.ID}); err == nil {
		t.Fatal("non-admin close should be denied")
	}
	if _, err := svc.ReleaseDeposit(user, &v1.ReleaseDepositRequest{UserId: 7}); err == nil {
		t.Fatal("non-admin release deposit should be denied")
	}
	if _, err := svc.ClosePayment(admin, &v1.ClosePaymentRequest{PaymentId: p.ID}); err != nil {
		t.Fatalf("admin close should pass: %v", err)
	}
}

func TestInternalGRPCKeepsExplicitUserSemantics(t *testing.T) {
	svc, _, _ := newAuthzFixture()
	ctx := internalGRPCContext()

	// 内网调用可显式指定 user_id 且押金金额不强制限定，不受 JWT 主体约束
	reply, err := svc.CreatePayment(ctx, &v1.CreatePaymentRequest{
		OrderId: 100, UserId: 42, Channel: "mock", AmountCent: 300, BizType: biz.BizTypeOrder,
	})
	if err != nil {
		t.Fatalf("internal create payment: %v", err)
	}
	if _, err := svc.QueryPayment(ctx, &v1.QueryPaymentRequest{PaymentId: reply.PaymentId}); err != nil {
		t.Fatalf("internal query payment: %v", err)
	}
	if _, err := svc.ClosePayment(ctx, &v1.ClosePaymentRequest{PaymentId: reply.PaymentId}); err != nil {
		t.Fatalf("internal close payment: %v", err)
	}
}
