package bot

import (
	"generalquarters/internal/game"
)

type flankCandidate struct {
	coord  string
	travel int
}

func (s *HeuristicStrategy) continueFlankRoute(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, intent MovementIntent) (MovementIntent, bool) {
	threatRadius := s.profile.OpposingStrikeRadius
	if threatRadius <= 0 {
		threatRadius = 7
	}
	if freshCarrierThreatNear(snapshot, fleet.Coord, threatRadius) {
		return intent, false
	}
	if intent.TargetFleetID != "" {
		contact, ok := memory.Contacts[intent.TargetFleetID]
		if !ok || contact.Coord == "" || snapshot.Turn-contact.LastSeenTurn > 6 || game.Distance(contact.Coord, intent.RouteGoal) > 6 {
			return intent, false
		}
	}
	return advanceRoute(snapshot, fleet, intent)
}

func advanceRoute(snapshot *Snapshot, fleet game.FleetGroup, intent MovementIntent) (MovementIntent, bool) {
	if intent.RouteGoal == "" || snapshot.Turn > intent.RouteUntil {
		return intent, false
	}
	carrier, _, _ := fleetRole(fleet)
	if !botCoordPassable(snapshot, intent.Destination, carrier) || !botCoordPassable(snapshot, intent.RouteGoal, carrier) {
		return intent, false
	}
	for _, waypoint := range intent.Waypoints {
		if !botCoordPassable(snapshot, waypoint, carrier) {
			return intent, false
		}
	}
	if fleet.Coord == intent.Destination {
		if len(intent.Waypoints) == 0 {
			return intent, false
		}
		intent.Destination = intent.Waypoints[0]
		intent.Waypoints = append([]string{}, intent.Waypoints[1:]...)
		duration := 12
		if intent.Kind == movementNightFlank {
			duration = 10
		}
		intent.RouteUntil = snapshot.Turn + duration
		intent.ReplanTurn = intent.RouteUntil
	}
	return intent, true
}

func (s *HeuristicStrategy) newCarrierFlankIntent(snapshot *Snapshot, fleet game.FleetGroup, fleetIndex int, contact estimatedContact, desired, minimum, maximum int) (MovementIntent, bool) {
	threatRadius := s.profile.OpposingStrikeRadius
	if threatRadius <= 0 {
		threatRadius = 7
	}
	if freshCarrierThreatNear(snapshot, fleet.Coord, threatRadius) {
		return MovementIntent{}, false
	}
	from := navigableDistances(snapshot, fleet.Coord, true)
	to := navigableDistances(snapshot, contact.coord, true)
	if _, ok := from[contact.coord]; !ok {
		return MovementIntent{}, false
	}
	preferred := s.preferredFlankSide(fleet.FleetID, fleetIndex, contact.coord)
	bestScore := int(^uint(0) >> 1)
	bestFirst, bestFinal := "", ""
	for _, side := range []int{preferred, -preferred} {
		firstCandidates := []flankCandidate{}
		finalCandidates := []flankCandidate{}
		for coord, travel := range from {
			if travel < 1 || travel > 4 || flankSide(fleet.Coord, contact.coord, coord) != side {
				continue
			}
			targetDistance, reachable := to[coord]
			if !reachable || targetDistance < minimum || targetDistance > maximum {
				continue
			}
			firstCandidates = append(firstCandidates, flankCandidate{coord: coord, travel: travel})
		}
		for coord, targetDistance := range to {
			if absInt(targetDistance-desired) > 1 || flankSide(fleet.Coord, contact.coord, coord) != side {
				continue
			}
			if _, reachable := from[coord]; !reachable {
				continue
			}
			finalCandidates = append(finalCandidates, flankCandidate{coord: coord, travel: targetDistance})
		}
		for _, first := range firstCandidates {
			for _, final := range finalCandidates {
				if first.coord == final.coord {
					continue
				}
				secondLeg := game.Distance(first.coord, final.coord)
				travel := first.travel + secondLeg
				if travel > game.Distance(fleet.Coord, final.coord)+8 {
					continue
				}
				score := travel*3 + absInt(final.travel-desired)*12
				score += s.carrierFlankThreatCost(snapshot, first.coord) + s.carrierFlankThreatCost(snapshot, final.coord)
				if side != preferred {
					score += 30
				}
				if score < bestScore || score == bestScore && (first.coord < bestFirst || first.coord == bestFirst && final.coord < bestFinal) {
					bestScore, bestFirst, bestFinal = score, first.coord, final.coord
				}
			}
		}
	}
	if bestFirst == "" || bestFinal == "" {
		return MovementIntent{}, false
	}
	return newFlankIntent(snapshot.Turn, contact.id, contact.coord, bestFirst, []string{bestFinal}, 12), true
}

func (s *HeuristicStrategy) newSurfaceFlankIntent(snapshot *Snapshot, fleet game.FleetGroup, fleetIndex int, target string) (MovementIntent, bool) {
	from := navigableDistances(snapshot, fleet.Coord, false)
	to := navigableDistances(snapshot, target, false)
	if _, ok := from[target]; !ok {
		return MovementIntent{}, false
	}
	preferred := s.preferredFlankSide(fleet.FleetID, fleetIndex, target)
	bestScore := int(^uint(0) >> 1)
	best := ""
	for _, side := range []int{preferred, -preferred} {
		for coord, targetTravel := range to {
			originTravel, reachable := from[coord]
			if !reachable || originTravel < 1 || targetTravel < 3 || targetTravel > 5 || flankSide(fleet.Coord, target, coord) != side {
				continue
			}
			score := originTravel*3 + targetTravel*2 + surfaceFlankThreatCost(snapshot, coord)
			if side != preferred {
				score += 20
			}
			if score < bestScore || score == bestScore && coord < best {
				bestScore, best = score, coord
			}
		}
	}
	if best == "" {
		return MovementIntent{}, false
	}
	return newFlankIntent(snapshot.Turn, "", target, best, []string{target}, 10), true
}

func newFlankIntent(turn int, targetID, goal, destination string, waypoints []string, duration int) MovementIntent {
	return MovementIntent{
		Kind:          movementFlank,
		Destination:   destination,
		TargetFleetID: targetID,
		ReplanTurn:    turn + duration,
		Waypoints:     waypoints,
		RouteGoal:     goal,
		RouteUntil:    turn + duration,
	}
}

func (s *HeuristicStrategy) preferredFlankSide(fleetID string, fleetIndex int, target string) int {
	switch fleetID {
	case "TG2", "TF58.1":
		return -1
	case "TG3", "TF58.2":
		return 1
	}
	area := s.assignment(fleetID).Area
	areaRow, _, areaErr := game.ParseCoord(area)
	targetRow, _, targetErr := game.ParseCoord(target)
	if areaErr == nil && targetErr == nil && areaRow != targetRow {
		if areaRow < targetRow {
			return -1
		}
		return 1
	}
	if fleetIndex%2 == 0 {
		return -1
	}
	return 1
}

func flankSide(origin, target, coord string) int {
	originRow, originCol, originErr := game.ParseCoord(origin)
	targetRow, targetCol, targetErr := game.ParseCoord(target)
	row, col, coordErr := game.ParseCoord(coord)
	if originErr != nil || targetErr != nil || coordErr != nil {
		return 0
	}
	cross := (targetCol-originCol)*(row-originRow) - (targetRow-originRow)*(col-originCol)
	if cross < 0 {
		return -1
	}
	if cross > 0 {
		return 1
	}
	return 0
}

func (s *HeuristicStrategy) carrierFlankThreatCost(snapshot *Snapshot, coord string) int {
	cost := 0
	for _, contact := range snapshot.Contacts() {
		if contact.ContactLevel < 3 || contact.ContactStaleTurns > 1 {
			continue
		}
		distance := game.Distance(coord, contact.Coord)
		if fleetHasCarrierContact(contact) {
			radius := s.profile.OpposingStrikeRadius
			if radius <= 0 {
				radius = 7
			}
			if distance <= radius {
				cost += (radius + 1 - distance) * 100
			}
		}
	}
	return cost
}

func surfaceFlankThreatCost(snapshot *Snapshot, coord string) int {
	cost := 0
	for _, contact := range snapshot.Contacts() {
		if contact.ContactLevel < 3 || contact.ContactStaleTurns > 1 || fleetHasTransport(contact) {
			continue
		}
		distance := game.Distance(coord, contact.Coord)
		if distance <= 3 {
			cost += (4 - distance) * 30
		}
	}
	return cost
}

func freshCarrierThreatNear(snapshot *Snapshot, coord string, radius int) bool {
	for _, contact := range snapshot.Contacts() {
		if contact.ContactLevel >= 3 && contact.ContactStaleTurns <= 1 && fleetHasCarrierContact(contact) && game.Distance(coord, contact.Coord) <= radius {
			return true
		}
	}
	return false
}

func botCoordPassable(snapshot *Snapshot, coord string, carrier bool) bool {
	row, col, err := game.ParseCoord(coord)
	if err != nil || row > snapshot.Map.Rows || col > snapshot.Map.Cols {
		return false
	}
	for _, cell := range snapshot.Map.Cells {
		if cell.Coord == coord && cell.Terrain != "" {
			return false
		}
	}
	if snapshot.Map.ReefEnclosed(coord) {
		return false
	}
	if carrier {
		for _, airfield := range snapshot.Airfields {
			if airfield.Coord == coord {
				return false
			}
		}
	}
	return true
}

func navigableDistances(snapshot *Snapshot, origin string, carrier bool) map[string]int {
	distances := map[string]int{origin: 0}
	queue := []string{origin}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		for _, next := range game.Neighbors(current) {
			if _, seen := distances[next]; seen || !botCoordPassable(snapshot, next, carrier) {
				continue
			}
			distances[next] = distances[current] + 1
			queue = append(queue, next)
		}
	}
	return distances
}
