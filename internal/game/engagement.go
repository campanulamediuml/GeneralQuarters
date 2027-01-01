package game

import "fmt"

// —— 空袭接敌（规则书 604–618 行）——

// engageChance 计算攻击编队搜索并接敌的成功率：
// 目标同 hex 基础 200%；目标在 1 hex 内基础 100%，再乘天气系数，并叠加舰队规模、漏油起火、航程与编队规模修正。
func engageChance(state State, faction, coord, target string, aircraft []*AirUnit) float64 {
	// 兼容入口：按"目标 hex 上有哪支舰队"换算。引擎实际走 engageChanceAgainstFleet，
	// 因为舰队常常已经离开最后已知 hex，这时要按真实位置判距离。
	return engageChanceAgainstFleet(state, faction, coord, fleetAtCoord(state, target), target, aircraft)
}

// engageChanceAgainstFleet 用舰队的真实位置计算接敌成功率：
// 位于同一 hex 基础 200%，相邻 1 hex 基础 100%×天气系数，再叠加漏油/起火/规模/编队规模修正。
// 距离必须按"编队当前位置 ↔ 舰队当前所在"算，而不是"编队 ↔ 最后已知坐标"——
// 否则舰队前脚刚挪到邻格，贴着旧坐标的编队也会被判 0%，只能对着空海面漂到没油。
func engageChanceAgainstFleet(state State, faction, coord, fleetID, fleetCoord string, aircraft []*AirUnit) float64 {
	members := make([]Aircraft, 0, len(aircraft))
	for _, aircraft := range aircraft {
		members = append(members, aircraft)
	}
	return engageChanceForFormation(state, faction, coord, fleetID, fleetCoord, members, func(source Aircraft) (int, bool) {
		return carrierReturnDistance(state, source)
	})
}

func carrierReturnDistance(state State, source Aircraft) (int, bool) {
	aircraft, ok := source.(*AirUnit)
	if !ok {
		return 0, false
	}
	mother := state.Units[aircraft.CarrierID]
	if mother == nil {
		return 0, false
	}
	return Distance(aircraft.Coord, mother.Coord), true
}

func engageChanceForFormation(state State, faction, coord, fleetID, fleetCoord string, aircraft []Aircraft, returnDistance func(Aircraft) (int, bool)) float64 {
	enemy := []Unit{}
	for _, unit := range fleetMembers(&state, fleetID) {
		if unit.Faction != faction {
			enemy = append(enemy, unit)
		}
	}
	// 目标位置根本没有敌方舰队：无论距离多近都没有可接敌的对象。
	// 这条必须在距离判定之前，否则同格（距离 0 → 基础 200%）会让盲打空海域变成 100% 成功。
	if fleetID == "" || len(enemy) == 0 {
		return 0
	}
	distance := Distance(coord, fleetCoord)
	chance := 0.0
	switch {
	case distance == 0:
		chance = 200
	case distance == 1:
		chance = 100 * weatherFactor(weatherAt(state.Map, fleetCoord))
	default:
		return 0
	}
	if chance <= 0 {
		return 0
	}
	for _, unit := range enemy {
		if EnsureDamage(&unit).Fire != "" {
			return 100 // 规则书 11.2：目标舰队有起火舰船时直接接敌成功
		}
	}
	for _, unit := range enemy {
		if EnsureDamage(&unit).OilLeak {
			chance += 50 // 规则书 11.2：目标舰队有漏油舰船 +50%（按舰队计一次）
			break
		}
	}
	for _, unit := range enemy {
		if isCapitalShip(unit.Type) || IsCarrier(&unit) {
			chance += 2
		} else {
			chance++
		}
	}
	chance += 5 * float64(len(aircraft))
	for _, aircraft := range aircraft {
		// 日军攻击队剩余航程小于"距离返航目的地+2"时成功率 -50%：
		// 这是"日军指挥官在油量紧张时更容易慌"的剧本规则，从 FactionRules 取。
		penalty := rulesFor(state, aircraft.Core().Faction).ShortRangeEngagePenalty
		if penalty <= 0 || returnDistance == nil {
			continue
		}
		if distance, ok := returnDistance(aircraft); ok && aircraft.Range() < distance+2 {
			chance -= penalty
			break
		}
	}
	if chance < 0 {
		return 0
	}
	if chance > 100 {
		chance = 100
	}
	return chance
}

// weatherFactor 天气系数：多云 ×0.5，降水 ×0.35，风暴 ×0.2。
func weatherFactor(weather string) float64 {
	switch weather {
	case "cloud":
		return 0.5
	case "rain":
		return 0.35
	case "storm":
		return 0.2
	}
	return 1
}

func fleetAtCoord(state State, coord string) string {
	for _, unit := range state.Units {
		if unit.Coord == coord {
			return FleetKey(unit)
		}
	}
	return ""
}

func unitsAtFleet(state State, coord string) []Unit {
	result := []Unit{}
	for _, unit := range state.Units {
		if unit.Coord == coord {
			result = append(result, *unit)
		}
	}
	return result
}

func formationReturnDistance(state State, source Aircraft) (int, bool) {
	switch unit := source.(type) {
	case *AirUnit:
		return carrierReturnDistance(state, unit)
	case *AirfieldAirUnit:
		if af := state.Airfields[unit.AirfieldID]; af != nil {
			return Distance(unit.Coord, af.Coord), true
		}
		return 0, false
	default:
		return 0, false
	}
}

func enemyFleetAtCoord(state State, faction, coord string) string {
	if coord == "" {
		return ""
	}
	for _, id := range sortedUnitIDs(state.Units) {
		unit := state.Units[id]
		if unit != nil && unit.Coord == coord && unit.Faction != faction {
			return FleetKey(unit)
		}
	}
	return ""
}

// engageFleetAt 找出攻击编队这次搜索真正面对的敌方舰队：
// 若显式指定了 TargetFleetID，仅针对该目标舰队接敌（不擅自换打其他舰队）；
// 未指定舰队时依次检查目标格、当前格与周围 1 hex 内的敌方舰队。
func engageFleetAt(state State, source Aircraft, coord string) (string, string) {
	aircraft := source.Core()
	if aircraft.TargetFleetID != "" {
		members := fleetMembers(&state, aircraft.TargetFleetID)
		if len(members) > 0 && members[0].Faction != aircraft.Faction {
			return aircraft.TargetFleetID, members[0].Coord
		}
		return "", ""
	}
	candidates := []string{}
	if fleetID := enemyFleetAtCoord(state, aircraft.Faction, aircraft.TargetCoord); fleetID != "" {
		candidates = append(candidates, fleetID)
	}
	if coord != "" && coord != aircraft.TargetCoord {
		if fleetID := enemyFleetAtCoord(state, aircraft.Faction, coord); fleetID != "" {
			candidates = append(candidates, fleetID)
		}
	}
	if coord != "" {
		for _, neighbor := range Neighbors(coord) {
			if fleetID := enemyFleetAtCoord(state, aircraft.Faction, neighbor); fleetID != "" {
				candidates = append(candidates, fleetID)
			}
		}
	}
	for _, fleetID := range candidates {
		members := fleetMembers(&state, fleetID)
		if len(members) > 0 && members[0].Faction != aircraft.Faction {
			return fleetID, members[0].Coord
		}
	}
	return "", ""
}

// canAttemptFleetEngageAt 判断非机场打击编队在 coord 时是否已经进入目标舰队 1 hex 接敌范围内。
func canAttemptFleetEngageAt(state State, source Aircraft, coord string) bool {
	if source == nil || coord == "" {
		return false
	}
	fleetID, fleetCoord := engageFleetAt(state, source, coord)
	return fleetID != "" && Distance(coord, fleetCoord) <= 1
}

// tryEngage 在攻击编队进入目标 1 hex 内或抵达目标格时做接敌判定：
// 成功则标记"已接敌、下一回合才能进入目标上空发起空袭"；失败则本回合不结算，按规则继续搜索。
func tryEngage(state *State, source Aircraft, coord string) []EngineEvent {
	aircraft := source.Core()
	attacks := []Aircraft{source}
	if aircraft.TaskID != "" {
		attacks = aircraftTaskMembers(state, aircraft.TaskID)
	}
	if state.EngageTried == nil {
		state.EngageTried = map[string]bool{}
	}
	state.EngageTried[aircraft.TaskID] = true
	fleetID, fleetCoord := engageFleetAt(*state, source, coord)
	chance := engageChanceForFormation(*state, aircraft.Faction, coord, fleetID, fleetCoord, attacks, func(member Aircraft) (int, bool) {
		return formationReturnDistance(*state, member)
	})
	roll := probabilityRoll(&state.RNGState)
	if fleetID == "" {
		// 目标情报已经失效、附近也没有敌舰：这种“0%”不是运气差，而是根本没人可打。
		for _, attacker := range attacks {
			core := attacker.Core()
			core.OpportunityAttack = !core.Returning && !core.Bombed
		}
		return []EngineEvent{{Type: "attack_searching", Audience: aircraft.Faction, Text: fmt.Sprintf("%s在%s未发现敌军（最后已知位置已无目标），继续搜索", aircraft.Model, coord)}}
	}
	if roll > chance {
		for _, attacker := range attacks {
			core := attacker.Core()
			core.OpportunityAttack = !core.Returning && !core.Bombed
		}
		// 不写真实距离：那是情报之外的信息，玩家不该从战报里推出敌舰确切位置。
		return []EngineEvent{{Type: "attack_searching", Audience: aircraft.Faction, Text: fmt.Sprintf("%s在%s搜索接敌失败（成功率%.0f%%），继续搜索", aircraft.Model, coord, chance)}}
	}
	// 接敌成功：情报直逼 4，并记录下一回合进入目标上空
	members := fleetMembers(state, fleetID)
	// 接敌成功：情报直接 4 级（规则书 11.2），同样不进每回合 +1 的节奏。
	raiseContactToMax(state, aircraft.Faction, fleetID, members)
	for _, attacker := range attacks {
		core := attacker.Core()
		core.Engaged = true
		core.Striking = false
		core.OpportunityAttack = false
		core.TargetFleetID = fleetID
		core.TargetCoord = fleetCoord
	}
	return []EngineEvent{{Type: "attack_engaged", Audience: aircraft.Faction, Text: fmt.Sprintf("%s编队在%s搜索并接敌成功（%.0f%%），敌方在%s，下回合进入目标上空", formationLabelFor(attacks), coord, chance, fleetCoord)}}
}

// strikeApproach 让上回合接敌成功的打击编队进入目标上空：还没到目标格的算子挪过去，各消耗 1 点航程。
// 返回是否有算子挪动过——挪动了就要等到下一回合才发起空袭（规则书 11.2）；
// 接敌时就已经在目标上空的（同格接敌、打的是固定机场）返回 false，当回合直接空袭。
func strikeApproach(cores []*AircraftState) bool {
	entered := false
	for _, core := range cores {
		if core == nil || core.Status != "attack" || core.Returning || core.TargetCoord == "" {
			continue
		}
		if core.Coord == core.TargetCoord {
			continue
		}
		core.Coord = core.TargetCoord
		core.Spend(1)
		entered = true
	}
	if entered {
		for _, core := range cores {
			if core != nil && core.Status == "attack" && !core.Returning {
				core.Striking = true
			}
		}
	}
	return entered
}

// strikeFuelBurn 是空袭本身的开销：发起空袭的那一回合编队不再移动，每个参战算子消耗 1 点航程（规则书 11.2）。
// 参战条件和 resolveAirStrike 收集攻击方的一致。
func strikeFuelBurn(cores []*AircraftState) {
	for _, core := range cores {
		if core == nil || core.Status != "attack" || core.Returning {
			continue
		}
		if core.Coord != core.TargetCoord && !core.Engaged {
			continue
		}
		core.Spend(1)
	}
}

// trackEngagedTarget 在已接敌的编队进入目标上空之前，按最新情报校正一次目标舰队的位置：
// 接敌发生在回合的飞行推进阶段，敌舰在同回合稍后的移动阶段还可能挪一格。
// 只挪坐标，不动接敌状态（retargetStrikeToContact 会清掉 Engaged，这里不能用它）。
func trackEngagedTarget(state *State, faction string, cores []*AircraftState) []EngineEvent {
	lead := firstCore(cores)
	if lead == nil || lead.TargetFleetID == "" {
		return nil
	}
	coord, ok := strikeableContactCoord(*state, faction, lead.TargetFleetID)
	if !ok || coord == lead.TargetCoord {
		return nil
	}
	previous := lead.TargetCoord
	for _, core := range cores {
		if core != nil {
			core.TargetCoord = coord
		}
	}
	return []EngineEvent{{Type: "strike_retarget", Audience: faction, Text: fmt.Sprintf("已接敌的打击编队按最新情报把目标从%s改到%s", previous, coord)}}
}

// disengage 结束接敌状态。Engaged 和 Striking 属于同一轮任务：换任务、召回、无线电改令、落舰、
// 重新编队或打完之后要一起清掉——只清 Engaged 会留下 Striking，出击预览会把带着它的编队算成
// “下一回合就空袭”。凡是清 Engaged 的地方都走这里，不要再单独写 Engaged = false。
func (a *AircraftState) disengage() {
	a.Engaged = false
	a.Striking = false
}

func firstCore(cores []*AircraftState) *AircraftState {
	for _, core := range cores {
		if core != nil {
			return core
		}
	}
	return nil
}
