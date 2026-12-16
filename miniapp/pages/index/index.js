const api = require('../../services/api')
const ride = require('../../services/ride')

// 演示中心：郑州高林居茶艺餐厅（政七街 21-1 号，gcj02）
const DEFAULT_CENTER = { latitude: 34.786949, longitude: 113.687119 }

// 坐标合法性校验（过滤后端缺失/异常数据，避免 LatLng(NaN, NaN) 渲染层报错）
function isCoord(lat, lng) {
  return typeof lat === 'number' && typeof lng === 'number' &&
    isFinite(lat) && isFinite(lng) &&
    Math.abs(lat) <= 90 && Math.abs(lng) <= 180
}

// 骑行必读强制阅读时长（秒）
const GUIDE_READ_SECONDS = 5

// 骑行必读规则内容（弹窗展示）
const GUIDE_SECTIONS = [
  { title: '一、准入资格', text: '人力共享单车需满 12 周岁，共享电单车需满 16 周岁，账号仅限本人实名使用，禁止转借、给未成年人开锁。严禁酒后、服药意识不清或身体不适骑行，一人一车，禁止载人。' },
  { title: '二、取车及上车检查', text: '选用合规完好车辆，勿在禁运营区开锁。开锁后检查刹车、车把、轮胎等部件，电单车查看电量、灯光，故障车辆立即上报停用。调至合适座椅高度，骑电单车务必佩戴头盔，留意服务区与计费规则，规避调度费。' },
  { title: '三、骑行规范', text: '走非机动车道，无路则靠右行驶，禁上高架、高速等禁行区域。遵守信号灯，不逆行、不追逐飙车、不随意变道。骑行勿玩手机、勿使用遮挡听力耳机，转弯注意避让。不超重载物，电单车请勿超速，车辆故障及时靠边停车。' },
  { title: '四、停放还车', text: '停放至划定停车框、电子围栏合规区域，摆放整齐。禁止停放在盲道、消防通道、公交站台、楼道、绿化带等位置。锁车后确认 APP 结束计费，不乱堆乱放，不阻碍通行。' },
  { title: '五、严禁行为', text: '禁止私锁、改装、损毁、侵占车辆；禁止驶出运营服务区；禁止用于营运、竞速，违者将产生扣费、信用惩戒乃至承担法律责任。' },
  { title: '六、事故应急', text: '发生意外优先保障人身安全，撤离至安全区域。出现人伤、财物损失留存证据，及时报警并联系平台客服。车辆起火、电池异常发热请远离，切勿拆解电池。' },
  { title: '七、文明约定', text: '爱护公共车辆，礼让行人，发现坏车、乱停车可平台上报，遵守本地城市管理相关规定。' }
]

// 计价规则弹窗内容（2026-12 调价基准；标注「已实现」为本版本后端实际生效部分）
const PRICE_SECTIONS = [
  { title: '计费基准', text: '开锁时刻规则生效，中途调价不影响当前订单；时长向上取整到计费周期。（已实现）' },
  { title: '1. 人力单车基础费（已实现）', text: '工作日：1.5 元含 30 分钟，超后每 15 分钟 1 元；单次基础封顶 15 元。\n周末/法定节假日：1.8 元含 30 分钟，超后每 15 分钟 1 元；单次基础封顶 18 元。\n结算后不足 0.5 元按 0.5 元计（最低收费）。' },
  { title: '2. 电单车基础费（暂未上线）', text: '工作日：2.5 元含 20 分钟，超后每 10 分钟 1.2 元；封顶 25 元。\n周末/节假日：2.8 元含 20 分钟，超后每 10 分钟 1.2 元；封顶 28 元。' },
  { title: '3. 附加服务费（暂未上线，卡券不抵扣）', text: '运营区外还车调度费：10 元（远郊最高 20 元）。\n禁停区违停：5 元，多次违停梯度上浮。\n合规定点停放：可减 1 元（不超过本次基础费）。\n车损、丢失：单独核算赔偿。' },
  { title: '4. 临时停车（暂未上线）', text: '普通锁车暂存：持续计时。\n免费暂停：最多 2 次，单次≤5 分钟，超时继续计费。' },
  { title: '5. 卡券抵扣（只抵扣基础骑行费）', text: '优先级：优惠券 → 次卡 → 畅骑月/季卡。\n月卡：合规骑行免基础费，每日限次，附加费自付。\n次卡：抵扣单次基础费，超时时长费正常收。\n同类优惠券不可叠加。（当前已支持优惠券在还车结算时抵扣）' },
  { title: '6. 动态调价（可选，暂未上线）', text: '早晚高峰、极端天气热门区域可上浮起步价，开锁前明示，设置上浮上限，禁止静默加价。' },
  { title: '7. 兜底（已实现最低收费）', text: '车辆故障核实后免本次费用，支持计费异常人工复核退款。\n最低收费：结算后不足 0.5 元按 0.5 元计。' },
  { title: '8. 结算流程', text: '统计骑行时长 → 计算基础费（时段 + 周期取整 + 封顶）→ 叠加位置附加费 → 卡券抵扣基础费 → 校验最低金额 → 出账单。' }
]

Page({
  data: {
    latitude: DEFAULT_CENTER.latitude,
    longitude: DEFAULT_CENTER.longitude,
    markers: [],
    circles: [],
    logged: false,
    manualNo: '',
    showManual: false,
    loading: false,
    guideVisible: false,
    guideCountdown: 0,
    guideSections: GUIDE_SECTIONS,
    priceVisible: false,
    priceSections: PRICE_SECTIONS,
    parkPanelVisible: false,
    parkList: [],
    scale: 15,
    statusBarHeight: 20
  },

  onLoad() {
    this.mapCtx = wx.createMapContext('map')
    // 自定义导航栏：取状态栏高度做顶部留白
    try {
      const win = wx.getWindowInfo ? wx.getWindowInfo() : wx.getSystemInfoSync()
      this.setData({ statusBarHeight: win.statusBarHeight || 20 })
    } catch (e) { /* 保持默认值 */ }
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

  // 定位：统一走 ride.getLocation（演示模式下默认定位到高林居茶艺餐厅）
  locate() {
    ride.getLocation().then((pos) => {
      this.setData({ latitude: pos.latitude, longitude: pos.longitude })
      this.loadNearby()
    })
  },

  // 运营区围栏：正常状态不展示；点击停车点时才展示该点为中心的围栏圈
  // fences 列表拉取一次缓存（接口公开，数据量小）
  ensureFences() {
    if (this.fencesCache) return Promise.resolve(this.fencesCache)
    return api.bike.fences().then((res) => {
      this.fencesCache = res.fences || []
      return this.fencesCache
    }).catch(() => [])
  },

  // 展示指定停车点的运营区围栏（圆心=停车点，半径取围栏配置，未匹配到时按 500 米兜底），
  // 并把视野拟合到整个圆，保证圈完整可见
  showParkFence(latitude, longitude) {
    return this.ensureFences().then((fences) => {
      const f = fences.find((x) => x.fence_type === 'circle' &&
        Math.abs((x.center_latitude || 0) - latitude) < 1e-9 &&
        Math.abs((x.center_longitude || 0) - longitude) < 1e-9)
      const radius = (f && f.radius_m > 0) ? f.radius_m : 500
      this.setData({
        circles: [{
          latitude,
          longitude,
          radius,
          color: '#00e6ccff',
          fillColor: '#00e6cc33',
          strokeWidth: 2
        }]
      })
      if (this.mapCtx) {
        const latStep = radius / 111320
        const lngStep = radius / (111320 * Math.cos(latitude * Math.PI / 180))
        this.mapCtx.includePoints({
          points: [
            { latitude: latitude + latStep, longitude: longitude + lngStep },
            { latitude: latitude - latStep, longitude: longitude - lngStep }
          ],
          padding: [80, 80, 80, 80]
        })
      }
    })
  },

  // 恢复正常状态：隐藏围栏圈
  hideParkFence() {
    this.setData({ circles: [] })
  },

  // 还车点 → 绿色 markers
  loadParkPoints() {
    api.bike.parkPoints().then((res) => {
      const points = (res.points || []).filter((p) => isCoord(p.latitude, p.longitude)).map((p, i) => ({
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
      const bikes = (res.bikes || []).filter((b) => isCoord(b.latitude, b.longitude)).map((b, i) => ({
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

  onUnload() {
    clearInterval(this.guideTimer)
  },

  onGuideClose() {
    // 弹窗期间不允许点遮罩退出，只能等倒计时结束点确认
  },

  // --- 底部工具栏 ---

  // 消息入口（装饰位，后续接平台公告/活动）
  onBellTap() {
    wx.showToast({ title: '暂无新消息', icon: 'none' })
  },

  // 消息入口（装饰位，后续接平台公告/活动）
  onBellTap() {
    wx.showToast({ title: '暂无新消息', icon: 'none' })
  },

  // 搜停车点：弹出最近还车点列表面板
  onSearchPark() {
    const points = this.parkMarkers || []
    if (!points.length) {
      wx.showToast({ title: '暂无还车点数据', icon: 'none' })
      return
    }
    const { latitude, longitude } = this.data
    const parkList = points.map((p) => {
      const dist = this.distanceM(latitude, longitude, p.latitude, p.longitude)
      return {
        name: (p.callout && p.callout.content ? p.callout.content.replace(/^P\s*/, '') : '还车点'),
        latitude: p.latitude,
        longitude: p.longitude,
        dist,
        // WXML 绑定表达式不支持方法调用，距离文案在此预生成
        distText: dist >= 1000 ? '约' + (dist / 1000).toFixed(1) + '公里' : '约' + Math.round(dist) + '米'
      }
    }).sort((a, b) => a.dist - b.dist).slice(0, 8)
    this.setData({ parkList, parkPanelVisible: true })
  },

  // 关闭停车点列表面板（未选择则恢复正常状态，隐藏围栏圈）
  onParkPanelClose() {
    this.setData({ parkPanelVisible: false })
    this.hideParkFence()
  },

  // 点击停车点：关闭面板，放大并定位到该停车点
  onParkTap(e) {
    const idx = e.currentTarget.dataset.idx
    const p = this.data.parkList[idx]
    if (!p) return
    this.zoomToPark(p.name, p.latitude, p.longitude)
  },

  // 地图上直接点击停车点 marker：同样放大定位（停车点 marker id 从 1000 起）
  onMarkerTap(e) {
    const id = e.detail.markerId
    if (id < 1000) return // 车辆 marker 不处理
    const p = (this.parkMarkers || []).find((m) => m.id === id)
    if (!p) return
    const name = p.callout && p.callout.content ? p.callout.content.replace(/^P\s*/, '') : '停车点'
    this.zoomToPark(name, p.latitude, p.longitude)
  },

  // 放大并定位到指定停车点（列表点击 / 地图 marker 点击共用），同时展示该点围栏
  zoomToPark(name, latitude, longitude) {
    if (!isCoord(latitude, longitude)) {
      wx.showToast({ title: '该停车点坐标无效', icon: 'none' })
      return
    }
    this.setData({ parkPanelVisible: false, latitude, longitude, scale: 15 })
    // 围栏圈展示并按圆拟合视野（zoomToPark 的定位由 showParkFence 的 includePoints 完成）
    this.showParkFence(latitude, longitude)
    wx.showToast({ title: '已定位到「' + name + '」', icon: 'none' })
  },

  // Haversine 球面距离（米）
  distanceM(lat1, lng1, lat2, lng2) {
    const rad = Math.PI / 180
    const dLat = (lat2 - lat1) * rad
    const dLng = (lng2 - lng1) * rad
    const a = Math.sin(dLat / 2) * Math.sin(dLat / 2) +
      Math.cos(lat1 * rad) * Math.cos(lat2 * rad) * Math.sin(dLng / 2) * Math.sin(dLng / 2)
    return 2 * 6371000 * Math.asin(Math.sqrt(a))
  },

  // 故障上报
  goReport() {
    wx.navigateTo({ url: '/pages/report/report' })
  },

  // 计价规则：长文弹窗展示整套规则
  showPricing() {
    this.setData({ priceVisible: true })
  },

  onPriceClose() {
    this.setData({ priceVisible: false })
  },

  // 骑行必读：长文弹窗，倒计时 5 秒后才允许确认退出
  showGuide() {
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

  onGuideConfirm() {
    if (this.data.guideCountdown > 0) return
    clearInterval(this.guideTimer)
    this.setData({ guideVisible: false })
  },

  // 编号开锁：展开/收起手输面板
  onUnlockByNo() {
    if (!this.data.showManual && !ride.requireLogin()) return
    this.setData({ showManual: !this.data.showManual })
  },

  // 扫码开锁入口
  onScanTap() {
    if (!ride.requireLogin()) return
    wx.scanCode({
      onlyFromCamera: false,
      success: (res) => this.unlock(ride.parseBikeNo(res.result)),
      fail: () => {}
    })
  },

  // 手动输入编号兜底（演示可直接输 QJ0001）
  onManualUnlock() {
    if (!ride.requireLogin()) return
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
    ride.unlock(bikeNo, { latitude, longitude }).then(() => {
      wx.hideLoading()
      wx.navigateTo({ url: '/pages/riding/riding' })
    }).catch(() => {
      wx.hideLoading()
    }).finally(() => {
      this.setData({ loading: false })
    })
  }
})
