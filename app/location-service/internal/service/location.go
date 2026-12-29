// Package service 定位服务 gRPC/HTTP 接口实现。
package service

import (
	"context"
	"time"

	common "qingju-bike/api/common/v1"
	v1 "qingju-bike/api/location/v1"
	"qingju-bike/app/location-service/internal/biz"
	pkgauth "qingju-bike/pkg/auth"
)

// LocationService 定位服务实现
type LocationService struct {
	v1.UnimplementedLocationServiceServer

	uc *biz.LocationUseCase
}

// NewLocationService 构造定位服务
func NewLocationService(uc *biz.LocationUseCase) *LocationService {
	return &LocationService{uc: uc}
}

func toPointPB(p *biz.LocationPoint) *v1.LocationPoint {
	return &v1.LocationPoint{
		OrderId:    p.OrderID,
		Latitude:   p.Latitude,
		Longitude:  p.Longitude,
		ReportedAt: p.ReportedAt.Unix(),
	}
}

// UploadLocation 上报轨迹点（userID 取自 JWT，归属校验见 biz；内网 gRPC 调用 userID=0 跳过）
func (s *LocationService) UploadLocation(ctx context.Context, req *v1.UploadLocationRequest) (*common.Empty, error) {
	if err := s.uc.Upload(ctx, pkgauth.UserID(ctx), req.OrderId, req.Latitude, req.Longitude); err != nil {
		return nil, err
	}
	return &common.Empty{}, nil
}

// GetLatestLocation 最新位置（userID 取自 JWT，归属校验见 biz）
func (s *LocationService) GetLatestLocation(ctx context.Context, req *v1.GetLatestLocationRequest) (*v1.LocationPoint, error) {
	p, err := s.uc.Latest(ctx, pkgauth.UserID(ctx), req.OrderId)
	if err != nil {
		return nil, err
	}
	return toPointPB(p), nil
}

// GetTrack 完整轨迹（userID 取自 JWT，归属校验见 biz）
func (s *LocationService) GetTrack(ctx context.Context, req *v1.GetTrackRequest) (*v1.GetTrackReply, error) {
	var from, to time.Time
	if req.FromTime > 0 {
		from = time.Unix(req.FromTime, 0)
	}
	if req.ToTime > 0 {
		to = time.Unix(req.ToTime, 0)
	}
	points, err := s.uc.Track(ctx, pkgauth.UserID(ctx), req.OrderId, from, to)
	if err != nil {
		return nil, err
	}
	list := make([]*v1.LocationPoint, 0, len(points))
	for _, p := range points {
		list = append(list, toPointPB(p))
	}
	return &v1.GetTrackReply{Points: list}, nil
}
