package bot

import (
	"strings"

	"generalquarters/internal/game"
)

func (s *HeuristicStrategy) marianasJapan() bool {
	return s.profile.Campaign == "marianas_japan"
}

func (s *HeuristicStrategy) marianasCampaign() bool {
	return s.marianasJapan() || s.profile.Campaign == "marianas_us"
}

func (s *HeuristicStrategy) assignment(fleetID string) FleetAssignment {
	if assignment, ok := s.profile.FleetAssignments[fleetID]; ok {
		return assignment
	}
	if s.coralJapan() {
		switch {
		case strings.HasPrefix(fleetID, "6S-s"):
			return FleetAssignment{Role: "surface_screen", Area: "2018", Objective: coralMoresbyCoord, EscortFleetID: "6DS"}
		case strings.HasPrefix(fleetID, "6DS-s"):
			return FleetAssignment{Role: "transport_reserve", Area: coralMoresbyCoord, Objective: coralMoresbyCoord}
		}
	}
	return FleetAssignment{}
}

func fleetHasDedicatedTransport(fleet game.FleetGroup) bool {
	for _, member := range fleet.Members {
		kind := strings.ToUpper(member.Type)
		if strings.Contains(kind, "TR") || kind == "AP" || kind == "AK" {
			return true
		}
	}
	return false
}

func fleetHasTransport(fleet game.FleetGroup) bool {
	if fleetHasDedicatedTransport(fleet) {
		return true
	}
	for _, member := range fleet.Members {
		if member.Card.Cargo > 0 {
			return true
		}
	}
	return false
}

func fleetHasCarrierContact(fleet game.FleetGroup) bool {
	for _, kind := range fleet.ContactCapitals {
		if kind == "carrier" {
			return true
		}
	}
	return false
}

func updateObjectiveEstimates(snapshot *Snapshot, memory *Memory) {
	snapshot.objectiveETAs = map[string]int{}
	for _, objective := range snapshot.Objectives {
		if objective.Kind == game.ObjectiveSupplies && objective.Faction != "" && objective.Faction != snapshot.Faction() {
			snapshot.objectiveETAs[objective.ID] = objectiveThresholdTurn(snapshot, memory, objective)
		}
	}
}

func objectiveThresholdTurn(snapshot *Snapshot, memory *Memory, objective game.Objective) int {
	required := objective.Value
	if required <= 0 {
		required = 1
	}
	supplies := snapshot.EnemyShoreSupplies[objective.Coord]
	if supplies >= required {
		return snapshot.Turn
	}
	transportCount := 0
	transportPresent := false
	for _, contact := range snapshot.Contacts() {
		if contact.Coord != objective.Coord || !fleetHasTransport(contact) {
			continue
		}
		transportPresent = true
		for _, member := range contact.Members {
			if strings.Contains(strings.ToUpper(member.Type), "TR") && member.Card.Cargo > 0 {
				transportCount++
			}
		}
	}
	if !transportPresent {
		return 0
	}
	if transportCount == 0 {
		transportCount = 1
	}
	waves := (required - supplies + transportCount - 1) / transportCount
	state := memory.Objectives[objective.ID]
	next := 0
	if state.LastUnloadTurn > 0 {
		next = state.LastUnloadTurn + 6
	} else if state.FirstTransportTurn > 0 {
		next = state.FirstTransportTurn + 5
	}
	if next <= snapshot.Turn {
		next = snapshot.Turn + 1
	}
	return next + (waves-1)*6
}

func nearestSupplyObjective(snapshot *Snapshot, origin string) (game.Objective, bool) {
	best := game.Objective{}
	bestScore := 0
	for _, objective := range snapshot.Objectives {
		if objective.Kind != game.ObjectiveSupplies || objective.Faction == snapshot.Faction() || snapshot.EnemyShoreSupplies[objective.Coord] <= 0 {
			continue
		}
		score := snapshot.EnemyShoreSupplies[objective.Coord]*10 - game.Distance(origin, objective.Coord)
		if supplies := snapshot.EnemyShoreSupplies[objective.Coord]; supplies >= objective.Value {
			score += 1000
		}
		if best.Coord == "" || score > bestScore || score == bestScore && objective.Coord < best.Coord {
			best = objective
			bestScore = score
		}
	}
	return best, best.Coord != ""
}
