package bot

import "generalquarters/internal/game"

func marianasJapanOperationTarget(snapshot *Snapshot, memory *Memory) (strikeTarget, bool) {
	if memory == nil || memory.MarianasHistoricalJapan == nil {
		return strikeTarget{}, false
	}
	state := memory.MarianasHistoricalJapan
	if state.TargetFleetID != "" {
		for _, contact := range snapshot.Contacts() {
			if contact.FleetID == state.TargetFleetID && contact.Coord != "" && contact.ContactStaleTurns <= 2 {
				return strikeTarget{fleet: contact}, true
			}
		}
	}
	if state.TargetCoord != "" {
		return strikeTarget{airfield: game.Airfield{Coord: state.TargetCoord}}, true
	}
	return strikeTarget{}, false
}

func marianasJapanNearestCarrierContact(snapshot *Snapshot, origin string) (game.FleetGroup, bool) {
	best := game.FleetGroup{}
	bestDistance := 0
	for _, contact := range snapshot.Contacts() {
		if !marianasJapanFreshContact(contact) || !fleetHasCarrierContact(contact) {
			continue
		}
		distance := game.Distance(origin, contact.Coord)
		if best.FleetID == "" || distance < bestDistance || distance == bestDistance && contact.FleetID < best.FleetID {
			best, bestDistance = contact, distance
		}
	}
	return best, best.FleetID != ""
}

func marianasJapanStationPenalty(coord, anchor string) int {
	if anchor == "" {
		return 0
	}
	return maxInt(0, game.Distance(coord, anchor)-20) * 25
}

func marianasJapanSurfaceThreatPenalty(snapshot *Snapshot, coord string) int {
	score := 0
	for _, contact := range snapshot.Contacts() {
		if !marianasJapanFreshContact(contact) || !contactHasBattleship(contact) {
			continue
		}
		distance := game.Distance(coord, contact.Coord)
		score += maxInt(0, closeThreatRadius-distance) * 300
	}
	return score
}

func (s *HeuristicStrategy) newMarianasHistoricalJapanCarrierIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, previous MovementIntent) MovementIntent {
	role := s.assignment(fleet.FleetID).Role
	main := role == "main"
	radius := s.marianasJapanFleetRadius(snapshot, fleet.FleetID, main)
	physicalRadius := radius + marianasJapanStrikeReserve
	anchor := s.assignment(fleet.FleetID).Area
	objective := ""
	if memory != nil && memory.MarianasHistoricalJapan != nil {
		objective = memory.MarianasHistoricalJapan.Objective
	}
	if objective != "" {
		anchor = objective
	} else if nearest, ok := nearestLandingObjective(snapshot, fleet.Coord); ok {
		anchor = nearest.Coord
	}
	target, hasTarget := marianasJapanOperationTarget(snapshot, memory)
	if !main {
		if objective != "" {
			target = strikeTarget{airfield: game.Airfield{Coord: objective}}
			hasTarget = true
		}
	} else if !hasTarget {
		if contact, ok := marianasJapanNearestCarrierContact(snapshot, fleet.Coord); ok {
			target = strikeTarget{fleet: contact}
			hasTarget = true
		}
	}
	phase := ""
	if memory != nil && memory.MarianasHistoricalJapan != nil {
		phase = memory.MarianasHistoricalJapan.Phase
	}
	breakthrough := phase == "breakthrough"
	intent := MovementIntent{Kind: movementPatrol, Objective: objective, ReplanTurn: snapshot.Turn + 1, TargetFleetID: target.fleetID()}
	if main && radius == 0 {
		targetCoord := anchor
		if hasTarget {
			targetCoord = target.coord()
		}
		intent.Kind = movementWithdraw
		intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
			return absInt(game.Distance(coord, targetCoord)-marianasJapanNightDistance)*12 + marianasJapanStationPenalty(coord, anchor) + marianasJapanSurfaceThreatPenalty(snapshot, coord)
		})
		return intent
	}
	if !hasTarget {
		desired := minInt(radius, 8)
		if main {
			desired = minInt(radius, 11)
		}
		intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
			return absInt(game.Distance(coord, anchor)-desired)*12 + marianasJapanStationPenalty(coord, anchor) + marianasJapanSurfaceThreatPenalty(snapshot, coord)
		})
		return intent
	}
	targetCoord := target.coord()
	intent.TargetFleetID = target.fleetID()
	distance := game.Distance(fleet.Coord, targetCoord)
	if snapshot.Clock != nil && snapshot.Clock.Night {
		intent.Kind = movementNightWithdraw
		intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
			score := absInt(game.Distance(coord, targetCoord)-marianasJapanNightDistance) * 12
			for _, contact := range snapshot.Contacts() {
				if marianasJapanFreshContact(contact) && fleetHasCarrierContact(contact) {
					threatDistance := game.Distance(coord, contact.Coord)
					score += maxInt(0, marianasJapanUSStrikeRadius-threatDistance) * 500
				}
			}
			return score + marianasJapanStationPenalty(coord, anchor) + marianasJapanSurfaceThreatPenalty(snapshot, coord)
		})
		return intent
	}
	if main && distance <= physicalRadius && carrierStrikeActive(snapshot, fleet.FleetID) {
		intent.Kind = movementManeuver
		intent.Destination = fleet.Coord
		return intent
	}
	desired := minInt(radius, 8)
	if main {
		desired = minInt(radius, 11)
	}
	if distance > radius {
		intent.Kind = movementApproach
		if main && distance > physicalRadius {
			desired = radius
		}
	} else {
		intent.Kind = movementManeuver
	}
	if main && !breakthrough && distance < marianasJapanAdvantageDistance && !marianasJapanMainStrikeReady(snapshot, target) {
		intent.Kind = movementWithdraw
		desired = minInt(radius, 11)
	}
	if breakthrough && main && distance <= physicalRadius {
		intent.Kind = movementManeuver
		desired = minInt(radius, maxInt(distance, marianasJapanAdvantageDistance))
	}
	intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
		targetDistance := game.Distance(coord, targetCoord)
		score := absInt(targetDistance-desired) * 14
		if targetDistance > physicalRadius {
			score += (targetDistance - physicalRadius) * 100
		}
		if !breakthrough || !main {
			for _, contact := range snapshot.Contacts() {
				if !marianasJapanFreshContact(contact) || !fleetHasCarrierContact(contact) {
					continue
				}
				threatDistance := game.Distance(coord, contact.Coord)
				if threatDistance < marianasJapanUSStrikeRadius {
					weight := 120
					if main && intent.Kind == movementWithdraw {
						weight = 500
					}
					score += (marianasJapanUSStrikeRadius - threatDistance) * weight
				}
			}
		}
		return score + marianasJapanStationPenalty(coord, anchor) + marianasJapanSurfaceThreatPenalty(snapshot, coord)
	})
	return intent
}

func marianasJapanMainStrikeReady(snapshot *Snapshot, target strikeTarget) bool {
	count := 0
	for _, fleetID := range marianasJapanMainFleetIDs(snapshot) {
		for _, aircraft := range marianasJapanAvailableCarrierAircraft(snapshot, fleetID) {
			if aircraft.Status != "ready" || aircraft.Kind == "fighter" {
				continue
			}
			distance := game.Distance(marianasJapanFleetCoord(snapshot, fleetID), target.coord())
			if rangeAllows(aircraft, distance, target.kind()) {
				count++
			}
		}
	}
	return count >= marianasJapanMinimumStrike
}

func marianasJapanFleetCoord(snapshot *Snapshot, fleetID string) string {
	for _, fleet := range snapshot.OwnFleets() {
		if fleet.FleetID == fleetID {
			return fleet.Coord
		}
	}
	return ""
}
