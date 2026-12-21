// 生成 tabBar 图标：纯 Node 画像素并输出 PNG（无第三方依赖）
// 用法: node tools/gen-tabbar-icons.js  （输出到 miniapp/images/）
// 图标：首页=房子剪影，我的=人形剪影；普通态 #999999，选中态 #00e6cc
const zlib = require('zlib')
const fs = require('fs')
const path = require('path')

const SIZE = 81 // 官方建议 81x81px
const OUT_DIR = path.join(__dirname, '..', 'images')

// --- PNG 编码（RGBA，filter 0）---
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
  ihdr[8] = 8  // bit depth
  ihdr[9] = 6  // color type RGBA
  const raw = Buffer.alloc(h * (w * 4 + 1))
  for (let y = 0; y < h; y++) {
    raw[y * (w * 4 + 1)] = 0 // filter none
    rgba.copy(raw, y * (w * 4 + 1) + 1, y * w * 4, (y + 1) * w * 4)
  }
  return Buffer.concat([
    Buffer.from([0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A]),
    chunk('IHDR', ihdr),
    chunk('IDAT', zlib.deflateSync(raw, { level: 9 })),
    chunk('IEND', Buffer.alloc(0))
  ])
}

// --- 画布与图元 ---
function newCanvas() { return Buffer.alloc(SIZE * SIZE * 4, 0) }

function put(buf, x, y, col) {
  if (x < 0 || x >= SIZE || y < 0 || y >= SIZE) return
  const i = (y * SIZE + x) * 4
  buf[i] = col[0]; buf[i + 1] = col[1]; buf[i + 2] = col[2]; buf[i + 3] = 255
}

function fillRect(buf, x1, y1, x2, y2, col) {
  for (let y = Math.round(y1); y <= Math.round(y2); y++)
    for (let x = Math.round(x1); x <= Math.round(x2); x++) put(buf, x, y, col)
}

function fillCircle(buf, cx, cy, r, col) {
  for (let y = Math.floor(cy - r); y <= Math.ceil(cy + r); y++)
    for (let x = Math.floor(cx - r); x <= Math.ceil(cx + r); x++)
      if ((x - cx) * (x - cx) + (y - cy) * (y - cy) <= r * r) put(buf, x, y, col)
}

function fillEllipseClipped(buf, cx, cy, rx, ry, minY, maxY, col) {
  for (let y = Math.max(Math.floor(minY), Math.floor(cy - ry)); y <= Math.min(Math.ceil(maxY), Math.ceil(cy + ry)); y++)
    for (let x = Math.floor(cx - rx); x <= Math.ceil(cx + rx); x++) {
      const dx = (x - cx) / rx, dy = (y - cy) / ry
      if (dx * dx + dy * dy <= 1) put(buf, x, y, col)
    }
}

function fillTriangle(buf, p1, p2, p3, col) {
  const sign = (a, b, p) => (b[0] - a[0]) * (p[1] - a[1]) - (b[1] - a[1]) * (p[0] - a[0])
  const minX = Math.floor(Math.min(p1[0], p2[0], p3[0]))
  const maxX = Math.ceil(Math.max(p1[0], p2[0], p3[0]))
  const minY = Math.floor(Math.min(p1[1], p2[1], p3[1]))
  const maxY = Math.ceil(Math.max(p1[1], p2[1], p3[1]))
  for (let y = minY; y <= maxY; y++)
    for (let x = minX; x <= maxX; x++) {
      const p = [x + 0.5, y + 0.5]
      const d1 = sign(p1, p2, p), d2 = sign(p2, p3, p), d3 = sign(p3, p1, p)
      const neg = d1 < 0 || d2 < 0 || d3 < 0
      const pos = d1 > 0 || d2 > 0 || d3 > 0
      if (!(neg && pos)) put(buf, x, y, col)
    }
}

// clearRect：把区域还原为透明（挖门洞等）
function clearRect(buf, x1, y1, x2, y2) {
  for (let y = Math.round(y1); y <= Math.round(y2); y++)
    for (let x = Math.round(x1); x <= Math.round(x2); x++) {
      const i = (y * SIZE + x) * 4
      buf[i + 3] = 0
    }
}

// --- 图标绘制 ---
function drawHome(buf, col) {
  // 屋顶三角 + 房身 + 门洞
  fillTriangle(buf, [40.5, 5], [7, 34], [74, 34], col)
  fillRect(buf, 15, 34, 66, 73, col)
  clearRect(buf, 34, 50, 47, 73)
}

function drawMe(buf, col) {
  // 头 + 肩身
  fillCircle(buf, 40.5, 26, 13.5, col)
  fillEllipseClipped(buf, 40.5, 62, 27, 24, 45, 76, col)
}

function drawRideCard(buf, col) {
  // 卡片：圆角矩形卡面 + 顶部磁条 + 右下角小圆点
  for (let y = 0; y < SIZE; y++)
    for (let x = 0; x < SIZE; x++)
      if (inRoundRect(x + 0.5, y + 0.5, 8, 18, 73, 63, 10)) put(buf, x, y, col)
  clearRect(buf, 16, 28, 65, 34)   // 磁条镂空
  clearRect(buf, 16, 44, 16, 53)   // 预留（保持卡面留白节奏）
}

// 圆角矩形命中测试（SDF 写法）
function inRoundRect(x, y, x1, y1, x2, y2, r) {
  if (x < x1 || x > x2 || y < y1 || y > y2) return false
  const hx = (x1 + x2) / 2, hy = (y1 + y2) / 2
  const dx = Math.abs(x - hx) - ((x2 - x1) / 2 - r)
  const dy = Math.abs(y - hy) - ((y2 - y1) / 2 - r)
  const ax = Math.max(dx, 0), ay = Math.max(dy, 0)
  return ax * ax + ay * ay <= r * r
}

// 品牌 Logo：静态设计稿存为 images/logo-app.png（青色圆角方块全彩版，浅色背景用）；
// 顶栏导航在品牌色背景上，用透明底白色标记版 logo.png（本脚本生成，青色透出导航栏）
function drawLogoMark(buf, col) {
  // 车轮：白色粗环 + 中心轮毂
  fillCircle(buf, 32, 47, 26, col)
  clearCircle(buf, 32, 47, 16)
  fillCircle(buf, 32, 47, 5.5, col)
  // 定位水滴：圆头 + 指向车轮的尾巴
  fillCircle(buf, 55, 25, 14, col)
  fillTriangle(buf, [44, 32], [66, 33], [41, 50], col)
  // 水滴中心镂空（透出导航栏品牌色，对应全彩版中的青色圆点）
  clearCircle(buf, 55, 25, 5.5)
}

// clearCircle：圆形区域还原为透明
function clearCircle(buf, cx, cy, r) {
  for (let y = Math.floor(cy - r); y <= Math.ceil(cy + r); y++)
    for (let x = Math.floor(cx - r); x <= Math.ceil(cx + r); x++)
      if ((x - cx) * (x - cx) + (y - cy) * (y - cy) <= r * r) {
        const i = (y * SIZE + x) * 4
        buf[i + 3] = 0
      }
}

function render(drawFn, file) {
  const normal = newCanvas()
  drawFn(normal, [153, 153, 153])   // #999999
  fs.writeFileSync(path.join(OUT_DIR, file.replace('.png', '') + '.png'), encodePNG(normal, SIZE, SIZE))
  const active = newCanvas()
  drawFn(active, [0, 230, 204])     // #00e6cc
  fs.writeFileSync(path.join(OUT_DIR, file.replace('.png', '') + '-active.png'), encodePNG(active, SIZE, SIZE))
}

fs.mkdirSync(OUT_DIR, { recursive: true })
render(drawHome, 'tab-home.png')
render(drawMe, 'tab-me.png')
render(drawRideCard, 'tab-ride-card.png')

// 顶栏透明底白色标记版 logo
const logoMark = newCanvas()
drawLogoMark(logoMark, [255, 255, 255])
fs.writeFileSync(path.join(OUT_DIR, 'logo.png'), encodePNG(logoMark, SIZE, SIZE))

console.log('generated:', fs.readdirSync(OUT_DIR).join(', '))
