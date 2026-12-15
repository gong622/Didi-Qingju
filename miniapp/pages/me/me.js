const env = require('../../config/env')
const api = require('../../services/api')

Page({
  data: {
    logged: false,
    nickname: '',
    userId: '',
    showDebugLogin: !!env.localTestLogin,
    debugPhone: '',
    debugPassword: ''
  },

  onShow() {
    const logged = !!wx.getStorageSync('token')
    this.setData({
      logged,
      nickname: wx.getStorageSync('nickname') || '',
      userId: wx.getStorageSync('userId') || ''
    })
  },

  // 微信登录：wx.login 拿 code → 后端换 openid → JWT
  onWxLogin() {
    wx.login({
      success: (res) => {
        if (!res.code) {
          wx.showToast({ title: 'wx.login 失败', icon: 'none' })
          return
        }
        wx.showLoading({ title: '登录中', mask: true })
        api.auth.wxLogin(res.code).then((reply) => {
          this.saveLogin(reply)
        }).catch(() => {
          wx.hideLoading()
        })
      }
    })
  },

  onPhoneInput(e) {
    this.setData({ debugPhone: e.detail.value })
  },

  onPasswordInput(e) {
    this.setData({ debugPassword: e.detail.value })
  },

  // 调试手机号密码登录（开发者后门）
  onDebugLogin() {
    const { debugPhone, debugPassword } = this.data
    if (!debugPhone || !debugPassword) {
      wx.showToast({ title: '请输入手机号和密码', icon: 'none' })
      return
    }
    wx.showLoading({ title: '登录中', mask: true })
    api.auth.login(debugPhone, debugPassword).then((reply) => {
      this.saveLogin(reply)
    }).catch(() => {
      wx.hideLoading()
    })
  },

  saveLogin(reply) {
    wx.setStorageSync('token', reply.token)
    wx.setStorageSync('userId', reply.user_id)
    wx.setStorageSync('nickname', reply.nickname)
    wx.hideLoading()
    wx.showToast({ title: '登录成功', icon: 'success' })
    this.setData({ logged: true, nickname: reply.nickname, userId: reply.user_id })
  },

  onLogout() {
    wx.removeStorageSync('token')
    wx.removeStorageSync('userId')
    wx.removeStorageSync('nickname')
    this.setData({ logged: false, nickname: '', userId: '' })
  }
})
