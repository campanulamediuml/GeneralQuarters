package game

import "strings"

// —— 飞行员熟练度 ——
//
// 熟练度不改写卡面数值、攻击次数或骰子档位。每次攻击独立进行一次 50% 临场发挥判定，
// 触发后命中率为新手 ×0.8、普通 ×1、老兵 ×1.25、精锐 ×1.5；未触发时保持原命中率。
//
// 1942 年及以前日军的"精锐机组"（FactionRules.ElitePilotBonus）把熟练度升一档，
// 1944 年起不再适用。机队熟练度由剧本的 skill 字段决定。
const (
	PilotRookie  = "rookie"
	PilotRegular = "regular"
	PilotVeteran = "veteran"
	PilotAce     = "ace"
)

// NormalizePilotSkill 把剧本/老存档里的写法收敛到四档，认不出来的一律按普通。
func NormalizePilotSkill(skill string) string {
	switch strings.ToLower(strings.TrimSpace(skill)) {
	case PilotRookie, "green", "新手":
		return PilotRookie
	case PilotVeteran, "老兵":
		return PilotVeteran
	case PilotAce, "王牌", "精锐":
		return PilotAce
	}
	return PilotRegular
}

// PilotSkillLabel 是给界面/战报看的名字。
func PilotSkillLabel(skill string) string {
	switch NormalizePilotSkill(skill) {
	case PilotRookie:
		return "新手"
	case PilotVeteran:
		return "老兵"
	case PilotAce:
		return "精锐"
	}
	return "普通"
}

// PilotAttackMultiplier 返回临场发挥触发后的攻击命中率系数。
func PilotAttackMultiplier(skill string) float64 {
	switch NormalizePilotSkill(skill) {
	case PilotRookie:
		return 0.8
	case PilotVeteran:
		return 1.25
	case PilotAce:
		return 1.5
	default:
		return 1
	}
}

func PilotReconMultiplier(skill string) float64 {
	return PilotAttackMultiplier(skill)
}

func rollPilotAttackChance(state *State, skill string, chance float64) (float64, bool) {
	if !pilotTrigger(state) {
		return chance, false
	}
	chance *= PilotAttackMultiplier(skill)
	if chance < 0 {
		return 0, true
	}
	if chance > 100 {
		return 100, true
	}
	return chance, true
}

func pilotReconChance(chance float64, skill string) float64 {
	chance *= PilotReconMultiplier(skill)
	if chance < 0 {
		return 0
	}
	if chance > 100 {
		return 100
	}
	return chance
}

func PilotAttackLabel(skill string) string {
	switch NormalizePilotSkill(skill) {
	case PilotRookie:
		return "50% 触发：命中 ×0.8"
	case PilotVeteran:
		return "50% 触发：命中 ×1.25"
	case PilotAce:
		return "50% 触发：命中 ×1.5"
	default:
		return "50% 触发：命中 ×1"
	}
}

// elitePilotSkill 把"开战初期精锐机组"折进熟练度档位：1942 年及以前日军机组
// 攻击和侦察时升一档（新手→普通、普通→老兵、老兵→精锐、精锐不变），卡面数值一律不动。
// 这是"国家 + 年份"的规则，不是机型属性：1944 年的同一架 A6M2 不带这层加成。
func elitePilotSkill(state State, faction, skill string) string {
	normalized := NormalizePilotSkill(skill)
	if rulesFor(state, faction).ElitePilotBonus == 0 {
		return normalized
	}
	switch normalized {
	case PilotRookie:
		return PilotRegular
	case PilotRegular:
		return PilotVeteran
	}
	return PilotAce
}

// pilotSkillFromID 从机场算子的 ID 里读熟练度（例如 af-b-saipan-a6m5-rookie-1）。
// 机场的 aircraft 列表只是一串 ID，不像舰载机部署那样有结构化字段；
// 与其为地面航空再加一层 schema，不如让 ID 自己带段——解析器本来就按 "-" 找机种定义。
func pilotSkillFromID(id string) string {
	for _, segment := range strings.Split(strings.ToLower(id), "-") {
		switch segment {
		case PilotRookie, PilotVeteran, PilotAce:
			return segment
		}
	}
	return PilotRegular
}
