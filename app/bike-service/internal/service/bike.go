// Package service 车辆服务 gRPC/HTTP 接口实现。
package service

import (
	"context"

	v1 "qingju-bike/api/bike/v1"
	common "qingju-bike/api/common/v1"
	"qingju-bike/app/bike-service/internal/biz"
)

// BikeService 车辆服务实现
type BikeService struct {
	v1.UnimplementedBikeServiceServer

	uc *biz.BikeUseCase
}

// NewBikeService 构造车辆服务
func NewBikeService(uc *biz.BikeUseCase) *BikeService {
	return &BikeService{uc: uc}
}

func toBikePB(b *biz.Bike) *v1.Bike {
	return &v1.Bike{
		BikeId:    b.ID,
		BikeNo:    b.BikeNo,
		Status:    b.Status,
		Battery:   b.Battery,
		Latitude:  b.Latitude,
		Longitude: b.Longitude,
		UpdatedAt: b.UpdatedAt.Unix(),
	}
}

// ScanBike 扫码
func (s *BikeService) ScanBike(ctx context.Context, req *v1.ScanBikeRequest) (*v1.Bike, error) {
	b, err := s.uc.Scan(ctx, req.BikeNo)
	if err != nil {
		return nil, err
	}
	return toBikePB(b), nil
}

// GetBike 详情
func (s *BikeService) GetBike(ctx context.Context, req *v1.GetBikeRequest) (*v1.Bike, error) {
	b, err := s.uc.Scan(ctx, req.BikeNo)
	if err != nil {
		return nil, err
	}
	return toBikePB(b), nil
}

// ReportBikeStatus 状态上报
func (s *BikeService) ReportBikeStatus(ctx context.Context, req *v1.ReportBikeStatusRequest) (*common.Empty, error) {
	if err := s.uc.ReportStatus(ctx, req.BikeNo, req.Status, req.Latitude, req.Longitude); err != nil {
		return nil, err
	}
	return &common.Empty{}, nil
}

// GetNearbyBikes 附近车辆
func (s *BikeService) GetNearbyBikes(ctx context.Context, req *v1.GetNearbyBikesRequest) (*v1.GetNearbyBikesReply, error) {
	nearby, err := s.uc.Nearby(ctx, req.Latitude, req.Longitude, req.RadiusKm, int(req.Limit))
	if err != nil {
		return nil, err
	}
	bikes := make([]*v1.NearbyBike, 0, len(nearby))
	for _, n := range nearby {
		bikes = append(bikes, &v1.NearbyBike{
			BikeNo:     n.BikeNo,
			DistanceKm: n.DistanceKm,
			Latitude:   n.Latitude,
			Longitude:  n.Longitude,
		})
	}
	return &v1.GetNearbyBikesReply{Bikes: bikes}, nil
}
