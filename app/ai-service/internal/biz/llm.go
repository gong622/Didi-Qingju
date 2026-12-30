// Package biz 骑行助手核心业务：LLM 抽象（OpenAI 兼容消息协议）。
package biz

import (
	"context"
	"encoding/json"
)

// LLMMessage OpenAI 兼容对话消息（role: system/user/assistant/tool）
type LLMMessage struct {
	Role       string        `json:"role"`
	Content    string        `json:"content"`
	ToolCallID string        `json:"tool_call_id,omitempty"` // role=tool 时对应被回应的调用 ID
	ToolCalls  []LLMToolCall `json:"tool_calls,omitempty"`   // role=assistant 时的工具调用请求
}

// LLMToolCall 模型发起的一次工具调用
type LLMToolCall struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"` // JSON 字符串
}

// LLMTool 工具定义（JSON Schema）
type LLMTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

// LLMRequest 单次补全请求
type LLMRequest struct {
	Messages []LLMMessage
	Tools    []LLMTool
}

// LLMResponse 单次补全结果（内容与/或工具调用）
type LLMResponse struct {
	Content   string
	ToolCalls []LLMToolCall
}

// LLMClient 大模型客户端抽象；data 层提供 OpenAI 兼容实现，nil 表示未配置（走兜底回复）
type LLMClient interface {
	ChatCompletion(ctx context.Context, req *LLMRequest) (*LLMResponse, error)
}
