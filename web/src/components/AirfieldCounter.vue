<script setup lang="ts">
import { computed } from 'vue'
import type { GroundAirStatus } from '../types'
import { formatNumber } from '../format'
import { airfieldPictureURL, airfieldTypeHint, airfieldTypeLabel, coastalGunHint, formatCoastalGuns } from '../airfields'

const props = defineProps<{
  airfield: GroundAirStatus
  /** 看这张牌的阵营；观战没有观察方，机场所属方的存货按友军色画 */
  viewer?: 'A' | 'B'
  /** 剧本指定的锚地：接收运输物资，并为停船舰队和油轮补给燃料。 */
  supplyBase?: boolean
}>()
const typeLabel = computed(() => airfieldTypeLabel(props.airfield.type))
const isSeaplane = computed(() => props.airfield.type === 'seaplane')
// 0 跑道的普通机场是个空机场：不能起降，只作为运输船投送的基地，牌面上画成空的跑道位。
const isEmpty = computed(() => !isSeaplane.value && (props.airfield.max_runways ?? props.airfield.runways) === 0)
const emptyTitle = '没有跑道的空机场：不能起降飞机，也不会修复；可作为运输船投送与燃料补给基地，囤的物资会被炮击和空袭摧毁'
// 牌上有两个物资数字：友军的蓝色、敌军的红色。
// supplies 是机场所属方的存货，enemy_supplies 是对方卸上来的货；谁是友军由观察方决定。
const ownSide = computed(() => !props.viewer || props.airfield.faction === props.viewer)
const friendlySupplies = computed(() => (ownSide.value ? props.airfield.supplies || 0 : props.airfield.enemy_supplies || 0))
const enemySupplies = computed(() => (ownSide.value ? props.airfield.enemy_supplies || 0 : props.airfield.supplies || 0))
const friendlyTitle = computed(() =>
  ownSide.value
    ? `基地现存 ${friendlySupplies.value} 点物资：会被敌方炮击或空袭摧毁`
    : `我方已卸下 ${friendlySupplies.value} 点滩头物资：敌方清滩会将其摧毁`,
)
const enemyTitle = computed(() =>
  ownSide.value
    ? `敌方已卸下 ${enemySupplies.value} 点滩头物资：维修停摆，岸轰或清滩空袭清空后才恢复维修`
    : `敌方基地现存 ${enemySupplies.value} 点物资：炮击或空袭可将其摧毁`,
)
</script>

<template>
  <figure class="airfield-counter" :data-faction="airfield.faction" :data-airfield-id="airfield.unit_id" :aria-label="`${airfield.name}机场算子`">
    <header class="af-top">
      <strong v-if="isSeaplane" class="af-seaplane" title="水上飞机基地没有跑道，飞机直接在泊地起降">水机</strong>
      <strong v-else-if="isEmpty" class="af-empty" :title="emptyTitle">—</strong>
      <strong v-else :title="`可用跑道 ${airfield.runways} / 总跑道 ${airfield.max_runways}；可用跑道 = ceil(生命值 / 5)，不超过总跑道`">{{ airfield.runways }}<small>/{{ airfield.max_runways }}</small></strong>
      <span class="af-radar" :class="{ on: airfield.radar }" :title="airfield.radar ? '装备对空搜索雷达' : '无雷达'"></span>
      <span v-if="supplyBase" class="af-anchor" title="锚地：舰队停满 3 回合且不在航时，每艘船每回合恢复 5 点燃料；油轮同时补充库存">
        <svg viewBox="0 0 16 16" aria-hidden="true"><circle cx="8" cy="2.5" r="1.5"/><path d="M7 4h2v7c1.8-.3 3-1.2 3.6-2.7l-1.4.5.5-1.8 2.7 2.2-1.2.9.2-1.1C12.8 11.7 11 13 8 13.5 5 13 3.2 11.7 2.6 9l.2 1.1-1.2-.9L4.3 7l.5 1.8-1.4-.5C4 9.8 5.2 10.7 7 11Z"/></svg>
      </span>
      <b :title="isEmpty ? '空机场没有跑道，生命值恒为 0' : `生命值 ${airfield.strength} / ${airfield.max_strength}`">{{ airfield.strength }}<small>/{{ airfield.max_strength }}</small></b>
    </header>
    <div class="af-middle" :title="airfieldTypeHint(airfield.type)">
      <b v-if="friendlySupplies" class="af-friendly-supplies" :title="friendlyTitle">{{ friendlySupplies }}</b>
      <b v-if="enemySupplies" class="af-enemy-supplies" :title="enemyTitle">{{ enemySupplies }}</b>
      <img v-if="airfieldPictureURL(airfield.picture)" class="af-image-picture" :src="airfieldPictureURL(airfield.picture)" alt="" :data-airfield-picture="airfield.picture" />
      <svg v-else class="af-image" viewBox="0 0 120 34" aria-hidden="true" :class="{ 'af-image-empty': isEmpty }">
        <path class="af-runway" d="M4 22h112v7H4z" />
        <path v-if="!isEmpty" class="af-stripes" d="M16 22v7M38 22v7M60 22v7M82 22v7M104 22v7" />
        <path class="af-tower" d="M78 8h14v14H78zM82 2h6v6h-6z" />
        <path class="af-hangar" d="M12 13h26v9H12z" />
        <path class="af-hangar" d="M44 16h18v6H44z" />
      </svg>
      <span v-if="!isEmpty" class="af-type">{{ typeLabel }}</span>
    </div>
    <footer class="af-bottom">
      <span :title="`重型防空 ${formatNumber(airfield.heavy_aa)} / 轻型防空 ${formatNumber(airfield.light_aa)}`">{{ formatNumber(airfield.heavy_aa) }}-{{ formatNumber(airfield.light_aa) }}</span>
      <strong class="af-coastal" :class="{ fortified: airfield.coastal > 0 && airfield.coastal_fortified }" :title="coastalGunHint(airfield.coastal, airfield.coastal_caliber, airfield.coastal_fortified)">{{ formatCoastalGuns(airfield.coastal, airfield.coastal_caliber, false) }}</strong>
    </footer>
    <figcaption>{{ airfield.name }}</figcaption>
  </figure>
</template>

<style scoped>
.airfield-counter{--af-border:#cbbf7e;--af-bg1:#d9d2a3;--af-bg2:#a9a071;--af-fg:#1f2a14;--af-muted:#3a3524;--af-ink:#2f3524;display:block;width:126px;margin:0;color:var(--af-fg);text-align:left;filter:drop-shadow(0 3px 3px #0005)}
/* 机场卡按阵营上色：日军粉色、美军浅蓝色，和舰船兵牌的美军蓝/日军红保持同一套色系。 */
.airfield-counter[data-faction="B"]{--af-border:#dfa9b8;--af-bg1:#f2d3dc;--af-bg2:#cf9aa9;--af-fg:#3a2027;--af-muted:#5c3641;--af-ink:#47242d}
.airfield-counter[data-faction="A"]{--af-border:#a6c9dd;--af-bg1:#dcecf7;--af-bg2:#a9c9df;--af-fg:#162a36;--af-muted:#2f4a5c;--af-ink:#1d3b4c}
.airfield-counter>header,.af-middle,.af-bottom{border:1px solid var(--af-border);background:linear-gradient(145deg,var(--af-bg1),var(--af-bg2))}
.airfield-counter>header{border-bottom:0;border-radius:3px 3px 0 0}
.af-top{display:flex;align-items:center;justify-content:space-between;padding:2px 6px;font:700 18px 'Rajdhani',sans-serif}
.af-top small{font-size:9px;font-weight:500;opacity:.62}
.af-seaplane{font:700 12px var(--font-sans),sans-serif;letter-spacing:1px}
.af-empty{color:var(--af-muted);opacity:.55}
/* 空机场：跑道位只画一圈虚线，表示这里还没有修出跑道。 */
.af-image-empty .af-runway{fill:none;stroke:var(--af-ink);stroke-width:1;stroke-dasharray:3 3;opacity:.55}
.af-image-empty .af-hangar{opacity:.35}
.af-coastal{color:var(--af-muted)}
.af-coastal.fortified{color:#c84b00;text-shadow:0 0 2px #fff8}
.af-radar{width:11px;height:11px;border-radius:50%;background:#6d6a53;opacity:.45}
.af-radar.on{background:#187cd0;opacity:1}
.af-anchor{display:flex;width:13px;height:13px;color:var(--af-muted);flex:none}.af-anchor svg{width:100%;height:100%;fill:currentColor}.af-anchor circle{fill:none;stroke:currentColor;stroke-width:1.3}
.af-middle{position:relative;height:42px;display:flex;align-items:center;justify-content:center;border-left:1px solid var(--af-border);border-right:1px solid var(--af-border)}
.af-image{width:112px;height:32px}
.af-image-picture{width:34px;height:34px;object-fit:contain}
.af-runway{fill:var(--af-ink)}.af-stripes{stroke:#fff;stroke-width:1.1;opacity:.5}.af-tower{fill:var(--af-ink)}.af-hangar{fill:var(--af-ink)}
.af-type{position:absolute;right:5px;top:1px;opacity:.7;font:500 8px var(--font-sans),sans-serif}.af-friendly-supplies,.af-enemy-supplies{position:absolute;left:4px;font:800 15px 'Rajdhani',sans-serif;text-shadow:0 0 2px #fff;pointer-events:none}
/* 物资数字按敌我上色：友军蓝、敌军红。 */
.af-friendly-supplies{top:0;color:#0b57b4}.af-enemy-supplies{bottom:0;color:#b3121f}
.af-bottom{display:flex;align-items:center;justify-content:space-between;padding:1px 6px;border-top:0;border-radius:0 0 3px 3px;font:700 15px 'Rajdhani',sans-serif}
.airfield-counter figcaption{overflow:hidden;padding:3px 2px 0;color:#c3d4d0;font-size:10px;text-align:center;text-overflow:ellipsis;white-space:nowrap}
</style>
