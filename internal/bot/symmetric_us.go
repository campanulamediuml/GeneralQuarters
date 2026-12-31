package bot

import "generalquarters/internal/game"

const (
	symmetricUSObjectiveCoord = "2120"
	symmetricUSEnemyObjective = "2021"
	symmetricUSNightStandoff  = 13
	// symmetricUSPairing 是美军航母队和伴队（另一支航母队）每离远 1 格的代价：两支航母队贴着走，
	// 一队上空的 CAP 才能掩护另一队（CAP 只接目标格及邻近 1 格内的空袭）。比“离敌距离正好”的每格 16 分重，
	// 所以贴伴队优先于保持理想的 standoff 距离。
	symmetricUSPairing             = 24
	symmetricUSTransportCommitTurn = 240
)

func (s *HeuristicStrategy) symmetricUS() bool {
	return s.profile.Campaign == "symmetric_us"
}

func symmetricUSDanger(snapshot *Snapshot, coord string) int {
	score := 0
	for _, contact := range snapshot.Contacts() {
		if !symmetricJapanFreshContact(contact) || fleetHasCarrierContact(contact) {
			continue
		}
		distance := game.Distance(coord, contact.Coord)
		radius := 4
		weight := 500
		if nightOps(snapshot) {
			radius = 8
			weight = 800
		}
		if distance < radius {
			score += (radius - distance) * weight
		}
	}
	return score
}

func (s *HeuristicStrategy) newSymmetricUSCarrierIntent(snapshot *Snapshot, fleet game.FleetGroup, previous MovementIntent) MovementIntent {
	contact := bestSymmetricJapanContact(snapshot, fleet.Coord, true)
	if contact.id == "" {
		contact = bestSymmetricJapanContact(snapshot, fleet.Coord, false)
	}
	intent := MovementIntent{Kind: movementPatrol, ReplanTurn: snapshot.Turn + 1, TargetFleetID: contact.id}
	if contact.id == "" {
		area := s.assignment(fleet.FleetID).Area
		if area == "" {
			area = s.patrolWaypoint(snapshot, 0)
		}
		intent.Destination = s.scoredMovementDestinationHolding(snapshot, fleet, func(coord string) int {
			return game.Distance(coord, area)*10 + symmetricUSDanger(snapshot, coord)
		})
		return intent
	}
	radius := s.fleetStrikeRadius(snapshot, fleet.FleetID)
	desired := maxInt(5, radius-1)
	distance := game.Distance(fleet.Coord, contact.coord)
	intent.Kind = movementManeuver
	if nightOps(snapshot) {
		intent.Kind = movementNightWithdraw
		desired = maxInt(symmetricUSNightStandoff, radius+5)
	} else if distance > radius {
		intent.Kind = movementApproach
	} else if distance < 4 {
		intent.Kind = movementWithdraw
		desired = radius
	}
	partner := s.symmetricUSPartnerCoord(snapshot, fleet.FleetID)
	intent.Destination = s.scoredMovementDestinationHolding(snapshot, fleet, func(coord string) int {
		score := absInt(game.Distance(coord, contact.coord)-desired)*16 + symmetricUSDanger(snapshot, coord)
		if partner != "" {
			// 尽量待在伴队旁边（同一格或相邻）：两队的 CAP 互相掩护，日军打哪一格都有两队的战斗机接。
			score += game.Distance(coord, partner) * symmetricUSPairing
		}
		return score
	})
	return intent
}

// symmetricUSPartnerCoord 返回另一支还有航母的美军舰队的坐标；没有就返回空串。
func (s *HeuristicStrategy) symmetricUSPartnerCoord(snapshot *Snapshot, fleetID string) string {
	for _, fleet := range snapshot.OwnFleets() {
		if fleet.FleetID == fleetID || s.assignment(fleet.FleetID).Role != "main" {
			continue
		}
		if carrier, _, withdrawing := fleetRole(fleet); carrier && !withdrawing {
			return fleet.Coord
		}
	}
	return ""
}

func (s *HeuristicStrategy) newSymmetricUSSurfaceIntent(snapshot *Snapshot, fleet game.FleetGroup, previous MovementIntent) MovementIntent {
	// 对方投送点上有货就去岸轰清滩，和日军对称；格子里有正在卸货的运输队就先进去打水面战。
	if intent, ok := s.symmetricBeachClearance(snapshot, fleet, symmetricJapanObjectiveCoord); ok {
		return intent
	}
	contact := bestSymmetricJapanContact(snapshot, fleet.Coord, false)
	intent := MovementIntent{Kind: movementDayScreen, ReplanTurn: snapshot.Turn + 1, TargetFleetID: contact.id}
	area := s.assignment(fleet.FleetID).Area
	if contact.id == "" {
		intent.Kind = movementPatrol
		if area == "" {
			area = s.patrolWaypoint(snapshot, 0)
		}
		intent.Destination = s.scoredMovementDestinationHolding(snapshot, fleet, func(coord string) int {
			return game.Distance(coord, area)*8 + symmetricUSDanger(snapshot, coord)
		})
		return intent
	}
	desired := 4
	if nightOps(snapshot) {
		desired = 2
	}
	// 和日军对称：跟着目标保持距离，但以任务区为锚，不被它牵着走出己方航母的打击圈。
	intent.Destination = s.scoredMovementDestinationHolding(snapshot, fleet, func(coord string) int {
		anchor := 0
		if area != "" {
			anchor = game.Distance(coord, area) * symmetricJapanSurfaceAnchor
		}
		return absInt(game.Distance(coord, contact.coord)-desired)*12 + symmetricUSDanger(snapshot, coord)/2 + anchor
	})
	return intent
}

func (s *HeuristicStrategy) newSymmetricUSMovementIntent(snapshot *Snapshot, fleet game.FleetGroup, carrier bool, previous MovementIntent) MovementIntent {
	if carrier {
		return s.newSymmetricUSCarrierIntent(snapshot, fleet, previous)
	}
	return s.newSymmetricUSSurfaceIntent(snapshot, fleet, previous)
}

func (s *HeuristicStrategy) symmetricUSTransportDestination(snapshot *Snapshot, fleet game.FleetGroup) string {
	if snapshot.Turn >= symmetricUSTransportCommitTurn {
		return symmetricUSObjectiveCoord
	}
	threatened := false
	for _, contact := range snapshot.Contacts() {
		if !symmetricJapanFreshContact(contact) || fleetHasCarrierContact(contact) {
			continue
		}
		if game.Distance(fleet.Coord, contact.Coord) <= closeThreatRadius {
			threatened = true
			break
		}
	}
	if !threatened {
		return fleet.Coord
	}
	return s.scoredMovementDestination(snapshot, fleet, MovementIntent{}, func(coord string) int {
		score := game.Distance(coord, "2828") * 12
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

func symmetricUSRationale(snapshot *Snapshot) string {
	if nightOps(snapshot) {
		return "航母群夜间规避日军雷击主力，利用雷达、防空屏和运输队避险保存实力"
	}
	if snapshot.EnemyBaseSupplies[symmetricUSEnemyObjective] > 0 {
		return "优先以双航母群协同空袭削减日军中央物资，同时维持侦察和CAP"
	}
	return "以密集CAP和舰队防空承受日军远程空袭，进入短航程打击圈后集中反击"
}
