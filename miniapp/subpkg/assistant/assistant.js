// AI 骑行助手对话页：消息气泡 + 输入框 + 历史会话抽屉，非流式一问一答
const api = require('../../services/api')
const ride = require('../../services/ride')

// 欢迎语（本地生成，不落库）
const WELCOME = '你好，我是青桔骑行助手 🚲 可以帮你查订单和支付、找附近车辆与还车点、推荐优惠券和骑行卡，也能帮你上报车辆故障。请问有什么可以帮你？'

// 快捷问题（点击即发送）
const QUICK_ASKS = ['我的订单有哪些？', '附近哪里有车？', '查一下我的优惠券', '怎么还车？']

// 历史会话分页大小（与 api.js pageQuery 默认值一致）
const HISTORY_PAGE_SIZE = 20

// Unix 秒 → "MM-DD hh:mm"
function fmtTime(sec) {
  if (!sec) return ''
  const d = new Date(sec * 1000)
  const pad = (n) => (n < 10 ? '0' + n : '' + n)
  return pad(d.getMonth() + 1) + '-' + pad(d.getDate()) + ' ' + pad(d.getHours()) + ':' + pad(d.getMinutes())
}

Page({
  data: {
    messages: [],
    input: '',
    sending: false,
    quickAsks: QUICK_ASKS,
    scrollInto: '',
    // 历史会话抽屉
    showHistory: false,
    conversations: [],
    historyLoading: false,
    historyPage: 0,
    hasMoreHistory: false,
    // 当前会话（仅用于高亮与标题展示）
    conversationId: 0,
    currentTitle: '新会话'
  },

  onLoad() {
    this.conversationId = 0
    this.pushMessage('assistant', WELCOME)
  },

  // ---------- 历史会话 ----------

  onToggleHistory() {
    const show = !this.data.showHistory
    this.setData({ showHistory: show })
    if (show && !this.data.conversations.length) this.loadHistory(1)
  },

  loadHistory(pageNum) {
    if (this.data.historyLoading) return
    if (!ride.requireLogin()) return
    this.setData({ historyLoading: true })
    api.assistant.conversations(pageNum).then((res) => {
      const items = (res.conversations || []).map((c) => ({
        id: c.conversation_id,
        title: c.title || '未命名会话',
        time: fmtTime(c.updated_at || c.created_at)
      }))
      const list = pageNum > 1 ? this.data.conversations.concat(items) : items
      this.setData({
        conversations: list,
        historyPage: pageNum,
        hasMoreHistory: (res.conversations || []).length >= HISTORY_PAGE_SIZE
      })
    }).catch(() => {
      wx.showToast({ title: '历史会话加载失败', icon: 'none' })
    }).finally(() => {
      this.setData({ historyLoading: false })
    })
  },

  onLoadMoreHistory() {
    if (this.data.hasMoreHistory) this.loadHistory(this.data.historyPage + 1)
  },

  onConversationTap(e) {
    const item = this.data.conversations[e.currentTarget.dataset.idx]
    if (!item) return
    this.setData({ showHistory: false })
    if (item.id === this.conversationId) return
    this.openConversation(item)
  },

  openConversation(item) {
    wx.showLoading({ title: '加载中…', mask: true })
    api.assistant.messages(item.id).then((res) => {
      wx.hideLoading()
      const messages = (res.messages || []).map((m) => ({
        id: 'h' + m.message_id,
        role: m.role,
        content: m.content,
        time: fmtTime(m.created_at)
      }))
      if (!messages.length) {
        wx.showToast({ title: '该会话暂无消息', icon: 'none' })
        return
      }
      this.conversationId = item.id
      this.setData({
        messages,
        conversationId: item.id,
        currentTitle: item.title
      })
      this.scrollToBottom()
    }).catch(() => {
      wx.hideLoading()
      wx.showToast({ title: '消息加载失败', icon: 'none' })
    })
  },

  onNewChat() {
    this.conversationId = 0
    this.setData({
      messages: [],
      conversationId: 0,
      currentTitle: '新会话',
      showHistory: false
    })
    this.pushMessage('assistant', WELCOME)
  },

  // ---------- 对话 ----------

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
      this.setData({ conversationId: this.conversationId })
      this.pushMessage('assistant', res.reply || '（空回复）', { traces: fmtTraces(res.tool_traces) })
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

  pushMessage(role, content, extra) {
    const messages = this.data.messages.concat([Object.assign({
      id: 'm' + Date.now() + Math.floor(Math.random() * 1000),
      role,
      content
    }, extra || {})])
    this.setData({ messages })
  },

  scrollToBottom() {
    const last = this.data.messages[this.data.messages.length - 1]
    if (last) this.setData({ scrollInto: last.id })
  }
})

// 工具调用轨迹 → 展示文案："🔧 工具调用：a、b（失败）"，无轨迹返回空串
function fmtTraces(toolTraces) {
  const names = (toolTraces || []).map((t) => t.name + (t.ok ? '' : '（失败）'))
  return names.length ? '🔧 工具调用：' + names.join('、') : ''
}
