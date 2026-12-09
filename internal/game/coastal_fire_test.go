package game

import (
	"fmt"
	"strings"
	"testing"
)

// 岸炮是每回合的常备火力，不是"只有挨岸轰才还击":舰队停在机场格上,
// 哪怕这一回合什么都没打（比如刚打完一轮、正在混乱里等冷却），岸炮照样开火。
func TestCoastalFireFiresEveryTurn(t *testing.T) {
	state := sandboxState(t)
	airfield := state.Airfields["af-b-sentry"]
	airfield.Coastal = 40
	state.Units["a-dd-coastal"] = &Unit{
		ID: "a-dd-coastal", FleetID: "TRS-A", FleetName: "运输队", Name: "驱逐舰", Type: "DD",
		Faction: "A", Coord: airfield.Coord, Strength: 200, MaxStrength: 200,
		Card: ShipCard{DamageControl: 20},
	}
	state.RNGState = 11
	for turn := 1; turn <= 3; turn++ {
		events := resolveCoastalFire(&state)
		found := false
		for _, event := range events {
			if event.Type == "coastal_fire" {
				found = true
			}
		}
		if !found {
			t.Fatalf("第 %d 回合岸炮没有开火", turn)
		}
	}
}

// 岸炮只打敌人：自家舰队停在自家机场格上不会被自己的岸炮轰。
func TestCoastalFireSparesOwnShips(t *testing.T) {
	state := sandboxState(t)
	airfield := state.Airfields["af-b-sentry"]
	airfield.Coastal = 40
	state.Units["b-cl-owned"] = &Unit{
		ID: "b-cl-owned", FleetID: "B-OWN", FleetName: "自家编队", Name: "轻巡", Type: "CL",
		Faction: airfield.Faction, Coord: airfield.Coord, Strength: 5, MaxStrength: 5,
		Card: ShipCard{DamageControl: 5},
	}
	state.RNGState = 11
	for _, event := range resolveCoastalFire(&state) {
		if event.Type == "coastal_fire" {
			t.Fatalf("自家舰船不该被自家岸炮轰击：%s", event.Text)
		}
	}
}

// 岸炮打空以后就不再开火。
func TestCoastalFireStopsAtZero(t *testing.T) {
	state := sandboxState(t)
	airfield := state.Airfields["af-b-sentry"]
	airfield.Coastal = 0
	state.Units["a-ca-coastal"] = &Unit{
		ID: "a-ca-coastal", FleetID: "TRS-A", FleetName: "运输队", Name: "重巡", Type: "CA",
		Faction: "A", Coord: airfield.Coord, Strength: 200, MaxStrength: 200,
		Card: ShipCard{DamageControl: 20},
	}
	state.RNGState = 11
	if events := resolveCoastalFire(&state); len(events) != 0 {
		t.Fatalf("岸炮清零后不该再有射击事件：%+v", events)
	}
}

// 同一格里有两支敌方舰队时，岸炮对每一支各打一遍（两条事件），
// 不是把整格的舰船混在一起只开一轮。
func TestCoastalFireHitsEachFleetOnce(t *testing.T) {
	state := sandboxState(t)
	airfield := state.Airfields["af-b-sentry"]
	airfield.Coastal = 40
	state.Units["a-fleet-one"] = &Unit{
		ID: "a-fleet-one", FleetID: "TF-ONE", FleetName: "第一编队", Name: "驱逐舰", Type: "DD",
		Faction: "A", Coord: airfield.Coord, Strength: 200, MaxStrength: 200,
		Card: ShipCard{DamageControl: 20},
	}
	state.Units["a-fleet-two"] = &Unit{
		ID: "a-fleet-two", FleetID: "TF-TWO", FleetName: "第二编队", Name: "驱逐舰", Type: "DD",
		Faction: "A", Coord: airfield.Coord, Strength: 200, MaxStrength: 200,
		Card: ShipCard{DamageControl: 20},
	}
	state.RNGState = 11
	volleys := 0
	for _, event := range resolveCoastalFire(&state) {
		if event.Type == "coastal_fire" {
			volleys++
		}
	}
	if volleys != 2 {
		t.Fatalf("两支舰队应当各打一轮，实际 %d 轮", volleys)
	}
}

func TestCoastalTargetWeights(t *testing.T) {
	if got := coastalTargetWeight("TRS"); got != 20 {
		t.Fatalf("运输船权重应为 20，实际 %d", got)
	}
	for _, unitType := range []string{"BB", "BC", "CA", "CL", "DD", "CV", "CVL", "CVE"} {
		if got := coastalTargetWeight(unitType); got != 5 {
			t.Fatalf("%s 权重应为 5，实际 %d", unitType, got)
		}
	}
}

func TestCoastalTargetSelectionUsesAggregateWeights(t *testing.T) {
	state := &State{RNGState: 19, Units: map[string]*Unit{}}
	members := make([]*Unit, 0, 15)
	for i := 0; i < 10; i++ {
		unit := shellTestShip(fmt.Sprintf("trs-%d", i), "TRS", 4, 5)
		state.Units[unit.ID] = unit
		members = append(members, unit)
	}
	for i := 0; i < 5; i++ {
		unit := shellTestShip(fmt.Sprintf("dd-%d", i), "DD", 2, 5)
		state.Units[unit.ID] = unit
		members = append(members, unit)
	}

	transportHits := 0
	const draws = 20000
	for i := 0; i < draws; i++ {
		target := selectCoastalTarget(state, members)
		if target == nil {
			t.Fatal("有存活舰船时必须能抽中目标")
		}
		if target.Type == "TRS" {
			transportHits++
		}
	}
	share := float64(transportHits) / draws
	want := 200.0 / 225.0
	if share < want-0.02 || share > want+0.02 {
		t.Fatalf("运输船总权重应为 200/225，实际命中占比 %.3f", share)
	}

	for _, unit := range members {
		if unit.Type == "TRS" {
			delete(state.Units, unit.ID)
		}
	}
	for i := 0; i < 100; i++ {
		if target := selectCoastalTarget(state, members); target == nil || target.Type == "TRS" {
			t.Fatalf("运输船沉没后应立即退出目标池：%+v", target)
		}
	}
}

func TestCoastalFireUsesHeavyCruiserDamageRestrictions(t *testing.T) {
	hits := 0
	for seed := uint64(1); seed <= 200; seed++ {
		state := sandboxState(t)
		airfield := state.Airfields["af-b-sentry"]
		airfield.Coastal = 1
		bb := &Unit{ID: "bb", FleetID: "A", FleetName: "战列舰队", Name: "战列舰", Type: "BB", Faction: "A", Coord: airfield.Coord, Strength: 6, MaxStrength: 6}
		state.Units = map[string]*Unit{bb.ID: bb}
		state.RNGState = seed
		events := resolveCoastalFire(&state)
		for _, event := range events {
			if event.Type == "coastal_fire" {
				hits++
			}
			if event.Type == "critical_damage" && (strings.Contains(event.Text, "严重进水") || strings.Contains(event.Text, "弹药爆炸")) {
				t.Fatalf("重巡档次的岸炮不应对战列舰抽出致命条目：%+v", event)
			}
		}
		if state.Units[bb.ID] == nil {
			t.Fatalf("岸炮不得绕过舰种限制击沉满血战列舰（种子 %d）", seed)
		}
	}
	if hits == 0 {
		t.Fatal("测试没有实际抽中岸炮命中，前提不成立")
	}
}
