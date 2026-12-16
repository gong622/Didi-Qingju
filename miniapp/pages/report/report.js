// 故障上报页：创建检修工单 + 查看我上报的工单
const api = require('../../services/api')
const ride = require('../../services/ride')

const STATUS_TEXT = ['待处理', '处理中', '已完成', '已关闭']

Page({
  data: {
    bikeNo: '',
    description: '',
    submitting: false,
    reports: []
  },

  onLoad(options) {
    // 优先取骑行页带来的车辆编号，其次取进行中骑行的缓存
    const bikeNo = (options.bike_no || wx.getStorageSync('ridingBikeNo') || '').toUpperCase()
    this.setData({ bikeNo })
  },

  onShow() {
    this.loadReports()
  },

  onBikeInput(e) {
    this.setData({ bikeNo: e.detail.value.toUpperCase() })
  },

  onDescInput(e) {
    this.setData({ description: e.detail.value })
  },

  onSubmitTap() {
    if (!ride.requireLogin()) return
    const bikeNo = (this.data.bikeNo || '').trim().toUpperCase()
    const description = (this.data.description || '').trim()
    if (!bikeNo) {
      wx.showToast({ title: '请填写车辆编号', icon: 'none' })
      return
    }
    if (!description) {
      wx.showToast({ title: '请描述故障情况', icon: 'none' })
      return
    }
    if (this.data.submitting) return
    this.setData({ submitting: true })
    wx.showLoading({ title: '提交中', mask: true })
    const reporterId = wx.getStorageSync('userId')
    api.operation.createWorkOrder(bikeNo, reporterId, description).then(() => {
      wx.hideLoading()
      wx.showToast({ title: '已提交，感谢反馈', icon: 'success' })
      this.setData({ description: '' })
      this.loadReports()
    }).catch(() => {
      wx.hideLoading()
    }).finally(() => {
      this.setData({ submitting: false })
    })
  },

  // 工单列表无上报人过滤参数，取第一页后按 reporter_id 前端筛选
  loadReports() {
    const userId = wx.getStorageSync('userId')
    if (!userId) return
    api.operation.listWorkOrders(-1, 1).then((res) => {
      const mine = (res.orders || [])
        .filter((o) => o.reporter_id === userId)
        .slice(0, 20)
        .map((o) => ({
          workOrderId: o.work_order_id,
          bikeNo: o.bike_no,
          description: o.description,
          status: o.status,
          statusText: STATUS_TEXT[o.status] || '未知',
          timeText: this.formatTime(o.created_at)
        }))
      this.setData({ reports: mine })
    }).catch(() => {})
  },

  formatTime(unix) {
    if (!unix) return ''
    const d = new Date(unix * 1000)
    const p = (n) => String(n).padStart(2, '0')
    return d.getFullYear() + '-' + p(d.getMonth() + 1) + '-' + p(d.getDate()) + ' ' + p(d.getHours()) + ':' + p(d.getMinutes())
  }
})
