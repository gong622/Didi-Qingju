// OpenAI 兼容 LLM 客户端（net/http 手写最小实现，仅 chat/completions 非流式）。
// base_url / api_key / model 任一为空返回 nil（biz 层走兜底回复）。
package data

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"qingju-bike/app/ai-service/internal/biz"
)

// openaiRequest / openaiResponse OpenAI chat/completions 协议体（仅用到的字段）
type openaiRequest struct {
	Model       string           `json:"model"`
	Messages    []openaiMessage  `json:"messages"`
	Tools       []openaiToolSpec `json:"tools,omitempty"`
	ToolChoice  string           `json:"tool_choice,omitempty"`
	MaxTokens   int              `json:"max_tokens,omitempty"`
	Temperature float64          `json:"temperature,omitempty"`
}

type openaiMessage struct {
	Role       string           `json:"role"`
	Content    string           `json:"content"`
	ToolCallID string           `json:"tool_call_id,omitempty"`
	ToolCalls  []openaiToolCall `json:"tool_calls,omitempty"`
}

type openaiToolSpec struct {
	Type     string             `json:"type"` // function
	Function openaiFunctionSpec `json:"function"`
}

type openaiFunctionSpec struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

type openaiToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type openaiResponse struct {
	Choices []struct {
		Message openaiMessage `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// openaiClient OpenAI 兼容客户端
type openaiClient struct {
	baseURL string
	apiKey  string
	model   string
	hc      *http.Client
}

// NewLLMClient 构造 LLM 客户端；配置不完整返回 nil
func NewLLMClient(baseURL, apiKey, model string, timeout time.Duration) biz.LLMClient {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" || apiKey == "" || model == "" {
		return nil
	}
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	return &openaiClient{
		baseURL: baseURL,
		apiKey:  apiKey,
		model:   model,
		hc:      &http.Client{Timeout: timeout},
	}
}

// ChatCompletion 调用 {base_url}/chat/completions，解析首个 choice
func (c *openaiClient) ChatCompletion(ctx context.Context, req *biz.LLMRequest) (*biz.LLMResponse, error) {
	body, err := json.Marshal(c.buildRequest(req))
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)

	httpResp, err := c.hc.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("llm request: %w", err)
	}
	defer func() { _ = httpResp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(httpResp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("read llm response: %w", err)
	}
	var resp openaiResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("decode llm response (status %d): %w", httpResp.StatusCode, err)
	}
	if resp.Error != nil && resp.Error.Message != "" {
		return nil, fmt.Errorf("llm api error: %s", resp.Error.Message)
	}
	if httpResp.StatusCode != http.StatusOK || len(resp.Choices) == 0 {
		return nil, fmt.Errorf("llm unexpected status %d", httpResp.StatusCode)
	}
	msg := resp.Choices[0].Message
	out := &biz.LLMResponse{Content: msg.Content}
	for _, tc := range msg.ToolCalls {
		out.ToolCalls = append(out.ToolCalls, biz.LLMToolCall{ID: tc.ID, Name: tc.Function.Name, Arguments: tc.Function.Arguments})
	}
	return out, nil
}

// buildRequest biz 请求 → 协议请求
func (c *openaiClient) buildRequest(req *biz.LLMRequest) *openaiRequest {
	msgs := make([]openaiMessage, 0, len(req.Messages))
	for _, m := range req.Messages {
		om := openaiMessage{Role: m.Role, Content: m.Content, ToolCallID: m.ToolCallID}
		for _, tc := range m.ToolCalls {
			var call openaiToolCall
			call.ID = tc.ID
			call.Type = "function"
			call.Function.Name = tc.Name
			call.Function.Arguments = tc.Arguments
			om.ToolCalls = append(om.ToolCalls, call)
		}
		msgs = append(msgs, om)
	}
	tools := make([]openaiToolSpec, 0, len(req.Tools))
	for _, t := range req.Tools {
		tools = append(tools, openaiToolSpec{Type: "function", Function: openaiFunctionSpec{
			Name: t.Name, Description: t.Description, Parameters: t.Parameters,
		}})
	}
	return &openaiRequest{Model: c.model, Messages: msgs, Tools: tools, ToolChoice: "auto"}
}
