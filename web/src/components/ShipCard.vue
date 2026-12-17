<script setup lang="ts">
import { computed } from 'vue'
import type { Unit } from '../types'
import ShipSilhouette from './ShipSilhouette.vue'
import { label } from '../display'
import { shipDamageBadges, shipDamageDetailLabels } from '../shipDamage'
import { cycleKnots, formatNumber, speedKnots } from '../format'

const props = defineProps<{ unit: Unit }>()
// 兵牌、详情卡、敌军损伤清单共用同一套损伤标记，避免"图标上看得见、点开卡片反而没有"。
const badgeList = computed(() => shipDamageBadges(props.unit))
// 雷达一栏写的是装备，不是状态；损坏以后必须在这里标出来，否则"雷达 对海/对空"看起来跟完好一样。
// 具体坏的是火控还是搜索写在"当前损伤"里，这里只负责让这一栏不再是正常色。
const radarParts = computed(() => {
  const damage = props.unit.damage
  const parts: { label: string; title: string; down: boolean }[] = []
  if (props.unit.card.surface_radar) {
    const fireControl = Boolean(damage?.fire_control_radar_disabled)
    const search = Boolean(damage?.surface_radar_disabled)
    const reasons = [fireControl ? '火控雷达损坏' : '', search ? '对海搜索雷达损坏' : ''].filter(Boolean)
    parts.push({
      label: '对海',
      title: reasons.length ? reasons.join('、') : '对海雷达可用',
      down: reasons.length > 0,
    })
  }
  if (props.unit.card.air_radar) {
    parts.push({
      label: '对空',
      title: damage?.air_radar_disabled ? '对空搜索雷达损坏' : '对空雷达可用',
      down: Boolean(damage?.air_radar_disabled),
    })
  }
  return parts
})
const isCarrier = computed(() => ['CV', 'CVL', 'CVE'].includes(props.unit.type))
const healthPercent = computed(() => Math.max(0, Math.min(100, props.unit.strength / props.unit.max_strength * 100)))

// 角色卡也写清"多少节"：四档（快速/常速/慢速/极慢）看着直观，但换算不出航程和追击差。
const speedKnotsValue = computed(() => (props.unit.card.move_cycle?.length ? cycleKnots(props.unit.card.move_cycle) : speedKnots(props.unit.card.speed_class)))
// 配了 move_cycle 的船按周期算出来的节数才是真速度，四档只是档位；
// 两个都写会变成"慢速 · 约19节"这种自相矛盾的组合，所以有周期时只说节数。
const speedLabel = computed(() => {
  if (props.unit.card.move_cycle?.length) return '约' + speedKnotsValue.value + '节'
  const name = label('speed_class', props.unit.card.speed_class)
  return name + ' · 约' + speedKnotsValue.value + '节'
})
const damageLabels = computed(() => shipDamageDetailLabels(props.unit))
// 被命中记录只统计真正打到船上的次数：鱼雷、航空炸弹、炮弹（含岸炮）。己方和观战能看到，敌舰由服务端清零。
const hitRecord = computed(() => {
  const items: string[] = []
  if (props.unit.torpedo_hits) items.push(`鱼雷×${props.unit.torpedo_hits}`)
  if (props.unit.bomb_hits) items.push(`炸弹×${props.unit.bomb_hits}`)
  if (props.unit.shell_hits) items.push(`炮弹×${props.unit.shell_hits}`)
  return items
})
const maskedDamageLabel = computed(() => {
  switch (props.unit.observed_damage) {
    case 'crippled':
      return '丧失战力'
    case 'heavy':
      return '重创'
    case 'light':
      return '轻伤'
    default:
      return '完好'
  }
})

function number(value: number) {
  return Number.isInteger(value) ? String(value) : formatNumber(value)
}
</script>

<template>
  <article class="ship-card" :data-definition-id="unit.definition_id">
    <header class="ship-card-head">
      <div><span class="section-kicker">SHIP CHARACTER CARD</span><h3>{{ unit.name }}</h3></div>
      <span class="ship-class">{{ unit.type }}</span>
    </header>

    <div class="ship-identity">
      <ShipSilhouette class="ship-silhouette" :picture="unit.card?.picture" />
      <div class="ship-vitals">
        <template v-if="unit.damage_masked">
          <span>外部目视战损</span>
          <strong>{{ maskedDamageLabel }}</strong>
          <small class="masked-note">内部结构值与损管未知</small>
        </template>
        <template v-else>
          <span>结构生命值</span>
          <strong>{{ unit.strength }}<small> / {{ unit.max_strength }}</small></strong>
          <div class="ship-health"><i :style="{ width: `${healthPercent}%` }"></i></div>
        </template>
        <code>{{ unit.coord }} · {{ speedLabel }}</code>
        <div v-if="badgeList.length" class="damage-badges">
          <span v-for="badge in badgeList" :key="badge.label" class="damage-badge" :class="badge.kind">{{ badge.label }}</span>
        </div>
      </div>
    </div>

    <dl class="ship-stats">
      <div title="主炮门数决定开火次数（BB/BC ×1、CA ×1.25、CL ×1.75、DD ×2.25），口径÷5 决定命中后的伤害结算次数"><dt>主炮交战值</dt><dd>{{ unit.card.main_gun_count ? `${unit.card.main_gun_count}-${number(unit.card.main_gun_caliber)}″` : (unit.card.gunnery || 0) }}</dd></div>
      <div><dt>损管能力</dt><dd>{{ unit.damage_masked ? '未知' : `DCT ≤ ${unit.card.damage_control}` }}</dd></div>
      <div><dt>重型防空</dt><dd>{{ number(unit.card.heavy_aa) }}</dd></div>
      <div><dt>轻型防空</dt><dd>{{ number(unit.card.light_aa) }}</dd></div>
      <div><dt>雷达</dt><dd><template v-if="radarParts.length"><span v-for="(part, index) in radarParts" :key="part.label" class="radar-part" :class="{ down: part.down }" :title="part.title">{{ part.label }}<template v-if="index < radarParts.length - 1"> / </template></span></template><template v-else>无</template></dd></div>
      <div v-if="unit.card.hangar_capacity"><dt>{{ isCarrier ? '舰载机 / 机库' : '水机 / 机库' }}</dt><dd>{{ unit.card.aircraft }} / {{ unit.card.hangar_capacity }}</dd></div>
      <div v-if="unit.card.torpedo_salvos"><dt>鱼雷齐射</dt><dd>{{ unit.card.torpedo_salvos }} 轮</dd></div>
      <div v-if="unit.card.depth_charges"><dt>深水炸弹</dt><dd>{{ unit.card.depth_charges }} 组</dd></div>
      <div v-if="unit.type === 'TRS' || unit.card.cargo"><dt>货物</dt><dd>{{ unit.card.cargo }}</dd></div>
    </dl>

    <section v-if="damageLabels.length" class="ship-damage-report"><strong>当前损伤</strong><div><span v-for="label in damageLabels" :key="label">{{ label }}</span></div></section>
    <section v-if="hitRecord.length" class="ship-damage-report ship-hit-record"><strong>被命中</strong><div><span v-for="item in hitRecord" :key="item">{{ item }}</span></div></section>

    <div v-if="isCarrier" class="carrier-systems">
      <span>航空作业</span>
      <div><b>甲板容量</b><strong>{{ unit.card.deck_capacity }}</strong></div>
      <div><b>升降机</b><strong>{{ unit.card.elevator_count }}</strong></div>
      <div><b>装甲航母</b><strong>{{ unit.card.armored_carrier ? '是' : '否' }}</strong></div>
    </div>
    <p v-if="unit.card.historical_loss" class="ship-history">历史沉没：{{ unit.card.historical_loss }}</p>
    <footer><span>沙盒通用舰型 · 测试参数</span><code>{{ unit.definition_id }}</code></footer>
  </article>
</template>
