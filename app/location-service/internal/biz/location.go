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

// OrderClient order-service gRPC 客户端接口（归属校验用；nil 表示未配置依赖、自动降级跳过校验）。
// 返回该订单归属用户的 user_id；order-service 侧对 userID>0 的查询自带归属校验，非本人订单返回错误。
type OrderClient interface {
	GetOrder(ctx context.Context, orderID, userID int64) (orderUserID int64, err error)
}

// LocationUseCase 定位用例
type LocationUseCase struct {
	repo  LocationRepo
	order OrderClient // 归属校验客户端（可 nil：未配置依赖时降级为不校验，兼容内网/骨架部署）
	sink  PointSink   // 轨迹写入通道（nil 时退化为同步逐点 Save，兼容旧路径）
	log   *log.Helper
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

// AttachOrderClient 注入 order-service 归属校验客户端，返回用例本身便于链式调用
func (uc *LocationUseCase) AttachOrderClient(client OrderClient) *LocationUseCase {
	uc.order = client
	return uc
}

// checkOwnership 归属校验：userID>0 且已配置依赖时校验订单归属；
// 校验失败统一返回 NotFound（不泄露订单存在性）。userID<=0 为内网调用（无登录态），跳过校验。
func (uc *LocationUseCase) checkOwnership(ctx context.Context, userID, orderID int64) error {
	if uc.order == nil || userID <= 0 {
		return nil
	}
	owner, err := uc.order.GetOrder(ctx, orderID, userID)
	if err != nil || owner != userID {
		uc.log.WithContext(ctx).Warnf("location ownership check failed, user=%d order=%d owner=%d err=%v", userID, orderID, owner, err)
		return errors.NotFound("order %d not found", orderID)
	}
	return nil
}

// Upload 上报轨迹点：有 sink 时异步批量落库，否则同步逐点写（兼容路径）。
// userID>0 时校验订单归属（防伪造他人订单轨迹）；内网调用（userID=0）跳过。
func (uc *LocationUseCase) Upload(ctx context.Context, userID, orderID int64, lat, lng float64) error {
	if orderID <= 0 {
		return errors.BadRequest("order_id is required")
	}
	if err := uc.checkOwnership(ctx, userID, orderID); err != nil {
		return err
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

// Latest 查询最新位置（userID>0 时校验订单归属）
func (uc *LocationUseCase) Latest(ctx context.Context, userID, orderID int64) (*LocationPoint, error) {
	if err := uc.checkOwnership(ctx, userID, orderID); err != nil {
		return nil, err
	}
	p, err := uc.repo.Latest(ctx, orderID)
	if err != nil {
		return nil, errors.NotFound("no location for order %d", orderID)
	}
	return p, nil
}

// Track 查询轨迹（userID>0 时校验订单归属）
func (uc *LocationUseCase) Track(ctx context.Context, userID, orderID int64, from, to time.Time) ([]*LocationPoint, error) {
	if err := uc.checkOwnership(ctx, userID, orderID); err != nil {
		return nil, err
	}
	return uc.repo.Track(ctx, orderID, from, to)
}
