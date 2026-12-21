// Package kafka 弱依赖封装单元测试（不连接真实 broker）。
package kafka

import (
	"context"
	"testing"
	"time"

	sdk "github.com/segmentio/kafka-go"
)

func TestDisabledProducerReturnsNilAndSilentPublish(t *testing.T) {
	p, err := NewProducer(Config{Enable: false, Brokers: []string{"127.0.0.1:19092"}})
	if err != nil {
		t.Fatalf("new producer: %v", err)
	}
	if p != nil {
		t.Fatal("disabled producer should be nil")
	}
	// 未启用时 Publish 静默成功（骨架期弱依赖约定）
	if err := p.Publish(context.Background(), "topic", "key", []byte("value")); err != nil {
		t.Fatalf("publish on disabled producer should be silent, got %v", err)
	}
	if err := p.Close(); err != nil {
		t.Fatalf("close nil producer: %v", err)
	}
}

func TestDisabledConsumerReturnsNilAndConsumeNoop(t *testing.T) {
	c, err := NewConsumer(Config{Enable: false, Brokers: []string{"127.0.0.1:19092"}}, "group", "topic")
	if err != nil {
		t.Fatalf("new consumer: %v", err)
	}
	if c != nil {
		t.Fatal("disabled consumer should be nil")
	}
	// 未启用时 Consume 立即返回 nil（不阻塞）
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if err := c.Consume(ctx, func(msg sdk.Message) error { return nil }); err != nil {
		t.Fatalf("consume on disabled consumer should be noop, got %v", err)
	}
	if err := c.Close(); err != nil {
		t.Fatalf("close nil consumer: %v", err)
	}
}

func TestEnabledProducerConstructsWriter(t *testing.T) {
	p, err := NewProducer(Config{Enable: true, Brokers: []string{"127.0.0.1:19092"}})
	if err != nil {
		t.Fatalf("new producer: %v", err)
	}
	if p == nil {
		t.Fatal("enabled producer should not be nil")
	}
	if err := p.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
}

func TestEmptyBrokersTreatedAsDisabled(t *testing.T) {
	p, err := NewProducer(Config{Enable: true, Brokers: nil})
	if err != nil {
		t.Fatalf("new producer: %v", err)
	}
	if p != nil {
		t.Fatal("empty brokers should be treated as disabled")
	}
}
