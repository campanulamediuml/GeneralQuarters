package bot

import (
	"math"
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
			if destination == "" {
				destination = mapCenter(snapshot.Map)
			}
			if destination != "" && fleet.Coord != destination && fleet.Destination != destination {
				orders = append(orders, game.Order{Type: "SET_AUTO_NAV", UnitID: fleet.ID, Coord: destination, Engagement: engagement})
			}
			continue
		}

		intent, exists := memory.Movements[fleet.FleetID]
		if !exists || snapshot.Turn >= intent.ReplanTurn || intent.Destination == "" {
			intent = s.newMovementIntent(snapshot, memory, fleet, fleetIndex, carrier, intent)
			memory.Movements[fleet.FleetID] = intent
		}
		if intent.Destination != "" && fleet.Coord != intent.Destination && fleet.Destination != intent.Destination {
			orders = append(orders, game.Order{Type: "SET_AUTO_NAV", UnitID: fleet.ID, Coord: intent.Destination, Engagement: engagement})
		}
	}
	return orders
}

func (s *HeuristicStrategy) newMovementIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, fleetIndex int, carrier bool, previous MovementIntent) MovementIntent {
	contact := bestMovementContact(snapshot, memory, fleet)
	intent := MovementIntent{ReplanTurn: snapshot.Turn + 5}
	if contact.id != "" {
		intent.TargetFleetID = contact.id
	}
	if contact.id != "" && carrier {
		radius := s.fleetStrikeRadius(snapshot, fleet.FleetID)
		desired := maxInt(4, radius-2)
		distance := game.Distance(fleet.Coord, contact.coord)
		intent.Kind = "maneuver"
		if distance > radius {
			intent.Kind = "approach"
			desired = maxInt(3, radius-1)
		} else if distance < maxInt(3, radius/2) {
			intent.Kind = "withdraw"
			desired = radius
		}
		intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
			return absInt(game.Distance(coord, contact.coord)-desired) * 12
		})
		return intent
	}
	if contact.id != "" {
		intent.Kind = "screen"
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
			intent.Kind = "escort"
			intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
				return absInt(game.Distance(coord, transport)-2) * 8
			})
			return intent
		}
	}
	if carrier {
		if transport := nearestFriendlyTransport(snapshot, fleet); transport != "" {
			intent.Kind = "support"
			intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
				return absInt(game.Distance(coord, transport)-5) * 8
			})
			return intent
		}
	}

	intent.Kind = "patrol"
	waypoint := s.patrolWaypoint(snapshot, fleetIndex)
	intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
		return game.Distance(coord, waypoint) * 8
	})
	return intent
}

func (s *HeuristicStrategy) scoredMovementDestination(snapshot *Snapshot, fleet game.FleetGroup, previous MovementIntent, score func(string) int) string {
	best, bestScore := fleet.Coord, int(^uint(0)>>1)
	for _, coord := range movementCandidates(snapshot, fleet.Coord, 6) {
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
			loadout := game.LoadoutForTaskFor(aircraft.Kind, aircraft.Seaplane, aircraft.AntiGround, aircraft.AntiShip, "attack", game.StrikeTargetShip, aircraft.TorpedoCapable)
			radius = maxInt(radius, game.SortieRangeForTask(aircraft.BaseRange, loadout, "attack")/2)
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
