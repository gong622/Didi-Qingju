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
      startTimeText: this.formatTime(o.start_time),
      payStatus: o.pay_status || 0,
      payText: (o.pay_status === 1) ? '已支付' : '待支付',
      paymentId: o.payment_id || 0
    }
  },

  // 待支付订单：模拟渠道支付确认（对应真实微信支付拉起+回调）
  onPayTap(e) {
    const { orderId, paymentId } = e.currentTarget.dataset
    if (!paymentId) {
      wx.showToast({ title: '支付单不存在，暂无法支付', icon: 'none' })
      return
    }
    wx.showLoading({ title: '支付中', mask: true })
    api.payment.mockConfirm(paymentId).then(() => {
      wx.hideLoading()
      wx.showToast({ title: '支付成功', icon: 'success' })
      this.loadOrders()
      if (wx.getStorageSync('ridingOrderId') == orderId) {
        this.onShow()
      }
    }).catch(() => {
      wx.hideLoading()
    })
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
