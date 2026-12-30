// Package service 骑行助手 gRPC/HTTP 接口实现。
package service

import (
	"context"

	common "qingju-bike/api/common/v1"
	v1 "qingju-bike/api/ai/v1"
	"qingju-bike/app/ai-service/internal/biz"
	pkgauth "qingju-bike/pkg/auth"
)

// AssistantService 骑行助手服务实现
type AssistantService struct {
	v1.UnimplementedAssistantServiceServer

	uc *biz.AssistantUseCase
}

// NewAssistantService 构造骑行助手服务
func NewAssistantService(uc *biz.AssistantUseCase) *AssistantService {
	return &AssistantService{uc: uc}
}

// Chat 发送一条用户消息（userID 取自 JWT，防越权）
func (s *AssistantService) Chat(ctx context.Context, req *v1.ChatRequest) (*v1.ChatReply, error) {
	res, err := s.uc.Chat(ctx, pkgauth.UserID(ctx), req.ConversationId, req.Message)
	if err != nil {
		return nil, err
	}
	traces := make([]*v1.ToolTrace, 0, len(res.Traces))
	for _, t := range res.Traces {
		traces = append(traces, &v1.ToolTrace{Name: t.Name, Arguments: t.Arguments, Ok: t.OK})
	}
	return &v1.ChatReply{
		ConversationId: res.ConversationID,
		Reply:          res.Reply,
		ToolTraces:     traces,
		Degraded:       res.Degraded,
	}, nil
}

// ListConversations 用户的历史会话列表
func (s *AssistantService) ListConversations(ctx context.Context, req *v1.ListConversationsRequest) (*v1.ListConversationsReply, error) {
	pageNum, pageSize := int32(1), int32(20)
	if req.Page != nil {
		if req.Page.PageNum > 0 {
			pageNum = req.Page.PageNum
		}
		if req.Page.PageSize > 0 {
			pageSize = req.Page.PageSize
		}
	}
	convs, total, err := s.uc.ListConversations(ctx, pkgauth.UserID(ctx), int(pageNum), int(pageSize))
	if err != nil {
		return nil, err
	}
	list := make([]*v1.Conversation, 0, len(convs))
	for _, c := range convs {
		list = append(list, toConversationPB(c))
	}
	return &v1.ListConversationsReply{
		Conversations: list,
		Page: &common.PageResponse{
			Total:    total,
			PageNum:  pageNum,
			PageSize: pageSize,
		},
	}, nil
}

// ListMessages 会话消息列表（仅会话归属人可查）
func (s *AssistantService) ListMessages(ctx context.Context, req *v1.ListMessagesRequest) (*v1.ListMessagesReply, error) {
	msgs, err := s.uc.ListMessages(ctx, pkgauth.UserID(ctx), req.ConversationId, 0)
	if err != nil {
		return nil, err
	}
	list := make([]*v1.Message, 0, len(msgs))
	for _, m := range msgs {
		list = append(list, &v1.Message{
			MessageId:   m.ID,
			Role:        m.Role,
			Content:     m.Content,
			CreatedAt:   m.CreatedAt.Unix(),
		})
	}
	return &v1.ListMessagesReply{Messages: list}, nil
}

func toConversationPB(c *biz.Conversation) *v1.Conversation {
	return &v1.Conversation{
		ConversationId: c.ID,
		Title:          c.Title,
		CreatedAt:      c.CreatedAt.Unix(),
		UpdatedAt:      c.UpdatedAt.Unix(),
	}
}
