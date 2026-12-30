// 工具注册表：每个工具 = JSON Schema 定义 + 执行函数。
// userID 一律由服务端注入（JWT），模型参数不可指定，杜绝越权。
package biz

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// toolDef 单个工具定义
type toolDef struct {
	Name        string
	Description string
	Parameters  json.RawMessage
	Execute     func(ctx context.Context, userID int64, args json.RawMessage) (string, error)
}

// buildTools 固定顺序注册全部工具（顺序作为 LLM tools 参数）
func (uc *AssistantUseCase) buildTools() []toolDef {
	return []toolDef{
		{
			Name: "get_my_orders", Description: "查询当前用户的骑行订单列表，可按状态过滤",
			Parameters: schema(`{"type":"object","properties":{"status":{"type":"integer","enum":[0,1,2],"description":"0=骑行中 1=已完成 2=已取消，不传=全部"},"limit":{"type":"integer","description":"返回条数上限，默认 10"}}}`),
			Execute:    uc.toolGetMyOrders,
		},
		{
			Name: "get_order_detail", Description: "按订单 ID 查询订单详情（仅本人订单）",
			Parameters: schema(`{"type":"object","properties":{"order_id":{"type":"integer","description":"订单 ID"}},"required":["order_id"]}`),
			Execute:    uc.toolGetOrderDetail,
		},
		{
			Name: "query_payment", Description: "按支付单 ID 查询支付状态（仅本人支付单）",
			Parameters: schema(`{"type":"object","properties":{"payment_id":{"type":"integer","description":"支付单 ID"}},"required":["payment_id"]}`),
			Execute:    uc.toolQueryPayment,
		},
		{
			Name: "get_nearby_bikes", Description: "按经纬度查询附近可用车辆",
			Parameters: schema(`{"type":"object","properties":{"latitude":{"type":"number","description":"纬度"},"longitude":{"type":"number","description":"经度"},"radius_km":{"type":"number","description":"搜索半径（公里），默认 2"},"limit":{"type":"integer","description":"返回条数上限，默认 10"}},"required":["latitude","longitude"]}`),
			Execute:    uc.toolNearbyBikes,
		},
		{
			Name: "list_park_points", Description: "查询全部还车点（P 点）列表",
			Parameters: schema(`{"type":"object","properties":{}}`),
			Execute:    uc.toolParkPoints,
		},
		{
			Name: "get_my_coupons", Description: "查询当前用户持有的优惠券（含模板标题、抵扣金额与门槛）",
			Parameters: schema(`{"type":"object","properties":{}}`),
			Execute:    uc.toolMyCoupons,
		},
		{
			Name: "list_ride_cards", Description: "查询在售骑行卡套餐列表",
			Parameters: schema(`{"type":"object","properties":{}}`),
			Execute:    uc.toolRideCards,
		},
		{
			Name: "get_order_config", Description: "查询计费运营配置（节假日、强制还车挪车费）",
			Parameters: schema(`{"type":"object","properties":{}}`),
			Execute:    uc.toolOrderConfig,
		},
		{
			Name: "create_work_order", Description: "为车辆提交故障检修工单（提交前须先向用户确认车辆编号与故障描述）",
			Parameters: schema(`{"type":"object","properties":{"bike_no":{"type":"string","description":"车辆编号，如 QJ0001"},"description":{"type":"string","description":"故障描述"}},"required":["bike_no","description"]}`),
			Execute:    uc.toolCreateWorkOrder,
		},
	}
}

// --- 工具执行器 ---

func (uc *AssistantUseCase) toolGetMyOrders(ctx context.Context, userID int64, args json.RawMessage) (string, error) {
	var in struct {
		Status *int32 `json:"status"`
		Limit  int    `json:"limit"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return "", err
	}
	if uc.order == nil {
		return "", errDisabled("order")
	}
	limit := in.Limit
	if limit <= 0 {
		limit = 10
	}
	orders, err := uc.order.ListUserOrders(ctx, userID, limit)
	if err != nil {
		return "", err
	}
	list := make([]map[string]interface{}, 0, len(orders))
	for _, o := range orders {
		if in.Status != nil && o.Status != *in.Status {
			continue
		}
		list = append(list, orderJSON(o))
	}
	return marshalJSON(map[string]interface{}{"orders": list, "total": len(list)}), nil
}

func (uc *AssistantUseCase) toolGetOrderDetail(ctx context.Context, userID int64, args json.RawMessage) (string, error) {
	var in struct {
		OrderID int64 `json:"order_id"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return "", err
	}
	if uc.order == nil {
		return "", errDisabled("order")
	}
	o, err := uc.order.GetOrder(ctx, in.OrderID, userID)
	if err != nil {
		return "", err
	}
	return marshalJSON(orderJSON(o)), nil
}

func (uc *AssistantUseCase) toolQueryPayment(ctx context.Context, userID int64, args json.RawMessage) (string, error) {
	var in struct {
		PaymentID int64 `json:"payment_id"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return "", err
	}
	if uc.payment == nil {
		return "", errDisabled("payment")
	}
	p, err := uc.payment.QueryPayment(ctx, in.PaymentID)
	if err != nil {
		return "", err
	}
	if p == nil || p.UserID != userID {
		return marshalJSON(map[string]string{"error": "支付单不存在或无权查看"}), nil
	}
	return marshalJSON(map[string]interface{}{
		"payment_id": p.PaymentID, "order_id": p.OrderID, "channel": p.Channel,
		"amount_cent": p.AmountCent, "status": p.Status, "biz_type": p.BizType,
		"created_at": formatTime(p.CreatedAt), "paid_at": formatTime(p.PaidAt),
	}), nil
}

func (uc *AssistantUseCase) toolNearbyBikes(ctx context.Context, userID int64, args json.RawMessage) (string, error) {
	var in struct {
		Latitude  float64 `json:"latitude"`
		Longitude float64 `json:"longitude"`
		RadiusKM  float64 `json:"radius_km"`
		Limit     int     `json:"limit"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return "", err
	}
	if uc.bike == nil {
		return "", errDisabled("bike")
	}
	limit := in.Limit
	if limit <= 0 {
		limit = 10
	}
	bikes, err := uc.bike.NearbyBikes(ctx, in.Latitude, in.Longitude, in.RadiusKM, limit)
	if err != nil {
		return "", err
	}
	list := make([]map[string]interface{}, 0, len(bikes))
	for _, b := range bikes {
		list = append(list, map[string]interface{}{
			"bike_no": b.BikeNo, "distance_km": b.DistanceKM,
			"latitude": b.Latitude, "longitude": b.Longitude,
		})
	}
	return marshalJSON(map[string]interface{}{"bikes": list, "total": len(list)}), nil
}

func (uc *AssistantUseCase) toolParkPoints(ctx context.Context, userID int64, _ json.RawMessage) (string, error) {
	if uc.bike == nil {
		return "", errDisabled("bike")
	}
	points, err := uc.bike.ParkPoints(ctx)
	if err != nil {
		return "", err
	}
	list := make([]map[string]interface{}, 0, len(points))
	for _, p := range points {
		if p.Status != 0 {
			continue
		}
		list = append(list, map[string]interface{}{
			"id": p.ID, "name": p.Name, "latitude": p.Latitude, "longitude": p.Longitude,
		})
	}
	return marshalJSON(map[string]interface{}{"park_points": list, "total": len(list)}), nil
}

func (uc *AssistantUseCase) toolMyCoupons(ctx context.Context, userID int64, _ json.RawMessage) (string, error) {
	if uc.activity == nil {
		return "", errDisabled("activity")
	}
	coupons, err := uc.activity.UserCoupons(ctx, userID)
	if err != nil {
		return "", err
	}
	templates, err := uc.activity.CouponTemplates(ctx)
	if err != nil {
		return "", err
	}
	tpl := make(map[int64]*CouponTemplate, len(templates))
	for _, t := range templates {
		tpl[t.CouponID] = t
	}
	list := make([]map[string]interface{}, 0, len(coupons))
	for _, c := range coupons {
		item := map[string]interface{}{
			"user_coupon_id": c.UserCouponID, "status": c.Status, "expire_at": formatTime(c.ExpireAt),
		}
		if t, ok := tpl[c.CouponID]; ok {
			item["title"] = t.Title
			item["amount_cent"] = t.AmountCent
			item["threshold_cent"] = t.ThresholdCent
		}
		list = append(list, item)
	}
	return marshalJSON(map[string]interface{}{"coupons": list, "total": len(list)}), nil
}

func (uc *AssistantUseCase) toolRideCards(ctx context.Context, userID int64, _ json.RawMessage) (string, error) {
	if uc.activity == nil {
		return "", errDisabled("activity")
	}
	products, err := uc.activity.RideCardProducts(ctx)
	if err != nil {
		return "", err
	}
	list := make([]map[string]interface{}, 0, len(products))
	for _, p := range products {
		list = append(list, map[string]interface{}{
			"product_id": p.ProductID, "title": p.Title, "price_cent": p.PriceCent,
			"original_price_cent": p.OriginalPriceCent, "valid_days": p.ValidDays,
			"ride_count": p.RideCount, "free_minutes": p.FreeMinutes,
			"overtime_discount_pct": p.OvertimeDiscountPct, "description": p.Description, "tag": p.Tag,
		})
	}
	return marshalJSON(map[string]interface{}{"ride_cards": list, "total": len(list)}), nil
}

func (uc *AssistantUseCase) toolOrderConfig(ctx context.Context, userID int64, _ json.RawMessage) (string, error) {
	if uc.order == nil {
		return "", errDisabled("order")
	}
	cfg, err := uc.order.GetOrderConfig(ctx)
	if err != nil {
		return "", err
	}
	return marshalJSON(map[string]interface{}{
		"holiday_dates":         cfg.HolidayDates,
		"force_return_fee_cent": cfg.ForceReturnFeeCent,
	}), nil
}

func (uc *AssistantUseCase) toolCreateWorkOrder(ctx context.Context, userID int64, args json.RawMessage) (string, error) {
	var in struct {
		BikeNo      string `json:"bike_no"`
		Description string `json:"description"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return "", err
	}
	if uc.operation == nil {
		return "", errDisabled("operation")
	}
	id, err := uc.operation.CreateWorkOrder(ctx, userID, in.BikeNo, in.Description)
	if err != nil {
		return "", err
	}
	return marshalJSON(map[string]interface{}{"work_order_id": id, "message": "工单已提交"}), nil
}

// --- 辅助 ---

// schema 便捷构造 JSON Schema
func schema(s string) json.RawMessage { return json.RawMessage(s) }

// marshalJSON 序列化为字符串（失败返回占位，避免工具循环中断）
func marshalJSON(v interface{}) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf(`{"error":"serialize result: %v"}`, err)
	}
	return string(b)
}

// toolErrJSON 工具执行失败的结构化错误
func toolErrJSON(msg string) string { return marshalJSON(map[string]string{"error": msg}) }

// errDisabled 依赖未配置
func errDisabled(service string) error {
	return fmt.Errorf("%s-service 未配置，功能未启用", service)
}

// orderJSON 订单摘要 → JSON 视图
func orderJSON(o *OrderSummary) map[string]interface{} {
	return map[string]interface{}{
		"order_id": o.OrderID, "bike_no": o.BikeNo, "status": o.Status,
		"start_time": formatTime(o.StartTime), "end_time": formatTime(o.EndTime),
		"duration_minutes": o.DurationMinutes, "fee_cent": o.FeeCent,
		"discount_cent": o.DiscountCent, "pay_amount_cent": o.PayAmountCent, "pay_status": o.PayStatus,
	}
}

// formatTime 时间转展示字符串（零值返回空串）
func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("2006-01-02 15:04")
}
