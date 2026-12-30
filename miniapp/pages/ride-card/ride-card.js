// 骑行卡页：我的卡 + 套餐购买（mock 两段式支付）
const session = require('../../services/session')
const api = require('../../services/api')

const CARD_STATUS = ['生效中', '次数用尽', '已过期']

Page({
  data: {
    logged: false,
    loading: false,
    products: [],   // 套餐列表（含展示字段）
    mine: [],       // 我的骑行卡
    selectedId: 0,  // 当前选中套餐 ID
    totalText: '0.00',
    paying: false
  },

  onShow() {
    const logged = session.isLoggedIn()
    this.setData({ logged })
    if (logged) this.reload()
  },

  goLogin() {
    wx.switchTab({ url: '/pages/me/me' })
  },

  reload() {
    const userId = wx.getStorageSync('userId')
    if (!userId) return
    this.userId = userId
    this.setData({ loading: true })
    Promise.all([
      api.activity.rideCards(),
      api.activity.myRideCards(userId)
    ]).then(([prodRes, mineRes]) => {
      // 注意：网关（protojson）把 int64 字段序列化为字符串，数值比较前必须转 Number
      const products = (prodRes.products || []).map((p) => ({
        productId: Number(p.product_id),
        title: p.title,
        desc: p.description,
        tag: p.tag || '',
        priceText: (p.price_cent / 100).toFixed(2),
        originalText: p.original_price_cent > 0 ? (p.original_price_cent / 100).toFixed(2) : '',
        unlimited: Number(p.ride_count) === 0
      }))
      const mine = (mineRes.cards || []).map((c) => {
        const rideCount = Number(c.ride_count)
        const remainCount = Number(c.remain_count)
        return {
          userRideCardId: c.user_ride_card_id,
          title: c.title,
          status: c.status,
          statusText: CARD_STATUS[c.status] || '未知',
          unlimited: rideCount === 0,
          countText: rideCount === 0 ? '不限次使用' : ('已用 ' + (rideCount - remainCount) + '/' + rideCount + ' 次'),
          expireText: this.formatTime(Number(c.expire_at))
        }
      })
      const selectedId = products.length ? products[0].productId : 0
      this.setData({
        products,
        mine,
        loading: false,
        selectedId,
        totalText: this.totalOf(products, selectedId)
      })
    }).catch(() => {
      this.setData({ loading: false })
    })
  },

  totalOf(products, selectedId) {
    const hit = products.find((p) => p.productId === selectedId)
    return hit ? hit.priceText : '0.00'
  },

  onSelectTap(e) {
    const productId = Number(e.currentTarget.dataset.productId)
    this.setData({
      selectedId: productId,
      totalText: this.totalOf(this.data.products, productId)
    })
  },

  onBuyTap() {
    if (this.data.paying || !this.data.selectedId) return
    this.setData({ paying: true })
    wx.showLoading({ title: '创建订单', mask: true })
    // 两段式 mock 支付：建购卡单+支付单 → 模拟渠道回调 → 后端激活骑行卡
    api.activity.purchaseRideCard(this.data.selectedId, this.userId).then((res) => {
      return api.payment.mockConfirm(res.payment_id).then(() => res)
    }).then(() => {
      wx.hideLoading()
      this.setData({ paying: false })
      wx.showToast({ title: '开通成功', icon: 'success' })
      this.reload()
    }).catch(() => {
      wx.hideLoading()
      this.setData({ paying: false })
    })
  },

  formatTime(unix) {
    if (!unix) return ''
    const d = new Date(unix * 1000)
    const p = (n) => String(n).padStart(2, '0')
    return d.getFullYear() + '-' + p(d.getMonth() + 1) + '-' + p(d.getDate())
  }
})
