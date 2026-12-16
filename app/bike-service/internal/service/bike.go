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

	uc   *biz.BikeUseCase
	opUC *biz.OperationUseCase
}

// NewBikeService 构造车辆服务
func NewBikeService(uc *biz.BikeUseCase, opUC *biz.OperationUseCase) *BikeService {
	return &BikeService{uc: uc, opUC: opUC}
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

// ListOperationFences 运营区围栏列表
func (s *BikeService) ListOperationFences(ctx context.Context, req *v1.ListOperationFencesRequest) (*v1.ListOperationFencesReply, error) {
	fences, err := s.opUC.ListFences(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*v1.OperationFence, 0, len(fences))
	for _, f := range fences {
		out = append(out, &v1.OperationFence{
			Id:              f.ID,
			Name:            f.Name,
			FenceType:       f.FenceType,
			CenterLatitude:  f.CenterLat,
			CenterLongitude: f.CenterLng,
			RadiusM:         f.RadiusM,
			MinLatitude:     f.MinLat,
			MinLongitude:    f.MinLng,
			MaxLatitude:     f.MaxLat,
			MaxLongitude:    f.MaxLng,
			Status:          f.Status,
		})
	}
	return &v1.ListOperationFencesReply{Fences: out}, nil
}

// ListParkPoints 还车点列表
func (s *BikeService) ListParkPoints(ctx context.Context, req *v1.ListParkPointsRequest) (*v1.ListParkPointsReply, error) {
	points, err := s.opUC.ListParkPoints(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*v1.ParkPoint, 0, len(points))
	for _, p := range points {
		out = append(out, &v1.ParkPoint{
			Id:        p.ID,
			Name:      p.Name,
			Latitude:  p.Latitude,
			Longitude: p.Longitude,
			RadiusM:   p.RadiusM,
			Status:    p.Status,
		})
	}
	return &v1.ListParkPointsReply{Points: out}, nil
}

// ValidateLocation 位置校验
func (s *BikeService) ValidateLocation(ctx context.Context, req *v1.ValidateLocationRequest) (*v1.ValidateLocationReply, error) {
	check, err := s.opUC.ValidateLocation(ctx, req.Latitude, req.Longitude)
	if err != nil {
		return nil, err
	}
	return &v1.ValidateLocationReply{
		InArea:           check.InArea,
		Parkable:         check.Parkable,
		NearestPointName: check.NearestName,
		NearestDistM:     check.NearestDistM,
	}, nil
}
