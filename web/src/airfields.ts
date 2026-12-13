import { nestedLabel } from './display'
import { formatNumber } from './format'
import { contentImageURL } from './silhouette-masks'
import type { AirfieldContact, GroundAirStatus } from './types'

// 机场规模就是 small / medium / large 三档，外加一类水上飞机基地：
//   小型 = 只能起降战斗机；中型 = 除战略轰炸机外全部；大型 = 全部；水机基地只操作水上飞机。
// 三档各有一张跑道符号素材（content/misc/image/airfield/{small,medium,large}.png）：
// 小型一条跑道、中型两条交叉、大型三条；水机基地是一枚圆形徽章。
// 服务端按机场 type 给出 picture，剧本也能用 airfields[].picture 单点覆盖。
// 这里的 type 是服务端归一后的枚举；前端不再做"旧字段名 → 新名字"的兼容（那是后端的迁移）。
// 规模 → 文案/规则提示都由服务端字典给（airfield_type 分组），前端只查表。
export function airfieldTypeLabel(type?: string): string {
  return nestedLabel('airfield_type', (type || '').trim().toLowerCase(), 'label')
}

// 悬停提示写清楚规模背后的规则含义，免得"小型/中型"变成纯美术标签。
export function airfieldTypeHint(type?: string): string {
  return nestedLabel('airfield_type', (type || '').trim().toLowerCase(), 'hint')
}

export function airfieldPictureURL(picture?: string): string | undefined {
  return contentImageURL(picture)
}

// 地图上的机场标签只写地名：'拉包尔机场' → '拉包尔'、'图拉吉水上飞机基地' → '图拉吉'。
// 规模由图标本身表达（一条/两条/三条跑道或水机徽章），跑道数和情报等级放进悬停提示。
export function airfieldShortName(name?: string): string {
  const text = (name || '').trim()
  if (!text) return ''
  return text.replace(/(水上飞机基地|水机基地|机场)$/, '').trim() || text
}

// 地图上的机场卡片和敌我双方的机场面板共用同一个投影：情报里的名字/类型/图片 +
// 实时的生命值、可用跑道、防空和机库占用。
export function airfieldContactStatus(airfield: AirfieldContact): GroundAirStatus {
  return {
    unit_id: airfield.id,
    faction: airfield.faction,
    name: airfield.name,
    type: airfield.type,
    picture: airfield.picture,
    coord: airfield.coord,
    strength: airfield.strength ?? 0,
    max_strength: airfield.max_strength ?? 0,
    // max_runways 现在是显式字段（0 也会下发），所以用 || 而不是 ??：
    // 旧存档/投影里缺这个值时回退到当前跑道数。
    max_runways: airfield.max_runways || airfield.runways,
    runways: airfield.runways,
    radar: Boolean(airfield.radar),
    heavy_aa: airfield.heavy_aa ?? 0,
    light_aa: airfield.light_aa ?? 0,
    coastal: airfield.coastal ?? 0,
    coastal_caliber: airfield.coastal_caliber ?? 0,
    coastal_fortified: Boolean(airfield.coastal_fortified),
    hangar_used: airfield.hangar_used ?? 0,
    hangar_capacity: airfield.hangar_capacity ?? 0,
    enemy_supplies: airfield.enemy_supplies ?? 0,
    supplies: airfield.supplies ?? 0,
    aircraft: [],
  }
}

function coastalGunProfile(caliber?: number): { caliber: number; shipClass: string; rate: number } {
  const cal = caliber && caliber > 0 ? caliber : 8
  if (cal >= 11) return { caliber: cal, shipClass: 'BB', rate: 1 }
  if (cal >= 7) return { caliber: cal, shipClass: 'CA', rate: 1.25 }
  if (cal >= 5.5) return { caliber: cal, shipClass: 'CL', rate: 1.75 }
  return { caliber: cal, shipClass: 'DD', rate: 2.25 }
}

export function formatCoastalGuns(coastal?: number, caliber?: number, withUnit = true): string {
  const count = coastal ?? 0
  if (count <= 0) return '0'
  const { caliber: cal } = coastalGunProfile(caliber)
  return `${count}-${formatNumber(cal)}${withUnit ? '″' : ''}`
}

export function coastalGunHint(coastal?: number, caliber?: number, fortified?: boolean): string {
  const count = coastal ?? 0
  if (count <= 0) return '无岸炮'
  const { caliber: cal, shipClass, rate } = coastalGunProfile(caliber)
  const bunker = fortified ? '；永备掩体工事：被岸轰或空袭命中时仅 25% 概率摧毁' : '；舰队岸轰/空袭命中即削减 1 门'
  return `岸炮 ${count}-${formatNumber(cal)}″（等同 ${shipClass} 舰炮，射速 ×${rate}）；每回合对格内每支敌舰队以 30% 基础命中开火，命中按口径÷5 结算伤害${bunker}`
}
