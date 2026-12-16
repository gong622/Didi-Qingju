// 接口封装：按模块对应各后端服务（统一经 nginx 网关 8088）
const api = require('./request')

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
  },
  getProfile(userId) {
    return api.get('/users/' + userId)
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
  finish(orderId, latitude, longitude) {
    return api.post('/orders/' + orderId + '/finish', { latitude, longitude })
  },
  list(userId, pageNum) {
    return api.get('/users/' + userId + '/orders', { page: { page_num: pageNum || 1, page_size: 20 } })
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

module.exports = { auth, bike, order, location, payment }
