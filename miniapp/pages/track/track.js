// 骑行轨迹页：轨迹折线 + 起点/终点/最新位置标记
const api = require('../../services/api')

// 演示中心（无轨迹点时的地图兜底中心）
const DEFAULT_CENTER = { latitude: 34.786302, longitude: 113.687333 }

// 坐标合法性校验（过滤异常轨迹点，避免 LatLng(NaN, NaN) 渲染层报错）
function isCoord(lat, lng) {
  return typeof lat === 'number' && typeof lng === 'number' &&
    isFinite(lat) && isFinite(lng) &&
    Math.abs(lat) <= 90 && Math.abs(lng) <= 180
}

// 视野兜底矩形（±0.0005° ≈ 50m）：绑定 null 或空数组都会让腾讯地图 jssdk
// getNorthEast 读 lat 崩溃（渲染层报错），单点/重合点时也必须下发非零面积数组
function boundsBox(center) {
  const d = 0.0005
  return [
    { latitude: center.latitude - d, longitude: center.longitude - d },
    { latitude: center.latitude + d, longitude: center.longitude + d }
  ]
}

Page({
  data: {
    orderId: 0,
    latitude: DEFAULT_CENTER.latitude,
    longitude: DEFAULT_CENTER.longitude,
    markers: [],
    polyline: [],
    // 视野必须始终为合法数组（初始用兜底矩形），绑 null 会让地图 getNorthEast 崩溃
    includePoints: boundsBox(DEFAULT_CENTER),
    pointCount: 0,
    hasFallback: false,
    latestTimeText: '',
    loaded: false
  },

  onLoad(options) {
    // 订单 ID 为雪花算法生成的 int64，超出 JS Number 安全整数范围，必须保持字符串
    this.orderId = String(options.order_id || wx.getStorageSync('ridingOrderId') || '')
    this.setData({ orderId: this.orderId })
    if (!this.orderId) {
      this.setData({ loaded: true })
    }
  },

  onShow() {
    this.loadTrack()
  },

  onRefreshTap() {
    this.loadTrack()
  },

  loadTrack() {
    if (!this.orderId) return
    api.location.track(this.orderId).then((res) => {
      const points = (res.points || [])
        .filter((p) => isCoord(p.latitude, p.longitude))
        .map((p) => ({
          latitude: p.latitude,
          longitude: p.longitude,
          reportedAt: p.reported_at
        }))
      if (!points.length) {
        // 无轨迹点（如骑行时定位失败）：用订单起终点兜底展示位置
        this.loadOrderFallback()
        return
      }
      this.render(points)
      this.loadLatest(points)
    }).catch(() => {
      this.loadOrderFallback()
    })
  },

  // 订单起终点兜底：无轨迹点时至少展示下单/还车位置
  loadOrderFallback() {
    api.order.get(this.orderId).then((o) => {
      const pts = []
      const s = o.start_location
      if (s && isCoord(s.latitude, s.longitude)) {
        pts.push({ latitude: s.latitude, longitude: s.longitude })
      }
      const e = o.end_location
      if (o.status === 1 && e && isCoord(e.latitude, e.longitude) &&
          (e.latitude !== 0 || e.longitude !== 0)) {
        pts.push({ latitude: e.latitude, longitude: e.longitude })
      }
      if (!pts.length) {
        this.setData({ loaded: true })
        return
      }
      this.render(pts, null, true)
      this.setData({
        latitude: pts[0].latitude,
        longitude: pts[0].longitude
      })
    }).catch(() => {
      this.setData({ loaded: true })
    })
  },

  // 骑行中订单叠加「最新位置」，仅比轨迹末点更新时显示
  loadLatest(points) {
    api.location.latest(this.orderId).then((p) => {
      if (!p || !isCoord(p.latitude, p.longitude)) return
      const last = points[points.length - 1]
      if (last && p.reported_at <= last.reportedAt) return
      this.render(points, { latitude: p.latitude, longitude: p.longitude, reportedAt: p.reported_at })
    }).catch(() => {})
  },

  render(points, latest, fallback) {
    if (!points.length) {
      this.setData({ markers: [], polyline: [], includePoints: boundsBox(DEFAULT_CENTER), pointCount: 0, latestTimeText: '', loaded: true })
      return
    }
    const markers = [
      this.marker(1, points[0], '起点')
    ]
    if (points.length > 1) {
      markers.push(this.marker(2, points[points.length - 1], '终点'))
    }
    if (latest) {
      markers.push(this.marker(3, latest, '当前'))
    }
    const line = points.map((p) => ({ latitude: p.latitude, longitude: p.longitude }))
    // 所有点重合（零面积边界）会让地图求视野崩溃，重合时用微小兜底矩形
    const spread = points.some((p) => p.latitude !== points[0].latitude || p.longitude !== points[0].longitude)
    this.setData({
      markers,
      polyline: spread ? [{ points: line, color: '#00e6ccff', width: 4, arrowLine: true }] : [],
      includePoints: spread ? line : boundsBox(points[0]),
      // 兜底展示的起终点不计入轨迹点数，空态文案保持提示「无轨迹记录」
      pointCount: fallback ? 0 : points.length,
      hasFallback: !!fallback,
      latestTimeText: latest ? this.formatTime(latest.reportedAt) : '',
      loaded: true
    })
  },

  marker(id, point, name) {
    return {
      id,
      latitude: point.latitude,
      longitude: point.longitude,
      width: 20,
      height: 20,
      callout: { content: name, display: 'ALWAYS', padding: 4, borderRadius: 4, fontSize: 10 }
    }
  },

  formatTime(unix) {
    if (!unix) return ''
    const d = new Date(unix * 1000)
    const p = (n) => String(n).padStart(2, '0')
    return p(d.getMonth() + 1) + '-' + p(d.getDate()) + ' ' + p(d.getHours()) + ':' + p(d.getMinutes()) + ':' + p(d.getSeconds())
  }
})
