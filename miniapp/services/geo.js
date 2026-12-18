// 地图几何共享工具：坐标校验 + 球面距离（骑行页 / 结算页共用）
// 坐标合法性校验（过滤后端缺失/异常数据，避免地图 LatLng(NaN, NaN) 渲染报错）
function isCoord(lat, lng) {
  return typeof lat === 'number' && typeof lng === 'number' &&
    isFinite(lat) && isFinite(lng) &&
    Math.abs(lat) <= 90 && Math.abs(lng) <= 180
}

// Haversine 球面距离（米）
function distanceM(lat1, lng1, lat2, lng2) {
  const rad = Math.PI / 180
  const dLat = (lat2 - lat1) * rad
  const dLng = (lng2 - lng1) * rad
  const a = Math.sin(dLat / 2) * Math.sin(dLat / 2) +
    Math.cos(lat1 * rad) * Math.cos(lat2 * rad) * Math.sin(dLng / 2) * Math.sin(dLng / 2)
  return 2 * 6371000 * Math.asin(Math.sqrt(a))
}

module.exports = { isCoord, distanceM }
