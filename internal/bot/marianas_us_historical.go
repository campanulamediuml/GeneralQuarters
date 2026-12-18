package bot

import (
	"sort"
	"strings"

	"generalquarters/internal/game"
)

const (
	marianasUSOwnStrikeRadius   = 9
	marianasUSJapanStrikeRadius = 15
	marianasUSSoftLeash         = 12
	marianasUSHardLeash         = 18
	marianasUSFinalLandingTurn  = 320
	marianasUSMinimumMainStrike = 8
	// marianasUSFlankWarnMemory 发现日军迂回迹象后，主力保持守滩头的回合数。
	marianasUSFlankWarnMemory = 48
	// marianasUSSortieMemory 最后一次远程消耗迹象之后，主力继续出击的回合数。
	marianasUSSortieMemory = 18
	// marianasUSSortieProjection 顺来袭方向往外推这么多格，作为搜索的推测位置。
	marianasUSSortieProjection = 8
	// marianasUSSortieLeash 出击时离主目标岛允许的最远距离。
	marianasUSSortieLeash = 34
	// marianasUSSortieCohesion 出击时主力之间允许拉开的最远距离，再远就不往前走了等友队。
	marianasUSSortieCohesion = 4
	// marianasUSSurfaceStandoff 白天和已知敌水面编队保持的距离：航母编队被战列舰贴上来就是一场夜战。
	marianasUSSurfaceStandoff = 8
)

// marianasUSDefendStations 守滩头阵位：三支主力贴着岛链东侧，滩头都在掩护半径内、面朝东南的迂回扇区，
// 关岛东南的日军迂回阵位落在 TF58.2/TF58.4 的打击半径内；不站西南侧，那是日军水面编队夜间突入的航路。
var marianasUSDefendStations = map[string]string{"TF58.1": "2666", "TF58.2": "3563", "TF58.4": "3068"}

// marianasUSFlankSearchFocus 守滩头时的搜索焦点：关岛东南的迂回阵位和南路航线末端。
var marianasUSFlankSearchFocus = []string{"3966", "4062", "3568"}

type marianasUSObjectiveState struct {
	objective        game.Objective
	supplies         int
	completed        bool
	transportPresent bool
	transportAtBeach bool
	ready            bool
	surfaceThreat    bool
	// cleared：岛上的岸炮和跑道已被压制，运输队随时可以进场。
	cleared bool
	// coastal：岛上敌机场剩余岸炮门数之和，决定水面舰艇能不能进驻炮击。
	coastal int
}

func (s *HeuristicStrategy) marianasHistoricalUSSnapshot(snapshot *Snapshot) bool {
	return s.profile.Campaign == "marianas_us" && snapshot.Scenario.ID == "_marianas_historical"
}

func marianasUSFleetCoord(snapshot *Snapshot, fleetID string) string {
	for _, fleet := range snapshot.OwnFleets() {
		if fleet.FleetID == fleetID {
			return fleet.Coord
		}
	}
	return ""
}

func marianasUSIncomingAir(snapshot *Snapshot, coord string, radius int) bool {
	for _, contact := range coralUSEnemyAirContacts(snapshot) {
		if !contact.Returning && enemyAirIsLarge(contact) && game.Distance(contact.Coord, coord) <= radius {
			return true
		}
	}
	return false
}

func marianasUSSurfaceThreat(snapshot *Snapshot, coord string, radius int) (game.FleetGroup, bool) {
	best := game.FleetGroup{}
	bestDistance := 0
	for _, contact := range snapshot.Contacts() {
		if contact.ContactLevel < 2 || contact.ContactStaleTurns > 2 || fleetHasCarrierContact(contact) {
			continue
		}
		distance := game.Distance(contact.Coord, coord)
		if distance > radius {
			continue
		}
		if best.FleetID == "" || distance < bestDistance || distance == bestDistance && contact.FleetID < best.FleetID {
			best, bestDistance = contact, distance
		}
	}
	return best, best.FleetID != ""
}

func (s *HeuristicStrategy) marianasUSAirCover(snapshot *Snapshot, coord string) bool {
	for _, fleet := range snapshot.OwnFleets() {
		carrier, transport, withdrawing := fleetRole(fleet)
		if carrier && !transport && !withdrawing && game.Distance(fleet.Coord, coord) <= 8 {
			return true
		}
	}
	return false
}

func (s *HeuristicStrategy) marianasUSFleetObjective(fleetID string) string {
	assignment := s.assignment(fleetID)
	if assignment.Objective != "" {
		return assignment.Objective
	}
	return assignment.Area
}

func (s *HeuristicStrategy) marianasUSObjectiveStates(snapshot *Snapshot) []marianasUSObjectiveState {
	states := []marianasUSObjectiveState{}
	for _, objective := range snapshot.Objectives {
		if objective.Kind != game.ObjectiveSupplies || objective.Faction != snapshot.Faction() {
			continue
		}
		state := marianasUSObjectiveState{objective: objective, supplies: snapshot.ShoreSupplies[objective.Coord]}
		state.completed = objective.Value > 0 && state.supplies >= objective.Value
		transportCoord := ""
		for _, fleet := range snapshot.OwnFleets() {
			_, transport, withdrawing := fleetRole(fleet)
			if !transport || withdrawing || s.marianasUSFleetObjective(fleet.FleetID) != objective.Coord {
				continue
			}
			state.transportPresent = true
			transportCoord = fleet.Coord
			state.transportAtBeach = state.transportAtBeach || fleet.Coord == objective.Coord
		}
		airfieldReady := true
		state.coastal = 0
		for _, airfield := range snapshot.Airfields {
			if airfield.Coord != objective.Coord || airfield.Faction == snapshot.Faction() {
				continue
			}
			state.coastal += airfield.Coastal
			airfieldReady = airfieldReady && airfield.Coastal == 0 && airfield.Runways <= 1
		}
		state.cleared = airfieldReady
		_, surfaceThreat := marianasUSSurfaceThreat(snapshot, objective.Coord, 4)
		if transportCoord != "" {
			_, transportThreat := marianasUSSurfaceThreat(snapshot, transportCoord, 4)
			surfaceThreat = surfaceThreat || transportThreat
		}
		state.surfaceThreat = surfaceThreat
		incoming := marianasUSIncomingAir(snapshot, objective.Coord, 4)
		if transportCoord != "" {
			incoming = incoming || marianasUSIncomingAir(snapshot, transportCoord, 4)
		}
		state.ready = airfieldReady && s.marianasUSAirCover(snapshot, objective.Coord) && !surfaceThreat && !incoming
		states = append(states, state)
	}
	return states
}

func marianasUSObjectiveUrgency(state marianasUSObjectiveState) int {
	score := state.supplies * 30
	if state.completed {
		score += 20000
	}
	if state.transportAtBeach {
		score += 50000
	}
	if state.ready && !state.completed {
		score += 100000
	}
	if state.surfaceThreat {
		score += 1000000
	}
	return score
}

// marianasUSPrimaryObjective 当前主目标岛：已投送完成的岛排到所有未完成岛之后，
// 否则空袭会一直炸已经打到 -5 的旧岛，下一个岛的岸炮和跑道整局没人碰。
func (s *HeuristicStrategy) marianasUSPrimaryObjective(snapshot *Snapshot) (marianasUSObjectiveState, bool) {
	best := marianasUSObjectiveState{}
	bestScore := 0
	for _, state := range s.marianasUSObjectiveStates(snapshot) {
		score := marianasUSObjectiveUrgency(state)
		if state.completed {
			score -= 1000000
		}
		if best.objective.ID == "" || score > bestScore || score == bestScore && state.objective.Coord < best.objective.Coord {
			best, bestScore = state, score
		}
	}
	return best, best.objective.ID != ""
}

func marianasUSMainFleetIDs(snapshot *Snapshot) []string {
	ids := []string{}
	for _, fleet := range snapshot.OwnFleets() {
		switch fleet.FleetID {
		case "TF58.1", "TF58.2", "TF58.4":
			ids = append(ids, fleet.FleetID)
		}
	}
	sort.Strings(ids)
	return ids
}

func marianasUSLockedTaskTarget(snapshot *Snapshot) (string, bool) {
	for _, task := range snapshot.Aviation.Tasks {
		if task.Kind != "attack" || task.Retired || task.FleetID != "TF58.1" && task.FleetID != "TF58.2" && task.FleetID != "TF58.4" {
			continue
		}
		if target := airTaskTargetFleetID(&task); target != "" {
			return target, true
		}
	}
	return "", false
}

func marianasUSCarrierTargetScore(snapshot *Snapshot, contact game.FleetGroup, objective string) int {
	distance := 999
	for _, fleetID := range marianasUSMainFleetIDs(snapshot) {
		if coord := marianasUSFleetCoord(snapshot, fleetID); coord != "" {
			distance = minInt(distance, game.Distance(coord, contact.Coord))
		}
	}
	score := 1000 - distance
	if fleetHasCarrierContact(contact) {
		score += 1000
	}
	switch contact.FleetID {
	case "TG3":
		score += 5000
	case "TG2":
		score += 4000
	case "TG4":
		score += 2000
		if objective != "" && game.Distance(contact.Coord, objective) <= 10 {
			score += 1500
		}
	}
	return score
}

func (s *HeuristicStrategy) updateMarianasHistoricalUSOperation(snapshot *Snapshot, memory *Memory) {
	if !s.marianasHistoricalUSSnapshot(snapshot) || memory == nil {
		return
	}
	state := memory.MarianasHistoricalUS
	if state == nil {
		state = &MarianasHistoricalUSState{}
		memory.MarianasHistoricalUS = state
	}
	previous := *state
	*state = MarianasHistoricalUSState{Phase: "screen", Posture: "screen", FlankWarnTurn: previous.FlankWarnTurn, SortieCoord: previous.SortieCoord, SortieTurn: previous.SortieTurn}
	if objective, ok := s.marianasUSPrimaryObjective(snapshot); ok {
		state.ObjectiveID = objective.objective.ID
		state.Objective = objective.objective.Coord
	}
	locked, hasLocked := marianasUSLockedTaskTarget(snapshot)
	bestScore := -1 << 30
	for _, contact := range snapshot.Contacts() {
		if !marianasJapanFreshContact(contact) || !fleetHasCarrierContact(contact) {
			continue
		}
		if hasLocked && contact.FleetID == locked {
			state.TargetFleetID = contact.FleetID
			state.TargetCoord = contact.Coord
			break
		}
		score := marianasUSCarrierTargetScore(snapshot, contact, state.Objective)
		if score > bestScore || score == bestScore && contact.FleetID < state.TargetFleetID {
			state.TargetFleetID, state.TargetCoord, bestScore = contact.FleetID, contact.Coord, score
		}
	}
	// 姿态：日军可能绕南路 → 守滩头；日军航母在远程消耗 → 主动出击；否则前出封锁。
	// 明确的远程目标优先于守滩头——朝它推进本身就是在拦截。
	if marianasUSFlankWarning(snapshot, memory) {
		state.FlankWarnTurn = snapshot.Turn
	}
	if state.FlankWarnTurn > 0 && snapshot.Turn-state.FlankWarnTurn <= marianasUSFlankWarnMemory {
		state.Posture = "defend"
	}
	if goal := marianasUSSortieGoal(snapshot, memory, state); goal != "" {
		state.Posture, state.SortieCoord, state.SortieTurn = "sortie", goal, snapshot.Turn
	} else if state.Posture == "screen" && state.SortieCoord != "" && snapshot.Turn-state.SortieTurn <= marianasUSSortieMemory {
		state.Posture = "sortie"
	}
	if snapshot.Clock != nil && snapshot.Clock.Night {
		state.Phase = "night"
		return
	}
	if state.TargetFleetID == "" {
		return
	}
	distance := 999
	for _, fleetID := range marianasUSMainFleetIDs(snapshot) {
		if coord := marianasUSFleetCoord(snapshot, fleetID); coord != "" {
			distance = minInt(distance, game.Distance(coord, state.TargetCoord))
		}
	}
	if distance <= marianasUSOwnStrikeRadius {
		state.Phase = "strike"
	} else if distance <= marianasUSJapanStrikeRadius {
		state.Phase = "close"
	}
}

// marianasUSFlankSector 日军绕到岛链东侧或关岛以南：从这边放出的打击直接落在滩头和运输队上，
// 而美军朝西的搜索扇面看不到。
func marianasUSFlankSector(coord string) bool {
	row, col, err := game.ParseCoord(coord)
	if err != nil {
		return false
	}
	return col >= 65 || row >= 36 && col >= 60
}

// marianasUSMainCarrierContact 识别日军主力航母编队（护航航母不算）。
func marianasUSMainCarrierContact(id string, capitals []string) bool {
	if strings.HasPrefix(id, "CVE") {
		return false
	}
	return strings.HasPrefix(id, "TG2") || strings.HasPrefix(id, "TG3") || fleetHasCarrierContact(game.FleetGroup{ContactCapitals: capitals})
}

// marianasUSFlankWarning 日军迂回的迹象：有敌舰出现在迂回扇区，或者大编队空袭从东南方向进来。
func marianasUSFlankWarning(snapshot *Snapshot, memory *Memory) bool {
	for _, contact := range snapshot.Contacts() {
		if contact.ContactLevel >= 2 && marianasUSFlankSector(contact.Coord) {
			return true
		}
	}
	for _, contact := range memory.Contacts {
		if contact.Coord == "" || contact.ContactLevel < 2 || snapshot.Turn-contact.LastSeenTurn > marianasUSFlankWarnMemory {
			continue
		}
		if marianasUSFlankSector(estimateContactCoord(contact, snapshot.Turn)) {
			return true
		}
	}
	for _, air := range coralUSEnemyAirContacts(snapshot) {
		if !air.Returning && enemyAirIsLarge(air) && marianasUSFlankSector(air.Coord) {
			return true
		}
	}
	return false
}

// marianasUSNearestMainDistance 主力航母编队到 coord 的最近距离。
func marianasUSNearestMainDistance(snapshot *Snapshot, coord string) int {
	distance := 999
	for _, fleetID := range marianasUSMainFleetIDs(snapshot) {
		if own := marianasUSFleetCoord(snapshot, fleetID); own != "" {
			distance = minInt(distance, game.Distance(own, coord))
		}
	}
	return distance
}

// marianasUSSortieGoal 日军远程消耗的迹象：锁定目标或记忆里的日军航母在 15 格外。返回主力该推进过去的位置。
// 只凭空袭来袭方向不调动航母——空袭发现时日军航母早已移位，顺着方向摸黑推过去撞上的是潜艇线和水面编队；
// 来袭方向只用来引导侦察（见 marianasUSRaidSearchFocus）。
func marianasUSSortieGoal(snapshot *Snapshot, memory *Memory, state *MarianasHistoricalUSState) string {
	if state.TargetFleetID != "" && marianasUSNearestMainDistance(snapshot, state.TargetCoord) > marianasUSJapanStrikeRadius {
		return state.TargetCoord
	}
	best, bestDistance := "", 0
	for id, contact := range memory.Contacts {
		if contact.Coord == "" || contact.ContactLevel < 2 || snapshot.Turn-contact.LastSeenTurn > 12 || !marianasUSMainCarrierContact(id, contact.ContactCapitals) {
			continue
		}
		coord := estimateContactCoord(contact, snapshot.Turn)
		distance := marianasUSNearestMainDistance(snapshot, coord)
		if distance <= marianasUSJapanStrikeRadius {
			continue
		}
		if best == "" || distance < bestDistance || distance == bestDistance && coord < best {
			best, bestDistance = coord, distance
		}
	}
	return best
}

// marianasUSRaidSearchFocus 来袭的大编队再往外推几格：空袭编队是从航母飞过来的，
// 它现在的位置和航母之间还隔着一段，顺着这个方向搜索。
func marianasUSRaidSearchFocus(snapshot *Snapshot) []string {
	focus := []string{}
	for _, air := range coralUSEnemyAirContacts(snapshot) {
		if air.Returning || !enemyAirIsLarge(air) || air.Coord == "" {
			continue
		}
		nearest, nearestDistance := "", 0
		for _, fleet := range snapshot.OwnFleets() {
			_, _, withdrawing := fleetRole(fleet)
			if withdrawing || fleet.Coord == "" {
				continue
			}
			if distance := game.Distance(fleet.Coord, air.Coord); nearest == "" || distance < nearestDistance || distance == nearestDistance && fleet.Coord < nearest {
				nearest, nearestDistance = fleet.Coord, distance
			}
		}
		if nearest != "" {
			focus = append(focus, marianasUSProject(nearest, air.Coord))
		}
	}
	sort.Strings(focus)
	return focus
}

// marianasUSProject 从 along 来袭方向再往外推几格。
func marianasUSProject(from, toward string) string {
	heading := headingBetween(from, toward)
	coord := toward
	for step := 0; step < marianasUSSortieProjection; step++ {
		next := stepHeading(coord, heading)
		if next == "" {
			break
		}
		coord = next
	}
	return coord
}

func marianasUSOperationTarget(snapshot *Snapshot, memory *Memory) (strikeTarget, bool) {
	if memory == nil || memory.MarianasHistoricalUS == nil {
		return strikeTarget{}, false
	}
	state := memory.MarianasHistoricalUS
	if state.TargetFleetID != "" {
		for _, contact := range snapshot.Contacts() {
			if contact.FleetID == state.TargetFleetID && contact.Coord != "" && contact.ContactStaleTurns <= 2 {
				return strikeTarget{fleet: contact}, true
			}
		}
	}
	if state.TargetCoord != "" {
		return strikeTarget{airfield: game.Airfield{Coord: state.TargetCoord}}, true
	}
	return strikeTarget{}, false
}

// marianasUSLeashPenalty 离责任岛超过 leash 的部分每格罚分；出击时 leash 放宽。
func marianasUSLeashPenalty(coord, objective string, leash int) int {
	if objective == "" {
		return 0
	}
	return maxInt(0, game.Distance(coord, objective)-leash) * 40
}

func marianasUSReconBatch(aircraft []game.AirUnit) []game.AirUnit {
	dive := []game.AirUnit{}
	for _, item := range aircraft {
		if item.Kind == "dive_bomber" && item.BombCapable {
			dive = append(dive, item)
		}
	}
	if len(dive) > 0 {
		aircraft = dive
	}
	byStatus := map[string][]game.AirUnit{}
	for _, item := range aircraft {
		key := item.Status
		if item.Loadout == game.LoadoutBombTank && item.LoadoutManual {
			key += "|armed"
		}
		byStatus[key] = append(byStatus[key], item)
	}
	for _, status := range []string{"ready", "deck", "service", "hangar"} {
		for _, suffix := range []string{"|armed", ""} {
			group := byStatus[status+suffix]
			if len(group) == 0 {
				continue
			}
			sort.Slice(group, func(i, j int) bool { return group[i].ID < group[j].ID })
			return group[:minInt(2, len(group))]
		}
	}
	return nil
}

func marianasUSArmedReconLoadout(snapshot *Snapshot, ids []string) []game.Order {
	selected := map[string]bool{}
	for _, id := range ids {
		selected[id] = true
	}
	armed := []string{}
	for _, carrier := range snapshot.Aviation.Carriers {
		for _, aircraft := range carrier.Aircraft {
			if !selected[aircraft.ID] || aircraft.Kind != "dive_bomber" || !aircraft.BombCapable || aircraft.Seaplane {
				continue
			}
			loadout, ok := botStrikeLoadout(aircraft, game.StrikeTargetShip)
			if !ok || loadout != game.LoadoutBombTank {
				continue
			}
			if aircraft.Loadout == game.LoadoutBombTank && aircraft.LoadoutManual {
				continue
			}
			armed = append(armed, aircraft.ID)
		}
	}
	if len(armed) == 0 {
		return nil
	}
	sort.Strings(armed)
	return []game.Order{{Type: "SET_LOADOUT", AircraftIDs: armed, Loadout: string(game.LoadoutBombTank)}}
}

func marianasHistoricalUSRationale(state *MarianasHistoricalUSState) string {
	if state == nil {
		return "保持登陆掩护和西侧侦察"
	}
	switch state.Phase {
	case "close":
		return "主力快速接近日军远程航母，避免停留在10–15 hex窗口"
	case "strike":
		return "主力集中攻击TG3/TG2，内层舰队继续掩护登陆"
	case "night":
		return "停止远洋追击，TF58.7拦截夜间突入运输区的水面舰队"
	}
	switch state.Posture {
	case "defend":
		return "日军可能绕南路迂回，主力回守马里亚纳滩头，搜索转向东南"
	case "sortie":
		return "日军航母在远程消耗，主力主动出击逼近"
	}
	return "主力前出封锁，运输队等待岛屿压制与空中掩护"
}
