// 工具数据源：各业务服务的客户端接口（biz 层定义，data 层 gRPC 实现）。
// nil 表示该依赖未配置（clients 地址为空），对应工具返回"功能未启用"。
package biz

import (
	"context"
	"time"
)

// OrderSummary 订单摘要（工具返回给模型的最小字段集）
type OrderSummary struct {
	OrderID         int64
	BikeNo          string
	Status          int32 // 0=骑行中 1=已完成 2=已取消
	StartTime       time.Time
	EndTime         time.Time
	DurationMinutes int64
	FeeCent         int64 // 券抵扣前
	DiscountCent    int64
	PayAmountCent   int64
	PayStatus       int32 // 0=待支付 1=已支付
}

// OrderClient order-service 客户端
type OrderClient interface {
	ListUserOrders(ctx context.Context, userID int64, limit int) ([]*OrderSummary, error)
	GetOrder(ctx context.Context, orderID, userID int64) (*OrderSummary, error)
	GetOrderConfig(ctx context.Context) (*OrderConfigInfo, error)
}

// OrderConfigInfo 运营配置（计费相关规则问答）
type OrderConfigInfo struct {
	HolidayDates       []string
	ForceReturnFeeCent int64
}

// PaymentInfo 支付单摘要
type PaymentInfo struct {
	PaymentID  int64
	OrderID    int64
	UserID     int64 // 工具层用于归属校验
	Channel    string
	AmountCent int64
	Status     int32 // 0=待支付 1=成功 2=失败 3=已退款 4=已关闭
	CreatedAt  time.Time
	PaidAt     time.Time
	BizType    string
}

// PaymentClient payment-service 客户端
type PaymentClient interface {
	QueryPayment(ctx context.Context, paymentID int64) (*PaymentInfo, error)
}

// NearbyBikeInfo 附近车辆
type NearbyBikeInfo struct {
	BikeNo     string
	DistanceKM float64
	Latitude   float64
	Longitude  float64
}

// ParkPointInfo 还车点
type ParkPointInfo struct {
	ID        int64
	Name      string
	Latitude  float64
	Longitude float64
	RadiusM   float64
	Status    int32 // 0=启用 1=停用
}

// BikeClient bike-service 客户端
type BikeClient interface {
	NearbyBikes(ctx context.Context, lat, lng, radiusKM float64, limit int) ([]*NearbyBikeInfo, error)
	ParkPoints(ctx context.Context) ([]*ParkPointInfo, error)
}

// UserCouponInfo 用户持有的优惠券（模板详情由工具层联表补充）
type UserCouponInfo struct {
	UserCouponID int64
	CouponID     int64
	Status       int32 // 0=未使用 1=已使用 2=已过期
	ExpireAt     time.Time
}

// CouponTemplate 优惠券模板
type CouponTemplate struct {
	CouponID      int64
	Title         string
	AmountCent    int64
	ThresholdCent int64
}

// RideCardProductInfo 骑行卡套餐
type RideCardProductInfo struct {
	ProductID           int64
	Code                string
	Title               string
	PriceCent           int64
	OriginalPriceCent   int64
	ValidDays           int64
	RideCount           int64 // 0=不限次
	FreeMinutes         int64
	OvertimeDiscountPct int64 // 50=超时五折
	Description         string
	Tag                 string
}

// ActivityClient activity-service 客户端
type ActivityClient interface {
	UserCoupons(ctx context.Context, userID int64) ([]*UserCouponInfo, error)
	CouponTemplates(ctx context.Context) ([]*CouponTemplate, error)
	RideCardProducts(ctx context.Context) ([]*RideCardProductInfo, error)
}

// OperationClient operation-service 客户端
type OperationClient interface {
	CreateWorkOrder(ctx context.Context, userID int64, bikeNo, description string) (int64, error)
}
