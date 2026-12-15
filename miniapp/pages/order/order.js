const api = require('../../services/api')

const STATUS_TEXT = ['骑行中', '已完成', '已取消']

Page({
  data: {
    logged: false,
    riding: null,
    orders: []
  },

  onShow() {
    const logged = !!wx.getStorageSync('token')
    this.setData({ logged })
    if (!logged) {
      this.setData({ orders: [], riding: null })
      return
    }
    const ridingId = wx.getStorageSync('ridingOrderId')
    if (ridingId) {
      api.order.get(ridingId).then((o) => {
        this.setData({ riding: this.decorate(o) })
      }).catch(() => {
        this.setData({ riding: null })
      })
    } else {
      this.setData({ riding: null })
    }
    this.loadOrders()
  },

  loadOrders() {
    const userId = wx.getStorageSync('userId')
    if (!userId) return
    api.order.list(userId, 1).then((res) => {
      const orders = (res.orders || []).map((o) => this.decorate(o))
      this.setData({ orders })
    }).catch(() => {})
  },

  decorate(o) {
    return {
      orderId: o.order_id,
      bikeNo: o.bike_no,
      status: o.status,
      statusText: STATUS_TEXT[o.status] || '未知',
      duration: o.duration_minutes,
      fee: (o.fee_cent / 100).toFixed(2),
      startTimeText: this.formatTime(o.start_time)
    }
  },

  formatTime(unix) {
    if (!unix) return ''
    const d = new Date(unix * 1000)
    const p = (n) => String(n).padStart(2, '0')
    return d.getFullYear() + '-' + p(d.getMonth() + 1) + '-' + p(d.getDate()) + ' ' + p(d.getHours()) + ':' + p(d.getMinutes())
  },

  // 继续进行中的骑行
  goRiding() {
    wx.navigateTo({ url: '/pages/riding/riding' })
  },

  goLogin() {
    wx.switchTab({ url: '/pages/me/me' })
  }
})
