package bot

import (
	"sort"
	"strings"

	"generalquarters/internal/game"
)

const (
	santaCruzBukaCoord      = "2613"
	santaCruzRabaulCoord    = "2208"
	santaCruzRabaulSPCoord  = "2307"
	santaCruzShortlandCoord = "2815"
	santaCruzRekataCoord    = "3121"
	santaCruzDeboyneCoord   = "3907"
	santaCruzIndispCoord    = "4425"

	santaCruzBukaAirfieldID      = "af-b-buka"
	santaCruzRabaulAirfieldID    = "af-b-rabaul"
	santaCruzRabaulSPAirfieldID  = "af-b-rabaul-seaplane"
	santaCruzShortlandAirfieldID = "af-b-shortland"
	santaCruzRekataAirfieldID    = "af-b-rekata"
	santaCruzDeboyneAirfieldID   = "af-b-deboyne"
	santaCruzIndispAirfieldID    = "af-b-indispensable"

	santaCruzJPWithdrawAnchor  = "1324"
	santaCruzJPKondoHoldCoord  = "2823"
	santaCruzJPTokyoHoldCoord  = "2918"
	santaCruzJPConvoyHoldCoord = "2816"
	santaCruzJPTransportSafe   = "2614"
	santaCruzJPCarrierStandoff = 10
	santaCruzJPCarrierMinRange = 8
	santaCruzJPNightStandoff   = 11
)

var santaCruzJPMainPatrolWaypoints = []string{"2634", "2835", "2536", "2432"}

func (s *HeuristicStrategy) santaCruzJapan() bool {
	return s.profile.Campaign == "santa_cruz_japan"
}

func (s *HeuristicStrategy) santaCruzCampaign() bool {
	return s.santaCruzUS() || s.santaCruzJapan()
}

func santaCruzJPHendersonSuppressed(snapshot *Snapshot) bool {
	for _, af := range snapshot.Airfields {
		if af.Coord == santaCruzHendersonCoord || af.ID == santaCruzHendersonAirfieldID {
			return !af.BDAPending && af.StaleTurns <= 6 && (af.Runways <= 0 || af.Strength <= -2)
		}
	}
	return false
}

func santaCruzJPTokyoExpressFleet(fleet game.FleetGroup) bool {
	return fleet.FleetID == "TOKYO-EXPRESS"
}

func (s *HeuristicStrategy) santaCruzJapanTransportDestination(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup) string {
	// 卸空货物后立即北撤回肖特兰/布卡安全海区保船，不留塔萨法隆加白送 VP。
	if !santaCruzFleetHasCargo(fleet) {
		return santaCruzJPTransportSafe
	}
	night := nightOps(snapshot)
	threats := coralCarrierThreats(snapshot, memory)
	heavyUSNear := false
	for _, contact := range snapshot.Contacts() {
		if contact.Coord == "" || contact.ContactLevel < 3 || contact.ContactStaleTurns > 2 {
			continue
		}
		if (fleetHasCarrierContact(contact) && game.Distance(contact.Coord, santaCruzTassafarongaCoord) <= 10) ||
			(fleetHasCapitalContact(contact, "battleship") && game.Distance(contact.Coord, santaCruzTassafarongaCoord) <= 5) {
			heavyUSNear = true
			break
		}
	}

	if santaCruzJPTokyoExpressFleet(fleet) {
		// 东京快车（35 节高速驱逐，10 点货）：昼伏夜出鼠运输！
		// 夜间或亨德森已压弱且无美航母近距威慑时直插塔萨法隆加（3624）卸货；
		// 白天若亨德森完好或美航母逼近，则退至槽海峡 2918 待机等入夜。
		if !night && !santaCruzJPHendersonSuppressed(snapshot) && fleet.Coord != santaCruzTassafarongaCoord {
			if snapshot.Clock == nil || snapshot.Clock.NightInTurns > 10 {
				return santaCruzJPTokyoHoldCoord
			}
		}
		if !night && heavyUSNear && fleet.Coord != santaCruzTassafarongaCoord {
			return santaCruzJPTokyoHoldCoord
		}
		return santaCruzTassafarongaCoord
	}

	// 拉包尔慢速运输船队（6 艘运输船 36 点货）：
	// 先推进到肖特兰外海 2816 待命，共享近藤岸轰窗口，或在亨德森确认瘫痪、TF64 被航空兵牵制时南下。
	hold := !santaCruzJPSlowConvoyWindow(snapshot, memory) || heavyUSNear
	if !hold && memory != nil {
		if memory.SantaCruzJapan == nil {
			memory.SantaCruzJapan = &SantaCruzJapanState{}
		}
		memory.SantaCruzJapan.ConvoyCommitted = true
	}
	if !hold && !night {
		for _, threat := range threats {
			if game.Distance(fleet.Coord, threat.coord) <= 10 {
				hold = true
				break
			}
		}
	}
	if hold {
		if memory != nil && memory.SantaCruzJapan != nil {
			memory.SantaCruzJapan.ConvoyCommitted = false
		}
		if len(threats) > 0 {
			return s.scoredMovementDestination(snapshot, fleet, MovementIntent{}, func(coord string) int {
				score := game.Distance(coord, santaCruzJPConvoyHoldCoord) * 8
				for _, threat := range threats {
					if d := game.Distance(coord, threat.coord); d < 12 {
						score += (12 - d) * 300
					}
				}
				return score
			})
		}
		return santaCruzJPConvoyHoldCoord
	}
	return santaCruzTassafarongaCoord
}

func santaCruzJPCarrierShouldPreserveSelf(snapshot *Snapshot, fleet game.FleetGroup) bool {
	if coralUSCarrierCriticallyDamaged(fleet) {
		return true
	}
	return coralUSCarrierAttackerCount(snapshot, fleet.FleetID) <= 3
}

func (s *HeuristicStrategy) santaCruzJapanThreatChanged(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, carrier bool, intent MovementIntent) bool {
	if !s.santaCruzJapan() {
		return false
	}
	assignment := s.assignment(fleet.FleetID)
	threats := coralCarrierThreats(snapshot, memory)
	if !carrier {
		if assignment.Role == "vanguard" || assignment.Role == "kondo" {
			if !nightOps(snapshot) && len(threats) > 0 {
				for _, threat := range threats {
					if game.Distance(fleet.Coord, threat.coord) <= 9 && intent.Kind != movementWithdraw {
						return true
					}
				}
			}
			if nightOps(snapshot) && dawnApproaching(snapshot, 7) && intent.Kind != movementDawnWithdraw {
				return true
			}
		}
		return false
	}
	if santaCruzJPCarrierShouldPreserveSelf(snapshot, fleet) && intent.Kind != movementWithdraw {
		return true
	}
	if intent.Kind == movementPatrol && len(threats) > 0 {
		return true
	}
	if nightOps(snapshot) {
		for _, threat := range threats {
			if game.Distance(fleet.Coord, threat.coord) < santaCruzJPNightStandoff && intent.Kind != movementWithdraw {
				return true
			}
		}
		return false
	}
	for _, threat := range threats {
		if game.Distance(fleet.Coord, threat.coord) < santaCruzJPCarrierMinRange && intent.Kind != movementWithdraw {
			return true
		}
	}
	return false
}

func (s *HeuristicStrategy) newSantaCruzJapanMovementIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, fleetIndex int, carrier bool, previous MovementIntent) MovementIntent {
	assignment := s.assignment(fleet.FleetID)
	if assignment.Role == "transport" {
		return MovementIntent{
			Kind:        movementSupport,
			Objective:   santaCruzTassafarongaCoord,
			Destination: s.santaCruzJapanTransportDestination(snapshot, memory, fleet),
			ReplanTurn:  snapshot.Turn + 1,
		}
	}
	if carrier {
		if assignment.Role == "carrier_div2" {
			return s.newSantaCruzJPCarvDiv2Intent(snapshot, memory, fleet, fleetIndex, previous)
		}
		return s.newSantaCruzJPNagumoIntent(snapshot, memory, fleet, fleetIndex, previous)
	}
	if assignment.Role == "vanguard" {
		return s.newSantaCruzJPVanguardIntent(snapshot, memory, fleet, previous)
	}
	if assignment.Role == "kondo" {
		return s.newSantaCruzJPKondoIntent(snapshot, memory, fleet, previous)
	}
	// 失母舰的护航余部转入阿部前卫逻辑
	return s.newSantaCruzJPVanguardIntent(snapshot, memory, fleet, previous)
}

// newSantaCruzJPNagumoIntent 指挥南云机动部队本队（翔鹤/瑞鹤/瑞凤）：
// 南下圣克鲁斯北翼（2432–2835），发挥 D3A1/B5N2 10 hex 射程优势在白天 9–10 hex 放风筝齐射压制 TF61，
// 夜间拉出 >= 11 hex 防止美军双航母夜摸近，单舰重创或攻击机耗尽时北撤保全。
func (s *HeuristicStrategy) newSantaCruzJPNagumoIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, fleetIndex int, previous MovementIntent) MovementIntent {
	radius := s.fleetStrikeRadius(snapshot, fleet.FleetID)
	if radius <= 0 {
		radius = 10
	}
	threats := coralCarrierThreats(snapshot, memory)
	contact := bestCoralMainTarget(snapshot, memory, fleet)

	if santaCruzJPCarrierShouldPreserveSelf(snapshot, fleet) {
		return MovementIntent{
			Kind:       movementWithdraw,
			ReplanTurn: snapshot.Turn + 2,
			Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
				score := game.Distance(coord, santaCruzJPWithdrawAnchor) * 6
				for _, threat := range threats {
					if d := game.Distance(coord, threat.coord); d < 13 {
						score += (13 - d) * 550
					}
				}
				return score
			}),
		}
	}

	if santaCruzJPProtectingScore(snapshot) && (contact.id == "" || game.Distance(fleet.Coord, contact.coord) > radius) {
		return MovementIntent{
			Kind:       movementManeuver,
			Objective:  santaCruzTassafarongaCoord,
			ReplanTurn: snapshot.Turn + 2,
			Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
				score := game.Distance(coord, santaCruzJPKondoHoldCoord) * 8
				for _, threat := range threats {
					if d := game.Distance(coord, threat.coord); d < 12 {
						score += (12 - d) * 500
					}
				}
				return score
			}),
		}
	}

	if contact.id != "" {
		distance := game.Distance(fleet.Coord, contact.coord)
		if nightOps(snapshot) {
			desired := santaCruzJPNightStandoff
			return MovementIntent{
				Kind:          movementWithdraw,
				TargetFleetID: contact.id,
				ReplanTurn:    snapshot.Turn + 1,
				Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
					score := absInt(game.Distance(coord, contact.coord)-desired) * 18
					for _, threat := range threats {
						if d := game.Distance(coord, threat.coord); d < santaCruzJPNightStandoff {
							score += (santaCruzJPNightStandoff - d) * 650
						}
					}
					return score
				}),
			}
		}

		// 白天放风筝：敌航母在 8–10 hex 内直接稳住阵位放飞/回收；太近（<8）则北拉到 9–10 hex；太远则压近至 9–10 hex。
		desired := minInt(radius, santaCruzJPCarrierStandoff)
		if distance >= santaCruzJPCarrierMinRange && distance <= radius && carrierStrikeActive(snapshot, fleet.FleetID) {
			return MovementIntent{
				Kind:          movementManeuver,
				TargetFleetID: contact.id,
				Destination:   fleet.Coord,
				ReplanTurn:    snapshot.Turn + 1,
			}
		}
		if distance < santaCruzJPCarrierMinRange {
			return MovementIntent{
				Kind:          movementWithdraw,
				TargetFleetID: contact.id,
				ReplanTurn:    snapshot.Turn + 1,
				Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
					score := absInt(game.Distance(coord, contact.coord)-desired) * 18
					for _, threat := range threats {
						if d := game.Distance(coord, threat.coord); d < santaCruzJPCarrierMinRange+1 {
							score += (santaCruzJPCarrierMinRange + 1 - d) * 600
						}
					}
					return score
				}),
			}
		}
		if distance > radius && contact.stale <= 1 && distance <= radius+10 {
			if flank, ok := s.newCarrierFlankIntent(snapshot, fleet, fleetIndex, contact, desired, santaCruzJPCarrierMinRange, radius+4); ok {
				return flank
			}
		}
		return MovementIntent{
			Kind:          movementApproach,
			TargetFleetID: contact.id,
			ReplanTurn:    snapshot.Turn + 1,
			Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
				score := absInt(game.Distance(coord, contact.coord)-desired) * 16
				for _, threat := range threats {
					if d := game.Distance(coord, threat.coord); d < santaCruzJPCarrierMinRange {
						score += (santaCruzJPCarrierMinRange - d) * 600
					}
				}
				return score
			}),
		}
	}

	waypoint := santaCruzJPMainPatrolWaypoints[(snapshot.Turn/16)%len(santaCruzJPMainPatrolWaypoints)]
	return MovementIntent{
		Kind:       movementPatrol,
		ReplanTurn: snapshot.Turn + 3,
		Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
			score := game.Distance(coord, waypoint) * 10
			for _, threat := range threats {
				if d := game.Distance(coord, threat.coord); d < santaCruzJPCarrierMinRange+1 {
					score += (santaCruzJPCarrierMinRange + 1 - d) * 500
				}
			}
			return score
		}),
	}
}

// newSantaCruzJPCarvDiv2Intent 指挥第二航空战队（隼鹰）：
// 开局立即向东南靠拢南云机动部队，保持 1 hex 协同形成 4 航母联合体共享精锐零战防空伞与饱和齐射；
// 若南云阵亡或脱离，则自动接管主力航母逻辑继续作战。
func (s *HeuristicStrategy) newSantaCruzJPCarvDiv2Intent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, fleetIndex int, previous MovementIntent) MovementIntent {
	if santaCruzJPCarrierShouldPreserveSelf(snapshot, fleet) {
		return s.newSantaCruzJPNagumoIntent(snapshot, memory, fleet, fleetIndex, previous)
	}
	nagumoDest := ""
	for _, own := range snapshot.OwnFleets() {
		if own.FleetID != "NAGUMO" {
			continue
		}
		carrier, _, withdrawing := fleetRole(own)
		if !carrier || withdrawing || santaCruzJPCarrierShouldPreserveSelf(snapshot, own) {
			break
		}
		nagumoDest = own.Coord
		if memory != nil {
			if intent, ok := memory.Movements["NAGUMO"]; ok && intent.Destination != "" {
				nagumoDest = intent.Destination
			}
		}
		break
	}
	if nagumoDest == "" {
		return s.newSantaCruzJPNagumoIntent(snapshot, memory, fleet, fleetIndex, previous)
	}
	threats := coralCarrierThreats(snapshot, memory)
	return MovementIntent{
		Kind:       movementManeuver,
		Objective:  nagumoDest,
		ReplanTurn: snapshot.Turn + 1,
		Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
			score := coralUSPartnerFormationPenalty(coord, nagumoDest)
			minSafe := santaCruzJPCarrierMinRange
			if nightOps(snapshot) {
				minSafe = santaCruzJPNightStandoff
			}
			for _, threat := range threats {
				if d := game.Distance(coord, threat.coord); d < minSafe {
					score += (minSafe - d) * 600
				}
			}
			return score
		}),
	}
}

// newSantaCruzJPVanguardIntent 指挥阿部前卫部队（比睿、雾岛、利根、筑摩、铃谷、长良 + 7 DD，含 7 架 E13A 水侦）：
// 白天跟在南云前方 3–4 hex 充当水侦前锋眼与警戒幕（若敌航母压进 9 hex 内则回撤南云身边借零战 CAP）；
// 夜间若有近距敌舰（<= 8 hex）则全速发起夜战突击，天亮前脱离。
func (s *HeuristicStrategy) newSantaCruzJPVanguardIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, previous MovementIntent) MovementIntent {
	night := nightOps(snapshot)
	threats := coralCarrierThreats(snapshot, memory)

	if night && dawnApproaching(snapshot, 7) {
		return s.newSantaCruzJPSurfaceRetreatIntent(snapshot, memory, fleet, previous, movementDawnWithdraw)
	}

	// 夜间近距战机：若 8 hex 内发现敌航母（追杀重创航母！）或敌水面/运输队，直接果断突击！
	if night {
		best := estimatedContact{}
		bestScore := -1 << 30
		for _, contact := range snapshot.Contacts() {
			if contact.Coord == "" || contact.ContactLevel < 3 || contact.ContactStaleTurns > 2 {
				continue
			}
			dist := game.Distance(fleet.Coord, contact.Coord)
			if dist > 8 {
				continue
			}
			score := 500 - dist*30
			if fleetHasCarrierContact(contact) {
				score += 400
			}
			if fleetHasTransport(contact) {
				score += 300
			}
			if score > bestScore {
				bestScore = score
				best = estimatedContact{id: contact.FleetID, coord: contact.Coord}
			}
		}
		if best.id != "" {
			return MovementIntent{
				Kind:          movementNightIntercept,
				TargetFleetID: best.id,
				Destination:   best.coord,
				ReplanTurn:    snapshot.Turn + 1,
			}
		}
	}

	// 白天遇敌航母贴近至 9 hex 内或被空袭盯上，立刻靠拢南云借 CAP 掩护。
	if !night {
		for _, threat := range threats {
			if game.Distance(fleet.Coord, threat.coord) <= 9 {
				return s.newSantaCruzJPSurfaceRetreatIntent(snapshot, memory, fleet, previous, movementWithdraw)
			}
		}
	}

	// 常态站位：在南云向圣克鲁斯/敌主力方向前方 3–4 hex 展开水侦搜索屏。
	nagumoCoord := ""
	for _, own := range snapshot.OwnFleets() {
		if own.FleetID == "NAGUMO" {
			nagumoCoord = own.Coord
			break
		}
	}
	if nagumoCoord == "" {
		return s.newSantaCruzJPKondoIntent(snapshot, memory, fleet, previous)
	}
	lookToward := santaCruzNdeniCoord
	if contact := bestCoralMainTarget(snapshot, memory, fleet); contact.id != "" {
		lookToward = contact.coord
	}
	return MovementIntent{
		Kind:       movementScreen,
		Objective:  nagumoCoord,
		ReplanTurn: snapshot.Turn + 2,
		Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
			distNagumo := game.Distance(coord, nagumoCoord)
			score := absInt(distNagumo-3)*28 + game.Distance(coord, lookToward)*8
			if !night {
				for _, threat := range threats {
					if d := game.Distance(coord, threat.coord); d < 10 {
						score += (10 - d) * 550
					}
				}
			}
			return score
		}),
	}
}

// newSantaCruzJPKondoIntent 指挥近藤前进部队（金刚、榛名、4 CA、1 CL、8 DD，带 6 架水侦+对空雷达）：
// 推进至瓜岛北侧待机点（2823）掩护运输线与水侦搜海；
// 入夜后（17:00 黄昏窗口起）择机南下：优先拦截瓜岛 8 hex 内美军运输队/水面舰，否则直插亨德森（3725）夜间岸轰压瘫跑道并清美军物资，
// 拂晓前（距天亮 <= 8 回合）或陷入高混乱时立刻北撤回 2823 避开白天美机反击！
func (s *HeuristicStrategy) newSantaCruzJPKondoIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, previous MovementIntent) MovementIntent {
	night := nightOps(snapshot)
	threats := coralCarrierThreats(snapshot, memory)
	var operation *SantaCruzJapanState
	if memory != nil {
		if memory.SantaCruzJapan == nil {
			memory.SantaCruzJapan = &SantaCruzJapanState{}
		}
		operation = memory.SantaCruzJapan
	}

	if night && dawnApproaching(snapshot, 8) {
		if operation != nil {
			operation.KondoCommitted = false
		}
		return s.newSantaCruzJPSurfaceRetreatIntent(snapshot, memory, fleet, previous, movementDawnWithdraw)
	}

	// 白天在敌航母 10 hex 圈内立刻北撤
	if !night {
		for _, threat := range threats {
			if game.Distance(fleet.Coord, threat.coord) <= 10 {
				return s.newSantaCruzJPSurfaceRetreatIntent(snapshot, memory, fleet, previous, movementWithdraw)
			}
		}
	}

	if operation != nil && operation.KondoCommitted && santaCruzJPKondoBlocked(snapshot, fleet) {
		operation.KondoCommitted = false
		return s.newSantaCruzJPSurfaceRetreatIntent(snapshot, memory, fleet, previous, movementWithdraw)
	}

	// 夜间或黄昏冲刺窗（16:40 后，确保抵达瓜岛时已入夜）
	approachWindow := night || operation != nil && operation.KondoCommitted
	if !approachWindow && snapshot.Clock != nil && snapshot.Clock.NightInTurns >= 0 && snapshot.Clock.NightInTurns <= 9 {
		// 确保不会白天先撞进美航母 10 hex 圈
		safe := true
		for _, threat := range threats {
			if game.Distance(santaCruzHendersonCoord, threat.coord) <= 10 {
				safe = false
				break
			}
		}
		if safe {
			approachWindow = true
		}
	}

	if approachWindow {
		// 1. 优先拦截瓜岛周边（8 hex 内）美军运输队或水面舰（绝不和敌航母白日硬撞）
		best := estimatedContact{}
		bestScore := -1 << 30
		for _, contact := range snapshot.Contacts() {
			if contact.Coord == "" || contact.ContactLevel < 3 || contact.ContactStaleTurns > 2 || fleetHasCarrierContact(contact) {
				continue
			}
			dIsland := game.Distance(contact.Coord, santaCruzHendersonCoord)
			dSelf := game.Distance(fleet.Coord, contact.Coord)
			if dIsland > 8 || dSelf > 10 {
				continue
			}
			score := 500 - dIsland*15 - dSelf*10
			if fleetHasTransport(contact) {
				score += 450
			}
			if score > bestScore {
				bestScore = score
				best = estimatedContact{id: contact.FleetID, coord: contact.Coord}
			}
		}
		if best.id != "" {
			return MovementIntent{
				Kind:          movementNightIntercept,
				TargetFleetID: best.id,
				Destination:   best.coord,
				ReplanTurn:    snapshot.Turn + 1,
			}
		}

		if operation != nil && operation.KondoCommitted && fleet.Coord == santaCruzHendersonCoord {
			return MovementIntent{
				Kind:        movementNightIntercept,
				Objective:   santaCruzHendersonCoord,
				Destination: santaCruzHendersonCoord,
				ReplanTurn:  snapshot.Turn + 1,
			}
		}

		// 2. 夜间岸轰亨德森（3725）：只要亨德森尚有可用跑道或存有美军增援物资，南下炮击清物资砸跑道！
		hendersonNeedsShelling := !santaCruzJPHendersonSuppressed(snapshot) || snapshot.EnemyBaseSupplies[santaCruzHendersonCoord] > 0
		fuelAllows := operation != nil && operation.KondoCommitted || santaCruzJPKondoFuelAllows(fleet)
		if hendersonNeedsShelling && !santaCruzJPProtectingScore(snapshot) && fleet.Confusion <= 1 && fuelAllows && !santaCruzJPKondoBlocked(snapshot, fleet) {
			if operation != nil {
				operation.KondoCommitted = true
			}
			return MovementIntent{
				Kind:        movementNightIntercept,
				Objective:   santaCruzHendersonCoord,
				Destination: santaCruzHendersonCoord,
				ReplanTurn:  snapshot.Turn + 1,
			}
		}
	}

	return MovementIntent{
		Kind:       movementPatrol,
		Objective:  santaCruzJPKondoHoldCoord,
		ReplanTurn: snapshot.Turn + 3,
		Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
			score := game.Distance(coord, santaCruzJPKondoHoldCoord) * 10
			if !night {
				for _, threat := range threats {
					if d := game.Distance(coord, threat.coord); d < 11 {
						score += (11 - d) * 500
					}
				}
			}
			return score
		}),
	}
}

func (s *HeuristicStrategy) newSantaCruzJPSurfaceRetreatIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, previous MovementIntent, kind MovementKind) MovementIntent {
	anchor := santaCruzJPKondoHoldCoord
	if s.assignment(fleet.FleetID).Role == "vanguard" {
		for _, own := range snapshot.OwnFleets() {
			if own.FleetID == "NAGUMO" {
				anchor = own.Coord
				break
			}
		}
	}
	threats := coralCarrierThreats(snapshot, memory)
	return MovementIntent{
		Kind:       kind,
		Objective:  anchor,
		ReplanTurn: snapshot.Turn + 2,
		Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
			score := game.Distance(coord, anchor) * 10
			for _, threat := range threats {
				if d := game.Distance(coord, threat.coord); d < 12 {
					score += (12 - d) * 450
				}
			}
			return score
		}),
	}
}

func (s *HeuristicStrategy) santaCruzJapanFleetTargetScore(snapshot *Snapshot, origin, role string, fleet game.FleetGroup) int {
	score := 20 + fleet.ContactLevel*12 - fleet.ContactStaleTurns*12
	for _, capital := range fleet.ContactCapitals {
		score += s.profile.TargetValues[capital]
	}
	hasCarrier := fleetHasCarrierContact(fleet)
	hasTransport := fleetHasTransport(fleet)
	hasBB := fleetHasCapitalContact(fleet, "battleship")

	if role == "ground" {
		// 布卡/拉包尔 G4M 陆攻：优先炸闯入 26 hex 射程的美航母或瓜岛附近美军运输船队/战列舰，次选压制亨德森。
		if hasCarrier {
			return 3500000 + score
		}
		if hasBB && game.Distance(fleet.Coord, santaCruzTassafarongaCoord) <= 8 {
			return 3400000 + score
		}
		if hasTransport {
			return 3200000 + score
		}
		if hasBB {
			return 2600000 + score
		}
		return 1800000 + score
	}

	// 南云 + 隼鹰主力航母：最高优先级击沉 TF61 双航母；威胁塔萨法隆加的战列舰优先于普通运输队。
	if hasCarrier {
		return 3800000 + score
	}
	if hasBB && game.Distance(fleet.Coord, santaCruzTassafarongaCoord) <= 8 {
		return 3400000 + score
	}
	if hasTransport {
		return 2800000 + score
	}
	if hasBB {
		return 2400000 + score
	}
	return 1500000 + score
}

func (s *HeuristicStrategy) santaCruzJapanMainHoldsAirfieldStrikes(snapshot *Snapshot, memory *Memory) bool {
	if memory != nil && memory.SantaCruzJapan != nil && memory.SantaCruzJapan.Phase == santaCruzJPCarrierPhase {
		return true
	}
	return santaCruzJapanHasFreshCarrierContact(snapshot)
}

func santaCruzJapanEnemyAirfieldTargetScore(snapshot *Snapshot, airfield game.Airfield, role string) (int, bool) {
	if airfield.Coord != santaCruzHendersonCoord && airfield.ID != santaCruzHendersonAirfieldID {
		return 0, false
	}
	if role != "ground" {
		// 主力航母仅在亨德森完好且有大批美军物资时顺手压制
		if airfield.Strength <= -2 && snapshot.EnemyBaseSupplies[airfield.Coord] <= 0 {
			return 0, false
		}
		return 1400000 + snapshot.EnemyBaseSupplies[airfield.Coord]*150, true
	}
	// 布卡/拉包尔 G4M 陆攻：只要亨德森未彻底瘫痪（Strength > -3）或存有美军物资，持续高优先级压制亨德森！
	supplies := snapshot.EnemyBaseSupplies[airfield.Coord]
	if airfield.Strength > -3 {
		return 3300000 + supplies*100, true
	}
	if supplies > 0 {
		return 2400000 + supplies*150, true
	}
	if airfield.Strength > -5 {
		return 800000, true
	}
	return 0, false
}

// planSantaCruzJapanRecon 组织日军多层次超远程侦察网：
//  1. 肖特兰（2815）与莱卡塔（3121，含拉包尔前推 H8K/H6K）：大艇半径 31–32 hex 昼夜 SE/E 扫穿瓜岛至圣克鲁斯与桑托外海；
//  2. 因迪斯彭瑟布（4425）E13A 盯紧科波西与圣克鲁斯西南航线；
//  3. 阿部前卫（7 架 E13A）+ 近藤（6 架 E13A）+ 南云熊野（1 架 E13A）：白天双扇区大编队水侦高成功率提前点亮 TF61；
//  4. 拉包尔水上基地（2307）的 H8K/H6K 优先留给转场前推莱卡塔（3121），不在后方浪费航程。
func (s *HeuristicStrategy) planSantaCruzJapanRecon(snapshot *Snapshot, memory *Memory, used map[string]bool) []game.Order {
	night := !serviceOpen(snapshot)
	if night && !s.profile.NightSeaplaneRecon {
		return nil
	}
	active := marianasActiveReconHeadings(snapshot)
	orders := []game.Order{}

	// 1. 陆基水上飞机基地（肖特兰 / 莱卡塔 / 因迪斯彭瑟布 / 德伯因），昼夜皆可出动。
	//    拉包尔水上基地（2307）的 H8K/H6K 留给白天转场前推莱卡塔（3121）发挥 32 hex 极限覆盖。
	seaplaneBases := []struct {
		id         string
		coord      string
		batchSize  int
		maxSectors int
	}{
		{id: santaCruzShortlandAirfieldID, coord: santaCruzShortlandCoord, batchSize: 2, maxSectors: 2},
		{id: santaCruzRekataAirfieldID, coord: santaCruzRekataCoord, batchSize: 2, maxSectors: 2},
		{id: santaCruzIndispAirfieldID, coord: santaCruzIndispCoord, batchSize: 1, maxSectors: 1},
		{id: santaCruzDeboyneAirfieldID, coord: santaCruzDeboyneCoord, batchSize: 2, maxSectors: 1},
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
			group := pickSameReconBatch(avail, base.batchSize)
			if len(group) == 0 {
				break
			}
			heading, width := s.santaCruzJapanReconSector(snapshot, memory, source, existing)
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
		// 后续前推落地莱卡塔的 H8K/H6K 直接并入莱卡塔既有 SE/E 侦察组！
		if len(avail) > 0 {
			joinTasks := santaCruzUSActiveGroundReconTasks(snapshot, base.id)
			if len(joinTasks) > 0 {
				taskIndex := 0
				for len(avail) > 0 {
					group := pickSameReconBatch(avail, 2)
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

	// 2. 舰载水上侦察机（阿部前卫 7 E13A、近藤 6 E13A、南云熊野 1 E13A）白天双扇区大编队搜索。
	sources := coralReconSources(snapshot, used, false)
	for _, source := range sources {
		if source.ground {
			continue
		}
		existing := active[source.id]
		batchCap := 2
		if len(source.aircraft) >= 6 {
			batchCap = 3
		}
		for len(existing) < 2 && len(source.aircraft) > 0 {
			group := pickSameReconBatch(source.aircraft, batchCap)
			if len(group) == 0 {
				break
			}
			heading, width := s.santaCruzJapanReconSector(snapshot, memory, source, existing)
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
			source.aircraft = filterUsedAircraft(source.aircraft, used)
			existing = append(existing, heading)
			active[source.id] = existing
			memory.ReconOffset++
		}
	}

	// 3. 若南云主力航母 10 hex 内无新鲜 3 级美航母且已有低级接触待提级，抽 1 架 B5N2/D3A1 打 60° 窄扇区速提 3 级！
	if coralUSHasUpgradeOrStaleContact(snapshot, memory) {
		fleetByCarrier := carrierFleets(snapshot)
		for _, fleet := range snapshot.OwnFleets() {
			if fleet.FleetID != "NAGUMO" && fleet.FleetID != "CARVDIV2" {
				continue
			}
			existing := active[fleet.FleetID]
			if len(existing) >= 2 {
				continue
			}
			candidates := []game.AirUnit{}
			for _, carrier := range snapshot.Aviation.Carriers {
				if !carrierAvailable(carrier) || fleetByCarrier[carrier.UnitID] != fleet.FleetID {
					continue
				}
				for _, aircraft := range carrier.Aircraft {
					if (aircraft.Kind != "dive_bomber" && aircraft.Kind != "torpedo_bomber") || used[aircraft.ID] || aircraft.TaskID != "" || aircraft.Damaged || aircraft.Maintenance > 0 || !assignableStatus(aircraft.Status) {
						continue
					}
					candidates = append(candidates, aircraft)
				}
			}
			if len(candidates) < 6 {
				continue
			}
			sort.Slice(candidates, func(i, j int) bool { return candidates[i].ID < candidates[j].ID })
			source := marianasReconSource{id: fleet.FleetID, coord: fleet.Coord}
			heading, width := s.santaCruzJapanReconSector(snapshot, memory, source, existing)
			if heading == "" || stringInSlice(heading, existing) {
				continue
			}
			ids := []string{candidates[len(candidates)-1].ID}
			orders = append(orders, game.Order{Type: "LAUNCH_RECON", AircraftIDs: ids, Heading: heading, SectorWidth: width})
			reserveReadyLaunches(snapshot, ids)
			used[ids[0]] = true
			active[fleet.FleetID] = append(existing, heading)
			memory.ReconOffset++
		}
	}

	return orders
}

func (s *HeuristicStrategy) santaCruzJapanReconSector(snapshot *Snapshot, memory *Memory, source marianasReconSource, existing []string) (string, int) {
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
		if !source.ground && dist > 14 {
			continue
		}
		score := contact.ContactStaleTurns*10 - dist
		if needsUpgrade {
			score += 240 + contact.ContactLevel*20
		}
		if fleetHasCarrierContact(contact) {
			score += 180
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
			if !source.ground && dist > 14 {
				continue
			}
			score := stale*10 + contact.ContactLevel*4 - dist
			if needsUpgrade {
				score += 210
			}
			if contactMemoryHasCarrier(contact) {
				score += 180
			}
			candidates = append(candidates, reconCandidate{coord: coord, score: score})
		}
	}
	for _, airfield := range snapshot.Airfields {
		if airfield.Coord != santaCruzHendersonCoord && airfield.ID != santaCruzHendersonAirfieldID {
			continue
		}
		if !airfield.BDAPending && airfield.StaleTurns <= 6 {
			continue
		}
		dist := game.Distance(source.coord, airfield.Coord)
		if !source.ground && dist > 14 {
			continue
		}
		candidates = append(candidates, reconCandidate{coord: santaCruzHendersonCoord, score: 320 + airfield.StaleTurns - dist})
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

	preferred := []string{"SE", "SW", "E"}
	switch source.id {
	case santaCruzShortlandAirfieldID, santaCruzRekataAirfieldID:
		preferred = []string{"SE", "E", "SW"}
	case santaCruzIndispAirfieldID:
		preferred = []string{"E", "SE", "NE"}
	case santaCruzDeboyneAirfieldID:
		preferred = []string{"SE", "E"}
	case "KONDO":
		preferred = []string{"SE", "SW", "E"}
	case "VANGUARD", "NAGUMO", "CARVDIV2":
		preferred = []string{"SE", "SW", "E"}
	}
	for _, heading := range preferred {
		if !stringInSlice(heading, existing) {
			return heading, 120
		}
	}
	return "", 120
}

// planSantaCruzJapanTransfers 前推日军岸基主力至前线机场：
//  1. 拉包尔（2208）10 架精锐 A6M2（护航半径 21）+ 12 架老手 G4M（打击半径 26）+ 1 D3A1 前推至布卡（2613，距仅 7 hex），
//     让零战能全程护送一式陆攻从布卡直打亨德森（18 hex）与瓜岛海域美军舰队！
//  2. 拉包尔水上基地（2307）的 2 H8K + 1 H6K 前推至莱卡塔（3121，距 18 hex），把 32 hex 大艇搜索线顶到桑托外海！
func (s *HeuristicStrategy) planSantaCruzJapanTransfers(snapshot *Snapshot, used map[string]bool) []game.Order {
	if !s.santaCruzJapan() || !serviceOpen(snapshot) {
		return nil
	}
	airfieldByID := map[string]game.Airfield{}
	for _, af := range snapshot.Airfields {
		airfieldByID[af.ID] = af
	}
	buka, okBuka := airfieldByID[santaCruzBukaAirfieldID]
	bukaHealthy := okBuka && buka.Faction == snapshot.Faction() && buka.Runways > 0 && buka.Strength >= 0
	rekata, okRekata := airfieldByID[santaCruzRekataAirfieldID]
	rekataHealthy := okRekata && rekata.Faction == snapshot.Faction() && rekata.Runways > 0

	transferTimeSafe := func(distance, prepMargin int) bool {
		if snapshot.Clock == nil || snapshot.Clock.NightInTurns < 0 {
			return true
		}
		return snapshot.Clock.NightInTurns >= distance+prepMargin
	}

	orders := []game.Order{}

	// 1. 拉包尔（2208）→ 布卡（2613）：保留 2 架 A6M2 守家，其余全部 A6M2 / G4M / D3A1 前推布卡！
	if bukaHealthy && groundAirfieldAvailable(snapshot, santaCruzRabaulAirfieldID) {
		dist := game.Distance(santaCruzRabaulCoord, santaCruzBukaCoord)
		if transferTimeSafe(dist, 5) {
			rabaulFighters := []game.AirUnit{}
			rabaulBombers := map[string][]game.AirUnit{}
			for _, aircraft := range snapshot.GroundAircraft {
				if aircraft.Faction != snapshot.Faction() || aircraft.CarrierID != santaCruzRabaulAirfieldID || aircraft.Seaplane {
					continue
				}
				if used[aircraft.ID] || aircraft.TaskID != "" || aircraft.Damaged || aircraft.Maintenance > 0 || !assignableStatus(aircraft.Status) {
					continue
				}
				if aircraft.Kind == "fighter" {
					rabaulFighters = append(rabaulFighters, aircraft)
				} else {
					rabaulBombers[aircraft.Status] = append(rabaulBombers[aircraft.Status], aircraft)
				}
			}
			// 拉包尔已保留的战斗机数（含正在 CAP 的），超过 2 架的全部前推布卡当护航主力！
			totalRabaulFighters := 0
			for _, aircraft := range snapshot.GroundAircraft {
				if aircraft.Faction == snapshot.Faction() && aircraft.CarrierID == santaCruzRabaulAirfieldID && aircraft.Kind == "fighter" && aircraft.TaskKind != "transfer" {
					totalRabaulFighters++
				}
			}
			surplusFighters := totalRabaulFighters - 2
			if surplusFighters > 0 && len(rabaulFighters) > 0 {
				byStatus := map[string][]game.AirUnit{}
				for _, f := range rabaulFighters {
					byStatus[f.Status] = append(byStatus[f.Status], f)
				}
				for _, status := range []string{"ready", "deck", "service", "hangar"} {
					pool := byStatus[status]
					if len(pool) == 0 || surplusFighters <= 0 {
						continue
					}
					sort.Slice(pool, func(i, j int) bool { return pool[i].ID < pool[j].ID })
					take := minInt(len(pool), minInt(surplusFighters, 4))
					ids := groundIDs(pool[:take])
					orders = append(orders, game.Order{Type: "LAUNCH_TRANSFER", AircraftIDs: ids, Coord: santaCruzBukaCoord})
					for _, id := range ids {
						used[id] = true
					}
					surplusFighters -= len(ids)
				}
			}
			for _, status := range []string{"ready", "deck", "service", "hangar"} {
				pool := rabaulBombers[status]
				if len(pool) == 0 {
					continue
				}
				sort.Slice(pool, func(i, j int) bool { return pool[i].ID < pool[j].ID })
				take := minInt(len(pool), 4)
				ids := groundIDs(pool[:take])
				orders = append(orders, game.Order{Type: "LAUNCH_TRANSFER", AircraftIDs: ids, Coord: santaCruzBukaCoord})
				for _, id := range ids {
					used[id] = true
				}
			}
		}
	}

	// 2. 拉包尔水上基地（2307）的远程大艇（H8K / H6K）前推莱卡塔（3121）
	if rekataHealthy && groundAirfieldAvailable(snapshot, santaCruzRabaulSPAirfieldID) {
		dist := game.Distance(santaCruzRabaulSPCoord, santaCruzRekataCoord)
		if transferTimeSafe(dist, 5) {
			byStatus := map[string][]game.AirUnit{}
			for _, aircraft := range snapshot.GroundAircraft {
				if aircraft.Faction != snapshot.Faction() || aircraft.CarrierID != santaCruzRabaulSPAirfieldID || aircraft.Kind != "recon" {
					continue
				}
				if used[aircraft.ID] || aircraft.TaskID != "" || aircraft.Damaged || aircraft.Maintenance > 0 || !assignableStatus(aircraft.Status) {
					continue
				}
				byStatus[aircraft.Status] = append(byStatus[aircraft.Status], aircraft)
			}
			for _, status := range []string{"ready", "deck", "service", "hangar"} {
				pool := byStatus[status]
				if len(pool) == 0 {
					continue
				}
				sort.Slice(pool, func(i, j int) bool { return pool[i].ID < pool[j].ID })
				take := minInt(len(pool), 4)
				ids := groundIDs(pool[:take])
				orders = append(orders, game.Order{Type: "LAUNCH_TRANSFER", AircraftIDs: ids, Coord: santaCruzRekataCoord})
				for _, id := range ids {
					used[id] = true
				}
			}
		}
	}

	return orders
}

func santaCruzJapanGroundCAPDesired(airfieldID string) int {
	switch airfieldID {
	case santaCruzBukaAirfieldID:
		return 3
	case santaCruzRabaulAirfieldID:
		return 1
	default:
		// 水上基地 F1M 留作本地防空（最多 1 架）
		if strings.Contains(airfieldID, "shortland") || strings.Contains(airfieldID, "rekata") {
			return 1
		}
		return 0
	}
}
