package bot

import (
	"sort"
	"strings"

	"generalquarters/internal/game"
)

const (
	marianasJapanUSStrikeRadius       = 9
	marianasJapanAdvantageDistance    = 12
	marianasJapanStrikeReserve        = 2
	marianasJapanNightDistance        = 17
	marianasJapanWarningETA           = 18
	marianasJapanBreakthroughETA      = 12
	marianasJapanUrgentETA            = 6
	marianasJapanMinimumStrike        = 8
	marianasJapanMassedStrike         = 16
	marianasJapanBreakthroughStrike   = 12
	marianasJapanCriticalSupplyBuffer = 8
	// marianasJapanCarrierStandoff 是航母编队与任何一个已知美军航母大队保持的最小距离：
	// 日军带副油箱的打击半径是 12-14，美军是 9，站在这条线外打得着对方、对方够不着自己。
	marianasJapanCarrierStandoff = 12
	// marianasJapanForwardDistance 美军航母大队离三座岛都超过这个格数，视为离开滩头前压。
	marianasJapanForwardDistance = 18
	// marianasJapanForwardMemory 前压消失后多久以内仍按迂回打，避免来回摇摆。
	marianasJapanForwardMemory = 36
	// marianasJapanFlankWaves 一轮迂回放出这么多波以后后撤休整。
	marianasJapanFlankWaves = 2
	// marianasJapanFlankRestTurns 见好就收以后离开美军打击圈休整的回合数。
	marianasJapanFlankRestTurns = 48
	// marianasJapanFlankAnchorTolerance 距离迂回阵位这个格数以内算到位。
	marianasJapanFlankAnchorTolerance = 3
)

// marianasJapanFlankRoute 是南路迂回航线：沿关岛以南的纬度向东，绕开美军朝西的搜索扇面和潜艇巡逻区。
var marianasJapanFlankRoute = []string{"4040", "4152", "4062"}

// marianasJapanFlankAnchors 是关岛东南的迂回阵位：滩头在打击半径内，TF58.3 常驻的岛东侧站位在美军打击半径外。
var marianasJapanFlankAnchors = map[string]string{"TG2": "3967", "TG3": "3866"}

// marianasJapanFlankRear 是见好就收后的休整位，轻型航母编队全程停在这里当预备队。
var marianasJapanFlankRear = map[string]string{"TG2": "4159", "TG3": "4258", "TG4": "4259"}

type marianasJapanObjectiveState struct {
	objective        game.Objective
	supplies         int
	eta              int
	transportPresent bool
	warning          bool
	critical         bool
}

func (s *HeuristicStrategy) marianasHistoricalJapan() bool {
	return s.marianasJapan() && s.profile.Campaign == "marianas_japan"
}

func (s *HeuristicStrategy) marianasHistoricalJapanSnapshot(snapshot *Snapshot) bool {
	return s.marianasHistoricalJapan() && snapshot.Scenario.ID == "_marianas_historical"
}

func marianasJapanObjectiveStates(snapshot *Snapshot) []marianasJapanObjectiveState {
	states := []marianasJapanObjectiveState{}
	for _, objective := range snapshot.Objectives {
		if objective.Kind != game.ObjectiveSupplies || objective.Faction == "" || objective.Faction == snapshot.Faction() {
			continue
		}
		state := marianasJapanObjectiveState{
			objective: objective,
			supplies:  snapshot.EnemyShoreSupplies[objective.Coord],
			eta:       snapshot.objectiveETAs[objective.ID],
		}
		for _, contact := range snapshot.Contacts() {
			if contact.Coord == objective.Coord && contact.ContactLevel >= 2 && contact.ContactStaleTurns <= 4 && fleetHasTransport(contact) {
				state.transportPresent = true
				break
			}
		}
		required := objective.Value
		if required <= 0 {
			required = 1
		}
		remainingTurns := 0
		if state.eta > 0 {
			remainingTurns = state.eta - snapshot.Turn
		}
		state.warning = state.transportPresent || state.supplies > 0 || state.eta > 0 && remainingTurns <= marianasJapanWarningETA
		state.critical = state.supplies >= required || state.transportPresent && state.supplies >= required-marianasJapanCriticalSupplyBuffer || state.eta > 0 && remainingTurns <= marianasJapanBreakthroughETA
		states = append(states, state)
	}
	return states
}

func marianasJapanObjectiveUrgency(state marianasJapanObjectiveState, turn int) int {
	score := state.supplies * 20
	if state.transportPresent {
		score += 1000
	}
	if state.warning {
		score += 100000
	}
	if state.critical {
		score += 1000000
	}
	if state.supplies >= state.objective.Value && state.objective.Value > 0 {
		score += 500000
	}
	if state.eta > 0 {
		score += maxInt(0, 1000-state.eta+turn) * 10
	}
	return score
}

func marianasJapanPrimaryObjective(snapshot *Snapshot, criticalOnly bool) (marianasJapanObjectiveState, bool) {
	states := marianasJapanObjectiveStates(snapshot)
	best := marianasJapanObjectiveState{}
	bestScore := 0
	for _, state := range states {
		if !state.warning || criticalOnly && !state.critical {
			continue
		}
		score := marianasJapanObjectiveUrgency(state, snapshot.Turn)
		if best.objective.ID == "" || score > bestScore || score == bestScore && state.objective.ID < best.objective.ID {
			best, bestScore = state, score
		}
	}
	return best, best.objective.ID != ""
}

func marianasJapanCarrierCoversObjective(contact game.FleetGroup, objective marianasJapanObjectiveState) bool {
	return objective.objective.Coord != "" && fleetHasCarrierContact(contact) && game.Distance(contact.Coord, objective.objective.Coord) <= marianasJapanUSStrikeRadius+3
}

func marianasJapanFreshContact(contact game.FleetGroup) bool {
	return contact.Coord != "" && contact.ContactLevel >= 3 && contact.ContactStaleTurns <= 1
}

func marianasJapanAvailableCarrierAircraft(snapshot *Snapshot, fleetID string) []game.AirUnit {
	fleetByCarrier := carrierFleets(snapshot)
	available := []game.AirUnit{}
	for _, carrier := range snapshot.Aviation.Carriers {
		if !carrierAvailable(carrier) || fleetByCarrier[carrier.UnitID] != fleetID {
			continue
		}
		for _, aircraft := range carrier.Aircraft {
			if aircraft.TaskID != "" || aircraft.Damaged || aircraft.Maintenance > 0 || aircraft.Seaplane || !assignableStatus(aircraft.Status) || !carrierStrikeAircraft(aircraft.Kind) {
				continue
			}
			available = append(available, aircraft)
		}
	}
	return available
}

func marianasJapanMainFleetIDs(snapshot *Snapshot) []string {
	ids := []string{}
	for _, fleet := range snapshot.OwnFleets() {
		if fleet.FleetID == "TG2" || fleet.FleetID == "TG3" {
			ids = append(ids, fleet.FleetID)
		}
	}
	sort.Strings(ids)
	return ids
}

func marianasJapanMainFleet(snapshot *Snapshot) (game.FleetGroup, bool) {
	for _, id := range []string{"TG3", "TG2"} {
		for _, fleet := range snapshot.OwnFleets() {
			if fleet.FleetID == id {
				return fleet, true
			}
		}
	}
	return game.FleetGroup{}, false
}

func marianasJapanLockedTaskTarget(snapshot *Snapshot) (string, bool) {
	for _, task := range snapshot.Aviation.Tasks {
		if task.Kind != "attack" || task.Retired || task.FleetID != "TG2" && task.FleetID != "TG3" {
			continue
		}
		if target := airTaskTargetFleetID(&task); target != "" {
			return target, true
		}
	}
	return "", false
}

// marianasJapanBattleGroup 识别美军主力航母大队：舰载机航程够得着 9-11 格的那种。
func marianasJapanBattleGroup(id string, capitals []string) bool {
	if strings.HasPrefix(id, "TF58") {
		return true
	}
	for _, capital := range capitals {
		if capital == "carrier" && !strings.HasPrefix(id, "CVE") {
			return true
		}
	}
	return false
}

// marianasJapanUSCarriersForward 判断有没有美军航母大队离开滩头、往西前压到离三座岛都很远的位置。
func marianasJapanUSCarriersForward(snapshot *Snapshot, memory *Memory) bool {
	if memory == nil {
		return false
	}
	for id, contact := range memory.Contacts {
		if !marianasJapanBattleGroup(id, contact.ContactCapitals) || contact.Coord == "" || snapshot.Turn-contact.LastSeenTurn > 6 {
			continue
		}
		coord := estimateContactCoord(contact, snapshot.Turn)
		nearest := 999
		for _, objective := range snapshot.Objectives {
			if objective.Kind == game.ObjectiveSupplies && objective.Faction != "" && objective.Faction != snapshot.Faction() {
				nearest = minInt(nearest, game.Distance(coord, objective.Coord))
			}
		}
		if nearest >= marianasJapanForwardDistance {
			return true
		}
	}
	return false
}

// marianasJapanDoctrine 选航母战术：美军前压就南路迂回打运输队，否则远程集中大编队压航母。
func (s *HeuristicStrategy) marianasJapanDoctrine(snapshot *Snapshot, memory *Memory, previous *MarianasHistoricalJapanState) string {
	if s.marianasJapanDoctrineOverride != "" {
		return s.marianasJapanDoctrineOverride
	}
	if marianasJapanUSCarriersForward(snapshot, memory) {
		return "flank"
	}
	if previous != nil && previous.Doctrine == "flank" && snapshot.Turn-previous.ForwardSeenTurn <= marianasJapanForwardMemory {
		return "flank"
	}
	return "frontal"
}

// marianasJapanFlankTarget 迂回目标：运输队优先，其次是护航航母群；主力航母大队永远不碰。
func marianasJapanFlankTarget(snapshot *Snapshot) (game.FleetGroup, bool) {
	best := game.FleetGroup{}
	bestScore := 0
	for _, contact := range snapshot.Contacts() {
		if contact.Coord == "" || contact.ContactLevel < 2 || contact.ContactStaleTurns > 2 {
			continue
		}
		transport := fleetHasTransport(contact) || strings.HasPrefix(contact.FleetID, "TRN")
		if !transport && !strings.HasPrefix(contact.FleetID, "CVE") {
			continue
		}
		score := 3000000 - game.Distance(marianasJapanFlankAnchors["TG3"], contact.Coord)*100
		if transport {
			score += 2000000
		}
		if score > bestScore || score == bestScore && contact.FleetID < best.FleetID {
			best, bestScore = contact, score
		}
	}
	return best, best.FleetID != ""
}

// marianasJapanFlankRetiring 本轮迂回的波次已经放完，正在后撤休整。
func marianasJapanFlankRetiring(state *MarianasHistoricalJapanState, turn int) bool {
	return state != nil && state.FlankRestUntil > turn
}

// marianasJapanFlankReady 主力航母编队是否已经到位、可以开始打运输队。
func marianasJapanFlankReady(snapshot *Snapshot, state *MarianasHistoricalJapanState) bool {
	if state == nil || marianasJapanFlankRetiring(state, snapshot.Turn) {
		return false
	}
	for _, fleet := range snapshot.OwnFleets() {
		anchor := marianasJapanFlankAnchors[fleet.FleetID]
		if anchor != "" && game.Distance(fleet.Coord, anchor) <= marianasJapanFlankAnchorTolerance {
			return true
		}
	}
	return false
}

func (s *HeuristicStrategy) updateMarianasHistoricalJapanOperation(snapshot *Snapshot, memory *Memory) {
	if !s.marianasHistoricalJapanSnapshot(snapshot) || memory == nil {
		return
	}
	s.marianasJapanMemory = memory
	state := memory.MarianasHistoricalJapan
	if state == nil {
		state = &MarianasHistoricalJapanState{}
		memory.MarianasHistoricalJapan = state
	}
	previous := *state
	*state = MarianasHistoricalJapanState{Phase: "search"}
	state.ForwardSeenTurn = previous.ForwardSeenTurn
	if marianasJapanUSCarriersForward(snapshot, memory) {
		state.ForwardSeenTurn = snapshot.Turn
	}
	state.Doctrine = s.marianasJapanDoctrine(snapshot, memory, &previous)
	if state.Doctrine == "flank" {
		if previous.Doctrine != "flank" {
			previous.FlankWaves, previous.FlankStruck, previous.FlankRestUntil, previous.FlankStage = 0, nil, 0, ""
		}
		state.FlankWaves, state.FlankStruck, state.FlankRestUntil = previous.FlankWaves, previous.FlankStruck, previous.FlankRestUntil
		for _, task := range snapshot.Aviation.Tasks {
			if task.Kind != "attack" || task.Retired || task.AirborneCount == 0 || task.FleetID != "TG2" && task.FleetID != "TG3" {
				continue
			}
			known := false
			for _, id := range state.FlankStruck {
				if id == task.ID {
					known = true
					break
				}
			}
			if !known {
				state.FlankStruck = append(state.FlankStruck, task.ID)
				state.FlankWaves++
			}
		}
		if state.FlankWaves >= marianasJapanFlankWaves && (state.FlankRestUntil == 0 || snapshot.Turn >= state.FlankRestUntil) {
			if state.FlankRestUntil > 0 {
				state.FlankWaves, state.FlankStruck = 0, nil
				state.FlankRestUntil = 0
			} else {
				state.FlankRestUntil = snapshot.Turn + marianasJapanFlankRestTurns
			}
		}
		state.Phase = "flank"
		if marianasJapanFlankReady(snapshot, state) {
			if target, ok := marianasJapanFlankTarget(snapshot); ok {
				state.TargetFleetID, state.TargetCoord = target.FleetID, target.Coord
			}
		}
		return
	}
	critical, hasCritical := marianasJapanPrimaryObjective(snapshot, true)
	objective, hasObjective := marianasJapanPrimaryObjective(snapshot, false)
	if hasCritical {
		state.Phase = "breakthrough"
		state.ObjectiveID = critical.objective.ID
		state.Objective = critical.objective.Coord
	} else if hasObjective {
		state.Phase = "assemble"
		state.ObjectiveID = objective.objective.ID
		state.Objective = objective.objective.Coord
	}
	main, ok := marianasJapanMainFleet(snapshot)
	if !ok {
		return
	}
	locked, hasLocked := marianasJapanLockedTaskTarget(snapshot)
	candidates := []game.FleetGroup{}
	for _, contact := range snapshot.Contacts() {
		if !marianasJapanFreshContact(contact) {
			continue
		}
		if hasLocked && contact.FleetID == locked {
			state.TargetFleetID = contact.FleetID
			state.TargetCoord = contact.Coord
			break
		}
		if fleetHasCarrierContact(contact) || hasCritical && contact.Coord == critical.objective.Coord && fleetHasTransport(contact) {
			candidates = append(candidates, contact)
		}
	}
	if state.TargetFleetID == "" {
		bestScore := -1 << 30
		for _, contact := range candidates {
			score := -game.Distance(main.Coord, contact.Coord) * 10
			if fleetHasCarrierContact(contact) {
				score += 1000
			}
			if hasCritical && marianasJapanCarrierCoversObjective(contact, critical) {
				score += 10000
			}
			if hasCritical && contact.Coord == critical.objective.Coord && fleetHasTransport(contact) {
				score += 8000
			}
			if !hasCritical && game.Distance(main.Coord, contact.Coord) > 20 {
				continue
			}
			if score > bestScore || score == bestScore && contact.FleetID < state.TargetFleetID {
				state.TargetFleetID, state.TargetCoord, bestScore = contact.FleetID, contact.Coord, score
			}
		}
	}
	if state.TargetFleetID == "" && hasCritical && critical.supplies > 0 {
		state.TargetCoord = critical.objective.Coord
	}
	if snapshot.Clock != nil && snapshot.Clock.Night {
		state.Phase = "night"
		return
	}
	if state.Phase == "breakthrough" || state.TargetFleetID == "" {
		return
	}
	distance := game.Distance(main.Coord, state.TargetCoord)
	if distance >= marianasJapanAdvantageDistance && distance <= marianasJapanUSStrikeRadius+marianasJapanStrikeReserve+2 {
		state.Phase = "advantage"
	} else if distance < marianasJapanAdvantageDistance {
		state.Phase = "counterstrike"
	}
}

// marianasJapanCarrierDanger 是航母编队的危险图：每个还记得位置的美军航母大队周围画一个禁入圈，
// 刚看见的按 12 格算，信息越旧圈越小但至少留 6 格。夜间接敌 4 回合就丢失，没有这张图，
// 航母会贴着几回合前的旧位置直接开进对方炮口。except 是当前锁定的打击目标，对它只让到 11 格。
func marianasJapanCarrierDanger(snapshot *Snapshot, memory *Memory, coord, except string) int {
	if memory == nil {
		return 0
	}
	score := 0
	for id, contact := range memory.Contacts {
		if contact.Coord == "" || contact.ContactLevel < 1 {
			continue
		}
		battle := marianasJapanBattleGroup(id, contact.ContactCapitals)
		if !battle && !strings.HasPrefix(id, "CVE") && !fleetHasCarrierContact(game.FleetGroup{ContactCapitals: contact.ContactCapitals}) {
			continue
		}
		age := maxInt(0, snapshot.Turn-contact.LastSeenTurn)
		if age > 48 {
			continue
		}
		radius := marianasJapanCarrierStandoff
		if !battle {
			radius = 9
		} else if id == except {
			radius = marianasJapanCarrierStandoff - 1
		}
		if age > 1 {
			radius = minInt(radius, maxInt(6, marianasJapanCarrierStandoff-age/3))
		}
		distance := game.Distance(coord, estimateContactCoord(contact, snapshot.Turn))
		if distance < radius {
			score += (radius - distance) * 400
		}
	}
	return score
}

func marianasJapanEmergencyTarget(snapshot *Snapshot, target strikeTarget) bool {
	critical, ok := marianasJapanPrimaryObjective(snapshot, true)
	if !ok {
		return false
	}
	if target.coord() == critical.objective.Coord {
		return true
	}
	return target.fleet.FleetID != "" && marianasJapanCarrierCoversObjective(target.fleet, critical)
}

func (s *HeuristicStrategy) marianasJapanStrikeRangeAllows(snapshot *Snapshot, aircraft game.AirUnit, distance int, target strikeTarget) bool {
	if !rangeAllows(aircraft, distance, target.kind()) {
		return false
	}
	margin := marianasJapanStrikeReserve
	if marianasJapanEmergencyTarget(snapshot, target) && (target.fleet.FleetID == "" || target.fleet.ContactLevel >= 4 && target.fleet.ContactStaleTurns == 0) {
		margin = 0
	}
	loadout, ok := botStrikeLoadout(aircraft, target.kind())
	if !ok {
		return false
	}
	radius := game.SortieRangeForTask(aircraft.BaseRange, loadout, "attack") / 2
	return distance <= maxInt(1, radius-margin)
}

func (s *HeuristicStrategy) marianasJapanAnyStrikeAircraftInRange(snapshot *Snapshot, aircraft []game.AirUnit, distance int, target strikeTarget) bool {
	if len(aircraft) == 0 {
		return true
	}
	hasAttacker := false
	for _, item := range aircraft {
		if item.Kind == "fighter" {
			continue
		}
		hasAttacker = true
		if s.marianasJapanStrikeRangeAllows(snapshot, item, distance, target) {
			return true
		}
	}
	if hasAttacker {
		return false
	}
	for _, item := range aircraft {
		if s.marianasJapanStrikeRangeAllows(snapshot, item, distance, target) {
			return true
		}
	}
	return false
}

func (s *HeuristicStrategy) marianasJapanFleetRadius(snapshot *Snapshot, fleetID string, longRangeOnly bool) int {
	fleetByCarrier := carrierFleets(snapshot)
	radius := 0
	for pass := 0; pass < 2; pass++ {
		for _, carrier := range snapshot.Aviation.Carriers {
			if fleetByCarrier[carrier.UnitID] != fleetID {
				continue
			}
			for _, aircraft := range carrier.Aircraft {
				if aircraft.Kind == "fighter" || longRangeOnly && aircraft.BaseRange < 23 {
					continue
				}
				if fleetID == "TG4" && !longRangeOnly && (pass == 0 && aircraft.BaseRange >= 23 || pass == 1 && aircraft.BaseRange < 23) {
					continue
				}
				loadout, ok := botStrikeLoadout(aircraft, game.StrikeTargetShip)
				if ok {
					radius = maxInt(radius, game.SortieRangeForTask(aircraft.BaseRange, loadout, "attack")/2-marianasJapanStrikeReserve)
				}
			}
		}
		if radius > 0 || longRangeOnly || fleetID != "TG4" {
			break
		}
	}
	return radius
}

func (s *HeuristicStrategy) selectMarianasHistoricalJapanStrikeTarget(snapshot *Snapshot, origin string, aircraft []game.AirUnit, role string, fleetsOnly bool) (strikeTarget, bool) {
	if state := s.marianasJapanFlankState(snapshot); state != nil {
		return s.selectMarianasJapanFlankStrikeTarget(snapshot, state, origin, aircraft)
	}
	critical, hasCritical := marianasJapanPrimaryObjective(snapshot, true)
	warning, hasWarning := marianasJapanPrimaryObjective(snapshot, false)
	best := strikeTarget{}
	consider := func(candidate strikeTarget) {
		coord := candidate.coord()
		if coord == "" || origin == "" {
			return
		}
		distance := game.Distance(origin, coord)
		if !nightAllows(snapshot, distance) || !s.marianasJapanAnyStrikeAircraftInRange(snapshot, aircraft, distance, candidate) {
			return
		}
		candidate.score -= distance * 2
		if best.coord() == "" || candidate.score > best.score || candidate.score == best.score && candidate.coord() < best.coord() {
			best = candidate
		}
	}
	for _, fleet := range snapshot.Contacts() {
		if !marianasJapanFreshContact(fleet) {
			continue
		}
		score := s.marianasFleetTargetScore(snapshot, role, fleet)
		if hasCritical && marianasJapanCarrierCoversObjective(fleet, critical) {
			score += 5000000
		}
		if hasCritical && fleet.Coord == critical.objective.Coord && fleetHasTransport(fleet) {
			score += 4000000
			if role == "objective" {
				score += 3000000
			} else if role == "ground" {
				score += 1000000
			}
		}
		if hasWarning && marianasJapanCarrierCoversObjective(fleet, warning) {
			score += 1000000
		}
		if hasWarning && fleet.Coord == warning.objective.Coord && fleetHasTransport(fleet) && role != "main" {
			score += 2000000
		}
		consider(strikeTarget{fleet: fleet, score: score})
	}
	if fleetsOnly {
		return best, best.coord() != ""
	}
	for _, airfield := range snapshot.Airfields {
		if airfield.Coord == "" {
			continue
		}
		if airfield.Faction == snapshot.Faction() {
			supplies := snapshot.EnemyShoreSupplies[airfield.Coord]
			if supplies > 0 {
				score := 10000 + supplies*10
				if hasCritical && airfield.Coord == critical.objective.Coord {
					score += 3500000
				} else if hasWarning && airfield.Coord == warning.objective.Coord {
					score += 1500000
				}
				consider(strikeTarget{airfield: airfield, score: score, supplyClearance: true})
			}
			continue
		}
		if airfield.Type == game.AirfieldSeaplane || airfield.Strength < -5 {
			continue
		}
		consider(strikeTarget{airfield: airfield, score: 45 + airfield.Runways*4 + snapshot.EnemyBaseSupplies[airfield.Coord]*10})
	}
	return best, best.coord() != ""
}

// marianasJapanFlankMemory 返回处于迂回战术下的航母状态机，其他情况返回 nil。
func (s *HeuristicStrategy) marianasJapanFlankState(snapshot *Snapshot) *MarianasHistoricalJapanState {
	memory := s.marianasJapanMemory
	if !s.marianasHistoricalJapanSnapshot(snapshot) || memory == nil || memory.MarianasHistoricalJapan == nil || memory.MarianasHistoricalJapan.Doctrine != "flank" {
		return nil
	}
	return memory.MarianasHistoricalJapan
}

// selectMarianasJapanFlankStrikeTarget 迂回时只打够得着的运输队和护航航母群。
func (s *HeuristicStrategy) selectMarianasJapanFlankStrikeTarget(snapshot *Snapshot, state *MarianasHistoricalJapanState, origin string, aircraft []game.AirUnit) (strikeTarget, bool) {
	if !marianasJapanFlankReady(snapshot, state) || origin == "" {
		return strikeTarget{}, false
	}
	best := strikeTarget{}
	for _, contact := range snapshot.Contacts() {
		transport := fleetHasTransport(contact) || strings.HasPrefix(contact.FleetID, "TRN")
		if contact.Coord == "" || contact.ContactLevel < 2 || contact.ContactStaleTurns > 2 || !transport && !strings.HasPrefix(contact.FleetID, "CVE") {
			continue
		}
		distance := game.Distance(origin, contact.Coord)
		if !nightAllows(snapshot, distance) || !s.marianasJapanAnyStrikeAircraftInRange(snapshot, aircraft, distance, strikeTarget{fleet: contact}) {
			continue
		}
		score := 3000000 - distance*10
		if transport {
			score += 2000000
		}
		if best.coord() == "" || score > best.score || score == best.score && contact.Coord < best.coord() {
			best = strikeTarget{fleet: contact, score: score}
		}
	}
	return best, best.coord() != ""
}
