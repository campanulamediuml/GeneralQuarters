package game

import "testing"

func reconReliefTestPlane(id, taskID, coord string) *AirUnit {
	aircraft := &AirUnit{AircraftState: AircraftState{ID: id, Faction: "A", Kind: "recon", Model: id, Status: "recon", Strength: 1,
		TaskID: taskID, TaskKind: "recon", Coord: coord, OriginCoord: coord,
		Heading: "E", SectorWidth: 60, ReconRadius: 12, BaseRange: 40, MaxRange: 40},
	}
	aircraft.SetRange(40)
	return aircraft
}

func reconReliefTestGroundPlane(id, taskID, coord string) *AirfieldAirUnit {
	aircraft := &AirfieldAirUnit{AircraftState: AircraftState{ID: id, Faction: "A", Kind: "recon", Model: id, Status: "recon", Strength: 1,
		TaskID: taskID, TaskKind: "recon", Coord: coord, OriginCoord: coord,
		Heading: "E", SectorWidth: 60, ReconRadius: 12, MaxRange: 40},
	}
	aircraft.SetRange(40)
	return aircraft
}

func TestReconReliefPrioritizesIdleSameTask(t *testing.T) {
	state := sandboxState(t)
	const fleetID = "TG-B"
	members := fleetMembers(&state, fleetID)
	if len(members) == 0 {
		t.Fatal("测试需要 TG-B 舰队")
	}
	target := members[0].Coord
	origin := stepInDirection(target, 3, 2)
	original := reconReliefTestPlane("original", "task-a", target)
	original.TrackingFleetID = fleetID
	same1 := reconReliefTestPlane("same-1", "task-a", "0404")
	same2 := reconReliefTestPlane("same-2", "task-a", "0405")
	busy := reconReliefTestPlane("busy", "task-a", "0406")
	busy.TrackingFleetID = "OTHER-FLEET"
	returning := reconReliefTestPlane("returning", "task-a", "0407")
	returning.Returning = true
	covered := reconReliefTestPlane("covered", "task-b", origin)
	covered.OriginCoord = origin
	uncovered := reconReliefTestPlane("uncovered", "task-c", origin)
	uncovered.OriginCoord = origin
	uncovered.Heading = "W"
	groundCovered := reconReliefTestGroundPlane("ground-covered", "ground-task", origin)
	state.GroundAir = map[string]*AirfieldAirUnit{groundCovered.ID: groundCovered}
	state.Aircraft = map[string]*AirUnit{
		original.ID: original, same1.ID: same1, same2.ID: same2, busy.ID: busy,
		returning.ID: returning, covered.ID: covered, uncovered.ID: uncovered,
	}
	if !reconSectorCoversCoord(&state, covered, target) {
		t.Fatal("测试前提：其他任务侦察机的扇面应覆盖目标")
	}

	events := handoffReconTracking(&state, original, fleetID)
	if original.TrackingFleetID != "" {
		t.Fatal("被驱赶的侦察机必须退出跟踪")
	}
	for _, aircraft := range []*AirUnit{same1, same2} {
		if aircraft.TrackingFleetID != fleetID {
			t.Errorf("同任务空闲机 %s 没有接替跟踪", aircraft.ID)
		}
	}
	if covered.TrackingFleetID != "" || uncovered.TrackingFleetID != "" || groundCovered.TrackingFleetID != "" {
		t.Fatal("有同任务空闲机时，不应调动其他任务")
	}
	if busy.TrackingFleetID != "OTHER-FLEET" || returning.TrackingFleetID != "" {
		t.Fatal("已有目标或返航中的飞机不能被改派")
	}
	if same1.Coord != "0404" || same2.Coord != "0405" || len(events) != 2 {
		t.Fatalf("接替不能瞬移，且应只有两架同任务飞机接替：%+v", events)
	}

	// 同任务飞机都不可用后，才退到扇面覆盖目标的其他任务。
	same1.TrackingFleetID = ""
	same2.TrackingFleetID = ""
	same1.Returning = true
	same2.Returning = true
	original.TrackingFleetID = fleetID
	handoffReconTracking(&state, original, fleetID)
	if covered.TrackingFleetID != fleetID || groundCovered.TrackingFleetID != fleetID {
		t.Fatal("没有同任务空闲机时，扇面覆盖目标的舰载和岸基其他任务都应接替")
	}
	if uncovered.TrackingFleetID != "" {
		t.Fatal("扇面没有覆盖目标的其他任务不能接替")
	}
	if covered.Coord != origin || groundCovered.Coord != origin {
		t.Fatal("其他任务接替者不能瞬移")
	}
}

func TestCAPInterceptHandsOffWithoutRemoteRefresh(t *testing.T) {
	state := sandboxState(t)
	state.Night = false
	const fleetID = "TG-B"
	members := fleetMembers(&state, fleetID)
	if len(members) == 0 {
		t.Fatal("测试需要 TG-B 舰队")
	}
	target := members[0].Coord
	start := stepInDirection(target, 3, 4)
	original := reconReliefTestPlane("original", "task-a", target)
	original.CarrierID = "a2-cv-01"
	original.TrackingFleetID = fleetID
	relief := reconReliefTestPlane("relief", "task-a", start)
	relief.CarrierID = "a2-cv-01"
	relief.SetRange(100)
	cap := &AirUnit{AircraftState: AircraftState{ID: "cap-b", Faction: "B", Kind: "fighter", Status: "cap", TaskID: "cap-b", PatrolCoord: target}, CarrierID: "b-cv-01"}
	state.Units["b-cv-01"].Coord = target
	contact := &FleetContact{FleetID: fleetID, Faction: "B", Level: 4, Coord: target, DisplayCoord: target, Count: len(members)}
	state.Contacts["A"] = map[string]*FleetContact{fleetID: contact}
	state.IntelFresh = map[string]bool{}
	state.IntelStaleTurns = map[string]int{}

	intercepted := false
	for seed := uint64(1); seed <= 200 && !intercepted; seed++ {
		original.Returning = false
		original.Damaged = false
		original.Maintenance = 0
		original.TrackingFleetID = fleetID
		state.Aircraft = map[string]*AirUnit{original.ID: original, relief.ID: relief, cap.ID: cap}
		state.AirContacts = map[string]map[string]*AirContact{"B": {"task-a": {TaskID: "task-a", Faction: "A", Coord: target, Count: 1, SizeBand: AirSizeSmall}}}
		relief.TrackingFleetID = ""
		state.RNGState = seed
		resolveReconExposure(&state)
		intercepted = original.Returning || original.Damaged || state.Aircraft[original.ID] == nil
	}
	if !intercepted {
		t.Fatal("200 个种子内没有完成一次 CAP 拦截，测试前提失效")
	}
	if current := state.Aircraft[original.ID]; current != nil && current.TrackingFleetID != "" {
		t.Fatal("撤退或损伤的侦察机不能继续刷新跟踪")
	}
	if relief.TrackingFleetID != fleetID || relief.Coord != start {
		t.Fatalf("接替者应在原位转入跟踪并等待下一回合飞行：%+v", relief)
	}
	if contact.Level != 4 || contact.StaleTurns != 0 {
		t.Fatalf("接替动作本身不能刷新情报：%+v", contact)
	}

	decayContactIntel(&state)
	if contact.Level != 4 || contact.StaleTurns != 1 {
		t.Fatalf("接替者尚未抵达，情报应正常计时：%+v", contact)
	}
	before := relief.Coord
	advanceRecon(&state, relief)
	moved := Distance(before, relief.Coord)
	if moved < 1 || moved > reconSpeed(state, relief) {
		t.Fatalf("接替者应按航速逐格飞行，实际移动 %d hex", moved)
	}
	if relief.Coord == target {
		t.Fatal("测试目标距离 4 hex，接替者不应一回合抵达")
	}
	if contact.StaleTurns != 1 {
		t.Fatalf("赶路途中不能隔空刷新情报：%+v", contact)
	}
}
