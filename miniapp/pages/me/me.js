const env = require('../../config/env')
const api = require('../../services/api')

Page({
  data: {
    logged: false,
    nickname: '',
    userId: '',
    phone: '',
    memberSinceText: '',
    showDebugLogin: !!env.localTestLogin,
    showReg: false,
    regPhone: '',
    regPassword: '',
    regNickname: '',
    showNickEdit: false,
    nickInput: '',
    debugPhone: '',
    debugPassword: '',
    depositText: ''
  },

  onShow() {
    const logged = !!wx.getStorageSync('token')
    this.setData({ logged })
    if (logged) {
      this.loadProfile()
      this.loadDepositStatus()
    } else {
      this.setData({ nickname: '', userId: '', phone: '', memberSinceText: '', depositText: '' })
    }
  },

  // 押金状态（已缴 99 元 / 未缴纳；订单结算后自动退还）
  loadDepositStatus() {
    api.payment.depositStatus().then((d) => {
      const depositText = d.status === 'HELD' ? '已缴纳 ¥99.00（结算后自动退还）' : '未缴纳'
      this.setData({ depositText })
    }).catch(() => {})
  },

  // 拉取用户资料（昵称 / 手机号 / 注册时间）
  loadProfile() {
    const userId = wx.getStorageSync('userId')
    if (!userId) return
    api.user.get(userId).then((u) => {
      const nickname = u.nickname || ''
      wx.setStorageSync('nickname', nickname)
      this.setData({
        nickname,
        userId: u.user_id || userId,
        phone: this.maskPhone(u.phone),
        memberSinceText: this.formatTime(u.created_at)
      })
    }).catch(() => {})
  },

  maskPhone(phone) {
    const p = String(phone || '')
    return p.length === 11 ? p.slice(0, 3) + '****' + p.slice(7) : p
  },

  // --- 昵称编辑 ---
  onNickEdit() {
    this.setData({ showNickEdit: true, nickInput: this.data.nickname })
  },

  onNickInput(e) {
    this.setData({ nickInput: e.detail.value })
  },

  onNickSave() {
    const nickname = (this.data.nickInput || '').trim()
    if (!nickname) {
      wx.showToast({ title: '昵称不能为空', icon: 'none' })
      return
    }
    const userId = wx.getStorageSync('userId')
    wx.showLoading({ title: '保存中', mask: true })
    api.user.update(userId, { nickname }).then(() => {
      wx.hideLoading()
      wx.showToast({ title: '已保存', icon: 'success' })
      wx.setStorageSync('nickname', nickname)
      this.setData({ nickname, showNickEdit: false })
    }).catch(() => {
      wx.hideLoading()
    })
  },

  onNickCancel() {
    this.setData({ showNickEdit: false })
  },

  // --- 注册 ---
  onToggleReg() {
    this.setData({ showReg: !this.data.showReg })
  },

  onRegPhoneInput(e) {
    this.setData({ regPhone: e.detail.value })
  },

  onRegPasswordInput(e) {
    this.setData({ regPassword: e.detail.value })
  },

  onRegNicknameInput(e) {
    this.setData({ regNickname: e.detail.value })
  },

  onRegister() {
    const { regPhone, regPassword, regNickname } = this.data
    if (!regPhone || !regPassword) {
      wx.showToast({ title: '请填写手机号和密码', icon: 'none' })
      return
    }
    wx.showLoading({ title: '注册中', mask: true })
    api.auth.register(regPhone, regPassword, regNickname).then((reply) => {
      wx.hideLoading()
      wx.showToast({ title: '注册成功，请登录', icon: 'success' })
      // 注册成功后预填调试登录表单
      this.setData({
        showReg: false,
        debugPhone: reply.phone || regPhone,
        debugPassword: regPassword
      })
    }).catch(() => {
      wx.hideLoading()
    })
  },

  // --- 登录 ---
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
    this.loadProfile()
  },

  onLogout() {
    wx.removeStorageSync('token')
    wx.removeStorageSync('userId')
    wx.removeStorageSync('nickname')
    this.setData({
      logged: false,
      nickname: '',
      userId: '',
      phone: '',
      memberSinceText: '',
      showNickEdit: false,
      showReg: false
    })
  },

  // --- 菜单入口 ---
  goCoupons() {
    wx.navigateTo({ url: '/pages/coupon/coupon' })
  },

  goRideCard() {
    // 骑行卡是 tabBar 页面，须用 switchTab
    wx.switchTab({ url: '/pages/ride-card/ride-card' })
  },

  goReport() {
    wx.navigateTo({ url: '/pages/report/report' })
  },

  goAssistant() {
    wx.navigateTo({ url: '/pages/assistant/assistant' })
  },

  goOrders() {
    // 订单页已移出 tabBar，改用普通页面跳转
    wx.navigateTo({ url: '/pages/order/order' })
  },

  formatTime(unix) {
    if (!unix) return ''
    const d = new Date(unix * 1000)
    const p = (n) => String(n).padStart(2, '0')
    return d.getFullYear() + '-' + p(d.getMonth() + 1) + '-' + p(d.getDate())
  }
})
