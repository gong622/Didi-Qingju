// 首页：全屏地图 + 状态机驱动的主按钮 / 决策卡抽屉
// 首页只回答三件事：附近能不能骑、能在哪还、扫码前费用规则是什么
const session = require('../../services/session')
const api = require('../../services/api')
const ride = require('../../services/ride')
const pricing = require('../../services/pricing')
const geo = require('../../services/geo')
const env = require('../../config/env')

const { isCoord, distanceM } = geo

// marker id 分段：可用车 10000+，还车点 P 20000+（聚合簇 id 由 SDK 生成，互不冲突）
const BIKE_ID_BASE = 10000
const PARK_ID_BASE = 20000

// 步行速度估算（米/分钟）
const WALK_SPEED_M_PER_MIN = 80
// regionchange 节流（毫秒）
const REGION_THROTTLE_MS = 300
// 首次骑行必读强制阅读时长（秒）
const GUIDE_READ_SECONDS = 5

// 骑行必读规则内容（首次进入弹层 + 扫码前确认页兜底入口）
const GUIDE_SECTIONS = [
  { title: '一、准入资格', text: '人力共享单车需满 12 周岁，共享电单车需满 16 周岁，账号仅限本人实名使用，禁止转借、给未成年人开锁。严禁酒后、服药意识不清或身体不适骑行，一人一车，禁止载人。' },
  { title: '二、取车及上车检查', text: '选用合规完好车辆，勿在禁运营区开锁。开锁后检查刹车、车把、轮胎等部件，电单车查看电量、灯光，故障车辆立即上报停用。调至合适座椅高度，骑电单车务必佩戴头盔，留意服务区与计费规则，规避调度费。' },
  { title: '三、骑行规范', text: '走非机动车道，无路则靠右行驶，禁上高架、高速等禁行区域。遵守信号灯，不逆行、不追逐飙车、不随意变道。骑行勿玩手机、勿使用遮挡听力耳机，转弯注意避让。不超重载物，电单车请勿超速，车辆故障及时靠边停车。' },
  { title: '四、停放还车', text: '停放至划定停车框、电子围栏合规区域，摆放整齐。禁止停放在盲道、消防通道、公交站台、楼道、绿化带等位置。锁车后确认 APP 结束计费，不乱堆乱放，不阻碍通行。' },
  { title: '五、严禁行为', text: '禁止私锁、改装、损毁、侵占车辆；禁止驶出运营服务区；禁止用于营运、竞速，违者将产生扣费、信用惩戒乃至承担法律责任。' },
  { title: '六、事故应急', text: '发生意外优先保障人身安全，撤离至安全区域。出现人伤、财物损失留存证据，及时报警并联系平台客服。车辆起火、电池异常发热请远离，切勿拆解电池。' },
  { title: '七、文明约定', text: '爱护公共车辆，礼让行人，发现坏车、乱停车可平台上报，遵守本地城市管理相关规定。' }
]

  // 运营区围栏样式：默认不渲染围栏（仅状态判断）；点击还车点时画该点可还圈
  // 禁停区数据模型当前不存在，接口具备后在此追加红色样式
  const PARK_RETURN_M_DEFAULT = 500

Page({
  data: {
    latitude: env.defaultLocation.latitude,
    longitude: env.defaultLocation.longitude,
    // 街道级视野：微信地图 scale 取值 3-20，18 可看清街道/路口/建筑轮廓
    scale: 18,
    markers: [],
    circles: [],
    polygons: [],
    poiOn: true,
    statusBarHeight: 20,
    logged: false,
    // --- 状态机 ---
    locationStatus: 'locating', // locating / ok / denied / failed
    serviceStatus: 'unknown',   // unknown / in / out
    supplyStatus: 'unknown',    // unknown / available / none
    orderStatus: 'none',        // none / riding
    rideInfo: { bikeNo: '', durationText: '00:00', feeText: '0.00' },
    stale: false,               // 网络异常导致数据可能过期
    // --- 派生 UI（computeUI 统一生成）---
    banner: { text: '', action: '' },
    decide: { main: '正在找车…', sub: '' },
    mainBtn: { text: '正在找车…', disabled: true, kind: 'primary', icon: '', action: '' },
    bikeCount: 0,
    nearestDock: null,
    selectedDock: null,
    // --- 抽屉 ---
    sheetOpen: false,
    parkList: [],
    // --- 弹窗 ---
    guideVisible: false,
    guideCountdown: 0,
    guideSections: GUIDE_SECTIONS,
    priceVisible: false,
    priceSections: pricing.PRICE_SECTIONS
  },

  onLoad() {
    this.mapCtx = wx.createMapContext('map')
    // 聚合簇点击：放大到簇范围展开单车
    if (this.mapCtx.on) {
      this.mapCtx.on('markerClusterClick', (res) => this.onClusterTap(res))
    }
    try {
      const win = wx.getWindowInfo ? wx.getWindowInfo() : wx.getSystemInfoSync()
      this.setData({ statusBarHeight: win.statusBarHeight || 20 })
    } catch (e) { /* 保持默认值 */ }
    this.locate()
  },

  onShow() {
    const logged = session.isLoggedIn()
    this.setData({ logged })
    this.refreshOrderState()
    // 运营范围与附近车辆均为公开接口，未登录也展示（扫码开锁才要求登录）
    this.loadParkPoints()
    if (this.data.locationStatus === 'ok') this.loadNearby()
    if (logged) this.maybeShowFirstGuide()
    this.computeUI()
  },

  onHide() {
    clearInterval(this.rideTimer)
  },

  onUnload() {
    clearInterval(this.rideTimer)
    clearInterval(this.guideTimer)
  },

  // ================= 状态机 =================

  // 进行中订单：来自本地骑行缓存（开锁时写入 / 还车时清除）
  refreshOrderState() {
    const orderId = wx.getStorageSync('ridingOrderId')
    if (orderId) {
      this.orderId = orderId
      this.startTime = wx.getStorageSync('ridingStartTime') || Math.floor(Date.now() / 1000)
      this.setData({
        orderStatus: 'riding',
        rideInfo: {
          bikeNo: wx.getStorageSync('ridingBikeNo') || '',
          durationText: '00:00',
          feeText: pricing.feeText(pricing.estimateFee(this.startTime, 0))
        }
      })
      clearInterval(this.rideTimer)
      this.tickRide()
      this.rideTimer = setInterval(() => this.tickRide(), 1000)
    } else {
      clearInterval(this.rideTimer)
      this.setData({ orderStatus: 'none' })
    }
  },

  // 骑行中每秒只刷新时长与预估费用两个字段
  tickRide() {
    const seconds = Math.max(0, Math.floor(Date.now() / 1000) - this.startTime)
    const mm = String(Math.floor(seconds / 60)).padStart(2, '0')
    const ss = String(seconds % 60).padStart(2, '0')
    const fee = pricing.estimateFee(this.startTime, Math.floor(seconds / 60))
    this.setData({
      'rideInfo.durationText': mm + ':' + ss,
      'rideInfo.feeText': pricing.feeText(fee)
    })
    this.computeUI()
  },

  // 定位：区分演示定位 / 权限拒绝 / 其他失败，失败不再静默停在默认中心点
  locate() {
    this.setData({ locationStatus: 'locating' })
    this.computeUI()
    ride.getLocation().then((pos) => {
      if (!isCoord(pos.latitude, pos.longitude)) {
        this.onLocationFail('failed')
        return
      }
      this.setData({ latitude: pos.latitude, longitude: pos.longitude })
      // 演示模式下兜底地址视为正常；真实定位失败时区分权限与网络
      if (pos.fallback && !env.useDefaultLocation) {
        wx.getSetting({
          success: (s) => this.onLocationFail(s.authSetting['scope.userLocation'] === false ? 'denied' : 'failed'),
          fail: () => this.onLocationFail('failed')
        })
        return
      }
      this.onLocationOk(pos)
    })
  },

  onLocationOk(pos) {
    this.currentPos = pos
    this.setData({ locationStatus: 'ok' })
    this.refreshServiceStatus(pos)
    this.computeNearestDock(pos)
    this.loadNearby()
    this.computeUI()
  },

  onLocationFail(status) {
    this.setData({ locationStatus: status, serviceStatus: 'unknown' })
    this.computeUI()
  },

  // 运营区判断：命中任一启用围栏即在区内（与骑行页口径一致）
  // 注意：围栏只做状态判断，默认不画到地图上（避免圆圈铺屏），点击还车点时才画该点可还圈
  refreshServiceStatus(pos) {
    this.ensureFences().then((fences) => {
      this.fences = fences
      const inArea = !fences.length || fences.some((f) => this.inFence(pos.latitude, pos.longitude, f))
      this.setData({ serviceStatus: inArea ? 'in' : 'out' })
      this.computeUI()
    })
  },

  inFence(lat, lng, f) {
    if (f.fence_type === 'circle') {
      return f.radius_m > 0 && isCoord(f.center_latitude, f.center_longitude) &&
        distanceM(lat, lng, f.center_latitude, f.center_longitude) <= f.radius_m
    }
    if (f.fence_type === 'rect') {
      return lat >= Math.min(f.min_latitude, f.max_latitude) && lat <= Math.max(f.min_latitude, f.max_latitude) &&
        lng >= Math.min(f.min_longitude, f.max_longitude) && lng <= Math.max(f.min_longitude, f.max_longitude)
    }
    return false
  },

  // ================= 地图数据 =================

  // 围栏列表缓存（公开接口，数据量小）
  ensureFences() {
    if (this.fencesCache) return Promise.resolve(this.fencesCache)
    return api.bike.fences().then((res) => {
      this.fencesCache = res.fences || []
      return this.fencesCache
    }).catch(() => [])
  },

  // circles = 选中还车点的可还圈（默认无围栏渲染，避免圆圈铺屏）
  mergeCircles() {
    this.setData({ circles: this.parkHighlight ? [this.parkHighlight] : [] })
  },

  // 还车点 → marker + 最近还车点 / 抽屉列表数据
  loadParkPoints() {
    api.bike.parkPoints().then((res) => {
      const points = (res.points || []).filter((p) => isCoord(p.latitude, p.longitude))
      this.parksCache = points
      this.parkMarkers = points.map((p, i) => ({
        id: PARK_ID_BASE + i,
        latitude: p.latitude,
        longitude: p.longitude,
        iconPath: '/images/marker-p.png',
        width: 28,
        height: 28,
        joinCluster: false,
        callout: { content: 'P ' + p.name, display: 'BYCLICK', padding: 6, borderRadius: 8, fontSize: 11 }
      }))
      this.mergeMarkers()
      this.computeNearestDock(this.currentPos)
      this.buildParkList()
    }).catch(() => {
      this.setData({ stale: true })
      this.computeUI()
    })
  },

  // 附近可用车：joinCluster 聚合，不逐辆铺屏
  loadNearby() {
    const { latitude, longitude, scale } = this.data
    const radiusKm = scale >= 16 ? 1 : 2
    api.bike.nearby(latitude, longitude, radiusKm).then((res) => {
      const bikes = (res.bikes || []).filter((b) => isCoord(b.latitude, b.longitude))
      this.bikeMarkers = bikes.map((b, i) => ({
        id: BIKE_ID_BASE + i,
        latitude: b.latitude,
        longitude: b.longitude,
        iconPath: '/images/marker-bike.png',
        width: 26,
        height: 26,
        joinCluster: true,
        callout: { content: b.bike_no, display: 'BYCLICK', padding: 6, borderRadius: 8, fontSize: 11 }
      }))
      this.bikeCount = bikes.length
      this.setData({ bikeCount: bikes.length, supplyStatus: bikes.length ? 'available' : 'none', stale: false })
      this.mergeMarkers()
      this.computeUI()
    }).catch(() => {
      this.setData({ stale: true })
      this.computeUI()
    })
  },

  mergeMarkers() {
    this.setData({ markers: [].concat(this.parkMarkers || [], this.bikeMarkers || []) })
  },

  // 最近还车点（决策卡副标题）
  computeNearestDock(pos) {
    if (!pos || !this.parksCache || !this.parksCache.length) {
      this.setData({ nearestDock: null })
      this.computeUI()
      return
    }
    let best = null
    let bestDist = Infinity
    this.parksCache.forEach((p) => {
      const d = distanceM(pos.latitude, pos.longitude, p.latitude, p.longitude)
      if (d < bestDist) { bestDist = d; best = p }
    })
    const walkMin = Math.max(1, Math.ceil(bestDist / WALK_SPEED_M_PER_MIN))
    this.setData({
      nearestDock: {
        name: best.name,
        latitude: best.latitude,
        longitude: best.longitude,
        distM: Math.round(bestDist),
        distText: distText(bestDist),
        walkMin
      }
    })
    this.computeUI()
  },

  // 抽屉还车点列表（按距离排序，最近 8 个）
  buildParkList() {
    const pos = this.currentPos || this.data
    const parks = this.parksCache || []
    const parkList = parks.map((p) => {
      const d = distanceM(pos.latitude, pos.longitude, p.latitude, p.longitude)
      return {
        name: p.name,
        latitude: p.latitude,
        longitude: p.longitude,
        dist: d,
        distText: distText(d),
        walkText: '步行 ' + Math.max(1, Math.ceil(d / WALK_SPEED_M_PER_MIN)) + ' 分钟'
      }
    }).sort((a, b) => a.dist - b.dist).slice(0, 8)
    this.setData({ parkList })
  },

  // 选中还车点：放大定位 + 可还半径圈 + 决策卡切换为点位详情
  selectDock(p) {
    if (!isCoord(p.latitude, p.longitude)) {
      wx.showToast({ title: '该停车点坐标无效', icon: 'none' })
      return
    }
    this.setData({ selectedDock: { name: p.name, latitude: p.latitude, longitude: p.longitude }, sheetOpen: true })
    if (this.mapCtx) {
      const delta = 0.001
      this.mapCtx.includePoints({
        points: [
          { latitude: p.latitude - delta, longitude: p.longitude - delta },
          { latitude: p.latitude + delta, longitude: p.longitude + delta }
        ],
        padding: [120, 100, 420, 100]
      })
    }
    this.ensureFences().then((fences) => {
      const f = fences.find((x) => x.fence_type === 'circle' &&
        Math.abs((x.center_latitude || 0) - p.latitude) < 1e-9 &&
        Math.abs((x.center_longitude || 0) - p.longitude) < 1e-9)
      const radius = (f && f.radius_m > 0) ? f.radius_m : PARK_RETURN_M_DEFAULT
      this.parkHighlight = {
        latitude: p.latitude,
        longitude: p.longitude,
        radius,
        color: '#00D1C1AA',
        fillColor: '#00D1C133',
        strokeWidth: 2
      }
      this.mergeCircles()
    })
  },

  clearSelectedDock() {
    this.parkHighlight = null
    this.setData({ selectedDock: null })
    this.mergeCircles()
    this.computeUI()
  },

  onClusterTap(res) {
    const ms = (res && res.markers) || []
    if (!ms.length) return
    this.mapCtx.includePoints({ points: ms.map((m) => ({ latitude: m.latitude, longitude: m.longitude })), padding: [120, 100, 420, 100] })
  },

  onMarkerTap(e) {
    const id = e.detail.markerId
    if (id >= PARK_ID_BASE) {
      const p = (this.parksCache || [])[id - PARK_ID_BASE]
      if (p) this.selectDock(p)
    }
    // 车辆 marker 点击展示 callout 车辆编号，无需额外处理
  },

  // 地图拖动/缩放：节流更新缩放级别与 POI 分层（scale≥17 才显示底图兴趣点）
  onRegionChange(e) {
    const ended = e.type === 'end' || (e.detail && e.detail.type === 'end')
    if (!ended) return
    const now = Date.now()
    if (this._lastRegion && now - this._lastRegion < REGION_THROTTLE_MS) return
    this._lastRegion = now
    if (!this.mapCtx || !this.mapCtx.getScale) return
    this.mapCtx.getScale({
      success: (res) => this.setData({ scale: res.scale, poiOn: res.scale >= 17 })
    })
  },

  // ================= 派生 UI =================

  // 同一时刻只有一个主按钮态 / 提示条 / 决策卡文案，由状态优先级链生成
  computeUI() {
    const d = this.data
    let mainBtn
    let decide
    let banner = { text: '', action: '' }

    if (d.orderStatus === 'riding') {
      mainBtn = { text: '继续骑行 ¥' + d.rideInfo.feeText + ' · ' + d.rideInfo.durationText, disabled: false, kind: 'primary', icon: '', action: 'riding' }
      decide = null
    } else if (!d.logged) {
      mainBtn = { text: '登录后开始用车', disabled: false, kind: 'primary', icon: '', action: 'login' }
      decide = { main: '登录后查看附近车辆', sub: '登录后可找车、扫码开锁' }
    } else if (d.locationStatus === 'locating') {
      mainBtn = { text: '正在找车…', disabled: true, kind: 'primary', icon: '', action: '' }
      decide = { main: '正在找车…', sub: '定位中，请稍候' }
    } else if (d.locationStatus === 'denied') {
      mainBtn = { text: '开启定位，看看附近的车', disabled: false, kind: 'muted', icon: '', action: 'openSetting' }
      decide = { main: '定位未开启', sub: '开启后为你推荐附近车辆' }
      banner = { text: '需要定位权限才能找车还车', action: 'openSetting' }
    } else if (d.locationStatus === 'failed') {
      mainBtn = { text: '重新定位', disabled: false, kind: 'muted', icon: '', action: 'retry' }
      decide = { main: '定位失败', sub: '检查网络后点击重试' }
      banner = { text: '定位失败，点击重试', action: 'retry' }
    } else if (d.serviceStatus === 'out') {
      mainBtn = { text: '当前不在运营区', disabled: true, kind: 'muted', icon: '', action: '' }
      decide = { main: '当前不在运营区', sub: '回到青色区域即可用车' }
      banner = { text: '你在运营区外，骑车请回到青色区域', action: 'pan' }
    } else if (d.supplyStatus === 'none') {
      mainBtn = { text: '附近暂无可用车', disabled: true, kind: 'muted', icon: '', action: '' }
      decide = { main: '附近暂时没车', sub: '可去稍远处看看，或稍后再来' }
    } else {
      mainBtn = { text: '扫码开锁', disabled: false, kind: 'primary', icon: '/images/icon-scan-white.png', action: 'scan' }
      if (d.selectedDock) {
        decide = { main: '已选还车点：' + d.selectedDock.name, sub: '可在地图查看围栏，点击「导航」前往' }
      } else if (d.supplyStatus === 'available') {
        decide = {
          main: '附近 ' + d.bikeCount + ' 辆可骑',
          sub: d.nearestDock ? '最近还车点 ' + d.nearestDock.name + ' · 步行 ' + d.nearestDock.walkMin + ' 分钟' : '可上拉查看还车点'
        }
      } else {
        decide = { main: '附近车辆信息获取中…', sub: '' }
      }
    }

    // 网络异常提示只在更高优先级提示不存在时展示
    if (!banner.text && d.stale && d.orderStatus !== 'riding') {
      banner = { text: '网络异常，车辆信息可能过期', action: 'retry' }
    }

    this.setData({ mainBtn, banner, decide: decide || { main: '', sub: '' } })
  },

  // ================= 交互入口 =================

  onMainBtnTap() {
    const action = this.data.mainBtn.action
    if (action === 'riding') {
      wx.navigateTo({ url: '/pages/riding/riding' })
    } else if (action === 'login') {
      wx.switchTab({ url: '/pages/me/me' })
    } else if (action === 'openSetting') {
      wx.openSetting({})
    } else if (action === 'retry') {
      this.setData({ stale: false })
      this.locate()
    } else if (action === 'scan') {
      this.startScan()
    }
  },

  onBannerTap() {
    const action = this.data.banner.action
    if (action === 'openSetting') {
      wx.openSetting({})
    } else if (action === 'retry') {
      this.setData({ stale: false })
      this.locate()
    } else if (action === 'pan') {
      this.panToNearestFence()
    }
  },

  // 运营区外：平移视野到最近围栏中心
  panToNearestFence() {
    const pos = this.currentPos || this.data
    const fences = (this.fences || []).filter((f) => isCoord(f.center_latitude, f.center_longitude))
    if (!fences.length) return
    let best = null
    let bestDist = Infinity
    fences.forEach((f) => {
      const d = distanceM(pos.latitude, pos.longitude, f.center_latitude, f.center_longitude)
      if (d < bestDist) { bestDist = d; best = f }
    })
    this.setData({ latitude: best.center_latitude, longitude: best.center_longitude, scale: 14 })
  },

  // 扫码 → 扫码页确认后开锁（主链路不变，确认步骤前置到扫码页）
  startScan() {
    if (!ride.requireLogin()) return
    wx.scanCode({
      onlyFromCamera: false,
      success: (res) => {
        const bikeNo = ride.parseBikeNo(res.result)
        if (!bikeNo) {
          wx.showToast({ title: '未识别到车辆编号', icon: 'none' })
          return
        }
        wx.navigateTo({ url: '/pages/scan/scan?bike_no=' + encodeURIComponent(bikeNo) })
      },
      fail: () => {}
    })
  },

  goRiding() {
    wx.navigateTo({ url: '/pages/riding/riding' })
  },

  // --- 悬浮控制与工具条 ---

  onRelocate() {
    this.locate()
  },

  goReport() {
    wx.navigateTo({ url: '/subpkg/report/report' })
  },

  goOrders() {
    wx.navigateTo({ url: '/subpkg/order/order' })
  },

  onService() {
    wx.showModal({ title: '联系客服', content: '客服热线 400-000-0000（演示），也可在「故障上报」提交车辆问题。', showCancel: false })
  },

  onBellTap() {
    wx.showToast({ title: '暂无新消息', icon: 'none' })
  },

  // --- 抽屉 ---

  toggleSheet() {
    if (this.data.selectedDock) {
      this.clearSelectedDock()
      return
    }
    this.setData({ sheetOpen: !this.data.sheetOpen })
  },

  onParkRowTap(e) {
    const idx = e.currentTarget.dataset.idx
    const p = this.data.parkList[idx]
    if (p) this.selectDock({ name: p.name, latitude: p.latitude, longitude: p.longitude })
  },

  onNavDockTap(e) {
    const idx = e.currentTarget.dataset.idx
    const p = this.data.parkList[idx]
    if (p) wx.openLocation({ latitude: p.latitude, longitude: p.longitude, name: p.name })
  },

  onNavSelectedDock() {
    const p = this.data.selectedDock
    if (p) wx.openLocation({ latitude: p.latitude, longitude: p.longitude, name: p.name })
  },

  // --- 弹窗 ---

  // 骑行必读：仅首次进入弹层，确认后记录不再打扰（扫码页仍有开锁前确认）
  maybeShowFirstGuide() {
    if (wx.getStorageSync('guideConfirmedV1')) return
    if (this.data.orderStatus === 'riding') return
    this.setData({ guideVisible: true, guideCountdown: GUIDE_READ_SECONDS })
    clearInterval(this.guideTimer)
    this.guideTimer = setInterval(() => {
      const left = this.data.guideCountdown - 1
      if (left <= 0) {
        clearInterval(this.guideTimer)
        this.setData({ guideCountdown: 0 })
      } else {
        this.setData({ guideCountdown: left })
      }
    }, 1000)
  },

  onGuideClose() {
    // 弹窗期间不允许点遮罩退出，只能等倒计时结束点确认
  },

  onGuideConfirm() {
    if (this.data.guideCountdown > 0) return
    clearInterval(this.guideTimer)
    wx.setStorageSync('guideConfirmedV1', 1)
    this.setData({ guideVisible: false })
  },

  showPricing() {
    this.setData({ priceVisible: true })
  },

  onPriceClose() {
    this.setData({ priceVisible: false })
  }
})

// 距离文案（≥1km 显示公里，否则显示米）
function distText(d) {
  return d >= 1000 ? '约' + (d / 1000).toFixed(1) + '公里' : '约' + Math.round(d) + '米'
}
