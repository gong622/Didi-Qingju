// AI 骑行助手对话页：消息气泡 + 输入框，非流式一问一答
const api = require('../../services/api')
const ride = require('../../services/ride')

// 欢迎语（本地生成，不落库）
const WELCOME = '你好，我是青桔骑行助手 🚲 可以帮你查订单和支付、找附近车辆与还车点、推荐优惠券和骑行卡，也能帮你上报车辆故障。请问有什么可以帮你？'

// 快捷问题（点击即发送）
const QUICK_ASKS = ['我的订单有哪些？', '附近哪里有车？', '查一下我的优惠券', '怎么还车？']

Page({
  data: {
    messages: [],
    input: '',
    sending: false,
    quickAsks: QUICK_ASKS,
    scrollInto: ''
  },

  onLoad() {
    this.conversationId = 0
    this.pushMessage('assistant', WELCOME)
  },

  onInput(e) {
    this.setData({ input: e.detail.value })
  },

  onQuickTap(e) {
    const q = this.data.quickAsks[e.currentTarget.dataset.idx]
    if (q) this.send(q)
  },

  onSendTap() {
    this.send(this.data.input)
  },

  send(text) {
    const message = (text || '').trim()
    if (!message || this.data.sending) return
    if (!ride.requireLogin()) return
    this.setData({ input: '', sending: true })
    this.pushMessage('user', message)
    this.scrollToBottom()
    wx.showLoading({ title: '思考中…', mask: true })
    api.assistant.chat(this.conversationId, message).then((res) => {
      wx.hideLoading()
      this.conversationId = res.conversation_id || this.conversationId
      this.pushMessage('assistant', res.reply || '（空回复）')
      if (res.degraded) {
        wx.showToast({ title: '助手服务暂不稳定', icon: 'none' })
      }
    }).catch(() => {
      wx.hideLoading()
      this.pushMessage('assistant', '网络异常，请稍后重试。')
    }).finally(() => {
      this.setData({ sending: false })
      this.scrollToBottom()
    })
  },

  pushMessage(role, content) {
    const messages = this.data.messages.concat([{
      id: 'm' + Date.now() + Math.floor(Math.random() * 1000),
      role,
      content
    }])
    this.setData({ messages })
  },

  scrollToBottom() {
    const last = this.data.messages[this.data.messages.length - 1]
    if (last) this.setData({ scrollInto: last.id })
  }
})
