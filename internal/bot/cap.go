package bot

import (
	"sort"
	"strings"

	"generalquarters/internal/game"
)

type capKey struct {
	owner, definition, status string
}

func (s *HeuristicStrategy) planCAP(snapshot *Snapshot, used map[string]bool) []game.Order {
	if !serviceOpen(snapshot) {
		return nil
	}
	fleetByCarrier := carrierFleets(snapshot)
	carrierCounts := map[string]int{}
	for _, fleet := range snapshot.OwnFleets() {
		for index := range fleet.Members {
			if game.IsCarrier(&fleet.Members[index]) {
				carrierCounts[fleet.FleetID]++
			}
		}
	}
	current := map[string]int{}
	groups := map[capKey][]game.AirUnit{}
	for _, carrier := range snapshot.Aviation.Carriers {
		if !carrierAvailable(carrier) {
			continue
		}
		fleetID := fleetByCarrier[carrier.UnitID]
		for _, aircraft := range carrier.Aircraft {
			if aircraft.TaskKind == "cap" && !aircraft.CycleOptOut {
				current[fleetID]++
			}
			if aircraft.Kind != "fighter" || used[aircraft.ID] || aircraft.TaskID != "" || aircraft.Damaged || aircraft.Maintenance > 0 || !assignableStatus(aircraft.Status) {
				continue
			}
			key := capKey{owner: fleetID, definition: aircraft.DefinitionID, status: aircraft.Status}
			groups[key] = append(groups[key], aircraft)
		}
	}
	orders := []game.Order{}
	for key, aircraft := range groups {
		desired := carrierCounts[key.owner] * s.profile.CAPPerCarrier
		missing := desired - current[key.owner]
		if missing <= 0 {
			continue
		}
		if len(aircraft) > missing {
			aircraft = aircraft[:missing]
		}
		ids := carrierIDs(aircraft)
		orders = append(orders,
			game.Order{Type: "LAUNCH_CAP", AircraftIDs: ids},
			game.Order{Type: "SET_AIR_CYCLE", AircraftIDs: ids, Cycle: true},
		)
		reserveReadyLaunches(snapshot, ids)
		for _, id := range ids {
			used[id] = true
		}
		current[key.owner] += len(ids)
	}

	groundCurrent := map[string]int{}
	groundGroups := map[capKey][]game.AirUnit{}
	for _, aircraft := range snapshot.GroundAircraft {
		if aircraft.Faction != snapshot.Faction() || !groundAirfieldAvailable(snapshot, aircraft.CarrierID) {
			continue
		}
		if aircraft.TaskKind == "cap" && !aircraft.CycleOptOut {
			groundCurrent[aircraft.CarrierID]++
		}
		if aircraft.Kind != "fighter" || used[aircraft.ID] || aircraft.TaskID != "" || aircraft.Damaged || aircraft.Maintenance > 0 || !assignableStatus(aircraft.Status) {
			continue
		}
		key := capKey{owner: aircraft.CarrierID, definition: aircraft.DefinitionID, status: aircraft.Status}
		groundGroups[key] = append(groundGroups[key], aircraft)
	}
	for key, aircraft := range groundGroups {
		missing := 2 - groundCurrent[key.owner]
		if missing <= 0 {
			continue
		}
		if len(aircraft) > missing {
			aircraft = aircraft[:missing]
		}
		ids := groundIDs(aircraft)
		orders = append(orders,
			game.Order{Type: "LAUNCH_CAP", AircraftIDs: ids},
			game.Order{Type: "SET_AIR_CYCLE", AircraftIDs: ids, Cycle: true},
		)
		reserveReadyLaunches(snapshot, ids)
		for _, id := range ids {
			used[id] = true
		}
		groundCurrent[key.owner] += len(ids)
	}
	return orders
}

func planExistingCycles(snapshot *Snapshot) []game.Order {
	orders := []game.Order{}
	for _, task := range snapshot.Aviation.Tasks {
		if task.Kind != "cap" && task.Kind != "recon" {
			continue
		}
		ids := []string{}
		for _, aircraft := range task.Aircraft {
			if !aircraft.OnCycle && !aircraft.CycleOptOut {
				ids = append(ids, aircraft.ID)
			}
		}
		for _, batch := range batches(ids, 20) {
			orders = append(orders, game.Order{Type: "SET_AIR_CYCLE", AircraftIDs: batch, Cycle: true})
		}
	}
	for _, task := range snapshot.GroundTasks {
		if task.Kind != "cap" && task.Kind != "recon" {
			continue
		}
		ids := []string{}
		for _, aircraft := range task.Aircraft {
			if !aircraft.OnCycle && !aircraft.CycleOptOut {
				ids = append(ids, aircraft.ID)
			}
		}
		for _, batch := range batches(ids, 20) {
			orders = append(orders, game.Order{Type: "SET_AIR_CYCLE", AircraftIDs: batch, Cycle: true})
		}
	}
	return orders
}

func carrierIDs(aircraft []game.AirUnit) []string {
	ids := make([]string, 0, len(aircraft))
	for _, item := range aircraft {
		ids = append(ids, item.ID)
	}
	sort.Strings(ids)
	return ids
}

func groundIDs(aircraft []game.AirUnit) []string {
	ids := make([]string, 0, len(aircraft))
	for _, item := range aircraft {
		ids = append(ids, item.ID)
	}
	sort.Strings(ids)
	return ids
}

func batches(ids []string, size int) [][]string {
	sort.Strings(ids)
	result := [][]string{}
	for len(ids) > 0 {
		count := size
		if len(ids) < count {
			count = len(ids)
		}
		result = append(result, ids[:count])
		ids = ids[count:]
	}
	return result
}

func joinKey(parts ...string) string { return strings.Join(parts, "\x00") }
