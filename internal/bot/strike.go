package bot

import (
	"sort"

	"generalquarters/internal/game"
)

type strikeTarget struct {
	fleet           game.FleetGroup
	airfield        game.Airfield
	score           int
	supplyClearance bool
}

func (t strikeTarget) coord() string {
	if t.fleet.FleetID != "" {
		return t.fleet.Coord
	}
	return t.airfield.Coord
}

func (t strikeTarget) fleetID() string { return t.fleet.FleetID }

func (t strikeTarget) kind() game.StrikeTarget {
	if t.airfield.ID != "" {
		return game.StrikeTargetAir
	}
	return game.StrikeTargetShip
}

func (s *HeuristicStrategy) planStrikes(snapshot *Snapshot, used map[string]bool) []game.Order {
	return s.planStrikesWithMemory(snapshot, used, nil)
}

func (s *HeuristicStrategy) planStrikesWithMemory(snapshot *Snapshot, used map[string]bool, memory *Memory) []game.Order {
	if !serviceOpen(snapshot) {
		return nil
	}
	orders := s.planAirborneRetargets(snapshot)
	orders = append(orders, s.planCarrierStrikes(snapshot, used, memory)...)
	orders = append(orders, s.planGroundStrikes(snapshot, used)...)
	return orders
}

func (s *HeuristicStrategy) selectStrikeTarget(snapshot *Snapshot) (strikeTarget, bool) {
	return s.selectStrikeTargetFrom(snapshot, "", nil)
}

func (s *HeuristicStrategy) selectStrikeTargetFrom(snapshot *Snapshot, origin string, aircraft []game.AirUnit) (strikeTarget, bool) {
	return s.selectStrikeTargetForRole(snapshot, origin, aircraft, "")
}

func (s *HeuristicStrategy) selectStrikeTargetForRole(snapshot *Snapshot, origin string, aircraft []game.AirUnit, role string) (strikeTarget, bool) {
	return s.selectStrikeTargetFiltered(snapshot, origin, aircraft, role, false)
}

func (s *HeuristicStrategy) selectStrikeTargetFiltered(snapshot *Snapshot, origin string, aircraft []game.AirUnit, role string, fleetsOnly bool) (strikeTarget, bool) {
	if s.marianasHistoricalJapanSnapshot(snapshot) {
		return s.selectMarianasHistoricalJapanStrikeTarget(snapshot, origin, aircraft, role, fleetsOnly)
	}
	best := strikeTarget{}
	consider := func(candidate strikeTarget, coord string) {
		if coord == "" {
			return
		}
		if origin != "" {
			distance := game.Distance(origin, coord)
			if !nightAllows(snapshot, distance) || !s.anyStrikeAircraftInRange(aircraft, distance, candidate.kind()) {
				return
			}
			candidate.score -= distance * 2
		}
		if best.coord() == "" || candidate.score > best.score || (candidate.score == best.score && candidate.coord() < best.coord()) {
			best = candidate
		}
	}
	for _, fleet := range snapshot.Contacts() {
		if closeSupportRole(role) && game.Distance(origin, fleet.Coord) > 6 {
			continue
		}
		if fleet.Coord == "" || fleet.ContactLevel < 1 || fleet.ContactStaleTurns > 4 || (fleet.ContactLevel == 1 && fleet.ContactStaleTurns > 1) {
			continue
		}
		// 对称海域日军：2 级接触（位置误差不超过 1 格）就值得打，不等升到 3 级。
		minLevel := 3
		if s.symmetricJapan() {
			minLevel = 2
		}
		if s.usesCampaignDoctrine() && (fleet.ContactLevel < minLevel || fleet.ContactStaleTurns > 1) {
			continue
		}
		score := 20 + fleet.ContactLevel*12 - fleet.ContactStaleTurns*12
		for _, capital := range fleet.ContactCapitals {
			score += s.profile.TargetValues[capital]
		}
		if fleetHasTransport(fleet) {
			score += 80
		}
		if s.marianasCampaign() {
			score = s.marianasFleetTargetScore(snapshot, role, fleet)
		} else if s.coralJapan() {
			score = s.coralFleetTargetScoreForRole(snapshot, origin, role, fleet)
		} else if s.coralUS() {
			score = s.coralUSFleetTargetScore(snapshot, role, fleet)
		} else if s.midwayJapan() {
			score = s.midwayJapanFleetTargetScore(origin, role, fleet)
		} else if s.midwayUS() {
			score = s.midwayUSFleetTargetScore(snapshot, role, fleet)
		} else if s.santaCruzUS() {
			score = s.santaCruzUSFleetTargetScore(snapshot, origin, role, fleet)
		} else if s.santaCruzJapan() {
			score = s.santaCruzJapanFleetTargetScore(snapshot, origin, role, fleet)
		} else if s.symmetricJapan() || s.symmetricUS() {
			score = symmetricJapanContactValue(fleet)
			if s.symmetricJapan() && symmetricJapanConfirmedCarrier(strikeTarget{fleet: fleet}) {
				// 确认了的美军航母比投送点物资更急：物资随时能打，航母会跑。
				score += 2000000
			}
		}
		if fleet.ContactSize == "large" {
			score += 15
		}
		if fleet.ContactConfirmed || fleet.ContactLevel >= 4 {
			score += 10
		}
		consider(strikeTarget{fleet: fleet, score: score}, fleet.Coord)
	}
	if fleetsOnly {
		return best, best.coord() != ""
	}
	if s.symmetricJapan() || s.symmetricUS() {
		for _, airfield := range snapshot.Airfields {
			supplies := snapshot.EnemyBaseSupplies[airfield.Coord]
			if airfield.Faction == snapshot.Faction() || supplies <= 0 {
				continue
			}
			consider(strikeTarget{airfield: airfield, score: 4000000 + supplies*10000, supplyClearance: true}, airfield.Coord)
		}
	}
	if s.marianasCampaign() || s.coralUS() || s.midwayUS() || (s.symmetricJapan() || s.symmetricUS()) {
		for _, airfield := range snapshot.Airfields {
			if airfield.Faction != snapshot.Faction() || snapshot.EnemyShoreSupplies[airfield.Coord] <= 0 {
				continue
			}
			score := 10000 + snapshot.EnemyShoreSupplies[airfield.Coord]*10
			if s.marianasJapan() || s.coralUS() || s.midwayUS() || (s.symmetricJapan() || s.symmetricUS()) {
				score += 4000000
			}
			for _, objective := range snapshot.Objectives {
				if objective.Coord != airfield.Coord || objective.Kind != game.ObjectiveSupplies {
					continue
				}
				if snapshot.EnemyShoreSupplies[airfield.Coord] >= objective.Value {
					score += 2000
				}
				if eta := snapshot.objectiveETAs[objective.ID]; eta > 0 {
					score += maxInt(0, 120-(eta-snapshot.Turn)) * 10
				}
			}
			consider(strikeTarget{airfield: airfield, score: score, supplyClearance: true}, airfield.Coord)
		}
	}
	for _, airfield := range snapshot.Airfields {
		if airfield.Faction == snapshot.Faction() || airfield.Coord == "" || airfield.Type == game.AirfieldSeaplane {
			continue
		}
		if s.santaCruzUS() {
			if score, ok := santaCruzUSEnemyAirfieldTargetScore(snapshot, airfield, role); ok {
				consider(strikeTarget{airfield: airfield, score: score}, airfield.Coord)
			}
			continue
		}
		if s.santaCruzJapan() {
			if score, ok := santaCruzJapanEnemyAirfieldTargetScore(snapshot, airfield, role); ok {
				consider(strikeTarget{airfield: airfield, score: score}, airfield.Coord)
			}
			continue
		}
		if (s.coralUS() || s.midwayUS()) && role == "main" {
			continue
		}
		if s.midwayJapan() && role == "escort_carrier" {
			continue
		}
		if s.marianasCampaign() {
			if airfield.Strength < -5 {
				continue
			}
		} else if s.coralJapan() || s.midwayJapan() {
			if airfield.Strength <= -5 && (!s.coralJapan() || airfield.Coastal <= 0) {
				continue
			}
		} else if s.coralUS() || s.midwayUS() {
			if airfield.Strength <= -2 {
				continue
			}
		} else if (airfield.Runways <= 0 || airfield.Strength < 0) && snapshot.EnemyBaseSupplies[airfield.Coord] <= 0 && snapshot.EnemyShoreSupplies[airfield.Coord] <= 0 {
			continue
		}
		score := 45 + airfield.Runways*4 + snapshot.EnemyBaseSupplies[airfield.Coord]*10
		if s.marianasHistoricalUSSnapshot(snapshot) {
			score += s.marianasUSAirfieldStrikeBonus(snapshot, airfield, role)
		}
		switch airfield.Type {
		case game.AirfieldLarge:
			score += 30
		case game.AirfieldMedium:
			score += 20
		}
		if s.coralJapan() && airfield.Coord == coralMoresbyCoord {
			if role == "ground" {
				if airfield.Coastal > 0 {
					score += 3800000
				} else if airfield.Strength > -3 {
					score += 3500000
				} else {
					score += 500000
				}
			} else if airfield.Coastal > 0 && coralJapanLandingOperationActive(snapshot) {
				score += 2600000
			} else if airfield.Strength >= 0 {
				score += 2000000
			}
		} else if s.midwayJapan() && airfield.Coord == midwayIslandCoord {
			if airfield.Strength > -3 {
				score += 1800000
			} else {
				score += 400000
			}
		}
		consider(strikeTarget{airfield: airfield, score: score}, airfield.Coord)
	}
	return best, best.coord() != ""
}

func (s *HeuristicStrategy) marianasFleetTargetScore(snapshot *Snapshot, role string, fleet game.FleetGroup) int {
	score := 20 + fleet.ContactLevel*12 - fleet.ContactStaleTurns*12
	for _, capital := range fleet.ContactCapitals {
		score += s.profile.TargetValues[capital]
	}
	if fleetHasTransport(fleet) {
		score += 80
	}
	if s.marianasJapan() {
		priority := 1000000
		if fleetHasCarrierContact(fleet) {
			priority = 3000000
		} else if fleetHasCapitalContact(fleet, "battleship") {
			priority = 2000000
		}
		return priority + score
	}
	if s.marianasHistoricalUSSnapshot(snapshot) {
		return s.marianasHistoricalUSFleetTargetScore(snapshot, role, fleet)
	}
	if s.profile.Campaign == "marianas_us" && role == "main" {
		priority := 1000000
		switch {
		case fleetHasCapitalContact(fleet, "battleship") && battleshipThreatensLanding(snapshot, fleet.Coord):
			priority = 4000000
		case fleetHasCarrierContact(fleet):
			priority = 3000000
		case fleetHasCapitalContact(fleet, "battleship"):
			priority = 2000000
		}
		return priority + score
	}
	return score
}

func fleetHasCapitalContact(fleet game.FleetGroup, kind string) bool {
	for _, capital := range fleet.ContactCapitals {
		if capital == kind {
			return true
		}
	}
	return false
}

func battleshipThreatensLanding(snapshot *Snapshot, coord string) bool {
	for _, objective := range snapshot.Objectives {
		if objective.Kind == game.ObjectiveSupplies && objective.Faction == snapshot.Faction() && game.Distance(coord, objective.Coord) < 8 {
			return true
		}
	}
	return false
}

func closeSupportRole(role string) bool {
	return role == "landing_support" || role == "beach_support"
}

// marianasUSAirfieldStrikeBonus 历史马里亚纳美军压机场的优先级。主力航母只盯主目标岛。
// 护航航母/滩头支援航母负责给水面舰艇开路：投送窗口打开、还没清完的岛都算（主目标岛本身也在内），
// 战列线接下来要进驻的岛再提一档，剩下的按岸炮门数排——先把要炮击的岛的岸炮炸下去。
func (s *HeuristicStrategy) marianasUSAirfieldStrikeBonus(snapshot *Snapshot, airfield game.Airfield, role string) int {
	score := 0
	primary, hasPrimary := s.marianasUSPrimaryObjective(snapshot)
	if hasPrimary && airfield.Coord == primary.objective.Coord {
		score += 1000000
	}
	if !closeSupportRole(role) {
		return score
	}
	for _, state := range s.marianasUSObjectiveStates(snapshot) {
		if state.objective.Coord != airfield.Coord || state.completed || state.cleared {
			continue
		}
		if s.marianasUSFireSupportWindow(snapshot, state) {
			score += 1000000
		}
		score += state.coastal * 40
	}
	if battleline, ok := s.marianasUSFireSupportObjective(snapshot, "TF58.7"); ok && battleline.objective.Coord == airfield.Coord && !battleline.completed {
		score += 500000
	}
	return score
}

type carrierStrikeCandidate struct {
	fleet       game.FleetGroup
	aircraft    []game.AirUnit
	target      strikeTarget
	coordinated bool
}

type preparedCarrierStrike struct {
	candidate carrierStrikeCandidate
	task      *game.AirTask
	status    string
	ids       []string
	eta       int
}

func (s *HeuristicStrategy) planAirborneRetargets(snapshot *Snapshot) []game.Order {
	if s.profile.Campaign != "marianas_us" {
		return nil
	}
	radioUsed := map[string]bool{}
	for _, taskID := range snapshot.RadioUsed {
		radioUsed[taskID] = true
	}
	fleetCoords := map[string]string{}
	for _, fleet := range snapshot.OwnFleets() {
		fleetCoords[fleet.FleetID] = fleet.Coord
	}
	orders := []game.Order{}
	for _, task := range snapshot.Aviation.Tasks {
		if task.Kind != "attack" || task.Retired || task.AirborneCount == 0 || len(task.Aircraft) == 0 || radioUsed[task.ID] {
			continue
		}
		origin := task.CurrentCoord
		active := []game.AirUnit{}
		for _, aircraft := range task.Aircraft {
			if !aircraft.Returning {
				active = append(active, aircraft)
			}
		}
		if len(active) == 0 {
			continue
		}
		if origin == "" {
			origin = active[0].Coord
		}
		role := s.assignment(task.FleetID).Role
		currentID := airTaskTargetFleetID(&task)
		best := game.FleetGroup{}
		bestScore := 0
		for _, contact := range snapshot.Contacts() {
			if contact.Coord == "" || contact.ContactLevel < 3 || contact.ContactStaleTurns > 1 || contact.FleetID == currentID || closeSupportRole(role) && game.Distance(origin, contact.Coord) > 6 {
				continue
			}
			if snapshot.Scenario.ID == "_marianas_historical" && (contact.ContactLevel < 4 || contact.ContactStaleTurns != 0) {
				continue
			}
			home := fleetCoords[task.FleetID]
			if home == "" {
				home = active[0].OriginCoord
			}
			feasible := home != ""
			for _, aircraft := range active {
				need := game.Distance(origin, contact.Coord) + game.Distance(contact.Coord, home) + 2
				if aircraft.Range() < need {
					feasible = false
					break
				}
			}
			if !feasible {
				continue
			}
			score := s.marianasFleetTargetScore(snapshot, role, contact) - game.Distance(origin, contact.Coord)*2
			if best.FleetID == "" || score > bestScore || score == bestScore && contact.FleetID < best.FleetID {
				best, bestScore = contact, score
			}
		}
		if best.FleetID == "" {
			continue
		}
		if currentID != "" {
			currentScore := 0
			for _, current := range snapshot.Contacts() {
				if current.FleetID == currentID && current.ContactLevel >= 3 && current.ContactStaleTurns <= 1 {
					currentScore = s.marianasFleetTargetScore(snapshot, role, current) - game.Distance(origin, current.Coord)*2
				}
			}
			if bestScore <= currentScore {
				continue
			}
		}
		orders = append(orders, game.Order{Type: "RETARGET_AIR", TaskID: task.ID, Coord: best.Coord, TargetFleetID: best.FleetID})
	}
	return orders
}

func (s *HeuristicStrategy) planCarrierStrikes(snapshot *Snapshot, used map[string]bool, memory *Memory) []game.Order {
	orders := []game.Order{}
	fleetByCarrier := carrierFleets(snapshot)
	candidates := []carrierStrikeCandidate{}
	// 对称海域日军的航母队走“整队集结、一轮放出”，循环里只收进来，循环后一起处理。
	saturation := []game.FleetGroup{}
	for _, own := range snapshot.OwnFleets() {
		available := []game.AirUnit{}
		for _, carrier := range snapshot.Aviation.Carriers {
			if !carrierAvailable(carrier) || fleetByCarrier[carrier.UnitID] != own.FleetID {
				continue
			}
			for _, aircraft := range carrier.Aircraft {
				if used[aircraft.ID] || aircraft.TaskID != "" || aircraft.Damaged || aircraft.Maintenance > 0 || aircraft.Seaplane || !assignableStatus(aircraft.Status) || !carrierStrikeAircraft(aircraft.Kind) {
					continue
				}
				available = append(available, aircraft)
			}
		}
		role := s.assignment(own.FleetID).Role
		if s.santaCruzUS() && role == "ferry_carrier" {
			continue
		}
		// 强制撤离中的舰队不能再给甲板/机库里的算子派任务（引擎会拒），和其他战区的 bot 一样直接跳过。
		if _, _, withdrawing := fleetRole(own); withdrawing {
			continue
		}
		if s.symmetricJapan() && role == "main" {
			saturation = append(saturation, own)
			continue
		}
		hold := s.holdsAirfieldStrikes(snapshot, memory, own, role)
		task := unlaunchedStrikeTask(snapshot.Aviation.Tasks, own.FleetID)
		if len(available) == 0 || task != nil && !airTaskHasTarget(task) {
			retargeted := s.retargetWaitingCarrierStrike(snapshot, own, role, hold)
			orders = append(orders, retargeted...)
			if len(available) == 0 || len(retargeted) > 0 {
				continue
			}
		}
		target, ok := s.selectStrikeTargetFiltered(snapshot, own.Coord, available, role, hold)
		if s.santaCruzJapan() {
			if locked, lockedOK := s.santaCruzJapanLockedStrikeTarget(snapshot, memory, own, available, role); lockedOK {
				target, ok = locked, true
			}
		}
		if s.marianasHistoricalJapanSnapshot(snapshot) && role == "main" {
			if locked, lockedOK := marianasJapanOperationTarget(snapshot, memory); lockedOK && locked.fleetID() != "" && marianasJapanFreshContact(locked.fleet) {
				distance := game.Distance(own.Coord, locked.coord())
				if s.marianasJapanAnyStrikeAircraftInRange(snapshot, available, distance, locked) {
					target, ok = locked, true
				}
			}
		}
		if s.marianasHistoricalUSSnapshot(snapshot) && role == "main" {
			if locked, lockedOK := marianasUSOperationTarget(snapshot, memory); lockedOK && locked.fleetID() != "" && marianasJapanFreshContact(locked.fleet) {
				distance := game.Distance(own.Coord, locked.coord())
				if s.anyStrikeAircraftInRange(available, distance, locked.kind()) {
					target, ok = locked, true
				}
			}
		}
		coordinated := s.marianasJapan() && role == "main" || s.santaCruzJapan() && (role == "main" || role == "carrier_div2") || (s.symmetricJapan() || s.symmetricUS()) && role == "main" || s.marianasHistoricalJapanCoordinatedFleet(snapshot, memory, own, role, target) || s.marianasHistoricalUSSnapshot(snapshot) && role == "main"
		if !ok {
			stage := hold || s.marianasHistoricalJapanSnapshot(snapshot) && role == "main"
			if stage && task == nil {
				staged := s.stageCarrierStrike(snapshot, available)
				for _, order := range staged {
					for _, id := range order.AircraftIDs {
						used[id] = true
					}
				}
				orders = append(orders, staged...)
			}
			continue
		}
		distance := game.Distance(own.Coord, target.coord())
		inRange := s.anyStrikeAircraftInRange(available, distance, target.kind())
		if s.marianasHistoricalJapanSnapshot(snapshot) {
			inRange = s.marianasJapanAnyStrikeAircraftInRange(snapshot, available, distance, target)
		}
		if !inRange {
			continue
		}
		candidates = append(candidates, carrierStrikeCandidate{fleet: own, aircraft: available, target: target, coordinated: coordinated})
	}
	orders = append(orders, s.planSymmetricJapanSaturation(snapshot, used, memory, saturation)...)
	prepared := []preparedCarrierStrike{}
	for _, candidate := range candidates {
		if item, ok := s.prepareCarrierStrike(snapshot, candidate); ok {
			prepared = append(prepared, item)
		}
	}
	prepared = s.filterMarianasHistoricalJapanStrikeWaves(snapshot, memory, prepared)
	prepared = s.filterMarianasHistoricalUSStrikeWaves(snapshot, memory, prepared)
	plan := s.coordinatedArrivalPlan(snapshot, memory, prepared)
	for _, item := range prepared {
		candidate, target, task := item.candidate, item.candidate.target, item.task
		if plan != nil && candidate.coordinated && target.fleetID() == plan.TargetFleetID && target.coord() == plan.TargetCoord && item.eta < plan.ArriveTurn {
			continue
		}
		reserveReadyLaunches(snapshot, item.ids)
		for _, id := range item.ids {
			used[id] = true
		}
		if task != nil {
			if task.TargetCoord != target.coord() || airTaskTargetFleetID(task) != target.fleetID() {
				orders = append(orders, setStrikeTargetOrder(task.ID, target))
				existing := []string{}
				for _, aircraft := range task.Aircraft {
					existing = append(existing, aircraft.ID)
				}
				orders = append(orders, s.strikeLoadoutOrders(snapshot, existing, target)...)
			}
			orders = append(orders, s.strikeAssignmentOrders(snapshot, item.ids, item.status, game.Order{Type: "LAUNCH_STRIKE", AircraftIDs: item.ids, TaskID: task.ID}, target)...)
			continue
		}
		orders = append(orders, s.strikeAssignmentOrders(snapshot, item.ids, item.status, launchStrikeOrder(item.ids, target), target)...)
	}
	return orders
}

// carrierHoldMargin 是敌航母接触进入"打击半径加这个格数"以内时，美军主力航母不再把轰炸机
// 派去压机场的余量：舰队一回合最多走 6 格，这个距离内的接触一两回合内就会进入打击范围。
const carrierHoldMargin = 6

// holdsAirfieldStrikes 判断美军主力航母群此刻是否该把轰炸机留在手里：打击半径外 carrierHoldMargin
// 格以内出现了情报新鲜的敌航母接触，舰队一两回合内就能进入打击范围，这时把飞机派去压机场，
// 等航母进入范围时正好整队不在位。
func (s *HeuristicStrategy) holdsAirfieldStrikes(snapshot *Snapshot, memory *Memory, own game.FleetGroup, role string) bool {
	if s.coralJapan() && role == "main" {
		return s.coralMainHoldsAirfieldStrikes(snapshot, memory)
	}
	if s.coralUS() && role == "main" {
		return s.coralUSMainHoldsAirfieldStrikes(snapshot)
	}
	if s.midwayJapan() && role == "main" {
		return s.midwayJapanHoldsAirfieldStrikes(snapshot, memory)
	}
	if s.midwayUS() && role == "main" {
		return s.midwayUSMainHoldsAirfieldStrikes(snapshot)
	}
	if s.santaCruzUS() && role == "main" {
		return s.santaCruzUSMainHoldsAirfieldStrikes(snapshot)
	}
	if s.santaCruzJapan() && (role == "main" || role == "carrier_div2") {
		return s.santaCruzJapanMainHoldsAirfieldStrikes(snapshot, memory)
	}
	if s.profile.Campaign != "marianas_us" || role != "main" {
		return false
	}
	limit := s.fleetStrikeRadius(snapshot, own.FleetID) + carrierHoldMargin
	for _, fleet := range snapshot.Contacts() {
		if fleet.ContactLevel < 3 || fleet.ContactStaleTurns > 1 || !fleetHasCarrierContact(fleet) {
			continue
		}
		if game.Distance(own.Coord, fleet.Coord) <= limit {
			return true
		}
	}
	return false
}

// stageCarrierStrike 在没有可打的目标时把一批飞机编入"准备打击"：照常整备、挂对舰挂载，
// 整备完留在机库待命，选定目标后才提升放飞。
func (s *HeuristicStrategy) stageCarrierStrike(snapshot *Snapshot, available []game.AirUnit) []game.Order {
	if s.coralUS() || s.midwayUS() || s.santaCruzUS() {
		available = filterLongRangeStageAircraft(available)
	}
	byStatus := map[string][]game.AirUnit{}
	for _, aircraft := range available {
		byStatus[aircraft.Status] = append(byStatus[aircraft.Status], aircraft)
	}
	status := carrierWaveStatus(byStatus, s.profile.MinimumStrike, false, false)
	if status == "" {
		return nil
	}
	maximum := s.profile.MaximumStrike
	if s.coralUS() || s.midwayUS() || s.santaCruzUS() {
		maximum = len(byStatus[status])
	}
	escorts := escortsForStrike(byStatus[status])
	if s.midwayJapan() {
		// 4 CV 总甲板容量为 8+8+6+6=28：控制单波约 22 攻击机 + 6 零战护航 = 28 架，既保持足以击穿美军联防 CAP 的饱和火力，又避免超甲板盘旋烧油。
		maximum = minInt(22, s.profile.MaximumStrike)
		escorts = minInt(6, maxInt(3, minInt(maximum, attackerCount(byStatus[status]))/3))
	} else if s.midwayUS() || s.santaCruzUS() {
		maximum = minInt(14, len(byStatus[status]))
		escorts = minInt(4, maxInt(2, minInt(maximum, attackerCount(byStatus[status]))/3))
	}
	ids := strikeIDs(byStatus[status], maximum, escorts)
	if len(ids) == 0 {
		return nil
	}
	orders := []game.Order{{Type: "LAUNCH_STRIKE", AircraftIDs: ids}}
	return append(orders, s.strikeLoadoutOrders(snapshot, ids, strikeTarget{})...)
}

func airTaskHasTarget(task *game.AirTask) bool {
	for _, aircraft := range task.Aircraft {
		if aircraft.TargetCoord != "" {
			return true
		}
	}
	return false
}

func (s *HeuristicStrategy) retargetWaitingCarrierStrike(snapshot *Snapshot, own game.FleetGroup, role string, fleetsOnly bool) []game.Order {
	task := unlaunchedStrikeTask(snapshot.Aviation.Tasks, own.FleetID)
	if task == nil || len(task.Aircraft) == 0 {
		return nil
	}
	target, ok := s.selectStrikeTargetFiltered(snapshot, own.Coord, task.Aircraft, role, fleetsOnly)
	if !ok || task.TargetCoord == target.coord() && airTaskTargetFleetID(task) == target.fleetID() {
		return nil
	}
	if s.coralUS() || s.midwayUS() || s.santaCruzUS() {
		distance := game.Distance(own.Coord, target.coord())
		for _, aircraft := range task.Aircraft {
			if aircraft.Kind != "fighter" && !s.strikeRangeAllows(aircraft, distance, target.kind()) {
				return nil
			}
		}
	}
	ids := []string{}
	for _, aircraft := range task.Aircraft {
		ids = append(ids, aircraft.ID)
	}
	orders := []game.Order{setStrikeTargetOrder(task.ID, target)}
	if s.coralJapan() && target.airfield.Coord == coralMoresbyCoord && !task.Disperse {
		orders = append(orders, game.Order{Type: "SET_STRIKE_DISPERSION", AircraftID: task.ID, Disperse: true})
	}
	return append(orders, s.strikeLoadoutOrders(snapshot, ids, target)...)
}

func (s *HeuristicStrategy) prepareCarrierStrike(snapshot *Snapshot, candidate carrierStrikeCandidate) (preparedCarrierStrike, bool) {
	own, available, target := candidate.fleet, candidate.aircraft, candidate.target
	byStatus := map[string][]game.AirUnit{}
	distance := game.Distance(own.Coord, target.coord())
	for _, aircraft := range available {
		allowed := s.strikeRangeAllows(aircraft, distance, target.kind())
		if s.marianasHistoricalJapanSnapshot(snapshot) {
			allowed = s.marianasJapanStrikeRangeAllows(snapshot, aircraft, distance, target)
		}
		if allowed {
			byStatus[aircraft.Status] = append(byStatus[aircraft.Status], aircraft)
		}
	}
	minimum := s.profile.MinimumStrike
	if target.supplyClearance {
		minimum = 2
	}
	if s.marianasHistoricalJapanSnapshot(snapshot) && marianasJapanEmergencyTarget(snapshot, target) {
		minimum = 1
	}
	task := unlaunchedStrikeTask(snapshot.Aviation.Tasks, own.FleetID)
	status := largestCarrierStrikeStatus(byStatus, minimum)
	if s.usesCampaignDoctrine() {
		status = carrierWaveStatus(byStatus, minimum, task != nil, target.supplyClearance)
	}
	if status == "" {
		return preparedCarrierStrike{}, false
	}
	escorts := escortsForStrike(byStatus[status])
	if target.supplyClearance {
		escorts = 0
	}
	if candidate.coordinated || (s.coralJapan() || s.santaCruzJapan()) && (s.assignment(own.FleetID).Role == "main" || s.assignment(own.FleetID).Role == "carrier_div2") {
		escorts = minInt(6, maxInt(2, attackerCount(byStatus[status])/3))
		if s.symmetricJapan() || s.symmetricUS() {
			escorts = minInt(8, maxInt(4, attackerCount(byStatus[status])/4))
		}
	} else if s.midwayJapan() && s.assignment(own.FleetID).Role == "main" {
		if target.airfield.ID != "" {
			escorts = minInt(6, maxInt(3, attackerCount(byStatus[status])/3))
		} else {
			escorts = minInt(6, maxInt(3, attackerCount(byStatus[status])/3))
		}
	} else if (s.coralUS() || s.midwayUS() || s.santaCruzUS()) && s.assignment(own.FleetID).Role == "main" {
		escorts = minInt(4, maxInt(2, attackerCount(byStatus[status])/3))
	}
	maximum := s.profile.MaximumStrike
	if s.marianasJapan() || (s.coralJapan() || s.coralUS()) && s.assignment(own.FleetID).Role == "main" {
		maximum = len(byStatus[status])
	} else if s.santaCruzJapan() && (s.assignment(own.FleetID).Role == "main" || s.assignment(own.FleetID).Role == "carrier_div2") {
		// 翔鹤+瑞鹤+瑞凤三舰甲板总容量 8+8+4=20，控制单波 <= 18 攻击机 + 6 护航，既饱和打击又不盘旋烧油
		maximum = minInt(18, len(byStatus[status]))
	} else if (s.midwayUS() || s.santaCruzUS()) && s.assignment(own.FleetID).Role == "main" {
		// 美军单甲板齐放上限（每 CV 约 6 攻击机 + 2 护航 = 8 甲板容量，避免超甲板盘旋烧油）
		maximum = minInt(14, len(byStatus[status]))
	} else if s.midwayJapan() && s.assignment(own.FleetID).Role == "main" {
		if target.airfield.ID != "" {
			// 对中途岛东岛（15 HP + 4 CAP + 6重20轻防空）派 18 攻击机 + 6 零战饱和压制波，
			// 一两波彻底砸瘫跑道护田中，同时机库仍保留 ~20 架精锐作为反舰预备队。
			maximum = minInt(18, maxInt(8, attackerCount(byStatus[status])/2))
		} else {
			// 对舰攻击控制单甲板饱和波次（<= 22 攻击机 + 6 零战 = 28 架），匹配 4 CV 总甲板容量，火力足以打穿美军 CAP 且不盘旋烧油。
			maximum = minInt(22, len(byStatus[status]))
		}
	}
	ids := strikeIDs(byStatus[status], maximum, escorts)
	if s.usesCampaignDoctrine() {
		ids = capReadyLaunch(snapshot, status, ids)
	}
	preparation := 0
	if status == "hangar" {
		preparation = 2
	} else if status == "service" {
		preparation = 1
	}
	if task != nil {
		existing := []string{}
		for _, aircraft := range task.Aircraft {
			existing = append(existing, aircraft.ID)
		}
		if len(s.strikeLoadoutOrders(snapshot, existing, target)) > 0 {
			preparation = maxInt(preparation, 1)
		}
	}
	if len(ids) == 0 || !s.waveNightSafeAfter(snapshot, distance, task, ids, preparation) {
		return preparedCarrierStrike{}, false
	}
	eta := snapshot.Turn + preparation + carrierWaveExtraTurns(snapshot, task, ids) + (distance+1)/2
	return preparedCarrierStrike{candidate: candidate, task: task, status: status, ids: ids, eta: eta}, true
}

func (s *HeuristicStrategy) coordinatedArrivalPlan(snapshot *Snapshot, memory *Memory, prepared []preparedCarrierStrike) *CoordinatedStrikePlan {
	if !s.marianasJapan() && !s.santaCruzJapan() && !s.marianasHistoricalUSSnapshot(snapshot) && !s.symmetricJapan() && !s.symmetricUS() || memory == nil {
		return nil
	}
	groups := map[string][]preparedCarrierStrike{}
	keys := []string{}
	for _, item := range prepared {
		if !item.candidate.coordinated {
			continue
		}
		key := item.candidate.target.fleetID() + "@" + item.candidate.target.coord()
		if _, exists := groups[key]; !exists {
			keys = append(keys, key)
		}
		groups[key] = append(groups[key], item)
	}
	for _, key := range keys {
		group := groups[key]
		if len(group) < 2 {
			continue
		}
		arriveTurn := 0
		for _, item := range group {
			arriveTurn = maxInt(arriveTurn, item.eta)
		}
		target := group[0].candidate.target
		memory.StrikePlan = &CoordinatedStrikePlan{TargetFleetID: target.fleetID(), TargetCoord: target.coord(), ArriveTurn: arriveTurn}
		return memory.StrikePlan
	}
	memory.StrikePlan = nil
	return nil
}

func (s *HeuristicStrategy) planGroundStrikes(snapshot *Snapshot, used map[string]bool) []game.Order {
	groups := map[string][]game.AirUnit{}
	coords := map[string]string{}
	for _, aircraft := range snapshot.GroundAircraft {
		if aircraft.Faction != snapshot.Faction() || !groundAirfieldAvailable(snapshot, aircraft.CarrierID) || used[aircraft.ID] || aircraft.TaskID != "" || aircraft.Damaged || aircraft.Maintenance > 0 || aircraft.Seaplane || !assignableStatus(aircraft.Status) || !groundStrikeAircraft(aircraft.Kind) {
			continue
		}
		key := joinKey(aircraft.CarrierID, aircraft.Status)
		groups[key] = append(groups[key], aircraft)
		coords[key] = groundAircraftCoord(snapshot, aircraft)
	}
	keys := make([]string, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	orders := []game.Order{}
	for _, key := range keys {
		available := groups[key]
		role := ""
		if s.marianasCampaign() {
			role = "objective"
		} else if s.coralUS() || s.coralJapan() || s.midwayUS() || s.santaCruzCampaign() {
			role = "ground"
		}
		target, ok := s.selectStrikeTargetForRole(snapshot, coords[key], available, role)
		if !ok {
			continue
		}
		distance := game.Distance(coords[key], target.coord())
		candidates := make([]game.AirUnit, 0, len(available))
		for _, aircraft := range available {
			allowed := s.strikeRangeAllows(aircraft, distance, target.kind())
			if s.marianasHistoricalJapanSnapshot(snapshot) {
				allowed = s.marianasJapanStrikeRangeAllows(snapshot, aircraft, distance, target)
			}
			if allowed {
				candidates = append(candidates, aircraft)
			}
		}
		minimum := s.profile.MinimumStrike
		escorts := escortsForStrike(candidates)
		if s.coralJapan() {
			if target.airfield.Coord == "1611" {
				minimum = 2
			}
			if fighters := fighterCount(candidates); fighters > 0 {
				escorts = min(4, fighters)
			}
		} else if s.midwayUS() {
			if target.fleet.FleetID != "" && fleetHasTransport(target.fleet) {
				minimum = 2
			}
			if fighters := fighterCount(candidates); fighters > 0 {
				escorts = min(3, fighters)
			}
		} else if s.santaCruzUS() {
			if coords[key] == santaCruzSantoCoord {
				// 桑托 B-17 远程 24 hex 打卡：2 架即可出击，不拖战斗机护航。
				minimum = 2
				escorts = 0
			} else {
				if (target.fleet.FleetID != "" && santaCruzUSSupplyThreatContact(target.fleet)) || target.airfield.Coord == santaCruzTassafarongaCoord {
					minimum = 2
				}
				if fighters := fighterCount(candidates); fighters > 0 {
					escorts = min(3, fighters)
				}
			}
		} else if s.santaCruzJapan() {
			// 布卡/拉包尔 G4M 陆攻压制亨德森或反舰：2 架起飞，配最多 6 架精锐零战护航压制亨德森 F4F！
			if target.airfield.Coord == santaCruzHendersonCoord || (target.fleet.FleetID != "" && fleetHasTransport(target.fleet)) {
				minimum = 2
			}
			fighters := fighterCount(candidates)
			if target.airfield.Coord == santaCruzHendersonCoord && fighters == 0 {
				continue
			}
			if fighters > 0 {
				escorts = min(6, fighters)
			}
		}
		if target.supplyClearance {
			minimum = 2
			escorts = 0
		}
		if attackerCount(candidates) < minimum {
			continue
		}
		maximum := s.profile.MaximumStrike
		if maximum+escorts > 20 {
			maximum = maxInt(1, 20-escorts)
		}
		ids := strikeIDs(candidates, maximum, escorts)
		status := available[0].Status
		airfieldID := candidates[0].CarrierID
		task := unlaunchedStrikeTask(snapshot.GroundTasks, airfieldID)
		if !s.waveNightSafe(snapshot, distance, task, ids) {
			continue
		}
		for _, id := range ids {
			used[id] = true
		}
		if task != nil {
			if task.TargetCoord != target.coord() || airTaskTargetFleetID(task) != target.fleetID() {
				orders = append(orders, setStrikeTargetOrder(task.ID, target))
				existing := []string{}
				for _, aircraft := range task.Aircraft {
					existing = append(existing, aircraft.ID)
				}
				orders = append(orders, s.strikeLoadoutOrders(snapshot, existing, target)...)
			}
			orders = append(orders, s.strikeAssignmentOrders(snapshot, ids, status, game.Order{Type: "LAUNCH_STRIKE", AircraftIDs: ids, TaskID: task.ID}, target)...)
			continue
		}
		orders = append(orders, s.strikeAssignmentOrders(snapshot, ids, status, launchStrikeOrder(ids, target), target)...)
	}
	return orders
}

func airTaskTargetFleetID(task *game.AirTask) string {
	if task == nil {
		return ""
	}
	for _, aircraft := range task.Aircraft {
		if aircraft.TargetFleetID != "" {
			return aircraft.TargetFleetID
		}
	}
	return ""
}

func unlaunchedStrikeTask(tasks []game.AirTask, ownerID string) *game.AirTask {
	var best *game.AirTask
	for index := range tasks {
		task := &tasks[index]
		if task.Kind != "attack" || task.Retired || task.AirborneCount > 0 || (task.FleetID != ownerID && task.CarrierID != ownerID) {
			continue
		}
		if best == nil || task.ID < best.ID {
			best = task
		}
	}
	return best
}

func strikeOrderCoord(target strikeTarget) string {
	if target.fleetID() != "" {
		return ""
	}
	return target.coord()
}

func setStrikeTargetOrder(taskID string, target strikeTarget) game.Order {
	return game.Order{Type: "SET_STRIKE_TARGET", AircraftID: taskID, TaskID: taskID, Coord: strikeOrderCoord(target), TargetFleetID: target.fleetID()}
}

func launchStrikeOrder(ids []string, target strikeTarget) game.Order {
	return game.Order{Type: "LAUNCH_STRIKE", AircraftIDs: ids, Coord: strikeOrderCoord(target), TargetFleetID: target.fleetID()}
}

func carrierWaveStatus(groups map[string][]game.AirUnit, minimum int, existing, urgent bool) string {
	if urgent {
		for _, status := range []string{"ready", "deck", "service", "hangar"} {
			if attackerCount(groups[status]) >= minimum {
				return status
			}
		}
		return ""
	}
	if !existing {
		best, bestScore := "", -1
		for _, status := range []string{"hangar", "service", "deck"} {
			attackers := attackerCount(groups[status])
			if attackers >= minimum && attackers > bestScore {
				best, bestScore = status, attackers
			}
		}
		if best != "" {
			return best
		}
	}
	return largestCarrierStrikeStatus(groups, minimum)
}

func capReadyLaunch(snapshot *Snapshot, status string, ids []string) []string {
	if status != "ready" && status != "deck" {
		return ids
	}
	carriers := map[string]game.CarrierAirStatus{}
	aircraftByID := map[string]game.AirUnit{}
	for _, carrier := range snapshot.Aviation.Carriers {
		carriers[carrier.UnitID] = carrier
		for _, aircraft := range carrier.Aircraft {
			aircraftByID[aircraft.ID] = aircraft
		}
	}
	used := map[string]int{}
	result := make([]string, 0, len(ids))
	for _, id := range ids {
		aircraft := aircraftByID[id]
		carrier := carriers[aircraft.CarrierID]
		remaining := carrier.DeckLength - carrier.LaunchUsed - snapshot.pendingLaunch[aircraft.CarrierID] - used[aircraft.CarrierID]
		if remaining <= 0 {
			continue
		}
		used[aircraft.CarrierID]++
		result = append(result, id)
	}
	return result
}

func (s *HeuristicStrategy) waveNightSafe(snapshot *Snapshot, distance int, task *game.AirTask, ids []string) bool {
	return s.waveNightSafeAfter(snapshot, distance, task, ids, 0)
}

func (s *HeuristicStrategy) waveNightSafeAfter(snapshot *Snapshot, distance int, task *game.AirTask, ids []string, preparation int) bool {
	if snapshot.Clock == nil || snapshot.Clock.NightInTurns < 0 {
		return true
	}
	if task != nil && (task.LandsAtNight || task.NightMargin < 0) {
		return false
	}
	margin := s.profile.NightSafetyMargin
	if margin <= 0 {
		margin = 5
	}
	extra := 0
	if s.usesCampaignDoctrine() {
		extra = carrierWaveExtraTurns(snapshot, task, ids)
	}
	flightTurns := (distance + 1) / 2
	return snapshot.Clock.NightInTurns >= preparation+extra+flightTurns*2+margin
}

func carrierWaveExtraTurns(snapshot *Snapshot, task *game.AirTask, ids []string) int {
	type carrierCount struct {
		deck    int
		offDeck int
	}
	selected := map[string]bool{}
	for _, id := range ids {
		selected[id] = true
	}
	counts := map[string]carrierCount{}
	count := func(aircraft game.AirUnit) {
		current := counts[aircraft.CarrierID]
		if aircraft.Status == "deck" || aircraft.Status == "ready" || aircraft.Status == "service" && aircraft.DeckService {
			current.deck++
		} else if aircraft.Status == "hangar" || aircraft.Status == "service" {
			current.offDeck++
		}
		counts[aircraft.CarrierID] = current
	}
	for _, carrier := range snapshot.Aviation.Carriers {
		for _, aircraft := range carrier.Aircraft {
			if selected[aircraft.ID] {
				count(aircraft)
			}
		}
	}
	if task != nil {
		for _, aircraft := range task.Aircraft {
			count(aircraft)
		}
	}
	extra := 0
	for _, carrier := range snapshot.Aviation.Carriers {
		count := counts[carrier.UnitID]
		deckCapacity := carrier.DeckLength - carrier.LaunchUsed - snapshot.pendingLaunch[carrier.UnitID]
		if deckCapacity <= 0 {
			deckCapacity = carrier.DeckLength
		}
		if count.deck > 0 && deckCapacity > 0 {
			turns := (count.deck + deckCapacity - 1) / deckCapacity
			extra = maxInt(extra, turns-1)
		}
		elevatorCapacity := 0
		for _, elevator := range carrier.Elevators {
			if elevator.Status != "damaged" {
				elevatorCapacity += elevator.Capacity
			}
		}
		if elevatorCapacity <= 0 {
			elevatorCapacity = carrier.DeckLength
		}
		offDeckCapacity := minInt(carrier.DeckLength, elevatorCapacity)
		if count.offDeck > 0 && offDeckCapacity > 0 {
			turns := (count.offDeck + offDeckCapacity - 1) / offDeckCapacity
			extra = maxInt(extra, (turns-1)*2)
		}
	}
	return extra
}

func coralJapanShouldSetDispersion(snapshot *Snapshot, taskID string) bool {
	if taskID == "" {
		return true
	}
	for _, tasks := range [][]game.AirTask{snapshot.Aviation.Tasks, snapshot.GroundTasks} {
		for _, task := range tasks {
			if task.ID == taskID {
				return !task.Disperse
			}
		}
	}
	return false
}

func (s *HeuristicStrategy) strikeAssignmentOrders(snapshot *Snapshot, ids []string, status string, launch game.Order, target strikeTarget) []game.Order {
	orders := []game.Order{launch}
	if s.coralJapan() && target.airfield.Coord == coralMoresbyCoord && len(ids) > 0 && coralJapanShouldSetDispersion(snapshot, launch.TaskID) {
		id := ids[0]
		if launch.TaskID != "" {
			id = launch.TaskID
		}
		orders = append(orders, game.Order{Type: "SET_STRIKE_DISPERSION", AircraftID: id, Disperse: true})
	}
	if status == "hangar" || status == "service" {
		orders = append(orders, s.strikeLoadoutOrders(snapshot, ids, target)...)
	}
	return orders
}

func (s *HeuristicStrategy) strikeLoadoutOrders(snapshot *Snapshot, ids []string, target strikeTarget) []game.Order {
	if !s.usesCampaignDoctrine() {
		return nil
	}
	selected := map[string]bool{}
	for _, id := range ids {
		selected[id] = true
	}
	groups := map[game.Loadout][]string{}
	consider := func(aircraft game.AirUnit) {
		if !selected[aircraft.ID] || !assignableStatus(aircraft.Status) {
			return
		}
		loadout, ok := botStrikeLoadout(aircraft, target.kind())
		if ok && aircraft.Loadout != loadout {
			groups[loadout] = append(groups[loadout], aircraft.ID)
		}
	}
	for _, carrier := range snapshot.Aviation.Carriers {
		for _, aircraft := range carrier.Aircraft {
			consider(aircraft)
		}
	}
	for _, aircraft := range snapshot.GroundAircraft {
		consider(aircraft)
	}
	loadouts := make([]game.Loadout, 0, len(groups))
	for loadout := range groups {
		loadouts = append(loadouts, loadout)
	}
	sort.Slice(loadouts, func(i, j int) bool { return loadouts[i] < loadouts[j] })
	orders := []game.Order{}
	for _, loadout := range loadouts {
		ids := groups[loadout]
		sort.Strings(ids)
		orders = append(orders, game.Order{Type: "SET_LOADOUT", AircraftIDs: ids, Loadout: string(loadout)})
	}
	return orders
}

func botStrikeLoadout(aircraft game.AirUnit, target game.StrikeTarget) (game.Loadout, bool) {
	if len(aircraft.LoadoutOptions) > 0 {
		weapon := game.WeaponBomb
		if target == game.StrikeTargetShip && aircraft.Kind == "torpedo_bomber" {
			weapon = game.WeaponTorpedo
		}
		if loadout, ok := loadoutForWeapon(aircraft.LoadoutOptions, weapon); ok {
			return loadout, true
		}
		if weapon == game.WeaponTorpedo {
			if loadout, ok := loadoutForWeapon(aircraft.LoadoutOptions, game.WeaponBomb); ok {
				return loadout, true
			}
		}
		if aircraft.Kind == "fighter" {
			return loadoutForWeapon(aircraft.LoadoutOptions, game.WeaponAir)
		}
		return game.LoadoutNone, false
	}
	desired := game.LoadoutForTaskFor(aircraft.Kind, aircraft.Seaplane, aircraft.AntiGround, aircraft.AntiShip, "attack", target, aircraft.TorpedoCapable)
	if aircraft.Kind == "fighter" && aircraft.BombCapable {
		desired = game.LoadoutBombTank
	}
	return desired, desired != game.LoadoutNone
}

func loadoutForWeapon(options []game.LoadoutOption, weapon game.Weapon) (game.Loadout, bool) {
	fallback := game.LoadoutNone
	for _, option := range options {
		if option.ID.Weapon() != weapon {
			continue
		}
		if option.ID.HasTank() {
			return option.ID, true
		}
		fallback = option.ID
	}
	return fallback, fallback != game.LoadoutNone
}

func largestCarrierStrikeStatus(groups map[string][]game.AirUnit, minimum int) string {
	best, bestScore := "", -1
	for status, aircraft := range groups {
		attackers, fighters := attackerCount(aircraft), fighterCount(aircraft)
		if attackers < minimum {
			continue
		}
		score := attackers*10 + min(fighters, 2)
		if score > bestScore || (score == bestScore && status < best) {
			best, bestScore = status, score
		}
	}
	return best
}

func attackerCount(aircraft []game.AirUnit) int {
	count := 0
	for _, item := range aircraft {
		if item.Kind != "fighter" {
			count++
		}
	}
	return count
}

func fighterCount(aircraft []game.AirUnit) int { return len(aircraft) - attackerCount(aircraft) }

func escortsForStrike(aircraft []game.AirUnit) int {
	fighters := fighterCount(aircraft)
	if fighters <= 2 {
		return 0
	}
	return min(2, maxInt(1, attackerCount(aircraft)/4))
}

func strikeIDs(aircraft []game.AirUnit, maximum, escorts int) []string {
	attackers, fighters := []game.AirUnit{}, []game.AirUnit{}
	for _, item := range aircraft {
		if item.Kind == "fighter" {
			fighters = append(fighters, item)
		} else {
			attackers = append(attackers, item)
		}
	}
	sort.Slice(attackers, func(i, j int) bool { return attackers[i].ID < attackers[j].ID })
	sort.Slice(fighters, func(i, j int) bool { return fighters[i].ID < fighters[j].ID })
	if len(attackers) > maximum {
		attackers = attackers[:maximum]
	}
	ids := carrierIDs(attackers)
	if escorts > len(fighters) {
		escorts = len(fighters)
	}
	ids = append(ids, carrierIDs(fighters[:escorts])...)
	return ids
}

func (s *HeuristicStrategy) anyStrikeAircraftInRange(aircraft []game.AirUnit, distance int, target game.StrikeTarget) bool {
	if len(aircraft) == 0 {
		return true
	}
	hasAttacker := false
	for _, item := range aircraft {
		if item.Kind == "fighter" {
			continue
		}
		hasAttacker = true
		if s.strikeRangeAllows(item, distance, target) {
			return true
		}
	}
	if hasAttacker {
		return false
	}
	for _, item := range aircraft {
		if s.strikeRangeAllows(item, distance, target) {
			return true
		}
	}
	return false
}

func (s *HeuristicStrategy) strikeRangeAllows(aircraft game.AirUnit, distance int, target game.StrikeTarget) bool {
	if !rangeAllows(aircraft, distance, target) {
		return false
	}
	if !s.usesCampaignDoctrine() || s.profile.StrikeRangeMargin <= 0 {
		return true
	}
	loadout, ok := botStrikeLoadout(aircraft, target)
	if !ok {
		return false
	}
	radius := game.SortieRangeForTask(aircraft.BaseRange, loadout, "attack") / 2
	return distance <= maxInt(1, radius-s.profile.StrikeRangeMargin)
}

func rangeAllows(aircraft game.AirUnit, distance int, target game.StrikeTarget) bool {
	loadout, ok := botStrikeLoadout(aircraft, target)
	return ok && distance <= game.SortieRangeForTask(aircraft.BaseRange, loadout, "attack")/2
}

func nightAllows(snapshot *Snapshot, distance int) bool {
	if snapshot.Clock == nil || snapshot.Clock.NightInTurns < 0 {
		return true
	}
	return snapshot.Clock.NightInTurns >= distance+5
}

func carrierStrikeAircraft(kind string) bool {
	return kind == "fighter" || kind == "dive_bomber" || kind == "torpedo_bomber"
}

func groundStrikeAircraft(kind string) bool {
	switch kind {
	case "fighter", "dive_bomber", "torpedo_bomber", "medium_bomber", "strategic_bomber", "level_bomber":
		return true
	default:
		return false
	}
}
