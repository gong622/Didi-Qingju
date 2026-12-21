// Package data 演示种子数据：郑州金水区农业路×政七街口周边的运营区围栏、还车点与车辆。
// 幂等：对应表为空时才插入；坐标微调只需改本文件常量。
package data

import (
	"context"
	"time"

	"gorm.io/gorm"
)

// --- 演示坐标常量（gcj02，中心：郑州高林居茶艺餐厅 / 农业路×政七街一带）---

// 运营区围栏策略：以每个还车点为中心生成圆形围栏（半径见下），不再单独维护大围栏
const parkPointFenceRadiusM = 500

// 围栏：circle(centerLat, centerLng, radiusM) / rect(minLat, minLng, maxLat, maxLng)
// 历史大围栏已停用（deploy/sql/bike/0002），种子阶段围栏统一按还车点生成
type fenceSeed struct {
	Name                           string
	FenceType                      string
	CenterLat, CenterLng, RadiusM  float64
	MinLat, MinLng, MaxLat, MaxLng float64
}

// fenceSeeds 由 parkPointSeeds 派生：id = 100 + 还车点序号，见 seedFences

type parkPointSeed struct {
	Name     string
	Lat, Lng float64
}

// 还车点判定半径统一 50 米
var parkPointSeeds = []parkPointSeed{
	{"省汇中心（农业路政七街口）", 34.786302, 113.687333},
	{"富凯大厦", 34.786600, 113.687800},
	{"农业路政七街口南", 34.783000, 113.687300},
	{"关虎屯生活广场", 34.788000, 113.680000},
	{"郑州动物园（花园路农业路）", 34.787300, 113.676500},
	{"农业路经三路口", 34.786900, 113.697000},
	{"政七街丰产路口", 34.791000, 113.687300},
	{"东风渠滨河公园", 34.795000, 113.692000},
	{"郑州动物园东门", 34.788100, 113.677500},
	{"关虎屯地铁站", 34.786100, 113.680600},
	{"正弘城（花园路东风路口）", 34.792800, 113.681000},
	{"东风渠滨河公园东", 34.793900, 113.690800},
	{"高林居茶艺餐厅（政七街店）", 34.786949, 113.687119},
}

// 车辆：编号 QJ0001~QJ0010，散布在还车点附近（偏移约 0~100 米）
var bikeSeeds = []struct {
	No  string
	Lat float64
	Lng float64
}{
	{"QJ0001", 34.786400, 113.687400},
	{"QJ0002", 34.786200, 113.687200},
	{"QJ0003", 34.786700, 113.687900},
	{"QJ0004", 34.788100, 113.680100},
	{"QJ0005", 34.787400, 113.676600},
	{"QJ0006", 34.783100, 113.687400},
	{"QJ0007", 34.787000, 113.697100},
	{"QJ0008", 34.791100, 113.687400},
	{"QJ0009", 34.795100, 113.692100},
	{"QJ0010", 34.786000, 113.674000},
}

const parkPointRadiusM = 50

// seedDemoData 空表时插入演示围栏、还车点、车辆；车辆同步刷入 Redis GEO
func seedDemoData(ctx context.Context, d *Data) {
	if err := seedFences(ctx, d.db); err != nil {
		d.log.WithContext(ctx).Warnf("seed fences: %v", err)
		return
	}
	if err := seedParkPoints(ctx, d.db); err != nil {
		d.log.WithContext(ctx).Warnf("seed park points: %v", err)
		return
	}
	if err := seedBikes(ctx, d); err != nil {
		d.log.WithContext(ctx).Warnf("seed bikes: %v", err)
	}
}

// reconcileGeo 启动时把库中全部车辆坐标重新刷入 Redis GEO（自愈种子跳过、Redis 重启丢数据）
func reconcileGeo(ctx context.Context, d *Data) {
	if d.redis == nil {
		return
	}
	var pos []BikePO
	if err := d.db.WithContext(ctx).Select("bike_no", "latitude", "longitude").Find(&pos).Error; err != nil {
		d.log.WithContext(ctx).Warnf("reconcile geo list bikes: %v", err)
		return
	}
	repo := &bikeRepository{data: d}
	for _, b := range pos {
		if b.Latitude == 0 && b.Longitude == 0 {
			continue
		}
		if err := repo.GeoUpsert(ctx, b.BikeNo, b.Latitude, b.Longitude); err != nil {
			d.log.WithContext(ctx).Warnf("reconcile geo upsert %s: %v", b.BikeNo, err)
		}
	}
}

func seedFences(ctx context.Context, db *gorm.DB) error {
	var count int64
	if err := db.WithContext(ctx).Model(&OperationFencePO{}).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	// 围栏 = 每个还车点为中心的圆形围栏（id = 100 + 还车点序号，与 0002 迁移口径一致）
	pos := make([]OperationFencePO, 0, len(parkPointSeeds))
	for i, s := range parkPointSeeds {
		pos = append(pos, OperationFencePO{
			ID:        int64(101 + i),
			Name:      s.Name + "运营区",
			FenceType: "circle",
			CenterLat: s.Lat,
			CenterLng: s.Lng,
			RadiusM:   parkPointFenceRadiusM,
			Status:    0,
		})
	}
	return db.WithContext(ctx).Create(&pos).Error
}

func seedParkPoints(ctx context.Context, db *gorm.DB) error {
	var count int64
	if err := db.WithContext(ctx).Model(&ParkPointPO{}).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	pos := make([]ParkPointPO, 0, len(parkPointSeeds))
	for i, s := range parkPointSeeds {
		pos = append(pos, ParkPointPO{
			ID: int64(i + 1), Name: s.Name,
			Latitude: s.Lat, Longitude: s.Lng,
			RadiusM: parkPointRadiusM, Status: 0,
		})
	}
	return db.WithContext(ctx).Create(&pos).Error
}

func seedBikes(ctx context.Context, d *Data) error {
	now := time.Now()
	repo := &bikeRepository{data: d}
	// 逐辆补种：库里已有同编号车辆则跳过（兼容历史数据表非空的情况）
	for _, s := range bikeSeeds {
		var count int64
		if err := d.db.WithContext(ctx).Model(&BikePO{}).Where("bike_no = ?", s.No).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			continue
		}
		po := BikePO{
			BikeNo: s.No, Status: 0,
			Battery: 100, Latitude: s.Lat, Longitude: s.Lng, UpdatedAt: now,
		}
		if err := d.db.WithContext(ctx).Create(&po).Error; err != nil {
			return err
		}
		if err := repo.GeoUpsert(ctx, s.No, s.Lat, s.Lng); err != nil {
			d.log.WithContext(ctx).Warnf("seed geo upsert %s: %v", s.No, err)
		}
	}
	return nil
}
