package bot

import (
	"strings"

	"generalquarters/internal/game"
)

func (s *HeuristicStrategy) newMarianasHistoricalUSMovementIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, fleetIndex int, carrier bool, previous MovementIntent) MovementIntent {
	role := s.assignment(fleet.FleetID).Role
	if role == "main" && carrier {
		return s.newMarianasHistoricalUSMainIntent(snapshot, memory, fleet, previous)
	}
	if role == "beach_support" && carrier {
		if memory != nil && memory.MarianasHistoricalUS != nil {
			previous.Objective = memory.MarianasHistoricalUS.Objective
		}
		return s.newBeachSupportIntent(snapshot, memory, fleet, previous)
	}
	if fleet.FleetID == "TF58.7" && !carrier {
		return s.newMarianasHistoricalUSBattlelineIntent(snapshot, memory, fleet, fleetIndex, previous)
	}
	if fleet.FleetID == "TF52" && !carrier {
		return s.newMarianasHistoricalUSFireSupportIntent(snapshot, fleet, fleetIndex, previous)
	}
	return s.newMarianasMovementIntent(snapshot, memory, fleet, fleetIndex, carrier, previous)
}

// 日军航母进入这个距离后，慢速战列舰不再停留在滩头当靶子。
const marianasUSFireSupportCarrierRadius = 12

// marianasUSFireSupportObjective 选要压制的岛：未完成的登陆目标里，
// 正在卸货的岛最优先（岸炮没清完就被时限赶进去的运输队需要马上护住），
// 其次是主目标岛，再按紧迫度取最高的那个。
//
// 战列线 TF58.7 负责提前清理：只要还有没清完的岛，它就不去守卸货的滩头，先去清下一座岛，
// 不等运输队把上一座岛卸满。TF52 不在时它回到守滩头的选法。
func (s *HeuristicStrategy) marianasUSFireSupportObjective(snapshot *Snapshot, fleetID string) (marianasUSObjectiveState, bool) {
	states := s.marianasUSObjectiveStates(snapshot)
	primary, _ := s.marianasUSPrimaryObjective(snapshot)
	advance := false
	if fleetID == "TF58.7" && marianasUSFleetCoord(snapshot, "TF52") != "" {
		for _, state := range states {
			if !state.completed && !state.cleared && s.marianasUSFireSupportWindow(snapshot, state) {
				advance = true
				break
			}
		}
	}
	origin := marianasUSFleetCoord(snapshot, fleetID)
	best := marianasUSObjectiveState{}
	bestScore := 0
	for _, state := range states {
		if state.completed {
			continue
		}
		score := marianasUSObjectiveUrgency(state)
		if advance {
			if state.transportAtBeach {
				score -= 400000
			}
			if !state.cleared {
				score += 300000
			}
		} else {
			if state.transportAtBeach {
				score += 400000
			}
			if primary.objective.Coord == state.objective.Coord {
				score += 150000
			}
		}
		if origin != "" {
			score -= game.Distance(origin, state.objective.Coord) * 10
		}
		if !s.marianasUSFireSupportWindow(snapshot, state) {
			score -= 2000000
		}
		if best.objective.ID == "" || score > bestScore || score == bestScore && state.objective.Coord < best.objective.Coord {
			best, bestScore = state, score
		}
	}
	return best, best.objective.ID != ""
}

// marianasUSFireSupportWindow 火力压制窗口：岛成为下一个登陆目标（主目标里紧迫度最高的未完成岛）就打开，
// 战列舰进场清岸炮，ready 一达成运输队立刻进场；运输队已经在滩头或滩头已有物资时保持打开。
// 主目标岛的岸炮和跑道清完以后，其余未完成的岛一并打开：两支战列舰先清岛，不等上一座岛卸满。
// 不按"最后进场时间"倒推——那样第三座岛天然排不进回合上限。
func (s *HeuristicStrategy) marianasUSFireSupportWindow(snapshot *Snapshot, state marianasUSObjectiveState) bool {
	if state.supplies > 0 || state.transportAtBeach {
		return true
	}
	primary, ok := s.marianasUSPrimaryObjective(snapshot)
	if !ok {
		return false
	}
	return primary.objective.Coord == state.objective.Coord || primary.cleared
}

func marianasUSCarrierThreatNear(snapshot *Snapshot, coord string, radius int) bool {
	for _, contact := range snapshot.Contacts() {
		if contact.ContactLevel >= 2 && contact.ContactStaleTurns <= 2 && fleetHasCarrierContact(contact) && game.Distance(contact.Coord, coord) <= radius {
			return true
		}
	}
	return false
}

// marianasHistoricalUSFireSupportTarget 火力压制目标：投送窗口已打开、日军航母未逼近、舰队可以进驻的目标岛。
func (s *HeuristicStrategy) marianasHistoricalUSFireSupportTarget(snapshot *Snapshot, fleetID string) (marianasUSObjectiveState, bool) {
	state, ok := s.marianasUSFireSupportObjective(snapshot, fleetID)
	if !ok || !s.marianasUSFireSupportWindow(snapshot, state) ||
		marianasUSCarrierThreatNear(snapshot, state.objective.Coord, marianasUSFireSupportCarrierRadius) ||
		!surfaceFleetCanEnter(snapshot, state.objective.Coord) {
		return marianasUSObjectiveState{}, false
	}
	return state, true
}

// marianasHistoricalUSFireSupportIntent 进驻目标岛机场格停船，引擎按"停留满一回合自动岸轰"清岸炮和跑道。
func marianasHistoricalUSFireSupportIntent(coord string, turn int) MovementIntent {
	return MovementIntent{Kind: movementBeachDefense, Objective: coord, Destination: coord, ReplanTurn: turn + 1}
}

const (
	// marianasUSSurfaceBombardCoastalLimit 岛上敌岸炮压到这个门数以下，水面舰艇才进驻炮击。
	marianasUSSurfaceBombardCoastalLimit = 4
	// marianasUSBombardStandoffDistance 等待压制时水面舰艇离目标岛的距离：岸炮只打同格舰队。
	marianasUSBombardStandoffDistance = 2
	// marianasUSForcedBombardTurn 到这个回合岸炮还没压下去就不再等，直接进场。
	marianasUSForcedBombardTurn = 216
)

// marianasUSSuppressionAvailable 还有护航航母/滩头支援航母带着轰炸机可以压岸炮。
func (s *HeuristicStrategy) marianasUSSuppressionAvailable(snapshot *Snapshot) bool {
	fleetByCarrier := carrierFleets(snapshot)
	for _, fleet := range snapshot.OwnFleets() {
		if !closeSupportRole(s.assignment(fleet.FleetID).Role) {
			continue
		}
		for _, carrier := range snapshot.Aviation.Carriers {
			if fleetByCarrier[carrier.UnitID] != fleet.FleetID {
				continue
			}
			for _, aircraft := range carrier.Aircraft {
				if aircraft.Kind != "fighter" && aircraft.Kind != "recon" && !aircraft.Damaged {
					return true
				}
			}
		}
	}
	return false
}

// marianasUSBombardReady 水面舰艇进驻目标岛炮击的时机：岸炮满编时停在那格里每回合都在挨打，
// 先由护航航母炸到门数以下再上去。运输队已经在滩头、没有航母可压制、或拖到后期时不再等。
func (s *HeuristicStrategy) marianasUSBombardReady(snapshot *Snapshot, state marianasUSObjectiveState) bool {
	return state.coastal <= marianasUSSurfaceBombardCoastalLimit || state.transportAtBeach ||
		snapshot.Turn >= marianasUSForcedBombardTurn || !s.marianasUSSuppressionAvailable(snapshot)
}

// marianasUSBombardStagingIntent 岸炮还没压下去：停在目标岛外侧两格的海面待机，压下去后一回合内进场。
func (s *HeuristicStrategy) marianasUSBombardStagingIntent(snapshot *Snapshot, fleet game.FleetGroup, previous MovementIntent, island string) MovementIntent {
	intent := MovementIntent{Kind: movementBeachDefense, Objective: island, ReplanTurn: snapshot.Turn + 1}
	intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
		distance := game.Distance(coord, island)
		score := absInt(distance-marianasUSBombardStandoffDistance) * 30
		if distance < marianasUSBombardStandoffDistance {
			score += 300
		}
		return score + marianasUSConvoyHazard(snapshot, coord, island)*10
	})
	return intent
}

// marianasUSFireSupportMovement 火力压制舰队在目标岛的动向：进驻炮击，或在外侧等护航航母压岸炮。
func (s *HeuristicStrategy) marianasUSFireSupportMovement(snapshot *Snapshot, fleet game.FleetGroup, previous MovementIntent, state marianasUSObjectiveState) MovementIntent {
	if s.marianasUSBombardReady(snapshot, state) {
		return marianasHistoricalUSFireSupportIntent(state.objective.Coord, snapshot.Turn)
	}
	return s.marianasUSBombardStagingIntent(snapshot, fleet, previous, state.objective.Coord)
}

// newMarianasHistoricalUSFireSupportIntent TF52 火力压制：跟着登陆进度守正在卸货的滩头；
// 袭击舰队已经贴到两格内时先上去拦。窗口未开或日军航母逼近时回到岛链屏哨点。
func (s *HeuristicStrategy) newMarianasHistoricalUSFireSupportIntent(snapshot *Snapshot, fleet game.FleetGroup, fleetIndex int, previous MovementIntent) MovementIntent {
	if target, ok := marianasUSRaiderThreat(snapshot, fleet.Coord); ok && game.Distance(fleet.Coord, target.Coord) <= marianasUSSlowBattlelineInterceptRadius {
		intent := s.newSurfaceInterceptIntent(snapshot, fleet, previous, target.FleetID, target.Coord)
		intent.Kind = movementBeachDefense
		if surfaceFleetCanEnter(snapshot, target.Coord) {
			intent.Destination = target.Coord
		}
		intent.ReplanTurn = snapshot.Turn + 1
		return intent
	}
	if state, ok := s.marianasHistoricalUSFireSupportTarget(snapshot, fleet.FleetID); ok {
		return s.marianasUSFireSupportMovement(snapshot, fleet, previous, state)
	}
	return s.newMarianasPatrolIntent(snapshot, fleet, fleetIndex, previous, s.islandScreenWaypoint(snapshot, fleetIndex))
}

// marianasUSSlowBattlelineInterceptRadius 慢速战列舰只拦已经贴脸的袭击舰队：再远就追不上，留在滩头更有用。
const marianasUSSlowBattlelineInterceptRadius = 2

// marianasHistoricalUSSurfaceFleet 历史马里亚纳里每回合重新规划的水面舰队：战列线 TF58.7 和火力支援 TF52。
func marianasHistoricalUSSurfaceFleet(fleetID string) bool {
	return fleetID == "TF58.7" || fleetID == "TF52"
}

// newMarianasHistoricalUSEscortIntent 护航航母贴着被护航的运输队：运输队在航时跟着它的目的地，
// 进滩头卸货时在旁边相邻水面格待机（航母不能进机场格），让掩护机和本队 CAP 都罩在运输队上空。
func (s *HeuristicStrategy) newMarianasHistoricalUSEscortIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, previous MovementIntent) MovementIntent {
	anchor := ""
	for _, own := range snapshot.OwnFleets() {
		if own.FleetID != s.assignment(fleet.FleetID).EscortFleetID {
			continue
		}
		anchor = own.Coord
		if own.Destination != "" && botCoordPassable(snapshot, own.Destination, true) {
			anchor = own.Destination
		}
		break
	}
	if anchor == "" {
		return s.newBeachSupportIntent(snapshot, memory, fleet, previous)
	}
	intent := MovementIntent{Kind: movementScreen, Objective: anchor, ReplanTurn: snapshot.Turn + 2}
	intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
		distance := game.Distance(coord, anchor)
		if distance <= 1 {
			return 0
		}
		return (distance-1)*20 + maxInt(0, distance-2)*40
	})
	return intent
}

func marianasUSMainHasAttackers(snapshot *Snapshot, fleetID string) bool {
	fleetByCarrier := carrierFleets(snapshot)
	for _, carrier := range snapshot.Aviation.Carriers {
		if fleetByCarrier[carrier.UnitID] != fleetID {
			continue
		}
		for _, aircraft := range carrier.Aircraft {
			if aircraft.Kind != "fighter" && aircraft.Kind != "recon" && !aircraft.Damaged {
				return true
			}
		}
	}
	return false
}

// marianasUSCarrierStandoff 航母编队与任何近期敌接触至少隔开的格数。
const marianasUSCarrierStandoff = 3

// marianasUSCarrierStandoffPenaltyForOthers 接敌接近时只避开目标以外的接触：目标本身就是要贴到打击半径的。
func marianasUSCarrierStandoffPenaltyForOthers(snapshot *Snapshot, coord, except string) int {
	score := 0
	for _, contact := range snapshot.Contacts() {
		if contact.Coord == except || contact.ContactLevel < 1 || contact.ContactStaleTurns > 1 || contact.Coord == "" {
			continue
		}
		if distance := game.Distance(coord, contact.Coord); distance < marianasUSCarrierStandoff {
			score += (marianasUSCarrierStandoff - distance) * 600
		}
	}
	return score
}

// marianasUSCarrierStandoffPenalty 低等级接触的坐标有误差，夜里贴着它走过去就是一场夜战，
// 驱逐舰替航母吃鱼雷；挪到站位时也不进这个圈。
func marianasUSCarrierStandoffPenalty(snapshot *Snapshot, coord string) int {
	score := 0
	for _, contact := range snapshot.Contacts() {
		if contact.ContactLevel < 1 || contact.ContactStaleTurns > 1 || contact.Coord == "" {
			continue
		}
		if distance := game.Distance(coord, contact.Coord); distance < marianasUSCarrierStandoff {
			score += (marianasUSCarrierStandoff - distance) * 600
		}
	}
	return score
}

func (s *HeuristicStrategy) newMarianasHistoricalUSMainIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, previous MovementIntent) MovementIntent {
	objective := ""
	posture, sortie := "screen", ""
	if memory != nil && memory.MarianasHistoricalUS != nil {
		objective = memory.MarianasHistoricalUS.Objective
		posture, sortie = memory.MarianasHistoricalUS.Posture, memory.MarianasHistoricalUS.SortieCoord
	}
	station := s.assignment(fleet.FleetID).Area
	if station == "" {
		station = objective
	}
	// 守滩头：阵位换到滩头附近的守备点。
	if posture == "defend" {
		if defend := marianasUSDefendStations[fleet.FleetID]; defend != "" {
			station = defend
		}
	}
	// 出击时放开牵引绳：日军远程航母常在离登陆岛 20 格外。
	leash, softLeash := marianasUSHardLeash, marianasUSSoftLeash
	if posture == "sortie" {
		leash, softLeash = marianasUSSortieLeash, marianasUSSortieLeash
	}
	intent := MovementIntent{Kind: movementScreen, Objective: objective, ReplanTurn: snapshot.Turn + 1}
	night := snapshot.Clock != nil && snapshot.Clock.Night
	if carrierStrikeActive(snapshot, fleet.FleetID) {
		intent.Kind = movementManeuver
		intent.Waypoints, intent.Destination = s.marianasUSHoldStation(snapshot, fleet, previous)
		return intent
	}
	// 夜间停船：交战规则里本回合移动过的舰队没有规避判定，航母编队设的是避战，停着不动等敌舰撞进来
	// 反而能摇点脱离；摸黑挪动只会撞进水面编队的鱼雷射程。
	if night {
		intent.Hold = true
		return intent
	}
	if !marianasUSMainHasAttackers(snapshot, fleet.FleetID) || objective != "" && game.Distance(fleet.Coord, objective) > leash {
		intent.Kind = movementWithdraw
		intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
			target := objective
			if target == "" {
				target = station
			}
			return game.Distance(coord, target)*12 + marianasUSLeashPenalty(coord, objective, softLeash) + marianasUSCarrierStandoffPenalty(snapshot, coord) + marianasUSSurfaceDanger(snapshot, memory, coord)
		})
		return intent
	}
	target, hasTarget := marianasUSOperationTarget(snapshot, memory)
	if hasTarget && target.fleetID() != "" && game.Distance(fleet.Coord, target.coord()) <= marianasUSJapanStrikeRadius {
		intent.TargetFleetID = target.fleetID()
		distance := game.Distance(fleet.Coord, target.coord())
		intent.Kind = movementApproach
		if distance <= marianasUSOwnStrikeRadius {
			intent.Kind = movementManeuver
		}
		desired := marianasUSOwnStrikeRadius - 2
		intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
			targetDistance := game.Distance(coord, target.coord())
			score := absInt(targetDistance-desired) * 14
			if targetDistance > marianasUSOwnStrikeRadius {
				score += (targetDistance - marianasUSOwnStrikeRadius) * 30
			}
			return score + marianasUSLeashPenalty(coord, objective, softLeash) + marianasUSCarrierStandoffPenaltyForOthers(snapshot, coord, target.coord())
		})
		return intent
	}
	// 出击：已看见的日军航母在 15 格外，主力朝它推进，进入 15 格后由上面的接近逻辑接管。
	// 三支主力保持集结，落单的那支会被日军两个航母编队集中打击。
	if posture == "sortie" && sortie != "" {
		intent.Kind = movementApproach
		intent.Objective = sortie
		intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
			return game.Distance(coord, sortie)*14 + marianasUSSortieCohesionPenalty(snapshot, fleet, coord) +
				marianasUSLeashPenalty(coord, objective, softLeash) + marianasUSCarrierStandoffPenalty(snapshot, coord) + marianasUSSurfaceDanger(snapshot, memory, coord)
		})
		return intent
	}
	intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
		return game.Distance(coord, station)*10 + marianasUSLeashPenalty(coord, objective, softLeash) + marianasUSCarrierStandoffPenalty(snapshot, coord) + marianasUSSurfaceDanger(snapshot, memory, coord)
	})
	return intent
}

// marianasUSSortieCohesionPenalty 出击时和最近的主力编队拉开超过 marianasUSSortieCohesion 的部分每格罚分。
func marianasUSSortieCohesionPenalty(snapshot *Snapshot, fleet game.FleetGroup, coord string) int {
	nearest := 999
	for _, fleetID := range marianasUSMainFleetIDs(snapshot) {
		if fleetID == fleet.FleetID {
			continue
		}
		if own := marianasUSFleetCoord(snapshot, fleetID); own != "" {
			nearest = minInt(nearest, game.Distance(coord, own))
		}
	}
	return maxInt(0, nearest-marianasUSSortieCohesion) * 40
}

// marianasUSSurfaceDanger 已知敌水面编队周围的禁入圈（含几回合内的记忆位置），只在白天生效：
// 航母编队被战列舰、巡洋舰贴上来，驱逐舰先替航母吃鱼雷，接着就是航母自己。夜里靠停船规避，不靠挪动。
func marianasUSSurfaceDanger(snapshot *Snapshot, memory *Memory, coord string) int {
	if snapshot.Clock == nil || snapshot.Clock.Night {
		return 0
	}
	score := 0
	danger := func(position string) {
		if distance := game.Distance(coord, position); distance < marianasUSSurfaceStandoff {
			score += (marianasUSSurfaceStandoff - distance) * 400
		}
	}
	for _, contact := range snapshot.Contacts() {
		if contact.Coord == "" || contact.ContactLevel < 1 || fleetHasCarrierContact(contact) {
			continue
		}
		danger(contact.Coord)
	}
	if memory != nil {
		for _, contact := range memory.Contacts {
			if contact.Coord == "" || contact.ContactLevel < 1 || fleetHasCarrierContact(game.FleetGroup{ContactCapitals: contact.ContactCapitals}) || snapshot.Turn-contact.LastSeenTurn > 4 {
				continue
			}
			danger(estimateContactCoord(contact, snapshot.Turn))
		}
	}
	return score
}

// marianasUSHoldStation 原地待机：还有操作点时停船（停船的航母由朝向指令转向逆风），
// 操作点耗尽后向风向最有利的相邻格挪一格维持在航，再以锚点为中心折返，漂移不超过 2 格。
func (s *HeuristicStrategy) marianasUSHoldStation(snapshot *Snapshot, fleet game.FleetGroup, previous MovementIntent) ([]string, string) {
	anchor := fleet.Coord
	if len(previous.Waypoints) > 0 && game.Distance(fleet.Coord, previous.Waypoints[0]) <= 2 {
		anchor = previous.Waypoints[0]
	}
	destination := s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
		score := game.Distance(coord, anchor) * 12
		if coord == fleet.Coord && fleet.WindPoints > 0 {
			score -= 40
		}
		if game.Distance(fleet.Coord, anchor) >= 2 && game.Distance(coord, anchor) > game.Distance(fleet.Coord, anchor) {
			score += 80
		}
		return score + marianasUSCarrierStandoffPenalty(snapshot, coord)
	})
	return []string{anchor}, destination
}

func marianasUSRaiderThreat(snapshot *Snapshot, origin string) (game.FleetGroup, bool) {
	best := game.FleetGroup{}
	bestScore := 0
	for _, contact := range snapshot.Contacts() {
		if contact.ContactLevel < 2 || contact.ContactStaleTurns > 2 || fleetHasCarrierContact(contact) {
			continue
		}
		threatens := false
		for _, objective := range snapshot.Objectives {
			if objective.Kind == game.ObjectiveSupplies && objective.Faction == snapshot.Faction() && game.Distance(contact.Coord, objective.Coord) <= 8 {
				threatens = true
				break
			}
		}
		if !threatens {
			for _, own := range snapshot.OwnFleets() {
				_, transport, _ := fleetRole(own)
				if transport && game.Distance(contact.Coord, own.Coord) <= 6 {
					threatens = true
					break
				}
			}
		}
		if !threatens {
			continue
		}
		score := 1000 - game.Distance(origin, contact.Coord)
		if strings.HasPrefix(contact.FleetID, "TG5") {
			score += 500
		}
		if best.FleetID == "" || score > bestScore || score == bestScore && contact.FleetID < best.FleetID {
			best, bestScore = contact, score
		}
	}
	return best, best.FleetID != ""
}

func (s *HeuristicStrategy) newMarianasHistoricalUSBattlelineIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, fleetIndex int, previous MovementIntent) MovementIntent {
	if target, ok := marianasUSRaiderThreat(snapshot, fleet.Coord); ok {
		intent := s.newSurfaceInterceptIntent(snapshot, fleet, previous, target.FleetID, target.Coord)
		intent.Kind = movementBeachDefense
		intent.ReplanTurn = snapshot.Turn + 1
		if surfaceFleetCanEnter(snapshot, target.Coord) {
			intent.Destination = target.Coord
		}
		return intent
	}
	// 没有袭击舰队要拦截时，战列线先去清还没清的岛，清完了同样参加火力压制；岸炮没压下去前先在外侧等。
	if state, ok := s.marianasHistoricalUSFireSupportTarget(snapshot, fleet.FleetID); ok {
		return s.marianasUSFireSupportMovement(snapshot, fleet, previous, state)
	}
	return s.newMarianasPatrolIntent(snapshot, fleet, fleetIndex, previous, s.islandScreenWaypoint(snapshot, fleetIndex))
}

// marianasUSConvoyThreatRadius 已知敌水面编队进入这个距离，运输队就离开当前格。
const marianasUSConvoyThreatRadius = 5

// marianasUSConvoyHazard 运输队停在 coord 的风险：敌水面编队越近分越高；
// 还带岸炮的敌机场格和它的相邻格不进（岸炮只打同格舰队，相邻格是航线禁区）。
// ignoreAirfield 是运输队要卸货的那座机场：岸炮清完后停在那里不算风险。
func marianasUSConvoyHazard(snapshot *Snapshot, coord, ignoreAirfield string) int {
	score := 0
	for _, contact := range snapshot.Contacts() {
		if contact.ContactLevel < 2 || contact.ContactStaleTurns > 2 {
			continue
		}
		if distance := game.Distance(coord, contact.Coord); distance < marianasUSConvoyThreatRadius {
			score += (marianasUSConvoyThreatRadius - distance) * 120
		}
	}
	for _, airfield := range snapshot.Airfields {
		if airfield.Faction == snapshot.Faction() || airfield.Coord == ignoreAirfield || airfield.Coastal <= 0 {
			continue
		}
		if distance := game.Distance(coord, airfield.Coord); distance <= 1 {
			score += (2 - distance) * 600
		}
	}
	return score
}

// marianasUSConvoyRemainingCargo 运输队还没卸的物资点数。
func marianasUSConvoyRemainingCargo(fleet game.FleetGroup) int {
	total := 0
	for index := range fleet.Members {
		if !fleet.Members[index].Withdrawing {
			total += maxInt(0, fleet.Members[index].Card.Cargo)
		}
	}
	return total
}

// marianasUSRedeliveryTarget 本岛已投满后，余货去补跌破阈值的岛。
// 那座岛自己的运输队还有货，或者另一支机动运输队离它更近，就不抢。
func (s *HeuristicStrategy) marianasUSRedeliveryTarget(snapshot *Snapshot, states []marianasUSObjectiveState, fleet game.FleetGroup, own string) (marianasUSObjectiveState, bool) {
	completed := map[string]bool{}
	for _, state := range states {
		completed[state.objective.Coord] = state.completed
	}
	best, bestScore := marianasUSObjectiveState{}, 0
	for _, state := range states {
		if state.completed || state.objective.Coord == own {
			continue
		}
		distance := game.Distance(fleet.Coord, state.objective.Coord)
		claimed := false
		for _, other := range snapshot.OwnFleets() {
			_, transport, withdrawing := fleetRole(other)
			if other.FleetID == fleet.FleetID || !transport || withdrawing || marianasUSConvoyRemainingCargo(other) == 0 {
				continue
			}
			otherObjective := s.marianasUSFleetObjective(other.FleetID)
			if otherObjective == state.objective.Coord || completed[otherObjective] && game.Distance(other.Coord, state.objective.Coord) < distance {
				claimed = true
				break
			}
		}
		if claimed {
			continue
		}
		score := -distance*10 - state.supplies
		if best.objective.ID == "" || score > bestScore || score == bestScore && state.objective.Coord < best.objective.Coord {
			best, bestScore = state, score
		}
	}
	return best, best.objective.ID != ""
}

// marianasUSConvoyEvade 避开风险格，往 safe 方向退。
func (s *HeuristicStrategy) marianasUSConvoyEvade(snapshot *Snapshot, fleet game.FleetGroup, safe string) string {
	return s.scoredMovementDestination(snapshot, fleet, MovementIntent{}, func(coord string) int {
		return marianasUSConvoyHazard(snapshot, coord, "")*10 + game.Distance(coord, safe)*6
	})
}

func marianasUSHoldingCoord(snapshot *Snapshot, fleet game.FleetGroup, objective string) string {
	_, col, err := game.ParseCoord(objective)
	if err != nil {
		return fleet.Coord
	}
	best := ""
	bestScore := 0
	for _, coord := range movementCandidates(snapshot, objective, 8) {
		_, candidateCol, err := game.ParseCoord(coord)
		if err != nil || candidateCol <= col {
			continue
		}
		distance := game.Distance(coord, objective)
		if distance < 4 {
			continue
		}
		score := absInt(distance-6)*20 + game.Distance(fleet.Coord, coord) + marianasUSConvoyHazard(snapshot, coord, objective)
		if best == "" || score < bestScore || score == bestScore && coord < best {
			best, bestScore = coord, score
		}
	}
	if best == "" {
		return fleet.Coord
	}
	return best
}

func marianasUSLandingDeadline(snapshot *Snapshot, fleet game.FleetGroup, objective marianasUSObjectiveState) int {
	holding := marianasUSHoldingCoord(snapshot, fleet, objective.objective.Coord)
	travel := fleetTravelTurns(fleet, game.Distance(holding, objective.objective.Coord))
	remaining := objective.objective.Value - objective.supplies
	if remaining <= 0 {
		remaining = 0
	}
	transportCount := 0
	for _, member := range fleet.Members {
		if member.Type == "TRS" && !member.Withdrawing {
			transportCount++
		}
	}
	if transportCount == 0 {
		return 360
	}
	waves := (remaining + transportCount - 1) / transportCount
	return 360 - travel - waves*6 - 4
}

// marianasHistoricalUSTransportDestination 运输队去向：
//   - 敌水面编队贴近，或旁边还有带岸炮的敌机场：立刻避让。
//   - 本岛没投满：窗口一开就进滩头卸货。
//   - 本岛投满 40 点就离滩，余货不当场卸空——留在手里当机动补投，哪座岛跌破阈值就去补；
//     卸空会被引擎强制撤离，剩下的局就没货可补了。
func (s *HeuristicStrategy) marianasHistoricalUSTransportDestination(snapshot *Snapshot, fleet game.FleetGroup) string {
	own := s.marianasUSFleetObjective(fleet.FleetID)
	if own == "" {
		return ""
	}
	states := s.marianasUSObjectiveStates(snapshot)
	state := marianasUSObjectiveState{objective: game.Objective{Coord: own}}
	for _, candidate := range states {
		if candidate.objective.Coord == own {
			state = candidate
			break
		}
	}
	target := own
	reserve := state.completed && marianasUSConvoyRemainingCargo(fleet) > 0
	if reserve {
		if top, ok := s.marianasUSRedeliveryTarget(snapshot, states, fleet, own); ok {
			target, state, reserve = top.objective.Coord, top, false
		}
	}
	ignoreAirfield := ""
	if fleet.Coord == target {
		ignoreAirfield = target
	}
	if marianasUSConvoyHazard(snapshot, fleet.Coord, ignoreAirfield) > 0 {
		return s.marianasUSConvoyEvade(snapshot, fleet, marianasUSHoldingCoord(snapshot, fleet, own))
	}
	_, surfaceThreat := marianasUSSurfaceThreat(snapshot, target, 4)
	incoming := marianasUSIncomingAir(snapshot, fleet.Coord, 4)
	if fleet.Coord == target && (reserve || !surfaceThreat && !incoming) {
		if reserve {
			return marianasUSHoldingCoord(snapshot, fleet, own)
		}
		return target
	}
	deadline := minInt(marianasUSFinalLandingTurn, marianasUSLandingDeadline(snapshot, fleet, state))
	force := snapshot.Turn >= deadline && s.marianasUSAirCover(snapshot, target)
	if snapshot.Turn >= marianasUSFinalLandingTurn+15 {
		force = true
	}
	if !reserve && !surfaceThreat && (state.ready || force) {
		return target
	}
	return marianasUSHoldingCoord(snapshot, fleet, target)
}
