// 骑行助手用例：会话管理 + 工具调用主循环（非流式）。
package biz

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/go-kratos/kratos/v2/log"

	pkgerrors "qingju-bike/pkg/errors"
)

// Role 常量（与 LLM 消息 role 对齐）
const (
	RoleUser      = "user"
	RoleAssistant = "assistant"
)

// titleMaxRunes 会话标题最大字符数
const titleMaxRunes = 32

// Conversation 会话
type Conversation struct {
	ID        int64
	UserID    int64
	Title     string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// AssistantMessage 会话内消息（仅持久化 user / assistant 文本，工具中间态不入库）
type AssistantMessage struct {
	ID             int64
	ConversationID int64
	Role           string
	Content        string
	CreatedAt      time.Time
}

// ConversationRepo 会话仓储（data 层实现）
type ConversationRepo interface {
	Create(ctx context.Context, c *Conversation) error
	Find(ctx context.Context, id, userID int64) (*Conversation, error)
	ListByUser(ctx context.Context, userID int64, offset, limit int) ([]*Conversation, int64, error)
	AppendMessage(ctx context.Context, m *AssistantMessage) error
	ListMessages(ctx context.Context, conversationID int64, limit int) ([]*AssistantMessage, error)
}

// ToolTrace 一次工具调用轨迹（回传给前端展示）
type ToolTrace struct {
	Name      string
	Arguments string
	OK        bool
}

// ChatResult 一次对话的结果
type ChatResult struct {
	ConversationID int64
	Reply          string
	Traces         []ToolTrace
	Degraded       bool // true=LLM 不可用，返回兜底回复
}

// UseCaseOptions 用例配置（来自 conf.LLM）
type UseCaseOptions struct {
	MaxToolRounds      int
	MaxHistoryMessages int
	SystemPrompt       string
	FallbackReply      string
}

// AssistantUseCase 骑行助手用例
type AssistantUseCase struct {
	repo      ConversationRepo
	llm       LLMClient
	order     OrderClient
	payment   PaymentClient
	bike      BikeClient
	activity  ActivityClient
	operation OperationClient
	log       *log.Helper
	opts      UseCaseOptions
	tools     []toolDef
	toolIndex map[string]toolDef
}

// NewAssistantUseCase 构造骑行助手用例（各客户端可空，对应工具自动降级）
func NewAssistantUseCase(repo ConversationRepo, llm LLMClient,
	order OrderClient, payment PaymentClient, bike BikeClient,
	activity ActivityClient, operation OperationClient,
	opts UseCaseOptions, logger log.Logger) *AssistantUseCase {
	uc := &AssistantUseCase{
		repo: repo, llm: llm,
		order: order, payment: payment, bike: bike, activity: activity, operation: operation,
		log:  log.NewHelper(log.With(logger, "module", "biz/assistant")),
		opts: opts,
	}
	if uc.opts.MaxToolRounds <= 0 {
		uc.opts.MaxToolRounds = 5
	}
	if uc.opts.MaxHistoryMessages <= 0 {
		uc.opts.MaxHistoryMessages = 20
	}
	if uc.opts.SystemPrompt == "" {
		uc.opts.SystemPrompt = defaultSystemPrompt
	}
	if uc.opts.FallbackReply == "" {
		uc.opts.FallbackReply = defaultFallbackReply
	}
	uc.tools = uc.buildTools()
	uc.toolIndex = make(map[string]toolDef, len(uc.tools))
	for _, t := range uc.tools {
		uc.toolIndex[t.Name] = t
	}
	return uc
}

// Chat 处理一轮对话：保存用户消息 → 工具循环 → 保存并返回助手回复
func (uc *AssistantUseCase) Chat(ctx context.Context, userID, conversationID int64, message string) (*ChatResult, error) {
	msg := strings.TrimSpace(message)
	if msg == "" {
		return nil, pkgerrors.BadRequest("消息不能为空")
	}
	if userID <= 0 {
		return nil, pkgerrors.TokenInvalid("未登录")
	}
	conv, err := uc.ensureConversation(ctx, userID, conversationID, msg)
	if err != nil {
		return nil, err
	}
	if err := uc.repo.AppendMessage(ctx, &AssistantMessage{
		ConversationID: conv.ID, Role: RoleUser, Content: msg, CreatedAt: time.Now(),
	}); err != nil {
		return nil, err
	}
	history, err := uc.repo.ListMessages(ctx, conv.ID, uc.opts.MaxHistoryMessages)
	if err != nil {
		return nil, err
	}
	msgs := make([]LLMMessage, 0, len(history)+1)
	msgs = append(msgs, LLMMessage{Role: "system", Content: uc.opts.SystemPrompt})
	for _, m := range history {
		msgs = append(msgs, LLMMessage{Role: m.Role, Content: m.Content})
	}

	res := &ChatResult{ConversationID: conv.ID}
	reply, degraded := uc.runToolLoop(ctx, userID, msgs, res)
	if reply == "" {
		reply = uc.opts.FallbackReply
		degraded = true
	}
	res.Reply = reply
	res.Degraded = degraded
	if err := uc.repo.AppendMessage(ctx, &AssistantMessage{
		ConversationID: conv.ID, Role: RoleAssistant, Content: reply, CreatedAt: time.Now(),
	}); err != nil {
		uc.log.Warnf("save assistant message: %v", err)
	}
	return res, nil
}

// ListConversations 用户会话列表
func (uc *AssistantUseCase) ListConversations(ctx context.Context, userID int64, pageNum, pageSize int) ([]*Conversation, int64, error) {
	if userID <= 0 {
		return nil, 0, pkgerrors.TokenInvalid("未登录")
	}
	return uc.repo.ListByUser(ctx, userID, (pageNum-1)*pageSize, pageSize)
}

// ListMessages 会话消息列表（先校验会话归属）
func (uc *AssistantUseCase) ListMessages(ctx context.Context, userID, conversationID int64, limit int) ([]*AssistantMessage, error) {
	if _, err := uc.repo.Find(ctx, conversationID, userID); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 50
	}
	return uc.repo.ListMessages(ctx, conversationID, limit)
}

// ensureConversation 查找或创建会话（Find 已按 userID 归属校验）
func (uc *AssistantUseCase) ensureConversation(ctx context.Context, userID, conversationID int64, firstMsg string) (*Conversation, error) {
	if conversationID > 0 {
		return uc.repo.Find(ctx, conversationID, userID)
	}
	now := time.Now()
	conv := &Conversation{UserID: userID, Title: truncateTitle(firstMsg), CreatedAt: now, UpdatedAt: now}
	if err := uc.repo.Create(ctx, conv); err != nil {
		return nil, err
	}
	return conv, nil
}

// runToolLoop 工具调用主循环：最多 MaxToolRounds 轮，无工具调用即结束；
// LLM 出错或未配置时返回兜底回复（degraded=true）
func (uc *AssistantUseCase) runToolLoop(ctx context.Context, userID int64, msgs []LLMMessage, res *ChatResult) (string, bool) {
	if uc.llm == nil {
		return uc.opts.FallbackReply, true
	}
	tools := make([]LLMTool, len(uc.tools))
	for i, t := range uc.tools {
		tools[i] = LLMTool{Name: t.Name, Description: t.Description, Parameters: t.Parameters}
	}
	for round := 0; round < uc.opts.MaxToolRounds; round++ {
		resp, err := uc.llm.ChatCompletion(ctx, &LLMRequest{Messages: msgs, Tools: tools})
		if err != nil {
			uc.log.Warnf("llm chat completion: %v", err)
			return uc.opts.FallbackReply, true
		}
		if len(resp.ToolCalls) == 0 {
			return strings.TrimSpace(resp.Content), false
		}
		msgs = append(msgs, LLMMessage{Role: RoleAssistant, Content: resp.Content, ToolCalls: resp.ToolCalls})
		for _, call := range resp.ToolCalls {
			result, ok := uc.execTool(ctx, userID, call.Name, call.Arguments)
			res.Traces = append(res.Traces, ToolTrace{Name: call.Name, Arguments: call.Arguments, OK: ok})
			msgs = append(msgs, LLMMessage{Role: "tool", Content: result, ToolCallID: call.ID})
		}
	}
	return "抱歉，这个问题比较复杂，暂时无法给出完整回答。请换个问法试试，或拨打客服热线 400-000-0000。", false
}

// execTool 执行单次工具调用，失败返回结构化错误信息供模型理解
func (uc *AssistantUseCase) execTool(ctx context.Context, userID int64, name, args string) (string, bool) {
	def, ok := uc.toolIndex[name]
	if !ok {
		return toolErrJSON("未知工具 " + name), false
	}
	result, err := def.Execute(ctx, userID, json.RawMessage(args))
	if err != nil {
		uc.log.Warnf("tool %s: %v", name, err)
		return toolErrJSON(err.Error()), false
	}
	return result, true
}

// truncateTitle 取首条消息前 titleMaxRunes 个字符作为会话标题
func truncateTitle(msg string) string {
	runes := []rune(strings.TrimSpace(msg))
	if len(runes) > titleMaxRunes {
		return string(runes[:titleMaxRunes])
	}
	return string(runes)
}

const defaultSystemPrompt = `你是青桔共享单车 App 内的「骑行助手」，用简体中文、简洁友好地回答用户问题。你可以调用以下工具获取真实数据：
- 订单与支付：get_my_orders / get_order_detail / query_payment
- 找车与还车点：get_nearby_bikes / list_park_points（get_nearby_bikes 需要用户位置，用户未提供时先询问）
- 优惠：get_my_coupons / list_ride_cards / get_order_config
- 故障上报：create_work_order（需要车辆编号与故障描述，提交前先向用户确认）

规则：
1. 所有金额字段单位为分（cent），回答时换算成元并保留两位小数。
2. 只依据工具返回的数据回答，不得编造订单、金额或车辆信息；查不到时如实说明。
3. 用户身份由系统自动注入，不得询问或泄露其他用户的信息。
4. 不执行任何转账、退款、改价等资金操作；涉及资金纠纷建议用户拨打客服热线 400-000-0000。`

const defaultFallbackReply = "抱歉，骑行助手暂时不可用，请稍后再试。你也可以拨打客服热线 400-000-0000，或在「故障上报」页提交车辆问题。"
