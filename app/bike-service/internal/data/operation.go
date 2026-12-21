// Package data 数据访问层：运营区围栏与还车点仓储。
package data

import (
	"context"

	"qingju-bike/app/bike-service/internal/biz"
)

// OperationFencePO 围栏表模型（表 operation_fences）
type OperationFencePO struct {
	ID        int64  `gorm:"primaryKey"`
	Name      string `gorm:"size:64"`
	FenceType string `gorm:"size:16"`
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
	ID        int64  `gorm:"primaryKey"`
	Name      string `gorm:"size:64"`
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

func (r *operationRepository) SaveFence(ctx context.Context, f *biz.OperationFence) error {
	return r.data.db.WithContext(ctx).Create(toFencePO(f)).Error
}

func (r *operationRepository) UpdateFence(ctx context.Context, f *biz.OperationFence) error {
	return r.data.db.WithContext(ctx).Save(toFencePO(f)).Error
}

func (r *operationRepository) DeleteFence(ctx context.Context, id int64) error {
	return r.data.db.WithContext(ctx).Delete(&OperationFencePO{}, id).Error
}

func (r *operationRepository) SaveParkPoint(ctx context.Context, p *biz.ParkPoint) error {
	return r.data.db.WithContext(ctx).Create(toParkPointPO(p)).Error
}

func (r *operationRepository) UpdateParkPoint(ctx context.Context, p *biz.ParkPoint) error {
	return r.data.db.WithContext(ctx).Save(toParkPointPO(p)).Error
}

func (r *operationRepository) DeleteParkPoint(ctx context.Context, id int64) error {
	return r.data.db.WithContext(ctx).Delete(&ParkPointPO{}, id).Error
}

func toFence(po *OperationFencePO) *biz.OperationFence {
	return &biz.OperationFence{
		ID: po.ID, Name: po.Name, FenceType: po.FenceType,
		CenterLat: po.CenterLat, CenterLng: po.CenterLng,
		RadiusM: po.RadiusM,
		MinLat:  po.MinLat, MinLng: po.MinLng, MaxLat: po.MaxLat, MaxLng: po.MaxLng,
		Status: po.Status,
	}
}

func toFencePO(f *biz.OperationFence) *OperationFencePO {
	return &OperationFencePO{
		ID: f.ID, Name: f.Name, FenceType: f.FenceType,
		CenterLat: f.CenterLat, CenterLng: f.CenterLng,
		RadiusM: f.RadiusM,
		MinLat:  f.MinLat, MinLng: f.MinLng, MaxLat: f.MaxLat, MaxLng: f.MaxLng,
		Status: f.Status,
	}
}

func toParkPointPO(p *biz.ParkPoint) *ParkPointPO {
	return &ParkPointPO{
		ID: p.ID, Name: p.Name,
		Latitude: p.Latitude, Longitude: p.Longitude,
		RadiusM: p.RadiusM, Status: p.Status,
	}
}

func toParkPoint(po *ParkPointPO) *biz.ParkPoint {
	return &biz.ParkPoint{
		ID: po.ID, Name: po.Name,
		Latitude: po.Latitude, Longitude: po.Longitude,
		RadiusM: po.RadiusM, Status: po.Status,
	}
}
