<script setup lang="ts">
import { computed, onUnmounted, reactive, ref, watch } from 'vue'
import type { AirCombatReport } from '../types'
import { aircraftPictureURL } from '../silhouette-masks'
import ShipSilhouette from './ShipSilhouette.vue'
import { fleetTypeLabel } from '../fleet'

// 动画里的算子只用服务端下发的机型图片（content/misc/image/aircraft/*.png）：
// 战报自带 attacker_pictures / defender_pictures，前端不再按机型名猜剪影。
function formation(models: string[], pictures: string[] | undefined, count: number, ids: string[] = []) {
  const types = models.length ? models : ['F6F']
  const shots = pictures && pictures.length ? pictures : []
  const total = Math.max(1, Math.min(count || types.length, 8))
  return Array.from({ length: total }, (_, index) => {
    const model = types[index % types.length]
    return {
      key: index,
      id: ids[index] || `slot-${index}`,
      model,
      picture: shots.length ? aircraftPictureURL(shots[index % shots.length]) : undefined,
    }
  })
}

function lossCount(losses: number, total: number) {
  if (!losses) return 0
  const size = Math.max(1, Math.min(total || losses, 8))
  return Math.max(1, Math.min(size, Math.round((losses / Math.max(total, losses)) * size)))
}

const props = defineProps<{ report: AirCombatReport; viewerFaction?: 'A' | 'B'; hasNext?: boolean }>()
const emit = defineEmits<{ close: [] }>()
const viewerIsDefender = computed(() => Boolean(props.viewerFaction && props.viewerFaction === props.report.defender_faction && props.viewerFaction !== props.report.attacker_faction))
const viewerIsAttacker = computed(() => Boolean(props.viewerFaction && props.viewerFaction === props.report.attacker_faction && props.viewerFaction !== props.report.defender_faction))
const attackerClaimReport = computed(() => viewerIsAttacker.value && !props.report.lost_contact && props.report.target !== 'intercept' && !props.report.supply_strike)
const attackerLostContact = computed(() => Boolean(props.report.lost_contact && viewerIsAttacker.value))
const sizeLabels = { small: '小编队', medium: '中编队', large: '大编队' } as const
const sizeVisualCounts = { small: 2, medium: 4, large: 8 } as const
const attackerVisualCount = computed(() => props.viewerFaction && !viewerIsAttacker.value
  ? sizeVisualCounts[props.report.attacker_size_band || 'small']
  : props.report.attacker_count)
const defenderVisualCount = computed(() => props.viewerFaction && !viewerIsDefender.value
  ? sizeVisualCounts[props.report.defender_size_band || 'small']
  : props.report.defender_count)
const attackerCountText = computed(() => props.viewerFaction && !viewerIsAttacker.value
  ? sizeLabels[props.report.attacker_size_band || 'small']
  : `${props.report.attacker_count} 个航空算子`)
const defenderCountText = computed(() => props.viewerFaction && !viewerIsDefender.value
  ? sizeLabels[props.report.defender_size_band || 'small']
  : `${props.report.defender_count} 个航空算子`)
// 动画四个阶段：closing 对冲/俯冲 → clash 交火/投弹 → losses 损失 → resolved 结算
const phase = ref<'closing' | 'clash' | 'losses' | 'resolved'>('closing')
const timers: ReturnType<typeof setTimeout>[] = []
// 每个算子当前"打中并下沉"的舰船，用于逐次投弹的视觉反馈
const flashes = reactive<Record<string, number>>({})

function run() {
  timers.forEach(clearTimeout)
  timers.length = 0
  // 同一批命中闪烁不能跨战报串味：组件不一定重建（同一 tick 里换 report 对象时不会卸载），
  // 不清空的话上一份的命中数会挂到这一份的舰船上。
  for (const key of Object.keys(flashes)) delete flashes[key]
  phase.value = 'closing'
  timers.push(setTimeout(() => { phase.value = 'clash' }, 1200))
  timers.push(setTimeout(() => { phase.value = 'losses' }, 2300))
  timers.push(setTimeout(() => { phase.value = 'resolved' }, 3600))
  // 交火阶段后按分配逐条闪红，时序由数据决定。
  // 一次几百架的大空袭分配数可能有几十条，按 140ms 线性排会排到十几秒之后，
  // 早就被"自动翻下一份"关掉了——压缩到 1.25–2.1s 之内，保证每一条命中都看得到。
  props.report.target_allocations?.forEach((allocation, index) => {
    if (!allocation.hits) return
    timers.push(setTimeout(() => {
      flashes[allocation.ship_id] = (flashes[allocation.ship_id] || 0) + allocation.hits
    }, 1250 + Math.min(index * 90, 850)))
  })
}

watch(() => props.report.id, run, { immediate: true })
onUnmounted(() => timers.forEach(clearTimeout))

const targetKind = computed<'ship' | 'group' | 'airfield'>(() => (props.report.target === 'airfield' ? 'airfield' : props.report.target === 'ship' ? 'ship' : 'group'))
const isGround = computed(() => targetKind.value === 'airfield')
const isSupplyStrike = computed(() => isGround.value && Boolean(props.report.supply_strike))
const hasCAP = computed(() => props.report.defender_count > 0 || Boolean(props.report.defender_size_band))
const isInterceptReport = computed(() => props.report.target === 'intercept')
// 有 CAP 的对舰/对地空袭依次播放空战、投弹、撤离追杀；前出拦截只播空战，无 CAP 只播空袭。
const showCAPScene = computed(() => hasCAP.value && (isInterceptReport.value || phase.value === 'closing' || phase.value === 'losses'))
const showStrikeScene = computed(() => !isInterceptReport.value && !showCAPScene.value)
// 没有 CAP 拦截的纯打击：飞机从上往下俯冲，下方是整支舰队（或机场）
const title = computed(() => (isInterceptReport.value ? '空战' : isSupplyStrike.value ? '清滩空袭' : isGround.value ? '对地攻击' : '对舰攻击'))
const subtitle = computed(() => (isInterceptReport.value ? 'AIR COMBAT' : isSupplyStrike.value ? 'BEACH SUPPLY STRIKE' : isGround.value ? 'AIRFIELD STRIKE' : 'ANTI-SHIP STRIKE'))
const maskShipNames = computed(() => !isGround.value && !isInterceptReport.value && Boolean(props.viewerFaction && props.viewerFaction !== props.report.defender_faction))
const targetLabel = computed(() => {
  if (maskShipNames.value) return fleetTypeLabel({ members: props.report.ships || [] }) || '敌方舰队'
  return props.report.target_name || (isGround.value ? '敌方机场' : '敌方舰队')
})
function shipDisplayName(ship: { name: string; type: string }) {
  return maskShipNames.value ? ship.type : ship.name
}
const defenderTitle = computed(() => {
  if (isSupplyStrike.value) return `敌方滩头物资 · ${props.report.defender_faction}`
  if (hasCAP.value) return `CAP 防御 · ${props.report.defender_faction}`
  return isGround.value ? `机场防空 · ${props.report.defender_faction}` : `舰队防空 · ${props.report.defender_faction}`
})

const attacker = computed(() => formation(props.report.attacker_models, props.report.attacker_pictures, attackerVisualCount.value, (props.report.bombers || []).map((bomber) => bomber.attacker)))
const defender = computed(() => formation(props.report.defender_models, props.report.defender_pictures, defenderVisualCount.value))
const attackerDown = computed(() => lossCount(props.report.attacker_losses, attackerVisualCount.value))
const attackerHitIDs = computed(() => new Set((props.report.attacker_hits || []).filter((hit) => hit.outcome === '撤退' || hit.outcome === '损伤' || hit.outcome === '摧毁').map((hit) => hit.attacker)))
const showLosses = computed(() => phase.value === 'losses' || phase.value === 'resolved')
const showResult = computed(() => phase.value === 'resolved')
const phaseLabelBrief = computed(() => {
  if (phase.value === 'resolved') return '交战报告'
  if (isInterceptReport.value) return ({ closing: 'CAP 前出拦截', clash: '双方空战', losses: '空战损失结算' } as const)[phase.value]
  if (!hasCAP.value) return ({ closing: '攻击编队进入', clash: '投弹 — 每个算子攻击分配到的目标', losses: '空袭命中结算' } as const)[phase.value]
  return ({ closing: '攻击编队与 CAP 空战', clash: '攻击编队进入投弹', losses: 'CAP 追击撤离编队' } as const)[phase.value]
})
const phaseLabel = computed(() => {
  if (phase.value === 'resolved') return '交战报告'
  if (isInterceptReport.value) return '空战'
  if (!hasCAP.value) return '空袭'
  return ({ closing: '空战', clash: '空袭', losses: '撤离追杀' } as const)[phase.value]
})
const resultTitle = computed(() => {
  if (attackerLostContact.value) return '攻击编队失联，未传回战果报告'
  return isInterceptReport.value ? '空战结束' : '空袭结束'
})

// —— 对舰：下方舰队里每艘船、飞行中飞机瞄准的目标、以及未受攻击的舰船 ——
const fleetShips = computed(() => {
  const ships = props.report.ships || []
  const allocationByShip = new Map<string, { hits: number; models: string[] }>()
  for (const allocation of props.report.target_allocations || []) {
    const entry = allocationByShip.get(allocation.ship_id) || { hits: 0, models: [] }
    entry.hits += allocation.hits
    if (allocation.model && !entry.models.includes(allocation.model)) entry.models.push(allocation.model)
    allocationByShip.set(allocation.ship_id, entry)
  }
  return ships.map((ship) => {
    const allocation = allocationByShip.get(ship.id)
    return {
      ...ship,
      hits: allocation?.hits || 0,
      attackers: allocation?.models || [],
      attacked: Boolean(allocation),
    }
  })
})
const attackedShipCount = computed(() => fleetShips.value.filter((ship) => ship.attacked).length || props.report.ships_hit || 0)
// 把每架飞机放到它攻击的那艘船正上方：这样动画就是"飞机俯冲到自己分配到的船上"
function bomberLane(index: number) {
  const bomber = (props.report.bombers || [])[index]
  const allocation = props.report.target_allocations?.find((item) => item.attacker === bomber?.attacker)
  const shipIndex = allocation ? fleetShips.value.findIndex((ship) => ship.id === allocation.ship_id) : -1
  const targetShip = shipIndex >= 0 ? fleetShips.value[shipIndex] : undefined
  const total = Math.max(fleetShips.value.length, 1)
  const lane = shipIndex >= 0 ? (shipIndex + 0.5) / total : (index + 0.5) / Math.max(attacker.value.length, 1)
  const target = maskShipNames.value ? targetShip?.type || '敌舰' : allocation?.ship_name || ''
  return { left: `${(6 + lane * 78).toFixed(2)}%`, delay: `${(index * 0.12).toFixed(2)}s`, target }
}
</script>

<template>
  <section class="air-combat-view" :class="[phase, { resolved: showResult, 'no-cap': !hasCAP, strike: showStrikeScene, ground: isGround }]" aria-live="polite">
    <header class="combat-header">
      <div><span class="section-kicker">{{ subtitle }} · {{ report.coord }} · {{ targetLabel }}</span><h1>{{ title }}</h1></div>
      <span class="combat-phase" :data-phase="phase">{{ phaseLabel }}</span>
    </header>

    <div class="combat-stage">
      <div class="combat-side attacker">
        <span>攻击编队 · {{ report.attacker_faction }}</span>
        <strong>{{ report.attacker_models.join(' / ') }}</strong>
        <small>{{ attackerCountText }}</small>
        <small v-if="showStrikeScene && report.bombers?.length" class="strike-count">{{ report.bombers.length }} 个进入攻击</small>
      </div>
      <div class="combat-side defender">
        <span>{{ defenderTitle }}</span>
        <strong>{{ isSupplyStrike ? '不触发己方 CAP 与防空' : hasCAP ? report.defender_models.join(' / ') : (isGround ? '无 CAP，仅机场轻型防空' : report.target_allocations ? `${attackedShipCount} 艘舰被分配攻击` : '无 CAP，仅靠舰队防空') }}</strong>
        <small v-if="isSupplyStrike">{{ report.supply_before ?? 0 }} 点物资 · 每次命中 -1</small>
        <small v-else>{{ hasCAP ? defenderCountText : `舰队 ${fleetShips.length} 艘` }}</small>
      </div>

      <div class="combat-lane" aria-hidden="true"><i v-for="n in 7" :key="n" :style="{ left: (n * 14 - 6) + '%' }"></i></div>

      <!-- 空对空：双方对冲 -->
      <template v-if="showCAPScene">
        <div class="combat-formation formation-left" aria-hidden="true">
          <div v-for="plane in attacker" :key="plane.key" class="plane" :class="{ down: showLosses && plane.key < attackerDown }" :style="{ '--row': ((plane.key % 2) - 0.5) }">
            <img v-if="plane.picture" class="plane-art" :src="plane.picture" :alt="plane.model" />
          </div>
        </div>
        <div class="combat-formation formation-right" aria-hidden="true">
          <div v-for="plane in defender" :key="plane.key" class="plane" :class="{ down: showLosses && plane.key < lossCount(report.defender_losses, defenderVisualCount) }">
            <img v-if="plane.picture" class="plane-art" :src="plane.picture" :alt="plane.model" />
          </div>
        </div>
      </template>

      <!-- 对舰/对地：飞机在上方，目标编队/机场在下方，飞机俯冲到自己分配的目标上 -->
      <template v-if="showStrikeScene">
        <div class="strike-air" aria-hidden="true">
          <div v-for="(plane, index) in attacker" :key="plane.key" class="dive-plane" :class="{ 'lost': attackerHitIDs.has(plane.id), 'show-loss': showLosses }" :style="{ ...bomberLane(index) }">
            <img v-if="plane.picture" class="plane-art" :src="plane.picture" :alt="plane.model" />
            <span v-if="bomberLane(index).target" class="dive-target">{{ bomberLane(index).target }}</span>
          </div>
        </div>

        <div v-if="isGround" class="ground-target" :class="{ 'hit': report.strike_hits }">
          <svg viewBox="0 0 160 70" aria-label="机场">
            <path class="g-runway" d="M8 46h144v12H8z" />
            <path class="g-stripes" d="M22 46v12M48 46v12M74 46v12M100 46v12M126 46v12" />
            <path class="g-tower" d="M104 22h16v24h-16zM108 14h8v8h-8z" />
            <path class="g-hangar" d="M18 30h34v16H18z" />
            <path class="g-hangar" d="M58 34h22v12H58z" />
          </svg>
          <b>{{ targetLabel }}</b>
        </div>

        <div v-else class="fleet-deck" aria-label="被攻击舰队">
          <div v-for="ship in fleetShips" :key="ship.id" class="fleet-ship" :class="{ attacked: ship.hits > 0, target: ship.hits > 0 && phase !== 'resolved' }" :style="{ '--lane': fleetShips.length }">
            <!-- 用和地图兵牌同一套素材画剪影。以前这里套了一层 <svg viewBox>，
                 ShipSilhouette 的蒙版元素在 SVG 命名空间里画不出来，只能退成手绘剪影，
                 看起来和地图上的船牌完全不是一套资源。 -->
            <span class="fleet-ship-art"><ShipSilhouette :type="ship.type" :name="shipDisplayName(ship)" :picture="ship.picture" /></span>
            <b>{{ shipDisplayName(ship) }}</b>
            <small v-if="ship.hits > 0" :key="flashes[ship.id] || 0">{{ ship.attackers.join('/') }} {{ attackerClaimReport ? '申报命中' : '命中' }} {{ ship.hits }}</small>
            <small v-else>未受攻击</small>
            <span v-for="hit in ship.hits" :key="'h' + hit" class="hit-flash" :style="{ animationDelay: (hit * 0.14) + 's' }"></span>
          </div>
          <p v-if="!fleetShips.length" class="fleet-empty">舰队情报不足，未返回舰船清单</p>
        </div>
      </template>

      <div class="combat-contact" aria-hidden="true"><i></i><i></i><i></i><b>VS</b></div>
      <div class="combat-scan" aria-hidden="true"></div>

      <div v-if="showLosses" class="combat-loss-pops">
        <span class="loss attacker-loss">{{ viewerIsDefender ? `击落来袭 ${report.attacker_losses}` : `攻击方 -${report.attacker_losses}` }}</span>
        <span v-if="report.aa_hits" class="loss aa-loss">防空命中 {{ report.aa_hits }}</span>
        <span v-if="!isInterceptReport && report.strike_hits" class="loss strike-loss">{{ attackerClaimReport ? '飞行员申报命中' : '投弹命中' }} {{ report.strike_hits }}</span>
        <span v-else-if="!isInterceptReport && report.bomb_attempts === 0" class="loss aa-loss">未投弹</span>
        <span v-else-if="report.bomb_attempts" class="loss strike-loss">投弹 {{ report.bomb_attempts }} 发 · 0 命中</span>
        <span v-if="hasCAP" class="loss defender-loss">{{ viewerIsAttacker ? `击落 CAP ${report.defender_losses}` : `CAP -${report.defender_losses}` }}</span>
      </div>
    </div>

    <div v-if="!showResult" class="combat-waiting">
      <span class="combat-loader"></span>
      <div>
        <strong>{{ phaseLabelBrief }}</strong>
        <small>{{ isGround ? '攻击机俯冲机场，逐点独立判定对地命中' : hasCAP ? '攻击机、护航战斗机与 CAP 按服务端判定的结果展开' : '攻击机按分配俯冲目标舰船，逐点独立判定对舰命中' }}</small>
      </div>
    </div>

    <section v-else class="combat-result">
      <span class="section-kicker">COMBAT REPORT</span>
      <h2>{{ resultTitle }}</h2>
      <p>{{ report.summary }}</p>
      <div class="combat-result-grid">
        <div><span>{{ viewerIsDefender ? '击落来袭' : '攻击方损失' }}</span><strong>{{ report.attacker_losses }}</strong></div>
        <div v-if="hasCAP"><span>{{ viewerIsAttacker ? '击落 CAP' : 'CAP 损失' }}</span><strong>{{ report.defender_losses }}</strong></div>
        <div v-if="report.aa_hits"><span>防空命中</span><strong>{{ report.aa_hits }}</strong></div>
        <div v-if="!isInterceptReport && !attackerLostContact"><span>{{ attackerClaimReport ? '飞行员申报命中' : '投弹命中' }}</span><strong>{{ report.strike_hits }}</strong></div>
        <div v-if="attackerLostContact"><span>战果报告</span><strong>未传回</strong></div>
        <div v-else-if="attackerClaimReport"><span>命中来源</span><strong>飞行员申报</strong></div>
        <div v-if="!hasCAP && !isGround && !attackerClaimReport && !attackerLostContact"><span>受损舰船</span><strong>{{ report.ships_hit ?? 0 }}</strong></div>
        <div v-if="isSupplyStrike"><span>摧毁物资</span><strong>{{ report.supply_losses || 0 }}</strong></div>
        <div v-if="isSupplyStrike"><span>剩余物资</span><strong>{{ report.supply_before ?? 0 }} → {{ report.supply_after ?? 0 }}</strong></div>
        <div v-if="isGround && !isSupplyStrike && !attackerClaimReport && !attackerLostContact && report.supply_losses"><span>摧毁物资</span><strong>{{ report.supply_losses }}</strong></div>
        <div v-if="isGround && !isSupplyStrike && !attackerClaimReport && !attackerLostContact && report.supply_losses"><span>剩余物资</span><strong>{{ report.supply_before ?? 0 }} → {{ report.supply_after ?? 0 }}</strong></div>
        <div v-if="isGround && !isSupplyStrike && !attackerClaimReport && !attackerLostContact"><span>落跑道</span><strong>{{ report.airfield_runway_hits || 0 }}</strong></div>
        <div v-if="isGround && !isSupplyStrike && !attackerClaimReport && !attackerLostContact && report.airfield_coastal"><span>岸炮压制</span><strong>{{ report.airfield_coastal }}</strong></div>
        <div v-if="isGround && !isSupplyStrike && !attackerClaimReport && !attackerLostContact && report.airfield_heavy_aa"><span>重防空损毁</span><strong>{{ report.airfield_heavy_aa }}</strong></div>
        <div v-if="isGround && !isSupplyStrike && !attackerClaimReport && !attackerLostContact && report.airfield_light_aa"><span>轻防空损毁</span><strong>{{ report.airfield_light_aa }}</strong></div>
        <div v-if="isGround && !isSupplyStrike && !attackerClaimReport && !attackerLostContact && (report.airfield_runways_before || 0) > 0" class="runway-loss">
          <span>跑道</span>
          <strong>{{ report.airfield_runways_before ?? '—' }} → {{ report.airfield_runways_after ?? '—' }}</strong>
          <div class="runway-stripes">
            <i v-for="n in (report.airfield_runways_before || 0)" :key="n" :class="{ lost: n > (report.airfield_runways_after || 0) }"></i>
          </div>
        </div>
        <div v-if="isGround && !isSupplyStrike && !attackerLostContact && report.ground_losses"><span>{{ viewerIsAttacker ? '击毁地面机' : '地面飞机损失' }}</span><strong>{{ report.ground_losses }}</strong></div>
      </div>
      <!-- 播完停在结算结果，不自动关：玩家自己决定什么时候回地图。
           后面还排着战报时按钮改成"下一份"，点一下接着播，最后一份才真正回地图。 -->
      <button class="apply-button" @click="emit('close')">{{ hasNext ? '查看下一份战报' : '返回大地图' }}</button>
    </section>
  </section>
</template>

<style scoped>
.air-combat-view{position:relative;display:flex;flex-direction:column;width:100%;height:100%;min-height:0;padding:12px 26px;overflow:hidden;background:#09171c;color:#dce7e3}
.combat-header{display:flex;align-items:flex-start;justify-content:space-between;flex:none;border-bottom:1px solid #30474f;padding-bottom:8px}
.combat-header .section-kicker{font-size:8px;letter-spacing:1.6px}
.combat-header h1{margin:3px 0 0;font-size:18px;line-height:1.2;letter-spacing:1px}
.combat-phase{padding:3px 8px;border:1px solid #8b774d;color:var(--gold);font-size:9px}
.combat-phase[data-phase="clash"]{border-color:#c06a55;color:#f0a08a;animation:phase-pulse 1s ease-in-out infinite}
.combat-phase[data-phase="losses"],.combat-phase[data-phase="resolved"]{border-color:#7ea18c;color:#a8dcc0}
/* 舞台占头部和下方内容之外的剩余高度，不设下限：面板整体不滚动，战报再长也只是舞台让位，
   下面的"返回大地图"按钮不会被挤出面板裁掉。 */
.combat-stage{position:relative;flex:1 1 auto;min-height:0;overflow:hidden}
.combat-stage:before{content:'';position:absolute;inset:0;background-image:linear-gradient(#27414a33 1px,transparent 1px),linear-gradient(90deg,#27414a33 1px,transparent 1px);background-size:48px 48px}
.combat-side{position:absolute;top:6px;z-index:3;display:flex;flex-direction:column;gap:3px}
.strike .combat-side.attacker{max-width:25%}
.combat-side.attacker{left:0}
.combat-side.defender{right:0;text-align:right}
.combat-side span{color:#7f9da3;font-size:9px;letter-spacing:1px}
.combat-side strong{color:#d8e5e1;font-size:12px}
.combat-side small{color:#718e94;font-size:9px}
.combat-lane{position:absolute;left:14%;right:14%;top:44%;height:1px;background:linear-gradient(90deg,transparent,#3d5f66 25%,#3d5f66 75%,transparent)}
.combat-lane i{position:absolute;top:-4px;width:1px;height:9px;background:#3d5f66}

/* 空对空对冲。最多 4 行、超过 4 架排到第二列：战报页的舞台只有 250–320px 高，
   单列排 8 架会把下面几架挤出舞台；水平上让开顶部的编队信息。 */
.combat-formation{position:absolute;top:50%;z-index:2;display:grid;grid-template-rows:repeat(4,auto);grid-auto-flow:column;grid-auto-columns:64px;justify-content:start;gap:10px 14px;transition:transform 1s cubic-bezier(.2,.8,.3,1),filter .4s}
.combat-formation .plane{display:grid;place-items:center}
.combat-formation svg{width:64px;height:46px;fill:#83bed0;filter:drop-shadow(0 0 10px #65bad055)}
.formation-left{left:16%;transform:translateY(-50%)}
.formation-right{right:16%;transform:translateY(-50%)}
.combat-formation img{width:64px;height:46px;object-fit:contain;filter:drop-shadow(0 0 10px #65bad055)}
.formation-left img{transform:rotate(90deg)}
.formation-right img{transform:rotate(-90deg)}
.formation-left svg{transform:rotate(90deg)}
.formation-right svg{transform:rotate(-90deg);fill:#d7bb7b}
.closing .formation-left{transform:translate(calc(50% + 10px), -50%)}
.closing .formation-right{transform:translate(calc(-50% - 10px), -50%)}
.clash .formation-left{transform:translate(calc(50% + 120px), -50%)}
.clash .formation-right{transform:translate(calc(-50% - 120px), -50%)}
.losses .formation-left,.resolved .formation-left,.losses .formation-right,.resolved .formation-right{transform:translateY(-50%)}
.losses .plane.down,.resolved .plane.down{animation:plane-down 1.1s ease-in forwards}

/* 空对舰 / 空对地：飞机在上，目标在下方，俯冲对准分配到的船 */
.strike-air{position:absolute;left:4%;right:4%;top:72px;bottom:42%;z-index:2}
.strike-count{color:#c9b98a}
.dive-plane{position:absolute;top:0;display:flex;flex-direction:column;align-items:center;gap:2px;margin-left:-34px;transition:transform 1.1s cubic-bezier(.3,.7,.3,1)}
.dive-plane svg{width:58px;height:42px;fill:#9ed6e8;filter:drop-shadow(0 0 10px #65bad066);transform:rotate(180deg)}
.dive-plane img{width:58px;height:42px;object-fit:contain;filter:drop-shadow(0 0 10px #65bad066);transform:rotate(180deg)}
.dive-plane .dive-target{color:#8fb7c4;font:9px var(--font-sans),sans-serif;white-space:nowrap}
.closing .dive-plane{transform:translateY(0)}
.clash .dive-plane{animation:dive-bomb 1.3s ease-in forwards;animation-delay:var(--delay)}
.losses .dive-plane,.resolved .dive-plane{transform:translateY(20px);opacity:.85}
.dive-plane.lost.show-loss{opacity:0;transition:opacity .6s}
.dive-plane.lost.show-loss svg,.dive-plane.lost.show-loss img{animation:plane-down 1.1s ease-in forwards}

.fleet-deck{position:absolute;left:2%;right:2%;bottom:44px;z-index:2;display:flex;align-items:flex-end;justify-content:space-around;gap:4px;padding:10px 6px 6px;border-top:1px solid #2f4a52;background:linear-gradient(#0d2026cc,#0b1b20ee)}
.fleet-ship{position:relative;display:flex;flex:1 1 0;min-width:0;flex-direction:column;align-items:center;gap:1px;opacity:.82;transition:transform .4s,opacity .4s}
.fleet-ship-art{display:block;width:100%;max-width:92px;height:26px;color:#6f8c95}
.fleet-ship-art svg{width:100%;height:100%}
.fleet-ship b{overflow:hidden;max-width:100%;color:#a9c1c5;font:10px var(--font-sans),sans-serif;text-overflow:ellipsis;white-space:nowrap}
.fleet-ship small{color:#62787c;font-size:8px}
.fleet-ship.attacked{opacity:1}
.fleet-ship.attacked .fleet-ship-art{color:#c98f6a}
.fleet-ship.attacked small{color:#e8b48e}
.fleet-ship.target{transform:translateY(-4px)}
.fleet-ship.target:before{content:'';position:absolute;inset:-4px -2px 18px;border:1px dashed #d7bb7b88;animation:target-lock 1.2s ease-out infinite}

.hit-flash{position:absolute;left:50%;top:18%;width:38px;height:38px;margin-left:-19px;border-radius:50%;background:radial-gradient(circle,#fff3c4,#ff9a3c 45%,transparent 70%);opacity:0;animation:hit-burst .7s ease-out forwards}
.fleet-empty{color:#7d989c;font-size:10px}
.ground-target{position:absolute;left:20%;right:20%;bottom:48px;z-index:2;display:flex;flex-direction:column;align-items:center;gap:4px}
.ground-target svg{width:100%;max-width:320px;height:auto;filter:drop-shadow(0 0 10px #d7bb7b33)}
.g-runway{fill:#b9aa7f}.g-stripes{stroke:#d7bb7b;stroke-width:1.2;opacity:.5}.g-tower{fill:#c9b98a}.g-hangar{fill:#8f8560}
.ground-target b{color:#c9b98a;font:10px var(--font-sans),sans-serif}
.clash .ground-target{animation:hit-burst .7s ease-out}

.combat-contact{position:absolute;left:50%;top:44%;z-index:3;width:90px;height:90px;transform:translate(-50%,-50%);opacity:0;transition:opacity .3s}
.closing .combat-contact,.clash .combat-contact{opacity:1}
.strike .combat-contact{display:none}
.combat-contact b{position:absolute;inset:0;display:grid;place-items:center;color:#e5cf91;font:600 24px 'Rajdhani',sans-serif}
.combat-contact i{position:absolute;left:50%;top:50%;width:6px;height:6px;border-radius:50%;background:#f2d792;animation:contact-flash 1.2s ease-out infinite}
.combat-contact i:nth-child(2){animation-delay:.35s}
.combat-contact i:nth-child(3){animation-delay:.7s}
.combat-scan{position:absolute;left:50%;top:50%;width:220px;height:220px;transform:translate(-50%,-50%);border:1px solid #d7bb7b33;border-radius:50%;animation:scan-pulse 2.4s ease-out infinite}
.clash .combat-scan{border-color:#f0a08a66}

.combat-loss-pops{position:absolute;left:0;right:0;top:72px;z-index:4;display:flex;justify-content:center;gap:10px;pointer-events:none}
.strike .combat-loss-pops{top:auto;bottom:8px}
.combat-loss-pops .loss{padding:4px 10px;border:1px solid #a8615a;background:#2c1a1acc;color:#f2b0a2;font:600 12px 'Rajdhani',var(--font-sans),sans-serif;letter-spacing:1px;animation:loss-pop .5s cubic-bezier(.2,1.4,.4,1) both}
.combat-loss-pops .aa-loss{border-color:#9a8a4f;background:#2c2818cc;color:#e6d394}
.combat-loss-pops .strike-loss{border-color:#8a5a4a;background:#2c1d18cc;color:#f0bfa0}
.combat-loss-pops .defender-loss{border-color:#5a7fa1;background:#18222ccc;color:#a8c8e6;animation-delay:.12s}
.combat-waiting{display:flex;align-items:center;gap:10px;margin-top:6px;padding:7px 12px;border:1px solid #30474f;color:#c9d8d4}
.combat-waiting>div{display:flex;flex-direction:column;gap:3px}
.combat-waiting strong{font-size:11px}
.combat-waiting small{color:#7d989c;font-size:9px}
.combat-loader{width:16px;height:16px;flex:none;border:2px solid #3d5f66;border-top-color:#d7bb7b;border-radius:50%;animation:spin 1s linear infinite}
.combat-result{display:flex;flex:none;flex-direction:column;gap:6px;margin-top:6px}
.combat-result .section-kicker{font-size:8px;letter-spacing:1.6px}
.combat-result h2{margin:0;font-size:15px;line-height:1.3;color:#e4cf91}
.combat-result p{margin:0;color:#a9bcba;font-size:10px;line-height:1.5}
.combat-result-grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(112px,1fr));gap:6px}
.combat-result-grid>div{display:flex;flex-direction:column;gap:2px;padding:4px 8px;border:1px solid #30474f;background:#0f2228}
.runway-loss .runway-stripes{display:flex;gap:3px;margin-top:4px}
.runway-loss .runway-stripes i{display:block;width:18px;height:4px;background:#d7bb7b}
.runway-loss .runway-stripes i.lost{background:#8a5b4f;position:relative}
.runway-loss .runway-stripes i.lost:after{content:'';position:absolute;left:0;right:0;top:1px;height:1px;background:#2a1612;transform:rotate(-12deg)}
.combat-result-grid span{color:#7d989c;font-size:8px}
.combat-result-grid strong{color:#e6dcc4;font:600 18px/1.2 'Rajdhani',var(--font-sans),sans-serif}
.combat-result .apply-button{align-self:flex-start;margin-top:2px}
@keyframes spin{to{transform:rotate(360deg)}}
@keyframes scan-pulse{0%{opacity:.8;transform:translate(-50%,-50%) scale(.4)}100%{opacity:0;transform:translate(-50%,-50%) scale(1.5)}}
@keyframes contact-flash{0%{filter:brightness(3);opacity:1}100%{filter:brightness(1);opacity:.2}}
@keyframes plane-down{0%{opacity:1}100%{opacity:0;transform:translateY(120px) rotate(140deg) scale(.7)}}
@keyframes dive-bomb{0%{transform:translateY(0) scale(1)}70%{transform:translateY(calc(100% + 220px)) scale(.55)}100%{transform:translateY(calc(100% + 250px)) scale(.35);opacity:0}}
@keyframes target-lock{0%{opacity:.9;transform:scale(.94)}100%{opacity:0;transform:scale(1.12)}}
@keyframes hit-burst{0%{opacity:1;transform:scale(.4)}60%{opacity:.9;transform:scale(1.1)}100%{opacity:0;transform:scale(1.35)}}
@keyframes loss-pop{0%{opacity:0;transform:translateY(14px) scale(.9)}100%{opacity:1;transform:translateY(0) scale(1)}}
@keyframes phase-pulse{0%,100%{opacity:1}50%{opacity:.55}}
</style>
