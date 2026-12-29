// 统一网络请求封装
// - 自动拼接 baseURL + apiPrefix，支持绝对 URL
// - 出站超时兜底（AI 助手路径放宽）
// - 自动携带 Authorization: Bearer <token>（来自 session 统一登录态）
// - 401 清登录态并引导重新登录；错误码 → 友好文案映射
const env = require('../config/env')
const session = require('./session')

// 后端 kratos reason → 用户友好文案（避免直接透出内部错误）
const ERROR_MESSAGES = {
  AUTH: '登录已过期，请重新登录',
  TOKEN_INVALID: '登录已过期，请重新登录',
  USER_NOT_FOUND: '用户不存在',
  USER_ALREADY_EXISTS: '手机号已注册',
  PASSWORD_WRONG: '手机号或密码错误',
  BIKE_NOT_FOUND: '车辆不存在',
  BIKE_UNAVAILABLE: '车辆不可用',
  ORDER_NOT_FOUND: '订单不存在',
  ORDER_STATE_INVALID: '订单状态不允许该操作',
  PAYMENT_FAILED: '支付处理失败，请稍后重试',
  DEPOSIT_REQUIRED: '请先缴纳押金后再骑行',
  COUPON_EXPIRED: '优惠券已过期',
  OUT_OF_SERVICE_FENCE: '超出运营区域',
  AI_UNAVAILABLE: '骑行助手暂不可用，请稍后重试'
}

let lastAuthPromptAt = 0

function buildURL(path) {
  if (/^https?:\/\//i.test(path)) return path
  return env.baseURL + env.apiPrefix + path
}

function friendlyMessage(res) {
  const reason = res && res.data && res.data.reason
  if (reason && ERROR_MESSAGES[reason]) return ERROR_MESSAGES[reason]
  return (res && res.data && res.data.message) || '请求失败，请稍后重试'
}

function handleUnauthorized() {
  session.logout()
  const now = Date.now()
  // 并发请求同时 401 时只提示一次，避免 toast 堆叠
  if (now - lastAuthPromptAt > 3000) {
    lastAuthPromptAt = now
    wx.showToast({ title: '登录已过期，请重新登录', icon: 'none' })
    if (getCurrentPages().length) {
      wx.switchTab({ url: '/pages/me/me' })
    }
  }
}

function requestTimeout(path) {
  if (typeof path === 'string' && path.indexOf('/assistant') === 0) {
    return env.assistantTimeout || 60000
  }
  return env.requestTimeout || 15000
}

function request(path, method = 'GET', data = {}) {
  return new Promise((resolve, reject) => {
    const token = session.getToken()
    wx.request({
      url: buildURL(path),
      method,
      data,
      timeout: requestTimeout(path),
      header: {
        'Content-Type': 'application/json',
        'Authorization': token ? 'Bearer ' + token : ''
      },
      success(res) {
        if (res.statusCode >= 200 && res.statusCode < 300) {
          resolve(res.data)
        } else if (res.statusCode === 401) {
          handleUnauthorized()
          reject(res)
        } else {
          const msg = friendlyMessage(res)
          wx.showToast({ title: msg.slice(0, 30), icon: 'none' })
          reject(res)
        }
      },
      fail(err) {
        const msg = (err && err.errMsg && err.errMsg.indexOf('timeout') >= 0)
          ? '请求超时，请重试'
          : '网络不可用，请检查网络'
        wx.showToast({ title: msg, icon: 'none' })
        reject(err)
      }
    })
  })
}

const api = {
  get(path, data) {
    return request(path, 'GET', data)
  },
  post(path, data) {
    return request(path, 'POST', data)
  },
  put(path, data) {
    return request(path, 'PUT', data)
  },
  del(path, data) {
    return request(path, 'DELETE', data)
  }
}

module.exports = api
