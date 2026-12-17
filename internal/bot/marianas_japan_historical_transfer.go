package bot

import (
	"sort"

	"generalquarters/internal/game"
)

type marianasJapanTransferGroup struct {
	destination string
	status      string
	aircraft    []game.AirUnit
}

func marianasJapanAirfieldUnderThreat(snapshot *Snapshot, airfield game.Airfield) bool {
	carrierNear := false
	for _, contact := range snapshot.Contacts() {
		if marianasJapanFreshContact(contact) && fleetHasCarrierContact(contact) && game.Distance(airfield.Coord, contact.Coord) <= marianasJapanUSStrikeRadius {
			carrierNear = true
			break
		}
	}
	if !carrierNear {
		return false
	}
	initialRunways := airfield.Runways
	if airfield.MaxStrength > 0 {
		initialRunways = maxInt(1, (airfield.MaxStrength+4)/5)
	}
	if airfield.Runways < initialRunways && airfield.Runways <= 1 {
		return true
	}
	for _, contact := range coralUSEnemyAirContacts(snapshot) {
		if !contact.Returning && contact.Coord != "" && enemyAirIsLarge(contact) && game.Distance(airfield.Coord, contact.Coord) <= 4 {
			return true
		}
	}
	return false
}

func marianasJapanAirfieldCapacity(snapshot *Snapshot, airfield game.Airfield) (int, int) {
	used := 0
	for _, aircraft := range snapshot.GroundAircraft {
		if aircraft.CarrierID == airfield.ID {
			used++
		}
	}
	capacity := airfield.HangarCapacity
	for _, status := range snapshot.GroundAir {
		if status.UnitID != airfield.ID {
			continue
		}
		used = status.HangarUsed
		capacity = status.HangarCapacity
		break
	}
	return used, capacity
}

func marianasJapanTransferDestination(snapshot *Snapshot, source game.Airfield, aircraft game.AirUnit, reserved map[string]int) (game.Airfield, bool) {
	best := game.Airfield{}
	bestScore := 0
	for _, destination := range snapshot.Airfields {
		if destination.ID == source.ID || destination.Faction != source.Faction || destination.Coord == "" || destination.Runways <= 0 || !destination.HardensFor(aircraft.Kind, aircraft.Seaplane) || marianasJapanAirfieldUnderThreat(snapshot, destination) {
			continue
		}
		distance := game.Distance(source.Coord, destination.Coord)
		if distance > game.SortieRangeForTask(aircraft.BaseRange, game.LoadoutTank, "transfer") {
			continue
		}
		used, capacity := marianasJapanAirfieldCapacity(snapshot, destination)
		if capacity > 0 && used+reserved[destination.ID] >= capacity {
			continue
		}
		threatened := false
		for _, contact := range snapshot.Contacts() {
			if marianasJapanFreshContact(contact) && fleetHasCarrierContact(contact) && game.Distance(destination.Coord, contact.Coord) <= marianasJapanUSStrikeRadius {
				threatened = true
				break
			}
		}
		if threatened {
			continue
		}
		score := -distance
		if score > bestScore || best.ID == "" || score == bestScore && destination.ID < best.ID {
			best, bestScore = destination, score
		}
	}
	return best, best.ID != ""
}

func marianasHistoricalJapanGroundCAPDesired(snapshot *Snapshot, airfieldID string) int {
	critical, ok := marianasJapanPrimaryObjective(snapshot, true)
	if !ok {
		return 2
	}
	for _, airfield := range snapshot.Airfields {
		if airfield.ID == airfieldID && airfield.Coord == critical.objective.Coord {
			return 4
		}
	}
	return 2
}

func (s *HeuristicStrategy) planMarianasHistoricalJapanTransfers(snapshot *Snapshot, used map[string]bool) []game.Order {
	if !s.marianasHistoricalJapanSnapshot(snapshot) || !serviceOpen(snapshot) {
		return nil
	}
	airfields := map[string]game.Airfield{}
	for _, airfield := range snapshot.Airfields {
		airfields[airfield.ID] = airfield
	}
	groups := map[string]*marianasJapanTransferGroup{}
	reserved := map[string]int{}
	for _, aircraft := range snapshot.GroundAircraft {
		source, ok := airfields[aircraft.CarrierID]
		if !ok || source.Faction != snapshot.Faction() || source.Runways <= 0 || !marianasJapanAirfieldUnderThreat(snapshot, source) {
			continue
		}
		if used[aircraft.ID] || aircraft.TaskID != "" || aircraft.Damaged || aircraft.Maintenance > 0 || !assignableStatus(aircraft.Status) {
			continue
		}
		destination, ok := marianasJapanTransferDestination(snapshot, source, aircraft, reserved)
		if !ok {
			continue
		}
		distance := game.Distance(source.Coord, destination.Coord)
		if snapshot.Clock != nil && snapshot.Clock.NightInTurns >= 0 && snapshot.Clock.NightInTurns < distance+6 {
			continue
		}
		key := joinKey(aircraft.CarrierID, destination.ID, aircraft.Status)
		group := groups[key]
		if group == nil {
			group = &marianasJapanTransferGroup{destination: destination.Coord, status: aircraft.Status}
			groups[key] = group
		}
		if len(group.aircraft) >= 6 {
			continue
		}
		group.aircraft = append(group.aircraft, aircraft)
		reserved[destination.ID]++
	}
	keys := make([]string, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	orders := []game.Order{}
	for _, key := range keys {
		group := groups[key]
		sort.Slice(group.aircraft, func(i, j int) bool { return group.aircraft[i].ID < group.aircraft[j].ID })
		ids := groundIDs(group.aircraft)
		orders = append(orders, game.Order{Type: "LAUNCH_TRANSFER", AircraftIDs: ids, Coord: group.destination})
		for _, id := range ids {
			used[id] = true
		}
	}
	return orders
}
