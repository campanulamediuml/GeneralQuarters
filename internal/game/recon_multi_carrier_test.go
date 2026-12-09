package game

import "testing"

func TestReconAllowsSameFleetAcrossCarriers(t *testing.T) {
	state := sandboxState(t)
	state.Aircraft["b-cv-01-dive_bomber-x1"].DefinitionID = "test-dive"
	state.Aircraft["b-cv-02-torpedo_bomber-x1"].DefinitionID = "test-torpedo"
	order := Order{Type: "LAUNCH_RECON", AircraftIDs: []string{"b-cv-01-dive_bomber-x1", "b-cv-02-torpedo_bomber-x1"}, Heading: "E", SectorWidth: 120}
	if err := ValidateAirOrder(state, "B", order); err != nil {
		t.Fatalf("同一舰队的多母舰侦察应合法：%v", err)
	}
	ApplyAirOrder(&state, order)
	taskID := state.Aircraft[order.AircraftIDs[0]].TaskID
	if taskID == "" || state.Aircraft[order.AircraftIDs[1]].TaskID != taskID {
		t.Fatalf("多母舰算子没有进入同一侦察任务：%s / %s", state.Aircraft[order.AircraftIDs[0]].TaskID, state.Aircraft[order.AircraftIDs[1]].TaskID)
	}
	tasks := VisibleAviation(state, "B").Tasks
	if len(tasks) != 1 || len(tasks[0].CarrierIDs) != 2 || tasks[0].Aircraft[0].Heading != "E" || tasks[0].Aircraft[0].SectorWidth != 120 {
		t.Fatalf("跨母舰侦察任务投影错误：%+v", tasks)
	}
	state.Units["b-cv-03"].FleetID = "OTHER"
	otherFleet := Order{Type: "LAUNCH_RECON", AircraftIDs: []string{"b-cv-01-dive_bomber-x2", "b-cv-03-torpedo_bomber-x1"}, Heading: "W", SectorWidth: 120}
	if err := ValidateAirOrder(state, "B", otherFleet); err == nil {
		t.Fatal("不同舰队不能混入同一侦察任务")
	}
}
