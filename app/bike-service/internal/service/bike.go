// Package service 车辆服务 gRPC/HTTP 接口实现。
package service

import (
	"context"

	v1 "qingju-bike/api/bike/v1"
	common "qingju-bike/api/common/v1"
	"qingju-bike/app/bike-service/internal/biz"
	"qingju-bike/pkg/auth"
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

// ReportBikeStatus 状态上报（仅管理员或内网 gRPC，禁止普通用户改车辆状态）
func (s *BikeService) ReportBikeStatus(ctx context.Context, req *v1.ReportBikeStatusRequest) (*common.Empty, error) {
	if !auth.InternalGRPCCall(ctx) && !auth.IsAdmin(ctx) {
		return nil, auth.PermissionDeniedErr()
	}
	if err := s.uc.ReportStatus(ctx, req.BikeNo, req.Status, req.Latitude, req.Longitude); err != nil {
		return nil, err
	}
	return &common.Empty{}, nil
}

// TryLockBike 原子抢占车辆状态（仅内网 gRPC，供 order-service 开锁防双开）
func (s *BikeService) TryLockBike(ctx context.Context, req *v1.TryLockBikeRequest) (*v1.TryLockBikeReply, error) {
	if !auth.InternalGRPCCall(ctx) {
		return nil, auth.PermissionDeniedErr()
	}
	locked, status, err := s.uc.TryLock(ctx, req.BikeNo, req.FromStatus, req.ToStatus)
	if err != nil {
		return nil, err
	}
	return &v1.TryLockBikeReply{Locked: locked, CurrentStatus: status}, nil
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

// CreateFence 新建围栏（admin）
func (s *BikeService) CreateFence(ctx context.Context, req *v1.CreateFenceRequest) (*v1.OperationFence, error) {
	f, err := s.opUC.CreateFence(ctx, &biz.OperationFence{
		Name:      req.Name,
		FenceType: req.FenceType,
		CenterLat: req.CenterLatitude,
		CenterLng: req.CenterLongitude,
		RadiusM:   req.RadiusM,
		MinLat:    req.MinLatitude,
		MinLng:    req.MinLongitude,
		MaxLat:    req.MaxLatitude,
		MaxLng:    req.MaxLongitude,
	})
	if err != nil {
		return nil, err
	}
	return toFencePB(f), nil
}

// UpdateFence 更新围栏（admin）
func (s *BikeService) UpdateFence(ctx context.Context, req *v1.UpdateFenceRequest) (*v1.OperationFence, error) {
	f, err := s.opUC.UpdateFence(ctx, &biz.OperationFence{
		ID:        req.Id,
		Name:      req.Name,
		FenceType: req.FenceType,
		CenterLat: req.CenterLatitude,
		CenterLng: req.CenterLongitude,
		RadiusM:   req.RadiusM,
		MinLat:    req.MinLatitude,
		MinLng:    req.MinLongitude,
		MaxLat:    req.MaxLatitude,
		MaxLng:    req.MaxLongitude,
		Status:    req.Status,
	})
	if err != nil {
		return nil, err
	}
	return toFencePB(f), nil
}

// DeleteFence 删除围栏（admin）
func (s *BikeService) DeleteFence(ctx context.Context, req *v1.DeleteFenceRequest) (*common.Empty, error) {
	if err := s.opUC.DeleteFence(ctx, req.Id); err != nil {
		return nil, err
	}
	return &common.Empty{}, nil
}

// CreateParkPoint 新建还车点（admin）
func (s *BikeService) CreateParkPoint(ctx context.Context, req *v1.CreateParkPointRequest) (*v1.ParkPoint, error) {
	p, err := s.opUC.CreateParkPoint(ctx, &biz.ParkPoint{
		Name:      req.Name,
		Latitude:  req.Latitude,
		Longitude: req.Longitude,
		RadiusM:   req.RadiusM,
	})
	if err != nil {
		return nil, err
	}
	return toParkPointPB(p), nil
}

// UpdateParkPoint 更新还车点（admin）
func (s *BikeService) UpdateParkPoint(ctx context.Context, req *v1.UpdateParkPointRequest) (*v1.ParkPoint, error) {
	p, err := s.opUC.UpdateParkPoint(ctx, &biz.ParkPoint{
		ID:        req.Id,
		Name:      req.Name,
		Latitude:  req.Latitude,
		Longitude: req.Longitude,
		RadiusM:   req.RadiusM,
		Status:    req.Status,
	})
	if err != nil {
		return nil, err
	}
	return toParkPointPB(p), nil
}

// DeleteParkPoint 删除还车点（admin）
func (s *BikeService) DeleteParkPoint(ctx context.Context, req *v1.DeleteParkPointRequest) (*common.Empty, error) {
	if err := s.opUC.DeleteParkPoint(ctx, req.Id); err != nil {
		return nil, err
	}
	return &common.Empty{}, nil
}

// CreateBike 注册新车辆（admin）
func (s *BikeService) CreateBike(ctx context.Context, req *v1.CreateBikeRequest) (*v1.Bike, error) {
	// biz.Create 亦被内部流程/测试复用，管理面鉴权在 HTTP 入口收口
	if !auth.IsAdmin(ctx) {
		return nil, auth.PermissionDeniedErr()
	}
	b, err := s.uc.Create(ctx, req.BikeNo, req.Battery, req.Latitude, req.Longitude)
	if err != nil {
		return nil, err
	}
	return toBikePB(b), nil
}

// ListBikes 车辆全量分页列表（admin）
func (s *BikeService) ListBikes(ctx context.Context, req *v1.ListBikesRequest) (*v1.ListBikesReply, error) {
	bikes, total, err := s.uc.ListBikes(ctx, int(req.PageNum), int(req.PageSize))
	if err != nil {
		return nil, err
	}
	out := make([]*v1.Bike, 0, len(bikes))
	for _, b := range bikes {
		out = append(out, toBikePB(b))
	}
	return &v1.ListBikesReply{Bikes: out, Total: total}, nil
}

func toFencePB(f *biz.OperationFence) *v1.OperationFence {
	return &v1.OperationFence{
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
	}
}

func toParkPointPB(p *biz.ParkPoint) *v1.ParkPoint {
	return &v1.ParkPoint{
		Id:        p.ID,
		Name:      p.Name,
		Latitude:  p.Latitude,
		Longitude: p.Longitude,
		RadiusM:   p.RadiusM,
		Status:    p.Status,
	}
}
