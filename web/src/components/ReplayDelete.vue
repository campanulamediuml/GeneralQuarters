<script setup lang="ts">
import { computed, ref } from 'vue'
import { api } from '../api'
import { forgetRoomToken, knownRoomToken } from '../roomTokens'

// 删除一场对局连同它的回放记录。房间和回放是同一份记录，所以没打完的对局也能删；
// 删除不可恢复，必须先确认。
const props = defineProps<{ roomId: string; online?: number }>()
const emit = defineEmits<{ deleted: [roomID: string] }>()

const open = ref(false)
const busy = ref(false)
const error = ref('')
// 本浏览器参加过这场对局时 token 已保存在本机，确认即可；否则由玩家补填。
const token = ref('')
const remembered = computed(() => Boolean(knownRoomToken(props.roomId)))

function request() {
  token.value = ''
  error.value = ''
  open.value = true
}

function cancel() {
  if (!busy.value) open.value = false
}

async function confirm() {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    await api.deleteRoom(props.roomId, token.value.trim() || knownRoomToken(props.roomId))
    forgetRoomToken(props.roomId)
    open.value = false
    emit('deleted', props.roomId)
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '删除失败'
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <button type="button" class="replay-delete-button" @click="request"><slot>删除</slot></button>
  <Teleport to="body">
    <div v-if="open" class="fleet-dialog" @click.self="cancel">
      <section class="fleet-modal error-modal" role="alertdialog" aria-modal="true" aria-label="确认删除对局">
        <header>
          <div><span class="section-kicker">DELETE RECORD</span><h2>确认删除这场对局？</h2></div>
          <button aria-label="关闭" :disabled="busy" @click="cancel">×</button>
        </header>
        <p class="error-modal-text">
          房间、回合快照和战报会被永久删除，无法恢复。
          <template v-if="online">这场对局还有 {{ online }} 名玩家在线，删除会立即把他们请出房间。</template>
        </p>
        <template v-if="!remembered">
          <p class="replay-delete-hint">这个浏览器没有保存该房间的 token。如果当前就在这场对局里，可以直接确认；否则请填写房间 token。</p>
          <input v-model="token" class="replay-delete-token" :disabled="busy" spellcheck="false" autocomplete="off" placeholder="房间 token，如 7K4M-9Q2X-6T8P" @keydown.enter="confirm">
        </template>
        <p v-if="error" class="error-modal-text replay-delete-error">{{ error }}</p>
        <footer class="error-modal-actions">
          <button type="button" class="reset-button" :disabled="busy" @click="cancel">取消</button>
          <button type="button" class="surrender-confirm-button" :disabled="busy" @click="confirm">{{ busy ? '正在删除…' : '确认删除' }}</button>
        </footer>
      </section>
    </div>
  </Teleport>
</template>

<style scoped>
/* 卡片里是文字链接的样子，回放页底栏里由那一侧的样式描边。 */
.replay-delete-button { border: 0; background: none; padding: 0; cursor: pointer; font: inherit; }
.replay-delete-hint { margin: -8px 0 10px; font-size: 12px; line-height: 1.7; color: #c9a98f; }
.replay-delete-token { width: 100%; margin-bottom: 20px; padding: 9px 12px; border: 1px solid #6b4a42; background: #0b1b20; color: #efc8c1; font-size: 13px; letter-spacing: 1px; outline: none; }
.replay-delete-token:focus { border-color: #e29286; }
.replay-delete-error { margin: 0 0 20px; color: #e29286; }
</style>
