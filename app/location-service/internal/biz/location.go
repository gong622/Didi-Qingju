// Package biz 业务逻辑层：定位领域模型与用例。
package biz

import (
	"context"
	"time"

	"github.com/go-kratos/kratos/v2/log"

	"qingju-bike/pkg/errors"
)

// LocationPoint 轨迹点
type LocationPoint struct {
	OrderID    int64
	Latitude   float64
	Longitude  float64
	ReportedAt time.Time
}

// LocationRepo 数据访问接口
type LocationRepo interface {
	Save(ctx context.Context, p *LocationPoint) error
	SaveBatch(ctx context.Context, points []*LocationPoint) error
	Latest(ctx context.Context, orderID int64) (*LocationPoint, error)
	Track(ctx context.Context, orderID int64, from, to time.Time) ([]*LocationPoint, error)
}

// LocationUseCase 定位用例
type LocationUseCase struct {
	repo LocationRepo
	sink PointSink // 轨迹写入通道（nil 时退化为同步逐点 Save，兼容旧路径）
	log  *log.Helper
}

// NewLocationUseCase 构造用例
func NewLocationUseCase(repo LocationRepo, logger log.Logger) *LocationUseCase {
	return &LocationUseCase{repo: repo, log: log.NewHelper(log.With(logger, "module", "biz/location"))}
}

// AttachSink 注入轨迹写入通道（批量写入器/Kafka 削峰），返回用例本身便于链式调用
func (uc *LocationUseCase) AttachSink(sink PointSink) *LocationUseCase {
	uc.sink = sink
	return uc
}

// Upload 上报轨迹点：有 sink 时异步批量落库，否则同步逐点写（兼容路径）
func (uc *LocationUseCase) Upload(ctx context.Context, orderID int64, lat, lng float64) error {
	if orderID <= 0 {
		return errors.BadRequest("order_id is required")
	}
	p := &LocationPoint{OrderID: orderID, Latitude: lat, Longitude: lng, ReportedAt: time.Now()}
	if uc.sink != nil {
		if err := uc.sink.Append(ctx, p); err != nil {
			return errors.Internal("sink location point: %v", err)
		}
		return nil
	}
	if err := uc.repo.Save(ctx, p); err != nil {
		return errors.Internal("save location: %v", err)
	}
	return nil
}

// Latest 查询最新位置
func (uc *LocationUseCase) Latest(ctx context.Context, orderID int64) (*LocationPoint, error) {
	p, err := uc.repo.Latest(ctx, orderID)
	if err != nil {
		return nil, errors.NotFound("no location for order %d", orderID)
	}
	return p, nil
}

// Track 查询轨迹
func (uc *LocationUseCase) Track(ctx context.Context, orderID int64, from, to time.Time) ([]*LocationPoint, error) {
	return uc.repo.Track(ctx, orderID, from, to)
}
