package bot

import "generalquarters/internal/game"

func marianasHistoricalJapanRationale(state *MarianasHistoricalJapanState) string {
	if state == nil {
		return "保持侦察和航母集结"
	}
	switch state.Phase {
	case "advantage":
		return "利用远程舰载机窗口，集中TG2/TG3实施优势打击"
	case "counterstrike":
		return "美军航母已进入双方射程，准备先放集中反击或侧向脱离"
	case "breakthrough":
		return "岛屿登陆临近完成，集中主力与岸基航空兵破封"
	case "assemble":
		return "岛屿登陆预警，集结远程打击波并补充侦察"
	case "night":
		return "夜间航母脱离，TG5寻找运输队实施突袭"
	default:
		return "搜索美军航母，TG2/TG3保持远程打击准备"
	}
}

func (s *HeuristicStrategy) marianasHistoricalJapanCoordinatedFleet(snapshot *Snapshot, memory *Memory, own game.FleetGroup, role string, target strikeTarget) bool {
	if !s.marianasHistoricalJapanSnapshot(snapshot) || own.FleetID != "TG4" || role != "objective" || target.fleetID() == "" || memory == nil || memory.MarianasHistoricalJapan == nil {
		return false
	}
	return memory.MarianasHistoricalJapan.TargetFleetID == target.fleetID()
}

func marianasSelectedAttackers(item preparedCarrierStrike) int {
	selected := map[string]bool{}
	for _, id := range item.ids {
		selected[id] = true
	}
	count := 0
	for _, aircraft := range item.candidate.aircraft {
		if selected[aircraft.ID] && aircraft.Kind != "fighter" {
			count++
		}
	}
	return count
}

func (s *HeuristicStrategy) filterMarianasHistoricalJapanStrikeWaves(snapshot *Snapshot, memory *Memory, prepared []preparedCarrierStrike) []preparedCarrierStrike {
	if !s.marianasHistoricalJapanSnapshot(snapshot) {
		return prepared
	}
	counts := map[string]int{}
	mainPrepared := map[string]bool{}
	for _, item := range prepared {
		if item.candidate.coordinated {
			key := item.candidate.target.fleetID() + "@" + item.candidate.target.coord()
			counts[key] += marianasSelectedAttackers(item)
			if item.candidate.fleet.FleetID == "TG2" || item.candidate.fleet.FleetID == "TG3" {
				mainPrepared[key] = true
			}
		}
	}
	minimum := marianasJapanMinimumStrike
	urgent := false
	if memory != nil && memory.MarianasHistoricalJapan != nil && memory.MarianasHistoricalJapan.Phase == "breakthrough" {
		minimum = marianasJapanBreakthroughStrike
		if critical, ok := marianasJapanPrimaryObjective(snapshot, true); ok {
			urgent = critical.supplies >= critical.objective.Value || critical.supplies >= critical.objective.Value-marianasJapanCriticalSupplyBuffer || critical.eta > 0 && critical.eta-snapshot.Turn <= marianasJapanUrgentETA
		}
		if urgent {
			minimum = 1
		}
	}
	result := []preparedCarrierStrike{}
	for _, item := range prepared {
		if item.candidate.coordinated {
			key := item.candidate.target.fleetID() + "@" + item.candidate.target.coord()
			committed := memory != nil && memory.StrikePlan != nil && memory.StrikePlan.TargetFleetID == item.candidate.target.fleetID() && memory.StrikePlan.TargetCoord == item.candidate.target.coord()
			if item.candidate.fleet.FleetID == "TG4" && !mainPrepared[key] {
				result = append(result, item)
				continue
			}
			if counts[key] < minimum && !committed {
				continue
			}
		}
		result = append(result, item)
	}
	return result
}
