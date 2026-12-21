// 统一网络请求封装（骨架占位）
// - 自动拼接 baseURL + apiPrefix
// - 自动携带 Authorization: Bearer <token>
// - 统一错误提示
const env = require('../config/env')

function buildURL(path) {
  if (path.startsWith('http')) return path
  return env.baseURL + env.apiPrefix + path
}

function request(path, method = 'GET', data = {}) {
  return new Promise((resolve, reject) => {
    const token = wx.getStorageSync('token') || ''
    wx.request({
      url: buildURL(path),
      method,
      data,
      header: {
        'Content-Type': 'application/json',
        'Authorization': token ? 'Bearer ' + token : ''
      },
      success(res) {
        if (res.statusCode >= 200 && res.statusCode < 300) {
          resolve(res.data)
        } else if (res.statusCode === 401) {
          wx.removeStorageSync('token')
          wx.showToast({ title: '登录已过期，请重新登录', icon: 'none' })
          reject(res)
        } else {
          const msg = (res.data && res.data.message) || '请求失败'
          wx.showToast({ title: msg, icon: 'none' })
          reject(res)
        }
      },
      fail(err) {
        wx.showToast({ title: '网络不可用', icon: 'none' })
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
