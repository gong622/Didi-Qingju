// Package biz 业务逻辑层：运营配置（节假日日历、挪车费）领域模型与用例。
package biz

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"qingju-bike/pkg/auth"
	"qingju-bike/pkg/errors"
)

// operation_settings 表的配置键
const (
	SettingsKeyHolidayDates   = "holiday_dates"         // JSON 数组，CST 日期 YYYY-MM-DD
	SettingsKeyForceReturnFee = "force_return_fee_cent" // 十进制整数（分）
	SettingsKeyFeePlan        = "fee_plan"              // JSON 计费参数（FeePlan）
)

// OperationSettings 运营配置快照
type OperationSettings struct {
	HolidayDates       []string // 法定节假日（YYYY-MM-DD）
	ForceReturnFeeCent int64    // 强制还车挪车费（分）
	FeePlan            FeePlan  // 计费参数（缺省用内置默认）
}

// SettingsRepo 运营配置仓储（可选依赖：main 装配后经 AttachSettings 注入；nil 时仅内存态可用）
type SettingsRepo interface {
	GetAll(ctx context.Context) (map[string]string, error)
	Save(ctx context.Context, key, value string) error
}

// AttachSettings 注入运营配置仓储（返回用例本身便于链式调用）
func (uc *OrderUseCase) AttachSettings(repo SettingsRepo) *OrderUseCase {
	uc.settings = repo
	return uc
}

// InitSettings 启动时从仓储加载配置并应用到内存；仓储未注入或无记录时保持默认值
func (uc *OrderUseCase) InitSettings(ctx context.Context) error {
	if uc.settings == nil {
		return nil
	}
	raw, err := uc.settings.GetAll(ctx)
	if err != nil {
		return err
	}
	s := parseSettings(raw)
	applySettings(s)
	uc.log.WithContext(ctx).Infof("operation settings loaded: holidays=%d force_fee_cent=%d fee_plan(weekday_base=%d unit=%d/%dmin min_charge=%d)",
		len(s.HolidayDates), s.ForceReturnFeeCent, s.FeePlan.WeekdayBaseFeeCent, s.FeePlan.UnitFeeCent, s.FeePlan.UnitDurationMinute, s.FeePlan.MinChargeCent)
	return nil
}

// GetSettings 查询运营配置（admin）
func (uc *OrderUseCase) GetSettings(ctx context.Context) (*OperationSettings, error) {
	if !auth.IsAdmin(ctx) {
		return nil, auth.PermissionDeniedErr()
	}
	if uc.settings == nil {
		return defaultSettings(), nil
	}
	raw, err := uc.settings.GetAll(ctx)
	if err != nil {
		return nil, errors.Internal("get settings: %v", err)
	}
	return parseSettings(raw), nil
}

// SetHolidayDates 下发法定节假日（admin）：持久化并热更新内存
func (uc *OrderUseCase) SetHolidayDates(ctx context.Context, dates []string) (*OperationSettings, error) {
	if !auth.IsAdmin(ctx) {
		return nil, auth.PermissionDeniedErr()
	}
	for _, d := range dates {
		if _, err := time.Parse("2006-01-02", d); err != nil {
			return nil, errors.BadRequest("invalid holiday date %q, want YYYY-MM-DD", d)
		}
	}
	if err := uc.saveSetting(ctx, SettingsKeyHolidayDates, mustJSON(dates)); err != nil {
		return nil, err
	}
	SetHolidayDates(dates)
	return uc.currentSettings(ctx)
}

// SetForceReturnFee 下发强制还车挪车费（分，admin）：持久化并热更新内存
func (uc *OrderUseCase) SetForceReturnFee(ctx context.Context, feeCent int64) (*OperationSettings, error) {
	if !auth.IsAdmin(ctx) {
		return nil, auth.PermissionDeniedErr()
	}
	if feeCent < 0 {
		return nil, errors.BadRequest("force return fee must be >= 0")
	}
	if err := uc.saveSetting(ctx, SettingsKeyForceReturnFee, formatInt(feeCent)); err != nil {
		return nil, err
	}
	SetForceReturnFeeCent(feeCent)
	return uc.currentSettings(ctx)
}

// SetFeePlan 下发计费参数（admin）：持久化并热更新内存
func (uc *OrderUseCase) SetFeePlan(ctx context.Context, plan FeePlan) (*OperationSettings, error) {
	if !auth.IsAdmin(ctx) {
		return nil, auth.PermissionDeniedErr()
	}
	if err := SetFeePlanSnapshot(plan); err != nil {
		return nil, err
	}
	if err := uc.saveSetting(ctx, SettingsKeyFeePlan, mustJSON(plan)); err != nil {
		return nil, err
	}
	return uc.currentSettings(ctx)
}

// saveSetting 落库（仓储未注入时仅内存态，骨架期单服务联调允许）
func (uc *OrderUseCase) saveSetting(ctx context.Context, key, value string) error {
	if uc.settings == nil {
		return nil
	}
	if err := uc.settings.Save(ctx, key, value); err != nil {
		return errors.Internal("save setting %s: %v", key, err)
	}
	return nil
}

// currentSettings 读取当前生效配置（仅供已通过 admin 鉴权的内部路径使用，勿导出）
func (uc *OrderUseCase) currentSettings(ctx context.Context) (*OperationSettings, error) {
	if uc.settings == nil {
		return defaultSettings(), nil
	}
	raw, err := uc.settings.GetAll(ctx)
	if err != nil {
		return nil, errors.Internal("get settings: %v", err)
	}
	return parseSettings(raw), nil
}

// defaultSettings 默认配置（与骨架期硬编码行为一致）
func defaultSettings() *OperationSettings {
	return &OperationSettings{HolidayDates: []string{}, ForceReturnFeeCent: ForceReturnFeeCent, FeePlan: DefaultFeePlan()}
}

// parseSettings 从 key/value 原始数据解析配置，缺省项回落默认值
func parseSettings(raw map[string]string) *OperationSettings {
	s := defaultSettings()
	if v, ok := raw[SettingsKeyForceReturnFee]; ok && v != "" {
		if n, err := parseInt(v); err == nil && n >= 0 {
			s.ForceReturnFeeCent = n
		}
	}
	if v, ok := raw[SettingsKeyHolidayDates]; ok && v != "" {
		var dates []string
		if err := json.Unmarshal([]byte(v), &dates); err == nil {
			s.HolidayDates = dates
		}
	}
	if v, ok := raw[SettingsKeyFeePlan]; ok && v != "" {
		var plan FeePlan
		if err := json.Unmarshal([]byte(v), &plan); err == nil {
			s.FeePlan = plan
		}
	}
	return s
}

// applySettings 将配置应用到包级内存状态（计费纯函数读取）
func applySettings(s *OperationSettings) {
	SetHolidayDates(s.HolidayDates)
	SetForceReturnFeeCent(s.ForceReturnFeeCent)
	// 快照非法字段整体拒绝，保持旧值；启动期配置脏数据不应阻断服务
	if err := SetFeePlanSnapshot(s.FeePlan); err != nil {
		// 上层 logger 不可达，仅保留默认值并忽略（正常路径由 InitSettings 日志暴露）
		_ = err
	}
}

func mustJSON(v interface{}) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func parseInt(s string) (int64, error) {
	return strconv.ParseInt(s, 10, 64)
}

func formatInt(n int64) string {
	return strconv.FormatInt(n, 10)
}
