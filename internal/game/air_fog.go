package game

import (
	"fmt"
	"sort"
	"strings"
)

// —— 空战与防空误报（Phase 2）——
//
// 每次空战/防空/对地空袭结算后，双方对己方飞机的损失 100% 准确，但对敌方飞机损失
// 只能得到飞行员或防空炮手的「声称击落数（未确认）」：真实击落可能重复认领或漏报，
// 受损/拉烟脱离的敌机容易被误判为击落，恶劣天气、夜间与密集高炮进一步放大误报。
// 声称数累计记入 State.AirClaims，不计入对局中 VP；真实敌机损失只在终局结算揭晓。

func claimedAirLossText(claimed int) string {
	return fmt.Sprintf("声称击落%d（未确认）", claimed)
}

// 声称击落的主语必须是"我方"：ClaimedDefenderLosses 是攻击方声称击落防守方 CAP，
// ClaimedAttackerLosses 是防守方（CAP/防空）声称击落来袭攻击机。
// 之前摘要把它写成"CAP声称击落X"/"攻击方声称击落X"，读起来恰好成了对方的战果。
func claimedByAttackerText(claimed int) string {
	return fmt.Sprintf("我方声称击落CAP %d（未确认）", claimed)
}

func claimedByDefenderText(claimed int, hasCAP bool) string {
	if hasCAP {
		return fmt.Sprintf("我方CAP声称击落来袭 %d（未确认）", claimed)
	}
	return fmt.Sprintf("我方防空声称击落来袭 %d（未确认）", claimed)
}

func averageObserverSkillScore(observers []*AirUnit) float64 {
	if len(observers) == 0 {
		return 1 // 默认按普通熟练度估算
	}
	total := 0.0
	for _, unit := range observers {
		if unit == nil {
			continue
		}
		switch NormalizePilotSkill(unit.Skill) {
		case PilotRookie:
			total += 0
		case PilotRegular:
			total += 1
		case PilotVeteran:
			total += 2
		case PilotAce:
			total += 3
		default:
			total += 1
		}
	}
	return total / float64(len(observers))
}

// rollClaimedAirLosses 根据真实击落、真实退出战斗、敌机总数、环境与观测方熟练度，
// 生成一份带战争迷雾的「声称击落敌机算子数」。
func rollClaimedAirLosses(state *State, actualDestroyed, actualDisabled, opposingTotal int, engaged bool, coord string, observers []*AirUnit, aaOnly bool) int {
	if state == nil || !engaged || opposingTotal <= 0 {
		return 0
	}
	repeatChance := 15.0
	missChance := 5.0
	disabledMistake := 35.0
	falseHit := 8.0

	skill := averageObserverSkillScore(observers)
	switch {
	case skill < 0.5: // novice
		repeatChance += 10
		disabledMistake += 15
		falseHit += 4
	case skill >= 2.5: // ace
		repeatChance -= 8
		disabledMistake -= 15
		falseHit -= 5
	case skill >= 1.5: // veteran
		repeatChance -= 5
		disabledMistake -= 10
		falseHit -= 3
	}

	weather := weatherAt(state.Map, coord)
	badVisibility := state.Night || weather == "rain" || weather == "storm"
	if badVisibility {
		repeatChance += 10
		disabledMistake += 15
		falseHit += 6
	}
	if aaOnly {
		disabledMistake += 15
		falseHit += 5
	}

	clamp := func(v, lo, hi float64) float64 {
		if v < lo {
			return lo
		}
		if v > hi {
			return hi
		}
		return v
	}
	repeatChance = clamp(repeatChance, 5, 45)
	disabledMistake = clamp(disabledMistake, 10, 75)
	falseHit = clamp(falseHit, 2, 30)

	claimed := 0
	for i := 0; i < actualDestroyed; i++ {
		roll := probabilityRoll(&state.RNGState)
		switch {
		case roll < missChance:
			// 远距离坠海未目击，漏记
		case roll >= 100-repeatChance:
			// 混战重复认领
			claimed += 2
		default:
			claimed++
		}
	}
	for i := 0; i < actualDisabled; i++ {
		if probabilityRoll(&state.RNGState) < disabledMistake {
			claimed++
		}
	}
	unscathed := opposingTotal - actualDestroyed - actualDisabled
	if unscathed < 0 {
		unscathed = 0
	}
	for i := 0; i < unscathed; i++ {
		if probabilityRoll(&state.RNGState) < falseHit {
			claimed++
		}
	}

	capBase := actualDestroyed
	if capBase < 1 {
		capBase = 1
	}
	maxClaim := opposingTotal + capBase
	if claimed > maxClaim {
		claimed = maxClaim
	}
	return claimed
}

// ShipClaim 是攻击方对舰战果的注水宣称：击沉/重创各多少艘，以及按舰种的明细（CV/CVL/CVE 分别计）。
type ShipClaim struct {
	Sunk, Crippled           int
	SunkTypes, CrippledTypes map[string]int
}

// rollClaimedShipResults 生成攻击方对舰战果的注水宣称（击沉/重创敌舰）。
// 与声称击落同向：真实击沉一定上报且可能重复报功，有效损伤和擦伤都可能被飞行员当成击沉。
// 夸大程度按阵营取：日军连一发没命中都可能报功，宣称总数可以超过目标舰船的实际数量，
// 并且偏爱点名航母；美军没命中就不报，宣称最多比目标多 1 艘。宣称不计 VP，需补充侦察核实。
func rollClaimedShipResults(state *State, faction string, actualSunk, effectiveDamage, strikeHits, bombAttempts, targetShips int, targetTypes []string, coord string, observers []*AirUnit) ShipClaim {
	if state == nil || targetShips <= 0 {
		return ShipClaim{}
	}
	rules := rulesFor(*state, faction)
	overrun := rules.ClaimOverrun
	if overrun < 0 {
		overrun = 0
	}
	zeroHit := strikeHits <= 0 && actualSunk <= 0
	if zeroHit && (bombAttempts <= 0 || rules.ClaimZeroHitChance <= 0 || probabilityRoll(&state.RNGState) >= rules.ClaimZeroHitChance) {
		return ShipClaim{}
	}
	claim := ShipClaim{}
	if zeroHit {
		// 一发没中也照样报功：凭出击前的情报把整支编队"打残"，航母优先，数量可以超过实际舰船数。
		spread := overrun
		if spread < 1 {
			spread = 1
		}
		total := 3 + int(nextUint64(&state.RNGState)%uint64(spread))
		if total > targetShips+overrun {
			total = targetShips + overrun
		}
		claim.Sunk = int(nextUint64(&state.RNGState) % 2)
		claim.Crippled = total - claim.Sunk
		claim.SunkTypes, claim.CrippledTypes = claimCarriersFirst(&state.RNGState, claim.Sunk, claim.Crippled, targetTypes, overrun)
		return claim
	} else {
		sunkMistake := 25.0
		crippleMistake := 60.0
		grazeSunk := 10.0
		grazeCripple := 25.0
		skill := averageObserverSkillScore(observers)
		switch {
		case skill < 0.5:
			sunkMistake += 10
			grazeSunk += 6
			grazeCripple += 10
		case skill >= 2.5:
			sunkMistake -= 10
			grazeSunk -= 5
			grazeCripple -= 10
		case skill >= 1.5:
			sunkMistake -= 5
			grazeSunk -= 3
			grazeCripple -= 5
		}
		if weather := weatherAt(state.Map, coord); state.Night || weather == "rain" || weather == "storm" {
			sunkMistake += 10
			grazeSunk += 5
			grazeCripple += 10
		}
		for i := 0; i < actualSunk; i++ {
			claim.Sunk++
			if probabilityRoll(&state.RNGState) < 20 {
				claim.Sunk++ // 同一艘船被两个机组分别报功
			}
		}
		for i := 0; i < effectiveDamage; i++ {
			if probabilityRoll(&state.RNGState) < sunkMistake {
				claim.Sunk++
			}
			if probabilityRoll(&state.RNGState) < crippleMistake {
				claim.Crippled++
			}
		}
		// 命中但没打出有效损伤的，也常被记成"可能击沉/重创"。
		for i := 0; i < strikeHits-effectiveDamage; i++ {
			if probabilityRoll(&state.RNGState) < grazeSunk {
				claim.Sunk++
			}
			if probabilityRoll(&state.RNGState) < grazeCripple {
				claim.Crippled++
			}
		}
	}
	if limit := targetShips + overrun; claim.Sunk > limit {
		claim.Sunk = limit
	}
	if limit := targetShips + overrun; claim.Crippled > limit {
		claim.Crippled = limit
	}
	claim.SunkTypes = claimShipTypes(&state.RNGState, claim.Sunk, targetTypes, rules.ClaimCarrierHype, overrun)
	claim.CrippledTypes = claimShipTypes(&state.RNGState, claim.Crippled, targetTypes, rules.ClaimCarrierHype, overrun)
	return claim
}

// claimCarriersFirst 给零命中的报功挑舰种：先点名航母（目标里的航母 + 最多 overrun 艘根本不存在的），
// 剩下的名额才分给目标编成里的其他舰船。目标没有航母时不会凭空报航母。
func claimCarriersFirst(rng *uint64, sunk, crippled int, targetTypes []string, overrun int) (map[string]int, map[string]int) {
	sunkTypes, crippledTypes := map[string]int{}, map[string]int{}
	if sunk+crippled <= 0 || len(targetTypes) == 0 {
		return sunkTypes, crippledTypes
	}
	carrierType := ""
	carriers := 0
	escorts := []string{}
	for _, shipType := range targetTypes {
		if isCarrierShipType(shipType) {
			if carrierType == "" {
				carrierType = shipType
			}
			carriers++
		} else {
			escorts = append(escorts, shipType)
		}
	}
	carrierSlots := 0
	if carriers > 0 {
		carrierSlots = carriers + int(nextUint64(rng)%uint64(overrun+1))
		if len(escorts) == 0 {
			// 目标编成里除了航母没有别的船：报出去的全是航母。
			carrierSlots = sunk + crippled
		}
		if carrierSlots > sunk+crippled {
			carrierSlots = sunk + crippled
		}
	}
	sunkCarriers := min(sunk, carrierSlots)
	sunkTypes[carrierOrEscort(carrierType, escorts)] += sunkCarriers
	crippledCarriers := min(crippled, carrierSlots-sunkCarriers)
	if crippledCarriers > 0 {
		crippledTypes[carrierOrEscort(carrierType, escorts)] += crippledCarriers
	}
	for i := sunk - sunkCarriers; i > 0; i-- {
		sunkTypes[pickEscort(rng, escorts)]++
	}
	for i := crippled - crippledCarriers; i > 0; i-- {
		crippledTypes[pickEscort(rng, escorts)]++
	}
	return sunkTypes, crippledTypes
}

func carrierOrEscort(carrierType string, escorts []string) string {
	if carrierType != "" {
		return carrierType
	}
	if len(escorts) > 0 {
		return escorts[0]
	}
	return ""
}

func pickEscort(rng *uint64, escorts []string) string {
	if len(escorts) == 0 {
		return ""
	}
	return escorts[int(nextUint64(rng)%uint64(len(escorts)))]
}

func isCarrierShipType(shipType string) bool {
	return shipType == "CV" || shipType == "CVL" || shipType == "CVE"
}

// claimShipTypes 给宣称的舰船挑舰种：按目标编成的比例抽，航母额外加权（夸大战果时最爱报"命中航母"）；
// 被点名的航母可以比目标里实际的航母数多出 overrun 艘——根本不存在的航母也会被"命中"。
func claimShipTypes(rng *uint64, count int, targetTypes []string, carrierHype float64, overrun int) map[string]int {
	types := map[string]int{}
	if count <= 0 || len(targetTypes) == 0 {
		return types
	}
	weights := map[string]float64{}
	carriers := 0
	for _, shipType := range targetTypes {
		weight := 1.0
		if isCarrierShipType(shipType) {
			weight += carrierHype / 20
			carriers++
		}
		weights[shipType] += weight
	}
	// 按舰种名排序后再抽：Go 的 map 遍历顺序是随机的，同种子的对局必须可复现。
	candidates := make([]string, 0, len(weights))
	for shipType := range weights {
		candidates = append(candidates, shipType)
	}
	sort.Strings(candidates)
	total := 0.0
	for _, weight := range weights {
		total += weight
	}
	fallback := ""
	for _, shipType := range targetTypes {
		if !isCarrierShipType(shipType) {
			fallback = shipType
			break
		}
	}
	carrierCap := carriers + overrun
	for i := 0; i < count; i++ {
		shipType := ""
		for attempt := 0; attempt < 4; attempt++ {
			roll := float64(nextUint64(rng)%1_000_000) / 1_000_000 * total
			shipType = ""
			for _, candidate := range candidates {
				shipType = candidate
				if roll < weights[candidate] {
					break
				}
				roll -= weights[candidate]
			}
			if !isCarrierShipType(shipType) {
				break
			}
			named := 0
			for carrierType, n := range types {
				if isCarrierShipType(carrierType) {
					named += n
				}
			}
			if named < carrierCap {
				break
			}
			if fallback != "" {
				shipType = fallback
				break
			}
		}
		types[shipType]++
	}
	// 目标里有航母时，宣称至少点一艘航母的名：打航母编队的战报不会一个航母都不提。
	if carriers > 0 && carriersNamed(types) == 0 {
		replaced := ""
		for named, n := range types {
			if n > 0 && !isCarrierShipType(named) && (replaced == "" || named < replaced) {
				replaced = named
			}
		}
		if types[replaced] == 1 {
			delete(types, replaced)
		} else {
			types[replaced]--
		}
		for _, shipType := range targetTypes {
			if isCarrierShipType(shipType) {
				types[shipType]++
				break
			}
		}
	}
	return types
}

func carriersNamed(types map[string]int) int {
	n := 0
	for shipType, count := range types {
		if isCarrierShipType(shipType) {
			n += count
		}
	}
	return n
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

func claimedShipResultText(claim ShipClaim) string {
	if claim.Sunk+claim.Crippled <= 0 {
		return ""
	}
	return fmt.Sprintf("宣称击沉敌舰%d艘（%s）、重创%d艘（%s）（未确认，需补充侦察核实）",
		claim.Sunk, claimTypeBreakdown(claim.SunkTypes), claim.Crippled, claimTypeBreakdown(claim.CrippledTypes))
}

// rollClaimedGroundLosses 生成对地空袭时攻击方声称炸毁/扫毁敌方地面停机的算子数。
func rollClaimedGroundLosses(state *State, actualKills, actualDamaged, runwayHits, strafeHits int, coord string) int {
	if state == nil || (actualKills+actualDamaged+runwayHits+strafeHits) <= 0 {
		return 0
	}
	weather := weatherAt(state.Map, coord)
	badVisibility := state.Night || weather == "rain" || weather == "storm"
	repeatChance := 20.0
	if badVisibility {
		repeatChance = 30.0
	}
	claimed := 0
	for i := 0; i < actualKills; i++ {
		claimed++
		if probabilityRoll(&state.RNGState) < repeatChance {
			claimed++
		}
	}
	for i := 0; i < actualDamaged; i++ {
		if probabilityRoll(&state.RNGState) < 40 {
			claimed++
		}
	}
	if actualKills+actualDamaged == 0 && (runwayHits > 0 || strafeHits > 0) {
		if probabilityRoll(&state.RNGState) < 20 {
			claimed++
		}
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
		report.ClaimedDefenderLosses = rollClaimedAirLosses(
			state,
			report.DefenderLosses,
			report.DefenderDisabled,
			report.DefenderCount,
			true,
			report.Coord,
			attackers,
			false,
		)
	}
	if report.AttackerCount > 0 && attackerEngagedByDefense {
		report.ClaimedAttackerLosses = rollClaimedAirLosses(
			state,
			report.AttackerLosses,
			report.AttackerDisabled,
			report.AttackerCount,
			true,
			report.Coord,
			defenders,
			report.DefenderCount == 0,
		)
	}
	if report.Target == string(StrikeTargetAir) && !report.SupplyStrike {
		report.ClaimedGroundLosses = rollClaimedGroundLosses(
			state,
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
	if state.Fog.DisableAirCombatFog {
		return []EngineEvent{{Type: "air_combat_resolved", Audience: "all", Text: report.Summary}}
	}
	events := []EngineEvent{}
	if report.AttackerFaction != "" {
		text := report.AttackerSummary
		if text == "" {
			text = report.Summary
		}
		events = append(events, EngineEvent{Type: "air_combat_resolved", Audience: report.AttackerFaction, Text: text})
	}
	if report.DefenderFaction != "" && report.DefenderFaction != report.AttackerFaction {
		text := report.DefenderSummary
		if text == "" {
			text = report.Summary
		}
		events = append(events, EngineEvent{Type: "air_combat_resolved", Audience: report.DefenderFaction, Text: text})
	}
	events = append(events, EngineEvent{Type: "air_combat_resolved", Audience: "spectator", Text: report.Summary})
	return events
}

// SpectatorAirCombats 返回观战视角的客观真实空战报告（不做迷雾遮蔽）。
func SpectatorAirCombats(state State) []AirCombatReport {
	out := make([]AirCombatReport, len(state.AirCombats))
	copy(out, state.AirCombats)
	return out
}
