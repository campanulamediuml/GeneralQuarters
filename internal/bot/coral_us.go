package bot

import (
	"encoding/json"
	"sort"

	"generalquarters/internal/game"
)

const (
	coralUSMoresbyCoord       = "1611"
	coralUSCairnsCoord        = "3707"
	coralUSTownsvilleCoord    = "4410"
	coralUSRaiderHoldCoord    = "2216"
	coralUSRaiderTransitCoord = "3124"
	coralUSLaeCoord           = "0910"
)

var coralUSMainPatrolWaypoints = []string{"2820", "3022", "2618", "3124"}

const (
	coralUSPreserveAnchor     = "3820"
	coralUSSafeStandoff       = 12
	coralUSPreserveStandoff   = 14
	coralUSPreserveCommitTurn = 210
)

func coralUSPartnerFormationPenalty(coord, partnerCoord string) int {
	if partnerCoord == "" {
		return 0
	}
	gap := game.Distance(coord, partnerCoord)
	// 规则：CAP 掩护自身 hex 及周围 1 hex。
	// 两支美军航母保持精准 1 hex 间距，既共享双舰 6 架 F4F 联防 CAP 伞，又避免同格被日军一波 22 机双杀。
	if gap == 1 {
		return 0
	}
	if gap == 0 {
		return 15
	}
	return (gap - 1) * 45
}

func (s *HeuristicStrategy) coralUS() bool {
	return s.profile.Campaign == "coral_us"
}

func (s *HeuristicStrategy) coralUSThreatChanged(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, carrier bool, intent MovementIntent) bool {
	if !s.coralUS() {
		return false
	}
	assignment := s.assignment(fleet.FleetID)
	if assignment.Role == "surface_raider" || !carrier {
		threats := coralUSCarrierThreats(snapshot, memory)
		if snapshot.EnemyShoreSupplies[coralUSMoresbyCoord] > 0 && coralUSRaiderCanIntercept(snapshot, fleet, coralUSMoresbyCoord, threats, true) && intent.Kind != movementNightIntercept {
			return true
		}
		if target, ok := bestCoralUSRaiderTarget(snapshot, memory, fleet); ok && coralUSRaiderCanIntercept(snapshot, fleet, target.coord, threats, false) && intent.Kind != movementNightIntercept {
			return true
		}
		if !nightOps(snapshot) {
			if intent.Kind == movementNightIntercept {
				urgent := snapshot.EnemyShoreSupplies[coralUSMoresbyCoord] > 0 || (intent.Destination != "" && game.Distance(intent.Destination, coralUSMoresbyCoord) <= 6)
				if !urgent || !coralUSRaiderCanIntercept(snapshot, fleet, intent.Destination, threats, snapshot.EnemyShoreSupplies[coralUSMoresbyCoord] > 0) {
					return true
				}
			}
			if coralUSSurfaceUnderAirThreat(snapshot, fleet) && intent.Kind != movementWithdraw {
				return true
			}
			for _, threat := range threats {
				if game.Distance(fleet.Coord, threat.coord) <= s.profile.OpposingStrikeRadius && intent.Kind != movementWithdraw {
					return true
				}
			}
		}
		return false
	}
	threats := coralUSCarrierThreats(snapshot, memory)
	preserve := coralUSAdvantagePreserve(snapshot, memory) || coralUSCarrierShouldPreserveSelf(snapshot, fleet) || (!nightOps(snapshot) && coralUSUnderBlindAirAttack(snapshot, fleet, threats))
	if preserve && intent.Kind != movementWithdraw {
		return true
	}
	if !preserve && intent.Kind == movementWithdraw {
		// 原本在撤退/保全，但莫尔兹比突发危机（滩头物资或 6DS 闯近）时立刻中断撤退北上救火。
		if snapshot.EnemyShoreSupplies[coralUSMoresbyCoord] > 0 || coralUSTransportThreatensMoresby(snapshot, memory) {
			return true
		}
	}
	if intent.Kind == movementPatrol && (len(threats) > 0 || snapshot.EnemyShoreSupplies[coralUSMoresbyCoord] > 0) {
		return true
	}
	if intent.Kind == movementPatrol {
		if _, ok := bestCoralUSTransportContact(snapshot, memory); ok {
			return true
		}
	}
	if !nightOps(snapshot) && len(threats) > 0 {
		for _, threat := range threats {
			if game.Distance(fleet.Coord, threat.coord) <= coralUSSafeStandoff && intent.Kind != movementWithdraw {
				return true
			}
		}
	}
	if nightOps(snapshot) && len(threats) > 0 {
		for _, threat := range threats {
			if game.Distance(fleet.Coord, threat.coord) < 6 && intent.Kind != movementWithdraw {
				return true
			}
		}
	}
	return false
}

func (s *HeuristicStrategy) newCoralUSMovementIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, fleetIndex int, carrier bool, previous MovementIntent) MovementIntent {
	assignment := s.assignment(fleet.FleetID)
	if assignment.Role == "surface_raider" {
		return s.newCoralUSSurfaceRaiderIntent(snapshot, memory, fleet, previous)
	}
	if carrier {
		return s.newCoralUSMainCarrierIntent(snapshot, memory, fleet, fleetIndex, previous)
	}
	return s.newCoralUSEscortSurvivorIntent(snapshot, memory, fleet, previous)
}

func (s *HeuristicStrategy) newCoralUSMainCarrierIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, fleetIndex int, previous MovementIntent) MovementIntent {
	radius := s.fleetStrikeRadius(snapshot, fleet.FleetID)
	if radius <= 0 {
		radius = 8
	}
	threats := coralUSCarrierThreats(snapshot, memory)
	contact := bestCoralUSMainTarget(snapshot, memory, fleet)
	selfPreserve := coralUSCarrierShouldPreserveSelf(snapshot, fleet)
	advantagePreserve := coralUSAdvantagePreserve(snapshot, memory)

	// 1. 单舰重创/攻击机打残：立刻脱离敌航母打击圈保全 22–24 VP，绝不硬撑送沉。
	if selfPreserve {
		safe := maxInt(s.profile.OpposingStrikeRadius+3, 13)
		return s.newCoralUSWithdrawIntent(snapshot, fleet, previous, threats, safe, coralUSPreserveAnchor, "")
	}

	// 1.5 盲区预警：白天被雷达截获来袭敌方攻击波、或己方航母刚掉血却看不到敌航母（正单方面挨盲打），
	// 立刻向西南己方视野安全区拉断接触，绝不傻站原地挨第二波。
	if !nightOps(snapshot) && coralUSUnderBlindAirAttack(snapshot, fleet, threats) {
		return s.newCoralUSWithdrawIntent(snapshot, fleet, previous, threats, coralUSSafeStandoff, coralUSPreserveAnchor, "")
	}

	// 2. 战略底线稳固且已取得明显优势（或进入中后期收官）：优势撤退保全航母，把防港交给岸基 + TF44 + 潜艇。
	if advantagePreserve {
		leaderDest := s.coralUSLeaderAnchor(snapshot, memory, fleet.FleetID, true)
		return s.newCoralUSWithdrawIntent(snapshot, fleet, previous, threats, coralUSPreserveStandoff, coralUSPreserveAnchor, leaderDest)
	}

	// 3. 副队航母（TF17）在领队（TF11）健康且有明确航向时，紧贴领队目标相邻 1 hex 齐头并进，
	// 维持双舰 6 架 F4F 热加油联防 CAP 伞，避免单舰落单被吃。
	leaderDest := s.coralUSLeaderAnchor(snapshot, memory, fleet.FleetID, false)
	if leaderDest != "" {
		kind := movementManeuver
		if memory != nil {
			if leaderIntent, ok := memory.Movements["TF11"]; ok && leaderIntent.Kind != "" {
				kind = leaderIntent.Kind
			}
		}
		return MovementIntent{
			Kind:          kind,
			TargetFleetID: contact.id,
			ReplanTurn:    snapshot.Turn + 1,
			Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
				score := coralUSPartnerFormationPenalty(coord, leaderDest)
				if contact.id != "" {
					if nightOps(snapshot) {
						if dist := game.Distance(coord, contact.coord); dist < 6 {
							score += (6 - dist) * 700
						}
					} else if dist := game.Distance(coord, contact.coord); dist < 5 {
						score += (5 - dist) * 400
					}
				}
				return score
			}),
		}
	}

	healthyUSCarriers := coralUSHealthyCarrierCount(snapshot)
	moresbyCrisis := snapshot.EnemyShoreSupplies[coralUSMoresbyCoord] > 0 || coralUSTransportThreatensMoresby(snapshot, memory)

	if contact.id != "" {
		distance := game.Distance(fleet.Coord, contact.coord)
		if contact.isCarrier {
			enemyCarriers := contact.carrierCount
			if enemyCarriers <= 0 {
				enemyCarriers = 1
			}
			// 兵力处于绝对劣势（我方仅剩 1 艘健康航母面对满编 2 CV 主力）：不硬拼，拉出打击圈改为机会主义游击。
			if healthyUSCarriers < enemyCarriers && !moresbyCrisis {
				if distance <= radius && !nightOps(snapshot) && carrierStrikeActive(snapshot, fleet.FleetID) && distance >= 5 {
					return MovementIntent{
						Kind:          movementManeuver,
						TargetFleetID: contact.id,
						Destination:   fleet.Coord,
						ReplanTurn:    snapshot.Turn + 1,
					}
				}
				return s.newCoralUSWithdrawIntent(snapshot, fleet, previous, threats, coralUSSafeStandoff, coralUSPreserveAnchor, "")
			}

			if nightOps(snapshot) {
				// 夜间是美军打破 MO 10 hex 放风筝优势的最佳窗口：
				// 双舰健康时夜间保持 >= 6 hex 防夜战雷击，同时前压到 6–7 hex，争取拂晓先手齐射。
				desired := 6
				return MovementIntent{
					Kind:          movementApproach,
					TargetFleetID: contact.id,
					ReplanTurn:    snapshot.Turn + 1,
					Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
						score := absInt(game.Distance(coord, contact.coord)-desired) * 16
						for _, threat := range threats {
							if threatDist := game.Distance(coord, threat.coord); threatDist < 6 {
								score += (6 - threatDist) * 700
							}
						}
						return score
					}),
				}
			}

			// 白天已在有效 SBD 射程内（<= 8 hex）：稳住放飞/收完这一波，把握换血窗口。
			if distance <= radius && distance >= 5 {
				if carrierStrikeActive(snapshot, fleet.FleetID) {
					return MovementIntent{
						Kind:          movementManeuver,
						TargetFleetID: contact.id,
						Destination:   fleet.Coord,
						ReplanTurn:    snapshot.Turn + 1,
					}
				}
				desired := minInt(radius, 7)
				return MovementIntent{
					Kind:          movementManeuver,
					TargetFleetID: contact.id,
					ReplanTurn:    snapshot.Turn + 1,
					Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
						score := absInt(game.Distance(coord, contact.coord)-desired) * 16
						if d := game.Distance(coord, contact.coord); d < 5 {
							score += (5 - d) * 400
						}
						return score
					}),
				}
			}

			// 白天处于 MO 射程外或放风筝区（> 8 hex）：
			// 只在兵力占优（如 2 CV 抓 1 CV 祥凤/残编 MO）或临近黄昏准备入夜贴脸时前压；
			// 面对满编双航母 MO 绝不白天从 10–12 hex 硬冲白吃长程风筝，果断拉出 12+ hex 脱离等机会。
			duskWindow := snapshot.Clock != nil && snapshot.Clock.NightInTurns >= 0 && snapshot.Clock.NightInTurns <= 8
			favorableDayPursuit := healthyUSCarriers > enemyCarriers || duskWindow
			if !favorableDayPursuit && distance <= coralUSSafeStandoff+2 {
				return s.newCoralUSWithdrawIntent(snapshot, fleet, previous, threats, coralUSSafeStandoff, coralUSPreserveAnchor, "")
			}
			if !favorableDayPursuit {
				// 敌主力航母还在远端：保持谨慎警戒巡逻，不主动往 MO 射程里撞。
				waypoint := s.coralUSPatrolWaypoint(snapshot)
				return MovementIntent{
					Kind:       movementPatrol,
					ReplanTurn: snapshot.Turn + 2,
					Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
						score := game.Distance(coord, waypoint) * 10
						for _, threat := range threats {
							if d := game.Distance(coord, threat.coord); d < coralUSSafeStandoff {
								score += (coralUSSafeStandoff - d) * 450
							}
						}
						return score
					}),
				}
			}

			// 兵力占优（抓祥凤/残编 MO）或黄昏贴脸窗口：坚决推进至 6–7 hex 吃掉目标。
			desired := 6
			if distance > radius && contact.stale <= 1 && distance <= radius+10 {
				if flank, ok := s.newCarrierFlankIntent(snapshot, fleet, fleetIndex, contact.toEstimated(), desired, 5, radius+4); ok {
					return flank
				}
			}
			return MovementIntent{
				Kind:          movementApproach,
				TargetFleetID: contact.id,
				ReplanTurn:    snapshot.Turn + 1,
				Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
					score := absInt(game.Distance(coord, contact.coord)-desired) * 16
					if d := game.Distance(coord, contact.coord); d < 5 {
						score += (5 - d) * 400
					}
					return score
				}),
			}
		}

		// 未提级到 3 级的不明接触（无法确认是否含满编双航母）：
		// 白天绝不盲冲进 10 hex 挨伏击，先在外围保持安全距离，等侦察机窄扇区提级确认身份后再决定是否接战。
		if !contact.confirmed {
			if !nightOps(snapshot) && distance <= coralUSSafeStandoff+1 {
				return s.newCoralUSWithdrawIntent(snapshot, fleet, previous, threats, coralUSSafeStandoff, coralUSPatrolFallback(snapshot), "")
			}
			waypoint := s.coralUSPatrolWaypoint(snapshot)
			return MovementIntent{
				Kind:       movementPatrol,
				ReplanTurn: snapshot.Turn + 2,
				Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
					score := game.Distance(coord, waypoint) * 10
					if !nightOps(snapshot) {
						for _, threat := range threats {
							if d := game.Distance(coord, threat.coord); d < coralUSSafeStandoff {
								score += (coralUSSafeStandoff - d) * 450
							}
						}
					} else if d := game.Distance(coord, contact.coord); d < 8 {
						score += (8 - d) * 500
					}
					return score
				}),
			}
		}

		// 非航母目标（6DS 运输队等软柿子）：
		// 只要不撞进 MO 白天 10 hex 掩护圈（或莫尔兹比告急必须硬救），坚决推进到 SBD 射程内吃掉！
		if !nightOps(snapshot) && !moresbyCrisis && coralUSCoordThreatenedByMajorCarrier(snapshot, memory, contact.coord, s.profile.OpposingStrikeRadius) {
			// 目标躲在满编 MO 伞下：先在外侧等待机会，不为了几艘运输船把航母送进 MO 嘴里。
			return s.newCoralUSWithdrawIntent(snapshot, fleet, previous, threats, coralUSSafeStandoff, coralUSPatrolFallback(snapshot), "")
		}
		if nightOps(snapshot) {
			desired := 5
			return MovementIntent{
				Kind:          movementApproach,
				TargetFleetID: contact.id,
				ReplanTurn:    snapshot.Turn + 1,
				Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
					score := absInt(game.Distance(coord, contact.coord)-desired) * 16
					for _, threat := range threats {
						if threatDist := game.Distance(coord, threat.coord); threatDist < 6 {
							score += (6 - threatDist) * 700
						}
					}
					return score
				}),
			}
		}
		if distance <= radius && carrierStrikeActive(snapshot, fleet.FleetID) && distance >= 5 {
			return MovementIntent{
				Kind:          movementManeuver,
				TargetFleetID: contact.id,
				Destination:   fleet.Coord,
				ReplanTurn:    snapshot.Turn + 1,
			}
		}
		desired := minInt(radius, 7)
		kind := movementManeuver
		if distance > radius {
			kind = movementApproach
		}
		return MovementIntent{
			Kind:          kind,
			TargetFleetID: contact.id,
			ReplanTurn:    snapshot.Turn + 1,
			Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
				score := absInt(game.Distance(coord, contact.coord)-desired) * 16
				if d := game.Distance(coord, contact.coord); d < 5 {
					score += (5 - d) * 400
				}
				if !moresbyCrisis {
					for _, threat := range threats {
						if threat.id == contact.id {
							continue
						}
						if td := game.Distance(coord, threat.coord); td < coralUSSafeStandoff {
							score += (coralUSSafeStandoff - td) * 350
						}
					}
				}
				return score
			}),
		}
	}

	if snapshot.EnemyShoreSupplies[coralUSMoresbyCoord] > 0 {
		desired := minInt(radius, 7)
		return MovementIntent{
			Kind:       movementSupport,
			Objective:  coralUSMoresbyCoord,
			ReplanTurn: snapshot.Turn + 2,
			Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
				return absInt(game.Distance(coord, coralUSMoresbyCoord)-desired) * 12
			}),
		}
	}

	waypoint := s.coralUSPatrolWaypoint(snapshot)
	return MovementIntent{
		Kind:       movementPatrol,
		ReplanTurn: snapshot.Turn + 4,
		Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
			score := game.Distance(coord, waypoint) * 10
			if !nightOps(snapshot) {
				for _, threat := range threats {
					if d := game.Distance(coord, threat.coord); d < coralUSSafeStandoff {
						score += (coralUSSafeStandoff - d) * 450
					}
				}
			}
			return score
		}),
	}
}

func (s *HeuristicStrategy) newCoralUSWithdrawIntent(snapshot *Snapshot, fleet game.FleetGroup, previous MovementIntent, threats []estimatedContact, safe int, anchor string, partnerDest string) MovementIntent {
	targetID := ""
	if len(threats) > 0 {
		targetID = threats[0].id
	}
	if anchor == "" {
		anchor = coralUSPreserveAnchor
	}
	return MovementIntent{
		Kind:          movementWithdraw,
		TargetFleetID: targetID,
		ReplanTurn:    snapshot.Turn + 2,
		Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
			score := game.Distance(coord, anchor) * 6
			if partnerDest != "" {
				score += coralUSPartnerFormationPenalty(coord, partnerDest)
			}
			for _, threat := range threats {
				if distance := game.Distance(coord, threat.coord); distance < safe {
					score += (safe - distance) * 550
				}
			}
			return score
		}),
	}
}

func coralUSPatrolFallback(snapshot *Snapshot) string {
	return coralUSMainPatrolWaypoints[(snapshot.Turn/14)%len(coralUSMainPatrolWaypoints)]
}

func (s *HeuristicStrategy) newCoralUSSurfaceRaiderIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, previous MovementIntent) MovementIntent {
	threats := coralUSCarrierThreats(snapshot, memory)
	night := nightOps(snapshot)
	carrierThreatNear := func(coord string, limit int) bool {
		if night {
			return false
		}
		for _, threat := range threats {
			if game.Distance(coord, threat.coord) <= limit {
				return true
			}
		}
		return false
	}

	// 1. 莫尔兹比已有日军滩头物资：夜间或无敌航母/空中威慑时直接冲进 1611 炮击清滩。
	if snapshot.EnemyShoreSupplies[coralUSMoresbyCoord] > 0 && coralUSRaiderCanIntercept(snapshot, fleet, coralUSMoresbyCoord, threats, true) {
		return MovementIntent{
			Kind:        movementNightIntercept,
			Objective:   coralUSMoresbyCoord,
			Destination: coralUSMoresbyCoord,
			ReplanTurn:  snapshot.Turn + 1,
		}
	}

	// 2. 昼伏夜出 + 限距突袭：夜间拦截逼近莫尔兹比 10 hex 内的 6DS；白天仅在敌人已贴近 1611（<= 6 hex）且无空中/航母威胁时救火。
	if target, ok := bestCoralUSRaiderTarget(snapshot, memory, fleet); ok && coralUSRaiderCanIntercept(snapshot, fleet, target.coord, threats, false) {
		return MovementIntent{
			Kind:          movementNightIntercept,
			TargetFleetID: target.id,
			Destination:   target.coord,
			ReplanTurn:    snapshot.Turn + 1,
		}
	}

	// 3. 白天若日军航母逼近至射程内，或雷达发现来袭敌机/近距敌侦察机（已被盯上），立刻拉远回避或靠拢己方航母借 CAP。
	if !night && ((len(threats) > 0 && carrierThreatNear(fleet.Coord, s.profile.OpposingStrikeRadius)) || coralUSSurfaceUnderAirThreat(snapshot, fleet)) {
		carrierCoord := nearestFriendlyCarrier(snapshot, fleet)
		targetID := ""
		if len(threats) > 0 {
			targetID = threats[0].id
		}
		return MovementIntent{
			Kind:          movementWithdraw,
			TargetFleetID: targetID,
			ReplanTurn:    snapshot.Turn + 2,
			Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
				score := game.Distance(coord, coralUSPreserveAnchor) * 6
				if carrierCoord != "" {
					score += absInt(game.Distance(coord, carrierCoord)-1) * 18
				}
				for _, threat := range threats {
					if dist := game.Distance(coord, threat.coord); dist <= s.profile.OpposingStrikeRadius+2 {
						score += (s.profile.OpposingStrikeRadius + 3 - dist) * 450
					}
				}
				return score
			}),
		}
	}

	// 4. 开局先绕西南安全外线（3124）避开 MO 首日东线 10 hex 盲区，再进驻莫尔兹比西南门户（2216）待命。
	holdCoord := coralUSRaiderHoldCoord
	if snapshot.Turn < 34 {
		holdCoord = coralUSRaiderTransitCoord
	}
	return MovementIntent{
		Kind:       movementPatrol,
		Objective:  holdCoord,
		ReplanTurn: snapshot.Turn + 3,
		Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
			score := game.Distance(coord, holdCoord) * 10
			if !night {
				for _, threat := range threats {
					if dist := game.Distance(coord, threat.coord); dist <= s.profile.OpposingStrikeRadius+1 {
						score += (s.profile.OpposingStrikeRadius + 2 - dist) * 400
					}
				}
			}
			return score
		}),
	}
}

// newCoralUSEscortSurvivorIntent 处理失去航母的原主力护卫队（如列克星敦沉没后的 TF11 巡洋/驱逐舰队）：
// 优先贴靠仍存活的己方航母借 CAP 防空并继续护航，绝不白天单枪匹马暴露在 MO 射程内白送 14 VP；
// 仅在夜间或莫尔兹比突发滩头/6DS 危机且无敌航母威慑时出击截杀。
func (s *HeuristicStrategy) newCoralUSEscortSurvivorIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, previous MovementIntent) MovementIntent {
	threats := coralUSCarrierThreats(snapshot, memory)
	night := nightOps(snapshot)
	carrierThreatNear := func(coord string, limit int) bool {
		if night {
			return false
		}
		for _, threat := range threats {
			if game.Distance(coord, threat.coord) <= limit {
				return true
			}
		}
		return false
	}
	if snapshot.EnemyShoreSupplies[coralUSMoresbyCoord] > 0 && coralUSRaiderCanIntercept(snapshot, fleet, coralUSMoresbyCoord, threats, true) {
		return MovementIntent{
			Kind:        movementNightIntercept,
			Objective:   coralUSMoresbyCoord,
			Destination: coralUSMoresbyCoord,
			ReplanTurn:  snapshot.Turn + 1,
		}
	}
	if target, ok := bestCoralUSRaiderTarget(snapshot, memory, fleet); ok && coralUSRaiderCanIntercept(snapshot, fleet, target.coord, threats, false) {
		return MovementIntent{
			Kind:          movementNightIntercept,
			TargetFleetID: target.id,
			Destination:   target.coord,
			ReplanTurn:    snapshot.Turn + 1,
		}
	}

	carrierCoord := nearestFriendlyCarrier(snapshot, fleet)
	if carrierCoord != "" {
		// 跟随仍存活的己方航母（保持 1 hex 共享 F4F CAP 伞），随航母一并保全或出击。
		targetCoord := carrierCoord
		if memory != nil {
			for _, own := range snapshot.OwnFleets() {
				ownCarrier, _, withdrawing := fleetRole(own)
				if !ownCarrier || withdrawing {
					continue
				}
				if intent, ok := memory.Movements[own.FleetID]; ok && intent.Destination != "" {
					targetCoord = intent.Destination
					break
				}
			}
		}
		kind := movementEscort
		if !night && (coralUSSurfaceUnderAirThreat(snapshot, fleet) || carrierThreatNear(fleet.Coord, s.profile.OpposingStrikeRadius)) {
			kind = movementWithdraw
		}
		return MovementIntent{
			Kind:       kind,
			Objective:  targetCoord,
			ReplanTurn: snapshot.Turn + 1,
			Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
				score := coralUSPartnerFormationPenalty(coord, targetCoord)
				if !night {
					for _, threat := range threats {
						if dist := game.Distance(coord, threat.coord); dist <= s.profile.OpposingStrikeRadius+1 {
							score += (s.profile.OpposingStrikeRadius + 2 - dist) * 450
						}
					}
				}
				return score
			}),
		}
	}
	return s.newCoralUSSurfaceRaiderIntent(snapshot, memory, fleet, previous)
}

type coralUSTarget struct {
	id           string
	coord        string
	stale        int
	value        int
	isCarrier    bool
	carrierCount int
	confirmed    bool
}

func (t coralUSTarget) toEstimated() estimatedContact {
	return estimatedContact{id: t.id, coord: t.coord, stale: t.stale, value: t.value}
}

func bestCoralUSMainTarget(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup) coralUSTarget {
	best := coralUSTarget{}
	bestScore := -1 << 30
	consider := func(id, coord string, level, stale int, capitals []string, hasTransport bool) {
		if id == "" || coord == "" || level < 1 || stale > 6 {
			return
		}
		if level == 1 && stale > 2 {
			return
		}
		if level == 2 && stale > 3 {
			return
		}
		carrierCount := 0
		value := level * 40
		for _, kind := range capitals {
			switch kind {
			case "carrier":
				carrierCount++
				value += 300
			case "battleship":
				value += 140
			case "heavy_cruiser":
				value += 55
			}
		}
		hasCarrier := carrierCount > 0
		// 机会主义偏好：孤立的单艘航母（祥凤/残编 MO）且远离满编双航母主力时，优先吃掉软柿子。
		if carrierCount == 1 && !coralUSCoordThreatenedByMajorCarrier(snapshot, memory, coord, 10) {
			value += 260
		}
		if hasTransport {
			value += 340
			if game.Distance(coord, coralUSMoresbyCoord) <= 10 {
				value += 360
			}
		}
		if level >= 3 && !hasCarrier && !hasTransport && stale > 2 {
			return
		}
		score := value*10 - stale*25 - game.Distance(fleet.Coord, coord)*6
		if score > bestScore || (score == bestScore && id < best.id) {
			best = coralUSTarget{id: id, coord: coord, stale: stale, value: value, isCarrier: hasCarrier, carrierCount: carrierCount, confirmed: level >= 3}
			bestScore = score
		}
	}
	seen := map[string]bool{}
	for _, contact := range snapshot.Contacts() {
		seen[contact.FleetID] = true
		consider(contact.FleetID, contact.Coord, contact.ContactLevel, contact.ContactStaleTurns, contact.ContactCapitals, fleetHasTransport(contact))
	}
	if memory != nil {
		for id, contact := range memory.Contacts {
			if seen[id] {
				continue
			}
			stale := maxInt(0, snapshot.Turn-contact.LastSeenTurn)
			consider(id, estimateContactCoord(contact, snapshot.Turn), contact.ContactLevel, stale, contact.ContactCapitals, false)
		}
	}
	return best
}

func coralUSTransportThreatensMoresby(snapshot *Snapshot, memory *Memory) bool {
	for _, contact := range snapshot.Contacts() {
		if contact.Coord == "" || contact.ContactLevel < 3 || contact.ContactStaleTurns > 2 || fleetHasCarrierContact(contact) {
			continue
		}
		if fleetHasTransport(contact) && game.Distance(contact.Coord, coralUSMoresbyCoord) <= 11 {
			return true
		}
	}
	return false
}

func coralUSCoordThreatenedByMajorCarrier(snapshot *Snapshot, memory *Memory, coord string, radius int) bool {
	for _, contact := range snapshot.Contacts() {
		if contact.Coord == "" || contact.ContactLevel < 3 || contact.ContactStaleTurns > 1 {
			continue
		}
		if countCapitalKind(contact.ContactCapitals, "carrier") >= 2 && game.Distance(coord, contact.Coord) <= radius {
			return true
		}
	}
	if memory != nil {
		for _, contact := range memory.Contacts {
			stale := snapshot.Turn - contact.LastSeenTurn
			if contact.Coord == "" || contact.ContactLevel < 3 || stale < 0 || stale > 3 {
				continue
			}
			if countCapitalKind(contact.ContactCapitals, "carrier") >= 2 {
				est := estimateContactCoord(contact, snapshot.Turn)
				if game.Distance(coord, est) <= radius {
					return true
				}
			}
		}
	}
	return false
}

// coralUSAdvantagePreserve 判断是否已达成“战略安全 + 明显优势/收官保全”条件：
// 珊瑚海美军只要守住莫尔兹比港，终局自动获得 +20 保港 VP，且列克星敦(22)+约克城(24)=46 VP 极其昂贵。
// 一旦战果已换赚或中后期局势稳固，航母直接南撤保全，把防港任务交给岸基机群、TF44 与潜艇。
func coralUSAdvantagePreserve(snapshot *Snapshot, memory *Memory) bool {
	if snapshot.EnemyShoreSupplies[coralUSMoresbyCoord] > 0 {
		return false
	}
	if coralUSTransportThreatensMoresby(snapshot, memory) {
		return false
	}
	ownCombatVP := 0.0
	enemyVP := 0.0
	if snapshot.Scores != nil {
		ownCombatVP = snapshot.Scores[snapshot.Faction()]
		enemyVP = snapshot.Scores[game.OppositeFaction(snapshot.Faction())]
	}
	projectedOwnVP := ownCombatVP + 20.0
	if ownCombatVP >= 12.0 && ownCombatVP >= enemyVP+6.0 {
		return true
	}
	if ownCombatVP >= 15.0 && projectedOwnVP >= enemyVP*1.45 {
		return true
	}
	if snapshot.Turn >= coralUSPreserveCommitTurn && projectedOwnVP >= enemyVP*1.35 {
		return true
	}
	return false
}

func coralUSHealthyCarrierCount(snapshot *Snapshot) int {
	count := 0
	for _, own := range snapshot.OwnFleets() {
		carrier, _, withdrawing := fleetRole(own)
		if !carrier || withdrawing || coralUSCarrierShouldPreserveSelf(snapshot, own) {
			continue
		}
		for index := range own.Members {
			if game.IsCarrier(&own.Members[index]) && own.Members[index].Strength > 0 {
				count++
			}
		}
	}
	return count
}

func bestCoralUSTransportContact(snapshot *Snapshot, memory *Memory) (estimatedContact, bool) {
	best := estimatedContact{}
	bestDist := 999
	for _, contact := range snapshot.Contacts() {
		if contact.Coord == "" || contact.ContactLevel < 3 || contact.ContactStaleTurns > 2 || fleetHasCarrierContact(contact) {
			continue
		}
		if !fleetHasTransport(contact) && game.Distance(contact.Coord, coralUSMoresbyCoord) > 10 {
			continue
		}
		if dist := game.Distance(contact.Coord, coralUSMoresbyCoord); dist < bestDist {
			best = estimatedContact{id: contact.FleetID, coord: contact.Coord, stale: contact.ContactStaleTurns, value: 220}
			bestDist = dist
		}
	}
	return best, best.id != ""
}

func coralUSRaiderCanIntercept(snapshot *Snapshot, fleet game.FleetGroup, targetCoord string, threats []estimatedContact, beachCrisis bool) bool {
	if targetCoord == "" {
		return false
	}
	if nightOps(snapshot) {
		return true
	}
	// 白天默认不出击远追（岸基轰炸机负责中远程消耗）；仅当莫尔兹比已有滩头物资，或敌舰已贴到 1611 家门口 6 hex 内时紧急救火。
	if !beachCrisis && game.Distance(targetCoord, coralUSMoresbyCoord) > 6 {
		return false
	}
	if coralUSSurfaceUnderAirThreat(snapshot, fleet) {
		return false
	}
	for _, threat := range threats {
		if game.Distance(targetCoord, threat.coord) <= 10 || game.Distance(fleet.Coord, threat.coord) <= 10 {
			return false
		}
	}
	return true
}

func bestCoralUSRaiderTarget(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup) (estimatedContact, bool) {
	best := estimatedContact{}
	bestScore := -1 << 30
	for _, contact := range snapshot.Contacts() {
		if contact.Coord == "" || contact.ContactLevel < 3 || contact.ContactStaleTurns > 2 || fleetHasCarrierContact(contact) {
			continue
		}
		distMoresby := game.Distance(contact.Coord, coralUSMoresbyCoord)
		distSelf := game.Distance(fleet.Coord, contact.Coord)
		// 严格限距：只拦截已闯过德伯因、进入莫尔兹比 10 hex 威胁区且距我方 10 hex 内（一晚能摸到）的目标，
		// 绝不跨半张图去追拉包尔 0923 或德伯因 1623 的运输队。
		if distMoresby > 10 || distSelf > 10 {
			continue
		}
		// 避免白天/夜间拿 2 CA 1 CL 去硬撞 6S 4 重巡（如果带航母已在上面排除）；只抓运输队或已逼近 1611 的敌舰。
		if !fleetHasTransport(contact) && countCapitalKind(contact.ContactCapitals, "heavy_cruiser") >= 3 {
			continue
		}
		score := 400 - distMoresby*15 - distSelf*6
		if fleetHasTransport(contact) {
			score += 300
		}
		if score > bestScore || (score == bestScore && contact.FleetID < best.id) {
			best = estimatedContact{id: contact.FleetID, coord: contact.Coord, stale: contact.ContactStaleTurns, value: score}
			bestScore = score
		}
	}
	return best, best.id != ""
}

func countCapitalKind(capitals []string, target string) int {
	count := 0
	for _, kind := range capitals {
		if kind == target {
			count++
		}
	}
	return count
}

func coralUSCarrierThreats(snapshot *Snapshot, memory *Memory) []estimatedContact {
	result := coralCarrierThreats(snapshot, memory)
	seen := map[string]bool{}
	for _, item := range result {
		seen[item.id] = true
	}
	// 谨慎态势感知：白天对尚未提级到 3 级的新鲜不明接触（1–2 级）也视为潜在航母威胁，
	// 避免盲区一头撞进 MO 10 hex 先手打击圈，待 B-17/PBY/SBD 提级确认是软目标后再出击。
	for _, contact := range snapshot.Contacts() {
		if seen[contact.FleetID] || contact.Coord == "" || contact.ContactLevel < 1 || contact.ContactLevel >= 3 || contact.ContactStaleTurns > 1 {
			continue
		}
		seen[contact.FleetID] = true
		result = append(result, estimatedContact{id: contact.FleetID, coord: contact.Coord, stale: contact.ContactStaleTurns, value: 80})
	}
	return result
}

// coralUSLeaderAnchor 让副队航母（TF17）在领队（TF11）完好时读取领队当回合的新目的地，
// 同回合全速齐头并进至相邻 1 hex，避免双方互相按旧坐标牵制。
func (s *HeuristicStrategy) coralUSLeaderAnchor(snapshot *Snapshot, memory *Memory, fleetID string, allowPreserve bool) string {
	if fleetID == "TF11" {
		return ""
	}
	for _, own := range snapshot.OwnFleets() {
		if own.FleetID != "TF11" {
			continue
		}
		carrier, _, withdrawing := fleetRole(own)
		if !carrier || withdrawing || (!allowPreserve && coralUSCarrierShouldPreserveSelf(snapshot, own)) {
			return ""
		}
		if memory != nil {
			if intent, ok := memory.Movements["TF11"]; ok && intent.Destination != "" {
				return intent.Destination
			}
		}
		return own.Coord
	}
	return ""
}

func (s *HeuristicStrategy) coralUSPatrolWaypoint(snapshot *Snapshot) string {
	// 开局直接向西切入珊瑚海西侧己方视野主场（莫尔兹比 B-17 + 鲍恩 PBY 双重覆盖区），
	// 远离图拉吉 H6K 与 MO 首日东线 10 hex 盲区伏击圈，同时贴近莫尔兹比航道随时拦截 6DS/6S。
	if snapshot.Turn < 30 {
		return "3222"
	}
	return coralUSMainPatrolWaypoints[(snapshot.Turn/14)%len(coralUSMainPatrolWaypoints)]
}

func enemyAirIsLarge(air game.AirContact) bool {
	if air.Kind == "attack" {
		return true
	}
	if air.SizeBand == game.AirSizeLarge {
		return true
	}
	return air.Count >= 5
}

func enemyAirIsSmall(air game.AirContact) bool {
	if air.Kind == "recon" {
		return true
	}
	if air.SizeBand == game.AirSizeSmall {
		return true
	}
	return air.Count > 0 && air.Count < 5
}

func coralUSEnemyAirContacts(snapshot *Snapshot) []game.AirContact {
	if len(snapshot.EnemyAir) == 0 || string(snapshot.EnemyAir) == "null" {
		return nil
	}
	var contacts []game.AirContact
	if err := json.Unmarshal(snapshot.EnemyAir, &contacts); err != nil {
		return nil
	}
	result := make([]game.AirContact, 0, len(contacts))
	for _, contact := range contacts {
		if contact.Coord == "" || contact.Kind == "cap" {
			continue
		}
		if contact.Count > 0 || contact.SizeBand != "" {
			result = append(result, contact)
		}
	}
	return result
}

func coralUSSurfaceUnderAirThreat(snapshot *Snapshot, fleet game.FleetGroup) bool {
	for _, air := range coralUSEnemyAirContacts(snapshot) {
		if enemyAirIsLarge(air) {
			if air.Coord != "" && game.Distance(fleet.Coord, air.Coord) <= 4 {
				return true
			}
			if air.TargetCoord != "" && game.Distance(fleet.Coord, air.TargetCoord) <= 2 {
				return true
			}
		}
		if enemyAirIsSmall(air) && air.Coord != "" && game.Distance(fleet.Coord, air.Coord) <= 4 {
			return true
		}
	}
	return false
}

// coralUSUnderBlindAirAttack 判断航母白天是否正在“看不见敌航母却暴露在空袭/侦察之下”的盲区劣势中：
// 1) 雷达/目视截获敌方大编队逼近本舰队 4 hex 内；
// 2) 发现敌方小编队（疑似侦察机）进入本舰队 3 hex 以内（已被点亮，1–3 回合内可能遭长程风筝打击）；
// 3) 无任何敌航母接触却已吃伤掉血。
// 若我方 8 hex 内已有可还手的 3 级敌航母则不撤退，直接按接战逻辑处理。
func coralUSUnderBlindAirAttack(snapshot *Snapshot, fleet game.FleetGroup, threats []estimatedContact) bool {
	hasStrikeableCarrier := false
	for _, contact := range snapshot.Contacts() {
		if contact.Coord != "" && contact.ContactLevel >= 3 && contact.ContactStaleTurns <= 1 && fleetHasCarrierContact(contact) && game.Distance(fleet.Coord, contact.Coord) <= 8 {
			hasStrikeableCarrier = true
			break
		}
	}
	if hasStrikeableCarrier {
		return false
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
	if len(threats) == 0 {
		for index := range fleet.Members {
			member := &fleet.Members[index]
			if game.IsCarrier(member) && member.MaxStrength > 0 && member.Strength < member.MaxStrength {
				return true
			}
		}
	}
	return false
}

func coralUSOppositeHeading(heading string) string {
	switch heading {
	case "NE":
		return "SW"
	case "E":
		return "W"
	case "SE":
		return "NW"
	case "SW":
		return "NE"
	case "W":
		return "E"
	case "NW":
		return "SE"
	default:
		return ""
	}
}

// coralUSInferredAirThreatHeading 根据雷达/目视截获的敌方攻击波或近距侦察机反推敌航母所在方位：
// 返航编队航向直接指向敌方母舰，出击/前飞编队的反航向指向来向；用于派 60° 窄扇区反搜。
func coralUSInferredAirThreatHeading(snapshot *Snapshot, origin string) string {
	bestHeading := ""
	bestScore := -1 << 30
	for _, air := range coralUSEnemyAirContacts(snapshot) {
		if air.Coord == "" || air.Heading == "" {
			continue
		}
		dist := game.Distance(origin, air.Coord)
		if dist > 8 {
			continue
		}
		inferred := air.Heading
		if !air.Returning {
			inferred = coralUSOppositeHeading(air.Heading)
		}
		if inferred == "" {
			continue
		}
		score := 100 - dist*8
		if enemyAirIsLarge(air) {
			score += 60
		}
		if air.Returning {
			score += 30
		}
		if score > bestScore {
			bestScore = score
			bestHeading = inferred
		}
	}
	return bestHeading
}

func coralUSCarrierCriticallyDamaged(fleet game.FleetGroup) bool {
	hasCV := false
	for index := range fleet.Members {
		member := &fleet.Members[index]
		if game.IsCarrier(member) {
			hasCV = true
			damagedHalf := member.MaxStrength >= 4 && member.Strength <= 2
			crippled := member.Damage != nil && (member.Damage.DeckDestroyed || member.Damage.Disabled)
			if member.Strength > 1 && !damagedHalf && !crippled {
				return false
			}
		}
	}
	return hasCV
}

func coralUSCarrierAttackerCount(snapshot *Snapshot, fleetID string) int {
	fleetByCarrier := carrierFleets(snapshot)
	count := 0
	for _, carrier := range snapshot.Aviation.Carriers {
		if !carrierAvailable(carrier) || fleetByCarrier[carrier.UnitID] != fleetID {
			continue
		}
		for _, aircraft := range carrier.Aircraft {
			if !aircraft.Damaged && (aircraft.Kind == "dive_bomber" || aircraft.Kind == "torpedo_bomber") {
				count++
			}
		}
	}
	return count
}

func coralUSCarrierShouldPreserveSelf(snapshot *Snapshot, fleet game.FleetGroup) bool {
	if coralUSCarrierCriticallyDamaged(fleet) {
		return true
	}
	return coralUSCarrierAttackerCount(snapshot, fleet.FleetID) <= 3
}

func (s *HeuristicStrategy) coralUSFleetTargetScore(snapshot *Snapshot, role string, fleet game.FleetGroup) int {
	score := 20 + fleet.ContactLevel*12 - fleet.ContactStaleTurns*12
	for _, capital := range fleet.ContactCapitals {
		score += s.profile.TargetValues[capital]
	}
	hasTransport := fleetHasTransport(fleet)
	hasCarrier := fleetHasCarrierContact(fleet)
	nearMoresby := game.Distance(fleet.Coord, coralUSMoresbyCoord) <= 8

	// 岸基轰炸机（莫尔兹比/前推 B-17/B-26）：优先打运输队和轻母/水面，不拿小队去撞 MO 主力零战墙。
	if role == "ground" {
		if hasTransport {
			return 4000000 + score + maxInt(0, 14-game.Distance(fleet.Coord, coralUSMoresbyCoord))*20
		}
		if hasCarrier && fleet.ContactSize == "large" {
			return 1200000 + score
		}
		if hasCarrier {
			return 2600000 + score
		}
		return 2000000 + score
	}

	// 航母主力：逼近莫尔兹比的运输队与敌方主力航母同属最高优先级，绝不放过即将卸货的 6DS。
	if hasTransport && nearMoresby {
		return 3500000 + score
	}
	if hasCarrier {
		return 3000000 + score
	}
	if hasTransport {
		return 2400000 + score
	}
	if fleetHasCapitalContact(fleet, "battleship") {
		return 2000000 + score
	}
	return 1000000 + score
}

func (s *HeuristicStrategy) coralUSMainHoldsAirfieldStrikes(snapshot *Snapshot) bool {
	// 如果莫尔兹比出现日军滩头物资，允许航母切入清滩；否则美军航母只打舰队并在机库预整备对舰波。
	return snapshot.EnemyShoreSupplies[coralUSMoresbyCoord] <= 0
}

// filterLongRangeStageAircraft 在美军航母机库预整备时剥离短腿鱼雷机（TBD，航程 9），
// 只预整备远程骨干攻击机（SBD，航程 13 挂副油箱半径 8）及护航野猫，避免 7–8 hex 接敌时被短腿机拖垮整波。
func filterLongRangeStageAircraft(aircraft []game.AirUnit) []game.AirUnit {
	maxAttackerRadius := 0
	for _, item := range aircraft {
		if item.Kind == "fighter" {
			continue
		}
		loadout, ok := botStrikeLoadout(item, game.StrikeTargetShip)
		if !ok {
			continue
		}
		radius := game.SortieRangeForTask(item.BaseRange, loadout, "attack") / 2
		if radius > maxAttackerRadius {
			maxAttackerRadius = radius
		}
	}
	if maxAttackerRadius <= 0 {
		return aircraft
	}
	filtered := make([]game.AirUnit, 0, len(aircraft))
	for _, item := range aircraft {
		if item.Kind == "fighter" {
			filtered = append(filtered, item)
			continue
		}
		loadout, ok := botStrikeLoadout(item, game.StrikeTargetShip)
		if !ok {
			continue
		}
		if game.SortieRangeForTask(item.BaseRange, loadout, "attack")/2 >= maxAttackerRadius-1 {
			filtered = append(filtered, item)
		}
	}
	return filtered
}

func (s *HeuristicStrategy) planCoralUSRecon(snapshot *Snapshot, memory *Memory, used map[string]bool) []game.Order {
	night := !serviceOpen(snapshot)
	if night && !s.profile.NightSeaplaneRecon {
		return nil
	}
	active := marianasActiveReconHeadings(snapshot)
	orders := []game.Order{}

	// 白天主力航母（TF11/TF17）的 2 个侦察槽位全部优先给远程 SBD（半径 8–9 hex），
	// 避免巡洋舰短腿 SOC（半径 6 hex）抢占槽位；每支航母双扇区同时覆盖 240° 敌主力来向。
	if !night {
		activeSBDRecon := map[string]int{}
		for _, task := range snapshot.Aviation.Tasks {
			if task.Kind != "recon" || task.Retired {
				continue
			}
			for _, aircraft := range task.Aircraft {
				if aircraft.Kind == "dive_bomber" {
					activeSBDRecon[task.FleetID]++
					break
				}
			}
		}
		fleetByCarrier := carrierFleets(snapshot)
		sbdByFleet := map[string][]game.AirUnit{}
		for _, carrier := range snapshot.Aviation.Carriers {
			if !carrierAvailable(carrier) {
				continue
			}
			fleetID := fleetByCarrier[carrier.UnitID]
			if fleetID == "" || s.assignment(fleetID).Role != "main" {
				continue
			}
			for _, aircraft := range carrier.Aircraft {
				if aircraft.Kind != "dive_bomber" || used[aircraft.ID] || aircraft.TaskID != "" || aircraft.Damaged || aircraft.Maintenance > 0 || !assignableStatus(aircraft.Status) {
					continue
				}
				sbdByFleet[fleetID] = append(sbdByFleet[fleetID], aircraft)
			}
		}
		for _, fleet := range snapshot.OwnFleets() {
			if s.assignment(fleet.FleetID).Role != "main" {
				continue
			}
			// 打击半径内已有新鲜 3 级敌航母接触时，保留全部 SBD 齐射，不抽去侦察。
			hasFreshCarrierInRange := false
			radius := s.fleetStrikeRadius(snapshot, fleet.FleetID)
			for _, contact := range snapshot.Contacts() {
				if contact.ContactLevel >= 3 && contact.ContactStaleTurns == 0 && fleetHasCarrierContact(contact) && game.Distance(fleet.Coord, contact.Coord) <= radius {
					hasFreshCarrierInRange = true
					break
				}
			}
			if hasFreshCarrierInRange {
				continue
			}
			existing := active[fleet.FleetID]
			candidates := sbdByFleet[fleet.FleetID]
			sort.Slice(candidates, func(i, j int) bool { return candidates[i].ID < candidates[j].ID })
			// 槽位 1：常态派 2 架同状态 SBD 广搜（双机发现率翻倍）；
			// 槽位 2：保留作机动提级槽，仅在出现 1–2 级或过期接触时派出 1 架 SBD 打 60° 窄扇区速提 3 级。
			hasLowOrStale := coralUSHasUpgradeOrStaleContact(snapshot, memory)
			desiredGroups := 1
			if hasLowOrStale {
				desiredGroups = 2
			}
			for activeSBDRecon[fleet.FleetID] < desiredGroups && len(existing) < 2 && len(candidates) >= 5 {
				source := marianasReconSource{id: fleet.FleetID, coord: fleet.Coord}
				heading, width := s.coralUSReconSector(snapshot, memory, source, existing)
				if heading == "" || stringInSlice(heading, existing) {
					break
				}
				batch := []game.AirUnit{candidates[len(candidates)-1]}
				candidates = candidates[:len(candidates)-1]
				if activeSBDRecon[fleet.FleetID] == 0 && len(candidates) >= 5 {
					for idx := len(candidates) - 1; idx >= 0; idx-- {
						if candidates[idx].Status == batch[0].Status {
							batch = append(batch, candidates[idx])
							candidates = append(candidates[:idx], candidates[idx+1:]...)
							break
						}
					}
				}
				ids := carrierIDs(batch)
				orders = append(orders,
					game.Order{Type: "LAUNCH_RECON", AircraftIDs: ids, Heading: heading, SectorWidth: width},
					game.Order{Type: "SET_AIR_CYCLE", AircraftIDs: ids, Cycle: true},
				)
				reserveReadyLaunches(snapshot, ids)
				for _, id := range ids {
					used[id] = true
				}
				existing = append(existing, heading)
				active[fleet.FleetID] = existing
				activeSBDRecon[fleet.FleetID]++
				memory.ReconOffset++
			}
		}
	}

	sources := coralReconSources(snapshot, used, night)
	for _, source := range sources {
		if night && !source.ground {
			continue
		}
		if !source.ground && s.assignment(source.id).Role == "main" {
			// 主力航母编队的巡洋舰 SOC 通过 TaskID 加入本舰队已有 SBD 侦察组：
			// 不占用新的侦察任务槽位、不占航母甲板，白嫖近距搜索骰子。
			joinTasks := coralUSActiveFleetReconTasks(snapshot, source.id)
			if len(joinTasks) > 0 {
				taskIndex := 0
				for len(source.aircraft) > 0 {
					group := pickSameReconBatch(source.aircraft, 2)
					if len(group) == 0 {
						break
					}
					targetTask := joinTasks[taskIndex%len(joinTasks)]
					taskIndex++
					ids := carrierIDs(group)
					orders = append(orders,
						game.Order{Type: "LAUNCH_RECON", AircraftIDs: ids, TaskID: targetTask.ID},
						game.Order{Type: "SET_AIR_CYCLE", AircraftIDs: ids, Cycle: true},
					)
					reserveReadyLaunches(snapshot, ids)
					for _, id := range ids {
						used[id] = true
					}
					source.aircraft = filterUsedAircraft(source.aircraft, used)
				}
				continue
			}
			// 若本回合 SBD 刚建了新组（要下回合才有 TaskID），或舰队仍有航母/SBD 即将建组，暂不让 SOC 抢占新槽。
			if len(active[source.id]) > 0 || coralUSFleetHasCarrierSBD(snapshot, source.id) {
				continue
			}
		}
		existing := active[source.id]
		for len(existing) < 2 && len(source.aircraft) > 0 {
			group := pickSameReconBatch(source.aircraft, 2)
			if len(group) == 0 {
				break
			}
			ids := carrierIDs(group)
			heading, width := s.coralUSReconSector(snapshot, memory, source, existing)
			if heading == "" || stringInSlice(heading, existing) {
				break
			}
			orders = append(orders, game.Order{Type: "LAUNCH_RECON", AircraftIDs: ids, Heading: heading, SectorWidth: width})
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
	if night {
		return orders
	}

	// 莫尔兹比机场的 B-17 挂副油箱侦察半径高达 24 hex，直接照亮德伯因航道及珊瑚海东线 MO 巡逻区。
	// 每组优先派 2 架同状态 B-17 提高发现率，固定覆盖 E（1526–2232）与 SE（2224–3035）双扇区。
	moresbyReconCount := 0
	for _, task := range snapshot.GroundTasks {
		if task.Kind == "recon" && !task.Retired && task.CarrierID == "af-a-moresby" {
			moresbyReconCount++
		}
	}
	if moresbyReconCount < 2 && groundAirfieldAvailable(snapshot, "af-a-moresby") {
		b17s := []game.AirUnit{}
		for _, aircraft := range snapshot.GroundAircraft {
			if aircraft.Faction != snapshot.Faction() || aircraft.CarrierID != "af-a-moresby" || aircraft.Kind != "strategic_bomber" {
				continue
			}
			if used[aircraft.ID] || aircraft.TaskID != "" || aircraft.Damaged || aircraft.Maintenance > 0 || !assignableStatus(aircraft.Status) {
				continue
			}
			b17s = append(b17s, aircraft)
		}
		sort.Slice(b17s, func(i, j int) bool { return b17s[i].ID < b17s[j].ID })
		existing := active["af-a-moresby"]
		source := marianasReconSource{id: "af-a-moresby", coord: coralUSMoresbyCoord, ground: true}
		for moresbyReconCount < 2 && len(existing) < 2 && len(b17s) > 0 {
			batchSize := 1
			if len(b17s) >= 2 {
				batchSize = 2
			}
			group := pickSameReconBatch(b17s, batchSize)
			if len(group) == 0 {
				break
			}
			heading, width := s.coralUSReconSector(snapshot, memory, source, existing)
			if heading == "" || stringInSlice(heading, existing) {
				break
			}
			ids := groundIDs(group)
			orders = append(orders,
				game.Order{Type: "LAUNCH_RECON", AircraftIDs: ids, Heading: heading, SectorWidth: width},
				game.Order{Type: "SET_AIR_CYCLE", AircraftIDs: ids, Cycle: true},
			)
			for _, id := range ids {
				used[id] = true
			}
			b17s = filterUsedAircraft(b17s, used)
			existing = append(existing, heading)
			moresbyReconCount++
			memory.ReconOffset++
		}
	}
	return orders
}

func coralUSActiveFleetReconTasks(snapshot *Snapshot, fleetID string) []game.AirTask {
	tasks := []game.AirTask{}
	for _, task := range snapshot.Aviation.Tasks {
		if task.Kind != "recon" || task.Retired || task.FleetID != fleetID || len(task.Aircraft) == 0 {
			continue
		}
		tasks = append(tasks, task)
	}
	sort.Slice(tasks, func(i, j int) bool { return tasks[i].ID < tasks[j].ID })
	return tasks
}

func coralUSFleetHasCarrierSBD(snapshot *Snapshot, fleetID string) bool {
	fleetByCarrier := carrierFleets(snapshot)
	for _, carrier := range snapshot.Aviation.Carriers {
		if !carrierAvailable(carrier) || fleetByCarrier[carrier.UnitID] != fleetID {
			continue
		}
		for _, aircraft := range carrier.Aircraft {
			if aircraft.Kind == "dive_bomber" && !aircraft.Damaged {
				return true
			}
		}
	}
	return false
}

func coralUSHasUpgradeOrStaleContact(snapshot *Snapshot, memory *Memory) bool {
	if len(coralUSEnemyAirContacts(snapshot)) > 0 {
		return true
	}
	for _, contact := range snapshot.Contacts() {
		if contact.Coord == "" || contact.ContactLevel == 0 {
			continue
		}
		if contact.ContactLevel < 3 || (contact.ContactStaleTurns >= 2 && contact.ContactStaleTurns <= 12) {
			return true
		}
	}
	if memory != nil {
		for _, contact := range memory.Contacts {
			if contact.Coord == "" || contact.ContactLevel == 0 {
				continue
			}
			stale := snapshot.Turn - contact.LastSeenTurn
			if (contact.ContactLevel < 3 && stale >= 0 && stale <= 8) || (stale >= 2 && stale <= 12) {
				return true
			}
		}
	}
	return false
}

func (s *HeuristicStrategy) coralUSReconSector(snapshot *Snapshot, memory *Memory, source marianasReconSource, existing []string) (string, int) {
	focus := "2026"
	if !source.ground {
		if custom := s.assignment(source.id).SearchCenter; custom != "" {
			focus = custom
		}
	} else {
		switch source.id {
		case "af-a-moresby":
			// 莫尔兹比 1611 优先扫 E（覆盖 1526–2232 的 MO 主力活动区与 1923 德伯因），次选 SE。
			if !stringInSlice("E", existing) {
				focus = "1632"
			} else {
				focus = "2430"
			}
		case "af-a-vila":
			focus = "2232"
		case "af-a-bowen":
			focus = "2022"
		}
	}

	type staleCandidate struct {
		coord string
		score int
	}
	candidates := []staleCandidate{}
	// 1. 优先对任何 1–2 级不完整接触打 60° 窄扇区提级到 3 级（哪怕刚发现 0–1 回合），
	// 解决宽扇区只刷出 1–2 级导致航母和轰炸机打不出去的问题。
	seen := map[string]bool{}
	for _, contact := range snapshot.Contacts() {
		if contact.Coord == "" || contact.ContactLevel == 0 {
			continue
		}
		seen[contact.FleetID] = true
		needsUpgrade := contact.ContactLevel < 3
		needsRefresh := contact.ContactStaleTurns >= 2 && contact.ContactStaleTurns <= 12
		if !needsUpgrade && !needsRefresh {
			continue
		}
		score := contact.ContactStaleTurns*10 - game.Distance(source.coord, contact.Coord)
		if needsUpgrade {
			score += 220 + contact.ContactLevel*20
		}
		if fleetHasCarrierContact(contact) {
			score += 120
		}
		candidates = append(candidates, staleCandidate{coord: contact.Coord, score: score})
	}
	if memory != nil {
		for id, contact := range memory.Contacts {
			if seen[id] || contact.Coord == "" || contact.ContactLevel == 0 {
				continue
			}
			stale := snapshot.Turn - contact.LastSeenTurn
			needsUpgrade := contact.ContactLevel < 3 && stale >= 0 && stale <= 8
			needsRefresh := stale >= 2 && stale <= 12
			if !needsUpgrade && !needsRefresh {
				continue
			}
			coord := estimateContactCoord(contact, snapshot.Turn)
			score := stale*10 + contact.ContactLevel*4 - game.Distance(source.coord, coord)
			if needsUpgrade {
				score += 200
			}
			if contactMemoryHasCarrier(contact) {
				score += 120
			}
			candidates = append(candidates, staleCandidate{coord: coord, score: score})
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

	// 若未发现敌航母但雷达/目视截获了敌方攻击波或近距侦察机，按其来向/返航航向打 60° 窄扇区反搜敌航母。
	if !source.ground {
		if inferred := coralUSInferredAirThreatHeading(snapshot, source.coord); inferred != "" && !stringInSlice(inferred, existing) {
			return inferred, 60
		}
	}

	// 无过期/低级接触时：
	// - 莫尔兹比固定覆盖 E 与 SE；
	// - 航母按自身经度动态覆盖日军主力来向（东线扫 NW/NE，中/西线扫 NE/E 与 NW），不浪费扇区朝南/陆地飞。
	if source.ground && source.id == "af-a-moresby" {
		for _, heading := range []string{"E", "SE"} {
			if !stringInSlice(heading, existing) {
				return heading, 120
			}
		}
	}
	if source.ground && source.id == "af-a-bowen" {
		for _, heading := range []string{"NE", "NW"} {
			if !stringInSlice(heading, existing) {
				return heading, 120
			}
		}
	}
	if source.ground && source.id == "af-a-vila" {
		for _, heading := range []string{"NW", "W"} {
			if !stringInSlice(heading, existing) {
				return heading, 120
			}
		}
	}
	if !source.ground && s.assignment(source.id).Role == "main" {
		_, col, err := game.ParseCoord(source.coord)
		preferred := []string{"NW", "NE", "E"}
		if err == nil && col <= 27 {
			preferred = []string{"NE", "NW", "E"}
		}
		for _, heading := range preferred {
			if !stringInSlice(heading, existing) {
				return heading, 120
			}
		}
	}
	base := headingBetween(source.coord, focus)
	for attempts := 0; attempts < 3; attempts++ {
		heading := fanHeading(base, offset+attempts)
		if heading != "" && !stringInSlice(heading, existing) {
			return heading, 120
		}
	}
	for _, heading := range s.profile.SearchHeadings[snapshot.Faction()] {
		if !stringInSlice(heading, existing) {
			return heading, 120
		}
	}
	return "", 120
}

// planCoralUSTransfers 将汤斯维尔（4410）和凯恩斯（3707）鞭长莫及的后方轰炸机与战斗机前推至莫尔兹比港（1611），
// 盘活 4 B-17（直飞 1611）与 4 B-26（经凯恩斯跳 1611）参与莫尔兹比防线、清滩与拦截 6DS。
func (s *HeuristicStrategy) planCoralUSTransfers(snapshot *Snapshot, used map[string]bool) []game.Order {
	if !s.coralUS() || !serviceOpen(snapshot) {
		return nil
	}
	airfieldByID := map[string]game.Airfield{}
	for _, af := range snapshot.Airfields {
		airfieldByID[af.ID] = af
	}
	moresby, okMoresby := airfieldByID["af-a-moresby"]
	cairns, okCairns := airfieldByID["af-a-cairns"]
	moresbyHealthy := okMoresby && moresby.Faction == snapshot.Faction() && moresby.Runways > 0 && moresby.Strength >= 1
	cairnsHealthy := okCairns && cairns.Faction == snapshot.Faction() && cairns.Runways > 0 && cairns.Strength >= 0
	if !moresbyHealthy {
		return nil
	}

	type transferKey struct {
		originID string
		status   string
		dest     string
	}
	groups := map[transferKey][]game.AirUnit{}
	for _, aircraft := range snapshot.GroundAircraft {
		if aircraft.Faction != snapshot.Faction() || aircraft.Seaplane || used[aircraft.ID] || aircraft.TaskID != "" || aircraft.Damaged || aircraft.Maintenance > 0 || !assignableStatus(aircraft.Status) {
			continue
		}
		if aircraft.CarrierID != "af-a-townsville" && aircraft.CarrierID != "af-a-cairns" {
			continue
		}
		if !groundAirfieldAvailable(snapshot, aircraft.CarrierID) {
			continue
		}
		origin := airfieldByID[aircraft.CarrierID]
		if origin.Coord == "" {
			continue
		}
		limit := game.SortieRangeForTask(aircraft.BaseRange, game.LoadoutTank, "transfer")
		dest := ""
		if need := game.Distance(origin.Coord, coralUSMoresbyCoord); need <= limit {
			dest = coralUSMoresbyCoord
		} else if aircraft.CarrierID == "af-a-townsville" && cairnsHealthy {
			// B-26 航程 24 不能从 4410 直飞 1611（29 hex），经 3707（9 hex + 23 hex）中转进场。
			if game.Distance(origin.Coord, coralUSCairnsCoord) <= limit && game.Distance(coralUSCairnsCoord, coralUSMoresbyCoord) <= limit {
				dest = coralUSCairnsCoord
			}
		}
		if dest == "" {
			continue
		}
		distance := game.Distance(origin.Coord, dest)
		flightTurns := (distance + 1) / 2
		if snapshot.Clock != nil && snapshot.Clock.NightInTurns >= 0 && snapshot.Clock.NightInTurns < flightTurns+6 {
			continue
		}
		key := transferKey{originID: aircraft.CarrierID, status: aircraft.Status, dest: dest}
		groups[key] = append(groups[key], aircraft)
	}

	keys := make([]transferKey, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].originID != keys[j].originID {
			return keys[i].originID < keys[j].originID
		}
		if keys[i].dest != keys[j].dest {
			return keys[i].dest < keys[j].dest
		}
		return keys[i].status < keys[j].status
	})
	orders := []game.Order{}
	for _, key := range keys {
		batch := groups[key]
		if len(batch) > 4 {
			batch = batch[:4]
		}
		ids := groundIDs(batch)
		orders = append(orders, game.Order{Type: "LAUNCH_TRANSFER", AircraftIDs: ids, Coord: key.dest})
		for _, id := range ids {
			used[id] = true
		}
	}
	return orders
}
