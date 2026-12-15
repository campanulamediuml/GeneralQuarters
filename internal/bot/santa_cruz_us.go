package bot

import (
	"sort"
	"strings"

	"generalquarters/internal/game"
)

const (
	santaCruzHendersonCoord    = "3725"
	santaCruzTassafarongaCoord = "3624"
	santaCruzTulagiCoord       = "3525"
	santaCruzNdeniCoord        = "3937"
	santaCruzSantoCoord        = "5341"
	santaCruzLuganvilleCoord   = "5340"
	santaCruzVilaCoord         = "6044"
	santaCruzFijiCoord         = "5962"
	santaCruzFijiSeaplaneCoord = "5862"
	santaCruzPlaineCoord       = "6836"

	santaCruzHendersonAirfieldID  = "af-a-henderson"
	santaCruzTulagiAirfieldID     = "af-a-tulagi"
	santaCruzNdeniAirfieldID      = "af-a-ndeni"
	santaCruzSantoAirfieldID      = "af-a-espiritu-santo"
	santaCruzLuganvilleAirfieldID = "af-a-luganville"
	santaCruzVilaAirfieldID       = "af-a-vila"
	santaCruzFijiAirfieldID       = "af-a-fiji"
	santaCruzFijiSeaplaneID       = "af-a-fiji-seaplane"
	santaCruzPlaineAirfieldID     = "af-a-plaine-des-gaiacs"
	santaCruzTassafarongaID       = "af-b-tassafaronga"

	santaCruzCopaheeStartCoord = "4527"
	santaCruzCopaheeStageCoord = "4838"
	santaCruzCopaheeSafeCoord  = "5239"

	santaCruzTF64HoldCoord        = "4028"
	santaCruzTF64SafeCoord        = "4331"
	santaCruzTransportHoldCoord   = "4229"
	santaCruzTransportSafeCoord   = "5441"
	santaCruzPreserveAnchor       = "5046"
	santaCruzSafeStandoff         = 12
	santaCruzPreserveStandoff     = 14
	santaCruzPreserveTurn         = 240
	santaCruzCopaheeFleetID       = "TF-COPAHEE"
	santaCruzFastTransportFleetID = "TF62.4"
	santaCruzSantoConvoyFleetID   = "TF-CONVOY"
)

// TF16/TF17 埋伏在圣克鲁斯（恩德尼 3937）以东 10–11 hex 的水域：
// 避开南云/前卫 E13A（16 hex）侦察圈与西侧潜艇带，同时处于恩德尼/卢甘维尔 PBY（26 hex）覆盖内，
// 一旦 PBY 点亮南云即从东翼高速西插北切抢先手。
var santaCruzUSMainPatrolWaypoints = []string{"4147", "4047", "3947", "4247"}

func (s *HeuristicStrategy) santaCruzUS() bool {
	return s.profile.Campaign == "santa_cruz_us"
}

func santaCruzFleetHasCargo(fleet game.FleetGroup) bool {
	for index := range fleet.Members {
		if fleet.Members[index].Strength > 0 && fleet.Members[index].Card.Cargo > 0 {
			return true
		}
	}
	return false
}

func (s *HeuristicStrategy) santaCruzUSTransportDestination(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup) string {
	// 卸完货的运输船队立即撤回东南安全海域保船，绝不留在亨德森挨炮击或空袭白送 VP。
	if !santaCruzFleetHasCargo(fleet) {
		return santaCruzTransportSafeCoord
	}
	// 只按已确认的敌航母（coralCarrierThreats）规避，不被瓜岛周边近藤/东京快车的 1–2 级不明接触吓得一直不敢进港。
	threats := coralCarrierThreats(snapshot, memory)
	night := nightOps(snapshot)
	inPort := fleet.Coord == santaCruzHendersonCoord
	// 白天若确认的敌航母逼近至打击圈内，先暂避东南（已在港卸货时仅在敌航母压近 <= 8 hex 才中断卸货）。
	if !night {
		limit := 10
		if inPort {
			limit = 8
		}
		for _, threat := range threats {
			if game.Distance(fleet.Coord, threat.coord) <= limit || game.Distance(santaCruzHendersonCoord, threat.coord) <= limit {
				return s.scoredMovementDestination(snapshot, fleet, MovementIntent{}, func(coord string) int {
					score := game.Distance(coord, santaCruzTransportHoldCoord) * 8
					for _, t := range threats {
						if d := game.Distance(coord, t.coord); d < 12 {
							score += (12 - d) * 300
						}
					}
					return score
				})
			}
		}
	}
	// 若强敌水面舰队（含战列舰或 >= 2 重巡）正贴脸逼近亨德森 <= 3 hex，先避让，避免白送整支船队。
	for _, contact := range snapshot.Contacts() {
		if contact.Coord == "" || contact.ContactLevel < 3 || contact.ContactStaleTurns > 1 {
			continue
		}
		heavy := fleetHasCapitalContact(contact, "battleship") || countCapitalKind(contact.ContactCapitals, "heavy_cruiser") >= 2
		if heavy && game.Distance(contact.Coord, santaCruzHendersonCoord) <= 3 {
			return santaCruzTransportHoldCoord
		}
	}
	return santaCruzHendersonCoord
}

func (s *HeuristicStrategy) santaCruzUSThreatChanged(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, carrier bool, intent MovementIntent) bool {
	if !s.santaCruzUS() {
		return false
	}
	assignment := s.assignment(fleet.FleetID)
	threats := coralUSCarrierThreats(snapshot, memory)
	if assignment.Role == "ferry_carrier" {
		if !nightOps(snapshot) {
			for _, threat := range threats {
				if game.Distance(fleet.Coord, threat.coord) <= 11 && intent.Kind != movementWithdraw {
					return true
				}
			}
		}
		return false
	}
	if assignment.Role == "surface_raider" || !carrier {
		confirmedCarriers := coralCarrierThreats(snapshot, memory)
		if snapshot.EnemyBaseSupplies[santaCruzTassafarongaCoord] > 0 && santaCruzUSTF64CanIntercept(snapshot, fleet, santaCruzTassafarongaCoord, confirmedCarriers, true) && intent.Kind != movementNightIntercept {
			return true
		}
		if target, ok := bestSantaCruzUSTF64Target(snapshot, memory, fleet); ok && santaCruzUSTF64CanIntercept(snapshot, fleet, target.coord, confirmedCarriers, false) && intent.Kind != movementNightIntercept {
			return true
		}
		if !nightOps(snapshot) {
			baseRaid := intent.Destination == santaCruzTassafarongaCoord
			if intent.Kind == movementNightIntercept && !santaCruzUSTF64CanIntercept(snapshot, fleet, intent.Destination, confirmedCarriers, baseRaid) {
				return true
			}
			if santaCruzUSTF64UnderAirAttack(snapshot, fleet) && intent.Kind != movementWithdraw {
				return true
			}
			for _, threat := range confirmedCarriers {
				if game.Distance(fleet.Coord, threat.coord) <= s.profile.OpposingStrikeRadius && intent.Kind != movementWithdraw {
					return true
				}
			}
		}
		return false
	}
	preserve := santaCruzUSAdvantagePreserve(snapshot) || santaCruzUSCarrierShouldPreserveSelf(snapshot, fleet) || (!nightOps(snapshot) && coralUSUnderBlindAirAttack(snapshot, fleet, threats))
	if preserve && intent.Kind != movementWithdraw {
		return true
	}
	if intent.Kind == movementPatrol && len(threats) > 0 {
		return true
	}
	if !nightOps(snapshot) && len(threats) > 0 {
		for _, threat := range threats {
			if game.Distance(fleet.Coord, threat.coord) <= santaCruzSafeStandoff && intent.Kind != movementWithdraw {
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

func (s *HeuristicStrategy) newSantaCruzUSMovementIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, fleetIndex int, carrier bool, previous MovementIntent) MovementIntent {
	assignment := s.assignment(fleet.FleetID)
	if assignment.Role == "transport" {
		return MovementIntent{
			Kind:        movementSupport,
			Objective:   santaCruzHendersonCoord,
			Destination: s.santaCruzUSTransportDestination(snapshot, memory, fleet),
			ReplanTurn:  snapshot.Turn + 1,
		}
	}
	if assignment.Role == "ferry_carrier" {
		return s.newSantaCruzUSCopaheeIntent(snapshot, memory, fleet, previous)
	}
	if assignment.Role == "surface_raider" {
		return s.newSantaCruzUSTF64Intent(snapshot, memory, fleet, previous)
	}
	if carrier {
		return s.newSantaCruzUSMainCarrierIntent(snapshot, memory, fleet, fleetIndex, previous)
	}
	return s.newSantaCruzUSEscortSurvivorIntent(snapshot, memory, fleet, previous)
}

// newSantaCruzUSCopaheeIntent 指挥科波西护航航母分队：
// 开局立即向东南安全跳板区（4935）机动，脱离瓜岛前线、贴近桑托（5341）充当舰载机转场中继站；
// 若敌方航母或水面威胁进入 12 hex，则向东南（5239）避让保船。
func (s *HeuristicStrategy) newSantaCruzUSCopaheeIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, previous MovementIntent) MovementIntent {
	threats := coralUSCarrierThreats(snapshot, memory)
	danger := false
	for _, threat := range threats {
		if game.Distance(fleet.Coord, threat.coord) <= 12 {
			danger = true
			break
		}
	}
	if !danger && !nightOps(snapshot) && coralUSSurfaceUnderAirThreat(snapshot, fleet) {
		danger = true
	}
	anchor := santaCruzCopaheeStageCoord
	kind := movementSupport
	if danger {
		anchor = santaCruzCopaheeSafeCoord
		kind = movementWithdraw
	}
	return MovementIntent{
		Kind:       kind,
		Objective:  anchor,
		ReplanTurn: snapshot.Turn + 3,
		Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
			score := game.Distance(coord, anchor) * 14
			for _, threat := range threats {
				if d := game.Distance(coord, threat.coord); d < 13 {
					score += (13 - d) * 450
				}
			}
			// 保持与桑托 <= 12 hex，方便 SBD/F4F 短途快速上舰跳板
			if dSanto := game.Distance(coord, santaCruzSantoCoord); dSanto > 12 {
				score += (dSanto - 12) * 25
			}
			return score
		}),
	}
}

func (s *HeuristicStrategy) newSantaCruzUSMainCarrierIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, fleetIndex int, previous MovementIntent) MovementIntent {
	radius := s.fleetStrikeRadius(snapshot, fleet.FleetID)
	if radius <= 0 {
		radius = 8
	}
	threats := coralUSCarrierThreats(snapshot, memory)
	contact := bestSantaCruzUSMainTarget(snapshot, memory, fleet)
	selfPreserve := santaCruzUSCarrierShouldPreserveSelf(snapshot, fleet)
	advantagePreserve := santaCruzUSAdvantagePreserve(snapshot)

	// 1. 单舰重创或攻击机打残：立刻东南脱离保全船体。
	if selfPreserve {
		safe := maxInt(s.profile.OpposingStrikeRadius+3, 13)
		return s.newCoralUSWithdrawIntent(snapshot, fleet, previous, threats, safe, santaCruzPreserveAnchor, "")
	}

	// 1.5 白天盲区挨打：拉扯避锋芒同时等反搜定位。
	if !nightOps(snapshot) && coralUSUnderBlindAirAttack(snapshot, fleet, threats) {
		return s.newCoralUSWithdrawIntent(snapshot, fleet, previous, threats, santaCruzSafeStandoff, santaCruzPreserveAnchor, "")
	}

	// 2. 后期大优保全。
	if advantagePreserve {
		leaderDest := s.santaCruzUSLeaderAnchor(snapshot, memory, fleet.FleetID, true)
		return s.newCoralUSWithdrawIntent(snapshot, fleet, previous, threats, santaCruzPreserveStandoff, santaCruzPreserveAnchor, leaderDest)
	}

	// 3. TF61 紧密协同：TF17（大黄蜂）与领队 TF16（企业）保持 1 hex 联防阵型，
	// 共享双舰 6 架 F4F 热加油 CAP 与南达科他/3 CLAA 联合防空网，协同抓日军航母。
	leaderDest := s.santaCruzUSLeaderAnchor(snapshot, memory, fleet.FleetID, false)
	if leaderDest != "" {
		kind := movementManeuver
		if memory != nil {
			if leaderIntent, ok := memory.Movements["TF16"]; ok && leaderIntent.Kind != "" {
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

	healthyUSCarriers := santaCruzUSHealthyCarrierCount(snapshot)

	if contact.id != "" {
		distance := game.Distance(fleet.Coord, contact.coord)
		if contact.isCarrier {
			enemyCarriers := contact.carrierCount
			if enemyCarriers <= 0 {
				enemyCarriers = 1
			}
			// 若仅剩 1 艘健康航母面对 >= 2 艘满编敌航母，打完已升空波次后脱离打游击，绝不硬送。
			if healthyUSCarriers == 1 && enemyCarriers >= 2 {
				if distance <= radius && !nightOps(snapshot) && carrierStrikeActive(snapshot, fleet.FleetID) && distance >= 5 {
					return MovementIntent{
						Kind:          movementManeuver,
						TargetFleetID: contact.id,
						Destination:   fleet.Coord,
						ReplanTurn:    snapshot.Turn + 1,
					}
				}
				return s.newCoralUSWithdrawIntent(snapshot, fleet, previous, threats, santaCruzSafeStandoff, santaCruzPreserveAnchor, "")
			}

			if nightOps(snapshot) {
				// 夜间打破日军 10 hex 风筝：双航母协同前压至 6–7 hex（防阿部前卫/近藤夜战突袭），争取拂晓先手抓航母！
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

			// 白天已在有效打击半径内（<= 8–9 hex）：稳住阵位放飞并收完协同攻击波！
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

			// 白天 9–13 hex：双航母健康时（含南达科他 + 3 CLAA 强防空圈与双舰 6 F4F 热加油联防 CAP）敢于侧翼抢进 8 hex 与南云换血抓航母！
			// 仅当美军只剩 1 艘健康航母面对多艘敌航母时才白天拉开避战。
			duskWindow := snapshot.Clock != nil && snapshot.Clock.NightInTurns >= 0 && snapshot.Clock.NightInTurns <= 10
			favorableDayPursuit := enemyCarriers <= 1 || healthyUSCarriers >= 2 || duskWindow
			if !favorableDayPursuit && distance <= santaCruzSafeStandoff+2 {
				return s.newCoralUSWithdrawIntent(snapshot, fleet, previous, threats, santaCruzSafeStandoff, santaCruzPreserveAnchor, "")
			}

			desired := 7
			if distance > radius && contact.stale <= 1 && distance <= radius+12 {
				if flank, ok := s.newCarrierFlankIntent(snapshot, fleet, fleetIndex, contact.toEstimated(), desired, 5, radius+5); ok {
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

		// 未提级到 3 级的不明接触：白天不盲冲进 10 hex 伏击圈，先在圣克鲁斯北翼边机动边等 PBY/B-17/SBD 提级。
		if !contact.confirmed {
			if !nightOps(snapshot) && distance <= santaCruzSafeStandoff+1 {
				return s.newCoralUSWithdrawIntent(snapshot, fleet, previous, threats, santaCruzSafeStandoff, santaCruzUSPatrolWaypoint(snapshot), "")
			}
			waypoint := santaCruzUSPatrolWaypoint(snapshot)
			return MovementIntent{
				Kind:       movementPatrol,
				ReplanTurn: snapshot.Turn + 2,
				Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
					score := game.Distance(coord, waypoint) * 10
					if !nightOps(snapshot) {
						for _, threat := range threats {
							if d := game.Distance(coord, threat.coord); d < santaCruzSafeStandoff {
								score += (santaCruzSafeStandoff - d) * 450
							}
						}
					} else if d := game.Distance(coord, contact.coord); d < 8 {
						score += (8 - d) * 500
					}
					return score
				}),
			}
		}

		// 确认的非航母目标（运输船队/战列舰）：若被敌主力双航母伞盖住则不硬冲，否则切入 7 hex 吃掉！
		if !nightOps(snapshot) && coralUSCoordThreatenedByMajorCarrier(snapshot, memory, contact.coord, s.profile.OpposingStrikeRadius) {
			return s.newCoralUSWithdrawIntent(snapshot, fleet, previous, threats, santaCruzSafeStandoff, santaCruzUSPatrolWaypoint(snapshot), "")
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
				for _, threat := range threats {
					if threat.id == contact.id {
						continue
					}
					if td := game.Distance(coord, threat.coord); td < santaCruzSafeStandoff {
						score += (santaCruzSafeStandoff - td) * 350
					}
				}
				return score
			}),
		}
	}

	waypoint := santaCruzUSPatrolWaypoint(snapshot)
	return MovementIntent{
		Kind:       movementPatrol,
		ReplanTurn: snapshot.Turn + 3,
		Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
			score := game.Distance(coord, waypoint) * 10
			if !nightOps(snapshot) {
				for _, threat := range threats {
					if d := game.Distance(coord, threat.coord); d < santaCruzSafeStandoff {
						score += (santaCruzSafeStandoff - d) * 450
					}
				}
			}
			return score
		}),
	}
}

// newSantaCruzUSTF64Intent 指挥开局增援后的华盛顿战列舰大队（TF64）：
// 前出瓜岛东南门户（4028）保护亨德森滩头，优先拦截单独逼近的近藤/阿部，再猎杀运输船队与清除塔萨法隆加物资；
// 近藤与阿部合流的大集群仍然回避，白天仅在确认敌航母逼近或敌攻击波贴脸时略退避险。
func (s *HeuristicStrategy) newSantaCruzUSTF64Intent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, previous MovementIntent) MovementIntent {
	threats := coralCarrierThreats(snapshot, memory)
	night := nightOps(snapshot)

	if target, ok := bestSantaCruzUSTF64Target(snapshot, memory, fleet); ok && santaCruzUSTF64CanIntercept(snapshot, fleet, target.coord, threats, false) {
		return MovementIntent{
			Kind:          movementNightIntercept,
			TargetFleetID: target.id,
			Destination:   target.coord,
			ReplanTurn:    snapshot.Turn + 1,
		}
	}
	if snapshot.EnemyBaseSupplies[santaCruzTassafarongaCoord] > 0 && santaCruzUSTF64CanIntercept(snapshot, fleet, santaCruzTassafarongaCoord, threats, true) {
		return MovementIntent{
			Kind:        movementNightIntercept,
			Objective:   santaCruzTassafarongaCoord,
			Destination: santaCruzTassafarongaCoord,
			ReplanTurn:  snapshot.Turn + 1,
		}
	}
	if !night {
		carrierNear := false
		for _, threat := range threats {
			if game.Distance(fleet.Coord, threat.coord) <= s.profile.OpposingStrikeRadius {
				carrierNear = true
				break
			}
		}
		if carrierNear || santaCruzUSTF64UnderAirAttack(snapshot, fleet) {
			return MovementIntent{
				Kind:       movementWithdraw,
				ReplanTurn: snapshot.Turn + 2,
				Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
					score := game.Distance(coord, santaCruzTF64SafeCoord) * 8
					for _, threat := range threats {
						if d := game.Distance(coord, threat.coord); d <= s.profile.OpposingStrikeRadius+2 {
							score += (s.profile.OpposingStrikeRadius + 3 - d) * 450
						}
					}
					return score
				}),
			}
		}
	}
	return MovementIntent{
		Kind:       movementPatrol,
		Objective:  santaCruzTF64HoldCoord,
		ReplanTurn: snapshot.Turn + 3,
		Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
			score := game.Distance(coord, santaCruzTF64HoldCoord) * 10
			if !night {
				for _, threat := range threats {
					if d := game.Distance(coord, threat.coord); d <= s.profile.OpposingStrikeRadius+1 {
						score += (s.profile.OpposingStrikeRadius + 2 - d) * 400
					}
				}
			}
			return score
		}),
	}
}

func (s *HeuristicStrategy) newSantaCruzUSEscortSurvivorIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, previous MovementIntent) MovementIntent {
	threats := coralUSCarrierThreats(snapshot, memory)
	night := nightOps(snapshot)
	carrierCoord := ""
	for _, own := range snapshot.OwnFleets() {
		if own.FleetID != "TF16" && own.FleetID != "TF17" {
			continue
		}
		carrier, _, withdrawing := fleetRole(own)
		if !carrier || withdrawing {
			continue
		}
		carrierCoord = own.Coord
		if memory != nil {
			if intent, ok := memory.Movements[own.FleetID]; ok && intent.Destination != "" {
				carrierCoord = intent.Destination
			}
		}
		break
	}
	if carrierCoord != "" {
		return MovementIntent{
			Kind:       movementEscort,
			Objective:  carrierCoord,
			ReplanTurn: snapshot.Turn + 1,
			Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
				score := coralUSPartnerFormationPenalty(coord, carrierCoord)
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
	return s.newSantaCruzUSTF64Intent(snapshot, memory, fleet, previous)
}

func (s *HeuristicStrategy) santaCruzUSLeaderAnchor(snapshot *Snapshot, memory *Memory, fleetID string, allowPreserve bool) string {
	if fleetID != "TF17" {
		return ""
	}
	for _, own := range snapshot.OwnFleets() {
		if own.FleetID != "TF16" {
			continue
		}
		carrier, _, withdrawing := fleetRole(own)
		if !carrier || withdrawing || (!allowPreserve && santaCruzUSCarrierShouldPreserveSelf(snapshot, own)) {
			return ""
		}
		if memory != nil {
			if intent, ok := memory.Movements["TF16"]; ok && intent.Destination != "" {
				return intent.Destination
			}
		}
		return own.Coord
	}
	return ""
}

func santaCruzUSPatrolWaypoint(snapshot *Snapshot) string {
	if snapshot.Turn < 24 {
		return "4147"
	}
	return santaCruzUSMainPatrolWaypoints[(snapshot.Turn/14)%len(santaCruzUSMainPatrolWaypoints)]
}

func santaCruzUSCarrierShouldPreserveSelf(snapshot *Snapshot, fleet game.FleetGroup) bool {
	if coralUSCarrierCriticallyDamaged(fleet) {
		return true
	}
	return coralUSCarrierAttackerCount(snapshot, fleet.FleetID) <= 3
}

func santaCruzUSHealthyCarrierCount(snapshot *Snapshot) int {
	count := 0
	for _, own := range snapshot.OwnFleets() {
		if own.FleetID != "TF16" && own.FleetID != "TF17" {
			continue
		}
		carrier, _, withdrawing := fleetRole(own)
		if !carrier || withdrawing || santaCruzUSCarrierShouldPreserveSelf(snapshot, own) {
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

func santaCruzUSAdvantagePreserve(snapshot *Snapshot) bool {
	if snapshot.Scores == nil || snapshot.Turn < santaCruzPreserveTurn {
		return false
	}
	ownVP := snapshot.Scores[snapshot.Faction()]
	enemyVP := snapshot.Scores[game.OppositeFaction(snapshot.Faction())]
	return ownVP >= 75.0 && ownVP >= enemyVP+45.0
}

func santaCruzUSTF64EnemyStackAt(snapshot *Snapshot, coord string) (int, int) {
	totalShips := 0
	enemyCapitals := 0
	for _, contact := range snapshot.Contacts() {
		if contact.Coord == "" || contact.ContactLevel < 2 || contact.ContactStaleTurns > 2 || game.Distance(contact.Coord, coord) > 1 {
			continue
		}
		if len(contact.Members) > 0 {
			totalShips += len(contact.Members)
		} else if contact.ContactSize == "large" {
			totalShips += 12
		} else {
			totalShips += 6
		}
		enemyCapitals += countCapitalKind(contact.ContactCapitals, "battleship") * 2
		enemyCapitals += countCapitalKind(contact.ContactCapitals, "heavy_cruiser")
	}
	return totalShips, enemyCapitals
}

func santaCruzUSTF64HeavyEnemyAt(snapshot *Snapshot, coord string) bool {
	totalShips, enemyCapitals := santaCruzUSTF64EnemyStackAt(snapshot, coord)
	return totalShips >= 18 || enemyCapitals >= 4
}

func santaCruzUSTF64BeachDefenseTarget(snapshot *Snapshot, coord string) bool {
	if coord == "" || game.Distance(coord, santaCruzHendersonCoord) > 5 {
		return false
	}
	totalShips, _ := santaCruzUSTF64EnemyStackAt(snapshot, coord)
	return totalShips < 18
}

// santaCruzUSTF64UnderAirAttack 仅在真正逼近的敌方攻击波（attack）贴脸时判定 TF64 需避险，
// 绝不因路过的敌方侦察机（recon）反复吓退华盛顿导致折返跑。
func santaCruzUSTF64UnderAirAttack(snapshot *Snapshot, fleet game.FleetGroup) bool {
	for _, air := range coralUSEnemyAirContacts(snapshot) {
		if !enemyAirIsLarge(air) {
			continue
		}
		if air.Coord != "" && game.Distance(fleet.Coord, air.Coord) <= 4 {
			return true
		}
		if air.TargetCoord != "" && game.Distance(fleet.Coord, air.TargetCoord) <= 2 {
			return true
		}
	}
	return false
}

func santaCruzUSTF64CanIntercept(snapshot *Snapshot, fleet game.FleetGroup, targetCoord string, threats []estimatedContact, baseRaid bool) bool {
	if targetCoord == "" {
		return false
	}
	if santaCruzUSTF64HeavyEnemyAt(snapshot, targetCoord) && !santaCruzUSTF64BeachDefenseTarget(snapshot, targetCoord) {
		return false
	}
	if nightOps(snapshot) {
		return true
	}
	if !baseRaid && game.Distance(targetCoord, santaCruzHendersonCoord) > 8 {
		return false
	}
	if santaCruzUSTF64UnderAirAttack(snapshot, fleet) {
		return false
	}
	for _, threat := range threats {
		if game.Distance(targetCoord, threat.coord) <= 10 || game.Distance(fleet.Coord, threat.coord) <= 10 {
			return false
		}
	}
	return true
}

func bestSantaCruzUSTF64Target(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup) (estimatedContact, bool) {
	best := estimatedContact{}
	bestScore := -1 << 30
	night := nightOps(snapshot)
	for _, contact := range snapshot.Contacts() {
		if contact.Coord == "" || contact.ContactLevel < 3 || contact.ContactStaleTurns > 2 || fleetHasCarrierContact(contact) {
			continue
		}
		beachDefense := santaCruzUSTF64BeachDefenseTarget(snapshot, contact.Coord)
		if santaCruzUSTF64HeavyEnemyAt(snapshot, contact.Coord) && !beachDefense {
			continue
		}
		isDedicatedTransport := fleetHasDedicatedTransport(contact)
		hasBB := fleetHasCapitalContact(contact, "battleship")
		hasCA := fleetHasCapitalContact(contact, "heavy_cruiser")
		// 加强后的 TF64 优先保护亨德森滩头，可以拦截单独逼近的近藤/阿部，但仍不硬撞两队合流的大集群。
		if (hasBB || countCapitalKind(contact.ContactCapitals, "heavy_cruiser") >= 2) && !beachDefense {
			continue
		}
		if !isDedicatedTransport && night && !hasCA {
			// 纯轻巡/驱逐编队夜间鱼雷突袭极危险，夜间专注杀慢速运输船和清塔萨法隆加。
			continue
		}
		isTransport := isDedicatedTransport || santaCruzUSFastTransportContact(contact)
		distGuadalcanal := game.Distance(contact.Coord, santaCruzHendersonCoord)
		distSelf := game.Distance(fleet.Coord, contact.Coord)
		maxGuadalcanal := 12
		maxSelf := 14
		if !isTransport {
			maxGuadalcanal = 7
			maxSelf = 9
		}
		if distGuadalcanal > maxGuadalcanal || distSelf > maxSelf {
			continue
		}
		score := 400 - distGuadalcanal*15 - distSelf*8
		if beachDefense && (hasBB || hasCA) {
			score += 1200
		}
		if isDedicatedTransport {
			score += 900
		} else if isTransport {
			score += 650
		}
		if score > bestScore || (score == bestScore && contact.FleetID < best.id) {
			best = estimatedContact{id: contact.FleetID, coord: contact.Coord, stale: contact.ContactStaleTurns, value: score}
			bestScore = score
		}
	}
	return best, best.id != ""
}

func bestSantaCruzUSMainTarget(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup) coralUSTarget {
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
				value += 360
			case "battleship":
				value += 140
			case "heavy_cruiser":
				value += 55
			}
		}
		hasCarrier := carrierCount > 0
		if carrierCount == 1 && !coralUSCoordThreatenedByMajorCarrier(snapshot, memory, coord, 10) {
			value += 260
		}
		if hasTransport {
			value += 240
			if game.Distance(coord, santaCruzTassafarongaCoord) <= 10 {
				value += 260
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

// santaCruzUSFastTransportContact 识别逼近瓜岛的高速鼠运输编队（东京快车）：
//   - 情报 4 级：非专用运输船但成员携带物资（Card.Cargo > 0），货卸空后自动不再视为高优运输目标；
//   - 情报 3 级：尚看不到货舱，若为不含 CV/BB/CA 的 CL/DD 集群（≥3 艘且含 DD）并逼近塔萨法隆加 ≤14 hex，按疑似东京快车优先打击。
func santaCruzUSFastTransportContact(fleet game.FleetGroup) bool {
	if fleetHasDedicatedTransport(fleet) {
		return false
	}
	if fleet.ContactLevel >= 4 {
		return fleetHasTransport(fleet)
	}
	if fleet.ContactLevel < 3 || fleet.Coord == "" {
		return false
	}
	if fleetHasCarrierContact(fleet) || fleetHasCapitalContact(fleet, "battleship") || fleetHasCapitalContact(fleet, "heavy_cruiser") {
		return false
	}
	if game.Distance(fleet.Coord, santaCruzTassafarongaCoord) > 14 {
		return false
	}
	if len(fleet.Members) < 3 {
		return false
	}
	hasDD := false
	for _, member := range fleet.Members {
		switch strings.ToUpper(member.Type) {
		case "DD":
			hasDD = true
		case "CL":
		default:
			return false
		}
	}
	return hasDD
}

func santaCruzUSSupplyThreatContact(fleet game.FleetGroup) bool {
	return fleetHasTransport(fleet) || santaCruzUSFastTransportContact(fleet)
}

func (s *HeuristicStrategy) santaCruzUSFleetTargetScore(snapshot *Snapshot, origin, role string, fleet game.FleetGroup) int {
	score := 20 + fleet.ContactLevel*12 - fleet.ContactStaleTurns*12
	for _, capital := range fleet.ContactCapitals {
		score += s.profile.TargetValues[capital]
	}
	hasDedicatedTransport := fleetHasDedicatedTransport(fleet)
	hasFastTransport := santaCruzUSFastTransportContact(fleet)
	hasSupplyThreat := hasDedicatedTransport || hasFastTransport
	hasCarrier := fleetHasCarrierContact(fleet)
	hasBattleship := fleetHasCapitalContact(fleet, "battleship")

	if role == "ground" {
		// 桑托 B-17 远程打卡：优先打敌主力航母消耗零战和甲板，其次打战列舰和运输船队/东京快车。
		if origin == santaCruzSantoCoord {
			if hasCarrier {
				return 3600000 + score
			}
			if hasBattleship {
				return 2800000 + score
			}
			if hasSupplyThreat {
				return 2600000 + score
			}
			return 1800000 + score
		}
		// 亨德森岸基航空兵：优先砸逼近瓜岛的拉包尔运输队与东京快车（鼠运输），其次砸敌航母与战列舰。
		if hasDedicatedTransport {
			return 3950000 + score + maxInt(0, 16-game.Distance(fleet.Coord, santaCruzTassafarongaCoord))*25
		}
		if hasFastTransport {
			return 3850000 + score + maxInt(0, 16-game.Distance(fleet.Coord, santaCruzTassafarongaCoord))*25
		}
		if hasCarrier {
			return 3200000 + score
		}
		if hasBattleship {
			return 2600000 + score
		}
		return 1800000 + score
	}

	// TF61 双航母核心目标：抓日军航母！
	if hasCarrier {
		return 3600000 + score
	}
	if hasSupplyThreat && game.Distance(fleet.Coord, santaCruzTassafarongaCoord) <= 10 {
		return 3000000 + score
	}
	if hasBattleship {
		return 2300000 + score
	}
	if hasSupplyThreat {
		return 2100000 + score
	}
	return 1200000 + score
}

func (s *HeuristicStrategy) santaCruzUSMainHoldsAirfieldStrikes(snapshot *Snapshot) bool {
	return true
}

// planSantaCruzUSRecon 组织圣克鲁斯美军侦察网：
//  1. 恩德尼（3937）SOC + 转场抵达的 6 架 PBY：持续 NW / NE 双扇区高密度覆盖圣克鲁斯以北与西北点亮南云；
//  2. 图拉吉（3525）SOC：持续 NW / NE 盯紧槽海峡、东京快车与瓜岛北侧；
//  3. 卢甘维尔（5340）原有 4 + 维拉港转场 2 共 6 架 PBY：昼夜不间断长程扫描圣克鲁斯以北与东翼；
//  4. 桑托（5341）B-17：抽 2 组 × 2 架向 NW / NE 24 hex 广搜提级，保留其余 B-17 专职高空打卡；
//  5. TF16 / TF17 航母 SBD + 战列舰/重巡 OS2U 共享侦察组，TF64 水侦守望瓜岛北翼；
//  6. 斐济水上基地（5862）与偏南的维拉港（6044）PBY 保留给转场模块前推恩德尼/卢甘维尔，不在后方空转。
func (s *HeuristicStrategy) planSantaCruzUSRecon(snapshot *Snapshot, memory *Memory, used map[string]bool) []game.Order {
	night := !serviceOpen(snapshot)
	if night && !s.profile.NightSeaplaneRecon {
		return nil
	}
	active := marianasActiveReconHeadings(snapshot)
	orders := []game.Order{}

	// 1. 陆基水上飞机基地（恩德尼 / 图拉吉 / 卢甘维尔），昼夜皆可出动。
	//    斐济水上基地（5862）与偏南的维拉港（6044）全部留给转场前推至恩德尼和卢甘维尔，不在后方浪费。
	seaplaneBases := []struct {
		id         string
		coord      string
		batchSize  int
		allowJoin  bool
		maxSectors int
	}{
		{id: santaCruzNdeniAirfieldID, coord: santaCruzNdeniCoord, batchSize: 1, allowJoin: true, maxSectors: 2},
		{id: santaCruzTulagiAirfieldID, coord: santaCruzTulagiCoord, batchSize: 1, allowJoin: true, maxSectors: 2},
		{id: santaCruzLuganvilleAirfieldID, coord: santaCruzLuganvilleCoord, batchSize: 2, allowJoin: true, maxSectors: 2},
	}
	for _, base := range seaplaneBases {
		if !groundAirfieldAvailable(snapshot, base.id) {
			continue
		}
		avail := []game.AirUnit{}
		for _, aircraft := range snapshot.GroundAircraft {
			if aircraft.Faction != snapshot.Faction() || aircraft.CarrierID != base.id || aircraft.Kind != "recon" {
				continue
			}
			if used[aircraft.ID] || aircraft.TaskID != "" || aircraft.Damaged || aircraft.Maintenance > 0 || !assignableStatus(aircraft.Status) {
				continue
			}
			avail = append(avail, aircraft)
		}
		if len(avail) == 0 {
			continue
		}
		sort.Slice(avail, func(i, j int) bool {
			if avail[i].BaseRange != avail[j].BaseRange {
				return avail[i].BaseRange > avail[j].BaseRange
			}
			return avail[i].ID < avail[j].ID
		})
		existing := active[base.id]
		source := marianasReconSource{id: base.id, coord: base.coord, ground: true}
		for len(existing) < base.maxSectors && len(avail) > 0 {
			batchSize := base.batchSize
			if avail[0].DefinitionID == "pby" {
				batchSize = 2
			}
			group := pickSameReconBatch(avail, batchSize)
			if len(group) == 0 {
				break
			}
			heading, width := s.santaCruzUSReconSector(snapshot, memory, source, existing)
			if heading == "" || stringInSlice(heading, existing) {
				break
			}
			ids := groundIDs(group)
			orders = append(orders, game.Order{Type: "LAUNCH_RECON", AircraftIDs: ids, Heading: heading, SectorWidth: width})
			if width >= 120 {
				orders = append(orders, game.Order{Type: "SET_AIR_CYCLE", AircraftIDs: ids, Cycle: true})
			}
			for _, id := range ids {
				used[id] = true
			}
			avail = filterUsedAircraft(avail, used)
			existing = append(existing, heading)
			active[base.id] = existing
			memory.ReconOffset++
		}
		// 若该基地已有 2 条侦察扇区且后续转场抵达了远程 PBY（如斐济 PBY 落到恩德尼），
		// 直接通过 TaskID 并入既有 NW / NE 扇区，把 SOC 近搜升级为 SOC + PBY 26 hex 远近双层覆盖！
		if base.allowJoin && len(avail) > 0 {
			joinTasks := santaCruzUSActiveGroundReconTasks(snapshot, base.id)
			if len(joinTasks) > 0 {
				taskIndex := 0
				for len(avail) > 0 {
					batchSize := 2
					group := pickSameReconBatch(avail, batchSize)
					if len(group) == 0 {
						break
					}
					targetTask := joinTasks[taskIndex%len(joinTasks)]
					taskIndex++
					ids := groundIDs(group)
					orders = append(orders,
						game.Order{Type: "LAUNCH_RECON", AircraftIDs: ids, TaskID: targetTask.ID},
						game.Order{Type: "SET_AIR_CYCLE", AircraftIDs: ids, Cycle: true},
					)
					for _, id := range ids {
						used[id] = true
					}
					avail = filterUsedAircraft(avail, used)
				}
			}
		}
	}

	if night {
		return orders
	}

	// 2. 桑托机场（5341）B-17（10+1 架，航程 37 侦察半径 24 hex）：
	//    抽 2 组 × 2 架持续 NW / NE 广搜圣克鲁斯以北与西北，其余 6–7 架保留给 B-17 高空打卡空袭。
	if groundAirfieldAvailable(snapshot, santaCruzSantoAirfieldID) {
		santoReconCount := 0
		for _, task := range snapshot.GroundTasks {
			if task.Kind == "recon" && !task.Retired && task.CarrierID == santaCruzSantoAirfieldID {
				santoReconCount++
			}
		}
		b17s := []game.AirUnit{}
		for _, aircraft := range snapshot.GroundAircraft {
			if aircraft.Faction != snapshot.Faction() || aircraft.CarrierID != santaCruzSantoAirfieldID || aircraft.Kind != "strategic_bomber" {
				continue
			}
			if used[aircraft.ID] || aircraft.TaskID != "" || aircraft.Damaged || aircraft.Maintenance > 0 || !assignableStatus(aircraft.Status) {
				continue
			}
			b17s = append(b17s, aircraft)
		}
		sort.Slice(b17s, func(i, j int) bool { return b17s[i].ID < b17s[j].ID })
		existing := active[santaCruzSantoAirfieldID]
		source := marianasReconSource{id: santaCruzSantoAirfieldID, coord: santaCruzSantoCoord, ground: true}
		// 始终为打卡打击波保留至少 5 架 B-17，最多派 2 组 × 2 架去广搜/提级。
		for santoReconCount < 2 && len(existing) < 2 && len(b17s) >= 7 {
			group := pickSameReconBatch(b17s, 2)
			if len(group) == 0 {
				break
			}
			heading, width := s.santaCruzUSReconSector(snapshot, memory, source, existing)
			if heading == "" || stringInSlice(heading, existing) {
				break
			}
			ids := groundIDs(group)
			orders = append(orders, game.Order{Type: "LAUNCH_RECON", AircraftIDs: ids, Heading: heading, SectorWidth: width})
			if width >= 120 {
				orders = append(orders, game.Order{Type: "SET_AIR_CYCLE", AircraftIDs: ids, Cycle: true})
			}
			for _, id := range ids {
				used[id] = true
			}
			b17s = filterUsedAircraft(b17s, used)
			existing = append(existing, heading)
			active[santaCruzSantoAirfieldID] = existing
			santoReconCount++
			memory.ReconOffset++
		}
	}

	// 3. TF16 / TF17 主力航母 SBD 侦察（若 9 hex 内已有新鲜 3 级敌航母则留满全部 SBD 齐射）。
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
		desiredGroups := 1
		if coralUSHasUpgradeOrStaleContact(snapshot, memory) {
			desiredGroups = 2
		}
		for activeSBDRecon[fleet.FleetID] < desiredGroups && len(existing) < 2 && len(candidates) >= 5 {
			source := marianasReconSource{id: fleet.FleetID, coord: fleet.Coord}
			heading, width := s.santaCruzUSReconSector(snapshot, memory, source, existing)
			if heading == "" || stringInSlice(heading, existing) {
				break
			}
			batch := []game.AirUnit{candidates[len(candidates)-1]}
			candidates = candidates[:len(candidates)-1]
			ids := carrierIDs(batch)
			orders = append(orders, game.Order{Type: "LAUNCH_RECON", AircraftIDs: ids, Heading: heading, SectorWidth: width})
			if width >= 120 {
				orders = append(orders, game.Order{Type: "SET_AIR_CYCLE", AircraftIDs: ids, Cycle: true})
			}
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

	// 4. 舰载水上侦察机（TF16/TF17 战列舰/重巡 OS2U 并入本队 SBD 侦察组；TF64 3 架 OS2U 独立搜索瓜岛北翼）。
	sources := coralReconSources(snapshot, used, false)
	for _, source := range sources {
		if source.ground {
			continue
		}
		if s.assignment(source.id).Role == "main" {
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
			heading, width := s.santaCruzUSReconSector(snapshot, memory, source, existing)
			if heading == "" || stringInSlice(heading, existing) {
				break
			}
			orders = append(orders, game.Order{Type: "LAUNCH_RECON", AircraftIDs: ids, Heading: heading, SectorWidth: width})
			if width >= 120 {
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

func santaCruzUSActiveGroundReconTasks(snapshot *Snapshot, airfieldID string) []game.AirTask {
	tasks := []game.AirTask{}
	for _, task := range snapshot.GroundTasks {
		if task.Kind != "recon" || task.Retired || task.CarrierID != airfieldID || len(task.Aircraft) == 0 {
			continue
		}
		tasks = append(tasks, task)
	}
	sort.Slice(tasks, func(i, j int) bool { return tasks[i].ID < tasks[j].ID })
	return tasks
}

func (s *HeuristicStrategy) santaCruzUSReconSector(snapshot *Snapshot, memory *Memory, source marianasReconSource, existing []string) (string, int) {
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
		needsRefresh := contact.ContactStaleTurns >= 2 && contact.ContactStaleTurns <= 12
		if !needsUpgrade && !needsRefresh {
			continue
		}
		dist := game.Distance(source.coord, contact.Coord)
		if source.id == santaCruzNdeniAirfieldID || source.id == santaCruzTulagiAirfieldID {
			if dist > 26 {
				continue
			}
		}
		score := contact.ContactStaleTurns*10 - dist
		if needsUpgrade {
			score += 240 + contact.ContactLevel*20
		}
		if fleetHasCarrierContact(contact) {
			score += 160
		}
		candidates = append(candidates, reconCandidate{coord: contact.Coord, score: score})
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
			dist := game.Distance(source.coord, coord)
			if source.id == santaCruzNdeniAirfieldID || source.id == santaCruzTulagiAirfieldID {
				if dist > 26 {
					continue
				}
			}
			score := stale*10 + contact.ContactLevel*4 - dist
			if needsUpgrade {
				score += 210
			}
			if contactMemoryHasCarrier(contact) {
				score += 160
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

	if !source.ground {
		if inferred := coralUSInferredAirThreatHeading(snapshot, source.coord); inferred != "" && !stringInSlice(inferred, existing) {
			return inferred, 60
		}
	}

	// 常态广搜：所有圣克鲁斯及后方搜索基地锁定圣克鲁斯以北与西北（NW + NE 两个 120° 扇区包圆北半球！）。
	preferred := []string{"NW", "NE", "W"}
	switch source.id {
	case santaCruzTulagiAirfieldID:
		preferred = []string{"NW", "NE", "W"}
	case santaCruzNdeniAirfieldID:
		preferred = []string{"NW", "NE", "W"}
	case santaCruzLuganvilleAirfieldID, santaCruzSantoAirfieldID:
		preferred = []string{"NW", "NE", "W"}
	case santaCruzVilaAirfieldID:
		preferred = []string{"NW", "NE", "W"}
	}
	for _, heading := range preferred {
		if !stringInSlice(heading, existing) {
			return heading, 120
		}
	}
	return "", 120
}

// planSantaCruzUSTransfers 实现圣克鲁斯美军完整的跳板转场补给链：
//  1. 科波西（TF-COPAHEE）向东南机动离港后，率先将其自带 F4F 转场至主力航母或亨德森，腾空 7 个跳板机库位；
//  2. 桑托机场（5341）的舰载机（8 SBD + 4 F4F）踩着科波西跳板上舰，随后由科波西接力转场至 TF17（大黄蜂）/ TF16（企业）
//     补满主力航母打击力，满编后再补给亨德森机场；
//  3. 维拉港（6044）4 架 PBY 分拆前推至恩德尼（3937）与卢甘维尔（5340），斐济水上基地（5862）4 架 PBY 前推至恩德尼，
//     在圣克鲁斯一线集结双 6 架 PBY 26 hex 搜索网点亮南云；
//  4. 斐济（5962）与愈创木平原（6836）的 B-17/B-25/B-26/F4F 前推至桑托（5341），中轰（B-25/B-26）再视亨德森完好度跳进 3725。
func (s *HeuristicStrategy) planSantaCruzUSTransfers(snapshot *Snapshot, used map[string]bool) []game.Order {
	if !s.santaCruzUS() || !serviceOpen(snapshot) {
		return nil
	}
	airfieldByID := map[string]game.Airfield{}
	for _, af := range snapshot.Airfields {
		airfieldByID[af.ID] = af
	}
	fleetByID := map[string]game.FleetGroup{}
	for _, fleet := range snapshot.OwnFleets() {
		fleetByID[fleet.FleetID] = fleet
	}
	carrierByFleet := map[string]game.CarrierAirStatus{}
	carriersByFleet := map[string][]game.CarrierAirStatus{}
	fleetByCarrier := carrierFleets(snapshot)
	for _, carrier := range snapshot.Aviation.Carriers {
		carrierType := strings.ToUpper(carrier.Type)
		if carrierType != "CV" && carrierType != "CVL" && carrierType != "CVE" {
			continue
		}
		if fid := fleetByCarrier[carrier.UnitID]; fid != "" {
			carriersByFleet[fid] = append(carriersByFleet[fid], carrier)
			if existing, ok := carrierByFleet[fid]; !ok || carrier.HangarCapacity > existing.HangarCapacity {
				carrierByFleet[fid] = carrier
			}
		}
	}

	// 统计当前已经在途（或已分配转场任务）飞向各舰队的飞机数，避免并发转场塞爆目标机库。
	inboundToFleet := map[string]int{}
	for _, carrier := range snapshot.Aviation.Carriers {
		for _, aircraft := range carrier.Aircraft {
			if aircraft.TaskKind == "transfer" && !aircraft.Returning && aircraft.TargetFleetID != "" {
				inboundToFleet[aircraft.TargetFleetID]++
			}
		}
	}
	for _, aircraft := range snapshot.GroundAircraft {
		if aircraft.Faction == snapshot.Faction() && aircraft.TaskKind == "transfer" && !aircraft.Returning && aircraft.TargetFleetID != "" {
			inboundToFleet[aircraft.TargetFleetID]++
		}
	}

	// fleetRealFreeSlots 计算舰队真实可用机库空位（既保证总隶属机数+在途不超编防止出击机返航爆机库，
	// 又严格对齐引擎 aboardAircraft/Card.Aircraft 校验，避免机库腾空但飞机仍在甲板待飞时提前超发被拒）。
	fleetRealFreeSlots := func(fleetID string, checkImmediateAboard bool) int {
		fleet, okFleet := fleetByID[fleetID]
		if !okFleet {
			return 0
		}
		_, _, withdrawing := fleetRole(fleet)
		if withdrawing {
			return 0
		}
		capacity := 0
		ownedStaying := 0
		aboard := 0
		for _, carrier := range carriersByFleet[fleetID] {
			if !carrierAvailable(carrier) || carrier.HangarCapacity <= 0 {
				continue
			}
			capacity += carrier.HangarCapacity
			carrierAboard := 0
			for _, aircraft := range carrier.Aircraft {
				switch aircraft.Status {
				case "hangar", "service", "deck", "ready", "recovery", "elevator":
					carrierAboard++
				}
				if aircraft.TaskKind == "transfer" && !aircraft.Returning {
					continue
				}
				ownedStaying++
			}
			cardAboard := 0
			for index := range fleet.Members {
				if fleet.Members[index].ID == carrier.UnitID {
					cardAboard = fleet.Members[index].Card.Aircraft
					break
				}
			}
			if cardAboard > carrierAboard {
				carrierAboard = cardAboard
			}
			if carrier.HangarUsed > carrierAboard {
				carrierAboard = carrier.HangarUsed
			}
			aboard += carrierAboard
		}
		if capacity <= 0 {
			return 0
		}
		freeTotal := capacity - ownedStaying - inboundToFleet[fleetID]
		if checkImmediateAboard {
			freeNow := capacity - aboard - inboundToFleet[fleetID]
			if freeNow < freeTotal {
				freeTotal = freeNow
			}
		}
		if freeTotal < 0 {
			return 0
		}
		return freeTotal
	}

	// fleetKindCount 统计目标航母战斗群某机种（fighter / dive_bomber）的当前持有数。
	fleetKindCount := func(fleetID, kind string) int {
		count := 0
		for _, carrier := range carriersByFleet[fleetID] {
			for _, aircraft := range carrier.Aircraft {
				if aircraft.Kind == kind && !(aircraft.TaskKind == "transfer" && !aircraft.Returning) {
					count++
				}
			}
		}
		return count
	}

	henderson, okHenderson := airfieldByID[santaCruzHendersonAirfieldID]
	hendersonHealthy := okHenderson && henderson.Faction == snapshot.Faction() && henderson.Runways > 0 && henderson.Strength >= 0
	santo, okSanto := airfieldByID[santaCruzSantoAirfieldID]
	santoHealthy := okSanto && santo.Faction == snapshot.Faction() && santo.Runways > 0 && santo.Strength >= 0
	ndeni, okNdeni := airfieldByID[santaCruzNdeniAirfieldID]
	ndeniHealthy := okNdeni && ndeni.Faction == snapshot.Faction() && ndeni.Runways > 0
	luganville, okLuganville := airfieldByID[santaCruzLuganvilleAirfieldID]
	luganvilleHealthy := okLuganville && luganville.Faction == snapshot.Faction() && luganville.Runways > 0

	transferTimeSafe := func(distance, prepMargin int) bool {
		if snapshot.Clock == nil || snapshot.Clock.NightInTurns < 0 {
			return true
		}
		return snapshot.Clock.NightInTurns >= distance+prepMargin
	}

	orders := []game.Order{}

	// —— 1. 科波西（TF-COPAHEE）转场离舰 ——
	// 科波西向东南机动（离开初始 4527）后：
	//   - 若舰上有 SBD（从桑托踩着科波西跳过来的），优先补给最缺 SBD 的 TF17 / TF16，再补亨德森；
	//   - 舰上 F4F 优先给 TF16/TF17 补足防空（且为桑托 SBD 留出机库空位），其余转场亨德森（3725）彻底腾空科波西 7 个跳板位！
	copaheeFleet, hasCopahee := fleetByID[santaCruzCopaheeFleetID]
	copaheeCarrier, hasCopaheeCarrier := carrierByFleet[santaCruzCopaheeFleetID]
	copaheeMovedSE := hasCopahee && copaheeFleet.Coord != santaCruzCopaheeStartCoord
	if hasCopahee && hasCopaheeCarrier && carrierAvailable(copaheeCarrier) && (copaheeMovedSE || snapshot.Turn >= 16) {
		byKindStatus := map[string][]game.AirUnit{}
		for _, aircraft := range copaheeCarrier.Aircraft {
			if used[aircraft.ID] || aircraft.TaskID != "" || aircraft.Damaged || aircraft.Maintenance > 0 || aircraft.Seaplane || !assignableStatus(aircraft.Status) {
				continue
			}
			key := joinKey(aircraft.Kind, aircraft.Status)
			byKindStatus[key] = append(byKindStatus[key], aircraft)
		}
		// 先处理 SBD（最宝贵的主力打击补给），再处理 F4F（腾空跳板）。
		for _, kind := range []string{"dive_bomber", "torpedo_bomber", "fighter"} {
			for _, status := range []string{"ready", "deck", "service", "hangar"} {
				pool := byKindStatus[joinKey(kind, status)]
				if len(pool) == 0 {
					continue
				}
				sort.Slice(pool, func(i, j int) bool { return pool[i].ID < pool[j].ID })
				for len(pool) > 0 {
					destCoord, destFleetID, maxBatch := "", "", 0
					limit := game.SortieRangeForTask(pool[0].BaseRange, game.LoadoutTank, "transfer")
					if kind == "dive_bomber" || kind == "torpedo_bomber" {
						// SBD 优先补 SBD 最少的健康主力航母（大黄蜂初始只有 5 SBD，优先吃到 10 SBD；企业再吃 3 SBD）。
						// 只要仍有健康主力航母存在空位且在转场航程内，即使当天日落余量暂时不够，也宁可留到次日清晨，
						// 绝不图省事把宝贵的舰载 SBD 甩给亨德森机场。
						bestFleet := ""
						bestScore := 1 << 30
						mainCarrierWaitingNextDay := false
						for _, fid := range []string{"TF17", "TF16"} {
							free := fleetRealFreeSlots(fid, false)
							if free <= 0 {
								continue
							}
							targetFleet := fleetByID[fid]
							dist := game.Distance(copaheeFleet.Coord, targetFleet.Coord)
							if dist > limit {
								continue
							}
							if !transferTimeSafe(dist, 6) {
								mainCarrierWaitingNextDay = true
								continue
							}
							score := fleetKindCount(fid, "dive_bomber")*100 + dist
							if score < bestScore {
								bestScore = score
								bestFleet = fid
								maxBatch = free
							}
						}
						if bestFleet != "" {
							destFleetID = bestFleet
							destCoord = fleetByID[bestFleet].Coord
						} else if !mainCarrierWaitingNextDay && hendersonHealthy {
							dist := game.Distance(copaheeFleet.Coord, santaCruzHendersonCoord)
							if dist <= limit && transferTimeSafe(dist, 6) {
								destCoord = santaCruzHendersonCoord
								maxBatch = len(pool)
							}
						}
					} else {
						// F4F：按每艘航母 11 F4F / 10 SBD 的目标补员，并优先为桑托 SBD 留出机库空位。
						// 否则转去亨德森（3725）增强瓜岛制空并立刻腾空科波西跳板！
						bestFleet := ""
						bestScore := 1 << 30
						for _, fid := range []string{"TF16", "TF17"} {
							free := fleetRealFreeSlots(fid, false)
							sbdCount := fleetKindCount(fid, "dive_bomber")
							f4fCount := fleetKindCount(fid, "fighter")
							carrierCount := maxInt(1, len(carriersByFleet[fid]))
							fighterTarget := 11 * carrierCount
							reserveForSBD := maxInt(0, 10*carrierCount-sbdCount)
							if f4fCount >= fighterTarget || free-reserveForSBD <= 0 {
								continue
							}
							targetFleet := fleetByID[fid]
							dist := game.Distance(copaheeFleet.Coord, targetFleet.Coord)
							if dist > limit || !transferTimeSafe(dist, 6) {
								continue
							}
							score := f4fCount*100 + dist
							if score < bestScore {
								bestScore = score
								bestFleet = fid
								maxBatch = minInt(free-reserveForSBD, fighterTarget-f4fCount)
							}
						}
						if bestFleet != "" {
							destFleetID = bestFleet
							destCoord = fleetByID[bestFleet].Coord
						} else if hendersonHealthy {
							dist := game.Distance(copaheeFleet.Coord, santaCruzHendersonCoord)
							if dist <= limit && transferTimeSafe(dist, 6) {
								destCoord = santaCruzHendersonCoord
								maxBatch = len(pool)
							}
						}
					}
					if destCoord == "" || maxBatch <= 0 {
						break
					}
					batchSize := minInt(len(pool), minInt(maxBatch, 4))
					batch := pool[:batchSize]
					ids := carrierIDs(batch)
					if status == "ready" || status == "deck" {
						ids = capReadyLaunch(snapshot, status, ids)
						if len(ids) == 0 {
							break
						}
					}
					orders = append(orders, game.Order{
						Type:          "LAUNCH_TRANSFER",
						AircraftIDs:   ids,
						Coord:         destCoord,
						TargetFleetID: destFleetID,
					})
					reserveReadyLaunches(snapshot, ids)
					for _, id := range ids {
						used[id] = true
					}
					if destFleetID != "" {
						inboundToFleet[destFleetID] += len(ids)
					}
					pool = filterUsedAircraft(pool, used)
				}
			}
		}
	}

	// —— 2. 桑托机场（5341）舰载机（SBD / F4F）踩着科波西跳板转场 ——
	// 科波西健康且有空位时，优先把桑托的 8 SBD、再把 4 F4F 跳上科波西中继；
	// 若科波西阵亡或受损不可用，则兜底直飞有空位的 TF17/TF16 或亨德森（3725）。
	if santoHealthy && groundAirfieldAvailable(snapshot, santaCruzSantoAirfieldID) {
		copaheeReady := hasCopahee && hasCopaheeCarrier && carrierAvailable(copaheeCarrier)
		santoCarrierPlanes := map[string][]game.AirUnit{}
		for _, aircraft := range snapshot.GroundAircraft {
			if aircraft.Faction != snapshot.Faction() || aircraft.CarrierID != santaCruzSantoAirfieldID || aircraft.AirfieldOnly || aircraft.Seaplane {
				continue
			}
			if used[aircraft.ID] || aircraft.TaskID != "" || aircraft.Damaged || aircraft.Maintenance > 0 || !assignableStatus(aircraft.Status) {
				continue
			}
			if aircraft.Kind != "dive_bomber" && aircraft.Kind != "fighter" && aircraft.Kind != "torpedo_bomber" {
				continue
			}
			key := joinKey(aircraft.Kind, aircraft.Status)
			santoCarrierPlanes[key] = append(santoCarrierPlanes[key], aircraft)
		}
		for _, kind := range []string{"dive_bomber", "torpedo_bomber", "fighter"} {
			for _, status := range []string{"ready", "deck", "service", "hangar"} {
				pool := santoCarrierPlanes[joinKey(kind, status)]
				if len(pool) == 0 {
					continue
				}
				sort.Slice(pool, func(i, j int) bool { return pool[i].ID < pool[j].ID })
				for len(pool) > 0 {
					limit := game.SortieRangeForTask(pool[0].BaseRange, game.LoadoutTank, "transfer")
					destCoord, destFleetID, maxBatch := "", "", 0
					if copaheeReady {
						// 踩科波西跳板：严格用 checkImmediateAboard=true，确保通过引擎 friendlyCarrierHostAt 校验！
						free := fleetRealFreeSlots(santaCruzCopaheeFleetID, true)
						dist := game.Distance(santaCruzSantoCoord, copaheeFleet.Coord)
						if free > 0 && dist <= limit && transferTimeSafe(dist, 5) {
							destCoord = copaheeFleet.Coord
							destFleetID = santaCruzCopaheeFleetID
							maxBatch = free
						}
					} else {
						// 科波西已不可用时直接转给主力航母或亨德森
						for _, fid := range []string{"TF17", "TF16"} {
							free := fleetRealFreeSlots(fid, true)
							if free <= 0 {
								continue
							}
							dist := game.Distance(santaCruzSantoCoord, fleetByID[fid].Coord)
							if dist <= limit && transferTimeSafe(dist, 5) {
								destCoord = fleetByID[fid].Coord
								destFleetID = fid
								maxBatch = free
								break
							}
						}
						if destCoord == "" && hendersonHealthy {
							dist := game.Distance(santaCruzSantoCoord, santaCruzHendersonCoord)
							if dist <= limit && transferTimeSafe(dist, 5) {
								destCoord = santaCruzHendersonCoord
								maxBatch = len(pool)
							}
						}
					}
					if destCoord == "" || maxBatch <= 0 {
						break
					}
					batchSize := minInt(len(pool), minInt(maxBatch, 4))
					batch := pool[:batchSize]
					ids := groundIDs(batch)
					orders = append(orders, game.Order{
						Type:          "LAUNCH_TRANSFER",
						AircraftIDs:   ids,
						Coord:         destCoord,
						TargetFleetID: destFleetID,
					})
					for _, id := range ids {
						used[id] = true
					}
					if destFleetID != "" {
						inboundToFleet[destFleetID] += len(ids)
					}
					pool = filterUsedAircraft(pool, used)
				}
			}
		}
	}

	// —— 3. 维拉港（6044）4 架 PBY 前推至恩德尼（3937）与卢甘维尔（5340）（对半分兵：2 架去恩德尼、2 架去卢甘维尔），
	//       斐济水上基地（5862）4 架 PBY 前推至恩德尼（3937），构建恩德尼+卢甘维尔双 6 架 PBY 26 hex 深搜网点亮南云 ——
	if groundAirfieldAvailable(snapshot, santaCruzVilaAirfieldID) {
		pbyByStatus := map[string][]game.AirUnit{}
		for _, aircraft := range snapshot.GroundAircraft {
			if aircraft.Faction != snapshot.Faction() || aircraft.CarrierID != santaCruzVilaAirfieldID || !aircraft.Seaplane {
				continue
			}
			if used[aircraft.ID] || aircraft.TaskID != "" || aircraft.Damaged || aircraft.Maintenance > 0 || !assignableStatus(aircraft.Status) {
				continue
			}
			pbyByStatus[aircraft.Status] = append(pbyByStatus[aircraft.Status], aircraft)
		}
		for _, status := range []string{"ready", "deck", "service", "hangar"} {
			pool := pbyByStatus[status]
			if len(pool) == 0 {
				continue
			}
			sort.Slice(pool, func(i, j int) bool { return pool[i].ID < pool[j].ID })
			limit := game.SortieRangeForTask(pool[0].BaseRange, game.LoadoutTank, "transfer")
			canNdeni := ndeniHealthy && game.Distance(santaCruzVilaCoord, santaCruzNdeniCoord) <= limit && transferTimeSafe(game.Distance(santaCruzVilaCoord, santaCruzNdeniCoord), 5)
			canLuganville := luganvilleHealthy && game.Distance(santaCruzVilaCoord, santaCruzLuganvilleCoord) <= limit && transferTimeSafe(game.Distance(santaCruzVilaCoord, santaCruzLuganvilleCoord), 5)
			if !canNdeni && !canLuganville {
				continue
			}
			toNdeni := []game.AirUnit{}
			toLuganville := []game.AirUnit{}
			if canNdeni && canLuganville {
				for index, aircraft := range pool {
					if index%2 == 0 {
						toNdeni = append(toNdeni, aircraft)
					} else {
						toLuganville = append(toLuganville, aircraft)
					}
				}
			} else if canNdeni {
				toNdeni = pool
			} else {
				toLuganville = pool
			}
			for _, split := range []struct {
				dest  string
				batch []game.AirUnit
			}{
				{dest: santaCruzNdeniCoord, batch: toNdeni},
				{dest: santaCruzLuganvilleCoord, batch: toLuganville},
			} {
				if len(split.batch) == 0 {
					continue
				}
				batch := split.batch
				if len(batch) > 4 {
					batch = batch[:4]
				}
				ids := groundIDs(batch)
				orders = append(orders, game.Order{Type: "LAUNCH_TRANSFER", AircraftIDs: ids, Coord: split.dest})
				for _, id := range ids {
					used[id] = true
				}
			}
		}
	}

	if groundAirfieldAvailable(snapshot, santaCruzFijiSeaplaneID) {
		pbyByStatus := map[string][]game.AirUnit{}
		for _, aircraft := range snapshot.GroundAircraft {
			if aircraft.Faction != snapshot.Faction() || aircraft.CarrierID != santaCruzFijiSeaplaneID || !aircraft.Seaplane {
				continue
			}
			if used[aircraft.ID] || aircraft.TaskID != "" || aircraft.Damaged || aircraft.Maintenance > 0 || !assignableStatus(aircraft.Status) {
				continue
			}
			pbyByStatus[aircraft.Status] = append(pbyByStatus[aircraft.Status], aircraft)
		}
		for _, status := range []string{"ready", "deck", "service", "hangar"} {
			pool := pbyByStatus[status]
			if len(pool) == 0 {
				continue
			}
			sort.Slice(pool, func(i, j int) bool { return pool[i].ID < pool[j].ID })
			limit := game.SortieRangeForTask(pool[0].BaseRange, game.LoadoutTank, "transfer")
			dest := ""
			if ndeniHealthy {
				if dist := game.Distance(santaCruzFijiSeaplaneCoord, santaCruzNdeniCoord); dist <= limit && transferTimeSafe(dist, 5) {
					dest = santaCruzNdeniCoord
				}
			}
			if dest == "" && luganvilleHealthy {
				if dist := game.Distance(santaCruzFijiSeaplaneCoord, santaCruzLuganvilleCoord); dist <= limit && transferTimeSafe(dist, 5) {
					dest = santaCruzLuganvilleCoord
				}
			}
			if dest == "" {
				continue
			}
			batch := pool
			if len(batch) > 4 {
				batch = batch[:4]
			}
			ids := groundIDs(batch)
			orders = append(orders, game.Order{Type: "LAUNCH_TRANSFER", AircraftIDs: ids, Coord: dest})
			for _, id := range ids {
				used[id] = true
			}
		}
	}

	// —— 4. 后方陆基基地（斐济 5962 / 愈创木平原 6836）前推至桑托（5341），桑托中轰（B-25 / B-26）再前推亨德森（3725）——
	type groundTransferKey struct {
		originID string
		status   string
		dest     string
	}
	groundGroups := map[groundTransferKey][]game.AirUnit{}
	for _, aircraft := range snapshot.GroundAircraft {
		if aircraft.Faction != snapshot.Faction() || aircraft.Seaplane || used[aircraft.ID] || aircraft.TaskID != "" || aircraft.Damaged || aircraft.Maintenance > 0 || !assignableStatus(aircraft.Status) {
			continue
		}
		if !groundAirfieldAvailable(snapshot, aircraft.CarrierID) {
			continue
		}
		dest := ""
		originCoord := ""
		switch aircraft.CarrierID {
		case santaCruzFijiAirfieldID:
			if santoHealthy {
				originCoord = santaCruzFijiCoord
				dest = santaCruzSantoCoord
			}
		case santaCruzPlaineAirfieldID:
			if santoHealthy {
				originCoord = santaCruzPlaineCoord
				dest = santaCruzSantoCoord
			}
		case santaCruzSantoAirfieldID:
			// 桑托的 B-25 / B-26（从斐济与愈创木平原调过来的中轰）射程不够从 5341 打瓜岛，继续前推亨德森（3725）；
			// B-17 保留在大型安全基地桑托（5341）远程打卡 + 侦察。
			if hendersonHealthy && (aircraft.Kind == "level_bomber" || aircraft.Kind == "medium_bomber") {
				originCoord = santaCruzSantoCoord
				dest = santaCruzHendersonCoord
			}
		}
		if dest == "" || originCoord == "" {
			continue
		}
		limit := game.SortieRangeForTask(aircraft.BaseRange, game.LoadoutTank, "transfer")
		dist := game.Distance(originCoord, dest)
		if dist > limit || !transferTimeSafe(dist, 5) {
			continue
		}
		key := groundTransferKey{originID: aircraft.CarrierID, status: aircraft.Status, dest: dest}
		groundGroups[key] = append(groundGroups[key], aircraft)
	}
	keys := make([]groundTransferKey, 0, len(groundGroups))
	for key := range groundGroups {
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
	for _, key := range keys {
		batch := groundGroups[key]
		sort.Slice(batch, func(i, j int) bool { return batch[i].ID < batch[j].ID })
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

func santaCruzUSGroundCAPDesired(airfieldID string) int {
	if airfieldID == santaCruzHendersonAirfieldID {
		return 6
	}
	// 后方基地（桑托/斐济/愈创木平原等）不起 CAP，所有战斗机留作跳板转场支援前线和主力航母。
	return 0
}

func santaCruzUSEnemyAirfieldTargetScore(snapshot *Snapshot, airfield game.Airfield, role string) (int, bool) {
	if role == "main" {
		return 0, false
	}
	// 塔萨法隆加（3624）是 0 跑道纯补给基地：有敌增援物资时高优炸物资，没物资时不浪费出击。
	if airfield.ID == santaCruzTassafarongaID || airfield.Coord == santaCruzTassafarongaCoord {
		supplies := snapshot.EnemyBaseSupplies[airfield.Coord]
		if supplies <= 0 {
			return 0, false
		}
		return 2400000 + supplies*200, true
	}
	if airfield.Runways <= 0 || airfield.Strength <= -2 {
		return 0, false
	}
	score := 45 + airfield.Runways*4 + snapshot.EnemyBaseSupplies[airfield.Coord]*10
	if strings.Contains(airfield.ID, "buka") || strings.Contains(airfield.ID, "rabaul") {
		score += 40
	}
	return score, true
}
