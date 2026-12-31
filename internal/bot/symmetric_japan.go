package bot

import (
	"generalquarters/internal/game"
)

const (
	symmetricJapanObjectiveCoord = "2021"
	symmetricJapanEnemyObjective = "2120"
	// 白天航母队和接触保持的距离：要站在自己够得着美军（天山、彗星挂弹带副油箱打 15 格）、
	// 美军够不着自己（美军攻击机约 7 格）的位置上。以前守 12 格、夜里退到 18 格，
	// 每天上午都要从 18 格外走回来，观战里看着就是一直在远离美军。
	symmetricJapanDayStandoff   = 10
	symmetricJapanNightStandoff = 12
	// symmetricJapanConfirmedCarrierMinimum 是集结完毕的编队打确认航母（3 级以上、带航母标签）时
	// 最少要有的攻击机数：确认了航母 4 架就值得出，普通目标照旧要凑够 8 架。
	symmetricJapanConfirmedCarrierMinimum = 4
	symmetricJapanSurfaceDay              = 8
	// symmetricJapanSurfaceCharge 是水面编队“贴脸”的距离：目标进了这个范围就直接撞进它所在的格子开打，白天也一样。
	symmetricJapanSurfaceCharge = 2
	// symmetricJapanNightReturnTurns 是夜里突袭要在天亮前留出的回合数：赶不到就不冲。
	symmetricJapanNightReturnTurns = 6
	// symmetricJapanSurfaceAnchor 是白天掩护、拂晓撤退时“离任务区每格”的代价：跟着目标保持距离，
	// 但以任务区为锚，不被它牵着走出己方航母的打击圈。夜里突击不受它约束。
	symmetricJapanSurfaceAnchor = 20
)

func (s *HeuristicStrategy) symmetricJapan() bool {
	return s.profile.Campaign == "symmetric_japan"
}

func (s *HeuristicStrategy) planSymmetricJapanDeployment(snapshot *Snapshot) []game.Order {
	return s.planDeploymentWithMemory(snapshot, nil)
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

// symmetricJapanConfirmedCarrier 判断目标是不是已经确认的航母：3 级以上情报、带航母标签。
func symmetricJapanConfirmedCarrier(target strikeTarget) bool {
	return target.fleet.FleetID != "" && target.fleet.ContactLevel >= 3 && fleetHasCarrierContact(target.fleet)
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

// symmetricJapanDanger 估算停在 coord 会挨多少打：航母 10 格内每近一格都危险得多，别的舰队只在 3 格内。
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

// symmetricJapanAdjacentContact 找贴脸的新鲜接触里离 origin 最近的一支；没有就返回空。
func symmetricJapanAdjacentContact(snapshot *Snapshot, origin string) estimatedContact {
	best := estimatedContact{}
	for _, contact := range snapshot.Contacts() {
		if !symmetricJapanFreshContact(contact) {
			continue
		}
		distance := game.Distance(origin, contact.Coord)
		if distance > symmetricJapanSurfaceCharge {
			continue
		}
		if best.id == "" || distance < game.Distance(origin, best.coord) || distance == game.Distance(origin, best.coord) && contact.FleetID < best.id {
			best = estimatedContact{id: contact.FleetID, coord: contact.Coord, stale: contact.ContactStaleTurns}
		}
	}
	return best
}

func (s *HeuristicStrategy) newSymmetricJapanCarrierIntent(snapshot *Snapshot, fleet game.FleetGroup, previous MovementIntent) MovementIntent {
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
			return game.Distance(coord, area)*10 + symmetricJapanDanger(snapshot, coord)
		})
		return intent
	}
	radius := s.fleetStrikeRadius(snapshot, fleet.FleetID)
	desired := symmetricJapanDayStandoff
	intent.Kind = movementManeuver
	distance := game.Distance(fleet.Coord, contact.coord)
	if nightOps(snapshot) {
		// 夜里航空作业关闭、没有空袭，只比白天稍远一点；天亮后马上回到能出波的距离。
		desired = symmetricJapanNightStandoff
		intent.Kind = movementNightWithdraw
	} else if distance > radius {
		intent.Kind = movementApproach
	} else if distance < desired-2 {
		intent.Kind = movementWithdraw
	}
	intent.Destination = s.scoredMovementDestinationHolding(snapshot, fleet, func(coord string) int {
		return absInt(game.Distance(coord, contact.coord)-desired)*16 + symmetricJapanDanger(snapshot, coord)
	})
	return intent
}

func (s *HeuristicStrategy) newSymmetricJapanSurfaceIntent(snapshot *Snapshot, fleet game.FleetGroup, previous MovementIntent) MovementIntent {
	contact := bestSymmetricJapanContact(snapshot, fleet.Coord, false)
	// 贴脸的舰队优先：嘴边的目标先打，不为了远处更有价值的目标从它旁边跑开。
	if adjacent := symmetricJapanAdjacentContact(snapshot, fleet.Coord); adjacent.id != "" {
		contact = adjacent
	} else if intent, ok := s.symmetricBeachClearance(snapshot, fleet, symmetricJapanEnemyObjective); ok {
		// 嘴边没有敌舰队时，对方投送点上有货就去岸轰清滩；格子里有正在卸货的运输队就先进去打水面战。
		return intent
	}
	intent := MovementIntent{Kind: movementDayScreen, ReplanTurn: snapshot.Turn + 1, TargetFleetID: contact.id}
	if contact.id == "" {
		intent.Kind = movementPatrol
		intent.Destination = s.scoredMovementDestinationHolding(snapshot, fleet, func(coord string) int {
			return game.Distance(coord, s.assignment(fleet.FleetID).Area)*8 + symmetricJapanDanger(snapshot, coord)
		})
		return intent
	}
	// 贴着目标就直接撞进它那格开打，白天、拂晓前都一样：已经在对方打击圈的最里面，退出去要一路挨打。
	distance := game.Distance(fleet.Coord, contact.coord)
	charge := distance <= symmetricJapanSurfaceCharge
	intent.Kind = movementTorpedoRun
	if nightOps(snapshot) && !charge {
		// 夜里突袭，但只在天亮前赶得到（还要留出撤退的回合）时才冲，免得追到天亮还在对方的打击圈里。
		if remaining, ok := turnsUntilDawn(snapshot); ok && fleetTravelTurns(fleet, distance) > remaining-symmetricJapanNightReturnTurns {
			intent.Kind = movementDawnWithdraw
		}
	} else if !charge && !nightOps(snapshot) {
		intent.Kind = movementDayScreen
	}
	desired := symmetricJapanSurfaceDay
	if intent.Kind == movementTorpedoRun {
		desired = 0
	}
	area := s.assignment(fleet.FleetID).Area
	intent.Destination = s.scoredMovementDestinationHolding(snapshot, fleet, func(coord string) int {
		threat := symmetricJapanDanger(snapshot, coord)
		anchor := game.Distance(coord, area) * symmetricJapanSurfaceAnchor
		if intent.Kind == movementTorpedoRun {
			// 突击时不算威胁分：要打的就是它；算了的话“躲航母”压过“贴近目标”，越近越往后退。
			// 突击是有意离开任务区去打，也不算锚。
			threat, anchor = 0, 0
		}
		return absInt(game.Distance(coord, contact.coord)-desired)*14 + threat/2 + anchor
	})
	return intent
}

func (s *HeuristicStrategy) symmetricJapanTransportDestination(snapshot *Snapshot, fleet game.FleetGroup) string {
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

func (s *HeuristicStrategy) newSymmetricMovementIntent(snapshot *Snapshot, fleet game.FleetGroup, carrier bool, previous MovementIntent, memory *Memory) MovementIntent {
	if s.symmetricUS() {
		return s.newSymmetricUSMovementIntent(snapshot, fleet, carrier, previous, memory)
	}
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
