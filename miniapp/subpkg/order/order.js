const session = require('../../services/session')
const api = require('../../services/api')

const STATUS_TEXT = ['骑行中', '已完成', '已取消']
const PAGE_SIZE = 20

Page({
  data: {
    logged: false,
    riding: null,
    orders: [],
    hasMore: false,
    loading: false,
    loadingMore: false
  },

  onShow() {
    const logged = session.isLoggedIn()
    this.setData({ logged })
    if (!logged) {
      this.setData({ orders: [], riding: null, hasMore: false })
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
    this.reloadOrders()
  },

  // 下拉刷新
  onPullDownRefresh() {
    if (!this.data.logged) {
      wx.stopPullDownRefresh()
      return
    }
    this.reloadOrders(() => wx.stopPullDownRefresh())
  },

  // 触底加载下一页
  onReachBottom() {
    if (!this.data.logged || !this.data.hasMore || this.data.loadingMore) return
    this.setData({ loadingMore: true })
    this.loadPage(this.pageNum + 1, () => this.setData({ loadingMore: false }))
  },

  reloadOrders(done) {
    const userId = wx.getStorageSync('userId')
    if (!userId) return
    this.userId = userId
    this.loadPage(1, done)
  },

  loadPage(pageNum, done) {
    this.pageNum = pageNum
    if (pageNum === 1) this.setData({ loading: true })
    api.order.list(this.userId, pageNum).then((res) => {
      const list = (res.orders || []).map((o) => this.decorate(o))
      const merged = (pageNum === 1) ? list : this.data.orders.concat(list)
      const total = (res.page && res.page.total) || 0
      // page.total 缺失时按「满页说明可能还有」兜底
      const hasMore = total > 0 ? merged.length < total : list.length === PAGE_SIZE
      this.setData({ orders: merged, hasMore, loading: false })
      if (done) done()
    }).catch(() => {
      this.setData({ loading: false })
      if (done) done()
    })
  },

  decorate(o) {
    const payCent = o.pay_amount_cent !== undefined ? o.pay_amount_cent : (o.fee_cent - (o.discount_cent || 0))
    return {
      orderId: o.order_id,
      bikeNo: o.bike_no,
      status: o.status,
      statusText: STATUS_TEXT[o.status] || '未知',
      duration: o.duration_minutes,
      fee: (o.fee_cent / 100).toFixed(2),
      discount: (o.discount_cent || 0),
      handling: (o.handling_fee_cent || 0),
      pay: (payCent / 100).toFixed(2),
      startTimeText: this.formatTime(o.start_time),
      payStatus: o.pay_status || 0,
      payText: (o.pay_status === 1) ? '已支付' : '待支付',
      paymentId: o.payment_id || 0,
      trackable: o.status !== 2
    }
  },

  // 有效支付单 ID：kratos 零值 int64 会以字符串 "0" 下发（truthy），falsy 判断拦不住；
  // 雪花 ID 超出 JS 安全整数，保持字符串传递
  validPaymentId(paymentId) {
    return (paymentId && Number(paymentId) > 0) ? String(paymentId) : ''
  },

  // 待支付订单：模拟渠道支付确认（对应真实微信支付拉起+回调），成功后进结算页
  onPayTap(e) {
    const { orderId, paymentId } = e.currentTarget.dataset
    const payId = this.validPaymentId(paymentId)
    if (!payId) {
      // 还车时建单失败的历史单（待支付且无支付单）：先补建支付单再确认支付
      wx.showLoading({ title: '创建支付单', mask: true })
      api.order.ensurePayment(orderId).then((o) => {
        wx.hideLoading()
        const id = this.validPaymentId(o && o.payment_id)
        if (!id) {
          wx.showToast({ title: '支付单创建失败，请稍后重试', icon: 'none' })
          return
        }
        this.doMockPay(orderId, id)
      }).catch(() => {
        wx.hideLoading()
        wx.showToast({ title: '支付单创建失败，请稍后重试', icon: 'none' })
      })
      return
    }
    this.doMockPay(orderId, payId)
  },

  doMockPay(orderId, paymentId) {
    wx.showLoading({ title: '支付中', mask: true })
    api.payment.mockConfirm(paymentId).then(() => {
      wx.hideLoading()
      wx.showToast({ title: '支付成功', icon: 'success' })
      setTimeout(() => wx.redirectTo({ url: '/pages/settle/settle?order_id=' + orderId }), 600)
    }).catch(() => {
      wx.hideLoading()
    })
  },

  // 点订单项：已完成订单查看结算页（骑行中订单走顶部骑行卡片入口）
  onOrderTap(e) {
    const { orderId, status } = e.currentTarget.dataset
    if (status === 1) {
      wx.navigateTo({ url: '/pages/settle/settle?order_id=' + orderId })
    }
  },

  // 查看订单骑行轨迹
  goTrack(e) {
    const orderId = e.currentTarget.dataset.orderId
    wx.navigateTo({ url: '/subpkg/track/track?order_id=' + orderId })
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
