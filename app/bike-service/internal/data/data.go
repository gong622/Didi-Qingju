// Package data 数据访问层：车辆仓储（MySQL + Redis GEO）。
package data

import (
	"context"
	"fmt"
	"time"

	"github.com/go-kratos/kratos/v2/log"
	goro "github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"qingju-bike/app/bike-service/internal/biz"
	"qingju-bike/app/bike-service/internal/conf"
	pkgmysql "qingju-bike/pkg/database/mysql"
	pkgredis "qingju-bike/pkg/database/redis"
)

// geoKey 附近车辆 GEO 集合 key
const geoKey = "bike:geo:v1"

// BikePO 车辆表模型（表 bikes）
type BikePO struct {
	ID        int64  `gorm:"primaryKey"`
	BikeNo    string `gorm:"uniqueIndex;size:32"`
	Status    int32
	Battery   float64
	Latitude  float64
	Longitude float64
	UpdatedAt time.Time
}

func (BikePO) TableName() string { return "bikes" }

// Data 数据层依赖集合
type Data struct {
	db    *gorm.DB
	redis *goro.Client
	log   *log.Helper
}

// RedisClient 暴露 redis 客户端（供需要时扩展）
func (d *Data) RedisClient() *goro.Client { return d.redis }

// NewData 打开 MySQL / Redis 连接并建表；Redis 未配置时保持 nil（GEO 功能降级）。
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
	if err := db.AutoMigrate(&BikePO{}, &OperationFencePO{}, &ParkPointPO{}); err != nil {
		return nil, func() {}, fmt.Errorf("auto migrate bikes: %w", err)
	}
	cleanup := func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	}
	d := &Data{db: db, log: logHelper}
	if c.Redis != nil && c.Redis.Addr != "" {
		cli, err := pkgredis.New(pkgredis.Config{
			Addr:     c.Redis.Addr,
			Password: c.Redis.Password,
			DB:       int(c.Redis.Db),
			PoolSize: int(c.Redis.PoolSize),
		})
		if err != nil {
			logHelper.Warnf("redis disabled: %v", err)
		} else {
			d.redis = cli
			cleanup = func() {
				_ = cli.Close()
				if sqlDB, err := db.DB(); err == nil {
					_ = sqlDB.Close()
				}
			}
		}
	}
	// 种子与 GEO 对账放在 Redis 连接建立之后，保证 GeoUpsert 生效
	seedDemoData(context.Background(), d)
	reconcileGeo(context.Background(), d)
	return d, cleanup, nil
}

// --- BikeRepo 实现 ---

type bikeRepository struct {
	data *Data
}

// NewBikeRepo 构造车辆仓储
func NewBikeRepo(data *Data) biz.BikeRepo {
	return &bikeRepository{data: data}
}

func toBikePO(b *biz.Bike) *BikePO {
	return &BikePO{
		ID:        b.ID,
		BikeNo:    b.BikeNo,
		Status:    b.Status,
		Battery:   b.Battery,
		Latitude:  b.Latitude,
		Longitude: b.Longitude,
		UpdatedAt: b.UpdatedAt,
	}
}

func toBike(po *BikePO) *biz.Bike {
	return &biz.Bike{
		ID:        po.ID,
		BikeNo:    po.BikeNo,
		Status:    po.Status,
		Battery:   po.Battery,
		Latitude:  po.Latitude,
		Longitude: po.Longitude,
		UpdatedAt: po.UpdatedAt,
	}
}

func (r *bikeRepository) Save(ctx context.Context, b *biz.Bike) error {
	return r.data.db.WithContext(ctx).Create(toBikePO(b)).Error
}

func (r *bikeRepository) FindByNo(ctx context.Context, bikeNo string) (*biz.Bike, error) {
	var po BikePO
	if err := r.data.db.WithContext(ctx).First(&po, "bike_no = ?", bikeNo).Error; err != nil {
		return nil, err
	}
	return toBike(&po), nil
}

func (r *bikeRepository) UpdateStatus(ctx context.Context, bikeNo string, status int32, lat, lng float64) error {
	updates := map[string]interface{}{
		"status":     status,
		"updated_at": time.Now(),
	}
	if lat != 0 || lng != 0 {
		updates["latitude"] = lat
		updates["longitude"] = lng
	}
	return r.data.db.WithContext(ctx).Model(&BikePO{}).
		Where("bike_no = ?", bikeNo).
		Updates(updates).Error
}

// TryLockStatus 原子条件状态更新：UPDATE ... WHERE bike_no=? AND status=? 按 RowsAffected 判定抢占结果。
func (r *bikeRepository) TryLockStatus(ctx context.Context, bikeNo string, fromStatus, toStatus int32) (bool, int32, error) {
	res := r.data.db.WithContext(ctx).Model(&BikePO{}).
		Where("bike_no = ? AND status = ?", bikeNo, fromStatus).
		Updates(map[string]interface{}{"status": toStatus, "updated_at": time.Now()})
	if res.Error != nil {
		return false, 0, res.Error
	}
	if res.RowsAffected > 0 {
		return true, toStatus, nil
	}
	var po BikePO
	if err := r.data.db.WithContext(ctx).Select("status").First(&po, "bike_no = ?", bikeNo).Error; err != nil {
		return false, -1, err
	}
	return false, po.Status, nil
}

func (r *bikeRepository) List(ctx context.Context, offset, limit int) ([]*biz.Bike, int64, error) {
	var total int64
	if err := r.data.db.WithContext(ctx).Model(&BikePO{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var pos []BikePO
	if err := r.data.db.WithContext(ctx).
		Order("bike_no ASC").
		Offset(offset).Limit(limit).
		Find(&pos).Error; err != nil {
		return nil, 0, err
	}
	out := make([]*biz.Bike, 0, len(pos))
	for i := range pos {
		out = append(out, toBike(&pos[i]))
	}
	return out, total, nil
}

// ListByStatus 按状态列出车辆（启动自愈扫描骑行中脏状态用）
func (r *bikeRepository) ListByStatus(ctx context.Context, status int32) ([]*biz.Bike, error) {
	var pos []BikePO
	if err := r.data.db.WithContext(ctx).
		Where("status = ?", status).
		Order("bike_no ASC").
		Find(&pos).Error; err != nil {
		return nil, err
	}
	out := make([]*biz.Bike, 0, len(pos))
	for i := range pos {
		out = append(out, toBike(&pos[i]))
	}
	return out, nil
}

func (r *bikeRepository) GeoUpsert(ctx context.Context, bikeNo string, lat, lng float64) error {
	if r.data.redis == nil {
		return nil
	}
	return pkgredis.GeoAdd(ctx, r.data.redis, geoKey, goro.GeoLocation{
		Name:      bikeNo,
		Latitude:  lat,
		Longitude: lng,
	})
}

func (r *bikeRepository) GeoRemove(ctx context.Context, bikeNo string) error {
	if r.data.redis == nil {
		return nil
	}
	return pkgredis.GeoRemove(ctx, r.data.redis, geoKey, bikeNo)
}

func (r *bikeRepository) GeoNearby(ctx context.Context, lat, lng, radiusKm float64, limit int) ([]biz.NearbyBike, error) {
	if r.data.redis == nil {
		return nil, nil
	}
	locs, err := pkgredis.GeoRadius(ctx, r.data.redis, geoKey, lng, lat, radiusKm, limit)
	if err != nil {
		return nil, err
	}
	out := make([]biz.NearbyBike, 0, len(locs))
	for _, loc := range locs {
		out = append(out, biz.NearbyBike{
			BikeNo:     loc.Name,
			DistanceKm: loc.Dist,
			Latitude:   loc.Latitude,
			Longitude:  loc.Longitude,
		})
	}
	return out, nil
}
