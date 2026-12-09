package game

import (
	"fmt"
	"testing"
)

// 每部可用升降机 4 算子，损坏的整部不计入：这就是"坏一部 -4"的实现口径。
func TestElevatorBudgetDropsFourPerDamagedElevator(t *testing.T) {
	carrier := &Unit{ID: "cv", Type: "CV", Deck: &FlightDeck{Elevators: []*AircraftElevator{
		{ID: "e1", Capacity: 4, Status: "idle"},
		{ID: "e2", Capacity: 4, Status: "idle"},
		{ID: "e3", Capacity: 4, Status: "idle"},
	}}}
	if got := elevatorBudget(carrier); got != 12 {
		t.Fatalf("三部可用升降机应有 12 个算子名额，实际 %d", got)
	}
	carrier.Deck.Elevators[0].Status = "damaged"
	if got := elevatorBudget(carrier); got != 8 {
		t.Fatalf("坏一部应少 4，实际 %d", got)
	}
	carrier.Deck.Elevators[2].Status = "damaged"
	if got := elevatorBudget(carrier); got != 4 {
		t.Fatalf("坏两部应剩 4，实际 %d", got)
	}
	carrier.Deck.Elevators[1].Status = "damaged"
	if got := elevatorBudget(carrier); got != 0 {
		t.Fatalf("全坏应为 0，实际 %d", got)
	}
	if AviationAvailable(carrier) {
		t.Fatal("升降机全坏时不应还能做航空作业")
	}
}

func TestScenarioCarrierElevatorCounts(t *testing.T) {
	scenario, gameMap, catalog, err := LoadScenario("../../content", "_marianas")
	if err != nil {
		t.Fatal(err)
	}
	state, err := NewState(scenario, gameMap, catalog, 42)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]*Unit{}
	for _, unit := range state.Units {
		byName[unit.Name] = unit
		if unit.Type == "CVE" || unit.Card.Class == "独立级" {
			if unit.Card.ElevatorCount != 2 || len(unit.Deck.Elevators) != 2 {
				t.Errorf("%s应为两部升降机，实际配置%d、运行%d", unit.Name, unit.Card.ElevatorCount, len(unit.Deck.Elevators))
			}
		}
	}
	for name, want := range map[string]int{"大凤": 2, "信浓": 2, "云龙": 2, "天城": 2, "葛城": 2, "千岁": 2, "千代田": 2, "龙凤": 2, "瑞凤": 2, "赤城": 3, "加贺": 3, "翔鹤": 3, "瑞鹤": 3} {
		unit := byName[name]
		if unit == nil || unit.Card.ElevatorCount != want || len(unit.Deck.Elevators) != want {
			t.Errorf("%s升降机应为%d，实际%+v", name, want, unit)
		}
	}

	states := []State{sandboxState(t)}
	scenario, gameMap, catalog, err = LoadScenario("../../content", "_symmetric")
	if err != nil {
		t.Fatal(err)
	}
	symmetric, err := NewState(scenario, gameMap, catalog, 42)
	if err != nil {
		t.Fatal(err)
	}
	states = append(states, symmetric)
	for _, current := range states {
		for _, unit := range current.Units {
			if unit.Type == "CVE" && (unit.Card.ElevatorCount != 2 || len(unit.Deck.Elevators) != 2) {
				t.Errorf("%s的通用护航航母%s应有两部升降机", current.ScenarioID, unit.Name)
			}
		}
	}
}

func TestElevatorDamageIsLocalizedToStruckCarrier(t *testing.T) {
	state := sandboxState(t)
	state.Aircraft = map[string]*AirUnit{}
	carrierIDs := []string{"a2-cv-01", "a2-cv-02", "a2-cv-03"}
	for _, carrierID := range carrierIDs {
		carrier := state.Units[carrierID]
		carrier.Deck.Length = 9
		carrier.Deck.BaseLength = 9
		carrier.Deck.Operation = ""
		for index := 0; index < 9; index++ {
			id := fmt.Sprintf("%s-strike-%d", carrierID, index+1)
			state.Aircraft[id] = &AirUnit{AircraftState: AircraftState{ID: id, Faction: "A", Model: "SBD", Kind: "dive_bomber", Status: "service", TaskID: "strike", TaskKind: "attack", TargetCoord: "0202"}, CarrierID: carrierID, ServiceTurns: 1}
		}
	}

	applySevereDamageResult(&state, state.Units[carrierIDs[0]], "elevator_damage")
	EnsureAviation(&state)
	AdvanceAviation(&state)

	struck := state.Units[carrierIDs[0]]
	if struck.Deck.Elevators[0].Status != "damaged" || len(struck.Deck.Elevators[0].AircraftIDs) != 0 {
		t.Fatalf("受袭舰第一台升降机应损坏且不能调度：%+v", struck.Deck.Elevators[0])
	}
	for index := 1; index < 3; index++ {
		if got := len(struck.Deck.Elevators[index].AircraftIDs); got != 4 {
			t.Fatalf("受袭舰剩余升降机%d应提升4个，实际%d", index+1, got)
		}
	}
	for _, carrierID := range carrierIDs[1:] {
		carrier := state.Units[carrierID]
		if EnsureDamage(carrier).ElevatorDamage != 0 {
			t.Fatalf("%s不应继承受袭舰损伤", carrierID)
		}
		for index, want := range []int{4, 4, 1} {
			if got := len(carrier.Deck.Elevators[index].AircraftIDs); got != want {
				t.Fatalf("%s升降机%d应提升%d个，实际%d", carrierID, index+1, want, got)
			}
		}
	}
}
