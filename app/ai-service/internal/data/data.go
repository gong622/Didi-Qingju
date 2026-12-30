// Package data 数据访问层：会话与消息存储。
package data

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/go-kratos/kratos/v2/log"
	"gorm.io/gorm"

	"qingju-bike/app/ai-service/internal/biz"
	"qingju-bike/app/ai-service/internal/conf"
	pkgerrors "qingju-bike/pkg/errors"
	pkgidgen "qingju-bike/pkg/idgen"
	pkgmysql "qingju-bike/pkg/database/mysql"
)

// ConversationPO 会话表（表 conversations）
type ConversationPO struct {
	ID        int64  `gorm:"primaryKey"`
	UserID    int64  `gorm:"index"`
	Title     string `gorm:"size:128"`
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (ConversationPO) TableName() string { return "conversations" }

// MessagePO 消息表（表 messages；仅 user / assistant 文本消息）
type MessagePO struct {
	ID             int64  `gorm:"primaryKey"`
	ConversationID int64  `gorm:"index"`
	Role           string `gorm:"size:16"`
	Content        string `gorm:"type:text"`
	CreatedAt      time.Time
}

func (MessagePO) TableName() string { return "messages" }

// Data 数据层依赖集合
type Data struct {
	db  *gorm.DB
	log *log.Helper
}

// NewData 打开 MySQL 连接并建表（ai-service 暂不依赖 Redis）
func NewData(c *conf.Data, logger log.Logger) (*Data, func(), error) {
	logHelper := log.NewHelper(log.With(logger, "module", "data"))
	if c == nil || c.Database == nil || c.Database.Source == "" {
		return nil, func() {}, fmt.Errorf("data.database.source is empty, check configs")
	}
	db, err := pkgmysql.New(pkgmysql.Config{
		DSN:             c.Database.Source,
		MaxOpenConns:    int(c.Database.MaxOpenConns),
		MaxIdleConns:    int(c.Database.MaxIdleConns),
		ConnMaxLifetime: time.Hour,
		Debug:           c.Database.Debug,
	})
	if err != nil {
		return nil, func() {}, err
	}
	if err := db.AutoMigrate(&ConversationPO{}, &MessagePO{}); err != nil {
		return nil, func() {}, fmt.Errorf("auto migrate ai tables: %w", err)
	}
	cleanup := func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	}
	return &Data{db: db, log: logHelper}, cleanup, nil
}

// --- ConversationRepo 实现 ---

type conversationRepository struct {
	data *Data
}

// NewConversationRepo 构造会话仓储
func NewConversationRepo(data *Data) biz.ConversationRepo {
	return &conversationRepository{data: data}
}

func toConversationPO(c *biz.Conversation) *ConversationPO {
	return &ConversationPO{ID: c.ID, UserID: c.UserID, Title: c.Title, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt}
}

func toConversation(po *ConversationPO) *biz.Conversation {
	return &biz.Conversation{ID: po.ID, UserID: po.UserID, Title: po.Title, CreatedAt: po.CreatedAt, UpdatedAt: po.UpdatedAt}
}

func (r *conversationRepository) Create(ctx context.Context, c *biz.Conversation) error {
	if c.ID == 0 {
		c.ID = pkgidgen.Next()
	}
	return r.data.db.WithContext(ctx).Create(toConversationPO(c)).Error
}

func (r *conversationRepository) Find(ctx context.Context, id, userID int64) (*biz.Conversation, error) {
	var po ConversationPO
	if err := r.data.db.WithContext(ctx).First(&po, "id = ? AND user_id = ?", id, userID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, pkgerrors.NotFound("会话不存在")
		}
		return nil, err
	}
	return toConversation(&po), nil
}

func (r *conversationRepository) ListByUser(ctx context.Context, userID int64, offset, limit int) ([]*biz.Conversation, int64, error) {
	var total int64
	if err := r.data.db.WithContext(ctx).Model(&ConversationPO{}).
		Where("user_id = ?", userID).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var pos []ConversationPO
	if err := r.data.db.WithContext(ctx).
		Where("user_id = ?", userID).
		Order("updated_at DESC").
		Offset(offset).Limit(limit).
		Find(&pos).Error; err != nil {
		return nil, 0, err
	}
	out := make([]*biz.Conversation, 0, len(pos))
	for i := range pos {
		out = append(out, toConversation(&pos[i]))
	}
	return out, total, nil
}

func (r *conversationRepository) AppendMessage(ctx context.Context, m *biz.AssistantMessage) error {
	if m.ID == 0 {
		m.ID = pkgidgen.Next()
	}
	if m.CreatedAt.IsZero() {
		m.CreatedAt = time.Now()
	}
	po := &MessagePO{ID: m.ID, ConversationID: m.ConversationID, Role: m.Role, Content: m.Content, CreatedAt: m.CreatedAt}
	return r.data.db.WithContext(ctx).Create(po).Error
}

// ListMessages 取会话最近 limit 条 user/assistant 消息，按时间正序返回
func (r *conversationRepository) ListMessages(ctx context.Context, conversationID int64, limit int) ([]*biz.AssistantMessage, error) {
	var pos []MessagePO
	if err := r.data.db.WithContext(ctx).
		Where("conversation_id = ?", conversationID).
		Order("created_at DESC, id DESC").
		Limit(limit).
		Find(&pos).Error; err != nil {
		return nil, err
	}
	out := make([]*biz.AssistantMessage, 0, len(pos))
	for i := len(pos) - 1; i >= 0; i-- {
		po := pos[i]
		out = append(out, &biz.AssistantMessage{
			ID: po.ID, ConversationID: po.ConversationID, Role: po.Role, Content: po.Content, CreatedAt: po.CreatedAt,
		})
	}
	return out, nil
}
