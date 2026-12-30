// 用车流程共享逻辑：二维码解析 + 开锁下单（首页 / 扫码页共用）
const session = require('./session')
const env = require('../config/env')
const api = require('./api')

// 统一定位入口：useDefaultLocation=true 时返回演示默认地址（高林居茶艺餐厅），
// 否则用真实定位，失败时也兜底到默认地址，保证开锁/还车流程可用
function getLocation() {
  return new Promise((resolve) => {
    const fallback = () => resolve({
      latitude: env.defaultLocation.latitude,
      longitude: env.defaultLocation.longitude,
      label: env.defaultLocation.label,
      fallback: true
    })
    if (env.useDefaultLocation) {
      fallback()
      return
    }
    wx.getLocation({
      type: 'gcj02',
      success: (res) => resolve({ latitude: res.latitude, longitude: res.longitude }),
      fail: fallback
    })
  })
}

// 从二维码内容提取车辆编号：支持纯编号 / URL 带 bike_no 参数 / URL 末段
function parseBikeNo(raw) {
  const text = (raw || '').trim()
  const m = text.match(/[?&]bike_no=([^&]+)/i)
  if (m) return decodeURIComponent(m[1])
  const segs = text.split('/')
  return segs[segs.length - 1] || text
}

// 登录拦截：未登录弹窗引导到「我的」页
function requireLogin() {
  if (session.isLoggedIn()) return true
  wx.showModal({
    title: '请先登录',
    content: '到「我的」页登录后再用车',
    success: (r) => {
      if (r.confirm) wx.switchTab({ url: '/pages/me/me' })
    }
  })
  return false
}

// 开锁：预检车辆 → 创建订单（后端校验运营区）→ 写骑行缓存
// 失败 reject：车辆不可骑 / 服务端错误（后者由 request.js 统一 toast）
function unlock(bikeNo, position) {
  return api.bike.scanBike(bikeNo).then((bike) => {
    if (bike.status !== 0) {
      wx.showToast({ title: '车辆当前不可骑（状态 ' + bike.status + '）', icon: 'none' })
      return Promise.reject(new Error('bike not ridable'))
    }
    return api.order.create(bikeNo, position.latitude, position.longitude).then((order) => {
      wx.setStorageSync('ridingOrderId', order.order_id)
      wx.setStorageSync('ridingStartTime', order.start_time)
      wx.setStorageSync('ridingBikeNo', bikeNo)
      return order
    })
  })
}

module.exports = { parseBikeNo, requireLogin, unlock, getLocation }
