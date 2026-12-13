<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api } from '../api'
import ReplayDelete from '../components/ReplayDelete.vue'
import type { ReplayInfo } from '../types'

const replays = ref<ReplayInfo[]>([])
const loading = ref(true)
const error = ref('')
const scenarioNames: Record<string, string> = {
  _coral_real: '珊瑚海 · 1942年5月',
  _midway: '中途岛 · 1942年6月',
  _santa_cruz: '圣克鲁斯 · 1942年10月',
  _marianas: '马里亚纳 · 1944年6月（架空）',
  _marianas_historical: '马里亚纳 · 1944年6月（历史编成）',
  _symmetric: '对称海域 · 1943年',
}

function scenarioName(replay: ReplayInfo) {
  return scenarioNames[replay.scenario_id] || replay.scenario_id
}

function formatTime(value: string) {
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString('zh-CN', { hour12: false })
}

// 还有玩家连在房间里：删除会直接把他们请出去，确认框里要说清楚。
function onlinePlayers(replay: ReplayInfo) {
  return (replay.players || []).filter((player) => player.connected).length
}

async function load() {
  loading.value = true
  error.value = ''
  try {
    replays.value = (await api.replays()).replays || []
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '读取回放列表失败'
  } finally {
    loading.value = false
  }
}

function forget(roomID: string) {
  replays.value = replays.value.filter((replay) => replay.room_id !== roomID)
}

onMounted(load)
</script>

<template>
  <main class="replay-list-page">
    <nav class="replay-list-nav">
      <RouterLink class="brand" to="/">
        <span class="brand-mark" aria-hidden="true"><i></i><i></i><i></i></span>
        <span>GENERAL QUARTERS</span>
      </RouterLink>
      <RouterLink class="replay-list-back" to="/">← 返回作战室</RouterLink>
    </nav>

    <section class="replay-list-content">
      <header class="replay-list-heading">
        <div>
          <span class="section-kicker">BATTLE ARCHIVE</span>
          <h1>观看回放</h1>
          <p>以全知观战视角重新查看最近对局，逐回合推进战场与战报。没打完的对局也会列在这里，可以删除。</p>
        </div>
        <button :disabled="loading" @click="load">刷新列表</button>
      </header>

      <p v-if="error" class="replay-list-error">{{ error }}</p>
      <div v-if="loading" class="replay-list-empty">正在读取对局历史…</div>
      <div v-else-if="!replays.length" class="replay-list-empty">
        <strong>还没有可观看的对局</strong>
        <span>创建并加入一场游戏后，对局会自动出现在这里。</span>
        <RouterLink to="/">创建游戏 →</RouterLink>
      </div>
      <div v-else class="replay-grid">
        <article v-for="replay in replays" :key="replay.room_id" class="replay-card">
          <RouterLink class="replay-card-link" :to="`/replay/${replay.room_id}`">
            <header>
              <span>{{ scenarioName(replay) }}</span>
              <b>T{{ replay.turn }}</b>
            </header>
            <div class="replay-commanders">
              <div v-for="player in replay.players" :key="player.id" :class="`commander-${player.faction.toLowerCase()}`">
                <small>{{ player.faction === 'A' ? '美军' : '日军' }}</small>
                <strong>{{ player.name }}</strong>
              </div>
            </div>
            <dl>
              <div><dt>最新进度</dt><dd>第 {{ replay.turn }} 回合</dd></div>
              <div><dt>最近活动</dt><dd>{{ formatTime(replay.updated_at) }}</dd></div>
            </dl>
          </RouterLink>
          <footer>
            <code>{{ replay.room_id }}</code>
            <div class="replay-card-actions">
              <ReplayDelete :room-id="replay.room_id" :online="onlinePlayers(replay)" @deleted="forget">删除</ReplayDelete>
              <RouterLink class="replay-card-open" :to="`/replay/${replay.room_id}`">进入回放 →</RouterLink>
            </div>
          </footer>
        </article>
      </div>
    </section>
  </main>
</template>

<style scoped>
.replay-list-page{min-height:100vh;padding:0 6vw 60px;background:radial-gradient(circle at 15% 25%,#16303966,transparent 38%),#091418}
.replay-list-nav{height:88px;display:flex;align-items:center;justify-content:space-between;border-bottom:1px solid #ffffff13}
.replay-list-back{color:#9fb2b2;font-size:12px}
.replay-list-back:hover{color:var(--gold)}
.replay-list-content{max-width:1240px;margin:0 auto;padding-top:48px}
.replay-list-heading{display:flex;align-items:flex-end;justify-content:space-between;gap:20px;margin-bottom:30px}
.replay-list-heading h1{margin:9px 0 10px;font-size:36px}
.replay-list-heading p{margin:0;color:#8fa5a7;font-size:13px}
.replay-list-heading button{padding:9px 15px;border:1px solid #49636b;background:#142a31;color:#b7ccca;font-size:11px}
.replay-list-heading button:hover{border-color:var(--gold);color:var(--gold)}
.replay-grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(320px,1fr));gap:14px}
.replay-card{display:flex;flex-direction:column;min-height:230px;padding:18px;border:1px solid #304a52;background:linear-gradient(145deg,#14272df5,#0f2025f5);transition:.18s}
.replay-card:hover{border-color:var(--gold);transform:translateY(-2px);box-shadow:0 12px 30px #0004}
.replay-card-link{display:block;flex:1;color:inherit}
.replay-card-link>header{display:flex;justify-content:space-between;gap:12px;color:#c8d8d3;font-size:13px}
.replay-card-link>header b{color:var(--gold);font:600 18px 'Rajdhani',sans-serif}
.replay-commanders{display:grid;grid-template-columns:1fr 1fr;gap:8px;margin:20px 0}
.replay-commanders>div{display:flex;flex-direction:column;gap:4px;padding:10px;background:#0a191e88;border-left:2px solid}
.replay-commanders small{font-size:9px;opacity:.7}
.replay-commanders strong{font-size:12px;font-weight:500;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.commander-a{border-color:#5eb5c8!important;color:#9fd7ea}
.commander-b{border-color:#d77c6c!important;color:#f0b3a6}
.replay-card dl{display:flex;flex-direction:column;gap:7px;margin:0}
.replay-card dl div{display:flex;justify-content:space-between;gap:12px;font-size:10px}
.replay-card dt{color:#718d92}
.replay-card dd{margin:0;color:#a9bfbb;text-align:right}
.replay-card>footer{display:flex;justify-content:space-between;align-items:center;gap:12px;margin-top:auto;padding-top:16px;border-top:1px solid #2a4147;color:var(--gold);font-size:11px}
.replay-card code{color:#58767b;font-size:9px}
.replay-card-actions{display:flex;align-items:center;gap:14px}
.replay-card-actions :deep(.replay-delete-button) { color:#7f969a;font-size:11px;padding:2px 0 }
.replay-card-actions :deep(.replay-delete-button:hover) { color:#efaaa1;text-decoration:underline }
.replay-card-open:hover{text-decoration:underline}
.replay-list-empty{display:flex;flex-direction:column;align-items:center;justify-content:center;gap:10px;min-height:300px;border:1px dashed #304a52;color:#829a9c;font-size:13px}
.replay-list-empty strong{color:#c8d8d3;font-size:16px}
.replay-list-empty a{margin-top:8px;color:var(--gold)}
.replay-list-error{padding:12px;border:1px solid #8d5048;color:#efaaa1;background:#6e302c44;font-size:12px}
@media(max-width:600px){.replay-list-page{padding:0 20px 40px}.replay-list-nav{height:72px}.replay-list-nav .brand{font-size:13px;letter-spacing:1px}.replay-list-content{padding-top:30px}.replay-list-heading{align-items:flex-start}.replay-list-heading h1{font-size:29px}.replay-list-heading p{line-height:1.7}.replay-list-heading button{flex:none}.replay-grid{grid-template-columns:1fr}}
</style>
