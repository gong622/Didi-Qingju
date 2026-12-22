// OpenAI 兼容 LLM 客户端单测：httptest 模拟 /chat/completions。
package data

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"qingju-bike/app/ai-service/internal/biz"
)

// newMockServer 起一个按 script 依次响应的 OpenAI 兼容 mock（apiKey 为期望的密钥）
func newMockServer(t *testing.T, status int, body string, apiKey string, seen *map[string]interface{}) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if seen != nil {
			var req map[string]interface{}
			_ = json.NewDecoder(r.Body).Decode(&req)
			*seen = req
		}
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		if auth := r.Header.Get("Authorization"); auth != "Bearer "+apiKey {
			t.Errorf("unexpected auth: %q", auth)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
}

func TestLLMClientDirectReply(t *testing.T) {
	var seen map[string]interface{}
	srv := newMockServer(t, http.StatusOK, `{"choices":[{"message":{"role":"assistant","content":"你好"}}]}`, "test-key", &seen)
	defer srv.Close()

	client := NewLLMClient(srv.URL+"/v1", "test-key", "mock-model", 5*time.Second)
	resp, err := client.ChatCompletion(context.Background(), &biz.LLMRequest{
		Messages: []biz.LLMMessage{{Role: "user", Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("ChatCompletion: %v", err)
	}
	if resp.Content != "你好" || len(resp.ToolCalls) != 0 {
		t.Fatalf("resp: %+v", resp)
	}
	if seen["model"] != "mock-model" {
		t.Fatalf("model not sent: %v", seen["model"])
	}
}

func TestLLMClientToolCalls(t *testing.T) {
	srv := newMockServer(t, http.StatusOK,
		`{"choices":[{"message":{"role":"assistant","content":"","tool_calls":[{"id":"call_1","type":"function","function":{"name":"get_my_orders","arguments":"{\"limit\":3}"}}]}}]}`, "test-key", nil)
	defer srv.Close()

	client := NewLLMClient(srv.URL+"/v1", "test-key", "mock-model", 5*time.Second)
	resp, err := client.ChatCompletion(context.Background(), &biz.LLMRequest{
		Messages: []biz.LLMMessage{{Role: "user", Content: "查订单"}},
		Tools:    []biz.LLMTool{{Name: "get_my_orders", Parameters: []byte(`{"type":"object"}`)}},
	})
	if err != nil {
		t.Fatalf("ChatCompletion: %v", err)
	}
	if len(resp.ToolCalls) != 1 || resp.ToolCalls[0].Name != "get_my_orders" || resp.ToolCalls[0].ID != "call_1" {
		t.Fatalf("tool calls: %+v", resp.ToolCalls)
	}
	if resp.ToolCalls[0].Arguments != `{"limit":3}` {
		t.Fatalf("arguments: %s", resp.ToolCalls[0].Arguments)
	}
}

func TestLLMClientToolResultRoundTrip(t *testing.T) {
	// 第二轮请求里的 tool 消息与 assistant.tool_calls 必须按协议序列化
	var seen map[string]interface{}
	srv := newMockServer(t, http.StatusOK, `{"choices":[{"message":{"content":"done"}}]}`, "test-key", &seen)
	defer srv.Close()

	client := NewLLMClient(srv.URL+"/v1", "test-key", "mock-model", 5*time.Second)
	_, err := client.ChatCompletion(context.Background(), &biz.LLMRequest{
		Messages: []biz.LLMMessage{
			{Role: "assistant", Content: "", ToolCalls: []biz.LLMToolCall{{ID: "c1", Name: "t", Arguments: "{}"}}},
			{Role: "tool", Content: `{"orders":[]}`, ToolCallID: "c1"},
		},
	})
	if err != nil {
		t.Fatalf("ChatCompletion: %v", err)
	}
	msgs := seen["messages"].([]interface{})
	toolMsg := msgs[1].(map[string]interface{})
	if toolMsg["tool_call_id"] != "c1" {
		t.Fatalf("tool_call_id lost: %v", toolMsg)
	}
	asst := msgs[0].(map[string]interface{})
	calls, _ := asst["tool_calls"].([]interface{})
	if len(calls) != 1 {
		t.Fatalf("tool_calls lost: %v", asst)
	}
	fn := calls[0].(map[string]interface{})["function"].(map[string]interface{})
	if fn["name"] != "t" || fn["arguments"] != "{}" {
		t.Fatalf("function payload: %v", fn)
	}
}

func TestLLMClientAPIError(t *testing.T) {
	srv := newMockServer(t, http.StatusOK, `{"error":{"message":"quota exceeded"}}`, "k", nil)
	defer srv.Close()
	client := NewLLMClient(srv.URL+"/v1", "k", "m", 5*time.Second)
	if _, err := client.ChatCompletion(context.Background(), &biz.LLMRequest{}); err == nil ||
		!strings.Contains(err.Error(), "quota exceeded") {
		t.Fatalf("expected api error, got %v", err)
	}
}

func TestLLMClientBadStatus(t *testing.T) {
	srv := newMockServer(t, http.StatusBadGateway, `oops`, "k", nil)
	defer srv.Close()
	client := NewLLMClient(srv.URL+"/v1", "k", "m", 5*time.Second)
	if _, err := client.ChatCompletion(context.Background(), &biz.LLMRequest{}); err == nil {
		t.Fatalf("expected status error")
	}
}

func TestLLMClientIncompleteConfigReturnsNil(t *testing.T) {
	if NewLLMClient("", "k", "m", time.Second) != nil ||
		NewLLMClient("http://x", "", "m", time.Second) != nil ||
		NewLLMClient("http://x", "k", "", time.Second) != nil {
		t.Fatalf("incomplete config should return nil client")
	}
	if NewLLMClient("http://x/", "k", "m", time.Second) == nil {
		t.Fatalf("valid config should return client")
	}
}
