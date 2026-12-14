package game

import "testing"

func TestFlightTaskIDsAreDeterministicAndUnique(t *testing.T) {
	left := State{}
	right := State{}
	seen := map[string]bool{}
	for range 500 {
		leftID := newFlightTag(&left)
		rightID := newFlightTag(&right)
		if leftID != rightID {
			t.Fatalf("相同初始状态和操作序列必须生成相同任务 ID：%s != %s", leftID, rightID)
		}
		if seen[leftID] {
			t.Fatalf("任务 ID 重复：%s", leftID)
		}
		seen[leftID] = true
	}
	if left.RNGState != 0 || right.RNGState != 0 {
		t.Fatal("生成任务 ID 不应消耗战斗随机数")
	}
}

func TestGroundLaunchCapacityFollowsTaskCreationOrder(t *testing.T) {
	airfield := &Airfield{
		ID: "af", Faction: "A", Name: "测试机场", Type: AirfieldMedium, Coord: "0101",
		Runways: 1, Strength: 5, MaxStrength: 5, OpsRemaining: 1,
		RunwayOperations: []RunwayOperation{{Direction: runwayDirectionLaunch, Remaining: 1}},
	}
	state := State{Airfields: map[string]*Airfield{airfield.ID: airfield}, GroundAir: map[string]*AirfieldAirUnit{}}
	for _, id := range []string{"p1", "p2"} {
		state.GroundAir[id] = &AirfieldAirUnit{
			AircraftState: AircraftState{
				ID: id, Faction: "A", Model: "SBD", Kind: "dive_bomber", Status: "ready",
				TaskID: newFlightTag(&state), TaskKind: "recon", MaxRange: 20, RemainingRange: 20,
			},
			AirfieldID: airfield.ID,
		}
	}

	launchReadyGroundTasks(&state)
	if state.GroundAir["p1"].Status != "recon" || state.GroundAir["p2"].Status != "ready" {
		t.Fatalf("跑道只剩一个名额时应由先创建的任务起飞：p1=%s p2=%s", state.GroundAir["p1"].Status, state.GroundAir["p2"].Status)
	}
}

func nativeZeroRunwayTransferState() (State, *Airfield, *Airfield) {
	source := &Airfield{ID: "source", Faction: "A", Name: "出发机场", Type: AirfieldMedium, Coord: "0101", Runways: 1, Strength: 5, MaxStrength: 5}
	destination := &Airfield{ID: "destination", Faction: "A", Name: "空基地", Type: AirfieldMedium, Coord: "0102", Runways: 0}
	state := State{
		Map:       MapDefinition{Rows: 3, Cols: 3},
		Airfields: map[string]*Airfield{source.ID: source, destination.ID: destination},
		Aircraft:  map[string]*AirUnit{},
		GroundAir: map[string]*AirfieldAirUnit{},
	}
	return state, source, destination
}

func TestTransfersRejectNativeZeroRunwayAirfield(t *testing.T) {
	t.Run("carrier destination validation", func(t *testing.T) {
		state, _, destination := nativeZeroRunwayTransferState()
		carrier := &Unit{ID: "cv", Faction: "A"}
		plane := &AirUnit{AircraftState: AircraftState{ID: "carrier-plane", Faction: "A", Model: "SBD", Kind: "dive_bomber"}}
		if err := validateCarrierTransferDestination(state, []*AirUnit{plane}, carrier, destination.Coord, ""); err == nil {
			t.Fatal("舰载机转场目的地校验应拒绝天生 0 跑道的空机场")
		}
	})

	t.Run("ground transfer creation", func(t *testing.T) {
		state, source, destination := nativeZeroRunwayTransferState()
		plane := &AirfieldAirUnit{AircraftState: AircraftState{ID: "ground-plane", Faction: "A", Model: "SBD", Kind: "dive_bomber", Status: "hangar", BaseRange: 20}, AirfieldID: source.ID}
		state.GroundAir[plane.ID] = plane
		order := Order{Type: "LAUNCH_TRANSFER", AircraftID: plane.ID, Coord: destination.Coord}
		if err := ValidateGroundAirOrder(state, order); err == nil {
			t.Fatal("陆基转场创建应拒绝天生 0 跑道的空机场")
		}
	})

	t.Run("ground transfer retasking", func(t *testing.T) {
		state, source, destination := nativeZeroRunwayTransferState()
		plane := &AirfieldAirUnit{AircraftState: AircraftState{ID: "ground-plane", Faction: "A", Model: "SBD", Kind: "dive_bomber", Status: "transfer", TaskID: "transfer-task", TaskKind: "transfer", BaseRange: 20}, AirfieldID: source.ID}
		state.GroundAir[plane.ID] = plane
		order := Order{Type: "SET_STRIKE_TARGET", AircraftID: plane.TaskID, Coord: destination.Coord}
		if err := ValidateGroundAirOrder(state, order); err == nil {
			t.Fatal("陆基转场修改目标应拒绝天生 0 跑道的空机场")
		}
	})

	t.Run("arrival", func(t *testing.T) {
		state, _, destination := nativeZeroRunwayTransferState()
		plane := &AirUnit{AircraftState: AircraftState{
			ID: "arriving-plane", Faction: "A", Model: "SBD", Kind: "dive_bomber", Status: "transfer",
			Coord: destination.Coord, TargetCoord: destination.Coord, MaxRange: 20, RemainingRange: 20,
		}}
		state.Aircraft[plane.ID] = plane
		events := advanceTransfer(&state, plane)
		if !plane.Returning || state.GroundAir[plane.ID] != nil || !hasEvent(events, "transfer_aborted") {
			t.Fatalf("抵达天生 0 跑道机场后必须中止转场，不能生成地面算子：returning=%v ground=%+v events=%+v", plane.Returning, state.GroundAir[plane.ID], events)
		}
	})
}

func fullTransferAirfieldState(id string) (State, *Airfield, *AirUnit) {
	airfield := &Airfield{
		ID: "af", Faction: "A", Name: "满位机场", Type: AirfieldMedium, Coord: "0101",
		Runways: 1, Strength: 5, MaxStrength: 5, HangarCapacity: 1, OpsRemaining: 1,
		RunwayOperations: []RunwayOperation{{Direction: runwayDirectionRecovery, Remaining: 1}},
	}
	occupant := &AirfieldAirUnit{AircraftState: AircraftState{ID: "occupant", Faction: "A", Model: "F4F", Kind: "fighter", Status: "hangar"}, AirfieldID: airfield.ID}
	plane := &AirUnit{AircraftState: AircraftState{
		ID: id, Faction: "A", Model: "SBD", Kind: "dive_bomber", Status: "transfer",
		Coord: airfield.Coord, TargetCoord: airfield.Coord, MaxRange: 20, RemainingRange: 20,
	}}
	state := State{
		Airfields: map[string]*Airfield{airfield.ID: airfield},
		Aircraft:  map[string]*AirUnit{plane.ID: plane},
		GroundAir: map[string]*AirfieldAirUnit{occupant.ID: occupant},
	}
	return state, airfield, plane
}

func TestFullAirfieldDoesNotConsumeTransferRunwayOperation(t *testing.T) {
	state, airfield, plane := fullTransferAirfieldState("transfer")
	advanceTransfer(&state, plane)
	if airfield.RunwayOperations[0].Remaining != 1 || airfield.OpsRemaining != 1 {
		t.Fatalf("停机位已满、飞机未降落时不应消耗跑道名额：%+v ops=%d", airfield.RunwayOperations, airfield.OpsRemaining)
	}
	if state.Aircraft[plane.ID] == nil || state.GroundAir[plane.ID] != nil {
		t.Fatal("无法降落的转场飞机应继续留在空中")
	}
}

func TestFullAirfieldDoesNotConsumeDivertRunwayOperation(t *testing.T) {
	state, airfield, plane := fullTransferAirfieldState("divert")
	plane.DivertAirfield = airfield.ID
	advanceAirfieldDivert(&state, plane)
	if airfield.RunwayOperations[0].Remaining != 1 || airfield.OpsRemaining != 1 {
		t.Fatalf("备降因停机位已满而未发生时不应消耗跑道名额：%+v ops=%d", airfield.RunwayOperations, airfield.OpsRemaining)
	}
	if state.Aircraft[plane.ID] == nil || state.GroundAir[plane.ID] != nil {
		t.Fatal("无法降落的备降飞机应继续留在空中")
	}
}

func TestInterruptAirfieldOperationsDoesNotConsumeRunway(t *testing.T) {
	airfield := &Airfield{
		ID: "af", Faction: "A", Name: "测试机场", Type: AirfieldMedium, Runways: 1, Strength: 5, MaxStrength: 5, OpsRemaining: 12,
		RunwayOperations: []RunwayOperation{{Remaining: 12}},
	}
	plane := &AirfieldAirUnit{AircraftState: AircraftState{ID: "ready", Faction: "A", Model: "SBD", Status: "ready", TaskID: "strike", TaskKind: "attack"}, AirfieldID: airfield.ID}
	state := State{Airfields: map[string]*Airfield{airfield.ID: airfield}, GroundAir: map[string]*AirfieldAirUnit{plane.ID: plane}}

	interruptAirfieldOperations(&state, airfield)
	if plane.Status != "hangar" {
		t.Fatalf("空袭应中断整备并退回机库，实际状态 %s", plane.Status)
	}
	if airfield.RunwayOperations[0].Remaining != 12 || airfield.RunwayOperations[0].Direction != "" || airfield.OpsRemaining != 12 {
		t.Fatalf("中断整备不应消耗或锁定跑道：%+v ops=%d", airfield.RunwayOperations, airfield.OpsRemaining)
	}
}
