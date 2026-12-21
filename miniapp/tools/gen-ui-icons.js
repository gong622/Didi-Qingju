// 生成首页改版所需的 UI 线性图标 + 地图 marker 图标（纯 Node 画像素输出 PNG，无第三方依赖）
// 用法: node tools/gen-ui-icons.js  （输出到 miniapp/images/）
// 风格：统一线性（等宽描边圆角端点），3 倍超采样抗锯齿后缩到 96x96
const zlib = require('zlib')
const fs = require('fs')
const path = require('path')

const SIZE = 96          // 输出尺寸
const SS = 3             // 超采样倍数
const CANVAS = SIZE * SS // 实际绘制尺寸 288
const OUT_DIR = path.join(__dirname, '..', 'images')

// 色板（与首页 design token 一致）
const BRAND = [0, 209, 193]   // #00D1C1
const DARK = [26, 26, 26]     // #1A1A1A
const WHITE = [255, 255, 255]
const RED = [250, 81, 81]     // #FA5151

// --- PNG 编码（RGBA，filter 0），与 gen-tabbar-icons.js 同一套 ---
const CRC_TABLE = (() => {
  const t = new Uint32Array(256)
  for (let n = 0; n < 256; n++) {
    let c = n
    for (let k = 0; k < 8; k++) c = (c & 1) ? (0xEDB88320 ^ (c >>> 1)) : (c >>> 1)
    t[n] = c >>> 0
  }
  return t
})()

function crc32(buf) {
  let c = 0xFFFFFFFF
  for (let i = 0; i < buf.length; i++) c = CRC_TABLE[(c ^ buf[i]) & 0xFF] ^ (c >>> 8)
  return (c ^ 0xFFFFFFFF) >>> 0
}

function chunk(type, data) {
  const len = Buffer.alloc(4)
  len.writeUInt32BE(data.length)
  const body = Buffer.concat([Buffer.from(type, 'ascii'), data])
  const crc = Buffer.alloc(4)
  crc.writeUInt32BE(crc32(body))
  return Buffer.concat([len, body, crc])
}

function encodePNG(rgba, w, h) {
  const ihdr = Buffer.alloc(13)
  ihdr.writeUInt32BE(w, 0)
  ihdr.writeUInt32BE(h, 4)
  ihdr[8] = 8
  ihdr[9] = 6
  const raw = Buffer.alloc(h * (w * 4 + 1))
  for (let y = 0; y < h; y++) {
    raw[y * (w * 4 + 1)] = 0
    rgba.copy(raw, y * (w * 4 + 1) + 1, y * w * 4, (y + 1) * w * 4)
  }
  return Buffer.concat([
    Buffer.from([0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A]),
    chunk('IHDR', ihdr),
    chunk('IDAT', zlib.deflateSync(raw, { level: 9 })),
    chunk('IEND', Buffer.alloc(0))
  ])
}

// --- 画布（超采样）与 SDF 图元；坐标均传入 96 空间，内部乘 SS ---
function newCanvas() { return Buffer.alloc(CANVAS * CANVAS * 4, 0) }

function putRaw(buf, x, y, col, alpha) {
  if (x < 0 || x >= CANVAS || y < 0 || y >= CANVAS) return
  const i = (y * CANVAS + x) * 4
  buf[i] = col[0]; buf[i + 1] = col[1]; buf[i + 2] = col[2]
  buf[i + 3] = Math.min(255, alpha)
}

// 线段距离
function segDist(px, py, ax, ay, bx, by) {
  const dx = bx - ax, dy = by - ay
  const len2 = dx * dx + dy * dy
  let t = len2 === 0 ? 0 : ((px - ax) * dx + (py - ay) * dy) / len2
  t = Math.max(0, Math.min(1, t))
  const cx = ax + t * dx, cy = ay + t * dy
  return Math.hypot(px - cx, py - cy)
}

function fillCircle(buf, cx, cy, r, col) {
  cx *= SS; cy *= SS; r *= SS
  for (let y = Math.floor(cy - r); y <= Math.ceil(cy + r); y++)
    for (let x = Math.floor(cx - r); x <= Math.ceil(cx + r); x++) {
      const d = Math.hypot(x + 0.5 - cx, y + 0.5 - cy)
      if (d <= r) putRaw(buf, x, y, col, Math.min(255, (r - d) * SS * 255))
    }
}

function ringCircle(buf, cx, cy, r, w, col) {
  cx *= SS; cy *= SS; r *= SS; w *= SS
  const half = w / 2
  for (let y = Math.floor(cy - r - half); y <= Math.ceil(cy + r + half); y++)
    for (let x = Math.floor(cx - r - half); x <= Math.ceil(cx + r + half); x++) {
      const d = Math.abs(Math.hypot(x + 0.5 - cx, y + 0.5 - cy) - r)
      if (d <= half) putRaw(buf, x, y, col, Math.min(255, (half - d) * SS * 255))
    }
}

// 弧线：角度 0°=+x 方向，90°=+y（向下），a0→a1 顺时针
function arc(buf, cx, cy, r, a0, a1, w, col) {
  cx *= SS; cy *= SS; r *= SS; w *= SS
  const half = w / 2
  const inArc = (a) => {
    let ang = (a * 180 / Math.PI + 360) % 360
    let s = ((a0 % 360) + 360) % 360
    let e = ((a1 % 360) + 360) % 360
    if (s <= e) return ang >= s && ang <= e
    return ang >= s || ang <= e
  }
  for (let y = Math.floor(cy - r - half); y <= Math.ceil(cy + r + half); y++)
    for (let x = Math.floor(cx - r - half); x <= Math.ceil(cx + r + half); x++) {
      const dx = x + 0.5 - cx, dy = y + 0.5 - cy
      const d = Math.abs(Math.hypot(dx, dy) - r)
      if (d <= half && inArc(Math.atan2(dy, dx))) putRaw(buf, x, y, col, Math.min(255, (half - d) * SS * 255))
    }
}

function line(buf, ax, ay, bx, by, w, col) {
  ax *= SS; ay *= SS; bx *= SS; by *= SS; w *= SS
  const half = w / 2
  const minX = Math.floor(Math.min(ax, bx) - half), maxX = Math.ceil(Math.max(ax, bx) + half)
  const minY = Math.floor(Math.min(ay, by) - half), maxY = Math.ceil(Math.max(ay, by) + half)
  for (let y = minY; y <= maxY; y++)
    for (let x = minX; x <= maxX; x++) {
      const d = segDist(x + 0.5, y + 0.5, ax, ay, bx, by)
      if (d <= half) putRaw(buf, x, y, col, Math.min(255, (half - d) * SS * 255))
    }
}

// 超采样画布 3x3 盒式降采样到 96
function downsample(big) {
  const out = Buffer.alloc(SIZE * SIZE * 4)
  for (let y = 0; y < SIZE; y++)
    for (let x = 0; x < SIZE; x++) {
      let r = 0, g = 0, b = 0, a = 0
      for (let sy = 0; sy < SS; sy++)
        for (let sx = 0; sx < SS; sx++) {
          const i = ((y * SS + sy) * CANVAS + x * SS + sx) * 4
          const al = big[i + 3]
          r += big[i] * al; g += big[i + 1] * al; b += big[i + 2] * al
          a += al
        }
      const o = (y * SIZE + x) * 4
      if (a > 0) {
        out[o] = Math.round(r / a)
        out[o + 1] = Math.round(g / a)
        out[o + 2] = Math.round(b / a)
      }
      out[o + 3] = Math.round(a / (SS * SS))
    }
  return out
}

function render(drawFn, file) {
  const buf = newCanvas()
  drawFn(buf)
  fs.writeFileSync(path.join(OUT_DIR, file), encodePNG(downsample(buf), SIZE, SIZE))
}

// --- 地图 marker ---
// 还车点 P：品牌青绿圆底 + 白环 + 白色 P
function drawMarkerP(buf) {
  fillCircle(buf, 48, 48, 44, BRAND)
  ringCircle(buf, 48, 48, 39, 3, WHITE)
  line(buf, 38, 26, 38, 70, 8, WHITE)           // P 竖笔
  arc(buf, 41, 38, 10, -90, 90, 8, WHITE)       // P 右半圆弧
  line(buf, 38, 28, 41, 28, 8, WHITE)
  line(buf, 38, 48, 41, 48, 8, WHITE)
}

// 可用车：品牌青绿实心圆 + 白环 + 白心点（与 P 区分：无字形）
function drawMarkerBike(buf) {
  fillCircle(buf, 48, 48, 40, BRAND)
  ringCircle(buf, 48, 48, 34, 3, WHITE)
  fillCircle(buf, 48, 48, 12, WHITE)
}

// 重新定位：十字准星
function drawIconLocate(buf) {
  ringCircle(buf, 48, 48, 24, 6, DARK)
  line(buf, 48, 12, 48, 22, 6, DARK)
  line(buf, 48, 74, 48, 84, 6, DARK)
  line(buf, 12, 48, 22, 48, 6, DARK)
  line(buf, 74, 48, 84, 48, 6, DARK)
  fillCircle(buf, 48, 48, 6, DARK)
}

// 扫码框：四角括号 + 扫描线（dark 用于浅底 / white 用于深色主按钮）
function drawIconScan(buf, col) {
  const L = 16, o = 14
  line(buf, o, o + L, o, o, 6, col); line(buf, o, o, o + L, o, 6, col)
  line(buf, 96 - o - L, o, 96 - o, o, 6, col); line(buf, 96 - o, o, 96 - o, o + L, 6, col)
  line(buf, o, 96 - o - L, o, 96 - o, 6, col); line(buf, o, 96 - o, o + L, 96 - o, 6, col)
  line(buf, 96 - o - L, 96 - o, 96 - o, 96 - o, 6, col); line(buf, 96 - o, 96 - o - L, 96 - o, 96 - o, 6, col)
  line(buf, o + 12, 48, 96 - o - 12, 48, 5, col)
}

// 故障上报：三角警示 + 感叹号
function drawIconReport(buf) {
  line(buf, 48, 14, 12, 76, 6, DARK)
  line(buf, 12, 76, 84, 76, 6, DARK)
  line(buf, 84, 76, 48, 14, 6, DARK)
  line(buf, 48, 36, 48, 58, 6, DARK)
  fillCircle(buf, 48, 68, 4.5, DARK)
}

// 计价规则：¥ 字形
function drawIconPrice(buf) {
  line(buf, 28, 14, 48, 40, 7, DARK)
  line(buf, 68, 14, 48, 40, 7, DARK)
  line(buf, 48, 40, 48, 76, 7, DARK)
  line(buf, 30, 52, 66, 52, 6, DARK)
  line(buf, 30, 64, 66, 64, 6, DARK)
}

// 联系客服：耳麦
function drawIconService(buf) {
  arc(buf, 48, 46, 24, 180, 360, 6, DARK)
  line(buf, 24, 46, 24, 56, 6, DARK)
  line(buf, 72, 46, 72, 56, 6, DARK)
  fillCircle(buf, 24, 60, 7, DARK)
  fillCircle(buf, 72, 60, 7, DARK)
  arc(buf, 58, 60, 16, 0, 90, 5, DARK)
  fillCircle(buf, 58, 76, 4.5, DARK)
}

// 行程订单：列表
function drawIconOrders(buf) {
  fillCircle(buf, 15, 28, 4.5, DARK)
  fillCircle(buf, 15, 48, 4.5, DARK)
  fillCircle(buf, 15, 68, 4.5, DARK)
  line(buf, 28, 28, 80, 28, 6, DARK)
  line(buf, 28, 48, 80, 48, 6, DARK)
  line(buf, 28, 68, 80, 68, 6, DARK)
}

// 消息铃铛（导航栏用，白色）
function drawIconBell(buf) {
  arc(buf, 48, 44, 24, 180, 360, 6, WHITE)
  line(buf, 24, 44, 24, 62, 6, WHITE)
  line(buf, 72, 44, 72, 62, 6, WHITE)
  line(buf, 20, 62, 76, 62, 6, WHITE)
  arc(buf, 48, 62, 10, 0, 180, 5, WHITE)
}

fs.mkdirSync(OUT_DIR, { recursive: true })
render(drawMarkerP, 'marker-p.png')
render(drawMarkerBike, 'marker-bike.png')
render(drawIconLocate, 'icon-locate.png')
render((b) => drawIconScan(b, DARK), 'icon-scan.png')
render((b) => drawIconScan(b, WHITE), 'icon-scan-white.png')
render(drawIconReport, 'icon-report.png')
render(drawIconPrice, 'icon-price.png')
render(drawIconService, 'icon-service.png')
render(drawIconOrders, 'icon-orders.png')
render(drawIconBell, 'icon-bell.png')
console.log('generated:', fs.readdirSync(OUT_DIR).filter((f) => f.startsWith('icon-') || f.startsWith('marker-')).join(', '))
