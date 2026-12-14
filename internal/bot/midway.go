package bot

import (
	"sort"

	"generalquarters/internal/game"
)

const (
	midwayIslandCoord         = "2458"
	midwayLagoonCoord         = "2459"
	midwayEasternAirfieldID   = "af-midway-eastern"
	midwayLagoonAirfieldID    = "af-midway-lagoon"
	midwayJapanNorthAnchor    = "2050"
	midwayJapanSouthAnchor    = "2850"
	midwayJapanWithdrawAnchor = "2418"
	midwayTransportCommitTurn = 115
	midwayJapanPreserveTurn   = 155
)

func (s *HeuristicStrategy) midwayJapan() bool {
	return s.profile.Campaign == "midway_japan"
}

func (s *HeuristicStrategy) midwayUS() bool {
	return s.profile.Campaign == "midway_us"
}

func (s *HeuristicStrategy) midwayCampaign() bool {
	return s.midwayJapan() || s.midwayUS()
}

func (s *HeuristicStrategy) midwayTransportDestination(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, objective string) string {
	// 田中登陆舰队 8 节走 18 hex 需约 169 回合才能抵达中途岛 2458，速度远慢于美军航母，
	// 途中折返只会永远失去 40 VP 登陆窗口，因此仅在首日（< 60 回合）美军航母近身 9 hex 内才短暂规避，其余全程坚定东进。
	if snapshot.Turn < 60 && !nightOps(snapshot) {
		threats := midwayJapanConfirmedCarrierThreats(snapshot, memory)
		closeThreats := []estimatedContact{}
		for _, threat := range threats {
			if game.Distance(fleet.Coord, threat.coord) <= 9 {
				closeThreats = append(closeThreats, threat)
			}
		}
		if len(closeThreats) > 0 {
			return s.scoredMovementDestination(snapshot, fleet, MovementIntent{}, func(coord string) int {
				score := game.Distance(coord, midwayJapanWithdrawAnchor) * 4
				for _, threat := range closeThreats {
					if dist := game.Distance(coord, threat.coord); dist < 12 {
						score += (12 - dist) * 140
					}
				}
				return score
			})
		}
	}
	return objective
}

func (s *HeuristicStrategy) midwayJapanThreatChanged(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, carrier bool, intent MovementIntent) bool {
	if !s.midwayJapan() || !carrier {
		return false
	}
	safeDistance := s.profile.OpposingStrikeRadius + 1
	if safeDistance <= 0 {
		safeDistance = 9
	}
	threats := midwayJapanCarrierThreats(snapshot, memory)
	if !nightOps(snapshot) && midwayJapanUnderBlindAirAttack(snapshot, fleet, threats) && intent.Kind != movementWithdraw {
		return true
	}
	for _, threat := range threats {
		threshold := safeDistance
		if s.assignment(fleet.FleetID).Role == "escort_carrier" {
			threshold = safeDistance + 1
		}
		if game.Distance(fleet.Coord, threat.coord) < threshold && intent.Kind != movementWithdraw {
			return true
		}
	}
	if (intent.Kind == movementPatrol || intent.Kind == movementSupport) && len(threats) > 0 {
		return true
	}
	return false
}

func (s *HeuristicStrategy) newMidwayJapanMovementIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, fleetIndex int, carrier bool, previous MovementIntent) MovementIntent {
	assignment := s.assignment(fleet.FleetID)
	if assignment.Role == "escort_carrier" {
		return s.newMidwayJapanEscortIntent(snapshot, memory, fleet, previous)
	}
	if carrier {
		return s.newMidwayJapanMainCarrierIntent(snapshot, memory, fleet, fleetIndex, previous)
	}
	intent := MovementIntent{Kind: movementEscort, ReplanTurn: snapshot.Turn + 3}
	if transport := nearestFriendlyTransport(snapshot, fleet); transport != "" {
		intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
			return absInt(game.Distance(coord, transport)-2) * 8
		})
		return intent
	}
	intent.Kind = movementPatrol
	intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
		return game.Distance(coord, midwayJapanNorthAnchor) * 8
	})
	return intent
}

func (s *HeuristicStrategy) newMidwayJapanMainCarrierIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, fleetIndex int, previous MovementIntent) MovementIntent {
	radius := s.fleetStrikeRadius(snapshot, fleet.FleetID)
	if radius <= 0 {
		radius = 10
	}
	effectiveRadius := maxInt(8, radius-s.profile.StrikeRangeMargin)
	// 南云 4 CV 损管仅 2，绝不走进美军 SBD 8 hex 射程硬拼；卡死 9–10 hex 黄金风筝线，发挥九九/九七 10 hex 射程与精锐零战优势。
	safeDistance := s.profile.OpposingStrikeRadius + 1
	if safeDistance <= 0 {
		safeDistance = 9
	}
	desired := maxInt(safeDistance, minInt(effectiveRadius, 10))
	threats := midwayJapanCarrierThreats(snapshot, memory)
	confirmedThreats := midwayJapanConfirmedCarrierThreats(snapshot, memory)
	contact := bestMidwayJapanMainTarget(snapshot, memory, fleet)

	// 1. 残血止损/胜局保全：南云 4 CV 损管只有 2，若健康航母仅剩 <= 1 艘且攻击机打残，或中后期已锁定巨大胜势，向西拉开保全。
	if midwayJapanMainShouldPreserve(snapshot, fleet) {
		safe := maxInt(desired+3, 13)
		return MovementIntent{
			Kind:       movementWithdraw,
			ReplanTurn: snapshot.Turn + 2,
			Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
				score := game.Distance(coord, midwayJapanWithdrawAnchor) * 6
				for _, threat := range threats {
					if dist := game.Distance(coord, threat.coord); dist < safe {
						score += (safe - dist) * 550
					}
				}
				return score
			}),
		}
	}

	// 2. 盲区预警：白天看不到 10 hex 内可打的 3 级敌航母却遭遇美军攻击波逼近或近距侦察机贴脸，立刻向西拉开防伏击。
	if !nightOps(snapshot) && midwayJapanUnderBlindAirAttack(snapshot, fleet, threats) {
		return MovementIntent{
			Kind:       movementWithdraw,
			ReplanTurn: snapshot.Turn + 1,
			Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
				score := game.Distance(coord, midwayJapanWithdrawAnchor) * 8
				for _, threat := range threats {
					if dist := game.Distance(coord, threat.coord); dist < safeDistance+2 {
						score += (safeDistance + 2 - dist) * 550
					}
				}
				return score
			}),
		}
	}

	// 3. 航母威胁处理：美军已进场（含 1 级模糊接触）或已确认 3 级航母时，严格卡死 10 hex 风筝距离；
	//    夜间主动拉到 11–12 hex 反制美军夜间 6 hex 贴脸拂晓先手战术。
	if len(threats) > 0 {
		tooClose := false
		for _, threat := range threats {
			if game.Distance(fleet.Coord, threat.coord) < safeDistance {
				tooClose = true
				break
			}
		}
		if nightOps(snapshot) {
			nightDistance := maxInt(desired+1, 11)
			return MovementIntent{
				Kind:          movementWithdraw,
				TargetFleetID: threats[0].id,
				ReplanTurn:    snapshot.Turn + 2,
				Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
					// 夜间既与美军航母拉开 11 hex 防拂晓贴脸，又尽量沿中途岛 9–10 hex 弧线绕向美军反侧（不盲目西逃 15 hex 丢掉压岛时机）。
					score := absInt(game.Distance(coord, threats[0].coord)-nightDistance)*10 + absInt(game.Distance(coord, midwayIslandCoord)-10)*8
					for _, threat := range threats {
						if dist := game.Distance(coord, threat.coord); dist < safeDistance+2 {
							score += (safeDistance + 2 - dist) * 550
						}
					}
					return score
				}),
			}
		}
		if tooClose {
			return MovementIntent{
				Kind:          movementWithdraw,
				TargetFleetID: threats[0].id,
				ReplanTurn:    snapshot.Turn + 1,
				Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
					score := absInt(game.Distance(coord, threats[0].coord)-desired)*12 + absInt(game.Distance(coord, midwayIslandCoord)-9)*6
					for _, threat := range threats {
						if dist := game.Distance(coord, threat.coord); dist < safeDistance {
							score += (safeDistance - dist) * 650
						}
					}
					return score
				}),
			}
		}
	}

	// 4. 抓到 3 级确认目标（TF16/TF17）：
	//    南云 26 节追不上 32 节东逃的美军：仅在美军位于 10 hex 打击圈内（或东岛已经压瘫）时专注航母决战；
	//    一旦美军远遁 > 10 hex 避战且中途岛东岛仍活跃，立刻转向中途岛 9–10 hex 阵位砸瘫东岛跑道、保护田中运输船，逼美军回头决战！
	if contact.id != "" && (game.Distance(fleet.Coord, contact.coord) <= effectiveRadius || !midwayEasternActive(snapshot, -2)) {
		distance := game.Distance(fleet.Coord, contact.coord)
		if distance <= effectiveRadius && carrierStrikeActive(snapshot, fleet.FleetID) && distance >= safeDistance-1 {
			return MovementIntent{
				Kind:          movementManeuver,
				TargetFleetID: contact.id,
				Destination:   fleet.Coord,
				ReplanTurn:    snapshot.Turn + 1,
			}
		}
		if distance > effectiveRadius && contact.stale <= 1 && distance <= effectiveRadius+10 {
			if flank, ok := s.newCarrierFlankIntent(snapshot, fleet, fleetIndex, contact, desired, safeDistance, effectiveRadius+4); ok {
				return flank
			}
		}
		kind := movementManeuver
		if distance > effectiveRadius {
			kind = movementApproach
		}
		return MovementIntent{
			Kind:          kind,
			TargetFleetID: contact.id,
			ReplanTurn:    snapshot.Turn + 2,
			Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
				score := absInt(game.Distance(coord, contact.coord)-desired) * 12
				for _, threat := range threats {
					if threatDist := game.Distance(coord, threat.coord); threatDist < safeDistance {
						score += (safeDistance - threatDist) * 650
					}
				}
				return score
			}),
		}
	}

	// 5. 若发现美军进场 1–2 级模糊接触且就在 10 hex 内尚未提级：先在 10 hex 警戒线等待 D4Y1/B5N2 速提 3 级，绝不盲冲贴脸。
	if len(threats) > 0 && len(confirmedThreats) == 0 && game.Distance(fleet.Coord, threats[0].coord) <= 10 {
		standoff := maxInt(desired, 10)
		return MovementIntent{
			Kind:          movementManeuver,
			TargetFleetID: threats[0].id,
			ReplanTurn:    snapshot.Turn + 1,
			Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
				score := absInt(game.Distance(coord, threats[0].coord)-standoff) * 14
				for _, threat := range threats {
					if threatDist := game.Distance(coord, threat.coord); threatDist < safeDistance {
						score += (safeDistance - threatDist) * 650
					}
				}
				return score
			}),
		}
	}

	// 6. 压制中途岛东岛机场 2458 保护田中运输船并逼美军航母回头决战：
	//    全程向中途岛 9 hex 打击弧线推进（Day 2 拂晓准时到位）；若美军从北侧压来则顺势绕向南侧 9 hex，反之绕向北侧 9 hex！
	anchor := midwayJapanNorthAnchor
	if len(threats) > 0 {
		if tRow, _, err := game.ParseCoord(threats[0].coord); err == nil {
			if tRow <= 24 {
				anchor = midwayJapanSouthAnchor
			} else {
				anchor = midwayJapanNorthAnchor
			}
		}
	} else if row, _, err := game.ParseCoord(fleet.Coord); err == nil && row > 24 {
		anchor = midwayJapanSouthAnchor
	}
	targetDist := minInt(effectiveRadius, 9)
	if nightOps(snapshot) {
		targetDist = 10
	}
	return MovementIntent{
		Kind:       movementSupport,
		Objective:  midwayIslandCoord,
		ReplanTurn: snapshot.Turn + 2,
		Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
			score := absInt(game.Distance(coord, midwayIslandCoord)-targetDist)*20 + game.Distance(coord, anchor)*4
			for _, threat := range threats {
				if threatDist := game.Distance(coord, threat.coord); threatDist < safeDistance {
					score += (safeDistance - threatDist) * 700
				}
			}
			return score
		}),
	}
}

func (s *HeuristicStrategy) newMidwayJapanEscortIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, previous MovementIntent) MovementIntent {
	safeDistance := s.profile.OpposingStrikeRadius + 1
	if safeDistance <= 0 {
		safeDistance = 9
	}
	threats := midwayJapanCarrierThreats(snapshot, memory)
	if !nightOps(snapshot) {
		for _, threat := range threats {
			if game.Distance(fleet.Coord, threat.coord) <= safeDistance {
				return MovementIntent{
					Kind:          movementWithdraw,
					TargetFleetID: threat.id,
					ReplanTurn:    snapshot.Turn + 1,
					Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
						score := game.Distance(coord, midwayJapanWithdrawAnchor) * 4
						for _, item := range threats {
							if dist := game.Distance(coord, item.coord); dist < safeDistance+2 {
								score += (safeDistance + 2 - dist) * 600
							}
						}
						return score
					}),
				}
			}
		}
	}

	// 近藤（2 BB + 8 CA + 瑞凤 CVL）紧贴田中运输船队前侧 2 hex 充当先锋屏障，瑞凤给田中挂防空掩护。
	escortCoord := ""
	for _, own := range snapshot.OwnFleets() {
		if own.FleetID == "TANAKA" {
			_, _, withdrawing := fleetRole(own)
			if !withdrawing {
				escortCoord = own.Coord
			}
			break
		}
	}
	if escortCoord != "" {
		return MovementIntent{
			Kind:       movementEscort,
			Objective:  escortCoord,
			ReplanTurn: snapshot.Turn + 2,
			Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
				score := absInt(game.Distance(coord, escortCoord)-2) * 14
				if objDist := game.Distance(coord, midwayIslandCoord); objDist < 3 {
					score += (3 - objDist) * 140
				}
				if !nightOps(snapshot) {
					for _, threat := range threats {
						if threatDist := game.Distance(coord, threat.coord); threatDist < safeDistance+1 {
							score += (safeDistance + 1 - threatDist) * 600
						}
					}
				}
				return score
			}),
		}
	}

	anchor := nearestFriendlyCarrier(snapshot, fleet)
	if anchor == "" {
		anchor = midwayJapanNorthAnchor
	}
	return MovementIntent{
		Kind:       movementSupport,
		Objective:  anchor,
		ReplanTurn: snapshot.Turn + 3,
		Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
			score := absInt(game.Distance(coord, anchor)-3) * 10
			if !nightOps(snapshot) {
				for _, threat := range threats {
					if threatDist := game.Distance(coord, threat.coord); threatDist < safeDistance+1 {
						score += (safeDistance + 1 - threatDist) * 600
					}
				}
			}
			return score
		}),
	}
}

func midwayJapanConfirmedCarrierThreats(snapshot *Snapshot, memory *Memory) []estimatedContact {
	return coralCarrierThreats(snapshot, memory)
}

func midwayJapanCarrierThreats(snapshot *Snapshot, memory *Memory) []estimatedContact {
	result := coralCarrierThreats(snapshot, memory)
	seen := map[string]bool{}
	for _, item := range result {
		seen[item.id] = true
	}
	// 美军在中途岛拥有延迟进场伏击机制，确认进场会立刻给出 1 级接触；
	// 夜间该接触不会自动刷新，必须结合 memory 记住最多 22 回合（整夜）并按航速保守警惕，
	// 避免南云夜间忘掉已进场的美军、一头撞进 4–6 hex 贴脸伏击圈。
	for _, contact := range snapshot.Contacts() {
		if seen[contact.FleetID] || contact.Coord == "" || contact.ContactLevel < 1 || contact.ContactLevel >= 3 || contact.ContactStaleTurns > 4 {
			continue
		}
		seen[contact.FleetID] = true
		result = append(result, estimatedContact{id: contact.FleetID, coord: contact.Coord, stale: contact.ContactStaleTurns, value: 90})
	}
	if memory != nil {
		maxMemoryStale := 12
		if nightOps(snapshot) {
			maxMemoryStale = 28
		}
		for id, contact := range memory.Contacts {
			if seen[id] || contact.Coord == "" || contact.ContactLevel < 1 {
				continue
			}
			stale := snapshot.Turn - contact.LastSeenTurn
			if stale < 0 || stale > maxMemoryStale {
				continue
			}
			seen[id] = true
			result = append(result, estimatedContact{id: id, coord: estimateContactCoord(contact, snapshot.Turn), stale: stale, value: 90})
		}
	}
	return result
}

func bestMidwayJapanMainTarget(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup) estimatedContact {
	return bestCoralMainTarget(snapshot, memory, fleet)
}

func midwayJapanMainShouldPreserve(snapshot *Snapshot, fleet game.FleetGroup) bool {
	healthyCVs := 0
	totalCVs := 0
	for index := range fleet.Members {
		member := &fleet.Members[index]
		if !game.IsCarrier(member) {
			continue
		}
		totalCVs++
		crippled := member.Damage != nil && (member.Damage.DeckDestroyed || member.Damage.Disabled)
		if member.Strength > 1 && !crippled {
			healthyCVs++
		}
	}
	if totalCVs == 0 {
		return false
	}
	attackers := coralUSCarrierAttackerCount(snapshot, fleet.FleetID)
	if healthyCVs == 0 || attackers <= 4 {
		return true
	}
	if snapshot.Scores != nil && snapshot.Turn >= midwayJapanPreserveTurn {
		ownVP := snapshot.Scores[snapshot.Faction()]
		enemyVP := snapshot.Scores[game.OppositeFaction(snapshot.Faction())]
		if healthyCVs <= 1 && ownVP >= enemyVP+15 {
			return true
		}
		if ownVP >= enemyVP+35 && ownVP >= 45 {
			return true
		}
	}
	return false
}

func midwayJapanUnderBlindAirAttack(snapshot *Snapshot, fleet game.FleetGroup, threats []estimatedContact) bool {
	for _, contact := range snapshot.Contacts() {
		if contact.Coord != "" && contact.ContactLevel >= 3 && contact.ContactStaleTurns <= 1 && fleetHasCarrierContact(contact) && game.Distance(fleet.Coord, contact.Coord) <= 10 {
			return false
		}
	}
	for _, air := range coralUSEnemyAirContacts(snapshot) {
		if enemyAirIsLarge(air) {
			if air.Coord != "" && game.Distance(fleet.Coord, air.Coord) <= 4 {
				return true
			}
			if air.TargetCoord != "" && game.Distance(fleet.Coord, air.TargetCoord) <= 2 {
				return true
			}
		}
		if enemyAirIsSmall(air) && air.Coord != "" && game.Distance(fleet.Coord, air.Coord) <= 3 {
			return true
		}
	}
	return false
}

func midwayJapanHealthyCarrierCount(fleet game.FleetGroup) int {
	healthy := 0
	for index := range fleet.Members {
		member := &fleet.Members[index]
		if !game.IsCarrier(member) {
			continue
		}
		crippled := member.Damage != nil && (member.Damage.DeckDestroyed || member.Damage.Disabled)
		if member.Strength > 1 && !crippled {
			healthy++
		}
	}
	return healthy
}

func midwayEasternActive(snapshot *Snapshot, minStrength int) bool {
	for _, af := range snapshot.Airfields {
		if af.ID == midwayEasternAirfieldID && af.Faction != snapshot.Faction() {
			return af.Runways > 0 && af.Strength >= minStrength
		}
	}
	return false
}

func (s *HeuristicStrategy) midwayJapanHoldsAirfieldStrikes(snapshot *Snapshot, memory *Memory) bool {
	kidoCoord := ""
	for _, own := range snapshot.OwnFleets() {
		if own.FleetID == "KIDO_BUTAI" {
			kidoCoord = own.Coord
			break
		}
	}
	// 如果已经有一波攻击编队正在飞往/待命打中途岛 2458，禁止再把剩下的反舰预备队派去打中途岛，
	// 始终保留半数机库精锐（对舰挂载）防美军航母突袭！
	for _, task := range snapshot.Aviation.Tasks {
		if task.FleetID == "KIDO_BUTAI" && task.Kind == "attack" && !task.Retired && task.TargetCoord == midwayIslandCoord {
			return true
		}
	}
	// 如果最近 20 回合内仍有敌航母活跃，且可用攻击机已不足 18 架，则全留给航母决战、不分兵砸机场；
	// 若敌航母已全灭或长期绝迹，则放手持续轰炸中途岛东岛瘫痪跑道、掩护田中登陆拿 40 VP！
	recentCarrierActive := false
	for _, contact := range snapshot.Contacts() {
		if contact.Coord != "" && contact.ContactLevel >= 3 && contact.ContactStaleTurns <= 6 && fleetHasCarrierContact(contact) {
			recentCarrierActive = true
			break
		}
	}
	if !recentCarrierActive && memory != nil {
		for _, contact := range memory.Contacts {
			if contact.Coord != "" && contact.ContactLevel >= 3 && contactMemoryHasCarrier(contact) && snapshot.Turn-contact.LastSeenTurn <= 20 {
				recentCarrierActive = true
				break
			}
		}
	}
	if recentCarrierActive && coralUSCarrierAttackerCount(snapshot, "KIDO_BUTAI") < 18 {
		return true
	}
	nearKido := func(coord string, limit int) bool {
		if kidoCoord == "" || coord == "" {
			return true
		}
		return game.Distance(kidoCoord, coord) <= limit
	}
	// 仅当美军航母或美军进场 1–2 级接触紧贴南云 9 hex 危险圈内时，严禁打中途岛、全员留机库对舰；
	// 若美军在 >= 10 hex 外避战或跳华尔兹，允许南云派 1 个单甲板半波（14 攻击机 + 4 零战）砸瘫东岛护田中，
	// 同时手里仍稳稳捏着另一半精锐反舰预备队！
	for _, contact := range snapshot.Contacts() {
		if contact.Coord == "" || contact.ContactLevel < 1 || contact.ContactStaleTurns > 3 {
			continue
		}
		if (contact.ContactLevel < 3 || fleetHasCarrierContact(contact)) && nearKido(contact.Coord, 9) {
			return true
		}
	}
	if memory != nil {
		for _, contact := range memory.Contacts {
			stale := snapshot.Turn - contact.LastSeenTurn
			if contact.Coord == "" || stale < 0 {
				continue
			}
			est := estimateContactCoord(contact, snapshot.Turn)
			if contact.ContactLevel >= 3 && contactMemoryHasCarrier(contact) && stale <= 4 && nearKido(est, 9) {
				return true
			}
			if contact.ContactLevel < 3 && stale <= 18 && nearKido(est, 9) {
				return true
			}
		}
	}
	return false
}

func (s *HeuristicStrategy) midwayJapanFleetTargetScore(origin, role string, fleet game.FleetGroup) int {
	score := 20 + fleet.ContactLevel*12 - fleet.ContactStaleTurns*12
	for _, capital := range fleet.ContactCapitals {
		score += s.profile.TargetValues[capital]
	}
	if role == "escort_carrier" {
		// 瑞凤（3 B5N）不拿小队硬撞完整美军大型航母防空墙，优先补刀非航母/小编队或残编。
		if fleetHasCarrierContact(fleet) && fleet.ContactSize == "large" {
			return 1200000 + score
		}
		if fleetHasCarrierContact(fleet) {
			return 2400000 + score
		}
		return 2000000 + score
	}
	priority := 1000000
	if fleetHasCarrierContact(fleet) {
		priority = 3200000
		// 优先点杀防空薄弱的单航母编队（如 TF17 约克城，8 艘舰队防空仅为 17 艘含亚特兰大的 TF16 的 40%），
		// 先断美军一臂并瓦解双队联防 CAP 伞，再去收拾大型航母编队！
		if countCapitalKind(fleet.ContactCapitals, "carrier") == 1 && fleet.ContactSize != "large" {
			priority += 250000
		}
	} else if fleetHasCapitalContact(fleet, "battleship") {
		priority = 2000000
	}
	return priority + score
}

func (s *HeuristicStrategy) planMidwayJapanRecon(snapshot *Snapshot, memory *Memory, used map[string]bool) []game.Order {
	if !serviceOpen(snapshot) {
		return nil
	}
	orders := []game.Order{}

	// 动态转向：当出现优先搜索目标（如美军进场 1–2 级接触、过期航母或雷达截获美军攻击波来向）时，
	// 如果舰队当前循环中的侦察任务没有覆盖目标方位，主动关掉旧方向的自动循环，让其落地后立刻改飞目标方向。
	ownCoord := map[string]string{}
	for _, fleet := range snapshot.OwnFleets() {
		ownCoord[fleet.FleetID] = fleet.Coord
	}
	for _, task := range snapshot.Aviation.Tasks {
		if task.Kind != "recon" || task.Retired || len(task.Aircraft) == 0 {
			continue
		}
		origin := ownCoord[task.FleetID]
		if origin == "" {
			continue
		}
		desiredHeading := s.midwayJapanUrgentReconHeading(snapshot, memory, origin)
		if desiredHeading == "" || task.Aircraft[0].Heading == desiredHeading {
			continue
		}
		cancelIDs := []string{}
		for _, aircraft := range task.Aircraft {
			if aircraft.OnCycle && !aircraft.CycleOptOut {
				cancelIDs = append(cancelIDs, aircraft.ID)
			}
		}
		if len(cancelIDs) > 0 {
			orders = append(orders, game.Order{Type: "SET_AIR_CYCLE", AircraftIDs: cancelIDs, Cycle: false})
		}
	}

	active := marianasActiveReconHeadings(snapshot)
	fleetByCarrier := carrierFleets(snapshot)

	// 1. 南云主力（KIDO_BUTAI）远距侦察体系：
	//    E13A 水侦半径仅 8 hex，够不到 9–10 hex 风筝线外的美军航母；
	//    因此 2 个侦察槽优先由苍龙 D4Y1（半径 12 hex）与 2 架 D3A1/B5N2（半径 10 hex）占据，
	//    确保在 10 hex 黄金风筝距离上稳稳把美军 1 级接触提级到 3 级并持续锁定！
	for _, fleet := range snapshot.OwnFleets() {
		if s.assignment(fleet.FleetID).Role != "main" {
			continue
		}
		existing := active[fleet.FleetID]
		if len(existing) >= 2 {
			continue
		}
		d4ys := []game.AirUnit{}
		bombers := []game.AirUnit{}
		for _, carrier := range snapshot.Aviation.Carriers {
			if !carrierAvailable(carrier) || fleetByCarrier[carrier.UnitID] != fleet.FleetID {
				continue
			}
			for _, aircraft := range carrier.Aircraft {
				if used[aircraft.ID] || aircraft.TaskID != "" || aircraft.Damaged || aircraft.Maintenance > 0 || !assignableStatus(aircraft.Status) {
					continue
				}
				if aircraft.Kind == "recon" && !aircraft.Seaplane {
					d4ys = append(d4ys, aircraft)
				} else if aircraft.Kind == "dive_bomber" || aircraft.Kind == "torpedo_bomber" {
					bombers = append(bombers, aircraft)
				}
			}
		}
		sort.Slice(d4ys, func(i, j int) bool { return d4ys[i].ID < d4ys[j].ID })
		sort.Slice(bombers, func(i, j int) bool { return bombers[i].ID < bombers[j].ID })
		source := marianasReconSource{id: fleet.FleetID, coord: fleet.Coord}

		// 优先放出苍龙 D4Y1（半径 12 hex）
		for len(existing) < 2 && len(d4ys) > 0 {
			heading, width := s.midwayJapanReconSector(snapshot, memory, source, existing)
			if heading == "" || stringInSlice(heading, existing) {
				break
			}
			ids := []string{d4ys[0].ID}
			d4ys = d4ys[1:]
			orders = append(orders, game.Order{Type: "LAUNCH_RECON", AircraftIDs: ids, Heading: heading, SectorWidth: width})
			if width >= 120 {
				orders = append(orders, game.Order{Type: "SET_AIR_CYCLE", AircraftIDs: ids, Cycle: true})
			}
			reserveReadyLaunches(snapshot, ids)
			used[ids[0]] = true
			existing = append(existing, heading)
			active[fleet.FleetID] = existing
			memory.ReconOffset++
		}

		// 仅在 10 hex 内缺少新鲜 3 级敌航母、且攻击机充足（>= 12 架）时，抽 3 架 D3A/B5N（半径 10 hex）补远距主搜索槽，快速将美军提级至 3 级。
		hasFreshCarrierInRange := false
		for _, contact := range snapshot.Contacts() {
			if contact.ContactLevel >= 3 && contact.ContactStaleTurns == 0 && fleetHasCarrierContact(contact) && game.Distance(fleet.Coord, contact.Coord) <= 10 {
				hasFreshCarrierInRange = true
				break
			}
		}
		for !hasFreshCarrierInRange && len(existing) < 2 && len(bombers) >= 12 {
			group := pickSameReconBatch(bombers, 3)
			if len(group) == 0 {
				break
			}
			heading, width := s.midwayJapanReconSector(snapshot, memory, source, existing)
			if heading == "" || stringInSlice(heading, existing) {
				break
			}
			ids := carrierIDs(group)
			orders = append(orders, game.Order{Type: "LAUNCH_RECON", AircraftIDs: ids, Heading: heading, SectorWidth: width})
			if width >= 120 {
				orders = append(orders, game.Order{Type: "SET_AIR_CYCLE", AircraftIDs: ids, Cycle: true})
			}
			reserveReadyLaunches(snapshot, ids)
			for _, id := range ids {
				used[id] = true
			}
			bombers = filterUsedAircraft(bombers, used)
			existing = append(existing, heading)
			active[fleet.FleetID] = existing
			memory.ReconOffset++
		}
	}

	// 2. 水侦（KIDO_BUTAI 6 架 E13A + KONDO 8 架 E13A）：
	//    主力舰队的 E13A 优先通过 TaskID 附着到本舰队远距侦察组白嫖 8 hex 内警戒骰子（不抢远距槽）；
	//    近藤舰队则用 3 架编队占满 2 组扇区掩护田中与翼侧。
	sources := coralReconSources(snapshot, used, false)
	for _, source := range sources {
		if source.ground {
			continue
		}
		if s.assignment(source.id).Role == "main" {
			joinTasks := coralUSActiveFleetReconTasks(snapshot, source.id)
			if len(joinTasks) > 0 {
				taskIndex := 0
				for len(source.aircraft) > 0 && taskIndex < 2 {
					group := pickSameReconBatch(source.aircraft, 2)
					if len(group) == 0 {
						break
					}
					targetTask := joinTasks[taskIndex%len(joinTasks)]
					taskIndex++
					ids := carrierIDs(group)
					orders = append(orders, game.Order{Type: "LAUNCH_RECON", AircraftIDs: ids, TaskID: targetTask.ID})
					reserveReadyLaunches(snapshot, ids)
					for _, id := range ids {
						used[id] = true
					}
					source.aircraft = filterUsedAircraft(source.aircraft, used)
				}
				continue
			}
			if len(active[source.id]) > 0 {
				continue
			}
		}
		existing := active[source.id]
		for len(existing) < 2 && len(source.aircraft) > 0 {
			batchMax := 3
			if !source.aircraft[0].Seaplane {
				batchMax = 1
			}
			group := pickSameReconBatch(source.aircraft, batchMax)
			if len(group) == 0 {
				break
			}
			ids := carrierIDs(group)
			heading, width := s.midwayJapanReconSector(snapshot, memory, source, existing)
			if heading == "" || stringInSlice(heading, existing) {
				break
			}
			cycle := width >= 120
			orders = append(orders, game.Order{Type: "LAUNCH_RECON", AircraftIDs: ids, Heading: heading, SectorWidth: width})
			if cycle {
				orders = append(orders, game.Order{Type: "SET_AIR_CYCLE", AircraftIDs: ids, Cycle: true})
			}
			reserveReadyLaunches(snapshot, ids)
			for _, id := range ids {
				used[id] = true
			}
			source.aircraft = filterUsedAircraft(source.aircraft, used)
			existing = append(existing, heading)
			active[source.id] = existing
			memory.ReconOffset++
		}
	}
	return orders
}

func (s *HeuristicStrategy) midwayJapanUrgentReconHeading(snapshot *Snapshot, memory *Memory, origin string) string {
	bestCoord, bestScore := "", -1<<30
	seen := map[string]bool{}
	for _, contact := range snapshot.Contacts() {
		if contact.Coord == "" || contact.ContactLevel == 0 {
			continue
		}
		seen[contact.FleetID] = true
		if contact.ContactLevel >= 3 && contact.ContactStaleTurns < 2 {
			continue
		}
		score := contact.ContactStaleTurns*10 - game.Distance(origin, contact.Coord)
		if contact.ContactLevel < 3 {
			score += 300
		}
		if fleetHasCarrierContact(contact) {
			score += 150
		}
		if score > bestScore {
			bestScore, bestCoord = score, contact.Coord
		}
	}
	if memory != nil {
		for id, contact := range memory.Contacts {
			if seen[id] || contact.Coord == "" || contact.ContactLevel == 0 {
				continue
			}
			stale := snapshot.Turn - contact.LastSeenTurn
			if stale < 0 || stale > 24 {
				continue
			}
			if contact.ContactLevel >= 3 && stale < 2 {
				continue
			}
			coord := estimateContactCoord(contact, snapshot.Turn)
			score := stale*6 - game.Distance(origin, coord)
			if contact.ContactLevel < 3 {
				score += 260
			}
			if contactMemoryHasCarrier(contact) {
				score += 150
			}
			if score > bestScore {
				bestScore, bestCoord = score, coord
			}
		}
	}
	if bestCoord != "" {
		return headingBetween(origin, bestCoord)
	}
	return coralUSInferredAirThreatHeading(snapshot, origin)
}

func (s *HeuristicStrategy) midwayJapanReconSector(snapshot *Snapshot, memory *Memory, source marianasReconSource, existing []string) (string, int) {
	type reconCandidate struct {
		coord string
		score int
	}
	candidates := []reconCandidate{}
	seen := map[string]bool{}
	for _, contact := range snapshot.Contacts() {
		if contact.Coord == "" || contact.ContactLevel == 0 {
			continue
		}
		seen[contact.FleetID] = true
		needsUpgrade := contact.ContactLevel < 3
		needsRefresh := contact.ContactStaleTurns >= 2 && contact.ContactStaleTurns <= 16
		if !needsUpgrade && !needsRefresh {
			continue
		}
		score := contact.ContactStaleTurns*10 - game.Distance(source.coord, contact.Coord)
		if needsUpgrade {
			score += 260 + contact.ContactLevel*20
		}
		if fleetHasCarrierContact(contact) {
			score += 140
		}
		candidates = append(candidates, reconCandidate{coord: contact.Coord, score: score})
	}
	if memory != nil {
		for id, contact := range memory.Contacts {
			if seen[id] || contact.Coord == "" || contact.ContactLevel == 0 {
				continue
			}
			stale := snapshot.Turn - contact.LastSeenTurn
			// 记住昨晚美军进场留下的 1 级接触（最多跨夜 24 回合），破晓第一波立刻朝该方向打 60° 窄扇区反搜！
			needsUpgrade := contact.ContactLevel < 3 && stale >= 0 && stale <= 24
			needsRefresh := stale >= 2 && stale <= 20
			if !needsUpgrade && !needsRefresh {
				continue
			}
			coord := estimateContactCoord(contact, snapshot.Turn)
			score := stale*6 + contact.ContactLevel*4 - game.Distance(source.coord, coord)
			if needsUpgrade {
				score += 240
			}
			if contactMemoryHasCarrier(contact) {
				score += 140
			}
			candidates = append(candidates, reconCandidate{coord: coord, score: score})
		}
	}
	offset := memory.ReconOffset + stableSourceOffset(source.id)
	if len(candidates) > 0 {
		sort.Slice(candidates, func(i, j int) bool {
			if candidates[i].score != candidates[j].score {
				return candidates[i].score > candidates[j].score
			}
			return candidates[i].coord < candidates[j].coord
		})
		for attempts := 0; attempts < 3; attempts++ {
			base := headingBetween(source.coord, candidates[(offset+attempts)%len(candidates)].coord)
			heading := fanHeading(base, offset+attempts)
			if heading != "" && !stringInSlice(heading, existing) {
				return heading, 60
			}
		}
	}

	if inferred := coralUSInferredAirThreatHeading(snapshot, source.coord); inferred != "" && !stringInSlice(inferred, existing) {
		return inferred, 60
	}

	// 常规广搜优先覆盖美军最常见伏击侧翼（北线重点 NE+E+NW 护北翼；南线重点 SE+E+SW 护南翼）
	preferred := []string{"NE", "E", "NW", "SE"}
	if row, _, err := game.ParseCoord(source.coord); err == nil && row > 24 {
		preferred = []string{"SE", "E", "SW", "NE"}
	}
	for _, heading := range preferred {
		if !stringInSlice(heading, existing) {
			return heading, 120
		}
	}
	return "", 120
}
