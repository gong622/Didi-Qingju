// Package biz 支付成功回调补偿扫描：已成功但业务方未确认的支付单周期性重发回调。
// 背景：回调失败此前仅记日志、靠查询接口人工对账（2026-12-28 P3 改造）；
// 业务侧 ConfirmOrderPaid / ConfirmCardPaid 均幂等，重发安全（at-least-once + 幂等消费）。
package biz

import (
	"context"
	"time"

	"github.com/go-kratos/kratos/v2/log"
)

// 补偿扫描默认参数（配置缺省时的兜底）
const (
	defaultCallbackSweepIntervalSeconds = 300 // 扫描间隔
	defaultCallbackStaleSeconds         = 300 // 支付成功多久未确认才进入补偿
	defaultCallbackSweepBatchSize       = 100
)

// CallbackSweepOptions 补偿扫描参数（配置缺省或非法值在构造时兜底）
type CallbackSweepOptions struct {
	IntervalSeconds int32 // 扫描间隔（秒）
	StaleSeconds    int32 // 支付成功后多少秒未确认才补偿（秒）
	BatchSize       int32 // 单轮最多处理支付单数
}

// CallbackCompensateService 回调补偿后台服务（kratos 生命周期）。
type CallbackCompensateService struct {
	uc        *PaymentUseCase
	interval  time.Duration
	stale     time.Duration
	batchSize int
	log       *log.Helper
	stop      chan struct{}
	stopped   chan struct{}
}

// NewCallbackCompensateService 构造补偿扫描服务
func NewCallbackCompensateService(uc *PaymentUseCase, opts CallbackSweepOptions, logger log.Logger) *CallbackCompensateService {
	if opts.IntervalSeconds <= 0 {
		opts.IntervalSeconds = defaultCallbackSweepIntervalSeconds
	}
	if opts.StaleSeconds <= 0 {
		opts.StaleSeconds = defaultCallbackStaleSeconds
	}
	if opts.BatchSize <= 0 {
		opts.BatchSize = defaultCallbackSweepBatchSize
	}
	return &CallbackCompensateService{
		uc:        uc,
		interval:  time.Duration(opts.IntervalSeconds) * time.Second,
		stale:     time.Duration(opts.StaleSeconds) * time.Second,
		batchSize: int(opts.BatchSize),
		log:       log.NewHelper(log.With(logger, "module", "biz/callback_sweep")),
		stop:      make(chan struct{}),
		stopped:   make(chan struct{}),
	}
}

// Start 启动定时补偿
func (s *CallbackCompensateService) Start(_ context.Context) error {
	s.log.Infof("callback compensate started, interval=%s stale=%s", s.interval, s.stale)
	go s.loop()
	return nil
}

// Stop 停止补偿扫描
func (s *CallbackCompensateService) Stop(_ context.Context) error {
	close(s.stop)
	<-s.stopped
	s.log.Info("callback compensate stopped")
	return nil
}

func (s *CallbackCompensateService) loop() {
	defer close(s.stopped)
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

func (s *CallbackCompensateService) sweep() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	healed, err := s.uc.SweepStaleCallbacks(ctx, s.stale, s.batchSize)
	if err != nil {
		s.log.Warnf("callback compensate sweep: %v", err)
		return
	}
	if healed > 0 {
		s.log.Infof("callback compensate sweep healed %d payments", healed)
	}
}

// SweepStaleCallbacks 单轮补偿：重发未确认支付单的成功回调，成功即标记确认。
// 返回本轮补偿的支付单数；个别失败记日志后继续，不阻断整轮。
func (uc *PaymentUseCase) SweepStaleCallbacks(ctx context.Context, stale time.Duration, batchSize int) (int, error) {
	cutoff := time.Now().Add(-stale)
	payments, err := uc.repo.ListStalePaid(ctx, cutoff, batchSize)
	if err != nil {
		return 0, err
	}
	healed := 0
	for _, p := range payments {
		switch p.BizType {
		case BizTypeRideCard:
			if uc.activity == nil {
				continue // 依赖未配置，无从补偿
			}
			if err := uc.activity.ConfirmCardPaid(ctx, p.OrderID, p.ID); err != nil {
				uc.log.WithContext(ctx).Warnf("compensate card order %d paid (payment %d): %v", p.OrderID, p.ID, err)
				continue
			}
		default: // BizTypeOrder 及历史空值
			if uc.order == nil {
				continue
			}
			if err := uc.order.ConfirmOrderPaid(ctx, p.OrderID, p.ID); err != nil {
				uc.log.WithContext(ctx).Warnf("compensate order %d paid (payment %d): %v", p.OrderID, p.ID, err)
				continue
			}
		}
		uc.markCallbackConfirmed(ctx, p.ID)
		uc.log.WithContext(ctx).Infof("callback compensated for payment %d (order=%d biz=%s)", p.ID, p.OrderID, p.BizType)
		healed++
	}
	return healed, nil
}
