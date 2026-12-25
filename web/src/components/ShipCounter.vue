<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import type { Unit } from '../types'
import ShipSilhouette from './ShipSilhouette.vue'
import { counterDamageClass, damageTitles, shipDamageMarkers } from '../shipDamage'
import { cycleActionTurns, cycleKnots, formatNumber, speedActionTurns, speedKnots } from '../format'
import { label } from '../display'

const props = withDefaults(defineProps<{ unit: Unit; side?: 'front' | 'back'; maskName?: boolean }>(), { side: 'front', maskName: false })
const displayName = computed(() => props.maskName ? props.unit.type : props.unit.name)

// 舰名一律一行、统一字号（样式表给的，是 --ship-name-fit 的回退值），放不下才给这一张缩小字号。
// 不折行：折成两行的话这张卡会比旁边的卡高、名字挤到栏底，航空界面的母舰栏里
// “印第安纳波利斯”挨着一排两三个字的舰名，最明显。缩到 12px 还放不下的（现有剧本里没有）才用省略号。
const shipNameMinSize = 12
const caption = ref<HTMLElement | null>(null)
const fittedSize = ref(0)

async function fitShipName() {
  fittedSize.value = 0
  await nextTick()
  const el = caption.value
  if (!el) return
  const style = getComputedStyle(el)
  // 不溢出时 scrollWidth 恒等于 clientWidth，量不出文字宽度：先看是不是真的溢出。
  if (el.scrollWidth <= el.clientWidth) return
  const paddingLeft = parseFloat(style.paddingLeft) || 0
  // 不折行又溢出时，scrollWidth 就是“左内边距 + 文字宽”。这几个都是未缩放的布局值，可以直接比。
  const textWidth = el.scrollWidth - paddingLeft
  const available = el.clientWidth - paddingLeft - (parseFloat(style.paddingRight) || 0)
  const base = parseFloat(style.fontSize) || 0
  // 向下取到半像素、再留半像素：scrollWidth 把亚像素向上取整，不留余量的话刚好卡在边界上的还会溢出一点。
  let size = Math.max(shipNameMinSize, Math.floor((base * available / textWidth) * 2) / 2 - 0.5)
  fittedSize.value = size
  await nextTick()
  // 取整和字体度量的误差：还溢出就再小半像素，直到放下或者缩到下限。
  // 这里同样只能用“是否溢出”判断：一旦放下，scrollWidth 就恒等于 clientWidth，量不出文字宽了。
  while (size > shipNameMinSize && el.scrollWidth > el.clientWidth) {
    size = Math.max(shipNameMinSize, size - 0.5)
    fittedSize.value = size
    await nextTick()
  }
}

onMounted(() => {
  fitShipName()
  // 网页字体是分片异步加载的，换字体后文字宽度会变：加载完成再量一次。
  document.fonts?.addEventListener('loadingdone', fitShipName)
})
onBeforeUnmount(() => document.fonts?.removeEventListener('loadingdone', fitShipName))
watch(displayName, fitShipName)
const markers = computed(() => shipDamageMarkers(props.unit))
const damageClasses = computed(() => counterDamageClass(props.unit))
const damageTitle = computed(() => damageTitles(props.unit).join(' / '))
const isCarrier = computed(() => ['CV', 'CVL', 'CVE'].includes(props.unit.type))
// 背面中左显示速度：档位换算成节，动作间隔写进悬停说明。

// 有 move_cycle 的船按周期折算节数（30、27、14 这种非整档速度都靠它表达）。
const cycle = computed(() => props.unit.card.move_cycle)
const hasFuel = computed(() => (props.unit.card.fuel_capacity || 0) > 0)
const hasOil = computed(() => (props.unit.card.oil_capacity || 0) > 0)
const fuelExhausted = computed(() => hasFuel.value && (props.unit.fuel || 0) <= 0)
const speedValue = computed(() => fuelExhausted.value ? 8 : (cycle.value?.length ? cycleKnots(cycle.value) : speedKnots(props.unit.card.speed_class)))
const speedTitle = computed(() => {
  if (fuelExhausted.value) return '燃料耗尽 · 极慢 · 8 节；补充燃料后恢复原有航速与损伤修正'
  const name = label('speed_class', props.unit.card.speed_class)
  const turns = cycle.value?.length ? cycleActionTurns(cycle.value) : speedActionTurns(props.unit.card.speed_class)
  const pattern = cycle.value?.length ? `（周期 ${cycle.value.join('/')}）` : ''
  return `${name} · ${speedValue.value} 节 · 每 ${turns} 回合行动一次${pattern}`
})
// 右下角交战值白字＝火控雷达可用（Mk.8 这类），黑字＝没有或已经损坏；
// 老存档没有 fire_control_radar 字段时回落到 surface_radar。
const hasMainGuns = computed(() => props.unit.card.main_gun_count > 0 || props.unit.card.gunnery > 0)
const gunneryDisplay = computed(() => {
  if (props.unit.card.main_gun_count > 0) {
    return `${props.unit.card.main_gun_count}-${formatNumber(props.unit.card.main_gun_caliber)}`
  }
  return String(props.unit.card.gunnery || 0)
})
const fireControlRadarDisabled = computed(() => Boolean(props.unit.damage?.fire_control_radar_disabled))
const surfaceRadarDisabled = computed(() => fireControlRadarDisabled.value || Boolean(props.unit.damage?.surface_radar_disabled))
const airRadarDisabled = computed(() => Boolean(props.unit.damage?.air_radar_disabled))
const surfaceRadarTitle = computed(() => {
  const reasons = [fireControlRadarDisabled.value ? '火控雷达损坏' : '', props.unit.damage?.surface_radar_disabled ? '对海搜索雷达损坏' : ''].filter(Boolean)
  return reasons.length ? reasons.join('、') : '对海雷达可用'
})
const hasFireControlRadar = computed(() => (props.unit.card.fire_control_radar ?? props.unit.card.surface_radar) && hasMainGuns.value && !fireControlRadarDisabled.value)
const gunneryTitle = computed(() => {
  if (fireControlRadarDisabled.value) return '主炮门数-口径（英寸），黑字＝火控雷达损坏，无 ×1.5 命中加成'
  return hasFireControlRadar.value ? '主炮门数-口径（英寸），白字＝有火控雷达' : '主炮门数-口径（英寸），黑字＝无火控雷达'
})
// 角标显示的是"这艘船最多能装多少架"（机库容量），不是当前在编数量。
// 当前在编数量会随起降每回合变化，兵牌上要的是这艘舰的固有容量。
const aircraftPayload = computed(() => {
  const value = props.unit.card.hangar_capacity
  if (value <= 0) return undefined
  return {
    value,
    className: isCarrier.value ? 'aircraft' : 'seaplane',
    title: isCarrier.value ? `机库容量：${value} 个算子` : `水上飞机位：${value} 个算子`,
  }
})
const maskedStrengthText = computed(() => {
  switch (props.unit.observed_damage) {
    case 'crippled':
      return '瘫'
    case 'heavy':
      return '重'
    case 'light':
      return '伤'
    default:
      return '完'
  }
})
</script>

<template>
  <figure class="ship-counter" :class="[`counter-${unit.faction.toLowerCase()}`, unit.card.nation ? `counter-${unit.card.nation}` : '', damageClasses, { armored: unit.card.armored_carrier }]" :data-definition-id="unit.definition_id" :data-side="side" :data-damage="damageTitle || undefined" :title="damageTitle || undefined" :aria-label="`${displayName}兵牌${side === 'front' ? '正面' : '背面'}${damageTitle ? '，' + damageTitle : ''}`">
    <div v-if="side === 'front'" class="counter-face counter-front">
      <header class="counter-top">
        <strong>{{ unit.type }}</strong>
        <span class="counter-radars"><i v-if="unit.card.surface_radar" class="surface-radar" :class="{ 'radar-down': surfaceRadarDisabled }" :title="surfaceRadarTitle"></i><i v-if="unit.card.air_radar" class="air-radar" :class="{ 'radar-down': airRadarDisabled }" :title="airRadarDisabled ? '对空搜索雷达损坏' : '对空雷达可用'"></i></span>
        <b :title="unit.damage_masked ? '敌舰内部生命值未知，仅显示外部目视战损档' : undefined">{{ unit.damage_masked ? maskedStrengthText : unit.strength }}</b>
        <b v-if="unit.type === 'TRS' || unit.card.cargo" class="counter-cargo counter-cargo-strength" :title="`货物：${unit.card.cargo}`">{{ unit.card.cargo }}</b>
      </header>
      <div class="counter-middle">
        <span class="counter-dc" :title="unit.damage_masked ? '敌舰损管能力未知' : '损管能力'">{{ unit.damage_masked ? '?' : unit.card.damage_control }}</span>
        <!-- 损伤标记：橙条=失去动力、白条=推进器受损，垫在剪影后面，和实体卡牌一个画法 -->
        <i v-if="markers.disabled" class="counter-band counter-band-disabled" title="失去动力"></i>
        <i v-else-if="markers.slow" class="counter-band counter-band-slow" :title="fuelExhausted ? '燃料耗尽（极慢）' : markers.slowLabel"></i>
        <span class="counter-silhouette" :class="{ tilted: markers.tilt, sunk: markers.sunk }" :title="displayName"><ShipSilhouette :picture="unit.card?.picture" /></span>
        <!-- 红圈横杠：甲板损伤/摧毁、进水倾斜 -->
        <span v-if="markers.deck || markers.tilt" class="counter-deny" :class="{ destroyed: markers.deckDestroyed }" :title="markers.deck ? (markers.deckDestroyed ? '飞行甲板摧毁' : '飞行甲板损伤') : '进水倾斜'"></span>
        <!-- 起火：烟 + 火焰 -->
        <span v-if="markers.fire" class="counter-fire" :class="{ burning: unit.damage?.fire === 'burning' }" :title="markers.fireLabel"><i class="counter-smoke"></i><i class="counter-flame"></i></span>
        <span v-if="markers.oilLeak" class="counter-oil" title="漏油"></span>
        <span v-if="aircraftPayload" class="counter-payload" :class="aircraftPayload.className" :title="aircraftPayload.title">{{ aircraftPayload.value }}</span>
      </div>
      <footer class="counter-bottom">
        <span title="重型防空 / 轻型防空">{{ formatNumber(unit.card.heavy_aa) }}-{{ formatNumber(unit.card.light_aa) }}</span>
        <i></i>
        <strong :class="{ 'fc-radar': hasFireControlRadar }" :title="gunneryTitle">{{ gunneryDisplay }}</strong>
      </footer>
    </div>

    <div v-else class="counter-face counter-back">
      <header class="counter-top counter-back-top">
        <span></span>
        <small class="counter-back-history" :title="unit.card.historical_loss ? `历史沉没：${unit.card.historical_loss}` : '历史沉没时间：无记录'">{{ unit.card.historical_loss || '—' }}</small>
        <b v-if="unit.card.main_gun_count" class="counter-back-main-guns" title="主炮数量">{{ unit.card.main_gun_count }}</b>
        <b v-else></b>
      </header>
      <div class="counter-middle">
        <span class="counter-back-speed" :title="speedTitle">{{ speedValue }}</span>
        <span v-if="hasFuel" class="counter-back-fuel" :class="{ empty: fuelExhausted }" :title="`舰船燃料：${unit.fuel || 0} / ${unit.card.fuel_capacity}；在航每回合 -1，停船不消耗`">燃料 {{ unit.fuel || 0 }}/{{ unit.card.fuel_capacity }}</span>
        <span v-if="hasOil" class="counter-back-oil" :title="`油轮可转运库存：${unit.oil || 0} / ${unit.card.oil_capacity}；与自身燃料分开`">库存 {{ unit.oil || 0 }}</span>
        <i v-if="markers.slow" class="counter-band counter-band-slow" :title="fuelExhausted ? '燃料耗尽（极慢）' : markers.slowLabel"></i>
        <span class="counter-silhouette counter-silhouette-back"><ShipSilhouette :picture="unit.card?.picture" /></span>
        <span v-if="isCarrier" class="counter-payload aircraft counter-back-deck" title="基础甲板长度：每回合可起降的航空算子数，实际按风向修正">{{ unit.card.deck_capacity }}</span>
      </div>
      <footer class="counter-bottom counter-back-bottom">
        <span v-if="unit.card.torpedo_salvos" class="counter-back-torpedo" :title="`鱼雷齐射：${unit.card.torpedo_salvos}轮，每轮4枚`">{{ unit.card.torpedo_salvos }}</span>
        <span v-else></span>
        <strong v-if="isCarrier" class="counter-back-elevator" title="升降机数量">{{ unit.card.elevator_count }}</strong>
        <span v-else></span>
        <b v-if="unit.card.depth_charges" class="counter-back-depth" :title="`深水炸弹：${unit.card.depth_charges}组`">{{ unit.card.depth_charges }}</b>
        <span v-else></span>
      </footer>
    </div>
    <figcaption ref="caption" :style="fittedSize ? { '--ship-name-fit': `${fittedSize}px` } : undefined">{{ displayName }}</figcaption>
  </figure>
</template>
