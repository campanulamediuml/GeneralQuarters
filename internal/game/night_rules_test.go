package game

import (
	"strings"
	"testing"
)

// 规则：19:40 回收截止之后到次日 04:00，任何"安排航空任务"的命令都要报错。
func TestNightRejectsAirOrders(t *testing.T) {
	state := State{
		Night:       true,
		TurnsPerDay: 72,
		// 珊瑚海时间线；Turn 1 = 00:00，整备窗口没开 = 夜间。
		Timeline: &Timeline{TurnMinutes: 20, ServiceStart: "04:00", LaunchStart: "05:20", RecoverBy: "19:40"},
		Aircraft: map[string]*AirUnit{
			"a1": {AircraftState: AircraftState{ID: "a1", Faction: "A", Kind: "fighter", Status: "hangar"}, CarrierID: "cv"},
		},
		Units: map[string]*Unit{"cv": {ID: "cv", Faction: "A", Type: "CV", Coord: "1010", Card: ShipCard{AirRadar: true}}},
	}
	for _, orderType := range []string{"LAUNCH_CAP", "LAUNCH_RECON", "LAUNCH_STRIKE", "RETASK_AIR"} {
		err := ValidateAirOrder(state, "A", Order{Type: orderType, AircraftIDs: []string{"a1"}})
		if err == nil || !strings.Contains(err.Error(), "夜间无法执行航空任务") {
			t.Fatalf("%s 夜间应该被拒绝并提示夜间无法执行航空任务，实际 %v", orderType, err)
		}
	}
	// 白天（整备窗口已开）同一个命令不再是"夜间"错误，可能因为别的校验失败，但文案不同。
	state.Night = false
	state.Turn = 30 // 09:40，整备窗口内
	err := ValidateAirOrder(state, "A", Order{Type: "LAUNCH_TRANSFER", AircraftIDs: []string{"a1"}})
	if err != nil && strings.Contains(err.Error(), "夜间无法执行航空任务") {
		t.Fatalf("白天不该报夜间错误：%v", err)
	}
}

// 夜间取消的循环不能在次日整备窗口重新挂弹或恢复 CAP。
func TestNightCancelledCyclesStayIdleAfterDawn(t *testing.T) {
	state := sandboxState(t)
	state.Timeline = &Timeline{TurnMinutes: 20, ServiceStart: "04:00", LaunchStart: "05:20", RecoverBy: "19:40"}
	state.TurnsPerDay = 72
	state.DayHours = 0
	carrier := state.Units["b-cv-01"]
	cap := state.Aircraft["b-cv-01-fighter-x1"]
	cap.Status = "cap"
	cap.TaskID = "cap-night"
	cap.TaskKind = "cap"
	cap.Returning = true
	cap.OnCycle = true
	cap.CycleKind = "cap"
	cap.CycleTaskID = cap.TaskID
	cap.CycleOptOut = false
	cap.Coord = carrier.Coord

	recon := state.Aircraft["b-cv-01-dive_bomber-x1"]
	recon.Status = "recovery"
	recon.Returning = false
	recon.TaskID = "recon-night"
	recon.TaskKind = "recon"
	recon.OnCycle = true
	recon.CycleKind = "recon"
	recon.CycleTaskID = recon.TaskID
	recon.CycleHeading = "W"
	recon.CycleSector = 60
	recon.CycleLoadout = LoadoutBombTank
	recon.CycleOptOut = false
	applyLoadoutChoice(recon, LoadoutNone)

	parkAircraftForNight(&state)
	landOnCarrier(&state, cap, carrier)
	cap.Status = "hangar"
	recon.Status = "hangar"
	state.Turn = 13 // 次日 04:00，整备窗口已经打开。
	if !state.ServiceWindowOpen() {
		t.Fatal("测试应处于次日整备窗口")
	}
	for _, aircraft := range []*AirUnit{cap, recon} {
		before := aircraft.Loadout
		if events := restartCycledTask(&state, aircraft); len(events) != 0 {
			t.Fatalf("%s 在次日重启了昨夜取消的循环：%+v", aircraft.ID, events)
		}
		if aircraft.Status != "hangar" || aircraft.OnCycle || aircraft.Loadout != before {
			t.Fatalf("%s 次日应无任务、无自动挂载地留在机库：%+v", aircraft.ID, aircraft)
		}
	}
}

// 普通机场入夜也取消循环；水上飞机基地的例外由夜间水机测试覆盖。
func TestNightParkingClearsGroundCycle(t *testing.T) {
	state := coralCombatState(t)
	ids := groundTaskCandidates(&state, "af-a-moresby", 1)
	if len(ids) == 0 {
		t.Fatal("缺少普通机场测试算子")
	}
	aircraft := state.GroundAir[ids[0]]
	aircraft.Status = "hangar"
	aircraft.TaskID = "ground-recon-night"
	aircraft.TaskKind = "recon"
	aircraft.TaskLane = 1
	aircraft.OnCycle = true
	aircraft.CycleKind = "recon"
	aircraft.CycleTaskID = aircraft.TaskID
	aircraft.CycleHeading = "E"
	aircraft.CycleSector = 60
	aircraft.CycleOptOut = false

	parkAircraftForNight(&state)
	if aircraft.TaskID != "" || aircraft.TaskLane != 0 || aircraft.OnCycle || aircraft.CycleKind != "" || !aircraft.CycleOptOut {
		t.Fatalf("普通机场入夜应取消任务和循环：%+v", aircraft)
	}
	state.Turn = 30
	if events := restartCycledGroundTask(&state, aircraft); len(events) != 0 || aircraft.Status != "hangar" {
		t.Fatalf("普通机场次日不应恢复昨夜循环：status=%s events=%+v", aircraft.Status, events)
	}
}

// 规则：入夜全员回机库，任务与自动循环一起清掉，第二天 04:00 重新分配。
func TestNightParkingClearsTasksAndCycles(t *testing.T) {
	state := State{
		Aircraft: map[string]*AirUnit{
			"deck": {AircraftState: AircraftState{ID: "deck", Faction: "A", Status: "deck", TaskID: "cap-1", TaskKind: "cap",
				OnCycle: true, CycleKind: "cap", CycleTaskID: "cap-1", PatrolCoord: "1010"}},
			"hangar": {AircraftState: AircraftState{ID: "hangar", Faction: "A", Status: "hangar", TaskID: "recon-1", TaskKind: "recon",
				OnCycle: true, CycleKind: "recon", CycleTaskID: "recon-1", Heading: "E", SectorWidth: 60}},
			"recovery": {AircraftState: AircraftState{ID: "recovery", Faction: "A", Status: "recovery", TaskID: "cap-3", TaskKind: "cap",
				OnCycle: true, CycleKind: "cap", CycleTaskID: "cap-3"}},
			"elevator": {AircraftState: AircraftState{ID: "elevator", Faction: "A", Status: "elevator", TaskID: "recon-3", TaskKind: "recon",
				OnCycle: true, CycleKind: "recon", CycleTaskID: "recon-3"}},
			"airborne": {AircraftState: AircraftState{ID: "airborne", Faction: "A", Status: "cap", TaskID: "cap-2", TaskKind: "cap",
				OnCycle: true, CycleKind: "cap", CycleTaskID: "cap-2"}},
		},
	}
	events := parkAircraftForNight(&state)
	if len(events) == 0 {
		t.Fatal("夜间清场应该产生事件")
	}
	for _, id := range []string{"deck", "hangar", "recovery", "elevator"} {
		aircraft := state.Aircraft[id]
		if aircraft.TaskID != "" || aircraft.TaskKind != "" || aircraft.OnCycle || aircraft.CycleKind != "" || !aircraft.CycleOptOut {
			t.Fatalf("%s 没有被完整清场：%+v", id, aircraft)
		}
	}
	for _, id := range []string{"deck", "hangar"} {
		if state.Aircraft[id].Status != "hangar" {
			t.Fatalf("%s 入夜后应收回机库：%+v", id, state.Aircraft[id])
		}
	}
	// 在空中的算子不打断本次任务，但自动循环必须取消，且黎明天亮后不能自行恢复。
	airborne := state.Aircraft["airborne"]
	if airborne.Status != "cap" || airborne.TaskID != "cap-2" || airborne.OnCycle || airborne.CycleKind != "" || !airborne.CycleOptOut {
		t.Fatalf("空中算子应保留本次任务并取消循环：%+v", airborne)
	}
}
