// 统一登录态管理：token / userId / nickname 唯一事实源，同步 storage 与 app.globalData
const KEY_TOKEN = 'token'
const KEY_USER_ID = 'userId'
const KEY_NICKNAME = 'nickname'

let cached = null

function load() {
  if (!cached) {
    cached = {
      token: wx.getStorageSync(KEY_TOKEN) || '',
      userId: wx.getStorageSync(KEY_USER_ID) || '',
      nickname: wx.getStorageSync(KEY_NICKNAME) || ''
    }
  }
  return cached
}

function syncAppGlobal() {
  const s = load()
  const app = typeof getApp === 'function' ? getApp() : null
  if (app && app.globalData) {
    app.globalData.token = s.token
    app.globalData.userInfo = s.userId ? { userId: s.userId, nickname: s.nickname } : null
  }
}

function getToken() {
  return load().token
}

function getUserId() {
  return load().userId
}

function getNickname() {
  return load().nickname
}

function isLoggedIn() {
  return !!getToken()
}

function saveLogin(reply) {
  const s = {
    token: reply.token || '',
    userId: reply.user_id || '',
    nickname: reply.nickname || ''
  }
  cached = s
  wx.setStorageSync(KEY_TOKEN, s.token)
  wx.setStorageSync(KEY_USER_ID, s.userId)
  wx.setStorageSync(KEY_NICKNAME, s.nickname)
  syncAppGlobal()
}

function updateNickname(nickname) {
  load().nickname = nickname || ''
  wx.setStorageSync(KEY_NICKNAME, load().nickname)
  syncAppGlobal()
}

function logout() {
  cached = { token: '', userId: '', nickname: '' }
  wx.removeStorageSync(KEY_TOKEN)
  wx.removeStorageSync(KEY_USER_ID)
  wx.removeStorageSync(KEY_NICKNAME)
  syncAppGlobal()
}

module.exports = {
  getToken,
  getUserId,
  getNickname,
  isLoggedIn,
  saveLogin,
  updateNickname,
  logout,
  syncAppGlobal
}
