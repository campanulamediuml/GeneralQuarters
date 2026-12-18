package game

import (
	"fmt"
	"testing"
)

// 规则书〈编队〉：每艘航母至少配 1 艘护航舰，每 2 艘运输船至少配 1 艘护航舰。
// 这些用例钉住整编与合并两条入口都走同一套校验。

func compositionFixture(types ...string) (State, Order) {
	state := State{Units: map[string]*Unit{}}
	assignments := map[string]string{}
	for index, unitType := range types {
		id := fmt.Sprintf("u%d", index)
		state.Units[id] = &Unit{ID: id, Faction: "A", Coord: "0303", FleetID: "TF1", Type: unitType}
		assignments[id] = "TF1"
	}
	return state, Order{Type: "REORGANIZE_HEX", Coord: "0303", Assignments: assignments}
}

func TestReorganizationRequiresEscortForCarrier(t *testing.T) {
	state, order := compositionFixture("CV", "CV")
	if err := validateReorganization(state, "A", order); err == nil {
		t.Fatal("两艘航母没有护航舰，整编应当被拒")
	}

	state, order = compositionFixture("CV", "DD")
	if err := validateReorganization(state, "A", order); err != nil {
		t.Fatalf("一艘护航舰配一艘航母应当被接受：%v", err)
	}

	state, order = compositionFixture("CV", "CV", "DD", "DD")
	if err := validateReorganization(state, "A", order); err != nil {
		t.Fatalf("两艘航母配两艘驱逐舰应当被接受：%v", err)
	}
}

func TestReorganizationRequiresEscortForTransports(t *testing.T) {
	state, order := compositionFixture("TRS", "TRS", "TRS", "DD")
	if err := validateReorganization(state, "A", order); err == nil {
		t.Fatal("三艘运输船只配一艘护航舰，整编应当被拒")
	}

	state, order = compositionFixture("TRS", "TRS", "DD")
	if err := validateReorganization(state, "A", order); err != nil {
		t.Fatalf("两艘运输船配一艘护航舰应当被接受：%v", err)
	}

	state, order = compositionFixture("TRS", "TRS", "TRS", "DD", "DD")
	if err := validateReorganization(state, "A", order); err != nil {
		t.Fatalf("三艘运输船配两艘护航舰应当被接受：%v", err)
	}
}

// 护航名额按"航母数 + 运输船数的一半（向上取整）"累加：一艘驱逐舰不能既替航母护航
// 又替运输船护航。
func TestReorganizationEscortQuotaAddsUp(t *testing.T) {
	state, order := compositionFixture("CV", "TRS", "TRS", "DD")
	if err := validateReorganization(state, "A", order); err == nil {
		t.Fatal("一艘航母加两艘运输船只配一艘护航舰，整编应当被拒")
	}

	state, order = compositionFixture("CV", "TRS", "TRS", "DD", "DD")
	if err := validateReorganization(state, "A", order); err != nil {
		t.Fatalf("两个护航名额配齐后应当被接受：%v", err)
	}
}

// 合并是另一条入口：两支各自没有护航的航母队不能靠合并变成合法编队。
func TestMergeFleetRequiresEscorts(t *testing.T) {
	state := State{Units: map[string]*Unit{
		"a-cv": {ID: "a-cv", Faction: "A", Coord: "0303", FleetID: "TF1", Type: "CV"},
		"b-cv": {ID: "b-cv", Faction: "A", Coord: "0303", FleetID: "TF2", Type: "CV"},
	}}
	order := Order{Type: "MERGE_FLEET", UnitID: "a-cv", TargetUnitID: "b-cv"}
	if err := ValidateOrder(state, "A", order); err == nil {
		t.Fatal("两艘航母合并后仍然没有护航舰，应当被拒")
	}

	state.Units["b-dd"] = &Unit{ID: "b-dd", Faction: "A", Coord: "0303", FleetID: "TF2", Type: "DD"}
	if err := ValidateOrder(state, "A", order); err == nil {
		t.Fatal("合并后两艘航母只配一艘护航舰，仍然应当被拒")
	}
	state.Units["b-dd2"] = &Unit{ID: "b-dd2", Faction: "A", Coord: "0303", FleetID: "TF2", Type: "DD"}
	if err := ValidateOrder(state, "A", order); err != nil {
		t.Fatalf("目标舰队带两艘驱逐舰后应当可以合并：%v", err)
	}
}

// 护航舰不设舰种名单：除航母和运输船外，任何舰种（含今后新增的）都算一个护航名额。
func TestAnyNonCarrierNonTransportCountsAsEscort(t *testing.T) {
	for _, unitType := range []string{"BB", "BC", "CA", "CL", "DD", "AO", "SS"} {
		composition := fleetComposition{}
		composition.add("CV")
		composition.add("TRS")
		composition.add("TRS")
		composition.add(unitType)
		composition.add(unitType)
		if err := composition.validate("TF"); err != nil {
			t.Fatalf("%s 应可作为航母和运输船的护航舰：%v", unitType, err)
		}
	}
}

// 拆分是第三条入口：单拆一艘航母、或把航母队里唯一的护航舰抽走都要被拒，
// 带上护航舰一起拆则放行；拆分前就已经不合规的舰队（护航舰被打光）不受此限。
func TestSplitFleetRequiresEscorts(t *testing.T) {
	fixture := func(types ...string) (State, []string) {
		state := State{Units: map[string]*Unit{}}
		ids := []string{}
		for index, unitType := range types {
			id := fmt.Sprintf("s%d", index)
			state.Units[id] = &Unit{ID: id, Faction: "A", Coord: "0303", FleetID: "TF1", FleetName: "TF1", Type: unitType}
			ids = append(ids, id)
		}
		return state, ids
	}
	state, ids := fixture("CV", "CV", "DD", "DD")
	if err := ValidateOrder(state, "A", Order{Type: "SPLIT_FLEET", UnitID: ids[0], SplitIDs: []string{ids[0]}}); err == nil || err.Error() != "拆出的分队有1艘航母，每艘航母至少需要1艘护航舰，现在只有0艘" {
		t.Fatalf("单拆一艘航母应当被拒并说明护航要求，实际 %v", err)
	}
	if err := ValidateOrder(state, "A", Order{Type: "SPLIT_FLEET", UnitID: ids[2], SplitIDs: []string{ids[0], ids[2]}}); err != nil {
		t.Fatalf("航母带着一艘护航舰一起拆应当被接受：%v", err)
	}

	state, ids = fixture("CV", "DD")
	if err := ValidateOrder(state, "A", Order{Type: "SPLIT_FLEET", UnitID: ids[1], SplitIDs: []string{ids[1]}}); err == nil || err.Error() != "拆分后的TF1有1艘航母，每艘航母至少需要1艘护航舰，现在只有0艘" {
		t.Fatalf("把航母队唯一的护航舰抽走应当被拒，实际 %v", err)
	}

	state, ids = fixture("CV", "CV")
	if err := ValidateOrder(state, "A", Order{Type: "SPLIT_FLEET", UnitID: ids[0], SplitIDs: []string{ids[0]}}); err != nil {
		t.Fatalf("拆分前已不合规的舰队允许拆分残部：%v", err)
	}
}

// 各剧本开局的每支舰队都必须自己满足护航要求，否则玩家一动就被校验顶回来。
func TestScenarioFleetsSatisfyEscortRule(t *testing.T) {
	for _, scenarioID := range []string{"_coral_real", "_marianas", "_marianas_historical"} {
		scenario, gameMap, catalog, err := LoadScenario("../../content", scenarioID)
		if err != nil {
			t.Fatalf("%s 加载失败：%v", scenarioID, err)
		}
		state, err := NewState(scenario, gameMap, catalog, 42)
		if err != nil {
			t.Fatalf("%s 建局失败：%v", scenarioID, err)
		}
		compositions := map[string]*fleetComposition{}
		for _, unit := range state.Units {
			key := FleetKey(unit)
			if compositions[key] == nil {
				compositions[key] = &fleetComposition{}
			}
			compositions[key].add(unit.Type)
		}
		carriers, transports := 0, 0
		for fleet, composition := range compositions {
			carriers += composition.carriers
			transports += composition.transports
			if err := composition.validate(fleet); err != nil {
				t.Fatalf("%s 的 %s 不满足护航要求：%v", scenarioID, fleet, err)
			}
		}
		if carriers == 0 || transports == 0 {
			t.Fatalf("%s 的用例应当同时覆盖航母与运输船（航母 %d、运输船 %d）", scenarioID, carriers, transports)
		}
	}
}
