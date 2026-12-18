// Package biz 业务逻辑层：轨迹异步批量写入器与 Kafka 削峰抽象。
package biz

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/go-kratos/kratos/v2/log"
)

// ErrSinkClosed 写入通道已关闭（服务退出中）时返回
var ErrSinkClosed = errors.New("location sink closed")

// PointSink 轨迹点写入通道统一抽象：Upload 的下游。
// 实现：进程内 Batcher（默认）；Kafka 削峰（data 层封装，失败降级回 Batcher）。
type PointSink interface {
	// Append 写入一个轨迹点；缓冲满时阻塞（请求侧反压），ctx 取消时返回错误
	Append(ctx context.Context, p *LocationPoint) error
	// Close 停止后台刷盘并刷出存量点（服务退出时兜底）
	Close() error
}

// BatcherConfig 批量写入参数
type BatcherConfig struct {
	BufferSize    int           // 缓冲通道容量
	FlushSize     int           // 攒够 N 点立即刷盘
	FlushInterval time.Duration // 定时刷盘间隔
}

// normalizeBatchConfig 缺省值兜底
func normalizeBatchConfig(c BatcherConfig) BatcherConfig {
	if c.BufferSize <= 0 {
		c.BufferSize = 4096
	}
	if c.FlushSize <= 0 {
		c.FlushSize = 100
	}
	if c.FlushInterval <= 0 {
		c.FlushInterval = 500 * time.Millisecond
	}
	return c
}

// FlushFunc 批量落库回调（data 层实现为 SaveBatch）
type FlushFunc func(ctx context.Context, points []*LocationPoint) error

// flushTimeout 单次刷盘超时：DB 卡死时不阻塞唯一刷盘 goroutine（避免反压雪崩到全部 Upload 请求）
const flushTimeout = 5 * time.Second

// batcher 进程内批量写入器：缓冲 + 定量/定时刷盘，唯一落库通道。
type batcher struct {
	ch    chan *LocationPoint
	cfg   BatcherConfig
	flush FlushFunc
	log   *log.Helper

	done     chan struct{} // 关闭信号
	stopped  chan struct{} // run goroutine 退出信号（Close 等待其收敛）
	stopOnce sync.Once
}

// NewBatcher 构造批量写入器并启动后台刷盘 goroutine。
// flush 为批量落库回调；logger 用于记录刷盘结果。
func NewBatcher(cfg BatcherConfig, flush FlushFunc, logger log.Logger) PointSink {
	c := normalizeBatchConfig(cfg)
	b := &batcher{
		ch:      make(chan *LocationPoint, c.BufferSize),
		cfg:     c,
		flush:   flush,
		log:     log.NewHelper(log.With(logger, "module", "biz/location-batcher")),
		done:    make(chan struct{}),
		stopped: make(chan struct{}),
	}
	go b.run()
	return b
}

// Append 写入轨迹点；缓冲满时阻塞等待（反压），Close 后返回 ErrSinkClosed。
// 先查 done 再发送：Close（等待 run 退出后）返回的 Append 确定性拒绝；
// Close 瞬间在途的极小窗口内，已入 channel 的点由退出 drain 收口，仍可能丢失（遥测可接受）。
func (b *batcher) Append(ctx context.Context, p *LocationPoint) error {
	select {
	case <-b.done:
		return ErrSinkClosed
	default:
	}
	select {
	case b.ch <- p:
		return nil
	case <-b.done:
		return ErrSinkClosed
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Close 停止后台刷盘并等待 run goroutine 刷出存量后退出（带超时兜底）。
// 幂等；Close 瞬间与 Append 并发的极小窗口内可能有在途点滞留 channel（遥测可接受）。
func (b *batcher) Close() error {
	b.stopOnce.Do(func() { close(b.done) })
	select {
	case <-b.stopped:
	case <-time.After(shutdownWait):
		b.log.Warnf("batcher shutdown wait timeout (%v), remaining points may be lost", shutdownWait)
	}
	return nil
}

// shutdownWait Close 等待 run 退出的上限
const shutdownWait = 3 * time.Second

// run 后台刷盘循环：定量优先，间隔兜底；退出前刷出存量
func (b *batcher) run() {
	defer close(b.stopped)
	buf := make([]*LocationPoint, 0, b.cfg.FlushSize)
	ticker := time.NewTicker(b.cfg.FlushInterval)
	defer ticker.Stop()
	for {
		select {
		case p := <-b.ch:
			buf = append(buf, p)
			if len(buf) >= b.cfg.FlushSize {
				buf = b.flushBuf(buf)
			}
		case <-ticker.C:
			if len(buf) > 0 {
				buf = b.flushBuf(buf)
			}
		case <-b.done:
			// 刷出通道内剩余点后退出（此后 Append 均返回 ErrSinkClosed）
			for {
				select {
				case p := <-b.ch:
					buf = append(buf, p)
				default:
					b.flushBuf(buf)
					return
				}
			}
		}
	}
}

// flushBuf 执行刷盘（带超时）；失败保留批次下轮重试（最终一致），成功返回空缓冲
func (b *batcher) flushBuf(buf []*LocationPoint) []*LocationPoint {
	if len(buf) == 0 {
		return buf
	}
	ctx, cancel := context.WithTimeout(context.Background(), flushTimeout)
	defer cancel()
	if err := b.flush(ctx, buf); err != nil {
		b.log.WithContext(ctx).Warnf("flush %d location points failed, retry next tick: %v", len(buf), err)
		return buf
	}
	b.log.WithContext(ctx).Debugf("flushed %d location points", len(buf))
	return buf[:0]
}
