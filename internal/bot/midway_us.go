package bot

import (
	"math"
	"sort"

	"generalquarters/internal/game"
)

const (
	midwayUSDefaultTF16Coord    = "1660"
	midwayUSDefaultTF17Coord    = "1960"
	midwayUSMinCarrierDeployGap = 3
	midwayUSPreserveAnchor      = "2474"
	midwayUSSafeStandoff        = 12
	midwayUSPreserveStandoff    = 14
	midwayUSFallbackEntry       = 125
	midwayUSPreserveTurn        = 180
)

var midwayUSMainPatrolWaypoints = []string{"1761", "3161", "2066", "2866"}

// midwayUSShouldEnter 决定美军待命特混舰队（TF16 + TF17）何时发动伏击进场：
//   - 开局部署与首日保持静默潜伏，不提前暴露位置，诱使南云按计划抵近中途岛放飞第一波空袭；
//   - 核心伏击触发：中途岛雷达（或侦察/目视）截获南云第一波攻击编队逼近中途岛 2458，或东岛机场已挨炸，
//     美军立即进场空降南云侧翼 6–7 hex，下一回合立刻起 CAP 并满编放飞 SBD 直接反击！
//   - 兜底触发：出现滩头物资、田中运输队逼近中途岛 <= 8 hex，或第 125 回合仍未等到空袭，立即进场接管战局。
func (s *HeuristicStrategy) midwayUSShouldEnter(snapshot *Snapshot, memory *Memory) bool {
	if snapshot.Phase == game.PhaseDeploy || !snapshot.Entry.Available {
		return false
	}
	if snapshot.EnemyShoreSupplies[midwayIslandCoord] > 0 {
		return true
	}
	for _, contact := range snapshot.Contacts() {
		if contact.Coord != "" && contact.ContactLevel >= 3 && fleetHasTransport(contact) && game.Distance(contact.Coord, midwayIslandCoord) <= 8 {
			return true
		}
	}
	if midwayUSMidwayRaidDetected(snapshot) {
		return true
	}
	if snapshot.Turn >= midwayUSFallbackEntry {
		return true
	}
	return false
}

// midwayUSMidwayRaidDetected 判断中途岛雷达/防空网是否截获了南云第一波空袭中途岛的攻击编队，或东岛已经遇袭受损。
func midwayUSMidwayRaidDetected(snapshot *Snapshot) bool {
	for _, air := range coralUSEnemyAirContacts(snapshot) {
		if !enemyAirIsLarge(air) || air.Returning {
			continue
		}
		if air.DetectedBy == "radar" || air.DetectedBy == "cap" {
			return true
		}
		if air.TargetCoord == midwayIslandCoord {
			return true
		}
		if air.Coord != "" && game.Distance(air.Coord, midwayIslandCoord) <= 6 {
			return true
		}
	}
	for _, af := range snapshot.Airfields {
		if af.ID == midwayEasternAirfieldID && af.MaxStrength > 0 && af.Strength < af.MaxStrength {
			return true
		}
	}
	return false
}

func midwayUSKnownMainCarrier(snapshot *Snapshot, memory *Memory) (estimatedContact, bool) {
	best := estimatedContact{}
	bestScore := -1 << 30
	consider := func(id, coord string, stale int, capitals []string) {
		if id == "" || coord == "" || stale > 4 {
			return
		}
		carriers := countCapitalKind(capitals, "carrier")
		if carriers == 0 {
			return
		}
		score := carriers*200 - stale*30 - game.Distance(coord, midwayIslandCoord)*3
		if score > bestScore || (score == bestScore && id < best.id) {
			best = estimatedContact{id: id, coord: coord, stale: stale, value: carriers * 200}
			bestScore = score
		}
	}
	seen := map[string]bool{}
	for _, contact := range snapshot.Contacts() {
		if contact.ContactLevel < 3 {
			continue
		}
		seen[contact.FleetID] = true
		consider(contact.FleetID, contact.Coord, contact.ContactStaleTurns, contact.ContactCapitals)
	}
	if memory != nil {
		for id, contact := range memory.Contacts {
			if seen[id] || contact.ContactLevel < 3 {
				continue
			}
			stale := maxInt(0, snapshot.Turn-contact.LastSeenTurn)
			consider(id, estimateContactCoord(contact, snapshot.Turn), stale, contact.ContactCapitals)
		}
	}
	// 2. 找不到 3 级航母接触时（例如雷达刚发现第一波、PBY 刚报出 2 级大型舰队），
	//    用最新的 2 级大型编队接触作为伏击锚点，避免退回 11 hex 外的默认出生格错失 Day 2 伏击窗口。
	if best.id == "" {
		considerLevel2 := func(id, coord string, stale int, size string) {
			if id == "" || coord == "" || stale > 3 || id == "TANAKA" {
				return
			}
			dist := game.Distance(coord, midwayIslandCoord)
			if dist > 16 {
				return
			}
			score := 100 - stale*25 - dist*3
			if size == "large" {
				score += 120
			}
			if score > bestScore || (score == bestScore && id < best.id) {
				best = estimatedContact{id: id, coord: coord, stale: stale, value: 100}
				bestScore = score
			}
		}
		for _, contact := range snapshot.Contacts() {
			if contact.ContactLevel == 2 {
				considerLevel2(contact.FleetID, contact.Coord, contact.ContactStaleTurns, contact.ContactSize)
			}
		}
		if memory != nil {
			for id, contact := range memory.Contacts {
				if seen[id] || contact.ContactLevel != 2 {
					continue
				}
				stale := maxInt(0, snapshot.Turn-contact.LastSeenTurn)
				considerLevel2(id, estimateContactCoord(contact, snapshot.Turn), stale, contact.ContactSize)
			}
		}
	}
	return best, best.id != ""
}

// planMidwayUSEntryDeployment 在战斗中进场部署时，按 1942 年美军分散编队原则在部署区（2458 周围 16 hex）内挑选最佳伏击格：
//   - TF16（企业+大黄蜂）落在距南云 6–7 hex、避开日军主侦察方向的侧翼真空格位；
//   - TF17（约克城）与 TF16 保持至少 3 hex 分散间距（独立防空、不能贴邻 1 hex 共享 CAP），同样压向侧翼真空形成双编队钳形伏击。
func (s *HeuristicStrategy) planMidwayUSEntryDeployment(snapshot *Snapshot, memory *Memory) []game.Order {
	fleets := snapshot.OwnFleets()
	sort.Slice(fleets, func(i, j int) bool { return fleets[i].FleetID < fleets[j].FleetID })
	target, hasTarget := midwayUSKnownMainCarrier(snapshot, memory)
	if !hasTarget {
		if inferred := midwayUSInferredNagumoCoord(snapshot); inferred != "" {
			target = estimatedContact{coord: inferred}
			hasTarget = true
		}
	}

	enemyCoords := []string{}
	for _, contact := range snapshot.Contacts() {
		if contact.Coord != "" && contact.ContactLevel >= 2 && contact.ContactStaleTurns <= 3 {
			enemyCoords = append(enemyCoords, contact.Coord)
		}
	}
	dirHeat, reconCoords := midwayUSNagumoReconCoverage(snapshot, memory, target.coord)

	// TF16 先移动后，TF16 原本所在格周围的格子将对 TF17 解锁，因此把两支同区航母编队的合法格并集作为 TF17 候选池（再严格过滤距 TF16 新位 >= 3 hex）。
	zonePoolSet := map[string]bool{}
	zonePool := []string{}
	for _, fleet := range fleets {
		for _, coord := range fleet.LegalMoves {
			if !zonePoolSet[coord] {
				zonePoolSet[coord] = true
				zonePool = append(zonePool, coord)
			}
		}
		if fleet.Coord != "" && !zonePoolSet[fleet.Coord] {
			zonePoolSet[fleet.Coord] = true
			zonePool = append(zonePool, fleet.Coord)
		}
	}
	sort.Strings(zonePool)

	orders := []game.Order{}
	placed := map[string]string{}
	for _, fleet := range fleets {
		if len(fleet.LegalMoves) == 0 {
			continue
		}
		bestCoord := ""
		if fleet.FleetID == "TF17" && placed["TF16"] != "" {
			bestCoord = pickMidwayUSTF17Coord(zonePool, placed["TF16"], target.coord, hasTarget, enemyCoords, dirHeat, reconCoords)
		} else {
			bestCoord = pickMidwayUSTF16Coord(fleet.LegalMoves, target.coord, hasTarget, enemyCoords, placed, dirHeat, reconCoords)
		}
		if bestCoord != "" {
			placed[fleet.FleetID] = bestCoord
			if bestCoord != fleet.Coord {
				orders = append(orders, game.Order{Type: "SET_MOVE", UnitID: fleet.ID, Coord: bestCoord})
			}
		}
	}
	return orders
}

// midwayUSNagumoReconCoverage 根据美军视野与记忆中截获的日军侦察机航迹，统计南云周边 6 个方向的侦察覆盖热度，
// 让 TF16/TF17 进场时自动避开日军主侦察扇区、精准压入南云侧翼侦察真空区。
func midwayUSNagumoReconCoverage(snapshot *Snapshot, memory *Memory, nagumoCoord string) (map[string]int, []string) {
	heat := map[string]int{}
	reconCoords := []string{}
	if nagumoCoord == "" {
		return heat, reconCoords
	}
	addDirHeat := func(dir string, weight int) {
		if dir == "" || weight <= 0 {
			return
		}
		heat[dir] += weight
		// 120° 宽扇区同时覆盖左右相邻 60° 翼侧，给予次级警戒热度
		for _, offset := range []int{1, 2} {
			adj := fanHeading(dir, offset)
			if adj != "" && adj != dir {
				heat[adj] += maxInt(1, weight/2)
			}
		}
	}

	targetRow, _, _ := game.ParseCoord(nagumoCoord)
	seenTask := map[string]bool{}
	considerRecon := func(taskID, coord, heading string, returning bool, age int) {
		if coord == "" || age < 0 || age > 16 {
			return
		}
		if game.Distance(nagumoCoord, coord) > 16 {
			return
		}
		if taskID != "" {
			seenTask[taskID] = true
		}
		if age <= 2 {
			reconCoords = append(reconCoords, coord)
		}
		weight := 4
		if age > 4 {
			weight = 2
		}
		scanDir := heading
		if returning {
			scanDir = coralUSOppositeHeading(heading)
		}
		if scanDir != "" {
			addDirHeat(scanDir, weight)
		}
		if relDir := midwayHexDirection(nagumoCoord, coord); relDir != "" && relDir != scanDir {
			addDirHeat(relDir, maxInt(1, weight-1))
		}
		// 侦察机实际活动在南云北半区或南半区时，给同侧半翼加压，引导美军优先压向彻底空白的对侧翼。
		if airRow, _, err := game.ParseCoord(coord); err == nil {
			if airRow < targetRow {
				heat["NE"] += 2
				heat["NW"] += 2
			} else if airRow > targetRow {
				heat["SE"] += 2
				heat["SW"] += 2
			}
		}
	}

	for _, air := range coralUSEnemyAirContacts(snapshot) {
		if enemyAirIsSmall(air) {
			considerRecon(air.TaskID, air.Coord, air.Heading, air.Returning, 0)
		}
	}
	if memory != nil {
		for id, sighting := range memory.EnemyRecons {
			if seenTask[id] {
				continue
			}
			considerRecon(id, sighting.Coord, sighting.Heading, sighting.Returning, snapshot.Turn-sighting.LastSeenTurn)
		}
	}
	// 南云飞往中途岛 2458 的攻击航线轴线天然暴露在日军攻击波搜索带内，给 2 点轴线热度，引导美军优先绕向垂直侧翼真空。
	if raidAxis := midwayHexDirection(nagumoCoord, midwayIslandCoord); raidAxis != "" {
		heat[raidAxis] += 2
	}
	return heat, reconCoords
}

// midwayHexDirection 用精确的 6 方位角（每 60° 一扇区）计算 from → to 的真实方向，
// 避免单步邻居距离平局把 NW/NE 误判成 W/E。
func midwayHexDirection(from, to string) string {
	fr, fc, errFrom := game.ParseCoord(from)
	tr, tc, errTo := game.ParseCoord(to)
	if errFrom != nil || errTo != nil || (fr == tr && fc == tc) {
		return ""
	}
	// odd-r 横排六边形坐标转笛卡尔平面（行向下为正、列向右为正）
	fx := float64(fc) + 0.5*float64(fr&1)
	fy := float64(fr) * 0.8660254
	tx := float64(tc) + 0.5*float64(tr&1)
	ty := float64(tr) * 0.8660254
	deg := math.Atan2(ty-fy, tx-fx) * 180 / math.Pi
	switch {
	case deg >= -30 && deg < 30:
		return "E"
	case deg >= 30 && deg < 90:
		return "SE"
	case deg >= 90 && deg < 150:
		return "SW"
	case deg >= 150 || deg < -150:
		return "W"
	case deg >= -150 && deg < -90:
		return "NW"
	default:
		return "NE"
	}
}

func midwayUSInferredNagumoCoord(snapshot *Snapshot) string {
	for _, air := range coralUSEnemyAirContacts(snapshot) {
		if !enemyAirIsLarge(air) || air.Coord == "" || air.Heading == "" {
			continue
		}
		dir := air.Heading
		if !air.Returning {
			dir = coralUSOppositeHeading(air.Heading)
		}
		if dir == "" {
			continue
		}
		coord := air.Coord
		for step := 0; step < 6; step++ {
			next := stepHeading(coord, dir)
			if next == "" {
				break
			}
			coord = next
		}
		return coord
	}
	return ""
}

func pickMidwayUSTF16Coord(legalMoves []string, targetCoord string, hasTarget bool, enemyCoords []string, placed map[string]string, dirHeat map[string]int, reconCoords []string) string {
	used := map[string]bool{}
	for _, coord := range placed {
		used[coord] = true
	}
	if !hasTarget {
		best, bestScore := "", int(^uint(0)>>1)
		for _, coord := range legalMoves {
			if used[coord] {
				continue
			}
			score := game.Distance(coord, midwayUSDefaultTF16Coord)
			if score < bestScore || (score == bestScore && coord < best) {
				best, bestScore = coord, score
			}
		}
		return best
	}
	targetRow, targetCol, _ := game.ParseCoord(targetCoord)
	best, bestScore := "", int(^uint(0)>>1)
	for _, coord := range legalMoves {
		if used[coord] {
			continue
		}
		row, col, err := game.ParseCoord(coord)
		if err != nil {
			continue
		}
		distTarget := game.Distance(coord, targetCoord)
		// 理想伏击距离 6 hex（进场锁 1 回合 + 整备 2 回合后，即便南云西撤 1–2 hex 仍稳在美军 SBD 8 hex 射程内立刻放飞！）
		score := absInt(distTarget-6) * 45
		if distTarget < 5 {
			score += (5 - distTarget) * 500
		}
		if distTarget > 7 {
			score += (distTarget - 7) * 110
		}
		// 压侧翼侦察真空：重罚落入日军侦察机扫描方向的格位，优先选择侦察盲区侧翼空降！
		if relDir := midwayHexDirection(targetCoord, coord); relDir != "" {
			score += dirHeat[relDir] * 140
		}
		for _, reconCoord := range reconCoords {
			if d := game.Distance(coord, reconCoord); d <= 4 {
				score += (5 - d) * 160
			}
		}
		// 优先落在南云东侧或正南北侧翼（退可向东海保全，不钻进南云西侧近藤/田中腹地断掉退路）
		if col < targetCol-1 {
			score += 120
		}
		if absInt(row-targetRow) < 3 {
			score += 35
		}
		if dMid := game.Distance(coord, midwayIslandCoord); dMid < 4 {
			score += (4 - dMid) * 40
		}
		for _, enemy := range enemyCoords {
			if d := game.Distance(coord, enemy); d < 5 {
				score += (5 - d) * 400
			}
		}
		if score < bestScore || (score == bestScore && coord < best) {
			best, bestScore = coord, score
		}
	}
	return best
}

func pickMidwayUSTF17Coord(legalMoves []string, leaderCoord, targetCoord string, hasTarget bool, enemyCoords []string, dirHeat map[string]int, reconCoords []string) string {
	best, bestScore := "", int(^uint(0)>>1)
	for _, coord := range legalMoves {
		gap := game.Distance(coord, leaderCoord)
		if gap < midwayUSMinCarrierDeployGap {
			continue
		}
		score := absInt(gap-midwayUSMinCarrierDeployGap) * 70
		if hasTarget {
			distTarget := game.Distance(coord, targetCoord)
			score += absInt(distTarget-6) * 25
			if distTarget < 5 {
				score += (5 - distTarget) * 500
			}
			if distTarget > 7 {
				score += (distTarget - 7) * 70
			}
			if relDir := midwayHexDirection(targetCoord, coord); relDir != "" {
				score += dirHeat[relDir] * 80
			}
			for _, reconCoord := range reconCoords {
				if d := game.Distance(coord, reconCoord); d <= 4 {
					score += (5 - d) * 120
				}
			}
		} else {
			score += game.Distance(coord, midwayUSDefaultTF17Coord) * 10
		}
		for _, enemy := range enemyCoords {
			if d := game.Distance(coord, enemy); d < 5 {
				score += (5 - d) * 400
			}
		}
		if score < bestScore || (score == bestScore && coord < best) {
			best, bestScore = coord, score
		}
	}
	return best
}

func (s *HeuristicStrategy) midwayUSThreatChanged(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, carrier bool, intent MovementIntent) bool {
	if !s.midwayUS() {
		return false
	}
	threats := coralUSCarrierThreats(snapshot, memory)
	if !carrier {
		if snapshot.EnemyShoreSupplies[midwayIslandCoord] > 0 && intent.Kind != movementNightIntercept {
			return true
		}
		if !nightOps(snapshot) && coralUSSurfaceUnderAirThreat(snapshot, fleet) && intent.Kind != movementWithdraw {
			return true
		}
		return false
	}
	preserve := midwayUSAdvantagePreserve(snapshot, memory) || midwayUSCarrierShouldPreserveSelf(snapshot, fleet) || (!nightOps(snapshot) && coralUSUnderBlindAirAttack(snapshot, fleet, threats))
	if preserve && intent.Kind != movementWithdraw {
		return true
	}
	if !preserve && intent.Kind == movementWithdraw {
		if snapshot.EnemyShoreSupplies[midwayIslandCoord] > 0 || midwayUSTransportThreatensIsland(snapshot, memory) {
			return true
		}
	}
	if intent.Kind == movementPatrol && (len(threats) > 0 || snapshot.EnemyShoreSupplies[midwayIslandCoord] > 0 || midwayUSTransportThreatensIsland(snapshot, memory)) {
		return true
	}
	if !nightOps(snapshot) && len(threats) > 0 {
		for _, threat := range threats {
			if game.Distance(fleet.Coord, threat.coord) <= midwayUSSafeStandoff && intent.Kind != movementWithdraw {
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

func (s *HeuristicStrategy) newMidwayUSMovementIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, fleetIndex int, carrier bool, previous MovementIntent) MovementIntent {
	if carrier {
		return s.newMidwayUSMainCarrierIntent(snapshot, memory, fleet, fleetIndex, previous)
	}
	return s.newMidwayUSEscortSurvivorIntent(snapshot, memory, fleet, previous)
}

func (s *HeuristicStrategy) newMidwayUSMainCarrierIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, fleetIndex int, previous MovementIntent) MovementIntent {
	radius := s.fleetStrikeRadius(snapshot, fleet.FleetID)
	if radius <= 0 {
		radius = 8
	}
	threats := coralUSCarrierThreats(snapshot, memory)
	contact := bestMidwayUSMainTarget(snapshot, memory, fleet)
	selfPreserve := midwayUSCarrierShouldPreserveSelf(snapshot, fleet)
	advantagePreserve := midwayUSAdvantagePreserve(snapshot, memory)

	// 1. 单队航母重创或攻击机打残：立刻东撤保全 24 VP 船体。
	if selfPreserve {
		safe := maxInt(s.profile.OpposingStrikeRadius+3, 13)
		return s.newCoralUSWithdrawIntent(snapshot, fleet, previous, threats, safe, midwayUSPreserveAnchor, "")
	}

	// 1.5 盲区受袭：白天看不到 8 hex 内可打 3 级敌航母却遭遇攻击波/侦察机贴脸，立刻东撤拉断接触。
	if !nightOps(snapshot) && coralUSUnderBlindAirAttack(snapshot, fleet, threats) {
		return s.newCoralUSWithdrawIntent(snapshot, fleet, previous, threats, midwayUSSafeStandoff, midwayUSPreserveAnchor, "")
	}

	// 2. 战略安全 + 大幅领先保全：南撤/东撤保全航母锁定胜局。
	if advantagePreserve {
		leaderDest := s.midwayUSLeaderAnchor(snapshot, memory, fleet.FleetID, true)
		return s.newCoralUSWithdrawIntent(snapshot, fleet, previous, threats, midwayUSPreserveStandoff, midwayUSPreserveAnchor, leaderDest)
	}

	// 3. 副队航母（TF17 约克城）遵循 1942 分散协同思路：与领队（TF16）保持 2–4 hex 独立编队协同，不再强行贴死 1 hex。
	leaderDest := s.midwayUSLeaderAnchor(snapshot, memory, fleet.FleetID, false)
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
				gap := game.Distance(coord, leaderDest)
				score := absInt(gap-3) * 35
				if gap < 2 {
					score += (2 - gap) * 180
				}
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

	healthyUSCarriers := midwayUSHealthyCarrierCount(snapshot)
	islandCrisis := snapshot.EnemyShoreSupplies[midwayIslandCoord] > 0 || midwayUSTransportThreatensIsland(snapshot, memory)

	if contact.id != "" {
		distance := game.Distance(fleet.Coord, contact.coord)
		if contact.isCarrier {
			enemyCarriers := contact.carrierCount
			if enemyCarriers <= 0 {
				enemyCarriers = 1
			}
			// 残存美军航母明显劣势（如 1 CV 对 >= 2 敌 CV）且中途岛无危机时避战游击，绝不硬送。
			if healthyUSCarriers == 1 && enemyCarriers >= 2 && !islandCrisis {
				if distance <= radius && !nightOps(snapshot) && carrierStrikeActive(snapshot, fleet.FleetID) && distance >= 5 {
					return MovementIntent{
						Kind:          movementManeuver,
						TargetFleetID: contact.id,
						Destination:   fleet.Coord,
						ReplanTurn:    snapshot.Turn + 1,
					}
				}
				return s.newCoralUSWithdrawIntent(snapshot, fleet, previous, threats, midwayUSSafeStandoff, midwayUSPreserveAnchor, "")
			}

			if nightOps(snapshot) {
				// 夜间打破南云 10 hex 风筝优势：保持 >= 6 hex 防金刚/近藤夜战，同时前压至 6–7 hex 争取拂晓先手齐射。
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

			// 白天已在 SBD 有效打击半径（<= 8 hex）内：稳住放飞并收完这波 29 SBD 齐射！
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

			// 白天 9–12 hex 风筝区：若兵力占优（如打沉 2 艘南云 CV 后 3v2、或抓瑞凤单轻母）或临近黄昏，坚决贴上去吃掉；
			// 面对完整 3–4 CV 南云主力绝不白天从 10–12 hex 硬冲白吃长程风筝，果断拉出 12+ hex 等入夜再摸近。
			duskWindow := snapshot.Clock != nil && snapshot.Clock.NightInTurns >= 0 && snapshot.Clock.NightInTurns <= 8
			favorableDayPursuit := healthyUSCarriers > enemyCarriers || duskWindow
			if !favorableDayPursuit && distance <= midwayUSSafeStandoff+2 {
				return s.newCoralUSWithdrawIntent(snapshot, fleet, previous, threats, midwayUSSafeStandoff, midwayUSPreserveAnchor, "")
			}
			if !favorableDayPursuit {
				waypoint := midwayUSPatrolWaypoint(snapshot)
				return MovementIntent{
					Kind:       movementPatrol,
					ReplanTurn: snapshot.Turn + 2,
					Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
						score := game.Distance(coord, waypoint) * 10
						for _, threat := range threats {
							if d := game.Distance(coord, threat.coord); d < midwayUSSafeStandoff {
								score += (midwayUSSafeStandoff - d) * 450
							}
						}
						return score
					}),
				}
			}

			desired := 7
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

		// 未提级到 3 级的不明接触：白天不盲冲进 10 hex 吃伏击。
		if !contact.confirmed {
			if !nightOps(snapshot) && distance <= midwayUSSafeStandoff+1 {
				return s.newCoralUSWithdrawIntent(snapshot, fleet, previous, threats, midwayUSSafeStandoff, midwayUSPatrolWaypoint(snapshot), "")
			}
			waypoint := midwayUSPatrolWaypoint(snapshot)
			return MovementIntent{
				Kind:       movementPatrol,
				ReplanTurn: snapshot.Turn + 2,
				Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
					score := game.Distance(coord, waypoint) * 10
					if !nightOps(snapshot) {
						for _, threat := range threats {
							if d := game.Distance(coord, threat.coord); d < midwayUSSafeStandoff {
								score += (midwayUSSafeStandoff - d) * 450
							}
						}
					} else if d := game.Distance(coord, contact.coord); d < 8 {
						score += (8 - d) * 500
					}
					return score
				}),
			}
		}

		// 确认的非航母目标（田中运输船队等软柿子）：避开完整南云 10 hex 保护伞，直扑 7 hex 吃掉！
		if !nightOps(snapshot) && !islandCrisis && coralUSCoordThreatenedByMajorCarrier(snapshot, memory, contact.coord, s.profile.OpposingStrikeRadius) {
			return s.newCoralUSWithdrawIntent(snapshot, fleet, previous, threats, midwayUSSafeStandoff, midwayUSPatrolWaypoint(snapshot), "")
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
				if !islandCrisis {
					for _, threat := range threats {
						if threat.id == contact.id {
							continue
						}
						if td := game.Distance(coord, threat.coord); td < midwayUSSafeStandoff {
							score += (midwayUSSafeStandoff - td) * 350
						}
					}
				}
				return score
			}),
		}
	}

	if snapshot.EnemyShoreSupplies[midwayIslandCoord] > 0 {
		desired := minInt(radius, 7)
		return MovementIntent{
			Kind:       movementSupport,
			Objective:  midwayIslandCoord,
			ReplanTurn: snapshot.Turn + 2,
			Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
				return absInt(game.Distance(coord, midwayIslandCoord)-desired) * 12
			}),
		}
	}

	waypoint := midwayUSPatrolWaypoint(snapshot)
	return MovementIntent{
		Kind:       movementPatrol,
		ReplanTurn: snapshot.Turn + 4,
		Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
			score := game.Distance(coord, waypoint) * 10
			if !nightOps(snapshot) {
				for _, threat := range threats {
					if d := game.Distance(coord, threat.coord); d < midwayUSSafeStandoff {
						score += (midwayUSSafeStandoff - d) * 450
					}
				}
			}
			return score
		}),
	}
}

func (s *HeuristicStrategy) newMidwayUSEscortSurvivorIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, previous MovementIntent) MovementIntent {
	threats := coralUSCarrierThreats(snapshot, memory)
	night := nightOps(snapshot)
	if snapshot.EnemyShoreSupplies[midwayIslandCoord] > 0 && (night || !coralUSSurfaceUnderAirThreat(snapshot, fleet)) {
		return MovementIntent{
			Kind:        movementNightIntercept,
			Objective:   midwayIslandCoord,
			Destination: midwayIslandCoord,
			ReplanTurn:  snapshot.Turn + 1,
		}
	}
	carrierCoord := nearestFriendlyCarrier(snapshot, fleet)
	if carrierCoord != "" {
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
		return MovementIntent{
			Kind:       movementEscort,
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
	return MovementIntent{
		Kind:       movementWithdraw,
		ReplanTurn: snapshot.Turn + 2,
		Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
			score := game.Distance(coord, midwayUSPreserveAnchor) * 6
			for _, threat := range threats {
				if dist := game.Distance(coord, threat.coord); dist <= midwayUSSafeStandoff {
					score += (midwayUSSafeStandoff - dist) * 450
				}
			}
			return score
		}),
	}
}

func (s *HeuristicStrategy) midwayUSLeaderAnchor(snapshot *Snapshot, memory *Memory, fleetID string, allowPreserve bool) string {
	if fleetID == "TF16" {
		return ""
	}
	for _, own := range snapshot.OwnFleets() {
		if own.FleetID != "TF16" {
			continue
		}
		carrier, _, withdrawing := fleetRole(own)
		if !carrier || withdrawing || (!allowPreserve && midwayUSCarrierShouldPreserveSelf(snapshot, own)) {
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

func midwayUSPatrolWaypoint(snapshot *Snapshot) string {
	return midwayUSMainPatrolWaypoints[(snapshot.Turn/14)%len(midwayUSMainPatrolWaypoints)]
}

func midwayUSCarrierShouldPreserveSelf(snapshot *Snapshot, fleet game.FleetGroup) bool {
	if coralUSCarrierCriticallyDamaged(fleet) {
		return true
	}
	return coralUSCarrierAttackerCount(snapshot, fleet.FleetID) <= 3
}

func midwayUSHealthyCarrierCount(snapshot *Snapshot) int {
	count := 0
	for _, own := range snapshot.OwnFleets() {
		carrier, _, withdrawing := fleetRole(own)
		if !carrier || withdrawing || midwayUSCarrierShouldPreserveSelf(snapshot, own) {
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

func midwayUSTransportThreatensIsland(snapshot *Snapshot, memory *Memory) bool {
	for _, contact := range snapshot.Contacts() {
		if contact.Coord == "" || contact.ContactLevel < 3 || contact.ContactStaleTurns > 2 || fleetHasCarrierContact(contact) {
			continue
		}
		if fleetHasTransport(contact) && game.Distance(contact.Coord, midwayIslandCoord) <= 12 {
			return true
		}
	}
	return false
}

func midwayUSAdvantagePreserve(snapshot *Snapshot, memory *Memory) bool {
	if snapshot.EnemyShoreSupplies[midwayIslandCoord] > 0 {
		return false
	}
	if midwayUSTransportThreatensIsland(snapshot, memory) {
		return false
	}
	if snapshot.Scores == nil {
		return false
	}
	ownVP := snapshot.Scores[snapshot.Faction()]
	enemyVP := snapshot.Scores[game.OppositeFaction(snapshot.Faction())]
	if ownVP >= 55.0 && ownVP >= enemyVP+35.0 {
		return true
	}
	if snapshot.Turn >= midwayUSPreserveTurn && ownVP >= 35.0 && ownVP >= enemyVP+20.0 {
		return true
	}
	return false
}

func bestMidwayUSMainTarget(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup) coralUSTarget {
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
				value += 320
			case "battleship":
				value += 140
			case "heavy_cruiser":
				value += 55
			}
		}
		hasCarrier := carrierCount > 0
		if hasTransport {
			value += 360
			if game.Distance(coord, midwayIslandCoord) <= 10 {
				value += 400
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

func (s *HeuristicStrategy) midwayUSFleetTargetScore(snapshot *Snapshot, role string, fleet game.FleetGroup) int {
	score := 20 + fleet.ContactLevel*12 - fleet.ContactStaleTurns*12
	for _, capital := range fleet.ContactCapitals {
		score += s.profile.TargetValues[capital]
	}
	hasTransport := fleetHasTransport(fleet)
	hasCarrier := fleetHasCarrierContact(fleet)
	nearIsland := game.Distance(fleet.Coord, midwayIslandCoord) <= 10

	if role == "ground" {
		// 中途岛岸基航空队：优先敲掉逼近的田中运输船（断掉日军 40 VP 线），同时积极打击进入射程的南云航母消耗其精锐零战。
		if hasTransport {
			return 4000000 + score + maxInt(0, 18-game.Distance(fleet.Coord, midwayIslandCoord))*25
		}
		if hasCarrier {
			return 3200000 + score
		}
		if fleetHasCapitalContact(fleet, "battleship") {
			return 2200000 + score
		}
		return 1500000 + score
	}

	if hasTransport && nearIsland {
		return 3600000 + score
	}
	if hasCarrier {
		return 3300000 + score
	}
	if hasTransport {
		return 2600000 + score
	}
	if fleetHasCapitalContact(fleet, "battleship") {
		return 2000000 + score
	}
	return 1000000 + score
}

func (s *HeuristicStrategy) midwayUSMainHoldsAirfieldStrikes(snapshot *Snapshot) bool {
	return snapshot.EnemyShoreSupplies[midwayIslandCoord] <= 0
}

func (s *HeuristicStrategy) planMidwayUSRecon(snapshot *Snapshot, memory *Memory, used map[string]bool) []game.Order {
	night := !serviceOpen(snapshot)
	if night && !s.profile.NightSeaplaneRecon {
		return nil
	}
	active := marianasActiveReconHeadings(snapshot)
	orders := []game.Order{}

	// 1. 中途岛沙洲水上飞机基地 8 架 PBY（航程 40、半径 25 hex、昼夜皆可起飞）：
	//    2 组 3 机大编队持续覆盖 NW / SW（或 60° 窄扇区速提 1–2 级接触），全天候锁死西海面。
	if groundAirfieldAvailable(snapshot, midwayLagoonAirfieldID) {
		pbys := []game.AirUnit{}
		for _, aircraft := range snapshot.GroundAircraft {
			if aircraft.Faction != snapshot.Faction() || aircraft.CarrierID != midwayLagoonAirfieldID || aircraft.Kind != "recon" {
				continue
			}
			if used[aircraft.ID] || aircraft.TaskID != "" || aircraft.Damaged || aircraft.Maintenance > 0 || !assignableStatus(aircraft.Status) {
				continue
			}
			pbys = append(pbys, aircraft)
		}
		sort.Slice(pbys, func(i, j int) bool { return pbys[i].ID < pbys[j].ID })
		existing := active[midwayLagoonAirfieldID]
		source := marianasReconSource{id: midwayLagoonAirfieldID, coord: midwayLagoonCoord, ground: true}
		for len(existing) < 2 && len(pbys) > 0 {
			group := pickSameReconBatch(pbys, 3)
			if len(group) == 0 {
				break
			}
			heading, width := s.midwayUSReconSector(snapshot, memory, source, existing)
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
			pbys = filterUsedAircraft(pbys, used)
			existing = append(existing, heading)
			active[midwayLagoonAirfieldID] = existing
			memory.ReconOffset++
		}
	}

	if night {
		return orders
	}

	// 2. 东岛机场 B-17E（5 架，航程 37 侦察半径 24 hex）：抽 1 组 2 架辅助向 W/NW 补盲或提级，留 3 架专门炸田中/南云。
	easternReconCount := 0
	for _, task := range snapshot.GroundTasks {
		if task.Kind == "recon" && !task.Retired && task.CarrierID == midwayEasternAirfieldID {
			easternReconCount++
		}
	}
	if easternReconCount < 1 && groundAirfieldAvailable(snapshot, midwayEasternAirfieldID) {
		b17s := []game.AirUnit{}
		for _, aircraft := range snapshot.GroundAircraft {
			if aircraft.Faction != snapshot.Faction() || aircraft.CarrierID != midwayEasternAirfieldID || aircraft.Kind != "strategic_bomber" {
				continue
			}
			if used[aircraft.ID] || aircraft.TaskID != "" || aircraft.Damaged || aircraft.Maintenance > 0 || !assignableStatus(aircraft.Status) {
				continue
			}
			b17s = append(b17s, aircraft)
		}
		sort.Slice(b17s, func(i, j int) bool { return b17s[i].ID < b17s[j].ID })
		if len(b17s) >= 2 {
			existing := active[midwayEasternAirfieldID]
			source := marianasReconSource{id: midwayEasternAirfieldID, coord: midwayIslandCoord, ground: true}
			group := pickSameReconBatch(b17s, 2)
			if len(group) > 0 {
				heading, width := s.midwayUSReconSector(snapshot, memory, source, existing)
				if heading != "" && !stringInSlice(heading, existing) {
					ids := groundIDs(group)
					orders = append(orders,
						game.Order{Type: "LAUNCH_RECON", AircraftIDs: ids, Heading: heading, SectorWidth: width},
						game.Order{Type: "SET_AIR_CYCLE", AircraftIDs: ids, Cycle: true},
					)
					for _, id := range ids {
						used[id] = true
					}
					active[midwayEasternAirfieldID] = append(existing, heading)
					memory.ReconOffset++
				}
			}
		}
	}

	// 3. 进场后的 TF16 / TF17 航母侦察：
	//    若 8 hex 内已有新鲜 3 级敌航母，保留全部 29 架 SBD 齐射；否则每队只抽 1 组 1–2 架 SBD 防盲区，
	//    并将重巡 7 架 SOC 通过 TaskID 附着到本舰队 SBD 侦察组白嫖近距骰子。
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
		for activeSBDRecon[fleet.FleetID] < desiredGroups && len(existing) < 2 && len(candidates) >= 6 {
			source := marianasReconSource{id: fleet.FleetID, coord: fleet.Coord}
			heading, width := s.midwayUSReconSector(snapshot, memory, source, existing)
			if heading == "" || stringInSlice(heading, existing) {
				break
			}
			batch := []game.AirUnit{candidates[len(candidates)-1]}
			candidates = candidates[:len(candidates)-1]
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

	// 重巡 SOC 加入本舰队已有侦察组
	sources := coralReconSources(snapshot, used, false)
	for _, source := range sources {
		if source.ground {
			continue
		}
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
		existing := active[source.id]
		for len(existing) < 2 && len(source.aircraft) > 0 {
			group := pickSameReconBatch(source.aircraft, 2)
			if len(group) == 0 {
				break
			}
			ids := carrierIDs(group)
			heading, width := s.midwayUSReconSector(snapshot, memory, source, existing)
			if heading == "" || stringInSlice(heading, existing) {
				break
			}
			orders = append(orders,
				game.Order{Type: "LAUNCH_RECON", AircraftIDs: ids, Heading: heading, SectorWidth: width},
				game.Order{Type: "SET_AIR_CYCLE", AircraftIDs: ids, Cycle: true},
			)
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

func (s *HeuristicStrategy) midwayUSReconSector(snapshot *Snapshot, memory *Memory, source marianasReconSource, existing []string) (string, int) {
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
		score := contact.ContactStaleTurns*10 - game.Distance(source.coord, contact.Coord)
		if needsUpgrade {
			score += 240 + contact.ContactLevel*20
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
			needsUpgrade := contact.ContactLevel < 3 && stale >= 0 && stale <= 8
			needsRefresh := stale >= 2 && stale <= 12
			if !needsUpgrade && !needsRefresh {
				continue
			}
			coord := estimateContactCoord(contact, snapshot.Turn)
			score := stale*10 + contact.ContactLevel*4 - game.Distance(source.coord, coord)
			if needsUpgrade {
				score += 210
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

	if !source.ground {
		if inferred := coralUSInferredAirThreatHeading(snapshot, source.coord); inferred != "" && !stringInSlice(inferred, existing) {
			return inferred, 60
		}
	}

	if source.ground && source.id == midwayLagoonAirfieldID {
		for _, heading := range []string{"NW", "SW", "W"} {
			if !stringInSlice(heading, existing) {
				return heading, 120
			}
		}
	}
	if source.ground && source.id == midwayEasternAirfieldID {
		for _, heading := range []string{"W", "NW", "SW"} {
			if !stringInSlice(heading, existing) {
				return heading, 120
			}
		}
	}
	for _, heading := range []string{"W", "NW", "SW"} {
		if !stringInSlice(heading, existing) {
			return heading, 120
		}
	}
	return "", 120
}
