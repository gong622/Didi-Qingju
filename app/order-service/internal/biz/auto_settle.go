// Package biz 超时骑行订单自动结算：后台清扫服务与骑行中订单查询。
// 背景：用户弃车不还、下单后置车辆状态失败等会把订单永久留在「骑行中」，
// 对应车辆被锁死无法再次下单（2026-12-19 QJ0003~0005/0008 事故）。
package biz

import (
	"context"
	"time"

	"github.com/go-kratos/kratos/v2/log"
)

// 自动结算默认参数（配置缺省或非法值时的兜底）
const (
	defaultSweepIntervalSeconds = 300
	defaultMaxRideMinutes       = 720
	defaultSweepBatchSize       = 100
)

// SweepStaleOrders 单轮清扫：把开始时间早于 maxRideMinutes 的骑行中订单按车辆最后位置自动结算。
// 复用 Finish 全语义（计费、建支付单、还车回写车辆状态），幂等由 Finish 的状态校验保证。
// 返回本轮实际结算的订单数；个别订单失败记日志后继续，不阻断整轮。
func (uc *OrderUseCase) SweepStaleOrders(ctx context.Context, maxRideMinutes int64, batchSize int) (int, error) {
	if maxRideMinutes <= 0 {
		maxRideMinutes = defaultMaxRideMinutes
	}
	if batchSize <= 0 {
		batchSize = defaultSweepBatchSize
	}
	cutoff := time.Now().Add(-time.Duration(maxRideMinutes) * time.Minute)
	orders, err := uc.repo.ListStaleRiding(ctx, cutoff, batchSize)
	if err != nil {
		return 0, err
	}
	settled := 0
	for _, o := range orders {
		lat, lng, force, ok := uc.resolveAutoFinishLocation(ctx, o)
		if !ok {
			continue // 坐标不可得，留待下一轮
		}
		// userID=0 跳过归属校验；与用户还车并发时 Finish 状态校验会失败，仅日志
		if _, err := uc.Finish(ctx, o.ID, 0, lat, lng, 0, force); err != nil {
			uc.log.WithContext(ctx).Warnf("auto settle order %d bike %s: %v", o.ID, o.BikeNo, err)
			continue
		}
		uc.log.WithContext(ctx).Infof("order %d bike %s auto settled after %d minutes (force=%v)", o.ID, o.BikeNo, maxRideMinutes, force)
		settled++
	}
	return settled, nil
}

// resolveAutoFinishLocation 自动结算的还车位置与强制标志。
// 未配置 bike-service：直接按 (0,0) 非强制结算（Finish 内部跳过位置校验）；
// 车辆最后位置不在还车点：强制还车加收挪车费；坐标拉取/校验失败：跳过本单。
func (uc *OrderUseCase) resolveAutoFinishLocation(ctx context.Context, o *Order) (lat, lng float64, force, ok bool) {
	if uc.bike == nil {
		return 0, 0, false, true
	}
	info, err := uc.bike.GetBike(ctx, o.BikeNo)
	if err != nil || info == nil {
		uc.log.WithContext(ctx).Warnf("auto settle order %d: get bike %s: %v", o.ID, o.BikeNo, err)
		return 0, 0, false, false
	}
	check, err := uc.bike.ValidateLocation(ctx, info.Latitude, info.Longitude)
	if err != nil {
		uc.log.WithContext(ctx).Warnf("auto settle order %d: validate location: %v", o.ID, err)
		return 0, 0, false, false
	}
	return info.Latitude, info.Longitude, !check.Parkable, true
}

// HasActiveOrder 查询车辆是否存在骑行中订单（bike-service MQTT 守卫经 gRPC 调用）。
func (uc *OrderUseCase) HasActiveOrder(ctx context.Context, bikeNo string) (bool, int64, error) {
	o, err := uc.repo.FindActiveByBikeNo(ctx, bikeNo)
	if err != nil {
		return false, 0, err
	}
	if o == nil {
		return false, 0, nil
	}
	return true, o.ID, nil
}

// AutoSettleOptions 自动结算参数（配置缺省或非法值在构造时兜底）
type AutoSettleOptions struct {
	IntervalSeconds int32 // 扫描间隔（秒）
	MaxRideMinutes  int32 // 骑行时长上限（分钟）
	BatchSize       int32 // 单轮最多结算订单数
}

// AutoSettleService 超时订单自动结算后台服务（kratos 生命周期；enabled=false 不注册）。
type AutoSettleService struct {
	uc            *OrderUseCase
	interval      time.Duration
	maxRideMinute int64
	batchSize     int
	log           *log.Helper
	stop          chan struct{}
	stopped       chan struct{}
}

// NewAutoSettleService 构造后台清扫服务
func NewAutoSettleService(uc *OrderUseCase, opts AutoSettleOptions, logger log.Logger) *AutoSettleService {
	if opts.IntervalSeconds <= 0 {
		opts.IntervalSeconds = defaultSweepIntervalSeconds
	}
	if opts.MaxRideMinutes <= 0 {
		opts.MaxRideMinutes = defaultMaxRideMinutes
	}
	if opts.BatchSize <= 0 {
		opts.BatchSize = defaultSweepBatchSize
	}
	return &AutoSettleService{
		uc:            uc,
		interval:      time.Duration(opts.IntervalSeconds) * time.Second,
		maxRideMinute: int64(opts.MaxRideMinutes),
		batchSize:     int(opts.BatchSize),
		log:           log.NewHelper(log.With(logger, "module", "biz/auto_settle")),
		stop:          make(chan struct{}),
		stopped:       make(chan struct{}),
	}
}

// Start 启动定时清扫：先立即执行一轮（补历史遗留），之后按 interval 周期执行
func (s *AutoSettleService) Start(ctx context.Context) error {
	s.log.Infof("auto settle started, interval=%s max_ride_minutes=%d", s.interval, s.maxRideMinute)
	go s.loop()
	return nil
}

// Stop 停止定时清扫
func (s *AutoSettleService) Stop(_ context.Context) error {
	close(s.stop)
	<-s.stopped
	s.log.Info("auto settle stopped")
	return nil
}

func (s *AutoSettleService) loop() {
	defer close(s.stopped)
	s.sweep()
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			s.sweep()
		case <-s.stop:
			return
		}
	}
}

func (s *AutoSettleService) sweep() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	settled, err := s.uc.SweepStaleOrders(ctx, s.maxRideMinute, s.batchSize)
	if err != nil {
		s.log.Warnf("auto settle sweep: %v", err)
		return
	}
	if settled > 0 {
		s.log.Infof("auto settle sweep settled %d orders", settled)
	}
}
