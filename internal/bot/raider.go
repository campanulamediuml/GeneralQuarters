package bot

import (
	"generalquarters/internal/game"
)

// 日军雷击队的夜间玩法：巡洋舰和驱逐舰不带战列舰、航母、运输船，先手拿"雷击队+2"。
// 开进敌舰所在的 hex 时点数压过对方就齐射一轮鱼雷；突袭没有冷却，所以打完一轮就退到
// 相邻一格，等移动冷却结束再冲进来重新判定。鱼雷每艘只有几次库存，打光以后回到水面
// 部队原有的突滩打法。

const (
	// torpedoRunRadius 是雷击队愿意为一支看得见的敌舰队赶路的距离（hex）。
	torpedoRunRadius = 6
	// torpedoRunOddsCap 是敌军作战舰数量相对雷击队舰数的上限倍数，超过就是送死。
	torpedoRunOddsCap = 2
	// torpedoRunSafeDistance 是白天归队途中躲开美军主力航母的距离。
	torpedoRunSafeDistance = 9
	// torpedoRunSplitHour 是开始拆出雷击队的钟点：水面主队从这时起转入夜间突入。
	torpedoRunSplitHour = 16
	// torpedoRunStandoff 是雷击队与敌战列舰大队保持的距离：巡洋舰和驱逐舰的炮压不住战列舰，
	// 被战列舰大队贴上就只有被一轮打垮。
	torpedoRunStandoff = 2
	// torpedoRunPursuitStale 是已经锁定目标后允许的情报过期回合数：运输队停靠卸货时几回合才挪一格，
	// 岸基雷达只要有一回合没搜到，严格按"上一回合刚看到"就会让雷击队走到半路放弃。
	torpedoRunPursuitStale = 4
)

// torpedoSquadronShip 判断一艘船能不能编进雷击队。
func torpedoSquadronShip(unit game.Unit) bool {
	switch unit.Type {
	case "CA", "CL", "DD":
		return true
	}
	return false
}

// torpedoSquadronFleet 判断一支舰队算不算雷击队（规则书先手表：不含 TRS、BB、BC、CV、CVL、CVE）。
func torpedoSquadronFleet(fleet game.FleetGroup) bool {
	if len(fleet.Members) == 0 {
		return false
	}
	for _, member := range fleet.Members {
		switch member.Type {
		case "TRS", "BB", "BC", "CV", "CVL", "CVE":
			return false
		}
		if fleetHasTransport(game.FleetGroup{Members: []game.Unit{member}}) {
			return false
		}
	}
	return true
}

// torpedoSquadronHasTorpedoes 判断舰队里是否还有能发射鱼雷的舰船。
func torpedoSquadronHasTorpedoes(fleet game.FleetGroup) bool {
	for _, member := range fleet.Members {
		if member.Card.TorpedoSalvos > 0 && (member.Damage == nil || !member.Damage.TorpedoDisabled) {
			return true
		}
	}
	return false
}

// torpedoSquadronWindow 判断是否到了拆出雷击队的时候：入夜，或已到水面主队开始突入的钟点。
func torpedoSquadronWindow(snapshot *Snapshot) bool {
	if nightOps(snapshot) {
		return true
	}
	current, ok := clockMinutes(snapshot.Clock.Time)
	return ok && current >= torpedoRunSplitHour*60
}

func nightOps(snapshot *Snapshot) bool {
	return snapshot.Clock == nil || snapshot.Clock.Night || snapshot.Clock.NightInTurns < 0
}

// planTorpedoSquadronSplit 把水面主队里的巡洋舰和驱逐舰拆成一支雷击队，留在同一格。
// 拆分不挂移动锁，两队照原计划行动；已经有一支雷击队、可拆的船不足或主队会被拆空时不拆。
// 第二个返回值是被拆的主队：拆分是立即生效的命令，当回合不再给它下航行命令，
// 免得命令落在正要分出去的那艘船上。
func (s *HeuristicStrategy) planTorpedoSquadronSplit(snapshot *Snapshot) ([]game.Order, string) {
	if !s.marianasJapan() || !torpedoSquadronWindow(snapshot) {
		return nil, ""
	}
	main := game.FleetGroup{}
	for _, fleet := range snapshot.OwnFleets() {
		if carrier, _, withdrawing := fleetRole(fleet); carrier || withdrawing {
			continue
		}
		if torpedoSquadronFleet(fleet) {
			return nil, ""
		}
		if s.assignment(fleet.FleetID).Role == "surface" && main.FleetID == "" {
			main = fleet
		}
	}
	if main.FleetID == "" {
		return nil, ""
	}
	ids := []string{}
	armed := false
	for _, member := range main.Members {
		if !torpedoSquadronShip(member) {
			continue
		}
		ids = append(ids, member.ID)
		armed = armed || member.Card.TorpedoSalvos > 0
	}
	if !armed || len(ids) < 2 || len(ids) >= len(main.Members) {
		return nil, ""
	}
	return []game.Order{{Type: "SPLIT_FLEET", UnitID: main.ID, SplitIDs: ids}}, main.FleetID
}

// newTorpedoSquadronIntent 是雷击队每回合的机动：夜里找值得打的敌舰队进退刷突袭，
// 没有目标或鱼雷打光时走水面部队原有的夜间打法，天亮前赶不到目标就撤离，白天归队。
func (s *HeuristicStrategy) newTorpedoSquadronIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, fleetIndex int, previous MovementIntent) MovementIntent {
	if !nightOps(snapshot) {
		return s.newTorpedoSquadronDayIntent(snapshot, memory, fleet, previous)
	}
	target, hasTarget := s.torpedoRunTarget(snapshot, memory, fleet, previous)
	if remaining, ok := turnsUntilDawn(snapshot); ok && remaining <= 6 && !torpedoRunBeatsDawn(fleet, target, hasTarget, remaining) {
		return s.newSurfaceWithdrawIntent(snapshot, memory, fleet, previous, movementDawnWithdraw)
	}
	// 战列舰大队贴到跟前就先拉开距离；只有已经和目标同格、正要退出来重整时才照常退出。
	if battleshipFleetNear(snapshot, memory, fleet.Coord, torpedoRunStandoff) && !(hasTarget && fleet.Coord == target.Coord) {
		return s.newTorpedoSquadronEvasion(snapshot, memory, fleet, previous)
	}
	if hasTarget {
		if intent, ok := s.newTorpedoRunLeg(snapshot, fleet, target); ok {
			return intent
		}
	}
	raidTarget := s.marianasSurfaceTarget(snapshot, fleet, previous, true)
	if raidTarget != "" {
		return s.newSurfaceRaidIntent(snapshot, fleet, fleetIndex, previous, raidTarget)
	}
	return s.newSurfaceWithdrawIntent(snapshot, memory, fleet, previous, movementNightWithdraw)
}

// newTorpedoSquadronDayIntent 白天雷击队回到水面主队身边：没有主力航母的空中掩护，
// 单独乱跑的巡洋舰和驱逐舰只会被舰载机送掉。
func (s *HeuristicStrategy) newTorpedoSquadronDayIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, previous MovementIntent) MovementIntent {
	main := s.torpedoSquadronMainBody(snapshot, fleet)
	if main.FleetID == "" {
		return s.newSurfaceWithdrawIntent(snapshot, memory, fleet, previous, movementDayWithdraw)
	}
	safe := s.profile.OpposingStrikeRadius + 2
	if safe <= torpedoRunSafeDistance {
		safe = torpedoRunSafeDistance
	}
	return MovementIntent{Kind: movementEscort, Objective: main.Coord, ReplanTurn: snapshot.Turn + 2,
		Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
			score := game.Distance(coord, main.Coord) * 8
			for _, contact := range snapshot.Contacts() {
				if contact.ContactLevel < 3 || contact.ContactStaleTurns > 1 || !fleetHasCarrierContact(contact) {
					continue
				}
				if distance := game.Distance(coord, contact.Coord); distance < safe {
					score += (safe - distance) * 600
				}
			}
			return score
		})}
}

// torpedoSquadronMainBody 返回雷击队所属的水面主队（战役分工里标记为 surface 的那支）。
func (s *HeuristicStrategy) torpedoSquadronMainBody(snapshot *Snapshot, fleet game.FleetGroup) game.FleetGroup {
	for _, other := range snapshot.OwnFleets() {
		if other.FleetID != fleet.FleetID && s.assignment(other.FleetID).Role == "surface" {
			return other
		}
	}
	return game.FleetGroup{}
}

// torpedoSquadronAnchor 是雷击队撤离和归队时的去向：水面主队在哪就往哪去；主队打光了就回
// 战役分工里给水面部队的待机海域。
func (s *HeuristicStrategy) torpedoSquadronAnchor(snapshot *Snapshot, fleet game.FleetGroup) string {
	if main := s.torpedoSquadronMainBody(snapshot, fleet); main.Coord != "" {
		return main.Coord
	}
	for _, assignment := range s.profile.FleetAssignments {
		if assignment.Role == "surface" && assignment.Area != "" {
			return assignment.Area
		}
	}
	return mapCenter(snapshot.Map)
}

// torpedoRunTarget 挑选今夜值得进退突袭的敌舰队：情报 2 级以上、在赶路范围内，
// 不含战列舰，作战舰不超过自己的两倍，航速上也不比自己快到能压住阵位。
// 运输队最优先（既是登陆目标又跑不掉），其次是航母编队，其余取最近的。
func (s *HeuristicStrategy) torpedoRunTarget(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, previous MovementIntent) (game.FleetGroup, bool) {
	if !torpedoSquadronHasTorpedoes(fleet) {
		return game.FleetGroup{}, false
	}
	best := game.FleetGroup{}
	bestScore := 0
	for _, contact := range snapshot.Contacts() {
		// 情报 2 级只知道"那里有一支敌舰队、大概多大"，已经够发起突击：2 级的位置带 1 格误差，
		// 但冲到目视距离后坐标就会落到真实位置，届时按真实舰种重新判断。
		if contact.ContactLevel < 2 || contact.Coord == "" {
			continue
		}
		// 刚锁定时只认新鲜情报；已经在追这支舰队时，位置旧几回合也继续追。
		staleLimit := 1
		if previous.Kind == movementTorpedoRun && previous.TargetFleetID == contact.FleetID {
			staleLimit = torpedoRunPursuitStale
		}
		if contact.ContactStaleTurns > staleLimit {
			continue
		}
		distance := game.Distance(fleet.Coord, contact.Coord)
		if distance > torpedoRunRadius || torpedoRunOutmatched(fleet, contact) {
			continue
		}
		// 目标所在的格里还停着战列舰大队时，冲进去等于同时和它开战。
		if battleshipFleetNear(snapshot, memory, contact.Coord, 0) {
			continue
		}
		score := -distance
		if fleetHasTransport(contact) {
			score += 40
		} else if fleetHasCarrierContact(contact) {
			score += 20
		}
		if best.FleetID == "" || score > bestScore || score == bestScore && contact.FleetID < best.FleetID {
			best, bestScore = contact, score
		}
	}
	return best, best.FleetID != ""
}

// torpedoRunBeatsDawn 判断天亮前还来不来得及冲进目标格打完这一轮鱼雷：来得及就照常突击，
// 赶不上才提前撤离。雷击队每两回合才挪一格，固定提前量会让它在离目标一两格的地方掉头。
func torpedoRunBeatsDawn(fleet game.FleetGroup, target game.FleetGroup, hasTarget bool, remaining int) bool {
	if !hasTarget {
		return false
	}
	return fleetTravelTurns(fleet, game.Distance(fleet.Coord, target.Coord))+1 <= remaining
}

// torpedoRunOutmatched 判断这支敌舰队是不是雷击队啃不动的：带战列舰的不打
// （重巡的炮压不住战列舰，对方一轮就能把雷击队打垮）；作战舰太多、或者对方比自己快
// 到能压住阵位（情报 4 级才看得到航速）的也不打。
func torpedoRunOutmatched(fleet game.FleetGroup, contact game.FleetGroup) bool {
	raider := 0
	for _, member := range fleet.Members {
		if !member.Withdrawing {
			raider++
		}
	}
	enemy := 0
	if contactHasBattleship(contact) {
		return true
	}
	for _, member := range contact.Members {
		if !member.Withdrawing && (member.Type == "CA" || member.Type == "CL" || member.Type == "DD") {
			enemy++
		}
	}
	if enemy > raider*torpedoRunOddsCap {
		return true
	}
	if contact.ContactLevel >= 4 && fleet.MoveKnots > 0 {
		return contact.MoveKnots-fleet.MoveKnots >= 5
	}
	return false
}

// knownBattleshipFleet 判断一支敌舰队是不是战列舰大队。情报不到 3 级时当前快照里没有舰种，
// 但只要之前升到过 3 级，接触记忆里就留着主力舰类别。
func knownBattleshipFleet(memory *Memory, contact game.FleetGroup) bool {
	if contactHasBattleship(contact) {
		return true
	}
	if memory == nil {
		return false
	}
	for _, kind := range memory.Contacts[contact.FleetID].ContactCapitals {
		if kind == "battleship" {
			return true
		}
	}
	return false
}

// contactHasBattleship 判断这支敌舰队里有没有还能作战的战列舰或战列巡洋舰。
func contactHasBattleship(contact game.FleetGroup) bool {
	for _, kind := range contact.ContactCapitals {
		if kind == "battleship" {
			return true
		}
	}
	for _, member := range contact.Members {
		if !member.Withdrawing && (member.Type == "BB" || member.Type == "BC") {
			return true
		}
	}
	return false
}

// battleshipFleetNear 判断 coord 的 radius 格内有没有情报 2 级以上、没过期、已知是战列舰大队的敌舰队。
func battleshipFleetNear(snapshot *Snapshot, memory *Memory, coord string, radius int) bool {
	for _, contact := range snapshot.Contacts() {
		if contact.ContactLevel < 2 || contact.ContactStaleTurns > 1 || contact.Coord == "" || !knownBattleshipFleet(memory, contact) {
			continue
		}
		if game.Distance(coord, contact.Coord) <= radius {
			return true
		}
	}
	return false
}

// newTorpedoSquadronEvasion 被战列舰大队贴住时的脱离：离它越远越好，顺带躲开已知的主力航母，
// 不至于一路跑回出生点。
func (s *HeuristicStrategy) newTorpedoSquadronEvasion(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, previous MovementIntent) MovementIntent {
	carrier, _ := nearestKnownMainCarrierCoord(snapshot, memory, fleet.Coord)
	safe := s.profile.OpposingStrikeRadius + 2
	anchor := s.torpedoSquadronAnchor(snapshot, fleet)
	return MovementIntent{Kind: movementNightWithdraw, Objective: anchor, ReplanTurn: snapshot.Turn + 1,
		Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
			score := 0
			for _, contact := range snapshot.Contacts() {
				if contact.ContactLevel < 2 || contact.ContactStaleTurns > 1 || !knownBattleshipFleet(memory, contact) {
					continue
				}
				// 十几格外都在计分：被追的时候始终朝离战列舰大队最远的方向跑，
				// 不会因为出了短距离惩罚圈就被归队方向拉回去、在对方炮口边来回折返。
				if distance := game.Distance(coord, contact.Coord); distance <= torpedoRunStandoff+10 {
					score += (torpedoRunStandoff + 11 - distance) * 60
				}
			}
			if carrier != "" {
				if distance := game.Distance(coord, carrier); distance < safe {
					score += (safe - distance) * 60
				}
			}
			if anchor != "" {
				score += game.Distance(coord, anchor) * 2
			}
			return score
		})}
}

// newTorpedoRunLeg 给出进退循环里这一回合要去的那一格：在敌舰队所在格外就冲进去，
// 已经同格就退到相邻一格，等冷却结束再冲回来重新判突袭。
func (s *HeuristicStrategy) newTorpedoRunLeg(snapshot *Snapshot, fleet game.FleetGroup, target game.FleetGroup) (MovementIntent, bool) {
	intent := MovementIntent{Kind: movementTorpedoRun, TargetFleetID: target.FleetID, Objective: target.Coord, ReplanTurn: snapshot.Turn + 1}
	if fleet.Coord == target.Coord {
		intent.Destination = s.torpedoRunRetreat(snapshot, fleet, target)
	} else if torpedoRunReachable(snapshot, fleet.Coord, target.Coord) {
		intent.Destination = target.Coord
	}
	if intent.Destination == "" {
		return MovementIntent{}, false
	}
	return intent, true
}

// torpedoRunReachable 判断雷击队走不走得到目标格：通用可达性把所有写了地形的格子都当成不可通行，
// 但引擎允许不含航母的舰队进入临水的岸上机场格，运输队恰恰就停在这种格里卸货。
func torpedoRunReachable(snapshot *Snapshot, from, to string) bool {
	distances := navigableDistances(snapshot, from, false)
	if _, ok := distances[to]; ok {
		return true
	}
	if !surfaceFleetCanEnter(snapshot, to) {
		return false
	}
	for _, neighbor := range game.Neighbors(to) {
		if _, ok := distances[neighbor]; ok {
			return true
		}
	}
	return false
}

// torpedoRunRetreat 挑退出交战用的相邻海格：不能有看得见的敌舰队，离其他敌舰队越远越好，
// 同分时偏向自己主队的方向。
func (s *HeuristicStrategy) torpedoRunRetreat(snapshot *Snapshot, fleet game.FleetGroup, target game.FleetGroup) string {
	anchor := s.torpedoSquadronAnchor(snapshot, fleet)
	best, bestScore := "", 0
	for _, coord := range game.Neighbors(fleet.Coord) {
		if !botCoordPassable(snapshot, coord, false) && !surfaceFleetCanEnter(snapshot, coord) {
			continue
		}
		blocked := false
		score := 0
		for _, enemy := range snapshot.Contacts() {
			if enemy.ContactLevel < 3 || enemy.ContactStaleTurns > 1 || enemy.Coord == "" {
				continue
			}
			distance := game.Distance(coord, enemy.Coord)
			if distance == 0 {
				blocked = true
			}
			if enemy.FleetID != target.FleetID && distance <= 3 {
				score += (4 - distance) * 20
			}
		}
		if blocked {
			continue
		}
		if anchor != "" {
			score += game.Distance(coord, anchor)
		}
		if best == "" || score < bestScore || score == bestScore && coord < best {
			best, bestScore = coord, score
		}
	}
	return best
}
