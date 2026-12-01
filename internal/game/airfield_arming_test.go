package game

import "testing"

// 岸基换挂载也需要先整备一回合，再滑行、起飞。
func TestGroundChangedLoadoutRequiresService(t *testing.T) {
	state := sandboxState(t)
	plane := state.GroundAir["af-b-fighter-1"]
	if plane == nil {
		t.Fatal("缺少机场算子")
	}
	arm := Order{Type: "SET_LOADOUT", AircraftID: plane.ID, AircraftIDs: []string{plane.ID}, Loadout: string(LoadoutAirTank)}
	if err := ValidateOrder(state, "B", arm); err != nil {
		t.Fatalf("机场选挂载被拒：%v", err)
	}
	ApplyLoadoutOrder(&state, arm)
	if plane.Loadout != LoadoutAirTank || !plane.LoadoutManual || plane.Status != "service" {
		t.Fatalf("机场换挂载后应先整备：%+v", plane)
	}
	cap := Order{Type: "LAUNCH_CAP", AircraftIDs: []string{plane.ID}}
	if err := ValidateGroundAirOrder(state, cap); err != nil {
		t.Fatalf("CAP 被拒：%v", err)
	}
	ApplyGroundAirOrder(&state, cap)
	if plane.Status != "service" {
		t.Fatalf("整备中的岸基算子不能跳过整备：%s", plane.Status)
	}
	AdvanceAirfields(&state)
	if plane.Status != "deck" {
		t.Fatalf("一整回合后应完成整备并滑行，实际 %s", plane.Status)
	}
	AdvanceAirfields(&state)
	if plane.Status != "cap" {
		t.Fatalf("滑行完成后应升空，实际 %s", plane.Status)
	}
}

func TestGroundAircraftPrearmsWithoutMission(t *testing.T) {
	state := sandboxState(t)
	plane := state.GroundAir["af-b-fighter-1"]
	order := Order{Type: "SET_LOADOUT", AircraftID: plane.ID, Loadout: string(LoadoutAirTank)}
	if err := ValidateOrder(state, "B", order); err != nil {
		t.Fatal(err)
	}
	ApplyLoadoutOrder(&state, order)
	AdvanceAirfields(&state)
	AdvanceAirfields(&state)
	if plane.Status != "ready" || plane.TaskID != "" || plane.Loadout != LoadoutAirTank || !plane.LoadoutManual {
		t.Fatalf("岸基飞机应能无任务提前整备并在跑道待命：%+v", plane)
	}
	AdvanceAirfields(&state)
	if plane.Status != "ready" || plane.TaskID != "" {
		t.Fatalf("没有任务的提前整备飞机不该自行起飞：%+v", plane)
	}
}

// 没有提前挂弹的岸基算子拖进任务栏仍然从机库整备开始（多一回合）。
func TestGroundUnpreparedAircraftServicesInHangar(t *testing.T) {
	state := sandboxState(t)
	plane := state.GroundAir["af-b-fighter-2"]
	cap := Order{Type: "LAUNCH_CAP", AircraftIDs: []string{plane.ID}}
	if err := ValidateGroundAirOrder(state, cap); err != nil {
		t.Fatalf("CAP 被拒：%v", err)
	}
	ApplyGroundAirOrder(&state, cap)
	if plane.Status != "service" {
		t.Fatalf("没挂弹的岸基算子应从机库整备开始，实际 %s", plane.Status)
	}
	if plane.Loadout == LoadoutNone {
		t.Fatal("任务应当给算子配上挂载")
	}
	AdvanceAirfields(&state)
	if plane.Status != "deck" {
		t.Fatalf("机库整备一回合后应滑行，实际 %s", plane.Status)
	}
	AdvanceAirfields(&state)
	if plane.Status != "cap" {
		t.Fatalf("滑行一回合后应升空，实际 %s", plane.Status)
	}
}

// 岸基的"甲板栏"就是跑道：机库算子可以手动滑行过去，不占跑道起降名额。
func TestGroundLiftToDeckTaxisToRunway(t *testing.T) {
	state := sandboxState(t)
	plane := state.GroundAir["af-b-dive_bomber-1"]
	order := Order{Type: "LIFT_TO_DECK", AircraftIDs: []string{plane.ID}}
	if err := ValidateOrder(state, "B", order); err != nil {
		t.Fatalf("滑行到跑道被拒：%v", err)
	}
	ApplyGroundAirOrder(&state, order)
	if plane.Status != "deck" {
		t.Fatalf("手动滑行应进入滑行阶段，实际 %s", plane.Status)
	}
	AdvanceAirfields(&state)
	if plane.Status != "ready" {
		t.Fatalf("滑行一回合后应在跑道待命，实际 %s", plane.Status)
	}
	// 跑道待命的空载算子拖进任务栏：任务会配挂载，然后当回合就能起飞。
	dispatch := Order{Type: "LAUNCH_RECON", AircraftIDs: []string{plane.ID}, Heading: "W", SectorWidth: 60}
	if err := ValidateOrder(state, "B", dispatch); err != nil {
		t.Fatalf("跑道待命算子派任务被拒：%v", err)
	}
	ApplyGroundAirOrder(&state, dispatch)
	if plane.Status != "recon" {
		t.Fatalf("跑道待命的算子应该直接起飞，实际 %s", plane.Status)
	}
	// 滑行/待命不占起降名额：起飞前 OpsRemaining 还是满的。
}

func TestGroundUnloadRequiresService(t *testing.T) {
	state := sandboxState(t)
	plane := state.GroundAir["af-b-dive_bomber-1"]
	plane.Status = "hangar"
	plane.LoadoutManual = true
	applyGroundLoadoutChoice(plane, LoadoutBombTank)
	order := Order{Type: "SET_LOADOUT", AircraftID: plane.ID, Loadout: string(LoadoutNone)}
	if err := ValidateOrder(state, "B", order); err != nil {
		t.Fatalf("机场卸载被拒：%v", err)
	}
	ApplyLoadoutOrder(&state, order)
	if plane.Status != "service" || plane.Loadout != LoadoutNone {
		t.Fatalf("卸载应先进入整备：%+v", plane)
	}
	AdvanceAirfields(&state)
	if plane.Status != "hangar" || plane.Loadout != LoadoutNone || plane.LoadoutManual {
		t.Fatalf("卸载完成后应留在停机位空载：%+v", plane)
	}
}

func TestRecoveredGroundAircraftReturnsToHangarEmpty(t *testing.T) {
	state := sandboxState(t)
	plane := state.GroundAir["af-b-dive_bomber-1"]
	plane.Status = "recovery"
	plane.Loadout = LoadoutBombTank
	plane.LoadoutManual = true
	plane.Bombed = true
	plane.TankDropped = true

	AdvanceAirfields(&state)
	if plane.Status != "hangar" || plane.Loadout != LoadoutNone || plane.LoadoutManual {
		t.Fatalf("岸基飞机返航后应为空载：%+v", plane)
	}
	if plane.Bombed || plane.TankDropped || plane.MaxRange != plane.BaseRange {
		t.Fatalf("岸基飞机返航后不应保留上一轮挂载状态：%+v", plane)
	}

	arm := Order{Type: "SET_LOADOUT", AircraftID: plane.ID, Loadout: string(LoadoutBombTank)}
	if err := ValidateOrder(state, "B", arm); err != nil {
		t.Fatalf("返航飞机选择挂载被拒：%v", err)
	}
	ApplyLoadoutOrder(&state, arm)
	if plane.Status != "service" || plane.Loadout != LoadoutBombTank {
		t.Fatalf("机库选择挂载后才应开始整备：%+v", plane)
	}
}
