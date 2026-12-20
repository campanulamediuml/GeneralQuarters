import { label } from './display'
import type { DistanceReference, Order, Unit } from './types'

const shipTypeOrder = ['CV', 'CVL', 'CVE', 'BB', 'BC', 'CA', 'CL', 'DD', 'TRS']

export interface FleetGroup extends Unit {
  fleet_id: string
  members: Unit[]
  count: number
  move_interval: number
  move_knots?: number
  move_cycle?: number[]
  effective_heavy_aa?: number
  heavy_aa_divisor?: number
  move_cooldown?: number
  withdrawing?: boolean
  confusion?: number
  contact_level?: 1 | 2 | 3 | 4
  contact_stale_turns?: number
  contact_size?: 'small' | 'medium' | 'large'
  /** 情报 3 级起能看出的主力舰类别：carrier / battleship / heavy_cruiser。 */
  contact_capitals?: string[]
  contact_confirmed?: boolean
  contact_bda_pending?: boolean
  contact_observed_turn?: number
  distance_reference?: DistanceReference
  /** 自动航行目的地与接敌、规避设置 */
  destination?: string
  engagement?: 'aggressive' | 'advantage' | 'avoid'
}

export function fleetID(unit: Unit) {
  return unit.fleet_id || unit.id
}

// 情报规模和主力舰类别都是服务端枚举，文案从展示字典里查（content/misc/display.json）。

// 敌军标签按情报等级说人话：
// 1 级只知道"这里有敌人"；2 级知道规模；3 级知道有没有航母/战列舰/重巡；4 级才是完整编成。
export function contactSizeLabel(size?: string) {
  return size ? label('contact_size', size) : ''
}

export function contactCapitalsLabel(capitals?: string[]) {
  return (capitals || []).map((key) => label('contact_capital', key)).join('/')
}

export function fleetTypeLabel(fleet: { members?: { type: string }[]; type?: string }) {
  const present = new Set((fleet.members || []).map((member) => member.type))
  if (!present.size && fleet.type) present.add(fleet.type)
  const known = shipTypeOrder.filter((type) => present.has(type))
  const other = [...present].filter((type) => !shipTypeOrder.includes(type)).sort()
  return [...known, ...other].join(' ')
}

/** 地图标签 / 敌军面板标题共用的一行情报摘要。 */
export function contactIntelLabel(fleet: { contact_level?: number; contact_size?: string; contact_capitals?: string[]; members?: { type: string }[]; type?: string }) {
  const level = fleet.contact_level || 0
  if (level <= 0) return ''
  if (level === 1) return label('contact_level', '1')
  const size = contactSizeLabel(fleet.contact_size)
  if (level === 2) return size
  if (level >= 4) return fleetTypeLabel(fleet)
  const capitals = contactCapitalsLabel(fleet.contact_capitals)
  return capitals ? `${size} · ${capitals}` : size
}

export function fleetOrder(fleet: FleetGroup, orders: Order[]) {
  const ids = new Set(fleet.members.map((unit) => unit.id))
  return orders.find((order) => order.unit_id && ids.has(order.unit_id) && order.type === 'SET_MOVE')
}

export function groupFleets(units: Unit[], orders: Order[]) {
  const groups = new Map<string, Unit[]>()
  for (const unit of units) {
    const id = fleetID(unit)
    groups.set(id, [...(groups.get(id) || []), unit])
  }
  const fleets: FleetGroup[] = []
  for (const [id, members] of groups) {
    members.sort((a, b) => {
      const typeRank = shipTypeOrder.indexOf(a.type) - shipTypeOrder.indexOf(b.type)
      return typeRank || a.id.localeCompare(b.id)
    })
    const leader = members[0]
    const fleet: FleetGroup = {
      ...leader,
      fleet_id: id,
      members,
      count: members.length,
      move_interval: 3,
      name: members.length > 1 ? `${leader.name}编队` : leader.name,
      strength: members.reduce((sum, unit) => sum + unit.strength, 0),
      max_strength: members.reduce((sum, unit) => sum + unit.max_strength, 0),
      moved: members.some((unit) => unit.moved),
    }
    fleet.coord = fleetOrder(fleet, orders)?.coord || leader.coord
    fleets.push(fleet)
  }
  return fleets.sort((a, b) => a.fleet_id.localeCompare(b.fleet_id))
}
