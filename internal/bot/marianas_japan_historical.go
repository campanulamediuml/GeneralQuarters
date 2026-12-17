package bot

import (
	"sort"

	"generalquarters/internal/game"
)

const (
	marianasJapanUSStrikeRadius       = 9
	marianasJapanAdvantageDistance    = 10
	marianasJapanStrikeReserve        = 2
	marianasJapanNightDistance        = 17
	marianasJapanWarningETA           = 18
	marianasJapanBreakthroughETA      = 12
	marianasJapanUrgentETA            = 6
	marianasJapanMinimumStrike        = 8
	marianasJapanBreakthroughStrike   = 12
	marianasJapanCriticalSupplyBuffer = 8
)

type marianasJapanObjectiveState struct {
	objective        game.Objective
	supplies         int
	eta              int
	transportPresent bool
	warning          bool
	critical         bool
}

func (s *HeuristicStrategy) marianasHistoricalJapan() bool {
	return s.marianasJapan() && s.profile.Campaign == "marianas_japan"
}

func (s *HeuristicStrategy) marianasHistoricalJapanSnapshot(snapshot *Snapshot) bool {
	return s.marianasHistoricalJapan() && snapshot.Scenario.ID == "_marianas_historical"
}

func marianasJapanObjectiveStates(snapshot *Snapshot) []marianasJapanObjectiveState {
	states := []marianasJapanObjectiveState{}
	for _, objective := range snapshot.Objectives {
		if objective.Kind != game.ObjectiveSupplies || objective.Faction == "" || objective.Faction == snapshot.Faction() {
			continue
		}
		state := marianasJapanObjectiveState{
			objective: objective,
			supplies:  snapshot.EnemyShoreSupplies[objective.Coord],
			eta:       snapshot.objectiveETAs[objective.ID],
		}
		for _, contact := range snapshot.Contacts() {
			if contact.Coord == objective.Coord && contact.ContactLevel >= 2 && contact.ContactStaleTurns <= 4 && fleetHasTransport(contact) {
				state.transportPresent = true
				break
			}
		}
		required := objective.Value
		if required <= 0 {
			required = 1
		}
		remainingTurns := 0
		if state.eta > 0 {
			remainingTurns = state.eta - snapshot.Turn
		}
		state.warning = state.transportPresent || state.supplies > 0 || state.eta > 0 && remainingTurns <= marianasJapanWarningETA
		state.critical = state.supplies >= required || state.transportPresent && state.supplies >= required-marianasJapanCriticalSupplyBuffer || state.eta > 0 && remainingTurns <= marianasJapanBreakthroughETA
		states = append(states, state)
	}
	return states
}

func marianasJapanObjectiveUrgency(state marianasJapanObjectiveState, turn int) int {
	score := state.supplies * 20
	if state.transportPresent {
		score += 1000
	}
	if state.warning {
		score += 100000
	}
	if state.critical {
		score += 1000000
	}
	if state.supplies >= state.objective.Value && state.objective.Value > 0 {
		score += 500000
	}
	if state.eta > 0 {
		score += maxInt(0, 1000-state.eta+turn) * 10
	}
	return score
}

func marianasJapanPrimaryObjective(snapshot *Snapshot, criticalOnly bool) (marianasJapanObjectiveState, bool) {
	states := marianasJapanObjectiveStates(snapshot)
	best := marianasJapanObjectiveState{}
	bestScore := 0
	for _, state := range states {
		if !state.warning || criticalOnly && !state.critical {
			continue
		}
		score := marianasJapanObjectiveUrgency(state, snapshot.Turn)
		if best.objective.ID == "" || score > bestScore || score == bestScore && state.objective.ID < best.objective.ID {
			best, bestScore = state, score
		}
	}
	return best, best.objective.ID != ""
}

func marianasJapanCarrierCoversObjective(contact game.FleetGroup, objective marianasJapanObjectiveState) bool {
	return objective.objective.Coord != "" && fleetHasCarrierContact(contact) && game.Distance(contact.Coord, objective.objective.Coord) <= marianasJapanUSStrikeRadius+3
}

func marianasJapanFreshContact(contact game.FleetGroup) bool {
	return contact.Coord != "" && contact.ContactLevel >= 3 && contact.ContactStaleTurns <= 1
}

func marianasJapanAvailableCarrierAircraft(snapshot *Snapshot, fleetID string) []game.AirUnit {
	fleetByCarrier := carrierFleets(snapshot)
	available := []game.AirUnit{}
	for _, carrier := range snapshot.Aviation.Carriers {
		if !carrierAvailable(carrier) || fleetByCarrier[carrier.UnitID] != fleetID {
			continue
		}
		for _, aircraft := range carrier.Aircraft {
			if aircraft.TaskID != "" || aircraft.Damaged || aircraft.Maintenance > 0 || aircraft.Seaplane || !assignableStatus(aircraft.Status) || !carrierStrikeAircraft(aircraft.Kind) {
				continue
			}
			available = append(available, aircraft)
		}
	}
	return available
}

func marianasJapanMainFleetIDs(snapshot *Snapshot) []string {
	ids := []string{}
	for _, fleet := range snapshot.OwnFleets() {
		if fleet.FleetID == "TG2" || fleet.FleetID == "TG3" {
			ids = append(ids, fleet.FleetID)
		}
	}
	sort.Strings(ids)
	return ids
}

func marianasJapanMainFleet(snapshot *Snapshot) (game.FleetGroup, bool) {
	for _, id := range []string{"TG3", "TG2"} {
		for _, fleet := range snapshot.OwnFleets() {
			if fleet.FleetID == id {
				return fleet, true
			}
		}
	}
	return game.FleetGroup{}, false
}

func marianasJapanLockedTaskTarget(snapshot *Snapshot) (string, bool) {
	for _, task := range snapshot.Aviation.Tasks {
		if task.Kind != "attack" || task.Retired || task.FleetID != "TG2" && task.FleetID != "TG3" {
			continue
		}
		if target := airTaskTargetFleetID(&task); target != "" {
			return target, true
		}
	}
	return "", false
}

func (s *HeuristicStrategy) updateMarianasHistoricalJapanOperation(snapshot *Snapshot, memory *Memory) {
	if !s.marianasHistoricalJapanSnapshot(snapshot) || memory == nil {
		return
	}
	state := memory.MarianasHistoricalJapan
	if state == nil {
		state = &MarianasHistoricalJapanState{}
		memory.MarianasHistoricalJapan = state
	}
	*state = MarianasHistoricalJapanState{Phase: "search"}
	critical, hasCritical := marianasJapanPrimaryObjective(snapshot, true)
	objective, hasObjective := marianasJapanPrimaryObjective(snapshot, false)
	if hasCritical {
		state.Phase = "breakthrough"
		state.ObjectiveID = critical.objective.ID
		state.Objective = critical.objective.Coord
	} else if hasObjective {
		state.Phase = "assemble"
		state.ObjectiveID = objective.objective.ID
		state.Objective = objective.objective.Coord
	}
	main, ok := marianasJapanMainFleet(snapshot)
	if !ok {
		return
	}
	locked, hasLocked := marianasJapanLockedTaskTarget(snapshot)
	candidates := []game.FleetGroup{}
	for _, contact := range snapshot.Contacts() {
		if !marianasJapanFreshContact(contact) {
			continue
		}
		if hasLocked && contact.FleetID == locked {
			state.TargetFleetID = contact.FleetID
			state.TargetCoord = contact.Coord
			break
		}
		if fleetHasCarrierContact(contact) || hasCritical && contact.Coord == critical.objective.Coord && fleetHasTransport(contact) {
			candidates = append(candidates, contact)
		}
	}
	if state.TargetFleetID == "" {
		bestScore := -1 << 30
		for _, contact := range candidates {
			score := -game.Distance(main.Coord, contact.Coord) * 10
			if fleetHasCarrierContact(contact) {
				score += 1000
			}
			if hasCritical && marianasJapanCarrierCoversObjective(contact, critical) {
				score += 10000
			}
			if hasCritical && contact.Coord == critical.objective.Coord && fleetHasTransport(contact) {
				score += 8000
			}
			if !hasCritical && game.Distance(main.Coord, contact.Coord) > 20 {
				continue
			}
			if score > bestScore || score == bestScore && contact.FleetID < state.TargetFleetID {
				state.TargetFleetID, state.TargetCoord, bestScore = contact.FleetID, contact.Coord, score
			}
		}
	}
	if state.TargetFleetID == "" && hasCritical && critical.supplies > 0 {
		state.TargetCoord = critical.objective.Coord
	}
	if snapshot.Clock != nil && snapshot.Clock.Night {
		state.Phase = "night"
		return
	}
	if state.Phase == "breakthrough" || state.TargetFleetID == "" {
		return
	}
	distance := game.Distance(main.Coord, state.TargetCoord)
	if distance >= marianasJapanAdvantageDistance && distance <= marianasJapanUSStrikeRadius+marianasJapanStrikeReserve+2 {
		state.Phase = "advantage"
	} else if distance < marianasJapanAdvantageDistance {
		state.Phase = "counterstrike"
	}
}

func marianasJapanEmergencyTarget(snapshot *Snapshot, target strikeTarget) bool {
	critical, ok := marianasJapanPrimaryObjective(snapshot, true)
	if !ok {
		return false
	}
	if target.coord() == critical.objective.Coord {
		return true
	}
	return target.fleet.FleetID != "" && marianasJapanCarrierCoversObjective(target.fleet, critical)
}

func (s *HeuristicStrategy) marianasJapanStrikeRangeAllows(snapshot *Snapshot, aircraft game.AirUnit, distance int, target strikeTarget) bool {
	if !rangeAllows(aircraft, distance, target.kind()) {
		return false
	}
	margin := marianasJapanStrikeReserve
	if marianasJapanEmergencyTarget(snapshot, target) && (target.fleet.FleetID == "" || target.fleet.ContactLevel >= 4 && target.fleet.ContactStaleTurns == 0) {
		margin = 0
	}
	loadout, ok := botStrikeLoadout(aircraft, target.kind())
	if !ok {
		return false
	}
	radius := game.SortieRangeForTask(aircraft.BaseRange, loadout, "attack") / 2
	return distance <= maxInt(1, radius-margin)
}

func (s *HeuristicStrategy) marianasJapanAnyStrikeAircraftInRange(snapshot *Snapshot, aircraft []game.AirUnit, distance int, target strikeTarget) bool {
	if len(aircraft) == 0 {
		return true
	}
	hasAttacker := false
	for _, item := range aircraft {
		if item.Kind == "fighter" {
			continue
		}
		hasAttacker = true
		if s.marianasJapanStrikeRangeAllows(snapshot, item, distance, target) {
			return true
		}
	}
	if hasAttacker {
		return false
	}
	for _, item := range aircraft {
		if s.marianasJapanStrikeRangeAllows(snapshot, item, distance, target) {
			return true
		}
	}
	return false
}

func (s *HeuristicStrategy) marianasJapanFleetRadius(snapshot *Snapshot, fleetID string, longRangeOnly bool) int {
	fleetByCarrier := carrierFleets(snapshot)
	radius := 0
	for pass := 0; pass < 2; pass++ {
		for _, carrier := range snapshot.Aviation.Carriers {
			if fleetByCarrier[carrier.UnitID] != fleetID {
				continue
			}
			for _, aircraft := range carrier.Aircraft {
				if aircraft.Kind == "fighter" || longRangeOnly && aircraft.BaseRange < 23 {
					continue
				}
				if fleetID == "TG4" && !longRangeOnly && (pass == 0 && aircraft.BaseRange >= 23 || pass == 1 && aircraft.BaseRange < 23) {
					continue
				}
				loadout, ok := botStrikeLoadout(aircraft, game.StrikeTargetShip)
				if ok {
					radius = maxInt(radius, game.SortieRangeForTask(aircraft.BaseRange, loadout, "attack")/2-marianasJapanStrikeReserve)
				}
			}
		}
		if radius > 0 || longRangeOnly || fleetID != "TG4" {
			break
		}
	}
	return radius
}

func (s *HeuristicStrategy) selectMarianasHistoricalJapanStrikeTarget(snapshot *Snapshot, origin string, aircraft []game.AirUnit, role string, fleetsOnly bool) (strikeTarget, bool) {
	critical, hasCritical := marianasJapanPrimaryObjective(snapshot, true)
	warning, hasWarning := marianasJapanPrimaryObjective(snapshot, false)
	best := strikeTarget{}
	consider := func(candidate strikeTarget) {
		coord := candidate.coord()
		if coord == "" || origin == "" {
			return
		}
		distance := game.Distance(origin, coord)
		if !nightAllows(snapshot, distance) || !s.marianasJapanAnyStrikeAircraftInRange(snapshot, aircraft, distance, candidate) {
			return
		}
		candidate.score -= distance * 2
		if best.coord() == "" || candidate.score > best.score || candidate.score == best.score && candidate.coord() < best.coord() {
			best = candidate
		}
	}
	for _, fleet := range snapshot.Contacts() {
		if !marianasJapanFreshContact(fleet) {
			continue
		}
		score := s.marianasFleetTargetScore(snapshot, role, fleet)
		if hasCritical && marianasJapanCarrierCoversObjective(fleet, critical) {
			score += 5000000
		}
		if hasCritical && fleet.Coord == critical.objective.Coord && fleetHasTransport(fleet) {
			score += 4000000
			if role == "objective" {
				score += 3000000
			} else if role == "ground" {
				score += 1000000
			}
		}
		if hasWarning && marianasJapanCarrierCoversObjective(fleet, warning) {
			score += 1000000
		}
		if hasWarning && fleet.Coord == warning.objective.Coord && fleetHasTransport(fleet) && role != "main" {
			score += 2000000
		}
		consider(strikeTarget{fleet: fleet, score: score})
	}
	if fleetsOnly {
		return best, best.coord() != ""
	}
	for _, airfield := range snapshot.Airfields {
		if airfield.Coord == "" {
			continue
		}
		if airfield.Faction == snapshot.Faction() {
			supplies := snapshot.EnemyShoreSupplies[airfield.Coord]
			if supplies > 0 {
				score := 10000 + supplies*10
				if hasCritical && airfield.Coord == critical.objective.Coord {
					score += 3500000
				} else if hasWarning && airfield.Coord == warning.objective.Coord {
					score += 1500000
				}
				consider(strikeTarget{airfield: airfield, score: score, supplyClearance: true})
			}
			continue
		}
		if airfield.Type == game.AirfieldSeaplane || airfield.Strength < -5 {
			continue
		}
		consider(strikeTarget{airfield: airfield, score: 45 + airfield.Runways*4 + snapshot.EnemyBaseSupplies[airfield.Coord]*10})
	}
	return best, best.coord() != ""
}
