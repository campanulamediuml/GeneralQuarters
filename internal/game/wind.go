package game

import (
	"fmt"
	"sort"
	"strings"
)

// —— 风向、在航操作点数与甲板作业（规则书 13.4）——
//
// 风向按气象惯例记录来向（SE = 风从东南吹来，吹向西北）。
// 舰艏与风的夹角分四档：para 逆风、ortho 侧逆风（60°）、meta 侧顺风（120°）、same 顺风（180°）。
//
// 甲板长度分两层：
//   BaseLength（真实长度）：标准整备停机区。停满后不能继续提升或降落，但已有算子仍可起飞；逆风可临时超停 1 个算子。
//   Length（等效作业长度）：本回合可起飞/降落数与升降机可提升的空间上限。
//
// 每次移动后获得等于移动冷却回合数的在航操作点数（WindPoints）。
// 到下一个可移动回合点数归零，失去全速自造甲板风：
//   para 在航作业长度 +1，ortho 不变，meta -1（占 1 真实空位），same -2（占 2 真实空位）；
//   停船 para 失去加成，ortho/meta 降一档；same 首回合为 5，之后每连续停船回合 -1，最低 1，移动后重置。

func windHeadingAngle(heading string) (float64, bool) {
	angle, ok := reconHeadings[strings.ToUpper(heading)]
	return angle, ok
}

func windRelation(wind, heading string) string {
	windAngle, okWind := windHeadingAngle(wind)
	if !okWind {
		return "none"
	}
	headingAngle, okHeading := windHeadingAngle(heading)
	if !okHeading {
		return "ortho"
	}
	diff := windAngle - headingAngle
	for diff < 0 {
		diff += 360
	}
	for diff >= 360 {
		diff -= 360
	}
	step := int((diff+30)/60) % 6
	switch step {
	case 0:
		return "para"
	case 1, 5:
		return "ortho"
	case 2, 4:
		return "meta"
	default:
		return "same"
	}
}

func FleetUnderway(state State, fleetID string) bool {
	for _, unit := range state.Units {
		if unit != nil && FleetKey(unit) == fleetID && unit.WindPoints > 0 {
			return true
		}
	}
	return false
}

func carrierUnderway(state State, carrier *Unit) bool {
	if carrier == nil {
		return false
	}
	return FleetUnderway(state, FleetKey(carrier))
}

// advanceTailwindStopTurn 在回合开始记录上一回合是否为停船顺风；实际移动、仍在航或脱离顺风都清零。
func advanceTailwindStopTurn(state State, unit *Unit) {
	if unit == nil || unit.Deck == nil || !IsCarrier(unit) {
		return
	}
	direction, hasWind := state.WindDirectionAt(unit.Coord)
	if unit.Moved || unit.WindPoints > 0 || !hasWind || windRelation(direction, unit.Heading) != "same" {
		unit.TailwindStopTurns = 0
		return
	}
	unit.TailwindStopTurns++
}

// stoppedTailwindDeckLength 是停船顺风的递减作业长度：首回合 5，逐回合 -1，最低 1。
func stoppedTailwindDeckLength(unit *Unit) int {
	base := 0
	if unit != nil && unit.Deck != nil {
		base = unit.Deck.BaseLength
	}
	length := max(1, 5-unit.TailwindStopTurns)
	return min(base, length)
}

// deckLengthFor 计算本回合等效作业长度（dummy）；BaseLength 保持真实长度不变。
func deckLengthFor(state State, unit *Unit) int {
	if unit == nil || unit.Deck == nil {
		return 0
	}
	base := unit.Deck.BaseLength
	if base <= 0 {
		base = unit.Deck.Length
	}
	if !IsCarrier(unit) {
		if base < 0 {
			return 0
		}
		return base
	}
	heading := unit.Heading
	if heading == "" {
		heading = "NE"
	}
	direction, hasWind := state.WindDirectionAt(unit.Coord)
	if !hasWind {
		if base < 0 {
			return 0
		}
		return base
	}
	relation := windRelation(direction, heading)
	underway := carrierUnderway(state, unit)
	length := base
	if underway {
		switch relation {
		case "para":
			length = base + 1
		case "ortho":
			length = base
		case "meta":
			length = base - 1
		case "same":
			length = base - 2
		}
	} else {
		switch relation {
		case "para":
			length = base
		case "ortho":
			length = base - 1
		case "meta":
			length = base - 2
		case "same":
			length = stoppedTailwindDeckLength(unit)
		}
	}
	if length < 0 {
		return 0
	}
	return length
}

// deckReserveFor 返回当前风向/在航状态下，为起降跑道预留的真实甲板空位。
func deckReserveFor(state State, unit *Unit) int {
	if unit == nil || !IsCarrier(unit) || unit.Deck == nil {
		return 0
	}
	direction, hasWind := state.WindDirectionAt(unit.Coord)
	if !hasWind {
		return 0
	}
	// 无风场设置（旧测试/自定义场景）保留旧行为：只算等效长度，不占额外真实停机位。
	if state.Wind == "" && state.WindField == nil {
		return 0
	}
	if !hasWind {
		return 0
	}
	relation := windRelation(direction, unit.Heading)
	underway := carrierUnderway(state, unit)
	reserve := 1
	if underway {
		switch relation {
		case "para", "ortho":
			reserve = 1
		case "meta":
			reserve = 1
		case "same":
			reserve = 2
		}
	} else {
		switch relation {
		case "para":
			reserve = 1
		case "ortho":
			reserve = 1
		case "meta":
			reserve = 2
		case "same":
			reserve = unit.Deck.BaseLength - stoppedTailwindDeckLength(unit)
		}
	}
	if reserve < 0 {
		return 0
	}
	return reserve
}

// deckParkingLimit 返回允许停放在甲板上的最大算子数：真实长度，逆风在航可超停 1。
func deckParkingLimit(state State, unit *Unit) int {
	if unit == nil || unit.Deck == nil {
		return 0
	}
	limit := unit.Deck.BaseLength
	if limit <= 0 {
		limit = unit.Deck.Length
	}
	if state.Wind == "" && state.WindField == nil {
		return limit
	}
	if !IsCarrier(unit) {
		return limit
	}
	direction, hasWind := state.WindDirectionAt(unit.Coord)
	if hasWind && carrierUnderway(state, unit) && windRelation(direction, unit.Heading) == "para" {
		limit++
	}
	return limit
}

// deckLaunchSpace 返回本回合可用于放飞甲板上已有算子的等效空间。
// 停放数量只限制继续提升和降落，不阻止已经在甲板上的飞机起飞。
func deckLaunchSpace(state State, carrier *Unit) int {
	if carrier == nil || carrier.Deck == nil {
		return 0
	}
	if carrier.Deck.OverparkLocked {
		return 0
	}
	if !IsCarrier(carrier) {
		return max(0, carrier.Deck.Length)
	}
	return max(0, carrier.Deck.Length)
}

func deckLandingSpace(state State, carrier *Unit) int {
	if carrier == nil || carrier.Deck == nil {
		return 0
	}
	if carrier.Deck.OverparkLocked {
		return 0
	}
	reserve := deckReserveFor(state, carrier)
	if carrier.Deck.BaseLength-deckUsed(state, carrier.ID) < reserve {
		return 0
	}
	space := carrier.Deck.Length - deckUsed(state, carrier.ID)
	if space < 0 {
		return 0
	}
	return space
}

func deckLiftSpace(state State, carrier *Unit) int {
	if carrier == nil || carrier.Deck == nil || carrier.Deck.OverparkLocked {
		return 0
	}
	used := deckUsed(state, carrier.ID)
	if carrier.Deck.BaseLength-used < deckReserveFor(state, carrier) {
		return 0
	}
	space := carrier.Deck.Length - used
	parking := deckParkingLimit(state, carrier) - used
	return max(0, min(space, parking))
}

func RefreshDeckLengths(state *State) {
	for _, unit := range state.Units {
		if unit.Deck == nil {
			continue
		}
		unit.Deck.Length = deckLengthFor(*state, unit)
	}
}

func SetFleetHeading(state *State, fleetID, heading string) []EngineEvent {
	if FleetWithdrawing(*state, fleetID) {
		return nil
	}
	heading = strings.ToUpper(strings.TrimSpace(heading))
	if _, ok := windHeadingAngle(heading); !ok {
		return nil
	}
	if state.HeadingChanged == nil {
		state.HeadingChanged = map[string]bool{}
	}
	if state.HeadingChanged[fleetID] {
		return nil
	}
	for _, id := range sortedUnitIDs(state.Units) {
		unit := state.Units[id]
		if unit != nil && FleetKey(unit) == fleetID && unit.Moved {
			return nil
		}
	}
	state.HeadingChanged[fleetID] = true
	names := []string{}
	for _, id := range sortedUnitIDs(state.Units) {
		unit := state.Units[id]
		if FleetKey(unit) != fleetID {
			continue
		}
		unit.Heading = heading
		unit.TailwindStopTurns = 0
		names = append(names, unit.Name)
	}
	if len(names) == 0 {
		return nil
	}
	RefreshDeckLengths(state)
	updateOverparkLocks(state)
	faction := ""
	fleetCoord := ""
	for _, id := range sortedUnitIDs(state.Units) {
		if FleetKey(state.Units[id]) == fleetID {
			faction = state.Units[id].Faction
			fleetCoord = state.Units[id].Coord
			break
		}
	}
	direction, hasWind := state.WindDirectionAt(fleetCoord)
	relation := "none"
	if hasWind {
		relation = windRelation(direction, heading)
	}
	hasCarrier := false
	for _, id := range sortedUnitIDs(state.Units) {
		if unit := state.Units[id]; unit != nil && FleetKey(unit) == fleetID && IsCarrier(unit) {
			hasCarrier = true
			break
		}
	}
	note := windRelationName(relation)
	if hasCarrier && hasWind {
		unit := &Unit{Heading: heading, Coord: fleetCoord, Deck: &FlightDeck{BaseLength: 8}}
		note = fmt.Sprintf("%s，等效作业长度%d", note, deckLengthFor(*state, unit))
	}
	windLabel := "无风"
	if hasWind {
		windLabel = direction
	}
	return []EngineEvent{{
		Type: "fleet_heading", Audience: faction,
		Text: fmt.Sprintf("%s调整朝向为%s（本地风向%s，%s）", names[0], heading, windLabel, note),
	}}
}

func windDeckModifier(wind, heading string) int {
	switch windRelation(wind, heading) {
	case "same":
		return -2
	case "para":
		return 1
	case "ortho":
		return 0
	case "meta":
		return -1
	}
	return 0
}

func windRelationName(relation string) string {
	switch relation {
	case "none":
		return "无风"
	case "same":
		return "顺风"
	case "para":
		return "逆风"
	case "ortho":
		return "侧向逆风"
	case "meta":
		return "侧向顺风"
	}
	return relation
}

func validateHeadingOrder(state State, faction string, order Order) error {
	unit, ok := state.Units[order.UnitID]
	if !ok || unit.Faction != faction {
		return fmt.Errorf("单位不存在或不属于当前玩家")
	}
	if FleetWithdrawing(state, FleetKey(unit)) {
		return fmt.Errorf("强制撤离中的舰队不受玩家控制")
	}
	if _, ok := windHeadingAngle(order.Heading); !ok {
		return fmt.Errorf("朝向必须是E、SE、SW、W、NW或NE")
	}
	if state.HeadingChanged[FleetKey(unit)] {
		return fmt.Errorf("该舰队本回合已经调整过朝向")
	}
	if unit.Moved {
		return fmt.Errorf("该舰队本回合已经移动，朝向由移动方向决定，下回合未移动时再调整")
	}
	return nil
}

func PrevailingWind(state State) string {
	if state.WindField != nil {
		return windDirectionName(state.WindField.BaseDeg)
	}
	return strings.ToUpper(strings.TrimSpace(state.Wind))
}

func VisibleWind(state State, faction string) WindView {
	prevailing := PrevailingWind(state)
	view := WindView{Wind: prevailing, Cells: WindCells(state), Fleets: []FleetWind{}}
	fleetIDs := map[string]bool{}
	for _, unit := range state.Units {
		if unit.Faction == faction {
			fleetIDs[FleetKey(unit)] = true
		}
	}
	ordered := make([]string, 0, len(fleetIDs))
	for id := range fleetIDs {
		ordered = append(ordered, id)
	}
	sort.Strings(ordered)
	for _, fleetID := range ordered {
		var leader *Unit
		for _, id := range sortedUnitIDs(state.Units) {
			if FleetKey(state.Units[id]) == fleetID {
				leader = state.Units[id]
				break
			}
		}
		if leader == nil {
			continue
		}
		heading := leader.Heading
		if heading == "" {
			heading = "NE"
		}
		hasCarrier := false
		moved := false
		windPoints := 0
		for _, id := range sortedUnitIDs(state.Units) {
			unit := state.Units[id]
			if FleetKey(unit) != fleetID {
				continue
			}
			if IsCarrier(unit) {
				hasCarrier = true
			}
			if unit.Moved {
				moved = true
			}
			if unit.WindPoints > windPoints {
				windPoints = unit.WindPoints
			}
		}
		direction, hasWind := state.WindDirectionAt(leader.Coord)
		relation := "none"
		deckModifier := 0
		if hasWind {
			relation = windRelation(direction, heading)
			if hasCarrier {
				base := 0
				for _, id := range sortedUnitIDs(state.Units) {
					unit := state.Units[id]
					if unit == nil || FleetKey(unit) != fleetID || !IsCarrier(unit) || unit.Deck == nil {
						continue
					}
					if unit.Deck.BaseLength > base {
						base = unit.Deck.BaseLength
					}
				}
				if base <= 0 {
					base = 8
				}
				underway := windPoints > 0
				if underway {
					switch relation {
					case "para":
						deckModifier = 1
					case "meta":
						deckModifier = -1
					case "same":
						deckModifier = -2
					}
				} else {
					switch relation {
					case "ortho":
						deckModifier = -1
					case "meta":
						deckModifier = -2
					case "same":
						deckModifier = stoppedTailwindDeckLength(leader) - base
					}
				}
			}
		}
		view.Fleets = append(view.Fleets, FleetWind{
			FleetID: fleetID, Heading: heading, Relation: relation, Direction: direction,
			DeckModifier: deckModifier, HasCarrier: hasCarrier, Changed: state.HeadingChanged[fleetID], Moved: moved,
			WindPoints: windPoints, Underway: windPoints > 0,
		})
	}
	return view
}

type WindView struct {
	Wind   string      `json:"wind"`
	Cells  string      `json:"cells"`
	Fleets []FleetWind `json:"fleets"`
}

type FleetWind struct {
	FleetID      string `json:"fleet_id"`
	Heading      string `json:"heading"`
	Relation     string `json:"relation"`
	Direction    string `json:"direction"`
	HasCarrier   bool   `json:"has_carrier"`
	DeckModifier int    `json:"deck_modifier"`
	Changed      bool   `json:"changed"`
	Moved        bool   `json:"moved"`
	WindPoints   int    `json:"wind_points"`
	Underway     bool   `json:"underway"`
}

func updateOverparkLocks(state *State) {
	for _, unit := range state.Units {
		if unit == nil || unit.Deck == nil || !IsCarrier(unit) {
			continue
		}
		overparked := deckUsed(*state, unit.ID) > unit.Deck.BaseLength
		unit.Deck.OverparkLocked = overparked
		if overparked {
			// 超停算子立即用空闲升降机下降（规则书 13.4）：下回合未降完前锁定起降。
			for _, elevator := range unit.Deck.Elevators {
				if elevator == nil || elevator.Status != "idle" || deckUsed(*state, unit.ID) <= unit.Deck.BaseLength {
					continue
				}
				elevator.Status = "lowering"
				elevator.TaskID = ""
				elevator.AircraftIDs = []string{}
				// 按算子 ID 排序再挑：超停时降哪几架必须确定，否则同一存档两次结算
				// 选中的飞机不同，整局从这里开始分叉。
				for _, id := range sortedAirUnitIDs(*state) {
					aircraft := state.Aircraft[id]
					if aircraft == nil || aircraft.CarrierID != unit.ID || airborne(aircraft) || aircraft.Status == "elevator" {
						continue
					}
					if aircraft.Status != "deck" && aircraft.Status != "ready" && !(aircraft.Status == "service" && aircraft.DeckService) {
						continue
					}
					aircraft.Status = "elevator"
					aircraft.DeckService = false
					aircraft.ServiceTurns = 0
					aircraft.LiftRequested = false
					aircraft.ElevatorID = elevator.ID
					disarmTaskCycle(aircraft)
					clearAirTask(aircraft)
					elevator.AircraftIDs = append(elevator.AircraftIDs, aircraft.ID)
					if len(elevator.AircraftIDs) >= elevator.Capacity || deckUsed(*state, unit.ID) <= unit.Deck.BaseLength {
						break
					}
				}
				if len(elevator.AircraftIDs) == 0 {
					elevator.Status = "idle"
				}
			}
			unit.Deck.OverparkLocked = deckUsed(*state, unit.ID) > unit.Deck.BaseLength
		}
	}
}

func updateOverparkLockAfterLower(state *State, carrier *Unit) {
	if carrier == nil || carrier.Deck == nil {
		return
	}
	carrier.Deck.OverparkLocked = deckUsed(*state, carrier.ID) > carrier.Deck.BaseLength
}

func PlannedWindPreview(state State, orders []Order) State {
	if len(orders) == 0 && !hasAutoNavigation(state) {
		return state
	}
	preview := state
	preview.Units = map[string]*Unit{}
	for id, unit := range state.Units {
		copyUnit := *unit
		if unit.Deck != nil {
			copyDeck := *unit.Deck
			copyUnit.Deck = &copyDeck
		}
		preview.Units[id] = &copyUnit
	}
	for fleetID := range plannedMovingFleets(state, orders) {
		heading := plannedMoveHeading(state, orders, fleetID)
		for _, unit := range preview.Units {
			if unit == nil || FleetKey(unit) != fleetID {
				continue
			}
			if heading != "" {
				unit.Heading = heading
			}
		}
		leader := fleetNavLeader(&preview, fleetID)
		if leader != nil {
			cycle := FleetMoveCycle(preview, leader)
			pos := leader.CyclePos
			if pos < 0 || pos >= len(cycle) {
				pos = 0
			}
			points := cycle[pos] + 1
			for _, unit := range preview.Units {
				if unit != nil && FleetKey(unit) == fleetID {
					unit.WindPoints = points
				}
			}
		}
	}
	RefreshDeckLengths(&preview)
	return preview
}

func hasAutoNavigation(state State) bool {
	for _, unit := range state.Units {
		if unit != nil && unit.Destination != "" {
			return true
		}
	}
	return false
}
