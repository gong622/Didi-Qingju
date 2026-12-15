const api = require('../../services/api')

// 演示中心：郑州金水区农业路 × 政七街交叉口（gcj02）
const DEFAULT_CENTER = { latitude: 34.786302, longitude: 113.687333 }

// 圆形围栏拟合点数
const CIRCLE_POINTS = 36

Page({
  data: {
    latitude: DEFAULT_CENTER.latitude,
    longitude: DEFAULT_CENTER.longitude,
    markers: [],
    polyline: [],
    logged: false,
    manualNo: '',
    loading: false
  },

  onLoad() {
    this.loadFences()
    this.locate()
  },

  onShow() {
    const logged = !!wx.getStorageSync('token')
    this.setData({ logged })
    if (logged) {
      this.loadParkPoints()
      this.loadNearby()
    }
  },

  // 定位到当前位置（失败保持演示中心）
  locate() {
    wx.getLocation({
      type: 'gcj02',
      success: (res) => {
        this.setData({ latitude: res.latitude, longitude: res.longitude })
        this.loadNearby()
      },
      fail: () => {
        this.loadNearby()
      }
    })
  },

  // 运营区围栏 → 地图 polyline
  loadFences() {
    api.bike.fences().then((res) => {
      const lines = (res.fences || []).map((f) => this.fenceToPolyline(f))
      this.setData({ polyline: lines })
    }).catch(() => {})
  },

  fenceToPolyline(f) {
    let points = []
    if (f.fence_type === 'circle') {
      const latStep = f.radius_m / 111320
      const lngStep = f.radius_m / (111320 * Math.cos(f.center_latitude * Math.PI / 180))
      for (let i = 0; i < CIRCLE_POINTS; i++) {
        const rad = (i / CIRCLE_POINTS) * Math.PI * 2
        points.push({
          latitude: f.center_latitude + latStep * Math.sin(rad),
          longitude: f.center_longitude + lngStep * Math.cos(rad)
        })
      }
      points.push(points[0])
    } else {
      points = [
        { latitude: f.min_latitude, longitude: f.min_longitude },
        { latitude: f.min_latitude, longitude: f.max_longitude },
        { latitude: f.max_latitude, longitude: f.max_longitude },
        { latitude: f.max_latitude, longitude: f.min_longitude },
        { latitude: f.min_latitude, longitude: f.min_longitude }
      ]
    }
    return { points, color: '#00e6ccee', width: 2, borderWidth: 1, borderColor: '#00e6cc' }
  },

  // 还车点 → 绿色 markers
  loadParkPoints() {
    api.bike.parkPoints().then((res) => {
      const points = (res.points || []).map((p, i) => ({
        id: 1000 + i,
        latitude: p.latitude,
        longitude: p.longitude,
        width: 20,
        height: 20,
        callout: { content: 'P ' + p.name, display: 'ALWAYS', padding: 4, borderRadius: 4, fontSize: 10 }
      }))
      this.parkMarkers = points
      this.mergeMarkers()
    }).catch(() => {})
  },

  // 附近车辆 → 标记点
  loadNearby() {
    const { latitude, longitude } = this.data
    api.bike.nearby(latitude, longitude, 2).then((res) => {
      const bikes = (res.bikes || []).map((b, i) => ({
        id: i,
        latitude: b.latitude,
        longitude: b.longitude,
        width: 24,
        height: 24,
        callout: { content: b.bike_no, display: 'BYCLICK', padding: 4, borderRadius: 4, fontSize: 10 }
      }))
      this.bikeMarkers = bikes
      this.mergeMarkers()
    }).catch(() => {})
  },

  mergeMarkers() {
    this.setData({ markers: [].concat(this.parkMarkers || [], this.bikeMarkers || []) })
  },

  // 扫码开锁入口
  onScanTap() {
    if (!this.requireLogin()) return
    wx.scanCode({
      onlyFromCamera: false,
      success: (res) => this.unlock(this.parseBikeNo(res.result)),
      fail: () => {}
    })
  },

  // 从二维码内容提取车辆编号：支持纯编号 / URL 带 bike_no 参数 / URL 末段
  parseBikeNo(raw) {
    const text = (raw || '').trim()
    const m = text.match(/[?&]bike_no=([^&]+)/i)
    if (m) return decodeURIComponent(m[1])
    const segs = text.split('/')
    return segs[segs.length - 1] || text
  },

  // 手动输入编号兜底（演示可直接输 QJ0001）
  onManualUnlock() {
    if (!this.requireLogin()) return
    const no = (this.data.manualNo || '').trim().toUpperCase()
    if (!no) {
      wx.showToast({ title: '请输入车辆编号', icon: 'none' })
      return
    }
    this.unlock(no)
  },

  onManualInput(e) {
    this.setData({ manualNo: e.detail.value })
  },

  requireLogin() {
    if (this.data.logged) return true
    wx.showModal({
      title: '请先登录',
      content: '到「我的」页登录后再用车',
      success: (r) => {
        if (r.confirm) wx.switchTab({ url: '/pages/me/me' })
      }
    })
    return false
  },

  // 开锁：预检车辆 → 创建订单（后端校验运营区）→ 进骑行页
  unlock(bikeNo) {
    if (!bikeNo) {
      wx.showToast({ title: '未识别到车辆编号', icon: 'none' })
      return
    }
    if (this.data.loading) return
    this.setData({ loading: true })
    wx.showLoading({ title: '开锁中', mask: true })
    const { latitude, longitude } = this.data
    api.bike.scanBike(bikeNo).then((bike) => {
      if (bike.status !== 0) {
        wx.hideLoading()
        wx.showToast({ title: '车辆当前不可骑（状态 ' + bike.status + '）', icon: 'none' })
        return
      }
      return api.order.create(bikeNo, latitude, longitude).then((order) => {
        wx.setStorageSync('ridingOrderId', order.order_id)
        wx.setStorageSync('ridingStartTime', order.start_time)
        wx.setStorageSync('ridingBikeNo', bikeNo)
        wx.hideLoading()
        wx.navigateTo({ url: '/pages/riding/riding' })
      })
    }).catch(() => {
      wx.hideLoading()
    }).finally(() => {
      this.setData({ loading: false })
    })
  }
})
