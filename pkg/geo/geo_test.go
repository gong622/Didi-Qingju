// Package geo 地理计算单元测试。
package geo

import (
	"math"
	"testing"
)

// TestDistanceKnownPoints 校验 haversine 距离与已知参考值一致
// 参考：郑州二七塔（34.7530, 113.6654）到郑州东站（34.7530 偏移用同纬度简化）不做精确地标，
// 采用自洽参考：赤道上经度差 1° ≈ 111.19km（地球半径 6371km）。
func TestDistanceKnownPoints(t *testing.T) {
	// 同一点 → 0
	a := Point{Latitude: 34.786302, Longitude: 113.687333}
	if d := Distance(a, a); d != 0 {
		t.Fatalf("same point distance = %f, want 0", d)
	}
	// 赤道经度差 1° → 约 111.19km（±0.5km）
	p1 := Point{Latitude: 0, Longitude: 100}
	p2 := Point{Latitude: 0, Longitude: 101}
	d := Distance(p1, p2)
	if math.Abs(d-111.19) > 0.5 {
		t.Fatalf("distance for 1° lon at equator = %f, want ~111.19", d)
	}
	// 对称性
	if math.Abs(Distance(p1, p2)-Distance(p2, p1)) > 1e-9 {
		t.Fatal("distance should be symmetric")
	}
}

func TestCircleFenceContains(t *testing.T) {
	f := CircleFence{Center: Point{Latitude: 34.786302, Longitude: 113.687333}, RadiusKm: 1.0}

	// 圆心内
	if !f.Contains(f.Center) {
		t.Fatal("center should be inside")
	}
	// 约 1km 外（纬度差 0.009°）→ 边界外
	outside := Point{Latitude: 34.786302 + 0.009, Longitude: 113.687333}
	if f.Contains(outside) {
		t.Fatalf("point ~1km away should be outside, d=%f", Distance(f.Center, outside))
	}
	// 半径为 0 时仅圆心包含
	zero := CircleFence{Center: f.Center, RadiusKm: 0}
	if !zero.Contains(f.Center) {
		t.Fatal("zero radius should still contain center")
	}
}

func TestRectFenceContains(t *testing.T) {
	f := RectFence{
		Min: Point{Latitude: 34.78, Longitude: 113.69},
		Max: Point{Latitude: 34.79, Longitude: 113.70},
	}
	cases := []struct {
		p    Point
		want bool
	}{
		{Point{Latitude: 34.785, Longitude: 113.695}, true},   // 内部
		{Point{Latitude: 34.78, Longitude: 113.69}, true},     // 左下角点（含边界）
		{Point{Latitude: 34.79, Longitude: 113.70}, true},     // 右上角点（含边界）
		{Point{Latitude: 34.7799, Longitude: 113.695}, false}, // 纬度低于 min
		{Point{Latitude: 34.785, Longitude: 113.7001}, false}, // 经度高于 max
	}
	for _, c := range cases {
		if got := f.Contains(c.p); got != c.want {
			t.Fatalf("Contains(%v) = %v, want %v", c.p, got, c.want)
		}
	}
}
