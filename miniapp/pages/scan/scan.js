// 扫码用车页：wx.scanCode 识别车辆编号 → 开锁前确认 → 创建订单进骑行页
// 编号开锁兜底入口也在本页（首页不再提供手输面板）
const ride = require('../../services/ride')
const pricing = require('../../services/pricing')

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
    priceLine: ''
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
      confirmVisible: true,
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

  unlock(bikeNo) {
    if (!bikeNo) {
      wx.showToast({ title: '未识别到车辆编号', icon: 'none' })
      return
    }
    if (this.data.loading) return
    this.setData({ loading: true })
    wx.showLoading({ title: '开锁中', mask: true })
    ride.getLocation().then((pos) => {
      ride.unlock(bikeNo, pos).then(() => {
        wx.hideLoading()
        wx.redirectTo({ url: '/pages/riding/riding' })
      }).catch(() => {
        wx.hideLoading()
        this.setData({ confirmVisible: false, pendingBikeNo: '' })
      }).finally(() => {
        this.setData({ loading: false })
      })
    })
  }
})
