// 这个浏览器参加过哪些房间：room_id → 房间 token。回放列表靠它认出"这场是我打过的"，
// 删除记录时不必再问 token。token 本来就显示在对局页里，存在本机不算多泄露什么。
const STORAGE_KEY = 'gq_room_tokens'
const KEEP = 60

function load(): Record<string, string> {
  try {
    const parsed = JSON.parse(localStorage.getItem(STORAGE_KEY) || '{}')
    return parsed && typeof parsed === 'object' ? parsed as Record<string, string> : {}
  } catch {
    return {}
  }
}

function save(tokens: Record<string, string>) {
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(tokens))
  } catch { /* 隐私模式下写不了：只是下次要重新输入 token，不影响对局 */ }
}

export function rememberRoomToken(roomID: string, token: string) {
  if (!roomID || !token) return
  const tokens = load()
  if (tokens[roomID] === token) return
  tokens[roomID] = token
  // 只留最近记下的若干场：老的先删，免得这份本地记录无限长。
  const ids = Object.keys(tokens)
  for (const id of ids.slice(0, Math.max(0, ids.length - KEEP))) delete tokens[id]
  save(tokens)
}

export function knownRoomToken(roomID: string): string {
  return load()[roomID] || ''
}

export function forgetRoomToken(roomID: string) {
  const tokens = load()
  if (!(roomID in tokens)) return
  delete tokens[roomID]
  save(tokens)
}
