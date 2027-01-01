package game

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// AirfieldContact 是侦察发现的敌方机场（只上报类型与跑道数，不返回防空和燃料等细节）。
type AirfieldContact struct {
	ID               string       `json:"id"`
	Name             string       `json:"name"`
	Faction          string       `json:"faction"`
	Coord            string       `json:"coord"`
	Type             AirfieldType `json:"type"`
	Picture          string       `json:"picture"`
	Runways          int          `json:"runways"`
	MaxRunways       int          `json:"max_runways"`
	Strength         int          `json:"strength"`
	MaxStrength      int          `json:"max_strength"`
	Radar            bool         `json:"radar"`
	HeavyAA          float64      `json:"heavy_aa"`
	LightAA          float64      `json:"light_aa"`
	Coastal          int          `json:"coastal"`
	CoastalCaliber   float64      `json:"coastal_caliber"`
	CoastalFortified bool         `json:"coastal_fortified,omitempty"`
	HangarUsed       int          `json:"hangar_used"`
	// EnemySupplies 是敌方卸在这个机场上的滩头物资：只要有货，维修就停摆。
	EnemySupplies int `json:"enemy_supplies"`
	// Supplies 是机场所属方囤在这格上的物资（补给基地的存货）：炮击和空袭与跑道、岸炮一起摇落点。
	Supplies       int    `json:"supplies"`
	ContactLevel   int    `json:"contact_level"`
	ObservedTurn   int    `json:"observed_turn,omitempty"`
	StaleTurns     int    `json:"stale_turns,omitempty"`
	BDAPending     bool   `json:"bda_pending,omitempty"`
	ObservedStatus string `json:"observed_status,omitempty"`
}

// setAirfieldContact 记录/刷新敌方机场情报；每次侦察拍回当前最新快照并清除 BDA 待核实角标。
func setAirfieldContact(state *State, observer string, airfield *Airfield) {
	if state.AirfieldContacts == nil {
		state.AirfieldContacts = map[string]map[string]*AirfieldContact{}
	}
	if state.AirfieldContacts[observer] == nil {
		state.AirfieldContacts[observer] = map[string]*AirfieldContact{}
	}
	contact := state.AirfieldContacts[observer][airfield.ID]
	if contact == nil {
		contact = &AirfieldContact{ID: airfield.ID, Faction: airfield.Faction}
		state.AirfieldContacts[observer][airfield.ID] = contact
	}
	if contact.ContactLevel < 4 {
		contact.ContactLevel++
	}
	snapshotAirfieldForContact(*state, airfield, contact)
}

// refreshAirfieldContactBDA 在侦察机飞过或水面舰近距目视敌方机场时刷新 BDA 快照，
// 仅当之前存在待核实战损（BDAPending）或尚未侦察过时返回 BDA 战报事件。
func refreshAirfieldContactBDA(state *State, observer string, airfield *Airfield, source string) []EngineEvent {
	if state == nil || observer == "" || airfield == nil || airfield.Faction == observer {
		return nil
	}
	wasPending := false
	if existing := state.AirfieldContacts[observer][airfield.ID]; existing != nil {
		wasPending = existing.BDAPending
	}
	setAirfieldContact(state, observer, airfield)
	if !wasPending {
		return nil
	}
	status := airfieldStatusLabel(airfield.Strength, airfield.MaxStrength, airfield.Runways)
	return []EngineEvent{{
		Type:     "airfield_bda",
		Audience: observer,
		Text:     fmt.Sprintf("%s复查敌方%s（%s）：可用跑道%d/%d，岸炮%d门，状态：%s", source, airfield.Name, airfield.Coord, airfieldOperatingLanes(airfield), airfield.Runways, airfield.Coastal, status),
	}}
}

// discoverEnemyAirfields 让侦察算子在每个距离圈上尝试发现敌方机场：
// 机场位于本圈、落在侦察扇面内时有 30% 基础发现率，发现后情报等级 +1。
func discoverEnemyAirfields(state *State, aircraft *AirfieldAirUnit, ring int) []EngineEvent {
	events := []EngineEvent{}
	if aircraft.Heading == "" || ring < 1 {
		return events
	}
	axis, ok := reconHeadings[strings.ToUpper(aircraft.Heading)]
	if !ok {
		return events
	}
	originRow, originCol, err := ParseCoord(aircraft.OriginCoord)
	if err != nil {
		return events
	}
	originX, originY := hexCenter(originRow, originCol)
	for _, id := range sortedAirfieldIDs(*state) {
		airfield := state.Airfields[id]
		if airfield == nil || airfield.Faction == aircraft.Faction || Distance(aircraft.OriginCoord, airfield.Coord) != ring {
			continue
		}
		row, col, err := ParseCoord(airfield.Coord)
		if err != nil {
			continue
		}
		x, y := hexCenter(row, col)
		if !sectorIntersectsHex(sectorPoint{x - originX, y - originY}, axis, float64(aircraft.SectorWidth)) {
			continue
		}
		if probabilityRoll(&state.RNGState) >= 30 {
			continue
		}
		setAirfieldContact(state, aircraft.Faction, airfield)
		events = append(events, EngineEvent{Type: "airfield_discovered", Audience: aircraft.Faction, Text: fmt.Sprintf("第%d圈发现敌方机场%s（%s，%d条跑道）", ring, airfield.Name, airfield.Coord, airfield.Runways)})
	}
	return events
}

// VisibleAirfields 返回当前阵营能看到的机场：
//   - 己方机场与终局视图始终返回 100% 实时真值；
//   - 敌方机场在启用 BDA 迷雾的对局中冻结在上一次侦察/目视拍图的快照，空袭/岸轰后挂 BDAPending，
//     需补充侦察飞过或舰船近距目视才会刷新最新跑道/岸炮/驻机/存货状态。
func VisibleAirfields(state State, faction string) []AirfieldContact {
	result := []AirfieldContact{}
	fog := bdaFogEnabled(state) && state.Outcome == nil
	for _, id := range sortedAirfieldIDs(state) {
		airfield := state.Airfields[id]
		if airfield.Faction == faction || !fog {
			base := AirfieldContact{ContactLevel: 1}
			if airfield.Faction == faction {
				base.ContactLevel = 4
			} else if scouted := state.AirfieldContacts[faction][id]; scouted != nil {
				base = *scouted
			}
			view := airfieldContactView(state, airfield, base)
			view.ObservedStatus = airfieldStatusLabel(airfield.Strength, airfield.MaxStrength, airfield.Runways)
			result = append(result, view)
			continue
		}
		scouted := state.AirfieldContacts[faction][id]
		if scouted == nil {
			view := defaultEnemyAirfieldSnapshot(airfield)
			// 我方自己在敌方机场滩头卸载的物资，我方自己掌握。
			view.EnemySupplies = enemySuppliesAt(state, airfield)
			result = append(result, view)
			continue
		}
		view := *scouted
		view.ID = airfield.ID
		view.Name = airfield.Name
		view.Faction = airfield.Faction
		view.Coord = airfield.Coord
		view.Type = NormalizeAirfieldType(airfield.Type)
		view.Picture = airfield.PictureOrDefault()
		view.MaxRunways = airfield.Runways
		view.MaxStrength = airfield.MaxStrength
		view.EnemySupplies = enemySuppliesAt(state, airfield)
		if view.ObservedTurn > 0 && state.Turn >= view.ObservedTurn {
			view.StaleTurns = state.Turn - view.ObservedTurn
		}
		if view.ObservedStatus == "" {
			view.ObservedStatus = airfieldStatusLabel(view.Strength, view.MaxStrength, view.MaxRunways)
		}
		result = append(result, view)
	}
	return result
}

// airfieldContactView 把机场的真实整备状态投影成前线可见的算子。
// 名字、类型、图片以情报里的值为准（未侦察时是基础值），其余数值一律取实时状态。
func airfieldContactView(state State, airfield *Airfield, contact AirfieldContact) AirfieldContact {
	contact.ID = airfield.ID
	contact.Name = airfield.Name
	contact.Faction = airfield.Faction
	contact.Coord = airfield.Coord
	contact.Type = NormalizeAirfieldType(airfield.Type)
	contact.Picture = airfield.PictureOrDefault()
	contact.MaxRunways = airfield.Runways
	contact.Runways = airfieldOperatingLanes(airfield)
	contact.Strength = airfield.Strength
	contact.MaxStrength = airfield.MaxStrength
	contact.Radar = airfield.Radar
	contact.HeavyAA = airfield.HeavyAA
	contact.LightAA = airfield.LightAA
	contact.Coastal = airfield.Coastal
	contact.CoastalCaliber = coastalGunCaliber(airfield)
	contact.CoastalFortified = airfield.CoastalFortified && airfield.Coastal > 0
	contact.HangarUsed = groundedAirCount(state, airfield.ID)
	contact.EnemySupplies = enemySuppliesAt(state, airfield)
	contact.Supplies = shoreSupplies(state, airfield.Faction, airfield.Coord)
	return contact
}

func groundedAirCount(state State, airfieldID string) int {
	count := 0
	for _, aircraft := range state.GroundAir {
		if aircraft.AirfieldID == airfieldID && !airborne(aircraft) {
			count++
		}
	}
	return count
}

func sortedAirfieldIDs(state State) []string {
	ids := make([]string, 0, len(state.Airfields))
	for id := range state.Airfields {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// VisibleGroundAir 是航空面板用的机场整备状态（只含己方机场）。
func VisibleGroundAir(state State, faction string) []AirfieldAirStatus {
	result := []AirfieldAirStatus{}
	for _, id := range sortedAirfieldIDs(state) {
		airfield := state.Airfields[id]
		if airfield.Faction != faction {
			continue
		}
		status := AirfieldAirStatus{
			UnitID: airfield.ID, Faction: airfield.Faction, Name: airfield.Name, Type: NormalizeAirfieldType(airfield.Type), Picture: airfield.PictureOrDefault(), Coord: airfield.Coord,
			Strength: airfield.Strength, MaxStrength: airfield.MaxStrength, MaxRunways: airfield.Runways, EnemySupplies: enemySuppliesAt(state, airfield),
			Supplies: shoreSupplies(state, airfield.Faction, airfield.Coord),
			Runways:  airfieldOperatingLanes(airfield), Radar: airfield.Radar,
			HangarCapacity: airfield.HangarCapacity,
			HeavyAA:        airfield.HeavyAA, LightAA: airfield.LightAA,
			Coastal: airfield.Coastal, CoastalCaliber: coastalGunCaliber(airfield), CoastalFortified: airfield.CoastalFortified && airfield.Coastal > 0,
			Aircraft: []AirfieldAirUnit{},
		}
		for _, aircraftID := range sortedGroundAirIDs(state, airfield.ID) {
			aircraft := state.GroundAir[aircraftID]
			projected := publicGroundAircraftFleetTargets(state, faction, *aircraft)
			projected.ReconRadiusLimit = GroundReconRadiusFor(state, aircraft)
			status.Aircraft = append(status.Aircraft, withLoadoutAttackGround(projected))
			if !airborne(aircraft) {
				status.HangarUsed++
			}
		}
		result = append(result, status)
	}
	return result
}

func sortedGroundAirIDs(state State, airfieldID string) []string {
	ids := make([]string, 0, len(state.GroundAir))
	for id, aircraft := range state.GroundAir {
		if aircraft.AirfieldID == airfieldID {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}

// unitIsSeaplane 判断机场算子是不是水上飞机。老存档没有 seaplane 标记，
// 按"它停在什么机场"兜底：停在水上飞机基地的就是水机。
func unitIsSeaplane(state State, aircraft *AirfieldAirUnit) bool {
	if aircraft == nil {
		return false
	}
	if aircraft.Seaplane {
		return true
	}
	if airfield := airfieldFor(&state, aircraft.AirfieldID); airfield != nil && NormalizeAirfieldType(airfield.Type) == AirfieldSeaplane {
		return true
	}
	return false
}

// fromSeaplaneBase 判断这个机场算子是不是"从水上飞机基地出发的水上飞机"。
// 夜间航空规则（规则书"夜间航空行动"一节）只给这一类开口子：它们贴着水面降落，
// 夜间回场不判摔毁、天黑不收场；舰队带的水侦和陆基机场都不算，夜里照旧难。
func fromSeaplaneBase(state State, aircraft *AirfieldAirUnit) bool {
	if !unitIsSeaplane(state, aircraft) {
		return false
	}
	airfield := airfieldFor(&state, aircraft.AirfieldID)
	return airfield != nil && NormalizeAirfieldType(airfield.Type) == AirfieldSeaplane
}

// AirfieldHangarUnlimited 是机场的默认上限：机场没有机库，飞机停在露天停机位，
// 不按航母机库那样卡容量，所以默认给一个"实际上等于不限"的大数。
// 检查逻辑和航母走同一套（airfieldHangarFull），剧本仍可用 airfields[].hangar_capacity
// 给某个小机场写一个真实上限。
const AirfieldHangarUnlimited = 99999

// airfieldHangarUsed 统计停在机场上的算子（机库/整备/跑道/回收），
// 不含已经升空执行任务的——那些返航时会落回来，但不占当前停机位。
// 必须和界面上的"机库 X / Y"同源，否则会出现"显示 10/18、转场却说已满"。
func airfieldHangarUsed(state State, airfieldID string) int {
	used := 0
	for _, aircraft := range state.GroundAir {
		if aircraft != nil && aircraft.AirfieldID == airfieldID && !airborne(aircraft) {
			used++
		}
	}
	return used
}

// airfieldHangarFull 校验再收 incoming 个算子会不会超过机场上限。
// 容量 0 的老存档按"无上限"处理；默认 99999 时这条检查永远通过。
func airfieldHangarFull(state State, airfield *Airfield, incoming int) error {
	if airfield == nil || incoming <= 0 {
		return nil
	}
	capacity := airfield.HangarCapacity
	if capacity <= 0 {
		capacity = AirfieldHangarUnlimited
	}
	used := airfieldHangarUsed(state, airfield.ID)
	if used+incoming > capacity {
		return fmt.Errorf("%s停放机位已满（%d/%d 个航空算子），无法再接收转场", airfield.Name, used, capacity)
	}
	return nil
}

// NormalizeAirfieldHangar 给老存档补默认上限（机场没有机库，默认不限制）。
// 迁移：上一版默认值是"跑道数×6"，那个值不是剧本写的，读档时一并抬到无上限。
func NormalizeAirfieldHangar(state *State) {
	if state == nil {
		return
	}
	for _, airfield := range state.Airfields {
		if airfield == nil {
			continue
		}
		legacyDefault := airfield.Runways * 6
		if airfield.HangarCapacity <= 0 || airfield.HangarCapacity == legacyDefault {
			airfield.HangarCapacity = AirfieldHangarUnlimited
		}
	}
}

// friendlyCarrierHostAt 在指定 hex 找一艘能接收这架机场算子的己方航母（有空余机库、且该机型能上舰）。
// 陆基侦察机/轰炸机和带浮筒的水机不能上舰；舰载型的 F4F、SBD 这些可以从陆地机场补上航母。
func friendlyCarrierHostAt(state State, faction, coord string, aircraft *AirfieldAirUnit, incoming int) *Unit {
	return friendlyCarrierHostForFleetAt(state, faction, coord, "", aircraft, incoming)
}

func friendlyCarrierHostForFleetAt(state State, faction, coord, fleetID string, aircraft *AirfieldAirUnit, incoming int) *Unit {
	if aircraft == nil || coord == "" || aircraft.AirfieldOnly || unitIsSeaplane(state, aircraft) {
		return nil
	}
	for _, id := range sortedUnitIDs(state.Units) {
		unit := state.Units[id]
		if unit == nil || unit.Faction != faction || unit.Coord != coord || !IsCarrier(unit) {
			continue
		}
		if fleetID != "" && FleetKey(unit) != fleetID {
			continue
		}
		if unit.Card.HangarCapacity <= 0 || unit.Card.Aircraft+incoming > unit.Card.HangarCapacity {
			continue
		}
		return unit
	}
	return nil
}

// friendlyFleetIDAt 找出指定 hex 上的一支己方舰队 ID，转场到舰队时用它记住"要跟谁"。
func friendlyFleetIDAt(state State, faction, coord string) string {
	for _, id := range sortedUnitIDs(state.Units) {
		unit := state.Units[id]
		if unit == nil || unit.Faction != faction || unit.Coord != coord || unit.FleetID == "" {
			continue
		}
		return unit.FleetID
	}
	return ""
}

// friendlyFleetCoord 返回己方舰队现在所在的 hex：舰队整体一起走，随便取一艘舰的位置。
func friendlyFleetCoord(state State, faction, fleetID string) (string, bool) {
	if fleetID == "" {
		return "", false
	}
	for _, id := range sortedUnitIDs(state.Units) {
		unit := state.Units[id]
		if unit == nil || unit.Faction != faction || unit.FleetID != fleetID {
			continue
		}
		return unit.Coord, true
	}
	return "", false
}

// boardGroundAircraftOnCarrier 把飞到航母上空的机场算子转成舰载机算子：停在甲板上等待下降整备。
func boardGroundAircraftOnCarrier(state *State, aircraft *AirfieldAirUnit, carrier *Unit) {
	if state.Aircraft == nil {
		state.Aircraft = map[string]*AirUnit{}
	}
	unit := groundAirUnit(*state, aircraft)
	unit.CarrierID = carrier.ID
	unit.Status = "recovery"
	unit.Launched = false
	unit.TaskID = ""
	unit.TaskKind = ""
	// 栏位属于原来的组队：上舰之后重新组队要重新拿一个空位。
	unit.TaskLane = 0
	unit.TargetCoord = ""
	unit.Coord = carrier.Coord
	// 上舰就是落地：上一轮出击的"被雷达提前发现"到此为止。
	unit.WarnedIntercept = false
	aircraft.WarnedIntercept = false
	copied := unit
	state.Aircraft[aircraft.ID] = &copied
	delete(state.GroundAir, aircraft.ID)
	carrier.Card.Aircraft++
	carrier.Deck.Operation = "recover"
}

// firstAirborneGroundMember 是机场侧的同一套取值：编队牌的位置与"返航中"状态
// 必须看还在天上的那一架，而不是 ID 最小的那一架（它可能已经落回跑道）。
func firstAirborneGroundMember(list []*AirfieldAirUnit) *AirfieldAirUnit {
	for _, aircraft := range list {
		if airborne(aircraft) {
			return aircraft
		}
	}
	return nil
}

// friendlyAirfieldAtCoord 找到落在某个 hex 上的己方机场；转场目的地就是它。
func friendlyAirfieldAtCoord(state State, faction, coord string) *Airfield {
	if coord == "" {
		return nil
	}
	for _, airfield := range state.Airfields {
		if airfield != nil && airfield.Faction == faction && airfield.Coord == coord {
			return airfield
		}
	}
	return nil
}

// AdvanceAirfields 是机场的每回合推进：
// 1) 损管：每回合 d10 ≤ 2 时生命值 +1（不超过最大生命值）；
// 2) 航空作业：机库整备 → 滑行到跑道 → 起飞，每回合只推进一步。
func AdvanceAirfields(state *State) []EngineEvent {
	events := advanceAirfieldsPrep(state)
	// 整备完成（ready）的机场编队自动起飞，和航母的 launchReadyTasks 保持一致。
	// 之前只有玩家再发一次命令才会离地，导致机场飞机永远停在跑道上。
	return append(events, launchReadyGroundTasks(state)...)
}

func advanceAirfieldsPrep(state *State) []EngineEvent {
	events := []EngineEvent{}
	for _, id := range sortedAirfieldIDs(*state) {
		airfield := state.Airfields[id]
		// 敌方滩头物资只暂停机场修复，不影响航空作业。
		limit := airfield.MaxStrength
		if enemySuppliesAt(*state, airfield) == 0 && airfield.Strength < limit && d10(state) <= 2 {
			airfield.Strength++
			events = append(events, EngineEvent{Type: "airfield_repaired", Audience: airfield.Faction, Text: fmt.Sprintf("%s修复1点跑道（%d/%d）", airfield.Name, airfield.Strength, limit)})
		}
		lanes := airfieldOperatingLanes(airfield)
		if lanes == 0 {
			continue
		}
		// 规则书 252–258 行：机场整备是 机库整备 → 滑行到跑道 → 起飞，前两个阶段没有吞吐限制；
		// 只有真正的起飞/降落才占跑道作业次数（每条可用跑道每回合 12 次）。
		// 以前这里把整备、滑行、回收各扣一次名额，等于给机场也套了一道"升降机容量"的闸门，
		// 岸基航空兵反而比航母出动得慢——机场既没有升降机，也不该有这道限制。
		// OpsRemaining 小于 0 表示本回合被整体打断；否则每条跑道重新获得独立的 12 次额度。
		resetRunwayOperations(airfield)
		for _, aircraftID := range sortedGroundAirIDs(*state, airfield.ID) {
			aircraft := state.GroundAir[aircraftID]
			switch aircraft.Status {
			case "hangar":
				// 空袭把正在整备/滑行/待飞的算子挤回机库后，下一回合恢复任务。
				// 没有任务、已经卸弹或仍需检修的飞机不能被这条自动带走。
				if aircraft.TaskID != "" && aircraft.Loadout != LoadoutNone && !aircraft.Damaged && aircraft.Maintenance == 0 {
					aircraft.Status = "deck"
					events = append(events, EngineEvent{Type: "airfield_taxi", Audience: airfield.Faction, Text: fmt.Sprintf("%s整备恢复，滑行至%s跑道", aircraft.Model, airfield.Name)})
				}
			case "service":
				if aircraft.Unloading {
					aircraft.Status = "hangar"
					aircraft.Unloading = false
					events = append(events, EngineEvent{Type: "air_unload_complete", Audience: airfield.Faction, Text: fmt.Sprintf("%s完成卸载，恢复空载状态", aircraft.Model)})
					continue
				}
				if aircraft.DeckCycle && aircraft.DeckService && aircraft.TaskKind == string(MissionRecon) {
					aircraft.Status = "ready"
					aircraft.DeckService = false
					events = append(events, EngineEvent{Type: "airfield_ready", Audience: airfield.Faction, Text: fmt.Sprintf("%s在%s跑道完成热加油整备，可以再次起飞", aircraft.Model, airfield.Name)})
					continue
				}
				aircraft.Status = "deck"
				events = append(events, EngineEvent{Type: "airfield_taxi", Audience: airfield.Faction, Text: fmt.Sprintf("%s滑行至%s跑道", aircraft.Model, airfield.Name)})
			case "deck":
				aircraft.Status = "ready"
				events = append(events, EngineEvent{Type: "airfield_ready", Audience: airfield.Faction, Text: fmt.Sprintf("%s在%s跑道待命", aircraft.Model, airfield.Name)})
			case "recovery":
				if groundRunwayCycleViable(*state, aircraft) {
					events = append(events, restartCycledGroundTaskOnRunway(state, aircraft)...)
					continue
				}
				aircraft.Status = "hangar"
				aircraft.DeckCycle = false
				aircraft.DeckService = false
				applyGroundLoadoutChoice(aircraft, LoadoutNone)
				aircraft.LoadoutManual = false
			}
		}
	}
	return events
}

// launchReadyGroundTasks 让跑道待命（ready）的机场编队升空。
// 同一任务的飞机一起走，避免编队被拆散。
func launchReadyGroundTasks(state *State) []EngineEvent {
	events := []EngineEvent{}
	groups := map[string][]*AirfieldAirUnit{}
	for _, id := range sortedGroundAirIDsAll(*state) {
		aircraft := state.GroundAir[id]
		if aircraft == nil || aircraft.Status != "ready" || aircraft.TaskID == "" {
			continue
		}
		// 没有目标的攻击编队、没有目的地的转场编队都留在跑道上等，
		// 不升空烧油（转场没目的地会在空中无处可去）。
		if (aircraft.TaskKind == "attack" || aircraft.TaskKind == "transfer") && aircraft.TargetCoord == "" {
			continue
		}
		groups[aircraft.TaskID] = append(groups[aircraft.TaskID], aircraft)
	}
	taskIDs := make([]string, 0, len(groups))
	for taskID := range groups {
		taskIDs = append(taskIDs, taskID)
	}
	sort.Strings(taskIDs)
	for _, taskID := range taskIDs {
		members := groups[taskID]
		sort.Slice(members, func(i, j int) bool { return members[i].ID < members[j].ID })
		for _, aircraft := range members {
			airfield := airfieldFor(state, aircraft.AirfieldID)
			if airfieldOperatingLanes(airfield) == 0 {
				continue
			}
			if airfieldUnderAirAttack(*state, airfield.ID) {
				events = append(events, EngineEvent{Type: "airfield_launch_delayed", Audience: aircraft.Faction, Text: fmt.Sprintf("%s本回合遭到空袭，暂停起飞，%s留在跑道待命", airfield.Name, aircraft.Model)})
				continue
			}
			// 时间线同样管机场：05:20 之前跑道上的算子只能待命（以前这里漏了闸，
			// 机场侦察机能在 00:40 起飞，而母舰甲板上的飞机要等到 05:20）。
			// 水上飞机基地的水上飞机适用夜间起降例外，不受回收截止时刻限制。
			if !state.LaunchWindowOpen() && !fromSeaplaneBase(*state, aircraft) {
				continue
			}
			// 起飞才是跑道作业：每架扣一次起降名额，用完就留在跑道待命，下回合再走。
			// 整备和滑行不占名额（规则书 258 行），所以这里才是机场唯一的吞吐闸门。
			if !useRunwayOperation(airfield, runwayDirectionLaunch) {
				events = append(events, EngineEvent{Type: "airfield_congested", Audience: aircraft.Faction, Text: fmt.Sprintf("%s起飞跑道作业已满，%s顺延到后续回合", airfield.Name, aircraft.Model)})
				continue
			}
			launchGroundAircraft(state, aircraft, airfield)
			events = append(events, EngineEvent{Type: "air_launched", Audience: aircraft.Faction, Text: fmt.Sprintf("%s从%s起飞", aircraft.Model, airfield.Name)})
		}
	}
	return events
}

// airfieldFor 返回机场，找不到时返回 nil。
func airfieldFor(state *State, id string) *Airfield {
	if state == nil || state.Airfields == nil {
		return nil
	}
	return state.Airfields[id]
}

// strikeAirfieldAt 返回某 hex 上可攻击的机场：敌方机场，或有敌方滩头物资的己方机场。
// faction 为空时只按坐标查找，供已经确认攻击方的结算入口使用。
func strikeAirfieldAt(state State, faction, coord string) *Airfield {
	for _, id := range sortedAirfieldIDs(state) {
		airfield := state.Airfields[id]
		if airfield.Coord != coord {
			continue
		}
		if faction == "" || airfield.Faction != faction || enemySuppliesAt(state, airfield) > 0 {
			return airfield
		}
	}
	return nil
}

// groundHitChance 按规则书"对地攻击机制"计算单点命中率：基础 20%。
func groundHitChance(state State, target *Airfield, attacker *AirfieldAirUnit, capRemaining bool) float64 {
	chance := 20.0
	if !capRemaining {
		chance += 5
	}
	// 目标机场每完整 7 点轻防空值，-5%
	chance -= float64(int(target.LightAA/7) * 5)
	// 规则书 657 行：每个正在起降的算子 +1%。
	chance += float64(airfieldOpsCount(state, target.ID))
	// 规则书 679–681 行：多云只压战略轰炸机，降雨 -10%，风暴 -15%。
	switch weatherAt(state.Map, target.Coord) {
	case "cloud":
		if isStrategicGroundBomber(attacker) {
			chance -= 5
		}
	case "rain":
		chance -= 10
	case "storm":
		chance -= 15
	}
	if attacker.Damaged {
		chance -= 5
	}
	if chance < 0 {
		return 0
	}
	if chance > 100 {
		return 100
	}
	return chance
}

// airfieldOpsCount 统计该机场正在起降作业中的地面算子（甲板滑行 / 待飞 / 回收）。
// 规则书 657 行：机场上每个正在起降的算子让对地攻击命中率 +1%。
func airfieldOpsCount(state State, airfieldID string) int {
	count := 0
	for _, aircraft := range state.GroundAir {
		if aircraft == nil || aircraft.AirfieldID != airfieldID {
			continue
		}
		switch aircraft.Status {
		case "deck", "ready", "recovery":
			count++
		}
	}
	return count
}

// airfieldCAPGroups 找出保护该机场的友军 CAP 与空中掩护（机场所在 hex 与其所在位置 1 hex 内）。
func airfieldCAPGroups(state State, defender, coord string) [][]*AirUnit {
	groups := map[string][]*AirUnit{}
	for _, aircraft := range state.Aircraft {
		if aircraft.Faction != defender || !isCAPStatus(aircraft.Status) || aircraft.Returning || aircraft.TaskID == "" {
			continue
		}
		if Distance(capCoord(state, aircraft), coord) <= 1 {
			groups[aircraft.TaskID] = append(groups[aircraft.TaskID], aircraft)
		}
	}
	ids := make([]string, 0, len(groups))
	for id := range groups {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		left, right := capCoord(state, groups[ids[i]][0]), capCoord(state, groups[ids[j]][0])
		if Distance(left, coord) == Distance(right, coord) {
			return ids[i] < ids[j]
		}
		return Distance(left, coord) < Distance(right, coord)
	})
	result := make([][]*AirUnit, 0, len(ids))
	for _, id := range ids {
		sort.Slice(groups[id], func(i, j int) bool { return groups[id][i].ID < groups[id][j].ID })
		result = append(result, groups[id])
	}
	return result
}

// airfieldHeavyAA 把机场重型防空逐点带入通用防空判定。
func airfieldHeavyAA(state *State, attackers []*AirUnit, airfield *Airfield, report *AirCombatReport) []EngineEvent {
	events := []EngineEvent{}
	chance := aaHitChance(*state, airfield.Coord, true, airfield.Faction)
	// 规则书 11.7：整数部分逐点判定，小数部分按百分比概率追加一次判定。
	shots := rollFractionalCount(state, airfield.HeavyAA)
	for ; shots > 0; shots-- {
		if probabilityRoll(&state.RNGState) < chance {
			target := randomOperationalAircraft(state, attackers)
			if target == nil {
				break
			}
			report.AAHits++
			outcome, hitEvents := applyAircraftHit(state, target)
			recordAirHit(report, target, outcome)
			recordAircraftLoss(report, target, outcome, true)
			events = append(events, hitEvents...)
		} else {
			confuseRandomAircraft(state, attackers)
		}
	}
	return events
}

// airfieldLightAAPool 结算机场对"正在攻击本机场的整队飞机"的轻型防空。
//
// 规则书 735 行：轻防空的目标池是正在攻击本机场的那几架，一副骰子摊在整队上，
// 不是每架攻击机各掷一整副。旧实现按单架结算，莫尔兹比港 20 点轻防空碰上 12 架
// 编队就要掷 240 次，飞机越多防空越强——和打舰路径早就修掉的是同一个毛病。
func airfieldLightAAPool(state *State, attackers []*AirUnit, airfield *Airfield, report *AirCombatReport) []EngineEvent {
	if airfield == nil || len(attackers) == 0 {
		return nil
	}
	events := []EngineEvent{}
	chance := aaHitChance(*state, airfield.Coord, false, airfield.Faction)
	value := airfield.LightAA
	// 小数防空：整数部分逐点判定，小数部分按百分比概率追加一次判定。
	shots := rollFractionalCount(state, value)
	for ; shots > 0; shots-- {
		pool := activeAircraft(state, attackers)
		if len(pool) == 0 {
			break
		}
		plane := pool[nextUint64(&state.RNGState)%uint64(len(pool))]
		// 高空投弹的轰炸机 25mm 够不着，只有重型防空能打：骰子选中它们时这一发作废，
		// 骰数本身不变，也不产生混乱判定。
		if ignoresLightAA(plane) {
			continue
		}
		if probabilityRoll(&state.RNGState) < chance {
			report.AAHits++
			outcome, hitEvents := applyAircraftHit(state, plane)
			recordAirHit(report, plane, outcome)
			recordAircraftLoss(report, plane, outcome, true)
			events = append(events, hitEvents...)
		} else {
			confuseRandomAircraft(state, attackers)
		}
	}
	return events
}

// airfieldMinStrength 是炮击和空袭能把机场生命值打到的下限：打到这里之后跑道再挨炸
// 只是白费弹药，机场要从 -5 逐点修回 0 才能重新开放跑道。
const airfieldMinStrength = -5

// damageAirfieldRunway 扣减机场生命值并返回实际扣掉的点数（已到下限时为 0），
// 战报按返回值记账，不会报出没有真正扣到的伤害。
func damageAirfieldRunway(airfield *Airfield, damage int) int {
	// 没有跑道的空机场没有跑道可炸：生命值停在 0，不会掉成 "-5/0"。
	if airfield.MaxStrength <= 0 {
		return 0
	}
	next := airfield.Strength - damage
	if next < airfieldMinStrength {
		next = airfieldMinStrength
	}
	applied := airfield.Strength - next
	airfield.Strength = next
	return applied
}

// airStrikeTarget 是舰炮和空袭命中机场时的落点：一次命中只结算其中一项。
type airStrikeTarget int

const (
	airStrikeRunway airStrikeTarget = iota
	airStrikeCoastal
	airStrikeSupply
	airStrikeHeavyAA
	airStrikeLightAA
)

// airStrikeTargetRoll 按"跑道生命值 : 岸炮 : 物资 : 重防空 : 轻防空"的剩余点数加权摇落点。
// 空袭和舰炮共用这一副权重：没有剩余点数的项目不进池，全部为空时固定落跑道。
// 物资只会是机场所属方的存货；己方卸在这格上的货永远不进池。防空保留小数权重。
func airStrikeTargetRoll(rng *uint64, airfield *Airfield, supplies int) airStrikeTarget {
	weights := []struct {
		target airStrikeTarget
		value  float64
	}{
		{airStrikeRunway, float64(max(0, airfield.Strength))},
		{airStrikeCoastal, float64(max(0, airfield.Coastal))},
		{airStrikeSupply, float64(max(0, supplies))},
		{airStrikeHeavyAA, max(0, airfield.HeavyAA)},
		{airStrikeLightAA, max(0, airfield.LightAA)},
	}
	total := 0.0
	for _, item := range weights {
		total += item.value
	}
	if total <= 0 {
		return airStrikeRunway
	}
	roll := float64(nextUint64(rng)>>11) / float64(uint64(1)<<53) * total
	for _, item := range weights {
		if roll < item.value {
			return item.target
		}
		roll -= item.value
	}
	return airStrikeRunway
}

func damageAirfieldAA(airfield *Airfield, heavy bool) int {
	value := &airfield.LightAA
	if heavy {
		value = &airfield.HeavyAA
	}
	if *value <= 0 {
		return 0
	}
	*value = max(0, *value-1)
	return 1
}

func airfieldAALossText(heavy, light int) string {
	switch {
	case heavy > 0 && light > 0:
		return fmt.Sprintf("、重防空-%d、轻防空-%d", heavy, light)
	case heavy > 0:
		return fmt.Sprintf("、重防空-%d", heavy)
	case light > 0:
		return fmt.Sprintf("、轻防空-%d", light)
	default:
		return ""
	}
}

// resolveGroundStrike 按规则书顺序结算对机场的空袭：
// CAP 拦截 → 重型防空 → 机场轻防空对整队掷一副骰子 → 按对地攻击值逐点判定（基础 20%）→ 撤离。
// 己方机场清滩跳过己方 CAP、防空和扫射，命中只扣敌方滩头物资。
func resolveGroundStrike(state *State, taskID, coord string) []EngineEvent {
	airfield := strikeAirfieldAt(*state, "", coord)
	if airfield == nil {
		return nil
	}
	members := taskAircraft(*state, taskID)
	attackers := []*AirUnit{}
	for _, aircraft := range members {
		if aircraft.Status == "attack" && !aircraft.Returning && aircraft.Coord == coord {
			attackers = append(attackers, aircraft)
		}
	}
	if len(attackers) == 0 {
		// 机场 hex 上没有本方攻击机时，可能只是"到达但尚未接敌"，保持静默。
		return nil
	}
	faction := attackers[0].Faction
	clearingBeach := airfield.Faction == faction && enemySuppliesAt(*state, airfield) > 0
	if airfield.Faction == faction && !clearingBeach {
		return nil
	}
	defender := airfield.Faction
	if clearingBeach {
		defender = OppositeFaction(faction)
	}
	restoreDefenders := func() {}
	groups := [][]*AirUnit{}
	if !clearingBeach {
		markAirfieldUnderAirAttack(state, airfield.ID)
		setAirfieldContact(state, faction, airfield)
		restoreDefenders = projectDefendingGroundAir(state, defender, coord, 1)
		groups = airfieldCAPGroups(*state, defender, coord)
	}
	defer restoreDefenders()
	attackerModels, attackerPictures := aircraftModelCards(attackers)
	report := AirCombatReport{
		Coord: coord, Target: string(StrikeTargetAir), TargetName: airfield.Name,
		AttackerFaction: faction, DefenderFaction: defender,
		AttackerModels: attackerModels, AttackerPictures: attackerPictures, AttackerCount: len(attackers),
		Airfield:     &AirShipCard{ID: airfield.ID, Name: airfield.Name, Type: string(airfield.Type)},
		SupplyStrike: clearingBeach,
	}
	report.SupplyBefore = shoreSupplies(*state, defender, coord)
	report.SupplyAfter = report.SupplyBefore
	defenders := []*AirUnit{}
	for _, group := range groups {
		defenders = append(defenders, group...)
		report.DefenderCount += len(group)
	}
	report.DefenderModels, report.DefenderPictures = aircraftModelCards(defenders)
	if len(defenders) > 0 {
		recordCAPAirEngagement(state, defender, attackers, coord)
	}
	events := []EngineEvent{}
	for _, group := range groups {
		events = append(events, resolveDogfight(state, attackers, group, &report)...)
	}
	bombers := []*AirUnit{}
	for _, aircraft := range attackers {
		// 挂鱼雷的飞机不参加对地投弹：鱼雷打不了机场，对地值按 0 计。
		// 它照样会飞过来吃防空，只是这一趟炸不动跑道。
		if aircraft.Loadout.Weapon() == WeaponTorpedo {
			continue
		}
		// 挂弹的战斗机按投弹处理；不挂弹的战斗机是护航，后面按 1 点强度扫射。
		if aircraft.Kind != "fighter" || aircraft.Loadout.Weapon() == WeaponBomb {
			bombers = append(bombers, aircraft)
		}
	}
	if len(bombers) < len(attackers) {
		blocked := map[string]bool{}
		for _, aircraft := range attackers {
			if aircraft.Loadout.Weapon() == WeaponTorpedo {
				blocked[aircraft.Model] = true
			}
		}
		if len(blocked) > 0 {
			models := make([]string, 0, len(blocked))
			for model := range blocked {
				models = append(models, model)
			}
			sort.Strings(models)
			target := airfield.Name + "的跑道"
			if clearingBeach {
				target = airfield.Name + "的滩头物资"
			}
			events = append(events, EngineEvent{Type: "ground_strike_blocked", Audience: "all", Text: fmt.Sprintf("挂鱼雷的%s无法对地攻击（对地值按 0 计），这一趟炸不动%s", strings.Join(models, "、"), target)})
		}
	}
	capRemaining := false
	if !clearingBeach {
		// 规则书 865 行：重防空的目标池是“当前参与空袭的算子”，护航战斗机也算。
		events = append(events, airfieldHeavyAA(state, attackers, airfield, &report)...)
		for _, group := range groups {
			if len(activeAircraft(state, group)) > 0 {
				capRemaining = true
				break
			}
		}
		// 规则书 735 行：机场轻防空是一副骰子摊在正在攻击本机场的整队飞机上，
		// 在重防空之后、投弹之前掷一次。高空投弹的轰炸机只吃重防空。
		events = append(events, airfieldLightAAPool(state, attackers, airfield, &report)...)
	}
	if report.TargetAllocations == nil {
		report.TargetAllocations = []StrikeAllocation{}
	}
	strengthBefore := airfield.Strength
	coastalLoss, coastalBlocked, groundKills := 0, 0, 0
	heavyAALoss, lightAALoss := 0, 0
	for _, aircraft := range bombers {
		if !operationalAircraft(state, aircraft) {
			continue
		}
		allocation := StrikeAllocation{Attacker: aircraft.ID, Model: aircraft.Model, ShipID: airfield.ID, ShipName: airfield.Name}
		report.TargetAllocations = append(report.TargetAllocations, allocation)
		if !operationalAircraft(state, aircraft) {
			continue
		}
		// 对地值按机种与挂载折算：轰炸机重型炸弹 +1，战斗机普通炸弹为 1；挂鱼雷为 0。
		antiGround := EffectiveAntiGround(aircraft.Kind, aircraft.Loadout, aircraft.AntiGround)
		if aircraft.Confusion && antiGround > 0 {
			antiGround--
		}
		chanceTarget := airfield
		// 落点池里的物资永远是机场所属方的存货：打敌方机场炸的是对方的基地物资或对方卸的滩头物资，
		// 清滩打的是对方卸在己方机场上的物资；己方自己的存货不进任何一副权重。
		poolSupplies := shoreSupplies(*state, defender, coord)
		if clearingBeach {
			// 己方防空不向清滩编队开火，也不施加对应的命中惩罚。
			copy := *airfield
			copy.LightAA = 0
			chanceTarget = &copy
		}
		chance := groundHitChance(*state, chanceTarget, groundAircraftView(aircraft), capRemaining)
		hits := 0
		report.BombAttempts += antiGround
		for ; antiGround > 0; antiGround-- {
			attackChance, _ := rollPilotAttackChance(state, aircraft.Skill, chance)
			if hit, _ := rollDiceTier(state, attackChance, DiceTierNormal); !hit {
				continue
			}
			hits++
			report.StrikeHits++
			if clearingBeach {
				if poolSupplies > 0 {
					removeShoreSupplies(state, defender, coord, 1)
					poolSupplies--
					report.SupplyLosses++
				}
				continue
			}
			// 每次命中只结算一个落点；命中跑道时附带摧毁至多 1 个地面算子。
			switch airStrikeTargetRoll(&state.RNGState, airfield, poolSupplies) {
			case airStrikeSupply:
				removeShoreSupplies(state, defender, coord, 1)
				poolSupplies--
				report.SupplyLosses++
			case airStrikeCoastal:
				destroyed, blocked := hitCoastalBattery(state, airfield)
				if destroyed {
					coastalLoss++
				} else if blocked {
					coastalBlocked++
				}
			case airStrikeHeavyAA:
				heavyAALoss += damageAirfieldAA(airfield, true)
			case airStrikeLightAA:
				lightAALoss += damageAirfieldAA(airfield, false)
			default:
				damageAirfieldRunway(airfield, 1)
				report.AirfieldRunwayHits++
				groundKills += destroyGroundAircraft(state, airfield, 1)
				// 跑道一被打，滑行/待飞的算子当场退回机库。
				events = append(events, interruptAirfieldOperations(state, airfield)...)
			}
		}
		for index := range report.TargetAllocations {
			if report.TargetAllocations[index].Attacker == aircraft.ID {
				report.TargetAllocations[index].Hits += hits
			}
		}
		events = append(events, victimAndSpectatorEvents(*state, "ground_strike", defender, fmt.Sprintf("%s攻击%s：命中率%.1f%%，命中%d次", aircraft.Model, airfield.Name, chance, hits))...)
	}
	// 岸炮与跑道是互斥落点；地面飞机损失来自跑道命中和战斗机扫射。
	report.GroundLoss = groundKills
	report.AirfieldHit = report.StrikeHits
	report.AirfieldCoastal = coastalLoss
	report.AirfieldHeavyAA = heavyAALoss
	report.AirfieldLightAA = lightAALoss
	report.AirfieldBefore, report.AirfieldAfter = strengthBefore, airfield.Strength
	report.AirfieldRunwaysBefore = RunwaysAvailable(strengthBefore, airfield.Runways)
	report.AirfieldRunwaysAfter = RunwaysAvailable(airfield.Strength, airfield.Runways)
	// 不挂弹的护航战斗机以隐藏强度 1 扫射；清滩不能扫射己方地面飞机。
	strafeHits := 0
	if !clearingBeach {
		for _, aircraft := range attackers {
			if aircraft.Kind != "fighter" || aircraft.Loadout.Weapon() == WeaponBomb {
				continue
			}
			if !operationalAircraft(state, aircraft) {
				continue
			}
			chance := groundHitChance(*state, airfield, groundAircraftView(aircraft), capRemaining)
			chance, _ = rollPilotAttackChance(state, aircraft.Skill, chance)
			report.StrafeAttempts++
			hits := 0
			if hit, _ := rollDiceTier(state, chance, DiceTierNormal); hit {
				hits = 1
				strafeHits++
				report.StrafeHits++
				outcome, hitEvents := applyGroundStrafeHit(state, airfield, aircraft.Model)
				switch outcome {
				case "损伤":
					report.GroundDamaged++
				case "摧毁":
					report.GroundLoss++
				}
				events = append(events, hitEvents...)
			}
			events = append(events, victimAndSpectatorEvents(*state, "ground_strafe", defender, fmt.Sprintf("%s扫射%s：命中率%.1f%%，命中%d次", aircraft.Model, airfield.Name, chance, hits))...)
		}
	}
	for _, group := range groups {
		events = append(events, resolveWithdrawalDogfight(state, attackers, group, &report)...)
	}
	report.ID = fmt.Sprintf("air-combat-%x", nextUint64(&state.RNGState))
	// 清滩和打敌方基地物资都会减库存，前后数量统一在这里记。
	report.SupplyAfter = shoreSupplies(*state, defender, coord)
	if clearingBeach {
		report.Summary = fmt.Sprintf("%s清滩空袭%s：投弹%d次命中%d次，摧毁敌方滩头物资%d点（%d→%d）；己方机场设施、驻机与防空未受影响",
			coord, airfield.Name, report.BombAttempts, report.StrikeHits, report.SupplyLosses, report.SupplyBefore, report.SupplyAfter)
	} else {
		supplyText := ""
		if report.SupplyLosses > 0 {
			supplyText = fmt.Sprintf("、物资-%d", report.SupplyLosses)
		}
		coastalBlockedText := ""
		if coastalBlocked > 0 {
			coastalBlockedText = fmt.Sprintf("（掩体挡住%d）", coastalBlocked)
		}
		aaLossText := airfieldAALossText(report.AirfieldHeavyAA, report.AirfieldLightAA)
		report.Summary = fmt.Sprintf("%s对机场%s空袭：防空命中%d，投弹%d次命中%d次（落跑道%d、岸炮-%d%s%s%s、驻机%d，扫射命中%d次、扫射损伤%d），机场生命值%s→%s（跑道%d条），攻击方损失%d",
			coord, airfield.Name, report.AAHits, report.BombAttempts, report.StrikeHits, report.AirfieldRunwayHits, report.AirfieldCoastal, coastalBlockedText, aaLossText, supplyText, groundKills, strafeHits, report.GroundDamaged,
			formatStrength(report.AirfieldBefore), formatStrength(report.AirfieldAfter),
			RunwaysAvailable(airfield.Strength, airfield.Runways), report.AttackerLosses)
	}
	report.Turn = state.Turn
	if !clearingBeach {
		report.ClaimedStrikeHits = rollClaimedHits(state, faction, report.StrikeHits)
		report.LostContact = bdaFogEnabled(*state) && survivingAttackers(state, attackers) == 0
		if bdaFogEnabled(*state) {
			report.BDAPending = true
			markAirfieldBDAPending(state, faction, airfield)
		}
	}
	finalizeAirCombatFog(state, &report, attackers, defenders, !clearingBeach, func(r *AirCombatReport) (string, string) {
		if clearingBeach {
			return r.Summary, r.Summary
		}
		supplyText := ""
		if r.SupplyLosses > 0 {
			supplyText = fmt.Sprintf("、物资-%d", r.SupplyLosses)
		}
		coastalBlockedText := ""
		if coastalBlocked > 0 {
			coastalBlockedText = fmt.Sprintf("（掩体挡住%d）", coastalBlocked)
		}
		aaLossText := airfieldAALossText(r.AirfieldHeavyAA, r.AirfieldLightAA)
		capAtkText := ""
		capDefText := ""
		if r.DefenderCount > 0 {
			capAtkText = fmt.Sprintf("、%s", claimedByAttackerText(r.ClaimedDefenderLosses))
			capDefText = fmt.Sprintf("、%s", airLossText(r, false))
		}
		var atkText string
		if r.LostContact {
			atkText = fmt.Sprintf("%s对机场%s空袭：攻击编队全部失联，未能传回战果报告（攻击方%s）", coord, airfield.Name, airLossText(r, true))
		} else if bdaFogEnabled(*state) {
			atkText = fmt.Sprintf("%s对机场%s空袭：防空命中%d，投弹命中%d次、毁地面机%d，攻击方%s%s",
				coord, airfield.Name, r.AAHits, r.ClaimedStrikeHits, r.ClaimedGroundLosses, airLossText(r, true), capAtkText)
		} else {
			atkText = fmt.Sprintf("%s对机场%s空袭：防空命中%d，投弹%d次命中%d次（落跑道%d、岸炮-%d%s%s%s、毁地面机%d），机场生命值%s→%s（跑道%d条），攻击方%s%s",
				coord, airfield.Name, r.AAHits, r.BombAttempts, r.StrikeHits, r.AirfieldRunwayHits, r.AirfieldCoastal, coastalBlockedText, aaLossText, supplyText, r.ClaimedGroundLosses,
				formatStrength(r.AirfieldBefore), formatStrength(r.AirfieldAfter),
				RunwaysAvailable(airfield.Strength, airfield.Runways), airLossText(r, true), capAtkText)
		}
		defText := fmt.Sprintf("%s对机场%s空袭：投弹%d次命中%d次（落跑道%d、岸炮-%d%s%s、驻机%d，扫射命中%d次、扫射损伤%d），机场生命值%s→%s（跑道%d条），%s%s",
			coord, airfield.Name, r.BombAttempts, r.StrikeHits, r.AirfieldRunwayHits, r.AirfieldCoastal, coastalBlockedText, supplyText, groundKills, strafeHits, r.GroundDamaged,
			formatStrength(r.AirfieldBefore), formatStrength(r.AirfieldAfter),
			RunwaysAvailable(airfield.Strength, airfield.Runways), claimedByDefenderText(r.ClaimedAttackerLosses, r.DefenderCount > 0), capDefText)
		return atkText, defText
	})
	state.AirCombats = append(state.AirCombats, report)
	if len(state.AirCombats) > 20 {
		state.AirCombats = state.AirCombats[len(state.AirCombats)-20:]
	}
	events = append(events, airCombatResolvedEvents(*state, report)...)
	for _, aircraft := range attackers {
		if state.Aircraft[aircraft.ID] != nil {
			aircraft.Returning = true
			aircraft.OpportunityAttack = false
		}
	}
	return events
}

// bombsOnly 过滤出仍可作战的轰炸机（护航战斗机不参与对地投弹）。
func bombsOnly(state *State, bombers []*AirUnit) []*AirUnit {
	result := []*AirUnit{}
	for _, aircraft := range bombers {
		if operationalAircraft(state, aircraft) {
			result = append(result, aircraft)
		}
	}
	return result
}

// groundAircraftView 把舰载算子投影成机场算子，只用于计算命中率修正（没有额外字段）。
func groundAircraftView(aircraft *AirUnit) *AirfieldAirUnit {
	if aircraft == nil {
		return &AirfieldAirUnit{}
	}
	return &AirfieldAirUnit{AircraftState: AircraftState{ID: aircraft.ID, Model: aircraft.Model, Kind: aircraft.Kind, Skill: aircraft.Skill, Seaplane: aircraft.Seaplane, Damaged: aircraft.Damaged || aircraft.Confusion}}
}

// destroyGroundAircraft 摧毁机场上至多 n 个随机地面飞机算子（优先机库内整装待发的）。
func destroyGroundAircraft(state *State, airfield *Airfield, n int) int {
	ids := []string{}
	for _, id := range sortedGroundAirIDs(*state, airfield.ID) {
		aircraft := state.GroundAir[id]
		if aircraft != nil && !airborne(aircraft) {
			ids = append(ids, id)
		}
	}
	destroyed := 0
	for ; destroyed < n && len(ids) > 0; destroyed++ {
		index := int(nextUint64(&state.RNGState) % uint64(len(ids)))
		noteAircraftLossCause(state, ids[index], LossCauseGround)
		delete(state.GroundAir, ids[index])
		ids = append(ids[:index], ids[index+1:]...)
	}
	return destroyed
}

// applyGroundStrafeHit 对随机地面算子查航空损伤表；地面没有撤退，撤退结果合并为损伤。
func applyGroundStrafeHit(state *State, airfield *Airfield, attackerModel string) (string, []EngineEvent) {
	ids := []string{}
	for _, id := range sortedGroundAirIDs(*state, airfield.ID) {
		aircraft := state.GroundAir[id]
		if aircraft != nil && !airborne(aircraft) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return "", nil
	}
	target := state.GroundAir[ids[int(nextUint64(&state.RNGState)%uint64(len(ids)))]]
	outcome := rollAircraftHitOutcome(state, target.Strength)
	if outcome == "撤退" {
		outcome = "损伤"
	}
	switch outcome {
	case "损伤":
		target.Damaged = true
		target.Maintenance = 0
		target.Returning = false
		target.Status = "hangar"
		target.TaskID = ""
		target.TaskKind = ""
		target.TaskLane = 0
	case "摧毁":
		noteAircraftLossCause(state, target.ID, LossCauseGround)
		delete(state.GroundAir, target.ID)
	}
	return outcome, []EngineEvent{{Type: "ground_aircraft_hit", Audience: target.Faction, Text: fmt.Sprintf("%s扫射命中%s：%s", attackerModel, target.Model, outcome)}}
}

// interruptAirfieldOperations 机场被命中时打断正在进行的整备（规则书 218 行"攻击会造成伤害，影响正在准备的航空任务"）。
// 退回机库不是实际起飞，不消耗起降名额，也不锁定跑道作业方向。
func interruptAirfieldOperations(state *State, airfield *Airfield) []EngineEvent {
	events := []EngineEvent{}
	for _, id := range sortedGroundAirIDs(*state, airfield.ID) {
		aircraft := state.GroundAir[id]
		switch aircraft.Status {
		case "service", "deck", "ready":
			aircraft.Status = "hangar"
			aircraft.DeckCycle = false
			aircraft.DeckService = false
			events = append(events, EngineEvent{Type: "airfield_operations_interrupted", Audience: airfield.Faction, Text: fmt.Sprintf("%s遭到空袭，%s的整备作业中断", airfield.Name, aircraft.Model)})
		}
	}
	return events
}

func formatStrength(value int) string {
	return fmt.Sprintf("%d", value)
}

func airfieldTaskAirUnits(state State, airfieldID string) map[string]*AirfieldAirUnit {
	result := map[string]*AirfieldAirUnit{}
	for id, aircraft := range state.GroundAir {
		if aircraft.AirfieldID == airfieldID {
			result[id] = aircraft
		}
	}
	return result
}

func groundTaskAircraft(state State, taskID string) []*AirfieldAirUnit {
	members := []*AirfieldAirUnit{}
	for _, aircraft := range state.GroundAir {
		if aircraft.TaskID == taskID {
			members = append(members, aircraft)
		}
	}
	sort.Slice(members, func(i, j int) bool { return members[i].ID < members[j].ID })
	return members
}

func isAirfieldTask(taskID string) bool {
	return strings.HasPrefix(taskID, "af-")
}

// validateGroundCycleOrder 校验机场算子的自动任务循环开关（规则书 191 行）。
// 关循环永远允许：空中、损伤、跑道被打光的时候都能关掉，否则玩家只能干看着它自己再飞一轮。
// 开循环才要求这个算子身上有一个可循环的任务，并且不在检修状态。
func validateGroundCycleOrder(state State, order Order, ids []string) error {
	for _, id := range ids {
		aircraft := state.GroundAir[id]
		if aircraft == nil {
			return fmt.Errorf("航空算子不存在或不属于当前玩家")
		}
		if !order.Cycle {
			continue
		}
		kind := aircraft.TaskKind
		if kind == "" {
			kind = aircraft.CycleKind
		}
		if kind == "" && aircraft.Status == string(MissionCap) {
			kind = string(MissionCap)
		}
		if !cyclicTaskKind(kind) {
			return fmt.Errorf("%s没有可循环的任务（只有CAP、侦察和空中掩护支持自动循环）", aircraft.Model)
		}
		if aircraft.Damaged || aircraft.Maintenance > 0 {
			return fmt.Errorf("%s损伤或检修中，修好之后才能开启自动循环", aircraft.Model)
		}
	}
	return nil
}

// groundOrderNeedsRunway 判断命令是否要占用跑道起飞。
// 无跑道机场仍必须能召回、取消任务和改优先级——这些操作不产生起飞。
func groundOrderNeedsRunway(orderType string) bool {
	switch orderType {
	case "LAUNCH_CAP", "LAUNCH_ASW", "LAUNCH_COVER", "LAUNCH_RECON", "LAUNCH_STRIKE", "LAUNCH_TRANSFER":
		return true
	}
	return false
}

// groundTaskLevelOrder 判断机场命令是不是"编队级"：这类命令用编队牌 tag 当载荷，
// 需要对整组成员生效，而不是只改那一架飞机。
func groundTaskLevelOrder(orderType string) bool {
	switch orderType {
	case "PRIORITIZE_AIR_TASK", "SET_STRIKE_TARGET", "SET_STRIKE_DISPERSION":
		return true
	}
	return false
}

// groundAircraftForOrderID 把命令里的一个 ID 解析成机场算子：先按算子 ID 找；
// 编队级命令允许传编队牌 tag，这时回退到 TaskID 找组里的第一个成员。
// 校验和执行必须共用这一条解析，否则会出现"校验通过、执行找不到算子、命令静默无效"。
func groundAircraftForOrderID(state *State, id string, taskLevel bool) *AirfieldAirUnit {
	if state == nil {
		return nil
	}
	if aircraft := state.GroundAir[id]; aircraft != nil {
		return aircraft
	}
	if !taskLevel {
		return nil
	}
	for _, memberID := range sortedGroundAirIDsAll(*state) {
		if aircraft := state.GroundAir[memberID]; aircraft != nil && aircraft.TaskID == id {
			return aircraft
		}
	}
	return nil
}

// seaplaneNightOrder 判断这条航空命令是不是只涉及"从水上飞机基地出发的水上飞机"。
// 夜间窗口关闭时只有它们还能安排航空行动；一条命令里混进别的机种就整体不放行。
func seaplaneNightOrder(state State, order Order) bool {
	ids := airOrderIDs(order)
	if len(ids) == 0 {
		return false
	}
	taskLevel := groundTaskLevelOrder(order.Type)
	for _, id := range ids {
		aircraft := groundAircraftForOrderID(&state, id, taskLevel)
		if aircraft == nil || !fromSeaplaneBase(state, aircraft) {
			return false
		}
	}
	return true
}

// ValidateGroundAirOrder 校验机场航空命令：LAUNCH_CAP / LAUNCH_RECON / LAUNCH_STRIKE / PRIORITIZE_AIR_TASK / SET_STRIKE_TARGET。
func ValidateGroundAirOrder(state State, order Order) error {
	// 夜间窗口关闭时只有一个例外：水上飞机基地的水上飞机可以夜间出动（规则书
	// "夜间航空行动"一节）。其余机种 19:40–04:00 之间照旧不许重新安排。
	if !state.ServiceWindowOpen() && nightBlockedAirOrder(order.Type) && !seaplaneNightOrder(state, order) {
		return fmt.Errorf("夜间无法执行航空任务")
	}
	ids := airOrderIDs(order)
	if len(ids) == 0 || len(ids) > 20 {
		return fmt.Errorf("航空命令至少需要一个航空算子")
	}
	if order.Type == "SET_AIR_CYCLE" {
		// 循环开关不参与下面的"同机场、同作业阶段"批量约束：玩家可以一次点掉一整个
		// 任务卡（里面可能有机库里的、也有还在天上值班的），也可以只点一架。
		return validateGroundCycleOrder(state, order, ids)
	}
	status := ""
	var airfield *Airfield
	list := make([]*AirfieldAirUnit, 0, len(ids))
	for _, id := range ids {
		aircraft := groundAircraftForOrderID(&state, id, groundTaskLevelOrder(order.Type))
		if aircraft == nil {
			return fmt.Errorf("航空算子不存在或不属于当前玩家")
		}
		if status == "" {
			status = aircraft.Status
			airfield = airfieldFor(&state, aircraft.AirfieldID)
		} else if aircraft.AirfieldID != airfield.ID {
			return fmt.Errorf("%s与同批算子不在同一机场，不能同批下发", aircraft.Model)
		} else if aircraft.Status != status {
			return fmt.Errorf("%s处于%s，同批其他算子处于%s；同一批机场算子必须同机场、同状态，请按状态分批下发", aircraft.Model, groundStatusLabel(aircraft.Status), groundStatusLabel(status))
		}
		if aircraft.Damaged || aircraft.Maintenance > 0 {
			return fmt.Errorf("损伤或检修中的算子必须完成修复后才能分配任务")
		}
		if aircraft.AmmoOut {
			return fmt.Errorf("%s已打空弹药，必须落地整备后才能再次出动", aircraft.Model)
		}
		list = append(list, aircraft)
	}
	if airfield == nil {
		return fmt.Errorf("机场不存在")
	}
	// 只有"起飞"类命令才需要起降通道：普通机场在无跑道时仍允许降落，
	// 水上基地使用不随设施损伤减少的水上起降通道。
	if groundOrderNeedsRunway(order.Type) && airfieldOperatingLanes(airfield) == 0 {
		return fmt.Errorf("%s已经没有可用跑道", airfield.Name)
	}
	switch order.Type {
	case "LAUNCH_CAP", "LAUNCH_ASW", "LAUNCH_COVER", "LAUNCH_RECON", "LAUNCH_STRIKE":
		// 规则书 211 行：CAP 只掩护自己所在 hex 及周围 1 hex。
		// 212 行"指派 CAP 去其他友军上空"在游戏里就是空中掩护任务（LAUNCH_COVER），
		// 它会跟着被掩护的舰队走；CAP 不接受远程坐标，免得飞过去守一个不会跟的格子。
		if order.Type == "LAUNCH_CAP" && order.Coord != "" && order.Coord != airfield.Coord {
			return fmt.Errorf("CAP 只掩护本机场上空；要给其他友军上空提供掩护，请使用 LAUNCH_COVER")
		}
		if sameTaskAssignmentGround(list, order) {
			return nil
		}
		if status != "hangar" && status != "service" && status != "deck" && status != "ready" {
			return fmt.Errorf("只有机库或跑道上待命的算子可以分配任务")
		}
		// 是不是"加入已有的攻击编队"。这个判断要放在机型校验之前：编队里已经有轰炸机时，
		// 后补的战斗机就是护航机，不能按"单架战斗机建新编队"处理。
		joiningExisting := order.TaskID != "" && len(groundTaskAircraft(state, order.TaskID)) > 0
		// 打击编队一旦出击就不能再往里加人：集结逻辑是"全员升空后在机场上空等齐再走"，
		// 已经出发的编队再塞一架，要么让它单独飞过去（分批出击），要么永远等在地面。
		// 侦察组例外：侦察组本来就允许后到的飞机加入同一扇面。
		if joiningExisting && order.Type == "LAUNCH_STRIKE" {
			for _, member := range groundTaskAircraft(state, order.TaskID) {
				if member.Status == "attack" {
					return fmt.Errorf("攻击编队已经离场，不能继续加入飞机")
				}
			}
		}
		for _, aircraft := range list {
			if aircraft.TaskID != "" {
				return fmt.Errorf("算子已经属于其他任务，请先取消原任务")
			}
			if order.Type == "LAUNCH_CAP" && !capEligible(aircraft.Kind, aircraft.Model) {
				return fmt.Errorf("只有战斗机、SBD或D4Y可以执行CAP")
			}
			if order.Type == "LAUNCH_COVER" {
				// 规则书：空中掩护只能由战斗机执行。目标 hex 可以留空，
				// 表示掩护本机场上空（默认值在 Apply 里落成机场坐标）。
				if aircraft.Kind != "fighter" {
					return fmt.Errorf("空中掩护只能由战斗机执行")
				}
				if order.Coord != "" || order.TargetFleetID != "" {
					// 留空表示掩护本机场；填了就必须是己方舰队或己方机场，空 hex 不收。
					if err := ValidateCoverTarget(state, airfield.Faction, order.Coord, order.TargetFleetID); err != nil {
						return err
					}
				}
			}
			if order.Type == "LAUNCH_ASW" && aircraft.Kind == "fighter" {
				return fmt.Errorf("战斗机不能执行反潜巡逻")
			}
			if order.Type == "LAUNCH_RECON" && isSingleSeatAircraft(&aircraft.AircraftState) {
				return fmt.Errorf("单座飞机不能执行扇面搜索")
			}
			// 单架战斗机不能自己组成攻击编队（它没有投弹能力）。但"给已有攻击编队补一架战斗机"
			// 是正常操作——以前这里不看 task_id，补一架 P-40 会被当成单架战斗机建新编队，
			// 报"攻击编队只能由轰炸机和护航战斗机组成"，而编队里明明已经有轰炸机了。
			if order.Type == "LAUNCH_STRIKE" && aircraft.Kind == "fighter" && order.Coord == "" && len(list) == 1 && !joiningExisting {
				return fmt.Errorf("攻击编队只能由轰炸机和护航战斗机组成")
			}
		}
		if order.Type == "LAUNCH_RECON" {
			// 加入已有侦察组时继承原组参数，只需要 task_id。
			joiningExisting := order.TaskID != "" && len(groundTaskAircraft(state, order.TaskID)) > 0
			if !joiningExisting {
				if !ValidReconHeading(order.Heading) {
					return fmt.Errorf("侦察航向必须是E、SE、SW、W、NW或NE")
				}
				if order.SectorWidth != 60 && order.SectorWidth != 120 {
					return fmt.Errorf("侦察扇面只能选择60度或120度")
				}
			}
		}
		if order.Type == "LAUNCH_STRIKE" {
			if order.TargetFleetID != "" {
				if err := ValidateStrikeFleetTarget(state, airfield.Faction, order.TargetFleetID, order.Coord); err != nil {
					return err
				}
			} else if order.Coord != "" {
				return ValidateStrikeTarget(state, airfield.Faction, order.Coord)
			}
		}
		if order.TaskID != "" {
			members := groundTaskAircraft(state, order.TaskID)
			if len(members) == 0 || members[0].Faction != airfield.Faction {
				return fmt.Errorf("要加入的航空任务不存在")
			}
			if members[0].TaskKind != "recon" && members[0].TaskKind != "attack" {
				return fmt.Errorf("只有侦察组和攻击编队可以接受新算子")
			}
			for _, member := range members {
				if member.Status == "attack" {
					return fmt.Errorf("攻击编队已经离场，不能继续加入飞机")
				}
			}
		}
		return nil
	case "LAUNCH_TRANSFER":
		// 陆基转场：从当前机场挪到另一个己方机场。以前这里根本没有这个分支，
		// 机场算子只能 CAP/侦察/打击，凯恩斯、莫尔兹比这种后方基地的飞机
		// 上不了前线，等于一次性摆设。
		//
		// order.Coord 允许留空：界面上是先拖进"转场"任务栏、再在地图上点选目的地，
		// 和打击任务一样分两步提交；没有目的地时算子留在跑道上不起飞。
		if order.Coord == "" {
			return nil
		}
		dest := friendlyAirfieldAtCoord(state, airfield.Faction, order.Coord)
		if order.TargetFleetID != "" {
			dest = nil
		}
		// 目的地不是机场时，允许舰载型飞机补上航母：陆基机场起飞（或从别的机场转来）的
		// F4F/SBD 这类机型可以落在己方航母上，这条以前完全没实现，任务建了却永远设不上目标。
		var host *Unit
		if dest == nil {
			host = friendlyCarrierHostForFleetAt(state, airfield.Faction, order.Coord, order.TargetFleetID, list[0], len(list))
			if host == nil {
				return fmt.Errorf("转场目的地必须是己方机场或还有机库空位的航母")
			}
		}
		if dest != nil && dest.ID == airfield.ID {
			return fmt.Errorf("不能转场到同一个机场")
		}
		if dest != nil && airfield.Type == AirfieldSeaplane && dest.Type != AirfieldSeaplane {
			return fmt.Errorf("水上飞机基地的算子只能转场到另一个水上飞机基地")
		}
		for _, aircraft := range list {
			if err := validateAirfieldTransferCompatibility(dest, aircraft.Kind, unitIsSeaplane(state, aircraft), aircraft.Model); err != nil {
				return err
			}
			if dest == nil && friendlyCarrierHostForFleetAt(state, airfield.Faction, order.Coord, order.TargetFleetID, aircraft, len(list)) == nil {
				return fmt.Errorf("%s无法在%s的航母上降落（机库已满或机型不能上舰）", aircraft.Model, order.Coord)
			}
			limit := SortieRangeForTask(aircraft.BaseRange, LoadoutTank, "transfer")
			if need := Distance(airfield.Coord, order.Coord); need > limit {
				return fmt.Errorf("%s转场航程%d hex（挂副油箱），飞到%s需要%d hex", aircraft.Model, limit, order.Coord, need)
			}
		}
		if dest == nil {
			return nil
		}
		return airfieldHangarFull(state, dest, len(list))
	case "SET_STRIKE_TARGET":
		if len(list) != 1 {
			return fmt.Errorf("只有编队可以设置目标")
		}
		switch list[0].TaskKind {
		case "attack":
			if order.TargetFleetID != "" {
				if err := ValidateStrikeFleetTarget(state, airfield.Faction, order.TargetFleetID, order.Coord); err != nil {
					return err
				}
			} else if err := ValidateStrikeTarget(state, airfield.Faction, order.Coord); err != nil {
				return err
			}
			// 改目标不自动换挂载：岸基算子同理，挂鱼雷就是炸不动跑道。
			return nil
		case "cover":
			// 掩护改目标：只能指向己方舰队或己方机场。
			return ValidateCoverTarget(state, airfield.Faction, order.Coord, order.TargetFleetID)
		case "transfer":
			// 转场改目的地：己方机场，或者有空余机库的己方航母（舰载型飞机）。
			dest := friendlyAirfieldAtCoord(state, airfield.Faction, order.Coord)
			if order.TargetFleetID != "" {
				dest = nil
			}
			members := groundTaskAircraft(state, list[0].TaskID)
			if dest == nil {
				if host := friendlyCarrierHostForFleetAt(state, airfield.Faction, order.Coord, order.TargetFleetID, list[0], len(members)); host == nil {
					return fmt.Errorf("转场目的地必须是己方机场或还有机库空位的航母")
				}
			}
			for _, aircraft := range members {
				if err := validateAirfieldTransferCompatibility(dest, aircraft.Kind, unitIsSeaplane(state, aircraft), aircraft.Model); err != nil {
					return err
				}
			}
			if need, limit := Distance(airfield.Coord, order.Coord), SortieRangeForTask(list[0].BaseRange, LoadoutTank, "transfer"); need > limit {
				return fmt.Errorf("%s转场航程%d hex，飞到%s需要%d hex", list[0].Model, limit, order.Coord, need)
			}
			if dest == nil {
				return nil
			}
			return airfieldHangarFull(state, dest, len(members))
		}
		return fmt.Errorf("只有攻击编队或转场编队可以设置目标")
	case "SET_STRIKE_DISPERSION":
		for _, aircraft := range list {
			if aircraft.TaskKind != "attack" {
				return fmt.Errorf("只有攻击编队可以设置出击方式")
			}
		}
		return nil
	case "LIFT_TO_DECK":
		// 岸基没有升降机：这一栏就是"滑行到跑道"。跑道作业次数只算起降，
		// 整备和滑行不占名额（规则书 258 行），所以这里不设容量限制。
		for _, aircraft := range list {
			switch aircraft.Status {
			case "hangar":
			case "service":
				return fmt.Errorf("%s还在机库整备，整备完成后会自动滑行到跑道", aircraft.Model)
			case "deck":
				return fmt.Errorf("%s已经在滑行", aircraft.Model)
			case "ready":
				return fmt.Errorf("%s已经在跑道上", aircraft.Model)
			default:
				return fmt.Errorf("%s当前状态（%s）不能滑行到跑道", aircraft.Model, groundStatusLabel(aircraft.Status))
			}
		}
		return nil
	case "RETURN_TO_HANGAR":
		for _, aircraft := range list {
			if isCAPStatus(aircraft.Status) || aircraft.Status == "recon" || aircraft.Status == "attack" || aircraft.Status == "attack_holding" {
				return fmt.Errorf("空中的算子请使用 RECOVER_AIR 或等待返航")
			}
		}
		return nil
	case "RECOVER_AIR":
		for _, aircraft := range list {
			if !isCAPStatus(aircraft.Status) {
				return fmt.Errorf("只有空中的CAP／空中掩护算子可以主动回收")
			}
		}
		return nil
	case "PRIORITIZE_AIR_TASK":
		if len(list) != 1 || list[0].TaskID == "" {
			return fmt.Errorf("只有已分配的航空任务可以调整优先级")
		}
		return nil
	default:
		return fmt.Errorf("不支持的航空命令")
	}
}

// groundStatusLabel 把机场算子的内部状态翻成玩家能看懂的话。
// "作业阶段"这个说法容易被误解成机型或任务阶段，实际只是 hangar/service/ready 这类状态。
func groundStatusLabel(status string) string {
	switch status {
	case "hangar":
		return "机库"
	case "service":
		return "整备中"
	case "deck":
		return "跑道上"
	case "ready":
		return "待命"
	default:
		return status
	}
}

func sameTaskAssignmentGround(list []*AirfieldAirUnit, order Order) bool {
	if order.TaskID == "" || (order.Type != "LAUNCH_RECON" && order.Type != "LAUNCH_STRIKE") {
		return false
	}
	taskKind := "recon"
	if order.Type == "LAUNCH_STRIKE" {
		taskKind = "attack"
	}
	for _, aircraft := range list {
		if aircraft.TaskID != order.TaskID || aircraft.TaskKind != taskKind {
			return false
		}
	}
	return len(list) > 0
}

// groundTaskLanes 汇总同一机场里还在组队的同类任务占的栏位。
func groundTaskLanes(state State, airfieldID, kind string) map[int]bool {
	occupied := map[int]bool{}
	for _, aircraft := range state.GroundAir {
		if aircraft.TaskLane <= 0 || aircraft.TaskID == "" || aircraft.TaskKind != kind {
			continue
		}
		if aircraft.AirfieldID != airfieldID {
			continue
		}
		// 已经离场的不占栏位：编队飞走之后面板该把那一栏交出来。
		if airborne(aircraft) {
			continue
		}
		occupied[aircraft.TaskLane] = true
	}
	return occupied
}

// assignGroundTaskLane 同舰载机那套：新编队拿最小空位，加入已有编队沿用原栏位，
// 老存档里没记过栏位的编队现场补一个并同步给全组。
func assignGroundTaskLane(state *State, aircraftList []*AirfieldAirUnit, existing []*AirfieldAirUnit, airfieldID, kind string, prefer int) int {
	lane := 0
	if len(existing) > 0 && existing[0].TaskLane > 0 {
		lane = existing[0].TaskLane
	} else {
		lane = freeTaskLane(groundTaskLanes(*state, airfieldID, kind), prefer)
		for _, member := range existing {
			member.TaskLane = lane
		}
	}
	for _, aircraft := range aircraftList {
		aircraft.TaskLane = lane
	}
	return lane
}

// ApplyGroundAirOrder 执行机场航空命令。与舰载机保持同一套阶段语义，只是升降机换成滑行到跑道。
func ApplyGroundAirOrder(state *State, order Order) []EngineEvent {
	ids := airOrderIDs(order)
	list := make([]*AirfieldAirUnit, 0, len(ids))
	for _, id := range ids {
		// 改目标/改出击方式/优先级这类命令的载荷是"编队牌 tag"，不是算子 ID：
		// 校验阶段按 TaskID 回退解析，执行阶段以前只看 state.GroundAir[id]，
		// 于是命令校验通过、落到执行时找不到算子，静默什么都不做——
		// 玩家看到的就是"点了转场目的格但没生效"。
		if aircraft := groundAircraftForOrderID(state, id, groundTaskLevelOrder(order.Type)); aircraft != nil {
			list = append(list, aircraft)
		}
	}
	if len(list) == 0 {
		return nil
	}
	airfield := airfieldFor(state, list[0].AirfieldID)
	if airfield == nil {
		return nil
	}
	switch order.Type {
	case "LAUNCH_CAP", "LAUNCH_ASW", "LAUNCH_COVER", "LAUNCH_RECON", "LAUNCH_STRIKE", "LAUNCH_TRANSFER":
		if sameTaskAssignmentGround(list, order) {
			return []EngineEvent{{Type: "air_task_unchanged", Audience: airfield.Faction, Text: "算子已在当前任务中，无需重复加入"}}
		}
		kind := missionKindFromOrder(order.Type)
		taskID := order.TaskID
		priority := 0
		if kind == MissionCap {
			taskID = "af-" + airfield.ID + "-cap"
		}
		if taskID == "" {
			// 机场任务同样使用持久化序号生成编队牌 tag：以前直接拿第一架飞机的 ID 当钥匙，
			// 同一批飞机第二次出击会和上一次的牌子撞号。
			taskID = newFlightTag(state)
		}
		existingTask := groundTaskAircraft(*state, taskID)
		if len(existingTask) > 0 {
			priority = existingTask[0].Priority
		} else {
			// 优先级按机场各自编号：新编队排到本机场队尾，别的机场置顶不影响这里。
			priority = 1
			for _, aircraft := range state.GroundAir {
				if aircraft.AirfieldID == airfield.ID && aircraft.Priority >= priority {
					priority = aircraft.Priority + 1
				}
			}
		}
		// 栏位跟着编队走：新编队拿当前空着的最小栏位，加入已有编队沿用它的栏位。
		assignGroundTaskLane(state, list, existingTask, airfield.ID, string(kind), order.Lane)
		if kind == MissionStrike && len(existingTask) > 0 {
			order.Coord = existingTask[0].TargetCoord
			order.TargetFleetID = existingTask[0].TargetFleetID
		}
		events := []EngineEvent{}
		mismatch := []string{}
		seenMismatch := map[string]bool{}
		for _, aircraft := range list {
			beginGroundMission(aircraft, taskID, kind, priority)
			switch kind {
			case MissionRecon:
				heading := order.Heading
				sector := order.SectorWidth
				// 加入已有侦察组时没写参数：继承原组航向和扇面。
				if existing := groundTaskAircraft(*state, taskID); len(existing) > 0 {
					leader := existing[0]
					if !ValidReconHeading(strings.ToUpper(heading)) {
						heading = leader.Heading
					}
					if sector != 60 && sector != 120 {
						sector = leader.SectorWidth
					}
				}
				// 半径按机型上限，不来自命令：以前这里完全没赋值，机场侦察机的
				// ReconRadius 停在 0，起飞当回合就满足"已扫完扇面"直接返航。
				assignGroundReconMission(aircraft, heading, sector)
			case MissionStrike:
				assignGroundStrikeMission(state, aircraft, order.Coord)
				if order.TargetFleetID != "" {
					aircraft.TargetFleetID = resolveEnemyFleetID(*state, aircraft.Faction, order.TargetFleetID)
					if coord, ok := strikeFleetCoord(*state, aircraft.Faction, order.TargetFleetID); ok {
						aircraft.TargetCoord = coord
					}
				}
			case MissionCover:
				// 留空 = 掩护本机场上空；点了己方舰队就跟着它走，点了己方机场就守那个机场。
				coord := coverOrderCoord(*state, aircraft.Faction, order.Coord, order.TargetFleetID)
				if order.Coord == "" && order.TargetFleetID == "" {
					coord = airfield.Coord
				} else {
					bindCoverTarget(*state, &aircraft.AircraftState, coord, order.TargetFleetID)
				}
				aircraft.TargetCoord = coord
				aircraft.Returning = false
			case MissionASW:
				// 反潜巡逻守本机场上空：机场不会动，巡逻点固定在基地。
				aircraft.TargetCoord = airfield.Coord
				aircraft.Coord = airfield.Coord
				aircraft.Returning = false
			case MissionTransfer:
				aircraft.TargetCoord = order.Coord
				aircraft.Returning = false
				aircraft.TargetFleetID = ""
				if order.Coord != "" {
					// 目标是舰队时记下舰队 ID，下一回合开始就按舰队当前位置追。
					if id := order.TargetFleetID; id != "" {
						if _, ok := friendlyFleetCoord(*state, airfield.Faction, id); ok {
							aircraft.TargetFleetID = id
						}
					} else if friendlyAirfieldAtCoord(*state, airfield.Faction, order.Coord) == nil {
						aircraft.TargetFleetID = friendlyFleetIDAt(*state, airfield.Faction, order.Coord)
					}
				}
			default:
				// CAP 同样是指定目标：不填就守本机场上空。
				target := order.Coord
				if target == "" {
					target = airfield.Coord
				}
				assignGroundCapMission(aircraft, target)
			}
			// 空载按任务自动配弹；攻击挂载不适配时保留并提示，转场/CAP/空中掩护自动卸掉不合适的挂载。
			if notice := disarmNotice(string(kind), aircraft.Loadout); notice != "" {
				entry := aircraft.Model + "：" + notice
				if !seenMismatch[entry] {
					seenMismatch[entry] = true
					mismatch = append(mismatch, entry)
				}
			}
			if reason := loadoutTaskMismatchFor(*state, aircraft.Faction, aircraft.Kind, string(kind), groundTaskTargetKind(*state, aircraft), aircraft.Loadout); reason != "" {
				entry := aircraft.Model + "：" + reason
				if !seenMismatch[entry] {
					seenMismatch[entry] = true
					mismatch = append(mismatch, entry)
				}
				continue
			}
			// 按任务换挂载：对舰优先鱼雷、对地挂炸弹；转场强制使用副油箱。
			previousLoadout := aircraft.Loadout
			prepared := aircraft.Loadout != LoadoutNone && !aircraft.Damaged && aircraft.Maintenance == 0 && (aircraft.Status == "deck" || aircraft.Status == "ready" || (aircraft.Status == "hangar" && aircraft.LoadoutManual))
			applyGroundLoadout(*state, aircraft)
			if kind == MissionRecon {
				aircraft.ReconRadius = GroundReconRadiusFor(*state, aircraft)
			}
			loadoutChanged := previousLoadout != aircraft.Loadout
			if loadoutChanged && previousLoadout != LoadoutNone {
				// 已经挂弹的飞机换挂载（含转场自动换副油箱）必须重新整备 1 回合。
				aircraft.Status = "service"
			}
			if aircraft.Status == "hangar" {
				// 挂载没变且已经整备好的旧存档算子可以直接滑行；其他情况先完成整备。
				if prepared && !loadoutChanged {
					aircraft.Status = "deck"
				} else {
					aircraft.Status = "service"
				}
			}
			if aircraft.Status == "ready" && !((kind == MissionStrike || kind == MissionTransfer) && aircraft.TargetCoord == "") {
				if !state.LaunchWindowOpen() && !fromSeaplaneBase(*state, aircraft) {
					events = append(events, EngineEvent{Type: "air_launch_delayed", Audience: airfield.Faction, Text: aircraft.Model + state.launchWindowHint()})
					continue
				}
				if !useRunwayOperation(airfield, runwayDirectionLaunch) {
					events = append(events, EngineEvent{Type: "airfield_congested", Audience: airfield.Faction, Text: fmt.Sprintf("%s起飞跑道作业已满，%s顺延到后续回合", airfield.Name, aircraft.Model)})
					continue
				}
				launchGroundAircraft(state, aircraft, airfield)
				events = append(events, EngineEvent{Type: "air_launched", Audience: airfield.Faction, Text: fmt.Sprintf("%s从%s跑道起飞", aircraft.Model, airfield.Name)})
			}
		}
		if len(mismatch) > 0 {
			sort.Strings(mismatch)
			hint := strikeLoadoutMismatchHint(mismatch)
			if kind == MissionCap || kind == MissionCover {
				hint = patrolDisarmHint(mismatch)
			}
			events = append(events, EngineEvent{Type: "air_loadout_mismatch", Audience: airfield.Faction, Text: hint})
		}
		if kind == MissionStrike {
			events = append(events, departReadyGroundAttacks(state)...)
		}
		return events
	case "SET_STRIKE_TARGET":
		taskID := list[0].TaskID
		kind := list[0].TaskKind
		for _, aircraft := range groundTaskAircraft(*state, taskID) {
			if kind == "attack" {
				if aircraft.Returning {
					continue
				}
				setGroundStrikeTarget(state, aircraft, airfield.Faction, order.Coord)
				if order.TargetFleetID != "" {
					aircraft.TargetFleetID = resolveEnemyFleetID(*state, aircraft.Faction, order.TargetFleetID)
					if coord, ok := strikeFleetCoord(*state, airfield.Faction, order.TargetFleetID); ok {
						aircraft.TargetCoord = coord
					}
				}
				continue
			}
			// 掩护 / 转场改目标。
			aircraft.TargetCoord = order.Coord
			aircraft.Returning = false
			aircraft.TargetFleetID = ""
			switch kind {
			case "cover":
				coord := coverOrderCoord(*state, aircraft.Faction, order.Coord, order.TargetFleetID)
				aircraft.TargetCoord = coord
				bindCoverTarget(*state, &aircraft.AircraftState, coord, order.TargetFleetID)
			case "transfer":
				// 转场到舰队时必须记住舰队 ID：hex 只是玩家点选那一刻舰队所在的位置。
				// 以前只认 hex，舰队开出去一格，下一回合就判成"目的地不再是我方机场或航母"，
				// 整队白飞一趟再返回原基地（把凯恩斯的 F4F 转场到 TF11 就是这么丢的）。
				if id := order.TargetFleetID; id != "" {
					if _, ok := friendlyFleetCoord(*state, airfield.Faction, id); ok {
						aircraft.TargetFleetID = id
					}
				} else if friendlyAirfieldAtCoord(*state, airfield.Faction, order.Coord) == nil {
					aircraft.TargetFleetID = friendlyFleetIDAt(*state, airfield.Faction, order.Coord)
				}
			}
		}
		text := fmt.Sprintf("攻击编队目标设为%s", order.Coord)
		switch kind {
		case "cover":
			text = fmt.Sprintf("空中掩护目标设为%s", order.Coord)
		case "transfer":
			text = fmt.Sprintf("转场目的地设为%s", order.Coord)
		}
		events := []EngineEvent{{Type: "strike_target_set", Audience: airfield.Faction, Text: text}}
		// 岸基同理：改目标不自动换挂载，挂鱼雷去打机场就是投不出，只提示不动手。
		if kind == "attack" {
			if models := groundStrikeLoadoutMismatchModels(*state, groundTaskAircraft(*state, taskID)); len(models) > 0 {
				events = append(events, EngineEvent{Type: "air_loadout_mismatch", Audience: airfield.Faction, Text: strikeLoadoutMismatchHint(models)})
			}
			events = append(events, departReadyGroundAttacks(state)...)
		}
		return events
	case "SET_STRIKE_DISPERSION":
		taskID := list[0].TaskID
		mode := "集中出击"
		if order.Disperse {
			mode = "分批出击"
		}
		for _, aircraft := range groundTaskAircraft(*state, taskID) {
			aircraft.Disperse = order.Disperse
		}
		events := []EngineEvent{{Type: "strike_dispersion_set", Audience: airfield.Faction, Text: "攻击任务改为" + mode}}
		return append(events, departReadyGroundAttacks(state)...)
	case "LIFT_TO_DECK":
		// 岸基版"拖进甲板栏"：机库里的算子手动滑行到跑道（下一步跑道上待命）。
		for _, aircraft := range list {
			aircraft.Status = "deck"
		}
		return []EngineEvent{{Type: "airfield_taxi", Audience: airfield.Faction, Text: fmt.Sprintf("%d个岸基算子开始滑行到%s跑道", len(list), airfield.Name)}}
	case "RETURN_TO_HANGAR":
		for _, aircraft := range list {
			aircraft.Status = "hangar"
			// 规则书 190 行：主动撤回的算子同时取消自动循环。
			disarmGroundTaskCycle(aircraft)
			aircraft.TaskID = ""
			aircraft.TaskKind = ""
			aircraft.TaskLane = 0
			aircraft.TargetCoord = ""
			aircraft.TargetFleetID = ""
			aircraft.Heading = ""
		}
		events := []EngineEvent{{Type: "air_returned_to_hangar", Audience: airfield.Faction, Text: "机场算子已取消任务并回到机库"}}
		return append(events, departReadyGroundAttacks(state)...)
	case "RECOVER_AIR":
		label := "CAP"
		for _, aircraft := range list {
			if aircraft.TaskKind == "cover" {
				label = "空中掩护"
			}
			aircraft.Status = "recovery"
			aircraft.Returning = true
			// 规则书 190 行：主动回收的飞机会取消循环任务。
			disarmGroundTaskCycle(aircraft)
			aircraft.TaskID = ""
			aircraft.TaskKind = ""
			aircraft.TaskLane = 0
		}
		return []EngineEvent{{Type: "air_recovered", Audience: airfield.Faction, Text: "机场" + label + "算子开始返航"}}
	case "SET_AIR_CYCLE":
		// 规则书 191 行：点算子开关自动任务循环，机场算子和舰载机同一套语义。
		toggled := 0
		for _, aircraft := range list {
			if order.Cycle {
				kind := aircraft.TaskKind
				if kind == "" {
					kind = aircraft.CycleKind
				}
				if kind == "" && aircraft.Status == string(MissionCap) {
					kind = string(MissionCap)
				}
				enableGroundTaskCycle(aircraft, kind)
			} else {
				disarmGroundTaskCycle(aircraft)
			}
			toggled++
		}
		label := "已开启"
		if !order.Cycle {
			label = "已取消"
		}
		return []EngineEvent{{Type: "air_cycle_toggled", Audience: airfield.Faction, Text: fmt.Sprintf("%d个机场算子的自动任务循环%s", toggled, label)}}
	case "PRIORITIZE_AIR_TASK":
		// 优先级按机场各自编号：置顶只挤动同一机场的其他编队（含已经排在 1 的，不再并列）。
		selected := list[0]
		for _, aircraft := range state.GroundAir {
			if aircraft.Faction != selected.Faction || aircraft.AirfieldID != selected.AirfieldID || aircraft.TaskID == "" {
				continue
			}
			if aircraft.TaskID == selected.TaskID {
				aircraft.Priority = 1
			} else {
				aircraft.Priority++
			}
		}
		return []EngineEvent{{Type: "air_task_prioritized", Audience: airfield.Faction, Text: "机场任务已调整为最高优先级"}}
	}
	return nil
}

// launchGroundAircraft 让跑道上的算子离场：记录起飞顶点并进入对应任务状态。
func launchGroundAircraft(state *State, aircraft *AirfieldAirUnit, airfield *Airfield) {
	aircraft.DeckCycle = false
	aircraft.DeckService = false
	aircraft.Status = aircraft.TaskKind
	if aircraft.TaskKind == "attack" {
		aircraft.Status = "attack_holding"
	}
	aircraft.OriginCoord = airfield.Coord
	aircraft.Coord = airfield.Coord
	aircraft.ReconDistance = 0
	aircraft.Returning = false
	aircraft.TrackingFleetID = ""
	// 新的出击重新计"回不回得来"：上一轮留下的警告标记必须清掉。
	aircraft.NightWarned = false
}

// AdvanceGroundAir 推进机场上的空中算子：CAP 盘旋、侦察扇面、攻击编队飞行与接敌、返航降落。
func AdvanceGroundAir(state *State) []EngineEvent {
	events, deferred := advanceGroundFlightsBeforeRecovery(state)
	events = append(events, advanceGroundDeferred(state, deferred)...)
	return append(events, splitGroundReturningMembers(state)...)
}

func groundAirDeferredToRecovery(state State, aircraft *AirfieldAirUnit) bool {
	if aircraft == nil || !airborne(aircraft) {
		return false
	}
	if aircraft.Status == "transfer" || aircraft.Status == "attack_holding" {
		return true
	}
	if aircraft.Returning {
		if aircraft.Status != "recon" {
			return true
		}
		if af := airfieldFor(&state, aircraft.AirfieldID); af != nil && aircraft.Coord == af.Coord {
			return true
		}
	}
	return false
}

func advanceGroundFlightsBeforeRecovery(state *State) ([]EngineEvent, []string) {
	events := []EngineEvent{}
	ids := make([]string, 0, len(state.GroundAir))
	for id := range state.GroundAir {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	deferred := make([]string, 0)
	processedAttack := map[string]bool{}
	for _, id := range ids {
		aircraft := state.GroundAir[id]
		if aircraft == nil {
			continue
		}
		if groundAirDeferredToRecovery(*state, aircraft) {
			deferred = append(deferred, id)
			continue
		}
		events = append(events, advanceSingleGroundAir(state, aircraft, processedAttack)...)
	}
	return events, deferred
}

func advanceGroundDeferred(state *State, ids []string) []EngineEvent {
	events := []EngineEvent{}
	processedAttack := map[string]bool{}
	for _, id := range ids {
		aircraft := state.GroundAir[id]
		if aircraft == nil {
			continue
		}
		events = append(events, advanceSingleGroundAir(state, aircraft, processedAttack)...)
	}
	return events
}

func updateGroundAttackFormation(state *State, taskID string) []EngineEvent {
	members := groundTaskAircraft(*state, taskID)
	if len(members) == 0 {
		return nil
	}
	if members[0].Disperse {
		holding := []*AirfieldAirUnit{}
		for _, member := range members {
			if !member.Returning && member.Status == "attack_holding" {
				holding = append(holding, member)
			}
		}
		if len(holding) == 0 || holding[0].TargetCoord == "" {
			return nil
		}
		waveID := newFlightTag(state)
		for _, member := range holding {
			member.TaskID = waveID
			member.Status = "attack"
			member.disengage()
			member.SearchTurns = 0
			member.SearchHeading = ""
		}
		return []EngineEvent{{Type: "attack_departed", Audience: holding[0].Faction, Text: fmt.Sprintf("分批出击：%d个算子组成独立攻击波次，离开机场", len(holding))}}
	}
	if !groundTaskReadyToDepart(*state, taskID) {
		return nil
	}
	for _, member := range members {
		if !member.Returning {
			member.Status = "attack"
		}
	}
	return []EngineEvent{{Type: "attack_departed", Audience: members[0].Faction, Text: fmt.Sprintf("%s攻击编队全部升空，离开机场", members[0].Model)}}
}

func departReadyGroundAttacks(state *State) []EngineEvent {
	events := []EngineEvent{}
	seen := map[string]bool{}
	ids := sortedGroundAirIDsAll(*state)
	for _, id := range ids {
		aircraft := state.GroundAir[id]
		if aircraft == nil || aircraft.Status != "attack_holding" || aircraft.Returning || aircraft.TaskID == "" || seen[aircraft.TaskID] {
			continue
		}
		seen[aircraft.TaskID] = true
		events = append(events, updateGroundAttackFormation(state, aircraft.TaskID)...)
	}
	return events
}

func advanceGroundRecoveryAndLaunch(state *State, deferred []string) []EngineEvent {
	events := advanceGroundDeferred(state, deferred)
	events = append(events, launchReadyGroundTasks(state)...)
	events = append(events, departReadyGroundAttacks(state)...)
	events = append(events, splitGroundReturningMembers(state)...)
	return events
}

func advanceSingleGroundAir(state *State, aircraft *AirfieldAirUnit, processedAttack map[string]bool) []EngineEvent {
	events := []EngineEvent{}
	if !airborne(aircraft) {
		// 地面上的算子不可能是"返航中"：落地那一刻就该清掉。老存档里可能留着 true，
		// 这里统一纠正——否则它会被当成"已经在回家"的成员，跳过设目标、也进不了编队出发判定。
		aircraft.Returning = false
		if aircraft.Status == "hangar" {
			refillGroundFuelForLoadout(aircraft)
		}
		// 检修与损伤修复：以前只有舰载机会递减 Maintenance、掷修复判定，
		// 机场算子一旦带着待修标记落地就永远不能再分配任务（表现为"飞机明明停在
		// 机库里，却一直提示检修中"）。这里按同一套节奏处理。
		if aircraft.Maintenance > 0 {
			aircraft.Maintenance--
		}
		if aircraft.Damaged && aircraft.Status == "hangar" {
			if probabilityRoll(&state.RNGState) < aircraftRepairChance(*state, aircraft.Faction) {
				aircraft.Damaged = false
				events = append(events, EngineEvent{Type: "aircraft_repaired", Audience: aircraft.Faction, Text: aircraft.Model + "损伤修复完成，可以重新分配任务"})
			}
		}
		// 任务循环：落回机库的 CAP／空中掩护／侦察按原参数重新整备再出动（规则书 188 行）。
		events = append(events, restartCycledGroundTask(state, aircraft)...)
		return events
	}
	events = append(events, searchGroundStrikeAircraft(state, aircraft)...)
	switch aircraft.Status {
	case "cap":
		// CAP 和空中掩护是同一套机制：飞向指定目标（舰队或机场）上空，
		// 覆盖目标周围 1 格，敌机进入就爆发空战。以前 CAP 只是原地烧油，
		// 指定别处舰队上空无异于设了不用。
		if aircraft.Returning {
			events = append(events, advanceGroundAirReturn(state, aircraft)...)
		} else if !processedAttack[aircraft.TaskID] {
			events = append(events, advanceGroundPatrol(state, aircraft, "cap")...)
			processedAttack[aircraft.TaskID] = true
		}
	case "asw":
		if aircraft.Returning {
			events = append(events, advanceGroundAirReturn(state, aircraft)...)
		} else if !processedAttack[aircraft.TaskID] {
			events = append(events, advanceGroundPatrol(state, aircraft, "asw")...)
			processedAttack[aircraft.TaskID] = true
		}
	case "recon":
		events = append(events, advanceGroundRecon(state, aircraft)...)
	case "attack_holding":
		// 被召回的等待编队要立刻往回飞：以前这里不看 Returning，召回后还在原地持
		// 续扣油，直到燃油耗尽——和舰载机那边修过的"卡在空中"是同一个形状。
		if aircraft.Returning {
			events = append(events, advanceGroundAirReturn(state, aircraft)...)
			break
		}
		// 集中出击等待全员；分批出击只集结当前已经升空的波次。
		if groundTaskReadyToDepart(*state, aircraft.TaskID) || (aircraft.Disperse && aircraft.TargetCoord != "") {
			events = append(events, updateGroundAttackFormation(state, aircraft.TaskID)...)
		} else if airfieldFor(state, aircraft.AirfieldID) != nil && aircraft.AvailableRange() <= airfieldRtbDistance(*state, aircraft) {
			// 等编队的时候也要看油：剩的航程只够回家就自己退出，别在跑道上空烧干。
			aircraft.Returning = true
			events = append(events, EngineEvent{Type: "attack_rtb", Audience: aircraft.Faction, Text: fmt.Sprintf("%s剩余航程%d不足以往返，脱离攻击编队返航", aircraft.Model, aircraft.AvailableRange())})
		} else {
			aircraft.Spend(1)
		}
	case "attack":
		if aircraft.Returning {
			events = append(events, advanceGroundAirReturn(state, aircraft)...)
		} else if !processedAttack[aircraft.TaskID] {
			events = append(events, advanceGroundAttack(state, aircraft)...)
			processedAttack[aircraft.TaskID] = true
		}
	case "cover":
		// 返航的掩护机必须逐架处理：advanceGroundAirReturn 只飞传进去的那一架，
		// 以前它被 processedAttack 整队挡在门外，一个 3 机掩护队每回合只有排第一的那架
		// 往回飞，另外两架原地等着——入夜前根本回不了家（表现就是"掩护不自动返航"）。
		// 还在值班的才需要整队一次（advanceGroundPatrol 自己会遍历成员）。
		if aircraft.Returning {
			events = append(events, advanceGroundAirReturn(state, aircraft)...)
		} else if !processedAttack[aircraft.TaskID] {
			events = append(events, advanceGroundPatrol(state, aircraft, "cover")...)
			processedAttack[aircraft.TaskID] = true
		}
	case "transfer":
		// 转场同理：逐架往各自机场飞。以前这里不看 Returning，一直走 advanceGroundTransfer，
		// 目的地被清空后每回合都判一次"目的地不再是我方机场"，目标在原点和其他机场之间来回跳。
		if aircraft.Returning {
			events = append(events, advanceGroundAirReturn(state, aircraft)...)
		} else if !processedAttack[aircraft.TaskID] {
			events = append(events, advanceGroundTransfer(state, aircraft)...)
			processedAttack[aircraft.TaskID] = true
		}
	}
	return events
}

// groundAirSpeed 返回机场算子每回合能飞几格。
// 规则书 197 行：水上飞机和双翼机每回合移动 1 hex，其他飞机 2 hex。
// 机场算子上没有独立的水上飞机标记——水上飞机只可能停在水上基地，按基地类型判断。
// groundAirStepsThisTurn 是机场算子本回合的飞行步数：水机基地起降的也算水上飞机速度。
func groundAirStepsThisTurn(state *State, aircraft *AirfieldAirUnit) int {
	if aircraft == nil {
		return 2
	}
	groundCruiseKts(*state, aircraft)
	return aircraftStepsThisTurn(*state, &aircraft.AircraftState)
}

// groundStrikeTargetPresent 判断目标 hex 上现在还有没有可打的目标（敌方舰队或机场，含己方机场清滩）。
func groundStrikeTargetPresent(state State, faction, coord string) bool {
	if coord == "" {
		return false
	}
	for _, unit := range state.Units {
		if unit != nil && unit.Faction != faction && unit.Coord == coord {
			return true
		}
	}
	return strikeAirfieldAt(state, faction, coord) != nil
}

// groundStrikeSearch 目标 hex 上已经无敌舰时继续搜索：正前方 50%、两个斜前方各 25%，
// 剩余航程只够回家就停止搜索返航。
// 以前机场编队到了空 hex 就原地不动——既不搜索也不返航，油耗停在原地，
// 一队陆攻会在空中僵住几十回合。
func groundStrikeSearch(state *State, aircraft *AirfieldAirUnit, budget int) []EngineEvent {
	// budget 是本回合还剩几步可走：赶路已经用完整回合的 2 hex 时，这回合只做判定不再移动。
	if budget <= 0 {
		return nil
	}
	members := groundTaskAircraft(*state, aircraft.TaskID)
	events := []EngineEvent{}
	moved := false
	for _, member := range members {
		if member.Returning {
			continue
		}
		if member.Heading == "" {
			if heading := headingBetween(member.OriginCoord, member.TargetCoord); heading != "" {
				member.Heading = heading
			} else {
				member.Heading = "E"
			}
		}
		if member.Range() <= airfieldRtbDistance(*state, member)+2 {
			member.Returning = true
			events = append(events, EngineEvent{Type: "attack_rtb", Audience: member.Faction, Text: fmt.Sprintf("%s剩余航程%d，只够返航，停止搜索", member.Model, member.Range())})
			continue
		}
		if member.SearchHeading == "" {
			member.SearchHeading = member.Heading
		}
		chosenHeading, next := chooseSearchStep(state, member, member.SearchHeading)
		if next == "" {
			member.Returning = true
			continue
		}
		member.Coord = next
		member.SearchHeading = chosenHeading
		// 把目标点跟着搜索位置一起前移：下一回合仍然走"已抵达目标格"的分支，
		// 继续判定有没有敌舰，而不是因为目标在身后就再也推进不了。
		member.TargetCoord = next
		member.Spend(1)
		moved = true
	}
	if len(members) > 0 {
		aircraft.TargetCoord = members[0].TargetCoord
	}
	if moved {
		events = append(events, EngineEvent{Type: "attack_searching_move", Audience: aircraft.Faction, Text: fmt.Sprintf("%s编队在%s没有发现敌舰，继续向外搜索", aircraft.Model, aircraft.Coord)})
	}
	return events
}

// advanceGroundAttack 让机场打击编队朝目标推进：非水上飞机每回合 2 格（规则书 197 行），
// 抵达目标 hex 后调用空袭结算；燃油只够回家时提前掉头。
func advanceGroundAttack(state *State, aircraft *AirfieldAirUnit) []EngineEvent {
	members := groundTaskAircraft(*state, aircraft.TaskID)
	if aircraft.TargetCoord == "" {
		for _, member := range members {
			member.Spend(1)
		}
		return nil
	}
	// 编队认的是"那支舰队"，不是起飞时那一格 hex：出航途中每一回合都按最新情报
	// 校正一次目标，再朝它飞。以前只在抵达之后才校正，于是整队对着旧坐标飞一整段、
	// 扑空、再掉头去追——白扔航程，还经常追不上。
	events := []EngineEvent{}
	// 已经接敌成功的陆基编队（与舰载编队一致，规则书 11.2）：先进入目标上空——挪过去、扣 1 点航程，
	// 这一回合到此为止；下一回合才发起空袭，空袭那一回合参战算子各扣 1 点航程。
	// 接敌时就已经在目标上空的（同格接敌、打的是固定机场）不用再花一回合进入。
	if aircraft.Engaged && !aircraft.Returning {
		cores := make([]*AircraftState, 0, len(members))
		formation := make([]Aircraft, 0, len(members))
		for _, member := range members {
			cores = append(cores, member.Core())
			formation = append(formation, member)
		}
		if !aircraft.Striking {
			events = append(events, trackEngagedTarget(state, aircraft.Faction, cores)...)
			if strikeApproach(cores) {
				return append(events, EngineEvent{Type: "attack_over_target", Audience: aircraft.Faction, Text: fmt.Sprintf("%s编队进入%s上空，下回合发起空袭", formationLabelFor(formation), aircraft.TargetCoord)})
			}
		}
		strikeFuelBurn(cores)
		restore := projectGroundTaskIntoAircraft(state, aircraft.TaskID)
		var strikeEvents []EngineEvent
		if aircraft.TargetFleetID == "" && strikeAirfieldAt(*state, aircraft.Faction, aircraft.TargetCoord) != nil {
			strikeEvents = resolveGroundStrike(state, aircraft.TaskID, aircraft.TargetCoord)
		} else {
			strikeEvents = resolveAirStrike(state, aircraft.TaskID, aircraft.TargetCoord)
		}
		restore()
		// 空袭已经发起（或者目标已经不在了）：接敌状态到此为止。
		for _, member := range members {
			member.disengage()
		}
		if len(strikeEvents) > 0 {
			return strikeEvents
		}
		events = append(events, EngineEvent{Type: "attack_target_lost", Audience: aircraft.Faction, Text: fmt.Sprintf("%s的目标%s已无敌军，重新搜索", aircraft.Model, aircraft.TargetCoord)})
	}
	events = append(events, retargetGroundStrikeToContact(state, aircraft, members)...)
	if aircraft.Coord != aircraft.TargetCoord {
		events = append(events, interceptGroundStrike(state, aircraft)...)
		// 前出拦截可能打掉领队：剩下的成员接着飞，不能留着一个已经不存在的指针往下走。
		members = groundTaskAircraft(*state, aircraft.TaskID)
		if len(members) == 0 {
			return events
		}
		aircraft = members[0]
	}
	isAirfieldTarget := aircraft.TargetFleetID == "" && strikeAirfieldAt(*state, aircraft.Faction, aircraft.TargetCoord) != nil
	alreadyInEngageRange := aircraft.Coord == aircraft.TargetCoord || (!isAirfieldTarget && canAttemptFleetEngageAt(*state, aircraft, aircraft.Coord))
	// 本回合已经飞了几格：接敌失败后的外扩搜索同样受本回合航速限制。
	groundStepsFlown := 0
	for _, member := range members {
		if member.Returning || member.Status != "attack" || member.Coord == member.TargetCoord || alreadyInEngageRange {
			continue
		}
		steps := 0
		for step := 0; step < groundAirStepsThisTurn(state, member) && member.Coord != member.TargetCoord; step++ {
			next := nextGroundFlightCoord(*state, member, member.Coord, member.TargetCoord)
			if next == "" {
				break
			}
			probe := *member
			probe.Coord = next
			probe.Spend(1)
			if next != member.TargetCoord && airfieldFor(state, member.AirfieldID) != nil && probe.AvailableRange() <= airfieldRtbDistance(*state, &probe) {
				need := airfieldRtbDistance(*state, member)
				member.Returning = true
				events = append(events, EngineEvent{Type: "attack_rtb", Audience: member.Faction, Text: fmt.Sprintf("%s剩余航程%d，只够返航（需%d），脱离打击编队返航", member.Model, member.AvailableRange(), need)})
				break
			}
			member.Coord = next
			member.Spend(1)
			steps++
			if !isAirfieldTarget && canAttemptFleetEngageAt(*state, member, member.Coord) {
				break
			}
		}
		if member.ID == aircraft.ID {
			groundStepsFlown = steps
		}
	}
	inEngageRange := aircraft.Coord == aircraft.TargetCoord || (!isAirfieldTarget && canAttemptFleetEngageAt(*state, aircraft, aircraft.Coord))
	if !inEngageRange {
		return events
	}
	events = append(events, retargetGroundStrikeToContact(state, aircraft, members)...)
	if isAirfieldTarget {
		// 机场为固定目标：抵达后直接标记已接敌，编队已经在它上空，下一回合发起对地攻击或清滩（规则书 11.2）。
		for _, member := range members {
			member.Engaged = true
			member.Striking = true
		}
		return append(events, EngineEvent{Type: "attack_engaged", Audience: aircraft.Faction, Text: fmt.Sprintf("%s抵达%s目标机场上空，下回合发起对地攻击或清滩", aircraft.Model, aircraft.TargetCoord)})
	}
	if state.EngageTried == nil || !state.EngageTried[aircraft.TaskID] {
		events = append(events, tryEngage(state, aircraft, aircraft.Coord)...)
	}
	if aircraft.Engaged {
		return events
	}
	// 接敌失败：沿航向继续搜索移动，移动后再次判定接敌（规则书 11.2）。
	for _, member := range members {
		member.OpportunityAttack = !member.Returning && !member.Bombed
	}
	budget := groundAirStepsThisTurn(state, aircraft) - groundStepsFlown
	if budget < 0 {
		budget = 0
	}
	beforeCoord := aircraft.Coord
	events = append(events, groundStrikeSearch(state, aircraft, budget)...)
	if !aircraft.Returning && aircraft.Coord != beforeCoord && canAttemptFleetEngageAt(*state, aircraft, aircraft.Coord) {
		events = append(events, tryEngage(state, aircraft, aircraft.Coord)...)
	}
	return events
}

// interceptGroundStrike 让一支还在途中的陆基打击编队接受敌方雷达发现判定和 CAP 前出拦截，
// 规则与舰载打击编队完全一致（规则书 11.3：对"每个来袭编队"判定，没有把陆基编队排除在外）。
// 以前这一步只接在舰载路径上，陆基空袭从不触发 CAP 前出，"提前发现 → 损管 +1"也从不生效。
//
// 拦截按舰载机算子结算：先把机场算子投影进 state.Aircraft，打完把损伤、撤退、
// 抛掉的炸弹和"已被发现"写回机场算子。
func interceptGroundStrike(state *State, aircraft *AirfieldAirUnit) []EngineEvent {
	if !groundStrikeAirborne(*state, aircraft.TaskID) {
		return nil
	}
	restore := projectGroundTaskIntoAircraft(state, aircraft.TaskID)
	defer restore()
	// 只带上路的成员：还没离场（attack_holding）或已经返航的不算来袭兵力。
	attackers := []*AirUnit{}
	for _, member := range taskAircraft(*state, aircraft.TaskID) {
		if member.Status == "attack" && !member.Returning {
			attackers = append(attackers, member)
		}
	}
	if len(attackers) == 0 {
		return nil
	}
	return interceptAirTask(state, aircraft.Faction, aircraft.Coord, attackers)
}

// groundStrikeAirborne 判断这支机场打击编队里有没有已经离场、还在执行任务的成员。
func groundStrikeAirborne(state State, taskID string) bool {
	for _, member := range groundTaskAircraft(state, taskID) {
		if !member.Returning && member.Status == "attack" {
			return true
		}
	}
	return false
}

// retargetGroundStrikeToContact 是机场打击编队的追踪逻辑，规则与舰载编队一致：
// 目标 hex 上已经没有敌舰时，用最新情报把目标改到这支舰队现在的位置。
func retargetGroundStrikeToContact(state *State, aircraft *AirfieldAirUnit, members []*AirfieldAirUnit) []EngineEvent {
	if aircraft.TargetCoord == "" {
		return nil
	}
	for _, member := range members {
		if member.Returning {
			return nil
		}
	}
	if aircraft.TargetFleetID == "" {
		aircraft.TargetFleetID = resolveStrikeFleet(*state, aircraft.Faction, aircraft.TargetCoord)
		if aircraft.TargetFleetID == "" {
			return nil
		}
		for _, member := range members {
			member.TargetFleetID = aircraft.TargetFleetID
		}
	}
	coord, ok := strikeableContactCoord(*state, aircraft.Faction, aircraft.TargetFleetID)
	if !ok || coord == aircraft.TargetCoord {
		return nil
	}
	previous := aircraft.TargetCoord
	for _, member := range members {
		member.TargetCoord = coord
	}
	return []EngineEvent{{Type: "strike_retarget", Audience: aircraft.Faction, Text: fmt.Sprintf("打击编队按最新情报把目标从%s改到%s", previous, coord)}}
}

// projectDefendingGroundAir 把落在 coord 附近的机场 CAP / 空中掩护任务临时投影进
// state.Aircraft，让 strikeCAPGroups、airfieldCAPGroups、capGroupsWithin 这些
// 只扫 state.Aircraft 的防守判定能看到它们。返回回写函数，结算完必须调用。
//
// 之前陆基战斗机升空后在 GroundAir 里执勤，三处防守判定全都看不到，
// 机场挨炸时不会有一架起飞迎击——CAP/掩护任务对陆基飞机等于没做。
func projectDefendingGroundAir(state *State, faction, coord string, distance int) func() {
	if state == nil || coord == "" {
		return func() {}
	}
	tasks := map[string]bool{}
	for _, aircraft := range state.GroundAir {
		if aircraft == nil || aircraft.Faction != faction || aircraft.Returning || aircraft.TaskID == "" {
			continue
		}
		if aircraft.Status != "cap" && aircraft.Status != "cover" {
			continue
		}
		// 已经在投影里（同回合多层结算）：不重复投影，否则回写会互相覆盖。
		if state.Aircraft[aircraft.ID] != nil {
			continue
		}
		if Distance(aircraft.Coord, coord) > distance {
			continue
		}
		tasks[aircraft.TaskID] = true
	}
	if len(tasks) == 0 {
		return func() {}
	}
	ids := make([]string, 0, len(tasks))
	for id := range tasks {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	restores := make([]func(), 0, len(ids))
	for _, id := range ids {
		restores = append(restores, projectGroundTaskIntoAircraft(state, id))
	}
	return func() {
		for i := len(restores) - 1; i >= 0; i-- {
			restores[i]()
		}
	}
}

// projectGroundTaskIntoAircraft 把机场任务临时投影成舰载机算子，返回一个回写函数。
func projectGroundTaskIntoAircraft(state *State, taskID string) func() {
	members := groundTaskAircraft(*state, taskID)
	restore := func() {}
	if len(members) == 0 {
		return restore
	}
	snapshot := map[string]AirfieldAirUnit{}
	projected := make([]*AirUnit, 0, len(members))
	for _, member := range members {
		snapshot[member.ID] = *member
		unit := groundAirUnit(*state, member)
		copied := unit
		state.Aircraft[member.ID] = &copied
		projected = append(projected, &copied)
	}
	return func() {
		for _, unit := range projected {
			original := state.GroundAir[unit.ID]
			if original == nil {
				delete(state.Aircraft, unit.ID)
				continue
			}
			// 被击落：applyAircraftHit 会把它从 state.Aircraft 里删掉。
			// 以前这里只回写损伤/返航/航程，被打成"摧毁"的机场算子会原地复活，
			// 陆基 CAP 和轰炸机于是永远打不死。
			if state.Aircraft[unit.ID] == nil {
				delete(state.GroundAir, unit.ID)
				continue
			}
			original.Damaged = original.Damaged || unit.Damaged
			original.AmmoOut = original.AmmoOut || unit.AmmoOut
			original.Returning = unit.Returning
			original.OpportunityAttack = unit.OpportunityAttack
			original.Strength = unit.Strength
			// 空战打出"撤退"会进入检修，这条也要带回机场算子，否则落地就能再战。
			original.Maintenance = unit.Maintenance
			original.Bombed = unit.Bombed
			original.TankDropped = unit.TankDropped
			// "被雷达提前发现"跟着这一次出击走：路上被截获要带上，空袭结算完消费掉。
			original.WarnedIntercept = unit.WarnedIntercept
			// 遭遇 CAP 抛掉的炸弹要跟着飞机走，不能一写回机场算子就"炸弹又长回来了"。
			original.Loadout = unit.Loadout
			original.Fuel = unit.Fuel
			original.RemainingRange = unit.ReportedRange()
			// 雷达前出点也要写回：去程的油已经扣了，下一回合必须从前出点逐格飞回岗位再扣回程，
			// 以前丢掉这一位，机场 CAP 前出拦截只花去程的油、人却从没离开过机场上空。
			original.ForwardCoord = unit.ForwardCoord
			delete(state.Aircraft, unit.ID)
		}
		for id, snap := range snapshot {
			if original := state.GroundAir[id]; original != nil && snap.Returning && !original.Returning {
				original.Returning = true
			}
		}
	}
}

// projectGroundAircraftIntoAircraft 把单架机场算子临时投影成舰载机算子，用于单机带弹侦察突袭结算。
func projectGroundAircraftIntoAircraft(state *State, aircraft *AirfieldAirUnit) (*AirUnit, func()) {
	if aircraft == nil {
		return nil, func() {}
	}
	snapReturning := aircraft.Returning
	unit := groundAirUnit(*state, aircraft)
	copied := unit
	state.Aircraft[aircraft.ID] = &copied
	return &copied, func() {
		original := state.GroundAir[copied.ID]
		if original == nil {
			delete(state.Aircraft, copied.ID)
			return
		}
		if state.Aircraft[copied.ID] == nil {
			delete(state.GroundAir, copied.ID)
			return
		}
		original.Damaged = original.Damaged || copied.Damaged
		original.AmmoOut = original.AmmoOut || copied.AmmoOut
		original.Returning = copied.Returning || snapReturning
		original.OpportunityAttack = copied.OpportunityAttack
		original.Strength = copied.Strength
		original.Maintenance = copied.Maintenance
		original.Bombed = copied.Bombed
		original.TankDropped = copied.TankDropped
		original.WarnedIntercept = copied.WarnedIntercept
		original.Loadout = copied.Loadout
		original.Fuel = copied.Fuel
		original.RemainingRange = copied.ReportedRange()
		original.TrackingFleetID = copied.TrackingFleetID
		delete(state.Aircraft, copied.ID)
	}
}

func resolveGroundArmedReconStrike(state *State, aircraft *AirfieldAirUnit, targetFleetID string) []EngineEvent {
	projected, restore := projectGroundAircraftIntoAircraft(state, aircraft)
	defer restore()
	if projected == nil {
		return nil
	}
	return resolveArmedReconStrike(state, projected, targetFleetID)
}

// nextGroundFlightCoord 让岸基飞机与舰载机共用逐格寻路。
func nextGroundFlightCoord(state State, aircraft *AirfieldAirUnit, from, target string) string {
	return nextFlightCoord(state, aircraft, target)
}

// advanceGroundAirReturn 朝机场返航；抵达且跑道可用时降落。
func advanceGroundAirReturn(state *State, aircraft *AirfieldAirUnit) (result []EngineEvent) {
	pending := []EngineEvent{}
	defer func() { result = append(pending, result...) }()
	airfield := airfieldFor(state, aircraft.AirfieldID)
	if airfield == nil {
		delete(state.GroundAir, aircraft.ID)
		return nil
	}
	if events, attacked := resolveGroundReturnOpportunity(state, aircraft); attacked {
		return events
	} else {
		pending = append(pending, events...)
	}
	for steps := 0; steps < groundAirStepsThisTurn(state, aircraft) && aircraft.Coord != airfield.Coord; steps++ {
		next := nextGroundFlightCoord(*state, aircraft, aircraft.Coord, airfield.Coord)
		if next == "" {
			break
		}
		aircraft.Coord = next
		aircraft.Spend(1)
		if events, attacked := resolveGroundReturnOpportunity(state, aircraft); attacked {
			return events
		} else {
			pending = append(pending, events...)
		}
	}
	if aircraft.Coord != airfield.Coord {
		return nil
	}
	return landGroundAircraftUsingRunway(state, aircraft, airfield)
}

func landGroundAircraftUsingRunway(state *State, aircraft *AirfieldAirUnit, airfield *Airfield) []EngineEvent {
	if airfieldUnderAirAttack(*state, airfield.ID) {
		aircraft.Returning = true
		aircraft.Spend(1)
		return []EngineEvent{{Type: "airfield_landing_delayed", Audience: aircraft.Faction, Text: fmt.Sprintf("%s本回合遭到空袭，暂停降落，%s继续盘旋等待（剩余航程%d）", airfield.Name, aircraft.Model, aircraft.Range())}}
	}
	if airfieldOperatingLanes(airfield) > 0 && !useRunwayOperation(airfield, runwayDirectionRecovery) {
		aircraft.Returning = true
		aircraft.Spend(1)
		return []EngineEvent{{Type: "airfield_congested", Audience: aircraft.Faction, Text: fmt.Sprintf("%s降落跑道作业已满，%s继续等待（剩余航程%d）", airfield.Name, aircraft.Model, aircraft.Range())}}
	}
	return landGroundAircraft(state, aircraft, airfield)
}

func landGroundAircraft(state *State, aircraft *AirfieldAirUnit, airfield *Airfield) []EngineEvent {
	crashed, events := resolveGroundLandingRisk(state, aircraft)
	if crashed {
		return events
	}
	aircraft.Status = "recovery"
	aircraft.AmmoOut = false
	// 落地就不再是"返航中"了。以前这里留 Returning=true，整备到 ready 之后还挂着：
	// 编队卡把地面上的飞机和空中的返航队混在一起，设目标时又因为"返航中不能改目标"
	// 被跳过——表现就是同一波出击里有的已经回来整备、有的还在返航，剩下的永远打不出去。
	aircraft.Returning = false
	// 落地会清空任务参数：循环必须在清空之前把航向/扇面/掩护点抄进 Cycle*（规则书 188 行）。
	rememberGroundCycleParams(aircraft, aircraft.TaskKind)
	aircraft.TaskID = ""
	aircraft.TaskKind = ""
	// 落地就退出这次的组队栏位，重新整备时再拿空位。
	aircraft.TaskLane = 0
	aircraft.TargetCoord = ""
	aircraft.TargetFleetID = ""
	aircraft.OpportunityAttack = false
	// "被雷达提前发现"属于刚结束的这一轮出击。
	aircraft.WarnedIntercept = false
	// 普通机场无跑道着陆有 60% 概率迫降失败；水上飞机直接在海面降落。
	if !fromSeaplaneBase(*state, aircraft) && RunwaysAvailable(airfield.Strength, airfield.Runways) == 0 {
		if probabilityRoll(&state.RNGState) < 60 {
			aircraft.Damaged = true
			return append(events, EngineEvent{Type: "hard_landing", Audience: airfield.Faction, Text: fmt.Sprintf("%s在无跑道的%s迫降失败，机体检修中", aircraft.Model, airfield.Name)})
		}
	}
	// 夜间降落：机场每个算子额外 20% 摔毁（规则书 535 行）。
	// 以前只有舰载机的 70% 判了，陆基机夜间落下等于白捡——同一个夜里两套待遇。
	if crashed, crashEvents := nightGroundLandingCrash(state, aircraft); crashed {
		return append(events, crashEvents...)
	}
	markGroundRunwayCycleLanding(*state, aircraft)
	landing := fmt.Sprintf("%s降落在%s", aircraft.Model, airfield.Name)
	if aircraft.DeckCycle {
		landing += "，留在跑道热加油整备"
	}
	return append(events, EngineEvent{Type: "air_landed", Audience: airfield.Faction, Text: landing})
}

// advanceGroundPatrol 是机场版 CAP / 空中掩护：飞到指定目标 hex 上空（舰队所在格或机场格），
// 覆盖目标周围 1 格；敌机进入这个范围就由 strikeCAPGroups 拉进空战（前提是这些算子被投影进
// state.Aircraft，见 projectDefendingGroundAir）。燃料只够回家就自动撤出，不用手动召回。
func advanceGroundPatrol(state *State, aircraft *AirfieldAirUnit, kind string) []EngineEvent {
	members := groundTaskAircraft(*state, aircraft.TaskID)
	if len(members) == 0 {
		return nil
	}
	home := airfieldFor(state, aircraft.AirfieldID)
	events := []EngineEvent{}
	for _, member := range members {
		if member.Returning {
			continue
		}
		// 雷达前出拦截后先落到前出点，再照常逐格飞回岗位、逐格扣油（去程的油在拦截时已经扣）。
		if member.ForwardCoord != "" {
			member.Coord = member.ForwardCoord
			member.ForwardCoord = ""
		}
		// 空中掩护跟着被掩护的舰队走：舰队移动后把掩护点更新到它当前位置。
		if kind == "cover" {
			if coord := followCoverTarget(state, &member.AircraftState); coord != "" {
				member.TargetCoord = coord
			}
		}
		// 回家只剩一格油时就撤：盘旋每回合都要烧 1 点。
		homeCoord := member.OriginCoord
		if home != nil && home.Faction == member.Faction {
			homeCoord = home.Coord
		}
		if member.TargetCoord == "" {
			member.TargetCoord = homeCoord
		}
		if member.Range() <= Distance(member.Coord, homeCoord)+1 {
			member.Returning = true
			label := "空中掩护"
			if kind == "cap" {
				label = "CAP"
			} else if kind == "asw" {
				label = "反潜巡逻"
			}
			events = append(events, EngineEvent{Type: "cover_rtb", Audience: member.Faction, Text: fmt.Sprintf("%s燃料只够返航，撤出%s的%s", member.Model, member.TargetCoord, label)})
			continue
		}
		if member.Coord != member.TargetCoord {
			for steps := 0; steps < groundAirStepsThisTurn(state, member) && member.Coord != member.TargetCoord; steps++ {
				next := nextGroundFlightCoord(*state, member, member.Coord, member.TargetCoord)
				if next == "" {
					break
				}
				member.Coord = next
				member.Spend(1)
			}
			if member.Coord == member.TargetCoord {
				label := "空中掩护"
				if kind == "cap" {
					label = "CAP"
				} else if kind == "asw" {
					label = "反潜巡逻"
				}
				events = append(events, EngineEvent{Type: "cover_on_station", Audience: member.Faction, Text: fmt.Sprintf("%s抵达%s上空，开始执行%s，覆盖周围1格", member.Model, member.TargetCoord, label)})
			}
			continue
		}
		// 在掩护点上空值班：每回合消耗 1 点航程。
		member.Spend(1)
	}
	return events
}

// advanceGroundTransfer 让转场编队飞向目标机场：每回合 1 格（规则书 209 行），全部抵达后落到新基地。
//
// 目的地中途被敌方打掉（机场被占）就返航原基地，而不是凭空消失。
// 落地沿用 landGroundAircraft，所以无跑道迫降、损伤这些判定和正常回收一致。
func advanceGroundTransfer(state *State, aircraft *AirfieldAirUnit) []EngineEvent {
	allMembers := groundTaskAircraft(*state, aircraft.TaskID)
	members := make([]*AirfieldAirUnit, 0, len(allMembers))
	for _, member := range allMembers {
		if !member.Returning {
			members = append(members, member)
		}
	}
	if len(members) == 0 {
		return nil
	}
	events := []EngineEvent{}
	// 追舰转场：目标 hex 只是下命令那一刻舰队所在的位置，舰队一开走就只剩空海。
	// 任务里记了舰队 ID 就每回合按舰队当前位置校正，而不是把"舰队移动"当成"目的地没了"。
	if aircraft.TargetFleetID != "" {
		if coord, ok := friendlyFleetCoord(*state, aircraft.Faction, aircraft.TargetFleetID); ok && coord != aircraft.TargetCoord {
			aircraft.TargetCoord = coord
			for _, member := range members {
				member.TargetCoord = coord
			}
			events = append(events, EngineEvent{Type: "transfer_tracking", Audience: aircraft.Faction, Text: fmt.Sprintf("%s跟着舰队把转场目的地改到%s", aircraft.Model, coord)})
		}
	}
	dest := friendlyAirfieldAtCoord(*state, aircraft.Faction, aircraft.TargetCoord)
	if aircraft.TargetFleetID != "" {
		dest = nil
	}
	// 目的地也可以是己方航母：陆基机场的舰载型飞机补上航母就是这条路径。
	var host *Unit
	if dest == nil {
		host = friendlyCarrierHostForFleetAt(*state, aircraft.Faction, aircraft.TargetCoord, aircraft.TargetFleetID, aircraft, 1)
		if host == nil {
			for _, member := range members {
				member.Returning = true
				member.TargetCoord = member.OriginCoord
			}
			text := fmt.Sprintf("%s的目的地已不再是我方机场或航母，转场中止返航", aircraft.Model)
			if aircraft.TargetFleetID != "" {
				if _, tracked := friendlyFleetCoord(*state, aircraft.Faction, aircraft.TargetFleetID); tracked {
					text = fmt.Sprintf("%s跟到了%s，但舰队里已没有能接收的航母，转场中止返航", aircraft.Model, aircraft.TargetCoord)
				} else {
					text = fmt.Sprintf("%s要跟的舰队已经不在，转场中止返航", aircraft.Model)
				}
			}
			return append(events, EngineEvent{Type: "transfer_aborted", Audience: aircraft.Faction, Text: text})
		}
	}
	destCoord := aircraft.TargetCoord
	if dest != nil {
		destCoord = dest.Coord
	}
	destName := "航母"
	if dest != nil {
		destName = dest.Name
	} else if host != nil {
		destName = host.Name
	}
	moved := false
	arrived := 0
	for _, member := range members {
		// 追着舰队飞可能越追越远：剩的油连目标格都够不着就别追了，回原基地，
		// 否则编队会在海上把油烧到 0 之后一直飞不走。
		if member.Coord != destCoord && member.Range() < Distance(member.Coord, destCoord) {
			member.Returning = true
			member.TargetCoord = member.OriginCoord
			events = append(events, EngineEvent{Type: "transfer_rtb", Audience: aircraft.Faction, Text: fmt.Sprintf("%s剩余航程%d够不到%s，放弃转场返航", member.Model, member.Range(), destName)})
			continue
		}
		for steps := 0; steps < groundTaskStepsThisTurn(state, aircraft) && member.Coord != destCoord; steps++ {
			next := nextGroundFlightCoord(*state, member, member.Coord, destCoord)
			if next == "" {
				break
			}
			member.Coord = next
			member.Spend(1)
			moved = true
		}
		if member.Coord == destCoord {
			arrived++
		}
	}
	if arrived < len(members) {
		if moved {
			events = append(events, EngineEvent{Type: "transfer_enroute", Audience: aircraft.Faction, Text: fmt.Sprintf("%s转场编队飞往%s，当前在%s", aircraft.Model, destName, aircraft.Coord)})
		}
		return events
	}
	if host != nil {
		if fleetUnderAirAttack(*state, FleetKey(host)) {
			for _, member := range members {
				member.Returning = false
				member.Spend(1)
			}
			return []EngineEvent{{Type: "air_landing_delayed", Audience: aircraft.Faction, Text: fmt.Sprintf("%s本回合遭到空袭，暂停降落，%s转场编队在舰队上空盘旋等待", host.Name, aircraft.Model)}}
		}
		// 上舰：逐架转成舰载机算子停在甲板回收位，机库满的留给下一回合。
		for _, member := range members {
			if host.Card.HangarCapacity > 0 && host.Card.Aircraft >= host.Card.HangarCapacity {
				member.Returning = false
				continue
			}
			boardGroundAircraftOnCarrier(state, member, host)
			events = append(events, EngineEvent{Type: "transfer_arrived", Audience: aircraft.Faction, Text: fmt.Sprintf("%s转场抵达%s，加入舰载机队", aircraft.Model, host.Name)})
		}
		return events
	}
	completed := true
	for _, member := range members {
		events = append(events, landGroundAircraftUsingRunway(state, member, dest)...)
		if state.GroundAir[member.ID] == nil {
			continue
		}
		if member.Returning && airborne(member) {
			completed = false
			continue
		}
		member.AirfieldID = dest.ID
		member.Coord = dest.Coord
		member.OriginCoord = dest.Coord
		member.TargetCoord = ""
		member.Returning = false
	}
	if completed {
		events = append(events, EngineEvent{Type: "transfer_arrived", Audience: aircraft.Faction, Text: fmt.Sprintf("%s转场抵达%s", aircraft.Model, dest.Name)})
	}
	return events
}

// advanceGroundRecon 与舰载侦察相同的扇面搜索规则，顶点是机场。
func advanceGroundRecon(state *State, aircraft *AirfieldAirUnit) []EngineEvent {
	airfield := airfieldFor(state, aircraft.AirfieldID)
	if airfield == nil {
		return nil
	}
	if aircraft.OriginCoord == "" {
		aircraft.OriginCoord = airfield.Coord
	}
	origin := aircraft.OriginCoord
	events := []EngineEvent{}
	// 已经锁定一支敌方舰队：改成跟着它飞，不再沿着原扇面飞。
	// 以前只有舰载侦察有这段，岸基巡逻机发现舰队后只会继续扫扇面，
	// 情报照常过期、也不会升级——玩家看到的就是"点亮了但没人持续跟踪"。
	if aircraft.TrackingFleetID != "" {
		members := fleetMembers(state, aircraft.TrackingFleetID)
		if len(members) == 0 {
			wreckEvents := confirmWreckagesAtDirect(state, aircraft.Faction, aircraft.TrackingFleetID, aircraft.Coord)
			if len(wreckEvents) > 0 {
				events = append(events, wreckEvents...)
				if state.Contacts[aircraft.Faction] != nil {
					delete(state.Contacts[aircraft.Faction], aircraft.TrackingFleetID)
				}
			}
			aircraft.TrackingFleetID = ""
			aircraft.Returning = true
		} else {
			target := members[0].Coord
			steps := 0
			for steps < groundAirStepsThisTurn(state, aircraft) && aircraft.Coord != target {
				next := nextGroundFlightCoord(*state, aircraft, aircraft.Coord, target)
				if next == "" {
					break
				}
				aircraft.Coord = next
				aircraft.ReconDistance = Distance(aircraft.OriginCoord, aircraft.Coord)
				aircraft.Spend(1)
				steps++
			}
			if steps == 0 {
				// 已经和目标同格，或绕不过去：原地盘旋也烧 1 点油。
				aircraft.ReconDistance = Distance(aircraft.OriginCoord, aircraft.Coord)
				aircraft.Spend(1)
			}
			if aircraft.Range() <= airfieldRtbDistance(*state, aircraft) {
				trackedFleetID := aircraft.TrackingFleetID
				struck := false
				if aircraft.Coord == target && canTriggerArmedGroundReconStrike(*state, aircraft) {
					strikeEvents := resolveGroundArmedReconStrike(state, aircraft, trackedFleetID)
					events = append(events, strikeEvents...)
					struck = len(strikeEvents) > 0
					if state.GroundAir[aircraft.ID] == nil {
						return events
					}
				}
				aircraft.TrackingFleetID = ""
				aircraft.Returning = true
				text := aircraft.Model + "燃料达到返航余量，停止跟踪并返航"
				if struck {
					text = aircraft.Model + "完成带弹侦察突袭，返航"
				}
				return append(events, EngineEvent{Type: "recon_returning", Audience: aircraft.Faction, Text: text})
			}
			if aircraft.Coord != target {
				return events
			}
			return append(events, resolveGroundTracking(state, aircraft, members)...)
		}
	}
	// 每步扫「当前圈 + 下一圈」；同一回合内每圈只判一次，否则两格速度的飞机会把
	// 中间那圈再掷一遍骰子，等于白送一次发现判定。
	scannedRings := map[int]bool{}
	// 搜索航速同样按机种走：飞行艇／水侦每回合 1 hex，其余 2 hex（规则书 200 行）。
	// 以前这里写死 2，H6K 实际比规则快一倍。
	for steps := 0; steps < groundAirStepsThisTurn(state, aircraft); steps++ {
		if aircraft.Returning {
			if aircraft.Coord == airfield.Coord {
				return append(events, landGroundAircraftUsingRunway(state, aircraft, airfield)...)
			}
		} else if aircraft.ReconDistance >= aircraft.ReconRadius || aircraft.Range() <= Distance(aircraft.Coord, airfield.Coord) {
			aircraft.Returning = true
		}
		forward := ""
		if aircraft.Returning {
			forward = nextGroundFlightCoord(*state, aircraft, aircraft.Coord, airfield.Coord)
		} else {
			forward = nextReconCoord(state.Map, aircraft.Coord, aircraft.Heading)
		}
		// 岸基巡逻机飞的是搜索扇面，不是航迹上的一条窄带：每步扫掉"当前距离圈 +
		// 下一距离圈"里落在扇面内的整段弧，和舰载侦察同一套几何。
		// 以前这里只判"本格 + 正前方一格"，H6K 从敌舰队旁边两格飞过去也发现不了。
		ring := Distance(origin, aircraft.Coord)
		coords := []string{}
		for _, r := range reconRingsToScan(ring, aircraft.ReconRadius, scannedRings) {
			coords = append(coords, ReconRingHexes(state.Map, origin, aircraft.Heading, aircraft.SectorWidth, r)...)
		}
		wasBombed := aircraft.Bombed
		wasDamaged := aircraft.Damaged
		wasMaintenance := aircraft.Maintenance
		events = append(events, searchGroundReconStep(state, aircraft, coords, ring)...)
		// 本步发现并锁定了舰队，或返航顺手完成带弹突袭/被击落：这一回合不再沿扇面继续飞。
		if state.GroundAir[aircraft.ID] == nil || aircraft.TrackingFleetID != "" {
			return events
		}
		// 只在"这一步新被打中 / 新投完弹"时停下；之前就带伤或撤退标记的算子照常返航，
		// 否则它会永远悬在原地（不移动、不耗油、不降落）。
		if (!wasBombed && aircraft.Bombed) || (!wasDamaged && aircraft.Damaged) || aircraft.Maintenance > wasMaintenance {
			return events
		}
		if forward == "" {
			aircraft.Returning = true
			aircraft.Spend(1)
			continue
		}
		aircraft.Coord = forward
		aircraft.ReconDistance = Distance(aircraft.OriginCoord, forward)
		aircraft.Spend(1)
	}
	return events
}

// searchGroundReconStep 判定机场侦察机当前格与前方一格的敌方舰队和机场。
func searchGroundReconStep(state *State, aircraft *AirfieldAirUnit, coords []string, ring int) []EngineEvent {
	if len(coords) == 0 {
		return nil
	}
	inside := make(map[string]bool, len(coords))
	for _, coord := range coords {
		inside[coord] = true
	}
	groups := map[string][]Unit{}
	for _, unit := range state.Units {
		if unit.Faction != aircraft.Faction && inside[unit.Coord] {
			groups[FleetKey(unit)] = append(groups[FleetKey(unit)], *unit)
		}
	}
	// 扇面全展开后一次可能覆盖十几格，战报只列前 24 格，避免刷屏。
	listed := coords
	if len(listed) > 24 {
		listed = listed[:24]
	}
	detail := strings.Join(listed, "、")
	if len(coords) > len(listed) {
		detail += fmt.Sprintf("等%d格", len(coords))
	}
	events := []EngineEvent{{Type: "recon_step_searched", Audience: aircraft.Faction, Text: fmt.Sprintf("%s扫描第%d圈%s", aircraft.Model, ring, detail)}}
	// 和舰载侦察一样：成功的发现里挑成功率最高的那支舰队锁定跟踪。
	// 返航中的不重新锁定（油已经不够再跟下去），已经被别人跟着的也不抢。
	bestChance := -1.0
	bestFleet := ""
	bestReturnStrikeChance := -1.0
	bestReturnStrikeFleet := ""
	canReturnStrike := canTriggerReturningArmedGroundReconStrike(*state, aircraft)
	foundAny := false
	for _, fleetID := range sortedFleetIDs(groups) {
		members := groups[fleetID]
		sort.Slice(members, func(i, j int) bool { return members[i].ID < members[j].ID })
		chance := groundReconChance(*state, aircraft, members)
		if probabilityRoll(&state.RNGState) >= chance {
			continue
		}
		foundAny = true
		level, fogEvents := recordContactWithSource(state, aircraft.Faction, fleetID, members, ReconSource{
			ObserverID: aircraft.ID,
			Kind:       "air_recon",
			Skill:      aircraft.Skill,
			AllowBDA:   true,
		})
		reportedCount := len(members)
		confirmTag := ""
		if c := state.Contacts[aircraft.Faction][fleetID]; c != nil {
			reportedCount = contactReportedCount(*c)
			if reconMisidentEnabled(*state) && level < intelMaxLevel {
				if c.Confirmed {
					confirmTag = "，已复核"
				} else {
					confirmTag = "，初报待核实"
				}
			}
		}
		events = append(events, EngineEvent{Type: "recon_contact", Audience: aircraft.Faction, Text: fmt.Sprintf("%s发现敌方舰队：%d艘，情报等级%d%s", members[0].Coord, reportedCount, level, confirmTag)})
		events = append(events, fogEvents...)
		if !aircraft.Returning && bestChance < chance && !fleetTrackedByOtherGround(state, aircraft, fleetID) {
			bestChance = chance
			bestFleet = fleetID
		}
		if canReturnStrike && bestReturnStrikeChance < chance && !fleetTrackedByOtherGround(state, aircraft, fleetID) && !armedReconStruckCoordThisTurn(*state, aircraft.Faction, members[0].Coord) {
			bestReturnStrikeChance = chance
			bestReturnStrikeFleet = fleetID
		}
	}
	events = append(events, clearPhantomContactsAt(state, aircraft.Faction, coords)...)
	events = append(events, observeWreckagesAt(state, aircraft.Faction, coords, false)...)
	if !foundAny && !aircraft.Returning {
		events = append(events, maybeSpawnPhantomContact(state, aircraft.Faction, aircraft.Model, coords, ring)...)
	}
	if bestFleet != "" {
		aircraft.TrackingFleetID = bestFleet
		aircraft.Returning = false
		events = append(events, EngineEvent{Type: "recon_tracking", Audience: aircraft.Faction, Text: fmt.Sprintf("%s锁定%s的敌方舰队，开始持续跟踪", aircraft.Model, groups[bestFleet][0].Coord)})
	} else if bestReturnStrikeFleet != "" {
		members := fleetMembers(state, bestReturnStrikeFleet)
		if len(members) > 0 {
			aircraft.Coord = members[0].Coord
			aircraft.ReconDistance = Distance(aircraft.OriginCoord, aircraft.Coord)
			events = append(events, resolveGroundArmedReconStrike(state, aircraft, bestReturnStrikeFleet)...)
		}
	}
	return append(events, discoverEnemyAirfieldsAt(state, aircraft, coords)...)
}

// resolveGroundTracking 是岸基侦察机的跟踪判定：每回合按成功率提升情报等级，
// 和舰载侦察同一套算法（50% 基础 + 舰船加成 × 天气系数）。
func resolveGroundTracking(state *State, aircraft *AirfieldAirUnit, members []Unit) []EngineEvent {
	chance := trackingReconChance(*state, aircraft, members)
	roll := probabilityRoll(&state.RNGState)
	if roll >= chance {
		return []EngineEvent{{Type: "recon_tracking", Audience: aircraft.Faction, Text: aircraft.Model + "持续跟踪目标，本回合未能提升情报"}}
	}
	level, fogEvents := recordContactWithSource(state, aircraft.Faction, aircraft.TrackingFleetID, members, ReconSource{
		ObserverID: aircraft.ID,
		Kind:       "tracking",
		Skill:      aircraft.Skill,
		AllowBDA:   true,
	})
	events := []EngineEvent{{Type: "recon_tracking", Audience: aircraft.Faction, Text: fmt.Sprintf("%s持续跟踪%s的敌方舰队，情报等级提升至%d（成功率%.1f%%，判定%.1f）", aircraft.Model, members[0].Coord, level, chance, roll)}}
	events = append(events, fogEvents...)
	events = append(events, observeWreckagesAt(state, aircraft.Faction, []string{members[0].Coord}, false)...)
	return events
}

// fleetTrackedByOtherGround 判断除了这架岸基侦察机之外，是否已经有人在跟同一支舰队
// （舰载侦察机和岸基侦察机都算）：一队飞机同时锁定同一支舰队没有意义。
func fleetTrackedByOtherGround(state *State, aircraft *AirfieldAirUnit, fleetID string) bool {
	for _, other := range state.Aircraft {
		if other.TrackingFleetID == fleetID && airborne(other) {
			return true
		}
	}
	for _, other := range state.GroundAir {
		if other.ID != aircraft.ID && other.TrackingFleetID == fleetID && airborne(other) {
			return true
		}
	}
	return false
}
func groundReconChance(state State, aircraft *AirfieldAirUnit, members []Unit) float64 {
	// 与舰载侦察同源：阵营基础修正后，再统一应用熟练度最终倍率。
	chance := 25.0 + rulesFor(state, aircraft.Faction).ReconBaseBonus
	for _, unit := range members {
		if isCapitalShip(unit.Type) {
			chance += 5
		} else {
			chance++
		}
		if unit.Damage != nil {
			if unit.Damage.OilLeak {
				chance += 10
			}
			if unit.Damage.Fire != "" {
				chance += 20
			}
		}
	}
	if len(members) > 0 {
		// 与舰载侦察一致：每 hex -1%；已有情报等级 ≥ 1 时 +5%。
		chance -= float64(Distance(aircraft.OriginCoord, members[0].Coord))
		if contact := state.Contacts[aircraft.Faction][FleetKey(&members[0])]; contact != nil && contact.Level >= 1 {
			chance += 5
		}
	}
	// 与舰载侦察一致：水上飞机最终发现率 ×2（飞得慢，但驻空久、效率高）。
	if unitIsSeaplane(state, aircraft) {
		chance *= 2
	}
	if len(members) > 0 {
		// 与舰载机一致：天气只乘系数（多云 ×0.5、降雨 ×0.35、风暴 ×0.2），不再按档扣点。
		chance *= weatherFactor(weatherAt(state.Map, members[0].Coord))
	}
	// 宽扇面的 ÷2 位于熟练度倍率之前；同一熟练度下，120 度正好是 60 度的一半。
	if aircraft.SectorWidth == 120 {
		chance /= 2
	}
	// 水上飞机基地的水上飞机能在夜间出动，但夜里看不清：全部修正之后的最终发现率再 ×50%。
	// 这一刀排在水上飞机的 ×2、天气系数和扇面折半之后，熟练度倍率之前。
	if state.Night && fromSeaplaneBase(state, aircraft) {
		chance *= 0.5
	}
	return pilotReconChance(chance, aircraft.Skill)
}

func sortedFleetIDs(groups map[string][]Unit) []string {
	ids := make([]string, 0, len(groups))
	for id := range groups {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// GroundAviationView 是航空面板里"机场侧"的完整投影：机场状态与机场任务。
func GroundAviationView(state State, faction string) AviationView {
	view := AviationView{Carriers: []CarrierAirStatus{}, Tasks: []AirTask{}}
	for _, status := range VisibleGroundAir(state, faction) {
		carrier := CarrierAirStatus{UnitID: status.UnitID, Name: status.Name, Type: string(status.Type), DeckLength: status.Runways}
		carrier.Aircraft = []AirUnit{}
		for _, aircraft := range status.Aircraft {
			// 机场也能配"不给某种挂载"：选项和挂载名照样由服务端算好，前端只渲染。
			unit := publicAircraftFleetTargets(state, faction, withLoadoutView(groundAirUnit(state, &aircraft), SupplyOfAirfield(state, aircraft.AirfieldID)))
			carrier.Aircraft = append(carrier.Aircraft, withLoadoutAttack(unit))
		}
		view.Carriers = append(view.Carriers, carrier)
	}
	groups := map[string][]*AirfieldAirUnit{}
	for _, aircraft := range state.GroundAir {
		if aircraft.Faction == faction && aircraft.TaskID != "" {
			groups[aircraft.TaskID] = append(groups[aircraft.TaskID], aircraft)
		}
	}
	taskIDs := make([]string, 0, len(groups))
	for id := range groups {
		taskIDs = append(taskIDs, id)
	}
	sort.Strings(taskIDs)
	for _, taskID := range taskIDs {
		members := groups[taskID]
		sort.Slice(members, func(i, j int) bool { return members[i].ID < members[j].ID })
		leader := members[0]
		// Lane 来自编队本身（组队时分配），不是按任务在列表里的位置轮排：
		// 位置会随"已出发的编队还挂在列表里"和任务排序一起漂。
		task := AirTask{ID: taskID, Kind: leader.TaskKind, Name: leader.Model, Priority: leader.Priority, Lane: leader.TaskLane, AircraftIDs: []string{}, Aircraft: []AirUnit{}, CarrierIDs: []string{leader.AirfieldID}, CarrierID: leader.AirfieldID}
		for _, member := range members {
			// 任务卡上的对地/对舰与实际结算共用同一套挂载折算。
			unit := publicAircraftFleetTargets(state, faction, withLoadoutView(groundAirUnit(state, member), SupplyOfAirfield(state, member.AirfieldID)))
			task.Aircraft = append(task.Aircraft, withLoadoutAttack(unit))
			task.AircraftIDs = append(task.AircraftIDs, member.ID)
			if airborne(member) {
				task.AirborneCount++
				// "这波天黑前回不回得来"：服务器不再替打击编队强制掉头，
				// 这条折算就是玩家唯一的护栏，前端据此显示"这波回不来"。
				if need := groundTurnsToLanded(state, member); need > task.ReturnTurns {
					task.ReturnTurns = need
				}
			}
		}
		if state.TurnsPerDay > 0 {
			task.TurnsToDark = turnsUntilNight(state)
			task.NightMargin = task.TurnsToDark - task.ReturnTurns
			task.NightSafe = task.NightMargin > 0
		} else {
			task.TurnsToDark = -1
			task.NightMargin = 0
			task.NightSafe = true
		}
		if groundTaskNightLandingExempt(state, members) {
			task.NightMargin = 0
			task.NightSafe = true
		}
		// 阶段要照着机场的真实流程说：机库整备 → 滑行到跑道 → 跑道待命 → 升空。
		// 以前只有 service / active 两档，飞机已经在跑道上待命了，任务卡还写"任务整备中"。
		task.Phase = "servicing"
		if task.AirborneCount > 0 {
			task.Phase = "active"
		} else {
			ready, taxiing := false, false
			for _, member := range members {
				switch member.Status {
				case "ready":
					ready = true
				case "deck":
					taxiing = true
				}
			}
			if ready {
				task.Phase = "preparing"
			} else if taxiing {
				task.Phase = "taxiing"
			}
		}
		// 起飞顶点：任务卡要写"目标 / 起飞位置"。机场编队的起飞顶点就是机场坐标，
		// 但转场/循环回来的算子 OriginCoord 可能是旧值，所以优先用当前机场。
		if airfield := airfieldFor(&state, leader.AirfieldID); airfield != nil {
			task.OriginCoord = airfield.Coord
		} else if leader.OriginCoord != "" {
			task.OriginCoord = leader.OriginCoord
		}
		if leader.TaskKind == "attack" {
			// 位置和状态取还在天上的那一架：ID 最小的可能已经落回跑道，
			// 拿它当坐标源会让空中编队挂到机场格子上、返航队显示成执行中。
			strikeSource := leader
			if flying := firstAirborneGroundMember(members); flying != nil {
				strikeSource = flying
			}
			task.TargetCoord = strikeSource.TargetCoord
			if task.TargetCoord == "" {
				task.TargetCoord = leader.TargetCoord
			}
			task.Disperse = leader.Disperse
			task.CurrentCoord = strikeSource.Coord
			task.Returning = strikeSource.Returning
			task.Name = "攻击编队 · " + leader.Model
			if task.TargetCoord != "" {
				if home := airfieldFor(&state, leader.AirfieldID); home != nil {
					toTarget, toLanded := EstimateGroundStrike(state, members, home)
					fillStrikeETA(state, &task, toTarget, toLanded)
				}
			} else if task.AirborneCount == 0 {
				// 准备打击：还没选目标。算子照常整备，但留在机库/跑道，不起飞。
				task.Staged = true
				task.Name = "准备打击 · " + leader.Model
			}
		} else if leader.TaskKind == "cap" {
			// CAP 是"指定空域"：位置必须用飞机的实际坐标（它可能正飞往某支舰队上空），
			// 以前写死机场坐标，地图上的 CAP 牌永远挂在机场上，看不出它到底去哪儿值班。
			task.CurrentCoord = leader.Coord
			if task.CurrentCoord == "" {
				if airfield := airfieldFor(&state, leader.AirfieldID); airfield != nil {
					task.CurrentCoord = airfield.Coord
				}
			}
			task.TargetCoord = leader.TargetCoord
			task.Name = "CAP · " + leader.Model
		} else if leader.TaskKind == "cover" {
			// 空中掩护同样是"指定一个目标"，任务卡要带目标 hex 才能在地图上点选/改目标。
			task.TargetCoord = leader.TargetCoord
			task.CurrentCoord = leader.Coord
			task.Name = "空中掩护 · " + leader.Model
		} else if leader.TaskKind == "transfer" {
			// 转场任务必须带上目的地，否则界面只会显示"目标未设置"，
			// 玩家没法确认这队飞机到底要去哪儿（也点不了选目的地）。
			task.TargetCoord = leader.TargetCoord
			task.CurrentCoord = leader.Coord
			task.Name = "转场 · " + leader.Model
		} else {
			task.Name = "扇面侦察 · " + leader.Model
			task.CurrentCoord = leader.Coord
			task.Heading = leader.Heading
			task.SectorWidth = leader.SectorWidth
			task.ReconRadius = leader.ReconRadius
			// 谁在持续跟踪哪支舰队：面板靠它显示"持续跟踪"，没有这个字段
			// 岸基侦察锁定目标后，任务卡和舰载侦察长得一模一样。
			for _, member := range members {
				if member.TrackingFleetID != "" {
					task.TrackingFleetID = publicFleetIDForObserver(state, faction, member.TrackingFleetID)
					break
				}
			}
			// 机场侦察也要给出扇面几何：以前只给航向和宽度，地图上没有黄色扇面，
			// 玩家根本不知道这架飞机到底在扫哪一片，只能看着它飞出去又飞回来。
			task.ReconSectors = []ReconSector{}
			for _, member := range members {
				task.ReconSectors = append(task.ReconSectors, projectGroundReconSector(state, member))
			}
			if len(task.ReconSectors) > 0 {
				// 扇面顶点是"这次出海"的起飞点（转场过来之后就是新机场），以它为准。
				task.OriginCoord = task.ReconSectors[0].OriginCoord
				task.SectorHexes = task.ReconSectors[0].SectorHexes
				task.CurrentRingHexes = task.ReconSectors[0].CurrentRingHexes
			}
		}
		if len(members) > 1 {
			task.Name += fmt.Sprintf(" ×%d", len(members))
		}
		task.WindKts, task.GroundKts = groundTaskWindAndGround(state, members)
		task.WindLabel = windLabel(state, task.WindKts)
		view.Tasks = append(view.Tasks, task)
	}
	sortTasksByUnitQueue(view.Tasks, func(task AirTask) string { return task.CarrierID })
	return view
}

// projectGroundReconSector 是机场侦察的扇面投影：顶点是机场，航向/宽度/半径与判定完全一致。
func projectGroundReconSector(state State, aircraft *AirfieldAirUnit) ReconSector {
	origin := aircraft.OriginCoord
	if airfield := airfieldFor(&state, aircraft.AirfieldID); airfield != nil {
		origin = airfield.Coord
	}
	current := aircraft.Coord
	if aircraft.Status != "recon" {
		current = origin
	}
	sector := ReconSector{
		AircraftID: aircraft.ID, Status: aircraft.Status, OriginCoord: origin, CurrentCoord: current,
		Heading: aircraft.Heading, SectorWidth: aircraft.SectorWidth, ReconRadius: aircraft.ReconRadius,
		ReconDistance: aircraft.ReconDistance, Returning: aircraft.Returning, TrackingFleetID: publicFleetIDForObserver(state, aircraft.Faction, aircraft.TrackingFleetID),
	}
	if aircraft.Status == "recon" {
		sector.SectorHexes = ReconScanBandHexes(state.Map, origin, aircraft.Heading, aircraft.SectorWidth, aircraft.ReconRadius)
		sector.CurrentRingHexes = ReconScannedRingHexes(state.Map, origin, current, aircraft.Heading, aircraft.SectorWidth, aircraft.ReconRadius)
		if current != "" {
			sector.DistanceReference = BuildDistanceReference(state.Map, current, 8)
		}
	}
	return sector
}

// groundAirUnit 把机场算子投影成前端通用的 AirUnit，地图与任务栏因此可以复用同一套渲染。
func groundAirUnit(state State, aircraft *AirfieldAirUnit) AirUnit {
	fuel := aircraft.Fuel
	if fuel == (Fuel{}) && aircraft.Range() != 0 {
		fuel = Fuel{Internal: aircraft.Range()}
	}
	return AirUnit{AircraftState: AircraftState{ID: aircraft.ID, DefinitionID: aircraft.DefinitionID, Faction: aircraft.Faction, Model: aircraft.Model, Kind: aircraft.Kind,
		Skill: aircraft.Skill, Picture: aircraft.Picture, PictureMode: aircraft.PictureMode,
		Status: aircraft.Status, Strength: aircraft.Strength, MaxRange: aircraft.MaxRange, RemainingRange: aircraft.Range(), Fuel: fuel,
		AirCombat: aircraft.AirCombat, AntiShip: aircraft.AntiShip, AntiShipTorpedo: aircraft.AntiShipTorpedo, AntiGround: aircraft.AntiGround, BombCapable: aircraft.BombCapable,
		// 陆基机型标记必须带出去：前端靠它区分"航母舰载机"和"机场起降的陆基机"，
		// 漏掉这面旗子，陆攻的航程块会被画成舰载机的蓝底样式，看着像从航母上起飞的。
		AirfieldOnly: aircraft.AirfieldOnly, TorpedoCapable: aircraft.TorpedoCapable, HighAltitudeBomber: aircraft.HighAltitudeBomber, Biplane: aircraft.Biplane, SingleSeat: aircraft.SingleSeat,
		// 水机标记也要投影：挂载表按它给"侦察/转场"两项，丢了这一位水机会拿到轰炸机的选项。
		Seaplane: aircraft.Seaplane, CruiseKts: aircraft.CruiseKts, SpeedAcc: aircraft.SpeedAcc, SpeedTurn: aircraft.SpeedTurn, SpeedSteps: aircraft.SpeedSteps,
		TaskID: aircraft.TaskID, TaskKind: aircraft.TaskKind, Priority: aircraft.Priority,
		Coord: aircraft.Coord, OriginCoord: aircraft.OriginCoord, TargetCoord: aircraft.TargetCoord, TargetFleetID: aircraft.TargetFleetID, Heading: aircraft.Heading,
		SectorWidth: aircraft.SectorWidth, ReconRadius: aircraft.ReconRadius, ReconDistance: aircraft.ReconDistance,
		ReconRadiusLimit: GroundReconRadiusFor(state, aircraft), Returning: aircraft.Returning, OpportunityAttack: aircraft.OpportunityAttack, TrackingFleetID: aircraft.TrackingFleetID,
		Damaged: aircraft.Damaged, Maintenance: aircraft.Maintenance,
		// 挂载与航程账面也要投影：机库里的陆基机同样能换挂载，
		// 少了这几个字段前端只能显示一个空的下拉框和"未配置"。
		BaseRange: aircraft.BaseRange, Loadout: aircraft.Loadout, LoadoutManual: aircraft.LoadoutManual,
		TankDropped: aircraft.TankDropped, Bombed: aircraft.Bombed,
		// 循环开关也要投影出去：机场算子的任务卡和舰载机共用一套渲染，
		// 少了 on_cycle 这里就永远画不出蓝色循环角标，玩家也点不到那盏灯。
		OnCycle: aircraft.OnCycle, CycleKind: aircraft.CycleKind, CycleTarget: aircraft.CycleTarget,
		DeckCycle: aircraft.DeckCycle,
		// WarnedIntercept 也要投影：路上被雷达截获的陆基编队，空袭结算时才认得出"已被提前发现"。
		CycleOptOut: aircraft.CycleOptOut, WarnedIntercept: aircraft.WarnedIntercept}, CarrierID: aircraft.AirfieldID,
		// 前出点也要带进投影：同一回合第二波来袭时 CAP 会重新投影，丢了这一位就会按岗位再扣一次去程油。
		ForwardCoord: aircraft.ForwardCoord,
		DeckService:  aircraft.DeckService,

		Confusion: aircraft.Damaged,
	}
}

// GroundAircraftView 返回本阵营所有机场算子的通用投影，供地图渲染飞行中的机群。
func GroundAircraftView(state State, faction string) []AirUnit {
	result := []AirUnit{}
	for _, id := range sortedGroundAirIDsByFaction(state, faction) {
		aircraft := state.GroundAir[id]
		result = append(result, withLoadoutAttack(publicAircraftFleetTargets(state, faction, withLoadoutView(groundAirUnit(state, aircraft), SupplyOfAirfield(state, aircraft.AirfieldID)))))
	}
	return result
}

func sortedGroundAirIDsByFaction(state State, faction string) []string {
	ids := make([]string, 0, len(state.GroundAir))
	for id, aircraft := range state.GroundAir {
		if aircraft.Faction == faction {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}

// forwardIntercept 处理"雷达截获 + CAP 自动前出"：
// 截获成功 → 再过一次年度引导判定（美军 5→75%，日军 2→10%）→ 2 hex 内的 CAP 自动前出（单次最多 2 hex）
// 到攻击编队所在 hex，与本回合打一次空战；连续前出的接敌点距巡逻岗位也不得超过 3 hex。
// 截获失败或引导失败 → 不拦截，攻击编队继续飞，最终只承受目标头顶的舰队/机场防空。
// 每回合最多一次，直到攻击机进入目标上空发起攻击。
func interceptIncoming(state *State, faction, coord string, attackers []*AirUnit, defender string) []EngineEvent {
	events := []EngineEvent{}
	if len(attackers) == 0 || defender == "" {
		return events
	}
	// 防守方没有任何一部雷达够得着：谈不上"截获失败"，也不往防守方战报里刷一条。
	// 来袭编队飞十几格才到，每回合都报"雷达未能截获"只是噪音。
	if !radarReachable(*state, defender, coord) {
		return events
	}
	if !radarDetects(*state, defender, coord, len(attackers)) {
		events = append(events, EngineEvent{Type: "radar_missed", Audience: defender, Text: "雷达未能截获来袭编队，CAP 未能前出"})
		return events
	}
	events = append(events, EngineEvent{Type: "radar_contact", Audience: defender, Text: "雷达截获来袭编队"})
	// 记录"已被提前发现"：后续空袭命中的 DCT 临时 +1（规则书 408 行）
	for _, attacker := range attackers {
		attacker.WarnedIntercept = true
	}
	// 截获只是"看见"，把 CAP 引导到截获点是另一回事：被发现的编队每回合过一次年度引导判定。
	chance := rulesFor(*state, defender).RadarCAPChance
	if probabilityRoll(&state.RNGState) >= chance {
		events = append(events, EngineEvent{Type: "radar_cap_held", Audience: defender, Text: fmt.Sprintf("雷达已截获来袭编队，但引导不畅（%d%%），CAP 未能前出", int(chance))})
		return events
	}
	return append(events, forwardIntercept(state, faction, coord, attackers, defender)...)
}

const capForwardInterceptLimit = 3

func forwardIntercept(state *State, faction, coord string, attackers []*AirUnit, defender string) []EngineEvent {
	if state == nil || len(attackers) == 0 || defender == "" {
		return nil
	}
	restoreDefenders := projectDefendingGroundAir(state, defender, coord, 2)
	defer restoreDefenders()
	events := []EngineEvent{}
	groups, held := capGroupsAbleToIntercept(*state, capGroupsWithin(*state, defender, coord, 2), coord)
	if held > 0 {
		events = append(events, EngineEvent{Type: "cap_fuel_held", Audience: defender, Text: fmt.Sprintf("雷达已截获来袭编队，但 %d 个 CAP 算子主油不够前出往返，留在巡逻点待命", held)})
	}
	if len(groups) == 0 {
		return events
	}
	report := AirCombatReport{
		ID:               fmt.Sprintf("air-intercept-%x", nextUint64(&state.RNGState)),
		Coord:            coord,
		Target:           "intercept",
		TargetName:       "雷达引导拦截",
		AttackerFaction:  faction,
		DefenderFaction:  defender,
		AttackerModels:   aircraftModels(attackers),
		AttackerPictures: pictureCardsFor(attackers),
		AttackerCount:    len(attackers),
	}
	defenders := []*AirUnit{}
	for _, group := range groups {
		defenders = append(defenders, group...)
		report.DefenderCount += len(group)
	}
	report.DefenderModels, report.DefenderPictures = aircraftModelCards(defenders)
	if len(defenders) > 0 {
		recordCAPAirEngagement(state, defender, attackers, coord)
	}
	for _, group := range groups {
		events = append(events, resolveDogfight(state, attackers, group, &report)...)
	}
	report.Summary = fmt.Sprintf("%s雷达截获来袭编队，CAP 前出拦截：攻击方%s，CAP%s", coord, airLossText(&report, true), airLossText(&report, false))
	report.Turn = state.Turn
	finalizeAirCombatFog(state, &report, attackers, defenders, true, func(r *AirCombatReport) (string, string) {
		atkText := fmt.Sprintf("%s遭遇敌方 CAP 前出拦截：攻击方%s，%s", coord, airLossText(r, true), claimedByAttackerText(r.ClaimedDefenderLosses))
		defText := fmt.Sprintf("%s雷达截获来袭编队，CAP 前出拦截：%s，CAP%s", coord, claimedByDefenderText(r.ClaimedAttackerLosses, r.DefenderCount > 0), airLossText(r, false))
		return atkText, defText
	})
	state.AirCombats = append(state.AirCombats, report)
	if len(state.AirCombats) > 20 {
		state.AirCombats = state.AirCombats[len(state.AirCombats)-20:]
	}
	events = append(events, airCombatResolvedEvents(*state, report)...)
	// CAP 自动前出：记录前出点（单次最多 2 hex，距巡逻岗位总计最多 3 hex），覆盖原来的岗位；前出+返回都按实际距离扣航程。
	// 被击中或弹药耗尽自动返航的 CAP 已由 resolveDogfight 置 Returning，回程走返航流程。
	for _, group := range groups {
		for _, aircraft := range group {
			if state.Aircraft[aircraft.ID] == nil {
				continue
			}
			// 只扣去程：回程由下一回合 CAP 分支按实际距离扣，之前这里一次扣了往返(2d)，
			// 下一回合回巡逻点又扣一次 d，同一趟拦截被收了 3d 的油。
			// 去程从算子当前实际空域算：上一波还没飞回岗位就再接一次的 CAP，不能按岗位重复计费。
			outbound := Distance(capCoord(*state, aircraft), coord)
			aircraft.Spend(outbound)
			aircraft.ForwardCoord = coord
			if outbound > 0 {
				// 真的挪了位置才算"本回合已前出"，回程由下一回合扣油；
				// 本来就在目标上空的 CAP 不标记，正常参与这一轮空袭的 CAP 结算。
				aircraft.InterceptedThisTurn = true
			}
			if aircraft.Range() <= 0 {
				aircraft.Returning = true
				aircraft.ForwardCoord = ""
			}
		}
	}
	events = append(events, airCombatViewEvents(*state, "cap_intercepted", report)...)
	return events
}

// capGroupsAbleToIntercept 先排除接敌点距巡逻岗位超过 3 hex 的 CAP，再只留下烧得起一趟往返的算子。
// 以前只看距离：主油只剩一点、下一回合就该自动回收的 CAP 也会被派出去两格，回程只能烧备用油。
func capGroupsAbleToIntercept(state State, groups [][]*AirUnit, coord string) ([][]*AirUnit, int) {
	ready := [][]*AirUnit{}
	held := 0
	for _, group := range groups {
		able := make([]*AirUnit, 0, len(group))
		for _, aircraft := range group {
			if Distance(capPatrolCoord(state, aircraft), coord) > capForwardInterceptLimit {
				continue
			}
			if canForwardIntercept(state, aircraft, coord) {
				able = append(able, aircraft)
				continue
			}
			held++
		}
		if len(able) > 0 {
			ready = append(ready, able)
		}
	}
	return ready, held
}

// —— 岸轰（规则书 499–516 行）——

// trackFleetStay 记录每个舰队本回合结束时所在的 hex。
// 与上一回合同一 hex 即视为"已停留满 1 回合"，满足岸轰条件；
// 移动过的舰队会在自己的移动事件里清掉旧记录（见 ApplyImmediateMove / 结算移动）。
func trackFleetStay(state *State) {
	if state.FleetStays == nil {
		state.FleetStays = map[string]string{}
	}
	current := map[string]string{}
	for _, unit := range state.Units {
		if unit == nil {
			continue
		}
		fleetID := FleetKey(unit)
		if _, seen := current[fleetID]; seen {
			continue
		}
		current[fleetID] = unit.Coord
	}
	for fleetID := range state.FleetStays {
		if _, ok := current[fleetID]; !ok {
			delete(state.FleetStays, fleetID)
		}
	}
	// 记录本回合结束后各舰队所在 hex：下一回合仍在同一 hex 即视为"停留满 1 回合"
	for fleetID, coord := range current {
		state.FleetStays[fleetID] = coord
	}
}

// VisibleFleetStays 只把本阵营舰队的停留 hex 暴露给前端，用于提示"可以岸轰"。
func VisibleFleetStays(state State, faction string) map[string]string {
	result := map[string]string{}
	for _, unit := range state.Units {
		if unit == nil || unit.Faction != faction {
			continue
		}
		fleetID := FleetKey(unit)
		if coord, ok := state.FleetStays[fleetID]; ok {
			result[fleetID] = coord
		}
	}
	return result
}

// clearFleetStay 在舰队移动后调用，让岸轰的停留计时重新开始。
func clearFleetStay(state *State, fleetID string) {
	if state.FleetStays != nil {
		delete(state.FleetStays, fleetID)
	}
}

// shoreTargetAt 返回某 hex 上可供岸轰的敌方机场。
// 水上飞机基地不算岸轰目标：它们锚在海上，没有跑道和固定设施可炸，
// 舰炮打过去只是往水里扔铁（规则上"炮击对水上飞机基地无效"）。
func shoreTargetAt(state State, faction, coord string) *Airfield {
	for _, id := range sortedAirfieldIDs(state) {
		airfield := state.Airfields[id]
		if airfield.Faction == faction || airfield.Coord != coord {
			continue
		}
		if airfield.Type == AirfieldSeaplane {
			continue
		}
		return airfield
	}
	return nil
}

// canBombard 返回本舰队本回合可以岸轰的目标机场。
// 条件：有主炮、在目标 hex 停留满 1 回合、同 hex 没有敌方舰队、舰队混乱为 0。
// 目标通常是敌方机场；自家机场被敌人卸下滩头物资时也允许"清滩"——只打物资，不打自己的设施。
func canBombard(state State, unit *Unit) *Airfield {
	if !shipHasMainGuns(unit) || unitSmoking(unit) {
		return nil
	}
	// 舰队必须真的能待在这个 hex 上：旧存档里可能有航母编队停在机场格/浅滩上，
	// 那种"非法驻留"不能凭坐标蹭到岸轰。
	if !fleetCanEnter(state, unit.Coord, FleetHasCarrier(state, FleetKey(unit))) {
		return nil
	}
	if state.FleetStays[FleetKey(unit)] != unit.Coord {
		return nil
	}
	if FleetConfusion(state, FleetKey(unit)) > 0 {
		return nil
	}
	for _, other := range state.Units {
		if other.Faction != unit.Faction && other.Coord == unit.Coord {
			return nil
		}
	}
	if enemyAirfield := shoreTargetAt(state, unit.Faction, unit.Coord); enemyAirfield != nil {
		return enemyAirfield
	}
	// 防守方清滩：敌人在自家机场卸了货，等敌舰队撤走后可以岸轰滩头物资。
	// 只对"这个 hex 上确实有敌方滩头物资"开放，否则炮口就会对准自己的机场。
	enemy := OppositeFaction(unit.Faction)
	if shoreSupplies(state, enemy, unit.Coord) <= 0 {
		return nil
	}
	for _, id := range sortedAirfieldIDs(state) {
		airfield := state.Airfields[id]
		if airfield.Faction == unit.Faction && airfield.Coord == unit.Coord {
			return airfield
		}
	}
	return nil
}

// resolveShoreBombardment 结算岸轰：舰队先与岸炮互射，命中再作用于机场。
func resolveShoreBombardment(state *State) []EngineEvent {
	events := []EngineEvent{}
	done := map[string]bool{}
	for _, id := range sortedUnitIDs(state.Units) {
		unit := state.Units[id]
		airfield := canBombard(*state, unit)
		if airfield == nil {
			continue
		}
		fleetID := FleetKey(unit)
		if done[fleetID] {
			continue
		}
		done[fleetID] = true
		events = append(events, bombardFleet(state, fleetID, airfield)...)
	}
	return events
}

func coastalTargetWeight(unitType string) int {
	if unitType == "TRS" {
		return 20
	}
	return 5
}

func selectCoastalTarget(state *State, members []*Unit) *Unit {
	total := 0
	for _, member := range members {
		if state.Units[member.ID] != nil {
			total += coastalTargetWeight(member.Type)
		}
	}
	if total == 0 {
		return nil
	}
	roll := int(nextUint64(&state.RNGState) % uint64(total))
	for _, member := range members {
		if state.Units[member.ID] == nil {
			continue
		}
		roll -= coastalTargetWeight(member.Type)
		if roll < 0 {
			return state.Units[member.ID]
		}
	}
	return nil
}

// defaultCoastalCaliber 是未显式配置口径的旧存档/测试桩岸炮的默认口径（8 英寸，对应重巡档次）。
const defaultCoastalCaliber = 8.0

// coastalFortifiedDestroyChance 是有永备掩体的岸炮被命中时的摧毁概率（%）。
const coastalFortifiedDestroyChance = 50.0

// hitCoastalBattery 结算一次落在岸炮上的命中：
// 普通岸炮直接摧毁 1 门；有永备掩体的岸炮（CoastalFortified）仅 50% 概率摧毁 1 门，其余被掩体挡下。
func hitCoastalBattery(state *State, airfield *Airfield) (destroyed, blocked bool) {
	if airfield == nil || airfield.Coastal <= 0 {
		return false, false
	}
	if airfield.CoastalFortified && probabilityRoll(&state.RNGState) >= coastalFortifiedDestroyChance {
		return false, true
	}
	airfield.Coastal--
	return true, false
}

// coastalGunCaliber 返回机场岸炮的有效口径（英寸）；无岸炮返回 0，有岸炮未填口径时默认 8 英寸。
func coastalGunCaliber(airfield *Airfield) float64 {
	if airfield == nil || airfield.Coastal <= 0 {
		return 0
	}
	if airfield.CoastalCaliber > 0 {
		return airfield.CoastalCaliber
	}
	return defaultCoastalCaliber
}

// coastalGunClass 按岸炮口径映射到对应的舰炮档次，用于复用舰种射速补偿、直伤表与洗甲板上限：
// ≥11" → BB（×1.0），≥7" → CA（×1.25），≥5.5" → CL（×1.75），<5.5" → DD（×2.25）。
func coastalGunClass(caliber float64) string {
	switch {
	case caliber >= 11:
		return "BB"
	case caliber >= 7:
		return "CA"
	case caliber >= 5.5:
		return "CL"
	default:
		return "DD"
	}
}

// coastalExpectedShots 计算岸炮本回合对单支敌方舰队的期望开火次数（岸炮门数 × 口径对应射速补偿）。
func coastalExpectedShots(airfield *Airfield) float64 {
	if airfield == nil || airfield.Coastal <= 0 {
		return 0
	}
	return float64(airfield.Coastal) * shipFireRateMultiplier(coastalGunClass(coastalGunCaliber(airfield)))
}

// resolveCoastalFire 结算岸炮的常备射击：岸炮不是只在挨打时才还击，而是每回合对停在
// 自己格子里的每一支敌方舰队各开火一次。开火次数与口径伤害对齐舰炮（门数 × 射速补偿、
// 口径映射装甲档次与口径÷5 DCT 结算）；命中率保持岸炮预设诸元校射的 30% 基础值（天气修正）。
// 命中后按运输船 20、其他舰船 5 加权选择目标。
func resolveCoastalFire(state *State) []EngineEvent {
	events := []EngineEvent{}
	ids := make([]string, 0, len(state.Airfields))
	for id := range state.Airfields {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		airfield := state.Airfields[id]
		if airfield == nil || airfield.Coastal <= 0 {
			continue
		}
		// 按舰队分组：岸炮对每一支舰队各打一遍，不是把整格的舰船混在一起抓阄。
		groups := map[string][]*Unit{}
		names := map[string]string{}
		for _, unit := range state.Units {
			if unit.Faction == airfield.Faction || unit.Coord != airfield.Coord || unit.Strength <= 0 {
				continue
			}
			key := FleetKey(unit)
			groups[key] = append(groups[key], unit)
			if names[key] == "" {
				names[key] = unit.FleetName
			}
		}
		if len(groups) == 0 {
			continue
		}
		fleetIDs := make([]string, 0, len(groups))
		for key := range groups {
			fleetIDs = append(fleetIDs, key)
		}
		sort.Strings(fleetIDs)
		caliber := coastalGunCaliber(airfield)
		gunClass := coastalGunClass(caliber)
		caliberText := strconv.FormatFloat(caliber, 'f', -1, 64)
		chance := 30 + hexHitModifier(*state, airfield.Coord)
		for _, fleetID := range fleetIDs {
			members := groups[fleetID]
			sort.Slice(members, func(i, j int) bool { return members[i].ID < members[j].ID })
			shots := rollFractionalCount(state, coastalExpectedShots(airfield))
			hits := 0
			for shot := 0; shot < shots; shot++ {
				if chance <= 0 || probabilityRoll(&state.RNGState) >= chance {
					continue
				}
				alive := make([]*Unit, 0, len(members))
				for _, unit := range members {
					if state.Units[unit.ID] != nil {
						alive = append(alive, unit)
					}
				}
				if len(alive) == 0 {
					break
				}
				target := selectCoastalTarget(state, alive)
				if target == nil {
					break
				}
				hits++
				events = append(events, applyHits(state, []Hit{{
					AttackerID:      airfield.ID,
					AttackerType:    gunClass,
					AttackerCaliber: caliber,
					TargetID:        target.ID,
					Cause:           HitShell,
				}})...)
			}
			if hits > 0 {
				label := names[fleetID]
				if label == "" {
					label = fleetID
				}
				events = append(events, EngineEvent{Type: "coastal_fire", Audience: "all", Text: fmt.Sprintf("%s的岸炮（%d-%s″）对%s开火：%d次判定，命中率%.0f%%，命中%d次", airfield.Name, airfield.Coastal, caliberText, label, shots, chance, hits)})
			}
		}
	}
	return events
}

func hexHitModifier(state State, coord string) float64 {
	switch weatherAt(state.Map, coord) {
	case "rain":
		return -5
	case "storm":
		return -10
	}
	return 0
}

func bombardFleet(state *State, fleetID string, airfield *Airfield) []EngineEvent {
	events := []EngineEvent{}
	fleetFaction := ""
	for _, member := range fleetMembers(state, fleetID) {
		if member.Faction != "" {
			fleetFaction = member.Faction
			break
		}
	}
	// 清滩：炮击自家机场上被敌人卸下的滩头物资，不能把自己的跑道炸了。
	// 岸炮已经由 resolveCoastalFire 每回合对格内敌舰开火，这里不再重复结算。
	clearingBeach := fleetFaction != "" && airfield.Faction == fleetFaction
	// 舰队炮击机场：每艘有主炮的舰船按“主炮门数 × 射速补偿”开火，
	// 每次命中按“主炮口径 ÷ 5”（如 16 寸 = 3.2 次）结算目标池，
	// 每次目标池结算按剩余点数摇一个落点并扣减 1 点（跑道同步摧毁至多 1 架地面飞机）。
	gunneryHits, airfieldDamage, groundLoss, coastalLoss, coastalBlocked := 0, 0, 0, 0, 0
	heavyAALoss, lightAALoss := 0, 0
	supplyHits := 0
	bombardFaction := ""
	firedShips := []*Unit{}
	for _, member := range fleetMembers(state, fleetID) {
		ship := state.Units[member.ID]
		if !shipHasMainGuns(ship) || unitSmoking(ship) {
			continue
		}
		firedShips = append(firedShips, ship)
		bombardFaction = ship.Faction
		enemyFaction := OppositeFaction(bombardFaction)
		chance := 25.0 + hexHitModifier(*state, airfield.Coord)
		shots := rollFractionalCount(state, shipExpectedShots(ship, false))
		for shot := 0; shot < shots; shot++ {
			if chance <= 0 || probabilityRoll(&state.RNGState) >= chance {
				continue
			}
			gunneryHits++
			resolutions := shellCaliberResolutions(state, ship)
			for r := 0; r < resolutions; r++ {
				// 炮口永远只对准敌方的物资（规则书 520 行）：打敌方机场是对方的基地存货或对方卸的滩头物资，
				// 清滩是对方卸在己方机场上的物资；己方卸在这格上的货不进落点池，一发都不会打到。
				enemySupplies := shoreSupplies(*state, enemyFaction, airfield.Coord)
				if clearingBeach {
					// 清滩只打物资：滩头清空后炮口不再对准自家机场，避免自伤跑道、岸炮和自己的基地存货。
					if enemySupplies > 0 {
						removeShoreSupplies(state, enemyFaction, airfield.Coord, 1)
						supplyHits++
					}
					continue
				}
				// 每次目标池结算只作用于被摇中的那一项（按剩余点数加权）。
				switch airStrikeTargetRoll(&state.RNGState, airfield, enemySupplies) {
				case airStrikeSupply:
					removeShoreSupplies(state, enemyFaction, airfield.Coord, 1)
					supplyHits++
					continue
				case airStrikeCoastal:
					destroyed, blocked := hitCoastalBattery(state, airfield)
					if destroyed {
						coastalLoss++
					} else if blocked {
						coastalBlocked++
					}
					continue
				case airStrikeHeavyAA:
					heavyAALoss += damageAirfieldAA(airfield, true)
					continue
				case airStrikeLightAA:
					lightAALoss += damageAirfieldAA(airfield, false)
					continue
				}
				airfieldDamage += damageAirfieldRunway(airfield, 1)
				groundLoss += destroyGroundAircraft(state, airfield, 1)
			}
		}
	}
	// 岸轰后仅参与岸轰的舰船获得 4 点混乱，必须等混乱衰减完才能再次岸轰（规则书 12.4）。
	for _, ship := range firedShips {
		if ship != nil {
			ship.Confusion += 4
		}
	}
	if len(firedShips) > 0 {
		if state.ShoreBombardedFleets == nil {
			state.ShoreBombardedFleets = map[string]bool{}
		}
		state.ShoreBombardedFleets[fleetID] = true
	}
	// 炮击的舰队对敌方完全暴露（规则书 535 行），无论白天黑夜：
	// 上岸轰的舰必须把位置和编成一次交出来，不能再靠"没被发现"藏着。
	events = append(events, exposeFleetAtMaxIntel(state, fleetID, "对岸轰击")...)
	leaderName := fleetID
	attackerFaction := ""
	for _, member := range fleetMembers(state, fleetID) {
		attackerFaction = member.Faction
		leaderName = member.FleetName
		if leaderName == "" {
			leaderName = member.Name
		}
		break
	}
	supText := ""
	if supplyHits > 0 {
		supText = fmt.Sprintf("，摧毁滩头物资%d点", supplyHits)
	}
	coastalText := ""
	if coastalLoss > 0 && coastalBlocked > 0 {
		coastalText = fmt.Sprintf("，岸炮-%d（掩体挡住%d）", coastalLoss, coastalBlocked)
	} else if coastalLoss > 0 {
		coastalText = fmt.Sprintf("，岸炮-%d", coastalLoss)
	} else if coastalBlocked > 0 {
		coastalText = fmt.Sprintf("，岸炮掩体挡住%d", coastalBlocked)
	}
	aaText := airfieldAALossText(heavyAALoss, lightAALoss)
	fullText := fmt.Sprintf("%s在%s对%s岸轰：命中%d次（机场生命值-%d，摧毁地面飞机%d%s%s%s），舰队混乱+4", leaderName, airfield.Coord, airfield.Name, gunneryHits, airfieldDamage, groundLoss, supText, coastalText, aaText)
	if !clearingBeach && bdaFogEnabled(*state) && attackerFaction != "" && attackerFaction != airfield.Faction {
		markAirfieldBDAPending(state, attackerFaction, airfield)
		events = append(events, EngineEvent{Type: "shore_bombardment", Audience: attackerFaction, Text: fmt.Sprintf("%s在%s对%s岸轰：主炮命中%d次，岸上起火爆炸，舰队混乱+4", leaderName, airfield.Coord, airfield.Name, gunneryHits)})
		events = append(events, victimAndSpectatorEvents(*state, "shore_bombardment", airfield.Faction, fullText)...)
	} else {
		events = append(events, EngineEvent{Type: "shore_bombardment", Audience: "all", Text: fullText})
	}
	return events
}

// —— 港口：机场 hex 的陆上设施，舰队停靠后可以补给 ——

// portFor 返回某 hex 上的港口（即机场的海港部分）。
func portFor(state State, coord string) *Airfield {
	for _, id := range sortedAirfieldIDs(state) {
		if state.Airfields[id].Coord == coord {
			return state.Airfields[id]
		}
	}
	return nil
}

// resolvePortSupply 结算舰队停靠补给：舰队在友方机场 hex 停留满 1 回合时，清除岸轰积累的混乱。
func resolvePortSupply(state *State) []EngineEvent {
	events := []EngineEvent{}
	done := map[string]bool{}
	for _, id := range sortedUnitIDs(state.Units) {
		unit := state.Units[id]
		if unit == nil || done[FleetKey(unit)] {
			continue
		}
		port := portFor(*state, unit.Coord)
		if port == nil || port.Faction != unit.Faction {
			continue
		}
		fleetID := FleetKey(unit)
		// 本回合刚刚在该格执行清滩/岸轰的舰队不能同回合立刻由港口补给清零混乱，否则绕过 4 回合间隔。
		if state.ShoreBombardedFleets[fleetID] {
			continue
		}
		if state.FleetStays[fleetID] != unit.Coord {
			continue
		}
		done[fleetID] = true
		restored := 0
		for _, member := range fleetMembers(state, fleetID) {
			ship := state.Units[member.ID]
			if ship == nil {
				continue
			}
			if ship.Confusion > 0 {
				restored += ship.Confusion
				ship.Confusion = 0
			}
		}
		if restored > 0 {
			events = append(events, EngineEvent{Type: "port_supply", Audience: unit.Faction, Text: fmt.Sprintf("%s在%s完成补给，混乱-%d", unit.FleetName, port.Name, restored)})
		}
	}
	return events
}

// radarDetectionChance 按单位类型和距离给出"每回合发现来袭编队"的概率。
// 距离表来自 FactionRules：主力舰对空雷达美日不同（90/70/50/30/10 对 85/65/45/25/5），
// 其余带雷达舰船和没雷达的单位用同一张表。
// 同格（距离 0）按 1 hex 那一档算：停在舰队头顶的侦察机吃的就是最近一档。
// 这里只返回表值；来袭编队规模和天气在 detectionChance 里统一乘。
func radarDetectionChance(state State, unit *Unit, distance int) float64 {
	distance = detectionDistance(distance)
	if unit == nil || distance < 1 || distance > 5 {
		return 0
	}
	rules := rulesFor(state, unit.Faction)
	damage := EnsureDamage(unit)
	if !unit.Card.AirRadar || damage.AirRadarDisabled {
		return rules.NoRadar[distance-1]
	}
	if IsCarrier(unit) || unit.Type == "BB" {
		return rules.CapitalShipRadar[distance-1]
	}
	return rules.OtherRadar[distance-1]
}

// airfieldRadarChance 是机场雷达的发现概率（规则书 736–742 行）。
// 机场和舰艇不是同一张表：美军机场 100/80/60/40/20，日军机场 80/60/40/20/0。
// 以前机场是拿舰艇表算的，机场雷达比同距离的航母还弱，跟规则对不上。
func airfieldRadarChance(state State, faction string, distance int) float64 {
	return rulesFor(state, faction).AirfieldRadarChance(distance)
}

// noRadarChance 是没装雷达的单位在 1 hex 内的发现概率（规则书 742 行）。
func noRadarChance(distance int) float64 {
	if detectionDistance(distance) != 1 {
		return 0
	}
	return 30
}

// detectionDistance 把"同格"归到 1 hex 一档，其余距离原样返回。
func detectionDistance(distance int) int {
	if distance < 1 {
		return 1
	}
	return distance
}

// radarDetects 判定防守方雷达是否发现位于 coord、共 count 架的来袭编队。
func radarDetects(state State, defender, coord string, count int) bool {
	for _, id := range sortedUnitIDs(state.Units) {
		ship := state.Units[id]
		if ship.Faction != defender {
			continue
		}
		hasRadar := ship.Card.AirRadar && !EnsureDamage(ship).AirRadarDisabled
		chance := detectionChance(state, radarDetectionChance(state, ship, Distance(ship.Coord, coord)), hasRadar, count, coord)
		if chance <= 0 {
			continue
		}
		if probabilityRoll(&state.RNGState) <= chance {
			return true
		}
	}
	// 机场雷达同样能引导 CAP（规则书 806–808 行没把机场排除在外）。
	for _, id := range sortedAirfieldIDs(state) {
		airfield := state.Airfields[id]
		if airfield == nil || airfield.Faction != defender {
			continue
		}
		distance := Distance(airfield.Coord, coord)
		base := airfieldRadarChance(state, airfield.Faction, distance)
		if !airfield.Radar {
			base = noRadarChance(distance)
		}
		chance := detectionChance(state, base, airfield.Radar, count, coord)
		if chance <= 0 {
			continue
		}
		if probabilityRoll(&state.RNGState) <= chance {
			return true
		}
	}
	return false
}

// radarReachable 判定防守方有没有任何一个探测单位够得着 coord：口径与 radarDetects 一致
// （有雷达的按各自距离表，没雷达的只有 1 hex 内的那一档），只是不掷骰。
func radarReachable(state State, defender, coord string) bool {
	for _, id := range sortedUnitIDs(state.Units) {
		ship := state.Units[id]
		if ship.Faction == defender && radarDetectionChance(state, ship, Distance(ship.Coord, coord)) > 0 {
			return true
		}
	}
	for _, id := range sortedAirfieldIDs(state) {
		airfield := state.Airfields[id]
		if airfield == nil || airfield.Faction != defender {
			continue
		}
		distance := detectionDistance(Distance(airfield.Coord, coord))
		if airfield.Radar {
			if airfieldRadarChance(state, airfield.Faction, distance) > 0 {
				return true
			}
			continue
		}
		if applyWeatherToDetection(noRadarChance(distance), weatherAt(state.Map, coord)) > 0 {
			return true
		}
	}
	return false
}

// capGroupsWithin 找出某阵营在 coord 附近 distance 格内的 CAP 编队（按距离排序）。
func capGroupsWithin(state State, defender, coord string, distance int) [][]*AirUnit {
	groups := map[string][]*AirUnit{}
	for _, aircraft := range state.Aircraft {
		if aircraft.Faction != defender || !isCAPStatus(aircraft.Status) || aircraft.Returning || aircraft.TaskID == "" {
			continue
		}
		if Distance(capCoord(state, aircraft), coord) <= distance {
			groups[aircraft.TaskID] = append(groups[aircraft.TaskID], aircraft)
		}
	}
	ids := make([]string, 0, len(groups))
	for id := range groups {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		left, right := capCoord(state, groups[ids[i]][0]), capCoord(state, groups[ids[j]][0])
		if Distance(left, coord) == Distance(right, coord) {
			return ids[i] < ids[j]
		}
		return Distance(left, coord) < Distance(right, coord)
	})
	result := [][]*AirUnit{}
	for _, id := range ids {
		sort.Slice(groups[id], func(i, j int) bool { return groups[id][i].ID < groups[id][j].ID })
		result = append(result, groups[id])
	}
	return result
}

// groundTaskReadyToDepart 判断机场攻击编队是否可以离场：
// 还在编队里的成员都已升空（处于 attack_holding 或 attack）且已经设定目标。
//
// 已经在返航的成员不再挡住整个编队：以前编队里只要有一架因为燃油不足掉头，
// 剩下的飞机就永远停在原地等它——实测 12 架 B-17 卡在目标上空烧了十几回合油，
// 既不打也不回。返航的飞机自己走自己的路，编队用剩下的人继续出击。
func groundTaskReadyToDepart(state State, taskID string) bool {
	members := groundTaskAircraft(state, taskID)
	if len(members) == 0 {
		return false
	}
	active := 0
	for _, member := range members {
		if member.Returning {
			continue
		}
		active++
		// 只认 attack_holding：已经在出击（attack）的成员说明这一波早就走了，
		// 剩下还在等的那几架不能再被推成 attack 单独飞过去，否则就成了分批出击。
		if member.Status != "attack_holding" {
			return false
		}
		if member.TargetCoord == "" {
			return false
		}
	}
	return active > 0
}
