package game

import (
	"math"
	"strings"
	"testing"
)

// 接战阵位规则：
// 每支舰队每轮都对选定的炮战对象判定阵位，与是否移动无关；
// 选定对象每比己方快 1 节，己方就有 10% 概率在本轮阵位被压住（最高 100%，即慢 10 节及以上必被压），
// 压住时本轮只有一半火炮能开火。含航母或运输船的舰队压不住别人的阵位，但自己慢时照样会被压。
//
// 测试用的周期换算：{3} = 25 节，{3,3,3,4} = 23 节（差 2 节 → 20%），
// {3,4} = 21 节（差 4 节 → 40%），{4} = 18 节（差 7 节 → 70%），{6} = 12 节（差 13 节 → 100%）。

func positionState(attackerCycle, defenderCycle []int, attackerMoved, defenderMoved bool, defenderTypes []string) *State {
	units := map[string]*Unit{}
	for i, typ := range defenderTypes {
		id := "d" + string(rune('a'+i))
		units[id] = &Unit{ID: id, FleetID: "df", Name: "守方" + typ, Type: typ, Faction: "B",
			Coord: "0101", Strength: 6, MaxStrength: 6, Moved: defenderMoved,
			Card: ShipCard{Gunnery: 16, DamageControl: 7, SpeedClass: "normal", MoveCycle: defenderCycle}}
	}
	units["a1"] = &Unit{ID: "a1", FleetID: "af", Name: "突击舰", Type: "BB", Faction: "A",
		Coord: "0101", Strength: 6, MaxStrength: 6, Moved: attackerMoved,
		Card: ShipCard{Gunnery: 16, DamageControl: 7, SpeedClass: "normal", MoveCycle: attackerCycle}}
	return &State{
		RNGState:      4242,
		Map:           MapDefinition{Rows: 2, Cols: 2},
		Contacts:      map[string]map[string]*FleetContact{},
		Doctrines:     map[string]string{"A": "us", "B": "japan"},
		FleetSessions: map[string]int{},
		Units:         units,
	}
}

func factionsOf(state *State) map[string][]Unit {
	factions := map[string][]Unit{}
	for _, unit := range state.Units {
		factions[unit.Faction] = append(factions[unit.Faction], *unit)
	}
	return factions
}

func positionEvents(t *testing.T, state *State) []EngineEvent {
	t.Helper()
	return resolveContacts(state)
}

func hasPositionFor(events []EngineEvent, fleetName string) bool {
	for _, event := range events {
		if event.Type == "position_seized" && strings.Contains(event.Text, fleetName+"（") {
			return true
		}
	}
	return false
}

// pressedFleets 取出被压住阵位的舰队名（战报里冒号和第一个括号之间的那段）。
func pressedFleets(events []EngineEvent) []string {
	names := []string{}
	for _, event := range events {
		if event.Type != "position_seized" {
			continue
		}
		rest := event.Text[strings.Index(event.Text, "：")+len("："):]
		names = append(names, rest[:strings.Index(rest, "（")])
	}
	return names
}

func halfVolleysBy(events []EngineEvent, shipName string) int {
	count := 0
	for _, event := range events {
		if event.Type == "gunnery_volley" && strings.HasPrefix(event.Text, shipName) && strings.Contains(event.Text, "半数火炮") {
			count++
		}
	}
	return count
}

func fullVolleysBy(events []EngineEvent, shipName string) int {
	count := 0
	for _, event := range events {
		if event.Type == "gunnery_volley" && strings.HasPrefix(event.Text, shipName) && !strings.Contains(event.Text, "半数火炮") {
			count++
		}
	}
	return count
}

func TestPositionSeizeChanceFormula(t *testing.T) {
	cases := []struct {
		name     string
		attacker int
		target   int
		line     bool
		want     float64
	}{
		{"faster attacker", 30, 26, true, 0},
		{"equal speed", 28, 28, true, 0},
		{"1 knot slower", 27, 28, true, 10},
		{"4 knots slower", 26, 30, true, 40},
		{"7 knots slower", 25, 32, true, 70},
		{"10 knots slower caps at 100%", 20, 30, true, 100},
		{"15 knots slower caps at 100%", 15, 30, true, 100},
		{"non-line target cannot seize", 15, 30, false, 0},
	}
	for _, tc := range cases {
		got := positionSeizeChance(tc.attacker, tc.target, tc.line)
		if math.Abs(got-tc.want) > 1e-9 {
			t.Fatalf("%s: got %.4f, want %.4f", tc.name, got, tc.want)
		}
	}
}

// 阵位和谁开进来无关：慢 10 节以上的守方必被压，快舰队自己不会被压。
func TestFastMoverIsNotPressedByStationaryFleet(t *testing.T) {
	state := positionState([]int{3}, []int{6}, true, false, []string{"BB", "CA"})
	events := positionEvents(t, state)
	if got := pressedFleets(events); len(got) != 1 || got[0] != "守方BB" {
		t.Fatalf("没动的慢舰队该被开进来的快舰队压住，快舰队自己不会：%v", got)
	}
	if halfVolleysBy(events, "守方BB")+halfVolleysBy(events, "守方CA") != 2 || fullVolleysBy(events, "突击舰") != 1 {
		t.Fatalf("只有慢舰队半数火炮：%v", events)
	}
}

// 双方都没动也判阵位：慢的一方照样按航速差被压，停船不再带来任何好处。
func TestStationaryFleetNoLongerSeizesPosition(t *testing.T) {
	state := positionState([]int{3}, []int{6}, false, false, []string{"BB", "CA"})
	state.FleetSessions["df"] = 3
	state.Contacts["B"] = map[string]*FleetContact{"af": {FleetID: "af", Faction: "A", Level: 2, Coord: "0101"}}
	events := positionEvents(t, state)
	if got := pressedFleets(events); len(got) != 1 || got[0] != "守方BB" {
		t.Fatalf("没人机动时慢舰队还是该被压住：%v", got)
	}
}

// 慢船一头撞进更快的舰队（慢 10 节以上）：自己必吃压制，只有一半火炮。
func TestSlowChargeGetsCrossed(t *testing.T) {
	state := positionState([]int{6}, []int{3}, true, false, []string{"BB", "CA"})
	events := positionEvents(t, state)
	if got := pressedFleets(events); len(got) != 1 || got[0] != "突击舰" {
		t.Fatalf("12 节撞进 25 节应该只有突击舰被压住：%v", got)
	}
	if halfVolleysBy(events, "突击舰") != 1 || fullVolleysBy(events, "突击舰") != 0 {
		t.Fatalf("被压住的突击舰该只有一次半数火炮齐射：%v", events)
	}
	if halfVolleysBy(events, "守方BB")+halfVolleysBy(events, "守方CA") != 0 {
		t.Fatal("快的守方不该被压住")
	}
}

// 双方同速：无论摇多少次都不触发阵位压制。
func TestEqualSpeedNeverSeizesPosition(t *testing.T) {
	for seed := uint64(1); seed <= 100; seed++ {
		state := positionState([]int{3}, []int{3}, true, true, []string{"BB", "CA"})
		state.RNGState = seed * 97
		if events := positionEvents(t, state); hasEvent(events, "position_seized") {
			t.Fatalf("同速（25 节对 25 节）不该触发阵位压制，seed=%d：%v", seed, events)
		}
	}
}

// 航速差在 1–9 节之间按 10%/节概率判定：既有压制也有未压制，频率接近理论值，且快的一方永远不被压。
func TestPositionProbabilityScalesLinearlyWithSpeedGap(t *testing.T) {
	cases := []struct {
		name      string
		slowCycle []int
		wantRate  float64
		minRate   float64
		maxRate   float64
	}{
		{"2 knots gap (~20%)", []int{3, 3, 3, 4}, 0.20, 0.14, 0.26},
		{"4 knots gap (~40%)", []int{3, 4}, 0.40, 0.33, 0.47},
		{"7 knots gap (~70%)", []int{4}, 0.70, 0.63, 0.77},
	}
	const trials = 1000
	for _, tc := range cases {
		pressed := 0
		for i := 0; i < trials; i++ {
			state := positionState([]int{3}, tc.slowCycle, true, true, []string{"BB", "CA"})
			state.RNGState = uint64(i+1)*1315423911 + 17
			events := positionEvents(t, state)
			names := pressedFleets(events)
			for _, name := range names {
				if name == "突击舰" {
					t.Fatalf("%s: 更快的舰队不该被压住（trial=%d）", tc.name, i)
				}
				if name == "守方BB" {
					pressed++
				}
			}
		}
		rate := float64(pressed) / float64(trials)
		if pressed == 0 || pressed == trials {
			t.Fatalf("%s: 期望既有压制也有未压制，实际 %d/%d", tc.name, pressed, trials)
		}
		if rate < tc.minRate || rate > tc.maxRate {
			t.Fatalf("%s: 压制率 %.3f 超出预期区间 [%.2f, %.2f]（理论 %.2f）", tc.name, rate, tc.minRate, tc.maxRate, tc.wantRate)
		}
	}
}

// appendShip 往某个阵营里再加一艘船，共用指定周期。
func appendShip(state *State, faction, fleetID, typ string, cycle []int) *Unit {
	id := faction + "-" + fleetID + "-" + typ
	unit := &Unit{ID: id, FleetID: fleetID, Name: id, Type: typ, Faction: faction,
		Coord: "0101", Strength: 6, MaxStrength: 6, Moved: true,
		Card: ShipCard{Gunnery: 16, DamageControl: 7, SpeedClass: "normal", MoveCycle: cycle}}
	state.Units[id] = unit
	return unit
}

// 炮战对象里有航母或运输船：摆不出战列，压不住别人的阵位；
// 但带着航母的慢舰队自己开进来，照样被压。
func TestNoLineFormationCannotPressButCanBePressed(t *testing.T) {
	for _, typ := range []string{"CV", "CVL", "CVE", "TRS"} {
		// 慢的突击舰撞进带航母/运输船的舰队：对方压不住它（哪怕快 13 节）。
		blocked := positionState([]int{6}, []int{3}, true, false, []string{"BB"})
		appendShip(blocked, "B", "df", typ, []int{3})
		if events := positionEvents(t, blocked); hasEvent(events, "position_seized") {
			t.Fatalf("编队里有 %s 的一方不该压住别人的阵位：%v", typ, events)
		}
		// 带航母/运输船的慢舰队开进来（慢 13 节）：自己必被压。
		pressed := positionState([]int{6}, []int{3}, true, false, []string{"BB", "CA"})
		appendShip(pressed, "A", "af", typ, []int{6})
		if len(eventsOfType(positionEvents(t, pressed), "position_seized")) != 1 {
			t.Fatalf("带 %s 的慢舰队该被快 13 节的战列舰队压住阵位", typ)
		}
	}
}

// 同格的慢舰队只连累自己：25 节的战列舰队不会因为旁边有一支 12 节的运输队被压住。
func TestSlowAllyDoesNotDragDownFastFleet(t *testing.T) {
	state := positionState([]int{3}, []int{3}, true, true, []string{"BB"})
	fast := appendShip(state, "A", "af", "CA", []int{3})
	slow := appendShip(state, "A", "af2", "TRS", []int{6})
	slow.Card.Gunnery = 0
	events := positionEvents(t, state)
	if got := pressedFleets(events); len(got) != 1 || got[0] != slow.Name {
		t.Fatalf("只有 12 节的运输队该被压住，25 节的战列舰编队不该被同格慢舰队拖成慢速：%v", got)
	}
	if fullVolleysBy(events, "突击舰") != 1 || fullVolleysBy(events, fast.Name) != 1 {
		t.Fatal("战列舰编队应该照常满火力开炮")
	}
}

// 被压住的舰队本轮每艘船只开一半火炮：16 点炮击值打成 8 次判定。
// 阵位按舰队判：守方两艘船同属一支舰队，所以只有一条阵位战报。
func TestPositionHalvesCrossedFirstVolley(t *testing.T) {
	state := positionState([]int{3}, []int{6}, true, true, []string{"BB", "CA"})
	events := positionEvents(t, state)
	if got := pressedFleets(events); len(got) != 1 || got[0] != "守方BB" {
		t.Fatalf("守方整支舰队被压住，该只有一条阵位战报：%v", got)
	}
	halfVolleys := 0
	for _, event := range events {
		if event.Type == "gunnery_volley" && strings.Contains(event.Text, "半数火炮") {
			halfVolleys++
			if !strings.Contains(event.Text, "8次判定") {
				t.Fatalf("半数火炮应按 16/2=8 次判定：%s", event.Text)
			}
		}
	}
	if halfVolleys != 2 {
		t.Fatalf("被压制方两艘船该有两次半数火炮齐射，实际 %d 次", halfVolleys)
	}
}

// 炮击值 1 的船在阵位被压住那一轮打不出来（1/2 向下取整为 0）。
func TestHalfGunsSkipsSingleGunShips(t *testing.T) {
	state := &State{RNGState: 7, Map: MapDefinition{}, Doctrines: map[string]string{}}
	attacker := &Unit{ID: "a", FleetID: "af", Name: "轻护卫", Type: "DD", Faction: "A", Coord: "0101",
		Strength: 3, MaxStrength: 3, Card: ShipCard{Gunnery: 1, SpeedClass: "normal"}}
	target := &Unit{ID: "b", FleetID: "bf", Name: "目标", Type: "BB", Faction: "B", Coord: "0101",
		Strength: 6, MaxStrength: 6, Card: ShipCard{SpeedClass: "normal", DamageControl: 7}}
	state.Units = map[string]*Unit{"a": attacker, "b": target}
	if hits, events := gunneryVolley(state, []Unit{*attacker}, []Unit{*target}, true); len(hits) != 0 || len(events) != 0 {
		t.Fatalf("炮击值 1 的船在压制轮不该开火：hits=%d events=%v", len(hits), events)
	}
	// 满火力时正常开火；命中后的损伤事件紧随齐射，不影响齐射次数。
	_, events := gunneryVolley(state, []Unit{*attacker}, []Unit{*target}, false)
	volleys := 0
	for _, event := range events {
		if event.Type == "gunnery_volley" {
			volleys++
		}
	}
	if volleys != 1 {
		t.Fatalf("满火力时应该有1次齐射事件：%v", events)
	}
}
