// Package data 数据访问层：微信支付渠道适配器（V3 Native 扫码支付骨架）。
package data

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"qingju-bike/app/payment-service/internal/biz"
)

// wechatDefaultBaseURL 微信支付 V3 官方地址（base_url 为空时使用）
const wechatDefaultBaseURL = "https://api.mch.weixin.qq.com"

// WechatConfig 微信支付渠道配置（configs payment.wechat 段）
type WechatConfig struct {
	AppID     string // 公众号/小程序 AppID
	MchID     string // 商户号
	APIV3Key  string // APIv3 密钥（回调验签/解密使用）
	NotifyURL string // 支付结果异步通知地址
	BaseURL   string // API 地址（为空用官方默认，测试可指向 httptest）
}

// WechatProvider 微信支付渠道适配器（策略模式实现）。
// 已实现：Native 下单、回调报文解析、退款请求；正式接入前须补齐：
// 平台证书验签与回调报文 AES-GCM 解密、请求签名（Authorization 头）。
type WechatProvider struct {
	cfg    WechatConfig
	httpDo func(ctx context.Context, method, url string, body []byte) (int, []byte, error)
}

// NewWechatProvider 构造微信渠道适配器
func NewWechatProvider(c *WechatConfig) *WechatProvider {
	cfg := WechatConfig{}
	if c != nil {
		cfg = *c
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = wechatDefaultBaseURL
	}
	client := &http.Client{Timeout: 10 * time.Second}
	return &WechatProvider{cfg: cfg, httpDo: doJSON(client)}
}

// Channel 渠道标识
func (p *WechatProvider) Channel() string { return "wechat" }

// configured 关键商户配置是否齐备（缺任一视为未接入，快速失败不发起请求）
func (p *WechatProvider) configured() bool {
	return p.cfg.AppID != "" && p.cfg.MchID != "" && p.cfg.APIV3Key != ""
}

// Prepay Native 扫码下单：POST /v3/pay/transactions/native，返回客户端拉起参数 code_url
func (p *WechatProvider) Prepay(ctx context.Context, pay *biz.Payment) (string, error) {
	if !p.configured() {
		return "", fmt.Errorf("wechat pay not configured (fill payment.wechat in configs)")
	}
	req := map[string]interface{}{
		"appid":        p.cfg.AppID,
		"mchid":        p.cfg.MchID,
		"description":  "qingju-bike ride payment",
		"out_trade_no": strconv.FormatInt(pay.ID, 10),
		"notify_url":   p.cfg.NotifyURL,
		"amount":       map[string]interface{}{"total": pay.AmountCent, "currency": "CNY"},
	}
	body, err := json.Marshal(req)
	if err != nil {
		return "", err
	}
	status, resp, err := p.httpDo(ctx, http.MethodPost, p.cfg.BaseURL+"/v3/pay/transactions/native", body)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("wechat prepay http %d: %s", status, truncateResp(resp))
	}
	var out struct {
		CodeURL string `json:"code_url"`
	}
	if err := json.Unmarshal(resp, &out); err != nil || out.CodeURL == "" {
		return "", fmt.Errorf("wechat prepay response: %w", err)
	}
	return out.CodeURL, nil
}

// ParseCallback 解析支付结果回调报文（out_trade_no=支付单 ID，transaction_id=渠道流水号）。
// 注意：正式接入须先验签并解密 resource 密文，当前骨架按已解密明文处理。
func (p *WechatProvider) ParseCallback(payload []byte) (*biz.CallbackResult, error) {
	var body struct {
		OutTradeNo    string `json:"out_trade_no"`
		TransactionID string `json:"transaction_id"`
	}
	if err := json.Unmarshal(payload, &body); err != nil {
		return nil, fmt.Errorf("wechat callback payload: %w", err)
	}
	id, err := strconv.ParseInt(body.OutTradeNo, 10, 64)
	if err != nil || id <= 0 {
		return nil, fmt.Errorf("wechat callback invalid out_trade_no %q", body.OutTradeNo)
	}
	return &biz.CallbackResult{PaymentID: id, TransactionID: body.TransactionID}, nil
}

// ExecuteRefund 渠道侧退款：POST /v3/refund/domestic/refunds
func (p *WechatProvider) ExecuteRefund(ctx context.Context, pay *biz.Payment, rf *biz.Refund) error {
	if !p.configured() {
		return fmt.Errorf("wechat pay not configured (fill payment.wechat in configs)")
	}
	req := map[string]interface{}{
		"out_trade_no":  strconv.FormatInt(pay.ID, 10),
		"out_refund_no": strconv.FormatInt(rf.ID, 10),
		"amount": map[string]interface{}{
			"refund":   rf.AmountCent,
			"total":    pay.AmountCent,
			"currency": "CNY",
		},
	}
	body, err := json.Marshal(req)
	if err != nil {
		return err
	}
	status, resp, err := p.httpDo(ctx, http.MethodPost, p.cfg.BaseURL+"/v3/refund/domestic/refunds", body)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return fmt.Errorf("wechat refund http %d: %s", status, truncateResp(resp))
	}
	return nil
}

// doJSON 封装 JSON HTTP 调用（测试注入 httptest 服务替换）
func doJSON(client *http.Client) func(ctx context.Context, method, url string, body []byte) (int, []byte, error) {
	return func(ctx context.Context, method, url string, body []byte) (int, []byte, error) {
		req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(body))
		if err != nil {
			return 0, nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return 0, nil, err
		}
		defer func() { _ = resp.Body.Close() }()
		data, err := io.ReadAll(resp.Body)
		if err != nil {
			return resp.StatusCode, nil, err
		}
		return resp.StatusCode, data, nil
	}
}

// truncateResp 错误日志截断，避免渠道报文刷屏
func truncateResp(b []byte) string {
	const max = 256
	if len(b) > max {
		return string(b[:max])
	}
	return string(b)
}
