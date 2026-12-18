// Package data 数据访问层：轨迹 Kafka 削峰链路（弱依赖，失败降级回进程内批量写入器）。
package data

import (
	"context"
	"encoding/json"
	"strconv"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/segmentio/kafka-go"

	"qingju-bike/app/location-service/internal/biz"
	pkgkafka "qingju-bike/pkg/mq/kafka"
)

// LocationTopic 轨迹点 topic；key = orderID（同订单分区有序）
const LocationTopic = "location-points-v1"

// kafkaSink 经 Kafka 发布轨迹点：Publish 失败降级回 batcher（本进程削峰仍有效）。
type kafkaSink struct {
	producer *pkgkafka.Producer // nil 时静默降级（未启用 Kafka）
	fallback biz.PointSink
}

// NewKafkaSink 构造 Kafka 削峰 sink；fallback 为降级写入通道（batcher）。
func NewKafkaSink(producer *pkgkafka.Producer, fallback biz.PointSink) biz.PointSink {
	return &kafkaSink{producer: producer, fallback: fallback}
}

// Append 发布轨迹点；失败或未启用时落回降级通道
func (s *kafkaSink) Append(ctx context.Context, p *biz.LocationPoint) error {
	if s.producer == nil {
		return s.fallback.Append(ctx, p)
	}
	value, err := json.Marshal(p)
	if err != nil {
		return s.fallback.Append(ctx, p)
	}
	if err := s.producer.Publish(ctx, LocationTopic, strconv.FormatInt(p.OrderID, 10), value); err != nil {
		return s.fallback.Append(ctx, p)
	}
	return nil
}

// Close 关闭降级通道（兜底刷盘）
func (s *kafkaSink) Close() error {
	return s.fallback.Close()
}

// StartKafkaConsume 启动 Kafka 消费 goroutine：轨迹点 → batcher 批量落库。
// consumer 为 nil（未启用）时直接返回。阻塞至 ctx 取消或消费出错，由调用方决定是否退出。
func StartKafkaConsume(ctx context.Context, consumer *pkgkafka.Consumer, sink biz.PointSink, logger log.Logger) {
	if consumer == nil {
		return
	}
	go func() {
		err := consumer.Consume(ctx, func(m kafka.Message) error {
			var p biz.LocationPoint
			if err := json.Unmarshal(m.Value, &p); err != nil {
				return err
			}
			return sink.Append(ctx, &p)
		})
		if err != nil {
			log.NewHelper(log.With(logger, "module", "data/kafka-consume")).
				Warnf("location kafka consumer stopped: %v", err)
		}
	}()
}
