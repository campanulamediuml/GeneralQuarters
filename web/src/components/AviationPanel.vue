<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import type { AirTask, AirUnit, AviationView, CarrierAirStatus, GroundAirStatus, Player, ReconHeading, StrikeTarget, Unit } from '../types'
import { airfieldTypeHint, airfieldTypeLabel } from '../airfields'
import { airTaskTargetLabel } from '../strikeTargets'
import { airTaskSpeedLabel } from '../airFormation'
import AircraftCounter from './AircraftCounter.vue'
import AirfieldCounter from './AirfieldCounter.vue'
import AppSelect from './AppSelect.vue'
import ShipCounter from './ShipCounter.vue'

type AirCommandType = 'LAUNCH_CAP' | 'LAUNCH_ASW' | 'LAUNCH_RECON' | 'LAUNCH_STRIKE' | 'LAUNCH_COVER' | 'LAUNCH_TRANSFER' | 'RETURN_TO_HANGAR' | 'LIFT_TO_DECK' | 'RECOVER_AIR' | 'PRIORITIZE_AIR_TASK' | 'SET_AIR_CYCLE' | 'RECALL_AIR' | 'RETASK_AIR' | 'RETARGET_AIR' | 'SET_STRIKE_DISPERSION'
type CommandOptions = { heading?: ReconHeading; sector_width?: 60 | 120; task_id?: string; coord?: string; task_kind?: string; loadout?: string; disperse?: boolean; cycle?: boolean; lane?: number }
type TaskLane = { id: string; name: string; kind: string; slot?: number }
type AirZone = 'hangar' | 'deck' | 'elevator'
type AircraftStack = { aircraft: AirUnit; ids: string[] }

const props = defineProps<{ aviation: AviationView; units: Unit[]; fleetId: string; targets: StrikeTarget[]; playerFaction: Player['faction']; focusUnitId?: string; selectedAircraftId?: string; busy: boolean; clock?: import('../types').GameClock | null; locked?: boolean; airfield?: GroundAirStatus | null; airfields?: GroundAirStatus[]; radioTasks?: { task_id: string; kind: string; coord: string; airborne: number; used: boolean; chance: number; distance: number }[] }>()

// 本回合已就绪 = 冻结：界面只保留查看，任何会改动状态的动作都就地拦下，
// 不要等命令发到服务端再弹一个 409。
function refuseLocked() {
  if (!props.locked) return false
  selectionHint.value = '本回合已就绪，操作已锁定：等双方就绪由服务器结算，下一回合才能再操作'
  return true
}

// 每个空中编队每回合各一次无线电机会：发出即消耗，失败也不能再发。
type RadioStatus = { used: boolean; chance: number; distance: number }
function radioStatus(taskID: string): RadioStatus | undefined {
  return props.radioTasks?.find((item) => item.task_id === taskID)
}
// 每种编队能用的无线电操作：CAP／空中掩护只能 RTB；打击/转场可以改目标或召回。
function radioActions(task: AirTask) {
  const actions = { rtb: false, retarget: false, retask: '' }
  if (!task.airborne_count) return actions
  if (task.kind === 'attack' && task.aircraft.some((aircraft) => !airborneStatus.has(aircraft.status))) return actions
  if (task.kind === 'cap' || task.kind === 'cover') actions.rtb = true
  if (task.kind === 'attack' || task.kind === 'transfer') {
    actions.rtb = true
    actions.retarget = true
    // 空中只能在打击和转场之间切换，不能改成 CAP 或侦察。
    actions.retask = task.kind === 'attack' ? 'transfer' : 'attack'
  }
  return actions
}

// 挂载选项和名字都由服务端下发（机型能力 ∩ 当前补给点）：前端只渲染。
// 空串是"无挂载"：机库里的默认状态，选一套挂载才是整备的开始。
function loadoutOptionsFor(aircraft: AirUnit) {
  return (aircraft.loadout_options || []).map((option) => option.id)
}

// 选项名字用服务端给的那份；当前挂载可能已经不在选项里（换了母舰），也照样有服务端名字。
function loadoutOptionLabel(aircraft: AirUnit, option: string) {
  // 空串是"无挂载"：那是前端的一个动作（卸弹回机库），不是服务端挂载表里的一项。
  if (!option) return '无挂载'
  const found = (aircraft.loadout_options || []).find((item) => item.id === option)
  return found?.label || option
}


// 当前挂载的中文名也是服务端给的：前端不再维护 id→名字的映射表。
function loadoutName(aircraft: AirUnit) {
  const name = aircraft.loadout ? aircraft.loadout_label || '' : ''
  const parts = [name, aircraft.tank_dropped && aircraft.loadout !== 'bomb' ? '已投副油箱' : ''].filter(Boolean)
  return parts.length ? ` · ${parts.join(' · ')}` : ''
}

// 机库/甲板上的挂载下拉比任务栏多一项"无挂载"：清空挂载就是卸弹回机库。
function loadoutSelectOptions(aircraft: AirUnit, includeEmpty = false) {
  const ids = includeEmpty ? ['', ...loadoutOptionsFor(aircraft)] : loadoutOptionsFor(aircraft)
  const options = ids.map((option) => ({ value: option, label: loadoutOptionLabel(aircraft, option) }))
  if (aircraft.loadout && !options.some((option) => option.value === aircraft.loadout)) {
    options.push({ value: aircraft.loadout, label: aircraft.loadout_label || aircraft.loadout })
  }
  return options
}

function setLoadout(ids: string[], loadout: string) {
  if (refuseLocked()) return
  emit('command', 'SET_LOADOUT' as AirCommandType, ids, { loadout })
}

function radioTitle(taskID: string) {
  const status = radioStatus(taskID)
  if (!status) return ''
  if (status.used) return '本回合已发过无线电，不能再次通信'
  return `无线电：最近友军 ${status.distance} hex，成功率 ${status.chance}%`
}

// 航空面板同时服务航母和机场：机场的跑道数决定每回合起降作业预算，不是停机容量。
// 水机基地也是机场——它只是没有跑道，但仍然有机库、防空和生命值，不能当航母画。
const AIRFIELD_TYPES = new Set(['small', 'medium', 'large', 'seaplane'])
function isAirfield(carrier: CarrierAirStatus) {
  // carrier.type 是服务端归一过的枚举（small/medium/large/seaplane），这里只做集合判断。
  return AIRFIELD_TYPES.has(carrier.type)
}
function airfieldUnit(unitID: string) {
  return props.airfields?.find((airfield) => airfield.unit_id === unitID)
}
function isSeaplaneBase(carrier: CarrierAirStatus) {
  return carrier.type === 'seaplane'
}
function spotsLabel(carrier: CarrierAirStatus) {
  if (isSeaplaneBase(carrier)) return `水上起降位 ${carrier.deck_length}`
  return isAirfield(carrier) ? `跑道 ${carrier.deck_length}` : `甲板 ${carrier.deck_length}`
}
const emit = defineEmits<{
  command: [type: AirCommandType, aircraftIDs: string[], options?: CommandOptions]
  selectAircraft: [aircraftID: string]
  selectTarget: [taskID: string]
  retaskTarget: [taskID: string, taskKind: 'attack' | 'transfer']
  nightEta: [taskID: string]
}>()
const fleetCarrierIDs = computed(() => new Set(props.units.filter((unit) => (unit.fleet_id || unit.id) === props.fleetId).map((unit) => unit.id)))
// 机场的 unit_id 就是机场 ID（不在地图舰船投影里），因此先按 unit_id 直接匹配，再回退到"所属舰队"匹配。
const carriers = computed(() => {
  if (!props.fleetId) return props.aviation.carriers
  const direct = props.aviation.carriers.filter((carrier) => carrier.unit_id === props.fleetId)
  if (direct.length) return direct
  return props.aviation.carriers.filter((carrier) => fleetCarrierIDs.value.has(carrier.unit_id))
})
const tasks = computed(() => (props.fleetId ? props.aviation.tasks.filter((task) => task.fleet_id === props.fleetId || (!task.fleet_id && fleetCarrierIDs.value.has(task.carrier_id))) : props.aviation.tasks).filter((task) => !task.retired))
const selectedCarrierID = ref('')
const selectionMode = ref<'single' | 'type'>('single')
const expandStacks = ref(false)
const selectedIDs = ref<string[]>([])
// 选中的算子里哪些还在机库里：决定"提升到甲板"按钮要不要出现。
const selectedHangarIDs = computed(() => {
  const inHangar = new Set(aircraftAt('hangar').map((item) => item.id))
  return selectedIDs.value.filter((id) => inHangar.has(id))
})
const draggingIDs = ref<string[]>([])
const dragOver = ref('')
const selectionHint = ref('')
const reconAircraftIDs = ref<string[]>([])
const reconTaskID = ref('')
const reconHeading = ref<ReconHeading>('W')
const reconWidth = ref<60 | 120>(60)
const lanes: TaskLane[] = [
  { id: 'recon-1', name: '空中侦察 I', kind: 'recon', slot: 0 },
  { id: 'recon-2', name: '空中侦察 II', kind: 'recon', slot: 1 },
  { id: 'strike-1', name: '打击任务 I', kind: 'attack', slot: 0 },
  { id: 'strike-2', name: '打击任务 II', kind: 'attack', slot: 1 },
  { id: 'cover-1', name: '空中掩护', kind: 'cover', slot: 0 },
  { id: 'transfer-1', name: '转场', kind: 'transfer', slot: 0 },
  { id: 'asw-1', name: '反潜巡逻', kind: 'asw', slot: 0 },
  { id: 'cap', name: 'CAP', kind: 'cap' },
]
const headings: { id: ReconHeading; arrow: string; name: string }[] = [
  { id: 'NE', arrow: '↗', name: '东北' },
  { id: 'E', arrow: '→', name: '东' },
  { id: 'SE', arrow: '↘', name: '东南' },
  { id: 'SW', arrow: '↙', name: '西南' },
  { id: 'W', arrow: '←', name: '西' },
  { id: 'NW', arrow: '↖', name: '西北' },
]
const headingRotation: Record<ReconHeading, number> = { E: 0, SE: 60, SW: 120, W: 180, NW: 240, NE: 300 }
const selectedCarrier = computed(() => carriers.value.find((carrier) => carrier.unit_id === selectedCarrierID.value))
// 当前看的这支部队是不是机场：机场没有升降机/甲板，面板里跟"提升、下降、甲板"有关的说法都要换掉，
// 否则岸基飞机在跑道上待命，提示却写着"甲板待飞 · 可拖回排队下降"。
const airfieldMode = computed(() => Boolean(selectedCarrier.value && isAirfield(selectedCarrier.value)))
const selectedUnit = computed(() => props.units.find((unit) => unit.id === selectedCarrierID.value))
const landingAircraft = computed(() => props.aviation.landing_queues?.find((queue) => queue.fleet_id === props.fleetId)?.aircraft || [])
const reconTask = computed(() => tasks.value.find((task) => task.id === reconTaskID.value && task.kind === 'recon'))
const reconAircraft = computed(() => {
  for (const carrier of carriers.value) {
    const aircraft = carrier.aircraft.find((item) => item.id === reconAircraftIDs.value[0])
    if (aircraft) return aircraft
  }
  return undefined
})

watch(carriers, (items) => {
  if (!items.some((item) => item.unit_id === selectedCarrierID.value)) selectedCarrierID.value = items.some((item) => item.unit_id === props.focusUnitId) ? props.focusUnitId || '' : items[0]?.unit_id || ''
}, { immediate: true })
watch(() => props.focusUnitId, (unitID) => {
  if (unitID && carriers.value.some((item) => item.unit_id === unitID)) {
    selectedCarrierID.value = unitID
    selectedIDs.value = []
  }
})
watch(selectedCarrier, (carrier) => {
  const valid = new Set(carrier?.aircraft.map((aircraft) => aircraft.id) || [])
  selectedIDs.value = selectedIDs.value.filter((id) => valid.has(id))
})

function selectCarrier(carrier: CarrierAirStatus) {
  selectedCarrierID.value = carrier.unit_id
  selectedIDs.value = []
  selectionHint.value = ''
}

function carrierUnit(unitID: string) {
  return props.units.find((unit) => unit.id === unitID)
}

function counterSelection(aircraft: AirUnit, stackIDs: string[]) {
  if (selectionMode.value === 'single') return [aircraft.id]
  const carrier = carriers.value.find((item) => item.unit_id === aircraft.carrier_id)
  if (!carrier) return stackIDs
  const key = aircraftStackKey(aircraft)
  return carrier.aircraft.filter((item) => aircraftStackKey(item) === key).map((item) => item.id)
}

function currentCarrierAircraftIDs(ids: string[]) {
  const own = new Set(selectedCarrier.value?.aircraft.map((aircraft) => aircraft.id) || [])
  return ids.filter((id) => own.has(id))
}

function selectedTaskStack(task: AirTask, stack: AircraftStack): AircraftStack | undefined {
  const ids = stack.aircraft.status === 'cap' ? stack.ids : currentCarrierAircraftIDs(stack.ids)
  const aircraft = task.aircraft.find((item) => item.id === ids[0])
  return aircraft ? { aircraft, ids } : undefined
}

function notifyNoOwnAircraft() {
  selectionHint.value = `${selectedCarrier.value?.name || '当前母舰'}在这组飞机中没有自己的飞机`
}

function selectTaskCounter(task: AirTask, stack: AircraftStack) {
  const selected = selectedTaskStack(task, stack)
  if (!selected) {
    notifyNoOwnAircraft()
    return
  }
  const ids = selected.aircraft.status === 'cap' && selectionMode.value === 'single' ? [selected.aircraft.id] : selected.ids
  selectCounter(selected.aircraft, ids, selected.aircraft.status === 'cap')
}

function startTaskDrag(task: AirTask, stack: AircraftStack, event: DragEvent) {
  if (refuseLocked()) {
    event.preventDefault()
    return
  }
  const selected = selectedTaskStack(task, stack)
  if (!selected) {
    event.preventDefault()
    notifyNoOwnAircraft()
    return
  }
  const ids = selected.aircraft.status === 'cap' && selectionMode.value === 'single' ? [selected.aircraft.id] : selected.ids
  startDrag(selected.aircraft, event, ids, selected.aircraft.status === 'cap')
}

function startTaskPointerDrag(task: AirTask, stack: AircraftStack, event: PointerEvent) {
  const selected = selectedTaskStack(task, stack)
  if (!selected) {
    notifyNoOwnAircraft()
    return
  }
  const ids = selected.aircraft.status === 'cap' && selectionMode.value === 'single' ? [selected.aircraft.id] : selected.ids
  startPointerDrag(selected.aircraft, event, ids, selected.aircraft.status === 'cap')
}

function selectCounter(aircraft: AirUnit, stackIDs: string[] = [aircraft.id], exactGroup = false) {
  if (!['hangar', 'service', 'deck', 'ready', 'cap'].includes(aircraft.status)) {
    emit('selectAircraft', aircraft.id)
    return
  }
  selectionHint.value = ''
  const group = exactGroup ? stackIDs : counterSelection(aircraft, stackIDs)
  const allSelected = group.every((id) => selectedIDs.value.includes(id))
  if (selectionMode.value === 'single') {
    selectedIDs.value = allSelected ? [] : group
  } else if (allSelected) {
    selectedIDs.value = selectedIDs.value.filter((id) => !group.includes(id))
  } else {
    selectedIDs.value = [...new Set([...selectedIDs.value, ...group])]
  }
}

let dragPreview: HTMLElement | undefined

function startDrag(aircraft: AirUnit, event: DragEvent, stackIDs: string[] = [aircraft.id], exactGroup = false) {
  if (refuseLocked()) {
    event.preventDefault()
    return
  }
  if (exactGroup) selectedIDs.value = [...stackIDs]
  else if (!selectedIDs.value.includes(aircraft.id)) selectedIDs.value = counterSelection(aircraft, stackIDs)
  else if (selectionMode.value === 'type') selectedIDs.value = [...new Set([...selectedIDs.value, ...counterSelection(aircraft, stackIDs)])]
  draggingIDs.value = [...selectedIDs.value]
  if (event.dataTransfer && event.currentTarget instanceof HTMLElement) {
    event.dataTransfer.effectAllowed = 'move'
    event.dataTransfer.setData('text/plain', draggingIDs.value.join(','))
    dragPreview?.remove()
    dragPreview = event.currentTarget.cloneNode(true) as HTMLElement
    dragPreview.classList.add('air-drag-preview')
    dragPreview.setAttribute('data-stack-count', String(draggingIDs.value.length))
    const bounds = event.currentTarget.getBoundingClientRect()
    dragPreview.style.cssText = `position:fixed;left:-1000px;top:0;width:${bounds.width}px;height:${bounds.height}px;pointer-events:none`
    const count = dragPreview.querySelector('.aircraft-stack-count')
    if (draggingIDs.value.length === 1) count?.remove()
    else if (count) count.textContent = `×${draggingIDs.value.length}`
    document.body.appendChild(dragPreview)
    event.dataTransfer.setDragImage(dragPreview, 40, 40)
  }
}

function endDrag() {
  dragPreview?.remove()
  dragPreview = undefined
  draggingIDs.value = []
  dragOver.value = ''
}

type AirPointerDrag = {
  pointerId: number
  aircraft: AirUnit
  stackIDs: string[]
  ids: string[]
  exactGroup: boolean
  startX: number
  startY: number
  x: number
  y: number
  // 手指按在算子上的位置（算子中心相对手指的偏移，屏幕像素）。影子按这个偏移跟着手指走，
  // 拖动过程中手指始终压在算子的同一处，而不是一开始就跳成以手指为中心。
  grabOffsetX: number
  grabOffsetY: number
  // 原算子在屏幕上的总缩放（整页的 zoom 乘上面板里套在算子外面的 zoom）。影子挂在 body 下，
  // 这些缩放都不再自动作用在它身上，要自己补上，影子里的算子才和原算子一样大。
  zoom: number
  active: boolean
}
type AirDropLocation = { key: string; target: string; taskID?: string }

const airPointerDrag = ref<AirPointerDrag>()
let suppressAirClickUntil = 0

// 从 element 往上到 body，把每一层自己设的 zoom 乘起来（zoom 不继承，但效果会一层层累乘到后代）。
function effectiveZoom(element: Element | null): number {
  let scale = 1
  for (let node = element; node && node !== document.body; node = node.parentElement) {
    const zoom = Number.parseFloat(getComputedStyle(node).zoom)
    if (Number.isFinite(zoom) && zoom > 0) scale *= zoom
  }
  return scale
}

function startPointerDrag(aircraft: AirUnit, event: PointerEvent, stackIDs: string[] = [aircraft.id], exactGroup = false) {
  if (event.pointerType === 'mouse' || !event.isPrimary || event.button !== 0 || props.busy || props.locked) return
  cancelPointerDrag()
  // 按下事件绑在算子组件上，事件的当前目标就是算子本身；取它自己，或者里面离得最近的那个。
  const source = event.currentTarget instanceof Element ? event.currentTarget.closest('.air-counter') : null
  const bounds = source?.getBoundingClientRect()
  airPointerDrag.value = {
    pointerId: event.pointerId,
    aircraft,
    stackIDs: [...stackIDs],
    ids: [...stackIDs],
    exactGroup,
    startX: event.clientX,
    startY: event.clientY,
    x: event.clientX,
    y: event.clientY,
    grabOffsetX: bounds ? bounds.left + bounds.width / 2 - event.clientX : 0,
    grabOffsetY: bounds ? bounds.top + bounds.height / 2 - event.clientY : 0,
    zoom: effectiveZoom(source),
    active: false,
  }
  window.addEventListener('pointermove', continuePointerDrag, { passive: false })
  window.addEventListener('pointerup', finishPointerDrag)
  window.addEventListener('pointercancel', cancelPointerDrag)
}

function continuePointerDrag(event: PointerEvent) {
  const drag = airPointerDrag.value
  if (!drag || drag.pointerId !== event.pointerId) return
  if (!drag.active && Math.hypot(event.clientX - drag.startX, event.clientY - drag.startY) < 8) return
  if (props.busy || refuseLocked()) {
    cancelPointerDrag()
    return
  }
  event.preventDefault()
  if (!drag.active) {
    drag.active = true
    if (drag.exactGroup) selectedIDs.value = [...drag.stackIDs]
    else if (!selectedIDs.value.includes(drag.aircraft.id)) selectedIDs.value = counterSelection(drag.aircraft, drag.stackIDs)
    else if (selectionMode.value === 'type') selectedIDs.value = [...new Set([...selectedIDs.value, ...counterSelection(drag.aircraft, drag.stackIDs)])]
    drag.ids = [...selectedIDs.value]
    draggingIDs.value = [...drag.ids]
  }
  drag.x = event.clientX
  drag.y = event.clientY
  dragOver.value = airDropLocationAt(event.clientX, event.clientY)?.key || ''
}

function airDropLocationAt(x: number, y: number): AirDropLocation | undefined {
  for (const element of document.elementsFromPoint(x, y)) {
    const lane = element.closest<HTMLElement>('[data-lane-id]')
    if (lane) {
      const task = element.closest<HTMLElement>('[data-task-id]')
      const laneID = lane.dataset.laneId || ''
      if (task?.dataset.taskId) return { key: `task-${task.dataset.taskId}`, target: laneID, taskID: task.dataset.taskId }
      return { key: laneID, target: laneID }
    }
    if (element.closest('[data-deck-zone]')) return { key: 'deck', target: 'deck' }
    if (element.closest('[data-landing-queue]')) return { key: 'landing', target: 'hangar' }
    if (element.closest('[data-drop-target="hangar"]')) return { key: 'hangar', target: 'hangar' }
  }
  return undefined
}

function finishPointerDrag(event: PointerEvent) {
  const drag = airPointerDrag.value
  if (!drag || drag.pointerId !== event.pointerId) return
  if (drag.active) {
    suppressAirClickUntil = Date.now() + 400
    const location = airDropLocationAt(event.clientX, event.clientY)
    if (location) {
      draggingIDs.value = [...drag.ids]
      if (location.target === 'deck') liftToDeck()
      else if (location.target === 'hangar') assignTarget('hangar')
      else {
        const task = location.taskID ? tasks.value.find((item) => item.id === location.taskID) : undefined
        const lane = lanes.find((item) => item.id === location.target)
        if (task && lane) dropOnTask(task, lane)
        else assignTarget(location.target)
      }
    }
  }
  cancelPointerDrag()
}

function cancelPointerDrag() {
  window.removeEventListener('pointermove', continuePointerDrag)
  window.removeEventListener('pointerup', finishPointerDrag)
  window.removeEventListener('pointercancel', cancelPointerDrag)
  if (airPointerDrag.value?.active) endDrag()
  airPointerDrag.value = undefined
  dragOver.value = ''
}

function suppressAirClick(event: MouseEvent) {
  if (Date.now() > suppressAirClickUntil) return
  suppressAirClickUntil = 0
  event.preventDefault()
  event.stopPropagation()
}

onUnmounted(() => {
  cancelPointerDrag()
  endDrag()
})

function assignTarget(target: string, taskID = '') {
  if (refuseLocked()) return
  const ids = [...(draggingIDs.value.length ? draggingIDs.value : selectedIDs.value)]
  endDrag()
  if (!ids.length) {
    selectionHint.value = '先选择机库或甲板上的飞机算子，再拖入任务栏'
    return
  }
  selectionHint.value = ''
  if (target === 'hangar') {
    const capIDs = ids.filter((id) => tasks.value.some((task) => task.kind === 'cap' && task.aircraft.some((aircraft) => aircraft.id === id && aircraft.status === 'cap')))
    const groundIDs = ids.filter((id) => !capIDs.includes(id))
    if (capIDs.length) emit('command', 'RECOVER_AIR', capIDs)
    if (groundIDs.length) emit('command', 'RETURN_TO_HANGAR', groundIDs)
    selectedIDs.value = []
  }
  else if (target === 'cap') emitBatch('LAUNCH_CAP', ids)
  else if (target.startsWith('cover-')) emitBatch('LAUNCH_COVER', ids)
  else if (target.startsWith('asw-')) emitBatch('LAUNCH_ASW', ids)
  else if (target.startsWith('transfer-')) emitBatch('LAUNCH_TRANSFER', ids)
  else if (target.startsWith('strike-')) {
    const lane = lanes.find((item) => item.id === target)
    const existing = taskID ? tasks.value.find((task) => task.id === taskID) : lane ? laneTasks(lane).find((task) => !['launching', 'active'].includes(task.phase)) : undefined
    // 新建编队时把"拖进了哪一栏"一起发过去：服务端按它分配栏位，
    // 免得拖进 II 的新编队被"最小空位"规则又塞回 I。
    emitBatch('LAUNCH_STRIKE', ids, existing ? { task_id: existing.id } : { lane: (lane?.slot ?? 0) + 1 })
  }
  else if (target.startsWith('recon-')) {
    const lane = lanes.find((item) => item.id === target)
    const picked = taskID ? tasks.value.find((task) => task.id === taskID) : lane ? laneTasks(lane)[0] : undefined
    // 已经全部落地 / 正在往机库降的组不能再"加入"：那会把航向锁死在上一轮，
    // 玩家取消循环后想换方向就换不了。这种情况当作新建侦察组处理。
    const existing = picked && reconGroupAlive(picked) ? picked : undefined
    reconAircraftIDs.value = ids
    reconTaskID.value = existing?.id || ''
    reconHeading.value = existing?.heading || 'W'
    reconWidth.value = existing?.sector_width || 60
  } else selectionHint.value = '这一栏还没有可执行的任务'
}

// 机身还在机库/跑道上的任务算子可以直接撤回：拖回机库是同一个命令，
// 但算子在窄任务栏里被挤掉或者手边没鼠标时，玩家得有个能点的地方——
// 否则拖进转场以后就没有任何按钮能把这架飞机要回来。
const airborneStatus = new Set(['cap', 'asw', 'recon', 'attack', 'attack_holding', 'cover', 'transfer'])
const strikePendingStatus = new Set(['hangar', 'service', 'deck', 'ready', 'elevator'])
function pendingStrikeAircraft(aircraft: AirUnit) {
  return !aircraft.returning && strikePendingStatus.has(aircraft.status)
}
function withdrawableIDs(task: AirTask) {
  return (task.aircraft || [])
    .filter((aircraft) => !airborneStatus.has(aircraft.status))
    // 升降机上 / 刚刚落舰的算子服务端不收，等它这一轮回收走完再撤回。
    .filter((aircraft) => ['service', 'deck', 'ready'].includes(aircraft.status))
    .map((aircraft) => aircraft.id)
}

function withdrawTaskAircraft(task: AirTask) {
  if (refuseLocked()) return
  const ids = currentCarrierAircraftIDs(withdrawableIDs(task))
  if (!ids.length) {
    notifyNoOwnAircraft()
    return
  }
  selectedIDs.value = ids
  emitBatch('RETURN_TO_HANGAR', ids)
}

function emitBatch(type: AirCommandType, ids: string[], options?: CommandOptions) {
  emit('command', type, ids, options)
  selectedIDs.value = []
}

function dropOnTask(task: AirTask, lane: TaskLane) {
  if (task.kind === 'recon' || (task.kind === 'attack' && !['launching', 'active'].includes(task.phase))) assignTarget(lane.id, task.id)
  else assignTarget(lane.id)
}

function recover(aircraftIDs: string[]) {
  if (refuseLocked()) return
  if (aircraftIDs.length) emit('command', 'RECOVER_AIR', aircraftIDs)
}

// 返航倒计时：引擎按"走完任务再回家要几回合"和"距天黑还剩几回合"折算过，
// 这里只负责把结果说不出来——玩家不该靠算距离去判断这波会不会天黑喂鱼。
function returnHint(task: AirTask): string {
  if (!task.airborne_count) return ''
  const need = task.return_turns || 0
  const left = props.clock?.night_in_turns ?? -1
  if (left < 0) return ''
  if (task.night_safe === false) return `距天黑 ${left} 回合，返航要 ${need} 回合——这波回不来`
  return ''
}

// 任务级循环开关（规则书 191 行）：直接切整个任务，不用一架架点。
function cyclicTask(task: AirTask) {
  return task.aircraft_ids.length > 0 && ['cap', 'asw', 'recon', 'cover'].includes(task.kind)
}
function taskOnCycle(task: AirTask) {
  return (task.aircraft || []).some((aircraft) => aircraft.on_cycle)
}
function toggleTaskCycle(task: AirTask) {
  if (props.busy || refuseLocked()) return
  emit('command', 'SET_AIR_CYCLE', task.aircraft_ids, { cycle: !taskOnCycle(task) })
}

// 规则书 191 行：点算子开关自动任务循环。同一栈是"同型同状态"，一起开关。
function toggleCycle(aircraft: AirUnit, ids: string[]) {
  if (refuseLocked()) return
  const next = !aircraft.on_cycle
  emit('command', 'SET_AIR_CYCLE', ids.length ? ids : [aircraft.id], { cycle: next })
}

function launchRecon() {
  if (refuseLocked()) return
  if (!reconAircraftIDs.value.length) return
  emit('command', 'LAUNCH_RECON', reconAircraftIDs.value, { heading: reconHeading.value, sector_width: reconWidth.value, task_id: reconTaskID.value || undefined })
  reconAircraftIDs.value = []
  reconTaskID.value = ''
  selectedIDs.value = []
}

// 准备打击（task.staged）：编队还没选目标。算子照常整备但留在机库/甲板，
// 选定目标并确认之后才提升、放飞——任务类型仍是 attack，只是没有目标。
function isStagedTask(taskID: string) {
  return Boolean(tasks.value.find((item) => item.id === taskID)?.staged)
}

function taskPhase(task: AirTask) {
  if (task.staged) return '待选目标 · 整备待命'
  if (task.kind === 'attack' && task.airborne_count > 0 && task.airborne_count < task.aircraft_ids.length) return `部分已升空 · 剩余 ${task.aircraft_ids.length - task.airborne_count} 个待起飞`
  if ((task.kind === 'cap' || task.kind === 'recon') && task.airborne_count > 0 && task.airborne_count < task.aircraft_ids.length) return `部分已升空 · ${task.airborne_count}/${task.aircraft_ids.length}`
  if (task.phase === 'servicing') return '任务整备中'
  // 机场没有升降机：整备完成先滑行到跑道，再在跑道待命；航母才是提升/甲板待飞。
  if (task.phase === 'lifting') return '升降机提升中'
  if (task.phase === 'taxiing') return '滑行至跑道'
  if (task.phase === 'preparing') return selectedCarrier.value && isAirfield(selectedCarrier.value) ? '跑道待飞' : '甲板待飞'
  if (task.phase === 'launching') return task.kind === 'attack' ? '编队离场' : '已升空'
  if (task.phase === 'assembling') return '舰队上空等待编队'
  if (task.phase === 'recovering') return `回收中 · ${task.airborne_count}/${task.aircraft_ids.length} 仍在空中`
  // 编队已经掉头就往"返航中"说：任务阶段还是 active，但玩家关心的是它在回还是在去。
  if (task.returning) return task.cannot_land ? '返航中 · 目标机库已满' : '返航中'
  return '出击中'
}

// 任务归属：机场任务的回收说法和航母不一样（着陆回机库 vs 着舰排队下降）。
function isAirfieldTask(task: AirTask) {
  const carrier = carriers.value.find((item) => item.unit_id === task.carrier_id)
  return Boolean(carrier && isAirfield(carrier))
}

function taskTitle(task: AirTask) {
  if (task.kind === 'recon') return '扇面侦察'
  if (task.kind === 'attack') return task.staged ? '准备打击' : '攻击编队'
  if (task.kind === 'cover') return '空中掩护'
  if (task.kind === 'asw') return '反潜巡逻'
  if (task.kind === 'transfer') return '转场'
  if (task.kind === 'cap') return 'CAP'
  return task.name
}

// 摘要行末尾带上"顺风 +15 · 地速 160"：只给在天上的编队，甲板上的不显示。
function taskSummary(task: AirTask) {
  const speed = airTaskSpeedLabel(task, true)
  const base = taskSummaryBase(task)
  return speed ? `${base} · ${speed}` : base
}

function taskSummaryBase(task: AirTask) {
  if (task.kind === 'attack') {
    if (task.staged) return `${task.aircraft_ids.length} 个算子 · 选定目标后出击`
    if (task.airborne_count > 0 && task.airborne_count < task.aircraft_ids.length) return `剩余 ${task.aircraft_ids.length - task.airborne_count} 个待起飞 · 已升空 ${task.airborne_count} 个`
    return `${task.airborne_count}/${task.aircraft_ids.length} 已升空 · ${task.current_coord || '母舰'}`
  }
  if (task.kind === 'cover') return `${task.airborne_count}/${task.aircraft_ids.length} 已升空 · 掩护 ${task.target_coord || '未指定'}`
  if (task.kind === 'asw') return `${task.airborne_count}/${task.aircraft_ids.length} 已升空 · 反潜巡逻 ${task.target_coord || '母舰上空'}`
  if (task.kind === 'transfer') {
    const base = `${task.airborne_count}/${task.aircraft_ids.length} 已升空 · 目标 ${task.target_coord || '未指定'}`
    return task.cannot_land ? `${base} · ⚠ 目标机库已满，无法降落` : base
  }
  if (task.phase === 'recovering') return `${task.airborne_count}/${task.aircraft_ids.length} 仍在空中，${isAirfieldTask(task) ? '其余已着陆回机库' : '其余已落舰等待下降'}`
  if (task.kind === 'cap') return `${task.airborne_count}/${task.aircraft_ids.length} 已升空`
  if (['servicing', 'lifting', 'preparing'].includes(task.phase)) return `${task.airborne_count}/${task.aircraft_ids.length} 已升空`
  if (task.tracking_fleet_id) return '持续跟踪'
  if (task.returning) return '返航搜索'
  return `第 ${task.recon_distance || 0} 距离圈`
}

function targetLabel(task: AirTask) {
  return airTaskTargetLabel(task, props.targets)
}

function selectTask(task: AirTask) {
  if (task.kind === 'recon' && selectedIDs.value.length) {
    assignTarget('recon-1', task.id)
    return
  }
  if (task.kind === 'attack' && selectedIDs.value.length && !['launching', 'active'].includes(task.phase)) {
    emitBatch('LAUNCH_STRIKE', selectedIDs.value, { task_id: task.id })
    return
  }
  if (['launching', 'assembling', 'active'].includes(task.phase)) emit('selectAircraft', task.id)
}

// 侦察组还算不算"活着"：有飞机在天上、或者还在整备/提升/准备起飞。
// 只剩回收和下降的组已经打完了这一轮，加入它只会继承一个用不上的航向。
function reconGroupAlive(task: AirTask) {
  if (task.aircraft_ids.length === 0) return true
  if (task.airborne_count > 0) return true
  return ['servicing', 'lifting', 'preparing', 'launching'].includes(task.phase)
}

// 打击编队的"出发"从任务栏里退出：离场之后编队的整编已经结束，
// 详情、改目标、召回都在大地图那张编队牌上做。
// 打击任务栏只保留尚未起飞的算子：已升空的波次属于海图，后续算子仍可整备或撤回。
// 全部升空后整张飞出任务卡消失，落回甲板/机库的算子属于回收面板。
const departedPhases = ['assembling', 'launching', 'active', 'recovering']

// 栏位由服务端分配（task.lane，1 起）：编队组队时占一个空栏，全部升空之后栏位交还，
// 下一支新编队重新拿回 I。以前按"任务在列表里的位置 % 2"分栏，已出发的编队还挂在列表里
// 也照样占着一个位置，于是新编队总是落到 II，两支都在天上时编号越排越乱。
// 老存档的编队没有 lane（0），退回按未分配编队的位置轮排。
function laneTasks(lane: TaskLane) {
  const matching = tasks.value.filter((task) => task.kind === lane.kind)
  if (lane.slot === undefined) return matching
  // 只有"两栏一组"的任务才按槽位切：侦察两组、打击两栏。
  // 转场和空中掩护各自只有一栏，以前也被 index%2 切掉一半——
  // 图卢维尔4支转场编队只显示2支，被藏起来的那两支连撤回按钮都点不到。
  // 收窄成局部常量：闭包里读 lane.slot 时 TS 不再认前面的 undefined 判断。
  const slot = lane.slot
  if (lane.kind === 'recon') return matching.filter((_, index) => index === slot)
  if (lane.kind !== 'attack') return matching
  const pending = matching.filter((task) => task.aircraft.some(pendingStrikeAircraft))
  const assigned = pending.filter((task) => task.lane === slot + 1)
  const legacy = pending.filter((task) => !task.lane)
  return assigned.concat(legacy.filter((_, index) => index % 2 === slot))
}

// 已经在天上的打击编队数。它们的栏位已经交还，所以不挂在具体哪一栏上：
// 统一写在第 I 栏下面一句"去地图上点编队牌"，否则玩家看到编队凭空消失会以为丢了。
function departedCount(lane: TaskLane) {
  if (lane.kind !== 'attack' || lane.slot !== 0) return 0
  return tasks.value
    .filter((task) => task.kind === 'attack')
    .filter((task) => departedPhases.includes(task.phase)).length
}

// 升降机上的算子在哪儿显示：提升中的挂到甲板，下降中的挂回机库。
// 以前 elevator 状态两个区都不收，飞机在升降机上待两回合就"凭空消失"了。
function elevatorZone(aircraftID: string): AirZone {
  const elevator = selectedCarrier.value?.elevators?.find((item) => (item.aircraft_ids || []).includes(aircraftID))
  return elevator?.status === 'lifting' ? 'deck' : 'hangar'
}

function aircraftAt(zone: AirZone) {
  const aircraft = selectedCarrier.value?.aircraft || []
  // 升降机上的算子有自己的那一栏，不再混进甲板或机库：
  // 以前它们被按方向塞回甲板/机库，玩家看到"下降中"的飞机还挂在甲板上。
  if (zone === 'elevator') {
    return aircraft.filter((item) => item.status === 'elevator')
  }
  // 甲板上整备的算子（service + deck_service）算甲板那一栏：它占的是甲板位，
  // 显示在机库里会让"机库 12/18、甲板 0/8"和实际作业位置对不上。
  if (zone === 'hangar') {
    return aircraft.filter((item) => ['hangar', 'service'].includes(item.status) && !(item.status === 'service' && item.deck_service))
  }
  return aircraft.filter((item) => ['deck', 'ready', 'recovery'].includes(item.status) || (item.status === 'service' && Boolean(item.deck_service)))
}

// 升降机栏：一艘船可能有多部升降机/吊车，每部一列，写着它现在在提升还是下降。
const elevatorRowVisible = computed(() => (selectedCarrier.value?.elevators?.length || 0) > 0)

function elevatorStatusLabel(status?: string) {
  if (status === 'lifting') return '▲ 提升中'
  if (status === 'lowering') return '▼ 下降中'
  if (status === 'damaged') return '损坏'
  return '空闲'
}

// 数据里的升降机 id 是 "a-cv-01-elevator-1" 这种长串，卡片上只留尾号。
function elevatorLabel(elevatorID: string, index: number) {
  const tail = elevatorID.split('-').pop() || ''
  return `升降机 ${tail || index + 1}`
}

function elevatorAircraft(elevator: { aircraft_ids?: string[] }) {
  const ids = new Set(elevator.aircraft_ids || [])
  return (selectedCarrier.value?.aircraft || []).filter((item) => ids.has(item.id))
}

function elevatorStacks(elevator: { aircraft_ids?: string[] }) {
  const stacks = new Map<string, { aircraft: AirUnit; ids: string[] }>()
  for (const aircraft of elevatorAircraft(elevator)) {
    const key = aircraftStackKey(aircraft)
    const stack = stacks.get(key)
    if (stack) stack.ids.push(aircraft.id)
    else stacks.set(key, { aircraft, ids: [aircraft.id] })
  }
  return [...stacks.values()]
}

// 叠加和同型批量选择使用同一个状态键，避免把不同挂载或损伤的飞机混在一起操作。
function aircraftStackKey(aircraft: AirUnit, extra = '') {
  return `${aircraft.definition_id}|${aircraft.status}|${aircraft.task_id || ''}|${aircraft.elevator_id || ''}|${aircraft.loadout || ''}|${aircraft.damaged ? 'dmg' : 'ok'}|${aircraft.maintenance || 0}|${aircraft.deck_service ? 'dsvc' : ''}|${aircraft.lift_requested ? 'lift' : ''}|${aircraft.deck_arrived ? 'newdeck' : ''}|${aircraft.landing_wait ? 'newlanding' : ''}${extra}`
}

function aircraftStacks(zone: AirZone) {
  if (expandStacks.value) return aircraftAt(zone).map((aircraft) => ({ aircraft, ids: [aircraft.id] }))
  const stacks = new Map<string, { aircraft: AirUnit; ids: string[] }>()
  for (const aircraft of aircraftAt(zone)) {
    const key = aircraftStackKey(aircraft)
    const stack = stacks.get(key)
    if (stack) stack.ids.push(aircraft.id)
    else stacks.set(key, { aircraft, ids: [aircraft.id] })
  }
  return [...stacks.values()]
}

function stackAircraft(aircraftList: AirUnit[]) {
  const stacks = new Map<string, { aircraft: AirUnit; ids: string[] }>()
  for (const aircraft of aircraftList) {
    const key = aircraftStackKey(aircraft, `|${aircraft.remaining_range}`)
    const stack = stacks.get(key)
    if (stack) stack.ids.push(aircraft.id)
    else stacks.set(key, { aircraft, ids: [aircraft.id] })
  }
  return [...stacks.values()]
}

function taskAircraftStacks(task: AirTask) {
  const aircraft = task.kind === 'attack' ? task.aircraft.filter(pendingStrikeAircraft) : task.aircraft
  return stackAircraft(aircraft)
}

const landingStacks = computed(() => stackAircraft(landingAircraft.value))

function landingHint(aircraft: AirUnit) {
  const labels: Record<string, string> = { attack: '攻击返航', recon: '侦察返航', cap: 'CAP返航', cover: '掩护返航', asw: '反潜返航' }
  const source = labels[aircraft.task_kind || '']
  const phase = aircraft.landing_wait ? '下一回合着舰' : '等待甲板接收'
  return `${source || '等待降落'} · ${phase} · 剩余航程 ${aircraft.remaining_range}`
}

function counterHint(aircraft: AirUnit) {
  // 损伤的算子优先提示原因：它拖不动、分不了任务，玩家得知道是"坏了"而不是"界面卡了"。
  if (aircraft.damaged) return '损伤 · 必须修复后才能再次出动'
  if ((aircraft.maintenance || 0) > 0) return `检修中 · 还需${aircraft.maintenance}回合`
  if (aircraft.task_id && isStagedTask(aircraft.task_id)) return ['deck', 'ready'].includes(aircraft.status) ? '准备打击 · 甲板待命 · 选定目标后放飞' : '准备打击 · 整备待命'
  if (aircraft.deck_cycle && aircraft.status === 'service') return airfieldMode.value ? '跑道热加油整备中 · 整备完当回合再次放飞' : '甲板热加油整备中 · 整备完当回合再次放飞'
  if (aircraft.status === 'service' && aircraft.deck_service) return '甲板整备中 · 整备完直接待发'
  if (aircraft.status === 'service' && aircraft.lift_requested) return '整备完成后提升到甲板'
  if (aircraft.status === 'service') return '整备中 · 可拖回机库'
  if (aircraft.status === 'elevator') return elevatorZone(aircraft.id) === 'deck' ? '提升中 · 即将上甲板' : '下降中 · 即将进机库'
  // 岸基没有升降机：落地就是在跑道上，下一步回机位，不存在"排队下降"。
  if (aircraft.status === 'recovery' && aircraft.returning) return `返航中 · 等待降落 · 剩余航程 ${aircraft.remaining_range}`
  if (aircraft.status === 'recovery' && aircraft.deck_cycle) return airfieldMode.value ? '已着陆 · 留在跑道 · 下一回合热加油整备' : '已着舰 · 留在甲板 · 下一回合热加油整备'
  if (aircraft.status === 'recovery') return airfieldMode.value ? '已着陆 · 即将回机库' : '已着舰 · 等待升降机下降'
  if (aircraft.status === 'deck' || aircraft.status === 'ready') {
    if (airfieldMode.value) return aircraft.task_id ? '跑道待飞 · 可拖回机库取消任务' : '可拖入任务立即放飞'
    if (aircraft.task_id) return aircraft.deck_arrived ? '甲板待飞 · 下一回合放飞 · 可拖回排队下降' : '甲板待飞 · 可拖回排队下降'
    // 空载的甲板算子还没挂弹：要么选挂载在甲板整备，要么直接拖进任务栏自动配挂载出击。
    if (!aircraft.loadout) return '空载 · 选挂载整备 / 拖入任务直接出击'
    return '甲板待发 · 可拖入任务立即放飞'
  }
  const loadout = loadoutName(aircraft)
  // 在空中的算子要能分出"出击中"和"返航中"：单看 status 分不出来，
  // 往目标飞和往回飞都是 attack，只有 returning 这个标记能回答"它现在是在去还是回"。
  const airborne = ['cap', 'asw', 'recon', 'attack', 'attack_holding', 'cover', 'transfer'].includes(aircraft.status)
  if (airborne && aircraft.returning) return `返航中 · 剩余航程 ${aircraft.remaining_range}${loadout}`
  if (aircraft.status === 'attack_holding') return `出击中 · 等待编队 · 剩余航程 ${aircraft.remaining_range}${loadout}`
  if (aircraft.status === 'cap') return `CAP巡逻中 · 可拖回等待降落 · 剩余航程 ${aircraft.remaining_range}${loadout}`
  if (aircraft.status === 'cover') return `空中掩护中 · 可召回返航 · 剩余航程 ${aircraft.remaining_range}${loadout}`
  if (airborne) return `出击中 · 剩余航程 ${aircraft.remaining_range}${loadout}`
  return '拖至任务栏开始整备'
}

function hangarCounterHint(aircraft: AirUnit) {
  const loadout = aircraft.loadout ? aircraft.loadout_label || loadoutOptionLabel(aircraft, aircraft.loadout) : '无挂载'
  if (aircraft.damaged) return `${loadout} · 机体损伤，修复后才能出动`
  if ((aircraft.maintenance || 0) > 0) return `${loadout} · 检修还需 ${aircraft.maintenance} 回合`
  if (aircraft.task_id) {
    const task = tasks.value.find((item) => item.id === aircraft.task_id)
    if (task?.staged) return `${loadout} · 已编入准备打击 · 整备待命`
    return `${loadout} · 已加入${task ? taskTitle(task) : '航空任务'} · 整备中`
  }
  if (aircraft.status === 'service' && aircraft.lift_requested) return `${loadout} · 整备完成后提升到甲板`
  if (aircraft.status === 'service') return `${loadout} · 机库整备中 · 可拖回取消`
  if (aircraft.lift_requested) return `${loadout} · 等待升降机提升`
  // 机场没有升降机：挂弹之后只能走"滑行到跑道"那条自动流程。
  if (airfieldMode.value) {
    // 岸基提前挂好弹的话，拖进任务栏可以直接滑行（省掉机库整备那一回合）。
    return aircraft.loadout ? `${loadout} · 已整备 · 拖入任务栏可直接滑行` : '无挂载 · 选挂载挂弹，或直接拖入任务栏'
  }
  // 机库里没有挂载就是没开工：选一套挂载才开始整备（空载不算整备）。
  return aircraft.loadout ? `${loadout} · 已整备 · 拖到甲板栏待发` : '无挂载 · 选挂载开始整备，或直接拖入任务栏'
}

// 机库里的算子拖到甲板栏：只是排队提升，真正的提升动作在回合结束时由升降机执行。
function liftToDeck() {
  if (refuseLocked()) return
  // 岸基没有升降机：同一栏就是"滑行到跑道"，不占跑道起降名额，也没有甲板容量。
  const ids = [...(draggingIDs.value.length ? draggingIDs.value : selectedIDs.value)]
  endDrag()
  if (!ids.length) {
    selectionHint.value = '先把机库里的算子拖进甲板栏，再点这里'
    return
  }
  const inHangar = new Set(aircraftAt('hangar').map((item) => item.id))
  const targets = ids.filter((id) => inHangar.has(id))
  if (!targets.length) {
    selectionHint.value = airfieldMode.value ? '选中的算子已经在跑道上了' : '选中的算子已经在甲板上，拖回机库请用甲板栏的"取消任务"'
    return
  }
  selectionHint.value = ''
  emitBatch('LIFT_TO_DECK', targets)
}

// 机场没有机库（默认上限 99999 = 实际上不限），面板上写"无上限"而不是显示一个假数字；
// 剧本显式配了小上限的机场照常显示 N / M。
const AIRFIELD_HANGAR_UNLIMITED = 99999
function hangarText(carrier: CarrierAirStatus) {
  if (carrier.hangar_capacity >= AIRFIELD_HANGAR_UNLIMITED) return `${carrier.hangar_used}（无上限）`
  return `${carrier.hangar_used} / ${carrier.hangar_capacity}`
}

function deckUsageText(carrier: CarrierAirStatus) {
  if (isSeaplaneBase(carrier)) return `水上起降位 ${carrier.deck_length} · ${carrier.deck_used} 个算子`
  if (isAirfield(carrier)) return `${carrier.deck_used} 个待命 · 起降 ${carrier.deck_length * 12}/回合`
  return `${carrier.deck_used} / ${carrier.deck_length}`
}

function operationName(carrier: CarrierAirStatus) {
  if (isSeaplaneBase(carrier)) return `泊地待命 · ${carrier.deck_length} 个起降位`
  if (isAirfield(carrier)) return `跑道待命 · ${carrier.deck_length} 条`
  if (carrier.operation === 'launch') return '甲板：放飞作业'
  if (carrier.operation === 'recover') return '甲板：回收作业'
  return carrier.deck_length ? '甲板待命' : '水机机库'
}

</script>

<template>
  <section class="workspace-page aviation-workspace aviation-command-deck" @click.capture="suppressAirClick">
    <header class="aviation-title">
      <div><span class="section-kicker">AVIATION COMMAND</span><h1>{{ selectedUnit?.fleet_name || '航空指挥界面' }}</h1></div>
      <div v-if="selectedCarrier" class="aviation-title-status"><span>{{ selectedCarrier.name }}</span><strong>{{ operationName(selectedCarrier) }}</strong></div>
    </header>
    <div v-if="selectionHint" class="fleet-dialog" @click.self="selectionHint = ''">
      <section class="fleet-modal" role="alertdialog" aria-modal="true" aria-label="机队提示">
        <header><div><span class="section-kicker">AIR NOTICE</span><h2>机队提示</h2></div><button aria-label="关闭" @click="selectionHint = ''">×</button></header>
        <p class="error-modal-text">{{ selectionHint }}</p>
        <footer class="error-modal-actions"><button class="apply-button" @click="selectionHint = ''">知道了</button></footer>
      </section>
    </div>

    <div v-if="!carriers.length" class="aviation-placeholder"><span>△</span><h2>当前舰队没有航空作业舰</h2><p>在剧本中部署航母或搭载水上飞机的舰船，或先在地图上点选机场。</p></div>
    <div v-else class="air-task-lanes mission-grid">
      <section v-for="lane in lanes" :key="lane.id" class="air-task-lane" :class="[`mission-${lane.id}`, { 'drop-active': dragOver === lane.id }]" :data-lane-id="lane.id" @click="assignTarget(lane.id)" @dragover.prevent="dragOver = lane.id" @dragleave="dragOver = ''" @drop.prevent="assignTarget(lane.id)">
        <header><span>{{ lane.name }}</span><small>{{ laneTasks(lane).length }} 项</small></header>
        <div v-if="laneTasks(lane).length" class="air-task-list">
          <article v-for="task in laneTasks(lane)" :key="task.id" class="air-task with-air-task-counters" :class="{ prioritized: task.priority === 1, 'recon-task': task.kind === 'recon', 'drop-active': dragOver === `task-${task.id}` }" :data-task-id="task.id" :data-phase="task.phase" @click.stop="selectTask(task)" @dragover.prevent.stop="dragOver = `task-${task.id}`" @dragleave="dragOver = ''" @drop.prevent.stop="dropOnTask(task, lane)">
            <div class="air-task-counters" @click.stop>
              <div v-for="stack in taskAircraftStacks(task)" :key="`${stack.aircraft.id}-${stack.aircraft.status}`" :data-task-aircraft-id="stack.aircraft.id" :data-status="stack.aircraft.status">
                <AircraftCounter :aircraft="stack.aircraft" :stack-count="stack.ids.length" :player-faction="playerFaction" :class="{ selected: (selectedAircraftId && stack.ids.includes(selectedAircraftId)) || stack.ids.some((id) => selectedIDs.includes(id)) }" :draggable="['service', 'deck', 'ready', 'cap'].includes(stack.aircraft.status)" @click="selectTaskCounter(task, stack)" @toggle-cycle="toggleCycle(stack.aircraft, stack.ids)" @pointerdown="['service', 'deck', 'ready', 'cap'].includes(stack.aircraft.status) && startTaskPointerDrag(task, stack, $event)" @dragstart="['service', 'deck', 'ready', 'cap'].includes(stack.aircraft.status) && startTaskDrag(task, stack, $event)" @dragend="endDrag" />
                <small>{{ counterHint(stack.aircraft) }}</small>
                <AppSelect
                  v-if="['hangar', 'service', 'deck', 'ready'].includes(stack.aircraft.status)"
                  class="loadout-picker"
                  compact
                  :model-value="stack.aircraft.loadout || ''"
                  :options="loadoutSelectOptions(stack.aircraft)"
                  :disabled="busy"
                  :aria-label="`${stack.aircraft.model} 挂载`"
                  @click.stop
                  @update:model-value="(loadout) => emit('command', 'SET_LOADOUT' as AirCommandType, stack.ids, { loadout })"
                />
                <button v-if="stack.aircraft.status === 'cap' || stack.aircraft.status === 'cover'" :disabled="busy" :aria-label="`召回${stack.aircraft.model}`" @click.stop="recover(stack.ids)">{{ stack.aircraft.status === 'cover' ? '召回返航' : airfieldMode ? '着陆并回收' : '加入舰队回收队列' }}</button>
              </div>
            </div>
            <aside class="air-task-content">
              <!-- 夜间返航不再在卡片里铺一行红字（会把编队牌挤变形）：只留一个小标记，
                   点开是"抵达/降落预计时间 + 返航时间在夜间"的弹窗，详情看弹窗。 -->
              <div class="air-task-copy"><strong>{{ taskTitle(task) }}</strong><span class="air-task-phase" :class="`phase-${task.phase}`">{{ taskPhase(task) }}</span><small>{{ taskSummary(task) }}</small><button v-if="returnHint(task)" type="button" class="task-night-warning" :title="returnHint(task)" @click.stop="emit('nightEta', task.id)">！返航时间在夜间</button></div>
              <div v-if="['attack', 'cover', 'transfer'].includes(task.kind)" class="strike-target-control" :class="{ 'cannot-land': task.cannot_land }">
                <div class="strike-target-card"><span>⬡</span><div><strong>{{ task.target_coord ? targetLabel(task) : task.staged ? '目标 未选择' : '目标 未设置' }}</strong><small>{{ task.target_coord ? `目标 ${task.target_coord}` : '点「选择」在地图上选目标，确认后才出击' }}</small></div></div>
                <button :aria-label="task.target_coord ? '更换目标' : '选择目标'" :title="'在地图上点选打击目标'" @click.stop="emit('selectTarget', task.id)">{{ task.target_coord ? '更换' : task.staged ? '选择目标' : '选择' }}</button>
                <span v-if="task.kind === 'attack'" class="strike-dispersion" :data-disperse="String(Boolean(task.disperse))">
                  <button :class="{ active: !task.disperse }" :disabled="busy" title="集中出击：等待任务内所有飞机升空后一起离场；先起飞的飞机会在上空等待" @click.stop="emit('command', 'SET_STRIKE_DISPERSION', [task.id], { task_id: task.id, disperse: false })">集中</button>
                  <button :class="{ active: Boolean(task.disperse) }" :disabled="busy" title="分批出击：每回合升空的飞机立即组成独立波次出发，不等待后续飞机" @click.stop="emit('command', 'SET_STRIKE_DISPERSION', [task.id], { task_id: task.id, disperse: true })">分批</button>
                </span>
              </div>
              <div v-if="task.kind === 'recon'" class="recon-task-dial" :data-sector-width="task.sector_width">
                <svg viewBox="0 0 100 100" aria-hidden="true"><g :transform="`rotate(${headingRotation[task.heading || 'W']} 50 50)`"><path :d="task.sector_width === 60 ? 'M50 50 L84.64 30 A40 40 0 0 1 84.64 70 Z' : 'M50 50 L70 5.36 A40 40 0 0 1 70 94.64 Z'" /></g><circle cx="50" cy="50" r="40" /><circle cx="50" cy="50" r="3" /></svg>
                <div><b>{{ task.sector_width }}°</b><small>{{ task.heading }} · {{ task.recon_radius }} hex</small></div>
              </div>
              <button
                v-if="cyclicTask(task)"
                class="task-cycle"
                :class="{ active: taskOnCycle(task) }"
                :aria-label="taskOnCycle(task) ? '取消自动任务循环' : '开启自动任务循环'"
                :title="taskOnCycle(task) ? '自动循环中：降落后自动再出动一轮，点击取消' : '自动循环已关闭，点击开启'"
                :disabled="busy"
                @click.stop="toggleTaskCycle(task)"
              >🔁</button>
              <span class="task-priority">P{{ task.priority }}</span>
              <span class="task-queue">队列 {{ task.queue_position }}</span>
              <button class="task-flag" :class="{ active: task.priority === 1 }" :aria-label="`将${taskTitle(task)}设为最高优先级`" :disabled="busy" @click.stop="emit('command', 'PRIORITIZE_AIR_TASK', [task.id])">⚑</button>
              <button
                v-if="withdrawableIDs(task).length"
                class="task-unassign"
                :disabled="busy || locked"
                :aria-label="`把${taskTitle(task)}的算子撤回机库`"
                title="撤回机库：取消这个任务里还在机库/跑道上的算子（空中的请用召回）"
                @click.stop="withdrawTaskAircraft(task)"
              >⇤ 撤回</button>
              <span v-if="radioActions(task).rtb || radioActions(task).retarget" class="task-radio-group">
                <button v-if="radioActions(task).retarget" class="task-radio" :class="{ spent: radioStatus(task.id)?.used }" :title="radioTitle(task.id)" :aria-label="`无线电改目标${taskTitle(task)}`" :disabled="busy || radioStatus(task.id)?.used" @click.stop="emit('selectTarget', task.id)">◎</button>
                <button v-if="radioActions(task).retask" class="task-radio" :class="{ spent: radioStatus(task.id)?.used }" :title="`改令 —— ${radioTitle(task.id)}`" :aria-label="`无线电改令${taskTitle(task)}`" :disabled="busy || radioStatus(task.id)?.used" @click.stop="emit('retaskTarget', task.id, radioActions(task).retask as 'attack' | 'transfer')">{{ radioActions(task).retask === 'transfer' ? '⇢' : '⇠' }}</button>
                <button v-if="radioActions(task).rtb" class="task-radio" :class="{ spent: radioStatus(task.id)?.used }" :title="`RTB —— ${radioTitle(task.id)}`" :aria-label="`无线电召回${taskTitle(task)}`" :disabled="busy || radioStatus(task.id)?.used" @click.stop="emit('command', 'RECALL_AIR', [], { task_id: task.id })">⟲</button>
              </span>
            </aside>
          </article>
        </div>
        <div v-else class="mission-empty">
          <svg v-if="lane.kind === 'recon'" viewBox="0 0 80 80" aria-hidden="true"><circle cx="40" cy="40" r="29" /><path class="empty-sector" d="M40 40 L63 27 A27 27 0 0 1 63 53 Z" /><path d="M40 11V18M40 62V69M11 40H18M62 40H69" /></svg>
          <svg v-else-if="lane.kind === 'attack'" viewBox="0 0 80 80" aria-hidden="true"><path d="M40 9 67 24 67 56 40 71 13 56 13 24Z" /><path d="M40 22V58M25 40H55" /></svg>
          <svg v-else viewBox="0 0 80 80" aria-hidden="true"><path d="M36 10h8l3 22 23 12v6l-24-6-2 12 9 5v4l-13-3-13 3v-4l9-5-2-12-24 6v-6l23-12Z" /></svg>
          <p>{{ lane.kind === 'attack' ? '拖入飞机准备打击' : '拖入飞机分配任务' }}</p>
          <small v-if="lane.kind === 'recon'">60° · 自动侦察航程</small>
          <small v-else-if="lane.kind === 'attack'">先整备待命 · 选定目标后出击</small>
        </div>
        <small v-if="departedCount(lane)" class="lane-departed-hint">{{ departedCount(lane) }} 支编队已出发 · 在地图上点编队牌改目标 / 召回</small>
      </section>

      <section v-if="selectedCarrier" class="fleet-landing-queue mission-landing" :class="{ 'drop-active': dragOver === 'landing' }" data-landing-queue @dragover.prevent.stop @drop.prevent.stop="assignTarget('hangar')">
        <header><span>降落队列</span><small>全舰队共享 · {{ landingAircraft.length }} 架</small></header>
        <div v-if="landingStacks.length" class="fleet-landing-list">
          <div v-for="stack in landingStacks" :key="stack.aircraft.id" :data-landing-aircraft-id="stack.aircraft.id">
            <AircraftCounter :aircraft="stack.aircraft" :stack-count="stack.ids.length" :player-faction="playerFaction" :cycle-clickable="false" />
            <small>{{ landingHint(stack.aircraft) }}</small>
          </div>
        </div>
        <div v-else class="fleet-landing-empty">暂无等待降落飞机</div>
        <p>自动分配给当回合可降落且有空位的航母；实际着舰后改绑接收舰</p>
      </section>

      <section v-if="selectedCarrier" class="air-storage-zone flight-deck-zone mission-deck" :class="{ 'drop-active': dragOver === 'deck' }" data-deck-zone :data-carrier-id="selectedCarrier.unit_id" @dragover.prevent="dragOver = 'deck'" @dragleave="dragOver = ''" @drop.prevent="liftToDeck">
        <!-- 标题栏和任务卡（"转场""空中侦察"）是同一种：左边栏名、右边数量，都是灰色小字，不带英文小标和母舰名。 -->
        <header><span>{{ isSeaplaneBase(selectedCarrier) ? '水上起降' : isAirfield(selectedCarrier) ? '跑道' : '飞行甲板' }}</span><small>{{ deckUsageText(selectedCarrier) }}</small></header>
        <div class="air-counter-grid">
          <div v-for="stack in aircraftStacks('deck')" :key="stack.aircraft.id" class="air-counter-item" :data-aircraft-id="stack.aircraft.id" :data-status="stack.aircraft.status" :data-stack-count="stack.ids.length">
            <AircraftCounter :aircraft="stack.aircraft" :stack-count="stack.ids.length" :player-faction="playerFaction" :class="{ selected: stack.ids.some((id) => selectedIDs.includes(id)), selectable: stack.aircraft.status !== 'recovery' }" :draggable="stack.aircraft.status !== 'recovery'" @click="stack.aircraft.status !== 'recovery' && selectCounter(stack.aircraft, stack.ids)" @toggle-cycle="toggleCycle(stack.aircraft, stack.ids)" @pointerdown="stack.aircraft.status !== 'recovery' && startPointerDrag(stack.aircraft, $event, stack.ids)" @dragstart="stack.aircraft.status !== 'recovery' && startDrag(stack.aircraft, $event, stack.ids)" @dragend="endDrag" />
            <span class="air-no-action">{{ counterHint(stack.aircraft) }}</span>
            <AppSelect
              v-if="!stack.aircraft.task_id && ['deck', 'ready'].includes(stack.aircraft.status)"
              class="loadout-picker"
              compact
              :model-value="stack.aircraft.loadout || ''"
              :options="loadoutSelectOptions(stack.aircraft, true)"
              :disabled="busy || locked"
              :title="stack.aircraft.loadout ? '在甲板上换挂载：原地整备 1 回合' : '选挂载开始在甲板整备'"
              :aria-label="`${stack.aircraft.model} 挂载`"
              @click.stop
              @update:model-value="(loadout) => setLoadout(stack.ids, loadout)"
            />
          </div>
          <button v-if="selectedIDs.length" class="return-hangar-button" :disabled="busy" @click="assignTarget('hangar')">{{ airfieldMode ? '取消任务并回机库' : '取消任务并排队下降' }}</button>
          <span v-if="!aircraftAt('deck').length" class="empty-air-zone">{{ airfieldMode ? '跑道空置' : '甲板空置 · 机库里的算子可以拖到这里待发' }}</span>
        </div>

      </section>

      <!-- 升降机单独一栏：飞机在提升/下降时既不挂在甲板上也不在机库里，
           玩家要能一眼看出"这部升降机在往上还是往下、上面是谁"。 -->
      <section v-if="selectedCarrier && elevatorRowVisible" class="air-storage-zone elevator-zone mission-elevator" :data-carrier-id="selectedCarrier.unit_id">
        <header><span>升降机</span><small>{{ aircraftAt('elevator').length }}</small></header>
        <div class="elevator-grid">
          <article v-for="(elevator, index) in selectedCarrier.elevators || []" :key="elevator.id" class="elevator-card" :class="'elevator-' + elevator.status" :data-elevator-id="elevator.id" :data-status="elevator.status">
            <header><strong>{{ elevatorLabel(elevator.id, index) }}</strong><span :class="'elevator-status-' + elevator.status">{{ elevatorStatusLabel(elevator.status) }}</span></header>
            <div v-if="elevatorStacks(elevator).length" class="air-counter-grid">
              <div v-for="stack in elevatorStacks(elevator)" :key="stack.aircraft.id" class="air-counter-item" :data-aircraft-id="stack.aircraft.id" :data-stack-count="stack.ids.length">
                <AircraftCounter :aircraft="stack.aircraft" :stack-count="stack.ids.length" :player-faction="playerFaction" />
                <span class="air-no-action">{{ counterHint(stack.aircraft) }}</span>
              </div>
            </div>
            <p v-else class="elevator-idle">空闲</p>
          </article>
        </div>
      </section>

      <section v-if="selectedCarrier" class="carrier-air-card mission-ship" :class="{ focused: focusUnitId === selectedCarrier.unit_id }" :data-carrier-id="selectedCarrier.unit_id">
        <AirfieldCounter v-if="airfield" :airfield="airfield" class="mission-airfield-counter" />
        <ShipCounter v-else-if="selectedUnit && !isAirfield(selectedCarrier)" :unit="selectedUnit" />
        <div v-else-if="isAirfield(selectedCarrier)" class="airfield-badge">
          <span :title="airfieldTypeHint(selectedCarrier.type)">{{ airfieldTypeLabel(selectedCarrier.type) }}</span>
          <b>{{ selectedCarrier.name }}</b>
          <small>{{ isSeaplaneBase(selectedCarrier) ? `水上起降位 ${selectedCarrier.deck_length}` : `可用跑道 ${selectedCarrier.deck_length} 条` }}</small>
        </div>
        <div class="carrier-current-info">
          <header><span class="unit-type-badge">{{ isAirfield(selectedCarrier) ? (isSeaplaneBase(selectedCarrier) ? '水机' : '机场') : selectedCarrier.type }}</span><h2>{{ selectedCarrier.name }}</h2></header>
          <!-- 岸基模式这里不列机场的数值（生命值、跑道、防空、岸炮、雷达）：和船卡一样只留类型、名称、停机位和作业状态，数字含义写进操作手册。 -->
          <div class="hangar-meter"><span>停机位</span><strong>{{ hangarText(selectedCarrier) }}</strong></div>
          <div class="carrier-operation"><span :class="`operation-${selectedCarrier.operation || 'idle'}`">{{ operationName(selectedCarrier) }}</span><small v-if="!airfield">{{ isSeaplaneBase(selectedCarrier) ? `水上起降位 ${selectedCarrier.deck_length}` : isAirfield(selectedCarrier) ? `可用跑道 ${selectedCarrier.deck_length}` : `起飞 ${selectedCarrier.launch_used} / ${selectedCarrier.deck_length}` }}</small></div>
          <p v-if="selectedCarrier.blocked_reason" class="carrier-blocked">⚠ {{ selectedCarrier.blocked_reason }}</p>
          <p v-else-if="selectedCarrier.prevented_by" class="carrier-blocked">⚠ 甲板已满：{{ selectedCarrier.prevented_by }}</p>
        </div>
      </section>

      <section v-if="selectedCarrier" class="air-storage-zone hangar-zone mission-hangar" :class="{ 'drop-active': dragOver === 'hangar' }" data-drop-target="hangar" :data-carrier-id="selectedCarrier.unit_id" @click="assignTarget('hangar')" @dragover.prevent="dragOver = 'hangar'" @dragleave="dragOver = ''" @drop.prevent="assignTarget('hangar')">
        <header class="hangar-header">
          <div class="hangar-heading"><span class="section-kicker">HANGAR</span><h3>机库 / 任务整备 · {{ selectedCarrier.name }}</h3></div>
          <div class="hangar-selection-tools" @click.stop>
            <span class="hangar-selection-count">已选 <b>{{ selectedIDs.length }}</b></span>
            <div class="hangar-selection-mode" role="group" aria-label="航空单位选择模式">
              <button :class="{ active: selectionMode === 'single' }" :aria-pressed="selectionMode === 'single'" title="每次选择一个算子" @click="selectionMode = 'single'; selectedIDs = []">单选</button>
              <button :class="{ active: selectionMode === 'type' }" :aria-pressed="selectionMode === 'type'" title="选择同机型、同挂载、同任务及损伤状态的算子" @click="selectionMode = 'type'; selectedIDs = []">同型选择</button>
            </div>
            <button :class="{ active: expandStacks }" @click="expandStacks = !expandStacks; selectedIDs = []">{{ expandStacks ? '合并堆叠' : '展开堆叠' }}</button>
            <button class="clear-selection" :disabled="!selectedIDs.length" @click="selectedIDs = []">清除</button>
          </div>
          <strong>{{ hangarText(selectedCarrier) }}</strong>
        </header>
        <div class="air-counter-grid">
          <div v-for="stack in aircraftStacks('hangar')" :key="stack.aircraft.id" class="air-counter-item" :data-aircraft-id="stack.aircraft.id" :data-status="stack.aircraft.status" :data-loadout="stack.aircraft.loadout || ''" :data-damaged="String(Boolean(stack.aircraft.damaged))" :data-stack-count="stack.ids.length">
            <AircraftCounter :aircraft="stack.aircraft" :stack-count="stack.ids.length" :player-faction="playerFaction" :class="{ selected: stack.ids.some((id) => selectedIDs.includes(id)), selectable: !stack.aircraft.task_id }" :draggable="!stack.aircraft.task_id" @click.stop="!stack.aircraft.task_id && selectCounter(stack.aircraft, stack.ids)" @toggle-cycle="toggleCycle(stack.aircraft, stack.ids)" @pointerdown="!stack.aircraft.task_id && startPointerDrag(stack.aircraft, $event, stack.ids)" @dragstart="!stack.aircraft.task_id && startDrag(stack.aircraft, $event, stack.ids)" @dragend="endDrag" />
            <span class="air-no-action">{{ hangarCounterHint(stack.aircraft) }}</span>
            <!-- 机库里选挂载就开始整备：不需要先把算子拖进任务栏。 -->
            <AppSelect
              v-if="!stack.aircraft.task_id"
              class="loadout-picker"
              compact
              :model-value="stack.aircraft.loadout || ''"
              :options="loadoutSelectOptions(stack.aircraft, true)"
              :disabled="busy || locked"
              :title="stack.aircraft.loadout ? '换挂载：重新整备 1 回合' : '选挂载开始整备'"
              :aria-label="`${stack.aircraft.model} 挂载`"
              @click.stop
              @update:model-value="(loadout) => setLoadout(stack.ids, loadout)"
            />
          </div>
          <button v-if="selectedHangarIDs.length" class="lift-deck-button" :disabled="busy || locked" :title="airfieldMode ? '把选中的机库算子滑行到跑道；岸基没有升降机，滑行不占跑道起降名额' : '把选中的机库算子提升到甲板；整备完的可以直接上，空载的上去再整备'" @click.stop="liftToDeck">{{ airfieldMode ? '▲ 滑行到跑道' : '▲ 提升到甲板' }}</button>
          <p v-if="!aircraftAt('hangar').length" class="empty-hangar">机库空置</p>
        </div>
      </section>


      <aside class="carrier-roster mission-roster">
        <button v-for="carrier in carriers" :key="carrier.unit_id" :class="{ active: selectedCarrierID === carrier.unit_id, airfield: isAirfield(carrier) }" :data-roster-id="carrier.unit_id" @click="selectCarrier(carrier)">
          <ShipCounter v-if="carrierUnit(carrier.unit_id)" :unit="carrierUnit(carrier.unit_id)!" />
          <AirfieldCounter v-else-if="isAirfield(carrier) && airfieldUnit(carrier.unit_id)" :airfield="airfieldUnit(carrier.unit_id)!" />
          <span v-else-if="isAirfield(carrier)" class="roster-airfield"><b>{{ carrier.name }}</b><small>{{ carrier.deck_length }} 条跑道</small></span>
          <span v-else>{{ carrier.type }} · {{ carrier.name }}</span>
        </button>
      </aside>
    </div>

    <div v-if="reconAircraft" class="recon-dialog" @click.self="reconAircraftIDs = []; reconTaskID = ''">
      <section class="recon-modal" role="dialog" aria-modal="true" aria-label="配置扇面侦察">
        <header><div><span class="section-kicker">SECTOR RECONNAISSANCE</span><h2>{{ reconTask ? '加入已有侦察组' : '配置扇面侦察' }}</h2></div><button aria-label="关闭" @click="reconAircraftIDs = []; reconTaskID = ''">×</button></header>
        <p>{{ reconAircraft.model }} · {{ reconAircraftIDs.length }} 个算子<template v-if="reconTask"> · 加入 {{ reconTask.name }}</template></p>
        <fieldset class="recon-heading-picker" :disabled="!!reconTask"><legend>预定侦察航向</legend><button v-for="heading in headings" :key="heading.id" :class="{ active: reconHeading === heading.id }" :aria-label="`${heading.id} ${heading.name}`" @click="reconHeading = heading.id"><span>{{ heading.arrow }}</span><b>{{ heading.id }}</b><small>{{ heading.name }}</small></button></fieldset>
        <div class="recon-options">
          <fieldset :disabled="!!reconTask"><legend>扇面角度</legend><div class="segmented-control"><button :class="{ active: reconWidth === 60 }" @click="reconWidth = 60">60°<small>标准发现率</small></button><button :class="{ active: reconWidth === 120 }" @click="reconWidth = 120">120°<small>发现率减半</small></button></div></fieldset>
          <div class="recon-radius"><span>侦察距离</span><strong>{{ reconTask?.recon_radius || reconAircraft.recon_radius_limit }} hex</strong></div>
          <!-- 方位盘：和左边两格并排的带框预览，当前选择写在标题里。 -->
          <div class="recon-preview">
            <span class="recon-preview-title">方位预览<b>{{ reconHeading }} · {{ reconWidth }}°</b></span>
            <svg viewBox="0 0 200 200" role="img" aria-label="侦察方向预览" :data-heading="reconHeading" :data-width="reconWidth">
              <g :transform="`rotate(${headingRotation[reconHeading]} 100 100)`"><path class="recon-preview-sector" :d="reconWidth === 60 ? 'M100 100 L169.28 60 A80 80 0 0 1 169.28 140 Z' : 'M100 100 L140 30.72 A80 80 0 0 1 140 169.28 Z'" /></g>
              <g class="recon-compass-lines"><circle cx="100" cy="100" r="80" /><line x1="100" y1="100" x2="180" y2="100" /><line x1="100" y1="100" x2="140" y2="169.28" /><line x1="100" y1="100" x2="60" y2="169.28" /><line x1="100" y1="100" x2="20" y2="100" /><line x1="100" y1="100" x2="60" y2="30.72" /><line x1="100" y1="100" x2="140" y2="30.72" /></g>
              <g class="recon-compass-labels"><text x="184" y="104">E</text><text x="143" y="164">SE</text><text x="47" y="164">SW</text><text x="7" y="104">W</text><text x="46" y="43">NW</text><text x="139" y="43">NE</text></g>
              <circle class="recon-compass-center" cx="100" cy="100" r="4" />
            </svg>
          </div>
        </div>
        <footer><button class="reset-button" @click="reconAircraftIDs = []; reconTaskID = ''">取消</button><button class="apply-button" :disabled="busy" @click="launchRecon">{{ ['deck', 'ready'].includes(reconAircraft.status) ? '起飞执行扇面侦察' : '加入侦察任务' }}</button></footer>
      </section>
    </div>

    <!-- 触摸拖拽的影子挂在 body 下，外层直接按屏幕坐标跟手。对局页在手机上是整体缩放的（.command-layout 的 zoom），
         影子留在面板里的话，手指的屏幕坐标会被再乘一次缩放，影子就跑到手指左上方去了。
         缩放放在里面单独一层：zoom 设在外层上的话，外层自己的 left / top 也会被缩小。 -->
    <Teleport to="body">
      <div v-if="airPointerDrag?.active" class="air-touch-drag-preview" :style="{ left: airPointerDrag.x + airPointerDrag.grabOffsetX + 'px', top: airPointerDrag.y + airPointerDrag.grabOffsetY + 'px' }" aria-hidden="true">
        <div :style="{ zoom: String(airPointerDrag.zoom) }">
          <AircraftCounter :aircraft="airPointerDrag.aircraft" :stack-count="airPointerDrag.ids.length" :player-faction="playerFaction" :cycle-clickable="false" />
        </div>
      </div>
    </Teleport>

  </section>
</template>