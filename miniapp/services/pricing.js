// 计费规则单一来源：骑行预估（riding 页）与计费规则弹窗（index / riding 页）共用
// 与后端 order-service 2026-12 基准一致，按开锁时刻取档：
// 人力单车——工作日 1.5 元含 30 分钟，超后每 15 分钟 1 元，封顶 15 元；
// 周末/法定节假日 1.8 元含 30 分钟，超后每 15 分钟 1 元，封顶 18 元；最低收费 0.5 元
const FEE_TIERS = {
  weekday: { base: 150, baseMin: 30, unit: 100, unitMin: 15, cap: 1500 },
  holiday: { base: 180, baseMin: 30, unit: 100, unitMin: 15, cap: 1800 }
}

const MIN_CHARGE_CENT = 50

// 骑行预估按周末档判断（法定节假日日历后端下发，前端骨架期仅判断周末）
function feeTier(startTimeSec) {
  const wd = new Date(startTimeSec * 1000).getDay()
  return (wd === 0 || wd === 6) ? FEE_TIERS.holiday : FEE_TIERS.weekday
}

function estimateFee(startTimeSec, minutes) {
  const t = feeTier(startTimeSec)
  if (minutes <= t.baseMin) return t.base
  const extra = minutes - t.baseMin
  return Math.min(t.base + Math.ceil(extra / t.unitMin) * t.unit, t.cap)
}

function feeText(cent) {
  return (cent / 100).toFixed(2)
}

// 计费规则弹窗内容（2026-12 调价基准；标注「已实现」为本版本后端实际生效部分）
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

module.exports = { FEE_TIERS, MIN_CHARGE_CENT, feeTier, estimateFee, feeText, PRICE_SECTIONS }
