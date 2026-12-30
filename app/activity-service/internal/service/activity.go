// Package service 营销服务 gRPC/HTTP 接口实现。
package service

import (
	"context"

	v1 "qingju-bike/api/activity/v1"
	common "qingju-bike/api/common/v1"
	"qingju-bike/app/activity-service/internal/biz"
	pkgauth "qingju-bike/pkg/auth"
)

// ActivityService 营销服务实现
type ActivityService struct {
	v1.UnimplementedActivityServiceServer

	uc     *biz.ActivityUseCase
	rideUC *biz.RideCardUseCase
}

// NewActivityService 构造营销服务
func NewActivityService(uc *biz.ActivityUseCase, rideUC *biz.RideCardUseCase) *ActivityService {
	return &ActivityService{uc: uc, rideUC: rideUC}
}

func toCouponPB(c *biz.Coupon) *v1.Coupon {
	return &v1.Coupon{
		CouponId:      c.ID,
		Title:         c.Title,
		AmountCent:    c.AmountCent,
		ThresholdCent: c.ThresholdCent,
		ValidDays:     c.ValidDays,
		Stock:         c.Stock,
		CreatedAt:     c.CreatedAt.Unix(),
	}
}

func toUserCouponPB(uc *biz.UserCoupon) *v1.UserCoupon {
	return &v1.UserCoupon{
		UserCouponId: uc.ID,
		CouponId:     uc.CouponID,
		UserId:       uc.UserID,
		Status:       uc.Status,
		ExpireAt:     uc.ExpireAt.Unix(),
	}
}

// CreateCoupon 创建优惠券（运营侧，仅 admin；防任意用户无限发券）
func (s *ActivityService) CreateCoupon(ctx context.Context, req *v1.CreateCouponRequest) (*v1.Coupon, error) {
	if !pkgauth.IsAdmin(ctx) {
		return nil, pkgauth.PermissionDeniedErr()
	}
	c, err := s.uc.CreateCoupon(ctx, req.Title, req.AmountCent, req.ThresholdCent, req.ValidDays, req.Stock)
	if err != nil {
		return nil, err
	}
	return toCouponPB(c), nil
}

// ListCoupons 优惠券列表
func (s *ActivityService) ListCoupons(ctx context.Context, req *v1.ListCouponsRequest) (*v1.ListCouponsReply, error) {
	pageNum, pageSize := int32(1), int32(20)
	if req.Page != nil {
		if req.Page.PageNum > 0 {
			pageNum = req.Page.PageNum
		}
		if req.Page.PageSize > 0 {
			pageSize = req.Page.PageSize
		}
	}
	coupons, total, err := s.uc.ListCoupons(ctx, int(pageNum), int(pageSize))
	if err != nil {
		return nil, err
	}
	list := make([]*v1.Coupon, 0, len(coupons))
	for _, c := range coupons {
		list = append(list, toCouponPB(c))
	}
	return &v1.ListCouponsReply{
		Coupons: list,
		Page:    &common.PageResponse{Total: total, PageNum: pageNum, PageSize: pageSize},
	}, nil
}

// ClaimCoupon 领取优惠券
func (s *ActivityService) ClaimCoupon(ctx context.Context, req *v1.ClaimCouponRequest) (*v1.UserCoupon, error) {
	uc, err := s.uc.ClaimCoupon(ctx, req.CouponId, req.UserId)
	if err != nil {
		return nil, err
	}
	return toUserCouponPB(uc), nil
}

// ListUserCoupons 用户持有优惠券
func (s *ActivityService) ListUserCoupons(ctx context.Context, req *v1.ListUserCouponsRequest) (*v1.ListUserCouponsReply, error) {
	pageNum, pageSize := int32(1), int32(20)
	if req.Page != nil {
		if req.Page.PageNum > 0 {
			pageNum = req.Page.PageNum
		}
		if req.Page.PageSize > 0 {
			pageSize = req.Page.PageSize
		}
	}
	coupons, total, err := s.uc.ListUserCoupons(ctx, req.UserId, int(pageNum), int(pageSize))
	if err != nil {
		return nil, err
	}
	list := make([]*v1.UserCoupon, 0, len(coupons))
	for _, c := range coupons {
		list = append(list, toUserCouponPB(c))
	}
	return &v1.ListUserCouponsReply{
		Coupons: list,
		Page:    &common.PageResponse{Total: total, PageNum: pageNum, PageSize: pageSize},
	}, nil
}

// UseCoupon 核销优惠券（order-service 结算经 gRPC 调用）
func (s *ActivityService) UseCoupon(ctx context.Context, req *v1.UseCouponRequest) (*v1.UseCouponReply, error) {
	ucn, coupon, err := s.uc.UseCoupon(ctx, req.UserCouponId, req.UserId, req.OrderAmountCent)
	if err != nil {
		return nil, err
	}
	return &v1.UseCouponReply{
		UserCoupon: toUserCouponPB(ucn),
		Coupon:     toCouponPB(coupon),
	}, nil
}

func toRideCardProductPB(p *biz.RideCardProduct) *v1.RideCardProduct {
	return &v1.RideCardProduct{
		ProductId:           p.ID,
		Code:                p.Code,
		Title:               p.Title,
		PriceCent:           p.PriceCent,
		OriginalPriceCent:   p.OriginalPriceCent,
		ValidDays:           p.ValidDays,
		RideCount:           p.RideCount,
		FreeMinutes:         p.FreeMinutes,
		OvertimeDiscountPct: p.OvertimeDiscountPct,
		Description:         p.Description,
		Tag:                 p.Tag,
		Status:              p.Status,
	}
}

func toUserRideCardPB(c *biz.UserRideCard) *v1.UserRideCard {
	title := ""
	if c.Product != nil {
		title = c.Product.Title
	}
	return &v1.UserRideCard{
		UserRideCardId: c.ID,
		ProductId:      c.ProductID,
		Title:          title,
		Status:         c.Status,
		RideCount:      c.RideCount,
		RemainCount:    c.RemainCount,
		StartAt:        c.StartAt.Unix(),
		ExpireAt:       c.ExpireAt.Unix(),
	}
}

// ListRideCardProducts 骑行卡套餐售卖列表
func (s *ActivityService) ListRideCardProducts(ctx context.Context, req *v1.ListRideCardProductsRequest) (*v1.ListRideCardProductsReply, error) {
	products, err := s.rideUC.ListProducts(ctx)
	if err != nil {
		return nil, err
	}
	list := make([]*v1.RideCardProduct, 0, len(products))
	for _, p := range products {
		list = append(list, toRideCardProductPB(p))
	}
	return &v1.ListRideCardProductsReply{Products: list}, nil
}

// PurchaseRideCard 购买骑行卡（建购卡单+支付单；用户 ID 优先取 JWT，兼容请求体传入）
func (s *ActivityService) PurchaseRideCard(ctx context.Context, req *v1.PurchaseRideCardRequest) (*v1.PurchaseRideCardReply, error) {
	userID := pkgauth.UserID(ctx)
	if userID == 0 {
		userID = req.UserId
	}
	co, err := s.rideUC.Purchase(ctx, userID, req.ProductId)
	if err != nil {
		return nil, err
	}
	return &v1.PurchaseRideCardReply{
		CardOrderId: co.ID,
		PaymentId:   co.PaymentID,
		AmountCent:  co.AmountCent,
	}, nil
}

// ListUserRideCards 用户持有的骑行卡
func (s *ActivityService) ListUserRideCards(ctx context.Context, req *v1.ListUserRideCardsRequest) (*v1.ListUserRideCardsReply, error) {
	userID := pkgauth.UserID(ctx)
	if userID == 0 {
		userID = req.UserId
	}
	cards, err := s.rideUC.ListUserCards(ctx, userID)
	if err != nil {
		return nil, err
	}
	list := make([]*v1.UserRideCard, 0, len(cards))
	for _, c := range cards {
		list = append(list, toUserRideCardPB(c))
	}
	return &v1.ListUserRideCardsReply{Cards: list}, nil
}

// ConfirmCardPaid 购卡支付成功回调（payment-service 经 gRPC 调用，幂等激活）
func (s *ActivityService) ConfirmCardPaid(ctx context.Context, req *v1.ConfirmCardPaidRequest) (*v1.ConfirmCardPaidReply, error) {
	activated, err := s.rideUC.ConfirmPaid(ctx, req.CardOrderId, req.PaymentId)
	if err != nil {
		return nil, err
	}
	return &v1.ConfirmCardPaidReply{Activated: activated}, nil
}

// ApplyRideCardBenefit 结算时应用骑行卡权益（order-service 经 gRPC 调用）
func (s *ActivityService) ApplyRideCardBenefit(ctx context.Context, req *v1.ApplyRideCardBenefitRequest) (*v1.ApplyRideCardBenefitReply, error) {
	benefit, err := s.rideUC.ApplyBenefit(ctx, req.UserId, req.OrderId, req.Minutes, req.FeeCent, buildFeeAt(req))
	if err != nil {
		return nil, err
	}
	return &v1.ApplyRideCardBenefitReply{
		Applied:        benefit.Applied,
		UserRideCardId: benefit.UserRideCardID,
		CardTitle:      benefit.CardTitle,
		DiscountCent:   benefit.DiscountCent,
	}, nil
}

// buildFeeAt 由请求构造计费函数：优先用订单档位计费参数（activity 按卡 free_minutes
// 自行计算免费节点费用），缺省回落到旧版调用方传入的 fee_free_cent（全档恒定）。
func buildFeeAt(req *v1.ApplyRideCardBenefitRequest) func(int64) int64 {
	if p := req.FeeParams; p != nil && p.BaseDurationMinutes > 0 && p.UnitDurationMinutes > 0 {
		baseMinutes, unitMinutes := int64(p.BaseDurationMinutes), int64(p.UnitDurationMinutes)
		return func(m int64) int64 {
			if m <= baseMinutes {
				return p.BaseFeeCent
			}
			extra := m - baseMinutes
			units := (extra + unitMinutes - 1) / unitMinutes
			fee := p.BaseFeeCent + units*p.UnitFeeCent
			if fee > p.CapCent {
				fee = p.CapCent
			}
			return fee
		}
	}
	return func(int64) int64 { return req.FeeFreeCent }
}

// CreateRideCardProduct 创建骑行卡套餐（运营管理，仅 admin）
func (s *ActivityService) CreateRideCardProduct(ctx context.Context, req *v1.CreateRideCardProductRequest) (*v1.RideCardProduct, error) {
	if !pkgauth.IsAdmin(ctx) {
		return nil, pkgauth.PermissionDeniedErr()
	}
	p, err := s.rideUC.CreateProduct(ctx, &biz.RideCardProduct{
		Code:                req.Code,
		Title:               req.Title,
		PriceCent:           req.PriceCent,
		OriginalPriceCent:   req.OriginalPriceCent,
		ValidDays:           req.ValidDays,
		RideCount:           req.RideCount,
		FreeMinutes:         req.FreeMinutes,
		OvertimeDiscountPct: req.OvertimeDiscountPct,
		Description:         req.Description,
		Tag:                 req.Tag,
	})
	if err != nil {
		return nil, err
	}
	return toRideCardProductPB(p), nil
}

// SetRideCardProductStatus 套餐上/下架（运营管理，仅 admin）
func (s *ActivityService) SetRideCardProductStatus(ctx context.Context, req *v1.SetRideCardProductStatusRequest) (*v1.RideCardProduct, error) {
	if !pkgauth.IsAdmin(ctx) {
		return nil, pkgauth.PermissionDeniedErr()
	}
	p, err := s.rideUC.SetProductStatus(ctx, req.ProductId, req.Status)
	if err != nil {
		return nil, err
	}
	return toRideCardProductPB(p), nil
}
