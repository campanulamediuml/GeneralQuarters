package game

import "testing"

func coverDefenseState(t *testing.T) (State, *Unit, *Unit, *AirUnit) {
	state := sandboxState(t)
	state.Turn = 5
	state.Timeline = nil
	state.Night = false
	carrier := state.Units["b-cv-01"]
	guarded := state.Units["b-cv-02"]
	if carrier == nil || guarded == nil {
		t.Fatal("沙盒缺少测试用航母")
	}
	carrier.Coord = "1010"
	guarded.Coord = "1111"
	guarded.FleetID = "TG-GUARDED"
	for id := range state.Units {
		if id != carrier.ID && id != guarded.ID {
			delete(state.Units, id)
		}
	}
	cover := &AirUnit{AircraftState: AircraftState{
		ID: "cover-1", Faction: "B", Kind: "fighter", Model: "A6M2", Status: "cover", Strength: 2, AirCombat: 4,
		Coord: "1111", TargetCoord: "1111", CoverFleetID: "TG-GUARDED", CoverUnitID: guarded.ID,
		TaskID: "cover-1", TaskKind: "cover", OriginCoord: "1010", RemainingRange: 20, MaxRange: 20,
	}, CarrierID: carrier.ID}
	state.Aircraft = map[string]*AirUnit{cover.ID: cover}
	return state, carrier, guarded, cover
}

// 空中掩护是远程 CAP：它在掩护舰队上空，就该在那支舰队被空袭时参战，而不是守着母舰坐标。
func TestCoverDefendsCoveredFleetNotCarrier(t *testing.T) {
	state, _, guarded, _ := coverDefenseState(t)
	if got := len(strikeCAPGroups(state, "B", guarded.Coord)); got != 1 {
		t.Fatalf("掩护舰队被空袭时掩护机应参战，实际 %d 组", got)
	}
	if got := len(strikeCAPGroups(state, "B", "1010")); got != 0 {
		t.Fatalf("掩护机不在母舰上空，不应隔空参战，实际 %d 组", got)
	}
	if got := len(capGroupsWithin(state, "B", guarded.Coord, 2)); got != 1 {
		t.Fatalf("雷达引导前出拦截应把掩护机算进去，实际 %d 组", got)
	}
	if reason := capUnavailableReason(state, "B", guarded.Coord); reason != "" {
		t.Fatalf("掩护机在目标上空时不应提示没有 CAP：%s", reason)
	}
	if got := len(airfieldCAPGroups(state, "B", guarded.Coord)); got != 1 {
		t.Fatalf("掩护机场时掩护机同样应参与防空，实际 %d 组", got)
	}

	attacker := &AirUnit{AircraftState: AircraftState{
		ID: "atk-1", Faction: "A", Kind: "dive_bomber", Model: "SBD", Status: "attack", Engaged: true,
		Strength: 2, AntiShip: 3, AirCombat: 1, Loadout: LoadoutBomb, TaskID: "atk-task", TaskKind: "attack",
		Coord: guarded.Coord, TargetCoord: guarded.Coord, TargetFleetID: guarded.FleetID,
		RemainingRange: 20, MaxRange: 20,
	}, CarrierID: "a-cv"}
	state.Aircraft[attacker.ID] = attacker
	resolveAirStrike(&state, "atk-task", guarded.Coord)
	if len(state.AirCombats) == 0 || state.AirCombats[len(state.AirCombats)-1].DefenderCount != 1 {
		t.Fatalf("空袭结算里应有 1 个掩护算子参战：%+v", state.AirCombats)
	}
}

// 掩护绑定的是舰队：被认领的那艘沉了，舰队还有别的舰就继续跟着；舰队全灭才解除。
func TestCoverFollowsFleetAfterBoundShipSinks(t *testing.T) {
	state, _, guarded, cover := coverDefenseState(t)
	escort := &Unit{ID: "b-dd-x", Faction: "B", Type: "DD", Coord: "1212", FleetID: guarded.FleetID}
	state.Units[escort.ID] = escort

	delete(state.Units, guarded.ID)
	if got := followCoverTarget(&state, &cover.AircraftState); got != escort.Coord {
		t.Fatalf("认领舰沉没后应跟随舰队其他舰：got=%s", got)
	}
	if cover.CoverFleetID != guarded.FleetID || cover.CoverUnitID != escort.ID {
		t.Fatalf("绑定应保持在原舰队：%+v", cover.AircraftState)
	}

	delete(state.Units, escort.ID)
	if got := followCoverTarget(&state, &cover.AircraftState); got != "" || cover.CoverFleetID != "" {
		t.Fatalf("舰队全灭后应解除绑定：got=%s fleet=%s", got, cover.CoverFleetID)
	}
}

// 同 hex 两支舰队时按 TargetFleetID 绑定，而不是取 ID 排序最小的那艘。
func TestBindCoverTargetPrefersFleetID(t *testing.T) {
	state, _, guarded, cover := coverDefenseState(t)
	other := &Unit{ID: "b-ca-a", Faction: "B", Type: "CA", Coord: guarded.Coord, FleetID: "TG-OTHER"}
	state.Units[other.ID] = other

	bindCoverTarget(state, &cover.AircraftState, guarded.Coord, "TG-GUARDED")
	if cover.CoverFleetID != "TG-GUARDED" {
		t.Fatalf("应按 TargetFleetID 绑定指定舰队：%s", cover.CoverFleetID)
	}
	bindCoverTarget(state, &cover.AircraftState, guarded.Coord, "")
	if cover.CoverFleetID != "TG-OTHER" {
		t.Fatalf("不带舰队 ID 时按掩护点上的舰队（ID 最小者）绑定：%s", cover.CoverFleetID)
	}
	bindCoverTarget(state, &cover.AircraftState, "2020", "")
	if cover.CoverFleetID != "" || cover.CoverUnitID != "" {
		t.Fatalf("空 hex 应是固定掩护点，不绑定：%+v", cover.AircraftState)
	}
}

// 自动循环重新放飞时仍绑定原掩护舰队，并飞到它现在的位置。
func TestCoverCycleRestartKeepsFleetBinding(t *testing.T) {
	state := sandboxState(t)
	carrier := state.Units["b-cv-01"]
	carrier.Coord = "1010"
	guarded := &Unit{ID: "b-ca-x", Faction: "B", Type: "CA", Coord: "1212", FleetID: "TG-GUARDED"}
	state.Units[guarded.ID] = guarded
	cover := &AirUnit{AircraftState: AircraftState{
		ID: "cover-cycle", Faction: "B", Kind: "fighter", Model: "A6M2", Status: "hangar", Strength: 2, AirCombat: 4,
		OnCycle: true, CycleKind: "cover", CycleTaskID: "cover-cycle", CycleTarget: "1111", CoverFleetID: "TG-GUARDED",
		Coord: carrier.Coord, RemainingRange: 20, MaxRange: 20,
	}, CarrierID: carrier.ID}
	state.Aircraft = map[string]*AirUnit{cover.ID: cover}

	restartCycledTask(&state, cover)

	if cover.Status != "service" {
		t.Fatalf("循环应重新进入整备：%s", cover.Status)
	}
	if cover.TargetCoord != guarded.Coord || cover.CoverFleetID != "TG-GUARDED" {
		t.Fatalf("重新放飞应继续掩护原舰队当前位置：target=%s fleet=%s", cover.TargetCoord, cover.CoverFleetID)
	}
}

// 掩护命令只能指向己方舰队或己方机场：空 hex 和敌方舰队都被拒绝，点名己方舰队时落到它现在的位置。
func TestCoverOrderRejectsEmptyHexAndEnemyFleet(t *testing.T) {
	state := sandboxState(t)
	carrier := state.Units["b-cv-01"]
	sibling := state.Units["b-cv-02"]
	enemy := state.Units["a2-cv-01"]
	plane := state.Aircraft["b-cv-01-fighter-x1"]
	if plane == nil {
		t.Fatal("沙盒缺少舰载战斗机")
	}
	plane.Status = "hangar"
	for id := range state.Units {
		if id != carrier.ID && id != sibling.ID && id != enemy.ID {
			delete(state.Units, id)
		}
	}
	for id, airfield := range state.Airfields {
		if airfield.Faction == "B" {
			delete(state.Airfields, id)
		}
	}
	empty := Neighbors(carrier.Coord)[0]
	sibling.Coord = Neighbors(carrier.Coord)[1]
	sibling.FleetID = "TG-COVER"

	rejected := []Order{
		{Type: "LAUNCH_COVER", AircraftIDs: []string{plane.ID}, Coord: empty},
		{Type: "LAUNCH_COVER", AircraftIDs: []string{plane.ID}, Coord: enemy.Coord},
		{Type: "LAUNCH_COVER", AircraftIDs: []string{plane.ID}, TargetFleetID: FleetKey(enemy)},
	}
	for _, order := range rejected {
		if err := ValidateAirOrder(state, "B", order); err == nil {
			t.Fatalf("应拒绝掩护空 hex / 敌方舰队：%+v", order)
		}
	}

	order := Order{Type: "LAUNCH_COVER", AircraftIDs: []string{plane.ID}, Coord: "0101", TargetFleetID: FleetKey(sibling)}
	if err := ValidateAirOrder(state, "B", order); err != nil {
		t.Fatalf("点名己方舰队应通过：%v", err)
	}
	ApplyAirOrder(&state, order)
	if plane.CoverFleetID != FleetKey(sibling) || plane.TargetCoord != sibling.Coord {
		t.Fatalf("应绑定己方舰队并落到它现在的位置：fleet=%s target=%s", plane.CoverFleetID, plane.TargetCoord)
	}
}
