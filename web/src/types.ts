import type { FleetGroup } from './fleet'

export interface AirplaneLoadoutStats {
  id: string
  label: string
  range: number
  air_combat: number
  anti_ship: number
  anti_ground: number
}

export interface AirplaneCatalogEntry {
  key: string
  id: string
  faction: 'A' | 'B' | ''
  name: string
  model: string
  kind: string
  kind_label: string
  strength: number
  base_range: number
  air_combat: number
  anti_ship: number
  anti_ground: number
  seaplane: boolean
  airfield_only: boolean
  high_altitude_bomber: boolean
  cruise_kts: number
  scenario_ids: string[]
  loadouts: AirplaneLoadoutStats[]
}

export interface AirplaneCatalog {
  document: 'airplanes'
  airplanes: AirplaneCatalogEntry[]
  count: number
  range_note: string
}

export interface MapCell {
  coord: string
  terrain: string
  weather?: 'cloud' | 'rain' | 'storm'
  name?: string
}

export interface GameMap {
  id: string
  version: number
  name: string
  rows: number
  cols: number
  cells: MapCell[]
  /** 暗礁：两格之间的红色边缘，"0203-0204"（相邻两格，顺序不限）。舰队和潜艇都不能跨越；不占格子。 */
  reef_edges?: string[]
}

export interface ShipCard {
  /** 舰级（"克利夫兰级"…）。舰名会跨舰级重名（1942 年的阿斯托里亚是重巡，1944 年那条是轻巡），名册靠它区分。 */
  class?: string
  /** 兵牌剪影：相对 content/ 的路径，由舰船卡下发（例如 misc/image/ship/new_orleans.png）。 */
  picture?: string
  /** 国别标识：目前用于澳大利亚舰船的土黄色兵牌；为空时按阵营上色。 */
  nation?: string
  gunnery: number
  damage_control: number
  main_gun_count: number
  main_gun_caliber: number
  heavy_aa: number
  light_aa: number
  surface_radar: boolean
  air_radar: boolean
  /** 火控雷达：白字交战值的依据；老存档没有这个字段时按 surface_radar 回落 */
  fire_control_radar?: boolean
  speed_class: 'normal' | 'fast' | 'slow' | 'very_slow'
  // 移动周期：一圈里第 i 格等 move_cycle[i] 回合，平均回合数折算成节。
  move_cycle?: number[]
  torpedo_salvos: number
  aircraft: number
  hangar_capacity: number
  deck_capacity: number
  elevator_count: number
  depth_charges: number
  cargo: number
  /** 未配置 / 0 = 本场战役不限燃料；正数时兵牌背面显示当前值 / 上限。 */
  fuel_capacity?: number
  /** 油轮可转运给其他舰船的库存上限，与自身燃料、运输货物分开。 */
  oil_capacity?: number
  armored_carrier: boolean
  historical_loss?: string
}

export interface AircraftElevator {
  id: string
  kind: 'elevator' | 'crane'
  capacity: number
  status: 'idle' | 'lifting' | 'lowering' | 'damaged'
  task_id?: string
  aircraft_ids: string[]
}

export interface FlightDeck {
  length: number
  operation: '' | 'launch' | 'recover'
  elevators: AircraftElevator[]
}

export interface ShipDamage {
  fire?: 'small' | 'burning'
  small_fire_turns?: number
  flooding?: number[]
  disabled?: boolean
  main_gun_loss?: number
  tilt?: boolean
  oil_leak?: boolean
  deck_damaged?: boolean
  deck_damage_turns?: number
  deck_destroyed?: boolean
  elevator_damage?: number
  torpedo_disabled?: boolean
  surface_radar_disabled?: boolean
  fire_control_radar_disabled?: boolean
  air_radar_disabled?: boolean
  sonar_disabled?: boolean
}

export interface Unit {
  id: string
  definition_id: string
  fleet_id?: string
  fleet_name?: string
  name: string
  type: string
  faction: 'A' | 'B'
  coord: string
  heading?: 'E' | 'SE' | 'SW' | 'W' | 'NW' | 'NE'
  moved?: boolean
  withdrawing?: boolean
  move_cooldown?: number
  /** 舰船当前自身燃料 / 油轮可转运库存；是否启用看船卡对应容量。 */
  fuel?: number
  oil?: number
  confusion?: number
  contact_level?: 1 | 2 | 3 | 4
  strength: number
  max_strength: number
  /** 本舰累计被鱼雷 / 航空炸弹 / 炮弹命中的次数；敌舰视图已清零。 */
  torpedo_hits?: number
  bomb_hits?: number
  shell_hits?: number
  /** 炮弹按口径（英寸）拆分，键如 "14"、"5.5"，口径不明为 "unknown"。 */
  shell_hits_by_caliber?: Record<string, number>
  card: ShipCard
  damage?: ShipDamage
  deck?: FlightDeck
  legal_moves?: string[]
  // 服务端算好的实际航速档位（进水降档之后），兵牌的白条按它画。
  effective_speed?: 'fast' | 'normal' | 'slow' | 'very_slow' | 'disabled'
  /** 自动航行目的地（规则书 280–283 行） */
  destination?: string
  /** 自动航行与水面规避设置：aggressive / advantage / avoid */
  engagement?: 'aggressive' | 'advantage' | 'avoid'
  /** 敌方 4 级目视外部战损档（intact / light / heavy / crippled） */
  observed_damage?: 'intact' | 'light' | 'heavy' | 'crippled'
  /** true 表示内部精确生命值与损管已脱敏 */
  damage_masked?: boolean
  /** 当前观测到的外部状态（small_fire / burning / ammo_explosion / tilt / deck_destroyed）。 */
  observed_tags?: string[]
  /** 当前观测记录的累计命中发数。 */
  observed_hits?: number
  contact_stale_turns?: number
}

export type ReconHeading = 'E' | 'SE' | 'SW' | 'W' | 'NW' | 'NE'

export interface AirUnit {
  id: string
  definition_id: string
  carrier_id: string
  faction: 'A' | 'B'
  name: string
  model: string
  /** 算子图片：相对 content/ 的路径，由 units/*.json 的 aircraft[].picture 下发。 */
  picture?: string
  /** image（默认）原样显示彩图；mask 只取 alpha 当剪影。 */
  picture_mode?: 'image' | 'mask'
  kind: 'fighter' | 'dive_bomber' | 'torpedo_bomber' | 'recon' | 'level_bomber' | 'medium_bomber' | 'heavy_bomber' | 'strategic_bomber'
  /** 飞行员熟练度：50% 触发后在七档表上移动 -1 / 0 / +1 / +2 档，不改卡面数值。 */
  skill?: 'rookie' | 'regular' | 'veteran' | 'ace'
  status: 'hangar' | 'service' | 'elevator' | 'deck' | 'ready' | 'recovery' | 'cap' | 'asw' | 'recon' | 'attack_holding' | 'attack' | 'cover' | 'transfer'
  strength: number
  max_range: number
  remaining_range: number
  loadout?: string
  tank_dropped?: boolean
  bombed?: boolean
  fuel?: { tank?: number; internal?: number; reserve?: number }
  air_combat: number
  anti_ship: number
  anti_ground: number
  /** 剧本配置的炸弹挂架；实际选项还要与补给点限制取交集。 */
  bomb_capable?: boolean
  seaplane: boolean
  /** 巡航节速（25 海里/hex、20 分钟/回合：75 节 = 每回合 1 hex）。普通 150、水机 125、双翼机 75，可由剧本 JSON 覆盖。 */
  cruise_kts?: number
  /** 陆基机型：只能在机场起降，航程不按舰载机显示。 */
  airfield_only?: boolean
  /** 有鱼雷挂架；挂鱼雷出击时按鱼雷机结算（B-26）。 */
  torpedo_capable?: boolean
  /** 服务端算好的挂载选项：机型能力 ∩ 当前补给点，前端只渲染。 */
  loadout_options?: { id: string; label: string }[]
  /** 当前挂载的中文名（服务端给，前端不维护映射表）。 */
  loadout_label?: string
  /** 挂炸弹对舰时按高空轰炸结算：免疫轻防空，但命中率减半。 */
  high_altitude_bomber?: boolean
  launched: boolean
  /** 刚提升或完成甲板整备；本次结算只待命，下一回合才放飞。 */
  deck_arrived?: boolean
  /** 刚抵达舰队上空；下一次航空推进才实际尝试着舰。 */
  landing_wait?: boolean
  elevator_id?: string
  priority: number
  task_id?: string
  task_kind?: 'cap' | 'asw' | 'recon' | 'attack' | 'cover' | 'transfer'
  origin_coord?: string
  coord?: string
  target_coord?: string
  /** SET_STRIKE_TARGET / LAUNCH_STRIKE：同格机场+舰队时显式指定打舰队 */
  target_fleet_id?: string
  heading?: ReconHeading
  sector_width?: 60 | 120
  recon_radius?: number
  recon_distance?: number
  recon_radius_limit?: number
  returning?: boolean
  tracking_fleet_id?: string
  confusion?: boolean
  damaged?: boolean
  /** 战斗机本次出动已打空弹药：仍在场但开火无效，本场空战后脱离返航，落地整备后清除。 */
  ammo_out?: boolean
  maintenance?: number
  /** 整备进度：0=还没整备完，1=整备回合已走完。 */
  service_turns?: number
  /** 正在甲板上整备（status 仍是 service，但占甲板位）。 */
  deck_service?: boolean
  /** 玩家已经把机库算子拖进甲板栏，等升降机提升。 */
  lift_requested?: boolean
  /** 挂载是玩家在机库里手动选的，分配任务时不会被默认值覆盖。 */
  loadout_manual?: boolean
  /** 整装待发：有挂载 + 整备完成 + 没损伤。 */
  armed?: boolean
  // CAP 巡逻空域与前出接敌点（掩护范围 = 该点及周围 1 hex，不在地图绘制范围）
  patrol_coord?: string
  forward_coord?: string
  /** 自动任务循环（规则书 188–191 行）：CAP、侦察、空中掩护通用 */
  on_cycle?: boolean
  cycle_kind?: 'cap' | 'asw' | 'cover' | 'recon'
  cycle_opt_out?: boolean
  /** 甲板/跑道循环（美军热加油）：回收后原地整备，不回机库。 */
  deck_cycle?: boolean
  cycle_target?: string
}

export interface DistanceHex {
  coord: string
  distance: number
}

export interface DistanceReference {
  origin: string
  max_distance: number
  cells: DistanceHex[]
}

export interface ReconSector {
  aircraft_id: string
  status: AirUnit['status']
  origin_coord?: string
  current_coord?: string
  heading?: ReconHeading
  sector_width?: 60 | 120
  recon_radius?: number
  recon_distance?: number
  returning?: boolean
  tracking_fleet_id?: string
  sector_hexes?: string[]
  current_ring_hexes?: string[]
  distance_reference?: DistanceReference
}

export interface AirTask {
  id: string
  /** 观战视图合并双方任务时补上的阵营标记；玩家视图里为空。 */
  faction?: Player['faction']
  kind: 'cap' | 'recon' | 'asw' | 'attack' | 'transfer' | 'cover'
  phase: 'servicing' | 'lifting' | 'taxiing' | 'preparing' | 'launching' | 'assembling' | 'active' | 'recovering'
  name: string
  carrier_id: string
  carrier_ids: string[]
  fleet_id?: string
  aircraft_ids: string[]
  aircraft: AirUnit[]
  airborne_count: number
  priority: number
  /** 编队在航空面板里占的栏位（1 起；0 = 老存档没记过，前端按位置兜底） */
  lane?: number
  queue_position: number
  origin_coord?: string
  current_coord?: string
  target_coord?: string
  /** 出击组织方式：true = 每回合升空的算子独立组成攻击波次 */
  disperse?: boolean
  /** 走完任务再落回母舰还要几回合（含排队着舰余量） */
  return_turns: number
  /** 天黑前能否回来：false 表示这波任务注定赶不上 19:40 的回收截止 */
  night_safe: boolean
  /** 距天黑还剩几回合；没有昼夜循环的剧本为 -1 */
  turns_to_dark: number
  /** 富余回合数 = turns_to_dark - return_turns，小于 0 就是这波回不来 */
  night_margin: number
  /** 攻击编队预计再几回合命中目标（从当前回合算起，0 = 本回合结算就打） */
  turns_to_target?: number
  /** 攻击编队预计再几回全部落回来（含着舰/跑道排队） */
  turns_to_landed?: number
  /** 抵达目标预计时刻 "HH:MM"（剧本没有昼夜时间线时为空串） */
  eta_target?: string
  /** 完全降落预计时刻 "HH:MM" */
  eta_landed?: string
  /** 按预估，落舰那一刻已经在夜间（夜间着舰航母 70%、机场 20% 摔毁） */
  lands_at_night?: boolean
  /** 编队此刻航向上的风分量（节）：顺风 +15、侧顺风 +5、侧逆风 −5、逆风 −15；没有风向的剧本为 0 */
  wind_kts?: number
  /** 服务端给的风向文字：顺风 / 侧顺风 / 侧逆风 / 逆风；无风为空 */
  wind_label?: string
  /** 编队此刻地速 = 最慢成员巡航 + 风；0 表示没有飞机在空中 */
  ground_kts?: number
  /** 准备打击：打击编队还没选目标。算子照常整备但留在机库/甲板，选定目标后才提升、放飞 */
  staged?: boolean
  heading?: ReconHeading
  sector_width?: 60 | 120
  recon_radius?: number
  recon_distance?: number
  returning?: boolean
  /** 合并舰队时已撤销的侦察模板；当前飞机继续飞行，但任务不再占面板栏位 */
  retired?: boolean
  tracking_fleet_id?: string
  /** 转场到达后目标舰队机库已满，降不下去：前端要打红色感叹号 */
  cannot_land?: boolean
  sector_hexes?: string[]
  current_ring_hexes?: string[]
  recon_sectors?: ReconSector[]
  distance_reference?: DistanceReference
}

export interface CarrierAirStatus {
  unit_id: string
  /** 阵营：观战视图把双方航母放在同一张列表里，靠它分组。 */
  faction?: 'A' | 'B'
  name: string
  type: string
  hangar_used: number
  hangar_capacity: number
  deck_length: number
  deck_capacity: number
  deck_used: number
  launch_used: number
  operation: '' | 'launch' | 'recover'
  /** 这艘航空舰当前为什么不能起降（倾斜、起火、甲板摧毁……），空串表示正常 */
  blocked_reason?: string
  /** 甲板被占满时，指出挡路的具体来源，例如还没设目标的攻击编队 */
  prevented_by?: string
  elevators: AircraftElevator[]
  aircraft: AirUnit[]
}

export interface AviationView {
  carriers: CarrierAirStatus[]
  tasks: AirTask[]
  landing_queues?: { fleet_id: string; aircraft: AirUnit[] }[]
}

export interface Player {
  id: string
  faction: 'A' | 'B'
  name: string
  is_host: boolean
  ready: boolean
  connected: boolean
}

/** strike_preview 的请求：估一支已有编队，或者一批还没编队的算子。 */
export interface StrikePreviewRequest {
  task_id?: string
  aircraft_ids?: string[]
  coord: string
  target_fleet_id?: string
}

/** 选目标之前的只读预估，字段含义与任务卡上的预估一致。 */
export interface StrikePreview {
  task_id: string
  /** 实际按哪个坐标估的：点名舰队时是情报上的最新位置 */
  coord: string
  target_fleet_id?: string
  turns_to_target: number
  turns_to_landed: number
  eta_target: string
  eta_landed: string
  lands_at_night: boolean
  turns_to_dark: number
  night_safe: boolean
}

export interface Order {
  type: 'SET_MOVE' | 'CLEAR_MOVE' | 'MERGE_FLEET' | 'REORGANIZE_HEX' | 'SPLIT_FLEET' | 'SET_HEADING' | 'SET_LOADOUT' | 'DEPLOY_SUB' | 'BEGIN_ENTRY' | 'CONFIRM_ENTRY' | 'SURRENDER' | 'LAUNCH_ASW' | 'LAUNCH_CAP' | 'LAUNCH_RECON' | 'LAUNCH_STRIKE' | 'LAUNCH_COVER' | 'LAUNCH_TRANSFER' | 'PREPARE_AIR' | 'LIFT_TO_DECK' | 'RETURN_TO_HANGAR' | 'RECOVER_AIR' | 'PRIORITIZE_AIR_TASK' | 'SET_STRIKE_TARGET' | 'SET_STRIKE_DISPERSION' | 'SET_AUTO_NAV' | 'SET_ENGAGEMENT' | 'SET_AIR_CYCLE' | 'RECALL_AIR' | 'RETASK_AIR' | 'RETARGET_AIR'
  unit_id?: string
  target_unit_id?: string
  aircraft_id?: string
  aircraft_ids?: string[]
  task_id?: string
  coord?: string
  /** 明确指定要攻击的敌方舰队（目标 hex 上同时有机场和舰队时用） */
  target_fleet_id?: string
  /** 新建打击/侦察编队想放进面板的第几栏（1 起） */
  lane?: number
  /** SET_LOADOUT：挂载 ID，空串卸弹 */
  loadout?: string
  target_coord?: string
  heading?: ReconHeading
  sector_width?: 60 | 120
  assignments?: Record<string, string>
  /** 舰队拆分：要拆成新舰队的舰船 id */
  split_ids?: string[]
  task_kind?: string
  disperse?: boolean
  engagement?: 'aggressive' | 'advantage' | 'avoid'
  /** SET_AIR_CYCLE：true 开启自动任务循环，false 取消 */
  cycle?: boolean
}

export interface GameEvent {
  id: number
  turn: number
  sequence: number
  type: string
  text: string
  audience: 'A' | 'B' | 'all' | 'spectator'
  created_at: string
}

export interface AirHitDetail {
  attacker: string
  model: string
  outcome: '撤退' | '损伤' | '摧毁' | '无效果'
}

export interface AirShipCard {
  id: string
  name: string
  type: string
  strength: number
  /** 舰船卡素材路径（misc/image/ship/*.png），空战动画按它画剪影 */
  picture?: string
}

export interface StrikeAllocation {
  attacker: string
  model: string
  ship_id: string
  ship_name: string
  hits: number
}

export interface AirCombatReport {
  id: string
  turn?: number
  coord: string
  // airfield = 对地攻击；ship = 单舰目标；group = 舰队目标；缺省按对舰处理
  target?: 'ship' | 'group' | 'airfield' | 'intercept'
  target_name?: string
  attacker_faction: Player['faction']
  defender_faction: Player['faction']
  attacker_models: string[]
  defender_models: string[]
  /** 与 attacker_models / defender_models 一一对应的算子图片（相对 content/ 的路径）。 */
  attacker_pictures?: string[]
  defender_pictures?: string[]
  /** 玩家视角仅己方保留精确数量；敌方为 0，并下发 size_band。 */
  attacker_count: number
  defender_count: number
  attacker_size_band?: 'small' | 'medium' | 'large'
  defender_size_band?: 'small' | 'medium' | 'large'
  attacker_losses: number
  defender_losses: number
  aa_hits: number
  strike_hits: number
  ships_hit?: number
  ship_hits?: number
  bombers?: AirHitDetail[]
  bomb_attempts?: number
  ships?: AirShipCard[]
  target_allocations?: StrikeAllocation[]
  airfield_hits?: number
  airfield_runway_hits?: number
  airfield_coastal?: number
  airfield_heavy_aa?: number
  airfield_light_aa?: number
  ground_losses?: number
  supply_strike?: boolean
  supply_before?: number
  supply_after?: number
  supply_losses?: number
  airfield?: AirShipCard
  airfield_before?: number
  airfield_after?: number
  airfield_runways_before?: number
  airfield_runways_after?: number
  attacker_hits?: AirHitDetail[]
  claimed_attacker_losses?: number
  claimed_defender_losses?: number
  claimed_ground_losses?: number
  claimed_strike_hits?: number
  /** 本次空袭新追加的声称战果条目数（small_fire / burning / ammo_explosion / tilt），仅攻击方视角。 */
  claimed_tag_counts?: Record<string, number>
  bda_pending?: boolean
  lost_contact?: boolean
  summary: string
}

export interface SurfaceShipState {
  strength: number
  max_strength: number
  fire?: string
  disabled?: boolean
  tilt?: boolean
  deck_damaged?: boolean
  deck_destroyed?: boolean
  main_gun_loss?: number
  torpedo_disabled?: boolean
  surface_radar_disabled?: boolean
  fire_control_radar_disabled?: boolean
  sunk?: boolean
}

export interface SurfaceBattleShip {
  id: string
  name: string
  type: string
  faction: Player['faction']
  picture?: string
  /** 玩家只对己方舰船返回精确状态；观战报告包含双方状态。 */
  before?: SurfaceShipState
  after?: SurfaceShipState
}

export interface SurfaceFleetReport {
  fleet_id: string
  fleet_name: string
  faction: Player['faction']
  moved: boolean
  ships: SurfaceBattleShip[]
  surprise_checked?: boolean
  surprise_die?: number
  surprise_score?: number
  surprise_modifiers?: string[]
  surprise_attacker?: boolean
  surprised?: boolean
  initiative_die?: number
  initiative_score?: number
  initiative_modifiers?: string[]
  target_fleet_id?: string
  position_seized?: boolean
  confusion_delta?: number
  reported_sunk?: number
  reported_sunk_types?: Record<string, number>
}

export interface SurfaceBattleAction {
  sequence: number
  phase: 'surprise' | 'surprise_second' | 'failed_surprise_torpedo' | 'gunnery'
  kind: 'gunnery' | 'torpedo'
  attacker_fleet_id: string
  attacker_id: string
  attacker_name: string
  attacker_type: string
  attacker_faction: Player['faction']
  target_fleet_id: string
  target_id: string
  target_name: string
  target_type: string
  target_faction: Player['faction']
  shots: number
  hits: number
  chance_percent: number
  half_guns?: boolean
  long_range?: boolean
  target_before?: SurfaceShipState
  target_after?: SurfaceShipState
}

export interface SurfaceBattleReport {
  id: string
  turn: number
  coord: string
  night: boolean
  long_range?: boolean
  ongoing: boolean
  can_surprise: boolean
  fleets: SurfaceFleetReport[]
  initiative_order?: string[]
  actions: SurfaceBattleAction[]
  totals: { gunnery_shots: number; gunnery_hits: number; torpedo_shots: number; torpedo_hits: number; ships_sunk: number }
  summary: string
}

export interface AirfieldContact {
  id: string
  name: string
  faction: Player['faction']
  coord: string
  /** 机场规模：small / medium / large，水上飞机基地是 seaplane */
  type: 'small' | 'medium' | 'large' | 'seaplane'
  /** 机场标识图片（小/中/大三条跑道符号），相对 content/ 的路径 */
  picture?: string
  /** 普通机场为当前可用跑道 / 总跑道；水上基地为固定的水上起降通道数 */
  runways: number
  max_runways?: number
  strength?: number
  max_strength?: number
  radar?: boolean
  heavy_aa?: number
  light_aa?: number
  coastal?: number
  coastal_caliber?: number
  coastal_fortified?: boolean
  hangar_used?: number
  /** 停机上限：跑道数×6，剧本可覆盖（转场进入已满机场会被拒绝） */
  hangar_capacity?: number
  /** 敌方卸在这个机场上的滩头物资；有货时机场停止修复，可岸轰或空袭清滩 */
  enemy_supplies?: number
  /** 机场所属方囤在这里的物资（补给基地存货）：会被敌方炮击或空袭摧毁 */
  supplies?: number
  contact_level: number
  observed_turn?: number
  stale_turns?: number
  bda_pending?: boolean
  observed_status?: string
}

export interface Wreckage {
  id: string
  ship_id: string
  ship_name: string
  ship_type: string
  faction: 'A' | 'B'
  fleet_id?: string
  coord: string
  turn: number
  expires_turn: number
}

export interface GroundAirUnit {
  id: string
  definition_id: string
  airfield_id: string
  faction: Player['faction']
  model: string
  /** 算子图片：与 AirUnit.picture 同源，机场算子转场时保持同一张图。 */
  picture?: string
  picture_mode?: 'image' | 'mask'
  kind: string
  status: string
  strength: number
  max_range: number
  remaining_range: number
  loadout?: string
  tank_dropped?: boolean
  bombed?: boolean
  fuel?: { tank?: number; internal?: number; reserve?: number }
  air_combat: number
  anti_ship: number
  anti_ground: number
  /** 剧本配置的炸弹挂架；实际选项还要与补给点限制取交集。 */
  bomb_capable?: boolean
  /** 陆基机型标记 */
  airfield_only?: boolean
  /** 有鱼雷挂架；挂鱼雷出击时按鱼雷机结算（B-26）。 */
  torpedo_capable?: boolean
  /** 挂炸弹对舰时按高空轰炸结算。 */
  high_altitude_bomber?: boolean
  task_id?: string
  task_kind?: string
  priority?: number
  coord?: string
  origin_coord?: string
  target_coord?: string
  heading?: string
  sector_width?: number
  recon_radius?: number
  recon_distance?: number
  recon_radius_limit?: number
  returning?: boolean
  damaged?: boolean
  maintenance?: number
  /** 自动任务循环（规则书 188–191 行）：机场算子与舰载机同一套开关 */
  on_cycle?: boolean
  cycle_kind?: 'cap' | 'asw' | 'cover' | 'recon'
  cycle_target?: string
  cycle_opt_out?: boolean
  /** 甲板/跑道循环（美军热加油）：回收后原地整备，不回机库。 */
  deck_cycle?: boolean
}

export interface GroundAirStatus {
  unit_id: string
  faction: Player['faction']
  name: string
  type: 'small' | 'medium' | 'large' | 'seaplane'
  /** 机场标识图片（小/中/大三条跑道符号），相对 content/ 的路径 */
  picture?: string
  coord: string
  strength: number
  max_strength: number
  max_runways: number
  runways: number
  radar: boolean
  heavy_aa: number
  light_aa: number
  coastal: number
  coastal_caliber?: number
  coastal_fortified?: boolean
  hangar_used: number
  /** 停机上限（航空算子数）：跑道数×6，剧本可覆盖；转场进入已满机场会被拒绝 */
  hangar_capacity: number
  enemy_supplies?: number
  /** 本机场作为补给基地囤着的己方物资 */
  supplies?: number
  aircraft: GroundAirUnit[]
}

/** 剧本时间线快照：第几天几点、天色、以及整备/放飞窗口是否开放 */
export interface GameClock {
  day: number
  time: string
  night: boolean
  service_open: boolean
  launch_open: boolean
  service_start: string
  launch_start: string
  recover_by: string
  turn_minutes: number
  /** 距回收截止还有几个回合（-1 = 没配时间线） */
  night_in_turns: number
}

export interface DeployZone {
  anchor: string
  radius: number
  cells: string
}

export interface EntryDeployment {
  available: boolean
  deploying: boolean
  locked: boolean
  fleets: { fleet_id: string; name: string; ships: number }[]
}

/**
 * 潜艇（【猎杀潜航】模块）。
 * 部署阶段服务端只下发本方的可部署潜艇；开战后这个列表只包含被本方发现并正在追踪的敌方潜艇。
 */
export interface Submarine {
  id: string
  faction: 'A' | 'B'
  name: string
  /** 尚未摆位时为空串 */
  coord: string
  picture?: string
  reserve: boolean
  deployed: boolean
  first_move_turn: number
  move_interval: number
  discovered: boolean
  discovered_by?: string
  tracked_fleet_id?: string
}

/** 一次潜艇战的战报：交战双方的舰队与潜艇已经同格遭遇，所以两边都能看到。 */
export interface SubmarineBattle {
  id: string
  turn: number
  coord: string
  submarine_id: string
  submarine_name: string
  submarine_faction: string
  fleet_id: string
  fleet_name: string
  fleet_faction: string
  sub_roll: number
  fleet_roll: number
  sub_points: number
  fleet_points: number
  points_left: number
  effects: string[]
  torpedo_shots: number
  torpedo_hits: number
  torpedoed_ship?: string
  torpedoed_ship_type?: string
  torpedoed_ship_sunk: boolean
  submarine_sunk: boolean
  submarine_escaped: boolean
  discovered: boolean
  summary: string
}

export interface ReplayInfo {
  room_id: string
  scenario_id: string
  turn: number
  created_at: string
  updated_at: string
  players: Player[]
}

export type SpectatorView = Omit<GameView, 'you' | 'orders'> & {
  spectator?: boolean
  replay?: { earliest_turn: number; latest_turn: number }
}

export interface GameView {
  room_id: string
  /** 展示文案字典：枚举 → 文案，由服务端随视图下发，前端只查表渲染。 */
  display?: import('./display').DisplayDict
  status: string
  turn: number
  /** 单人房：一名玩家 ready 就结算 */
  solo?: boolean
  scenario: { id: string; name: string; description: string; aircraft_loss_vp?: Record<string, number> }
  map: GameMap
  units: Unit[]
  fleets: FleetGroup[]
  aviation: AviationView
  airfields?: AirfieldContact[]
  ground_air?: GroundAirStatus[]
  ground_tasks?: AirTask[]
  ground_aircraft?: GroundAirUnit[]
  fleet_stays?: Record<string, string>
  fleet_sessions?: Record<string, number>
  shore_supplies?: Record<string, number>
  /** 敌方卸在己方机场上的滩头物资：坐标 → 数量 */
  enemy_shore_supplies?: Record<string, number>
  /** 己方补给基地上的存货：坐标 → 数量，只列有货的基地 */
  base_supplies?: Record<string, number>
  /** 敌方补给基地上的存货：坐标 → 数量，只列有货的基地 */
  enemy_base_supplies?: Record<string, number>
  /** 各阵营的带锚基地坐标：接收己方运输船投送，并为停船舰队与油轮补充燃料。 */
  supply_bases?: Record<string, string[]>
  /** 逐格天气：行优先、每格一个字符 '0'..'3'（晴/多云/降雨/风暴） */
  weather_cells?: string
  // phase = 'deploy' 时双方还在部署区摆船；deploy_zone 是己方部署区（锚点/半径/格位串）。
  phase?: string
  deploy_zone?: DeployZone
  /** 仅己方可见的待命舰队与单方进场部署状态。 */
  entry?: EntryDeployment
  /** 玩家视图按部署/发现规则过滤；观战视图包含双方全部潜艇。 */
  submarines?: Submarine[]
  /** 潜艇战战报（双方可见） */
  sub_battles?: SubmarineBattle[]
  /** 已确认的海面沉船残骸记录 */
  wreckages?: Wreckage[]
  wind?: {
    wind: string
    /** 逐格风向：行优先、每格一个字符，'0'..'5' 对应 NE/E/SE/SW/W/NW */
    cells?: string
    fleets: { fleet_id: string; heading: string; relation: string; direction?: string; has_carrier: boolean; deck_modifier: number; changed: boolean; moved: boolean; wind_points: number; underway: boolean; stop_penalty?: number }[]
  }
  radio_used?: string[]
  /** 剧本时间线快照；没配 DayHours/TurnsPerDay 的剧本为 null */
  clock?: GameClock | null
  radio_tasks?: { task_id: string; kind: string; coord: string; airborne: number; used: boolean; chance: number; distance: number }[]
  air_combats: AirCombatReport[]
  /** 最近 20 场水面炮战的结构化报告；动作按 sequence 排列，可直接用于动画队列。 */
  surface_battle_reports?: SurfaceBattleReport[]
  you: Player
  players: Player[]
  orders: Order[]
  events: GameEvent[]
  /** 昼夜状态（开启昼夜循环时随回合变化） */
  night?: boolean
  /** 已发现的敌方飞行编队（雷达/侦察/目视） */
  enemy_air?: EnemyAirContact[]
  /** 战果台账：按阵营（A/B）分组的沉没舰船与飞机损失 */
  losses?: Record<string, FactionLosses>
  /** 战果分：对局中按玩家战报累计击沉、重创与击落，终局后为 100% 真实最终 VP */
  scores?: Record<string, number>
  /** 战果分明细：得分阵营 → 逐条来源，加起来就是 scores */
  score_breakdown?: Record<string, ScoreLine[]>
  /** true 表示对局已结束、scores 已 100% 确认（含真实敌机损失与阻止分） */
  scores_final?: boolean
  /** 对局中提示 VP 根据交战人员汇报和观察员核实汇总；终局后为空 */
  scores_note?: string
  /** 对局结果：存在即表示已经结束。level 是 VP 比值给出的等级。 */
  outcome?: { winner?: string; level?: 'draw' | 'tactical' | 'strategic'; reason: string; scores: Record<string, number>; turn: number; turn_cap?: boolean }
  objectives?: { id: string; text?: string; kind: string; coord?: string; faction?: string; value?: number; points?: number; contested_vp?: boolean; bonus_vp?: boolean; penalty_vp?: number; decisive?: boolean }[]
  join_token?: string
}

/** 一条战果分来源。记分方向是反的：己方的损失记在对方账上，faction 是吃亏的一方。 */
export interface ScoreLine {
  kind: 'ship' | 'crippled' | 'aircraft' | 'supply'
  faction: 'A' | 'B'
  text: string
  ship_id?: string
  type?: string
  turn?: number
  count?: number
  points: number
}

export interface ShipLoss {
  turn: number
  id?: string
  name: string
  type: string
  fleet?: string
  /** 沉没前累计被鱼雷 / 航空炸弹 / 炮弹命中的次数；炮弹另按口径拆分。 */
  torpedo_hits?: number
  bomb_hits?: number
  shell_hits?: number
  shell_hits_by_caliber?: Record<string, number>
  card?: ShipCard
}

/** 失去作战能力但没沉的航母：甲板摧毁 / 结构损失超过 80% / 失去动力，按机库一半计战果分。 */
export interface CrippledCarrier {
  turn: number
  id?: string
  name: string
  type: string
  fleet?: string
  reason: string
  card?: ShipCard
}

export interface AircraftLoss {
  model: string
  kind: string
  count: number
}

export interface FactionLosses {
  ships?: ShipLoss[]
  crippled?: CrippledCarrier[]
  aircraft?: AircraftLoss[]
  ship_total?: number
  aircraft_total?: number
  claimed_aircraft?: number
  /** 终局后的己方台账：敌方战报累计声称击落我方的航空算子数。 */
  opponent_claimed_aircraft?: number
  /** 按原因拆分的飞机损失：air 空战与防空击落 / ground 地面被毁 / sunk 随舰损失 / other 缺油与事故。敌方明细终局后公开。 */
  aircraft_by_cause?: Record<string, number>
}

export interface EnemyAirContact {
  task_id: string
  faction: 'A' | 'B'
  kind?: string
  models?: string[]
  /** 机型素材（content 相对路径）：仅在 CAP 接敌判明后下发。 */
  pictures?: string[]
  count?: number
  /** 规模档位：small（1–4）/ medium（5–8）/ large（9+）。接敌判明机型后也只给档位，不给精确算子数。 */
  size_band?: 'small' | 'medium' | 'large'
  /** true 表示本回合已与我方 CAP 接敌，判明机型与数量。 */
  identified?: boolean
  coord: string
  heading?: string
  target_coord?: string
  detected_by: 'radar' | 'recon' | 'visual' | 'cap'
  turn: number
  returning?: boolean
  attack_holding?: boolean
}

export interface RoomResponse {
  room_id: string
  player_id?: string
  faction?: 'A' | 'B'
  join_token?: string
}

export interface StrikeTarget {
  coord: string
  fleet_id?: string
  airfield_id?: string
  label: string
  count: number
  contact_level?: 1 | 2 | 3 | 4
}
