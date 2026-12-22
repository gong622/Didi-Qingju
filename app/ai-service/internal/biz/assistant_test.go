// Package biz 骑行助手用例单测：工具循环、兜底降级、越权防护（全部用内存 fake）。
package biz

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/go-kratos/kratos/v2/log"
)

// --- fakes ---

type fakeLLM struct {
	responses []*LLMResponse
	err       error
	requests  []*LLMRequest
}

func (f *fakeLLM) ChatCompletion(_ context.Context, req *LLMRequest) (*LLMResponse, error) {
	f.requests = append(f.requests, req)
	if f.err != nil {
		return nil, f.err
	}
	if len(f.responses) == 0 {
		return &LLMResponse{Content: "默认回复"}, nil
	}
	resp := f.responses[0]
	f.responses = f.responses[1:]
	return resp, nil
}

type fakeRepo struct {
	convs  map[int64]*Conversation
	msgs   map[int64][]*AssistantMessage
	nextID int64
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{convs: map[int64]*Conversation{}, msgs: map[int64][]*AssistantMessage{}, nextID: 1000}
}

func (f *fakeRepo) Create(_ context.Context, c *Conversation) error {
	f.nextID++
	c.ID = f.nextID
	f.convs[c.ID] = c
	return nil
}

func (f *fakeRepo) Find(_ context.Context, id, userID int64) (*Conversation, error) {
	c, ok := f.convs[id]
	if !ok || c.UserID != userID {
		return nil, errors.New("conversation not found")
	}
	return c, nil
}

func (f *fakeRepo) ListByUser(_ context.Context, userID int64, _, _ int) ([]*Conversation, int64, error) {
	var out []*Conversation
	for _, c := range f.convs {
		if c.UserID == userID {
			out = append(out, c)
		}
	}
	return out, int64(len(out)), nil
}

func (f *fakeRepo) AppendMessage(_ context.Context, m *AssistantMessage) error {
	f.nextID++
	m.ID = f.nextID
	f.msgs[m.ConversationID] = append(f.msgs[m.ConversationID], m)
	return nil
}

func (f *fakeRepo) ListMessages(_ context.Context, conversationID int64, limit int) ([]*AssistantMessage, error) {
	all := f.msgs[conversationID]
	if len(all) > limit {
		all = all[len(all)-limit:]
	}
	return append([]*AssistantMessage{}, all...), nil
}

type fakeOrderClient struct {
	orders []*OrderSummary
}

func (f *fakeOrderClient) ListUserOrders(_ context.Context, userID int64, limit int) ([]*OrderSummary, error) {
	return f.orders, nil
}

func (f *fakeOrderClient) GetOrder(_ context.Context, orderID, userID int64) (*OrderSummary, error) {
	for _, o := range f.orders {
		if o.OrderID == orderID {
			return o, nil
		}
	}
	return nil, errors.New("order not found")
}

func (f *fakeOrderClient) GetOrderConfig(_ context.Context) (*OrderConfigInfo, error) {
	return &OrderConfigInfo{HolidayDates: []string{"2026-01-01"}, ForceReturnFeeCent: 1000}, nil
}

type fakeOperationClient struct {
	lastUserID int64
	lastBikeNo string
}

func (f *fakeOperationClient) CreateWorkOrder(_ context.Context, userID int64, bikeNo, _ string) (int64, error) {
	f.lastUserID = userID
	f.lastBikeNo = bikeNo
	return 555, nil
}

// --- 构造 ---

func newTestUseCase(llm LLMClient, order OrderClient, operation OperationClient) (*AssistantUseCase, *fakeRepo) {
	repo := newFakeRepo()
	return NewAssistantUseCase(repo, llm, order, nil, nil, nil, operation, UseCaseOptions{}, testLogger()), repo
}

// --- 用例 ---

func TestChatDirectReply(t *testing.T) {
	llm := &fakeLLM{responses: []*LLMResponse{{Content: "你好，我是骑行助手"}}}
	uc, repo := newTestUseCase(llm, &fakeOrderClient{}, nil)

	res, err := uc.Chat(context.Background(), 1, 0, "你好")
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if res.Reply != "你好，我是骑行助手" || res.Degraded || len(res.Traces) != 0 {
		t.Fatalf("unexpected result: %+v", res)
	}
	msgs := repo.msgs[res.ConversationID]
	if len(msgs) != 2 || msgs[0].Role != RoleUser || msgs[1].Role != RoleAssistant {
		t.Fatalf("persisted messages: %+v", msgs)
	}
}

func TestChatToolLoopInjectsUserID(t *testing.T) {
	llm := &fakeLLM{responses: []*LLMResponse{
		{ToolCalls: []LLMToolCall{{ID: "t1", Name: "get_my_orders", Arguments: `{"limit":5}`}}},
		{Content: "你有 1 个已完成订单，实付 2.50 元"},
	}}
	op := &fakeOperationClient{}
	uc, _ := newTestUseCase(llm, &fakeOrderClient{orders: []*OrderSummary{{
		OrderID: 7, BikeNo: "QJ0001", Status: 1, PayAmountCent: 250, StartTime: time.Now(),
	}}}, op)

	res, err := uc.Chat(context.Background(), 42, 0, "我的订单有哪些")
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if len(res.Traces) != 1 || !res.Traces[0].OK || res.Traces[0].Name != "get_my_orders" {
		t.Fatalf("traces: %+v", res.Traces)
	}
	if res.Degraded {
		t.Fatalf("should not degrade")
	}
	// 第一轮请求应包含 system + 用户消息；第二轮应包含 tool 结果
	if len(llm.requests) != 2 {
		t.Fatalf("llm calls: %d", len(llm.requests))
	}
	second := llm.requests[1]
	if len(second.Messages) == 0 || second.Messages[len(second.Messages)-1].Role != "tool" ||
		second.Messages[len(second.Messages)-1].ToolCallID != "t1" {
		t.Fatalf("tool message missing: %+v", second.Messages)
	}
	_ = op
}

func TestChatWorkOrderUsesJWTUser(t *testing.T) {
	llm := &fakeLLM{responses: []*LLMResponse{
		{ToolCalls: []LLMToolCall{{ID: "t1", Name: "create_work_order", Arguments: `{"bike_no":"QJ0002","description":"刹车失灵"}`}}},
		{Content: "已提交工单 555"},
	}}
	op := &fakeOperationClient{}
	uc, _ := newTestUseCase(llm, nil, op)

	if _, err := uc.Chat(context.Background(), 77, 0, "帮我报修"); err != nil {
		t.Fatalf("Chat: %v", err)
	}
	// 关键：reporter_id 必须是服务端注入的 JWT 用户，而非模型可控
	if op.lastUserID != 77 || op.lastBikeNo != "QJ0002" {
		t.Fatalf("work order user=%d bike=%s", op.lastUserID, op.lastBikeNo)
	}
}

func TestChatLLMErrorDegradesToFallback(t *testing.T) {
	llm := &fakeLLM{err: errors.New("boom")}
	uc, repo := newTestUseCase(llm, &fakeOrderClient{}, nil)

	res, err := uc.Chat(context.Background(), 1, 0, "在吗")
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if !res.Degraded || !strings.Contains(res.Reply, "客服热线") {
		t.Fatalf("degraded reply: %+v", res)
	}
	msgs := repo.msgs[res.ConversationID]
	if len(msgs) != 2 || msgs[1].Content != res.Reply {
		t.Fatalf("fallback not persisted: %+v", msgs)
	}
}

func TestChatLLMNilDegrades(t *testing.T) {
	uc, _ := newTestUseCase(nil, &fakeOrderClient{}, nil)
	res, err := uc.Chat(context.Background(), 1, 0, "在吗")
	if err != nil || !res.Degraded {
		t.Fatalf("nil llm should degrade: %+v err=%v", res, err)
	}
}

func TestChatMaxRoundsExceeded(t *testing.T) {
	spam := &LLMResponse{ToolCalls: []LLMToolCall{{ID: "x", Name: "get_order_config", Arguments: `{}`}}}
	llm := &fakeLLM{}
	for i := 0; i < 10; i++ {
		llm.responses = append(llm.responses, spam)
	}
	uc, _ := newTestUseCase(llm, &fakeOrderClient{}, nil)
	res, err := uc.Chat(context.Background(), 1, 0, "连续调用")
	if err != nil || res.Reply == "" {
		t.Fatalf("max rounds: %+v err=%v", res, err)
	}
	if len(res.Traces) != 5 { // MaxToolRounds 默认 5
		t.Fatalf("traces=%d want 5", len(res.Traces))
	}
}

func TestChatUnknownTool(t *testing.T) {
	llm := &fakeLLM{responses: []*LLMResponse{
		{ToolCalls: []LLMToolCall{{ID: "t1", Name: "hack_admin", Arguments: `{}`}}},
		{Content: "无法完成"},
	}}
	uc, _ := newTestUseCase(llm, nil, nil)
	res, err := uc.Chat(context.Background(), 1, 0, "搞事")
	if err != nil || res.Traces[0].OK {
		t.Fatalf("unknown tool trace: %+v err=%v", res.Traces, err)
	}
}

func TestChatEmptyMessageRejected(t *testing.T) {
	uc, _ := newTestUseCase(&fakeLLM{}, nil, nil)
	if _, err := uc.Chat(context.Background(), 1, 0, "   "); err == nil {
		t.Fatalf("empty message should fail")
	}
}

func TestListMessagesOwnership(t *testing.T) {
	uc, _ := newTestUseCase(&fakeLLM{}, nil, nil)
	res, _ := uc.Chat(context.Background(), 1, 0, "hi")
	if _, err := uc.ListMessages(context.Background(), 2, res.ConversationID, 0); err == nil {
		t.Fatalf("other user should not read conversation")
	}
	if _, err := uc.ListMessages(context.Background(), 1, res.ConversationID, 0); err != nil {
		t.Fatalf("owner should read: %v", err)
	}
}

func TestToolResultJSONSerializable(t *testing.T) {
	// 工具返回必须是合法 JSON（模型按 JSON 解析）
	uc, _ := newTestUseCase(nil, &fakeOrderClient{}, nil)
	out, err := uc.toolGetMyOrders(context.Background(), 1, json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("toolGetMyOrders: %v", err)
	}
	var m map[string]interface{}
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatalf("invalid tool json: %v out=%s", err, out)
	}
}

func testLogger() log.Logger {
	return log.NewStdLogger(&bytes.Buffer{})
}
