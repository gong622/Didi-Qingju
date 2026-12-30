// Package test order-service 运营配置化单元测试。
package test

import (
	"context"
	"testing"
	"time"

	v1 "qingju-bike/api/order/v1"
	"qingju-bike/app/order-service/internal/biz"
	"qingju-bike/pkg/auth"
)

// memorySettingsRepo 内存运营配置仓储
type memorySettingsRepo struct {
	data map[string]string
}

func (m *memorySettingsRepo) GetAll(ctx context.Context) (map[string]string, error) {
	out := make(map[string]string, len(m.data))
	for k, v := range m.data {
		out[k] = v
	}
	return out, nil
}

func (m *memorySettingsRepo) Save(ctx context.Context, key, value string) error {
	m.data[key] = value
	return nil
}

func adminCtx() context.Context {
	return auth.WithRole(context.Background(), auth.RoleAdmin)
}

func TestSettingsRoundTripAndInit(t *testing.T) {
	repo := &memorySettingsRepo{data: map[string]string{}}
	uc := biz.NewOrderUseCase(&memoryOrderRepo{orders: map[int64]*biz.Order{}}, nil, nil, nil, newTestLogger()).
		AttachSettings(repo)

	cfg, err := uc.SetHolidayDates(adminCtx(), []string{"2027-01-01"})
	if err != nil {
		t.Fatalf("set holiday dates: %v", err)
	}
	if len(cfg.HolidayDates) != 1 || cfg.HolidayDates[0] != "2027-01-01" {
		t.Fatalf("unexpected config: %+v", cfg)
	}
	if !biz.IsHolidayRate(timeAt("2027-01-01")) {
		t.Fatalf("holiday rate not applied in memory")
	}

	cfg, err = uc.SetForceReturnFee(adminCtx(), 1500)
	if err != nil {
		t.Fatalf("set force return fee: %v", err)
	}
	if cfg.ForceReturnFeeCent != 1500 || biz.CurrentForceReturnFeeCent() != 1500 {
		t.Fatalf("force fee not applied: %+v current=%d", cfg, biz.CurrentForceReturnFeeCent())
	}

	// 新用例（模拟服务重启）从仓储初始化后配置生效
	defer biz.SetForceReturnFeeCent(biz.ForceReturnFeeCent)
	defer biz.SetHolidayDates(nil)
	uc2 := biz.NewOrderUseCase(&memoryOrderRepo{orders: map[int64]*biz.Order{}}, nil, nil, nil, newTestLogger()).
		AttachSettings(repo)
	if err := uc2.InitSettings(context.Background()); err != nil {
		t.Fatalf("init settings: %v", err)
	}
	if !biz.IsHolidayRate(timeAt("2027-01-01")) {
		t.Fatalf("holiday rate not restored after init")
	}
	if biz.CurrentForceReturnFeeCent() != 1500 {
		t.Fatalf("force fee not restored after init: %d", biz.CurrentForceReturnFeeCent())
	}
}

func TestSettingsRejectNonAdmin(t *testing.T) {
	uc := biz.NewOrderUseCase(&memoryOrderRepo{orders: map[int64]*biz.Order{}}, nil, nil, nil, newTestLogger()).
		AttachSettings(&memorySettingsRepo{data: map[string]string{}})
	if _, err := uc.SetHolidayDates(context.Background(), []string{"2027-01-01"}); err == nil {
		t.Fatalf("non-admin set holiday dates should be denied")
	}
	if _, err := uc.SetForceReturnFee(context.Background(), 1500); err == nil {
		t.Fatalf("non-admin set force fee should be denied")
	}
}

func TestSettingsValidateInput(t *testing.T) {
	uc := biz.NewOrderUseCase(&memoryOrderRepo{orders: map[int64]*biz.Order{}}, nil, nil, nil, newTestLogger()).
		AttachSettings(&memorySettingsRepo{data: map[string]string{}})
	if _, err := uc.SetHolidayDates(adminCtx(), []string{"2027/01/01"}); err == nil {
		t.Fatalf("invalid date format should be rejected")
	}
	if _, err := uc.SetForceReturnFee(adminCtx(), -1); err == nil {
		t.Fatalf("negative force fee should be rejected")
	}
}

func TestSettingsDefaultsWhenNoRepo(t *testing.T) {
	uc := biz.NewOrderUseCase(&memoryOrderRepo{orders: map[int64]*biz.Order{}}, nil, nil, nil, newTestLogger())
	cfg, err := uc.GetSettings(adminCtx())
	if err != nil {
		t.Fatalf("get settings: %v", err)
	}
	if cfg.ForceReturnFeeCent != biz.ForceReturnFeeCent || cfg.HolidayDates == nil {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
}

// timeAt 构造东八区时刻
func timeAt(date string) time.Time {
	tm, err := time.ParseInLocation("2006-01-02 15:04", date+" 10:00", time.FixedZone("CST", 8*3600))
	if err != nil {
		panic(err)
	}
	return tm
}

// 确认生成的 proto 类型可用（编译期校验，避免管理 RPC 字段漏生成）
var _ = v1.OrderConfig{}

// 计费参数配置化：下发后 CalculateFee/最低收费立即按新快照生效，非法快照整体拒绝
func TestFeePlanHotUpdate(t *testing.T) {
	repo := &memorySettingsRepo{data: map[string]string{}}
	uc := biz.NewOrderUseCase(&memoryOrderRepo{orders: map[int64]*biz.Order{}}, nil, nil, nil, newTestLogger()).
		AttachSettings(repo)
	ctx := adminCtx()
	start := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC) // 周一（工作日档）

	// 默认快照：1.5 元起步 + 每 15 分钟 1 元 → 45 分钟 = 150 + 100 = 250
	if got := biz.CalculateFee(start, 45); got != 250 {
		t.Fatalf("default fee = %d, want 250", got)
	}

	// 下发新参数：起步 2 元、每 15 分钟 1.2 元 → 45 分钟 = 200 + 120 = 320
	plan := biz.DefaultFeePlan()
	plan.WeekdayBaseFeeCent = 200
	plan.UnitFeeCent = 120
	if _, err := uc.SetFeePlan(ctx, plan); err != nil {
		t.Fatalf("set fee plan: %v", err)
	}
	if got := biz.CalculateFee(start, 45); got != 320 {
		t.Fatalf("fee after hot update = %d, want 320", got)
	}

	// 重启加载语义：InitSettings 从仓储读回并应用
	uc2 := biz.NewOrderUseCase(&memoryOrderRepo{orders: map[int64]*biz.Order{}}, nil, nil, nil, newTestLogger()).
		AttachSettings(repo)
	if err := uc2.InitSettings(context.Background()); err != nil {
		t.Fatalf("init settings: %v", err)
	}
	if got := biz.CalculateFee(start, 45); got != 320 {
		t.Fatalf("fee after reload = %d, want 320", got)
	}

	// 非法快照（cap < base）整体拒绝，旧快照保持生效
	bad := biz.DefaultFeePlan()
	bad.WeekdayBaseFeeCent = 9999
	bad.WeekdayCapCent = 100
	if err := biz.SetFeePlanSnapshot(bad); err == nil {
		t.Fatal("expected invalid fee plan to be rejected")
	}
	if got := biz.CalculateFee(start, 45); got != 320 {
		t.Fatalf("fee should stay 320 after rejected plan, got %d", got)
	}
}
