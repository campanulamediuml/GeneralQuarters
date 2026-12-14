package game

import (
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestGunneryWeightsAndModifiers(t *testing.T) {
	if targetWeight("BB", "CV") != 9 || targetWeight("DD", "CL") != 7 || targetWeight("CA", "BB") != 3 {
		t.Fatal("交战目标权重表错误")
	}
	attacker := &Unit{ID: "a", FleetID: "a", Type: "BB", Faction: "A", Coord: "0101", Card: ShipCard{SurfaceRadar: true}}
	target := &Unit{ID: "b", FleetID: "b", Type: "CA", Faction: "B", Coord: "0101"}
	EnsureDamage(target).Fire = "burning"
	state := State{Map: MapDefinition{Cells: []MapCell{{Coord: "0101", Weather: "rain"}}}, Units: map[string]*Unit{"a": attacker, "b": target}, Aircraft: map[string]*AirUnit{
		"scout": {AircraftState: AircraftState{ID: "scout", Seaplane: true, Status: "recon"}, CarrierID: "a"},
	}}
	// (25 + 10(水机) + 10(燃烧) - 5(降雨)) × 1.5(火控) × 1.5(降雨再乘) = 90。
	if chance := gunneryChance(state, attacker, target, []Unit{*target}); chance != 90 {
		t.Fatalf("雷达、水机、燃烧和天气修正错误：%.1f", chance)
	}
	// 无火控雷达时只按加减修正：25 + 10(水机) + 10(燃烧) - 5(降雨) = 40。
	attacker.Type = "DD"
	attacker.Card.SurfaceRadar = false
	if chance := gunneryChance(state, attacker, target, []Unit{*target}); chance != 40 {
		t.Fatalf("舰种不应引入命中惩罚：%.1f", chance)
	}
}

func TestSurfaceCombatDeterministic(t *testing.T) {
	newState := func() State {
		return State{RNGState: 42, Year: 1942, Doctrines: map[string]string{"A": "us", "B": "japan"}, Map: MapDefinition{Rows: 2, Cols: 2}, Contacts: map[string]map[string]*FleetContact{}, Units: map[string]*Unit{
			"a": {ID: "a", FleetID: "a", Name: "A", Type: "BB", Faction: "A", Coord: "0101", Strength: 6, MaxStrength: 6, Card: ShipCard{Gunnery: 16, DamageControl: 7, SurfaceRadar: true}},
			"b": {ID: "b", FleetID: "b", Name: "B", Type: "CA", Faction: "B", Coord: "0101", Strength: 4, MaxStrength: 4, Card: ShipCard{Gunnery: 7, DamageControl: 6, TorpedoSalvos: 2}},
		}}
	}
	first, second := newState(), newState()
	firstEvents := resolveContacts(&first)
	secondEvents := resolveContacts(&second)
	if !reflect.DeepEqual(firstEvents, secondEvents) || !reflect.DeepEqual(first, second) {
		t.Fatal("相同随机种子的交战结果不一致")
	}
	hasVolley := false
	for _, event := range firstEvents {
		if event.Type == "gunnery_volley" {
			hasVolley = true
		}
	}
	if !hasVolley {
		t.Fatal("交战没有执行火炮独立判定")
	}
}

func TestTorpedoUsesCurrentSpeedClass(t *testing.T) {
	attacker := &Unit{ID: "a", FleetID: "a", Type: "DD", Faction: "B", Coord: "0101"}
	target := &Unit{ID: "b", FleetID: "b", Type: "BB", Faction: "A", Coord: "0101", Card: ShipCard{SpeedClass: "fast", DamageControl: 5}}
	state := State{Doctrines: map[string]string{"A": "us", "B": "japan"}, Units: map[string]*Unit{"a": attacker, "b": target}}
	if got := torpedoChance(state, attacker, target); got != 15 {
		t.Fatalf("未受损的快速目标应为 25-10=15%%，实际 %.0f%%", got)
	}
	EnsureDamage(target).Flooding = []int{1}
	if got := torpedoChance(state, attacker, target); got != 25 {
		t.Fatalf("一层进水后快速应降为普通并取消 -10%%，实际 %.0f%%", got)
	}
	EnsureDamage(target).Flooding = []int{1, 2}
	if got := torpedoChance(state, attacker, target); got != 35 {
		t.Fatalf("两层进水后快速应降为慢速并获得 +10%%，实际 %.0f%%", got)
	}
	EnsureDamage(target).Flooding = nil
	EnsureDamage(target).Tilt = true
	if got := torpedoChance(state, attacker, target); got != 25 {
		t.Fatalf("倾斜同样应使快速降为普通，实际 %.0f%%", got)
	}
}

func TestTorpedoUsesTargetSpeedAndConsumesSalvo(t *testing.T) {
	attacker := &Unit{ID: "a", FleetID: "a", Name: "攻击舰", Type: "DD", Faction: "A", Coord: "0101", Card: ShipCard{TorpedoSalvos: 2}}
	target := &Unit{ID: "b", FleetID: "b", Name: "目标舰", Type: "BB", Faction: "B", Coord: "0101", Strength: 6, MaxStrength: 6, Card: ShipCard{SpeedClass: "slow", DamageControl: 7}}
	state := State{RNGState: 42, Units: map[string]*Unit{"a": attacker, "b": target}, Doctrines: map[string]string{}}
	_, events := torpedoVolley(&state, []Unit{*attacker}, []Unit{*target})
	if attacker.Card.TorpedoSalvos != 1 {
		t.Fatal("鱼雷齐射没有消耗库存")
	}
	if len(events) != 1 || !strings.Contains(events[0].Text, "35.0%") {
		t.Fatalf("鱼雷没有按目标慢速修正命中率：%+v", events)
	}
}

// 鱼雷打光就是打光了：剩 0 点的船不再发射，也不会把库存打成负数。
func TestDryTorpedoTubesCannotFire(t *testing.T) {
	attacker := &Unit{ID: "a", FleetID: "a", Name: "空管驱逐舰", Type: "DD", Faction: "A", Coord: "0101", Card: ShipCard{TorpedoSalvos: 0}}
	broken := &Unit{ID: "b", FleetID: "b", Name: "鱼雷管被毁", Type: "DD", Faction: "A", Coord: "0101", Card: ShipCard{TorpedoSalvos: 3}}
	EnsureDamage(broken).TorpedoDisabled = true
	target := &Unit{ID: "t", FleetID: "t", Name: "目标", Type: "BB", Faction: "B", Coord: "0101", Strength: 6, MaxStrength: 6, Card: ShipCard{SpeedClass: "normal", DamageControl: 7}}
	state := State{RNGState: 42, Units: map[string]*Unit{"a": attacker, "b": broken, "t": target}, Doctrines: map[string]string{}}
	hits, events := torpedoVolley(&state, []Unit{*attacker, *broken}, []Unit{*target})
	if len(hits) != 0 || len(events) != 0 {
		t.Fatalf("没有鱼雷的船不该发射：hits=%d events=%v", len(hits), events)
	}
	if attacker.Card.TorpedoSalvos != 0 || broken.Card.TorpedoSalvos != 3 {
		t.Fatalf("库存不该被扣成负数或改动：%d %d", attacker.Card.TorpedoSalvos, broken.Card.TorpedoSalvos)
	}
}

func TestSinkingCarrierRemovesAircraft(t *testing.T) {
	carrier := &Unit{ID: "cv", FleetID: "cv", Name: "航母", Type: "CV", Faction: "A", Strength: 1, MaxStrength: 5, Card: ShipCard{DamageControl: 6}}
	state := State{RNGState: 42, Units: map[string]*Unit{"cv": carrier}, Aircraft: map[string]*AirUnit{
		"air-1": {AircraftState: AircraftState{ID: "air-1"}, CarrierID: "cv"},
		"air-2": {AircraftState: AircraftState{ID: "air-2"}, CarrierID: "cv"},
	}}
	applyTorpedoHit(&state, Hit{TargetID: "cv", Cause: HitTorpedo})
	if state.Units["cv"] != nil || len(state.Aircraft) != 0 {
		t.Fatal("航母沉没后仍残留舰船或航空算子")
	}
}

func TestDamageRepairsAndOrganizationConfusion(t *testing.T) {
	state := sandboxState(t)
	unit := state.Units["a-bb-01"]
	damage := EnsureDamage(unit)
	damage.Fire = "small"
	damage.DeckDamaged = true
	unit.Card.DamageControl = 10
	damage.Flooding = []int{1}
	unit.Confusion = 2
	order := Order{Type: "REORGANIZE_HEX", Coord: unit.Coord, Assignments: map[string]string{}}
	for _, member := range state.Units {
		if member.Faction == "A" && member.Coord == unit.Coord {
			order.Assignments[member.ID] = FleetKey(member)
		}
	}
	if err := ValidateOrder(state, "A", order); err == nil {
		t.Fatal("混乱舰队被允许整编")
	}
	AdvanceShipConditions(&state)
	AdvanceMovementCooldown(&state)
	// 规则书 6.5：到期进水在下一回合结束时修复，回合初移动阶段仍应保留。
	if len(unit.Damage.Flooding) != 1 {
		t.Fatalf("进水应在回合结束时修复，不应在移动前提前移除：%+v", unit.Damage.Flooding)
	}
	ResolveTurnEndFlooding(&state)
	if unit.Damage.Fire != "" || unit.Damage.DeckDamaged || len(unit.Damage.Flooding) != 0 || unit.Confusion != 1 {
		t.Fatalf("回合状态修复错误：%+v", unit)
	}
}

// 水面战后的混乱必须真正写到舰船上，并且按舰队各自结算：
// 以前取的是舰船副本，战报写着"+1"，战后混乱值却还是 0。
func TestSurfaceBattleAppliesConfusionToEveryFleet(t *testing.T) {
	state := &State{RNGState: 4242, Map: MapDefinition{Rows: 2, Cols: 2},
		Contacts:      map[string]map[string]*FleetContact{},
		Doctrines:     map[string]string{"A": "us", "B": "japan"},
		FleetSessions: map[string]int{},
		Units: map[string]*Unit{
			"a-bb":  {ID: "a-bb", FleetID: "af1", FleetName: "第一战队", Name: "A战列", Type: "BB", Faction: "A", Coord: "0101", Strength: 6, MaxStrength: 6, Card: ShipCard{Gunnery: 16, DamageControl: 7}},
			"a-trs": {ID: "a-trs", FleetID: "af2", FleetName: "运输队", Name: "A运输", Type: "TRS", Faction: "A", Coord: "0101", Strength: 2, MaxStrength: 2, Card: ShipCard{DamageControl: 5}},
			"b-bb":  {ID: "b-bb", FleetID: "bf", FleetName: "第二战队", Name: "B战列", Type: "BB", Faction: "B", Coord: "0101", Strength: 6, MaxStrength: 6, Card: ShipCard{Gunnery: 16, DamageControl: 7}},
		}}
	// 被打沉的船战后已不在 state.Units 里，舰队名要先记下来。
	fleetNames := map[string]string{}
	for _, unit := range state.Units {
		fleetNames[unit.FleetID] = unit.FleetName
	}
	deltas := map[string]int{}
	volleys := 0
	for _, event := range resolveContacts(state) {
		if event.Type == "gunnery_volley" {
			volleys++
		}
		if event.Type != "confusion" {
			continue
		}
		for fleetID, name := range fleetNames {
			rest, ok := strings.CutPrefix(event.Text, name+"交战结束，混乱值变化")
			if ok {
				delta, err := strconv.Atoi(rest)
				if err != nil {
					t.Fatalf("混乱战报解析失败：%q", event.Text)
				}
				deltas[fleetID] = delta
			}
		}
	}
	if volleys == 0 {
		t.Fatal("测试没有打出炮战，覆盖不到混乱结算")
	}
	if len(deltas) != 3 {
		t.Fatalf("同格三支舰队都该各有一条混乱战报，实际 %+v", deltas)
	}
	for id, unit := range state.Units {
		if deltas[unit.FleetID] < 1 {
			t.Fatalf("%s 所在舰队没有拿到交战混乱，战报为 %+d", id, deltas[unit.FleetID])
		}
		if unit.Confusion != deltas[unit.FleetID] {
			t.Fatalf("%s 战后混乱值应为 %+d，实际 %d", id, deltas[unit.FleetID], unit.Confusion)
		}
	}
}
