// 我的页（骨架占位）
Page({
  data: {
    loggedIn: false
  },

  onLoginTap() {
    // 真实逻辑：POST /auth/login 换取 token 存入 storage
    wx.showToast({ title: '占位：登录', icon: 'none' })
  }
})
