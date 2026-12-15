// 青桔单车小程序全局入口（骨架占位）
App({
  globalData: {
    token: '',
    userInfo: null
  },

  onLaunch() {
    // 启动时从本地缓存恢复登录态
    const token = wx.getStorageSync('token')
    if (token) {
      this.globalData.token = token
    }
  }
})
