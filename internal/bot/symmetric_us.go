package bot

import "generalquarters/internal/game"

const (
	symmetricUSObjectiveCoord = "2120"
	symmetricUSEnemyObjective = "2021"
	symmetricUSNightStandoff  = 13
	// symmetricUSPairing 是靠拢期间美军航母队离伴队（另一支航母队）每多远 1 格的代价：两支航母队待在
	// 同一格或相邻格，一队上空的 CAP 才能掩护另一队（CAP 只接目标格及邻近 1 格内的空袭）。
	// 比“离敌距离正好”的每格 16 分重，所以靠拢优先于保持理想的 standoff 距离。
	symmetricUSPairing = 24
	// symmetricUSPairingHold 是发现威胁后靠拢保持的回合数。舰艇雷达最远 5 格才发现来袭机群，那时再靠拢
	// 已经来不及；所以一确认日军航母队（或看到日军攻击编队）就靠拢，并保持这么久，接触一过时就散开的话
	// 日军的下一波可能已经在路上。
	symmetricUSPairingHold         = 48
	symmetricUSTransportCommitTurn = 240
	// symmetricUSSurfaceSafeDistance 是美军航母白天肯贴近日军水面编队的距离：水面战只在同一格打，不同格就安全，
	// 所以压到 3 格为止，再近才被推开（用户定的数）。夜里照旧躲远，反正夜里要回撤。
	symmetricUSSurfaceSafeDistance = 3
)

func (s *HeuristicStrategy) symmetricUS() bool {
	return s.profile.Campaign == "symmetric_us"
}

// symmetricUSDanger 估算 TG58.7 停在 coord 会离日军水面编队多近：白天 4 格内、夜里 8 格内每近一格都扣分。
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

// symmetricUSCarrierDanger 同上，但是美军航母的口径：白天只在安全距离之内才扣分，夜里和 TG58.7 一样躲远。
func symmetricUSCarrierDanger(snapshot *Snapshot, coord string) int {
	score := 0
	for _, contact := range snapshot.Contacts() {
		if !symmetricJapanFreshContact(contact) || fleetHasCarrierContact(contact) {
			continue
		}
		distance := game.Distance(coord, contact.Coord)
		radius, weight := symmetricUSSurfaceSafeDistance, 500
		if nightOps(snapshot) {
			radius, weight = 8, 800
		}
		if distance < radius {
			score += (radius - distance) * weight
		}
	}
	return score
}

func (s *HeuristicStrategy) newSymmetricUSCarrierIntent(snapshot *Snapshot, fleet game.FleetGroup, previous MovementIntent, memory *Memory) MovementIntent {
	contact := bestSymmetricJapanContact(snapshot, fleet.Coord, true)
	// 手里没有日军航母的新鲜接触时，目标是日军水面编队：对它只要保持安全距离，不必停在打击圈边缘。
	surface := contact.id == ""
	if surface {
		contact = bestSymmetricJapanContact(snapshot, fleet.Coord, false)
	}
	intent := MovementIntent{Kind: movementPatrol, ReplanTurn: snapshot.Turn + 1, TargetFleetID: contact.id}
	// 两支航母队平时各走各的；发现威胁后才靠拢到同一格或相邻格，两队的 CAP 互相掩护。
	partner := s.symmetricUSPartnerCoord(snapshot, fleet.FleetID, memory)
	pairing := func(coord string) int {
		if partner == "" {
			return 0
		}
		return maxInt(0, game.Distance(coord, partner)-1) * symmetricUSPairing
	}
	if contact.id == "" {
		area := s.assignment(fleet.FleetID).Area
		if area == "" {
			area = s.patrolWaypoint(snapshot, 0)
		}
		intent.Destination = s.scoredMovementDestinationHolding(snapshot, fleet, func(coord string) int {
			return game.Distance(coord, area)*10 + symmetricUSCarrierDanger(snapshot, coord) + pairing(coord)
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
	} else if surface {
		// 水面战只在同一格打：对日军水面编队压到安全距离即可，不用像对航母那样停在打击圈边缘。
		desired = symmetricUSSurfaceSafeDistance
		if distance > desired {
			intent.Kind = movementApproach
		}
	} else if distance > radius {
		intent.Kind = movementApproach
	} else if distance < 4 {
		intent.Kind = movementWithdraw
		desired = radius
	}
	intent.Destination = s.scoredMovementDestinationHolding(snapshot, fleet, func(coord string) int {
		return absInt(game.Distance(coord, contact.coord)-desired)*16 + symmetricUSCarrierDanger(snapshot, coord) + pairing(coord)
	})
	return intent
}

// symmetricUSPairingThreat 判断这一回合有没有该靠拢的迹象：侦察确认了日军航母队（带航母标签、还没过时的接触），
// 或者已经看到日军攻击编队。战列舰队之类的接触不算——那是该躲的水面威胁，不是靠拢 CAP 能解决的。
func symmetricUSPairingThreat(snapshot *Snapshot) bool {
	for _, contact := range snapshot.Contacts() {
		if fleetHasCarrierContact(contact) && contact.ContactStaleTurns <= 2 {
			return true
		}
	}
	for _, contact := range coralUSEnemyAirContacts(snapshot) {
		if contact.Kind == "attack" && !contact.Returning {
			return true
		}
	}
	return false
}

// symmetricUSPartnerCoord 在靠拢期间返回另一支还有航母的美军舰队的坐标，否则返回空串。
// 靠拢期间从发现威胁的那一回合起持续 symmetricUSPairingHold 回合（记在 memory 里）；没有 memory 时只看这一回合。
func (s *HeuristicStrategy) symmetricUSPartnerCoord(snapshot *Snapshot, fleetID string, memory *Memory) string {
	if symmetricUSPairingThreat(snapshot) {
		if memory != nil {
			memory.SymmetricUSPairingUntil = snapshot.Turn + symmetricUSPairingHold
		}
	} else if memory == nil || memory.SymmetricUSPairingUntil < snapshot.Turn {
		return ""
	}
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

func (s *HeuristicStrategy) newSymmetricUSMovementIntent(snapshot *Snapshot, fleet game.FleetGroup, carrier bool, previous MovementIntent, memory *Memory) MovementIntent {
	if carrier {
		return s.newSymmetricUSCarrierIntent(snapshot, fleet, previous, memory)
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
