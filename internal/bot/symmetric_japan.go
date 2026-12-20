package bot

import (
	"sort"
	"strings"

	"generalquarters/internal/game"
)

const (
	symmetricJapanObjectiveCoord = "2021"
	symmetricJapanEnemyObjective = "2120"
	symmetricJapanDayStandoff    = 12
	symmetricJapanNightStandoff  = 18
	symmetricJapanSurfaceDay     = 5
)

func (s *HeuristicStrategy) symmetricJapan() bool {
	return s.profile.Campaign == "symmetric_japan"
}

func (s *HeuristicStrategy) planSymmetricJapanDeployment(snapshot *Snapshot) []game.Order {
	orders := []game.Order{}
	for _, fleet := range snapshot.OwnFleets() {
		if fleet.FleetID != "B-CV1" && fleet.FleetID != "B-CV2" {
			continue
		}
		ids := []string{}
		destroyers := []string{}
		carriers := 0
		for _, member := range fleet.Members {
			if game.IsCarrier(&member) {
				carriers++
				continue
			}
			switch strings.ToUpper(member.Type) {
			case "BB", "BC", "CA", "CL":
				ids = append(ids, member.ID)
			case "DD":
				destroyers = append(destroyers, member.ID)
			}
		}
		sort.Strings(destroyers)
		if len(destroyers) > carriers {
			ids = append(ids, destroyers[carriers:]...)
		}
		sort.Strings(ids)
		if len(ids) > 0 && len(ids) < len(fleet.Members) {
			orders = append(orders, game.Order{Type: "SPLIT_FLEET", UnitID: fleet.ID, SplitIDs: ids})
		}
	}
	return orders
}

func symmetricJapanFreshContact(contact game.FleetGroup) bool {
	return contact.Coord != "" && contact.ContactLevel >= 3 && contact.ContactStaleTurns <= 1
}

func symmetricJapanContactValue(contact game.FleetGroup) int {
	score := 20 + contact.ContactLevel*12 - contact.ContactStaleTurns*12
	switch {
	case fleetHasTransport(contact):
		score += 2500000
	case fleetHasCarrierContact(contact):
		score += 3000000
	case fleetHasCapitalContact(contact, "battleship"):
		score += 1500000
	default:
		score += 100000
	}
	if contact.ContactConfirmed || contact.ContactLevel >= 4 {
		score += 10000
	}
	return score
}

func bestSymmetricJapanContact(snapshot *Snapshot, origin string, carriersOnly bool) estimatedContact {
	best := estimatedContact{}
	bestScore := 0
	for _, contact := range snapshot.Contacts() {
		if !symmetricJapanFreshContact(contact) || carriersOnly && !fleetHasCarrierContact(contact) {
			continue
		}
		distance := game.Distance(origin, contact.Coord)
		score := symmetricJapanContactValue(contact) - distance*2
		if best.id == "" || score > bestScore || score == bestScore && contact.FleetID < best.id {
			best = estimatedContact{id: contact.FleetID, coord: contact.Coord, stale: contact.ContactStaleTurns, value: score}
			bestScore = score
		}
	}
	return best
}

func symmetricJapanDanger(snapshot *Snapshot, coord string) int {
	score := 0
	for _, contact := range snapshot.Contacts() {
		if !symmetricJapanFreshContact(contact) {
			continue
		}
		distance := game.Distance(coord, contact.Coord)
		if fleetHasCarrierContact(contact) && distance < 10 {
			score += (10 - distance) * 700
		}
		if !fleetHasCarrierContact(contact) && distance < 3 {
			score += (3 - distance) * 250
		}
	}
	return score
}

func (s *HeuristicStrategy) newSymmetricJapanCarrierIntent(snapshot *Snapshot, fleet game.FleetGroup, previous MovementIntent) MovementIntent {
	contact := bestSymmetricJapanContact(snapshot, fleet.Coord, true)
	if contact.id == "" {
		contact = bestSymmetricJapanContact(snapshot, fleet.Coord, false)
	}
	intent := MovementIntent{Kind: movementPatrol, ReplanTurn: snapshot.Turn + 1, TargetFleetID: contact.id}
	if contact.id == "" {
		intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
			return game.Distance(coord, s.patrolWaypoint(snapshot, 0))*10 + symmetricJapanDanger(snapshot, coord)
		})
		return intent
	}
	radius := s.fleetStrikeRadius(snapshot, fleet.FleetID)
	desired := symmetricJapanDayStandoff
	intent.Kind = movementManeuver
	if nightOps(snapshot) {
		desired = maxInt(symmetricJapanNightStandoff, radius+3)
		intent.Kind = movementNightWithdraw
	} else if game.Distance(fleet.Coord, contact.coord) > radius {
		intent.Kind = movementApproach
	} else if game.Distance(fleet.Coord, contact.coord) < 10 {
		intent.Kind = movementWithdraw
	}
	intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
		return absInt(game.Distance(coord, contact.coord)-desired)*16 + symmetricJapanDanger(snapshot, coord)
	})
	return intent
}

func (s *HeuristicStrategy) newSymmetricJapanSurfaceIntent(snapshot *Snapshot, fleet game.FleetGroup, previous MovementIntent) MovementIntent {
	contact := bestSymmetricJapanContact(snapshot, fleet.Coord, false)
	intent := MovementIntent{Kind: movementDayScreen, ReplanTurn: snapshot.Turn + 1, TargetFleetID: contact.id}
	if contact.id == "" {
		intent.Kind = movementPatrol
		intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
			return game.Distance(coord, s.assignment(fleet.FleetID).Area)*8 + symmetricJapanDanger(snapshot, coord)
		})
		return intent
	}
	desired := symmetricJapanSurfaceDay
	if nightOps(snapshot) {
		intent.Kind = movementTorpedoRun
		desired = 0
		if dawnApproaching(snapshot, 6) {
			intent.Kind = movementDawnWithdraw
			desired = symmetricJapanSurfaceDay
		}
	}
	intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
		return absInt(game.Distance(coord, contact.coord)-desired)*14 + symmetricJapanDanger(snapshot, coord)/2
	})
	return intent
}

func (s *HeuristicStrategy) symmetricJapanTransportDestination(snapshot *Snapshot, fleet game.FleetGroup) string {
	if fleet.FleetID == "B-TR2" && snapshot.Turn < 72 {
		return "1616"
	}
	threatened := false
	for _, contact := range snapshot.Contacts() {
		if !symmetricJapanFreshContact(contact) || fleetHasCarrierContact(contact) {
			continue
		}
		if game.Distance(fleet.Coord, contact.Coord) <= 12 || game.Distance(symmetricJapanObjectiveCoord, contact.Coord) <= 12 {
			threatened = true
			break
		}
	}
	if !threatened {
		return symmetricJapanObjectiveCoord
	}
	return s.scoredMovementDestination(snapshot, fleet, MovementIntent{}, func(coord string) int {
		score := game.Distance(coord, "1414") * 12
		for _, contact := range snapshot.Contacts() {
			if !symmetricJapanFreshContact(contact) || fleetHasCarrierContact(contact) {
				continue
			}
			if distance := game.Distance(coord, contact.Coord); distance < 12 {
				score += (12 - distance) * 700
			}
		}
		return score
	})
}

func (s *HeuristicStrategy) newSymmetricJapanMovementIntent(snapshot *Snapshot, fleet game.FleetGroup, carrier bool, previous MovementIntent) MovementIntent {
	if carrier {
		return s.newSymmetricJapanCarrierIntent(snapshot, fleet, previous)
	}
	return s.newSymmetricJapanSurfaceIntent(snapshot, fleet, previous)
}

func symmetricJapanRationale(snapshot *Snapshot) string {
	if nightOps(snapshot) {
		return "航母群拉开防美军夜袭，水面战斗群利用日军夜战和氧气鱼雷主动接敌"
	}
	if snapshot.EnemyBaseSupplies[symmetricJapanEnemyObjective] > 0 {
		return "优先以双航母群协同空袭削减美军中央物资，同时维持侦察和CAP"
	}
	return "利用日军航程优势在美军打击圈外集中空袭，水面群掩护中央投送"
}
