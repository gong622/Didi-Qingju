// Package biz 微信小程序 code2session 客户端（真实模式实现）。
package biz

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// WechatClient 微信客户端：配置了 appid+secret 时走真实 code2session
type WechatClient struct {
	AppID     string
	AppSecret string
}

// wxSession jscode2session 响应
type wxSession struct {
	OpenID     string `json:"openid"`
	SessionKey string `json:"session_key"`
	ErrCode    int    `json:"errcode"`
	ErrMsg     string `json:"errmsg"`
}

const wxCode2SessionURL = "https://api.weixin.qq.com/sns/jscode2session?appid=%s&secret=%s&js_code=%s&grant_type=authorization_code"

// Code2Session 用 wx.login 的 code 换 openid
func (c *WechatClient) Code2Session(ctx context.Context, code string) (string, error) {
	url := fmt.Sprintf(wxCode2SessionURL, c.AppID, c.AppSecret, code)
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	var sess wxSession
	if err := json.NewDecoder(resp.Body).Decode(&sess); err != nil {
		return "", err
	}
	if sess.ErrCode != 0 || sess.OpenID == "" {
		return "", fmt.Errorf("wx errcode=%d errmsg=%s", sess.ErrCode, sess.ErrMsg)
	}
	return sess.OpenID, nil
}
