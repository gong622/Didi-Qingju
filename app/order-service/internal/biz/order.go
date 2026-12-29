// Package biz 业务逻辑层：订单领域模型与用例。
package biz

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/go-kratos/kratos/v2/log"

	"qingju-bike/pkg/errors"
	"qingju-bike/pkg/idgen"
)

// 订单状态
const (
	OrderStatusRiding    int32 = 0 // 骑行中
	OrderStatusFinished  int32 = 1 // 已完成
	OrderStatusCancelled int32 = 2 // 已取消
)

// 订单支付状态
const (
	OrderPayStatusUnpaid int32 = 0 // 待支付
	OrderPayStatusPaid   int32 = 1 // 已支付
)

// Order 订单领域实体
type Order struct {
	ID              int64
	UserID          int64
	BikeNo          string
	Status          int32
	StartLatitude   float64
	StartLongitude  float64
	EndLatitude     float64
	EndLongitude    float64
	StartTime       time.Time
	EndTime         time.Time
	DurationMinutes int64
	FeeCent         int64       // 计费金额（分，券/卡抵扣前）
	DiscountCent    int64       // 优惠券/骑行卡抵扣金额（分，0=无抵扣）
	UserCouponID    int64       // 使用的用户券 ID（0=未用券）
	RideCardID      int64       // 使用的用户骑行卡 ID（0=未用卡；与优惠券互斥）
	HandlingFeeCent int64       // 挪车费（分，强制还车时收取，0=正常还车）
	PayStatus       int32       // 0=待支付 1=已支付
	PaymentID       int64       // 关联支付单 ID（未创建时为 0）
}

// RideFeeParams 骑行卡权益计算的订单档位计费参数（分/分钟）。
// 免费时长以卡套餐 free_minutes 为唯一事实源（activity 按此自行计算免费节点费用），
// 不再在 order 侧维护 RideCardFreeMinutes 硬编码，消除双份配置漂移。
type RideFeeParams struct {
	BaseFeeCent        int64 // 当前档位起步价（含 BaseDurationMinute）
	CapCent            int64 // 当前档位封顶
	BaseDurationMinute int64 // 起步包含时长（分钟）
	UnitDurationMinute int64 // 超时计费周期（分钟，向上取整）
	UnitFeeCent        int64 // 每计费周期费用
}

// ForceReturnFeeCent 强制还车挪车费默认值（不在还车点/运营区外还车时加收，默认 10 元）。
// 实际取值可经运营配置下发（operation_settings 表 force_return_fee_cent 键），见 settings.go。
const ForceReturnFeeCent = 1000

// SetForceReturnFeeCent 更新当前生效的挪车费（运营下发与测试使用）
func SetForceReturnFeeCent(cent int64) {
	forceFeeMu.Lock()
	forceFeeValue = cent
	forceFeeMu.Unlock()
}

// CurrentForceReturnFeeCent 当前生效的挪车费（分）
func CurrentForceReturnFeeCent() int64 {
	forceFeeMu.RLock()
	defer forceFeeMu.RUnlock()
	return forceFeeValue
}

// PayAmount 实付金额（分）= 计费 - 抵扣（不足最低收费按最低收费计）+ 挪车费。
// 骑行卡权益全额免单且无挪车费时不收最低费用（应收 0，不建支付单）。
func (o *Order) PayAmount() int64 {
	d := o.DiscountCent
	if d > o.FeeCent {
		d = o.FeeCent
	}
	pay := o.FeeCent - d
	if o.RideCardID > 0 && pay <= 0 && o.HandlingFeeCent == 0 {
		return 0
	}
	minCharge := CurrentFeePlan().MinChargeCent
	if pay < minCharge {
		pay = minCharge
	}
	return pay + o.HandlingFeeCent
}

// OrderRepo 数据访问接口
type OrderRepo interface {
	Save(ctx context.Context, o *Order) error
	FindByID(ctx context.Context, id int64) (*Order, error)
	Update(ctx context.Context, o *Order) error
	// UpdateWithStatusCheck 带前置状态的 CAS 更新：仅当库中 status == fromStatus 时写入
	UpdateWithStatusCheck(ctx context.Context, o *Order, fromStatus int32) (bool, error)
	// UpdateWithPayStatusCheck 带前置支付状态的 CAS 更新：仅当 pay_status == fromStatus 时写入
	UpdateWithPayStatusCheck(ctx context.Context, o *Order, fromStatus int32) (bool, error)
	ListByUser(ctx context.Context, userID int64, offset, limit int) ([]*Order, int64, error)
	ListStaleRiding(ctx context.Context, before time.Time, limit int) ([]*Order, error)
	FindActiveByBikeNo(ctx context.Context, bikeNo string) (*Order, error)
}

// BikeInfo 跨服务拉取的车辆摘要
type BikeInfo struct {
	BikeNo    string
	Status    int32
	Latitude  float64 // 最后上报坐标（自动结算按车辆当前位置还车用）
	Longitude float64
}

// LocationCheck 跨服务位置校验结果（bike-service 返回）
type LocationCheck struct {
	InArea       bool    // 是否在运营区内
	Parkable     bool    // 是否可还车（在还车点半径内）
	NearestName  string  // 最近还车点名称
	NearestDistM float64 // 距最近还车点距离（米）
}

// BikeClient bike-service gRPC 客户端接口（data 层实现；nil 表示未配置、跳过跨服务调用）
type BikeClient interface {
	GetBike(ctx context.Context, bikeNo string) (*BikeInfo, error)
	// TryLockBike 原子抢占车辆状态（防同一辆车并发双开）
	TryLockBike(ctx context.Context, bikeNo string, fromStatus, toStatus int32) (bool, error)
	SetBikeStatus(ctx context.Context, bikeNo string, status int32) error
	SetBikeStatusAt(ctx context.Context, bikeNo string, status int32, lat, lng float64) error
	ValidateLocation(ctx context.Context, lat, lng float64) (*LocationCheck, error)
}

// PaymentClient payment-service gRPC 客户端接口
type PaymentClient interface {
	CreatePayment(ctx context.Context, orderID, userID int64, channel, bizType string, amountCent int64) (paymentID int64, payParams string, err error)
	// ClosePayment 关闭待支付支付单（骑行卡抵扣后作废原支付单）；弱依赖，失败由调用方记日志降级
	ClosePayment(ctx context.Context, paymentID int64, reason string) error
	// QueryDeposit 查询用户是否已缴押金（押金在存）。开锁建单前置强校验：调用失败同样拦截，不放行
	QueryDeposit(ctx context.Context, userID int64) (bool, error)
	// ReleaseDeposit 退还用户押金（全额退）。订单正常结算后调用；弱依赖，失败由调用方记日志待补偿
	ReleaseDeposit(ctx context.Context, userID int64, reason string) error
}

// CouponInfo 跨服务核销返回的券模板摘要
type CouponInfo struct {
	CouponID      int64
	Title         string
	AmountCent    int64 // 抵扣金额（分）
	ThresholdCent int64 // 使用门槛（分）
}

// CardBenefit 跨服务应用骑行卡权益的结果
type CardBenefit struct {
	Applied        bool
	UserRideCardID int64
	CardTitle      string
	DiscountCent   int64
}

// ActivityClient activity-service gRPC 客户端接口（data 层实现；nil 表示未配置、不可用券）
type ActivityClient interface {
	// UseCoupon 核销用户券（activity-service 校验归属/状态/有效期/门槛并原子置已使用），返回券模板摘要
	UseCoupon(ctx context.Context, userCouponID, userID, orderAmountCent int64) (*CouponInfo, error)
	// ApplyRideCardBenefit 结算时应用骑行卡权益：选卡+算抵扣+原子扣次。
	// feeFreeCent 为免费时长节点的计费金额（按 RideCardFreeMinutes 计算）。
	// Deprecated: 免费时长以卡套餐为唯一事实源，改传 feeParams（当前订单档位计费参数），
	// activity 按每张卡的 free_minutes 自行计算免费节点费用。
	ApplyRideCardBenefit(ctx context.Context, userID, orderID, minutes, feeCent int64, feeParams *RideFeeParams) (*CardBenefit, error)
}

// OrderUseCase 订单用例
type OrderUseCase struct {
	repo     OrderRepo
	bike     BikeClient     // 可为 nil（弱依赖）
	payment  PaymentClient  // 可为 nil（弱依赖）
	activity ActivityClient // 可为 nil（弱依赖：未配置时用券结算直接报错）
	settings SettingsRepo   // 可为 nil（运营配置仓储，经 AttachSettings 注入）
	log      *log.Helper
}

// NewOrderUseCase 构造用例
func NewOrderUseCase(repo OrderRepo, bike BikeClient, payment PaymentClient, activity ActivityClient, logger log.Logger) *OrderUseCase {
	return &OrderUseCase{
		repo:     repo,
		bike:     bike,
		payment:  payment,
		activity: activity,
		log:      log.NewHelper(log.With(logger, "module", "biz/order")),
	}
}

// 计费规则默认值（2026-12 调价基准：开锁时刻规则生效，中途调价不影响当前订单）：
// 人力单车——工作日 1.5 元含 30 分钟，超后每 15 分钟 1 元，封顶 15 元；
// 周末/法定节假日 1.8 元含 30 分钟，超后每 15 分钟 1 元，封顶 18 元；
// 时长向上取整到计费周期；结算后不足最低收费按最低收费计。
// 参数可经管理端 SetFeePlan 运营下发（持久化 + 热更新），缺省回落到此处。
const (
	baseDurationMinute = 30
	unitFeeCent        = 100
	unitDurationMinute = 15

	weekdayBaseFeeCent = 150  // 工作日起步价（分）
	weekdayCapCent     = 1500 // 工作日单次基础费封顶（分）
	holidayBaseFeeCent = 180  // 周末/节假日起步价（分）
	holidayCapCent     = 1800 // 周末/节假日单次基础费封顶（分）

	// MinChargeCent 最低收费：结算金额不足 0.5 元按 0.5 元计（含券抵扣后）
	MinChargeCent = 50
)

// FeePlan 计费参数快照（可运营下发热更新；零值字段回落默认）
type FeePlan struct {
	WeekdayBaseFeeCent int64
	WeekdayCapCent     int64
	HolidayBaseFeeCent int64
	HolidayCapCent     int64
	BaseDurationMinute int64
	UnitDurationMinute int64
	UnitFeeCent        int64
	MinChargeCent      int64
}

// DefaultFeePlan 内置默认计费参数（与骨架期硬编码一致）
func DefaultFeePlan() FeePlan {
	return FeePlan{
		WeekdayBaseFeeCent: weekdayBaseFeeCent,
		WeekdayCapCent:     weekdayCapCent,
		HolidayBaseFeeCent: holidayBaseFeeCent,
		HolidayCapCent:     holidayCapCent,
		BaseDurationMinute: baseDurationMinute,
		UnitDurationMinute: unitDurationMinute,
		UnitFeeCent:        unitFeeCent,
		MinChargeCent:      MinChargeCent,
	}
}

// feePlanSnapshot 计费参数内存快照（读经 RLock，写整体替换，读者只见完整快照）
var (
	feePlanMu      sync.RWMutex
	feePlanCurrent = DefaultFeePlan()
)

// SetFeePlanSnapshot 运营下发计费参数（非法值整体拒绝，保持旧快照不变）
func SetFeePlanSnapshot(p FeePlan) error {
	def := DefaultFeePlan()
	if p.BaseDurationMinute <= 0 {
		p.BaseDurationMinute = def.BaseDurationMinute
	}
	if p.UnitDurationMinute <= 0 {
		p.UnitDurationMinute = def.UnitDurationMinute
	}
	if p.UnitFeeCent < 0 || p.WeekdayBaseFeeCent < 0 || p.HolidayBaseFeeCent < 0 ||
		p.MinChargeCent < 0 || p.WeekdayCapCent < p.WeekdayBaseFeeCent || p.HolidayCapCent < p.HolidayBaseFeeCent {
		return errors.BadRequest("invalid fee plan: base/cap/fee must be >= 0 and cap >= base")
	}
	feePlanMu.Lock()
	feePlanCurrent = p
	feePlanMu.Unlock()
	return nil
}

// CurrentFeePlan 当前生效计费参数快照
func CurrentFeePlan() FeePlan {
	feePlanMu.RLock()
	defer feePlanMu.RUnlock()
	return feePlanCurrent
}

// holidayDates 法定节假日日历（CST 日期 YYYY-MM-DD）。骨架期默认为空，
// 后续由运营配置（配置中心/管理后台下发），不影响周末档判断。
// 读写经 holidayMu 串行化：管理端热更新与计费读取并发，裸 map 并发读写会触发 runtime fatal。
var (
	holidayMu     sync.RWMutex
	holidayDates  = map[string]bool{}
	forceFeeMu    sync.RWMutex
	forceFeeValue = int64(ForceReturnFeeCent)
)

// SetHolidayDates 配置法定节假日（YYYY-MM-DD），供运营下发与测试使用。
// 先在局部构建完整 map 再整体替换，读者只会看到填充完成的快照。
func SetHolidayDates(dates []string) {
	m := make(map[string]bool, len(dates))
	for _, d := range dates {
		m[d] = true
	}
	holidayMu.Lock()
	holidayDates = m
	holidayMu.Unlock()
}

// CurrentHolidayDates 当前生效的节假日快照（只读副本）
func CurrentHolidayDates() []string {
	holidayMu.RLock()
	defer holidayMu.RUnlock()
	out := make([]string, 0, len(holidayDates))
	for d := range holidayDates {
		out = append(out, d)
	}
	return out
}

// IsHolidayRate 按开锁时刻判断是否走周末/节假日费率档（东八区）
func IsHolidayRate(start time.Time) bool {
	local := start.In(time.FixedZone("CST", 8*3600))
	holidayMu.RLock()
	_, holiday := holidayDates[local.Format("2006-01-02")]
	holidayMu.RUnlock()
	if holiday {
		return true
	}
	wd := local.Weekday()
	return wd == time.Saturday || wd == time.Sunday
}

// CalculateFee 按开锁时刻档位与骑行时长计费（分）：起步含 base 分钟，超出向上取整到计费周期，封顶
func CalculateFee(start time.Time, minutes int64) int64 {
	plan := CurrentFeePlan()
	var baseFee, capCent int64 = plan.WeekdayBaseFeeCent, plan.WeekdayCapCent
	if IsHolidayRate(start) {
		baseFee, capCent = plan.HolidayBaseFeeCent, plan.HolidayCapCent
	}
	if minutes <= plan.BaseDurationMinute {
		return baseFee
	}
	extra := minutes - plan.BaseDurationMinute
	units := (extra + plan.UnitDurationMinute - 1) / plan.UnitDurationMinute
	fee := baseFee + units*plan.UnitFeeCent
	if fee > capCent {
		fee = capCent
	}
	return fee
}

// validateUnlock 开锁前置校验：车辆状态、运营区与押金（弱依赖未配置时降级跳过）
func (uc *OrderUseCase) validateUnlock(ctx context.Context, userID int64, bikeNo string, lat, lng float64) error {
	if uc.bike != nil {
		info, err := uc.bike.GetBike(ctx, bikeNo)
		if err != nil {
			return errors.BadRequest("bike %s unavailable: %v", bikeNo, err)
		}
		if info.Status != 0 {
			return errors.BadRequest("bike %s is not idle (status=%d)", bikeNo, info.Status)
		}
		check, err := uc.bike.ValidateLocation(ctx, lat, lng)
		if err != nil {
			return errors.Internal("validate location: %v", err)
		}
		if !check.InArea {
			return errors.OutOfFence("当前位置不在运营区内，无法开锁")
		}
	}
	if uc.payment != nil {
		held, err := uc.payment.QueryDeposit(ctx, userID)
		if err != nil {
			return errors.Internal("query deposit: %v", err)
		}
		if !held {
			return errors.DepositRequired("")
		}
	}
	return nil
}

// lockBikeForOrder 原子抢占车辆（WHERE status=0→1），并发开锁仅有一方成功
func (uc *OrderUseCase) lockBikeForOrder(ctx context.Context, bikeNo string) error {
	if uc.bike == nil {
		return nil
	}
	locked, err := uc.bike.TryLockBike(ctx, bikeNo, 0, 1)
	if err != nil {
		return errors.BikeUnavailable("lock bike %s: %v", bikeNo, err)
	}
	if !locked {
		return errors.BikeUnavailable("bike %s has been locked by another request", bikeNo)
	}
	return nil
}

// Create 开锁骑行后创建订单；先原子锁车再落单，落单失败回滚车辆状态
func (uc *OrderUseCase) Create(ctx context.Context, userID int64, bikeNo string, lat, lng float64) (*Order, error) {
	if userID <= 0 || bikeNo == "" {
		return nil, errors.BadRequest("user_id and bike_no are required")
	}
	if err := uc.validateUnlock(ctx, userID, bikeNo, lat, lng); err != nil {
		return nil, err
	}
	if err := uc.lockBikeForOrder(ctx, bikeNo); err != nil {
		return nil, err
	}
	o := &Order{
		ID:             idgen.Next(),
		UserID:         userID,
		BikeNo:         bikeNo,
		Status:         OrderStatusRiding,
		StartLatitude:  lat,
		StartLongitude: lng,
		StartTime:      time.Now(),
	}
	if err := uc.repo.Save(ctx, o); err != nil {
		if uc.bike != nil {
			if rbErr := uc.bike.SetBikeStatus(ctx, bikeNo, 0); rbErr != nil {
				uc.log.WithContext(ctx).Errorf("rollback bike %s status after order save failure: %v", bikeNo, rbErr)
			}
		}
		return nil, errors.Internal("save order: %v", err)
	}
	uc.log.WithContext(ctx).Infof("order created, id=%d user=%d bike=%s", o.ID, userID, bikeNo)
	return o, nil
}

// Get 查询订单（userID>0 时校验归属）
func (uc *OrderUseCase) Get(ctx context.Context, id int64, userID int64) (*Order, error) {
	o, err := uc.repo.FindByID(ctx, id)
	if err != nil {
		return nil, errors.OrderNotFound("order %d", id)
	}
	if userID > 0 && o.UserID != userID {
		return nil, errors.TokenInvalid("order %d not owned by user %d", id, userID)
	}
	return o, nil
}

// Finish 结束骑行：校验还车点、写终态并计费；userCouponID>0 时先核销优惠券再按实付金额建支付单。
// 不在还车点（含运营区外）时：force=false 拒绝并引导前往还车点；force=true 加收挪车费强制还车。
func (uc *OrderUseCase) Finish(ctx context.Context, id int64, userID int64, lat, lng float64, userCouponID int64, force bool) (*Order, error) {
	o, err := uc.repo.FindByID(ctx, id)
	if err != nil {
		return nil, errors.OrderNotFound("order %d", id)
	}
	if userID > 0 && o.UserID != userID {
		return nil, errors.TokenInvalid("order %d not owned by user %d", id, userID)
	}
	if o.Status != OrderStatusRiding {
		return nil, errors.OrderStateInvalid("order %d not riding", id)
	}
	// 还车位置必须在还车点判定半径内（未配置 bike-service 时跳过）；
	// 不在还车点时 force=true 视为强制还车，加收挪车费后放行（运营区外同样允许）
	if uc.bike != nil {
		check, err := uc.bike.ValidateLocation(ctx, lat, lng)
		if err != nil {
			return nil, errors.Internal("validate location: %v", err)
		}
		if !check.Parkable {
			if !force {
				return nil, errors.OutOfFence("不在还车点范围内，距最近还车点「%s」约 %.0f 米，请挪车后重试或选择强制还车",
					check.NearestName, check.NearestDistM)
			}
			o.HandlingFeeCent = CurrentForceReturnFeeCent()
		}
	}
	// 先算费、校验券（纯计算 + 跨服务校验），全部通过后才写订单终态，避免校验失败污染订单状态
	endTime := time.Now()
	duration := int64(endTime.Sub(o.StartTime).Minutes())
	if duration < 1 {
		duration = 1
	}
	// 计费按开锁时刻的费率档（中途调价不影响当前订单）
	fee := CalculateFee(o.StartTime, duration)
	discount := int64(0)
	if userCouponID > 0 {
		// 优惠券与骑行卡不可叠加：用券结算即不再应用卡权益（卡可在结算页另行选择）
		if uc.activity == nil {
			return nil, errors.BadRequest("coupon service unavailable, settle without coupon")
		}
		info, err := uc.activity.UseCoupon(ctx, userCouponID, o.UserID, fee)
		if err != nil {
			return nil, err
		}
		discount = info.AmountCent
		if discount > fee {
			discount = fee // 抵扣封顶为计费金额
		}
	}
	o.Status = OrderStatusFinished
	o.EndLatitude = lat
	o.EndLongitude = lng
	o.EndTime = endTime
	o.DurationMinutes = duration
	o.FeeCent = fee
	o.PayStatus = OrderPayStatusUnpaid
	o.DiscountCent = discount
	o.UserCouponID = userCouponID
	// 先向 payment-service 创建支付单（两段式模拟支付：mock 渠道建单为待支付，
	// 用户再经 /payments/{id}/mock/confirm 触发渠道回调），成功则把支付单 ID 落到订单上
	if uc.payment != nil && o.PayAmount() > 0 {
		payID, _, err := uc.payment.CreatePayment(ctx, o.ID, o.UserID, "mock", "order", o.PayAmount())
		if err != nil {
			uc.log.WithContext(ctx).Errorf("grpc create payment for order %d: %v", o.ID, err)
		} else {
			o.PaymentID = payID
			uc.log.WithContext(ctx).Infof("payment %d created(pending) for order %d (fee=%d discount=%d pay=%d)",
				payID, o.ID, o.FeeCent, o.DiscountCent, o.PayAmount())
		}
	}
	updated, err := uc.repo.UpdateWithStatusCheck(ctx, o, OrderStatusRiding)
	if err != nil {
		return nil, errors.Internal("finish order: %v", err)
	}
	if !updated {
		// CAS 失败说明并发请求已结算：关闭本次预建支付单，避免残留待支付单
		if o.PaymentID > 0 {
			uc.closeStalePayment(ctx, o.ID, o.PaymentID, fmt.Sprintf("order %d settled concurrently", o.ID))
		}
		return nil, errors.OrderStateInvalid("order %d already settled", id)
	}
	// 跨服务收尾：通知 bike-service 车辆恢复可骑行（坐标回写还车点位置），弱依赖失败仅记日志
	if uc.bike != nil {
		if err := uc.bike.SetBikeStatusAt(ctx, o.BikeNo, 0, lat, lng); err != nil {
			uc.log.WithContext(ctx).Warnf("grpc set bike %s idle: %v", o.BikeNo, err)
		}
	}
	uc.log.WithContext(ctx).Infof("order finished, id=%d fee=%d discount=%d handling=%d payment_id=%d", o.ID, o.FeeCent, o.DiscountCent, o.HandlingFeeCent, o.PaymentID)
	return o, nil
}

// ConfirmPaid 支付成功回调（payment-service 经 gRPC 调用）：回写订单支付状态。
// 幂等：订单已支付时直接返回当前订单；未找到订单返回错误，由支付侧记录日志补偿。
func (uc *OrderUseCase) ConfirmPaid(ctx context.Context, orderID, paymentID int64) (*Order, error) {
	o, err := uc.repo.FindByID(ctx, orderID)
	if err != nil {
		return nil, errors.OrderNotFound("order %d", orderID)
	}
	if o.PayStatus == OrderPayStatusPaid {
		uc.log.WithContext(ctx).Infof("order %d already paid (payment_id=%d), confirm idempotent", o.ID, o.PaymentID)
		return o, nil
	}
	o.PayStatus = OrderPayStatusPaid
	o.PaymentID = paymentID
	updated, err := uc.repo.UpdateWithPayStatusCheck(ctx, o, OrderPayStatusUnpaid)
	if err != nil {
		return nil, errors.Internal("confirm order paid: %v", err)
	}
	if !updated {
		// 并发回调已置已支付：幂等返回最新状态
		if cur, qerr := uc.repo.FindByID(ctx, orderID); qerr == nil && cur.PayStatus == OrderPayStatusPaid {
			return cur, nil
		}
		return nil, errors.OrderStateInvalid("order %d pay state changed", orderID)
	}
	uc.log.WithContext(ctx).Infof("order %d marked paid, payment_id=%d", orderID, paymentID)
	// 订单正常结算（车费支付成功）→ 自动退还押金（弱依赖：失败仅记日志，押金保留待补偿）
	uc.releaseDepositAfterSettle(ctx, o)
	return o, nil
}

// releaseDepositAfterSettle 订单正常结清后自动退还押金（弱依赖：payment 未配置或失败仅记日志，
// 押金保持已缴态，可由下次结算回调或人工补偿）
func (uc *OrderUseCase) releaseDepositAfterSettle(ctx context.Context, o *Order) {
	if uc.payment == nil {
		return
	}
	if err := uc.payment.ReleaseDeposit(ctx, o.UserID, fmt.Sprintf("order %d settled", o.ID)); err != nil {
		uc.log.WithContext(ctx).Errorf("grpc release deposit for user %d (order %d): %v", o.UserID, o.ID, err)
		return
	}
	uc.log.WithContext(ctx).Infof("deposit released for user %d after order %d settled", o.UserID, o.ID)
}

// ApplyRideCard 结算时应用骑行卡抵扣（用户在结算页自主选择，与优惠券互斥）：
// 校验订单归属与状态（已还车、未支付、未用券且未用卡）→ activity 选卡算抵扣并原子扣次 →
// 全额免单时订单直接置为已支付（无需支付，不建支付单）；部分抵扣时按卡后应付重建支付单
// （原待支付单经 payment-service 关闭，关闭失败仅记日志可人工对账）。
func (uc *OrderUseCase) ApplyRideCard(ctx context.Context, orderID, userID int64) (*Order, error) {
	o, err := uc.repo.FindByID(ctx, orderID)
	if err != nil {
		return nil, errors.OrderNotFound("order %d", orderID)
	}
	if userID > 0 && o.UserID != userID {
		return nil, errors.TokenInvalid("order %d not owned by user %d", orderID, userID)
	}
	if o.Status != OrderStatusFinished {
		return nil, errors.OrderStateInvalid("order %d not finished", orderID)
	}
	if o.PayStatus != OrderPayStatusUnpaid {
		return nil, errors.OrderStateInvalid("order %d already paid", orderID)
	}
	if o.UserCouponID > 0 || o.DiscountCent > 0 {
		return nil, errors.BadRequest("order %d already discounted, ride card cannot stack with coupon", orderID)
	}
	if uc.activity == nil {
		return nil, errors.Internal("activity service unavailable")
	}
	// 结算权益计算参数：当前订单档位计费参数（activity 按卡 free_minutes 自行算免费节点费用）
	plan := CurrentFeePlan()
	baseFee, capCent := plan.WeekdayBaseFeeCent, plan.WeekdayCapCent
	if IsHolidayRate(o.StartTime) {
		baseFee, capCent = plan.HolidayBaseFeeCent, plan.HolidayCapCent
	}
	benefit, err := uc.activity.ApplyRideCardBenefit(ctx, o.UserID, o.ID, o.DurationMinutes, o.FeeCent, &RideFeeParams{
		BaseFeeCent:        baseFee,
		CapCent:            capCent,
		BaseDurationMinute: plan.BaseDurationMinute,
		UnitDurationMinute: plan.UnitDurationMinute,
		UnitFeeCent:        plan.UnitFeeCent,
	})
	if err != nil {
		return nil, errors.Internal("apply ride card benefit: %v", err)
	}
	if benefit == nil || !benefit.Applied {
		return nil, errors.BadRequest("no active ride card to apply")
	}
	discount := benefit.DiscountCent
	if discount > o.FeeCent {
		discount = o.FeeCent
	}
	o.RideCardID = benefit.UserRideCardID
	o.DiscountCent = discount
	if o.PayAmount() == 0 {
		// 骑行卡权益全额免单：无需支付，订单直接结清并关闭还车时预建的支付单
		o.PayStatus = OrderPayStatusPaid
		stale := o.PaymentID
		o.PaymentID = 0
		uc.closeStalePayment(ctx, o.ID, stale, fmt.Sprintf("order %d fully covered by ride card %d", o.ID, o.RideCardID))
		// 订单同样已正常结清 → 自动退还押金
		uc.releaseDepositAfterSettle(ctx, o)
	} else if uc.payment != nil {
		// 部分抵扣：按卡后应付重建支付单，订单指向新支付单，原待支付单关闭
		stale := o.PaymentID
		payID, _, err := uc.payment.CreatePayment(ctx, o.ID, o.UserID, "mock", "order", o.PayAmount())
		if err != nil {
			uc.log.WithContext(ctx).Errorf("grpc recreate payment for order %d after card: %v", o.ID, err)
		} else {
			o.PaymentID = payID
			uc.log.WithContext(ctx).Infof("payment %d recreated(pending) for order %d after card (fee=%d discount=%d pay=%d)",
				payID, o.ID, o.FeeCent, o.DiscountCent, o.PayAmount())
		}
		uc.closeStalePayment(ctx, o.ID, stale, fmt.Sprintf("order %d payment recreated after ride card %d discount", o.ID, o.RideCardID))
	}
	if err := uc.repo.Update(ctx, o); err != nil {
		return nil, errors.Internal("apply ride card to order %d: %v", orderID, err)
	}
	uc.log.WithContext(ctx).Infof("ride card %d applied to order %d (discount=%d pay=%d paid=%d)",
		o.RideCardID, o.ID, o.DiscountCent, o.PayAmount(), o.PayStatus)
	return o, nil
}

// closeStalePayment 关闭被骑行卡抵扣替换/作废的待支付支付单（弱依赖：未配置或失败仅记日志，
// 支付单留在待支付态可人工对账，不影响抵扣主流程）
func (uc *OrderUseCase) closeStalePayment(ctx context.Context, orderID, paymentID int64, reason string) {
	if uc.payment == nil || paymentID <= 0 {
		return
	}
	if err := uc.payment.ClosePayment(ctx, paymentID, reason); err != nil {
		uc.log.WithContext(ctx).Errorf("grpc close stale payment %d for order %d: %v", paymentID, orderID, err)
		return
	}
	uc.log.WithContext(ctx).Infof("stale payment %d closed for order %d (%s)", paymentID, orderID, reason)
}

// ListByUser 用户订单列表
func (uc *OrderUseCase) ListByUser(ctx context.Context, userID int64, pageNum, pageSize int) ([]*Order, int64, error) {
	if pageNum <= 0 {
		pageNum = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	return uc.repo.ListByUser(ctx, userID, (pageNum-1)*pageSize, pageSize)
}

// EnsurePayment 补建支付单：已完成、待支付且未关联支付单的订单按实付金额补建 mock 支付单，
// 用于还车时 Finish 建单失败（弱依赖仅记日志）后的自愈入口；已有支付单或已支付时幂等返回当前订单。
func (uc *OrderUseCase) EnsurePayment(ctx context.Context, orderID, userID int64) (*Order, error) {
	o, err := uc.repo.FindByID(ctx, orderID)
	if err != nil {
		return nil, errors.OrderNotFound("order %d", orderID)
	}
	if userID > 0 && o.UserID != userID {
		return nil, errors.TokenInvalid("order %d not owned by user %d", orderID, userID)
	}
	if o.Status != OrderStatusFinished {
		return nil, errors.OrderStateInvalid("order %d not finished", orderID)
	}
	if o.PayStatus == OrderPayStatusPaid || o.PaymentID > 0 {
		return o, nil // 幂等：已结清或已有支付单，直接返回
	}
	if uc.payment == nil {
		return nil, errors.Internal("payment service unavailable")
	}
	if o.PayAmount() <= 0 {
		return nil, errors.OrderStateInvalid("order %d pay amount is 0, nothing to pay", orderID)
	}
	payID, _, err := uc.payment.CreatePayment(ctx, o.ID, o.UserID, "mock", "order", o.PayAmount())
	if err != nil {
		uc.log.WithContext(ctx).Errorf("grpc ensure payment for order %d: %v", o.ID, err)
		return nil, errors.Internal("ensure payment: %v", err)
	}
	o.PaymentID = payID
	if err := uc.repo.Update(ctx, o); err != nil {
		return nil, errors.Internal("ensure payment: %v", err)
	}
	uc.log.WithContext(ctx).Infof("payment %d ensured(pending) for order %d (pay=%d)", payID, o.ID, o.PayAmount())
	return o, nil
}
