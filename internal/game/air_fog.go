package game

import "fmt"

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

// rollClaimedShipResults 生成攻击方对舰战果的注水宣称（击沉/重创敌舰）。
// 与声称击落同向：真实击沉一定上报且可能重复报功，有效损伤和擦伤都可能被飞行员当成击沉。
// 没有命中就没有宣称——夸大战果也要有东西可吹；宣称不计 VP，需补充侦察核实。
func rollClaimedShipResults(state *State, actualSunk, effectiveDamage, strikeHits, targetShips int, coord string, observers []*AirUnit) (sunk, crippled int) {
	if state == nil || targetShips <= 0 || (strikeHits <= 0 && actualSunk <= 0) {
		return 0, 0
	}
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
		sunk++
		if probabilityRoll(&state.RNGState) < 20 {
			sunk++ // 同一艘船被两个机组分别报功
		}
	}
	for i := 0; i < effectiveDamage; i++ {
		if probabilityRoll(&state.RNGState) < sunkMistake {
			sunk++
		}
		if probabilityRoll(&state.RNGState) < crippleMistake {
			crippled++
		}
	}
	// 命中但没打出有效损伤的，也常被记成"可能击沉/重创"。
	for i := 0; i < strikeHits-effectiveDamage; i++ {
		if probabilityRoll(&state.RNGState) < grazeSunk {
			sunk++
		}
		if probabilityRoll(&state.RNGState) < grazeCripple {
			crippled++
		}
	}
	if sunk > targetShips+1 {
		sunk = targetShips + 1
	}
	if crippled > targetShips {
		crippled = targetShips
	}
	return sunk, crippled
}

func claimedShipResultText(sunk, crippled int) string {
	return fmt.Sprintf("宣称击沉敌舰%d艘、重创%d艘（未确认，需补充侦察核实）", sunk, crippled)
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
