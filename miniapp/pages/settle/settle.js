// 订单结算页：还车成功后的费用明细 / 骑行信息 / 支付确认
const api = require('../../services/api')
const geo = require('../../services/geo')
const pricing = require('../../services/pricing')

// 减碳估算系数（kg/km，前端展示用估算值：对比小汽车出行的减排）
const CARBON_KG_PER_KM = 0.25

// 演示中心（轨迹与起终点均不可用时地图兜底）
const DEFAULT_CENTER = { latitude: 34.786949, longitude: 113.687119 }

// 视野兜底矩形（±0.0005° ≈ 50m）：绑定 null 或空数组都会让腾讯地图 jssdk
// getNorthEast 读 lat 崩溃（渲染层报错），单点/重合点时也必须下发非零面积数组
function boundsBox(center) {
  const d = 0.0005
  return [
    { latitude: center.latitude - d, longitude: center.longitude - d },
    { latitude: center.latitude + d, longitude: center.longitude + d }
  ]
}

function feeText(cent) {
  return (cent / 100).toFixed(2)
}

Page({
  data: {
    loaded: false,
    bikeNo: '',
    orderIdText: '',
    startText: '',
    returnLabel: '',
    durationMin: 0,
    carbonText: '',
    pay: '0.00',
    paid: false,
    paying: false,
    feeRows: [],
    // 骑行卡自主抵扣
    showApplyCard: false,
    cardTitle: '',
    cardUsageText: '',
    applying: false,
    // 轨迹小图
    latitude: DEFAULT_CENTER.latitude,
    longitude: DEFAULT_CENTER.longitude,
    markers: [],
    polyline: [],
    // 视野必须始终为合法数组（初始用兜底矩形），绑 null 会让地图 getNorthEast 崩溃
    includePoints: boundsBox(DEFAULT_CENTER),
    distText: ''
  },

  onLoad(options) {
    const raw = wx.getStorageSync('settleOrder')
    if (raw && raw.order) {
      wx.removeStorageSync('settleOrder')
      this.renderOrder(raw.order, raw.returnLabel || '')
      return
    }
    // 支持从订单列表等入口按订单号打开结算页（已完成/待支付订单均可回看）
    const orderId = String((options && options.order_id) || '')
    if (!orderId) {
      wx.showToast({ title: '缺少结算数据', icon: 'none' })
      setTimeout(() => wx.navigateBack({
        fail: () => wx.switchTab({ url: '/pages/index/index' })
      }), 800)
      return
    }
    this.loadOrder(orderId)
  },

  // 按订单号拉取订单详情渲染结算页
  loadOrder(orderId) {
    api.order.get(orderId).then((o) => {
      this.renderOrder(o, '')
    }).catch(() => {
      wx.showToast({ title: '订单加载失败', icon: 'none' })
      setTimeout(() => wx.navigateBack({
        fail: () => wx.switchTab({ url: '/pages/index/index' })
      }), 800)
    })
  },

  // 费用明细行推导：后端只返回总费用与券抵/挪车费，起步价按开锁时刻档位拆出
  renderOrder(o, returnLabel) {
    const duration = o.duration_minutes || 0
    const tier = o.start_time > 0 ? pricing.feeTier(o.start_time) : pricing.FEE_TIERS.weekday
    const feeCent = o.fee_cent || 0
    const handling = o.handling_fee_cent || 0
    let base = tier.base
    let timeFee = feeCent - base - handling
    if (timeFee < 0) {
      base = Math.max(0, feeCent - handling)
      timeFee = 0
    }
    const rows = [{
      label: '起步价（含前 ' + tier.baseMin + ' 分钟）',
      value: '¥' + feeText(base)
    }]
    const extraMin = Math.max(0, duration - tier.baseMin)
    if (timeFee > 0 || extraMin > 0) {
      rows.push({
        label: '时长费（超 ' + extraMin + ' 分钟，每 ' + tier.unitMin + ' 分钟 ¥' + feeText(tier.unit) + '）',
        value: '¥' + feeText(timeFee)
      })
    }
    if (handling > 0) {
      rows.push({ label: '挪车费（不在还车点还车）', value: '¥' + feeText(handling) })
    }
    if (o.discount_cent > 0) {
      rows.push({
        // 骑行卡与优惠券互斥（后端保证）：ride_card_id>0 时为骑行卡抵扣
        label: o.ride_card_id > 0 ? '骑行卡抵扣' : '优惠券',
        value: '-¥' + feeText(o.discount_cent),
        discount: true,
        couponId: o.ride_card_id > 0 ? 0 : (o.user_coupon_id || 0)
      })
    }
    const payCent = o.pay_amount_cent !== undefined
      ? o.pay_amount_cent
      : (feeCent - (o.discount_cent || 0) + handling)
    this.setData({
      loaded: true,
      bikeNo: o.bike_no || '',
      orderIdText: String(o.order_id || ''),
      startText: this.formatTime(o.start_time),
      returnLabel,
      durationMin: duration,
      pay: feeText(payCent),
      paid: o.pay_status === 1,
      feeRows: rows
    })
    this.paymentId = o.payment_id || 0
    if (o.discount_cent > 0 && o.user_coupon_id) this.loadCouponTitle(o.user_coupon_id)
    this.loadTrack(String(o.order_id || ''), o)
    // 未支付、无券无卡抵扣时检查是否可选用骑行卡
    this.checkRideCard(o)
  },

  // 有生效中的骑行卡且订单未结清、未用券/未用卡时，展示「使用骑行卡」入口
  checkRideCard(o) {
    this.orderId = String(o.order_id || '')
    // 注意：protojson 把 int64 零值序列化为字符串 "0"（truthy），
    // 必须用数值比较判断，不能用 falsy 判断（同 validPaymentId）
    const eligible = o.pay_status !== 1
      && !(Number(o.ride_card_id) > 0)
      && !(Number(o.user_coupon_id) > 0)
      && !(o.discount_cent > 0)
    if (!eligible) {
      this.setData({ showApplyCard: false })
      return
    }
    const userId = wx.getStorageSync('userId')
    if (!userId) return
    api.activity.myRideCards(userId).then((res) => {
      const now = Math.floor(Date.now() / 1000)
      const active = (res.cards || []).find((c) => c.status === 0 && c.expire_at > now)
      if (!active) {
        this.setData({ showApplyCard: false })
        return
      }
      const rideCount = Number(active.ride_count)
      const remainCount = Number(active.remain_count)
      const usageText = rideCount === 0
        ? '不限次使用'
        : ('已用 ' + (rideCount - remainCount) + '/' + rideCount + ' 次')
      this.setData({ showApplyCard: true, cardTitle: active.title || '骑行卡', cardUsageText: usageText })
    }).catch(() => {
      this.setData({ showApplyCard: false })
    })
  },

  // 使用骑行卡抵扣：后端选卡算抵扣并记录一次使用；全额免单直接结清显示 0 元
  onApplyCardTap() {
    if (this.data.applying) return
    this.setData({ applying: true })
    wx.showLoading({ title: '抵扣中', mask: true })
    api.order.applyRideCard(this.orderId).then((o) => {
      wx.hideLoading()
      this.setData({ applying: false })
      wx.showToast({ title: o.pay_status === 1 ? '已抵扣，无需支付' : '已抵扣', icon: 'success' })
      this.renderOrder(o, this.data.returnLabel)
    }).catch(() => {
      wx.hideLoading()
      this.setData({ applying: false })
    })
  },

  // 券面名称联表补全（明细行「优惠券（新人 5 元券）」）
  loadCouponTitle(userCouponId) {
    const userId = wx.getStorageSync('userId')
    if (!userId) return
    Promise.all([
      api.activity.myCoupons(userId, 1),
      api.activity.coupons(1)
    ]).then(([mineRes, tplRes]) => {
      const uc = (mineRes.coupons || []).find((c) => c.user_coupon_id === userCouponId)
      if (!uc) return
      const tpl = (tplRes.coupons || []).find((c) => c.coupon_id === uc.coupon_id)
      const title = tpl && tpl.title
      if (!title) return
      const rows = this.data.feeRows.map((r) => r.couponId === userCouponId
        ? Object.assign({}, r, { label: '优惠券（' + title + '）' })
        : r)
      this.setData({ feeRows: rows })
    }).catch(() => {})
  },

  // 轨迹小图 + 里程 / 减碳估算；无轨迹点时用订单起终点兜底
  // 注意：polyline 至少需要 2 个点，单点只画标记，否则渲染层报 path 无效
  loadTrack(orderId, order) {
    if (!orderId) return
    const render = (points, hasTrack) => {
      if (!points.length) return
      let distM = 0
      for (let i = 1; i < points.length; i++) {
        distM += geo.distanceM(
          points[i - 1].latitude, points[i - 1].longitude,
          points[i].latitude, points[i].longitude)
      }
      // 单点（兜底/起终点重合）不计里程，避免直线距离误导
      const dist = hasTrack && points.length > 1 ? distM : 0
      const markers = [this.marker(1, points[0], '起点')]
      if (points.length > 1) {
        markers.push(this.marker(2, points[points.length - 1], '终点'))
      }
      const update = {
        latitude: points[0].latitude,
        longitude: points[0].longitude,
        markers,
        polyline: [],
        includePoints: boundsBox(points[0]),
        distText: '',
        carbonText: ''
      }
      // 所有点重合（零面积边界）同样会让地图求视野崩溃，重合时用微小兜底矩形
      const spread = points.some((p) => p.latitude !== points[0].latitude || p.longitude !== points[0].longitude)
      if (points.length > 1 && spread) {
        const line = points.map((p) => ({ latitude: p.latitude, longitude: p.longitude }))
        update.polyline = [{ points: line, color: '#00c2a8ff', width: 4, arrowLine: true }]
        update.includePoints = line
        update.distText = dist >= 10 ? (dist / 1000).toFixed(1) + 'km' : ''
        update.carbonText = dist >= 10 ? (dist / 1000 * CARBON_KG_PER_KM).toFixed(2) : ''
      }
      this.setData(update)
    }
    api.location.track(orderId).then((res) => {
      const points = (res.points || [])
        .filter((p) => geo.isCoord(p.latitude, p.longitude))
        .map((p) => ({ latitude: p.latitude, longitude: p.longitude }))
      if (points.length) {
        render(points, true)
        return
      }
      render(this.orderEnds(order), false)
    }).catch(() => {
      render(this.orderEnds(order), false)
    })
  },

  // 订单起终点兜底点
  orderEnds(order) {
    const pts = []
    const s = order.start_location
    if (s && geo.isCoord(s.latitude, s.longitude)) {
      pts.push({ latitude: s.latitude, longitude: s.longitude })
    }
    const e = order.end_location
    if (e && geo.isCoord(e.latitude, e.longitude) && (e.latitude !== 0 || e.longitude !== 0)) {
      pts.push({ latitude: e.latitude, longitude: e.longitude })
    }
    return pts
  },

  marker(id, point, name) {
    return {
      id,
      latitude: point.latitude,
      longitude: point.longitude,
      width: 18,
      height: 18,
      callout: { content: name, display: 'ALWAYS', padding: 4, borderRadius: 4, fontSize: 10 }
    }
  },

  // 有效支付单 ID：kratos 零值 int64 会以字符串 "0" 下发（truthy），falsy 判断拦不住；
  // 雪花 ID 超出 JS 安全整数，保持字符串传递
  validPaymentId(paymentId) {
    return (paymentId && Number(paymentId) > 0) ? String(paymentId) : ''
  },

  // 确认支付：演示环境模拟渠道支付（对应真实微信支付拉起+回调）
  onPayTap() {
    if (this.data.paying || this.data.paid) return
    const payId = this.validPaymentId(this.paymentId)
    if (!payId) {
      // 还车时建单失败的历史单（待支付且无支付单）：先补建支付单再确认支付
      this.setData({ paying: true })
      wx.showLoading({ title: '创建支付单', mask: true })
      api.order.ensurePayment(this.orderId).then((o) => {
        wx.hideLoading()
        const id = this.validPaymentId(o && o.payment_id)
        if (!id) {
          this.setData({ paying: false })
          wx.showToast({ title: '支付单创建失败，请稍后重试', icon: 'none' })
          return
        }
        this.paymentId = id
        this.doMockPay()
      }).catch(() => {
        wx.hideLoading()
        this.setData({ paying: false })
        wx.showToast({ title: '支付单创建失败，请稍后重试', icon: 'none' })
      })
      return
    }
    this.doMockPay()
  },

  doMockPay() {
    this.setData({ paying: true })
    wx.showLoading({ title: '支付中', mask: true })
    api.payment.mockConfirm(this.paymentId).then(() => {
      wx.hideLoading()
      this.setData({ paid: true, paying: false })
      wx.showToast({ title: '支付成功', icon: 'success' })
    }).catch(() => {
      wx.hideLoading()
      this.setData({ paying: false })
    })
  },

  // 支付完成 / 已支付订单：回订单列表
  goOrders() {
    wx.redirectTo({ url: '/subpkg/order/order' })
  },

  onCopy() {
    wx.setClipboardData({ data: this.data.orderIdText })
  },

  formatTime(unix) {
    if (!unix) return ''
    const d = new Date(unix * 1000)
    const p = (n) => String(n).padStart(2, '0')
    return d.getFullYear() + '-' + p(d.getMonth() + 1) + '-' + p(d.getDate()) + ' ' + p(d.getHours()) + ':' + p(d.getMinutes())
  }
})
