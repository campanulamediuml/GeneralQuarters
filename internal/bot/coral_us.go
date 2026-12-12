package bot

import (
	"sort"

	"generalquarters/internal/game"
)

const (
	coralUSMoresbyCoord    = "1611"
	coralUSCairnsCoord     = "3707"
	coralUSTownsvilleCoord = "4410"
	coralUSRaiderHoldCoord = "2119"
	coralUSLaeCoord        = "0910"
)

var coralUSMainPatrolWaypoints = []string{"2420", "2220", "2324", "2526"}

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
	if assignment.Role == "surface_raider" {
		if snapshot.EnemyShoreSupplies[coralUSMoresbyCoord] > 0 && intent.Kind != movementNightIntercept {
			return true
		}
		if _, ok := bestCoralUSRaiderTarget(snapshot, memory, fleet); ok && intent.Kind != movementNightIntercept {
			return true
		}
		if !nightOps(snapshot) {
			for _, threat := range coralUSCarrierThreats(snapshot, memory) {
				if game.Distance(fleet.Coord, threat.coord) <= s.profile.OpposingStrikeRadius && intent.Kind != movementWithdraw {
					return true
				}
			}
		}
		return false
	}
	if !carrier {
		return false
	}
	threats := coralUSCarrierThreats(snapshot, memory)
	if intent.Kind == movementPatrol && (len(threats) > 0 || snapshot.EnemyShoreSupplies[coralUSMoresbyCoord] > 0) {
		return true
	}
	if intent.Kind == movementPatrol {
		if _, ok := bestCoralUSTransportContact(snapshot, memory); ok {
			return true
		}
	}
	if !nightOps(snapshot) && len(threats) > 0 {
		if intent.Kind == movementPatrol || intent.Kind == movementWithdraw {
			return true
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
	return s.newCoralUSSurfaceRaiderIntent(snapshot, memory, fleet, previous)
}

func (s *HeuristicStrategy) newCoralUSMainCarrierIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, fleetIndex int, previous MovementIntent) MovementIntent {
	radius := s.fleetStrikeRadius(snapshot, fleet.FleetID)
	if radius <= 0 {
		radius = 8
	}
	leaderDest := s.coralUSLeaderAnchor(snapshot, memory, fleet.FleetID)
	threats := coralUSCarrierThreats(snapshot, memory)
	contact := bestCoralUSMainTarget(snapshot, memory, fleet)
	lowStrength := coralUSCarrierCriticallyDamaged(fleet)
	hasAttackers := coralUSCarrierHasAttackers(snapshot, fleet.FleetID)

	// 残血或已打光攻击机的单艘航母不再往前硬贴敌航母，拉开到敌机射程外保全 VP。
	if (lowStrength || !hasAttackers) && len(threats) > 0 {
		safe := maxInt(s.profile.OpposingStrikeRadius+2, 12)
		return MovementIntent{
			Kind:          movementWithdraw,
			TargetFleetID: threats[0].id,
			ReplanTurn:    snapshot.Turn + 2,
			Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
				score := game.Distance(coord, "3045") * 2
				for _, threat := range threats {
					if distance := game.Distance(coord, threat.coord); distance < safe {
						score += (safe - distance) * 500
					}
				}
				return score
			}),
		}
	}

	// 副队航母（TF17）在领队（TF11）存活且有明确航向时，直接紧贴领队目标相邻 1 hex 齐头并进，
	// 既保证两舰全速同行绝不互拖后腿，又稳稳维持 1 hex 邻格 6 架 F4F 联防 CAP 伞。
	if leaderDest != "" && !lowStrength && hasAttackers {
		kind := movementManeuver
		if contact.id != "" {
			kind = movementApproach
		}
		if nightOps(snapshot) && contact.id != "" {
			kind = movementApproach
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

	if contact.id != "" {
		distance := game.Distance(fleet.Coord, contact.coord)
		if nightOps(snapshot) {
			// 珊瑚海日军主力无战列舰：夜间保持 >= 6 hex 避开 CA/DD 鱼雷夜战，
			// 同时主动压近到 6–7 hex，确保拂晓开窗时即使 MO 刚起速后撤仍稳稳落在 SBD 8 hex 射程内。
			desired := 6
			if !contact.isCarrier {
				desired = 5
			}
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

		// 白天有已编组/在空打击波且在射程内，尽量原地稳住方便收放。
		if distance <= radius && carrierStrikeActive(snapshot, fleet.FleetID) && distance >= 5 {
			return MovementIntent{
				Kind:          movementManeuver,
				TargetFleetID: contact.id,
				Destination:   fleet.Coord,
				ReplanTurn:    snapshot.Turn + 1,
			}
		}

		// 白天面对 10 hex 放风筝的 MO，后退只会被同速敌航母一直追着在 10 hex 白嫖；
		// 正确破局是依靠双舰 1 hex 邻格 6 架 F4F 联防 CAP 伞顶住先手，趁敌舰放飞/回收停船窗口坚决压进 6–7 hex 打穿敌甲板。
		desired := 6
		if distance > radius && contact.stale <= 1 && distance <= radius+10 {
			if flank, ok := s.newCarrierFlankIntent(snapshot, fleet, fleetIndex, contact.toEstimated(), desired, 5, radius+4); ok {
				return flank
			}
		}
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
				if distanceToTarget := game.Distance(coord, contact.coord); distanceToTarget < 5 {
					score += (5 - distanceToTarget) * 400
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
			return game.Distance(coord, waypoint) * 10
		}),
	}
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

	// 1. 莫尔兹比已有日军滩头物资：夜间或无敌航母威慑时直接冲进 1611 炮击清滩。
	if snapshot.EnemyShoreSupplies[coralUSMoresbyCoord] > 0 && !carrierThreatNear(coralUSMoresbyCoord, s.profile.OpposingStrikeRadius) {
		return MovementIntent{
			Kind:        movementNightIntercept,
			Objective:   coralUSMoresbyCoord,
			Destination: coralUSMoresbyCoord,
			ReplanTurn:  snapshot.Turn + 1,
		}
	}

	// 2. 发现逼近莫尔兹比的日军运输队/无航母舰队：夜间或无敌航母压制时高速拦截歼灭。
	if target, ok := bestCoralUSRaiderTarget(snapshot, memory, fleet); ok && !carrierThreatNear(target.coord, s.profile.OpposingStrikeRadius) {
		return MovementIntent{
			Kind:          movementNightIntercept,
			TargetFleetID: target.id,
			Destination:   target.coord,
			ReplanTurn:    snapshot.Turn + 1,
		}
	}

	// 3. 白天若日军航母逼近至射程内，拉远回避或靠拢己方主力航母借 CAP。
	if !night && len(threats) > 0 && carrierThreatNear(fleet.Coord, s.profile.OpposingStrikeRadius) {
		carrierCoord := nearestFriendlyCarrier(snapshot, fleet)
		return MovementIntent{
			Kind:          movementWithdraw,
			TargetFleetID: threats[0].id,
			ReplanTurn:    snapshot.Turn + 2,
			Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
				score := game.Distance(coord, coralUSRaiderHoldCoord) * 4
				if carrierCoord != "" {
					score += absInt(game.Distance(coord, carrierCoord)-1) * 20
				}
				for _, threat := range threats {
					if dist := game.Distance(coord, threat.coord); dist <= s.profile.OpposingStrikeRadius+1 {
						score += (s.profile.OpposingStrikeRadius + 2 - dist) * 400
					}
				}
				return score
			}),
		}
	}

	// 4. 平时在莫尔兹比外海西南要冲（2119）待命，随时可以一晚切入 1611 截杀 6DS 或清滩。
	return MovementIntent{
		Kind:       movementPatrol,
		Objective:  coralUSRaiderHoldCoord,
		ReplanTurn: snapshot.Turn + 3,
		Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
			score := game.Distance(coord, coralUSRaiderHoldCoord) * 10
			if !night {
				for _, threat := range threats {
					if dist := game.Distance(coord, threat.coord); dist <= s.profile.OpposingStrikeRadius {
						score += (s.profile.OpposingStrikeRadius + 1 - dist) * 350
					}
				}
			}
			return score
		}),
	}
}

type coralUSTarget struct {
	id        string
	coord     string
	stale     int
	value     int
	isCarrier bool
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
		hasCarrier := false
		value := level * 40
		for _, kind := range capitals {
			switch kind {
			case "carrier":
				hasCarrier = true
				value += 320
			case "battleship":
				value += 140
			case "heavy_cruiser":
				value += 55
			}
		}
		if hasTransport {
			value += 240
			if game.Distance(coord, coralUSMoresbyCoord) <= 10 {
				value += 220
			}
		}
		if level >= 3 && !hasCarrier && !hasTransport && stale > 2 {
			return
		}
		score := value*10 - stale*25 - game.Distance(fleet.Coord, coord)*4
		if score > bestScore || (score == bestScore && id < best.id) {
			best = coralUSTarget{id: id, coord: coord, stale: stale, value: value, isCarrier: hasCarrier}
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

func bestCoralUSRaiderTarget(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup) (estimatedContact, bool) {
	best := estimatedContact{}
	bestScore := -1 << 30
	for _, contact := range snapshot.Contacts() {
		if contact.Coord == "" || contact.ContactLevel < 3 || contact.ContactStaleTurns > 2 || fleetHasCarrierContact(contact) {
			continue
		}
		distMoresby := game.Distance(contact.Coord, coralUSMoresbyCoord)
		if !fleetHasTransport(contact) && distMoresby > 10 {
			continue
		}
		// 避免白天/夜间拿 2 CA 1 CL 去硬撞 6S 4 重巡（如果带航母已在上面排除）；只抓运输队或已逼近 1611 的敌舰。
		if !fleetHasTransport(contact) && countCapitalKind(contact.ContactCapitals, "heavy_cruiser") >= 3 {
			continue
		}
		score := 400 - distMoresby*15 - game.Distance(fleet.Coord, contact.Coord)*6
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
	return coralCarrierThreats(snapshot, memory)
}

// coralUSLeaderAnchor 让副队航母（TF17）在领队（TF11）完好时读取领队当回合的新目的地，
// 同回合全速齐头并进至相邻 1 hex，避免双方互相按旧坐标牵制。
func (s *HeuristicStrategy) coralUSLeaderAnchor(snapshot *Snapshot, memory *Memory, fleetID string) string {
	if fleetID == "TF11" {
		return ""
	}
	for _, own := range snapshot.OwnFleets() {
		if own.FleetID != "TF11" {
			continue
		}
		carrier, _, withdrawing := fleetRole(own)
		if !carrier || withdrawing || coralUSCarrierCriticallyDamaged(own) {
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
	// 开局先朝珊瑚海中部偏西（2834 -> 2426）推进，保持在莫尔兹比 B-17 侦察与打击支援圈内。
	if snapshot.Turn < 20 {
		return "2834"
	}
	return coralUSMainPatrolWaypoints[(snapshot.Turn/14)%len(coralUSMainPatrolWaypoints)]
}

func coralUSCarrierCriticallyDamaged(fleet game.FleetGroup) bool {
	hasCV := false
	for index := range fleet.Members {
		member := &fleet.Members[index]
		if game.IsCarrier(member) {
			hasCV = true
			if member.Strength > 1 {
				return false
			}
		}
	}
	return hasCV
}

func coralUSCarrierHasAttackers(snapshot *Snapshot, fleetID string) bool {
	fleetByCarrier := carrierFleets(snapshot)
	for _, carrier := range snapshot.Aviation.Carriers {
		if !carrierAvailable(carrier) || fleetByCarrier[carrier.UnitID] != fleetID {
			continue
		}
		for _, aircraft := range carrier.Aircraft {
			if !aircraft.Damaged && (aircraft.Kind == "dive_bomber" || aircraft.Kind == "torpedo_bomber") {
				return true
			}
		}
	}
	return false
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
