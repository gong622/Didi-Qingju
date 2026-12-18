// Package biz 业务逻辑层：车辆领域模型与用例。
package biz

import (
	"context"
	"time"

	"github.com/go-kratos/kratos/v2/log"

	"qingju-bike/pkg/auth"
	"qingju-bike/pkg/errors"
	"qingju-bike/pkg/idgen"
)

// 车辆状态
const (
	StatusIdle        int32 = 0 // 可骑行
	StatusRiding      int32 = 1 // 骑行中
	StatusFault       int32 = 2 // 故障
	StatusMaintenance int32 = 3 // 维护中
)

// Bike 车辆领域实体
type Bike struct {
	ID        int64
	BikeNo    string
	Status    int32
	Battery   float64
	Latitude  float64
	Longitude float64
	UpdatedAt time.Time
}

// NearbyBike 附近车辆
type NearbyBike struct {
	BikeNo     string
	DistanceKm float64
	Latitude   float64
	Longitude  float64
}

// BikeRepo 数据访问接口（由 data 层实现，含 Redis GEO）
type BikeRepo interface {
	Save(ctx context.Context, b *Bike) error
	FindByNo(ctx context.Context, bikeNo string) (*Bike, error)
	UpdateStatus(ctx context.Context, bikeNo string, status int32, lat, lng float64) error
	List(ctx context.Context, offset, limit int) ([]*Bike, int64, error)
	GeoUpsert(ctx context.Context, bikeNo string, lat, lng float64) error
	GeoRemove(ctx context.Context, bikeNo string) error
	GeoNearby(ctx context.Context, lat, lng, radiusKm float64, limit int) ([]NearbyBike, error)
}

// BikeUseCase 车辆用例
type BikeUseCase struct {
	repo BikeRepo
	log  *log.Helper
}

// NewBikeUseCase 构造用例
func NewBikeUseCase(repo BikeRepo, logger log.Logger) *BikeUseCase {
	return &BikeUseCase{repo: repo, log: log.NewHelper(log.With(logger, "module", "biz/bike"))}
}

// Scan 扫码查询车辆
func (uc *BikeUseCase) Scan(ctx context.Context, bikeNo string) (*Bike, error) {
	if bikeNo == "" {
		return nil, errors.BadRequest("bike_no is required")
	}
	b, err := uc.repo.FindByNo(ctx, bikeNo)
	if err != nil {
		return nil, errors.BikeNotFound("bike %s", bikeNo)
	}
	return b, nil
}

// ReportStatus 上报车辆状态并刷新 GEO 坐标
func (uc *BikeUseCase) ReportStatus(ctx context.Context, bikeNo string, status int32, lat, lng float64) error {
	if _, err := uc.repo.FindByNo(ctx, bikeNo); err != nil {
		return errors.BikeNotFound("bike %s", bikeNo)
	}
	if err := uc.repo.UpdateStatus(ctx, bikeNo, status, lat, lng); err != nil {
		return errors.Internal("update bike status: %v", err)
	}
	if lat != 0 || lng != 0 {
		if err := uc.repo.GeoUpsert(ctx, bikeNo, lat, lng); err != nil {
			uc.log.WithContext(ctx).Warnf("geo upsert bike %s: %v", bikeNo, err)
		}
	}
	return nil
}

// Nearby 查询附近车辆
func (uc *BikeUseCase) Nearby(ctx context.Context, lat, lng, radiusKm float64, limit int) ([]NearbyBike, error) {
	if radiusKm <= 0 {
		radiusKm = 2
	}
	if limit <= 0 {
		limit = 20
	}
	return uc.repo.GeoNearby(ctx, lat, lng, radiusKm, limit)
}

// Create 注册新车辆（运维/联调用）
func (uc *BikeUseCase) Create(ctx context.Context, bikeNo string, battery float64, lat, lng float64) (*Bike, error) {
	if bikeNo == "" {
		return nil, errors.BadRequest("bike_no is required")
	}
	if _, err := uc.repo.FindByNo(ctx, bikeNo); err == nil {
		return nil, errors.Conflict("bike %s already exists", bikeNo)
	}
	b := &Bike{
		ID:        idgen.Next(),
		BikeNo:    bikeNo,
		Status:    StatusIdle,
		Battery:   battery,
		Latitude:  lat,
		Longitude: lng,
		UpdatedAt: time.Now(),
	}
	if err := uc.repo.Save(ctx, b); err != nil {
		return nil, errors.Internal("save bike: %v", err)
	}
	if lat != 0 || lng != 0 {
		_ = uc.repo.GeoUpsert(ctx, bikeNo, lat, lng)
	}
	return b, nil
}

// ListBikes 管理端车辆全量分页列表（admin）
func (uc *BikeUseCase) ListBikes(ctx context.Context, pageNum, pageSize int) ([]*Bike, int64, error) {
	if !auth.IsAdmin(ctx) {
		return nil, 0, auth.PermissionDeniedErr()
	}
	if pageNum <= 0 {
		pageNum = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	return uc.repo.List(ctx, (pageNum-1)*pageSize, pageSize)
}
