// 优惠券页：可领取券列表 + 我的券（双 Tab）
const session = require('../../services/session')
const api = require('../../services/api')
const ride = require('../../services/ride')

const COUPON_STATUS = ['未使用', '已使用', '已过期']

Page({
  data: {
    logged: false,
    tab: 'available',
    coupons: [],
    mine: [],
    loading: false
  },

  onShow() {
    const logged = session.isLoggedIn()
    this.setData({ logged })
    if (logged) this.reload()
  },

  onTabTap(e) {
    this.setData({ tab: e.currentTarget.dataset.tab })
  },

  goLogin() {
    wx.switchTab({ url: '/pages/me/me' })
  },

  reload() {
    const userId = wx.getStorageSync('userId')
    if (!userId) return
    this.userId = userId
    this.setData({ loading: true })
    // 我的券不带模板信息，需同时拉券模板做联表展示
    Promise.all([
      api.activity.coupons(1),
      api.activity.myCoupons(userId, 1)
    ]).then(([avail, mineRes]) => {
      const coupons = (avail.coupons || []).map((c) => this.decorateCoupon(c))
      const tplMap = {}
      coupons.forEach((c) => { tplMap[c.couponId] = c })
      const mine = (mineRes.coupons || []).map((uc) => {
        const tpl = tplMap[uc.coupon_id] || {}
        return {
          userCouponId: uc.user_coupon_id,
          couponId: uc.coupon_id,
          title: tpl.title || ('优惠券 #' + uc.coupon_id),
          amountText: tpl.amountText || '0.00',
          thresholdText: tpl.thresholdText || '',
          status: uc.status,
          statusText: COUPON_STATUS[uc.status] || '未知',
          expireText: this.formatTime(uc.expire_at)
        }
      })
      this.setData({ coupons, mine, loading: false })
    }).catch(() => {
      this.setData({ loading: false })
    })
  },

  decorateCoupon(c) {
    return {
      couponId: c.coupon_id,
      title: c.title,
      amountText: (c.amount_cent / 100).toFixed(2),
      thresholdText: c.threshold_cent > 0 ? ('满 ' + (c.threshold_cent / 100).toFixed(2) + ' 元可用') : '无门槛',
      stock: c.stock,
      validDays: c.valid_days
    }
  },

  onClaimTap(e) {
    if (this.data.loading) return
    const couponId = e.currentTarget.dataset.couponId
    wx.showLoading({ title: '领取中', mask: true })
    api.activity.claim(couponId, this.userId).then(() => {
      wx.hideLoading()
      wx.showToast({ title: '领取成功', icon: 'success' })
      this.reload()
    }).catch(() => {
      wx.hideLoading()
    })
  },

  formatTime(unix) {
    if (!unix) return ''
    const d = new Date(unix * 1000)
    const p = (n) => String(n).padStart(2, '0')
    return d.getFullYear() + '-' + p(d.getMonth() + 1) + '-' + p(d.getDate())
  }
})
