package bot

import (
	"generalquarters/internal/game"
)

func (s *HeuristicStrategy) marianasHistoricalUSFleetTargetScore(snapshot *Snapshot, role string, fleet game.FleetGroup) int {
	score := 20 + fleet.ContactLevel*12 - fleet.ContactStaleTurns*12
	for _, capital := range fleet.ContactCapitals {
		score += s.profile.TargetValues[capital]
	}
	objective := ""
	if primary, ok := s.marianasUSPrimaryObjective(snapshot); ok {
		objective = primary.objective.Coord
	}
	nearObjective := objective != "" && game.Distance(fleet.Coord, objective) <= 8
	if role != "main" {
		priority := 1000000
		if !fleetHasCarrierContact(fleet) && nearObjective {
			priority = 5000000
		} else if fleet.FleetID == "TG4" && nearObjective {
			priority = 4500000
		} else if fleetHasCarrierContact(fleet) && nearObjective {
			priority = 4000000
		}
		return priority + score
	}
	priority := 1000000
	switch fleet.FleetID {
	case "TG3":
		priority = 5000000
	case "TG2":
		priority = 4000000
	case "TG4":
		priority = 2000000
		if nearObjective {
			priority = 3000000
		}
	default:
		if fleetHasCarrierContact(fleet) {
			priority = 2500000
		} else if nearObjective {
			priority = 2000000
		}
	}
	return priority + score
}

func (s *HeuristicStrategy) filterMarianasHistoricalUSStrikeWaves(snapshot *Snapshot, memory *Memory, prepared []preparedCarrierStrike) []preparedCarrierStrike {
	if !s.marianasHistoricalUSSnapshot(snapshot) {
		return prepared
	}
	counts := map[string]int{}
	for _, item := range prepared {
		if s.assignment(item.candidate.fleet.FleetID).Role == "main" {
			key := item.candidate.target.fleetID() + "@" + item.candidate.target.coord()
			counts[key] += marianasSelectedAttackers(item)
		}
	}
	result := []preparedCarrierStrike{}
	for _, item := range prepared {
		if s.assignment(item.candidate.fleet.FleetID).Role != "main" {
			result = append(result, item)
			continue
		}
		key := item.candidate.target.fleetID() + "@" + item.candidate.target.coord()
		committed := memory != nil && memory.StrikePlan != nil && memory.StrikePlan.TargetFleetID == item.candidate.target.fleetID() && memory.StrikePlan.TargetCoord == item.candidate.target.coord()
		if counts[key] < marianasUSMinimumMainStrike && !committed {
			continue
		}
		result = append(result, item)
	}
	return result
}
