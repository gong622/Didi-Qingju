// Package data 数据访问层：轨迹仓储。
package data

import (
	"context"
	"fmt"
	"time"

	"github.com/go-kratos/kratos/v2/log"
	"gorm.io/gorm"

	"qingju-bike/app/location-service/internal/biz"
	"qingju-bike/app/location-service/internal/conf"
	pkgmysql "qingju-bike/pkg/database/mysql"
)

// LocationPO 轨迹点表模型（表 location_points）
type LocationPO struct {
	ID         int64 `gorm:"primaryKey;autoIncrement"`
	OrderID    int64 `gorm:"index:idx_order_time"`
	Latitude   float64
	Longitude  float64
	ReportedAt time.Time `gorm:"index:idx_order_time"`
}

func (LocationPO) TableName() string { return "location_points" }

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
	if err := db.AutoMigrate(&LocationPO{}); err != nil {
		return nil, func() {}, fmt.Errorf("auto migrate location_points: %w", err)
	}
	cleanup := func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	}
	return &Data{db: db, log: logHelper}, cleanup, nil
}

// --- LocationRepo 实现 ---

type locationRepository struct {
	data *Data
}

// NewLocationRepo 构造轨迹仓储
func NewLocationRepo(data *Data) biz.LocationRepo {
	return &locationRepository{data: data}
}

func (r *locationRepository) Save(ctx context.Context, p *biz.LocationPoint) error {
	return r.data.db.WithContext(ctx).Create(&LocationPO{
		OrderID:    p.OrderID,
		Latitude:   p.Latitude,
		Longitude:  p.Longitude,
		ReportedAt: p.ReportedAt,
	}).Error
}

// SaveBatch 批量落库：分块多行 INSERT（每块 500 行，防止单条 SQL 超 max_allowed_packet）
func (r *locationRepository) SaveBatch(ctx context.Context, points []*biz.LocationPoint) error {
	if len(points) == 0 {
		return nil
	}
	pos := make([]LocationPO, 0, len(points))
	for _, p := range points {
		pos = append(pos, LocationPO{
			OrderID:    p.OrderID,
			Latitude:   p.Latitude,
			Longitude:  p.Longitude,
			ReportedAt: p.ReportedAt,
		})
	}
	return r.data.db.WithContext(ctx).CreateInBatches(&pos, 500).Error
}

func (r *locationRepository) Latest(ctx context.Context, orderID int64) (*biz.LocationPoint, error) {
	var po LocationPO
	if err := r.data.db.WithContext(ctx).
		Where("order_id = ?", orderID).
		Order("reported_at DESC").
		First(&po).Error; err != nil {
		return nil, err
	}
	return &biz.LocationPoint{
		OrderID:    po.OrderID,
		Latitude:   po.Latitude,
		Longitude:  po.Longitude,
		ReportedAt: po.ReportedAt,
	}, nil
}

func (r *locationRepository) Track(ctx context.Context, orderID int64, from, to time.Time) ([]*biz.LocationPoint, error) {
	q := r.data.db.WithContext(ctx).Where("order_id = ?", orderID)
	if !from.IsZero() {
		q = q.Where("reported_at >= ?", from)
	}
	if !to.IsZero() {
		q = q.Where("reported_at <= ?", to)
	}
	var pos []LocationPO
	if err := q.Order("reported_at ASC").Find(&pos).Error; err != nil {
		return nil, err
	}
	out := make([]*biz.LocationPoint, 0, len(pos))
	for _, po := range pos {
		out = append(out, &biz.LocationPoint{
			OrderID:    po.OrderID,
			Latitude:   po.Latitude,
			Longitude:  po.Longitude,
			ReportedAt: po.ReportedAt,
		})
	}
	return out, nil
}
