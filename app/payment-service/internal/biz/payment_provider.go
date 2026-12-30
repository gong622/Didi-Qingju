// Package biz 支付渠道适配器接口（策略模式）。
package biz

import (
	"context"
	"encoding/json"
	"fmt"
)

// ChannelMock 模拟渠道标识（默认渠道；未注册渠道回退 mock 兼容历史数据）
const ChannelMock = "mock"

// CallbackResult 渠道异步回调解析结果
type CallbackResult struct {
	PaymentID     int64  // 支付单 ID（对应渠道 out_trade_no）
	TransactionID string // 渠道侧流水号
}

// PaymentProvider 支付渠道适配器：按 Payment.Channel 路由到具体渠道实现。
// 新渠道（如 alipay）只需新增实现并在启动时注册，biz 用例不感知渠道差异。
type PaymentProvider interface {
	// Channel 渠道标识，与 Payment.Channel 及建单请求的 channel 对应
	Channel() string
	// Prepay 渠道预下单，返回客户端拉起支付所需的参数串（mock 渠道返回 mock://pay/{id}）
	Prepay(ctx context.Context, p *Payment) (string, error)
	// ParseCallback 解析渠道异步回调报文，得到支付单 ID 与渠道流水号
	ParseCallback(payload []byte) (*CallbackResult, error)
	// ExecuteRefund 渠道侧执行退款（mock 渠道即时成功；真实渠道拒绝时流水记失败）
	ExecuteRefund(ctx context.Context, p *Payment, rf *Refund) error
}

// legacyMockProvider 未注册 mock 渠道时的兜底实现，保持历史行为
// （拉起参数 mock://pay/{id}、退款即时成功），保证用例在无适配器注入时仍可用。
type legacyMockProvider struct{}

func (legacyMockProvider) Channel() string { return ChannelMock }

func (legacyMockProvider) Prepay(ctx context.Context, p *Payment) (string, error) {
	return fmt.Sprintf("mock://pay/%d", p.ID), nil
}

func (legacyMockProvider) ParseCallback(payload []byte) (*CallbackResult, error) {
	var body struct {
		PaymentID int64 `json:"payment_id"`
	}
	if err := json.Unmarshal(payload, &body); err != nil {
		return nil, err
	}
	if body.PaymentID <= 0 {
		return nil, fmt.Errorf("mock callback missing payment_id")
	}
	return &CallbackResult{PaymentID: body.PaymentID, TransactionID: fmt.Sprintf("MOCK%d", body.PaymentID)}, nil
}

func (legacyMockProvider) ExecuteRefund(ctx context.Context, p *Payment, rf *Refund) error {
	return nil
}
