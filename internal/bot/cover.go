package bot

import (
	"sort"

	"generalquarters/internal/game"
)

type surfaceCoverGroup struct {
	key      capKey
	origin   string
	aircraft []game.AirUnit
}

func (s *HeuristicStrategy) planSurfaceCover(snapshot *Snapshot, memory *Memory, used map[string]bool) []game.Order {
	if !s.marianasJapan() || !serviceOpen(snapshot) || snapshot.Clock != nil && snapshot.Clock.Night {
		return nil
	}
	var protected *game.FleetGroup
	for index := range snapshot.Fleets {
		fleet := &snapshot.Fleets[index]
		if fleet.Faction == snapshot.Faction() && s.assignment(fleet.FleetID).Role == "surface" {
			protected = fleet
			break
		}
	}
	if protected == nil {
		return nil
	}
	intent := memory.Movements[protected.FleetID]
	if !intent.Kind.needsSurfaceCover() {
		return nil
	}
	protectedIDs := map[string]bool{}
	for _, member := range protected.Members {
		protectedIDs[member.ID] = true
	}
	current := 0
	for _, tasks := range [][]game.AirTask{snapshot.Aviation.Tasks, snapshot.GroundTasks} {
		for _, task := range tasks {
			if task.Kind != "cover" || task.Retired {
				continue
			}
			for _, aircraft := range task.Aircraft {
				if protectedIDs[aircraft.CoverUnitID] || task.TargetCoord == protected.Coord {
					current++
				}
			}
		}
	}
	missing := 2 - current
	if missing <= 0 {
		return nil
	}
	fleetByCarrier := carrierFleets(snapshot)
	fleetCoords := map[string]string{}
	for _, fleet := range snapshot.OwnFleets() {
		fleetCoords[fleet.FleetID] = fleet.Coord
	}
	groups := map[capKey][]game.AirUnit{}
	for _, carrier := range snapshot.Aviation.Carriers {
		if !carrierAvailable(carrier) {
			continue
		}
		fleetID := fleetByCarrier[carrier.UnitID]
		for _, aircraft := range carrier.Aircraft {
			if aircraft.Kind != "fighter" || used[aircraft.ID] || aircraft.TaskID != "" || aircraft.Damaged || aircraft.Maintenance > 0 || !assignableStatus(aircraft.Status) {
				continue
			}
			key := capKey{owner: fleetID, definition: aircraft.DefinitionID, status: aircraft.Status}
			groups[key] = append(groups[key], aircraft)
		}
	}
	candidates := []surfaceCoverGroup{}
	for key, aircraft := range groups {
		origin := fleetCoords[key.owner]
		distance := game.Distance(origin, protected.Coord)
		rangeWithTank := game.SortieRangeForTask(aircraft[0].BaseRange, game.LoadoutTank, "cover")
		if distance > rangeWithTank/2-2 || !s.waveNightSafe(snapshot, distance, nil, nil) {
			continue
		}
		candidates = append(candidates, surfaceCoverGroup{key: key, origin: origin, aircraft: aircraft})
	}
	sort.Slice(candidates, func(i, j int) bool {
		left := game.Distance(candidates[i].origin, protected.Coord)
		right := game.Distance(candidates[j].origin, protected.Coord)
		if left != right {
			return left < right
		}
		return candidates[i].key.definition < candidates[j].key.definition
	})
	for _, candidate := range candidates {
		ids := carrierIDs(candidate.aircraft)
		if len(ids) > missing {
			ids = ids[:missing]
		}
		orders := []game.Order{
			{Type: "LAUNCH_COVER", AircraftIDs: ids, Coord: protected.Coord},
			{Type: "SET_AIR_CYCLE", AircraftIDs: ids, Cycle: true},
		}
		reserveReadyLaunches(snapshot, ids)
		for _, id := range ids {
			used[id] = true
		}
		return orders
	}
	return nil
}
