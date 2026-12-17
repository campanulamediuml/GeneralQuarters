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
	if !serviceOpen(snapshot) || snapshot.Clock != nil && snapshot.Clock.Night {
		return nil
	}
	if s.coralJapan() || s.midwayJapan() || s.marianasHistoricalUSSnapshot(snapshot) {
		return s.planEscortCarrierCover(snapshot, used)
	}
	if !s.marianasJapan() {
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
		// 距离、机型都相同时必须按舰队再分胜负：groups 是 map，遍历顺序每次不同，
		// sort.Slice 又不稳定，同分候选的先后就会随机，同一存档两次规划选中的战斗机不一样。
		if candidates[i].key.definition != candidates[j].key.definition {
			return candidates[i].key.definition < candidates[j].key.definition
		}
		if candidates[i].key.owner != candidates[j].key.owner {
			return candidates[i].key.owner < candidates[j].key.owner
		}
		return candidates[i].key.status < candidates[j].key.status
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

func (s *HeuristicStrategy) planEscortCarrierCover(snapshot *Snapshot, used map[string]bool) []game.Order {
	fleetByCarrier := carrierFleets(snapshot)
	ownByID := map[string]game.FleetGroup{}
	for _, fleet := range snapshot.OwnFleets() {
		ownByID[fleet.FleetID] = fleet
	}
	orders := []game.Order{}
	for _, escortCarrier := range snapshot.OwnFleets() {
		assignment := s.assignment(escortCarrier.FleetID)
		if assignment.Role != "escort_carrier" && assignment.Role != "landing_support" || assignment.EscortFleetID == "" {
			continue
		}
		protectedID := assignment.EscortFleetID
		if s.coralJapan() {
			protectedID = coralJapanCoveredTransportID(snapshot, protectedID)
		}
		protected, ok := ownByID[protectedID]
		if !ok {
			continue
		}
		if _, _, withdrawing := fleetRole(protected); withdrawing {
			continue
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
			continue
		}
		distance := game.Distance(escortCarrier.Coord, protected.Coord)
		groups := map[capKey][]game.AirUnit{}
		for _, carrier := range snapshot.Aviation.Carriers {
			if !carrierAvailable(carrier) || fleetByCarrier[carrier.UnitID] != escortCarrier.FleetID {
				continue
			}
			for _, aircraft := range carrier.Aircraft {
				if aircraft.Kind != "fighter" || used[aircraft.ID] || aircraft.TaskID != "" || aircraft.Damaged || aircraft.Maintenance > 0 || !assignableStatus(aircraft.Status) {
					continue
				}
				rangeWithTank := game.SortieRangeForTask(aircraft.BaseRange, game.LoadoutTank, "cover")
				if distance > rangeWithTank/2-2 || !s.waveNightSafe(snapshot, distance, nil, nil) {
					continue
				}
				key := capKey{owner: escortCarrier.FleetID, definition: aircraft.DefinitionID, status: aircraft.Status}
				groups[key] = append(groups[key], aircraft)
			}
		}
		keys := capKeysFor(groups, escortCarrier.FleetID)
		sort.SliceStable(keys, func(i, j int) bool {
			left := groups[keys[i]][0]
			right := groups[keys[j]][0]
			if left.AirCombat != right.AirCombat {
				return left.AirCombat > right.AirCombat
			}
			if left.BaseRange != right.BaseRange {
				return left.BaseRange > right.BaseRange
			}
			return keys[i].status < keys[j].status
		})
		for _, key := range keys {
			if missing <= 0 {
				break
			}
			aircraft := groups[key]
			if len(aircraft) > missing {
				aircraft = aircraft[:missing]
			}
			ids := carrierIDs(aircraft)
			orders = append(orders,
				game.Order{Type: "LAUNCH_COVER", AircraftIDs: ids, Coord: protected.Coord},
				game.Order{Type: "SET_AIR_CYCLE", AircraftIDs: ids, Cycle: true},
			)
			reserveReadyLaunches(snapshot, ids)
			for _, id := range ids {
				used[id] = true
			}
			missing -= len(ids)
		}
	}
	return orders
}
