// Package test bike-service 单元测试。
package test

import (
	"context"
	"testing"

	"qingju-bike/app/bike-service/internal/biz"
)

type errNotFound struct{}

func (errNotFound) Error() string { return "not found" }

type memoryBikeRepo struct {
	bikes map[string]*biz.Bike
}

func (m *memoryBikeRepo) Save(ctx context.Context, b *biz.Bike) error {
	m.bikes[b.BikeNo] = b
	return nil
}

func (m *memoryBikeRepo) FindByNo(ctx context.Context, bikeNo string) (*biz.Bike, error) {
	if b, ok := m.bikes[bikeNo]; ok {
		return b, nil
	}
	return nil, errNotFound{}
}

func (m *memoryBikeRepo) UpdateStatus(ctx context.Context, bikeNo string, status int32, lat, lng float64) error {
	if b, ok := m.bikes[bikeNo]; ok {
		b.Status = status
		b.Latitude = lat
		b.Longitude = lng
	}
	return nil
}

func (m *memoryBikeRepo) List(ctx context.Context, offset, limit int) ([]*biz.Bike, int64, error) {
	out := make([]*biz.Bike, 0)
	for _, b := range m.bikes {
		out = append(out, b)
	}
	return out, int64(len(out)), nil
}

func (m *memoryBikeRepo) GeoUpsert(ctx context.Context, bikeNo string, lat, lng float64) error {
	return nil
}
func (m *memoryBikeRepo) GeoRemove(ctx context.Context, bikeNo string) error { return nil }
func (m *memoryBikeRepo) GeoNearby(ctx context.Context, lat, lng, radiusKm float64, limit int) ([]biz.NearbyBike, error) {
	return nil, nil
}

func TestReportStatusAndScan(t *testing.T) {
	uc := biz.NewBikeUseCase(&memoryBikeRepo{bikes: map[string]*biz.Bike{}}, newTestLogger())
	ctx := context.Background()

	if _, err := uc.Create(ctx, "BJ001", 88.5, 39.99, 116.47); err != nil {
		t.Fatalf("create bike: %v", err)
	}

	if err := uc.ReportStatus(ctx, "BJ001", biz.StatusRiding, 39.995, 116.475); err != nil {
		t.Fatalf("report status: %v", err)
	}

	b, err := uc.Scan(ctx, "BJ001")
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if b.Status != biz.StatusRiding {
		t.Fatalf("status = %d, want %d", b.Status, biz.StatusRiding)
	}
}

func TestScanUnknownBike(t *testing.T) {
	uc := biz.NewBikeUseCase(&memoryBikeRepo{bikes: map[string]*biz.Bike{}}, newTestLogger())
	if _, err := uc.Scan(context.Background(), "NOPE"); err == nil {
		t.Fatal("expected scan unknown bike to fail")
	}
}
