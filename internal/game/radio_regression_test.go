package game

import "testing"

func TestRadioAnnualPenaltyTables(t *testing.T) {
	years := []int{1941, 1942, 1943, 1944, 1945}
	us := []float64{10, 8, 6, 4, 2}
	jp := []float64{30, 25, 20, 20, 20}
	for index, year := range years {
		usRules := rulesForDoctrine(DoctrineUS, year, false)
		jpRules := rulesForDoctrine(DoctrineJapan, year, false)
		if usRules.RadioPenaltyPerHex != us[index] || jpRules.RadioPenaltyPerHex != jp[index] {
			t.Errorf("%d 年无线电衰减错误：US=%v JP=%v", year, usRules.RadioPenaltyPerHex, jpRules.RadioPenaltyPerHex)
		}
		if usRules.RadioSingleSeatMultiplier != 1.5 || jpRules.RadioSingleSeatMultiplier != 2 {
			t.Errorf("%d 年单座机系数错误：US=%v JP=%v", year, usRules.RadioSingleSeatMultiplier, jpRules.RadioSingleSeatMultiplier)
		}
	}
}

func TestRadioSingleSeatPenaltyUsesCrewNotAircraftKind(t *testing.T) {
	state := sandboxState(t)
	single, multi := true, false
	cases := []struct {
		name     string
		aircraft []*AirUnit
		want     float64
	}{
		{name: "默认单座战斗机", aircraft: []*AirUnit{{AircraftState: AircraftState{ID: "fighter", Kind: "fighter"}}}, want: 88},
		{name: "显式单座攻击机", aircraft: []*AirUnit{{AircraftState: AircraftState{ID: "bomber", Kind: "dive_bomber", SingleSeat: &single}}}, want: 88},
		{name: "多座战斗机", aircraft: []*AirUnit{{AircraftState: AircraftState{ID: "heavy-fighter", Kind: "fighter", SingleSeat: &multi}}}, want: 92},
		{name: "多座水上侦察机", aircraft: []*AirUnit{{AircraftState: AircraftState{ID: "seaplane", Kind: "recon", Seaplane: true, SingleSeat: &multi}}}, want: 92},
		{name: "单座与多座混合编队", aircraft: []*AirUnit{
			{AircraftState: AircraftState{ID: "fighter", Kind: "fighter"}},
			{AircraftState: AircraftState{ID: "recon", Kind: "recon", SingleSeat: &multi}},
		}, want: 92},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			chance, distance := radioSuccessChance(state, "A", "0205", tc.aircraft)
			if distance != 1 || chance != tc.want {
				t.Fatalf("成功率=%.0f%% 距离=%d，期望 %.0f%%/1hex", chance, distance, tc.want)
			}
		})
	}
}

func TestRadioGroundProjectionKeepsSingleSeatAttribute(t *testing.T) {
	state := sandboxState(t)
	multi := false
	aircraft := &AirfieldAirUnit{AircraftState: AircraftState{ID: "ground-multi-seat", Faction: "A", Kind: "recon", Seaplane: true, SingleSeat: &multi, Status: "recon", TaskID: "ground-multi-seat-task", TaskKind: "recon", Coord: "0205"}}
	state.GroundAir[aircraft.ID] = aircraft
	for _, status := range AirborneRadioTasks(state, "A") {
		if status.TaskID == aircraft.TaskID {
			if status.Chance != 92 {
				t.Fatalf("陆基多座水机不应吃到单座衰减：%d%%", status.Chance)
			}
			return
		}
	}
	t.Fatal("缺少陆基编队的无线电状态")
}

func TestRadioRetaskToTransferAppliesMissionAndFriendlyTarget(t *testing.T) {
	for _, ground := range []bool{false, true} {
		t.Run(map[bool]string{false: "舰载", true: "陆基"}[ground], func(t *testing.T) {
			state := sandboxState(t)
			target := state.Units["a2-cv-02"]
			taskID := "radio-retask-transfer"
			order := Order{Type: "RETASK_AIR", TaskID: taskID, TaskKind: "transfer", Coord: target.Coord, TargetFleetID: FleetKey(target)}
			if ground {
				aircraft := &AirfieldAirUnit{AircraftState: AircraftState{ID: "ground-retask", Faction: "A", Kind: "dive_bomber", Status: "attack", TaskID: taskID, TaskKind: "attack", Coord: state.Units["a2-cv-01"].Coord}}
				state.GroundAir[aircraft.ID] = aircraft
				ApplyRadioOrder(&state, "A", order)
				if aircraft.TaskKind != "transfer" || aircraft.Status != "transfer" || aircraft.TargetFleetID != FleetKey(target) || aircraft.TargetCoord != target.Coord {
					t.Fatalf("陆基改令状态错误：%+v", aircraft.AircraftState)
				}
				return
			}
			aircraft := state.Aircraft["a2-cv-01-dive_bomber-x1"]
			aircraft.Status = "attack"
			aircraft.TaskID = taskID
			aircraft.TaskKind = "attack"
			aircraft.Coord = state.Units[aircraft.CarrierID].Coord
			ApplyRadioOrder(&state, "A", order)
			if aircraft.TaskKind != "transfer" || aircraft.Status != "transfer" || aircraft.TargetFleetID != FleetKey(target) || aircraft.TargetCoord != target.Coord {
				t.Fatalf("舰载改令状态错误：%+v", aircraft.AircraftState)
			}
		})
	}
}

func TestRadioRetaskTransferPreservesCurrentLoadoutAndFuel(t *testing.T) {
	state := sandboxState(t)
	plane := state.Aircraft["a2-cv-01-dive_bomber-x1"]
	origin := state.Units[plane.CarrierID].Coord
	destinationCoord := coordAtDistance(t, state, origin, 2)
	destination := &Airfield{ID: "radio-transfer-airfield", Faction: "A", Name: "转场机场", Type: AirfieldMedium, Coord: destinationCoord, Runways: 1, Strength: 10, MaxStrength: 10}
	state.Airfields[destination.ID] = destination
	plane.Status = "attack"
	plane.TaskID = "radio-preserve-transfer"
	plane.TaskKind = "attack"
	plane.Coord = origin
	plane.BaseRange = 10
	plane.MaxRange = 13
	plane.Loadout = LoadoutBombTank
	plane.LoadoutManual = true
	plane.Fuel = Fuel{Internal: 2, Reserve: ReserveRange}
	plane.RemainingRange = 2
	order := Order{Type: "RETASK_AIR", TaskID: plane.TaskID, TaskKind: "transfer", Coord: destinationCoord}
	if err := ValidateOrder(state, "A", order); err != nil {
		t.Fatalf("剩余航程足够的转场改令应合法：%v", err)
	}
	loadout, fuel, maxRange, remaining := plane.Loadout, plane.Fuel, plane.MaxRange, plane.RemainingRange
	ApplyRadioOrder(&state, "A", order)
	if plane.TaskKind != "transfer" || plane.Status != "transfer" || plane.TargetCoord != destinationCoord {
		t.Fatalf("无线电转场任务状态错误：%+v", plane.AircraftState)
	}
	if plane.Loadout != loadout || plane.Fuel != fuel || plane.MaxRange != maxRange || plane.RemainingRange != remaining {
		t.Fatalf("空中改令不应重建挂载或航程：%+v", plane.AircraftState)
	}

	plane.Coord = destinationCoord
	landAtAirfield(&state, plane, destination)
	landed := state.GroundAir[plane.ID]
	if landed == nil || landed.Loadout != loadout || landed.BaseRange != 10 || landed.MaxRange != maxRange {
		t.Fatalf("落地后飞机属性错误：%+v", landed)
	}
	refillGroundFuelForLoadout(landed)
	if got := landed.MaxRange; got != 13 {
		t.Fatalf("落地补油应按原炸弹副油箱得到 13 hex，实际 %d", got)
	}
}

func TestRadioRetaskTransferRejectsInsufficientRemainingRange(t *testing.T) {
	state := sandboxState(t)
	plane := state.Aircraft["a2-cv-01-dive_bomber-x1"]
	origin := state.Units[plane.CarrierID].Coord
	destinationCoord := coordAtDistance(t, state, origin, 2)
	state.Airfields["radio-transfer-airfield"] = &Airfield{ID: "radio-transfer-airfield", Faction: "A", Name: "转场机场", Type: AirfieldMedium, Coord: destinationCoord, Runways: 1, Strength: 10, MaxStrength: 10}
	plane.Status = "attack"
	plane.TaskID = "radio-short-transfer"
	plane.TaskKind = "attack"
	plane.TargetCoord = "0202"
	plane.Coord = origin
	plane.Model = "SBD"
	plane.Fuel = Fuel{Internal: 1, Reserve: ReserveRange}
	plane.RemainingRange = 1
	order := Order{Type: "RETASK_AIR", TaskID: plane.TaskID, TaskKind: "transfer", Coord: destinationCoord}
	if err := ValidateOrder(state, "A", order); err == nil {
		t.Fatal("剩余航程不足时应拒绝无线电转场")
	}
	ApplyRadioOrder(&state, "A", order)
	if plane.TaskKind != "attack" || plane.Status != "attack" || plane.TargetCoord != "0202" {
		t.Fatalf("被拒绝的改令不应改变原任务：%+v", plane.AircraftState)
	}
}

func TestRadioRetaskToAttackAlsoPreservesLoadoutAndFuel(t *testing.T) {
	state := sandboxState(t)
	plane := state.Aircraft["a2-cv-01-dive_bomber-x1"]
	plane.Status = "transfer"
	plane.TaskID = "radio-preserve-attack"
	plane.TaskKind = "transfer"
	plane.Coord = state.Units[plane.CarrierID].Coord
	plane.Loadout = LoadoutTank
	plane.Fuel = Fuel{Internal: 8, Reserve: ReserveRange}
	plane.MaxRange = 23
	plane.RemainingRange = 8
	if state.Contacts["A"] == nil {
		state.Contacts["A"] = map[string]*FleetContact{}
	}
	state.Contacts["A"]["radio-strike-target"] = &FleetContact{FleetID: "radio-strike-target", Faction: "B", Level: 3, Coord: "0505", DisplayCoord: "0505"}
	loadout, fuel, maxRange, remaining := plane.Loadout, plane.Fuel, plane.MaxRange, plane.RemainingRange
	ApplyRadioOrder(&state, "A", Order{Type: "RETASK_AIR", TaskID: plane.TaskID, TaskKind: "attack", Coord: "0505"})
	if plane.TaskKind != "attack" || plane.Status != "attack" {
		t.Fatalf("无线电空袭任务状态错误：%+v", plane.AircraftState)
	}
	if plane.Loadout != loadout || plane.Fuel != fuel || plane.MaxRange != maxRange || plane.RemainingRange != remaining {
		t.Fatalf("转场改空袭不应更换挂载或航程：%+v", plane.AircraftState)
	}
}

func TestRadioTransferRetargetKeepsFriendlyFleet(t *testing.T) {
	for _, ground := range []bool{false, true} {
		t.Run(map[bool]string{false: "舰载", true: "陆基"}[ground], func(t *testing.T) {
			state := sandboxState(t)
			target := state.Units["a2-cv-02"]
			taskID := "radio-transfer-target"
			order := Order{Type: "RETARGET_AIR", TaskID: taskID, Coord: target.Coord, TargetFleetID: FleetKey(target)}
			if ground {
				aircraft := &AirfieldAirUnit{AircraftState: AircraftState{ID: "ground-transfer-target", Faction: "A", Kind: "dive_bomber", Status: "transfer", TaskID: taskID, TaskKind: "transfer", Coord: state.Units["a2-cv-01"].Coord}}
				state.GroundAir[aircraft.ID] = aircraft
				ApplyRadioOrder(&state, "A", order)
				if aircraft.TargetFleetID != FleetKey(target) || aircraft.TargetCoord != target.Coord {
					t.Fatalf("陆基转场目标错误：%+v", aircraft.AircraftState)
				}
				return
			}
			aircraft := state.Aircraft["a2-cv-01-dive_bomber-x1"]
			aircraft.Status = "transfer"
			aircraft.TaskID = taskID
			aircraft.TaskKind = "transfer"
			aircraft.Coord = state.Units[aircraft.CarrierID].Coord
			ApplyRadioOrder(&state, "A", order)
			if aircraft.TargetFleetID != FleetKey(target) || aircraft.TargetCoord != target.Coord {
				t.Fatalf("舰载转场目标错误：%+v", aircraft.AircraftState)
			}
		})
	}
}

func TestRadioTransferRetargetDoesNotRecheckSortieRange(t *testing.T) {
	state := sandboxState(t)
	plane := state.Aircraft["a2-cv-01-dive_bomber-x1"]
	origin := state.Units[plane.CarrierID].Coord
	target := state.Units["a2-cv-02"]
	target.Coord = coordAtDistance(t, state, origin, 2)
	plane.Status = "transfer"
	plane.TaskID = "radio-transfer-retarget-range"
	plane.TaskKind = "transfer"
	plane.Coord = origin
	plane.Fuel = Fuel{Reserve: ReserveRange}
	plane.RemainingRange = 0
	order := Order{Type: "RETARGET_AIR", TaskID: plane.TaskID, Coord: target.Coord, TargetFleetID: FleetKey(target)}
	if err := ValidateOrder(state, "A", order); err != nil {
		t.Fatalf("既有转场改目标不应重新校验起飞航程：%v", err)
	}
}

func TestRadioGroundRecallDisarmsAutomaticCycle(t *testing.T) {
	state := sandboxState(t)
	aircraft := &AirfieldAirUnit{AircraftState: AircraftState{ID: "ground-radio-cycle", Faction: "A", Kind: "recon", Status: "recon", TaskID: "ground-radio-cycle-task", TaskKind: "recon", Coord: state.Units["a2-cv-01"].Coord, OnCycle: true, CycleKind: "recon"}}
	state.GroundAir[aircraft.ID] = aircraft
	ApplyRadioOrder(&state, "A", Order{Type: "RECALL_AIR", TaskID: aircraft.TaskID})
	if !aircraft.Returning || aircraft.OnCycle || !aircraft.CycleOptOut {
		t.Fatalf("陆基召回应返航并取消循环：%+v", aircraft.AircraftState)
	}
}

func TestRadioRetargetAndPreviewRejectBlindTarget(t *testing.T) {
	state := sandboxState(t)
	aircraft := state.Aircraft["a2-cv-01-dive_bomber-x1"]
	aircraft.Status = "attack"
	aircraft.TaskID = "radio-blind-target"
	aircraft.TaskKind = "attack"
	aircraft.Coord = state.Units[aircraft.CarrierID].Coord
	order := Order{Type: "RETARGET_AIR", TaskID: aircraft.TaskID, Coord: "0505"}
	if err := ValidateOrder(state, "A", order); err == nil {
		t.Fatal("无线电改目标不能绕过无情报校验")
	}
	if _, err := PreviewStrike(state, "A", aircraft.TaskID, nil, order.Coord, ""); err == nil {
		t.Fatal("在途编队的预估接口也不能绕过无情报校验")
	}
}
