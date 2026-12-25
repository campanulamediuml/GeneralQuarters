<script setup lang="ts">
import { computed, nextTick, onUnmounted, ref, watch } from 'vue'
import rulesMarkdown from '../../../content/docs/rulebook.md?raw'
import guideMarkdown from '../../../操作指引.md?raw'
import apiMarkdown from '../../../content/docs/api.md?raw'
import coralMarkdown from '../../../content/scenarios/_coral_real/brief.md?raw'
import midwayMarkdown from '../../../content/scenarios/_midway/brief.md?raw'
import marianasMarkdown from '../../../content/scenarios/_marianas/brief.md?raw'
import marianasHistoricalMarkdown from '../../../content/scenarios/_marianas_historical/brief.md?raw'
import santaCruzMarkdown from '../../../content/scenarios/_santa_cruz/brief.md?raw'
import symmetricMarkdown from '../../../content/scenarios/_symmetric/brief.md?raw'
import MarkdownText from '../components/MarkdownText'
import { blockSearchText, parseMarkdown, type MarkdownBlock } from '../markdown'

type ManualDocument = {
  title: string
  kicker: string
  description: string
  source: string
  reference: string
  otherPath: string
  otherLabel: string
}

const props = defineProps<{ document: 'rules' | 'guide' | 'api' | 'scenario'; scenarioID?: string }>()
const query = ref('')

const documents: Record<'rules' | 'guide' | 'api', ManualDocument> = {
  rules: {
    title: '规则书',
    kicker: 'RULES OF ENGAGEMENT',
    description: '地图、舰队、航空、侦察与战斗的完整判定规则。',
    source: rulesMarkdown.replace(/^# [^\n]+\n+/, '').replace(/^## 目录\n[\s\S]*?(?=^# 1\.)/m, ''),
    reference: 'COMPLETE RULES',
    otherPath: '/guide',
    otherLabel: '先查看操作指引',
  },
  guide: {
    title: '操作指引',
    kicker: 'COMMANDER’S FIELD GUIDE',
    description: '从创建房间到舰队与航空作业，快速熟悉网页中的实际操作。',
    source: guideMarkdown.replace(/^# [^\n]+\n+/, ''),
    reference: 'PLAYER GUIDE',
    otherPath: '/rules',
    otherLabel: '查阅完整规则书',
  },
  api: {
    title: 'API 文档',
    kicker: 'INTEGRATION PROTOCOL',
    description: 'HTTP、WebSocket RPC、命令、快照与增量补丁的完整接口契约。',
    source: apiMarkdown.replace(/^# [^\n]+\n+/, '').replace(/^##/gm, '#'),
    reference: 'COMPLETE API',
    otherPath: '/guide',
    otherLabel: '查看操作指引',
  },
}

function scenarioSource(source: string) {
  return source.replace(/^# [^\n]+\n+/, '').replace(/^\[返回剧本附录\][^\n]+\n+/, '').replace(/^##/gm, '#')
}

const scenarioDocuments: Record<string, ManualDocument> = {
  _coral_real: {
    title: '珊瑚海 · 1942年5月',
    kicker: 'OPERATION BRIEF · CORAL SEA',
    description: '战役背景、胜负条件、部署、舰队与航空编成。',
    source: scenarioSource(coralMarkdown),
    reference: 'CORAL SEA SCENARIO',
    otherPath: '/rules',
    otherLabel: '查阅完整规则书',
  },
  _midway: {
    title: '中途岛 · 1942年6月',
    kicker: 'OPERATION BRIEF · MIDWAY',
    description: '战役背景、进场机制、部署、舰队与航空编成。',
    source: scenarioSource(midwayMarkdown),
    reference: 'MIDWAY SCENARIO',
    otherPath: '/rules',
    otherLabel: '查阅完整规则书',
  },
  _marianas: {
    title: '马里亚纳 · 1944年6月',
    kicker: 'OPERATION BRIEF · MARIANAS',
    description: '架空战役背景、登陆目标、部署、舰队与航空编成。',
    source: scenarioSource(marianasMarkdown),
    reference: 'MARIANAS SCENARIO',
    otherPath: '/rules',
    otherLabel: '查阅完整规则书',
  },
  _marianas_historical: {
    title: '马里亚纳 · 1944年6月（历史编成）',
    kicker: 'OPERATION BRIEF · PHILIPPINE SEA',
    description: '历史战役背景、登陆目标、部署、舰队与航空编成。',
    source: scenarioSource(marianasHistoricalMarkdown),
    reference: 'PHILIPPINE SEA SCENARIO',
    otherPath: '/rules',
    otherLabel: '查阅完整规则书',
  },
  _symmetric: {
    title: '对称海域 · 1943年',
    kicker: 'OPERATION BRIEF · SYMMETRIC SEA',
    description: '架空对抗背景、对称部署、舰队与航空编成。',
    source: scenarioSource(symmetricMarkdown),
    reference: 'SYMMETRIC SEA SCENARIO',
    otherPath: '/rules',
    otherLabel: '查阅完整规则书',
  },
  _santa_cruz: {
    title: '圣克鲁斯 · 1942年10月',
    kicker: 'OPERATION BRIEF · SANTA CRUZ',
    description: '战役背景、基地增援计分、部署、舰队与航空编成。',
    source: scenarioSource(santaCruzMarkdown),
    reference: 'SANTA CRUZ SCENARIO',
    otherPath: '/rules',
    otherLabel: '查阅完整规则书',
  },
}

const missingScenario: ManualDocument = {
  title: '未找到剧本',
  kicker: 'OPERATION BRIEF',
  description: '这个剧本标识没有对应的详情文档。',
  source: '# 未找到剧本\n\n请返回当前对局，从战役简报重新打开剧本详情。',
  reference: 'SCENARIO NOT FOUND',
  otherPath: '/',
  otherLabel: '返回首页',
}
const current = computed(() => props.document === 'scenario' ? (scenarioDocuments[props.scenarioID || ''] ?? missingScenario) : documents[props.document])
const blocks = computed(() => parseMarkdown(current.value.source))
const chapters = computed(() => blocks.value.filter((block): block is Extract<MarkdownBlock, { type: 'heading' }> => block.type === 'heading' && block.level === 1))
const normalizedQuery = computed(() => query.value.trim().toLocaleLowerCase())
const visibleBlocks = computed(() => {
  if (!normalizedQuery.value) return blocks.value
  return blocks.value.filter((block) => blockSearchText(block).toLocaleLowerCase().includes(normalizedQuery.value))
})

async function jumpTo(id: string) {
  query.value = ''
  await nextTick()
  document.getElementById(id)?.scrollIntoView({ behavior: 'smooth', block: 'start' })
}

watch(() => current.value.source, () => {
  query.value = ''
  window.scrollTo({ top: 0 })
}, { immediate: true })

watch(() => current.value.title, (title) => {
  document.title = `${title} · General Quarters`
}, { immediate: true })

onUnmounted(() => {
  document.title = 'General Quarters · 战斗位置'
})
</script>

<template>
  <main class="manual-shell">
    <nav class="manual-nav">
      <RouterLink class="brand" to="/" aria-label="General Quarters 首页">
        <span class="brand-mark" aria-hidden="true"><i></i><i></i><i></i></span>
        <span>GENERAL QUARTERS</span>
      </RouterLink>
      <div class="manual-nav-links">
        <RouterLink :class="{ active: document === 'rules' }" to="/rules">规则书</RouterLink>
        <RouterLink :class="{ active: document === 'guide' }" to="/guide">操作指引</RouterLink>
        <RouterLink to="/airplanes">飞机属性</RouterLink>
        <RouterLink :class="{ active: document === 'api' }" to="/api-docs">API 文档</RouterLink>
        <RouterLink v-if="document === 'scenario'" class="active" :to="`/scenarios/${scenarioID}`">剧本详情</RouterLink>
        <a v-if="document === 'api'" class="manual-api-quick" href="/api/docs" target="_blank" rel="noopener">API 速查 ↗</a>
        <RouterLink class="manual-home-link" to="/">返回首页 <span>→</span></RouterLink>
      </div>
    </nav>

    <header class="manual-hero">
      <span class="section-kicker">{{ current.kicker }}</span>
      <h1>{{ current.title }}</h1>
      <p>{{ current.description }}</p>
    </header>

    <div class="manual-layout">
      <aside class="manual-sidebar">
        <label class="manual-search">
          <span>搜索本文</span>
          <div><input v-model="query" type="search" :placeholder="`搜索${current.title}…`" /><button v-if="query" aria-label="清除搜索" @click="query = ''">×</button></div>
        </label>
        <nav v-if="!normalizedQuery" class="manual-contents" aria-label="章节目录">
          <p>章节目录 <span>{{ chapters.length }}</span></p>
          <button v-for="(chapter, index) in chapters" :key="chapter.id" @click="jumpTo(chapter.id)">
            <span>{{ String(index + 1).padStart(2, '0') }}</span>{{ chapter.text.replace(/^\d+\.\s*/, '') }}
          </button>
        </nav>
        <div v-else class="manual-search-summary" role="status">
          <strong>{{ visibleBlocks.length }}</strong><span>个相关内容</span>
          <button @click="query = ''">返回全文</button>
        </div>
        <RouterLink class="manual-other-doc" :to="current.otherPath">{{ current.otherLabel }} <span>↗</span></RouterLink>
      </aside>

      <article class="manual-document">
        <div class="manual-document-head">
          <span>GQ / {{ current.reference }}</span>
          <span>{{ current.title }} · 在线版</span>
        </div>
        <div v-if="visibleBlocks.length" class="manual-content">
          <template v-for="block in visibleBlocks" :key="block.type === 'heading' ? block.id : `${block.type}-${blockSearchText(block).slice(0, 40)}`">
            <component
              :is="`h${Math.min(block.level + 1, 6)}`"
              v-if="block.type === 'heading'"
              :id="block.id"
              :class="`manual-h${block.level}`"
            ><MarkdownText :text="block.text" /></component>
            <p v-else-if="block.type === 'paragraph'"><MarkdownText :text="block.text" /></p>
            <blockquote v-else-if="block.type === 'quote'"><MarkdownText :text="block.text" /></blockquote>
            <pre v-else-if="block.type === 'code'"><code>{{ block.text }}</code></pre>
            <component :is="block.ordered ? 'ol' : 'ul'" v-else-if="block.type === 'list'">
              <li v-for="item in block.items" :key="item"><MarkdownText :text="item" /></li>
            </component>
            <div v-else-if="block.type === 'table'" class="manual-table-wrap">
              <table>
                <thead><tr><th v-for="header in block.headers" :key="header"><MarkdownText :text="header" /></th></tr></thead>
                <tbody><tr v-for="(row, rowIndex) in block.rows" :key="rowIndex"><td v-for="(cell, cellIndex) in row" :key="cellIndex"><MarkdownText :text="cell" /></td></tr></tbody>
              </table>
            </div>
            <!-- 单独成行的 ![说明](/站内路径)。图是仓库里的截图，和文字一起发布。 -->
            <figure v-else-if="block.type === 'image'" class="manual-figure">
              <img :src="block.src" :alt="block.alt" loading="lazy" />
            </figure>
          </template>
        </div>
        <div v-else class="manual-empty">
          <strong>没有找到相关内容</strong>
          <p>换一个关键词，或清除搜索后按章节浏览。</p>
          <button @click="query = ''">清除搜索</button>
        </div>
        <footer class="manual-document-footer"><span>GENERAL QUARTERS</span><RouterLink to="/">返回作战室入口 →</RouterLink></footer>
      </article>
    </div>
  </main>
</template>

<style scoped>
.manual-shell{min-height:100vh;padding:0 5vw 64px;background:radial-gradient(circle at 8% 12%,#1b394388,transparent 28%),linear-gradient(135deg,#091418,#0c1c21 65%,#091418);color:#cbdad6}
.manual-nav{height:82px;display:flex;align-items:center;justify-content:space-between;border-bottom:1px solid #ffffff14}
.manual-nav-links{display:flex;align-items:center;gap:26px;font-size:12px;color:#8fa7a9}
.manual-nav-links>a{height:82px;display:flex;align-items:center;border-bottom:2px solid transparent}
.manual-nav-links>a:hover,.manual-nav-links>a.active{color:var(--gold)}
.manual-nav-links>a.active{border-bottom-color:var(--gold)}
.manual-nav-links .manual-home-link{margin-left:12px;color:#c1cfcb}
.manual-home-link span{margin-left:8px;color:var(--gold)}
.manual-hero{max-width:1320px;margin:0 auto;padding:48px 0 42px}
.manual-hero h1{margin:12px 0 10px;color:#e5ece8;font-size:42px;letter-spacing:2px}
.manual-hero p{margin:0;color:#8da5a7;font-size:13px;line-height:1.9}
.manual-layout{max-width:1320px;margin:0 auto;display:grid;grid-template-columns:245px minmax(0,1fr);gap:28px;align-items:start}
.manual-sidebar{position:sticky;top:20px;border:1px solid #304a52;background:#0e2026;padding:18px}
.manual-search>span{display:block;margin-bottom:9px;color:#9db1b2;font-size:10px;letter-spacing:1px}
.manual-search>div{display:flex;align-items:center;border:1px solid #39555d;background:#09191e}
.manual-search input{width:100%;min-width:0;height:38px;padding:0 10px;border:0;outline:0;background:transparent;color:#dce7e3;font-size:11px}
.manual-search input:focus{box-shadow:inset 0 0 0 1px var(--gold)}
.manual-search button{padding:0 9px;border:0;background:transparent;color:#8da6a8;font-size:18px}
.manual-contents{margin-top:22px}
.manual-contents>p{display:flex;justify-content:space-between;margin:0 0 8px;color:#718f94;font-size:9px;letter-spacing:1.4px}
.manual-contents>button{display:flex;align-items:baseline;gap:9px;width:100%;padding:8px 4px;border:0;border-bottom:1px solid #20363c;background:transparent;color:#9db2b2;text-align:left;font-size:11px;line-height:1.5}
.manual-contents>button>span{flex:none;color:#647f84;font:10px 'Rajdhani',sans-serif}
.manual-contents>button:hover{color:var(--gold);background:#d7bb7b08}
.manual-contents>button:hover>span{color:var(--gold)}
.manual-other-doc{display:flex;justify-content:space-between;margin-top:18px;padding:11px 10px;border:1px solid #665d42;color:var(--gold);font-size:10px}
.manual-other-doc:hover{background:#d7bb7b0c;border-color:var(--gold)}
.manual-search-summary{display:flex;flex-wrap:wrap;align-items:baseline;gap:7px;margin-top:22px;padding:14px 4px;color:#8da5a7;font-size:11px}
.manual-search-summary strong{color:var(--gold);font:600 28px 'Rajdhani',sans-serif}
.manual-search-summary button{flex-basis:100%;margin-top:8px;padding:7px;border:1px solid #405d65;background:#142b32;color:#bacbc7;font-size:10px}
.manual-document{min-width:0;border:1px solid #314a52;background:#0e1e24;box-shadow:0 24px 70px #0003}
.manual-document-head{display:flex;justify-content:space-between;gap:12px;padding:13px 34px;border-bottom:1px solid #2b434b;background:#10242a;color:#607f85;font:9px 'Rajdhani',var(--font-sans),sans-serif;letter-spacing:1.3px}
.manual-content{padding:20px 46px 44px}
.manual-content :is(h2,h3,h4,h5){scroll-margin-top:24px;color:#e0e8e4;font-weight:600}
.manual-content .manual-h1{margin:46px 0 20px;padding-bottom:12px;border-bottom:1px solid #38515a;color:#e7d6a7;font-size:25px;line-height:1.45;letter-spacing:.5px}
.manual-content .manual-h1:first-child{margin-top:14px}
.manual-content .manual-h2{margin:32px 0 14px;color:#d6e2de;font-size:19px;line-height:1.5}
.manual-content .manual-h3{margin:24px 0 12px;color:#b8cbc7;font-size:15px}
.manual-content p{margin:12px 0;color:#a4b8b7;font-size:13px;line-height:2}
.manual-content ul,.manual-content ol{margin:12px 0;padding-left:24px;color:#a4b8b7;font-size:13px;line-height:1.95}
.manual-content li{padding-left:5px;margin:5px 0}
.manual-content li::marker{color:var(--gold)}
.manual-content strong{color:#e2d29f;font-weight:600}
.manual-content :not(pre)>code{padding:2px 5px;border:1px solid #324b52;background:#0a181d;color:#9fd0d5;font:12px ui-monospace,SFMono-Regular,Consolas,monospace}
.manual-content a{color:#8ec9d3;text-decoration:underline;text-underline-offset:3px}
.manual-content a:hover{color:var(--gold)}
.document-reference{border-bottom:1px dotted #69858a;color:#b5c7c3}
.manual-content blockquote{margin:18px 0;padding:12px 16px;border-left:2px solid var(--gold);background:#d7bb7b08;color:#aebfba;font-size:12px;line-height:1.9}
.manual-content pre{overflow:auto;padding:16px;border:1px solid #304a52;background:#08171c;color:#a9c6c8;font-size:12px;line-height:1.8}
.manual-table-wrap{margin:18px 0 24px;overflow-x:auto;border:1px solid #314a52}
.manual-table-wrap table{width:100%;border-collapse:collapse;font-size:11px;line-height:1.65}
.manual-table-wrap th{padding:10px 12px;background:#162e35;color:#c9d9d4;font-weight:500;text-align:left;white-space:nowrap}
.manual-table-wrap td{padding:9px 12px;border-top:1px solid #263e45;color:#9fb4b3}
.manual-table-wrap tr:nth-child(even) td{background:#12262c66}
.manual-table-wrap td strong{color:#d9c995}
.manual-content .manual-figure{margin:16px 0 14px;padding:14px 18px;border:1px solid #314a52;background:radial-gradient(circle at 50% 0%,#17323be6,#0a191f);text-align:center}
.manual-figure img{display:block;max-width:100%;height:auto;max-height:176px;margin:0 auto}
/* 紧挨着的两张图并排（机场卡和水上飞机基地卡要对照着看），手机一屏放得下图和表。 */
.manual-content .manual-figure:has(+.manual-figure),.manual-content .manual-figure+.manual-figure{display:inline-block;width:calc(50% - 7px);vertical-align:top}
.manual-content .manual-figure+.manual-figure{margin-left:14px}
.manual-empty{padding:100px 30px;text-align:center;color:#819c9f}
.manual-empty strong{display:block;color:#d9e3df;font-size:18px}
.manual-empty p{font-size:12px}
.manual-empty button{padding:8px 18px;border:1px solid var(--gold);background:transparent;color:var(--gold)}
.manual-document-footer{display:flex;justify-content:space-between;gap:12px;padding:16px 34px;border-top:1px solid #2b434b;color:#5e7c82;font-size:9px;letter-spacing:1.2px}
.manual-document-footer a{color:var(--gold);letter-spacing:0}
@media(max-width:900px){.manual-shell{padding:0 24px 40px}.manual-layout{grid-template-columns:200px minmax(0,1fr);gap:16px}.manual-content{padding:18px 26px 36px}.manual-document-head{padding:12px 24px}}
@media(max-width:700px){.manual-nav{height:auto;min-height:78px;gap:18px}.manual-nav-links{gap:16px}.manual-nav-links>a{height:78px}.manual-nav-links .manual-home-link,.manual-nav-links .manual-api-quick{display:none}.manual-layout{grid-template-columns:1fr}.manual-sidebar{position:static}.manual-contents{max-height:210px;overflow:auto}.manual-contents>button{display:inline-flex;width:calc(50% - 5px);margin-right:5px;vertical-align:top}.manual-other-doc{display:none}.manual-hero{padding:34px 0 28px}.manual-hero h1{font-size:34px}.manual-search-summary{margin-top:12px}}
@media(max-width:480px){.manual-shell{padding:0 14px 28px}.manual-nav .brand{font-size:12px;letter-spacing:1.3px;gap:8px}.manual-nav .brand-mark{transform:skew(-14deg) scale(.8)}.manual-nav-links{gap:12px;font-size:11px}.manual-content{padding:12px 17px 30px}.manual-content .manual-h1{font-size:22px;margin-top:36px}.manual-content .manual-h2{font-size:17px}.manual-content p,.manual-content ul,.manual-content ol{font-size:12px}.manual-document-head{padding:11px 17px}.manual-document-head span:last-child{display:none}.manual-document-footer{padding:14px 17px}.manual-document-footer>span{display:none}.manual-document-footer a{margin-left:auto}.manual-table-wrap table{font-size:10px}.manual-table-wrap th,.manual-table-wrap td{padding:8px}}
</style>
