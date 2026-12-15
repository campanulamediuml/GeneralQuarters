package game

import (
	"fmt"
	"strings"
	"testing"
)

func surfaceEvasionState(seed uint64, setting EngagementSetting) *State {
	defender := &Unit{
		ID: "a1", FleetID: "af", FleetName: "美军规避队", Name: "美军轻巡", Type: "CL", Faction: "A", Coord: "0202",
		Strength: 99, MaxStrength: 99, Engagement: string(setting),
		Card: ShipCard{Gunnery: 1, DamageControl: 10, MoveCycle: CycleForKnots(25)},
	}
	attacker := &Unit{
		ID: "b1", FleetID: "bf", FleetName: "日军追击队", Name: "日军重巡", Type: "CA", Faction: "B", Coord: "0202", Moved: true,
		Strength: 99, MaxStrength: 99,
		Card: ShipCard{Gunnery: 1, DamageControl: 10, MoveCycle: CycleForKnots(25), TorpedoSalvos: 3},
	}
	escort := &Unit{
		ID: "b2", FleetID: "bf", FleetName: "日军追击队", Name: "日军驱逐", Type: "DD", Faction: "B", Coord: "0202", Moved: true,
		Strength: 99, MaxStrength: 99,
		Card: ShipCard{Gunnery: 1, DamageControl: 10, MoveCycle: CycleForKnots(25), TorpedoSalvos: 3},
	}
	return &State{
		RNGState: seed, Map: MapDefinition{Rows: 4, Cols: 4}, Units: map[string]*Unit{"a1": defender, "b1": attacker, "b2": escort},
		Contacts: map[string]map[string]*FleetContact{}, Doctrines: map[string]string{"A": "us", "B": "japan"},
		WithdrawDirections: map[string]string{"A": "W", "B": "E"}, Year: 1944,
	}
}

func findSurfaceEvasionEvent(t *testing.T, setting EngagementSetting, eventType string, withTorpedo bool) (*State, []EngineEvent) {
	t.Helper()
	for seed := uint64(1); seed <= 1000; seed++ {
		state := surfaceEvasionState(seed, setting)
		events := resolveContacts(state)
		if hasEvent(events, eventType) && (!withTorpedo || hasEvent(events, "torpedo_volley")) {
			return state, events
		}
	}
	t.Fatalf("1000 个种子里没有出现 %s（鱼雷=%v）", eventType, withTorpedo)
	return nil, nil
}

func TestSurfaceEvasionOnlyAppliesToStationaryConditionalFleets(t *testing.T) {
	t.Run("逢敌必战不规避", func(t *testing.T) {
		state := surfaceEvasionState(1, EngageAggressive)
		events := resolveContacts(state)
		if hasEvent(events, "surface_evasion_roll") {
			t.Fatal("逢敌必战舰队不应进行规避判定")
		}
	})

	t.Run("优势交战满足兵力条件不规避", func(t *testing.T) {
		state := surfaceEvasionState(1, EngageAdvantage)
		delete(state.Units, "b2")
		state.Units["a2"] = &Unit{ID: "a2", FleetID: "af", FleetName: "美军规避队", Name: "美军轻巡二", Type: "CL", Faction: "A", Coord: "0202", Strength: 99, MaxStrength: 99, Engagement: string(EngageAdvantage), Card: ShipCard{Gunnery: 1, DamageControl: 10, MoveCycle: CycleForKnots(25)}}
		events := resolveContacts(state)
		if hasEvent(events, "surface_evasion_roll") {
			t.Fatal("己方舰船数多于敌方时不应触发优势交战规避")
		}
	})

	t.Run("消极避战不因兵力较多而放弃规避", func(t *testing.T) {
		state := surfaceEvasionState(1, EngageAvoid)
		delete(state.Units, "b2")
		state.Units["a2"] = &Unit{ID: "a2", FleetID: "af", FleetName: "美军规避队", Name: "美军轻巡二", Type: "CL", Faction: "A", Coord: "0202", Strength: 99, MaxStrength: 99, Engagement: string(EngageAvoid), Card: ShipCard{Gunnery: 1, DamageControl: 10, MoveCycle: CycleForKnots(25)}}
		events := resolveContacts(state)
		if !hasEvent(events, "surface_evasion_roll") {
			t.Fatal("消极避战舰队被主动接敌时应进行规避判定")
		}
	})

	t.Run("已经交战或没有新来者不规避", func(t *testing.T) {
		ongoing := surfaceEvasionState(1, EngageAvoid)
		ongoing.SurfaceBattles = map[string]bool{"0202": true}
		if events := resolveContacts(ongoing); hasEvent(events, "surface_evasion_roll") {
			t.Fatal("持续炮战中的舰队不应再次规避")
		}
		noIncoming := surfaceEvasionState(1, EngageAvoid)
		for _, unit := range noIncoming.Units {
			unit.Moved = false
		}
		if events := resolveContacts(noIncoming); hasEvent(events, "surface_evasion_roll") {
			t.Fatal("没有敌方舰队主动进入时不应进行规避判定")
		}
	})
}

func TestSurfaceEvasionSpeedModifier(t *testing.T) {
	for _, test := range []struct {
		knots int
		want  string
	}{{27, "航速修正+2"}, {23, "航速修正-2"}} {
		state := surfaceEvasionState(1, EngageAvoid)
		state.Units["a1"].Card.MoveCycle = CycleForKnots(test.knots)
		events := resolveContacts(state)
		rolls := eventsOfType(events, "surface_evasion_roll")
		if len(rolls) != 1 || !strings.Contains(rolls[0].Text, test.want) {
			t.Fatalf("%d 节对 25 节的规避修正应为 %s，实际 %+v", test.knots, test.want, rolls)
		}
	}
}

func TestSurfaceEvasionEscapeMovesFleetAndAppliesCooldown(t *testing.T) {
	state, events := findSurfaceEvasionEvent(t, EngageAdvantage, "surface_escape", false)
	defender := state.Units["a1"]
	if defender.Coord == "0202" || Distance(defender.Coord, "0202") != 1 {
		t.Fatalf("逃离后应位于相邻 hex，实际 %s", defender.Coord)
	}
	if defender.Coord != "0201" {
		t.Fatalf("有剧本撤离方向时应优先向西逃离，实际 %s", defender.Coord)
	}
	if !defender.Moved || defender.MoveCooldown <= 0 || defender.WindPoints != defender.MoveCooldown {
		t.Fatalf("逃离应触发移动与移动冷却：%+v", defender)
	}
	if hasEvent(events, "gunnery_volley") || state.SurfaceBattles["0202"] {
		t.Fatal("唯一防守舰队逃离后，本回合不应再结算原 hex 炮战")
	}
}

func TestSurfaceEvasionLongRangeHalvesFireAndClosesNextTurn(t *testing.T) {
	state, events := findSurfaceEvasionEvent(t, EngageAdvantage, "surface_long_range", true)
	if state.Units["a1"].Coord != "0202" || state.Units["b1"].Coord != "0202" {
		t.Fatal("远距离交战双方仍留在原 hex")
	}
	for _, event := range eventsOfType(events, "gunnery_volley") {
		if !strings.Contains(event.Text, "远距离") || !strings.Contains(event.Text, "命中率12.5%") {
			t.Fatalf("远距离炮击应将基础 25%% 减半为 12.5%%：%s", event.Text)
		}
	}
	// 远距离交战里的突袭鱼雷是日军事发的：氧气鱼雷射程够远，不吃 ×0.5。
	for _, event := range eventsOfType(events, "torpedo_volley") {
		if !strings.Contains(event.Text, "命中率25.0%") {
			t.Fatalf("日军远距离突袭鱼雷不应被减半：%s", event.Text)
		}
	}

	AdvanceMovementCooldown(state)
	for _, unit := range state.Units {
		unit.Confusion = 0
	}
	nextEvents := resolveContacts(state)
	if hasEvent(nextEvents, "surface_evasion_roll") || hasEvent(nextEvents, "surface_long_range") {
		t.Fatal("远距离交战后下一回合应直接进入近战，不再规避")
	}
	volleys := eventsOfType(nextEvents, "gunnery_volley")
	if len(volleys) == 0 {
		t.Fatal("下一回合应继续近距离炮战")
	}
	for _, event := range volleys {
		if !strings.Contains(event.Text, "命中率25.0%") || strings.Contains(event.Text, "远距离") {
			t.Fatalf("下一回合炮击应恢复近距离 25%%：%s", event.Text)
		}
	}
}

func TestSurfaceEvasionWithoutEscapeRouteBecomesLongRange(t *testing.T) {
	for seed := uint64(1); seed <= 100; seed++ {
		state := surfaceEvasionState(seed, EngageAvoid)
		state.Map = MapDefinition{Rows: 1, Cols: 1}
		for _, unit := range state.Units {
			unit.Coord = "0101"
		}
		events := resolveContacts(state)
		if !hasEvent(events, "surface_long_range") {
			continue
		}
		if hasEvent(events, "surface_escape") || state.Units["a1"].Coord != "0101" {
			t.Fatal("没有可通行邻格时不应凭空逃离")
		}
		return
	}
	t.Fatal("100 个种子里没有覆盖到远距离规避结果")
}

// 远距离交战的鱼雷 ×0.5 只压美军：日军氧气鱼雷在远距离照样是 25%，近距离双方都不减。
func TestLongRangeTorpedoPenaltyOnlyAppliesToUS(t *testing.T) {
	for _, test := range []struct {
		faction, enemy string
		longRangeWant  float64
	}{{"B", "A", 25}, {"A", "B", 12.5}} {
		state := surfaceEvasionState(1, EngageAggressive)
		state.Year = 1944
		weapon := &Unit{ID: "w", Faction: test.faction, Type: "CA", Coord: "0202", Strength: 9, MaxStrength: 9,
			Card: ShipCard{DamageControl: 10, MoveCycle: CycleForKnots(25), TorpedoSalvos: 2}}
		target := &Unit{ID: "t", Faction: test.enemy, Type: "CA", Coord: "0202", Strength: 9, MaxStrength: 9,
			Card: ShipCard{DamageControl: 10, MoveCycle: CycleForKnots(25)}}
		state.Units = map[string]*Unit{"w": weapon, "t": target}
		for _, longRange := range []bool{true, false} {
			_, events := torpedoVolleyAtRange(state, []Unit{*weapon}, []Unit{*target}, longRange)
			volleys := eventsOfType(events, "torpedo_volley")
			if len(volleys) != 1 {
				t.Fatalf("应有一次鱼雷齐射：%+v", events)
			}
			want := test.longRangeWant
			if !longRange {
				want = 25
			}
			if expected := fmt.Sprintf("命中率%.1f%%", want); !strings.Contains(volleys[0].Text, expected) {
				t.Fatalf("%s 方鱼雷 longRange=%v 应为 %s：%s", test.faction, longRange, expected, volleys[0].Text)
			}
		}
	}
}
