<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { api } from '../api'
import AppSelect from '../components/AppSelect.vue'
import type { AirplaneCatalogEntry, AirplaneLoadoutStats } from '../types'

type AirplaneRow = { airplane: AirplaneCatalogEntry; loadout: AirplaneLoadoutStats }

const airplanes = ref<AirplaneCatalogEntry[]>([])
const query = ref('')
const faction = ref('')
const scenario = ref('')
const kind = ref('')
const loading = ref(true)
const error = ref('')

const scenarios = computed(() => [...new Set(airplanes.value.flatMap((airplane) => airplane.scenario_ids))].sort())
const kinds = computed(() => {
  const labels = new Map<string, string>()
  for (const airplane of airplanes.value) labels.set(airplane.kind, airplane.kind_label)
  return [...labels].map(([value, label]) => ({ value, label })).sort((a, b) => a.label.localeCompare(b.label, 'zh-CN'))
})
// 筛选用统一的 AppSelect（原生 select 展开后的菜单由系统画，样式管不到），首项都是“全部”。
const factionOptions = computed(() => [
  { value: '', label: '全部阵营' },
  { value: 'A', label: '美军' },
  { value: 'B', label: '日军' },
])
const kindOptions = computed(() => [{ value: '', label: '全部机种' }, ...kinds.value])
const scenarioOptions = computed(() => [{ value: '', label: '全部剧本' }, ...scenarios.value.map((id) => ({ value: id, label: id }))])
const rows = computed<AirplaneRow[]>(() => {
  const needle = query.value.trim().toLocaleLowerCase()
  return airplanes.value.flatMap((airplane) => {
    if (faction.value && airplane.faction !== faction.value) return []
    if (scenario.value && !airplane.scenario_ids.includes(scenario.value)) return []
    if (kind.value && airplane.kind !== kind.value) return []
    const searchText = [airplane.model, airplane.name, airplane.id, airplane.key, airplane.kind_label, ...airplane.scenario_ids].join(' ').toLocaleLowerCase()
    if (needle && !searchText.includes(needle)) return []
    return airplane.loadouts.map((loadout) => ({ airplane, loadout }))
  })
})
const visibleAirplanes = computed(() => new Set(rows.value.map((row) => row.airplane.key)).size)

function isGroupStart(row: AirplaneRow, index: number) {
  return index === 0 || rows.value[index - 1].airplane.key !== row.airplane.key
}

function factionLabel(value: string) {
  return value === 'A' ? '美军' : value === 'B' ? '日军' : '通用'
}

onMounted(async () => {
  document.title = '飞机属性表 · General Quarters'
  try {
    airplanes.value = (await api.airplanes()).airplanes
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '读取飞机属性失败'
  } finally {
    loading.value = false
  }
})

onUnmounted(() => {
  document.title = 'General Quarters · 战斗位置'
})
</script>

<template>
  <main class="airplane-shell">
    <nav class="airplane-nav">
      <RouterLink class="brand" to="/" aria-label="General Quarters 首页">
        <span class="brand-mark" aria-hidden="true"><i></i><i></i><i></i></span>
        <span>GENERAL QUARTERS</span>
      </RouterLink>
      <div class="airplane-nav-links">
        <RouterLink to="/rules">规则书</RouterLink>
        <RouterLink to="/guide">操作指引</RouterLink>
        <RouterLink class="active" to="/airplanes">飞机属性</RouterLink>
        <RouterLink to="/api-docs">API 文档</RouterLink>
        <RouterLink class="home-link" to="/">返回首页 <span>→</span></RouterLink>
      </div>
    </nav>

    <header class="airplane-hero">
      <div>
        <span class="section-kicker">AIRCRAFT DATA SHEET</span>
        <h1>飞机属性表</h1>
        <p>基础属性与不同挂载下的实际攻击值、正常航程。数据直接来自服务端当前剧本兵牌。</p>
      </div>
      <div class="airplane-total"><strong>{{ airplanes.length }}</strong><span>机型定义</span></div>
    </header>

    <section class="airplane-panel">
      <div class="airplane-filters">
        <label class="search-field"><span>搜索机型</span><input v-model="query" type="search" placeholder="型号、名称或定义 ID…" /></label>
        <div class="filter-field"><label class="filter-label" for="airplane-faction">阵营</label><AppSelect id="airplane-faction" v-model="faction" :options="factionOptions" /></div>
        <div class="filter-field"><label class="filter-label" for="airplane-kind">机种</label><AppSelect id="airplane-kind" v-model="kind" :options="kindOptions" /></div>
        <div class="filter-field"><label class="filter-label" for="airplane-scenario">剧本来源</label><AppSelect id="airplane-scenario" v-model="scenario" :options="scenarioOptions" /></div>
      </div>

      <div class="airplane-notes">
        <span><b>坚固</b> 算子结构强度</span>
        <span><b>基础航程</b> 机内油航程</span>
        <span><b>挂载航程</b> 不含备用油与转场加成</span>
        <span>航程是总可飞距离，<b>不是作战半径</b></span>
      </div>

      <div v-if="loading" class="airplane-status">正在读取飞机属性…</div>
      <div v-else-if="error" class="airplane-status error">{{ error }}</div>
      <template v-else>
        <div class="airplane-result-count">显示 {{ visibleAirplanes }} 个机型定义 · {{ rows.length }} 条挂载配置</div>
        <div class="airplane-table-wrap">
          <table>
            <thead><tr><th>阵营</th><th>飞机型号</th><th>机种</th><th>坚固</th><th>基础航程</th><th>挂载</th><th>对空</th><th>对舰</th><th>对地</th><th>挂载航程</th><th>定义与剧本来源</th></tr></thead>
            <tbody>
              <tr v-for="(row, index) in rows" :key="`${row.airplane.key}-${row.loadout.id}`" :class="{ 'group-start': isGroupStart(row, index) }">
                <td><span class="faction" :class="`faction-${row.airplane.faction.toLowerCase()}`">{{ factionLabel(row.airplane.faction) }}</span></td>
                <td class="model-cell"><strong>{{ row.airplane.model }}</strong><small>{{ row.airplane.name }}<template v-if="row.airplane.airfield_only"> · 仅岸基</template><template v-else-if="row.airplane.seaplane"> · 水上飞机</template></small></td>
                <td>{{ row.airplane.kind_label }}</td>
                <td class="number">{{ row.airplane.strength }}</td>
                <td class="number">{{ row.airplane.base_range }}</td>
                <td class="loadout-cell">{{ row.loadout.label }}<small>{{ row.loadout.id }}</small></td>
                <td class="number">{{ row.loadout.air_combat }}</td>
                <td class="number attack">{{ row.loadout.anti_ship }}</td>
                <td class="number attack">{{ row.loadout.anti_ground }}</td>
                <td class="number range" :class="{ longer: row.loadout.range > row.airplane.base_range, shorter: row.loadout.range < row.airplane.base_range }">{{ row.loadout.range }}</td>
                <td class="source-cell"><code>{{ row.airplane.key }}</code><small>{{ row.airplane.scenario_ids.join(' · ') }}</small></td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-if="!rows.length" class="airplane-status">没有符合条件的机型，请调整筛选。</div>
      </template>
    </section>

    <footer class="airplane-footer"><span>GENERAL QUARTERS / AIRCRAFT REFERENCE</span><span>挂载对舰、对地与航程由战斗引擎统一计算</span></footer>
  </main>
</template>

<style scoped>
.airplane-shell{min-height:100vh;padding:0 4vw 40px;background:radial-gradient(circle at 8% 12%,#1b394388,transparent 28%),linear-gradient(135deg,#091418,#0c1c21 65%,#091418);color:#cbdad6}
.airplane-nav{height:82px;display:flex;align-items:center;justify-content:space-between;border-bottom:1px solid #ffffff14}
.airplane-nav-links{display:flex;align-items:center;gap:26px;font-size:12px;color:#8fa7a9}
.airplane-nav-links>a{height:82px;display:flex;align-items:center;border-bottom:2px solid transparent}
.airplane-nav-links>a:hover,.airplane-nav-links>a.active{color:var(--gold)}
.airplane-nav-links>a.active{border-bottom-color:var(--gold)}
.airplane-nav-links .home-link{margin-left:12px;color:#c1cfcb}.home-link span{margin-left:8px;color:var(--gold)}
.airplane-hero{max-width:1500px;margin:0 auto;padding:42px 0 30px;display:flex;align-items:end;justify-content:space-between;gap:30px}
.airplane-hero h1{margin:12px 0 10px;color:#e5ece8;font-size:42px;letter-spacing:2px}.airplane-hero p{margin:0;color:#8da5a7;font-size:13px;line-height:1.9}
.airplane-total{display:flex;align-items:baseline;gap:10px;padding:0 8px 6px;color:#769398;font-size:11px;white-space:nowrap}.airplane-total strong{color:var(--gold);font:600 38px 'Rajdhani',sans-serif}
.airplane-panel{max-width:1500px;margin:0 auto;border:1px solid #314a52;background:#0e1e24;box-shadow:0 24px 70px #0003}
.airplane-filters{display:grid;grid-template-columns:minmax(230px,2fr) repeat(3,minmax(150px,1fr));gap:14px;padding:20px 24px;border-bottom:1px solid #2b434b;background:#10242a}
.airplane-filters label>span,.airplane-filters .filter-label{display:block;margin-bottom:7px;color:#8fa7a9;font-size:10px;letter-spacing:1px}
.airplane-filters .filter-label{cursor:pointer}
.airplane-filters input,.airplane-filters :deep(.app-select-trigger){width:100%;height:38px;padding:0 11px;border:1px solid #39555d;border-radius:0;outline:0;background:#09191e;color:#dce7e3;font:12px var(--font-sans)}
.airplane-filters input:focus{border-color:var(--gold)}
.airplane-notes{display:flex;flex-wrap:wrap;gap:10px 24px;padding:13px 24px;border-bottom:1px solid #263e45;color:#819b9e;font-size:11px;line-height:1.6}.airplane-notes b{color:#c9d8d3;font-weight:500}
.airplane-result-count{padding:12px 24px 0;color:#6f8d92;font-size:10px;letter-spacing:.5px}
.airplane-table-wrap{overflow-x:auto;padding:12px 24px 24px}
.airplane-table-wrap table{width:100%;border-collapse:collapse;font-size:12px;line-height:1.55}
.airplane-table-wrap th{position:sticky;top:0;z-index:1;padding:11px 12px;border-bottom:1px solid #47616a;background:#162e35;color:#c9d9d4;font-weight:500;text-align:left;white-space:nowrap}
.airplane-table-wrap td{padding:10px 12px;border-bottom:1px solid #20383f;color:#a9bcba;vertical-align:middle;white-space:nowrap}
.airplane-table-wrap tr.group-start td{border-top:1px solid #49616a}.airplane-table-wrap tr.group-start:first-child td{border-top:0}
.airplane-table-wrap tbody tr:hover td{background:#183039}.airplane-table-wrap td.number{text-align:center;font:600 15px 'Rajdhani',sans-serif;color:#d1deda}.airplane-table-wrap th:nth-child(n+4):nth-child(-n+10){text-align:center}
.faction{display:inline-block;min-width:38px;padding:3px 7px;border:1px solid #3c626d;text-align:center;font-size:10px}.faction-a{background:#315d6c44;color:#a9d5e1}.faction-b{background:#76504a44;border-color:#75534d;color:#e0b5a7}
.model-cell{min-width:185px}.model-cell strong{display:block;color:#e2e9e5;font-size:13px;font-weight:600}.model-cell small,.loadout-cell small,.source-cell small{display:block;margin-top:2px;color:#68898f;font-size:9px}
.loadout-cell{color:#d8c898!important}.loadout-cell small{font-family:ui-monospace,SFMono-Regular,Consolas,monospace}.attack{color:#d9c995!important}.range.longer{color:#8fc8b4!important}.range.shorter{color:#d59b8c!important}
.source-cell{min-width:190px;white-space:normal!important}.source-cell code{color:#9bbbc0;font-size:10px}.source-cell small{max-width:260px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.airplane-status{padding:70px 24px;text-align:center;color:#8da5a7}.airplane-status.error{color:#e1a391}
.airplane-footer{max-width:1500px;margin:18px auto 0;display:flex;justify-content:space-between;gap:20px;color:#5e7c82;font-size:9px;letter-spacing:1px}
@media(max-width:1000px){.airplane-filters{grid-template-columns:1fr 1fr}.airplane-nav-links{gap:18px}.airplane-table-wrap{padding-left:16px;padding-right:16px}}
@media(max-width:700px){.airplane-shell{padding:0 18px 30px}.airplane-nav{height:auto;min-height:78px;gap:15px}.airplane-nav-links{gap:14px}.airplane-nav-links>a{height:78px}.airplane-nav-links .home-link{display:none}.airplane-hero{padding-top:30px}.airplane-hero h1{font-size:34px}.airplane-total{display:none}.airplane-footer{flex-direction:column}.airplane-table-wrap th{position:static}}
@media(max-width:480px){.airplane-shell{padding:0 12px 24px}.airplane-nav .brand{font-size:11px;letter-spacing:1px}.airplane-nav .brand-mark{transform:skew(-14deg) scale(.75)}.airplane-nav-links{gap:10px;font-size:10px}.airplane-filters{grid-template-columns:1fr;padding:16px}.airplane-notes,.airplane-result-count{padding-left:16px;padding-right:16px}.airplane-hero p{font-size:12px}}
</style>
