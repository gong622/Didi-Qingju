// 环境配置：HTTP 基址与外部服务 Key
// 本地联调指向后端网关；正式环境在发布流程中切换 baseURL
const env = {
  // 后端网关基址（本地开发）
  // 模拟器可用 http://127.0.0.1:8088；真机调试必须改为电脑的局域网 IP（ipconfig 查 WLAN IPv4）
  baseURL: 'http://172.20.10.7:8088',
  // REST 接口前缀
  apiPrefix: '/api/v1',
  // 高德地图 Key（微信小程序类型，接入地图/逆地理时填入）
  amapKey: '',
  // 是否开启本地测试登录（跳过手机验证码等）
  localTestLogin: true,
  // 普通接口 / AI 助手接口超时（毫秒）
  requestTimeout: 15000,
  assistantTimeout: 60000,
  // 演示默认定位：郑州高林居茶艺餐厅（政七街店，政七街 21-1 号）
  // true=进入小程序定位一律用该地址（模拟器/演示场景）；真机联调改为 false 恢复真实定位
  useDefaultLocation: true,
  defaultLocation: { latitude: 34.786949, longitude: 113.687119, label: '郑州高林居茶艺餐厅' }
}

// 调试登录仅允许体验版/开发版；正式版强制关闭，避免绕过登录流程
env.isDebugLoginEnabled = function () {
  let version = 'develop'
  try {
    version = (wx.getAccountInfoSync().miniProgram || {}).envVersion || 'develop'
  } catch (e) {
    version = 'develop'
  }
  return !!env.localTestLogin && version !== 'release'
}

module.exports = env
