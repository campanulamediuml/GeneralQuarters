package bot

import (
	"math"
	"strconv"
	"strings"

	"generalquarters/internal/game"
)

type estimatedContact struct {
	id    string
	coord string
	stale int
	value int
}

func (s *HeuristicStrategy) planMovement(snapshot *Snapshot, memory *Memory) []game.Order {
	if memory.Movements == nil {
		memory.Movements = map[string]MovementIntent{}
	}
	orders := []game.Order{}
	for fleetIndex, fleet := range snapshot.OwnFleets() {
		carrier, transport, withdrawing := fleetRole(fleet)
		if withdrawing {
			continue
		}
		engagement := "advantage"
		if carrier {
			engagement = "avoid"
		}
		if transport {
			engagement = "avoid"
			destination := s.profile.ObjectiveAreas[snapshot.Faction()]
			if assignment := s.assignment(fleet.FleetID); assignment.Area != "" {
				destination = assignment.Area
			}
			if destination == "" {
				destination = mapCenter(snapshot.Map)
			}
			if destination != "" && fleet.Coord != destination && fleet.Destination != destination {
				orders = append(orders, game.Order{Type: "SET_AUTO_NAV", UnitID: fleet.ID, Coord: destination, Engagement: engagement})
			}
			continue
		}

		intent, exists := memory.Movements[fleet.FleetID]
		if s.marianasJapan() && s.assignment(fleet.FleetID).Role == "surface" && !carrier {
			intent = s.newMarianasSurfaceIntent(snapshot, memory, fleet, fleetIndex, intent)
			memory.Movements[fleet.FleetID] = intent
		} else {
			routeActive := false
			if exists && intent.RouteGoal != "" {
				intent, routeActive = s.continueFlankRoute(snapshot, memory, fleet, intent)
				exists = routeActive
				if routeActive {
					memory.Movements[fleet.FleetID] = intent
				}
			}
			if !exists || !routeActive && (snapshot.Turn >= intent.ReplanTurn || intent.Destination == "") {
				intent = s.newMovementIntent(snapshot, memory, fleet, fleetIndex, carrier, intent)
				memory.Movements[fleet.FleetID] = intent
			}
		}
		if intent.Destination != "" && fleet.Coord != intent.Destination && fleet.Destination != intent.Destination {
			orders = append(orders, game.Order{Type: "SET_AUTO_NAV", UnitID: fleet.ID, Coord: intent.Destination, Engagement: engagement})
		}
	}
	return orders
}

func (s *HeuristicStrategy) newMovementIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, fleetIndex int, carrier bool, previous MovementIntent) MovementIntent {
	if s.marianasCampaign() {
		return s.newMarianasMovementIntent(snapshot, memory, fleet, fleetIndex, carrier, previous)
	}
	contact := bestMovementContact(snapshot, memory, fleet)
	intent := MovementIntent{ReplanTurn: snapshot.Turn + 5}
	if contact.id != "" {
		intent.TargetFleetID = contact.id
	}
	if contact.id != "" && carrier {
		radius := s.fleetStrikeRadius(snapshot, fleet.FleetID)
		desired := maxInt(4, radius-2)
		distance := game.Distance(fleet.Coord, contact.coord)
		intent.Kind = movementManeuver
		if distance > radius {
			intent.Kind = movementApproach
			desired = maxInt(3, radius-1)
		} else if distance < maxInt(3, radius/2) {
			intent.Kind = movementWithdraw
			desired = radius
		}
		intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
			return absInt(game.Distance(coord, contact.coord)-desired) * 12
		})
		return intent
	}
	if contact.id != "" {
		intent.Kind = movementScreen
		protected := nearestFriendlyTransport(snapshot, fleet)
		if protected == "" {
			protected = nearestFriendlyCarrier(snapshot, fleet)
		}
		if protected != "" {
			intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
				return absInt(game.Distance(coord, protected)-2)*6 + game.Distance(coord, contact.coord)*3
			})
		} else {
			intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
				return game.Distance(coord, contact.coord) * 5
			})
		}
		return intent
	}
	if !carrier {
		if transport := nearestFriendlyTransport(snapshot, fleet); transport != "" {
			intent.Kind = movementEscort
			intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
				return absInt(game.Distance(coord, transport)-2) * 8
			})
			return intent
		}
	}
	if carrier {
		if transport := nearestFriendlyTransport(snapshot, fleet); transport != "" {
			intent.Kind = movementSupport
			intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
				return absInt(game.Distance(coord, transport)-5) * 8
			})
			return intent
		}
	}

	intent.Kind = movementPatrol
	waypoint := s.patrolWaypoint(snapshot, fleetIndex)
	intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
		return game.Distance(coord, waypoint) * 8
	})
	return intent
}

func (s *HeuristicStrategy) newMarianasMovementIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, fleetIndex int, carrier bool, previous MovementIntent) MovementIntent {
	assignment := s.assignment(fleet.FleetID)
	if assignment.Role == "surface" && !carrier {
		return s.newMarianasSurfaceIntent(snapshot, memory, fleet, fleetIndex, previous)
	}
	if s.marianasJapan() && carrier {
		if intent, ok := s.newJapaneseCarrierIntent(snapshot, fleet, fleetIndex, previous); ok {
			return intent
		}
	}
	if (assignment.Role == "beach_support" || assignment.Role == "landing_support") && carrier {
		return s.newBeachSupportIntent(snapshot, fleet, previous)
	}
	if assignment.Role == "surface_patrol" && !carrier {
		return s.newSurfacePatrolIntent(snapshot, memory, fleet, fleetIndex, previous)
	}
	contact := estimatedContact{}
	if assignment.Role == "main" {
		if target, ok := s.selectStrikeTargetForRole(snapshot, fleet.Coord, nil, assignment.Role); ok {
			contact = estimatedContact{id: target.fleet.FleetID, coord: target.coord(), stale: target.fleet.ContactStaleTurns}
		}
	}
	if assignment.Role == "objective" {
		bestScore := int(^uint(0) >> 1)
		for _, enemy := range snapshot.Contacts() {
			if !fleetHasTransport(enemy) || enemy.ContactLevel < 3 || enemy.ContactStaleTurns > 1 {
				continue
			}
			score := game.Distance(fleet.Coord, enemy.Coord) + enemy.ContactStaleTurns*4
			if score < bestScore {
				contact = estimatedContact{id: enemy.FleetID, coord: enemy.Coord}
				bestScore = score
			}
		}
		if contact.id == "" {
			if objective, ok := nearestSupplyObjective(snapshot, fleet.Coord); ok {
				contact = estimatedContact{id: "objective:" + objective.ID, coord: objective.Coord}
			}
		}
	}
	if contact.id == "" && assignment.Role != "objective" {
		contact = bestMovementContact(snapshot, memory, fleet)
	}
	intent := MovementIntent{ReplanTurn: snapshot.Turn + 5, TargetFleetID: contact.id}
	if contact.id != "" && carrier {
		radius := s.fleetStrikeRadius(snapshot, fleet.FleetID)
		desired := maxInt(4, radius-2)
		withdrawBelow := maxInt(3, radius/2)
		if s.marianasJapan() && s.profile.OpposingStrikeRadius > 0 && radius > s.profile.OpposingStrikeRadius {
			desired = minInt(radius, maxInt(desired, s.profile.OpposingStrikeRadius+2))
			withdrawBelow = minInt(radius-1, maxInt(withdrawBelow, s.profile.OpposingStrikeRadius+2))
		}
		distance := game.Distance(fleet.Coord, contact.coord)
		intent.Kind = movementManeuver
		if snapshot.Clock != nil && snapshot.Clock.Night {
			intent.Kind = movementWithdraw
			desired = radius + 4
		} else if distance > radius {
			intent.Kind = movementApproach
			desired = maxInt(3, radius-1)
		} else if distance < withdrawBelow {
			intent.Kind = movementWithdraw
			desired = maxInt(radius, desired)
		}
		if intent.Kind != movementWithdraw && carrierStrikeActive(snapshot, fleet.FleetID) {
			intent.Kind = movementManeuver
			intent.Destination = fleet.Coord
			intent.ReplanTurn = snapshot.Turn + 1
			return intent
		}
		if assignment.Role == "main" && intent.Kind != movementWithdraw && contact.stale <= 1 && distance <= radius+4 {
			if flank, ok := s.newCarrierFlankIntent(snapshot, fleet, fleetIndex, contact, desired, withdrawBelow, radius+2); ok {
				return flank
			}
		}
		intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
			return absInt(game.Distance(coord, contact.coord)-desired) * 12
		})
		return intent
	}
	intent.Kind = movementPatrol
	waypoint := assignment.Area
	if waypoint == "" {
		waypoint = s.patrolWaypoint(snapshot, fleetIndex)
	}
	waypoints := movementCandidates(snapshot, waypoint, 1)
	if len(waypoints) > 0 {
		waypoint = waypoints[(snapshot.Turn/8+fleetIndex)%len(waypoints)]
	}
	intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
		return game.Distance(coord, waypoint) * 8
	})
	return intent
}

func (s *HeuristicStrategy) newJapaneseCarrierIntent(snapshot *Snapshot, fleet game.FleetGroup, fleetIndex int, previous MovementIntent) (MovementIntent, bool) {
	objective, ok := nearestSupplyObjective(snapshot, fleet.Coord)
	if !ok {
		objective, ok = nearestLandingObjective(snapshot, fleet.Coord)
	}
	if !ok {
		return MovementIntent{}, false
	}
	radius := s.fleetStrikeRadius(snapshot, fleet.FleetID)
	safeDistance := s.profile.OpposingStrikeRadius + 2
	if safeDistance <= 0 {
		safeDistance = 7
	}
	threats := []game.FleetGroup{}
	withdrawing := false
	for _, contact := range snapshot.Contacts() {
		if contact.ContactLevel < 3 || contact.ContactStaleTurns > 1 || !fleetHasCarrierContact(contact) {
			continue
		}
		threats = append(threats, contact)
		if game.Distance(fleet.Coord, contact.Coord) < safeDistance {
			withdrawing = true
		}
	}
	distance := game.Distance(fleet.Coord, objective.Coord)
	kind := movementManeuver
	if distance > radius {
		kind = movementApproach
	}
	if withdrawing {
		kind = movementWithdraw
	}
	if !withdrawing && distance <= radius && carrierStrikeActive(snapshot, fleet.FleetID) {
		return MovementIntent{Kind: movementManeuver, Destination: fleet.Coord, ReplanTurn: snapshot.Turn + 1, Objective: objective.Coord}, true
	}
	if distance > radius && !withdrawing {
		desired := maxInt(4, radius-2)
		if flank, ok := s.newCarrierFlankIntent(snapshot, fleet, fleetIndex, estimatedContact{coord: objective.Coord}, desired, 2, maxInt(radius, distance)); ok {
			return flank, true
		}
	}
	intent := MovementIntent{Kind: kind, ReplanTurn: snapshot.Turn + 2, Objective: objective.Coord}
	intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
		beachDistance := game.Distance(coord, objective.Coord)
		score := beachDistance * 3
		if beachDistance > radius {
			score += (beachDistance - radius) * 80
		}
		for _, threat := range threats {
			threatDistance := game.Distance(coord, threat.Coord)
			if threatDistance < safeDistance {
				score += (safeDistance - threatDistance) * 600
			}
		}
		return score
	})
	return intent, true
}

func (s *HeuristicStrategy) newBeachSupportIntent(snapshot *Snapshot, fleet game.FleetGroup, previous MovementIntent) MovementIntent {
	target := ""
	if previous.Kind == movementBeachSupport && ownLandingObjective(snapshot, previous.Objective) {
		target = previous.Objective
	}
	if target == "" {
		target = s.beachSupportObjective(snapshot, fleet)
	}
	if target == "" {
		target = s.assignment(fleet.FleetID).Area
	}
	if previous.Kind == movementBeachSupport && previous.Objective == target && previous.Destination != "" && botCoordPassable(snapshot, previous.Destination, true) && game.Distance(previous.Destination, target) <= 4 {
		return MovementIntent{Kind: movementBeachSupport, Destination: previous.Destination, ReplanTurn: snapshot.Turn + 3, Objective: target}
	}
	intent := MovementIntent{Kind: movementBeachSupport, ReplanTurn: snapshot.Turn + 3, Objective: target}
	intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
		distance := game.Distance(coord, target)
		return absInt(distance-3)*10 + maxInt(0, distance-4)*100
	})
	return intent
}

func ownLandingObjective(snapshot *Snapshot, coord string) bool {
	if coord == "" {
		return false
	}
	for _, objective := range snapshot.Objectives {
		if objective.Coord == coord && objective.Kind == game.ObjectiveSupplies && objective.Faction == snapshot.Faction() {
			return true
		}
	}
	return false
}

func (s *HeuristicStrategy) beachSupportObjective(snapshot *Snapshot, fleet game.FleetGroup) string {
	assignment := s.assignment(fleet.FleetID)
	if assignment.Objective != "" {
		return assignment.Objective
	}
	best := ""
	bestScore := int(^uint(0) >> 1)
	for _, candidate := range snapshot.OwnFleets() {
		_, transport, withdrawing := fleetRole(candidate)
		if !transport || withdrawing {
			continue
		}
		objective := s.assignment(candidate.FleetID).Objective
		if objective == "" {
			continue
		}
		score := game.Distance(fleet.Coord, candidate.Coord)
		if score < bestScore || score == bestScore && objective < best {
			best, bestScore = objective, score
		}
	}
	if best != "" {
		return best
	}
	for _, objective := range snapshot.Objectives {
		if objective.Kind != game.ObjectiveSupplies || objective.Faction != snapshot.Faction() {
			continue
		}
		score := game.Distance(fleet.Coord, objective.Coord)
		if snapshot.ShoreSupplies[objective.Coord] > 0 {
			score -= 1000
		}
		if score < bestScore || score == bestScore && objective.Coord < best {
			best, bestScore = objective.Coord, score
		}
	}
	return best
}

func (s *HeuristicStrategy) newSurfacePatrolIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, fleetIndex int, previous MovementIntent) MovementIntent {
	contact := bestMovementContact(snapshot, memory, fleet)
	if contact.id != "" && contact.stale <= 1 && game.Distance(fleet.Coord, contact.coord) <= 8 && !carrierThreatNear(snapshot, contact.coord, 0) {
		return MovementIntent{Kind: movementSurfaceIntercept, TargetFleetID: contact.id, ReplanTurn: snapshot.Turn + 2, Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
			return game.Distance(coord, contact.coord) * 8
		})}
	}
	return s.newMarianasPatrolIntent(snapshot, fleet, fleetIndex, previous, s.patrolWaypoint(snapshot, fleetIndex))
}

func (s *HeuristicStrategy) newMarianasPatrolIntent(snapshot *Snapshot, fleet game.FleetGroup, fleetIndex int, previous MovementIntent, waypoint string) MovementIntent {
	if waypoint == "" {
		waypoint = s.assignment(fleet.FleetID).Area
	}
	waypoints := movementCandidates(snapshot, waypoint, 1)
	if len(waypoints) > 0 {
		waypoint = waypoints[(snapshot.Turn/8+fleetIndex)%len(waypoints)]
	}
	return MovementIntent{Kind: movementPatrol, ReplanTurn: snapshot.Turn + 3, Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
		return game.Distance(coord, waypoint) * 8
	})}
}

func nearbyCarrierPursuitIntent(snapshot *Snapshot, fleet game.FleetGroup) (MovementIntent, bool) {
	best := game.FleetGroup{}
	bestMain := false
	bestDistance := 0
	for _, contact := range snapshot.Contacts() {
		if contact.ContactLevel < 3 || contact.ContactStaleTurns != 0 || !fleetHasCarrierContact(contact) {
			continue
		}
		main := mainCarrierFleet(contact.FleetID)
		radius := 2
		if main {
			radius = 1
		}
		distance := game.Distance(fleet.Coord, contact.Coord)
		if distance > radius {
			continue
		}
		if best.FleetID == "" || main && !bestMain || main == bestMain && (distance < bestDistance || distance == bestDistance && contact.FleetID < best.FleetID) {
			best, bestMain, bestDistance = contact, main, distance
		}
	}
	if best.FleetID == "" {
		return MovementIntent{}, false
	}
	return MovementIntent{Kind: movementCarrierPursuit, Destination: best.Coord, TargetFleetID: best.FleetID, ReplanTurn: snapshot.Turn}, true
}

func (s *HeuristicStrategy) newMarianasSurfaceIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, fleetIndex int, previous MovementIntent) MovementIntent {
	if pursuit, ok := nearbyCarrierPursuitIntent(snapshot, fleet); ok {
		return pursuit
	}
	night := snapshot.Clock == nil || snapshot.Clock.Night || snapshot.Clock.NightInTurns < 0
	if night && dawnApproaching(snapshot, 6) {
		return s.newSurfaceWithdrawIntent(snapshot, memory, fleet, previous, movementDawnWithdraw)
	}
	target := s.marianasSurfaceTarget(snapshot, fleet, previous, night)
	if target != "" && (night || surfaceApproachWindow(snapshot, fleet, target)) {
		return s.newSurfaceRaidIntent(snapshot, fleet, fleetIndex, previous, target)
	}
	if target == "" && night {
		return s.newSurfaceWithdrawIntent(snapshot, memory, fleet, previous, movementNightWithdraw)
	}
	if carrier, ok := nearestKnownMainCarrierCoord(snapshot, memory, fleet.Coord); ok && game.Distance(fleet.Coord, carrier) < 12 {
		return s.newSurfaceWithdrawIntent(snapshot, memory, fleet, previous, movementDayWithdraw)
	}
	if target == "" {
		if objective, ok := nearestLandingObjective(snapshot, fleet.Coord); ok {
			target = objective.Coord
		}
	}
	if target != "" {
		return s.newSurfaceDayScreenIntent(snapshot, fleet, previous, target)
	}
	return s.newSurfaceWithdrawIntent(snapshot, memory, fleet, previous, movementDayScreen)
}

func (s *HeuristicStrategy) marianasSurfaceTarget(snapshot *Snapshot, fleet game.FleetGroup, previous MovementIntent, night bool) string {
	if night {
		if target := lockedNightSurfaceTarget(snapshot, fleet, previous); target != "" {
			return target
		}
	}
	best := ""
	bestScore := int(^uint(0) >> 1)
	for _, contact := range snapshot.Contacts() {
		if !fleetHasTransport(contact) || contact.ContactLevel < 3 || contact.ContactStaleTurns > 1 || !night && mainCarrierThreatNear(snapshot, contact.Coord, 8) {
			continue
		}
		score := game.Distance(fleet.Coord, contact.Coord) + contact.ContactStaleTurns*4
		if score < bestScore {
			best, bestScore = contact.Coord, score
		}
	}
	if best != "" {
		return best
	}
	if objective, ok := nearestSurfaceRaidObjective(snapshot, fleet.Coord); ok && (night || !mainCarrierThreatNear(snapshot, objective.Coord, 8)) {
		return objective.Coord
	}
	return ""
}

func (s *HeuristicStrategy) newSurfaceRaidIntent(snapshot *Snapshot, fleet game.FleetGroup, fleetIndex int, previous MovementIntent, target string) MovementIntent {
	if previous.Kind == movementNightFlank && previous.RouteGoal == target {
		if continued, active := advanceRoute(snapshot, fleet, previous); active {
			return continued
		}
	}
	if game.Distance(fleet.Coord, target) > 2 {
		if flank, ok := s.newSurfaceFlankIntent(snapshot, fleet, fleetIndex, target); ok {
			flank.Kind = movementNightFlank
			return flank
		}
	}
	return MovementIntent{Kind: movementNightIntercept, Destination: target, ReplanTurn: snapshot.Turn}
}

func nearestLandingObjective(snapshot *Snapshot, origin string) (game.Objective, bool) {
	best := game.Objective{}
	bestDistance := 999
	for _, objective := range snapshot.Objectives {
		if objective.Kind != game.ObjectiveSupplies || objective.Faction == snapshot.Faction() || objective.Coord == "" {
			continue
		}
		if distance := game.Distance(origin, objective.Coord); distance < bestDistance || distance == bestDistance && objective.Coord < best.Coord {
			best, bestDistance = objective, distance
		}
	}
	return best, best.Coord != ""
}

func (s *HeuristicStrategy) newSurfaceDayScreenIntent(snapshot *Snapshot, fleet game.FleetGroup, previous MovementIntent, target string) MovementIntent {
	carrierCoord, carrierID := nearestFriendlyCarrierFleet(snapshot, fleet)
	coverRadius := coverRadiusForFleet(snapshot, carrierID)
	intent := MovementIntent{Kind: movementDayScreen, ReplanTurn: snapshot.Turn + 3}
	intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
		score := absInt(game.Distance(coord, target)-5) * 8
		if carrierCoord != "" && coverRadius > 0 {
			score += maxInt(0, game.Distance(coord, carrierCoord)-coverRadius) * 20
		}
		return score
	})
	return intent
}

func nearestSurfaceRaidObjective(snapshot *Snapshot, origin string) (game.Objective, bool) {
	best := game.Objective{}
	bestScore := int(^uint(0) >> 1)
	for _, objective := range snapshot.Objectives {
		required := objective.Value
		if required <= 0 {
			required = 40
		}
		if objective.Kind != game.ObjectiveSupplies || objective.Faction == snapshot.Faction() || snapshot.EnemyShoreSupplies[objective.Coord] < required {
			continue
		}
		score := game.Distance(origin, objective.Coord)*10 - snapshot.EnemyShoreSupplies[objective.Coord]
		if best.Coord == "" || score < bestScore || score == bestScore && objective.Coord < best.Coord {
			best, bestScore = objective, score
		}
	}
	return best, best.Coord != ""
}

func nearestKnownMainCarrierCoord(snapshot *Snapshot, memory *Memory, origin string) (string, bool) {
	best := ""
	bestDistance := 999
	seen := map[string]bool{}
	for _, contact := range snapshot.Contacts() {
		if contact.ContactLevel < 3 || !fleetHasCarrierContact(contact) || !mainCarrierFleet(contact.FleetID) {
			continue
		}
		seen[contact.FleetID] = true
		if distance := game.Distance(origin, contact.Coord); distance < bestDistance || distance == bestDistance && contact.Coord < best {
			best, bestDistance = contact.Coord, distance
		}
	}
	if memory != nil {
		for id, contact := range memory.Contacts {
			if seen[id] || contact.ContactLevel < 3 || !mainCarrierFleet(id) || snapshot.Turn-contact.LastSeenTurn > 12 {
				continue
			}
			carrier := false
			for _, kind := range contact.ContactCapitals {
				carrier = carrier || kind == "carrier"
			}
			if !carrier {
				continue
			}
			coord := estimateContactCoord(contact, snapshot.Turn)
			if distance := game.Distance(origin, coord); distance < bestDistance || distance == bestDistance && coord < best {
				best, bestDistance = coord, distance
			}
		}
	}
	return best, best != ""
}

func (s *HeuristicStrategy) newSurfaceWithdrawIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, previous MovementIntent, kind MovementKind) MovementIntent {
	assignment := s.assignment(fleet.FleetID)
	threat, _ := nearestKnownMainCarrierCoord(snapshot, memory, fleet.Coord)
	carrierCoord, carrierID := nearestFriendlyCarrierFleet(snapshot, fleet)
	coverRadius := coverRadiusForFleet(snapshot, carrierID)
	intent := MovementIntent{Kind: kind, ReplanTurn: snapshot.Turn + 2}
	intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
		score := game.Distance(coord, assignment.Area) * 2
		if threat != "" {
			score -= game.Distance(coord, threat) * 30
		}
		if carrierCoord != "" && coverRadius > 0 {
			score += maxInt(0, game.Distance(coord, carrierCoord)-coverRadius) * 20
		}
		return score
	})
	return intent
}

func surfaceApproachWindow(snapshot *Snapshot, fleet game.FleetGroup, target string) bool {
	if snapshot.Clock == nil {
		return true
	}
	if current, ok := clockMinutes(snapshot.Clock.Time); ok {
		return current >= 16*60
	}
	travelTurns := fleetTravelTurns(fleet, game.Distance(fleet.Coord, target))
	return travelTurns >= snapshot.Clock.NightInTurns
}

func dawnApproaching(snapshot *Snapshot, margin int) bool {
	if snapshot.Clock == nil || !snapshot.Clock.Night {
		return false
	}
	current, okCurrent := clockMinutes(snapshot.Clock.Time)
	dawn, okDawn := clockMinutes(snapshot.Clock.LaunchStart)
	if !okCurrent || !okDawn {
		return false
	}
	delta := dawn - current
	if delta <= 0 {
		delta += 24 * 60
	}
	turnMinutes := snapshot.Clock.TurnMinutes
	if turnMinutes <= 0 {
		turnMinutes = 20
	}
	return (delta+turnMinutes-1)/turnMinutes <= margin
}

func clockMinutes(value string) (int, bool) {
	parts := strings.SplitN(value, ":", 2)
	if len(parts) != 2 {
		return 0, false
	}
	hour, hourErr := strconv.Atoi(parts[0])
	minute, minuteErr := strconv.Atoi(parts[1])
	if hourErr != nil || minuteErr != nil || hour < 0 || hour > 23 || minute < 0 || minute > 59 {
		return 0, false
	}
	return hour*60 + minute, true
}

func lockedNightSurfaceTarget(snapshot *Snapshot, fleet game.FleetGroup, previous MovementIntent) string {
	if previous.Kind != movementNightFlank && previous.Kind != movementNightIntercept {
		return ""
	}
	target := previous.RouteGoal
	if target == "" {
		target = previous.Destination
	}
	if target == "" || fleet.Coord == target || !botCoordPassable(snapshot, target, false) {
		return ""
	}
	for _, objective := range snapshot.Objectives {
		if objective.Coord != target || objective.Kind != game.ObjectiveSupplies {
			continue
		}
		required := objective.Value
		if required <= 0 {
			required = 40
		}
		if objective.Faction != snapshot.Faction() && snapshot.EnemyShoreSupplies[target] >= required {
			return target
		}
		return ""
	}
	for _, contact := range snapshot.Contacts() {
		if contact.Coord == target && fleetHasTransport(contact) && contact.ContactLevel >= 3 && contact.ContactStaleTurns <= 6 {
			return target
		}
	}
	return ""
}

func mainCarrierFleet(fleetID string) bool {
	return fleetID == "TF58.1" || fleetID == "TF58.2" || fleetID == "TF58.4"
}

func mainCarrierThreatNear(snapshot *Snapshot, coord string, radius int) bool {
	for _, contact := range snapshot.Contacts() {
		if mainCarrierFleet(contact.FleetID) && contact.ContactLevel >= 3 && fleetHasCarrierContact(contact) && game.Distance(coord, contact.Coord) <= radius {
			return true
		}
	}
	return false
}

func carrierThreatNear(snapshot *Snapshot, coord string, radius int) bool {
	for _, contact := range snapshot.Contacts() {
		if contact.ContactLevel >= 3 && fleetHasCarrierContact(contact) && game.Distance(coord, contact.Coord) <= radius {
			return true
		}
	}
	return false
}

func fleetTravelTurns(fleet game.FleetGroup, distance int) int {
	if distance <= 0 {
		return 0
	}
	knots := fleet.MoveKnots
	if knots <= 0 {
		knots = 18
	}
	return (distance*75 + knots - 1) / knots
}

func nearestFriendlyCarrierFleet(snapshot *Snapshot, own game.FleetGroup) (string, string) {
	bestCoord, bestID := "", ""
	bestDistance := 999
	for _, fleet := range snapshot.OwnFleets() {
		if fleet.FleetID == own.FleetID {
			continue
		}
		carrier, _, _ := fleetRole(fleet)
		if !carrier {
			continue
		}
		if distance := game.Distance(own.Coord, fleet.Coord); distance < bestDistance {
			bestCoord, bestID, bestDistance = fleet.Coord, fleet.FleetID, distance
		}
	}
	return bestCoord, bestID
}

func carrierStrikeActive(snapshot *Snapshot, fleetID string) bool {
	for _, task := range snapshot.Aviation.Tasks {
		if task.FleetID == fleetID && task.Kind == "attack" && !task.Retired && task.AirborneCount > 0 {
			return true
		}
	}
	return false
}

func coverRadiusForFleet(snapshot *Snapshot, fleetID string) int {
	if fleetID == "" {
		return 0
	}
	fleetByCarrier := carrierFleets(snapshot)
	radius := 0
	for _, carrier := range snapshot.Aviation.Carriers {
		if fleetByCarrier[carrier.UnitID] != fleetID {
			continue
		}
		for _, aircraft := range carrier.Aircraft {
			if aircraft.Kind != "fighter" {
				continue
			}
			rangeWithTank := game.SortieRangeForTask(aircraft.BaseRange, game.LoadoutTank, "cover")
			radius = maxInt(radius, rangeWithTank/2-2)
		}
	}
	return maxInt(0, radius)
}

func (s *HeuristicStrategy) scoredMovementDestination(snapshot *Snapshot, fleet game.FleetGroup, previous MovementIntent, score func(string) int) string {
	best, bestScore := fleet.Coord, int(^uint(0)>>1)
	carrier, _, _ := fleetRole(fleet)
	airfields := map[string]bool{}
	if carrier {
		for _, airfield := range snapshot.Airfields {
			airfields[airfield.Coord] = true
		}
	}
	for _, coord := range movementCandidates(snapshot, fleet.Coord, 6) {
		if airfields[coord] {
			continue
		}
		travel := game.Distance(fleet.Coord, coord)
		candidateScore := score(coord) + travel*2
		if coord == fleet.Coord && fleet.Coord == previous.Destination {
			candidateScore += 10
		}
		if candidateScore < bestScore || (candidateScore == bestScore && coord < best) {
			best, bestScore = coord, candidateScore
		}
	}
	return best
}

func bestMovementContact(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup) estimatedContact {
	best := estimatedContact{}
	bestScore := -1 << 30
	for id, contact := range memory.Contacts {
		if contact.Coord == "" || contact.ContactLevel < 1 {
			continue
		}
		stale := maxInt(0, snapshot.Turn-contact.LastSeenTurn)
		if stale > 12 {
			continue
		}
		coord := estimateContactCoord(contact, snapshot.Turn)
		value := 20 + contact.ContactLevel*10
		for _, capital := range contact.ContactCapitals {
			switch capital {
			case "carrier":
				value += 100
			case "battleship":
				value += 45
			case "heavy_cruiser":
				value += 20
			}
		}
		score := value - stale*8 - game.Distance(fleet.Coord, coord)
		if score > bestScore || (score == bestScore && id < best.id) {
			best = estimatedContact{id: id, coord: coord, stale: stale, value: value}
			bestScore = score
		}
	}
	return best
}

func estimateContactCoord(contact ContactMemory, turn int) string {
	coord := contact.Coord
	if coord == "" || contact.Heading == "" {
		return coord
	}
	stale := maxInt(0, turn-contact.LastSeenTurn)
	knots := contact.MoveKnots
	if knots <= 0 {
		knots = 18
	}
	steps := minInt(6, int(math.Round(float64(stale*knots)/75)))
	for i := 0; i < steps; i++ {
		next := stepHeading(coord, contact.Heading)
		if next == "" {
			break
		}
		coord = next
	}
	return coord
}

func stepHeading(coord, heading string) string {
	for _, neighbor := range game.Neighbors(coord) {
		if headingBetween(coord, neighbor) == heading {
			return neighbor
		}
	}
	return ""
}

func (s *HeuristicStrategy) fleetStrikeRadius(snapshot *Snapshot, fleetID string) int {
	fleetByCarrier := carrierFleets(snapshot)
	radius := 0
	for _, carrier := range snapshot.Aviation.Carriers {
		if fleetByCarrier[carrier.UnitID] != fleetID {
			continue
		}
		for _, aircraft := range carrier.Aircraft {
			if aircraft.Kind != "dive_bomber" && aircraft.Kind != "torpedo_bomber" {
				continue
			}
			loadout, ok := botStrikeLoadout(aircraft, game.StrikeTargetShip)
			if ok {
				radius = maxInt(radius, game.SortieRangeForTask(aircraft.BaseRange, loadout, "attack")/2)
			}
		}
	}
	if radius == 0 {
		return 7
	}
	return radius
}

func nearestFriendlyCarrier(snapshot *Snapshot, own game.FleetGroup) string {
	best, bestDistance := "", 999
	for _, fleet := range snapshot.OwnFleets() {
		if fleet.FleetID == own.FleetID {
			continue
		}
		carrier, _, _ := fleetRole(fleet)
		if !carrier {
			continue
		}
		if distance := game.Distance(own.Coord, fleet.Coord); distance < bestDistance {
			best, bestDistance = fleet.Coord, distance
		}
	}
	return best
}

func nearestFriendlyTransport(snapshot *Snapshot, own game.FleetGroup) string {
	best, bestDistance := "", 999
	for _, fleet := range snapshot.OwnFleets() {
		if fleet.FleetID == own.FleetID {
			continue
		}
		_, transport, withdrawing := fleetRole(fleet)
		if !transport || withdrawing {
			continue
		}
		if distance := game.Distance(own.Coord, fleet.Coord); distance < bestDistance {
			best, bestDistance = fleet.Coord, distance
		}
	}
	return best
}

func (s *HeuristicStrategy) patrolWaypoint(snapshot *Snapshot, fleetIndex int) string {
	areas := s.profile.PatrolAreas[snapshot.Faction()]
	if len(areas) > 0 {
		return areas[(snapshot.Turn/8+fleetIndex)%len(areas)]
	}
	if area := s.profile.OperatingAreas[snapshot.Faction()]; area != "" {
		return area
	}
	return mapCenter(snapshot.Map)
}

func movementCandidates(snapshot *Snapshot, origin string, radius int) []string {
	result := []string{}
	terrain := map[string]string{}
	for _, cell := range snapshot.Map.Cells {
		terrain[cell.Coord] = cell.Terrain
	}
	for row := 1; row <= snapshot.Map.Rows; row++ {
		for col := 1; col <= snapshot.Map.Cols; col++ {
			coord := game.Coord(row, col)
			if game.Distance(origin, coord) > radius || terrain[coord] != "" {
				continue
			}
			result = append(result, coord)
		}
	}
	return result
}

func fleetRole(fleet game.FleetGroup) (carrier, transport, withdrawing bool) {
	for index := range fleet.Members {
		unit := &fleet.Members[index]
		carrier = carrier || game.IsCarrier(unit)
		transport = transport || strings.Contains(strings.ToUpper(unit.Type), "TR")
		withdrawing = withdrawing || unit.Withdrawing
	}
	return carrier, transport, withdrawing
}

func mapCenter(gameMap game.MapDefinition) string {
	if gameMap.Rows < 1 || gameMap.Cols < 1 {
		return ""
	}
	return game.Coord((gameMap.Rows+1)/2, (gameMap.Cols+1)/2)
}

func absInt(value int) int {
	if value < 0 {
		return -value
	}
	return value
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
