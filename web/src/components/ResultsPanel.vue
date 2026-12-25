<script setup lang="ts">
import { computed } from 'vue'
import type { GameView } from '../types'
import ShipCounter from './ShipCounter.vue'
import { shipHitRecordLabels } from '../shipDamage'

const props = defineProps<{ state: GameView }>()

// 沉船下方的被命中标注：鱼雷 / 炸弹 / 炮弹（带口径明细），和游戏内舰卡同一套文案。
// 这里一项一个小标签，炮弹的口径明细也拆开（“炮弹×12”“16″×8”“5″×14”各占一项）：
// 一行只放得下四艘船，格子很窄，连成一句话折行会剩下孤零零的“· 5″×30）”。
// 舰卡那套文案里炮弹是“炮弹×12（16″×8 · 5″×14）”，左括号这里当成又一项的分隔。
const hitLabels = (ship: { torpedo_hits?: number; bomb_hits?: number; shell_hits?: number; shell_hits_by_caliber?: Record<string, number> }) =>
  shipHitRecordLabels(ship).flatMap((item) => item.replace(/[（）]/g, (mark) => (mark === '（' ? ' · ' : '')).split(' · '))

const sides = computed(() => {
  const own = props.state.you.faction
  const other = own === 'A' ? 'B' : 'A'
  const order = [own, other]
  return order.map((faction, index) => {
    const ledger = props.state.losses?.[faction] || {}
    const ships = ledger.ships || []
    const crippled = ledger.crippled || []
    const aircraft = ledger.aircraft || []
    return {
      faction,
      title: faction === 'A' ? '美军' : '日军',
      subtitle: faction === own ? (index === 0 ? '我方' : '') : '敌方',
      own: faction === own,
      ships,
      crippled,
      aircraft,
      aircraftTotal: ledger.aircraft_total || aircraft.reduce((sum, item) => sum + item.count, 0),
      claimedAircraft: ledger.claimed_aircraft || 0,
      opponentClaimed: ledger.opponent_claimed_aircraft || 0,
      aircraftByCause: ledger.aircraft_by_cause || {},
    }
  })
})

const verdict = computed(() => props.state.outcome)
function formatVP(value: number | undefined): string {
  const score = Number(value ?? 0)
  return Number.isInteger(score) ? String(score) : score.toFixed(2).replace(/0+$/, '').replace(/\.$/, '')
}
const verdictTitle = computed(() => {
  const outcome = props.state.outcome
  if (!outcome) return ''
  const faction = outcome.winner === 'A' ? '美军' : outcome.winner === 'B' ? '日军' : ''
  if (outcome.level === 'draw') return '平分秋色'
  if (outcome.level === 'tactical') return `${faction} · 战术胜利`
  if (outcome.level === 'strategic') return `${faction} · 战略胜利`
  return outcome.winner ? `${faction}获胜` : '平局'
})
</script>

<template>
  <section class="workspace-page results-page">
    <span class="section-kicker">AFTER ACTION</span>
    <h1>损失情况</h1>
    <p class="results-note">
      击沉的舰船按舰种排列，下方标注沉没回合与沉没前被鱼雷、炸弹命中的次数。飞机按机型统计，含空战被击落、随舰沉没、机库被炸和燃油耗尽。
    </p>

    <div v-if="verdict" class="results-verdict">
      <strong>对局结束 · {{ verdictTitle }}</strong>
      <span>{{ verdict.reason }}</span>
      <span class="results-final-score">最终 VP：美军 {{ formatVP(verdict.scores.A) }} · 日军 {{ formatVP(verdict.scores.B) }}</span>
      <span v-if="verdict.winner">胜方：{{ verdict.winner === 'A' ? '美军' : '日军' }}</span>
    </div>

    <div class="results-grid">
      <article v-for="side in sides" :key="side.faction" class="results-column" :class="`results-${side.faction.toLowerCase()}`">
        <header>
          <h2>{{ side.title }}<small v-if="side.own">我方</small><small v-else>敌方</small></h2>
          <div class="results-tally">
            <span>沉没 <b>{{ side.ships.length }}</b> 艘</span>
            <span v-if="!side.own && !verdict">击落敌机 <b>{{ side.aircraftTotal }}</b> 个算子</span>
            <span v-else>损失 <b>{{ side.aircraftTotal }}</b> 个算子</span>
          </div>
        </header>

        <section class="results-block">
          <h3>沉没舰船</h3>
          <p v-if="!side.ships.length" class="results-empty">无</p>
          <div v-else class="lost-ship-grid">
            <div v-for="ship in side.ships" :key="ship.id || ship.name" class="lost-ship">
              <ShipCounter
                :unit="{
                  id: ship.id || ship.name,
                  definition_id: ship.type.toLowerCase(),
                  fleet_id: '',
                  fleet_name: ship.fleet || '',
                  name: ship.name,
                  type: ship.type,
                  faction: side.faction as 'A' | 'B',
                  coord: '—',
                  heading: 'NE',
                  strength: 0,
                  max_strength: 0,
                  moved: false,
                  card: ship.card || {
                    gunnery: 0, damage_control: 0, main_gun_count: 0, main_gun_caliber: 0,
                    heavy_aa: 0, light_aa: 0, surface_radar: false, air_radar: false,
                    speed_class: 'normal', torpedo_salvos: 0, aircraft: 0, hangar_capacity: 0,
                    deck_capacity: 0, elevator_count: 0, depth_charges: 0, cargo: 0, armored_carrier: false,
                  },
                  damage: {},
                }"
                :mask-name="!side.own && !verdict"
              />
              <span class="lost-turn">T{{ ship.turn }} · 沉没</span>
              <span v-if="hitLabels(ship).length" class="lost-hits"><span v-for="item in hitLabels(ship)" :key="item" class="lost-hit">{{ item }}</span></span>
            </div>
          </div>
        </section>

        <section class="results-block">
          <h3>瘫痪航母</h3>
          <!-- 瘫痪是"还能浮着但打不了了"：甲板摧毁、结构损失超过 80%、失去动力，
               战果分按机库容量的一半计，只记一次。 -->
          <p v-if="!side.crippled.length" class="results-empty">无</p>
          <ul v-else class="lost-air-list">
            <li v-for="ship in side.crippled" :key="ship.id || ship.name">
              <span class="lost-air-model">{{ !side.own && !verdict ? ship.type : ship.name }}</span>
              <span class="lost-air-count">T{{ ship.turn }} · {{ ship.reason }}</span>
            </li>
          </ul>
        </section>

        <section class="results-block">
          <h3>{{ !side.own && !verdict ? '击落敌机' : '损失飞机' }}</h3>
          <p v-if="!side.own && !verdict" class="results-empty">
            <template v-if="side.aircraftTotal > 0">我方击落 {{ side.aircraftTotal }} 个航空算子。</template>
            <template v-else>暂无击落记录。</template>
          </p>
          <template v-else>
            <p v-if="!side.own && verdict" class="results-empty">对局中我方声称击落 {{ side.claimedAircraft }} 个算子 · 我方空战与防空实际击落 {{ side.aircraftByCause.air || 0 }} 个算子 · 敌方另有地面被毁 {{ side.aircraftByCause.ground || 0 }}、随舰损失 {{ side.aircraftByCause.sunk || 0 }}、缺油与事故 {{ side.aircraftByCause.other || 0 }} 个算子（合计 {{ side.aircraftTotal }}）</p>
            <p v-if="side.own && (side.opponentClaimed > 0 || side.aircraftTotal > 0)" class="results-empty">敌方战报称击落我方 {{ side.opponentClaimed }} 个算子 · 我方实际损失 {{ side.aircraftTotal }} 个（空战与防空 {{ side.aircraftByCause.air || 0 }}、地面被毁 {{ side.aircraftByCause.ground || 0 }}、随舰损失 {{ side.aircraftByCause.sunk || 0 }}、缺油与事故 {{ side.aircraftByCause.other || 0 }}）</p>
            <p v-if="!side.aircraft.length" class="results-empty">无</p>
            <ul v-else class="lost-air-list">
              <li v-for="plane in side.aircraft" :key="plane.model + plane.kind">
                <span class="lost-air-model">{{ plane.model }}</span>
                <span class="lost-air-count">×{{ plane.count }}</span>
              </li>
            </ul>
          </template>
        </section>
      </article>
    </div>
  </section>
</template>
