// 扫码用车页：wx.scanCode 识别车辆编号 → 开锁前确认 → 押金校验 → 创建订单进骑行页
// 编号开锁兜底入口也在本页（首页不再提供手输面板）
const ride = require('../../services/ride')
const pricing = require('../../services/pricing')
const api = require('../../services/api')

// 押金金额（分）：99 元
const DEPOSIT_AMOUNT_CENT = 9900

// 开锁前确认项（短句，说后果不说规则）
const CONFIRM_ITEMS = [
  '检查车辆：刹车、车把正常，无明显破损',
  '一人一车，不载人；骑电单车戴好头盔',
  '还车请停在白色 P 框内，区外还车收调度费 ¥10'
]

Page({
  data: {
    manualNo: '',
    loading: false,
    // 开锁前确认
    confirmVisible: false,
    pendingBikeNo: '',
    confirmItems: CONFIRM_ITEMS,
    priceLine: '',
    // 押金缴纳层（未缴押金时拦截展示）
    depositVisible: false,
    depositPaying: false,
    depositAmountText: '99.00',
    // 押金层打开时捕获的车辆编号（独立于 pendingBikeNo，避免中途被清空导致续跑开锁丢车号）
    depositBikeNo: ''
  },

  onLoad(options) {
    // 首页扫码直达：携带车辆编号直接进入确认
    const bikeNo = decodeURIComponent((options && options.bike_no) || '')
    if (bikeNo) this.showConfirm(bikeNo)
  },

  onManualInput(e) {
    this.setData({ manualNo: e.detail.value })
  },

  onScanTap() {
    if (!ride.requireLogin()) return
    wx.scanCode({
      onlyFromCamera: false,
      success: (res) => {
        const bikeNo = ride.parseBikeNo(res.result)
        if (!bikeNo) {
          wx.showToast({ title: '未识别到车辆编号', icon: 'none' })
          return
        }
        this.showConfirm(bikeNo)
      },
      fail: () => {}
    })
  },

  // 手动输入编号兜底（演示可直接输 QJ0001）
  onManualUnlock() {
    if (!ride.requireLogin()) return
    const no = (this.data.manualNo || '').trim().toUpperCase()
    if (!no) {
      wx.showToast({ title: '请输入车辆编号', icon: 'none' })
      return
    }
    this.showConfirm(no)
  },

  // 开锁前确认：展示关键提醒 + 当前档计价一行
  showConfirm(bikeNo) {
    const tier = pricing.feeTier(Math.floor(Date.now() / 1000))
    this.setData({
      pendingBikeNo: bikeNo,
      depositBikeNo: bikeNo,
      confirmVisible: true,
      depositVisible: false,
      priceLine: '起步 ¥' + pricing.feeText(tier.base) + ' / ' + tier.baseMin + '分钟 · 超出后每 ' + tier.unitMin + ' 分钟 ¥' + pricing.feeText(tier.unit)
    })
  },

  onConfirmUnlock() {
    this.unlock(this.data.pendingBikeNo)
  },

  onCancelConfirm() {
    this.setData({ confirmVisible: false, pendingBikeNo: '' })
  },

  // 查看完整计价规则（简版提示，完整规则在首页工具条）
  onPriceDetail() {
    wx.showModal({
      title: '计价规则',
      content: this.data.priceLine + '。区外还车收调度费 ¥10，结算不足 ¥0.50 按 ¥0.50 计。完整规则见首页「计价规则」。',
      showCancel: false
    })
  },

  // 开锁主流程：先校验押金（未缴弹押金层），已缴才走预检 + 建单
  unlock(bikeNo) {
    if (!bikeNo) {
      wx.showToast({ title: '未识别到车辆编号', icon: 'none' })
      return
    }
    if (this.data.loading) return
    this.setData({ loading: true })
    wx.showLoading({ title: '开锁中', mask: true })
    api.payment.depositStatus().then((d) => {
      if (d.status === 'HELD') {
        // 先收掉本方法开头的 loading，避免与 doUnlock 内部的 showLoading 不配对
        wx.hideLoading()
        this.doUnlock(bikeNo)
        return
      }
      // 未缴押金：隐藏确认层，弹押金缴纳层（捕获车号供缴费后续跑开锁）
      wx.hideLoading()
      this.setData({ loading: false, confirmVisible: false, depositVisible: true, depositBikeNo: bikeNo })
    }).catch((err) => {
      console.error('[scan] deposit status failed', err)
      wx.hideLoading()
      this.setData({ loading: false, confirmVisible: false })
    })
  },

  // 预检车辆并建单（showLoading 由本方法自管，可从押金缴纳成功后直接续跑）
  doUnlock(bikeNo) {
    wx.showLoading({ title: '开锁中', mask: true })
    ride.getLocation().then((pos) => {
      ride.unlock(bikeNo, pos).then(() => {
        wx.hideLoading()
        wx.redirectTo({ url: '/pages/riding/riding' })
      }).catch((err) => {
        console.error('[scan] unlock failed', err)
        wx.hideLoading()
        this.setData({ loading: false })
        // 后端押金强拦截兜底：引导缴纳押金（捕获车号供缴费后续跑开锁）
        const reason = err && err.data && err.data.reason
        if (reason === 'DEPOSIT_REQUIRED') {
          this.setData({ confirmVisible: false, depositVisible: true, depositBikeNo: bikeNo })
        } else {
          this.setData({ confirmVisible: false, pendingBikeNo: '' })
        }
      }).finally(() => {
        this.setData({ loading: false })
      })
    })
  },

  onCancelDeposit() {
    this.setData({ depositVisible: false, pendingBikeNo: '' })
  },

  // 缴纳押金：两段式 mock 支付（创建押金支付单 → 模拟渠道确认），成功后直接续跑开锁
  onPayDeposit() {
    if (this.data.depositPaying) return
    const userId = wx.getStorageSync('userId')
    if (!userId) {
      ride.requireLogin()
      return
    }
    this.setData({ depositPaying: true })
    wx.showLoading({ title: '缴纳押金中', mask: true })
    api.payment.create({
      order_id: 0,
      user_id: userId,
      channel: 'mock',
      amount_cent: DEPOSIT_AMOUNT_CENT,
      biz_type: 'deposit'
    }).then((reply) => api.payment.mockConfirm(reply.payment_id))
      .then(() => api.payment.depositStatus())
      .then((d) => {
        this.setData({ depositPaying: false, loading: false })
        if (d.status !== 'HELD') {
          wx.hideLoading()
          wx.showToast({ title: '押金状态未生效，请重试', icon: 'none' })
          return
        }
        // 押金已在存：直接续跑开锁（跳过重复押金查询与 loading 守卫；
        // 车号优先用押金层打开时捕获的 depositBikeNo，避免 pendingBikeNo 被中途清空）
        const bikeNo = this.data.depositBikeNo || this.data.pendingBikeNo
        if (!bikeNo) {
          console.warn('[scan] deposit paid but bikeNo lost', { depositBikeNo: this.data.depositBikeNo, pendingBikeNo: this.data.pendingBikeNo })
          wx.hideLoading()
          this.setData({ depositVisible: false })
          wx.showToast({ title: '车辆信息已失效，请重新扫码', icon: 'none' })
          return
        }
        this.setData({ depositVisible: false, confirmVisible: false })
        this.doUnlock(bikeNo)
      }).catch((err) => {
        console.error('[scan] pay deposit failed', err)
        wx.hideLoading()
        this.setData({ depositPaying: false })
        wx.showToast({ title: '押金支付失败，请重试', icon: 'none' })
      })
  }
})
