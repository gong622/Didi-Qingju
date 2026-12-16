// 扫码用车页：wx.scanCode 识别车辆编号 → 预检 → 创建订单进骑行页
const ride = require('../../services/ride')

Page({
  data: {
    manualNo: '',
    loading: false
  },

  onManualInput(e) {
    this.setData({ manualNo: e.detail.value })
  },

  onScanTap() {
    if (!ride.requireLogin()) return
    wx.scanCode({
      onlyFromCamera: false,
      success: (res) => this.unlock(ride.parseBikeNo(res.result)),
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
    this.unlock(no)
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
        wx.navigateTo({ url: '/pages/riding/riding' })
      }).catch(() => {
        wx.hideLoading()
      }).finally(() => {
        this.setData({ loading: false })
      })
    })
  }
})
