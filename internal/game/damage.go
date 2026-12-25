package game

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// HitCause 是这次命中的来源。后面按规则分流全靠它：
// 整装待发飞机的损失是炸弹专属，装甲航母 25% 甲板损坏是炸弹专属，漏油只有鱼雷才可能抽到。
// HitFire 不是命中，是"起火燃烧每回合的蔓延判定"，和命中分开是因为它能抽到的表也不一样。
type HitCause uint8

const (
	HitShell   HitCause = iota // 舰炮、岸轰
	HitBomb                    // 航空炸弹
	HitTorpedo                 // 鱼雷（舰载/航空）
	HitFire                    // 大火失控等非命中来源
)

func (cause HitCause) String() string {
	switch cause {
	case HitBomb:
		return "炸弹"
	case HitTorpedo:
		return "鱼雷"
	case HitFire:
		return "火灾"
	default:
		return "炮弹"
	}
}

type Hit struct {
	AttackerID      string
	AttackerType    string
	AttackerCaliber float64
	TargetID        string
	Cause           HitCause
	// Warned 表示本次空袭已被目标方提前发现，DCT 临时 +1（规则书 408 行）
	Warned bool
}

func d10(state *State) int {
	return int(nextUint64(&state.RNGState)%10) + 1
}

func d6(state *State) int {
	return int(nextUint64(&state.RNGState)%6) + 1
}

func addFire(unit *Unit, fire string) {
	damage := EnsureDamage(unit)
	if fire == "burning" {
		damage.Fire = "burning"
		damage.SmallFireHits = 0
		damage.SmallFireTurns = 0
		return
	}
	// 小型火灾在同一回合内再次触发才升级为起火燃烧；火灾本身持续到再下一回合开始。
	if damage.Fire == "small" {
		damage.SmallFireHits++
		if damage.SmallFireHits >= 2 {
			damage.Fire = "burning"
			damage.SmallFireHits = 0
			damage.SmallFireTurns = 0
		}
		return
	}
	if damage.Fire == "" {
		damage.Fire = "small"
		damage.SmallFireHits = 1
		damage.SmallFireTurns = 1
	}
}

func damageFlightDeck(unit *Unit) {
	damage := EnsureDamage(unit)
	if damage.DeckDestroyed {
		return
	}
	if !damage.DeckDamaged {
		damage.DeckDamageTurns = 1
	}
	damage.DeckDamaged = true
}

func destroyFlightDeck(unit *Unit) {
	damage := EnsureDamage(unit)
	damage.DeckDestroyed = true
	damage.DeckDamaged = false
	damage.DeckDamageTurns = 0
}

// sinkUnit 让舰船沉没：先记战果台账，再把舰上/空中的航空算子按规则处理，最后移出战场。
//
// 对舰攻击结算期间（DeferredSink）不立即移除：规则书规定"一轮投弹里所有炸弹都会砸上去"，
// 半路打沉不能打断这一轮，沉没只影响它后面的那轮轻防空和后续攻击。等这一轮投完
// 再由 flushDeferredSinks 统一移除。
func sinkUnit(state *State, unit *Unit) []EngineEvent {
	if state.DeferredSink {
		for _, pending := range state.PendingSinks {
			if pending != nil && pending.ID == unit.ID {
				return nil
			}
		}
		unit.Strength = 0
		state.PendingSinks = append(state.PendingSinks, unit)
		return nil
	}
	// 沉没即记账，战果页面直接读这份台账；不需要等到回合结束对账。
	RecordShipLoss(state, unit)
	wreck := recordWreckage(state, unit)
	cause := ""
	if state.PendingSinkCause != nil {
		cause = state.PendingSinkCause[unit.ID]
		delete(state.PendingSinkCause, unit.ID)
	}
	for id, aircraft := range state.Aircraft {
		if aircraft.CarrierID != unit.ID {
			continue
		}
		aircraft.OriginFleetID = FleetKey(unit)
		if airborne(aircraft) {
			// 已经在编队里的攻击机不能因为母舰此刻沉没就中止任务：
			// 同一回合双方的空袭是依次结算的，先结算的一方把对手母舰打沉，
			// 对手还没结算的编队就会被整队改成回收、一架都投不出弹——等于白送先手。
			// 让它们按原任务打完，返航时再走"失去母舰"的转场/备降流程。
			if aircraft.Status == "attack" || aircraft.Status == "attack_holding" {
				continue
			}
			// 母舰沉没不等于飞机当场坠毁：把空中算子转成"失去母舰"的回收状态，
			// 由下一回合的回收流程按真实战况结算；已经在舰上的算子随舰沉没一起消失。
			aircraft.Status = "recovery"
			aircraft.Launched = false
			aircraft.Returning = true
			continue
		}
		noteAircraftLossCause(state, id, LossCauseSunk)
		delete(state.Aircraft, id)
	}
	delete(state.Units, unit.ID)
	if !bdaFogEnabled(*state) {
		return []EngineEvent{{Type: "unit_destroyed", Audience: "all", Text: unit.Name + "沉没，舰上航空算子一并移除"}}
	}
	events := victimAndSpectatorEvents(*state, "unit_destroyed", unit.Faction, unit.Name+"沉没，舰上航空算子一并移除")
	enemy := OppositeFaction(unit.Faction)
	if hasDaytimeSurfaceWitness(*state, unit) {
		confirmEnemyShipLoss(state, enemy, unit.ID)
		if wreck != nil {
			if wreck.ObservedBy == nil {
				wreck.ObservedBy = map[string]bool{}
			}
			wreck.ObservedBy[enemy] = true
		}
		events = append(events, EngineEvent{Type: "unit_destroyed", Audience: enemy, Text: fmt.Sprintf("昼间近距目视确认敌舰%s（%s）当场沉没", unit.Name, unit.Type)})
	} else if hasExplosionAirWitness(*state, unit, cause) && probabilityRoll(&state.RNGState) < 75 {
		confirmEnemyShipLoss(state, enemy, unit.ID)
		if wreck != nil {
			if wreck.ObservedBy == nil {
				wreck.ObservedBy = map[string]bool{}
			}
			wreck.ObservedBy[enemy] = true
		}
		events = append(events, EngineEvent{Type: "unit_destroyed", Audience: enemy, Text: fmt.Sprintf("目击敌舰%s（%s）发生剧烈殉爆，确认当场沉没", unit.Name, unit.Type)})
	}
	return events
}

// flushDeferredSinks 把这一轮投弹期间攒下的沉没一次性结算掉（移除、记录、发事件）。
func flushDeferredSinks(state *State) []EngineEvent {
	if len(state.PendingSinks) == 0 {
		return nil
	}
	pending := state.PendingSinks
	state.PendingSinks = nil
	state.DeferredSink = false
	events := []EngineEvent{}
	for _, unit := range pending {
		if unit == nil || state.Units[unit.ID] == nil {
			continue
		}
		events = append(events, sinkUnit(state, unit)...)
	}
	return events
}

// sweepSunkUnits 把还留在 state.Units 里的 0 生命值舰船按沉没收尾。
// 正常路径 sinkUnit 会直接移除，但延迟沉没（PendingSinks）一旦中途没被 flush，
// 就会留下 Strength=0 的幽灵舰：舰船面板显示 0/1 还挂着"沉没"标记，编队人数、
// 重防空合计、舰船上限都还会把它算进去。每回合开回合前扫一遍清掉。
func sweepSunkUnits(state *State) []EngineEvent {
	if state.DeferredSink {
		state.DeferredSink = false
	}
	events := flushDeferredSinks(state)
	ids := make([]string, 0)
	for id, unit := range state.Units {
		if unit != nil && unit.Strength <= 0 && unit.MaxStrength > 0 {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	for _, id := range ids {
		if unit := state.Units[id]; unit != nil {
			events = append(events, sinkUnit(state, unit)...)
		}
	}
	return events
}

func damageStrength(state *State, unit *Unit, amount int) []EngineEvent {
	unit.Strength -= amount
	if unit.Strength <= 0 {
		return sinkUnit(state, unit)
	}
	return nil
}

func AdvanceShipConditions(state *State) []EngineEvent {
	events := []EngineEvent{}
	for _, id := range sortedUnitIDs(state.Units) {
		unit := state.Units[id]
		if unit == nil {
			continue
		}
		damage := EnsureDamage(unit)
		if len(damage.Flooding) > unit.Card.DamageControl {
			damage.Disabled = true
		}
		if damage.Fire == "small" {
			if damage.SmallFireTurns > 0 {
				damage.SmallFireTurns--
				damage.SmallFireHits = 0
			} else {
				damage.Fire = ""
				damage.SmallFireHits = 0
			}
		}
		if damage.DeckDamaged {
			if damage.DeckDamageTurns > 0 {
				damage.DeckDamageTurns--
			} else if roll := d10(state); roll <= unit.Card.DamageControl {
				damage.DeckDamaged = false
				events = append(events, EngineEvent{Type: "deck_repaired", Audience: unit.Faction, Text: fmt.Sprintf("%s的飞行甲板损伤已修复（%d ≤ %d）", unit.Name, roll, unit.Card.DamageControl)})
			} else {
				events = append(events, EngineEvent{Type: "deck_repair_failed", Audience: unit.Faction, Text: fmt.Sprintf("%s的飞行甲板损伤未修复（%d > %d）", unit.Name, roll, unit.Card.DamageControl)})
			}
		}
		// 漏油：每 3 回合掷一次 d10，≤ 当前损管值即修复，失败就再等 3 回合。
		if damage.OilLeak {
			if damage.OilLeakTurns > 0 {
				damage.OilLeakTurns--
			}
			if damage.OilLeakTurns <= 0 {
				if d10(state) <= unit.Card.DamageControl {
					damage.OilLeak = false
					damage.OilLeakTurns = 0
					events = append(events, EngineEvent{Type: "oil_leak_repaired", Audience: unit.Faction, Text: unit.Name + "的漏油已修复"})
				} else {
					damage.OilLeakTurns = 3
				}
			}
		}
		if damage.Tilt && probabilityRoll(&state.RNGState) < float64(unit.Card.DamageControl*5) {
			damage.Tilt = false
			events = append(events, EngineEvent{Type: "tilt_repaired", Audience: unit.Faction, Text: unit.Name + "的进水倾斜已修复"})
		}
		if damage.Fire != "burning" {
			continue
		}
		first, second := d10(state), d10(state)
		if first <= unit.Card.DamageControl && second <= unit.Card.DamageControl {
			damage.Fire = ""
			events = append(events, EngineEvent{Type: "fire_extinguished", Audience: unit.Faction, Text: fmt.Sprintf("%s扑灭大火（%d/%d ≤ %d）", unit.Name, first, second, unit.Card.DamageControl)})
		} else if first > unit.Card.DamageControl && second > unit.Card.DamageControl {
			events = append(events, victimAndSpectatorEvents(*state, "fire_out_of_control", unit.Faction, fmt.Sprintf("%s大火蔓延，生命值-1（%d/%d > %d）", unit.Name, first, second, unit.Card.DamageControl))...)
			events = append(events, damageStrength(state, unit, 1)...)
		}
	}
	return events
}

// severeDamage 抽一条严重伤害。表按命中来源和船只装备拼（见 severeDamageTable）。
func severeDamage(state *State, unit *Unit, cause HitCause) []EngineEvent {
	return severeDamageFrom(state, unit, cause, nil)
}

// severeDamageFrom 带攻击方抽表：炮弹有口径限制，鱼雷和火灾传 nil 不设限。
func severeDamageFrom(state *State, unit *Unit, cause HitCause, attacker *Unit) []EngineEvent {
	table := severeDamageTableFrom(cause, unit, attacker)
	result := table[nextUint64(&state.RNGState)%uint64(len(table))]
	return applySevereDamageResult(state, unit, result)
}

// severeDamageTable 按命中来源和船只装备拼出这次能抽到的严重伤害表。
// 全局表只放任何船都可能中的条目；雷达相关的两条都挂在"装备对海雷达"的额外表里，
// 否则没有雷达的驱逐舰会白掷到一条毫无效果的"火控雷达损坏"。
// 漏油只有鱼雷和炮弹命中才可能抽到——炸弹和火灾抽到"漏油"等于白给一条结果。
func severeDamageTable(cause HitCause, unit *Unit) []string {
	return severeDamageTableFrom(cause, unit, nil)
}

// severeDamageTableFrom 多带一个攻击方：小口径的炮弹打不穿大船的船体，
// 目标比攻击方高 2 档以上抽不到「弹药爆炸」，高 3 档以上连「船体损伤」也抽不到。
// 只有炮弹受这条限制，而且航母不经打、不吃这个豁免。严重进水只存在于鱼雷伤害池。
func severeDamageTableFrom(cause HitCause, unit *Unit, attacker *Unit) []string {
	table := []string{"small_fire", "burning", "flooding", "dc_down", "ammo_explosion"}
	if cause == HitTorpedo || cause == HitShell {
		table = append(table, "oil_leak")
	}
	if cause == HitTorpedo {
		table = append(table, "severe_flooding")
	}
	table = append(table, "hull_damage", "aa_loss")
	// 漏油的船到处是燃油：任何一次损伤判定都更容易点着，
	// 所以火灾条目各多一份（小型火灾、起火燃烧各 +1）。
	if unit.Damage != nil && unit.Damage.OilLeak {
		table = append(table, "small_fire", "burning")
	}
	if IsCarrier(unit) {
		table = append(table, "deck_damage", "deck_destroyed", "elevator_damage", "avgas_explosion", "tilt", "hangar_damage")
	}
	if unit.Card.AirRadar {
		table = append(table, "air_radar_damage")
	}
	hasFC := unit.Card.SurfaceRadar
	if unit.Card.FireControlRadar != nil {
		hasFC = *unit.Card.FireControlRadar
	}
	if hasFC {
		table = append(table, "fire_control_radar_damage")
	}
	if unit.Card.SurfaceRadar {
		table = append(table, "surface_radar_damage")
	}
	if unit.Card.MainGunCount > 0 {
		table = append(table, "main_gun_damage")
	}
	if unit.Card.TorpedoSalvos > 0 {
		table = append(table, "torpedo_disabled", "torpedo_explosion")
	}
	if unit.Type == "DD" {
		table = append(table, "sonar_damage")
	}
	// 航母没有装甲防护，不享受"小口径打不穿"的豁免：驱逐舰的炮弹照样能打穿
	// 航母的弹药库。这一条只保护有船体装甲的船。
	// 小船洗甲板上限：被豁免的条目替换为 "no_effect"（未击穿主装甲，保留分母不放大其余严重伤害概率）。
	//   - 高 2 档及以上（CA/CL/DD 打 BB、CL/DD 打 BC、DD 打 CA）：封弹药爆炸、起火燃烧、损管能力降低；
	//   - 高 3 档及以上（CL/DD 打 BB、DD 打 BC）：再封船体损伤、主炮毁坏（仅洗防空、雷达、零星小火等表层设施）。
	if cause == HitShell && attacker != nil && !IsCarrier(unit) {
		gap := shellDamageRank(unit.Type) - shellDamageRank(attacker.Type)
		if gap <= -2 {
			table = blankDamageResults(table, "ammo_explosion", "burning", "dc_down")
		}
		if gap <= -3 {
			table = blankDamageResults(table, "hull_damage", "main_gun_damage")
		}
	}
	return table
}

// blankDamageResults 把口径不够打穿的条目替换为 "no_effect"：
// 保留表长不缩小分母，避免小口径炮弹反而更容易抽中剩余严重伤害条目。
func blankDamageResults(table []string, block ...string) []string {
	out := make([]string, len(table))
	for i, entry := range table {
		blocked := false
		for _, target := range block {
			if entry == target {
				blocked = true
				break
			}
		}
		if blocked {
			out[i] = "no_effect"
		} else {
			out[i] = entry
		}
	}
	return out
}

// applySevereDamageResult 把一条严重伤害落到船上；抽表和落表拆开，方便逐条测试效果。
func applySevereDamageResult(state *State, unit *Unit, result string) []EngineEvent {
	if result == "no_effect" {
		return nil
	}
	damage := EnsureDamage(unit)
	events := victimAndSpectatorEvents(*state, "critical_damage", unit.Faction, fmt.Sprintf("%s严重伤害判定：%s", unit.Name, damageName(result)))
	switch result {
	case "small_fire":
		addFire(unit, "small")
	case "burning":
		addFire(unit, "burning")
	case "flooding":
		damage.Flooding = append(damage.Flooding, 2)
	case "dc_down":
		if unit.Card.DamageControl > 0 {
			unit.Card.DamageControl--
		}
	case "ammo_explosion", "avgas_explosion", "torpedo_explosion":
		addFire(unit, "small")
		if unit.Strength <= 1 {
			if state.PendingSinkCause == nil {
				state.PendingSinkCause = map[string]string{}
			}
			state.PendingSinkCause[unit.ID] = result
		}
		events = append(events, damageStrength(state, unit, 1)...)
	case "oil_leak":
		damage.OilLeak = true
		if damage.OilLeakTurns <= 0 {
			damage.OilLeakTurns = 3
		}
	case "severe_flooding":
		events = append(events, damageStrength(state, unit, unit.Strength)...)
	case "hull_damage":
		events = append(events, damageStrength(state, unit, 1)...)
	case "aa_loss":
		unit.Card.HeavyAA = reduceAA(unit.Card.HeavyAA)
		unit.Card.LightAA = reduceAA(unit.Card.LightAA)
	case "fire_control_radar_damage":
		damage.FireControlRadarDisabled = true
	case "surface_radar_damage":
		damage.SurfaceRadarDisabled = true
	case "air_radar_damage":
		damage.AirRadarDisabled = true
	case "deck_damage":
		damageFlightDeck(unit)
	case "deck_destroyed":
		destroyFlightDeck(unit)
	case "elevator_damage":
		if unit.Deck != nil && damage.ElevatorDamage < len(unit.Deck.Elevators) {
			damage.ElevatorDamage++
		}
	case "tilt":
		events = append(events, applyTilt(state, unit)...)
	case "hangar_damage":
		ids := []string{}
		for id, aircraft := range state.Aircraft {
			if aircraft.CarrierID == unit.ID && (aircraft.Status == "hangar" || aircraft.Status == "service") {
				ids = append(ids, id)
			}
		}
		sort.Strings(ids)
		for index := 0; index < 2 && len(ids) > 0; index++ {
			selected := nextUint64(&state.RNGState) % uint64(len(ids))
			noteAircraftLossCause(state, ids[selected], LossCauseSunk)
			delete(state.Aircraft, ids[selected])
			unit.Card.Aircraft--
			ids = append(ids[:selected], ids[selected+1:]...)
		}
	case "main_gun_damage":
		if unit.Card.MainGunCount > 0 {
			before := unit.Card.MainGunCount
			unit.Card.MainGunCount--
			damage.MainGunLoss++
			// 按剩余炮塔比例削减炮击值：这样 JSON 里显式写的 gunnery 也不会被折算公式覆盖，
			// 拆掉一座炮塔就按 "剩下的炮塔/原来的炮塔" 等比掉。
			unit.Card.Gunnery = int(math.Round(float64(unit.Card.Gunnery) * float64(unit.Card.MainGunCount) / float64(before)))
		}
	case "torpedo_disabled":
		damage.TorpedoDisabled = true
	case "sonar_damage":
		damage.SonarDisabled = true
	}
	return events
}

func damageName(id string) string {
	names := map[string]string{
		"small_fire": "小型火灾", "burning": "起火燃烧", "flooding": "进水", "dc_down": "损管能力降低", "ammo_explosion": "弹药爆炸", "oil_leak": "漏油", "severe_flooding": "严重进水", "hull_damage": "船体损伤", "aa_loss": "防空炮组伤亡", "fire_control_radar_damage": "火控雷达损坏", "surface_radar_damage": "对海搜索雷达损坏", "air_radar_damage": "对空雷达损坏", "deck_damage": "飞行甲板损伤", "deck_destroyed": "飞行甲板摧毁", "elevator_damage": "升降机损坏", "avgas_explosion": "航空燃油爆炸", "tilt": "进水倾斜", "hangar_damage": "机库损伤", "main_gun_damage": "主炮毁坏", "torpedo_disabled": "鱼雷发射器毁坏", "torpedo_explosion": "鱼雷爆炸", "sonar_damage": "声呐损坏",
	}
	return names[id]
}

// dctValue 返回本次命中结算时使用的损管值。
// 被空袭时如果来袭机群已被提前发现（雷达/预警），本次空袭的所有 DCT 临时 +1（规则书 408 行）。
func dctValue(state *State, target *Unit, warned bool) int {
	value := target.Card.DamageControl
	if warned && state != nil {
		value++
	}
	return value
}

func readyDeckAircraft(state State, carrierID string) (deck []*AirUnit) {
	for _, id := range sortedAirUnitIDs(state) {
		aircraft := state.Aircraft[id]
		if aircraft == nil || aircraft.CarrierID != carrierID || !aircraft.Armed {
			continue
		}
		switch {
		case aircraft.Status == "service" && aircraft.DeckService:
			deck = append(deck, aircraft)
		case aircraft.Status == "deck", aircraft.Status == "ready":
			deck = append(deck, aircraft)
		}
	}
	return deck
}

// destroyAircraftGroup 随机摧毁一组飞机里的至多 count 个算子。
func destroyAircraftGroup(state *State, carrier *Unit, group []*AirUnit, count int) []string {
	names := []string{}
	remaining := append([]*AirUnit{}, group...)
	for index := 0; index < count && len(remaining) > 0; index++ {
		pick := int(nextUint64(&state.RNGState) % uint64(len(remaining)))
		victim := remaining[pick]
		names = append(names, victim.Model)
		carrier.Card.Aircraft--
		noteAircraftLossCause(state, victim.ID, LossCauseSunk)
		delete(state.Aircraft, victim.ID)
		remaining = append(remaining[:pick], remaining[pick+1:]...)
	}
	return names
}

// hangarExplosionTable 是弹药穿入挂有实弹的机库后，二次爆炸 DCT 失败时使用的小表。
var hangarExplosionTable = []string{"avgas_explosion", "ammo_explosion", "small_fire"}

// hangarDCTTier 是机库爆炸 DCT 的骰法：美军舰队航母投 2 次通过 1 次即可（2 骰优势），
// 装甲航母投 2 次必须全部通过（2 骰劣势，覆盖舰种规则），其余都只投 1 次。
// 每次都是 d10 对损管值；日军航母不按阵营加劣势，各舰的差别只来自损管值。
func hangarDCTTier(state *State, unit *Unit) DiceTier {
	if unit.Card.ArmoredCarrier {
		return DiceTier2Disadvantage
	}
	switch doctrineOf(*state, unit.Faction) {
	case DoctrineUS, "usa":
		if upperType(unit.Type) == "CV" {
			return DiceTier2Advantage
		}
	}
	return DiceTierNormal
}

func hangarDCTRoll(state *State, unit *Unit) int {
	return rollD10Tier(state, hangarDCTTier(state, unit))
}

func carriesExplosiveOrdnance(aircraft *AirUnit) bool {
	switch aircraft.Loadout.Weapon() {
	case WeaponBomb, WeaponTorpedo, WeaponDepthCharge:
		return true
	}
	return false
}

func hangarPenetrationChance(target *Unit, deck []*AirUnit) float64 {
	chance := 25.0
	if target.Card.ArmoredCarrier {
		chance = 5
	}
	for _, aircraft := range deck {
		if carriesExplosiveOrdnance(aircraft) {
			return chance * 1.5
		}
	}
	return chance
}

func carrierHangarAircraft(state *State, carrierID string) []*AirUnit {
	group := []*AirUnit{}
	for _, id := range sortedAirUnitIDs(*state) {
		aircraft := state.Aircraft[id]
		if aircraft == nil || aircraft.CarrierID != carrierID || aircraft.DeckService {
			continue
		}
		if aircraft.Status == "hangar" || aircraft.Status == "service" {
			group = append(group, aircraft)
		}
	}
	return group
}

// carrierDeckHitEffect 在本次命中摇出甲板损伤后，结算甲板飞机和弹药穿入机库的效果。
func carrierDeckHitEffect(state *State, target *Unit, cause HitCause, warned, deckDamaged bool) []EngineEvent {
	if !deckDamaged {
		return nil
	}
	events := []EngineEvent{}
	deck := readyDeckAircraft(*state, target.ID)
	penetrationChance := hangarPenetrationChance(target, deck)
	ordnance := "炸弹"
	if cause == HitShell {
		ordnance = "炮弹"
	}
	if names := destroyAircraftGroup(state, target, deck, 2); len(names) > 0 {
		events = append(events, EngineEvent{Type: "deck_aircraft_lost", Audience: target.Faction, Text: fmt.Sprintf("%s命中%s飞行甲板，摧毁整装待发的%s共%d个算子", ordnance, target.Name, strings.Join(names, "、"), len(names))})
	}
	if probabilityRoll(&state.RNGState) >= penetrationChance {
		return events
	}
	events = append(events, EngineEvent{Type: "hangar_penetrated", Audience: target.Faction, Text: fmt.Sprintf("%s击穿%s的飞行甲板并进入机库", ordnance, target.Name)})
	hangar := carrierHangarAircraft(state, target.ID)
	if len(hangar) == 0 {
		return events
	}
	armedHangar := false
	for _, aircraft := range hangar {
		if carriesExplosiveOrdnance(aircraft) {
			armedHangar = true
			break
		}
	}
	losses := 2 + int(nextUint64(&state.RNGState)%3)
	if names := destroyAircraftGroup(state, target, hangar, losses); len(names) > 0 {
		events = append(events, EngineEvent{Type: "hangar_aircraft_lost", Audience: target.Faction, Text: fmt.Sprintf("%s在%s机库内爆炸，摧毁%s共%d个算子", ordnance, target.Name, strings.Join(names, "、"), len(names))})
	}
	if !armedHangar {
		return events
	}
	addFire(target, "small")
	if hangarDCTRoll(state, target) > dctValue(state, target, warned) {
		result := hangarExplosionTable[nextUint64(&state.RNGState)%uint64(len(hangarExplosionTable))]
		events = append(events, applySevereDamageResult(state, target, result)...)
	}
	return events
}

// shellDamageRank 把舰种映射到"装甲档次"，数字越小越扛揍：
// 1 = BB、2 = BC、3 = CA / CV（航母和重巡同级）、4 = CL / CVL（轻母和轻巡同级）、
// 5 = DD、6 = CVE / TRS（护航航母和运输船同级，垫底）。
func shellDamageRank(unitType string) int {
	switch unitType {
	case "BB":
		return 1
	case "BC":
		return 2
	case "CA", "CV":
		return 3
	case "CL", "CVL":
		return 4
	case "CVE", "TRS":
		return 6
	default:
		return 5
	}
}

// shellDamageChance 是这一发炮弹命中时直接打掉 1 点生命值的概率（%），只看双方装甲档次差：
// 目标高 2 档及以上 0%、高 1 档 2%、同档 4%、低 1 档 8%、低 2 档 16%、低 3 档 32%、低 4 档及以上 64%。
func shellDamageChance(attacker, target *Unit) float64 {
	diff := 0
	if attacker != nil {
		diff = shellDamageRank(target.Type) - shellDamageRank(attacker.Type)
	}
	switch {
	case diff <= -2:
		return 0
	case diff == -1:
		return 2
	case diff == 0:
		return 4
	case diff == 1:
		return 8
	case diff == 2:
		return 16
	case diff == 3:
		return 32
	default:
		return 64
	}
}

// shellCaliberResolutions 按主炮口径（英寸）÷ 5 计算一次炮弹命中的伤害池结算次数：
// 例如 16 英寸 = 3.2（3 次 + 20% 概率额外 1 次），5 英寸 = 1.0（固定 1 次）。
func shellCaliberResolutions(state *State, attacker *Unit) int {
	caliber := 5.0
	if attacker != nil && attacker.Card.MainGunCaliber > 0 {
		caliber = attacker.Card.MainGunCaliber
	}
	return rollFractionalCount(state, caliber/5.0)
}

// applyTransportCargoLoss 是载货舰船每次被命中的固定效果，不属于严重伤害表或 DCT：
// 固定损失当前货物的一半。带货的驱逐舰和运输船一样算。
// 剩余货物按 int 截断（整数除法），和防空开火次数的取法一致：1 点货被命中一次就打光，奇数货多损失半点。
func applyTransportCargoLoss(target *Unit) []EngineEvent {
	return applyTransportCargoLossWithState(nil, target)
}

func applyTransportCargoLossWithState(state *State, target *Unit) []EngineEvent {
	if target == nil || target.Card.Cargo <= 0 {
		return nil
	}
	before := target.Card.Cargo
	target.Card.Cargo /= 2
	text := fmt.Sprintf("%s被命中，物资损失%d（%d→%d）", target.Name, before-target.Card.Cargo, before, target.Card.Cargo)
	if state != nil {
		return victimAndSpectatorEvents(*state, "cargo_loss", target.Faction, text)
	}
	return []EngineEvent{{Type: "cargo_loss", Audience: "all", Text: text}}
}

func hitAttacker(state *State, hit Hit) *Unit {
	if attacker := state.Units[hit.AttackerID]; attacker != nil {
		return attacker
	}
	if hit.AttackerType != "" {
		return &Unit{
			ID:   hit.AttackerID,
			Type: hit.AttackerType,
			Card: ShipCard{MainGunCaliber: hit.AttackerCaliber},
		}
	}
	return nil
}

// CaliberUnknownKey 是口径无法追溯（攻击方已不在场上且事件未带口径）时统计表使用的键。
const CaliberUnknownKey = "unknown"

// CaliberKey 把口径（英寸）格式化成统计表的键：整数不带小数点，其余取最短精确表示（14、5.5）。
func CaliberKey(caliber float64) string {
	return strconv.FormatFloat(caliber, 'f', -1, 64)
}

// recordShellCaliber 把一次炮弹命中记到目标按口径拆分的统计表里；口径取攻击方主炮，岸炮取事件自带的口径。
func recordShellCaliber(target *Unit, attacker *Unit) {
	key := CaliberUnknownKey
	if attacker != nil && attacker.Card.MainGunCaliber > 0 {
		key = CaliberKey(attacker.Card.MainGunCaliber)
	}
	if target.ShellHitsByCaliber == nil {
		target.ShellHitsByCaliber = map[string]int{}
	}
	target.ShellHitsByCaliber[key]++
}

// applyGunOrBombHit 结算炮弹和炸弹命中：两者共用防空、甲板、机库穿透与 DCT 流程。
// roundAA 把防空值规整到 2 位小数：支持小数防空结算（仅货物保持整数），同时避免浮点尾数毛刺。
func roundAA(value float64) float64 {
	if value <= 0 {
		return 0
	}
	return math.Round(value*100) / 100
}

// reduceAA 是防空值被打掉 10% 之后的取值：乘 0.9 并保留小数。
func reduceAA(value float64) float64 {
	return roundAA(value * 0.9)
}

func applyGunOrBombHit(state *State, hit Hit) []EngineEvent {
	target := state.Units[hit.TargetID]
	if target == nil {
		return nil
	}
	switch hit.Cause {
	case HitBomb:
		target.BombHits++
	case HitShell:
		target.ShellHits++
		recordShellCaliber(target, hitAttacker(state, hit))
	}
	events := applyTransportCargoLossWithState(state, target)
	target.Card.HeavyAA = reduceAA(target.Card.HeavyAA)
	target.Card.LightAA = reduceAA(target.Card.LightAA)
	deckDamaged := false
	if IsCarrier(target) {
		deckDamaged = probabilityRoll(&state.RNGState) < deckDamageChance(target)
		if deckDamaged {
			damageFlightDeck(target)
		}
		if !target.Card.ArmoredCarrier {
			destroyChance := rulesFor(*state, target.Faction).DeckDestroyChance
			if probabilityRoll(&state.RNGState) < destroyChance {
				destroyFlightDeck(target)
			}
		}
	}
	if hit.Cause == HitShell {
		attacker := hitAttacker(state, hit)
		// 炮弹命中时只摇一次直伤（按双方装甲档次差 0/2/4/8/16/32/64%）。
		if chance := shellDamageChance(attacker, target); chance > 0 &&
			probabilityRoll(&state.RNGState) < chance {
			events = append(events, damageStrength(state, target, 1)...)
		}
		if state.Units[target.ID] == nil {
			return events
		}
		// 之后按主炮口径 ÷ 5 进行多次 DCT 严重伤害池结算。
		resolutions := shellCaliberResolutions(state, attacker)
		for i := 0; i < resolutions; i++ {
			if state.Units[target.ID] == nil {
				break
			}
			if d10(state) > dctValue(state, target, hit.Warned) {
				events = append(events, severeDamageFrom(state, target, hit.Cause, attacker)...)
			}
		}
		if state.Units[target.ID] != nil {
			events = append(events, carrierDeckHitEffect(state, target, hit.Cause, hit.Warned, deckDamaged)...)
		}
		return events
	}
	if d10(state) > dctValue(state, target, hit.Warned) {
		events = append(events, severeDamageFrom(state, target, hit.Cause, hitAttacker(state, hit))...)
	}
	if IsCarrier(target) && state.Units[target.ID] != nil {
		events = append(events, carrierDeckHitEffect(state, target, hit.Cause, hit.Warned, deckDamaged)...)
	}
	return events
}

// deckDamageChance 返回一次炮弹或炸弹命中损坏飞行甲板的概率（%）。
func deckDamageChance(target *Unit) float64 {
	if target.Card.ArmoredCarrier {
		return 25
	}
	return 75
}

// applyTilt 施加倾斜。已经处在倾斜状态（还没修好）又中一次时，不再重复记倾斜：
// 这次判定转为"多一层进水 + 生命值 -1"（规则书 435 行）。
func applyTilt(state *State, unit *Unit) []EngineEvent {
	damage := EnsureDamage(unit)
	if damage.Tilt {
		damage.Flooding = append(damage.Flooding, 2)
		return damageStrength(state, unit, 1)
	}
	damage.Tilt = true
	return nil
}

func applyTorpedoHit(state *State, hit Hit) []EngineEvent {
	target := state.Units[hit.TargetID]
	if target == nil {
		return nil
	}
	target.TorpedoHits++
	events := applyTransportCargoLossWithState(state, target)
	events = append(events, damageStrength(state, target, 1)...)
	if target.Strength <= 0 {
		return events
	}
	if d10(state) > dctValue(state, target, hit.Warned) {
		events = append(events, applyTilt(state, target)...)
	}
	if target.Strength <= 0 || state.Units[target.ID] == nil {
		return events
	}
	if d10(state) > dctValue(state, target, hit.Warned) {
		damage := EnsureDamage(target)
		damage.Flooding = append(damage.Flooding, 2)
	}
	// 先掷 50% 严重伤害判定，再掷损管判定；不能依赖 && 的短路求值，否则两次判定共用一次 RNG，
	// 固定随机种子的回归测试也就失去可复现性。
	if probabilityRoll(&state.RNGState) < 50 {
		if d10(state) > dctValue(state, target, hit.Warned) {
			events = append(events, severeDamage(state, target, HitTorpedo)...)
		}
	}
	return events
}

// ResolveTurnEndFlooding 在回合结束时移除已到期的进水层（规则书 6.5：进水在下一回合结束时修复）。
func ResolveTurnEndFlooding(state *State) {
	if state == nil {
		return
	}
	for _, id := range sortedUnitIDs(state.Units) {
		unit := state.Units[id]
		if unit == nil || unit.Damage == nil || len(unit.Damage.Flooding) == 0 {
			continue
		}
		remaining := make([]int, 0, len(unit.Damage.Flooding))
		for _, timer := range unit.Damage.Flooding {
			timer--
			if timer > 0 {
				remaining = append(remaining, timer)
			}
		}
		unit.Damage.Flooding = remaining
	}
}

func applyHits(state *State, hits []Hit) []EngineEvent {
	events := []EngineEvent{}
	for _, hit := range hits {
		if hit.Cause == HitTorpedo {
			events = append(events, applyTorpedoHit(state, hit)...)
			continue
		}
		events = append(events, applyGunOrBombHit(state, hit)...)
	}
	return events
}
