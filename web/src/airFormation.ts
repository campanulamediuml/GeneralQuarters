import type { AirTask, AirUnit } from './types'

export interface AirFormationGroup {
  key: string
  aircraft: AirUnit
  count: number
  range: number
}

export function isAirFormation(task?: AirTask) {
  return task?.kind === 'attack' || task?.kind === 'transfer'
}

export function airFormationTitle(task: AirTask) {
  return task.kind === 'attack' ? '打击编队' : '转场编队'
}

type AirTaskSpeed = Pick<AirTask, 'wind_kts' | 'wind_label' | 'ground_kts'>

/** 编队此刻的"顺风 +15 · 地速 160 节"；compact 省掉"节"字，给任务栏的摘要行用。没有飞机在空中返回空串。 */
export function airTaskSpeedLabel(task?: AirTaskSpeed, compact = false) {
  if (!task?.ground_kts) return ''
  const wind = task.wind_kts || 0
  const windText = wind && task.wind_label ? `${task.wind_label} ${wind > 0 ? '+' : '−'}${Math.abs(wind)}` : ''
  return [windText, compact ? `地速 ${task.ground_kts}` : `地速 ${task.ground_kts} 节`].filter(Boolean).join(' · ')
}

export function groupAirFormationAircraft(task?: AirTask): AirFormationGroup[] {
  if (!task) return []
  const groups = new Map<string, AirFormationGroup>()
  for (const aircraft of task.aircraft || []) {
    const range = aircraft.remaining_range
    const key = `${aircraft.model}|${aircraft.loadout || ''}|${aircraft.skill || 'regular'}|${range}`
    const existing = groups.get(key)
    if (existing) {
      existing.count += 1
      continue
    }
    groups.set(key, { key, aircraft, count: 1, range })
  }
  return [...groups.values()].sort((left, right) => {
    if (left.aircraft.model !== right.aircraft.model) return left.aircraft.model.localeCompare(right.aircraft.model)
    return right.range - left.range
  })
}
