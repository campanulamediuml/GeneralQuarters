package game

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// —— 空战与防空误报（Phase 2）——
//
// 每次空战/防空/对地空袭结算后，双方对己方飞机的损失 100% 准确，但对敌方飞机损失
// 只能得到飞行员或防空炮手的击落报告：每次交战摇一个阵营系数
// （美军 1–2，日军 2–15）乘在击落数上，退出战斗的敌机有一半被当成击落，另外按参战规模追加一层虚报。
// 报告数累计记入 State.AirClaims 并计入对局中 VP；真实敌机损失只在观战与终局结算揭晓。
// 对舰空袭同样按系数夸大命中数，没被命中的舰也可能被报"命中"，并给被声称命中的舰
// 追加虚构战果（火灾、弹药库爆炸、倾斜、沉没）；这些声称挂在观测方对该舰队的情报上，
// 被侦察机或水面目视连续观测时逐回合核实（见 verifyShipClaims）。

func claimedAirLossText(claimed int) string {
	return fmt.Sprintf("击落%d", claimed)
}

// 声称击落的主语必须是"我方"：ClaimedDefenderLosses 是攻击方声称击落防守方 CAP，
// ClaimedAttackerLosses 是防守方（CAP/防空）声称击落来袭攻击机。
// 之前摘要把它写成"CAP声称击落X"/"攻击方声称击落X"，读起来恰好成了对方的战果。
func claimedByAttackerText(claimed int) string {
	return fmt.Sprintf("我方击落CAP %d", claimed)
}

func claimedByDefenderText(claimed int, hasCAP bool) string {
	if hasCAP {
		return fmt.Sprintf("我方CAP击落来袭 %d", claimed)
	}
	return fmt.Sprintf("我方防空击落来袭 %d", claimed)
}

// claimMultiplier 为一次交战摇出战果宣称系数：均匀取 [ClaimKillMin, ClaimKillMax]，保留两位小数。
func claimMultiplier(state *State, rules FactionRules) float64 {
	lo, hi := rules.ClaimKillMin, rules.ClaimKillMax
	if lo <= 0 {
		lo = 1
	}
	if hi < lo {
		hi = lo
	}
	if state == nil {
		return hi
	}
	return math.Floor((lo+float64(nextUint64(claimRNG(state))%1_000_001)/1_000_000*(hi-lo))*100) / 100
}

// claimRNG 返回战果宣称专用随机流；老存档没有这条流时从当前真实流派生一次（不消耗真实流）。
func claimRNG(state *State) *uint64 {
	if state.ClaimRNGState == 0 {
		state.ClaimRNGState = claimStreamSeed(state.RNGState ^ 0x51ed270b)
	}
	return &state.ClaimRNGState
}

// rollClaimedAirLosses 生成一次空战里观测方声称击落的敌机算子数。
//
// 基数是真实击落加上一半的"退出战斗"（飞行员分不清击落和拉烟脱离），乘本次交战的阵营系数；
// 再加一层只看交战规模的虚报（claimedAirPadding），打不下来也照报。
// 空战击落在对局内没有核实机会，所以声称只受常识约束：不能超过实际参战敌机数的 5 倍。
func rollClaimedAirLosses(state *State, faction string, actualDestroyed, actualDisabled, opposingTotal int, engaged bool) int {
	if state == nil || !engaged || opposingTotal <= 0 {
		return 0
	}
	rules := rulesFor(*state, faction)
	claimed := 0
	if base := float64(actualDestroyed) + float64(actualDisabled)/2; base > 0 {
		claimed = int(math.Round(base * claimMultiplier(state, rules)))
	}
	claimed += claimedAirPadding(state, rules, opposingTotal)
	if limit := opposingTotal * 5; claimed > limit {
		claimed = limit
	}
	return claimed
}

// claimedAirPadding 是与真实战果无关的虚报架数：期望为参战敌机数 × ClaimKillFloor，小数部分按概率进位，
// 所以单机接敌多半什么都不报，大机群交战一定报出一串击落。
func claimedAirPadding(state *State, rules FactionRules, opposingTotal int) int {
	if rules.ClaimKillFloor <= 0 || opposingTotal <= 0 {
		return 0
	}
	expected := float64(opposingTotal) * rules.ClaimKillFloor
	padding := int(expected)
	if frac := expected - float64(padding); frac > 0 && float64(nextUint64(claimRNG(state))%1_000_001)/1_000_000 < frac {
		padding++
	}
	return padding
}

// shipClaimTagPool 是虚构战果的条目（也是战报里的书写顺序）：被声称命中的敌舰按舰种权重追加其中一条。
var shipClaimTagPool = []string{"sunk", "small_fire", "burning", "ammo_explosion", "tilt", "deck_destroyed"}

var shipClaimTagNames = map[string]string{
	"small_fire":     "小型火灾",
	"burning":        "起火燃烧",
	"ammo_explosion": "弹药库爆炸",
	"tilt":           "进水倾斜",
	"deck_destroyed": "甲板摧毁",
}

// shipClaimProfile 是一种舰被报战果的倾向：bias 是"被声称命中的舰追加一条虚构战果"的概率倍率，
// pool 是追加哪一条的权重。击沉的权重按空袭目标选择的权重（strikeShipWeight）排序：
// 飞行员冲着航母去，回来也多半报"击沉敌航母"；战列舰次之，巡洋舰、驱逐舰的战果多是火灾和倾斜。
type shipClaimProfile struct {
	bias float64
	pool map[string]int
}

func shipClaimProfileFor(shipType string) shipClaimProfile {
	switch upperType(shipType) {
	case "CV", "CVL", "CVE":
		return shipClaimProfile{bias: 2, pool: map[string]int{"sunk": 120, "burning": 22, "ammo_explosion": 8, "deck_destroyed": 30, "tilt": 12, "small_fire": 10}}
	case "BB", "BC":
		return shipClaimProfile{bias: 1.5, pool: map[string]int{"sunk": 50, "burning": 22, "ammo_explosion": 14, "tilt": 22, "small_fire": 17}}
	case "CA":
		return shipClaimProfile{bias: 1.2, pool: map[string]int{"sunk": 43, "burning": 18, "ammo_explosion": 10, "tilt": 27, "small_fire": 25}}
	case "CL":
		return shipClaimProfile{bias: 1, pool: map[string]int{"sunk": 33, "burning": 15, "ammo_explosion": 8, "tilt": 28, "small_fire": 25}}
	}
	return shipClaimProfile{bias: 0.8, pool: map[string]int{"sunk": 30, "burning": 12, "ammo_explosion": 8, "tilt": 30, "small_fire": 20}}
}

// shipClaimSunkShare 是一种舰被追加虚构战果时抽到「击沉」的比例（0–1）。
func shipClaimSunkShare(shipType string) float64 {
	profile := shipClaimProfileFor(shipType)
	total := 0
	for _, tag := range shipClaimTagPool {
		total += profile.pool[tag]
	}
	return float64(profile.pool["sunk"]) / float64(total)
}

// rollShipClaimTag 按权重抽一条虚构战果。
func rollShipClaimTag(state *State, profile shipClaimProfile) string {
	total := 0
	for _, tag := range shipClaimTagPool {
		total += profile.pool[tag]
	}
	roll := int(nextUint64(claimRNG(state)) % uint64(total))
	for _, tag := range shipClaimTagPool {
		roll -= profile.pool[tag]
		if roll < 0 {
			return tag
		}
	}
	return "sunk"
}

// realShipClaimTags 取这艘敌舰此刻肉眼可见的真实战果：被打中后真的起了火、歪了，飞行员会一并报上去。
func realShipClaimTags(unit *Unit) []string {
	if unit == nil || unit.Damage == nil {
		return nil
	}
	tags := []string{}
	switch unit.Damage.Fire {
	case "burning":
		tags = append(tags, "burning")
	case "small":
		tags = append(tags, "small_fire")
	}
	if unit.Damage.Tilt {
		tags = append(tags, "tilt")
	}
	return tags
}

func addShipClaimTag(claim *ShipClaimState, tag string) bool {
	for _, existing := range claim.Tags {
		if existing == tag {
			return false
		}
	}
	claim.Tags = append(claim.Tags, tag)
	return true
}

// applyStrikeShipClaims 生成攻击方对这次对舰空袭的战果宣称，并写进观测方对该舰队的情报：
//
//   - 空袭结算本身走真实数据：真的沉了就一定被报沉，真的命中就按命中数乘本次空袭的阵营系数；
//   - 没被命中的舰，按 ClaimMissHitChance 被报"命中一发"再乘系数；
//   - 每艘被声称命中的舰，按 ClaimFakeDamageChance 追加一条虚构战果；
//   - 已经被报沉的舰不会再报一次（同一艘船只能沉一回），但它在真实结算里仍然浮着，
//     下一波照常能被瞄准、命中、真沉。
//
// 声称命中数不设上限：夸大到超过投弹数本身也是战果迷雾的一部分。
func applyStrikeShipClaims(state *State, report *AirCombatReport, fleetID string, ships []Unit) {
	if state == nil || report == nil || len(ships) == 0 || report.AttackerFaction == "" {
		return
	}
	rules := rulesFor(*state, report.AttackerFaction)
	multiplier := claimMultiplier(state, rules)
	if state.Contacts == nil {
		state.Contacts = map[string]map[string]*FleetContact{}
	}
	if state.Contacts[report.AttackerFaction] == nil {
		state.Contacts[report.AttackerFaction] = map[string]*FleetContact{}
	}
	contact := state.Contacts[report.AttackerFaction][fleetID]
	if contact == nil {
		contact = &FleetContact{FleetID: fleetID, Faction: report.DefenderFaction, Level: 1, Coord: ships[0].Coord, DisplayCoord: ships[0].Coord, Count: len(ships)}
		assignPublicFleetContactID(state, report.AttackerFaction, contact)
		state.Contacts[report.AttackerFaction][fleetID] = contact
	}
	if contact.ShipClaims == nil {
		contact.ShipClaims = map[string]*ShipClaimState{}
	}
	hitsByShip := map[string]int{}
	for _, allocation := range report.TargetAllocations {
		hitsByShip[allocation.ShipID] += allocation.Hits
	}
	if report.ClaimedSunkTypes == nil {
		report.ClaimedSunkTypes = map[string]int{}
	}
	total := 0
	report.ClaimedTargetAllocations = nil
	for _, ship := range ships {
		existing := contact.ShipClaims[ship.ID]
		if existing == nil && state.ClaimedSinks[report.AttackerFaction][ship.ID] != nil {
			// 档案里已经报沉过（接触可能丢过又重建）：同一艘船不重复报沉。
			existing = &ShipClaimState{Sunk: true}
		}
		if existing != nil && existing.Sunk {
			continue
		}
		claim := existing
		if claim == nil {
			claim = &ShipClaimState{}
		}
		realHits := hitsByShip[ship.ID]
		claimedHits := 0
		afloat := false
		if unit := state.Units[ship.ID]; unit != nil && unit.Strength > 0 {
			afloat = true
			if realHits > 0 {
				claimedHits = int(math.Round(float64(realHits) * multiplier))
			} else if probabilityRoll(claimRNG(state)) < rules.ClaimMissHitChance {
				claimedHits = int(math.Round(multiplier))
			}
			if claimedHits < 1 && (realHits > 0 || claimedHits > 0) {
				claimedHits = 1
			}
		} else {
			// 真沉了：一定被报沉。命中数仍按真实命中乘系数。
			claim.Sunk = true
			registerSunkClaim(state, report.AttackerFaction, ship)
			report.ClaimedSunk++
			report.ClaimedSunkTypes[ship.Type]++
			if realHits > 0 {
				claimedHits = int(math.Round(float64(realHits) * multiplier))
				if claimedHits < 1 {
					claimedHits = 1
				}
			}
		}
		if realHits > 0 {
			for _, tag := range realShipClaimTags(state.Units[ship.ID]) {
				if addShipClaimTag(claim, tag) {
					if report.ClaimedTagCounts == nil {
						report.ClaimedTagCounts = map[string]int{}
					}
					report.ClaimedTagCounts[tag]++
				}
			}
		}
		if afloat && claimedHits > 0 {
			profile := shipClaimProfileFor(ship.Type)
			if chance := math.Min(100, rules.ClaimFakeDamageChance*profile.bias); probabilityRoll(claimRNG(state)) < chance {
				tag := rollShipClaimTag(state, profile)
				if tag == "sunk" {
					claim.Sunk = true
					registerSunkClaim(state, report.AttackerFaction, ship)
					report.ClaimedSunk++
					report.ClaimedSunkTypes[ship.Type]++
				} else if addShipClaimTag(claim, tag) {
					if tag == "deck_destroyed" {
						claim.Crippled = true
						registerCrippledClaim(state, report.AttackerFaction, ship)
					}
					if report.ClaimedTagCounts == nil {
						report.ClaimedTagCounts = map[string]int{}
					}
					report.ClaimedTagCounts[tag]++
				}
			}
		}
		if claim.Sunk || claim.Crippled || len(claim.Tags) > 0 || claim.Hits+claimedHits > 0 {
			claim.Hits += claimedHits
			// 新的战果报告重新开始核实：上一轮没核完的声称跟着这一轮一起等侦察。
			claim.ObservedTurns = 0
			claim.Turn = state.Turn
			contact.ShipClaims[ship.ID] = claim
		}
		if claimedHits > 0 {
			allocation := StrikeAllocation{ShipID: ship.ID, ShipName: ship.Name, Hits: claimedHits}
			for _, actual := range report.TargetAllocations {
				if actual.ShipID == ship.ID {
					allocation.Attacker = actual.Attacker
					allocation.Model = actual.Model
					allocation.Attempts = actual.Attempts
					break
				}
			}
			if allocation.Attacker == "" && len(report.Bombers) > 0 {
				allocation.Attacker = report.Bombers[0].Attacker
				allocation.Model = report.Bombers[0].Model
			}
			report.ClaimedTargetAllocations = append(report.ClaimedTargetAllocations, allocation)
		}
		total += claimedHits
	}
	wave := applyJapaneseWaveShipClaims(state, report.AttackerFaction, fleetID, ships, report.AttackerCount, report.ClaimedSunkTypes)
	report.ClaimedSunk += wave.Sunk
	for shipType, count := range wave.SunkTypes {
		report.ClaimedSunkTypes[shipType] += count
	}
	report.ClaimedStrikeHits = total
}

// rollClaimedHits 生成对地空袭的目击命中估测：真实命中乘本次空袭的阵营系数。
func rollClaimedHits(state *State, faction string, actualHits int) int {
	if state == nil || actualHits <= 0 {
		return 0
	}
	return int(math.Round(float64(actualHits) * claimMultiplier(state, rulesFor(*state, faction))))
}

// applyShipClaimsToUnits 把观测方对这支舰队的声称战果叠到投影上：
// 被声称击沉的舰不出现在编队里，声称的火灾／倾斜画在对应敌舰上，直到侦察核实。
func applyShipClaimsToUnits(state State, contact *FleetContact, units []Unit) []Unit {
	if !bdaFogEnabled(state) || contact == nil || len(contact.ShipClaims) == 0 || len(units) == 0 {
		return units
	}
	out := make([]Unit, 0, len(units))
	for _, unit := range units {
		claim := contact.ShipClaims[unit.ID]
		if claim == nil {
			out = append(out, unit)
			continue
		}
		if claim.Sunk {
			continue
		}
		if len(claim.Tags) > 0 {
			// Unit 是值拷贝，但 Damage 是指针：必须深拷贝一份再画声称，
			// 否则飞行员的虚报会写进真实舰船的 Fire/Tilt，真的起火、真的进水、真的沉。
			damage := &ShipDamage{}
			if unit.Damage != nil {
				*damage = *unit.Damage
				damage.Flooding = append([]int(nil), unit.Damage.Flooding...)
			}
			for _, tag := range claim.Tags {
				switch tag {
				case "burning":
					damage.Fire = "burning"
				case "small_fire":
					if damage.Fire == "" {
						damage.Fire = "small"
					}
				case "tilt":
					damage.Tilt = true
				case "deck_destroyed":
					damage.DeckDestroyed = true
				}
			}
			unit.Damage = damage
			unit.ClaimedTags = append([]string{}, claim.Tags...)
			if unit.ObservedDamage == "" || unit.ObservedDamage == "intact" {
				unit.ObservedDamage = "light"
			}
		}
		unit.ClaimedHits = claim.Hits
		out = append(out, unit)
	}
	return out
}

// verifyShipClaims 在观测方对敌方舰队完成一次真实观测（侦察跟踪、水面目视）时逐舰核实声称：
// 每被连续观测一个回合掷一次，成功率 =（基础值 + 每回合增量 × 已观测回合数）× 观测机组熟练度 × 天气天色，
// 所以不是固定几回合必过；成功后该舰的声称清除、
// 投影切回真实战损。声称击沉的舰如果真的不在了，顺带确认击沉；还浮着就重新出现在编队里。
// 生成声称的那一回合不掷（"下一回合"才开始），跟踪断开时 ObservedTurns 由调用方清零。
func verifyShipClaims(state *State, observer string, contact *FleetContact, members []Unit) []EngineEvent {
	if state == nil || contact == nil {
		return nil
	}
	// 接触丢过又重建：档案里仍挂着的击沉声称重新挂回这支编队，继续隐藏并进入核实。
	syncSunkClaimsToContact(*state, observer, contact, members)
	if len(contact.ShipClaims) == 0 {
		return nil
	}
	alive := map[string]Unit{}
	for _, member := range members {
		alive[member.ID] = member
	}
	ids := make([]string, 0, len(contact.ShipClaims))
	for id := range contact.ShipClaims {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	events := []EngineEvent{}
	for _, id := range ids {
		claim := contact.ShipClaims[id]
		if state.Turn <= claim.Turn {
			continue
		}
		claim.ObservedTurns++
		chance := shipClaimVerifyChance(state, observer, contact, claim.ObservedTurns)
		if probabilityRoll(&state.RNGState) >= chance {
			continue
		}
		delete(contact.ShipClaims, id)
		// 沉没与否只看真实单位：舰不在本编队成员里可能只是拆分/整编去了别的舰队，不能据此确认击沉。
		real := state.Units[id]
		if real == nil || real.Strength <= 0 {
			name, shipType := "", ""
			if ledger := state.Losses[contact.Faction]; ledger != nil {
				for _, loss := range ledger.Ships {
					if loss.ID == id {
						name, shipType = loss.Name, loss.Type
					}
				}
			}
			if shipType != "" {
				confirmEnemyShipLoss(state, observer, id)
				events = append(events, EngineEvent{Type: "bda_claim_confirmed", Audience: observer,
					Text: fmt.Sprintf("补充侦察核实：%s（%s）确认沉没", name, shipType)})
			}
			continue
		}
		unit, inFleet := alive[id]
		if !inFleet {
			// 舰还活着但已不在这支编队：这条声称不由这里核实，档案里保留，由它新所在舰队的接触接手。
			continue
		}
		// 核实只改情报，不改计分板：战报流水里的那一笔不扣回，终局才按真实台账结算。
		switch {
		case claim.Sunk:
			clearSunkClaim(state, observer, id)
			events = append(events, EngineEvent{Type: "bda_claim_corrected", Audience: observer,
				Text: fmt.Sprintf("补充侦察核实：%s（%s）仍在编队中，此前报告的击沉不实", unit.Name, unit.Type)})
		case claim.Crippled:
			if reason := carrierCrippledReason(unit); reason != "" {
				confirmEnemyCarrierCrippled(state, observer, id)
				events = append(events, EngineEvent{Type: "bda_claim_confirmed", Audience: observer,
					Text: fmt.Sprintf("补充侦察核实：%s（%s）确认丧失作战能力（%s）", unit.Name, unit.Type, reason)})
			} else {
				events = append(events, EngineEvent{Type: "bda_claim_corrected", Audience: observer,
					Text: fmt.Sprintf("补充侦察核实：%s（%s）甲板与动力完好，此前报告的瘫痪不实", unit.Name, unit.Type)})
			}
		default:
			events = append(events, EngineEvent{Type: "bda_claim_confirmed", Audience: observer,
				Text: fmt.Sprintf("补充侦察核实：%s（%s）实际战损：%s", unit.Name, unit.Type, observedDamageLabel(observedDamageGrade(unit)))})
		}
	}
	if len(contact.ShipClaims) == 0 {
		contact.ShipClaims = nil
	}
	return events
}

// registerSunkClaim 把一条击沉声称记进观测方档案：敌损台账与敌舰投影据此隐藏该舰，
// 核实不实（扣回情报）或确认沉没（转真实台账）时移除；计分板上那一笔记进流水，不随核实回退。
func registerSunkClaim(state *State, observer string, ship Unit) {
	registerSunkClaimWithID(state, observer, ship.ID, ship)
}

func snapshotClaimShipCard(card ShipCard) ShipCard {
	copied := card
	if card.FireControlRadar != nil {
		value := *card.FireControlRadar
		copied.FireControlRadar = &value
	}
	copied.MoveCycle = append([]int(nil), card.MoveCycle...)
	copied.Supply.Blocked = append([]Weapon(nil), card.Supply.Blocked...)
	return copied
}

func registerSunkClaimWithID(state *State, observer, claimID string, ship Unit) {
	if state.ClaimedSinks == nil {
		state.ClaimedSinks = map[string]map[string]*SunkClaim{}
	}
	if state.ClaimedSinks[observer] == nil {
		state.ClaimedSinks[observer] = map[string]*SunkClaim{}
	}
	state.ClaimedSinks[observer][claimID] = &SunkClaim{ShipName: ship.Name, ShipType: ship.Type, SourceShipID: ship.ID, Card: snapshotClaimShipCard(ship.Card), Turn: state.Turn}
	appendClaimTally(state, observer, ClaimTallyLine{Kind: "ship", ShipID: claimID, ShipName: ship.Name, ShipType: ship.Type,
		Points: float64(ShipVictoryPoints(ship.Type, ship.Card)), Turn: state.Turn})
}

// registerCrippledClaim 把"航母甲板摧毁／瘫痪"的声称记进计分流水：按机库一半计，核实不实不扣回。
func registerCrippledClaim(state *State, observer string, ship Unit) {
	if !isCarrierType(ship.Type) {
		return
	}
	appendClaimTally(state, observer, ClaimTallyLine{Kind: "crippled", ShipID: ship.ID, ShipName: ship.Name, ShipType: ship.Type,
		Points: CrippledCarrierVictoryPoints(ship.Card), Turn: state.Turn})
}

// appendClaimTally 往观测方的战报计分流水追加一笔；认不出的舰种（0 分）不占一条。
func appendClaimTally(state *State, observer string, line ClaimTallyLine) {
	if line.Points <= 0 {
		return
	}
	if state.ClaimTally == nil {
		state.ClaimTally = map[string][]ClaimTallyLine{}
	}
	state.ClaimTally[observer] = append(state.ClaimTally[observer], line)
}

// claimTallyLines 返回观测方的战报计分流水。老存档没有流水时，把档案里仍挂着的击沉声称当作第一笔，
// 保证部署前的对局分数不归零。
func claimTallyLines(state State, observer string) []ClaimTallyLine {
	if state.ClaimTally[observer] != nil {
		return state.ClaimTally[observer]
	}
	lines := []ClaimTallyLine{}
	for _, id := range claimedSunkShipIDs(state, observer) {
		claim := state.ClaimedSinks[observer][id]
		lines = append(lines, ClaimTallyLine{Kind: "ship", ShipID: id, ShipName: claim.ShipName, ShipType: claim.ShipType,
			Points: float64(ShipVictoryPoints(claim.ShipType, claim.Card)), Turn: claim.Turn})
	}
	return lines
}

// clearSunkClaim 从观测方档案移除一条击沉声称；没有剩余声称时连空表一起删掉。
func clearSunkClaim(state *State, observer, shipID string) {
	if state.ClaimedSinks == nil || state.ClaimedSinks[observer] == nil {
		return
	}
	for claimID, claim := range state.ClaimedSinks[observer] {
		if claimID == shipID || claim != nil && claim.SourceShipID == shipID {
			delete(state.ClaimedSinks[observer], claimID)
		}
	}
	if len(state.ClaimedSinks[observer]) == 0 {
		delete(state.ClaimedSinks, observer)
	}
}

// claimedSunkShipIDs 返回观测方档案里仍挂着击沉声称的舰船 ID，固定按 ID 排序输出。
func claimedSunkShipIDs(state State, observer string) []string {
	ids := make([]string, 0, len(state.ClaimedSinks[observer]))
	for id, claim := range state.ClaimedSinks[observer] {
		if claim != nil {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}

// syncSunkClaimsToContact 把档案里仍挂着、且仍在这支编队里的击沉声称挂回接触：
// 接触丢失后重新探测到该舰队时，被报沉的舰继续不出现在编队里，直到核实掷骰成功。
func syncSunkClaimsToContact(state State, observer string, contact *FleetContact, members []Unit) {
	if len(state.ClaimedSinks[observer]) == 0 || contact == nil {
		return
	}
	for _, member := range members {
		claim := state.ClaimedSinks[observer][member.ID]
		if claim == nil {
			continue
		}
		if contact.ShipClaims == nil {
			contact.ShipClaims = map[string]*ShipClaimState{}
		}
		if existing := contact.ShipClaims[member.ID]; existing == nil {
			contact.ShipClaims[member.ID] = &ShipClaimState{Sunk: true, Turn: claim.Turn}
		} else {
			existing.Sunk = true
		}
	}
}

// shipClaimVerifyChance 计算本回合核实一条声称的成功率（%）：
//
//	(基础值 + 每回合增量 × (已观测回合数 - 1)) × 观测机组熟练度 × 天气与天色
//
// 美军基础 50%、每回合 +25%；日军基础 25%、每回合 +12.5%。观测机组取头顶跟踪这支舰队的侦察机
// （只有水面目视时按普通机组算）：新手 ×0.8、普通 ×1、老兵 ×1.25、精锐 ×1.5。
// 天气按被观测舰队所在格：晴 ×1、多云 ×0.75、雨 ×0.5、风暴 ×0.25；夜间再 ×0.5。
func shipClaimVerifyChance(state *State, observer string, contact *FleetContact, observedTurns int) float64 {
	rules := rulesFor(*state, observer)
	if observedTurns < 1 {
		observedTurns = 1
	}
	skill := PilotRegular
	best := -1.0
	ids := make([]string, 0, len(state.Aircraft))
	for id := range state.Aircraft {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		aircraft := state.Aircraft[id]
		if aircraft == nil || aircraft.Faction != observer || aircraft.Returning || aircraft.TrackingFleetID != contact.FleetID || !airborne(aircraft) {
			continue
		}
		if score := averagePilotSkillScore(aircraft.Skill); score > best {
			best, skill = score, aircraft.Skill
		}
	}
	chance := rules.ClaimVerifyBase + rules.ClaimVerifyStep*float64(observedTurns-1)
	chance *= PilotReconMultiplier(skill)
	coord := contact.Coord
	if len(contact.Members) > 0 {
		coord = contact.Members[0].Coord
	}
	switch weatherAt(state.Map, coord) {
	case "cloud":
		chance *= 0.75
	case "rain":
		chance *= 0.5
	case "storm":
		chance *= 0.25
	}
	if state.Night {
		chance *= 0.5
	}
	if chance > 100 {
		chance = 100
	}
	return chance
}

// averagePilotSkillScore 给熟练度排个序，用来挑出观测编队里最好的机组。
func averagePilotSkillScore(skill string) float64 {
	switch NormalizePilotSkill(skill) {
	case PilotRookie:
		return 0
	case PilotVeteran:
		return 2
	case PilotAce:
		return 3
	default:
		return 1
	}
}

// observedDamageLabel 把外部战损档写成中文。
func observedDamageLabel(grade string) string {
	switch grade {
	case "light":
		return "轻度损伤"
	case "heavy":
		return "重度损伤"
	case "crippled":
		return "丧失作战能力"
	}
	return "完好"
}

var shipClaimTypeNames = []struct {
	types []string
	name  string
}{
	{[]string{"CV", "CVL", "CVE"}, "航母"},
	{[]string{"BB"}, "战列舰"},
	{[]string{"BC"}, "战列巡洋舰"},
	{[]string{"CA"}, "重巡洋舰"},
	{[]string{"CL"}, "轻巡洋舰"},
	{[]string{"DD"}, "驱逐舰"},
	{[]string{"TRS"}, "运输船"},
}

// claimTypeBreakdown 把按舰种的明细写成"航母4、驱逐舰1"；CV/CVL/CVE 合并成航母，数量相同的按表里的顺序。
func claimTypeBreakdown(types map[string]int) string {
	parts := []string{}
	for _, group := range shipClaimTypeNames {
		n := 0
		for _, shipType := range group.types {
			n += types[shipType]
		}
		if n > 0 {
			parts = append(parts, fmt.Sprintf("%s%d", group.name, n))
		}
	}
	return strings.Join(parts, "、")
}

// claimedShipResultText 把攻击方的对舰战果宣称写成一句话：击沉数按舰种，其余虚构战果按条目。
func claimedShipResultText(report *AirCombatReport) string {
	if report.ClaimedSunk <= 0 && len(report.ClaimedTagCounts) == 0 {
		return ""
	}
	parts := []string{}
	if report.ClaimedSunk > 0 {
		parts = append(parts, fmt.Sprintf("击沉敌舰%d艘", report.ClaimedSunk))
		if breakdown := claimTypeBreakdown(report.ClaimedSunkTypes); breakdown != "" {
			parts = append(parts, fmt.Sprintf("（%s）", breakdown))
		}
	}
	for _, tag := range shipClaimTagPool {
		if report.ClaimedTagCounts[tag] > 0 {
			parts = append(parts, fmt.Sprintf("另有%s%d艘", shipClaimTagNames[tag], report.ClaimedTagCounts[tag]))
		}
	}
	return strings.Join(parts, "")
}

// rollClaimedGroundLosses 生成对地空袭时攻击方声称炸毁/扫毁敌方地面停机的算子数。
func rollClaimedGroundLosses(state *State, faction string, actualKills, actualDamaged, runwayHits, strafeHits int, coord string) int {
	if state == nil || (actualKills+actualDamaged+runwayHits+strafeHits) <= 0 {
		return 0
	}
	// 真实炸毁的地面机一定上报；被打坏的、砸中跑道或扫射却没确认战果的，也可能被报成功。
	base := float64(actualKills) + float64(actualDamaged)*0.4
	if actualKills+actualDamaged == 0 && (runwayHits > 0 || strafeHits > 0) && probabilityRoll(claimRNG(state)) < 20 {
		base = 1
	}
	if base <= 0 {
		return 0
	}
	claimed := int(math.Round(base * claimMultiplier(state, rulesFor(*state, faction))))
	if claimed < 1 {
		claimed = 1
	}
	return claimed
}

func recordAirClaims(state *State, attackerFaction, defenderFaction string, claimedEnemyDefenders, claimedGround, claimedAttackers int) {
	if state == nil {
		return
	}
	if state.AirClaims == nil {
		state.AirClaims = map[string]int{}
	}
	if attackerFaction != "" && claimedEnemyDefenders+claimedGround > 0 {
		state.AirClaims[attackerFaction] += claimedEnemyDefenders + claimedGround
	}
	if defenderFaction != "" && claimedAttackers > 0 {
		state.AirClaims[defenderFaction] += claimedAttackers
	}
}

// finalizeAirCombatFog 在空战/空袭/拦截报告落库前补齐声称击落数、双方各自视角摘要，并累计到 State.AirClaims。
func finalizeAirCombatFog(state *State, report *AirCombatReport, attackers, defenders []*AirUnit, attackerEngagedByDefense bool, buildSummaries func(r *AirCombatReport) (attackerText, defenderText string)) {
	if state == nil || report == nil {
		return
	}
	if state.Fog.DisableAirCombatFog {
		report.ClaimedAttackerLosses = report.AttackerLosses
		report.ClaimedDefenderLosses = report.DefenderLosses
		report.ClaimedGroundLosses = report.GroundLoss
		report.AttackerSummary = report.Summary
		report.DefenderSummary = report.Summary
		recordAirClaims(state, report.AttackerFaction, report.DefenderFaction, report.ClaimedDefenderLosses, report.ClaimedGroundLosses, report.ClaimedAttackerLosses)
		return
	}

	if report.DefenderCount > 0 {
		report.ClaimedDefenderLosses = rollClaimedAirLosses(state, report.AttackerFaction, report.DefenderLosses, report.DefenderDisabled, report.DefenderCount, true)
	}
	if report.AttackerCount > 0 && attackerEngagedByDefense {
		report.ClaimedAttackerLosses = rollClaimedAirLosses(state, report.DefenderFaction, report.AttackerLosses, report.AttackerDisabled, report.AttackerCount, true)
	}
	if report.Target == string(StrikeTargetAir) && !report.SupplyStrike {
		report.ClaimedGroundLosses = rollClaimedGroundLosses(
			state,
			report.AttackerFaction,
			report.GroundLoss,
			report.GroundDamaged,
			report.AirfieldRunwayHits,
			report.StrafeHits,
			report.Coord,
		)
	}

	recordAirClaims(state, report.AttackerFaction, report.DefenderFaction, report.ClaimedDefenderLosses, report.ClaimedGroundLosses, report.ClaimedAttackerLosses)
	if buildSummaries != nil {
		report.AttackerSummary, report.DefenderSummary = buildSummaries(report)
	} else {
		report.AttackerSummary = report.Summary
		report.DefenderSummary = report.Summary
	}
}

// airCombatResolvedEvents 按三视角分流空战战报：
// 双方玩家各收到自己视角的「己方真实损失 + 敌方声称击落」摘要，观战者收到客观真实摘要。
func airCombatResolvedEvents(state State, report AirCombatReport) []EngineEvent {
	return airCombatViewEvents(state, "air_combat_resolved", report)
}

// airCombatViewEvents 用同一份报告按三视角生成指定类型的事件（如 CAP 前出拦截的 cap_intercepted）。
func airCombatViewEvents(state State, eventType string, report AirCombatReport) []EngineEvent {
	if state.Fog.DisableAirCombatFog {
		return []EngineEvent{{Type: eventType, Audience: "all", Text: report.Summary}}
	}
	events := []EngineEvent{}
	if report.AttackerFaction != "" {
		text := report.AttackerSummary
		if text == "" {
			text = report.Summary
		}
		events = append(events, EngineEvent{Type: eventType, Audience: report.AttackerFaction, Text: text})
	}
	if report.DefenderFaction != "" && report.DefenderFaction != report.AttackerFaction {
		text := report.DefenderSummary
		if text == "" {
			text = report.Summary
		}
		events = append(events, EngineEvent{Type: eventType, Audience: report.DefenderFaction, Text: text})
	}
	events = append(events, EngineEvent{Type: eventType, Audience: "spectator", Text: report.Summary})
	return events
}

// SpectatorAirCombats 返回观战视角的客观真实空战报告（不做迷雾遮蔽）。
func SpectatorAirCombats(state State) []AirCombatReport {
	out := make([]AirCombatReport, len(state.AirCombats))
	copy(out, state.AirCombats)
	return out
}
