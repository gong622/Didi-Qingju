// Package data 数据访问层：运营区围栏与还车点仓储。
package data

import (
	"context"

	"qingju-bike/app/bike-service/internal/biz"
)

// OperationFencePO 围栏表模型（表 operation_fences）
type OperationFencePO struct {
	ID        int64   `gorm:"primaryKey"`
	Name      string  `gorm:"size:64"`
	FenceType string  `gorm:"size:16"`
	CenterLat float64
	CenterLng float64
	RadiusM   float64
	MinLat    float64
	MinLng    float64
	MaxLat    float64
	MaxLng    float64
	Status    int32
}

func (OperationFencePO) TableName() string { return "operation_fences" }

// ParkPointPO 还车点表模型（表 park_points）
type ParkPointPO struct {
	ID        int64   `gorm:"primaryKey"`
	Name      string  `gorm:"size:64"`
	Latitude  float64
	Longitude float64
	RadiusM   float64
	Status    int32
}

func (ParkPointPO) TableName() string { return "park_points" }

// --- OperationRepo 实现 ---

type operationRepository struct {
	data *Data
}

// NewOperationRepo 构造运营配置仓储
func NewOperationRepo(data *Data) biz.OperationRepo {
	return &operationRepository{data: data}
}

func (r *operationRepository) ListFences(ctx context.Context) ([]*biz.OperationFence, error) {
	var pos []OperationFencePO
	if err := r.data.db.WithContext(ctx).Find(&pos).Error; err != nil {
		return nil, err
	}
	out := make([]*biz.OperationFence, 0, len(pos))
	for i := range pos {
		out = append(out, toFence(&pos[i]))
	}
	return out, nil
}

func (r *operationRepository) ListParkPoints(ctx context.Context) ([]*biz.ParkPoint, error) {
	var pos []ParkPointPO
	if err := r.data.db.WithContext(ctx).Find(&pos).Error; err != nil {
		return nil, err
	}
	out := make([]*biz.ParkPoint, 0, len(pos))
	for i := range pos {
		out = append(out, toParkPoint(&pos[i]))
	}
	return out, nil
}

func toFence(po *OperationFencePO) *biz.OperationFence {
	return &biz.OperationFence{
		ID: po.ID, Name: po.Name, FenceType: po.FenceType,
		CenterLat: po.CenterLat, CenterLng: po.CenterLng,
		RadiusM: po.RadiusM,
		MinLat: po.MinLat, MinLng: po.MinLng, MaxLat: po.MaxLat, MaxLng: po.MaxLng,
		Status: po.Status,
	}
}

func toParkPoint(po *ParkPointPO) *biz.ParkPoint {
	return &biz.ParkPoint{
		ID: po.ID, Name: po.Name,
		Latitude: po.Latitude, Longitude: po.Longitude,
		RadiusM: po.RadiusM, Status: po.Status,
	}
}
