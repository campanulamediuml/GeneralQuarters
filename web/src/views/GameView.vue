<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { adoptPushedView, api, attachRoomSocket, handleRoomSocketMessage, onPushedState } from '../api'
import { rememberRoomToken } from '../roomTokens'
import type { AirCombatReport, AirTask, GameView, Order, ReconHeading, StrikePreview, StrikeTarget, Unit } from '../types'
import { contactCapitalsLabel, contactIntelLabel, contactSizeLabel, groupFleets, type FleetGroup } from '../fleet'
import HexPanel from '../components/HexPanel.vue'
import { airfieldContactStatus, coastalGunHint, formatCoastalGuns } from '../airfields'
import { applyDisplay, label } from '../display'
import { shipDamageBadges, shipDamageDetailLabels, shipHitRecordLabels } from '../shipDamage'
import { contentImageURL } from '../silhouette-masks'
import { airTaskTargetLabel } from '../strikeTargets'
import { airFormationTitle, airTaskSpeedLabel, groupAirFormationAircraft, isAirFormation } from '../airFormation'
import HexMap from '../components/HexMap.vue'
import MapLegend from '../components/MapLegend.vue'
import AirfieldCounter from '../components/AirfieldCounter.vue'
import ShipCard from '../components/ShipCard.vue'
import ShipCounter from '../components/ShipCounter.vue'
import AircraftCounter from '../components/AircraftCounter.vue'
import AviationPanel from '../components/AviationPanel.vue'
import ResultsPanel from '../components/ResultsPanel.vue'
import AirCombatPanel from '../components/AirCombatPanel.vue'

const props = defineProps<{ roomID: string }>()
const router = useRouter()
const state = ref<GameView | null>(null)
const fullscreenSupported = ref(false)
const fullscreenActive = ref(false)
const fullscreenError = ref('')
const selectedID = ref('')
const shipDetailOpen = ref(false)
const selectedAirTaskID = ref('')
const strikeTargetTaskID = ref('')
const strikeRetaskKind = ref<'' | 'attack' | 'transfer'>('')
// 地图上点开的编队牌：打击/转场编队离场后从整编栏撤走，详情和操作都在这里。
const mapAirTaskID = ref('')
// 打击编队的预计时间弹窗：目标还没下发时是"确认/取消"，卡片上的"！返航时间在夜间"标记重新打开的是只读查看。
const strikeEtaTaskID = ref('')
// 选目标的确认弹窗：点地图只向服务端要一份只读预估（api.strikePreview），
// 点"确认"才下发选目标命令；"取消"什么都不发，编队保持原状（准备打击的仍是准备打击）。
// radio：编队已经在空中，确认后走无线电改目标（RETARGET_AIR），结算时才判定成败。
type StrikeTargetDraft = { taskID: string; coord: string; targetFleetID: string; radio: boolean; staged: boolean; preview: StrikePreview }
const strikeTargetDraft = ref<StrikeTargetDraft | null>(null)
const menuCoord = ref('')
const fleetChoiceCoord = ref('')
const inspectedAirfieldID = ref('')
const mergeSourceID = ref('')
const movingMemberIDs = ref<string[]>([])
const draftAssignments = ref<Record<string, string>>({})
const activePanel = ref<'map' | 'rules' | 'settings' | 'aviation' | 'airCombat' | 'log' | 'results' | 'submarines'>('map')
const activeAirCombat = ref<AirCombatReport | null>(null)
const counterSide = ref<'front' | 'back'>('front')
// 舰队详情面板可以收起兵牌：只留标题和按钮那一行，把地图让出来。
const fleetCardsCollapsed = ref(false)
const aviationFocusID = ref('')
const aviationFleetID = ref('')
// 选中的机场（机场与舰队共用航空界面，靠它切换数据源）
const selectedAirfieldID = ref('')
const loading = ref(true)
const actionBusy = ref(false)
const error = ref('')
// 挂载错配提示：不拦命令，只在拖进任务栏/改目标后浮一条，玩家不理它也会自己消失。
const loadoutHint = ref('')
const dismissedEntryNoticeID = ref(0)
function showLoadoutHint(text: string) {
  loadoutHint.value = text
}
const socketStatus = ref<'connecting' | 'online' | 'offline'>('connecting')
const copied = ref(false)
let socket: WebSocket | undefined
let stateRequest = 0
let reconnectTimer: ReturnType<typeof setTimeout> | undefined
let reconnectDelay = 1000
// 已经播过的最后一份战报。要跟着"这个房间 + 这个浏览器标签页"走：
//   - 只放内存里：WebSocket 重连（loadState）时还在，但整页刷新就丢了，会重播；
//   - 放 sessionStorage：刷新也不重播，关掉标签页自然清掉，不影响旁观别人的对局。
const combatSeenKey = 'gq:combat-seen:' + (typeof window === 'undefined' ? '' : window.location.pathname)
const entryNoticeSeenKey = 'gq:entry-notice-dismissed:' + (typeof window === 'undefined' ? '' : window.location.pathname)
function readSeenCombat(): string {
  try { return sessionStorage.getItem(combatSeenKey) || '' } catch { return '' }
}
// 本标签页已经播过的战报 id 集合。
// 只靠"上一份 id 在哪"会漏播：服务端只留最近 20 份战报，一次几百架的大空袭
// 一回合就可能产出 20 份以上（拦截、各波空袭、对地各算一份），
// 上一份 id 滚出窗口之后，客户端会把整批新战报当成"窗口动过"直接丢掉。
const seenCombatIDs = new Set<string>()
function rememberCombat(id: string) {
  lastAirCombatID = id
  seenCombatIDs.add(id)
  try { sessionStorage.setItem(combatSeenKey, id) } catch { /* 隐私模式：退化成内存记录 */ }
}
let lastAirCombatID = readSeenCombat()

const ownUnits = computed(() => state.value?.units.filter((unit) => unit.faction === state.value?.you.faction) || [])
const fleets = computed(() => state.value?.fleets || [])
const ownFleets = computed(() => fleets.value.filter((fleet) => fleet.faction === state.value?.you.faction))
// —— 潜艇（【猎杀潜航】模块）——
// 部署阶段服务端只下发本方的可部署潜艇；开战后只剩被本方发现并追踪的敌方潜艇。
const submarineUnits = computed(() => state.value?.submarines || [])
const deployableSubmarines = computed(() => submarineUnits.value.filter((sub) => !sub.discovered))
const undeployedSubmarineCount = computed(() => deployableSubmarines.value.filter((sub) => !sub.deployed).length)
// 正在等玩家点海图摆位的那艘潜艇：非空时，下一次点海图就是给它选位置。
const subPlacementID = ref('')
const placingSubmarine = computed(() => deployableSubmarines.value.find((sub) => sub.id === subPlacementID.value))
const subBattles = computed(() => state.value?.sub_battles || [])
// 开战之后潜艇列表只剩敌情，悬着的摆位状态一起清掉。
watch(() => state.value?.phase, (phase) => {
  if (phase !== 'deploy') {
    subPlacementID.value = ''
    if (activePanel.value === 'submarines') activePanel.value = 'map'
  }
})
const strikeTargets = computed<StrikeTarget[]>(() => {
  const fleets_ = fleets.value.filter((fleet) => fleet.faction !== state.value?.you.faction).map((fleet) => ({
    coord: fleet.coord,
    fleet_id: fleet.fleet_id,
    label: `${contactIntelLabel(fleet) || '敌方舰队'} · ${fleet.count}艘 · ${fleet.coord}${fleet.contact_level ? ` · 情报${fleet.contact_level}` : ''}`,
    count: fleet.count,
    contact_level: fleet.contact_level,
  }))
  // 敌方机场位置永远公开；己方机场有敌方物资时也可作为清滩目标。
  const airfields_ = airfields.value
    .filter((airfield) => airfield.faction !== state.value?.you.faction || (airfield.enemy_supplies || 0) > 0)
    .map((airfield) => {
      const clearing = airfield.faction === state.value?.you.faction
      return {
        coord: airfield.coord,
        airfield_id: airfield.id,
        label: clearing
          ? `${airfield.name} · 清滩物资 ${airfield.enemy_supplies} · ${airfield.coord}`
          : `${airfield.contact_level >= 3 ? airfield.name : '敌方机场'} · ${airfield.type === 'seaplane' ? `${airfield.runways}水上起降位` : airfield.runways > 0 ? `${airfield.runways}跑道` : '空机场'}${airfield.supplies ? ` · 基地物资 ${airfield.supplies}` : ''} · ${airfield.coord}`,
        count: 0,
        contact_level: (airfield.contact_level || 1) as 1 | 2 | 3 | 4,
      }
    })
  return [...fleets_, ...airfields_]
})
const selectedUnit = computed(() => (state.value?.units || []).find((unit) => unit.id === selectedID.value))
const selectedFleet = computed(() => ownFleets.value.find((fleet) => fleet.id === selectedID.value || fleet.members.some((unit) => unit.id === selectedID.value)))
// 舰队里的货：运输船，以及带上了物资的其他舰船（比如执行运输任务的驱逐舰）。
const selectedFleetTransports = computed(() => selectedFleet.value?.members.filter((member) => member.type === 'TRS' || member.card.cargo > 0) || [])
const selectedFleetCargo = computed(() => selectedFleetTransports.value.reduce((sum, member) => sum + (member.card.cargo || 0), 0))
// 敌方舰队只读查看：情报到 4 级时 members 里有完整编成，可以查看舰种和外部状态；
// 具体舰名不进入玩家侧展示。敌军面板里 1–3 级用一句话解释"现在能确认什么"，4 级才铺开兵牌。
function enemyIntelNote(fleet: FleetGroup) {
  const level = fleet.contact_level || 0
  const verify = fleet.contact_confirmed ? '（已复核）' : '（单机初报·未证实，舰数/舰种可能存在误差，建议补充侦察复核）'
  if (level <= 1) return `只确认这片海域有敌方舰影，规模与编成未知${verify}。`
  if (level === 2) return `估计为${contactSizeLabel(fleet.contact_size) || '未知规模'}，舰种与编成未知${verify}。`
  const capitals = contactCapitalsLabel(fleet.contact_capitals)
  return capitals ? `判明编成中有${capitals}，具体舰名与舰况未知${verify}。` : `判明有水面舰艇编成，暂未确认到主力舰${verify}。`
}

function observedDamageText(grade?: Unit['observed_damage']) {
  switch (grade) {
    case 'crippled':
      return '丧失战力'
    case 'heavy':
      return '重创'
    case 'light':
      return '轻伤'
    default:
      return '完好'
  }
}

const inspectedFleet = computed(() => fleets.value.find((fleet) => fleet.faction !== state.value?.you.faction && (fleet.id === selectedID.value || fleet.members.some((unit) => unit.id === selectedID.value))))
// 敌军面板的"查看损伤"开关：只有 4 级情报有意义（编成和舰况都已知）。
const enemyDamageOpen = ref(false)
watch(() => inspectedFleet.value?.fleet_id, () => { enemyDamageOpen.value = false })
// 己方面板的"查看损伤"开关：己方舰船不脱敏，直接列出真实生命、损伤明细和被命中记录。
const ownDamageOpen = ref(false)
watch(() => selectedFleet.value?.fleet_id, () => { ownDamageOpen.value = false })
function damageRows(members: Unit[]) {
  return members.map((member) => ({
    member,
    badges: shipDamageBadges(member),
    details: shipDamageDetailLabels(member),
    hits: shipHitRecordLabels(member),
    health: Math.max(0, Math.min(100, (member.strength / Math.max(1, member.max_strength)) * 100)),
  }))
}
const enemyDamageRows = computed(() => damageRows(inspectedFleet.value?.members || []))
const ownDamageRows = computed(() => damageRows(selectedFleet.value?.members || []))
function openOwnDamageCard(unit: Unit) {
  selectedAirTaskID.value = ''
  inspectedAirfieldID.value = ''
  selectedID.value = unit.id
  // 损伤清单里点航母也开角色卡，而不是像兵牌那样跳去航空作业：玩家点进来就是看战损的。
  shipDetailOpen.value = true
}
const canOpenAviation = computed(() => Boolean(selectedFleet.value?.members.some((unit) => unit.card.hangar_capacity > 0)) || Boolean(selectedAirfield.value))
// 地图上可见的机场（己方全部 + 已侦察发现的敌方机场）
const airfields = computed(() => state.value?.airfields || [])
const myAirfields = computed(() => state.value?.ground_air || [])
const selectedAirfield = computed(() => myAirfields.value.find((airfield) => airfield.unit_id === selectedAirfieldID.value))
const inspectedAirfield = computed(() => airfields.value.find((airfield) => airfield.id === inspectedAirfieldID.value) || null)
const aviationFleetId = computed(() => (selectedAirfield.value ? selectedAirfield.value.unit_id : aviationFleetID.value))
const aviationCarriers = computed(() => (selectedAirfield.value ? groundCarrierView() : state.value?.aviation))
const groundTasks = computed(() => state.value?.ground_tasks || [])
const groundAircraft = computed(() => state.value?.ground_aircraft || [])
const groundAircraftByID = computed(() => new Map(groundAircraft.value.map((aircraft) => [aircraft.id, aircraft])))
// 把机场整备状态投影成航空面板认识的 CarrierAirStatus，二者共用同一套界面
function groundCarrierView() {
  const carriers = myAirfields.value.map((airfield) => ({
    unit_id: airfield.unit_id,
    name: airfield.name,
    type: airfield.type,
    hangar_used: airfield.hangar_used,
    hangar_capacity: airfield.hangar_capacity || 0,
    deck_length: airfield.runways,
    deck_capacity: airfield.max_runways,
    deck_used: airfield.aircraft.filter((item) => ['deck', 'ready', 'recovery'].includes(item.status)).length,
    launch_used: 0,
    operation: '' as const,
    elevators: [],
    aircraft: airfield.aircraft.map((item) => Object.assign({}, item, groundAircraftByID.value.get(item.id), { carrier_id: airfield.unit_id, name: item.model, launched: false, returning: Boolean(item.returning) }) as unknown as import('../types').AirUnit),
  }))
  // 任务携带所属机场（fleet_id），航空面板据此按机场过滤
  return { carriers, tasks: (groundTasks.value || []).map((task) => ({ ...task, fleet_id: task.carrier_id || task.carrier_ids?.[0] || '' })) }
}
function selectAirfield(airfieldID: string) {
  selectedAirfieldID.value = airfieldID
  selectedID.value = ''
  inspectedAirfieldID.value = ''
  shipDetailOpen.value = false
  openAviation(airfieldID)
}

// 点敌方机场算子：只读查看当前战损，不改变任何状态。
function inspectAirfield(airfieldID: string) {
  const airfield = airfields.value.find((item) => item.id === airfieldID)
  if (!airfield || airfield.faction === state.value?.you.faction) return
  selectedAirfieldID.value = ''
  selectedID.value = ''
  selectedAirTaskID.value = ''
  mapAirTaskID.value = ''
  shipDetailOpen.value = false
  inspectedAirfieldID.value = airfieldID
}
const fleetPanelBottom = computed(() => {
  if (!state.value || !selectedFleet.value) return false
  const row = Number(selectedFleet.value.coord.slice(0, 2))
  return row <= Math.ceil(state.value.map.rows / 2)
})
const selectedAirTask = computed(() => state.value?.aviation.tasks.find((task) => task.id === selectedAirTaskID.value || task.aircraft_ids.includes(selectedAirTaskID.value)))
const selectedReconSector = computed(() => selectedAirTask.value?.recon_sectors?.find((sector) => sector.aircraft_id === selectedAirTaskID.value))
const distanceReference = computed(() => selectedReconSector.value?.distance_reference || selectedAirTask.value?.distance_reference || selectedFleet.value?.distance_reference)
// 距离环的原点：优先侦察扇面/空中编队，其次选中舰队。前端按这个原点把整张图的
// hex 距离现算出来，不再受服务端 8 格的限制。
const distanceOrigin = computed(() => {
  const sector = selectedReconSector.value
  if (sector) return sector.current_coord || sector.origin_coord || ''
  const task = selectedAirTask.value
  if (task) return task.current_coord || ''
  return selectedFleet.value?.coord || ''
})
// —— 地图上的编队牌 ——
// 打击编队离场后从整编栏里撤走，编队的机型、状态、目标以及改目标/召回
// 全部集中到地图上这张牌上：玩家在地图上看到它在哪，就直接在那操作。
const mapAirTask = computed<AirTask | undefined>(() => {
  const id = mapAirTaskID.value
  if (!id) return undefined
  const task = (state.value?.aviation.tasks || []).find((item) => item.id === id) ?? (state.value?.ground_tasks || []).find((item) => item.id === id)
  return isAirFormation(task) ? task : undefined
})
// 每支空中编队每回合只有一次无线电机会（规则书 601 行）：发出即消耗，失败也算用掉。
const mapAirTaskRadio = computed(() => (state.value?.radio_tasks || []).find((item) => item.task_id === mapAirTaskID.value))
// 无线电命令是"回合结算时判定"的：下达后先挂在本回合命令列表里，
// 成功率和是否用掉都等结算。挂上之后按钮要停手，不然同一条命令会发两遍。
const mapAirTaskPending = computed(() => (state.value?.orders || []).find((order) => order.task_id === mapAirTaskID.value && ['RECALL_AIR', 'RETASK_AIR', 'RETARGET_AIR'].includes(order.type)))
const mapAirTaskPendingText = computed(() => {
  const order = mapAirTaskPending.value
  if (!order) return ''
  if (order.type === 'RECALL_AIR') return '已下达无线电召回 · 回合结算时判定'
  if (order.type === 'RETASK_AIR') return `已下达无线电改令 → ${order.task_kind || ''} · 回合结算时判定`
  return `已下达无线电改目标 → ${order.coord || ''} · 回合结算时判定`
})
const mapAirTaskRadioTitle = computed(() => {
  const radio = mapAirTaskRadio.value
  if (!radio) return '该编队不在空中，或已经没法通信'
  if (radio.used) return '本回合已经发过无线电，不能再通信'
  return `无线电：最近友军 ${radio.distance} hex，成功率 ${radio.chance}%`
})
// 混合编队标题不点名机型；机型、挂载和剩余航程由下面的合并卡展示。
const mapAirTaskTitle = computed(() => mapAirTask.value ? airFormationTitle(mapAirTask.value) : '')
const mapAirModelRows = computed(() => groupAirFormationAircraft(mapAirTask.value))
// 在空中的算子只写"出击中"不够用：往目标飞和往回飞都是 attack，只有 returning 能回答"在去还是在回"。
// 有效重防空由服务端按 doctrine 计算：美军总和 ÷ 2，日军总和 ÷ 4。
const selectedFleetHeavyAA = computed(() => selectedFleet.value?.effective_heavy_aa || 0)

const mapAirTaskPhase = computed(() => {
  const task = mapAirTask.value
  if (!task) return ''
  if (task.phase === 'recovering') return `回收中 · ${task.airborne_count}/${task.aircraft_ids.length} 仍在空中`
  // 返航要排在阶段前面：召回之后编队还是"已离场/任务执行中"的阶段，
  // 但玩家最需要知道的是它已经在往回飞了。
  if (task.returning) return task.cannot_land ? '返航中 · 目标机库已满' : '任务完成，返航中'
  if (task.phase === 'assembling') return '舰队上空等待编队'
  if (task.phase === 'launching') return '编队离场 · 出击中'
  if (task.cannot_land) return '目标机库已满，无法降落'
  return '出击中'
})
const mapAirTaskTarget = computed(() => {
  const task = mapAirTask.value
  if (!task) return ''
  if (!task.target_coord) return task.staged ? '未选目标 · 准备打击' : '未设置'
  return airTaskTargetLabel(task, strikeTargets.value)
})
// 起飞位置：任务卡上要能回答"这队飞机是从哪儿起飞的"。
// 以前只给当前坐标和目标，航母上起飞的 CAP/掩护看在眼里就是"坐标 = 母舰"，不知道出发点。
const mapAirTaskOrigin = computed(() => {
  const task = mapAirTask.value
  if (!task) return ''
  return task.origin_coord || '—'
})
const fleetChoices = computed(() => ownFleets.value.filter((fleet) => fleet.coord === fleetChoiceCoord.value))
const menuFleets = computed(() => groupFleets(ownUnits.value.filter((unit) => unit.coord === menuCoord.value).map((unit) => ({ ...unit, fleet_id: draftAssignments.value[unit.id] || unit.fleet_id })), []))
const mergeSource = computed(() => menuFleets.value.find((fleet) => fleet.fleet_id === mergeSourceID.value))
// 整编草稿的护航自检：服务端才是权威，这里只是提前把不合规的编队标出来，
// 免得玩家点“应用整编”才被拒。配额和规则书一致：每艘航母 1 艘护航、每 2 艘运输船 1 艘。
const draftEscortShortfall = computed(() => {
  const result: Record<string, { need: number; escorts: number }> = {}
  for (const fleet of menuFleets.value) {
    const carriers = fleet.members.filter((unit) => ['CV', 'CVL', 'CVE'].includes(unit.type)).length
    const transports = fleet.members.filter((unit) => unit.type === 'TRS').length
    const escorts = fleet.members.length - carriers - transports
    const need = carriers + Math.ceil(transports / 2)
    if (escorts < need) result[fleet.fleet_id] = { need, escorts }
  }
  return result
})
const draftInvalid = computed(() => Object.keys(draftEscortShortfall.value).length > 0)
function displayEventText(text: string) {
  const faction = state.value?.you?.faction
  if (!faction) return text
  const enemy = faction === 'A' ? 'B' : 'A'
  const identities = new Map<string, string>()
  for (const unit of state.value?.units || []) {
    if (unit.faction === enemy) identities.set(unit.name, unit.type)
  }
  const losses = state.value?.losses?.[enemy]
  for (const ship of [...(losses?.ships || []), ...(losses?.crippled || [])]) identities.set(ship.name, ship.type)
  for (const wreck of state.value?.wreckages || []) {
    if (wreck.faction === enemy) identities.set(wreck.ship_name, wreck.ship_type)
  }
  return [...identities.entries()]
    .sort(([left], [right]) => right.length - left.length)
    .reduce((result, [name, type]) => name ? result.split(name).join(type) : result, text)
}
const orderedEvents = computed(() => [...(state.value?.events || [])].reverse().map((event) => ({ ...event, text: displayEventText(event.text) })))
// 新事件里出现"挂载不适合这个任务"就弹一条浮动提示：这类命令服务端照收，只是干不了活。
const lastLoadoutHintID = ref(0)
watch(() => state.value?.events?.at(-1), (event) => {
  if (!event || event.type !== 'air_loadout_mismatch' || event.id === lastLoadoutHintID.value) return
  lastLoadoutHintID.value = event.id
  showLoadoutHint(event.text)
})
const latestEntryNotice = computed(() => [...(state.value?.events || [])].reverse().find((event) => event.type === 'enemy_entry_reported'))
const entryNotice = computed(() => {
  const event = latestEntryNotice.value
  if (!event || event.id === dismissedEntryNoticeID.value) return ''
  try {
    if (sessionStorage.getItem(entryNoticeSeenKey) === String(event.id)) return ''
  } catch { /* 隐私模式下仅按当前页面的关闭状态去重 */ }
  return displayEventText(event.text)
})
function dismissEntryNotice() {
  const event = latestEntryNotice.value
  if (!event) return
  dismissedEntryNoticeID.value = event.id
  try { sessionStorage.setItem(entryNoticeSeenKey, String(event.id)) } catch { /* 隐私模式 */ }
}
const readyCount = computed(() => state.value?.players.filter((player) => player.ready).length || 0)

// 双人对局里对手还没进房时，ready 按钮应该直接禁用并说清楚原因，
// 而不是玩家点了才被服务端拒绝（或者更糟：一个人 ready 就把回合推进了）。
const waitingForOpponent = computed(() => {
  const view = state.value
  return Boolean(view) && !view!.solo && (view!.players?.length || 0) < 2
})

// 开局部署是双方共同阶段；进场部署只改变当前玩家的操作界面，全局仍在 battle。
const initialDeploying = computed(() => state.value?.phase === 'deploy')
const entryDeploying = computed(() => Boolean(state.value?.entry?.deploying))
const entryTurnLocked = computed(() => Boolean(state.value?.entry?.locked))
const deploying = computed(() => initialDeploying.value || entryDeploying.value)
const showMapHeader = computed(() => Boolean(state.value) && !activeAirCombat.value && (activePanel.value === 'map' || activePanel.value === 'submarines'))
const entryFleetLabel = computed(() => (state.value?.entry?.fleets || []).map((fleet) => fleet.name).join(' / '))

// 就绪即冻结：点"完成部署"那一刻，本回合的操作就锁死了（服务端同样拒绝任何命令），
// 界面只保留"看"：能选舰队、开角色卡、开日志，但拖不动、放不了飞机、改不了目标。
// 以前这里还能继续改（服务端会顺手把 ready 撤回），等于"准备"根本不算数。
// 部署阶段例外：拖动会自动把"部署完毕"撤回，所以不锁操作。
// 点过「部署完毕」和回合内「就绪」一样锁死操作：部署阶段没有可撤销的中间态。
// 战斗中确认进场也锁定本回合剩余作业，但仍可 ready 结束回合。
const locked = computed(() => Boolean(state.value?.you.ready || entryTurnLocked.value))

// 地图交互提示不再弹横幅（玩家嫌吵）：冷却回合数在舰队面板里已经写明，
// 拖动失败时最多在控制台留一条，不影响界面。
function mapNotice(text: string) {
  if (typeof localStorage !== 'undefined' && localStorage.getItem('gq_drag_debug') === '1') console.log('[gq map]', text)
}

// 命令失败改成弹窗：以前是一条常驻横幅，插在回合条和 OPERATIONAL MAP 之间，
// 一报错就把整张海图往下顶一截，而且没人关得掉，直到下一次操作成功才消失。
// 现在弹窗自己带关闭按钮，Esc 和点背景也能关，关掉就是清空。
function dismissError() {
  error.value = ''
  // 对局没了，这一页留着也没有意义：关掉提示就回首页。
  if (roomDeleted.value) void router.push('/')
}
// 对局被删除后不再重连：重连只会一遍遍撞上"房间不存在"。
const roomDeleted = ref(false)
function noteRoomDeleted(raw: string) {
  let message: { type?: string; error?: string }
  try {
    message = JSON.parse(raw)
  } catch {
    return
  }
  if (message?.type !== 'room_deleted') return
  roomDeleted.value = true
  if (reconnectTimer) clearTimeout(reconnectTimer)
  error.value = message.error || '这场对局已被删除'
}
function onErrorKeydown(event: KeyboardEvent) {
  if (event.key !== 'Escape') return
  if (error.value) {
    dismissError()
    return
  }
  if (surrenderConfirmOpen.value) {
    surrenderConfirmOpen.value = false
    return
  }
  // 选目标的确认弹窗按 Esc 等于取消：什么都不下发。
  if (strikeEtaOpen.value) {
    dismissStrikeEta()
    return
  }
  // 得分明细也是弹窗，Esc 一样能关，和报错弹窗保持同一套手感。
  if (scoreDetailOpen.value) scoreDetailOpen.value = false
}

// 剧本时间线：顶部时钟直接标出"现在能不能整备/放飞"，因为放飞窗口只有几回合，
// 玩家靠回合号推算 05:20/19:40 很容易整组错过去。
// 战果分：剧本声明了 kind:"score" 目标才计分。以前侧栏写死 "0 : 0 / 沙盒不计分"，
// 换到珊瑚海这种按战果计分的剧本时，玩家打了整场也看不到自己拿了几分。
const hasScoreObjective = computed(() => (state.value?.objectives || []).some((objective) => objective.kind === 'score'))
const scoreBoard = computed(() => {
  const scores = state.value?.scores || {}
  const mine = state.value?.you?.faction || 'A'
  const other = mine === 'A' ? 'B' : 'A'
  return { mine: Number(scores[mine] ?? 0), enemy: Number(scores[other] ?? 0) }
})
function formatVP(value: number): string {
  return Number.isInteger(value) ? String(value) : value.toFixed(2).replace(/0+$/, '').replace(/\.$/, '')
}

// 侧栏比分：侧栏只有 64 像素宽，比分一带小数（“93 : 43.5”）或上了三位数就放不下，伸出侧栏的部分会被裁掉。
// 手机上这一行用的还是系统字体，各家宽度不一样，所以不能只靠调小字号：放不下时按文字宽度缩小，
// 做法同兵牌舰名（ShipCounter.vue 的 fitShipName）。
const vpScoreMinSize = 9
const vpScore = ref<HTMLElement | null>(null)
const vpScoreSize = ref(0)
const vpScoreText = computed(() => `${formatVP(scoreBoard.value.mine)} : ${formatVP(scoreBoard.value.enemy)}`)

async function fitVPScore() {
  vpScoreSize.value = 0
  await nextTick()
  const el = vpScore.value
  if (!el) return
  // 不溢出时 scrollWidth 恒等于 clientWidth，量不出文字宽度：先看是不是真的溢出。
  if (el.scrollWidth <= el.clientWidth) return
  const base = parseFloat(getComputedStyle(el).fontSize) || 0
  // 这一行左对齐、只向右溢出，scrollWidth 就是文字宽。这几个都是未缩放的布局值，可以直接比。
  let size = Math.max(vpScoreMinSize, Math.floor((base * el.clientWidth / el.scrollWidth) * 2) / 2 - 0.5)
  vpScoreSize.value = size
  await nextTick()
  // 取整和字体度量的误差：还溢出就再小半像素，直到放下或者缩到下限。
  while (size > vpScoreMinSize && el.scrollWidth > el.clientWidth) {
    size = Math.max(vpScoreMinSize, size - 0.5)
    vpScoreSize.value = size
    await nextTick()
  }
}
watch([vpScoreText, hasScoreObjective], fitVPScore, { flush: 'post' })

// 侧栏那个 VP 数字单独摆着像天降的：玩家击沉了什么自己清楚，但"这 1 分到底哪来的"
// 只能靠猜。明细弹窗把同一笔账摊开——击沉哪一艘、瘫了哪一艘、掉了多少架、投送有没有完成。
// 注意方向：己方的损失记在对方账上，所以两栏都写着"这笔是谁亏的"。
const scoreDetailOpen = ref(false)
const surrenderConfirmOpen = ref(false)
watch(() => state.value?.outcome?.reason, (reason) => {
  if (!reason) return
  surrenderConfirmOpen.value = false
  if (!activeAirCombat.value) activePanel.value = 'results'
})
const scoreDetail = computed(() => {
  const faction = state.value?.you?.faction || 'A'
  const other = faction === 'A' ? 'B' : 'A'
  const breakdown = state.value?.score_breakdown || {}
  const rows = (side: string) => (breakdown[side] || []).map((line) => ({ ...line, points: Number(line.points ?? 0) }))
  return { faction, other, mineRows: rows(faction), enemyRows: rows(other) }
})
// 条目前面那个小标签：损失的归属方 + 类型，一眼能看出分是从哪一侧漏出去的。
// 栏头已经写了"我方得分/对方得分"，所以标签只留"我方/敌方 + 怎么丢的"，短一截好排。
function scoreLineTag(line: { kind: string; faction: string }): string {
  if (line.kind === 'supply') return state.value?.scores_final ? '投送' : '投送 · 实时'
  const from = line.faction === scoreDetail.value.faction ? '我方' : '敌方'
  if (line.kind === 'crippled') return from + '·瘫痪'
  if (line.kind === 'aircraft') return from + '·航空'
  return from + '·击沉'
}

const clockWindowLabel = computed(() => {
  const clock = state.value?.clock
  if (!clock) return ''
  if (clock.night) return `夜间 · 只有水上飞机基地的水上飞机还能出动，${clock.service_start} 起恢复整备`
  if (!clock.service_open) return `${clock.service_start} 开始整备`
  if (!clock.launch_open) return `${clock.launch_start} 后放飞`
  return `放飞中 · ${clock.recover_by} 前回收`
})


// 空战/对舰/对地动画只在"新报告真的出现"时弹出。
// 首次载入把当前最新报告当作旧报告记下 id，刷新页面不会重播；
// WebSocket 推送、轮询和 ready 三条路径都走这里，任何一方结算都能触发。
// 一次结算可能同时产生"拦截 + 空袭"多份报告：以前只播最后一份，
// 前面那份（常常是真正的投弹结果）直接被吞掉，玩家以为没打中。
const combatQueue = ref<AirCombatReport[]>([])

function checkAirCombat(next: GameView, initial = false) {
  const reports = next.air_combats || []
  if (!reports.length) return false
  const latestID = reports[reports.length - 1].id
  if (initial) {
    rememberCombat(latestID)
    return false
  }
  // 只播没见过的报告：不依赖"上一份在数组里的位置"，因为窗口滚动会把它挤出去。
  const fresh = reports.filter((report) => !seenCombatIDs.has(report.id))
  if (!fresh.length) return false
  for (const report of fresh) rememberCombat(report.id)
  combatQueue.value.push(...fresh)
  // 正在播的那一份不能被打断：以前这里直接 playNext，props.report.id 一变动画就从头开始，
  // 一次结算出"拦截 + 空袭"两份报告时前一份播一半就跳掉，看起来像被卡掉。
  if (!activeAirCombat.value) playNextAirCombat()
  return true
}

function playNextAirCombat() {
  const nextReport = combatQueue.value.shift()
  if (!nextReport) {
    // 队列清空后必须把当前报告放掉：否则下一场结算会以为"上一份还在播"而永远排不进队列。
    activeAirCombat.value = null
    activePanel.value = state.value?.outcome ? 'results' : 'map'
    return
  }
  activeAirCombat.value = nextReport
  activePanel.value = 'airCombat'
}

// 播完（或玩家点关闭）就收尾：还有排队的战报就接着播，没有就回大地图。
// 动画播完不需要玩家再点一次"返回大地图"。
function closeAirCombat() {
  activeAirCombat.value = null
  playNextAirCombat()
}

function skipCombatAnimations() {
  combatQueue.value = []
  activeAirCombat.value = null
  activePanel.value = state.value?.outcome ? 'results' : 'map'
}

function baselineAirCombat(next: GameView) {
  const reports = next.air_combats || []
  for (const report of reports) rememberCombat(report.id)
}

async function loadState(initial = false) {
  const requestID = ++stateRequest
  if (initial) loading.value = true
  try {
    const next = await api.state(props.roomID)
    if (requestID !== stateRequest) return
    applyState(next, initial)
  } catch (cause) {
    if (requestID !== stateRequest) return
    error.value = cause instanceof Error ? cause.message : '同步失败'
    if (error.value.includes('请先创建') || error.value.includes('会话已失效')) await router.push('/')
  } finally {
    if (requestID === stateRequest) loading.value = false
  }
}

// applyState 把一份视图落到界面上：选中清理、战报动画、面板开关都在这里。
// 服务端推来的和客户端拉来的都走这一条路径——两边各写一套的话，行为会慢慢分叉。
//
// 推送是"就地打补丁"，多数时候 state.value 和传进来的就是同一个对象；
// 全量替换（首帧、重连）才是新对象。所以这里不比对版本号——判断"变了没有"
// 靠的是"这是不是一次补丁"，而不是某个数字。
function applyState(next: GameView, initial = false) {
  // 选中了谁、开着哪个菜单属于界面状态，不是局面状态：每次有新视图都检查
  // 目标还在不在（沉没/离开视野/落地），不在才清，在就不动。
  const stillSelected = Boolean(selectedID.value) && ((next.fleets || []).some((fleet) => fleet.id === selectedID.value || fleet.fleet_id === selectedID.value || fleet.members?.some((unit) => unit.id === selectedID.value)) || (next.units || []).some((unit) => unit.id === selectedID.value))
  if (!stillSelected) selectedID.value = ''
  const taskStillThere = Boolean(selectedAirTaskID.value) && (next.aviation?.tasks || []).some((task) => task.id === selectedAirTaskID.value || task.aircraft_ids?.includes(selectedAirTaskID.value))
  if (!taskStillThere) selectedAirTaskID.value = ''
  if (initial) {
    baselineAirCombat(next)
  } else if (checkAirCombat(next) && !activeAirCombat.value) {
    // 新战报开始在推过来的这一帧里播：结算完成后自动切到战报面板。
    activePanel.value = 'airCombat'
  }
  // 编队全部落地后任务就没了：编队牌跟着关掉，别留一张操作不了的残影。
  if (mapAirTaskID.value
    && !(next.aviation?.tasks || []).some((task) => task.id === mapAirTaskID.value)
    && !(next.ground_tasks || []).some((task) => task.id === mapAirTaskID.value)) {
    mapAirTaskID.value = ''
  }
  state.value = next
  // 记住这一局的房间 token：之后在回放列表里删除这场记录时不用再找 token。
  if (initial && next.join_token) rememberRoomToken(props.roomID, next.join_token)
  // 文案表跟着视图走：先装字典再渲染，界面不再自己写死枚举的中文。
  applyDisplay(next.display)
  // 交给补丁层的是 state.value 拿到的那个响应式代理，不是传进来的原始对象：
  // 补丁就地改属性，改在原始对象上 Vue 收不到通知，界面就不会更新。
  adoptPushedView(state.value)
}

// 命令提交后不再回拉状态：服务端接受之后会直接推一份新视图过来，界面由推送驱动。
// 少一次整份投影和一次来回，也少一条"拉和推看到的不一样"的分叉路径。
async function sendCommand(order: Order) {
  if (!state.value) return
  await api.command(props.roomID, state.value.turn, order)
}

function connectSocket() {
  socketStatus.value = 'connecting'
  const protocol = location.protocol === 'https:' ? 'wss' : 'ws'
  const current = new WebSocket(protocol + '://' + location.host + '/ws?room_id=' + encodeURIComponent(props.roomID))
  socket = current
  current.onopen = () => {
    if (socket !== current) return
    attachRoomSocket(current)
    socketStatus.value = 'online'
    reconnectDelay = 1000
    void loadState(!state.value)
  }
  current.onmessage = (event) => {
    if (socket !== current) return
    const raw = String(event.data)
    handleRoomSocketMessage(raw)
    noteRoomDeleted(raw)
  }
  current.onclose = () => {
    if (socket !== current) return
    attachRoomSocket(undefined)
    socketStatus.value = 'offline'
    if (roomDeleted.value) return
    if (reconnectTimer) clearTimeout(reconnectTimer)
    reconnectTimer = setTimeout(connectSocket, reconnectDelay)
    reconnectDelay = Math.min(reconnectDelay * 2, 10000)
  }
  current.onerror = () => current.close()
}

function selectMapUnit(unit: Unit) {
  if (strikeTargetTaskID.value) {
    void setStrikeTarget(unit.coord, unit.fleet_id)
    return
  }
  selectedAirTaskID.value = ''
  mapAirTaskID.value = ''
  inspectedAirfieldID.value = ''
  shipDetailOpen.value = false
  selectedID.value = unit.id
}

function selectAircraft(aircraftID: string) {
  // 点飞机 = 回到地图上的编队视角，同时解除机场选择，避免界面停留在机场。
  selectedAirfieldID.value = ''
  const task = state.value?.aviation.tasks.find((item) => item.id === aircraftID || item.aircraft_ids.includes(aircraftID))
  if (!task || task.phase === 'servicing' || task.phase === 'preparing') return
  selectedID.value = ''
  shipDetailOpen.value = false
  menuCoord.value = ''
  selectedAirTaskID.value = aircraftID
  activePanel.value = 'map'
}

// 岸轰提示：舰队本回合停在敌方机场 hex、停留满 1 回合、无混乱，即满足规则书 501 行条件
function shoreTargetFor(fleet: { fleet_id: string; coord: string; confusion?: number; members: { card: { gunnery: number; main_gun_count?: number } }[] }) {
  const stays = state.value?.fleet_stays || {}
  if (stays[fleet.fleet_id] !== fleet.coord) return ''
  if ((fleet.confusion || 0) > 0) return ''
  if (!fleet.members.some((member) => (member.card.main_gun_count || 0) > 0 || member.card.gunnery > 0)) return ''
  return airfields.value.find((airfield) => airfield.coord === fleet.coord && airfield.faction !== state.value?.you.faction)?.name || ''
}

function openAviation(fleetID?: string) {
  const targetFleetID = fleetID || selectedFleet.value?.fleet_id || ''
  if (!targetFleetID) return
  inspectedAirfieldID.value = ''
  // 从舰队进航空界面时必须清掉机场选择。以前 selectedAirfieldID 一旦被设上就一直留着，
  // 结果点过图拉吉之后再点任何舰队/飞机，打开的都还是图拉吉的界面。
  if (selectedAirfieldID.value && selectedAirfieldID.value !== targetFleetID) {
    selectedAirfieldID.value = ''
  }
  shipDetailOpen.value = false
  aviationFleetID.value = targetFleetID
  activePanel.value = 'aviation'
}

function selectFleetMember(unit: Unit) {
  selectedAirTaskID.value = ''
  inspectedAirfieldID.value = ''
  shipDetailOpen.value = false
  selectedID.value = unit.id
  if (unit.faction && unit.faction !== state.value?.you.faction) {
    // 敌方算子是只读情报：不管是不是航母都只开角色卡。以前点敌方航母会拿敌方
    // fleet_id 去开"航空作业"，面板打开是个空壳，还把己方选中的机场/编队带偏。
    shipDetailOpen.value = true
    return
  }
  const isCarrier = ['CV', 'CVL', 'CVE'].includes(unit.type)
  if (isCarrier || unit.card.hangar_capacity > 0) {
    aviationFocusID.value = unit.id
    openAviation(unit.fleet_id || unit.id)
  } else {
    shipDetailOpen.value = true
  }
}

function chooseStrikeTarget(taskID: string) {
  if (locked.value) return
  inspectedAirfieldID.value = ''
  selectedID.value = ''
  shipDetailOpen.value = false
  strikeRetaskKind.value = ''
  strikeTargetTaskID.value = taskID
  activePanel.value = 'map'
}

const strikeTargetLabel = computed(() => {
  const id = strikeTargetTaskID.value
  if (!id) return ''
  const task = (state.value?.aviation.tasks || []).find((item) => item.id === id) ?? (state.value?.ground_tasks || []).find((item) => item.id === id)
  return task?.name || id
})

// 正在选目标的编队是什么类型，决定提示语：转场选的是己方机场，打击选的是敌舰/机场，掩护选的是己方舰队/机场。
// 以前一律写"选择打击目标"，转场玩家点自己的机场时才完全看不出这一下该落在哪儿。
const strikeTargetSelection = computed(() => {
  const id = strikeTargetTaskID.value
  if (!id) return { kind: '', verb: '', hint: '' }
  const task = (state.value?.aviation.tasks || []).find((item) => item.id === id) ?? (state.value?.ground_tasks || []).find((item) => item.id === id)
  const targetKind = strikeRetaskKind.value || task?.kind
  if (targetKind === 'transfer') {
    // 转场航程 = 该任务飞机当前挂载的满油航程（副油箱 + 转场加成），编队里取最保守的一架。
    // 服务端只在还没起飞时按这个距离校验一次，所以先把上限摆给玩家看。
    const ranges = (task?.aircraft || []).map((item) => item.max_range || 0).filter((value) => value > 0)
    const limit = ranges.length ? Math.min(...ranges) : 0
    return { kind: 'transfer', verb: '选择转场目的地', hint: limit ? `点击可降落的机场或舰队 · 本队转场航程 ${limit} hex` : '点击可降落的机场或舰队' }
  }
  if (targetKind === 'cover') return { kind: 'cover', verb: '选择掩护对象', hint: '点击要掩护的己方舰队或机场' }
  return { kind: 'attack', verb: '选择打击目标', hint: '点击敌舰或机场；己方机场有敌方物资时可清滩' }
})

function cancelStrikeTarget() {
  strikeTargetTaskID.value = ''
  strikeRetaskKind.value = ''
  hexCoord.value = ''
  hexPanelMode.value = 'inspect'
  // 从地图上的编队牌点进"选目标"，取消后还得站在地图上；从整编栏进去的才回航空界面。
  activePanel.value = mapAirTaskID.value ? 'map' : 'aviation'
}

// 点地图上的编队牌：开/关编队详情。选目标的过程中点编队牌不算数，别把选目标打断。
function selectMapAirTask(taskID: string) {
  if (strikeTargetTaskID.value) return
  const task = (state.value?.aviation.tasks || []).find((item) => item.id === taskID) ?? (state.value?.ground_tasks || []).find((item) => item.id === taskID)
  if (!isAirFormation(task)) return
  inspectedAirfieldID.value = ''
  selectedID.value = ''
  shipDetailOpen.value = false
  menuCoord.value = ''
  mapAirTaskID.value = mapAirTaskID.value === taskID ? '' : taskID
  selectedAirTaskID.value = mapAirTaskID.value
}

async function recallMapAirTask() {
  const task = mapAirTask.value
  if (!task || actionBusy.value) return
  await airCommand('RECALL_AIR', [], { task_id: task.id })
}

// 改令同时需要新任务类型和新目标；选定类型后在地图上点选，再提交一次无线电命令。
function retaskMapAirTask() {
  const task = mapAirTask.value
  if (!task || actionBusy.value) return
  chooseStrikeTarget(task.id)
  strikeRetaskKind.value = task.kind === 'attack' ? 'transfer' : 'attack'
}

function retaskAviationTask(taskID: string, taskKind: 'attack' | 'transfer') {
  if (actionBusy.value) return
  chooseStrikeTarget(taskID)
  strikeRetaskKind.value = taskKind
}

// 空中的编队改目标要走无线电（RETARGET_AIR），会消耗该编队本回合的通信机会。
// 打击编队不在这里直接下发：先向服务端要一份只读预估，弹窗点"确认"才发命令（见 confirmStrikeTarget）。
async function setStrikeTarget(coord: string, targetFleetID = '') {
  const taskID = strikeTargetTaskID.value
  if (!taskID) return
  const task = state.value?.aviation.tasks.find((item) => item.id === taskID)
    ?? state.value?.ground_tasks?.find((item) => item.id === taskID)
  if (strikeRetaskKind.value) {
    await airCommand('RETASK_AIR', [], { task_id: taskID, task_kind: strikeRetaskKind.value, coord, target_fleet_id: targetFleetID || undefined })
    if (!error.value) cancelStrikeTarget()
    return
  }
  if (task?.kind === 'attack') {
    await previewStrikeTarget(task, coord, targetFleetID)
    return
  }
  await airCommand('SET_STRIKE_TARGET', [taskID], { coord, task_id: taskID, target_fleet_id: targetFleetID || undefined })
  if (!error.value) cancelStrikeTarget()
}

// 点完目标只拿预估，不动编队。预估被拒（没有情报、目标不在地图内）时和命令失败一样弹窗报错，停在选目标状态。
async function previewStrikeTarget(task: AirTask, coord: string, targetFleetID: string) {
  if (!state.value || actionBusy.value || locked.value) return
  actionBusy.value = true
  try {
    const preview = await api.strikePreview(props.roomID, { task_id: task.id, coord, target_fleet_id: targetFleetID || undefined })
    error.value = ''
    strikeTargetDraft.value = { taskID: task.id, coord: preview.coord, targetFleetID, radio: task.airborne_count > 0, staged: Boolean(task.staged), preview }
    // 选目标的地图提示先收起，弹窗盖在上面；取消后回到原来的面板。
    cancelStrikeTarget()
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '预估出击时间失败'
  } finally {
    actionBusy.value = false
  }
}

function dismissStrikeEta() {
  strikeTargetDraft.value = null
  strikeEtaTaskID.value = ''
}

// 弹窗点"确认"：到这里才真正下发选目标命令。
async function confirmStrikeTarget() {
  const draft = strikeTargetDraft.value
  if (!draft) {
    dismissStrikeEta()
    return
  }
  if (!state.value || actionBusy.value || locked.value) return
  actionBusy.value = true
  strikeTargetDraft.value = null
  try {
    const targetFleetID = draft.targetFleetID || undefined
    await sendCommand(draft.radio
      ? { type: 'RETARGET_AIR', task_id: draft.taskID, coord: draft.coord, target_fleet_id: targetFleetID }
      : { type: 'SET_STRIKE_TARGET', aircraft_id: draft.taskID, aircraft_ids: [draft.taskID], task_id: draft.taskID, coord: draft.coord, target_fleet_id: targetFleetID })
    error.value = ''
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '设置打击目标失败'
  } finally {
    actionBusy.value = false
  }
}

function selectHex(coord: string) {
  // 正在给潜艇选位置：这一下点击就是摆位，不弹"这一格有什么"的清单。
  if (subPlacementID.value && initialDeploying.value) {
    void placeSubmarine(coord)
    return
  }
  if (strikeTargetTaskID.value) {
    // 先列出这一格里能选谁，再落目标：同格既有舰队又有机场时，随手点一下就选错对象了。
    // 掩护同理——格里有己方舰队/机场就列出来点名（舰队带 target_fleet_id）；空 hex 由服务端拒绝并弹窗。
    const candidates = strikeCandidatesAt(coord)
    if (candidates.fleets.length || candidates.airfields.length) {
      selectedID.value = ''
      menuCoord.value = ''
      hexPanelMode.value = 'target'
      hexCoord.value = coord
      return
    }
    void setStrikeTarget(coord)
    return
  }
  if (navTargeting.value && selectedFleet.value) {
    void setAutoNav(coord)
    return
  }
  selectedAirTaskID.value = ''
  mapAirTaskID.value = ''
  inspectedAirfieldID.value = ''
  shipDetailOpen.value = false
  // 点格子先出"这一格有什么"清单：堆在同一格的舰队/编队/机场从这里挑，
  // 不再靠牌子错位去点，也不会点一支舰队把整格别的都盖住。
  if (hexContent(coord).length) {
    selectedID.value = ''
    menuCoord.value = ''
    hexPanelMode.value = 'inspect'
    hexCoord.value = coord
    return
  }
  hexCoord.value = ''
  hexPanelMode.value = 'inspect'
  selectedID.value = ''
  menuCoord.value = ''
}

function hexAirTasksFor(coord: string) {
  return [...(state.value?.aviation.tasks || []), ...groundTasks.value].filter((task) => isAirFormation(task) && task.current_coord === coord)
}

// 这一格里能点开的东西：舰队（含已侦察的敌舰队）、机场、飞行编队。
function hexContent(coord: string) {
  return [
    ...fleets.value.filter((fleet) => fleet.coord === coord),
    ...airfields.value.filter((airfield) => airfield.coord === coord),
    ...hexAirTasksFor(coord),
  ]
}

const hexCoord = ref('')
const hexPanelMode = ref<'inspect' | 'target'>('inspect')
// 选目标时的候选：打击挑敌方舰队/机场及可清滩的己方机场，转场挑自家机场/舰队。
function strikeCandidatesAt(coord: string) {
  const me = state.value?.you.faction
  const friendly = strikeTargetSelection.value.kind === 'transfer' || strikeTargetSelection.value.kind === 'cover'
  const matchFleet = (faction: string) => (friendly ? faction === me : faction !== me)
  const matchAirfield = (faction: string, supplies: number) => (friendly ? faction === me : faction !== me || supplies > 0)
  return {
    fleets: fleets.value.filter((fleet) => fleet.coord === coord && matchFleet(fleet.faction)),
    airfields: airfields.value.filter((airfield) => airfield.coord === coord && matchAirfield(airfield.faction, airfield.enemy_supplies || 0)),
  }
}
const hexFleets = computed(() => {
  const list = fleets.value.filter((fleet) => fleet.coord === hexCoord.value)
  return hexPanelMode.value === 'target' ? strikeCandidatesAt(hexCoord.value).fleets : list
})
const hexAirfields = computed(() => {
  const list = airfields.value.filter((airfield) => airfield.coord === hexCoord.value)
  return hexPanelMode.value === 'target' ? strikeCandidatesAt(hexCoord.value).airfields : list
})
const hexAirTasks = computed(() => hexAirTasksFor(hexCoord.value))
// 目标模式里不列空中编队：这一栏回答的是"打谁"，不是这一格里有什么。
const hexPanelTasks = computed(() => (hexPanelMode.value === 'target' ? [] : hexAirTasks.value))
const hexPanelHint = computed(() => {
  if (hexPanelMode.value !== 'target') return ''
  if (strikeRetaskKind.value) return strikeTargetSelection.value.verb + ' · 点一项提交无线电改令'
  if (strikeTargetSelection.value.kind === 'cover' || strikeTargetSelection.value.kind === 'transfer') {
    return strikeTargetSelection.value.verb + ' · 点一项直接生效'
  }
  return strikeTargetSelection.value.verb + ' · 点一项先看预计时间，确认后才生效'
})

function selectHexFleet(fleetID: string) {
  const coord = hexCoord.value
  const targeting = hexPanelMode.value === 'target'
  hexCoord.value = ''
  if (targeting) {
    void setStrikeTarget(coord, fleetID)
    return
  }
  const fleet = fleets.value.find((item) => item.fleet_id === fleetID)
  if (fleet) selectMapUnit(fleet)
}

function selectHexAirfield(airfieldID: string) {
  const coord = hexCoord.value
  const targeting = hexPanelMode.value === 'target'
  hexCoord.value = ''
  const airfield = airfields.value.find((item) => item.id === airfieldID)
  if (targeting) {
    // 打机场只提交坐标：服务端按目标格与滩头物资判定普通对地攻击或清滩。
    void setStrikeTarget(coord)
    return
  }
  if (!airfield) return
  if (airfield.faction === state.value?.you.faction) selectAirfield(airfield.id)
  else inspectAirfield(airfield.id)
}

function selectHexAirTask(taskID: string) {
  hexCoord.value = ''
  selectMapAirTask(taskID)
}

function openFleetChoices(coord: string) {
  inspectedAirfieldID.value = ''
  shipDetailOpen.value = false
  fleetChoiceCoord.value = coord
  const choices = ownFleets.value.filter((fleet) => fleet.coord === coord)
  if (choices.length === 1) chooseFleet(choices[0].id)
}

function chooseFleet(fleetID: string) {
  selectedID.value = fleetID
  selectedAirTaskID.value = ''
  shipDetailOpen.value = false
  fleetChoiceCoord.value = ''
  menuCoord.value = ''
}

function openManager(coord: string) {
  shipDetailOpen.value = false
  menuCoord.value = coord
  mergeSourceID.value = ''
  movingMemberIDs.value = []
  draftAssignments.value = {}
  for (const unit of ownUnits.value.filter((unit) => unit.coord === coord)) {
    draftAssignments.value[unit.id] = unit.fleet_id || unit.id
  }
}

function closeManager() {
  menuCoord.value = ''
  mergeSourceID.value = ''
  movingMemberIDs.value = []
  draftAssignments.value = {}
}

// 点潜艇（侧栏列表或地图算子）＝选中它等下一次海图点击；再点一次取消。
// 舰队拆分：通用操作，玩家自己挑要拆出去的舰船组成新舰队。
// 和整编分开：不挂 3 回合移动锁，也不动冷却；反潜战里把带深弹的船拆出去，
// 正在被追踪的潜艇会自动交给新舰队继续反潜。
const splitOpen = ref(false)
const splitSelection = ref<string[]>([])
function openSplit() {
  if (!state.value || !selectedFleet.value || actionBusy.value || locked.value) return
  splitSelection.value = []
  splitOpen.value = true
}
function closeSplit() {
  splitOpen.value = false
  splitSelection.value = []
}
function toggleSplitMember(id: string) {
  const index = splitSelection.value.indexOf(id)
  if (index >= 0) splitSelection.value.splice(index, 1)
  else splitSelection.value.push(id)
}
async function applySplit() {
  if (!state.value || !selectedFleet.value || !splitSelection.value.length || actionBusy.value) return
  const leader = selectedFleet.value.members[0]
  if (!leader) return
  actionBusy.value = true
  try {
    await sendCommand({ type: 'SPLIT_FLEET', unit_id: leader.id, split_ids: [...splitSelection.value] })
    closeSplit()
    error.value = ''
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '舰队拆分失败'
  } finally {
    actionBusy.value = false
  }
}
watch(() => selectedFleet.value?.fleet_id, () => closeSplit())

function selectSubmarine(id: string) {
  if (!initialDeploying.value || locked.value || actionBusy.value) return
  const sub = deployableSubmarines.value.find((item) => item.id === id)
  if (!sub) return
  subPlacementID.value = subPlacementID.value === id ? '' : id
  selectedID.value = ''
  selectedAirTaskID.value = ''
  hexCoord.value = ''
}

// 把选中的潜艇摆到某个海格。地形校验在服务端：点礁石/陆地会直接回一条错误。
async function placeSubmarine(coord: string) {
  if (!state.value || !initialDeploying.value || !subPlacementID.value || actionBusy.value || locked.value) return
  actionBusy.value = true
  try {
    await sendCommand({ type: 'DEPLOY_SUB', unit_id: subPlacementID.value, coord })
    subPlacementID.value = ''
    error.value = ''
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '潜艇部署失败'
  } finally {
    actionBusy.value = false
  }
}

async function move(coord: string) {
  if (!state.value || !selectedUnit.value || actionBusy.value || locked.value) return
  actionBusy.value = true
  try {
    await sendCommand({ type: 'SET_MOVE', unit_id: selectedUnit.value.id, coord })
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '命令失败'
  } finally {
    actionBusy.value = false
  }
}

const shoreSupplyTotal = computed(() => Object.values(state.value?.shore_supplies || {}).reduce((sum, value) => sum + value, 0))
// 敌方卸在自家机场上的货：看得见才谈得上决定要不要回去清滩。
const enemyShoreSupplyTotal = computed(() => Object.values(state.value?.enemy_shore_supplies || {}).reduce((sum, value) => sum + value, 0))
// 补给基地：己方运输船卸在剧本指定基地的存货，以及敌方基地上囤的货（都能被炮击/空袭摧毁）。
const baseSupplyTotal = computed(() => Object.values(state.value?.base_supplies || {}).reduce((sum, value) => sum + value, 0))
const enemyBaseSupplyTotal = computed(() => Object.values(state.value?.enemy_base_supplies || {}).reduce((sum, value) => sum + value, 0))

// 风向：每回合每支舰队可以调整一次朝向，影响航母的甲板容量。
// 风向按"来向"记：ortho（偏离来风 60°）仍带迎面分量，是侧逆风 +1；
// meta（偏离 120°）带顺风分量，是侧顺风 −1。以前这两个标签写反了。
// 风向关系是服务端算好的枚举（same/para/ortho/meta），文案查展示字典。
const headingChoices: ReconHeading[] = ['NE', 'E', 'SE', 'SW', 'W', 'NW']
const selectedFleetWind = computed(() => {
  const wind = state.value?.wind
  if (!wind || !selectedUnit.value) return null
  const fleetID = selectedUnit.value.fleet_id || selectedUnit.value.id
  return wind.fleets.find((item) => item.fleet_id === fleetID) || null
})

// 朝向按钮为什么不能点：锁定 > 本回合已移动（朝向由移动方向决定）> 本回合已调整过。
function headingButtonTitle(heading: string) {
  if (locked.value) return '本回合已就绪，操作已锁定'
  if (selectedFleetWind.value?.moved) return '本回合已经移动，朝向由移动方向决定'
  if (selectedFleetWind.value?.changed) return '本回合已经调整过朝向'
  return `转向${heading}`
}

async function setFleetHeading(heading: ReconHeading) {
  if (!state.value || !selectedUnit.value || actionBusy.value || locked.value) return
  actionBusy.value = true
  try {
    await sendCommand({ type: 'SET_HEADING', unit_id: selectedUnit.value.id, heading })
    error.value = ''
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '调整朝向失败'
  } finally {
    actionBusy.value = false
  }
}

// —— 自动航行（规则书 280–283、362–370 行）——
// 在地图上点一个格子即可设定目的地，舰队会沿最短可通行路线自行推进。
const navTargeting = ref(false)
// 交战设置的三档也由服务端枚举 + 文案表给出。
const engagementLabels = computed<Record<string, string>>(() => ({ aggressive: label('engagement', 'aggressive'), advantage: label('engagement', 'advantage'), avoid: label('engagement', 'avoid') }))
const selectedEngagement = computed(() => selectedFleet.value?.engagement || 'aggressive')

function startNavTargeting() {
  navTargeting.value = !navTargeting.value
}

async function setAutoNav(coord: string) {
  if (!state.value || !selectedUnit.value || actionBusy.value || locked.value) return
  actionBusy.value = true
  try {
    await sendCommand({ type: 'SET_AUTO_NAV', unit_id: selectedUnit.value.id, coord, engagement: selectedEngagement.value })
    navTargeting.value = false
    error.value = ''
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '设置自动航行失败'
  } finally {
    actionBusy.value = false
  }
}

async function clearAutoNav() {
  if (!state.value || !selectedUnit.value || actionBusy.value || locked.value) return
  actionBusy.value = true
  try {
    await sendCommand({ type: 'SET_AUTO_NAV', unit_id: selectedUnit.value.id, coord: '' })
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '取消自动航行失败'
  } finally {
    actionBusy.value = false
  }
}

async function setEngagement(setting: 'aggressive' | 'advantage' | 'avoid') {
  if (!state.value || !selectedUnit.value || actionBusy.value || locked.value) return
  actionBusy.value = true
  try {
    await sendCommand({ type: 'SET_ENGAGEMENT', unit_id: selectedUnit.value.id, engagement: setting })
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '设置交战方式失败'
  } finally {
    actionBusy.value = false
  }
}

// —— 攻击编队的预计时间（弹窗）——
// 两种来源：strikeTargetDraft 是"目标还没下发"的确认弹窗（时间来自 strike_preview）；
// strikeEtaTaskID 是下发之后从任务卡、地图编队牌上的"！返航时间在夜间"重新打开的只读查看。
const strikeEtaTask = computed(() => {
  const id = strikeTargetDraft.value?.taskID || strikeEtaTaskID.value
  if (!id) return null
  return (state.value?.aviation.tasks || []).find((task) => task.id === id)
    ?? (state.value?.ground_tasks || []).find((task) => task.id === id)
    ?? null
})
const strikeEtaTimes = computed(() => {
  const draft = strikeTargetDraft.value
  if (draft) return { target: draft.preview.eta_target, landed: draft.preview.eta_landed, landsAtNight: draft.preview.lands_at_night, nightSafe: draft.preview.night_safe }
  const task = strikeEtaTask.value
  return { target: task?.eta_target || '', landed: task?.eta_landed || '', landsAtNight: Boolean(task?.lands_at_night), nightSafe: task?.night_safe !== false }
})
// 有预计时刻、或者这波注定摸黑，才值得弹：没有昼夜时间线的剧本里时间字段是空串。
const strikeEtaOpen = computed(() => {
  if (strikeTargetDraft.value) return true
  const times = strikeEtaTimes.value
  return Boolean(strikeEtaTask.value && (times.target || times.landed || times.landsAtNight || !times.nightSafe))
})
const strikeEtaNightNote = computed(() => {
  const times = strikeEtaTimes.value
  if (times.nightSafe) return ''
  const landed = times.landed ? `预计 ${times.landed} 落舰，` : ''
  return `！返航时间在夜间（${landed}夜间着舰按摔毁判定结算：航母 70%、机场 20%）`
})
const strikeEtaConfirmLabel = computed(() => {
  const draft = strikeTargetDraft.value
  if (!draft) return ''
  if (draft.radio) return '无线电改目标'
  return draft.staged ? '确认出击' : '确认更换目标'
})
const strikeEtaDraftNote = computed(() => {
  const draft = strikeTargetDraft.value
  if (!draft) return ''
  if (draft.radio) return '无线电改目标在回合结算时判定，可能失败；取消不占用这次通信机会。'
  if (draft.staged) return '确认后编队才进入提升、放飞流程；取消不改变任何安排。'
  return '确认后编队改打这个目标；取消保持原目标。'
})
function openStrikeEta(taskID: string) {
  if (!taskID) return
  strikeEtaTaskID.value = taskID
}

// —— 攻击编队的集中／分批出击方式 ——
const selectedStrikeTask = computed(() => state.value?.aviation.tasks.find((task) => task.id === strikeTargetTaskID.value && task.kind === 'attack'))

async function setDisperse(disperse: boolean) {
  const task = selectedStrikeTask.value
  if (!state.value || !task || actionBusy.value || locked.value) return
  actionBusy.value = true
  try {
    await sendCommand({ type: 'SET_STRIKE_DISPERSION', aircraft_id: task.id, disperse })
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '设置出击方式失败'
  } finally {
    actionBusy.value = false
  }
}

function requestSurrender() {
  if (!state.value || state.value.outcome || actionBusy.value) return
  surrenderConfirmOpen.value = true
}

async function confirmSurrender() {
  if (!state.value || state.value.outcome || actionBusy.value) return
  actionBusy.value = true
  try {
    await sendCommand({ type: 'SURRENDER' })
    surrenderConfirmOpen.value = false
    activePanel.value = 'results'
    error.value = ''
  } catch (cause) {
    surrenderConfirmOpen.value = false
    error.value = cause instanceof Error ? cause.message : '投降失败'
  } finally {
    actionBusy.value = false
  }
}

const outcomeText = computed(() => {
  const outcome = state.value?.outcome
  if (!outcome) return ''
  const faction = outcome.winner === 'A' ? '美军' : outcome.winner === 'B' ? '日军' : ''
  const level = outcome.level === 'strategic' ? '战略胜利' : outcome.level === 'tactical' ? '战术胜利' : outcome.level === 'draw' ? '平分秋色' : ''
  const result = level ? (outcome.winner ? `${faction} · ${level}` : level) : (outcome.winner ? `${faction}获胜` : '平局')
  return `对局结束：${result}（${outcome.reason}）`
})

async function clearOrder(order: Pick<Order, 'unit_id' | 'task_id'>) {
  if (!state.value || locked.value) return
  try {
    await sendCommand(order.task_id ? { type: 'CLEAR_MOVE', task_id: order.task_id } : { type: 'CLEAR_MOVE', unit_id: order.unit_id || '' })
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '取消失败'
  }
}

function toggleMovingMember(id: string) {
  const index = movingMemberIDs.value.indexOf(id)
  if (index >= 0) movingMemberIDs.value.splice(index, 1)
  else movingMemberIDs.value.push(id)
}

function transferMembers(targetFleetID: string) {
  if (!movingMemberIDs.value.length) return
  const target = menuFleets.value.find((fleet) => fleet.fleet_id === targetFleetID)
  if (!target || target.members.some((member) => movingMemberIDs.value.includes(member.id))) return
  for (const id of movingMemberIDs.value) draftAssignments.value[id] = targetFleetID
  movingMemberIDs.value = []
}

function mergeDraftInto(targetFleetID: string) {
  if (!mergeSourceID.value || mergeSourceID.value === targetFleetID) return
  for (const [unitID, fleetID] of Object.entries(draftAssignments.value)) {
    if (fleetID === mergeSourceID.value) draftAssignments.value[unitID] = targetFleetID
  }
  mergeSourceID.value = ''
}

async function applyReorganization() {
  if (!state.value || !menuCoord.value || actionBusy.value || locked.value) return
  actionBusy.value = true
  try {
    await sendCommand({ type: 'REORGANIZE_HEX', unit_id: `hex-${menuCoord.value}`, coord: menuCoord.value, assignments: draftAssignments.value })
    closeManager()
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '整编失败'
  } finally {
    actionBusy.value = false
  }
}

async function airCommand(type: 'LAUNCH_CAP' | 'LAUNCH_ASW' | 'LAUNCH_RECON' | 'LAUNCH_STRIKE' | 'LAUNCH_COVER' | 'LAUNCH_TRANSFER' | 'RETURN_TO_HANGAR' | 'LIFT_TO_DECK' | 'RECOVER_AIR' | 'PRIORITIZE_AIR_TASK' | 'SET_AIR_CYCLE' | 'SET_STRIKE_TARGET' | 'SET_STRIKE_DISPERSION' | 'RECALL_AIR' | 'RETASK_AIR' | 'RETARGET_AIR' | 'SET_LOADOUT', aircraftIDs: string[], options?: { heading?: ReconHeading; sector_width?: 60 | 120; task_id?: string; coord?: string; task_kind?: string; loadout?: string; disperse?: boolean; cycle?: boolean; lane?: number; target_fleet_id?: string }) {
  if (!state.value || actionBusy.value || locked.value) return
  actionBusy.value = true
  try {
    // 无线电命令按任务挂载，不需要算子 ID。
    const payload = type === 'RECALL_AIR' || type === 'RETASK_AIR' || type === 'RETARGET_AIR'
      ? { type, task_id: options?.task_id, coord: options?.coord, task_kind: options?.task_kind, target_fleet_id: options?.target_fleet_id }
      : { type, aircraft_id: aircraftIDs[0], aircraft_ids: aircraftIDs, ...options }
    await sendCommand(payload)
    error.value = ''
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '航空命令失败'
  } finally {
    actionBusy.value = false
  }
}

async function beginEntry() {
  if (!state.value?.entry?.available || actionBusy.value || locked.value) return
  actionBusy.value = true
  try {
    await sendCommand({ type: 'BEGIN_ENTRY' })
    activePanel.value = 'map'
    selectedID.value = ''
    error.value = ''
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '进场失败'
  } finally {
    actionBusy.value = false
  }
}

async function confirmEntry() {
  if (!state.value?.entry?.deploying || actionBusy.value) return
  actionBusy.value = true
  try {
    await sendCommand({ type: 'CONFIRM_ENTRY' })
    selectedID.value = ''
    menuCoord.value = ''
    error.value = ''
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '确认进场失败'
  } finally {
    actionBusy.value = false
  }
}

// 就绪是单向的：点了就锁定，不再提供"取消就绪"。
async function toggleReady() {
  if (!state.value || actionBusy.value) return
  if (entryDeploying.value) {
    await confirmEntry()
    return
  }
  // 部署完毕和回合就绪都是单向的：按钮在 ready 之后直接禁用，不再提供撤回。
  if (state.value.you.ready) return
  skipCombatAnimations()
  const ready = true
  actionBusy.value = true
  try {
    // 只发"我要 ready"。响应只是一条回执：ready 标记、回合结算、战报都走推送。
    await api.ready(props.roomID, state.value.turn, ready)
    selectedID.value = ''
    selectedAirTaskID.value = ''
    menuCoord.value = ''
    subPlacementID.value = ''
    // 点击下一回合时已经跳过本回合动画；直接回地图等待结算。
    activePanel.value = 'map'
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '准备状态失败'
  } finally {
    actionBusy.value = false
  }
}

function unitName(unitID?: string) {
  return state.value?.units.find((unit) => unit.id === unitID)?.name || unitID || ''
}

async function toggleFullscreen() {
  fullscreenError.value = ''
  try {
    if (document.fullscreenElement) {
      await document.exitFullscreen()
    } else {
      await document.documentElement.requestFullscreen({ navigationUI: 'show' })
    }
  } catch (cause) {
    fullscreenError.value = cause instanceof Error ? cause.message : '浏览器未允许进入全屏'
  }
}

function syncFullscreenState() {
  fullscreenActive.value = Boolean(document.fullscreenElement)
}

async function copyToken() {
  if (!state.value?.join_token) return
  await navigator.clipboard.writeText(state.value.join_token)
  copied.value = true
  setTimeout(() => { copied.value = false }, 1500)
}

onMounted(() => {
  // 服务端推来一份新视图就直接落地；首帧按"初始"处理，不重播历史战报。
  onPushedState((view) => applyState(view, !state.value))
  fullscreenSupported.value = Boolean(document.fullscreenEnabled && document.documentElement.requestFullscreen)
  syncFullscreenState()
  document.addEventListener('fullscreenchange', syncFullscreenState)
  fitVPScore()
  // 换字体后文字宽度会变：加载完成再量一次。
  document.fonts?.addEventListener('loadingdone', fitVPScore)
  connectSocket()
  window.addEventListener('keydown', onErrorKeydown)
})

onUnmounted(() => {
  document.removeEventListener('fullscreenchange', syncFullscreenState)
  document.fonts?.removeEventListener('loadingdone', fitVPScore)
  window.removeEventListener('keydown', onErrorKeydown)
  onPushedState(undefined)
  if (reconnectTimer) clearTimeout(reconnectTimer)
  attachRoomSocket(undefined)
  const closing = socket
  socket = undefined
  closing?.close()
})
// 计分规则的航空算子单价说明：剧本可以给某一方的损失单独定价（圣克鲁斯：日军每算子 0.5）。
const aircraftScoreRule = computed(() => {
  const rates: Record<string, number> = state.value?.scenario?.aircraft_loss_vp || {}
  const mine = state.value?.you?.faction || 'A'
  const enemy = mine === 'A' ? 'B' : 'A'
  const format = (faction: string) => formatVP(rates[faction] ?? 0.25)
  return `击落我方航空算子每个 ${format(mine)}、击落敌方航空算子每个 ${format(enemy)}`
})
</script>

<template>
  <main class="game-shell command-layout" :class="{ 'aviation-mode': activePanel === 'aviation' || activePanel === 'airCombat' }" :data-turn="state?.turn || 0">
    <aside class="left-rail">
      <button class="rail-brand" aria-label="返回首页" @click="router.push('/')"><span>GQ</span><small>COMMAND</small></button>
      <nav class="rail-menu">
        <button :class="{ active: activePanel === 'rules' }" @click="activePanel = 'rules'"><span class="rail-icon">▤</span><b>规则书</b></button>
        <button :class="{ active: activePanel === 'map' }" @click="activePanel = 'map'"><span class="rail-icon">⬡</span><b>地图</b></button>
        <button :class="{ active: activePanel === 'settings' }" @click="activePanel = 'settings'"><span class="rail-icon">⌘</span><b>设置</b></button>
        <button :class="{ active: activePanel === 'aviation' }" :disabled="!canOpenAviation || deploying" :title="deploying ? '部署期间先摆船，确认后再安排航空作业' : canOpenAviation ? '进入当前舰队航空界面' : '先在地图选择具备航空能力的舰队'" @click="openAviation()"><span class="rail-icon">△</span><b>航空界面</b></button>
        <button :class="{ active: activePanel === 'log' }" @click="activePanel = 'log'"><span class="rail-icon">≡</span><b>日志信息</b></button>
        <button :class="{ active: activePanel === 'results' }" @click="activePanel = 'results'"><span class="rail-icon">☩</span><b>战果</b></button>
        <button :class="{ active: activePanel === 'submarines' }" :disabled="!initialDeploying || !deployableSubmarines.length" :title="!initialDeploying ? '潜艇只能在开局部署阶段操作' : deployableSubmarines.length ? '部署本方潜艇' : '当前剧本没有可部署潜艇'" @click="activePanel = 'submarines'"><span class="rail-icon">≋</span><b>潜艇</b></button>
      </nav>
      <button v-if="state?.entry?.available" class="rail-entry" :disabled="actionBusy || state.you.ready" @click="beginEntry"><span>进场</span><small>{{ entryFleetLabel }}</small></button>
      <div class="rail-spacer"></div>
      <div v-if="state?.clock" class="rail-clock" :class="{ night: state.clock.night }">
        <span>DAY {{ state.clock.day }} · {{ state.clock.night ? '夜' : '昼' }}</span>
        <strong>{{ state.clock.time }}</strong>
        <small>{{ clockWindowLabel }}</small>
      </div>
      <div v-if="hasScoreObjective" class="rail-vp">
        <span>{{ state?.scores_final ? '最终 VP' : 'VP' }}</span><strong ref="vpScore" :style="vpScoreSize ? { fontSize: `${vpScoreSize}px` } : undefined">{{ vpScoreText }}</strong><small>我方 : 敌方 · {{ state?.scores_final ? '已结算' : '汇报与核实汇总 · 投送实时' }}</small>
        <button class="rail-vp-detail" title="看看这些分是怎么来的" @click="scoreDetailOpen = true">得分明细</button>
      </div>
      <div v-else class="rail-vp"><span>当前 VP</span><strong>0 : 0</strong><small>本剧本不计分</small></div>
      <button class="rail-next" :class="{ locked: state?.you.ready || (waitingForOpponent && !entryDeploying) }" :disabled="!state || actionBusy || (waitingForOpponent && !entryDeploying) || state.you.ready" @click="toggleReady"><span>{{ entryDeploying ? '确认进场' : entryTurnLocked ? '结束回合' : waitingForOpponent ? '等待对手' : initialDeploying ? (state?.you.ready ? '已部署完毕' : '部署完毕') : state?.you.ready ? '等待结算' : '下一回合' }}</span><b>▶</b></button>
    </aside>

    <div class="command-main">
      <header class="game-header" :class="{ 'map-game-header': showMapHeader }">
        <div class="brand game-brand"><span class="brand-mark" aria-hidden="true"><i></i><i></i><i></i></span><span>GENERAL QUARTERS</span></div>
        <div v-if="state" class="operation-title"><span>{{ showMapHeader ? '海图' : '当前剧本' }}</span><strong>{{ showMapHeader ? state.map.name : state.scenario.name }}</strong></div>
        <template v-if="showMapHeader && state">
          <div class="header-turn"><span class="turn-label">{{ deploying ? 'DEPLOY' : 'TURN' }}</span><strong>{{ entryDeploying ? '进场' : initialDeploying ? '部署' : String(state.turn).padStart(2, '0') }}</strong></div>
          <div v-if="state.clock" class="turn-clock" :class="{ night: state.clock.night }" :data-clock="state.clock.time"><span class="clock-day">DAY {{ state.clock.day }}</span><strong>{{ state.clock.time }}</strong></div>
          <div v-if="state.wind" class="wind-indicator map-header-wind" :data-wind="state.wind.wind">
            <span>盛行风 <b>{{ state.wind.wind }}</b></span>
            <span v-if="selectedFleetWind && selectedFleetWind.direction">本格 <b>{{ selectedFleetWind.direction }}</b></span>
            <template v-if="selectedFleetWind">
              <i>朝向 {{ selectedFleetWind.heading }}</i>
              <span v-if="selectedFleetWind.has_carrier" :class="selectedFleetWind.underway ? 'gain' : 'loss'" class="wind-status">{{ selectedFleetWind.underway ? `在航·操作点 ${selectedFleetWind.wind_points}` : `停船 · 甲板 −${selectedFleetWind.stop_penalty || 0}` }}</span>
              <em v-if="selectedFleetWind.has_carrier" :class="selectedFleetWind.deck_modifier > 0 ? 'gain' : selectedFleetWind.deck_modifier < 0 ? 'loss' : ''">{{ label('wind_relation', selectedFleetWind.relation) }} {{ selectedFleetWind.deck_modifier > 0 ? '+' : '' }}{{ selectedFleetWind.deck_modifier }} 作业</em>
              <em v-else class="wind-neutral">{{ label('wind_relation', selectedFleetWind.relation) }}（无航母，甲板不受风向影响）</em>
              <span class="heading-picker" :class="{ spent: selectedFleetWind.changed || selectedFleetWind.moved }"><button v-for="h in headingChoices" :key="h" :disabled="selectedFleetWind.changed || selectedFleetWind.moved || actionBusy || locked || deploying" :title="headingButtonTitle(h)" @click.stop="setFleetHeading(h)">{{ h }}</button></span>
            </template>
          </div>
          <div v-if="strikeTargetTaskID" class="strike-map-target"><span>{{ strikeTargetSelection.verb }}：{{ strikeTargetLabel }}</span><button @click="cancelStrikeTarget">取消</button></div>
          <div class="turn-actions"><div v-if="initialDeploying && !entryDeploying" class="deployment-status"><span>部署阶段 · 仅能调整部署</span><b>{{ readyCount }} / {{ state.players.length }} 已准备</b></div><span v-else class="ready-count">{{ readyCount }} / {{ state.players.length }} 已就绪</span><button v-if="!state.outcome" class="surrender-button" :disabled="actionBusy" @click="requestSurrender">投降</button></div>
          <button v-if="fullscreenSupported" class="fullscreen-toggle" :aria-label="fullscreenActive ? '退出全屏' : '进入全屏'" :title="fullscreenError || (fullscreenActive ? '退出沉浸全屏' : '隐藏系统状态栏，进入沉浸全屏')" @click="toggleFullscreen">{{ fullscreenActive ? '退出' : '全屏' }}</button>
        </template>
        <div class="header-right"><div class="connection" :title="socketStatus === 'online' ? '实时连接' : socketStatus === 'connecting' ? '连接中' : roomDeleted ? '对局已删除' : '连接断开 · 正在重连'"><span class="live-dot" :class="`status-${socketStatus}`"></span><span>{{ socketStatus === 'online' ? '实时连接' : socketStatus === 'connecting' ? '连接中' : roomDeleted ? '对局已删除' : '连接断开 · 正在重连' }}</span></div><a href="/api/docs" target="_blank">API ↗</a></div>
      </header>

      <div v-if="loading" class="loading-screen"><span class="loader"></span>正在载入海图与战局…</div>
      <template v-else-if="state">
        <div v-if="!showMapHeader" class="turn-strip">
          <div><span class="turn-label">{{ deploying ? 'DEPLOY' : 'TURN' }}</span><strong>{{ entryDeploying ? '进场' : initialDeploying ? '部署' : String(state.turn).padStart(2, '0') }}</strong><span class="turn-sub">{{ entryDeploying ? '只能部署 · 禁止作业' : entryTurnLocked ? '进场完成 · 本回合禁止作业' : initialDeploying ? '双方在部署区摆船' : waitingForOpponent ? '等待对手进房' : '等待双方命令' }}</span></div>
          <div v-if="state.clock" class="turn-clock" :class="{ night: state.clock.night }" :data-clock="state.clock.time">
            <span class="clock-day">DAY {{ state.clock.day }}</span>
            <strong>{{ state.clock.time }}</strong>
            <span class="clock-window">{{ clockWindowLabel }}</span>
          </div>
          <div class="turn-actions"><div v-if="initialDeploying && !entryDeploying" class="deployment-status"><span>部署阶段 · 仅能调整部署</span><b>{{ readyCount }} / {{ state.players.length }} 已准备</b></div><span v-else class="ready-count">{{ readyCount }} / {{ state.players.length }} 已就绪</span><button v-if="!state.outcome" class="surrender-button" :disabled="actionBusy" @click="requestSurrender">投降</button><button class="ready-button" :class="{ locked: state.you.ready }" :disabled="actionBusy || (waitingForOpponent && !entryDeploying) || state.you.ready" :title="entryDeploying ? (initialDeploying ? '确认后继续正常的开局部署流程' : '确认后锁定进场位置，本回合仍不能作业；对手不会收到部署提示') : entryTurnLocked ? '本回合作业已锁定，点击结束回合；下一回合恢复' : initialDeploying ? (state.you.ready ? '已经点过部署完毕：操作已锁定，等对手也点完就开战' : '双方都把舰队摆好后各点一次：进第 1 回合，部署不算回合') : waitingForOpponent ? '对手还没进房：把房间 token 发给他，两名玩家都到齐后回合才会推进' : state.you.ready ? '已就绪，等对方完成部署后本回合结算' : ''" @click="toggleReady">{{ entryDeploying ? '确认进场' : entryTurnLocked ? '结束回合' : waitingForOpponent ? '等待对手进房' : initialDeploying ? (state.you.ready ? '已部署完毕 · 等待对手' : '部署完毕') : state.you.ready ? '已就绪 · 等待对方' : '完成部署，结束回合' }}</button></div>
        </div>
        <div v-if="entryDeploying || entryTurnLocked" class="deploy-strip">
          <template v-if="entryTurnLocked">
            <span>进场部署完成。本回合不能进行舰队机动、航空或其他作业，只能结束当前回合。</span>
            <b>点击「结束回合」；下一回合恢复正常操作</b>
          </template>
          <template v-else>
            <span>进场部署：把 {{ entryFleetLabel }} 拖到高亮区内，可以整编、拆分、合并。{{ initialDeploying ? '确认后继续正常的开局部署流程。' : '本回合只能部署，不能进行其他作业；对手仍保持战斗视图。' }}</span>
            <b>{{ initialDeploying ? '开局进场不附加回合作业锁' : '确认进场后锁定位置，本回合仍只能结束回合，下一回合恢复作业' }}</b>
          </template>
        </div>
        <!-- 玩家在等对手时，邀请 token 必须摆在明面上：它原本藏在"战局 / 房间"折叠面板里，
             进房看不到、也不知道该把什么发给对方。 -->
        <div v-if="waitingForOpponent && state.join_token" class="invite-strip">
          <span>对手还没进房，把房间 token 发给他：</span>
          <button class="token-display" @click="copyToken"><code>{{ state.join_token }}</code><span>{{ copied ? '已复制' : '复制' }}</span></button>
          <small>首页「或凭邀请加入」填这个就能进</small>
        </div>

        <p v-if="outcomeText" class="outcome-banner" role="status">{{ outcomeText }}</p>


        <!-- 战报动画是面板链的第一优先：播放期间切到航空/日志/大地图都不会把它卸载掉。
             以前它在链中间，玩家随手点一下地图，组件被卸载、定时器清空，动画就停在半路。 -->
        <AirCombatPanel v-if="activeAirCombat" :report="activeAirCombat" :viewer-faction="state?.you?.faction" :has-next="combatQueue.length > 0" @close="closeAirCombat" />
        <div v-else-if="activePanel === 'map' || activePanel === 'submarines'" class="game-layout map-command-layout" :class="{ 'submarine-mode': activePanel === 'submarines' }">
          <section v-if="activePanel === 'submarines' && initialDeploying && deployableSubmarines.length" class="side-card submarine-card">
            <div class="side-card-head"><span class="section-kicker">SUBMARINES</span><span>{{ deployableSubmarines.length - undeployedSubmarineCount }} / {{ deployableSubmarines.length }} 已部署</span></div>
            <p class="submarine-hint">先点潜艇，再点右侧海图上的海面格。开战后潜艇对双方都不可见，每 6 回合在初始部署点周围 2 格内随机巡逻 1 格；与敌方舰队同格会爆发潜艇战。</p>
            <div class="submarine-list">
              <button v-for="sub in deployableSubmarines" :key="sub.id" class="submarine-row" :class="{ active: subPlacementID === sub.id, placed: sub.deployed }" :data-submarine-id="sub.id" @click="selectSubmarine(sub.id)">
                <img v-if="sub.picture" class="submarine-thumb" :src="contentImageURL(sub.picture)" alt="" />
                <span><b>{{ sub.name }}</b><small>{{ sub.deployed ? '已进入战位' : '未部署' }}</small></span>
                <code>{{ sub.deployed ? sub.coord : '点选后点海图' }}</code>
              </button>
            </div>
            <p v-if="placingSubmarine" class="submarine-placing">「{{ placingSubmarine.name }}」：点击海图上的海面格放置<button type="button" class="text-button" @click="subPlacementID = ''">取消</button></p>
          </section>
          <section class="map-panel">
            <div class="map-canvas" :class="{ night: state.clock?.night }">
              <HexMap :map="state.map" :fleets="fleets" :player-faction="state.you.faction" :selected-unit="selectedUnit" :orders="state.orders" :recon-tasks="[...state.aviation.tasks, ...(state.ground_tasks || [])].filter((task) => task.kind === 'recon')" :air-tasks="state.aviation.tasks" :airfields="airfields" :supply-bases="state.supply_bases" :ground-aircraft="groundAircraft" :ground-tasks="groundTasks" :enemy-air="state.enemy_air || []" :distance-reference="distanceReference" :distance-origin="distanceOrigin" :selected-air-task-id="mapAirTaskID" :locked="locked" :strike-targeting="Boolean(strikeTargetTaskID)" :nav-targeting="navTargeting" :wind-cells="state.wind?.cells || ''" :weather-cells="state.weather_cells || ''" :submarines="submarineUnits" :selected-submarine-id="subPlacementID" :sub-battles="subBattles" :wreckages="state.wreckages || []" :turn="state.turn" :night="Boolean(state.clock?.night)" @select-submarine="selectSubmarine" @select-airfield="selectAirfield" @inspect-airfield="inspectAirfield" @select-unit="selectMapUnit" @select-hex="selectHex" @manage-hex="openFleetChoices" @move="move" @notice="mapNotice" @select-air-task="selectMapAirTask" />
              <HexPanel
                v-if="hexCoord"
                :coord="hexCoord"
                :fleets="hexFleets"
                :airfields="hexAirfields"
                :air-tasks="hexPanelTasks"
                :player-faction="state.you.faction"
                :mode="hexPanelMode"
                :hint="hexPanelHint"
                @close="hexCoord = ''; hexPanelMode = 'inspect'"
                @select-fleet="selectHexFleet"
                @select-airfield="selectHexAirfield"
                @select-air-task="selectHexAirTask"
              />
              <!-- 编队牌：整编栏里出发后就撤走的打击/转场编队，详情与无线电操作在这里 -->
              <section v-if="mapAirTask" class="air-task-workbench map-air-workbench" :data-air-task-id="mapAirTask.id">
                <header>
                  <div>
                    <span class="section-kicker">AIR FORMATION · {{ mapAirTask.current_coord }}</span>
                    <h2>{{ mapAirTaskTitle }}</h2>
                    <small>{{ mapAirTask.airborne_count }} / {{ mapAirTask.aircraft_ids.length }} 在空中{{ mapAirTask.returning ? ' · 返航中' : '' }}{{ airTaskSpeedLabel(mapAirTask) ? ' · ' + airTaskSpeedLabel(mapAirTask) : '' }}</small>
                  </div>
                  <div class="fleet-workbench-actions"><button aria-label="关闭编队详情" @click="mapAirTaskID = ''">×</button></div>
                </header>
                <div class="air-task-detail">
                  <!-- 只有机型、挂载、熟练度和剩余航程都相同的飞机才合并。 -->
                  <div class="air-task-model-grid">
                    <div v-for="row in mapAirModelRows" :key="row.key" class="air-task-model" :class="{ returning: row.aircraft.returning }" :title="`${row.aircraft.model}${row.aircraft.loadout_label ? ' · ' + row.aircraft.loadout_label : ''} · 剩余航程 ${row.range} · ×${row.count}`">
                      <AircraftCounter :aircraft="row.aircraft" :stack-count="row.count" :player-faction="state.you.faction" :cycle-clickable="false" />
                      <div class="air-task-loadout">{{ row.aircraft.loadout_label || '无挂载' }}</div>
                    </div>
                  </div>
                  <dl>
                    <div><dt>状态</dt><dd>{{ mapAirTaskPhase }}</dd></div>
                    <div><dt>目标</dt><dd>{{ mapAirTaskTarget }}</dd></div>
                    <div><dt>起飞</dt><dd>{{ mapAirTaskOrigin }}</dd></div>
                  </dl>
                  <button v-if="mapAirTask.night_safe === false" type="button" class="air-task-night-warning" :title="`距天黑 ${state.clock?.night_in_turns} 回合，返航要 ${mapAirTask.return_turns} 回合——这波回不来`" @click.stop="openStrikeEta(mapAirTask.id)">！返航时间在夜间 · 查看预计</button>
                  <p class="air-task-radio-note">{{ mapAirTaskPendingText || mapAirTaskRadioTitle }}</p>
                  <footer>
                    <button :disabled="actionBusy || Boolean(mapAirTaskPending) || !mapAirTaskRadio || mapAirTaskRadio.used" :title="mapAirTaskPendingText || mapAirTaskRadioTitle" @click.stop="chooseStrikeTarget(mapAirTask.id)">修改目标</button>
                    <button :disabled="actionBusy || Boolean(mapAirTaskPending) || !mapAirTaskRadio || mapAirTaskRadio.used" :title="mapAirTaskPendingText || mapAirTaskRadioTitle" @click.stop="recallMapAirTask">召回</button>
                    <button v-if="mapAirTask.kind === 'attack' || mapAirTask.kind === 'transfer'" :disabled="actionBusy || Boolean(mapAirTaskPending) || !mapAirTaskRadio || mapAirTaskRadio.used" :title="mapAirTaskPendingText || mapAirTaskRadioTitle" @click.stop="retaskMapAirTask">{{ mapAirTask.kind === 'attack' ? '改令 → 转场' : '改令 → 打击' }}</button>
                  </footer>
                </div>
              </section>
              <section v-if="selectedFleet" class="fleet-workbench map-fleet-workbench" :class="{ 'fleet-panel-bottom': fleetPanelBottom, 'cards-collapsed': fleetCardsCollapsed }" :data-fleet-id="selectedFleet.fleet_id">
                <header><div><span class="section-kicker">TASK FORCE · {{ selectedFleet.coord }}</span><h2>{{ selectedFleet.name }}</h2><small><span v-if="selectedFleet.withdrawing" class="fleet-shore" title="该舰队处于强制撤离状态，不受玩家控制，按自身航速自动向撤离方向驶出地图">强制撤离中</span><span v-if="shoreTargetFor(selectedFleet)" class="fleet-shore" title="本回合可与岸炮互射：按主炮门数×射速补偿以 25% 基础命中开火，命中后按口径÷5结算目标池；岸炮每回合按门数×射速以 30% 基础命中射击">岸轰可用</span>{{ selectedFleet.count }}艘 · <template v-if="selectedFleetTransports.length">货物 {{ selectedFleetCargo }} · </template>航速 约{{ selectedFleet.move_knots }}节 · 每{{ selectedFleet.move_interval }}回合走一格 · <b :class="selectedFleet.withdrawing || selectedFleet.move_cooldown ? 'fleet-cooling' : 'fleet-ready'">{{ selectedFleet.withdrawing ? '不受控制' : selectedFleet.move_cooldown ? `还需${selectedFleet.move_cooldown}回合` : '可移动' }}</b> · <span class="fleet-aa-value" :title="`有效重防空 = 本舰队重型防空值总和 ÷ ${selectedFleet.heavy_aa_divisor || 2}：空袭时按这个值对来袭机队逐点判定，同格的其他舰队不合并`">有效重防空 <b>{{ selectedFleetHeavyAA }}</b></span> · <span class="fleet-confusion" :class="{ hot: (selectedFleet.confusion || 0) > 0 }" title="混乱值：每回合 -1；混乱中不能整编、不能岸轰，先手判定固定 -1，炮击与鱼雷命中率 ×0.75（不按点数叠加）">混乱 <b>{{ selectedFleet.confusion || 0 }}</b></span> · 点击舰船算子查看角色卡</small>
                  <div class="fleet-nav" :data-destination="selectedFleet.destination || ''">
                    <span class="nav-status">{{ selectedFleet.destination ? `自动航行 → ${selectedFleet.destination}` : '未设置自动航行' }}</span>
                    <!-- 同一个按钮来回切：有目的地时它是"取消航行"，没有时它是"设置目的地"。 -->
                    <button :class="{ active: navTargeting, cancel: Boolean(selectedFleet.destination) && !navTargeting }" :disabled="actionBusy || locked || deploying" :title="locked ? '本回合已就绪，操作已锁定' : ''" @click.stop="selectedFleet.destination ? clearAutoNav() : startNavTargeting()">{{ navTargeting ? '点击地图选择目的地…' : selectedFleet.destination ? '取消航行' : '设置目的地' }}</button>
                    <span class="nav-engagement">
                      <button v-for="(label, value) in engagementLabels" :key="value" :class="{ active: selectedEngagement === value }" :disabled="actionBusy || locked || deploying" :title="locked ? '本回合已就绪，操作已锁定' : ''" @click.stop="setEngagement(value as 'aggressive' | 'advantage' | 'avoid')">{{ label }}</button>
                    </span>
                  </div></div><div class="fleet-workbench-actions"><button class="enemy-damage-toggle" :aria-pressed="ownDamageOpen" @click="ownDamageOpen = !ownDamageOpen">{{ ownDamageOpen ? '查看编成' : '查看损伤' }}</button><button @click="counterSide = counterSide === 'front' ? 'back' : 'front'">{{ counterSide === 'front' ? '查看兵牌背面' : '查看兵牌正面' }}</button><button :disabled="locked" :title="locked ? '本回合已就_READY' : ''" @click="openManager(selectedFleet.coord)">舰队整编</button><button :disabled="locked" title="选出要拆出去的舰船组成新舰队（不锁移动、不改冷却）" @click="openSplit()">舰队拆分</button><button v-if="selectedFleet.members.some((unit) => ['CV', 'CVL', 'CVE'].includes(unit.type))" :disabled="deploying" :title="deploying ? '部署阶段先摆船，开战后再安排航空作业' : ''" @click="openAviation(selectedFleet.fleet_id)">航空作业</button><button class="fleet-toggle-cards" :aria-pressed="fleetCardsCollapsed" @click="fleetCardsCollapsed = !fleetCardsCollapsed">{{ fleetCardsCollapsed ? '展开兵牌' : '收起兵牌' }}</button><button aria-label="关闭舰队详情" @click="selectedID = ''">×</button></div></header>
                <div v-if="ownDamageOpen" class="enemy-damage-list">
                  <button v-for="row in ownDamageRows" :key="row.member.id" class="enemy-damage-row" :class="{ active: selectedUnit?.id === row.member.id, wrecked: row.member.strength <= 0 }" :data-ship-id="row.member.id" :title="[...row.details, ...row.hits].join('、') || '完好，未被命中'" @click="openOwnDamageCard(row.member)">
                    <span class="enemy-damage-name"><b>{{ row.member.name }}</b><code>{{ row.member.type }}</code></span>
                    <span class="enemy-damage-hp" :class="{ critical: row.health <= 34 }"><i :style="{ width: row.health + '%' }"></i></span>
                    <strong class="enemy-damage-value">{{ row.member.strength }}<small>/{{ row.member.max_strength }}</small></strong>
                    <span class="enemy-damage-badges">
                      <span v-for="badge in row.badges" :key="badge.label" class="damage-badge" :class="badge.kind">{{ badge.label }}</span>
                      <span v-for="item in row.hits" :key="item" class="damage-badge hit-record">{{ item }}</span>
                      <span v-if="!row.badges.length && !row.hits.length" class="damage-badge intact">完好</span>
                    </span>
                  </button>
                </div>
                <div v-show="!fleetCardsCollapsed" v-else class="fleet-counter-grid"><button v-for="member in selectedFleet.members" :key="member.id" class="fleet-counter-button" :class="{ active: selectedUnit?.id === member.id }" :data-ship-id="member.id" @click="selectFleetMember(member)"><ShipCounter :unit="member" :side="counterSide" /></button></div>
              </section>
              <section v-if="inspectedFleet" class="fleet-workbench enemy-fleet-workbench" :data-fleet-id="inspectedFleet.fleet_id">
                <header><div><span class="section-kicker">ENEMY CONTACT · {{ inspectedFleet.coord }}</span><h2>{{ contactIntelLabel(inspectedFleet) }}</h2><small>情报{{ inspectedFleet.contact_level || 0 }}级{{ (inspectedFleet.contact_level || 0) >= 4 ? (enemyDamageOpen ? ' · 外部目视战损 · 点击一行查看角色卡' : ' · 编成已判明 · 点击舰船查看角色卡') : (inspectedFleet.contact_confirmed ? ' · 已复核' : ' · 初报待核实') }}<template v-if="inspectedFleet.contact_bda_pending"> · 战损待补充侦察核实（BDA）</template><template v-if="inspectedFleet.contact_observed_turn"> · 上次观测 T{{ inspectedFleet.contact_observed_turn }}</template><template v-if="inspectedFleet.move_knots"> · 估计航速 约{{ inspectedFleet.move_knots }}节</template></small></div><div class="fleet-workbench-actions"><button v-if="(inspectedFleet.contact_level || 0) >= 4" class="enemy-damage-toggle" :aria-pressed="enemyDamageOpen" @click="enemyDamageOpen = !enemyDamageOpen">{{ enemyDamageOpen ? '查看编成' : '查看损伤' }}</button><button v-if="(inspectedFleet.contact_level || 0) >= 4 && !enemyDamageOpen" @click="counterSide = counterSide === 'front' ? 'back' : 'front'">{{ counterSide === 'front' ? '查看兵牌背面' : '查看兵牌正面' }}</button><button aria-label="关闭" @click="selectedID = ''">×</button></div></header>
                <div v-if="(inspectedFleet.contact_level || 0) >= 4 && !enemyDamageOpen" class="fleet-counter-grid"><button v-for="member in inspectedFleet.members" :key="member.id" class="fleet-counter-button" :class="{ active: selectedUnit?.id === member.id }" :data-ship-id="member.id" @click="selectFleetMember(member)"><ShipCounter :unit="member" :side="counterSide" mask-name /></button></div>
                <div v-else-if="(inspectedFleet.contact_level || 0) >= 4" class="enemy-damage-list">
                  <button v-for="row in enemyDamageRows" :key="row.member.id" class="enemy-damage-row" :class="{ active: selectedUnit?.id === row.member.id, wrecked: !row.member.damage_masked && row.member.strength <= 0 }" :data-ship-id="row.member.id" :title="[...row.details, ...row.hits].join('、') || '外部目视无明显损伤'" @click="selectFleetMember(row.member)">
                    <span class="enemy-damage-name"><b>{{ row.member.type }}</b></span>
                    <template v-if="row.member.damage_masked">
                      <strong class="enemy-damage-value">{{ observedDamageText(row.member.observed_damage) }}</strong>
                    </template>
                    <template v-else>
                      <span class="enemy-damage-hp" :class="{ critical: row.health <= 34 }"><i :style="{ width: row.health + '%' }"></i></span>
                      <strong class="enemy-damage-value">{{ row.member.strength }}<small>/{{ row.member.max_strength }}</small></strong>
                    </template>
                    <span class="enemy-damage-badges">
                      <span v-for="badge in row.badges" :key="badge.label" class="damage-badge" :class="badge.kind">{{ badge.label }}</span>
                      <span v-for="item in row.hits" :key="item" class="damage-badge hit-record">{{ item }}</span>
                      <span v-if="!row.badges.length && !row.hits.length" class="damage-badge intact">{{ row.member.damage_masked ? observedDamageText(row.member.observed_damage) : '完好' }}</span>
                    </span>
                  </button>
                </div>
                <div v-else class="enemy-intel-note"><p>{{ enemyIntelNote(inspectedFleet) }}</p></div>
              </section>
              <section v-if="inspectedAirfield" class="fleet-workbench enemy-fleet-workbench airfield-intel-workbench" :data-airfield-id="inspectedAirfield.id">
                <header><div><span class="section-kicker">ENEMY AIRFIELD · {{ inspectedAirfield.coord }}</span><h2>{{ inspectedAirfield.name }}</h2><small>情报{{ inspectedAirfield.contact_level }}级 · {{ inspectedAirfield.observed_turn ? `T${inspectedAirfield.observed_turn} 侦察快照` : '战前基础情报（未侦察）' }}<template v-if="inspectedAirfield.bda_pending"> · 已遭打击，待补充侦察复查（BDA）</template></small></div><div class="fleet-workbench-actions"><button aria-label="关闭机场情报" @click="inspectedAirfieldID = ''">×</button></div></header>
                <div class="airfield-intel-body">
                  <AirfieldCounter :airfield="airfieldContactStatus(inspectedAirfield)" :viewer="state.you.faction" />
                  <dl class="airfield-intel-stats">
                    <div><dt>生命值</dt><dd>{{ inspectedAirfield.strength ?? 0 }} / {{ inspectedAirfield.max_strength ?? 0 }}</dd></div>
                    <div><dt>{{ inspectedAirfield.type === 'seaplane' ? '水上起降位' : '可用跑道' }}</dt><dd>{{ inspectedAirfield.runways }}<template v-if="inspectedAirfield.type !== 'seaplane'"> / {{ inspectedAirfield.max_runways ?? inspectedAirfield.runways }}</template></dd></div>
                    <div><dt>重型防空</dt><dd>{{ inspectedAirfield.heavy_aa ?? 0 }}</dd></div>
                    <div><dt>轻型防空</dt><dd>{{ inspectedAirfield.light_aa ?? 0 }}</dd></div>
                    <div :title="coastalGunHint(inspectedAirfield.coastal, inspectedAirfield.coastal_caliber, inspectedAirfield.coastal_fortified)"><dt>岸炮</dt><dd :class="{ 'coastal-fortified': (inspectedAirfield.coastal ?? 0) > 0 && inspectedAirfield.coastal_fortified }">{{ formatCoastalGuns(inspectedAirfield.coastal, inspectedAirfield.coastal_caliber) }}</dd></div>
                    <div><dt>雷达</dt><dd>{{ inspectedAirfield.radar ? '有' : '无' }}</dd></div>
                  </dl>
                </div>
              </section>
              <!-- 潜艇战报：交战双方的舰队与潜艇已经在同一格遭遇，所以两边都看得到。 -->
              <section v-if="subBattles.length" class="side-card submarine-battles-card">
                <div class="side-card-head"><span class="section-kicker">SUBMARINE REPORTS</span><span>{{ subBattles.length }}</span></div>
                <div class="submarine-battle-list">
                  <p v-for="battle in [...subBattles].reverse().slice(0, 4)" :key="battle.id" class="submarine-battle-row">{{ battle.summary }}</p>
                </div>
              </section>
              <aside v-if="selectedUnit && shipDetailOpen" class="side-card selection-card map-selection-card">
                <div class="side-card-head"><span class="section-kicker">SHIP DETAIL</span><button aria-label="关闭舰船详情" @click="shipDetailOpen = false">×</button></div>
                <div class="selected-detail"><ShipCard :key="selectedUnit.id" :unit="selectedUnit" :mask-name="selectedUnit.faction !== state.you.faction" /></div>
              </aside>
              <details class="map-lobby-panel">
                <summary><span>战局 / 房间</span><b>{{ readyCount }} / {{ state.players.length }} 就绪</b></summary>
                <div class="map-lobby-content">
                  <section class="side-card commander-card"><div class="section-kicker">YOUR COMMAND</div><div class="commander-line"><div class="faction-seal" :class="`seal-${state.you.faction.toLowerCase()}`">{{ state.you.faction }}</div><div><h2>{{ state.you.name }}</h2><span>{{ state.you.faction === 'A' ? '苍蓝舰队' : '赤红舰队' }} · 参战玩家</span></div></div><div class="room-code"><span>ROOM</span><code>{{ state.room_id }}</code></div></section>
                  <section v-if="state.join_token" class="side-card invite-card"><div><span class="section-kicker">INVITE PLAYER</span></div><button class="token-display" @click="copyToken"><code>{{ state.join_token }}</code><span>{{ copied ? '已复制' : '复制' }}</span></button></section>
                  <section class="side-card orders-card"><div class="side-card-head"><span class="section-kicker">PENDING ORDERS</span><span>{{ state.orders.length }}</span></div><div v-if="state.orders.length" class="order-list"><div v-for="order in state.orders" :key="order.unit_id || order.task_id"><span>{{ order.task_id ? `任务 ${order.task_id}` : unitName(order.unit_id) }}</span><code>{{ order.type === 'MERGE_FLEET' ? `整编 → ${unitName(order.target_unit_id || '')}` : order.type === 'REORGANIZE_HEX' ? `整编hex ${order.coord}` : order.type === 'RECALL_AIR' ? '无线电召回' : order.type === 'RETASK_AIR' ? `无线电改令 → ${order.task_kind}` : `预定 → ${order.coord}` }}</code><button aria-label="取消命令" @click="clearOrder(order)">×</button></div></div><p v-else class="empty-copy">尚未下达移动或整编命令</p>
                    <div class="supply-summary"><span>滩头物资</span><b>{{ shoreSupplyTotal }}</b><small v-for="(value, coord) in state.shore_supplies || {}" :key="coord">{{ coord }}:{{ value }}</small></div>
                    <div v-if="baseSupplyTotal" class="supply-summary"><span>基地物资</span><b>{{ baseSupplyTotal }}</b><small v-for="(value, coord) in state.base_supplies || {}" :key="coord">{{ coord }}:{{ value }}</small></div>
                    <div v-if="enemyShoreSupplyTotal" class="supply-summary enemy-supplies"><span>敌方滩头物资</span><b>{{ enemyShoreSupplyTotal }}</b><small v-for="(value, coord) in state.enemy_shore_supplies || {}" :key="coord">{{ coord }}:{{ value }}</small><small class="supply-hint">可派舰队岸轰清除</small></div>
                    <div v-if="enemyBaseSupplyTotal" class="supply-summary enemy-supplies"><span>敌方基地物资</span><b>{{ enemyBaseSupplyTotal }}</b><small v-for="(value, coord) in state.enemy_base_supplies || {}" :key="coord">{{ coord }}:{{ value }}</small><small class="supply-hint">可派舰队炮击或空袭摧毁</small></div>
                  </section>
                  <section class="side-card players-card"><div class="side-card-head"><span class="section-kicker">PLAYERS</span></div><div v-for="player in state.players" :key="player.id" class="player-row"><span class="player-faction" :class="`seal-${player.faction.toLowerCase()}`">{{ player.faction }}</span><span>{{ player.name }}</span><i :class="{ online: player.connected }"></i><b :class="{ ready: player.ready }">{{ player.ready ? '已就绪' : '部署中' }}</b></div></section>
                  <section class="side-card log-card"><div class="side-card-head"><span class="section-kicker">COMBAT LOG</span><button class="text-button" @click="activePanel = 'log'">全部日志</button></div><div class="event-list"><div v-for="event in orderedEvents.slice(0, 4)" :key="event.id" class="event-row"><span>T{{ String(event.turn).padStart(2, '0') }}</span><p>{{ event.text }}</p></div></div></section>
                </div>
              </details>
            </div>
            <div class="map-help"><b>操作方式</b><span>拖动 = 规划本回合航向（结算时执行）</span><i>→</i><span>黄框虚线为已规划，箭头标出目标hex</span><i>→</i><span>点击多舰队hex可整编</span><i>→</i><span>舰队面板里可设目的地，自动航行</span><MapLegend /></div>
          </section>
        </div>

        <section v-else-if="activePanel === 'rules'" class="workspace-page">
          <span class="section-kicker">OPERATION BRIEF</span>
          <h1>{{ state.scenario.name }}</h1>
          <article class="briefing-card">
            <header><span class="section-kicker">MISSION</span><h2>战役简报</h2></header>
            <div class="briefing-copy">{{ state.scenario.description }}</div>
            <div v-if="state.objectives?.length" class="briefing-objectives">
              <div v-for="objective in state.objectives" :key="objective.id" class="briefing-objective">
                <span class="briefing-side" :class="objective.faction === 'A' ? 'side-a' : objective.faction === 'B' ? 'side-b' : 'side-score'">{{ objective.faction === 'A' ? '美军' : objective.faction === 'B' ? '日军' : '计分' }}</span>
                <p>{{ objective.text || objective.id }}</p>
              </div>
            </div>
          </article>
          <div class="document-grid"><article><h2>剧本详情</h2><RouterLink class="secondary-link" :to="`/scenarios/${state.scenario.id}`">查看战役背景、部署、编成与特殊规则 →</RouterLink></article><article><h2>完整规则</h2><RouterLink class="secondary-link" to="/rules">查看判定、数值与结算顺序 →</RouterLink></article><article><h2>界面操作</h2><RouterLink class="secondary-link" to="/guide">查看操作指引 →</RouterLink></article></div></section>
        <section v-else-if="activePanel === 'settings'" class="workspace-page"><span class="section-kicker">SETTINGS</span><h1>作战室设置</h1><div class="settings-grid"><div class="side-card"><h2>当前会话</h2><p>指挥官：{{ state.you.name }}</p><p>阵营：{{ state.you.faction }} · 内部房间 ID：<code>{{ state.room_id }}</code></p><p v-if="state.join_token">房间 token：<code>{{ state.join_token }}</code></p><p>连接方式：{{ socketStatus === 'online' ? 'WebSocket实时同步' : 'WebSocket重连中' }}</p></div><div class="side-card"><h2>地图与资源</h2><p>坐标格式：ABCD（行 + 列）</p><p>地图与剧本从服务器持久化内容目录载入。</p><RouterLink class="secondary-link" to="/api-docs" target="_blank">查看API与AI扩展文档 ↗</RouterLink></div><div class="side-card"><h2>屏幕显示</h2><p>全屏会请求隐藏安卓状态栏并保留三键导航，实际系统栏行为由浏览器和安卓版本决定。宽屏工作区会横向扩展，系统导航边距由浏览器或安卓应用处理。</p><button v-if="fullscreenSupported" class="secondary-button fullscreen-settings-button" @click="toggleFullscreen">{{ fullscreenActive ? '退出沉浸全屏' : '进入沉浸全屏' }}</button><p v-else>当前浏览器不支持网页全屏，可将游戏安装到主屏幕后使用全屏模式。</p><p v-if="fullscreenError" class="fullscreen-error">{{ fullscreenError }}</p></div></div></section>
        <AviationPanel v-else-if="activePanel === 'aviation'" :key="selectedAirfield ? 'airfield-' + selectedAirfield.unit_id : 'fleet'" :aviation="aviationCarriers ?? state.aviation" :units="ownUnits" :fleet-id="aviationFleetId" :targets="strikeTargets" :player-faction="state.you.faction" :focus-unit-id="aviationFocusID" :selected-aircraft-id="selectedAirTaskID" :busy="actionBusy || locked" :locked="locked" :airfield="selectedAirfield" :airfields="myAirfields" :radio-tasks="state.radio_tasks" :clock="state.clock" @command="airCommand" @select-aircraft="selectAircraft" @select-target="chooseStrikeTarget" @retask-target="retaskAviationTask" @night-eta="openStrikeEta" />
        <ResultsPanel v-else-if="activePanel === 'results'" :state="state" />
        <section v-else class="workspace-page"><span class="section-kicker">EVENT LOG</span><h1>日志信息</h1><div class="full-log"><div v-for="event in orderedEvents" :key="event.id" class="full-log-row"><span>T{{ String(event.turn).padStart(2, '0') }}</span><code>#{{ event.id }}</code><p>{{ event.text }}</p><time>{{ new Date(event.created_at).toLocaleTimeString() }}</time></div></div></section>
      </template>
    </div>

    <div v-if="fleetChoiceCoord && fleetChoices.length > 1" class="fleet-dialog" @click.self="fleetChoiceCoord = ''">
      <section class="fleet-modal fleet-selector" role="dialog" aria-modal="true" aria-label="选择舰队">
        <header><div><span class="section-kicker">HEX {{ fleetChoiceCoord }} · FLEET SELECT</span><h2>选择舰队</h2></div><button aria-label="关闭" @click="fleetChoiceCoord = ''">×</button></header>
        <p class="manager-hint">该hex存在多支舰队。选择一个舰队选项卡后，才会在海图上显示对应的舰队细节。</p>
        <div class="fleet-choice-list">
          <button v-for="fleet in fleetChoices" :key="fleet.fleet_id" class="fleet-choice-main" :data-fleet-choice-id="fleet.fleet_id" @click="chooseFleet(fleet.id)">
            <span class="unit-type-badge">{{ fleet.type }}</span>
            <span><strong>{{ fleet.name }}</strong><small>{{ fleet.count }}艘 · 强度{{ fleet.strength }}/{{ fleet.max_strength }} · {{ fleet.coord }}</small></span>
          </button>
        </div>
      </section>
    </div>

    <div v-if="splitOpen" class="fleet-dialog" @click.self="closeSplit">
      <section class="fleet-modal fleet-manager split-modal">
        <header><div><span class="section-kicker">SPLIT FLEET · {{ selectedFleet?.coord }}</span><h2>舰队拆分</h2></div><button aria-label="关闭" @click="closeSplit">×</button></header>
        <p class="manager-hint">选择要拆出去的舰船：拆出后成为新舰队，两队都不影响移动和冷却。反潜战里把带深弹的船拆出去，正在被追踪的潜艇会交给新舰队继续反潜。</p>
        <div class="fleet-counter-grid manager-counter-grid">
          <div v-for="member in (selectedFleet?.members || [])" :key="member.id" class="manager-counter" :class="{ selected: splitSelection.includes(member.id) }" :data-ship-id="member.id">
            <button class="fleet-counter-button" @click="toggleSplitMember(member.id)"><ShipCounter :unit="member" /></button>
          </div>
        </div>
        <footer class="manager-actions"><span>已选 {{ splitSelection.length }} / {{ selectedFleet?.members.length || 0 }} 艘</span><button class="reset-button" @click="splitSelection = []">全不选</button><button class="apply-button" :disabled="actionBusy || !splitSelection.length" @click="applySplit">拆出 {{ splitSelection.length }} 艘</button></footer>
      </section>
    </div>

    <div v-if="menuCoord" class="fleet-dialog" @click.self="closeManager">
      <section class="fleet-modal fleet-manager">
        <header><div><span class="section-kicker">HEX {{ menuCoord }} · FLEET ORGANIZATION</span><h2>舰队整编</h2></div><button aria-label="关闭" @click="closeManager">×</button></header>
        <p class="manager-hint">选择“默认”将舰队置顶并设为操作对象。点击舰船可多选（可跨舰队），再点目标舰队的转移按钮一次移动所选舰船；也可以整支合并。要拆出反潜支队请用舰队详情里的【舰队拆分】。</p>
        <div class="fleet-columns">
          <article v-for="fleet in menuFleets" :key="fleet.fleet_id" class="fleet-column" :class="{ default: selectedFleet?.fleet_id === fleet.fleet_id, 'merge-source': mergeSourceID === fleet.fleet_id, 'transfer-target': movingMemberIDs.length && !fleet.members.some((unit) => movingMemberIDs.includes(unit.id)) }">
            <header><div><span class="unit-type-badge">{{ fleet.type }}</span><h3>{{ fleet.name }}</h3><small>{{ fleet.count }}艘 · 强度{{ fleet.strength }}/{{ fleet.max_strength }}</small><small v-if="draftEscortShortfall[fleet.fleet_id]" class="escort-shortfall">护航不足：{{ draftEscortShortfall[fleet.fleet_id].escorts }}/{{ draftEscortShortfall[fleet.fleet_id].need }}</small></div><button class="default-button" @click="selectedID = fleet.id">{{ selectedFleet?.fleet_id === fleet.fleet_id ? '默认' : '设为默认' }}</button></header>
            <div class="fleet-counter-grid manager-counter-grid">
              <div v-for="member in fleet.members" :key="member.id" class="manager-counter" :class="{ selected: movingMemberIDs.includes(member.id) }">
                <button class="fleet-counter-button" :data-ship-id="member.id" :aria-pressed="movingMemberIDs.includes(member.id)" @click="toggleMovingMember(member.id)"><ShipCounter :unit="member" /></button>
              </div>
            </div>
            <button v-if="movingMemberIDs.length && !fleet.members.some((unit) => movingMemberIDs.includes(unit.id))" class="transfer-button" @click="transferMembers(fleet.fleet_id)">转移 {{ movingMemberIDs.length }} 艘到此舰队</button>
            <footer v-if="!movingMemberIDs.length"><button v-if="!mergeSourceID" @click="mergeSourceID = fleet.fleet_id">合并舰队</button><button v-else-if="mergeSourceID === fleet.fleet_id" disabled>当前整编源</button><button v-else class="confirm" @click="mergeDraftInto(fleet.fleet_id)">合并到此队</button></footer>
          </article>
        </div>
        <footer class="manager-actions"><button class="reset-button" @click="openManager(menuCoord)">重置</button><button v-if="movingMemberIDs.length" class="reset-button" @click="movingMemberIDs = []">全不选</button><span>{{ movingMemberIDs.length ? `已选 ${movingMemberIDs.length} 艘，请选择目标舰队或全不选` : draftInvalid ? '有编队护航不足，补齐后才能提交' : '整编由服务器立即生效' }}</span><button class="apply-button" :disabled="actionBusy || draftInvalid || movingMemberIDs.length > 0" @click="applyReorganization">应用整编</button></footer>
      </section>
    </div>

    <!-- 命令被拒/同步失败：居中弹窗，玩家看完自己关。不再占页面布局，也不会挡着海图等下一次成功操作。 -->
    <!-- 挂载错配：同样是弹窗，玩家看完自己关；命令已经收下了，不改任何状态。 -->
    <div v-if="loadoutHint" class="fleet-dialog" @click.self="loadoutHint = ''">
      <section class="fleet-modal" role="alertdialog" aria-modal="true" aria-label="挂载提示">
        <header><div><span class="section-kicker">LOADOUT NOTICE</span><h2>挂载提示</h2></div><button aria-label="关闭" @click="loadoutHint = ''">×</button></header>
        <p class="error-modal-text">{{ loadoutHint }}</p>
        <footer class="error-modal-actions"><button class="apply-button" @click="loadoutHint = ''">知道了</button></footer>
      </section>
    </div>
    <div v-if="entryNotice" class="fleet-dialog" @click.self="dismissEntryNotice">
      <section class="fleet-modal" role="alertdialog" aria-modal="true" aria-label="情报通报">
        <header><div><span class="section-kicker">INTELLIGENCE REPORT</span><h2>情报通报</h2></div><button aria-label="关闭" @click="dismissEntryNotice">×</button></header>
        <p class="error-modal-text">{{ entryNotice }}</p>
        <footer class="error-modal-actions"><button class="apply-button" @click="dismissEntryNotice">知道了</button></footer>
      </section>
    </div>
    <div v-if="surrenderConfirmOpen && !state?.outcome" class="fleet-dialog" @click.self="surrenderConfirmOpen = false">
      <section class="fleet-modal surrender-modal" role="alertdialog" aria-modal="true" aria-label="确认是否投降">
        <header><div><span class="section-kicker">SURRENDER</span><h2>确认是否投降</h2></div><button aria-label="关闭" :disabled="actionBusy" @click="surrenderConfirmOpen = false">×</button></header>
        <p class="error-modal-text">投降后将立即结束对局，由对方获得战略胜利，并总结当前积分与双方损失。此操作无法撤销。</p>
        <p class="surrender-score">当前 VP　我方 {{ formatVP(scoreBoard.mine) }} : {{ formatVP(scoreBoard.enemy) }} 敌方</p>
        <footer class="error-modal-actions"><button class="reset-button" :disabled="actionBusy" @click="surrenderConfirmOpen = false">取消</button><button class="surrender-confirm-button" :disabled="actionBusy" @click="confirmSurrender">{{ actionBusy ? '正在结算…' : '确认投降' }}</button></footer>
      </section>
    </div>
    <div v-if="error" class="fleet-dialog error-dialog" @click.self="dismissError">
      <section class="fleet-modal error-modal" role="alertdialog" aria-modal="true" aria-label="操作未生效">
        <header><div><span class="section-kicker">COMMAND REJECTED</span><h2>操作未生效</h2></div><button aria-label="关闭" @click="dismissError">×</button></header>
        <p class="error-modal-text">{{ error }}</p>
        <footer class="error-modal-actions"><button class="apply-button" @click="dismissError">知道了</button></footer>
      </section>
    </div>

    <!-- 得分明细：侧栏 VP 旁边那个按钮点开的。同一笔账摊成两栏——我方得了几分、
         对方从我们身上拿了多少，每条都写清是哪一方的损失折算的。 -->
    <div v-if="scoreDetailOpen" class="fleet-dialog score-dialog" @click.self="scoreDetailOpen = false">
      <section class="fleet-modal score-modal" role="dialog" aria-modal="true" aria-label="战果分明细">
        <header><div><span class="section-kicker">{{ state?.scores_final ? 'VICTORY POINTS · FINAL' : 'VICTORY POINTS' }}</span><h2>{{ state?.scores_final ? '最终得分明细' : '得分明细' }}</h2></div><button aria-label="关闭" @click="scoreDetailOpen = false">×</button></header>
        <p class="score-intro" v-if="state?.scores_final">最终确认比分 {{ formatVP(scoreBoard.mine) }} : {{ formatVP(scoreBoard.enemy) }}（已计入全部真实敌机损失与投送目标结算）。</p>
        <p class="score-intro" v-else>当前比分 {{ formatVP(scoreBoard.mine) }} : {{ formatVP(scoreBoard.enemy) }} —— 击沉、重创与击落按己方战报计入；投送分为实时真实值，终局按真实损失结算。</p>
        <div class="score-columns">
          <article class="score-column">
            <header><span>我方得分</span><strong>{{ formatVP(scoreBoard.mine) }}</strong></header>
            <p v-if="!scoreDetail.mineRows.length" class="score-empty">还没有战果：击沉对方舰船、打瘫对方航母、击落对方航空算子都会计分。</p>
            <ul v-else class="score-lines">
              <li v-for="(line, index) in scoreDetail.mineRows" :key="line.kind + '-' + index">
                <span class="score-line-tag">{{ scoreLineTag(line) }}</span>
                <p>{{ displayEventText(line.text) }}<small v-if="line.turn">（T{{ line.turn }}）</small></p>
                <b>+{{ formatVP(line.points) }}</b>
              </li>
            </ul>
          </article>
          <article class="score-column enemy">
            <header><span>对方得分</span><strong>{{ formatVP(scoreBoard.enemy) }}</strong></header>
            <p v-if="!scoreDetail.enemyRows.length" class="score-empty">对方还没有战果。</p>
            <ul v-else class="score-lines">
              <li v-for="(line, index) in scoreDetail.enemyRows" :key="line.kind + '-' + index">
                <span class="score-line-tag">{{ scoreLineTag(line) }}</span>
                <p>{{ displayEventText(line.text) }}<small v-if="line.turn">（T{{ line.turn }}）</small></p>
                <b>+{{ formatVP(line.points) }}</b>
              </li>
            </ul>
          </article>
        </div>
        <footer class="score-rules">计分规则：航母按机库容量、战列舰 6、重巡 3、轻巡 2、驱逐/运输船 1；航母丧失作战能力按机库一半（先瘫后沉不重复领）；{{ aircraftScoreRule }}；投送目标按目标分值。</footer>
      </section>
    </div>

    <!-- 打击编队的时间表：选定目标是"确认/取消"——确认才下发命令；下发之后再打开是只读查看。 -->
    <div v-if="strikeEtaOpen" class="fleet-dialog strike-eta-dialog" @click.self="dismissStrikeEta">
      <section class="fleet-modal strike-eta-modal" role="dialog" aria-modal="true" aria-label="打击编队预计时间">
        <header><div><span class="section-kicker">AIR STRIKE · TIMELINE</span><h2>{{ strikeEtaTask?.name || '打击编队' }}</h2></div><button aria-label="关闭" @click="dismissStrikeEta">×</button></header>
        <dl v-if="strikeEtaTimes.target || strikeEtaTimes.landed" class="strike-eta-rows">
          <div v-if="strikeTargetDraft"><dt>打击目标</dt><dd>{{ strikeTargetDraft.preview.coord }}</dd></div>
          <div><dt>抵达目标预计</dt><dd>{{ strikeEtaTimes.target || '——' }}</dd></div>
          <div><dt>完全降落预计</dt><dd>{{ strikeEtaTimes.landed || '——' }}</dd></div>
        </dl>
        <p v-if="strikeEtaNightNote" class="strike-eta-night" role="alert">{{ strikeEtaNightNote }}</p>
        <p v-if="strikeTargetDraft" class="strike-eta-note">{{ strikeEtaDraftNote }}</p>
        <footer v-if="strikeTargetDraft" class="error-modal-actions">
          <button class="reset-button" :disabled="actionBusy" @click="dismissStrikeEta">取消</button>
          <button class="apply-button" :disabled="actionBusy" @click="confirmStrikeTarget">{{ actionBusy ? '正在提交…' : strikeEtaConfirmLabel }}</button>
        </footer>
        <footer v-else class="error-modal-actions"><button class="apply-button" @click="dismissStrikeEta">知道了</button></footer>
      </section>
    </div>
  </main>
</template>