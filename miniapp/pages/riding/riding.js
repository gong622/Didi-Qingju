const api = require('../../services/api')

// 计费规则（与后端 order-service 保持一致）：起步 150 分含 15 分钟，之后每 15 分钟 100 分
const BASE_FEE_CENT = 150
const BASE_MINUTES = 15
const UNIT_FEE_CENT = 100
const UNIT_MINUTES = 15

// 轨迹上报间隔（秒）
const UPLOAD_INTERVAL = 15

function estimateFee(minutes) {
  if (minutes <= BASE_MINUTES) return BASE_FEE_CENT
  const extra = minutes - BASE_MINUTES
  const units = Math.ceil(extra / UNIT_MINUTES)
  return BASE_FEE_CENT + units * UNIT_FEE_CENT
}

function feeText(cent) {
  return (cent / 100).toFixed(2)
}

Page({
  data: {
    bikeNo: '',
    durationText: '00:00',
    feeText: feeText(BASE_FEE_CENT),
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
  },

  onUnload() {
    clearInterval(this.timer)
    clearInterval(this.uploader)
  },

  tick() {
    const seconds = Math.max(0, Math.floor(Date.now() / 1000) - this.startTime)
    const mm = String(Math.floor(seconds / 60)).padStart(2, '0')
    const ss = String(seconds % 60).padStart(2, '0')
    this.setData({
      durationText: mm + ':' + ss,
      feeText: feeText(estimateFee(Math.floor(seconds / 60)))
    })
  },

  getLocation() {
    return new Promise((resolve) => {
      wx.getLocation({
        type: 'gcj02',
        success: (res) => resolve({ latitude: res.latitude, longitude: res.longitude }),
        fail: () => resolve(null)
      })
    })
  },

  uploadLocation() {
    this.getLocation().then((pos) => {
      if (!pos) return
      api.location.upload(this.orderId, pos.latitude, pos.longitude).catch(() => {})
    })
  },

  // 还车：取当前位置，后端校验还车点（不在范围内会返回最近还车点引导）
  onFinishTap() {
    if (this.data.finishing) return
    this.setData({ finishing: true })
    wx.showLoading({ title: '还车中', mask: true })
    this.getLocation().then((pos) => {
      if (!pos) {
        wx.hideLoading()
        wx.showToast({ title: '定位失败，请检查定位权限', icon: 'none' })
        this.setData({ finishing: false })
        return
      }
      return api.order.finish(this.orderId, pos.latitude, pos.longitude).then((order) => {
        clearInterval(this.timer)
        clearInterval(this.uploader)
        wx.removeStorageSync('ridingOrderId')
        wx.removeStorageSync('ridingStartTime')
        wx.removeStorageSync('ridingBikeNo')
        wx.hideLoading()
        wx.showModal({
          title: '还车成功',
          content: '本次骑行 ' + order.duration_minutes + ' 分钟，费用 ¥' + feeText(order.fee_cent) + '，是否立即支付？',
          cancelText: '稍后支付',
          confirmText: '去支付',
          success: (res) => {
            if (res.confirm && order.payment_id) {
              this.payOrder(order.payment_id)
            } else {
              wx.switchTab({ url: '/pages/order/order' })
            }
          }
        })
      }).catch(() => {
        wx.hideLoading()
        this.setData({ finishing: false })
      })
    })
  },

  // 模拟渠道支付（对应真实微信支付：拉起收银台 → 渠道回调 → 订单回写已支付）
  payOrder(paymentId) {
    wx.showLoading({ title: '支付中', mask: true })
    api.payment.mockConfirm(paymentId).then(() => {
      wx.hideLoading()
      wx.showToast({ title: '支付成功', icon: 'success' })
      setTimeout(() => wx.switchTab({ url: '/pages/order/order' }), 800)
    }).catch(() => {
      wx.hideLoading()
      // 支付失败不阻断，跳订单页可对待支付订单重试
      wx.switchTab({ url: '/pages/order/order' })
    })
  }
})
