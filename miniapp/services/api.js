// 接口封装：按模块对应各后端服务（统一经 nginx 网关 8088）
const api = require('./request')

// 分页参数：kratos form 编码按点号路径绑定嵌套 message（page.page_num）
function pageQuery(pageNum, pageSize) {
  return {
    'page.page_num': pageNum || 1,
    'page.page_size': pageSize || 20
  }
}

// --- 认证（user-service 8100）---
const auth = {
  wxLogin(code) {
    return api.post('/auth/wx-login', { code })
  },
  login(phone, password) {
    return api.post('/auth/login', { phone, password })
  },
  register(phone, password, nickname) {
    return api.post('/auth/register', { phone, password, nickname })
  }
}

// --- 用户资料（user-service 8100）---
const user = {
  get(userId) {
    return api.get('/users/' + userId)
  },
  update(userId, data) {
    // data: { nickname, avatar }
    return api.put('/users/' + userId, data)
  }
}

// --- 车辆 / 运营区（bike-service 8101）---
const bike = {
  scanBike(bikeNo) {
    return api.get('/bikes/scan/' + bikeNo)
  },
  nearby(latitude, longitude, radiusKm) {
    return api.get('/bikes/nearby', { latitude, longitude, radius_km: radiusKm || 2, limit: 20 })
  },
  fences() {
    return api.get('/operation/fences')
  },
  parkPoints() {
    return api.get('/operation/park-points')
  },
  validate(latitude, longitude) {
    return api.post('/operation/validate', { latitude, longitude })
  }
}

// --- 订单（order-service 8102）---
const order = {
  create(bikeNo, latitude, longitude) {
    // userId 由后端从 JWT 解出，请求体无需携带
    return api.post('/orders', { bike_no: bikeNo, latitude, longitude })
  },
  get(orderId) {
    return api.get('/orders/' + orderId)
  },
  finish(orderId, latitude, longitude, userCouponId, force) {
    // user_coupon_id>0 时结算用券抵扣；force=true 强制还车（不在还车点加收挪车费）
    return api.post('/orders/' + orderId + '/finish', {
      latitude,
      longitude,
      user_coupon_id: userCouponId || 0,
      force: !!force
    })
  },
  list(userId, pageNum) {
    return api.get('/users/' + userId + '/orders', pageQuery(pageNum))
  }
}

// --- 轨迹（location-service 8104）---
const location = {
  upload(orderId, latitude, longitude) {
    return api.post('/locations', {
      order_id: orderId,
      latitude,
      longitude
    })
  },
  track(orderId, fromTime, toTime) {
    const query = {}
    if (fromTime) query.from_time = fromTime
    if (toTime) query.to_time = toTime
    return api.get('/locations/orders/' + orderId + '/track', query)
  },
  latest(orderId) {
    return api.get('/locations/orders/' + orderId + '/latest')
  }
}

// --- 运维工单（operation-service 8105）---
const operation = {
  // type 固定 0=故障维修（用户侧只上报故障）
  createWorkOrder(bikeNo, reporterId, description) {
    return api.post('/work-orders', {
      bike_no: bikeNo,
      type: 0,
      reporter_id: reporterId,
      description
    })
  },
  // status=-1 表示全部；上报人过滤在前端按 reporter_id 完成
  listWorkOrders(status, pageNum) {
    return api.get('/work-orders', Object.assign({ status: status === undefined ? -1 : status }, pageQuery(pageNum)))
  }
}

// --- 优惠券（activity-service 8106）---
const activity = {
  coupons(pageNum) {
    return api.get('/coupons', pageQuery(pageNum))
  },
  claim(couponId, userId) {
    return api.post('/coupons/' + couponId + '/claim', { user_id: userId })
  },
  myCoupons(userId, pageNum) {
    return api.get('/users/' + userId + '/coupons', pageQuery(pageNum))
  }
}

// --- 支付（payment-service 8103）---
const payment = {
  query(paymentId) {
    return api.get('/payments/' + paymentId)
  },
  // 模拟渠道支付确认（对应真实微信支付的拉起+回调；演示环境用）
  mockConfirm(paymentId) {
    return api.post('/payments/' + paymentId + '/mock/confirm', {})
  }
}

module.exports = { auth, user, bike, order, location, payment, operation, activity }
