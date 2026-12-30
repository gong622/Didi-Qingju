// Package biz 业务逻辑层：车辆领域模型与用例。
package biz

import (
	"context"
	"fmt"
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
	// TryLockStatus 原子条件状态更新：仅当库中当前状态等于 fromStatus 时置为 toStatus；
	// 返回 locked=false 及当前状态，用于并发开锁抢占。
	TryLockStatus(ctx context.Context, bikeNo string, fromStatus, toStatus int32) (bool, int32, error)
	List(ctx context.Context, offset, limit int) ([]*Bike, int64, error)
	ListByStatus(ctx context.Context, status int32) ([]*Bike, error)
	GeoUpsert(ctx context.Context, bikeNo string, lat, lng float64) error
	GeoRemove(ctx context.Context, bikeNo string) error
	GeoNearby(ctx context.Context, lat, lng, radiusKm float64, limit int) ([]NearbyBike, error)
}

// OrderClient order-service 客户端接口（data 层实现；nil 表示未配置，守卫退化为本地规则）
type OrderClient interface {
	// HasActiveOrder 查询车辆是否存在骑行中订单
	HasActiveOrder(ctx context.Context, bikeNo string) (bool, error)
}

// BikeUseCase 车辆用例
type BikeUseCase struct {
	repo  BikeRepo
	order OrderClient // 可为 nil（弱依赖，经 AttachOrderClient 注入）
	log   *log.Helper
}

// NewBikeUseCase 构造用例
func NewBikeUseCase(repo BikeRepo, logger log.Logger) *BikeUseCase {
	return &BikeUseCase{repo: repo, log: log.NewHelper(log.With(logger, "module", "biz/bike"))}
}

// AttachOrderClient 注入 order-service 客户端（可选，MQTT 守卫严格校验用）
func (uc *BikeUseCase) AttachOrderClient(c OrderClient) {
	uc.order = c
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

// ReportStatus 上报车辆状态并刷新 GEO 坐标（gRPC 入口：order-service 下单/还车、管理端共用，不做状态守卫）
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

// TryLock 原子抢占车辆状态：供 order-service 开锁建单使用，防并发双开同一辆车。
func (uc *BikeUseCase) TryLock(ctx context.Context, bikeNo string, fromStatus, toStatus int32) (bool, int32, error) {
	if bikeNo == "" {
		return false, 0, errors.BadRequest("bike_no is required")
	}
	return uc.repo.TryLockStatus(ctx, bikeNo, fromStatus, toStatus)
}

// ReportLockStatus 车锁 MQTT 上报入口（data/mqtt_consumer 专用）。
// 守卫：车辆空闲时，锁上报的「骑行中」须经 order-service 确认存在骑行中订单才放行
// （覆盖下单后 gRPC 回写车辆状态失败的自愈）；未配置 order-service、查询失败或无订单
// 时拒绝写入并记日志，避免无订单上报把车锁死、导致扫码用车提示「车辆当前不可骑（状态 1）」
// （2026-12-19 QJ0001 事故）。骑行中→其他状态放行（还车/故障上报不应被拦截）。
func (uc *BikeUseCase) ReportLockStatus(ctx context.Context, bikeNo string, status int32, lat, lng float64) error {
	b, err := uc.repo.FindByNo(ctx, bikeNo)
	if err != nil {
		return errors.BikeNotFound("bike %s", bikeNo)
	}
	if status == StatusRiding && b.Status != StatusRiding && !uc.allowLockRidingStart(ctx, bikeNo) {
		uc.log.WithContext(ctx).Warnf("lock report riding rejected, bike %s status=%d (no active order)", bikeNo, b.Status)
		return nil
	}
	return uc.ReportStatus(ctx, bikeNo, status, lat, lng)
}

// allowLockRidingStart 空闲车辆被锁上报置为骑行中的准许判断（fail-safe：查不到订单一律拒绝）
func (uc *BikeUseCase) allowLockRidingStart(ctx context.Context, bikeNo string) bool {
	if uc.order == nil {
		return false
	}
	active, err := uc.order.HasActiveOrder(ctx, bikeNo)
	if err != nil {
		uc.log.WithContext(ctx).Warnf("check active order bike %s: %v", bikeNo, err)
		return false
	}
	return active
}

// RepairStuckRiding 启动自愈：把「骑行中但 order-service 确认无进行中订单」的脏状态车辆复位为空闲。
// 触发场景：还车回写中断、服务进程被杀等导致 bikes.status 卡在 1，扫码报「车辆当前不可骑」。
// fail-safe：order 客户端未配置直接跳过；单辆车查询/复位失败仅记日志，不影响其余车辆。
// 返回首个错误供启动重试（order-service 可能晚于本服务就绪），全部校验通过返回 nil。
func (uc *BikeUseCase) RepairStuckRiding(ctx context.Context) error {
	if uc.order == nil {
		uc.log.WithContext(ctx).Warnf("repair stuck riding skipped: order client not configured")
		return nil
	}
	stuck, err := uc.repo.ListByStatus(ctx, StatusRiding)
	if err != nil {
		return fmt.Errorf("list riding bikes: %w", err)
	}
	var firstErr error
	for _, b := range stuck {
		active, err := uc.order.HasActiveOrder(ctx, b.BikeNo)
		if err != nil {
			uc.log.WithContext(ctx).Warnf("repair check active order bike %s: %v", b.BikeNo, err)
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if active {
			continue
		}
		// 复位走 CAS（仅 status=1 时写 0）：即使校验后有并发变更也不会误伤
		ok, _, err := uc.repo.TryLockStatus(ctx, b.BikeNo, StatusRiding, StatusIdle)
		if err != nil {
			uc.log.WithContext(ctx).Warnf("repair reset bike %s: %v", b.BikeNo, err)
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if ok {
			uc.log.WithContext(ctx).Infof("repair stuck bike %s: riding -> idle", b.BikeNo)
		}
	}
	return firstErr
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
