const api = require('../../services/api')
const ride = require('../../services/ride')

// 计费规则（与后端 order-service 2026-12 基准一致，按开锁时刻取档）：
// 人力单车——工作日 1.5 元含 30 分钟，超后每 15 分钟 1 元，封顶 15 元；
// 周末/法定节假日 1.8 元含 30 分钟，超后每 15 分钟 1 元，封顶 18 元；最低收费 0.5 元
const FEE_TIERS = {
  weekday: { base: 150, baseMin: 30, unit: 100, unitMin: 15, cap: 1500 },
  holiday: { base: 180, baseMin: 30, unit: 100, unitMin: 15, cap: 1800 }
}
const MIN_CHARGE_CENT = 50

// 轨迹上报间隔（秒）
const UPLOAD_INTERVAL = 15

// 骑行预估按周末档判断（法定节假日日历后端下发，前端骨架期仅判断周末）
function feeTier(startTimeSec) {
  const wd = new Date(startTimeSec * 1000).getDay()
  return (wd === 0 || wd === 6) ? FEE_TIERS.holiday : FEE_TIERS.weekday
}

function estimateFee(startTimeSec, minutes) {
  const t = feeTier(startTimeSec)
  if (minutes <= t.baseMin) return t.base
  const extra = minutes - t.baseMin
  return Math.min(t.base + Math.ceil(extra / t.unitMin) * t.unit, t.cap)
}

function feeText(cent) {
  return (cent / 100).toFixed(2)
}

Page({
  data: {
    bikeNo: '',
    durationText: '00:00',
    feeText: '1.50',
    payText: '',
    coupons: [],
    selectedCouponId: 0,
    finishing: false
  },

  onLoad() {
    const orderId = wx.getStorageSync('ridingOrderId')
    const startTime = wx.getStorageSync('ridingStartTime') || Math.floor(Date.now() / 1000)
    const bikeNo = wx.getStorageSync('ridingBikeNo') || ''
    if (!orderId) {
      wx.showToast({ title: '没有进行中的订单', icon: 'none' })
      setTimeout(() => wx.switchTab({ url: '/pages/index/index' }), 800)
      return
    }
    this.orderId = orderId
    this.startTime = startTime
    this.setData({ bikeNo })
    this.tick()
    this.timer = setInterval(() => this.tick(), 1000)
    this.uploader = setInterval(() => this.uploadLocation(), UPLOAD_INTERVAL * 1000)
    this.uploadLocation()
    this.loadCoupons()
  },

  onUnload() {
    clearInterval(this.timer)
    clearInterval(this.uploader)
  },

  tick() {
    const seconds = Math.max(0, Math.floor(Date.now() / 1000) - this.startTime)
    const mm = String(Math.floor(seconds / 60)).padStart(2, '0')
    const ss = String(seconds % 60).padStart(2, '0')
    const fee = estimateFee(this.startTime, Math.floor(seconds / 60))
    const update = {
      durationText: mm + ':' + ss,
      feeText: feeText(fee)
    }
    // 选券后按券面额预估券后价（门槛不满足时不抵扣，最低收费与实际以后端结算为准）
    const sel = this.selectedCoupon
    if (sel && (sel.thresholdCent === 0 || fee >= sel.thresholdCent)) {
      const pay = Math.max(0, fee - sel.amountCent)
      update.payText = feeText(Math.max(pay, MIN_CHARGE_CENT))
    } else {
      update.payText = ''
    }
    this.setData(update)
  },

  // 拉取可用的未过期券（券面信息联表模板），供还车结算选择
  loadCoupons() {
    const userId = wx.getStorageSync('userId')
    if (!userId) return
    Promise.all([
      api.activity.myCoupons(userId, 1),
      api.activity.coupons(1)
    ]).then(([mineRes, tplRes]) => {
      const tplMap = {}
      ;(tplRes.coupons || []).forEach((c) => { tplMap[c.coupon_id] = c })
      const now = Math.floor(Date.now() / 1000)
      const coupons = (mineRes.coupons || [])
        .filter((uc) => uc.status === 0 && uc.expire_at > now)
        .map((uc) => {
          const tpl = tplMap[uc.coupon_id] || {}
          return {
            userCouponId: uc.user_coupon_id,
            title: tpl.title || '优惠券',
            amountText: ((tpl.amount_cent || 0) / 100).toFixed(2),
            amountCent: tpl.amount_cent || 0,
            thresholdCent: tpl.threshold_cent || 0,
            thresholdText: tpl.threshold_cent > 0 ? '满 ' + (tpl.threshold_cent / 100).toFixed(2) + ' 元可用' : '无门槛'
          }
        })
      this.setData({ coupons })
    }).catch(() => {})
  },

  // 选用/取消选用优惠券（再次点击已选券即取消）
  onCouponTap(e) {
    const id = e.currentTarget.dataset.userCouponId
    if (this.data.selectedCouponId === id) {
      this.selectedCoupon = null
      this.setData({ selectedCouponId: 0 })
    } else {
      this.selectedCoupon = this.data.coupons.find((c) => c.userCouponId === id) || null
      this.setData({ selectedCouponId: id })
    }
    this.tick()
  },

  getLocation() {
    return ride.getLocation()
  },

  // 取还车位置：统一入口兜底默认地址；极端情况下再用车辆最新上报坐标
  getReturnPosition() {
    return this.getLocation().then((pos) => {
      if (pos) return pos
      if (!this.data.bikeNo) return null
      return api.bike.scanBike(this.data.bikeNo).then((bike) => {
        if (bike.latitude || bike.longitude) {
          wx.showToast({ title: '定位失败，已用车辆位置还车', icon: 'none' })
          return { latitude: bike.latitude, longitude: bike.longitude }
        }
        return null
      }).catch(() => null)
    })
  },

  uploadLocation() {
    this.getLocation().then((pos) => {
      if (!pos) return
      api.location.upload(this.orderId, pos.latitude, pos.longitude).catch(() => {})
    })
  },

  // 查看当前骑行轨迹
  goTrack() {
    wx.navigateTo({ url: '/pages/track/track?order_id=' + this.orderId })
  },

  // 上报车辆故障
  goReport() {
    wx.navigateTo({ url: '/pages/report/report?bike_no=' + (this.data.bikeNo || '') })
  },

  // 还车：取位置（失败兜底车辆坐标）→ 先校验还车点，不可还时让用户选择
  // 「继续骑行到还车点」或「强制还车（额外 ¥10 挪车费）」
  onFinishTap() {
    if (this.data.finishing) return
    this.setData({ finishing: true })
    wx.showLoading({ title: '还车中', mask: true })
    this.getReturnPosition().then((pos) => {
      if (!pos) {
        wx.hideLoading()
        wx.showToast({ title: '定位失败，请检查定位权限', icon: 'none' })
        this.setData({ finishing: false })
        return
      }
      api.bike.validate(pos.latitude, pos.longitude).then((check) => {
        wx.hideLoading()
        if (check.parkable) {
          this.doFinish(pos.latitude, pos.longitude, false)
          return
        }
        // 不在还车点：给用户选择——继续骑行 / 强制还车加收挪车费
        wx.showModal({
          title: '不在还车点范围内',
          content: '距最近还车点「' + (check.nearest_point_name || 'P 点') + '」约 ' + Math.round(check.nearest_dist_m || 0) + ' 米。可骑行到还车点再还，或强制还车（额外支付 ¥10.00 挪车费）。',
          cancelText: '继续骑行',
          confirmText: '强制还车',
          success: (r) => {
            if (r.confirm) {
              this.doFinish(pos.latitude, pos.longitude, true)
            } else {
              this.setData({ finishing: false })
            }
          }
        })
      }).catch(() => {
        // 校验接口失败时降级：直接尝试还车，由后端判定
        this.doFinish(pos.latitude, pos.longitude, false)
      })
    })
  },

  // 执行还车：force=true 时后端加收挪车费
  doFinish(latitude, longitude, force) {
    wx.showLoading({ title: '还车中', mask: true })
    return api.order.finish(this.orderId, latitude, longitude, this.data.selectedCouponId, force).then((order) => {
      clearInterval(this.timer)
      clearInterval(this.uploader)
      wx.removeStorageSync('ridingOrderId')
      wx.removeStorageSync('ridingStartTime')
      wx.removeStorageSync('ridingBikeNo')
      wx.hideLoading()
      const discountPart = order.discount_cent > 0
        ? '，券抵 ¥' + feeText(order.discount_cent)
        : ''
      const handlingPart = order.handling_fee_cent > 0
        ? '，含挪车费 ¥' + feeText(order.handling_fee_cent)
        : ''
      const pay = order.pay_amount_cent !== undefined ? order.pay_amount_cent : order.fee_cent
      wx.showModal({
        title: '还车成功',
        content: '本次骑行 ' + order.duration_minutes + ' 分钟，费用 ¥' + feeText(order.fee_cent) + discountPart + handlingPart + '，实付 ¥' + feeText(pay) + '，是否立即支付？',
        cancelText: '稍后支付',
        confirmText: '去支付',
        success: (res) => {
          if (res.confirm && order.payment_id) {
            this.payOrder(order.payment_id)
          } else {
            wx.navigateTo({ url: '/pages/order/order' })
          }
        }
      })
    }).catch(() => {
      wx.hideLoading()
      this.setData({ finishing: false })
    })
  },

  // 模拟渠道支付（对应真实微信支付：拉起收银台 → 渠道回调 → 订单回写已支付）
  payOrder(paymentId) {
    wx.showLoading({ title: '支付中', mask: true })
    api.payment.mockConfirm(paymentId).then(() => {
      wx.hideLoading()
      wx.showToast({ title: '支付成功', icon: 'success' })
      setTimeout(() => wx.navigateTo({ url: '/pages/order/order' }), 800)
    }).catch(() => {
      wx.hideLoading()
      // 支付失败不阻断，跳订单页可对待支付订单重试
      wx.navigateTo({ url: '/pages/order/order' })
    })
  }
})
