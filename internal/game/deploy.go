package game

import (
	"fmt"
	"sort"
)

// —— 开局部署阶段（deploy）——
//
// 剧本可以给每个阵营划一个部署区（锚点 hex + 半径）。开局时舰队在区内随机出生，
// 双方各自把舰队拖到满意的位置、整编/拆分完毕，都点"部署完毕"之后才进第 1 回合。
// 部署阶段不算回合：没有冷却、不触发搜索、也不消耗 RNG 之外的东西。

const (
	PhaseDeploy = "deploy"
	PhaseBattle = "battle"
)

// InDeployPhase 判断当前是否还在开局部署阶段。老存档没有 phase 字段，按正常对局处理。
func InDeployPhase(state State) bool { return state.Phase == PhaseDeploy }

// InEntryDeployment 是战斗中的单方部署：只有该阵营的操作切到摆船，回合计时和对手视图不变。
func InEntryDeployment(state State, faction string) bool {
	return len(state.EntryDeployments[faction]) > 0
}

func EntryTurnLocked(state State, faction string) bool {
	return state.Phase != PhaseDeploy && state.Turn > 0 && state.EntryCompletedTurns[faction] == state.Turn
}

func IsEnteringUnit(state State, unitID string) bool {
	for _, faction := range []string{"A", "B"} {
		for _, id := range state.EntryDeployments[faction] {
			if id == unitID {
				return true
			}
		}
	}
	return false
}

func unitDeploying(state State, unit *Unit) bool {
	return unit != nil && (InDeployPhase(state) || IsEnteringUnit(state, unit.ID))
}

// separateReserveDeployments 复用开局单位实例化与校验，再把待命部队移出正式战场。
func separateReserveDeployments(state *State, scenario ScenarioDefinition) {
	reserveIDs := map[string]bool{}
	for _, deployment := range scenario.Deployments {
		if deployment.Reserve {
			reserveIDs[deployment.ID] = true
		}
	}
	if len(reserveIDs) == 0 {
		return
	}
	state.ReserveUnits = map[string]*Unit{}
	state.ReserveAircraft = map[string]*AirUnit{}
	for id := range reserveIDs {
		if unit := state.Units[id]; unit != nil {
			state.ReserveUnits[id] = unit
			delete(state.Units, id)
		}
	}
	for id, aircraft := range state.Aircraft {
		if reserveIDs[aircraft.CarrierID] {
			state.ReserveAircraft[id] = aircraft
			delete(state.Aircraft, id)
		}
	}
}

func BeginEntryDeployment(state *State, faction string) []EngineEvent {
	ids := []string{}
	for id, unit := range state.ReserveUnits {
		if unit.Faction == faction {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	if len(ids) == 0 || InEntryDeployment(*state, faction) {
		return nil
	}
	if state.Units == nil {
		state.Units = map[string]*Unit{}
	}
	if state.Aircraft == nil {
		state.Aircraft = map[string]*AirUnit{}
	}
	if state.EntryDeployments == nil {
		state.EntryDeployments = map[string][]string{}
	}
	state.EntryDeployments[faction] = ids
	for _, id := range ids {
		unit := state.ReserveUnits[id]
		unit.Moved = false
		unit.MoveCooldown = 0
		unit.WindPoints = 0
		unit.CyclePos = 0
		state.Units[id] = unit
		delete(state.ReserveUnits, id)
	}
	for id, aircraft := range state.ReserveAircraft {
		if aircraft.Faction == faction {
			if carrier := state.Units[aircraft.CarrierID]; carrier != nil && IsEnteringUnit(*state, carrier.ID) {
				state.Aircraft[id] = aircraft
				delete(state.ReserveAircraft, id)
			}
		}
	}
	EnsureAviation(state)
	RefreshDeckLengths(state)
	return []EngineEvent{{Type: "entry_deployment_started", Audience: faction, Text: fmt.Sprintf("%s进入部署区，调整位置后请确认进场", entryFleetNames(*state, faction, ids))}}
}

func ConfirmEntryDeployment(state *State, faction string) []EngineEvent {
	ids := state.EntryDeployments[faction]
	if len(ids) == 0 {
		return nil
	}
	names := entryFleetNames(*state, faction, ids)
	delete(state.EntryDeployments, faction)
	if !InDeployPhase(*state) {
		if state.EntryCompletedTurns == nil {
			state.EntryCompletedTurns = map[string]int{}
		}
		state.EntryCompletedTurns[faction] = state.Turn
	}
	RefreshDeckLengths(state)
	events := []EngineEvent{{Type: "entry_deployment_confirmed", Audience: faction, Text: names + "完成进场部署"}}
	if InDeployPhase(*state) {
		if state.EntryNotice || state.EntryContactLevel > 0 {
			if state.PendingEntryNotices == nil {
				state.PendingEntryNotices = map[string]bool{}
			}
			state.PendingEntryNotices[faction] = true
		}
		return events
	}
	if state.EntryContactLevel > 0 {
		events = append(events, revealEntryContacts(state, faction, state.EntryContactLevel)...)
	}
	if state.EntryNotice {
		events = append(events, entryNoticeEvent(*state, faction))
	}
	return events
}

func revealEntryContacts(state *State, enteringFaction string, level int) []EngineEvent {
	if level <= 0 {
		return nil
	}
	observer := opposingFaction(enteringFaction)
	groups := map[string][]Unit{}
	for _, unit := range state.Units {
		if unit != nil && unit.Faction == enteringFaction {
			groups[FleetKey(unit)] = append(groups[FleetKey(unit)], *unit)
		}
	}
	for _, fleetID := range sortedFleetIDs(groups) {
		members := groups[fleetID]
		sort.Slice(members, func(i, j int) bool { return members[i].ID < members[j].ID })
		contact := upsertContact(state, observer, fleetID, members)
		if contact.Level < level {
			contact.Level = level
		}
		state.IntelRaised[observer+"|"+fleetID] = true
		contact.DisplayCoord = projectedIntelCoord(*contact)
	}
	if len(groups) == 0 {
		return nil
	}
	return []EngineEvent{{Type: "entry_contacts_reported", Audience: observer,
		Text: fmt.Sprintf("情报通报：获得%d支%s舰队的%d级情报，位置存在误差，编成不明", len(groups), factionLabel(*state, enteringFaction), level)}}
}

func entryNoticeEvent(state State, enteringFaction string) EngineEvent {
	detail := "具体位置与编成不明，请组织侦察"
	if state.EntryContactLevel > 0 {
		detail = "概略方位已标入敌情图，具体编成不明，请组织侦察确认"
	}
	return EngineEvent{
		Type:     "enemy_entry_reported",
		Audience: opposingFaction(enteringFaction),
		Text:     fmt.Sprintf("情报通报：%s舰队已进入作战海域，%s", factionLabel(state, enteringFaction), detail),
	}
}

func entryFleetNames(state State, faction string, ids []string) string {
	idSet := map[string]bool{}
	for _, id := range ids {
		idSet[id] = true
	}
	fleetSet := map[string]string{}
	for id := range idSet {
		unit := state.Units[id]
		if unit == nil || unit.Faction != faction {
			continue
		}
		name := unit.FleetName
		if name == "" {
			name = FleetKey(unit)
		}
		fleetSet[FleetKey(unit)] = name
	}
	names := []string{}
	for _, name := range fleetSet {
		names = append(names, name)
	}
	sort.Strings(names)
	result := ""
	for index, name := range names {
		if index > 0 {
			result += "、"
		}
		result += name
	}
	return result
}

// EntryDeploymentView 只投影己方待命或正在进场的舰队；对手拿不到任何待命编成。
func EntryDeploymentView(state State, faction string) map[string]any {
	deploying := InEntryDeployment(state, faction)
	entering := map[string]bool{}
	for _, id := range state.EntryDeployments[faction] {
		entering[id] = true
	}
	fleets := map[string]map[string]any{}
	available := false
	collect := func(unit *Unit) {
		if unit == nil || unit.Faction != faction {
			return
		}
		fleetID := FleetKey(unit)
		name := unit.FleetName
		if name == "" {
			name = fleetID
		}
		fleet := fleets[fleetID]
		if fleet == nil {
			fleet = map[string]any{"fleet_id": fleetID, "name": name, "ships": 0}
			fleets[fleetID] = fleet
		}
		fleet["ships"] = fleet["ships"].(int) + 1
	}
	if deploying {
		for id := range entering {
			collect(state.Units[id])
		}
	} else {
		for _, unit := range state.ReserveUnits {
			if unit.Faction == faction {
				available = true
				collect(unit)
			}
		}
	}
	fleetList := []map[string]any{}
	for _, fleet := range fleets {
		fleetList = append(fleetList, fleet)
	}
	sort.Slice(fleetList, func(i, j int) bool { return fleetList[i]["fleet_id"].(string) < fleetList[j]["fleet_id"].(string) })
	return map[string]any{"available": available, "deploying": deploying, "locked": EntryTurnLocked(state, faction), "fleets": fleetList}
}

func validateBeginEntry(state State, faction string) error {
	if InEntryDeployment(state, faction) {
		return fmt.Errorf("进场舰队正在部署，请先确认进场")
	}
	for _, unit := range state.ReserveUnits {
		if unit.Faction == faction {
			return nil
		}
	}
	return fmt.Errorf("当前没有等待进场的舰队")
}

func validateConfirmEntry(state State, faction string) error {
	if !InEntryDeployment(state, faction) {
		return fmt.Errorf("当前没有正在部署的进场舰队")
	}
	return ValidateDeploySpacing(state, faction)
}

func deployMinCarrierDistance(state State, faction string) int {
	if state.DeployMinCarrierDistance == nil {
		return 0
	}
	return state.DeployMinCarrierDistance[faction]
}

func deployCarrierFleets(state State, faction string) map[string]struct {
	coord string
	name  string
} {
	fleets := map[string]struct {
		coord string
		name  string
	}{}
	for _, unit := range state.Units {
		if unit == nil || unit.Faction != faction || unit.Strength <= 0 || !isCarrierType(unit.Type) {
			continue
		}
		fleetID := FleetKey(unit)
		if _, exists := fleets[fleetID]; exists {
			continue
		}
		name := unit.FleetName
		if name == "" {
			name = fleetID
		}
		fleets[fleetID] = struct {
			coord string
			name  string
		}{coord: unit.Coord, name: name}
	}
	return fleets
}

func deployCoordViolatesCarrierSpacing(state State, unit *Unit, coord string) bool {
	if unit == nil {
		return false
	}
	minDist := deployMinCarrierDistance(state, unit.Faction)
	if minDist <= 0 {
		return false
	}
	fleetID := FleetKey(unit)
	if !IsCarrier(unit) && !FleetHasCarrier(state, fleetID) {
		return false
	}
	for otherID, info := range deployCarrierFleets(state, unit.Faction) {
		if otherID == fleetID || info.coord == "" {
			continue
		}
		if Distance(coord, info.coord) < minDist {
			return true
		}
	}
	return false
}

// ValidateDeploySpacing 检查某阵营所有含航母编队是否满足剧本要求的最小分散部署间距。
func ValidateDeploySpacing(state State, faction string) error {
	minDist := deployMinCarrierDistance(state, faction)
	if minDist <= 0 {
		return nil
	}
	fleets := deployCarrierFleets(state, faction)
	ids := make([]string, 0, len(fleets))
	for id := range fleets {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for i := 0; i < len(ids); i++ {
		left := fleets[ids[i]]
		for j := i + 1; j < len(ids); j++ {
			right := fleets[ids[j]]
			if left.coord == "" || right.coord == "" {
				continue
			}
			if d := Distance(left.coord, right.coord); d < minDist {
				return fmt.Errorf("分散部署限制：己方航母编队间距须至少 %d hex（当前 %s 与 %s 仅相距 %d hex）", minDist, left.name, right.name, d)
			}
		}
	}
	return nil
}

func entryOrderAllowed(orderType string) bool {
	switch orderType {
	case "SET_MOVE", "CLEAR_MOVE", "MERGE_FLEET", "REORGANIZE_HEX", "SPLIT_FLEET", "CONFIRM_ENTRY":
		return true
	}
	return false
}

// deployZoneOf 取某个阵营的部署区。
func deployZoneOf(zones []DeployZone, faction string) *DeployZone {
	for index := range zones {
		if zones[index].Faction == faction {
			return &zones[index]
		}
	}
	return nil
}

// deployZonesFor 取某阵营的全部通用部署区。
func deployZonesFor(zones []DeployZone, faction string) []DeployZone {
	result := make([]DeployZone, 0, len(zones))
	for _, zone := range zones {
		if zone.Faction == faction {
			result = append(result, zone)
		}
	}
	return result
}

func deployZonesForGroup(zones []DeployZone, faction, group string) []DeployZone {
	result := make([]DeployZone, 0, len(zones))
	for _, zone := range zones {
		if zone.Faction == faction && (group == "" || zone.Group == group) {
			result = append(result, zone)
		}
	}
	return result
}

// DeployZoneFor 取某阵营的部署区（状态里存的那份）。
func DeployZoneFor(state State, faction string) *DeployZone {
	return deployZoneOf(state.DeployZones, faction)
}

// zoneCoords 把部署区展开成候选 hex：六边形距离 <= 半径，且按舰种规则可以进入。
// airfieldCoords 由调用方给：新开局时机场还没实例化，只能用剧本里的坐标表。
func zoneCoords(gameMap MapDefinition, zone DeployZone, carrierFleet bool, airfieldCoords map[string]bool) []string {
	if _, _, err := ParseCoord(zone.Anchor); err != nil {
		return nil
	}
	radius := zone.Radius
	if radius < 0 {
		radius = 0
	}
	candidates := []string{}
	for row := 1; row <= gameMap.Rows; row++ {
		for col := 1; col <= gameMap.Cols; col++ {
			coord := Coord(row, col)
			if Distance(zone.Anchor, coord) > radius {
				continue
			}
			if !fleetTerrainAllowsEntry(gameMap, coord, carrierFleet, airfieldCoords[coord]) {
				continue
			}
			candidates = append(candidates, coord)
		}
	}
	return candidates
}

// DeployZoneCoords 是运行期版本：机场已经实例化，直接从状态里取机场格。
func DeployZoneCoords(state State, zone DeployZone, carrierFleet bool) []string {
	airfieldCoords := make(map[string]bool, len(state.Airfields))
	for _, airfield := range state.Airfields {
		airfieldCoords[airfield.Coord] = true
	}
	return zoneCoords(state.Map, zone, carrierFleet, airfieldCoords)
}

// DeployMoves 是部署阶段的"可落点"：区内所有能进的格子，不要求相邻，也不看冷却。
// 前端把它当成 legal_moves 用——部署时整片部署区都是拖拽目标。
func DeployMoves(state State, unit *Unit) []string {
	if unit == nil {
		return nil
	}
	fleetID := FleetKey(unit)
	for _, member := range state.Units {
		if FleetKey(member) == fleetID && member.DeployFixed {
			return nil
		}
	}
	zones := deployZonesForGroup(state.DeployZones, unit.Faction, unit.DeployZoneGroup)
	if len(zones) == 0 {
		return nil
	}
	carrierFleet := IsCarrier(unit) || FleetHasCarrier(state, FleetKey(unit))
	occupied := map[string]bool{}
	for _, other := range state.Units {
		if other != nil && other.Faction == unit.Faction && FleetKey(other) != fleetID && other.Coord != "" {
			occupied[other.Coord] = true
		}
	}
	moves := []string{}
	seen := map[string]bool{}
	for _, zone := range zones {
		for _, coord := range DeployZoneCoords(state, zone, carrierFleet) {
			if !seen[coord] {
				if occupied[coord] {
					continue
				}
				if carrierFleet && deployCoordViolatesCarrierSpacing(state, unit, coord) {
					continue
				}
				moves = append(moves, coord)
				seen[coord] = true
			}
		}
	}
	return moves
}

// ApplyDeployMove 是部署阶段的移动：整支舰队列瞬移到目标格，
// 不产生移动冷却、不触发搜索与停留计时（这些都是开战之后才有的东西）。
func ApplyDeployMove(state *State, order Order) []EngineEvent {
	leader := state.Units[order.UnitID]
	if leader == nil {
		return nil
	}
	if inBounds(state.Map, order.Coord) == false {
		return nil
	}
	target := ""
	for _, coord := range DeployMoves(*state, leader) {
		if coord == order.Coord {
			target = coord
			break
		}
	}
	if target == "" {
		return nil
	}
	fleetID := FleetKey(leader)
	moved := 0
	for _, unit := range state.Units {
		if unit.Faction != leader.Faction || FleetKey(unit) != fleetID {
			continue
		}
		unit.Heading = headingBetween(unit.Coord, target)
		unit.Coord = target
		unit.Moved = false
		unit.MoveCooldown = 0
		unit.WindPoints = 0
		unit.CyclePos = 0
		moved++
	}
	if moved == 0 {
		return nil
	}
	name := leader.FleetName
	if name == "" {
		name = leader.Name
	}
	return []EngineEvent{{Type: "unit_deployed", Audience: leader.Faction, Text: fmt.Sprintf("%s在%s完成部署", name, target)}}
}

// StartBattle 结束部署阶段：清掉部署期间留下的冷却与停留计时，进入第 1 回合。
// 部署时的整编会把舰队锁 3 回合，那些锁必须在这里抹掉，否则开局第一回合动弹不得。
func StartBattle(state *State) []EngineEvent {
	if !InDeployPhase(*state) {
		return nil
	}
	state.Phase = PhaseBattle
	for _, unit := range state.Units {
		unit.Moved = false
		unit.MoveCooldown = 0
		unit.WindPoints = 0
		unit.CyclePos = 0
	}
	state.FleetStays = map[string]string{}
	state.FleetSessions = map[string]int{}
	state.HeadingChanged = map[string]bool{}
	RefreshDeckLengths(state)
	// 潜艇从部署状态转入隐蔽巡逻：谁没摆好就随机补位，再各自掷 1d6 决定第一次巡逻的回合。
	events := StartSubmarines(state)
	events = append(events, EngineEvent{Type: "battle_start", Audience: "all", Text: "双方部署完毕，第 1 回合开始"})
	for _, faction := range []string{"A", "B"} {
		if state.PendingEntryNotices[faction] {
			if state.EntryContactLevel > 0 {
				events = append(events, revealEntryContacts(state, faction, state.EntryContactLevel)...)
			}
			if state.EntryNotice {
				events = append(events, entryNoticeEvent(*state, faction))
			}
		}
	}
	state.PendingEntryNotices = nil
	return events
}

// DeployZoneView 把部署区投影给前端：锚点、半径，以及行优先的格位串（'1' = 区内可下水的格）。
// 部署阶段之外返回空视图，但字段形状保持一致——补丁按字段 diff，字段忽有忽无会让客户端难合并。
func DeployZoneView(state State, faction string) map[string]any {
	view := map[string]any{"anchor": "", "radius": 0, "cells": ""}
	if !InDeployPhase(state) && !InEntryDeployment(state, faction) {
		return view
	}
	zones := deployZonesFor(state.DeployZones, faction)
	if len(zones) == 0 {
		return view
	}
	rows, cols := state.Map.Rows, state.Map.Cols
	cells := make([]byte, rows*cols)
	for index := range cells {
		cells[index] = '0'
	}
	// 多区剧本：把该阵营所有部署区的可落点并成一张高亮图。
	allCoords := []string{}
	for _, zone := range zones {
		allCoords = append(allCoords, DeployZoneCoords(state, zone, false)...)
	}
	for _, coord := range allCoords {
		row, col, err := ParseCoord(coord)
		if err != nil || row < 1 || row > rows || col < 1 || col > cols {
			continue
		}
		cells[(row-1)*cols+(col-1)] = '1'
	}
	view["anchor"] = zones[0].Anchor
	view["radius"] = zones[0].Radius
	view["cells"] = string(cells)
	return view
}

// deployOrderAllowed 是部署阶段允许的命令：只调整部署，不能开火、侦察、起降。
func deployOrderAllowed(orderType string) bool {
	switch orderType {
	case "SET_MOVE", "CLEAR_MOVE", "MERGE_FLEET", "REORGANIZE_HEX", "SPLIT_FLEET", "DEPLOY_SUB", "BEGIN_ENTRY", "CONFIRM_ENTRY":
		return true
	}
	return false
}
