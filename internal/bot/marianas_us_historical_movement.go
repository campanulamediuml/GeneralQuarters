package bot

import (
	"strings"

	"generalquarters/internal/game"
)

func (s *HeuristicStrategy) newMarianasHistoricalUSMovementIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, fleetIndex int, carrier bool, previous MovementIntent) MovementIntent {
	role := s.assignment(fleet.FleetID).Role
	if role == "main" && carrier {
		return s.newMarianasHistoricalUSMainIntent(snapshot, memory, fleet, previous)
	}
	if role == "beach_support" && carrier {
		if memory != nil && memory.MarianasHistoricalUS != nil {
			previous.Objective = memory.MarianasHistoricalUS.Objective
		}
		return s.newBeachSupportIntent(snapshot, memory, fleet, previous)
	}
	if fleet.FleetID == "TF58.7" && !carrier {
		return s.newMarianasHistoricalUSBattlelineIntent(snapshot, memory, fleet, fleetIndex, previous)
	}
	return s.newMarianasMovementIntent(snapshot, memory, fleet, fleetIndex, carrier, previous)
}

func marianasUSMainHasAttackers(snapshot *Snapshot, fleetID string) bool {
	fleetByCarrier := carrierFleets(snapshot)
	for _, carrier := range snapshot.Aviation.Carriers {
		if fleetByCarrier[carrier.UnitID] != fleetID {
			continue
		}
		for _, aircraft := range carrier.Aircraft {
			if aircraft.Kind != "fighter" && aircraft.Kind != "recon" && !aircraft.Damaged {
				return true
			}
		}
	}
	return false
}

func (s *HeuristicStrategy) newMarianasHistoricalUSMainIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, previous MovementIntent) MovementIntent {
	objective := ""
	if memory != nil && memory.MarianasHistoricalUS != nil {
		objective = memory.MarianasHistoricalUS.Objective
	}
	station := s.assignment(fleet.FleetID).Area
	if station == "" {
		station = objective
	}
	intent := MovementIntent{Kind: movementScreen, Objective: objective, ReplanTurn: snapshot.Turn + 1}
	if carrierStrikeActive(snapshot, fleet.FleetID) {
		intent.Kind = movementManeuver
		intent.Destination = fleet.Coord
		return intent
	}
	if !marianasUSMainHasAttackers(snapshot, fleet.FleetID) || objective != "" && game.Distance(fleet.Coord, objective) > marianasUSHardLeash {
		intent.Kind = movementWithdraw
		intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
			target := objective
			if target == "" {
				target = station
			}
			return game.Distance(coord, target)*12 + marianasUSLeashPenalty(coord, objective)
		})
		return intent
	}
	target, hasTarget := marianasUSOperationTarget(snapshot, memory)
	if snapshot.Clock != nil && snapshot.Clock.Night {
		hasTarget = false
	}
	if !hasTarget || target.fleetID() == "" || game.Distance(fleet.Coord, target.coord()) > marianasUSJapanStrikeRadius {
		intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
			return game.Distance(coord, station)*10 + marianasUSLeashPenalty(coord, objective)
		})
		return intent
	}
	intent.TargetFleetID = target.fleetID()
	distance := game.Distance(fleet.Coord, target.coord())
	intent.Kind = movementApproach
	if distance <= marianasUSOwnStrikeRadius {
		intent.Kind = movementManeuver
	}
	desired := marianasUSOwnStrikeRadius - 2
	intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
		targetDistance := game.Distance(coord, target.coord())
		score := absInt(targetDistance-desired) * 14
		if targetDistance > marianasUSOwnStrikeRadius {
			score += (targetDistance - marianasUSOwnStrikeRadius) * 30
		}
		return score + marianasUSLeashPenalty(coord, objective)
	})
	return intent
}

func marianasUSRaiderThreat(snapshot *Snapshot, origin string) (game.FleetGroup, bool) {
	best := game.FleetGroup{}
	bestScore := 0
	for _, contact := range snapshot.Contacts() {
		if contact.ContactLevel < 2 || contact.ContactStaleTurns > 2 || fleetHasCarrierContact(contact) {
			continue
		}
		threatens := false
		for _, objective := range snapshot.Objectives {
			if objective.Kind == game.ObjectiveSupplies && objective.Faction == snapshot.Faction() && game.Distance(contact.Coord, objective.Coord) <= 8 {
				threatens = true
				break
			}
		}
		if !threatens {
			for _, own := range snapshot.OwnFleets() {
				_, transport, _ := fleetRole(own)
				if transport && game.Distance(contact.Coord, own.Coord) <= 6 {
					threatens = true
					break
				}
			}
		}
		if !threatens {
			continue
		}
		score := 1000 - game.Distance(origin, contact.Coord)
		if strings.HasPrefix(contact.FleetID, "TG5") {
			score += 500
		}
		if best.FleetID == "" || score > bestScore || score == bestScore && contact.FleetID < best.FleetID {
			best, bestScore = contact, score
		}
	}
	return best, best.FleetID != ""
}

func (s *HeuristicStrategy) newMarianasHistoricalUSBattlelineIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, fleetIndex int, previous MovementIntent) MovementIntent {
	if target, ok := marianasUSRaiderThreat(snapshot, fleet.Coord); ok {
		intent := s.newSurfaceInterceptIntent(snapshot, fleet, previous, target.FleetID, target.Coord)
		intent.Kind = movementBeachDefense
		intent.ReplanTurn = snapshot.Turn + 1
		if surfaceFleetCanEnter(snapshot, target.Coord) {
			intent.Destination = target.Coord
		}
		return intent
	}
	return s.newMarianasPatrolIntent(snapshot, fleet, fleetIndex, previous, s.islandScreenWaypoint(snapshot, fleetIndex))
}

func marianasUSHoldingCoord(snapshot *Snapshot, fleet game.FleetGroup, objective string) string {
	_, col, err := game.ParseCoord(objective)
	if err != nil {
		return fleet.Coord
	}
	best := ""
	bestScore := 0
	for _, coord := range movementCandidates(snapshot, objective, 8) {
		_, candidateCol, err := game.ParseCoord(coord)
		if err != nil || candidateCol <= col {
			continue
		}
		distance := game.Distance(coord, objective)
		if distance < 4 {
			continue
		}
		score := absInt(distance-6)*20 + game.Distance(fleet.Coord, coord)
		if best == "" || score < bestScore || score == bestScore && coord < best {
			best, bestScore = coord, score
		}
	}
	if best == "" {
		return fleet.Coord
	}
	return best
}

func marianasUSLandingDeadline(snapshot *Snapshot, fleet game.FleetGroup, objective marianasUSObjectiveState) int {
	holding := marianasUSHoldingCoord(snapshot, fleet, objective.objective.Coord)
	travel := fleetTravelTurns(fleet, game.Distance(holding, objective.objective.Coord))
	remaining := objective.objective.Value - objective.supplies
	if remaining <= 0 {
		remaining = 0
	}
	transportCount := 0
	for _, member := range fleet.Members {
		if member.Type == "TRS" && !member.Withdrawing {
			transportCount++
		}
	}
	if transportCount == 0 {
		return 360
	}
	waves := (remaining + transportCount - 1) / transportCount
	return 360 - travel - waves*6 - 4
}

func (s *HeuristicStrategy) marianasHistoricalUSTransportDestination(snapshot *Snapshot, fleet game.FleetGroup) string {
	objective := s.marianasUSFleetObjective(fleet.FleetID)
	if objective == "" {
		return ""
	}
	state := marianasUSObjectiveState{objective: game.Objective{Coord: objective}}
	for _, candidate := range s.marianasUSObjectiveStates(snapshot) {
		if candidate.objective.Coord == objective {
			state = candidate
			break
		}
	}
	_, surfaceThreat := marianasUSSurfaceThreat(snapshot, objective, 4)
	if fleet.Coord == objective && !state.surfaceThreat && !marianasUSIncomingAir(snapshot, fleet.Coord, 4) {
		return objective
	}
	deadline := minInt(marianasUSFinalLandingTurn, marianasUSLandingDeadline(snapshot, fleet, state))
	force := snapshot.Turn >= deadline && s.marianasUSAirCover(snapshot, objective)
	if snapshot.Turn >= marianasUSFinalLandingTurn+15 {
		force = true
	}
	if !surfaceThreat && (state.ready || force) {
		return objective
	}
	return marianasUSHoldingCoord(snapshot, fleet, objective)
}
