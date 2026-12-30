// 青桔单车小程序全局入口
const session = require('./services/session')

App({
  globalData: {
    token: '',
    userInfo: null
  },

  onLaunch() {
    // 统一由 session 模块从本地缓存恢复登录态并同步 globalData
    session.syncAppGlobal()
  }
})
