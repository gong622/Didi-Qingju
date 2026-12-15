// 扫码页（骨架占位）
Page({
  data: {
    result: ''
  },

  onScanTap() {
    // 真实逻辑：wx.scanCode → 调 bike-service ScanBike
    wx.showToast({ title: '占位：扫码开锁', icon: 'none' })
  }
})
