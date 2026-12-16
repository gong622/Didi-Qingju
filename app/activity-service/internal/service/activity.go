// Package service 营销服务 gRPC/HTTP 接口实现。
package service

import (
	"context"

	v1 "qingju-bike/api/activity/v1"
	common "qingju-bike/api/common/v1"
	"qingju-bike/app/activity-service/internal/biz"
)

// ActivityService 营销服务实现
type ActivityService struct {
	v1.UnimplementedActivityServiceServer

	uc *biz.ActivityUseCase
}

// NewActivityService 构造营销服务
func NewActivityService(uc *biz.ActivityUseCase) *ActivityService {
	return &ActivityService{uc: uc}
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

// CreateCoupon 创建优惠券
func (s *ActivityService) CreateCoupon(ctx context.Context, req *v1.CreateCouponRequest) (*v1.Coupon, error) {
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
