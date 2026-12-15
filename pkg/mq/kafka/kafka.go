// Package kafka 封装生产者与消费者组，骨架阶段延迟初始化、弱依赖（Kafka 不可用不阻断服务启动）。
package kafka

import (
	"context"
	"fmt"
	"log"

	"github.com/segmentio/kafka-go"
)

// Config 连接配置（由服务 conf 注入；Brokers 为空表示禁用）
type Config struct {
	Brokers []string `json:"brokers"`
	Enable  bool     `json:"enable"`
}

// Producer 生产者封装
type Producer struct {
	writer *kafka.Writer
}

// NewProducer 创建生产者；未启用时返回 nil。
func NewProducer(c Config) (*Producer, error) {
	if !c.Enable || len(c.Brokers) == 0 {
		return nil, nil
	}
	return &Producer{
		writer: &kafka.Writer{
			Addr:     kafka.TCP(c.Brokers...),
			Balancer: &kafka.LeastBytes{},
		},
	}, nil
}

// Publish 发送消息
func (p *Producer) Publish(ctx context.Context, topic string, key string, value []byte) error {
	if p == nil { // 未启用 Kafka，静默丢弃（骨架阶段）
		return nil
	}
	return p.writer.WriteMessages(ctx, kafka.Message{
		Topic: topic,
		Key:   []byte(key),
		Value: value,
	})
}

// Close 关闭生产者
func (p *Producer) Close() error {
	if p == nil || p.writer == nil {
		return nil
	}
	return p.writer.Close()
}

// Consumer 消费者组封装
type Consumer struct {
	reader *kafka.Reader
}

// NewConsumer 创建消费者组；未启用时返回 nil。
func NewConsumer(c Config, groupID, topic string) (*Consumer, error) {
	if !c.Enable || len(c.Brokers) == 0 {
		return nil, nil
	}
	return &Consumer{
		reader: kafka.NewReader(kafka.ReaderConfig{
			Brokers: c.Brokers,
			GroupID: groupID,
			Topic:   topic,
		}),
	}, nil
}

// Consume 阻塞消费，每条消息交给 handler 处理；handler 出错仅记录日志继续消费。
func (c *Consumer) Consume(ctx context.Context, handler func(msg kafka.Message) error) error {
	if c == nil {
		log.Println("[kafka] consumer disabled, skip")
		return nil
	}
	for {
		m, err := c.reader.FetchMessage(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("fetch message: %w", err)
		}
		if err := handler(m); err != nil {
			log.Printf("[kafka] handler error: %v", err)
		}
		if err := c.reader.CommitMessages(ctx, m); err != nil {
			log.Printf("[kafka] commit error: %v", err)
		}
	}
}

// Close 关闭消费者
func (c *Consumer) Close() error {
	if c == nil || c.reader == nil {
		return nil
	}
	return c.reader.Close()
}
