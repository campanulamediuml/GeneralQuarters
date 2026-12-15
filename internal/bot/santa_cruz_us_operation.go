package bot

import (
	"sort"
	"strings"

	"generalquarters/internal/game"
)

const santaCruzUSAssemblyArea = "4647"

func (s *HeuristicStrategy) planSantaCruzUSAssembly(snapshot *Snapshot) ([]game.Order, bool) {
	if snapshot.Phase != game.PhaseDeploy {
		return nil, false
	}
	fleets := map[string]game.FleetGroup{}
	for _, fleet := range snapshot.OwnFleets() {
		fleets[fleet.FleetID] = fleet
	}
	tf16, has16 := fleets["TF16"]
	tf17, has17 := fleets["TF17"]
	tf64, has64 := fleets["TF64"]
	if !has16 || !has17 || !has64 {
		return nil, false
	}

	common := map[string]int{}
	for _, fleetID := range []string{"TF16", "TF17", "TF64"} {
		seen := map[string]bool{}
		for _, coord := range fleets[fleetID].LegalMoves {
			if !seen[coord] {
				common[coord]++
				seen[coord] = true
			}
		}
	}
	assembly := ""
	bestScore := int(^uint(0) >> 1)
	for coord, count := range common {
		if count != 3 {
			continue
		}
		score := game.Distance(coord, santaCruzUSAssemblyArea)
		if score < bestScore || score == bestScore && coord < assembly {
			assembly, bestScore = coord, score
		}
	}
	if assembly == "" {
		return nil, false
	}

	orders := []game.Order{}
	for _, fleetID := range []string{"TF16", "TF17", "TF64"} {
		fleet := fleets[fleetID]
		if fleet.Coord != assembly {
			orders = append(orders, game.Order{Type: "SET_MOVE", UnitID: fleet.ID, Coord: assembly})
		}
	}

	assignments := map[string]string{}
	mainCount := 0
	for _, member := range tf16.Members {
		if member.Strength > 0 {
			assignments[member.ID] = "TF16"
			mainCount++
		}
	}
	hornetMembers := append([]game.Unit(nil), tf17.Members...)
	sort.Slice(hornetMembers, func(i, j int) bool {
		iDD := strings.EqualFold(hornetMembers[i].Type, "DD")
		jDD := strings.EqualFold(hornetMembers[j].Type, "DD")
		if iDD != jDD {
			return !iDD
		}
		return hornetMembers[i].ID < hornetMembers[j].ID
	})
	for _, member := range hornetMembers {
		if member.Strength <= 0 {
			continue
		}
		if mainCount < 20 {
			assignments[member.ID] = "TF16"
			mainCount++
		} else {
			assignments[member.ID] = "TF64"
		}
	}
	for _, member := range tf64.Members {
		if member.Strength > 0 {
			assignments[member.ID] = "TF64"
		}
	}
	orders = append(orders, game.Order{Type: "REORGANIZE_HEX", Coord: assembly, Assignments: assignments})
	return orders, true
}
