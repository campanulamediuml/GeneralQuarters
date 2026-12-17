package game

import (
	"strings"
	"testing"
)

func armedReconTestState(usFaction string) State {
	doctrines := map[string]string{"A": DoctrineUS, "B": DoctrineJapan}
	if usFaction == "B" {
		doctrines = map[string]string{"A": DoctrineJapan, "B": DoctrineUS}
	}
	return State{
		Turn:        10,
		DayHours:    10,
		TurnsPerDay: 72,
		Year:        1942,
		RNGState:    20260508,
		Doctrines:   doctrines,
		Map:         MapDefinition{Rows: 30, Cols: 30},
		Units:       map[string]*Unit{},
		Aircraft:    map[string]*AirUnit{},
		Airfields:   map[string]*Airfield{},
		GroundAir:   map[string]*AirfieldAirUnit{},
		Contacts:    map[string]map[string]*FleetContact{},
	}
}

func armedReconTestDeck() *FlightDeck {
	return &FlightDeck{
		Length:     6,
		BaseLength: 6,
		Elevators:  []*AircraftElevator{{ID: "el-1", Capacity: 1}, {ID: "el-2", Capacity: 1}},
	}
}

func TestArmedDiveBomberReconLoadoutAndRadiusRules(t *testing.T) {
	state := armedReconTestState("A")
	carrier := &Unit{
		ID: "us-cv", Faction: "A", Name: "约克城", Type: "CV", Coord: "1010",
		FleetID: "tf17", FleetName: "TF17", Strength: 4,
		Card: ShipCard{Aircraft: 4, HangarCapacity: 10, DeckCapacity: 6, ElevatorCount: 2},
		Deck: armedReconTestDeck(),
	}
	jpCarrier := &Unit{
		ID: "jp-cv", Faction: "B", Name: "翔鹤", Type: "CV", Coord: "1020",
		FleetID: "kido", FleetName: "机动部队", Strength: 4,
		Card: ShipCard{Aircraft: 1, HangarCapacity: 10, DeckCapacity: 6, ElevatorCount: 2},
		Deck: armedReconTestDeck(),
	}
	state.Units[carrier.ID] = carrier
	state.Units[jpCarrier.ID] = jpCarrier

	sbdDefault := &AirUnit{
		AircraftState: AircraftState{
			ID: "us-sbd-default", Faction: "A", Model: "SBD-3 无畏", Kind: "dive_bomber",
			Status: "hangar", Strength: 4, BaseRange: 12, MaxRange: 12, AntiShip: 3, AntiGround: 3, BombCapable: true,
		},
		CarrierID: carrier.ID,
	}
	sbdArmed := &AirUnit{
		AircraftState: AircraftState{
			ID: "us-sbd-armed", Faction: "A", Model: "SBD-3 无畏", Kind: "dive_bomber",
			Status: "hangar", Strength: 4, BaseRange: 12, MaxRange: 12, AntiShip: 3, AntiGround: 3, BombCapable: true,
		},
		CarrierID: carrier.ID,
	}
	sbdHeavy := &AirUnit{
		AircraftState: AircraftState{
			ID: "us-sbd-heavy", Faction: "A", Model: "SBD-3 无畏", Kind: "dive_bomber",
			Status: "hangar", Strength: 4, BaseRange: 12, MaxRange: 12, AntiShip: 3, AntiGround: 3, BombCapable: true,
		},
		CarrierID: carrier.ID,
	}
	tbfArmed := &AirUnit{
		AircraftState: AircraftState{
			ID: "us-tbf-armed", Faction: "A", Model: "TBF 复仇者", Kind: "torpedo_bomber",
			Status: "hangar", Strength: 4, BaseRange: 12, MaxRange: 12, AntiShip: 3, AntiGround: 2, BombCapable: true, TorpedoCapable: true,
		},
		CarrierID: carrier.ID,
	}
	d3aArmed := &AirUnit{
		AircraftState: AircraftState{
			ID: "jp-d3a-armed", Faction: "B", Model: "九九舰爆", Kind: "dive_bomber",
			Status: "hangar", Strength: 4, BaseRange: 12, MaxRange: 12, AntiShip: 3, AntiGround: 3, BombCapable: true,
		},
		CarrierID: jpCarrier.ID,
	}
	for _, a := range []*AirUnit{sbdDefault, sbdArmed, sbdHeavy, tbfArmed, d3aArmed} {
		state.Aircraft[a.ID] = a
	}

	// 1. 默认分配侦察仍挂纯副油箱，搜索半径 = round(12*1.5)/2 = 9。
	ApplyAirOrder(&state, Order{Type: "LAUNCH_RECON", AircraftID: sbdDefault.ID, Heading: "E", SectorWidth: 60})
	if sbdDefault.Loadout != LoadoutTank {
		t.Fatalf("默认侦察应挂纯副油箱，实际 %s", sbdDefault.Loadout)
	}
	if sbdDefault.ReconRadius != 9 {
		t.Fatalf("纯副油箱侦察半径应为 9，实际 %d", sbdDefault.ReconRadius)
	}

	// 2. 机库手动选 bomb+tank 再派侦察：保留 bomb+tank，不报挂载错配，半径 = round(12*1.3)/2 = 8。
	ApplyLoadoutOrder(&state, Order{Type: "SET_LOADOUT", AircraftID: sbdArmed.ID, Loadout: string(LoadoutBombTank)})
	if got := VisibleAviation(state, "A").Carriers[0]; len(got.Aircraft) > 0 {
		for _, view := range got.Aircraft {
			if view.ID == sbdArmed.ID && view.ReconRadiusLimit != 8 {
				t.Fatalf("带弹侦察投影半径应为 8，实际 %d", view.ReconRadiusLimit)
			}
		}
	}
	events := ApplyAirOrder(&state, Order{Type: "LAUNCH_RECON", AircraftID: sbdArmed.ID, Heading: "E", SectorWidth: 60})
	for _, ev := range events {
		if ev.Type == "air_loadout_mismatch" {
			t.Fatalf("美军俯冲轰炸机挂 bomb+tank 侦察不应报挂载错配：%s", ev.Text)
		}
	}
	if sbdArmed.Loadout != LoadoutBombTank || !sbdArmed.LoadoutManual {
		t.Fatalf("美军带弹侦察应保留 bomb+tank 手动挂载，实际 loadout=%s manual=%v", sbdArmed.Loadout, sbdArmed.LoadoutManual)
	}
	if sbdArmed.ReconRadius != 8 {
		t.Fatalf("带弹侦察半径应为 8，实际 %d", sbdArmed.ReconRadius)
	}

	// 3. 重型炸弹、非俯冲轰炸机、日军俯冲轰炸机挂弹侦察均仍视作挂载错配。
	ApplyLoadoutOrder(&state, Order{Type: "SET_LOADOUT", AircraftID: sbdHeavy.ID, Loadout: string(LoadoutBomb)})
	if reason := loadoutTaskMismatchFor(state, "A", sbdHeavy.Kind, "recon", StrikeTargetShip, sbdHeavy.Loadout); reason == "" {
		t.Fatalf("重型炸弹不应允许带弹侦察")
	}
	ApplyLoadoutOrder(&state, Order{Type: "SET_LOADOUT", AircraftID: tbfArmed.ID, Loadout: string(LoadoutBombTank)})
	if reason := loadoutTaskMismatchFor(state, "A", tbfArmed.Kind, "recon", StrikeTargetShip, tbfArmed.Loadout); reason == "" {
		t.Fatalf("鱼雷机不应允许带弹侦察")
	}
	ApplyLoadoutOrder(&state, Order{Type: "SET_LOADOUT", AircraftID: d3aArmed.ID, Loadout: string(LoadoutBombTank)})
	if reason := loadoutTaskMismatchFor(state, "B", d3aArmed.Kind, "recon", StrikeTargetShip, d3aArmed.Loadout); reason == "" {
		t.Fatalf("日军俯冲轰炸机不应允许美军特色带弹侦察")
	}
}

func TestArmedReconStrikeSkipsPreCAPAndHeavyAAAndTakesSingleWithdrawalCAP(t *testing.T) {
	state := armedReconTestState("A")
	usCV := &Unit{
		ID: "us-cv", Faction: "A", Name: "企业", Type: "CV", Coord: "1010",
		FleetID: "tf16", FleetName: "TF16", Strength: 4,
		Card: ShipCard{Aircraft: 1, HangarCapacity: 10, DeckCapacity: 6, ElevatorCount: 2},
		Deck: armedReconTestDeck(),
	}
	// 目标舰拥有极高重防空（100）但 0 轻防空：用来验证重防空被彻底跳过。
	jpCV := &Unit{
		ID: "jp-cv", Faction: "B", Name: "瑞凤", Type: "CVL", Coord: "1016",
		FleetID: "jp-main", FleetName: "日军机动部队", Strength: 4,
		Card: ShipCard{HeavyAA: 100, LightAA: 0, DamageControl: 4, SpeedClass: "normal"},
	}
	state.Units[usCV.ID] = usCV
	state.Units[jpCV.ID] = jpCV

	// 布置两组极强敌方 CAP 在目标上空，确认不会在投弹前拦截 SBD，且投弹后只随机抽一架进行撤离截击。
	cap1 := &AirUnit{
		AircraftState: AircraftState{
			ID: "jp-cap-1", Faction: "B", Model: "零战二一型", Kind: "fighter",
			Status: "cap", Strength: 4, AirCombat: 15, Skill: "ace",
			Coord: jpCV.Coord, PatrolCoord: jpCV.Coord, TaskID: "cap-grp-1", TaskKind: "cap",
			Fuel: Fuel{Internal: 10, Reserve: 4}, MaxRange: 10, RemainingRange: 10,
		},
		CarrierID: jpCV.ID,
		Launched:  true,
	}
	cap2 := &AirUnit{
		AircraftState: AircraftState{
			ID: "jp-cap-2", Faction: "B", Model: "零战二一型", Kind: "fighter",
			Status: "cap", Strength: 4, AirCombat: 15, Skill: "ace",
			Coord: jpCV.Coord, PatrolCoord: jpCV.Coord, TaskID: "cap-grp-2", TaskKind: "cap",
			Fuel: Fuel{Internal: 10, Reserve: 4}, MaxRange: 10, RemainingRange: 10,
		},
		CarrierID: jpCV.ID,
		Launched:  true,
	}
	sbd := &AirUnit{
		AircraftState: AircraftState{
			ID: "us-sbd-1", Faction: "A", Model: "SBD-3 无畏", Kind: "dive_bomber",
			Status: "recon", Strength: 4, BaseRange: 12, AntiShip: 3, AntiGround: 3, AirCombat: 1, BombCapable: true,
			Loadout: LoadoutBombTank, LoadoutManual: true,
			Coord: jpCV.Coord, OriginCoord: usCV.Coord, Heading: "E", SectorWidth: 60, ReconRadius: 8,
			TrackingFleetID: jpCV.FleetID,
			// 距离母舰 6 hex，当前剩余 7，本回合原地跟踪耗 1 油降至 6 <= 6，触发返航前带弹侦察突袭。
			Fuel: Fuel{Tank: 0, Internal: 7, Reserve: 4}, MaxRange: 16, RemainingRange: 7,
		},
		CarrierID: usCV.ID,
		Launched:  true,
	}
	state.Aircraft[cap1.ID] = cap1
	state.Aircraft[cap2.ID] = cap2
	state.Aircraft[sbd.ID] = sbd

	events := advanceRecon(&state, sbd)

	hasStrikeEvent := false
	for _, ev := range events {
		if ev.Type == "armed_recon_strike" {
			hasStrikeEvent = true
		}
	}
	if !hasStrikeEvent {
		t.Fatalf("返航余量到达时应触发带弹侦察突袭，实际事件：%v", events)
	}
	if len(state.AirCombats) != 1 {
		t.Fatalf("应生成 1 份带弹侦察空袭报告，实际 %d", len(state.AirCombats))
	}
	report := state.AirCombats[0]
	if report.AAHits != 0 {
		t.Fatalf("应跳过重防空（且轻防空为0），预期 AAHits=0，实际 %d", report.AAHits)
	}
	if report.BombAttempts != 3 {
		t.Fatalf("应跳过前段 CAP 先完成全部 3 次俯冲投弹，实际 BombAttempts=%d", report.BombAttempts)
	}
	if report.DefenderCount != 1 {
		t.Fatalf("撤离阶段应随机抽取 1 个 CAP 算子进行 1v1，实际 %d", report.DefenderCount)
	}
	if surviving := state.Aircraft[sbd.ID]; surviving != nil {
		if !surviving.Bombed || !surviving.Returning || surviving.TrackingFleetID != "" {
			t.Fatalf("幸存带弹侦察机应已完成投弹并返航：bombed=%v returning=%v tracking=%q", surviving.Bombed, surviving.Returning, surviving.TrackingFleetID)
		}
	}
}

func TestArmedReconWithdrawalCAPUsesDisadvantage(t *testing.T) {
	previous := pilotTriggerRate
	pilotTriggerRate = 100
	t.Cleanup(func() { pilotTriggerRate = previous })

	run := func(seed uint64, armedRecon bool) *AirUnit {
		state := armedReconTestState("A")
		state.RNGState = seed
		attacker := &AirUnit{AircraftState: AircraftState{ID: "sbd", Faction: "A", Kind: "dive_bomber", Status: "recon", AirCombat: 1, Strength: 2, Skill: PilotRegular, Loadout: LoadoutBombTank}}
		cap := &AirUnit{AircraftState: AircraftState{ID: "zero", Faction: "B", Kind: "fighter", Status: "cap", AirCombat: 3, Strength: 1, Skill: PilotAce}}
		state.Aircraft[attacker.ID] = attacker
		state.Aircraft[cap.ID] = cap
		if armedRecon {
			resolveArmedReconWithdrawalDogfight(&state, []*AirUnit{attacker}, []*AirUnit{cap}, &AirCombatReport{})
		} else {
			resolveWithdrawalDogfight(&state, []*AirUnit{attacker}, []*AirUnit{cap}, &AirCombatReport{})
		}
		return state.Aircraft[attacker.ID]
	}

	for seed := uint64(1); seed <= 256; seed++ {
		normal := run(seed, false)
		armed := run(seed, true)
		normalHit := normal == nil || normal.Returning
		armedHit := armed == nil || armed.Returning
		if normalHit && !armedHit {
			return
		}
	}
	t.Fatal("带弹侦察撤离截击应强制 CAP 使用双骰劣势")
}

func TestArmedReconStrikeTakesLightAA(t *testing.T) {
	state := armedReconTestState("A")
	usCV := &Unit{
		ID: "us-cv", Faction: "A", Name: "企业", Type: "CV", Coord: "1010",
		FleetID: "tf16", FleetName: "TF16", Strength: 4,
		Card: ShipCard{Aircraft: 1, HangarCapacity: 10, DeckCapacity: 6, ElevatorCount: 2},
		Deck: armedReconTestDeck(),
	}
	// 极高轻防空确保轻防空在带弹侦察突袭中生效。
	jpShip := &Unit{
		ID: "jp-cl", Faction: "B", Name: "五十铃", Type: "CL", Coord: "1016",
		FleetID: "jp-escort", FleetName: "护卫队", Strength: 3,
		Card: ShipCard{HeavyAA: 0, LightAA: 200, DamageControl: 4, SpeedClass: "fast"},
	}
	state.Units[usCV.ID] = usCV
	state.Units[jpShip.ID] = jpShip

	sbd := &AirUnit{
		AircraftState: AircraftState{
			ID: "us-sbd-laa", Faction: "A", Model: "SBD-3 无畏", Kind: "dive_bomber",
			Status: "recon", Strength: 1, BaseRange: 12, AntiShip: 3, AntiGround: 3, BombCapable: true,
			Loadout: LoadoutBombTank, LoadoutManual: true,
			Coord: jpShip.Coord, OriginCoord: usCV.Coord, Heading: "E", SectorWidth: 60, ReconRadius: 8,
			TrackingFleetID: jpShip.FleetID,
			Fuel:            Fuel{Tank: 0, Internal: 7, Reserve: 4}, MaxRange: 16, RemainingRange: 7,
		},
		CarrierID: usCV.ID,
		Launched:  true,
	}
	state.Aircraft[sbd.ID] = sbd

	advanceRecon(&state, sbd)
	if len(state.AirCombats) != 1 || state.AirCombats[0].AAHits == 0 {
		t.Fatalf("带弹侦察应正常吃轻防空判定，预期 AAHits > 0，实际 combats=%+v", state.AirCombats)
	}
}

func TestArmedReconDoesNotStrikeWhenDrivenOffByCAP(t *testing.T) {
	state := armedReconTestState("A")
	usCV := &Unit{
		ID: "us-cv", Faction: "A", Name: "大黄蜂", Type: "CV", Coord: "1010",
		FleetID: "tf17", FleetName: "TF17", Strength: 4,
		Card: ShipCard{Aircraft: 1, HangarCapacity: 10, DeckCapacity: 6, ElevatorCount: 2},
		Deck: armedReconTestDeck(),
	}
	jpCV := &Unit{
		ID: "jp-cv", Faction: "B", Name: "翔鹤", Type: "CV", Coord: "1016",
		FleetID: "jp-main", FleetName: "日军机动部队", Strength: 4,
		Card: ShipCard{HeavyAA: 0, LightAA: 0, DamageControl: 4, SpeedClass: "fast"},
	}
	state.Units[usCV.ID] = usCV
	state.Units[jpCV.ID] = jpCV

	// 模拟被 CAP 击退（Returning=true, TrackingFleetID=""，即使尚在目标同格且未投弹也不得再触发投弹）。
	sbd := &AirUnit{
		AircraftState: AircraftState{
			ID: "us-sbd-driven-off", Faction: "A", Model: "SBD-3 无畏", Kind: "dive_bomber",
			Status: "recon", Strength: 4, BaseRange: 12, AntiShip: 3, AntiGround: 3, BombCapable: true,
			Loadout: LoadoutBombTank, LoadoutManual: true,
			Coord: jpCV.Coord, OriginCoord: usCV.Coord, Heading: "E", SectorWidth: 60, ReconRadius: 8,
			Returning: true, TrackingFleetID: "", Maintenance: 1,
			Fuel: Fuel{Tank: 0, Internal: 6, Reserve: 4}, MaxRange: 16, RemainingRange: 6,
		},
		CarrierID: usCV.ID,
		Launched:  true,
	}
	state.Aircraft[sbd.ID] = sbd

	events := advanceRecon(&state, sbd)
	for _, ev := range events {
		if ev.Type == "armed_recon_strike" {
			t.Fatalf("被 CAP 击退的侦察机不应触发带弹侦察突袭")
		}
	}
	if sbd.Bombed || len(state.AirCombats) != 0 {
		t.Fatalf("被 CAP 击退后不应投弹：bombed=%v combats=%d", sbd.Bombed, len(state.AirCombats))
	}
}

func TestGroundArmedDiveBomberReconStrikeAndCycleRetention(t *testing.T) {
	state := armedReconTestState("A")
	af := &Airfield{
		ID: "henderson", Faction: "A", Name: "亨德森机场", Coord: "1010",
		Runways: 2, Strength: 4, MaxStrength: 4, HangarCapacity: 20,
	}
	state.Airfields[af.ID] = af
	jpShip := &Unit{
		ID: "jp-dd", Faction: "B", Name: "晓", Type: "DD", Coord: "1015",
		FleetID: "tokyo-express", FleetName: "东京快车", Strength: 2,
		Card: ShipCard{HeavyAA: 50, LightAA: 0, DamageControl: 3, SpeedClass: "fast"},
	}
	state.Units[jpShip.ID] = jpShip

	sb2u := &AirfieldAirUnit{
		AircraftState: AircraftState{
			ID: "us-sb2u-1", Faction: "A", Model: "SB2U-3 辩护者", Kind: "dive_bomber",
			Status: "hangar", Strength: 4, BaseRange: 10, MaxRange: 15, ReconRadiusLimit: 7,
			AntiShip: 3, AntiGround: 3, BombCapable: true,
		},
		AirfieldID: af.ID,
	}
	state.GroundAir[sb2u.ID] = sb2u

	// 手动挂 bomb+tank 并分派机场侦察（航程 round(10*1.3)=13，搜索半径=6）。
	ApplyLoadoutOrder(&state, Order{Type: "SET_LOADOUT", AircraftID: sb2u.ID, Loadout: string(LoadoutBombTank)})
	events := ApplyGroundAirOrder(&state, Order{Type: "LAUNCH_RECON", AircraftID: sb2u.ID, Heading: "E", SectorWidth: 60})
	for _, ev := range events {
		if ev.Type == "air_loadout_mismatch" {
			t.Fatalf("陆基美军俯冲轰炸机带弹侦察不应报挂载错配：%s", ev.Text)
		}
	}
	if sb2u.Loadout != LoadoutBombTank || sb2u.ReconRadius != 6 {
		t.Fatalf("陆基 SB2U 带弹侦察应保留 bomb+tank 且半径为 6，实际 loadout=%s radius=%d", sb2u.Loadout, sb2u.ReconRadius)
	}

	// 模拟已升空跟踪敌舰队到返航余量（距离 5，剩余 6 耗 1 → 5 <= 5）。
	sb2u.Status = "recon"
	sb2u.Coord = jpShip.Coord
	sb2u.OriginCoord = af.Coord
	sb2u.TrackingFleetID = jpShip.FleetID
	sb2u.OnCycle = true
	sb2u.Fuel = Fuel{Tank: 0, Internal: 6, Reserve: 4}
	sb2u.RemainingRange = 6

	strikeEvents := advanceGroundRecon(&state, sb2u)
	found := false
	for _, ev := range strikeEvents {
		if ev.Type == "armed_recon_strike" {
			found = true
		}
	}
	if !found {
		t.Fatalf("陆基 SB2U 返航前应触发带弹侦察突袭，实际事件：%v", strikeEvents)
	}
	if len(state.AirCombats) != 1 || state.AirCombats[0].BombAttempts != 3 || state.AirCombats[0].AAHits != 0 {
		t.Fatalf("陆基带弹侦察应跳过重防空并完成 3 次投弹：combats=%+v", state.AirCombats)
	}
	if !sb2u.Bombed || !sb2u.Returning || sb2u.TrackingFleetID != "" {
		t.Fatalf("陆基带弹侦察投弹后应标记 Bombed 并返航：bombed=%v returning=%v tracking=%q", sb2u.Bombed, sb2u.Returning, sb2u.TrackingFleetID)
	}
	if sb2u.Range() <= 5 {
		t.Fatalf("投弹后应获得 20%% 轻载航程加成（预期 > 5），实际 %d", sb2u.Range())
	}

	// 验证陆基循环重启保留 bomb+tank。
	rememberGroundCycleParams(sb2u, string(MissionRecon))
	sb2u.Status = "hangar"
	sb2u.Coord = af.Coord
	applyGroundLoadoutChoice(sb2u, LoadoutNone)
	sb2u.LoadoutManual = false
	restartCycledGroundTask(&state, sb2u)
	if sb2u.Loadout != LoadoutBombTank || !sb2u.LoadoutManual || sb2u.ReconRadius != 6 || sb2u.Bombed {
		t.Fatalf("陆基侦察循环重启应保持 bomb+tank 与半径 6 且清空 Bombed：loadout=%s manual=%v radius=%d bombed=%v",
			sb2u.Loadout, sb2u.LoadoutManual, sb2u.ReconRadius, sb2u.Bombed)
	}
}

func TestCarrierArmedReconCycleRetention(t *testing.T) {
	state := armedReconTestState("A")
	carrier := &Unit{
		ID: "us-cv", Faction: "A", Name: "埃塞克斯", Type: "CV", Coord: "1010",
		FleetID: "tf58", FleetName: "TF58", Strength: 5,
		Card: ShipCard{Aircraft: 1, HangarCapacity: 18, DeckCapacity: 8, ElevatorCount: 3},
		Deck: armedReconTestDeck(),
	}
	state.Units[carrier.ID] = carrier

	sb2c := &AirUnit{
		AircraftState: AircraftState{
			ID: "us-sb2c-1", Faction: "A", Model: "SB2C-4 地狱俯冲者", Kind: "dive_bomber",
			Status: "recon", Strength: 4, BaseRange: 14, MaxRange: 18,
			AntiShip: 4, AntiGround: 4, BombCapable: true,
			Loadout: LoadoutBombTank, LoadoutManual: true, Bombed: true,
			TaskID: "recon-1", TaskKind: "recon", Heading: "W", SectorWidth: 60, OnCycle: true,
		},
		CarrierID: carrier.ID,
	}
	state.Aircraft[sb2c.ID] = sb2c

	// 模拟着舰回机库（清空当前挂载）后再循环重启。
	rememberCycleParams(sb2c, string(MissionRecon))
	resetRecoveredAircraftLoadout(sb2c)
	sb2c.Status = "hangar"
	sb2c.Coord = carrier.Coord

	restartCycledTask(&state, sb2c)
	wantRadius := SortieBaseRange(14, LoadoutBombTank) / 2
	if sb2c.Loadout != LoadoutBombTank || !sb2c.LoadoutManual || sb2c.Bombed || sb2c.ReconRadius != wantRadius {
		t.Fatalf("舰载 SB2C 侦察循环重启应保持 bomb+tank 与半径 %d 且清空 Bombed：loadout=%s manual=%v radius=%d bombed=%v",
			wantRadius, sb2c.Loadout, sb2c.LoadoutManual, sb2c.ReconRadius, sb2c.Bombed)
	}
}

func TestReturningArmedReconStrikesUntrackedFleetAndRevealsLevel4(t *testing.T) {
	state := armedReconTestState("A")
	usCV := &Unit{
		ID: "us-cv", Faction: "A", Name: "约克城", Type: "CV", Coord: "1010",
		FleetID: "tf17", FleetName: "TF17", Strength: 5,
		Card: ShipCard{Aircraft: 2, HangarCapacity: 18, DeckCapacity: 8, ElevatorCount: 3},
		Deck: armedReconTestDeck(),
	}
	jpTrs := &Unit{
		ID: "jp-trs", Faction: "B", Name: "运输船", Type: "TRS", Coord: "1015",
		FleetID: "jp-lone", FleetName: "落单运输队", Strength: 4,
		Card: ShipCard{HeavyAA: 99, LightAA: 0, DamageControl: 2, SpeedClass: "slow"},
	}
	state.Units[usCV.ID] = usCV
	state.Units[jpTrs.ID] = jpTrs

	// 两架正常返航（未受伤、未被 CAP 击退、未投弹）的带弹 SBD 途经落单敌舰队。
	makeSBD := func(id string) *AirUnit {
		return &AirUnit{
			AircraftState: AircraftState{
				ID: id, Faction: "A", Model: "SBD-3 无畏", Kind: "dive_bomber",
				Status: "recon", Strength: 4, BaseRange: 12, AntiShip: 3, AntiGround: 3, BombCapable: true,
				Loadout: LoadoutBombTank, LoadoutManual: true,
				Coord: "1015", OriginCoord: usCV.Coord, Heading: "E", SectorWidth: 60, ReconRadius: 8, ReconDistance: 5,
				Returning: true, TrackingFleetID: "",
				Fuel: Fuel{Tank: 0, Internal: 6, Reserve: 4}, MaxRange: 16, RemainingRange: 6,
			},
			CarrierID: usCV.ID,
			Launched:  true,
		}
	}
	sbd1 := makeSBD("us-sbd-ret-1")
	sbd2 := makeSBD("us-sbd-ret-2")
	state.Aircraft[sbd1.ID] = sbd1
	state.Aircraft[sbd2.ID] = sbd2

	struck := false
	for seed := uint64(1); seed <= 60; seed++ {
		st := state
		st.RNGState = seed
		st.Contacts = map[string]map[string]*FleetContact{}
		st.AirCombats = nil
		a1 := *sbd1
		a2 := *sbd2
		uTrs := *jpTrs
		st.Units = map[string]*Unit{usCV.ID: usCV, jpTrs.ID: &uTrs}
		st.Aircraft = map[string]*AirUnit{a1.ID: &a1, a2.ID: &a2}

		events1 := advanceRecon(&st, &a1)
		hit1 := false
		for _, ev := range events1 {
			if ev.Type == "armed_recon_strike" && strings.Contains(ev.Text, "返航途中发现") {
				hit1 = true
			}
		}
		if !hit1 {
			continue
		}
		struck = true
		if !a1.Bombed || !a1.Returning {
			t.Fatalf("返航顺手突袭后应标记 Bombed 并保持 Returning：bombed=%v returning=%v", a1.Bombed, a1.Returning)
		}
		if a1.Range() <= 6 {
			t.Fatalf("投弹后应获得轻载 +20%% 航程加成（预期 > 6），实际 %d", a1.Range())
		}
		contact := st.Contacts["A"][jpTrs.FleetID]
		if contact == nil || contact.Level != 4 {
			t.Fatalf("带弹侦察顺手突袭应瞬间点亮目标 4 级情报，实际 %+v", contact)
		}
		if len(st.AirCombats) != 1 || st.AirCombats[0].AAHits != 0 {
			t.Fatalf("应跳过 99 重防空并记录 1 份战报：%+v", st.AirCombats)
		}

		// 同回合第二架返航 SBD 路过同一支舰队，不得重复排队白嫖突袭。
		events2 := advanceRecon(&st, &a2)
		for _, ev := range events2 {
			if ev.Type == "armed_recon_strike" {
				t.Fatalf("同回合同一格落单舰队不应被第二架返航带弹侦察重复突袭：%s", ev.Text)
			}
		}
		if a2.Bombed {
			t.Fatal("第二架返航带弹侦察机不应在同回合重复投弹")
		}
		break
	}
	if !struck {
		t.Fatal("60 个种子内未触发正常返航带弹侦察顺手突袭")
	}
}

func TestReturningArmedReconDoesNotStrikeAlreadyTrackedFleet(t *testing.T) {
	state := armedReconTestState("A")
	usCV := &Unit{
		ID: "us-cv", Faction: "A", Name: "约克城", Type: "CV", Coord: "1010",
		FleetID: "tf17", FleetName: "TF17", Strength: 5,
		Card: ShipCard{Aircraft: 2, HangarCapacity: 18, DeckCapacity: 8, ElevatorCount: 3},
		Deck: armedReconTestDeck(),
	}
	jpCV := &Unit{
		ID: "jp-cv", Faction: "B", Name: "翔鹤", Type: "CV", Coord: "1015",
		FleetID: "jp-main", FleetName: "机动部队", Strength: 5,
		Card: ShipCard{HeavyAA: 0, LightAA: 0, DamageControl: 4, SpeedClass: "fast"},
	}
	state.Units[usCV.ID] = usCV
	state.Units[jpCV.ID] = jpCV

	tracker := &AirUnit{
		AircraftState: AircraftState{
			ID: "us-tracker", Faction: "A", Model: "SBD-3 无畏", Kind: "dive_bomber",
			Status: "recon", Strength: 4, Coord: jpCV.Coord, TrackingFleetID: jpCV.FleetID,
			Fuel: Fuel{Internal: 10},
		},
		CarrierID: usCV.ID,
		Launched:  true,
	}
	returningSBD := &AirUnit{
		AircraftState: AircraftState{
			ID: "us-sbd-ret", Faction: "A", Model: "SBD-3 无畏", Kind: "dive_bomber",
			Status: "recon", Strength: 4, BaseRange: 12, AntiShip: 3, AntiGround: 3, BombCapable: true,
			Loadout: LoadoutBombTank, LoadoutManual: true,
			Coord: jpCV.Coord, OriginCoord: usCV.Coord, Heading: "E", SectorWidth: 60, ReconRadius: 8, ReconDistance: 5,
			Returning: true, TrackingFleetID: "",
			Fuel: Fuel{Tank: 0, Internal: 6, Reserve: 4}, MaxRange: 16, RemainingRange: 6,
		},
		CarrierID: usCV.ID,
		Launched:  true,
	}
	for seed := uint64(1); seed <= 30; seed++ {
		st := state
		st.RNGState = seed
		st.AirCombats = nil
		tr := *tracker
		ret := *returningSBD
		st.Aircraft = map[string]*AirUnit{tr.ID: &tr, ret.ID: &ret}
		events := advanceRecon(&st, &ret)
		for _, ev := range events {
			if ev.Type == "armed_recon_strike" {
				t.Fatalf("已被友军跟踪的舰队不应被其他返航带弹侦察机顺手排队突袭：%s", ev.Text)
			}
		}
		if ret.Bombed {
			t.Fatal("目标已被跟踪时返航机不应投弹")
		}
	}
}

func TestGroundReturningArmedReconStrikesUntrackedFleetAndRevealsLevel4(t *testing.T) {
	state := armedReconTestState("A")
	af := &Airfield{
		ID: "henderson", Faction: "A", Name: "亨德森机场", Coord: "1010",
		Runways: 2, Strength: 10, MaxStrength: 10, HangarCapacity: 20,
	}
	state.Airfields[af.ID] = af
	jpDD := &Unit{
		ID: "jp-dd", Faction: "B", Name: "晓", Type: "DD", Coord: "1015",
		FleetID: "tokyo-express", FleetName: "东京快车", Strength: 3,
		Card: ShipCard{HeavyAA: 80, LightAA: 0, DamageControl: 2, SpeedClass: "fast"},
	}
	state.Units[jpDD.ID] = jpDD

	sb2u := &AirfieldAirUnit{
		AircraftState: AircraftState{
			ID: "us-sb2u-ret", Faction: "A", Model: "SB2U-3 辩护者", Kind: "dive_bomber",
			Status: "recon", Strength: 4, BaseRange: 10, MaxRange: 13, RemainingRange: 6,
			AntiShip: 3, AntiGround: 3, BombCapable: true,
			Loadout: LoadoutBombTank, LoadoutManual: true,
			Coord: "1015", OriginCoord: af.Coord, Heading: "E", SectorWidth: 60, ReconRadius: 6, ReconDistance: 5,
			Returning: true, TrackingFleetID: "",
			Fuel: Fuel{Tank: 0, Internal: 6, Reserve: 3},
		},
		AirfieldID: af.ID,
	}
	struck := false
	for seed := uint64(1); seed <= 60; seed++ {
		st := state
		st.RNGState = seed
		st.Contacts = map[string]map[string]*FleetContact{}
		st.AirCombats = nil
		g := *sb2u
		u := *jpDD
		st.Units = map[string]*Unit{jpDD.ID: &u}
		st.GroundAir = map[string]*AirfieldAirUnit{g.ID: &g}
		events := advanceGroundRecon(&st, &g)
		for _, ev := range events {
			if ev.Type == "armed_recon_strike" {
				struck = true
			}
		}
		if !struck {
			continue
		}
		if !g.Bombed || !g.Returning {
			t.Fatalf("陆基返航带弹侦察突袭后应标记 Bombed 并保持 Returning：bombed=%v returning=%v", g.Bombed, g.Returning)
		}
		if c := st.Contacts["A"][jpDD.FleetID]; c == nil || c.Level != 4 {
			t.Fatalf("陆基返航顺手突袭应瞬间点亮 4 级情报，实际 %+v", c)
		}
		break
	}
	if !struck {
		t.Fatal("60 个种子内未触发陆基正常返航带弹侦察顺手突袭")
	}
}
