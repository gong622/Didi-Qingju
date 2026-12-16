// Package httpjson 统一 kratos HTTP JSON 序列化行为。
//
// kratos 默认用 protojson 输出驼峰字段（userId/orderId/feeCent），
// 而小程序端按 proto 原生 snake_case 字段读取（user_id/order_id/fee_cent）。
// 在各服务 cmd 启动早期调用 EnableProtoNames，使响应字段名与 proto 定义一致。
package httpjson

import (
	json "github.com/go-kratos/kratos/v2/encoding/json"
)

// EnableProtoNames 让 HTTP JSON 响应使用 proto 原生 snake_case 字段名
func EnableProtoNames() {
	json.MarshalOptions.UseProtoNames = true
}
