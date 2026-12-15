// 环境配置：HTTP 基址与外部服务 Key（骨架占位）
// 本地联调指向后端网关；正式环境在发布流程中切换
const env = {
  // 后端网关基址（本地开发）
  baseURL: 'http://127.0.0.1:8088',
  // REST 接口前缀
  apiPrefix: '/api/v1',
  // 高德地图 Key（微信小程序类型，接入地图/逆地理时填入）
  amapKey: '',
  // 是否开启本地测试登录（跳过手机验证码等）
  localTestLogin: true
}

module.exports = env
