package game

import (
	"math"
	"testing"
)

// 6.3 非装甲航母的甲板摧毁独立判定；装甲航母没有这次独立判定。
func TestDeckDestroyIndependentFromDeckDamage(t *testing.T) {
	destroyedNormal, destroyedArmored := 0, 0
	const trials = 2000
	for seed := uint64(1); seed <= trials; seed++ {
		for _, armored := range []bool{false, true} {
			state := State{
				Doctrines: map[string]string{"B": "japan"},
				Units: map[string]*Unit{
					"cv": {ID: "cv", Faction: "B", Type: "CV", Strength: 6, MaxStrength: 6, Card: ShipCard{DamageControl: 10, ArmoredCarrier: armored}},
				},
				RNGState: seed * 10007,
			}
			applyGunOrBombHit(&state, Hit{TargetID: "cv", Cause: HitBomb})
			if EnsureDamage(state.Units["cv"]).DeckDestroyed {
				if armored {
					destroyedArmored++
				} else {
					destroyedNormal++
				}
			}
		}
	}
	rateNormal := float64(destroyedNormal) / trials
	rateArmored := float64(destroyedArmored) / trials
	if rateNormal < 0.085 || rateNormal > 0.115 {
		t.Fatalf("日军普通航母甲板摧毁应独立接近 10%%，实际 %.2f%%", rateNormal*100)
	}
	if rateArmored != 0 {
		t.Fatalf("日军装甲航母不应进行独立甲板摧毁判定，实际 %.2f%%", rateArmored*100)
	}
}

// 9.7 美军航母轻防空仅合并所属同一舰队，不借同格其他己方舰队。
func TestCarrierLightAAOnlyMergesSameFleet(t *testing.T) {
	state := State{
		Doctrines: map[string]string{"A": "us"},
		Units: map[string]*Unit{
			"cv":       {ID: "cv", FleetID: "tf-1", Faction: "A", Type: "CV", Coord: "0101", Card: ShipCard{LightAA: 3}},
			"dd-same":  {ID: "dd-same", FleetID: "tf-1", Faction: "A", Type: "DD", Coord: "0101", Card: ShipCard{LightAA: 4}},
			"ca-other": {ID: "ca-other", FleetID: "tf-2", Faction: "A", Type: "CA", Coord: "0101", Card: ShipCard{LightAA: 12}},
		},
	}
	if got := carrierLightAABoost(state, state.Units["cv"]); got != 4 {
		t.Fatalf("美军航母轻防空只应合并本舰队最高值 4，不应借其他舰队的 12：got=%.1f", got)
	}
}

// 9.2 起火目标直接接敌成功（100%），漏油按舰队有无加一次 +50%。
func TestEngageFireAutoSucceedsAndOilLeakCountsOncePerFleet(t *testing.T) {
	state := State{
		Map: MapDefinition{
			Rows: 5, Cols: 5,
			Cells: []MapCell{{Coord: "0202", Terrain: "sea", Weather: "storm"}},
		},
		Units: map[string]*Unit{
			"b1": {ID: "b1", FleetID: "F-B", Faction: "B", Type: "DD", Coord: "0202", Strength: 2, Damage: &ShipDamage{Fire: "burning"}},
		},
	}
	atk := []*AirUnit{{AircraftState: AircraftState{ID: "a1", Faction: "A", Coord: "0203"}}}
	if got := engageChanceAgainstFleet(state, "A", "0203", "F-B", "0202", atk); got != 100 {
		t.Fatalf("有起火舰船在风暴下也应直接 100%% 接敌成功，实际 %.1f%%", got)
	}

	// 两艘漏油 DD，风暴下 100*0.2=20 + 漏油一次 50 + 2艘DD 2 + 1算子 5 = 77（而非两艘漏油累加到 100）。
	state.Units["b1"].Damage = &ShipDamage{OilLeak: true}
	state.Units["b2"] = &Unit{ID: "b2", FleetID: "F-B", Faction: "B", Type: "DD", Coord: "0202", Strength: 2, Damage: &ShipDamage{OilLeak: true}}
	got := engageChanceAgainstFleet(state, "A", "0203", "F-B", "0202", atk)
	if math.Abs(got-77) > 0.01 {
		t.Fatalf("漏油应按舰队计一次 +50%%（期望 77%%），实际 %.1f%%", got)
	}
}

// 9.2 陆基攻击编队与舰载一致：相距 1 hex 触发接敌；下回合只进入目标上空，再下回合才空袭（规则书 11.2）。
func TestGroundStrikeEngagesAtOneHexEntersThenStrikes(t *testing.T) {
	state := sandboxState(t)
	state.RNGState = 7
	af := state.Airfields["af-b-sentry"]
	if af == nil {
		t.Fatal("缺少测试机场")
	}
	// TG-A 在 0202；从 0205 出发，第一步飞 2 格到 0203（距 0202 恰好 1 hex）即应停步并接敌。
	plane := &AirfieldAirUnit{
		AircraftState: AircraftState{
			ID: "g-atk", Faction: "B", Model: "G4M", Kind: "torpedo_bomber",
			Status: "attack", TaskID: "gtask", TaskKind: "attack",
			Coord: "0205", OriginCoord: af.Coord, TargetCoord: "0202", TargetFleetID: "TG-A",
			Loadout: LoadoutTorpedo, MaxRange: 20, RemainingRange: 20, AntiShip: 3, Strength: 2,
		},
		AirfieldID: af.ID,
	}
	state.GroundAir = map[string]*AirfieldAirUnit{plane.ID: plane}
	advanceGroundAttack(&state, plane)
	if plane.Coord != "0203" || !plane.Engaged {
		t.Fatalf("陆基编队应在距目标 1 hex（0203）处停步并接敌：coord=%s engaged=%v", plane.Coord, plane.Engaged)
	}
	if len(state.AirCombats) != 0 {
		t.Fatal("相距 1 hex 接敌成功当回合不应直接发起空袭，应等到下回合")
	}
	// 接敌后的下一回合只进入目标上空：挪进目标格、扣 1 点航程，还不空袭。
	before := plane.Range()
	advanceGroundAttack(&state, plane)
	if plane.Coord != "0202" || !plane.Striking || plane.Range() != before-1 {
		t.Fatalf("接敌后下一回合应进入目标上空并扣 1 点航程：coord=%s striking=%v range=%d（之前 %d）", plane.Coord, plane.Striking, plane.Range(), before)
	}
	if len(state.AirCombats) != 0 {
		t.Fatalf("进入目标上空的这一回合不应发起空袭，实际战报数 %d", len(state.AirCombats))
	}
	// 再下一回合才发起空袭。
	advanceGroundAttack(&state, plane)
	if len(state.AirCombats) != 1 {
		t.Fatalf("进入目标上空后的下一回合应结算空袭，实际战报数 %d", len(state.AirCombats))
	}
}

// 7.8 紧急回收（剩余航程 -1 打断航母起飞）与甲板事故（剩余 -2 失败摧毁甲板 1–2 架并暂停作业 1 回合）。
func TestEmergencyRecoveryAndDeckCrashAccident(t *testing.T) {
	state := sandboxState(t)
	carrier := state.Units["b-cv-01"]
	carrier.Deck.Operation = "launch"
	carrier.Deck.Length = 8
	for id, unit := range state.Units {
		if id != carrier.ID && unit.Faction == carrier.Faction && IsCarrier(unit) {
			delete(state.Units, id)
		}
	}
	plane := &AirUnit{
		AircraftState: AircraftState{
			ID: "low-fuel", Faction: "B", Model: "A6M2", Kind: "fighter",
			Status: "recovery", Returning: true, Coord: carrier.Coord,
			Fuel: Fuel{Internal: 0, Reserve: -1}, MaxRange: 10, RemainingRange: -1,
		},
		CarrierID: carrier.ID, OriginCarrierID: carrier.ID, OriginFleetID: FleetKey(carrier),
	}
	state.Aircraft = map[string]*AirUnit{plane.ID: plane}
	// 选一个不会触发 10% 摔毁的种子。
	state.RNGState = 100
	events := advanceAircraftReturn(&state, plane)
	hasEmergency := false
	for _, ev := range events {
		if ev.Type == "emergency_recovery" {
			hasEmergency = true
		}
	}
	if !hasEmergency {
		t.Fatalf("剩余航程 -1 应触发紧急回收打断起飞：%+v", events)
	}
	if carrier.Deck.Operation != "recover" {
		t.Fatalf("紧急回收后航母作业应转为 recover，实际 %q", carrier.Deck.Operation)
	}

	// 甲板事故：剩余航程 -5（100% 失败）撞甲板，摧毁甲板上 1–2 个算子并暂停作业 1 回合。
	state.Aircraft = map[string]*AirUnit{
		"deck-1": {AircraftState: AircraftState{ID: "deck-1", Faction: "B", Status: "deck"}, CarrierID: carrier.ID},
		"deck-2": {AircraftState: AircraftState{ID: "deck-2", Faction: "B", Status: "ready"}, CarrierID: carrier.ID},
		"deck-3": {AircraftState: AircraftState{ID: "deck-3", Faction: "B", Status: "deck"}, CarrierID: carrier.ID},
		"crash": {
			AircraftState: AircraftState{
				ID: "crash", Faction: "B", Model: "D3A1", Kind: "dive_bomber",
				Status: "recovery", Returning: true, Coord: carrier.Coord,
				Fuel: Fuel{Internal: 0, Reserve: -5}, MaxRange: 10, RemainingRange: -5,
			},
			CarrierID: carrier.ID, OriginCarrierID: carrier.ID, OriginFleetID: FleetKey(carrier),
		},
	}
	carrier.Deck.Operation = ""
	events = advanceAircraftReturn(&state, state.Aircraft["crash"])
	if carrier.Deck.AccidentSuspendTurns != 2 {
		t.Fatalf("甲板事故应设置 AccidentSuspendTurns=2（本回合余下+下一整回合），实际 %d", carrier.Deck.AccidentSuspendTurns)
	}
	survivingDeck := len(state.Aircraft)
	if survivingDeck < 1 || survivingDeck > 2 {
		t.Fatalf("甲板原有 3 架，事故应随机摧毁 1–2 架（余 1–2 架），实际余 %d 架", survivingDeck)
	}
	if reason := launchBlockReason(state, carrier); reason == "" {
		t.Fatal("甲板事故暂停期间应禁止起飞")
	}
	if reason := elevatorBlockReason(state, carrier); reason == "" {
		t.Fatal("甲板事故暂停期间应禁止升降机")
	}
}

// 7.3 / 12.1 降落顺序（先备用油后夜间）与备降机场备用油判定 + 7.8 无跑道转场放行。
func TestLandingOrderAndAirfieldDivertReserveRisk(t *testing.T) {
	state := sandboxState(t)
	state.Night = true
	carrier := state.Units["a2-cv-01"]
	carrier.Deck.Operation = ""
	plane := &AirUnit{
		AircraftState: AircraftState{
			ID: "dry-night", Faction: "A", Model: "F4F", Kind: "fighter",
			Status: "recovery", Returning: true, Coord: carrier.Coord,
			Fuel: Fuel{Internal: 0, Reserve: -5}, MaxRange: 10, RemainingRange: -5,
		},
		CarrierID: carrier.ID, OriginCarrierID: carrier.ID, OriginFleetID: FleetKey(carrier),
	}
	state.Aircraft = map[string]*AirUnit{plane.ID: plane}
	events := advanceAircraftReturn(&state, plane)
	if len(events) == 0 || events[0].Type != "air_landing_crash" {
		t.Fatalf("夜间且备用油 -5 时应先判定备用油着舰失败，而非夜间摔毁：%+v", events)
	}

	// 备降机场：备用油 -5 必须坠毁，不能绕过备用油判定存活落地。
	af := state.Airfields["af-a-lighthouse"]
	divert := &AirUnit{
		AircraftState: AircraftState{
			ID: "dry-divert", Faction: "A", Model: "SBD", Kind: "dive_bomber",
			Status: "recovery", Returning: true, Coord: af.Coord,
			Fuel: Fuel{Internal: 0, Reserve: -5}, MaxRange: 10, RemainingRange: -5,
		},
		DivertAirfield: af.ID,
	}
	state.Aircraft = map[string]*AirUnit{divert.ID: divert}
	state.GroundAir = map[string]*AirfieldAirUnit{}
	advanceAirfieldDivert(&state, divert)
	if state.GroundAir[divert.ID] != nil || state.Aircraft[divert.ID] != nil {
		t.Fatal("备降机场备用油 -5 应坠毁，不应落地存活")
	}

	// 7.8 无可用跑道但原本有跑道的陆基机场允许转场，纯 0 跑道空基地拒绝转场。
	srcAF := &Airfield{ID: "af-src", Faction: "A", Name: "源机场", Type: AirfieldMedium, Coord: "0101", Runways: 1, Strength: 6, MaxStrength: 6}
	damagedAF := &Airfield{ID: "af-dmg", Faction: "A", Name: "受损机场", Type: AirfieldMedium, Coord: "0103", Runways: 1, Strength: 0, MaxStrength: 6}
	emptyBase := &Airfield{ID: "af-zero", Faction: "A", Name: "空基地", Type: AirfieldMedium, Coord: "0104", Runways: 0, Strength: 0, MaxStrength: 0}
	tState := State{
		Map:       MapDefinition{Rows: 6, Cols: 6},
		Airfields: map[string]*Airfield{srcAF.ID: srcAF, damagedAF.ID: damagedAF, emptyBase.ID: emptyBase},
		GroundAir: map[string]*AirfieldAirUnit{
			"g1": {AircraftState: AircraftState{ID: "g1", Faction: "A", Model: "F4F", Kind: "fighter", Status: "hangar", BaseRange: 12}, AirfieldID: srcAF.ID},
		},
	}
	if err := ValidateGroundAirOrder(tState, Order{Type: "LAUNCH_TRANSFER", AircraftID: "g1", Coord: damagedAF.Coord}); err != nil {
		t.Fatalf("原本有跑道但受损至 0 可用跑道的机场应允许转场（落地走 60%% 迫降损伤）：%v", err)
	}
	if err := ValidateGroundAirOrder(tState, Order{Type: "LAUNCH_TRANSFER", AircraftID: "g1", Coord: emptyBase.Coord}); err == nil {
		t.Fatal("天生 0 跑道的纯空基地不应允许转场")
	}
}

// 8.5 / 8.6 陆基侦察发现率与舰载完全一致（含 1942 日军精锐、已有情报、漏油、起火）。
func TestGroundReconMatchesCarrierModifiers(t *testing.T) {
	state := State{
		Doctrines: map[string]string{"B": "japan", "A": "us"},
		Year:      1942,
		Map:       MapDefinition{Rows: 10, Cols: 10},
		Contacts: map[string]map[string]*FleetContact{
			"B": {"TG-A": {FleetID: "TG-A", Faction: "A", Level: 1, Coord: "0505"}},
		},
		Units: map[string]*Unit{
			"a1": {ID: "a1", FleetID: "TG-A", Faction: "A", Type: "DD", Coord: "0505", Damage: &ShipDamage{OilLeak: true, Fire: "burning"}},
		},
	}
	members := []Unit{*state.Units["a1"]}
	carrierPlane := &AirUnit{AircraftState: AircraftState{ID: "c1", Faction: "B", OriginCoord: "0501", SectorWidth: 60}}
	groundPlane := &AirfieldAirUnit{AircraftState: AircraftState{ID: "g1", Faction: "B", OriginCoord: "0501", SectorWidth: 60}, AirfieldID: "af-b"}
	want := reconDetectionChance(state, carrierPlane, members)
	got := groundReconChance(state, groundPlane, members)
	if math.Abs(got-want) > 0.01 {
		t.Fatalf("陆基侦察发现率应与舰载一致：got=%.1f%% want=%.1f%%", got, want)
	}
}

// 11.3 / 11.5 声呐损坏不计反潜舰；无反潜舰 4 点不击沉；航空反潜限同格。
func TestSubmarineASWFixes(t *testing.T) {
	ddDamaged := Unit{ID: "dd1", FleetID: "F", Faction: "A", Type: "DD", Coord: "0202", Strength: 2, Card: ShipCard{DepthCharges: 3}, Damage: &ShipDamage{SonarDisabled: true}}
	if len(fleetASWShips([]Unit{ddDamaged})) != 0 {
		t.Fatal("声呐损坏的驱逐舰不应算作可用反潜舰")
	}
	state := State{
		Units:      map[string]*Unit{"dd1": &ddDamaged},
		Submarines: map[string]*Submarine{"sub1": {ID: "sub1", Faction: "B", Coord: "0202"}},
		RNGState:   1,
	}
	for seed := uint64(1); seed <= 200; seed++ {
		state.RNGState = seed
		state.Submarines["sub1"] = &Submarine{ID: "sub1", Faction: "B", Coord: "0202"}
		report := SubmarineBattle{}
		buyFleetEffect(&state, state.Submarines["sub1"], "F", 4, &report)
		if state.Submarines["sub1"] == nil {
			t.Fatal("舰队无可用反潜舰时，4 点效果不应击沉潜艇")
		}
	}
	state.Aircraft = map[string]*AirUnit{
		"asw1": {AircraftState: AircraftState{ID: "asw1", Faction: "A", TaskKind: "asw", Status: "asw", Coord: "0203", Loadout: LoadoutDepthCharge}},
	}
	if aswAirPatrolAt(state, "A", "0202") {
		t.Fatal("相邻 1 hex 的反潜巡逻机不应算作本格航空反潜支援")
	}
	state.Aircraft["asw1"].Coord = "0202"
	if !aswAirPatrolAt(state, "A", "0202") {
		t.Fatal("同格挂载反潜深弹的反潜巡逻机应提供航空反潜支援")
	}
}

// 2.1 同阵营不同舰队可以同格部署，双方规则一致。
func TestDeployMovesAllowFriendlyFleetStacking(t *testing.T) {
	state := State{
		Map: MapDefinition{Rows: 8, Cols: 8},
		DeployZones: []DeployZone{
			{Faction: "A", Anchor: "0303", Radius: 1},
			{Faction: "B", Anchor: "0606", Radius: 1},
		},
		Units: map[string]*Unit{
			"a1": {ID: "a1", FleetID: "A1", Faction: "A", Type: "DD", Coord: "0303"},
			"a2": {ID: "a2", FleetID: "A2", Faction: "A", Type: "DD", Coord: "0304"},
			"b1": {ID: "b1", FleetID: "B1", Faction: "B", Type: "DD", Coord: "0606"},
			"b2": {ID: "b2", FleetID: "B2", Faction: "B", Type: "DD", Coord: "0605"},
		},
	}
	for _, testCase := range []struct {
		unitID string
		target string
	}{{"a1", "0304"}, {"b1", "0605"}} {
		allowed := false
		for _, coord := range DeployMoves(state, state.Units[testCase.unitID]) {
			allowed = allowed || coord == testCase.target
		}
		if !allowed {
			t.Fatalf("%s 应能部署到已有同阵营舰队的 %s", testCase.unitID, testCase.target)
		}
		if err := ValidateOrder(state, state.Units[testCase.unitID].Faction, Order{Type: "SET_MOVE", UnitID: testCase.unitID, Coord: testCase.target}); err != nil {
			t.Fatalf("同阵营舰队同格部署命令不应被拒绝：%v", err)
		}
		ApplyDeployMove(&state, Order{Type: "SET_MOVE", UnitID: testCase.unitID, Coord: testCase.target})
		if state.Units[testCase.unitID].Coord != testCase.target {
			t.Fatalf("%s 未实际部署到 %s", testCase.unitID, testCase.target)
		}
	}
}

// 6.5 雷达伤害表拆分 FireControlRadar 与 SurfaceRadar。
func TestRadarDamageTableSplitsFireControlAndSurfaceRadar(t *testing.T) {
	yes, no := true, false
	onlyFC := &Unit{Type: "BB", Card: ShipCard{FireControlRadar: &yes, SurfaceRadar: false}}
	onlySurf := &Unit{Type: "BB", Card: ShipCard{FireControlRadar: &no, SurfaceRadar: true}}
	has := func(list []string, target string) bool {
		for _, item := range list {
			if item == target {
				return true
			}
		}
		return false
	}
	fcTable := severeDamageTable(HitShell, onlyFC)
	if !has(fcTable, "fire_control_radar_damage") || has(fcTable, "surface_radar_damage") {
		t.Fatalf("仅装备火控雷达的船应只含 fire_control_radar_damage：%v", fcTable)
	}
	surfTable := severeDamageTable(HitShell, onlySurf)
	if has(surfTable, "fire_control_radar_damage") || !has(surfTable, "surface_radar_damage") {
		t.Fatalf("仅装备对海雷达的船应只含 surface_radar_damage：%v", surfTable)
	}
}

// 9.4 战斗机每次开火按阵营固定概率判弹药耗尽；9.5/9.6 对舰投弹概率边界 5%–75%；1.3/6.2 鱼雷沉没中止后续 DCT。
func TestAmmoRatioHitBoundsAndTorpedoSinkStop(t *testing.T) {
	state := State{Doctrines: map[string]string{"A": "us"}}
	if got := ammunitionDepletionChance(state, "A"); got != 10 {
		t.Fatalf("美军每次开火弹药耗尽率应为 10%%，实际 %.0f%%", got)
	}

	// 极高轻防空 + 恶劣条件：普通轰炸机和战略轰炸机都降到对舰投弹的下限 5%。
	state = State{Map: MapDefinition{Rows: 4, Cols: 4, Cells: []MapCell{{Coord: "0202", Terrain: "sea", Weather: "rain"}}}}
	bomber := &AirUnit{AircraftState: AircraftState{Kind: "dive_bomber", Loadout: LoadoutBomb, Damaged: true}, Confusion: true}
	dd := &Unit{Type: "DD", Coord: "0202", Card: ShipCard{SpeedClass: "fast", LightAA: 49}}
	if got := strikeHitChance(state, bomber, dd, false, true); got != 5 {
		t.Fatalf("普通轰炸机对舰命中率应降到下限 5%%，实际 %.1f%%", got)
	}
	highAlt := &AirUnit{AircraftState: AircraftState{Kind: "strategic_bomber", HighAltitudeBomber: true, Loadout: LoadoutBomb, Damaged: true}, Confusion: true}
	if got := strikeHitChance(state, highAlt, dd, false, true); got != 5 {
		t.Fatalf("战略/高空轰炸机对舰命中率应为下限 5%%，实际 %.1f%%", got)
	}

	// 1.3/6.2 鱼雷命中：目标血量 2 且已倾斜，扣 1 血剩 1，第一次 DCT 失败重复倾斜扣 1 血击沉，必须立即中止不再追加第二次进水。
	sinkState := State{
		Units: map[string]*Unit{
			"dd": {ID: "dd", Faction: "B", Type: "DD", Coord: "0202", Strength: 2, MaxStrength: 2, Card: ShipCard{DamageControl: 0}, Damage: &ShipDamage{Tilt: true}},
		},
		RNGState: 1,
	}
	ddRef := sinkState.Units["dd"]
	applyTorpedoHit(&sinkState, Hit{TargetID: "dd", Cause: HitTorpedo})
	if sinkState.Units["dd"] != nil {
		t.Fatal("重复倾斜应使 2 血驱逐舰沉没")
	}
	if len(ddRef.Damage.Flooding) != 1 {
		t.Fatalf("沉没后应立即中止后续 DCT，进水层数应只有重复倾斜造成的 1 层，实际 %d", len(ddRef.Damage.Flooding))
	}
}

// 10.4 岸轰混乱仅加给实际开火的舰船；当回合清滩不被港口补给立刻清零；港口补给允许着火舰队。
func TestShoreBombardmentAndPortSupplyFixes(t *testing.T) {
	af := &Airfield{ID: "af-a", Faction: "A", Name: "港口", Type: AirfieldMedium, Coord: "0202", Runways: 1, Strength: 6, MaxStrength: 6}
	bb := &Unit{ID: "bb", FleetID: "F1", Faction: "A", Type: "BB", Coord: "0202", Strength: 5, MaxStrength: 5, Card: ShipCard{MainGunCount: 8, MainGunCaliber: 16}}
	trs := &Unit{ID: "trs", FleetID: "F1", Faction: "A", Type: "TRS", Coord: "0202", Strength: 2, MaxStrength: 2, Card: ShipCard{MainGunCount: 0}}
	state := State{
		Map:           MapDefinition{Rows: 4, Cols: 4},
		Airfields:     map[string]*Airfield{af.ID: af},
		Units:         map[string]*Unit{bb.ID: bb, trs.ID: trs},
		ShoreSupplies: map[string]int{"B|0202": 5},
		FleetStays:    map[string]string{"F1": "0202"},
		RNGState:      7,
	}
	bombardFleet(&state, "F1", af)
	if bb.Confusion != 4 || trs.Confusion != 0 {
		t.Fatalf("岸轰混乱应只加给实际开火的舰船：bb=%d trs=%d", bb.Confusion, trs.Confusion)
	}
	resolvePortSupply(&state)
	if bb.Confusion != 4 {
		t.Fatalf("当回合刚清滩的舰队不应同回合立刻被港口补给清零混乱：got=%d", bb.Confusion)
	}
	// 下一回合未再岸轰，且即使起火也应能正常港口补给清零混乱。
	state.ShoreBombardedFleets = map[string]bool{}
	bb.Damage = &ShipDamage{Fire: "burning"}
	resolvePortSupply(&state)
	if bb.Confusion != 0 {
		t.Fatalf("停留满 1 回合的友方港口补给应清除混乱（不受起火额外限制）：got=%d", bb.Confusion)
	}
}

// 5.5 自动航行：按已知情报避战（未发现不绕开）、优势交战累加同格所有敌舰、航母允许自选交战设置。
func TestAutoNavUsesKnownIntelAndAllowsCarrierSetting(t *testing.T) {
	state := sandboxState(t)
	unit := state.Units["a-bb-01"]
	path, ok := shortestFleetPath(state, unit.Coord, "0205", false)
	if !ok || len(path) == 0 {
		t.Skip("无可用航线")
	}
	next := path[0]
	// 放一支未被发现的敌舰在 next：避免近战也不应未卜先知绕开。
	state.Units["hidden-b"] = &Unit{ID: "hidden-b", FleetID: "hidden-b", Faction: "B", Type: "BB", Coord: next, Strength: 6, MaxStrength: 6}
	unit.Destination = "0205"
	unit.Engagement = string(EngageAvoid)
	if got, _ := autoNavStep(&state, unit); got != next {
		t.Fatalf("未发现的敌舰不应被自动航行提前绕开：got=%q want=%q", got, next)
	}

	// 同格两支已知敌舰队，各占己方一半多，合计 >= 己方舰数：优势交战应停止进入。
	ownCount := fleetShipCount(state, FleetKey(unit))
	half := (ownCount + 1) / 2
	state.Units["e1"] = &Unit{ID: "e1", FleetID: "E1", Faction: "B", Type: "DD", Coord: next, Strength: 2}
	state.Units["e2"] = &Unit{ID: "e2", FleetID: "E2", Faction: "B", Type: "DD", Coord: next, Strength: 2}
	state.Contacts["A"] = map[string]*FleetContact{
		"E1": {FleetID: "E1", Faction: "B", Level: 3, Count: half, ReportedCount: half, Confirmed: true, Coord: next},
		"E2": {FleetID: "E2", Faction: "B", Level: 3, Count: half, ReportedCount: half, Confirmed: true, Coord: next},
	}
	unit.Engagement = string(EngageAdvantage)
	if got, _ := autoNavStep(&state, unit); got != "" {
		t.Fatalf("同格两支敌舰队总数（%d）>= 己方（%d）时优势交战不应进入：got=%q", half*2, ownCount, got)
	}

	// 含航母舰队不再被强制锁死为 EngageAvoid。
	cv := state.Units["a2-cv-01"]
	if err := ValidateOrder(state, "A", Order{Type: "SET_ENGAGEMENT", UnitID: cv.ID, Engagement: string(EngageAggressive)}); err != nil {
		t.Fatalf("航母舰队应允许自选交战设置：%v", err)
	}
	ApplyEngagementOrder(&state, Order{Type: "SET_ENGAGEMENT", UnitID: cv.ID, Engagement: string(EngageAggressive)})
	if got := FleetEngagementSetting(state, FleetKey(cv)); got != EngageAggressive {
		t.Fatalf("航母舰队交战设置应生效为 aggressive，实际 %s", got)
	}
}

// 8.4/9.5 指定目标舰队离开后不转打同格其他未指定敌舰队；8.1 双翼机 1 hex 与双座战斗机可侦察；
// 14.4 近距目视立即复核；7.5/7.6 倾斜与起火燃烧不拦升降机；8.7 机场对海雷达 +20%。
func TestRemainingAuditFixes(t *testing.T) {
	// 8.4/9.5 指定目标舰队离开不转打同格其他舰队。
	state := sandboxState(t)
	state.Units["other-b"] = &Unit{ID: "other-b", FleetID: "OTHER-B", Faction: "B", Type: "DD", Coord: "0404", Strength: 2}
	state.Aircraft = map[string]*AirUnit{
		"atk1": {AircraftState: AircraftState{
			ID: "atk1", Faction: "A", Kind: "dive_bomber", Model: "SBD", Status: "attack",
			TaskID: "t1", TaskKind: "attack", Coord: "0404", TargetCoord: "0404", TargetFleetID: "GONE-FLEET",
			Loadout: LoadoutBomb, AntiShip: 3, Strength: 2,
		}},
	}
	if evs := resolveAirStrike(&state, "t1", "0404"); len(evs) != 0 {
		t.Fatalf("指定目标舰队离开后不应转打同格其他舰队：%+v", evs)
	}

	// 8.1 双翼机 1 hex；双座战斗机 single_seat=false 可侦察。
	multiSeat := false
	biplane := &AirUnit{AircraftState: AircraftState{Kind: "torpedo_bomber", Biplane: true}}
	if got := aircraftCruiseKts(&biplane.AircraftState); got != 75 {
		t.Fatalf("双翼机巡航应为 75 节（每回合 1 hex），实际 %d", got)
	}
	beaufighter := AirUnit{AircraftState: AircraftState{Kind: "fighter", SingleSeat: &multiSeat}}
	if !canSearch(beaufighter) {
		t.Fatal("双座战斗机（single_seat=false）应允许执行扇面侦察")
	}

	// 14.4 近距目视立即将初报转为已复核。
	visState := State{
		Turn: 4,
		Map:  MapDefinition{Rows: 6, Cols: 6},
		Units: map[string]*Unit{
			"a1": {ID: "a1", FleetID: "FA", Faction: "A", Type: "DD", Coord: "0202", Strength: 2},
			"b1": {ID: "b1", FleetID: "FB", Faction: "B", Type: "DD", Coord: "0203", Strength: 2},
		},
		Contacts: map[string]map[string]*FleetContact{
			"A": {"FB": {FleetID: "FB", Faction: "B", Level: 2, Coord: "0203", Count: 1, ReportedCount: 3, Confirmed: false, Misidentified: true}},
		},
	}
	detectVisualContacts(&visState)
	if !visState.Contacts["A"]["FB"].Confirmed {
		t.Fatal("近距目视接触应立即将初报转为已复核")
	}

	// 7.5/7.6 倾斜不阻止升降机，小型火灾与起火燃烧都阻止。
	cv := &Unit{
		ID: "cv-el", Type: "CV", Faction: "A",
		Deck:   &FlightDeck{Length: 8, Elevators: []*AircraftElevator{{ID: "e1", Status: "idle"}}},
		Damage: &ShipDamage{Tilt: true},
	}
	if reason := elevatorBlockReason(State{}, cv); reason != "" {
		t.Fatalf("倾斜不应阻止升降机作业：%s", reason)
	}
	cv.Damage = &ShipDamage{Fire: "burning"}
	if reason := elevatorBlockReason(State{}, cv); reason == "" {
		t.Fatal("起火燃烧应阻止升降机作业")
	}
	cv.Damage = &ShipDamage{Fire: "small"}
	if reason := elevatorBlockReason(State{}, cv); reason == "" {
		t.Fatal("小型火灾应阻止升降机作业")
	}

	// 8.7 机场对海侦察含 +20% 对海雷达加成（夜间晴天、1 艘 DD：50 - 10 + 1 + 20 = 61%）。
	radarState := State{
		Night:     true,
		Doctrines: map[string]string{"B": "japan", "A": "us"},
		Map:       MapDefinition{Rows: 6, Cols: 6},
		Airfields: map[string]*Airfield{"af-b": {ID: "af-b", Faction: "B", Coord: "0202", Radar: true}},
		Units:     map[string]*Unit{"a-dd": {ID: "a-dd", FleetID: "FA", Faction: "A", Type: "DD", Coord: "0203", Strength: 2}},
	}
	hits := 0
	for seed := uint64(1); seed <= 400; seed++ {
		s := radarState
		s.RNGState = seed * 7919
		s.Contacts = map[string]map[string]*FleetContact{}
		s.IntelRaised = map[string]bool{}
		resolveSurfaceRecon(&s)
		if s.Contacts["B"] != nil && s.Contacts["B"]["FA"] != nil {
			hits++
		}
	}
	rate := float64(hits) / 400.0
	if rate < 0.52 || rate > 0.70 {
		t.Fatalf("机场对海雷达侦察应包含 +20%% 雷达加成（理论 61%%），实际 %.1f%%", rate*100)
	}
}
