package game

import "testing"

// 岸基航空兵没有升降机：机场的整备流程是 机库整备 → 滑行到跑道 → 起飞，
// 全程不会出现 elevator / lifting 这类航母阶段，所以同样一批飞机比航母早出动一回合。
func TestAirfieldPrepNeedsNoElevator(t *testing.T) {
	state := coralCombatState(t)
	state.Timeline = nil
	plane := state.GroundAir["af-a-moresby-p40-1"]
	if plane == nil {
		t.Fatal("找不到莫尔兹比 P-40")
	}
	order := Order{Type: "LAUNCH_CAP", AircraftID: plane.ID}
	if err := ValidateOrder(state, "A", order); err != nil {
		t.Fatalf("机场 CAP 命令应合法：%v", err)
	}
	ApplyGroundAirOrder(&state, order)

	phases := []string{}
	phaseOf := func() string {
		for _, task := range GroundAviationView(state, "A").Tasks {
			if task.ID == plane.TaskID {
				return task.Phase
			}
		}
		return ""
	}
	if got := phaseOf(); got != "servicing" {
		t.Fatalf("分配任务后应是机库整备阶段，实际 %q", got)
	}
	for turn := 0; turn < 3; turn++ {
		phases = append(phases, phaseOf())
		AdvanceAirfields(&state)
		AdvanceGroundAir(&state)
		if plane.Status == "elevator" {
			t.Fatalf("岸基算子不该出现在升降机阶段（第 %d 回合）", turn+1)
		}
	}
	// 滑行到跑道是独立的一回合，机库整备不占升降机，所以第 2 回合就该升空。
	if phases[1] != "taxiing" {
		t.Fatalf("第 2 回合应是滑行至跑道，实际 %q", phases[1])
	}
	if !airborne(plane) {
		t.Fatalf("岸基算子应在 2 回合内升空，实际状态 %s 阶段 %q", plane.Status, phaseOf())
	}
	for _, phase := range phases {
		if phase == "lifting" {
			t.Fatalf("机场任务不该出现升降机提升阶段：%v", phases)
		}
	}
}

func TestEnemyBeachSuppliesOnlyStopAirfieldRepair(t *testing.T) {
	airfield := &Airfield{
		ID: "af", Faction: "A", Coord: "0101", Runways: 1, Strength: 5, MaxStrength: 10,
		RunwayOperations: []RunwayOperation{{Direction: runwayDirectionLaunch, Remaining: 0}},
	}
	plane := &AirfieldAirUnit{
		AircraftState: AircraftState{ID: "plane", Faction: "A", Model: "SBD", Status: "service", TaskID: "strike", TaskKind: "attack", Loadout: LoadoutBomb},
		AirfieldID:    airfield.ID,
	}
	state := State{
		Airfields:     map[string]*Airfield{airfield.ID: airfield},
		GroundAir:     map[string]*AirfieldAirUnit{plane.ID: plane},
		ShoreSupplies: map[string]int{"B|0101": 1},
		RNGState:      1,
	}
	advanceAirfieldsPrep(&state)
	if plane.Status != "deck" {
		t.Fatalf("敌方滩头物资不应冻结整备，飞机状态为 %q", plane.Status)
	}
	if airfield.Strength != 5 {
		t.Fatalf("敌方滩头物资应阻止机场修复，耐久变为 %d", airfield.Strength)
	}
	if len(airfield.RunwayOperations) != 1 || airfield.RunwayOperations[0].Remaining != runwaySortiesPerTurn {
		t.Fatalf("敌方滩头物资不应阻止跑道额度刷新：%+v", airfield.RunwayOperations)
	}
}

func TestAirfieldStrikeInterruptsThenResumesGroundTasks(t *testing.T) {
	airfield := &Airfield{ID: "af", Faction: "A", Name: "测试机场", Runways: 3, Strength: 15, MaxStrength: 15}
	planes := map[string]*AirfieldAirUnit{
		"service": {AircraftState: AircraftState{ID: "service", Faction: "A", Model: "SBD", Status: "service", TaskID: "strike", TaskKind: "attack", Loadout: LoadoutBombTank}, AirfieldID: "af"},
		"deck":    {AircraftState: AircraftState{ID: "deck", Faction: "A", Model: "SBD", Status: "deck", TaskID: "strike", TaskKind: "attack", Loadout: LoadoutBombTank}, AirfieldID: "af"},
		"ready":   {AircraftState: AircraftState{ID: "ready", Faction: "A", Model: "SBD", Status: "ready", TaskID: "strike", TaskKind: "attack", Loadout: LoadoutBombTank}, AirfieldID: "af"},
		"damaged": {AircraftState: AircraftState{ID: "damaged", Faction: "A", Model: "SBD", Status: "hangar", Loadout: LoadoutBombTank, Damaged: true}, AirfieldID: "af"},
	}
	state := State{Airfields: map[string]*Airfield{airfield.ID: airfield}, GroundAir: planes}
	for _, id := range []string{"service", "deck", "ready"} {
		if planes[id].Status != id {
			t.Fatalf("测试初始状态错误：%s", id)
		}
	}
	events := interruptAirfieldOperations(&state, airfield)
	if len(events) != 3 {
		t.Fatalf("三个作业中算子都应被打断：%+v", events)
	}
	for _, id := range []string{"service", "deck", "ready"} {
		if planes[id].Status != "hangar" || planes[id].TaskID != "strike" {
			t.Fatalf("空袭后应退回机库但保留任务：%+v", planes[id])
		}
	}
	AdvanceAirfields(&state)
	for _, id := range []string{"service", "deck", "ready"} {
		if planes[id].Status != "deck" || planes[id].TaskID != "strike" {
			t.Fatalf("下一回合应恢复任务并滑行：%+v", planes[id])
		}
	}
	if planes["damaged"].Status != "hangar" || planes["damaged"].TaskID != "" {
		t.Fatalf("无任务的损伤飞机不应自动恢复作业：%+v", planes["damaged"])
	}
}
