// Package data 数据访问层：运维工单仓储。
package data

import (
	"context"
	"fmt"
	"time"

	"github.com/go-kratos/kratos/v2/log"
	"gorm.io/gorm"

	"qingju-bike/app/operation-service/internal/biz"
	"qingju-bike/app/operation-service/internal/conf"
	pkgmysql "qingju-bike/pkg/database/mysql"
)

// WorkOrderPO 工单表模型（表 work_orders）
type WorkOrderPO struct {
	ID          int64  `gorm:"primaryKey"`
	BikeNo      string `gorm:"size:32;index"`
	Type        int32
	Status      int32 `gorm:"index"`
	ReporterID  int64 `gorm:"index"` // 工单列表按上报人过滤（普通用户强制只看本人工单）
	HandlerID   int64
	Description string `gorm:"size:512"`
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func (WorkOrderPO) TableName() string { return "work_orders" }

// Data 数据层依赖集合
type Data struct {
	db  *gorm.DB
	log *log.Helper
}

// NewData 打开 MySQL 连接并建表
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
	if err := db.AutoMigrate(&WorkOrderPO{}); err != nil {
		return nil, func() {}, fmt.Errorf("auto migrate work_orders: %w", err)
	}
	cleanup := func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	}
	return &Data{db: db, log: logHelper}, cleanup, nil
}

// --- WorkOrderRepo 实现 ---

type workOrderRepository struct {
	data *Data
}

// NewWorkOrderRepo 构造工单仓储
func NewWorkOrderRepo(data *Data) biz.WorkOrderRepo {
	return &workOrderRepository{data: data}
}

func toWorkOrderPO(w *biz.WorkOrder) *WorkOrderPO {
	return &WorkOrderPO{
		ID:          w.ID,
		BikeNo:      w.BikeNo,
		Type:        w.Type,
		Status:      w.Status,
		ReporterID:  w.ReporterID,
		HandlerID:   w.HandlerID,
		Description: w.Description,
	}
}

func toWorkOrder(po *WorkOrderPO) *biz.WorkOrder {
	return &biz.WorkOrder{
		ID:          po.ID,
		BikeNo:      po.BikeNo,
		Type:        po.Type,
		Status:      po.Status,
		ReporterID:  po.ReporterID,
		HandlerID:   po.HandlerID,
		Description: po.Description,
		CreatedAt:   po.CreatedAt,
		UpdatedAt:   po.UpdatedAt,
	}
}

func (r *workOrderRepository) Save(ctx context.Context, w *biz.WorkOrder) error {
	return r.data.db.WithContext(ctx).Create(toWorkOrderPO(w)).Error
}

func (r *workOrderRepository) FindByID(ctx context.Context, id int64) (*biz.WorkOrder, error) {
	var po WorkOrderPO
	if err := r.data.db.WithContext(ctx).First(&po, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return toWorkOrder(&po), nil
}

func (r *workOrderRepository) Update(ctx context.Context, w *biz.WorkOrder) error {
	return r.data.db.WithContext(ctx).Model(&WorkOrderPO{}).
		Where("id = ?", w.ID).
		Updates(map[string]interface{}{
			"status":      w.Status,
			"handler_id":  w.HandlerID,
			"description": w.Description,
			"updated_at":  w.UpdatedAt,
		}).Error
}

func (r *workOrderRepository) List(ctx context.Context, status int32, reporterID int64, offset, limit int) ([]*biz.WorkOrder, int64, error) {
	q := r.data.db.WithContext(ctx).Model(&WorkOrderPO{})
	if status >= 0 {
		q = q.Where("status = ?", status)
	}
	if reporterID > 0 {
		q = q.Where("reporter_id = ?", reporterID)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var pos []WorkOrderPO
	if err := q.Order("created_at DESC").Offset(offset).Limit(limit).Find(&pos).Error; err != nil {
		return nil, 0, err
	}
	out := make([]*biz.WorkOrder, 0, len(pos))
	for i := range pos {
		out = append(out, toWorkOrder(&pos[i]))
	}
	return out, total, nil
}
