// Package biz 业务逻辑层：运营区围栏与还车点领域模型。
package biz

import (
	"context"

	"github.com/go-kratos/kratos/v2/log"

	"qingju-bike/pkg/errors"
	"qingju-bike/pkg/geo"
)

// 围栏类型
const (
	FenceTypeCircle = "circle"
	FenceTypeRect   = "rect"
)

// OperationFence 运营区围栏实体
type OperationFence struct {
	ID        int64
	Name      string
	FenceType string // circle / rect
	CenterLat float64
	CenterLng float64
	RadiusM   float64 // 圆形围栏半径（米）
	MinLat    float64
	MinLng    float64
	MaxLat    float64
	MaxLng    float64
	Status    int32 // 0=启用 1=停用
}

// ParkPoint 还车点实体
type ParkPoint struct {
	ID        int64
	Name      string
	Latitude  float64
	Longitude float64
	RadiusM   float64 // 判定半径（米）
	Status    int32   // 0=启用 1=停用
}

// OperationRepo 运营配置数据访问接口
type OperationRepo interface {
	ListFences(ctx context.Context) ([]*OperationFence, error)
	ListParkPoints(ctx context.Context) ([]*ParkPoint, error)
}

// LocationCheck 位置校验结果
type LocationCheck struct {
	InArea        bool    // 是否在运营区内
	Parkable      bool    // 是否可还车（在还车点半径内）
	NearestName   string  // 最近还车点名称
	NearestDistM  float64 // 距最近还车点的距离（米）
}

// OperationUseCase 运营区用例
type OperationUseCase struct {
	repo OperationRepo
	log  *log.Helper
}

// NewOperationUseCase 构造用例
func NewOperationUseCase(repo OperationRepo, logger log.Logger) *OperationUseCase {
	return &OperationUseCase{repo: repo, log: log.NewHelper(log.With(logger, "module", "biz/operation"))}
}

// ListFences 围栏列表（仅启用项）
func (uc *OperationUseCase) ListFences(ctx context.Context) ([]*OperationFence, error) {
	fences, err := uc.repo.ListFences(ctx)
	if err != nil {
		return nil, errors.Internal("list fences: %v", err)
	}
	return filterEnabled(fences, func(f *OperationFence) bool { return f.Status == 0 }), nil
}

// ListParkPoints 还车点列表（仅启用项）
func (uc *OperationUseCase) ListParkPoints(ctx context.Context) ([]*ParkPoint, error) {
	points, err := uc.repo.ListParkPoints(ctx)
	if err != nil {
		return nil, errors.Internal("list park points: %v", err)
	}
	return filterEnabled(points, func(p *ParkPoint) bool { return p.Status == 0 }), nil
}

// InOperationArea 判断坐标是否落在任一启用围栏内
func (uc *OperationUseCase) InOperationArea(ctx context.Context, lat, lng float64) (bool, error) {
	fences, err := uc.ListFences(ctx)
	if err != nil {
		return false, err
	}
	p := geo.Point{Latitude: lat, Longitude: lng}
	for _, f := range fences {
		if fenceContains(f, p) {
			return true, nil
		}
	}
	return false, nil
}

// Parkable 判断坐标是否可还车（落在任一还车点判定半径内），并返回最近还车点信息
func (uc *OperationUseCase) Parkable(ctx context.Context, lat, lng float64) (ok bool, name string, distM float64, err error) {
	points, err := uc.ListParkPoints(ctx)
	if err != nil {
		return false, "", 0, err
	}
	p := geo.Point{Latitude: lat, Longitude: lng}
	ok = false
	distM = -1
	for _, pt := range points {
		d := geo.Distance(p, geo.Point{Latitude: pt.Latitude, Longitude: pt.Longitude}) * 1000
		if distM < 0 || d < distM {
			distM = d
			name = pt.Name
		}
		if d <= pt.RadiusM {
			ok = true
		}
	}
	return ok, name, distM, nil
}

// ValidateLocation 综合校验：运营区内判定 + 还车点判定
func (uc *OperationUseCase) ValidateLocation(ctx context.Context, lat, lng float64) (*LocationCheck, error) {
	inArea, err := uc.InOperationArea(ctx, lat, lng)
	if err != nil {
		return nil, err
	}
	parkable, name, dist, err := uc.Parkable(ctx, lat, lng)
	if err != nil {
		return nil, err
	}
	return &LocationCheck{
		InArea:       inArea,
		Parkable:     parkable,
		NearestName:  name,
		NearestDistM: dist,
	}, nil
}

// fenceContains 单个围栏包含判定（按类型分派到 pkg/geo 现成算法）
func fenceContains(f *OperationFence, p geo.Point) bool {
	switch f.FenceType {
	case FenceTypeCircle:
		cf := geo.CircleFence{
			Center:   geo.Point{Latitude: f.CenterLat, Longitude: f.CenterLng},
			RadiusKm: f.RadiusM / 1000,
		}
		return cf.Contains(p)
	case FenceTypeRect:
		rf := geo.RectFence{
			Min: geo.Point{Latitude: f.MinLat, Longitude: f.MinLng},
			Max: geo.Point{Latitude: f.MaxLat, Longitude: f.MaxLng},
		}
		return rf.Contains(p)
	default:
		return false
	}
}

// filterEnabled 通用启用过滤
func filterEnabled[T any](items []T, enabled func(T) bool) []T {
	out := make([]T, 0, len(items))
	for _, it := range items {
		if enabled(it) {
			out = append(out, it)
		}
	}
	return out
}
