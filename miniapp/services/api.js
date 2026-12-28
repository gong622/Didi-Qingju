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
  },
  // 结算页自主选择使用骑行卡抵扣（与优惠券互斥；0 元订单直接结清）
  applyRideCard(orderId) {
    return api.post('/orders/' + orderId + '/apply-ride-card', {})
  },
  // 补建支付单：待支付且无支付单（还车时建单失败）的订单按实付金额补建，幂等
  ensurePayment(orderId) {
    return api.post('/orders/' + orderId + '/payments', {})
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
  listWorkOrders(status, pageNum, reporterId) {
    const query = Object.assign({ status: status === undefined ? -1 : status }, pageQuery(pageNum))
    if (reporterId) query.reporter_id = reporterId
    return api.get('/work-orders', query)
  }
}

// --- 优惠券 / 骑行卡（activity-service 8106）---
const activity = {
  coupons(pageNum) {
    return api.get('/coupons', pageQuery(pageNum))
  },
  claim(couponId, userId) {
    return api.post('/coupons/' + couponId + '/claim', { user_id: userId })
  },
  myCoupons(userId, pageNum) {
    return api.get('/users/' + userId + '/coupons', pageQuery(pageNum))
  },
  // 骑行卡套餐售卖列表（免登录）
  rideCards() {
    return api.get('/ride-cards')
  },
  // 购买骑行卡：返回 { card_order_id, payment_id, amount_cent }
  purchaseRideCard(productId, userId) {
    return api.post('/ride-cards/' + productId + '/purchase', { user_id: userId })
  },
  // 用户持有的骑行卡
  myRideCards(userId) {
    return api.get('/users/' + userId + '/ride-cards')
  }
}

// --- 支付（payment-service 8103）---
const payment = {
  query(paymentId) {
    return api.get('/payments/' + paymentId)
  },
  // 创建支付单：data 传 { order_id, user_id, channel, amount_cent, biz_type }
  // biz_type: order=骑行车费 ride_card=购卡 deposit=押金（建单前缴纳，无需 order_id）
  create(data) {
    return api.post('/payments', data)
  },
  // 模拟渠道支付确认（对应真实微信支付的拉起+回调；演示环境用）
  mockConfirm(paymentId) {
    return api.post('/payments/' + paymentId + '/mock/confirm', {})
  },
  // 押金状态：返回 { status: 'NONE'=未缴 | 'HELD'=在存, payment_id, amount_cent }
  depositStatus() {
    return api.get('/payments/deposit')
  }
}

// --- AI 骑行助手（ai-service 8107）---
const assistant = {
  // conversationId 传 0 或不传=新建会话；返回 { conversation_id, reply, tool_traces, degraded }
  chat(conversationId, message) {
    return api.post('/assistant/chat', { conversation_id: conversationId || 0, message })
  },
  conversations(pageNum) {
    return api.get('/assistant/conversations', pageQuery(pageNum))
  },
  messages(conversationId) {
    return api.get('/assistant/conversations/' + conversationId + '/messages')
  }
}

module.exports = { auth, user, bike, order, location, payment, operation, activity, assistant }
