package game

import (
	"fmt"
	"sort"
	"strings"
)

func returningFleetKey(state State, aircraft *AirUnit) string {
	fleetID := aircraft.OriginFleetID
	if carrier := state.Units[aircraft.CarrierID]; carrier != nil {
		fleetID = FleetKey(carrier)
	}
	if fleetID != "" {
		return "fleet:" + fleetID
	}
	return "carrier:" + aircraft.CarrierID
}

// splitCarrierReturningMembers 把已经掉头返航的舰载机从打击编队里拆出去，单独成一组。
// 返航成员再按母舰当前所属舰队分组；全员完成空袭后，不同舰队的飞机也会分别返航。
// 拆组只换编队牌 tag，不改任务类型和优先级：落地后照常清掉任务参数。
func splitCarrierReturningMembers(state *State) []EngineEvent {
	events := []EngineEvent{}
	if state == nil {
		return events
	}
	returning := map[string][]*AirUnit{}
	for _, id := range sortedAirUnitIDs(*state) {
		aircraft := state.Aircraft[id]
		if aircraft == nil || aircraft.TaskID == "" || aircraft.TaskKind != "attack" || !aircraft.Returning || !airborne(aircraft) {
			continue
		}
		returning[aircraft.TaskID] = append(returning[aircraft.TaskID], aircraft)
	}
	taskIDs := make([]string, 0, len(returning))
	for taskID := range returning {
		taskIDs = append(taskIDs, taskID)
	}
	sort.Strings(taskIDs)
	for _, taskID := range taskIDs {
		active := 0
		for _, member := range taskAircraft(*state, taskID) {
			if member != nil && !member.Returning {
				active++
			}
		}
		byFleet := map[string][]*AirUnit{}
		for _, aircraft := range returning[taskID] {
			key := returningFleetKey(*state, aircraft)
			byFleet[key] = append(byFleet[key], aircraft)
		}
		// 全员都在返航且母舰仍属同一舰队：整组本来就是一支返航编队，不用拆。
		if active == 0 && len(byFleet) <= 1 {
			continue
		}
		fleetKeys := make([]string, 0, len(byFleet))
		for key := range byFleet {
			fleetKeys = append(fleetKeys, key)
		}
		sort.Strings(fleetKeys)
		for index, key := range fleetKeys {
			members := byFleet[key]
			// 全员返航时第一支保留原任务号；仍有攻击成员时，原任务号留给攻击编队。
			if active == 0 && index == 0 {
				continue
			}
			rtbID := newFlightTag(state)
			for _, aircraft := range members {
				aircraft.TaskID = rtbID
			}
			if active > 0 {
				events = append(events, EngineEvent{Type: "attack_member_rtb", Audience: members[0].Faction, Text: fmt.Sprintf("%s燃油不足，脱离攻击编队单独返航（%d个算子）", formationComposition(carrierModels(members)), len(members))})
			}
		}
		if active == 0 {
			events = append(events, EngineEvent{Type: "attack_rtb_split", Audience: returning[taskID][0].Faction, Text: fmt.Sprintf("攻击编队按母舰所属舰队拆为%d支返航编队", len(byFleet))})
		}
	}
	return events
}

// splitGroundReturningMembers 是机场侧的同一套拆分：返航的机场算子不再挂在攻击编队里。
func splitGroundReturningMembers(state *State) []EngineEvent {
	events := []EngineEvent{}
	if state == nil {
		return events
	}
	returning := map[string][]*AirfieldAirUnit{}
	for _, id := range sortedGroundAirIDsAll(*state) {
		aircraft := state.GroundAir[id]
		if aircraft == nil || aircraft.TaskID == "" || aircraft.TaskKind != "attack" || !aircraft.Returning || !airfieldAirborne(aircraft) {
			continue
		}
		returning[aircraft.TaskID] = append(returning[aircraft.TaskID], aircraft)
	}
	taskIDs := make([]string, 0, len(returning))
	for taskID := range returning {
		taskIDs = append(taskIDs, taskID)
	}
	sort.Strings(taskIDs)
	for _, taskID := range taskIDs {
		active := 0
		for _, member := range groundTaskAircraft(*state, taskID) {
			if member != nil && !member.Returning {
				active++
			}
		}
		if active == 0 {
			continue
		}
		rtbID := newFlightTag(state)
		for _, aircraft := range returning[taskID] {
			aircraft.TaskID = rtbID
		}
		events = append(events, EngineEvent{Type: "attack_member_rtb", Audience: returning[taskID][0].Faction, Text: fmt.Sprintf("%s燃油不足，脱离打击编队单独返航（%d个机场算子）", formationComposition(groundModels(returning[taskID])), len(returning[taskID]))})
	}
	return events
}

// formationComposition 把成员按机型汇总成"SBD×2 / F4F×1"：
// 战报只说"3个算子"玩家没法核对，拆走的是哪几架得写清楚。
func formationComposition(models []string) string {
	counts := map[string]int{}
	order := []string{}
	for _, model := range models {
		if counts[model] == 0 {
			order = append(order, model)
		}
		counts[model]++
	}
	sort.Strings(order)
	parts := make([]string, 0, len(order))
	for _, model := range order {
		parts = append(parts, fmt.Sprintf("%s×%d", model, counts[model]))
	}
	return strings.Join(parts, " / ")
}

func carrierModels(members []*AirUnit) []string {
	models := make([]string, 0, len(members))
	for _, member := range members {
		models = append(models, member.Model)
	}
	return models
}

func groundModels(members []*AirfieldAirUnit) []string {
	models := make([]string, 0, len(members))
	for _, member := range members {
		models = append(models, member.Model)
	}
	return models
}
