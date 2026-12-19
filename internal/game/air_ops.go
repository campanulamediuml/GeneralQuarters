package game

import "fmt"

// —— 空中掩护（cover）与转场（transfer） ——

// advanceCover 让"空中掩护"编队飞到目标 hex 上空盘旋：
// 到位后就是那个 hex 的 CAP（敌方空袭打过来时由 strikeCAPGroups 算作防守方），
// 燃料只够回家时自动撤出返航，不需要玩家手动召回。
// friendlyUnitIDAt 返回目标 hex 上第一艘己方舰船；空中掩护用它认领要跟随的舰队。
func friendlyUnitIDAt(state State, faction, coord string) string {
	if coord == "" {
		return ""
	}
	for _, id := range sortedUnitIDs(state.Units) {
		unit := state.Units[id]
		if unit != nil && unit.Faction == faction && unit.Coord == coord {
			return unit.ID
		}
	}
	return ""
}

// bindCoverTarget 记住掩护对象：优先玩家指定的舰队，其次是掩护点上的一支友军舰队；
// 两者都没有（掩护机场或空 hex）就是固定掩护点，不跟随。
func bindCoverTarget(state State, core *AircraftState, coord, fleetID string) {
	core.CoverFleetID, core.CoverUnitID = "", ""
	if fleetID == "" || friendlyFleetKeyCoord(state, core.Faction, fleetID) == "" {
		fleetID = ""
		if unitID := friendlyUnitIDAt(state, core.Faction, coord); unitID != "" {
			fleetID = FleetKey(state.Units[unitID])
		}
	}
	for _, member := range fleetMembers(&state, fleetID) {
		if member.Faction == core.Faction {
			core.CoverFleetID, core.CoverUnitID = fleetID, member.ID
			return
		}
	}
}

// followCoverTarget 把掩护点更新到掩护舰队当前位置；舰队已不在时解除绑定并返回空。
func followCoverTarget(state *State, core *AircraftState) string {
	// 老存档只记了单舰：按它所属舰队补上绑定。
	if core.CoverFleetID == "" && core.CoverUnitID != "" {
		if guarded := state.Units[core.CoverUnitID]; guarded != nil && guarded.Faction == core.Faction {
			core.CoverFleetID = FleetKey(guarded)
		}
	}
	if core.CoverFleetID == "" {
		return ""
	}
	for _, member := range fleetMembers(state, core.CoverFleetID) {
		if member.Faction == core.Faction {
			core.CoverUnitID = member.ID
			return member.Coord
		}
	}
	core.CoverFleetID, core.CoverUnitID = "", ""
	return ""
}

// friendlyFleetKeyCoord 返回舰队 key 当前位置（舰队里排序第一的己方舰）；没有这样的舰队返回空。
func friendlyFleetKeyCoord(state State, faction, fleetID string) string {
	for _, member := range fleetMembers(&state, fleetID) {
		if member.Faction == faction {
			return member.Coord
		}
	}
	return ""
}

// ValidateCoverTarget 空中掩护只能指向己方舰队（target_fleet_id 点名，或 hex 上的己方舰队）或己方机场；
// 空 hex 不行——掩护点没有可跟随、可保护的对象，飞机飞过去只是守一片空海。
func ValidateCoverTarget(state State, faction, coord, fleetID string) error {
	if fleetID != "" {
		if friendlyFleetKeyCoord(state, faction, fleetID) == "" {
			return fmt.Errorf("掩护目标必须是己方舰队")
		}
		return nil
	}
	if coord == "" || !inBounds(state.Map, coord) {
		return fmt.Errorf("目标 hex 无效")
	}
	if friendlyUnitIDAt(state, faction, coord) != "" {
		return nil
	}
	for _, airfield := range state.Airfields {
		if airfield != nil && airfield.Faction == faction && airfield.Coord == coord {
			return nil
		}
	}
	return fmt.Errorf("空中掩护只能指向己方舰队或己方机场")
}

// coverOrderCoord 把掩护命令落成实际掩护点：点名了舰队就用它现在的位置（客户端坐标可能过期），否则用 hex。
func coverOrderCoord(state State, faction, coord, fleetID string) string {
	if fleetID != "" {
		if current := friendlyFleetKeyCoord(state, faction, fleetID); current != "" {
			return current
		}
	}
	return coord
}

func advanceCover(state *State, aircraft *AirUnit) []EngineEvent {
	carrier := state.Units[aircraft.CarrierID]
	if carrier == nil {
		aircraft.Returning = true
		return advanceAircraftReturn(state, aircraft)
	}
	// 空中掩护跟着被掩护的舰队走：舰队移动后把掩护点更新到它当前位置。
	if coord := followCoverTarget(state, &aircraft.AircraftState); coord != "" {
		aircraft.TargetCoord = coord
	}
	// 雷达引导前出拦截后回到掩护点：去程那段油在拦截时已经扣过，
	// 这里只把飞机挪到前出点，回程照常逐格飞、逐格扣油。
	if aircraft.ForwardCoord != "" {
		aircraft.Coord = aircraft.ForwardCoord
		aircraft.ForwardCoord = ""
	}
	home := carrier.Coord
	if aircraft.Range() <= Distance(aircraft.Coord, home)+1 {
		aircraft.Returning = true
		return []EngineEvent{{Type: "cover_rtb", Audience: aircraft.Faction, Text: fmt.Sprintf("%s燃料只够返航，撤出%s的空中掩护", aircraft.Model, aircraft.TargetCoord)}}
	}
	if aircraft.Coord != aircraft.TargetCoord {
		for steps := 0; steps < taskStepsThisTurn(*state, aircraft) && aircraft.Coord != aircraft.TargetCoord; steps++ {
			next := nextFlightCoord(*state, aircraft, aircraft.TargetCoord)
			if next == "" {
				break
			}
			aircraft.Coord = next
			aircraft.Spend(1)
		}
		if aircraft.Coord == aircraft.TargetCoord {
			return []EngineEvent{{Type: "cover_on_station", Audience: aircraft.Faction, Text: fmt.Sprintf("%s抵达%s上空，开始执行空中掩护", aircraft.Model, aircraft.TargetCoord)}}
		}
		return nil
	}
	// 在目标上空值班：每回合消耗 1 点航程。
	aircraft.Spend(1)
	return nil
}

// advanceASW 让反潜巡逻编队跟着母舰走：母舰在哪，巡逻空域就在哪。
// 反潜巡逻只给潜艇战提供航空支援（规则书〈猎杀潜航〉），不参加防空拦截。
func advanceASW(state *State, aircraft *AirUnit) []EngineEvent {
	carrier := state.Units[aircraft.CarrierID]
	if carrier == nil {
		aircraft.Returning = true
		return advanceAircraftReturn(state, aircraft)
	}
	aircraft.Coord = carrier.Coord
	aircraft.TargetCoord = carrier.Coord
	aircraft.PatrolCoord = carrier.Coord
	// 和 CAP 一样：燃料只够回家就自动返航，不能一直烧到航程 -5 被销毁。
	if hasRTBDestination(*state, aircraft) && aircraft.AvailableRange() <= rtbDistance(*state, aircraft) {
		aircraft.Returning = true
		events := []EngineEvent{{Type: "asw_rtb", Audience: aircraft.Faction, Text: fmt.Sprintf("%s剩余航程%d不足以往返，撤出反潜巡逻返航", aircraft.Model, aircraft.AvailableRange())}}
		return append(events, advanceAircraftReturn(state, aircraft)...)
	}
	aircraft.Spend(1)
	return nil
}

// advanceTransfer 处理转场：飞到目标机场或舰队，并降落在能接收该机型的目的地。
// 机场停机位或舰队机库放不下时算子挂在天上（CannotLand），由玩家手动改转场目标。
func advanceTransfer(state *State, aircraft *AirUnit) []EngineEvent {
	if aircraft.Returning {
		// 已经放弃转场、或者被夜里召回：走统一的返航逻辑，别再往目的地飞。
		return advanceAircraftReturn(state, aircraft)
	}
	// 转场到舰队时目标 hex 只是下命令那一刻舰队所在的位置，舰队一开走就只剩空海。
	// 认了舰队 ID 就每回合按它的当前位置校正，别让编队对着空 hex 烧油。
	if aircraft.TargetFleetID != "" {
		if coord, ok := friendlyFleetCoord(*state, aircraft.Faction, aircraft.TargetFleetID); ok {
			aircraft.TargetCoord = coord
		} else {
			aircraft.TargetFleetID = ""
			aircraft.Returning = true
			return []EngineEvent{{Type: "transfer_aborted", Audience: aircraft.Faction, Text: fmt.Sprintf("%s要转场去的舰队已经不在，编队返航母舰", aircraft.Model)}}
		}
	}
	if aircraft.Coord != aircraft.TargetCoord {
		// 追着舰队飞可能越追越远：剩的油连目标格都够不着就放弃，别烧到航程 -5 被销毁。
		if aircraft.AvailableRange() < Distance(aircraft.Coord, aircraft.TargetCoord) {
			aircraft.Returning = true
			return []EngineEvent{{Type: "transfer_rtb", Audience: aircraft.Faction, Text: fmt.Sprintf("%s剩余航程%d够不到%s，放弃转场返航母舰", aircraft.Model, aircraft.AvailableRange(), aircraft.TargetCoord)}}
		}
		// 转场和其他飞行一样按编队巡航速度走（最慢成员）。
		for steps := 0; steps < taskStepsThisTurn(*state, aircraft) && aircraft.Coord != aircraft.TargetCoord; steps++ {
			next := nextFlightCoord(*state, aircraft, aircraft.TargetCoord)
			if next == "" {
				break
			}
			aircraft.Coord = next
			aircraft.Spend(1)
		}
		if aircraft.Coord != aircraft.TargetCoord {
			aircraft.CannotLand = false
			return nil
		}
	}
	if aircraft.TargetFleetID == "" {
		if airfield := friendlyAirfieldAtCoord(*state, aircraft.Faction, aircraft.TargetCoord); airfield != nil {
			if err := validateAirfieldTransferCompatibility(airfield, aircraft.Kind, aircraft.Seaplane, aircraft.Model); err != nil {
				aircraft.Returning = true
				return []EngineEvent{{Type: "transfer_aborted", Audience: aircraft.Faction, Text: fmt.Sprintf("%s，转场中止返航母舰", err.Error())}}
			}
			if airfieldUnderAirAttack(*state, airfield.ID) {
				aircraft.CannotLand = true
				aircraft.Spend(1)
				return []EngineEvent{{Type: "airfield_landing_delayed", Audience: aircraft.Faction, Text: fmt.Sprintf("%s本回合遭到空袭，暂停降落，%s继续盘旋等待（剩余航程%d）", airfield.Name, aircraft.Model, aircraft.Range())}}
			}
			if err := airfieldHangarFull(*state, airfield, 1); err != nil {
				firstTime := !aircraft.CannotLand
				aircraft.CannotLand = true
				aircraft.Spend(1)
				if !firstTime {
					return nil
				}
				return []EngineEvent{{Type: "transfer_cannot_land", Audience: aircraft.Faction, Text: fmt.Sprintf("%s抵达%s，但%s，只能继续在空中等待", aircraft.Model, aircraft.TargetCoord, err.Error())}}
			}
			if airfieldOperatingLanes(airfield) > 0 && !useRunwayOperation(airfield, runwayDirectionRecovery) {
				aircraft.CannotLand = true
				aircraft.Spend(1)
				return []EngineEvent{{Type: "airfield_congested", Audience: aircraft.Faction, Text: fmt.Sprintf("%s降落跑道作业已满，%s继续等待（剩余航程%d）", airfield.Name, aircraft.Model, aircraft.Range())}}
			}
			aircraft.CannotLand = false
			if events := landAtAirfield(state, aircraft, airfield); len(events) > 0 {
				return events
			}
			return []EngineEvent{{Type: "air_landed_airfield", Audience: aircraft.Faction, Text: fmt.Sprintf("%s转场降落在%s", aircraft.Model, airfield.Name)}}
		}
	}
	host := transferHost(*state, aircraft)
	if host == nil {
		// 目标 hex 上连己方航母都没有：这不是"机库满"，是目的地没了（舰队沉了/开走了），
		// 再挂在天上等只会一路烧油到航程 -5 被销毁。
		if !friendlyCarrierAt(*state, aircraft.Faction, aircraft.TargetCoord) {
			aircraft.TargetFleetID = ""
			aircraft.Returning = true
			return []EngineEvent{{Type: "transfer_aborted", Audience: aircraft.Faction, Text: fmt.Sprintf("%s抵达%s，但这里没有己方航母，转场中止返航母舰", aircraft.Model, aircraft.TargetCoord)}}
		}
		// 只在刚发现降不下去的那一回合报警，避免每回合刷同一条事件。
		firstTime := !aircraft.CannotLand
		aircraft.CannotLand = true
		aircraft.Spend(1)
		if !firstTime {
			return nil
		}
		return []EngineEvent{{Type: "transfer_cannot_land", Audience: aircraft.Faction, Text: fmt.Sprintf("%s抵达%s，但该舰队机库已满，只能继续在空中等待", aircraft.Model, aircraft.TargetCoord)}}
	}
	aircraft.CannotLand = false
	aircraft.CarrierID = host.ID
	aircraft.Returning = true
	enterFleetLandingQueue(aircraft, host)
	return []EngineEvent{{Type: "air_recovery_queued", Audience: aircraft.Faction, Text: fmt.Sprintf("%s抵达%s上空，进入等待降落队列", aircraft.Model, host.Name)}}
}

// friendlyCarrierAt 判断指定 hex 上有没有己方航母（不看机库还有没有空位）。
func friendlyCarrierAt(state State, faction, coord string) bool {
	for _, id := range sortedUnitIDs(state.Units) {
		unit := state.Units[id]
		if unit != nil && unit.Faction == faction && unit.Coord == coord && IsCarrier(unit) {
			return true
		}
	}
	return false
}

// transferHost 在目标 hex 的友军舰队里挑一艘还有机库空位的航母。
func transferHost(state State, aircraft *AirUnit) *Unit {
	var best *Unit
	for _, id := range sortedUnitIDs(state.Units) {
		unit := state.Units[id]
		if unit == nil || unit.Faction != aircraft.Faction || unit.Coord != aircraft.TargetCoord || !IsCarrier(unit) {
			continue
		}
		if unit.Card.Aircraft >= unit.Card.HangarCapacity {
			continue
		}
		best = unit
		break
	}
	return best
}
