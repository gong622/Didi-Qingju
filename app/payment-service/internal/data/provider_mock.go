// Package data 数据访问层：mock 支付渠道适配器。
package data

import (
	"context"
	"encoding/json"
	"fmt"

	"qingju-bike/app/payment-service/internal/biz"
)

// MockProvider 模拟支付渠道：预下单返回 mock://pay/{id}，退款即时成功。
// 渠道回调报文约定为 JSON {"payment_id": <id>}（供 ParseCallback 统一解析）。
type MockProvider struct{}

// NewMockProvider 构造 mock 渠道适配器
func NewMockProvider() biz.PaymentProvider { return &MockProvider{} }

// Channel 渠道标识
func (p *MockProvider) Channel() string { return biz.ChannelMock }

// Prepay 预下单：mock 渠道不与外部交互，直接返回拉起参数
func (p *MockProvider) Prepay(ctx context.Context, pay *biz.Payment) (string, error) {
	return fmt.Sprintf("mock://pay/%d", pay.ID), nil
}

// ParseCallback 解析 mock 渠道回调报文
func (p *MockProvider) ParseCallback(payload []byte) (*biz.CallbackResult, error) {
	var body struct {
		PaymentID int64 `json:"payment_id"`
	}
	if err := json.Unmarshal(payload, &body); err != nil {
		return nil, fmt.Errorf("mock callback payload: %w", err)
	}
	if body.PaymentID <= 0 {
		return nil, fmt.Errorf("mock callback missing payment_id")
	}
	return &biz.CallbackResult{
		PaymentID:     body.PaymentID,
		TransactionID: fmt.Sprintf("MOCK%d", body.PaymentID),
	}, nil
}

// ExecuteRefund 渠道侧退款：mock 渠道即时成功
func (p *MockProvider) ExecuteRefund(ctx context.Context, pay *biz.Payment, rf *biz.Refund) error {
	return nil
}
