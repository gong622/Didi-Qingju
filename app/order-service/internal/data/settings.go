// Package data 数据访问层：运营配置仓储（operation_settings 表，key/value）。
package data

import (
	"context"
	"time"

	"qingju-bike/app/order-service/internal/biz"
)

// OperationSettingPO 运营配置表模型（表 operation_settings）
type OperationSettingPO struct {
	Key       string `gorm:"primaryKey;size:64"`
	Value     string `gorm:"type:text"`
	UpdatedAt time.Time
}

func (OperationSettingPO) TableName() string { return "operation_settings" }

// --- SettingsRepo 实现 ---

type settingsRepository struct {
	data *Data
}

// NewSettingsRepo 构造运营配置仓储
func NewSettingsRepo(data *Data) biz.SettingsRepo {
	return &settingsRepository{data: data}
}

func (r *settingsRepository) GetAll(ctx context.Context) (map[string]string, error) {
	var pos []OperationSettingPO
	if err := r.data.db.WithContext(ctx).Find(&pos).Error; err != nil {
		return nil, err
	}
	out := make(map[string]string, len(pos))
	for _, po := range pos {
		out[po.Key] = po.Value
	}
	return out, nil
}

func (r *settingsRepository) Save(ctx context.Context, key, value string) error {
	return r.data.db.WithContext(ctx).Save(&OperationSettingPO{
		Key:       key,
		Value:     value,
		UpdatedAt: time.Now(),
	}).Error
}
