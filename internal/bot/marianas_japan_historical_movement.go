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

// marianasJapanStandoffBand 正面战术的站位：主力航母停在离目标 12-13 格，
// 自己带副油箱够得着（半径减 2 格回收余量），美军 9 格的打击半径够不着自己。
func marianasJapanStandoffBand(radius int) int {
	return minInt(13, maxInt(marianasJapanAdvantageDistance, radius-1))
}

// marianasJapanFlankGoal 迂回编队这一回合的航路点：先沿南路航线的下一个未过的点走，到位后守阵位。
func marianasJapanFlankGoal(fleet game.FleetGroup, anchor string) string {
	row, col, err := game.ParseCoord(fleet.Coord)
	if err != nil {
		return anchor
	}
	for _, waypoint := range marianasJapanFlankRoute {
		waypointRow, waypointCol, err := game.ParseCoord(waypoint)
		if err != nil || row < waypointRow-2 || col < waypointCol {
			return waypoint
		}
	}
	return anchor
}

// newMarianasJapanFlankIntent 南路迂回：三支航母编队沿关岛以南向东，到位后只打运输队和护航航母群，
// 放完两波后撤休整位；全程用危险图避开所有已知的美军航母大队。
func (s *HeuristicStrategy) newMarianasJapanFlankIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, previous MovementIntent, state *MarianasHistoricalJapanState) MovementIntent {
	anchor := marianasJapanFlankAnchors[fleet.FleetID]
	if anchor == "" {
		anchor = marianasJapanFlankRear[fleet.FleetID]
	}
	stage := "approach"
	if marianasJapanFlankRetiring(state, snapshot.Turn) {
		stage = "retire"
	} else if anchor != "" && game.Distance(fleet.Coord, anchor) <= marianasJapanFlankAnchorTolerance {
		stage = "strike"
	}
	state.FlankStage = stage
	goal := marianasJapanFlankGoal(fleet, anchor)
	if stage == "retire" {
		goal = marianasJapanFlankRear[fleet.FleetID]
	}
	intent := MovementIntent{Kind: movementApproach, Objective: anchor, Destination: goal, ReplanTurn: snapshot.Turn + 1}
	if stage == "retire" {
		intent.Kind = movementWithdraw
	}
	intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
		return game.Distance(coord, goal)*12 + marianasJapanCarrierDanger(snapshot, memory, coord, "")
	})
	return intent
}

func (s *HeuristicStrategy) newMarianasHistoricalJapanCarrierIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, previous MovementIntent) MovementIntent {
	role := s.assignment(fleet.FleetID).Role
	main := role == "main"
	radius := s.marianasJapanFleetRadius(snapshot, fleet.FleetID, main)
	physicalRadius := radius + marianasJapanStrikeReserve
	var state *MarianasHistoricalJapanState
	if memory != nil {
		state = memory.MarianasHistoricalJapan
	}
	if state != nil && state.Doctrine == "flank" {
		return s.newMarianasJapanFlankIntent(snapshot, memory, fleet, previous, state)
	}
	anchor := s.assignment(fleet.FleetID).Area
	objective := ""
	if state != nil {
		objective = state.Objective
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
	if state != nil {
		phase = state.Phase
	}
	breakthrough := phase == "breakthrough"
	intent := MovementIntent{Kind: movementPatrol, Objective: objective, ReplanTurn: snapshot.Turn + 1, TargetFleetID: target.fleetID()}
	danger := func(coord string) int {
		return marianasJapanCarrierDanger(snapshot, memory, coord, target.fleetID())
	}
	if main && radius == 0 {
		targetCoord := anchor
		if hasTarget {
			targetCoord = target.coord()
		}
		intent.Kind = movementWithdraw
		intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
			return absInt(game.Distance(coord, targetCoord)-marianasJapanNightDistance)*12 + marianasJapanStationPenalty(coord, anchor) + marianasJapanSurfaceThreatPenalty(snapshot, coord) + danger(coord)
		})
		return intent
	}
	if !hasTarget {
		// 还没有目标时停在离登陆岛 13 格外：美军航母大队就在岛边作业，贴近去等目标等于送上去。
		desired := minInt(radius, 8)
		if main {
			desired = minInt(radius, marianasJapanStandoffBand(radius)+1)
		}
		intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
			return absInt(game.Distance(coord, anchor)-desired)*12 + marianasJapanStationPenalty(coord, anchor) + marianasJapanSurfaceThreatPenalty(snapshot, coord) + danger(coord)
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
			return score + marianasJapanStationPenalty(coord, anchor) + marianasJapanSurfaceThreatPenalty(snapshot, coord) + danger(coord)
		})
		return intent
	}
	if main && distance <= physicalRadius && carrierStrikeActive(snapshot, fleet.FleetID) && danger(fleet.Coord) == 0 {
		intent.Kind = movementManeuver
		intent.Destination = fleet.Coord
		return intent
	}
	desired := minInt(radius, 8)
	if main {
		desired = marianasJapanStandoffBand(radius)
	}
	if distance > radius {
		intent.Kind = movementApproach
	} else {
		intent.Kind = movementManeuver
	}
	if main && !breakthrough && distance < marianasJapanAdvantageDistance && !marianasJapanMainStrikeReady(snapshot, target) {
		intent.Kind = movementWithdraw
	}
	intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
		targetDistance := game.Distance(coord, targetCoord)
		score := absInt(targetDistance-desired) * 14
		if targetDistance > physicalRadius {
			score += (targetDistance - physicalRadius) * 100
		}
		weight := 120
		if main && intent.Kind == movementWithdraw {
			weight = 500
		}
		// 所有已知的美军航母大队都按危险图避开，锁定的打击目标也不例外：只让到 11 格，不再贴脸。
		score += danger(coord) * weight / 120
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
