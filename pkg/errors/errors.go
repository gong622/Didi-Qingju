// Package errors 定义全局统一错误码。
// 基于 kratos errors（code + reason + message），各服务 biz 层直接使用本包返回业务错误。
package errors

import (
	"fmt"

	"github.com/go-kratos/kratos/v2/errors"
)

// 统一错误码（HTTP 语义 code）
const (
	CodeOK                  = 200
	CodeInvalidArgument     = 400
	CodeUnauthorized        = 401
	CodeForbidden           = 403
	CodeNotFound            = 404
	CodeConflict            = 409
	CodeInternalServerError = 500
)

// reason 常量，pb 生成代码的错误枚举与本包保持一致
const (
	ReasonUnknown         = "UNKNOWN"
	ReasonUserNotFound    = "USER_NOT_FOUND"
	ReasonUserExists      = "USER_ALREADY_EXISTS"
	ReasonPasswordWrong   = "PASSWORD_WRONG"
	ReasonBikeNotFound    = "BIKE_NOT_FOUND"
	ReasonBikeUnavailable = "BIKE_UNAVAILABLE"
	ReasonOrderNotFound   = "ORDER_NOT_FOUND"
	ReasonOrderStateBad   = "ORDER_STATE_INVALID"
	ReasonPaymentFailed   = "PAYMENT_FAILED"
	ReasonDepositRequired = "DEPOSIT_REQUIRED"
	ReasonCouponExpired   = "COUPON_EXPIRED"
	ReasonOutOfFence      = "OUT_OF_SERVICE_FENCE"
	ReasonTokenInvalid    = "TOKEN_INVALID"
	ReasonAiUnavailable   = "AI_UNAVAILABLE"
)

// 错误码 → 默认消息
var reasonMessages = map[string]string{
	ReasonUnknown:         "未知错误",
	ReasonUserNotFound:    "用户不存在",
	ReasonUserExists:      "用户已存在",
	ReasonPasswordWrong:   "密码错误",
	ReasonBikeNotFound:    "车辆不存在",
	ReasonBikeUnavailable: "车辆不可用",
	ReasonOrderNotFound:   "订单不存在",
	ReasonOrderStateBad:   "订单状态不允许该操作",
	ReasonPaymentFailed:   "支付失败",
	ReasonDepositRequired: "请先缴纳押金后再骑行",
	ReasonCouponExpired:   "优惠券已过期",
	ReasonOutOfFence:      "超出运营区域",
	ReasonTokenInvalid:    "登录凭证无效",
	ReasonAiUnavailable:   "骑行助手暂不可用",
}

func newf(code int, reason, format string, args ...interface{}) *errors.Error {
	msg := reasonMessages[reason]
	if format != "" && len(args) > 0 {
		msg = fmt.Sprintf(format, args...)
	} else if format != "" {
		msg = format
	}
	return errors.New(code, reason, msg)
}

// --- 用户域 ---

func UserNotFound(format string, args ...interface{}) *errors.Error {
	return newf(CodeNotFound, ReasonUserNotFound, format, args...)
}

func UserExists(format string, args ...interface{}) *errors.Error {
	return newf(CodeConflict, ReasonUserExists, format, args...)
}

func PasswordWrong(format string, args ...interface{}) *errors.Error {
	return newf(CodeUnauthorized, ReasonPasswordWrong, format, args...)
}

// --- 车辆域 ---

func BikeNotFound(format string, args ...interface{}) *errors.Error {
	return newf(CodeNotFound, ReasonBikeNotFound, format, args...)
}

func BikeUnavailable(format string, args ...interface{}) *errors.Error {
	return newf(CodeConflict, ReasonBikeUnavailable, format, args...)
}

// --- 订单域 ---

func OrderNotFound(format string, args ...interface{}) *errors.Error {
	return newf(CodeNotFound, ReasonOrderNotFound, format, args...)
}

func OrderStateInvalid(format string, args ...interface{}) *errors.Error {
	return newf(CodeConflict, ReasonOrderStateBad, format, args...)
}

// --- 支付域 ---

func PaymentFailed(format string, args ...interface{}) *errors.Error {
	return newf(CodeInternalServerError, ReasonPaymentFailed, format, args...)
}

// DepositRequired 未缴纳押金（开锁建单前置校验失败）
func DepositRequired(format string, args ...interface{}) *errors.Error {
	return newf(CodeForbidden, ReasonDepositRequired, format, args...)
}

// --- 营销域 ---

func CouponExpired(format string, args ...interface{}) *errors.Error {
	return newf(CodeConflict, ReasonCouponExpired, format, args...)
}

// --- 通用 ---

func AiUnavailable(format string, args ...interface{}) *errors.Error {
	return newf(CodeInternalServerError, ReasonAiUnavailable, format, args...)
}

func TokenInvalid(format string, args ...interface{}) *errors.Error {
	return newf(CodeUnauthorized, ReasonTokenInvalid, format, args...)
}

func OutOfFence(format string, args ...interface{}) *errors.Error {
	return newf(CodeForbidden, ReasonOutOfFence, format, args...)
}

func Conflict(format string, args ...interface{}) *errors.Error {
	return newf(CodeConflict, ReasonUnknown, format, args...)
}

func NotFound(format string, args ...interface{}) *errors.Error {
	return newf(CodeNotFound, ReasonUnknown, format, args...)
}

func Internal(format string, args ...interface{}) *errors.Error {
	return newf(CodeInternalServerError, ReasonUnknown, format, args...)
}

func BadRequest(format string, args ...interface{}) *errors.Error {
	return newf(CodeInvalidArgument, ReasonUnknown, format, args...)
}
