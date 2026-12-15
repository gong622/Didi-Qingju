// Package geo 提供地理计算：haversine 距离、电子围栏校验。
package geo

import "math"

const earthRadiusKm = 6371.0

// Point 经纬度坐标
type Point struct {
	Latitude  float64
	Longitude float64
}

// Distance 计算两点球面距离（km）
func Distance(a, b Point) float64 {
	lat1 := toRad(a.Latitude)
	lat2 := toRad(b.Latitude)
	dLat := lat2 - lat1
	dLng := toRad(b.Longitude - a.Longitude)

	h := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1)*math.Cos(lat2)*math.Sin(dLng/2)*math.Sin(dLng/2)
	c := 2 * math.Atan2(math.Sqrt(h), math.Sqrt(1-h))
	return earthRadiusKm * c
}

// CircleFence 圆形电子围栏
type CircleFence struct {
	Center   Point
	RadiusKm float64
}

// Contains 判断点是否在圆形围栏内
func (f CircleFence) Contains(p Point) bool {
	return Distance(f.Center, p) <= f.RadiusKm
}

// RectFence 矩形电子围栏（min/max 两角点）
type RectFence struct {
	Min Point
	Max Point
}

// Contains 判断点是否在矩形围栏内
func (f RectFence) Contains(p Point) bool {
	return p.Latitude >= f.Min.Latitude && p.Latitude <= f.Max.Latitude &&
		p.Longitude >= f.Min.Longitude && p.Longitude <= f.Max.Longitude
}

func toRad(deg float64) float64 {
	return deg * math.Pi / 180
}
