const api = require('../../services/api')
const ride = require('../../services/ride')
const env = require('../../config/env')
const pricing = require('../../services/pricing')
const geo = require('../../services/geo')

// 骑行预估直接复用共享计费模块（与后端 order-service 2026-12 基准一致）
const feeText = pricing.feeText
const isCoord = geo.isCoord
const distanceM = geo.distanceM

// 轨迹上报间隔（秒）
const UPLOAD_INTERVAL = 15
// 上报失败时的本地缓存键与条数上限（防 storage 无限增长）
const PENDING_POINTS_KEY = 'pendingLocationPoints'
const MAX_PENDING_POINTS = 60
// 运营区边界提示阈值（米）：剩余余量小于该值时提示调度费风险
const FENCE_WARN_M = 150
// 还车点可还半径（米，与后端校验口径一致），地图上以浅绿圈示意
const PARK_RETURN_M = 50
// 步行速度估算（米/分钟），用于「预计 X 分钟到达」
const WALK_SPEED_M_PER_MIN = 80

// 运营区边界提示文案（圆形围栏逐个判断，命中即返回）
function fenceBannerText(pos, fences) {
  for (let i = 0; i < fences.length; i++) {
    const f = fences[i]
    if (f.fence_type !== 'circle' || !(f.radius_m > 0)) continue
    const d = distanceM(pos.latitude, pos.longitude, f.center_latitude, f.center_longitude)
    if (d > f.radius_m) return '已在运营区外，还车将收取调度费 ¥10'
    if (f.radius_m - d <= FENCE_WARN_M) {
      return '距运营区边界 ' + Math.round(f.radius_m - d) + 'm，超出将收取调度费 ¥10'
    }
  }
  return ''
}

Page({
  data: {
    bikeNo: '',
    durationText: '00:00',
    feeText: '1.50',
    payText: '',
    baseText: '1.50',
    baseMinText: 30,
    coupons: [],
    selectedCouponId: 0,
    finishing: false,
    // 地图区域
    latitude: env.defaultLocation.latitude,
    longitude: env.defaultLocation.longitude,
    scale: 16,
    markers: [],
    circles: [],
    locateText: '定位中…',
    bannerText: '',
    nearestPark: null,
    // 计费规则弹窗
    priceVisible: false,
    priceSections: pricing.PRICE_SECTIONS
  },

  onLoad() {
    const orderId = wx.getStorageSync('ridingOrderId')
    const startTime = wx.getStorageSync('ridingStartTime') || Math.floor(Date.now() / 1000)
    const bikeNo = wx.getStorageSync('ridingBikeNo') || ''
    if (!orderId) {
      wx.showToast({ title: '没有进行中的订单', icon: 'none' })
      setTimeout(() => wx.switchTab({ url: '/pages/index/index' }), 800)
      return
    }
    this.orderId = orderId
    this.startTime = startTime
    this.setData({ bikeNo })
    this.startTimers()
    this.loadCoupons()
  },

  onShow() {
    // 从后台切回时恢复计时与轨迹上报（onLoad 后也会触发，startTimers 内部去重）
    if (this.orderId && !this.data.finishing) this.startTimers()
  },

  onHide() {
    // 切后台暂停定时器，避免后台空转与无意义定位请求
    this.stopTimers()
  },

  onUnload() {
    this.stopTimers()
    this.flushPendingPoints()
  },

  startTimers() {
    this.stopTimers()
    this.tick()
    this.timer = setInterval(() => this.tick(), 1000)
    this.uploader = setInterval(() => this.uploadLocation(), UPLOAD_INTERVAL * 1000)
    this.uploadLocation()
  },

  stopTimers() {
    if (this.timer) {
      clearInterval(this.timer)
      this.timer = null
    }
    if (this.uploader) {
      clearInterval(this.uploader)
      this.uploader = null
    }
  },

  tick() {
    const seconds = Math.max(0, Math.floor(Date.now() / 1000) - this.startTime)
    const mm = String(Math.floor(seconds / 60)).padStart(2, '0')
    const ss = String(seconds % 60).padStart(2, '0')
    const fee = pricing.estimateFee(this.startTime, Math.floor(seconds / 60))
    this.currentFee = fee
    // 券面额超过当前费用不可用（与后端核销校验口径一致），禁用集合变化时刷新券列表
    this.refreshCouponAvail(fee)
    const tier = pricing.feeTier(this.startTime)
    const update = {
      durationText: mm + ':' + ss,
      feeText: feeText(fee),
      baseText: feeText(tier.base),
      baseMinText: tier.baseMin
    }
    // 选券后按券面额预估券后价（门槛不满足时不抵扣，最低收费与实际以后端结算为准）
    const sel = this.selectedCoupon
    if (sel && (sel.thresholdCent === 0 || fee >= sel.thresholdCent)) {
      const pay = Math.max(0, fee - sel.amountCent)
      update.payText = feeText(Math.max(pay, pricing.MIN_CHARGE_CENT))
    } else {
      update.payText = ''
    }
    this.setData(update)
  },

  // 拉取可用的未过期券（券面信息联表模板），供还车结算选择
  loadCoupons() {
    const userId = wx.getStorageSync('userId')
    if (!userId) return
    Promise.all([
      api.activity.myCoupons(userId, 1),
      api.activity.coupons(1)
    ]).then(([mineRes, tplRes]) => {
      const tplMap = {}
      ;(tplRes.coupons || []).forEach((c) => { tplMap[c.coupon_id] = c })
      const now = Math.floor(Date.now() / 1000)
      const coupons = (mineRes.coupons || [])
        .filter((uc) => uc.status === 0 && uc.expire_at > now)
        .map((uc) => {
          const tpl = tplMap[uc.coupon_id] || {}
          return {
            userCouponId: uc.user_coupon_id,
            title: tpl.title || '优惠券',
            amountText: ((tpl.amount_cent || 0) / 100).toFixed(2),
            amountCent: tpl.amount_cent || 0,
            thresholdCent: tpl.threshold_cent || 0,
            thresholdText: tpl.threshold_cent > 0 ? '满 ' + (tpl.threshold_cent / 100).toFixed(2) + ' 元可用' : '无门槛'
          }
        })
      this.setData({ coupons })
      if (this.currentFee !== undefined) this.refreshCouponAvail(this.currentFee)
    }).catch(() => {})
  },

  // 面额超过当前费用的券置为不可用；仅禁用状态变化时 setData，避免每秒刷新列表
  refreshCouponAvail(fee) {
    const list = this.data.coupons || []
    let changed = false
    const next = list.map((c) => {
      const disabled = c.amountCent > fee
      if (c.disabled !== disabled) changed = true
      return Object.assign({}, c, { disabled })
    })
    if (!changed) return
    this.setData({ coupons: next })
    // 已选券被禁用时自动取消选择（预估区恢复无券状态）
    if (this.selectedCoupon) {
      const sel = next.find((c) => c.userCouponId === this.selectedCoupon.userCouponId)
      if (sel && sel.disabled) {
        this.selectedCoupon = null
        this.setData({ selectedCouponId: 0 })
      }
    }
  },

  // 选用/取消选用优惠券（再次点击已选券即取消）
  onCouponTap(e) {
    const id = e.currentTarget.dataset.userCouponId
    const target = this.data.coupons.find((c) => c.userCouponId === id)
    if (target && target.disabled) {
      wx.showToast({ title: '券面额高于当前费用，暂不可用', icon: 'none' })
      return
    }
    if (this.data.selectedCouponId === id) {
      this.selectedCoupon = null
      this.setData({ selectedCouponId: 0 })
    } else {
      this.selectedCoupon = this.data.coupons.find((c) => c.userCouponId === id) || null
      this.setData({ selectedCouponId: id })
    }
    this.tick()
  },

  getLocation() {
    return ride.getLocation()
  },

  // 取还车位置：统一入口兜底默认地址；极端情况下再用车辆最新上报坐标
  getReturnPosition() {
    return this.getLocation().then((pos) => {
      if (pos) return pos
      if (!this.data.bikeNo) return null
      return api.bike.scanBike(this.data.bikeNo).then((bike) => {
        if (bike.latitude || bike.longitude) {
          wx.showToast({ title: '定位失败，已用车辆位置还车', icon: 'none' })
          return { latitude: bike.latitude, longitude: bike.longitude }
        }
        return null
      }).catch(() => null)
    })
  },

  // 周期上报轨迹，同时刷新地图区域的定位/还车点/运营区提示
  // 上报失败的点缓存到本地，下次成功时补发（弱网下减少骑行轨迹丢失）
  uploadLocation() {
    this.getLocation().then((pos) => {
      if (!pos) return
      this.refreshRideEnv(pos)
      const point = {
        order_id: this.orderId,
        latitude: pos.latitude,
        longitude: pos.longitude,
        reported_at: Math.floor(Date.now() / 1000)
      }
      api.location.upload(this.orderId, pos.latitude, pos.longitude).then(() => {
        this.flushPendingPoints()
      }).catch(() => {
        this.enqueuePendingPoint(point)
      })
    })
  },

  enqueuePendingPoint(point) {
    const all = wx.getStorageSync(PENDING_POINTS_KEY) || []
    const dup = all.some((p) => p.order_id === point.order_id && p.reported_at === point.reported_at)
    if (dup) return
    all.push(point)
    // 超出上限丢弃最旧的点，保证 storage 有界
    wx.setStorageSync(PENDING_POINTS_KEY, all.slice(-MAX_PENDING_POINTS))
  },

  removePendingPoint(point) {
    const all = wx.getStorageSync(PENDING_POINTS_KEY) || []
    const rest = all.filter((p) => !(
      p.order_id === point.order_id && p.reported_at === point.reported_at &&
      p.latitude === point.latitude && p.longitude === point.longitude
    ))
    wx.setStorageSync(PENDING_POINTS_KEY, rest)
  },

  flushPendingPoints() {
    const all = wx.getStorageSync(PENDING_POINTS_KEY) || []
    const mine = all.filter((p) => p.order_id === this.orderId)
    if (!mine.length) return
    // 串行补发，成功一条移除一条；任一失败则保留剩余等待下一轮
    let chain = Promise.resolve()
    mine.forEach((p) => {
      chain = chain.then(() => api.location.upload(p.order_id, p.latitude, p.longitude)
        .then(() => this.removePendingPoint(p))
        .catch(() => {}))
    })
  },

  // 还车点列表缓存（公开接口，数据量小，进页拉一次）
  ensureParks() {
    if (this.parksCache) return Promise.resolve(this.parksCache)
    return api.bike.parkPoints().then((res) => {
      this.parksCache = (res.points || []).filter((p) => isCoord(p.latitude, p.longitude))
      return this.parksCache
    }).catch(() => [])
  },

  // 运营区围栏缓存
  ensureFences() {
    if (this.fencesCache) return Promise.resolve(this.fencesCache)
    return api.bike.fences().then((res) => {
      this.fencesCache = res.fences || []
      return this.fencesCache
    }).catch(() => [])
  },

  // 刷新骑行环境：地图中心、定位状态、最近还车点、边界提示
  refreshRideEnv(pos) {
    if (!isCoord(pos.latitude, pos.longitude)) return
    this.currentPos = pos
    const update = {
      latitude: pos.latitude,
      longitude: pos.longitude,
      locateText: pos.fallback ? '默认定位' : '定位正常 ✓'
    }
    Promise.all([this.ensureParks(), this.ensureFences()]).then(([parks, fences]) => {
      this.applyRideEnv(update, parks, fences)
    }).catch(() => this.setData(update))
  },

  applyRideEnv(update, parks, fences) {
    const pos = this.currentPos
    const markers = parks.map((p, i) => ({
      id: 1000 + i,
      latitude: p.latitude,
      longitude: p.longitude,
      width: 20,
      height: 20,
      callout: { content: 'P ' + p.name, display: 'ALWAYS', padding: 4, borderRadius: 4, fontSize: 10 }
    }))
    let nearest = null
    if (parks.length) {
      let best = Infinity
      let bestPoint = null
      parks.forEach((p) => {
        const d = distanceM(pos.latitude, pos.longitude, p.latitude, p.longitude)
        if (d < best) { best = d; bestPoint = p }
      })
      const distText = best >= 1000
        ? '约' + (best / 1000).toFixed(1) + '公里'
        : '约' + Math.round(best) + 'm'
      nearest = {
        name: bestPoint.name,
        latitude: bestPoint.latitude,
        longitude: bestPoint.longitude,
        distM: Math.round(best),
        distText,
        walkMin: Math.max(1, Math.ceil(best / WALK_SPEED_M_PER_MIN))
      }
    }
    update.markers = markers
    update.circles = nearest ? [{
      latitude: nearest.latitude,
      longitude: nearest.longitude,
      radius: PARK_RETURN_M,
      color: '#00e6cc99',
      fillColor: '#00e6cc33',
      strokeWidth: 1
    }] : []
    update.nearestPark = nearest
    update.bannerText = fenceBannerText(pos, fences)
    this.setData(update)
  },

  // 导航去最近还车点（拉起微信内置地图导航）
  navNearest() {
    const p = this.data.nearestPark
    if (!p) return
    wx.openLocation({ latitude: p.latitude, longitude: p.longitude, name: p.name })
  },

  // 找不到 P 点：列出最近 3 个还车点供选择导航
  onFindParkTap() {
    this.ensureParks().then((parks) => {
      const pos = this.currentPos
      if (!pos || !parks.length) {
        wx.showToast({ title: '暂无还车点数据', icon: 'none' })
        return
      }
      const sorted = parks.map((p) => ({
        name: p.name,
        latitude: p.latitude,
        longitude: p.longitude,
        dist: distanceM(pos.latitude, pos.longitude, p.latitude, p.longitude)
      })).sort((a, b) => a.dist - b.dist).slice(0, 3)
      wx.showActionSheet({
        itemList: sorted.map((p) => p.name + '（' + Math.round(p.dist) + 'm）'),
        success: (res) => {
          const p = sorted[res.tapIndex]
          if (p) wx.openLocation({ latitude: p.latitude, longitude: p.longitude, name: p.name })
        }
      })
    })
  },

  // 临时停车：后端能力暂未上线（见计费规则第 4 条）
  onPauseTap() {
    wx.showToast({ title: '临时停车功能暂未上线', icon: 'none' })
  },

  // 客服 / 保险 / 计费说明（演示环境为静态说明）
  onService() {
    wx.showModal({ title: '联系客服', content: '客服热线 400-000-0000（演示），也可在「车辆故障上报」提交问题。', showCancel: false })
  },

  onInsurance() {
    wx.showModal({ title: '骑行保险', content: '合规骑行期间享骑行意外保障，出险请先保障人身安全并及时联系客服。', showCancel: false })
  },

  onBillingQ() {
    wx.showModal({ title: '关锁仍在计费？', content: '计费以还车成功为准：还车前即使临时关锁也会持续计时，请在 P 点 50m 内完成还车。', showCancel: false })
  },

  // 计费规则弹窗
  showPricing() {
    this.setData({ priceVisible: true })
  },

  onPriceClose() {
    this.setData({ priceVisible: false })
  },

  // 查看当前骑行轨迹
  goTrack() {
    wx.navigateTo({ url: '/subpkg/track/track?order_id=' + this.orderId })
  },

  // 上报车辆故障
  goReport() {
    wx.navigateTo({ url: '/subpkg/report/report?bike_no=' + (this.data.bikeNo || '') })
  },

  // 还车：取位置（失败兜底车辆坐标）→ 先校验还车点，不可还时让用户选择
  // 「继续骑行到还车点」或「强制还车（额外 ¥10 挪车费）」
  onFinishTap() {
    if (this.data.finishing) return
    this.setData({ finishing: true })
    wx.showLoading({ title: '还车中', mask: true })
    this.getReturnPosition().then((pos) => {
      if (!pos) {
        wx.hideLoading()
        wx.showToast({ title: '定位失败，请检查定位权限', icon: 'none' })
        this.setData({ finishing: false })
        return
      }
      api.bike.validate(pos.latitude, pos.longitude).then((check) => {
        wx.hideLoading()
        if (check.parkable) {
          this.doFinish(pos.latitude, pos.longitude, false)
          return
        }
        // 不在还车点：给用户选择——继续骑行 / 强制还车加收挪车费
        wx.showModal({
          title: '不在还车点范围内',
          content: '距最近还车点「' + (check.nearest_point_name || 'P 点') + '」约 ' + Math.round(check.nearest_dist_m || 0) + ' 米。可骑行到还车点再还，或强制还车（额外支付 ¥10.00 挪车费）。',
          cancelText: '继续骑行',
          confirmText: '强制还车',
          success: (r) => {
            if (r.confirm) {
              this.doFinish(pos.latitude, pos.longitude, true)
            } else {
              this.setData({ finishing: false })
            }
          }
        })
      }).catch(() => {
        // 校验接口失败时降级：直接尝试还车，由后端判定
        this.doFinish(pos.latitude, pos.longitude, false)
      })
    })
  },

  // 执行还车：force=true 时后端加收挪车费
  doFinish(latitude, longitude, force) {
    wx.showLoading({ title: '还车中', mask: true })
    return api.order.finish(this.orderId, latitude, longitude, this.data.selectedCouponId, force).then((order) => {
      this.stopTimers()
      this.flushPendingPoints()
      wx.removeStorageSync('ridingOrderId')
      wx.removeStorageSync('ridingStartTime')
      wx.removeStorageSync('ridingBikeNo')
      wx.hideLoading()
      // 进入订单结算页（还车地点：50m 内命中还车点时展示其名称）
      const park = this.data.nearestPark
      const returnLabel = (park && park.distM <= PARK_RETURN_M) ? park.name : ''
      wx.setStorageSync('settleOrder', { order, returnLabel })
      wx.redirectTo({ url: '/pages/settle/settle' })
    }).catch(() => {
      wx.hideLoading()
      this.setData({ finishing: false })
    })
  }
})
