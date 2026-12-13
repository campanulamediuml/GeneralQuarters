package game

import "testing"

// TestAirAttackInterruptsCarrierLaunchAndLandingButKeepsServiceAndElevators
// 航母本回合遭到敌方空袭（即使 0 命中、无损伤）：
//   - 当回合暂停起飞与降落（甲板待飞留甲板，返航机留在舰队上空盘旋）；
//   - 机库整备与升降机提升不受影响，照常推进；
//   - 下一回合未再遭空袭时自动恢复起降。
func TestAirAttackInterruptsCarrierLaunchAndLandingButKeepsServiceAndElevators(t *testing.T) {
	state := sandboxState(t)
	state.Turn = 5
	state.Timeline = nil
	state.Night = false

	carrier := state.Units["a2-cv-01"]
	if carrier == nil {
		t.Fatal("缺少美军航母 a2-cv-01")
	}
	carrier.Card.HeavyAA = 0
	carrier.Card.LightAA = 0
	carrier.Card.DeckCapacity = 8
	carrier.Card.HangarCapacity = 24
	carrier.Deck = &FlightDeck{
		Length: 8,
		Elevators: []*AircraftElevator{
			{ID: "el-1", Capacity: 2, Status: "idle"},
			{ID: "el-2", Capacity: 2, Status: "idle"},
		},
	}
	// 清空航母舰队其他舰与所有既有飞机，构造纯净单舰测试环境。
	enemyCV := state.Units["b-cv-01"]
	state.Units = map[string]*Unit{carrier.ID: carrier, enemyCV.ID: enemyCV}

	readyToLaunch := &AirUnit{
		AircraftState: AircraftState{
			ID: "us-ready-cap", Faction: "A", Model: "F4F 野猫", Kind: "fighter",
			Status: "deck", Strength: 2, AirCombat: 2, Loadout: LoadoutTank,
			TaskID: "cap-launch", TaskKind: "cap", PatrolCoord: carrier.Coord,
			Coord: carrier.Coord, BaseRange: 13, MaxRange: 20, RemainingRange: 20,
			Fuel: Fuel{Internal: 13, Tank: 7, Reserve: 4},
		},
		CarrierID: carrier.ID,
	}
	waitingToLand := &AirUnit{
		AircraftState: AircraftState{
			ID: "us-wait-land", Faction: "A", Model: "F4F 野猫", Kind: "fighter",
			Status: "recovery", Returning: true, Strength: 2, AirCombat: 2, Loadout: LoadoutTank,
			TaskID: "cap-ret", TaskKind: "cap", Coord: carrier.Coord, OriginCoord: carrier.Coord,
			BaseRange: 13, MaxRange: 20, RemainingRange: 8,
			Fuel: Fuel{Internal: 8, Reserve: 4},
		},
		CarrierID:     carrier.ID,
		OriginFleetID: FleetKey(carrier),
		LandingWait:   true,
	}
	servicing := &AirUnit{
		AircraftState: AircraftState{
			ID: "us-servicing", Faction: "A", Model: "SBD 无畏", Kind: "dive_bomber",
			Status: "service", Strength: 2, AntiShip: 3, Loadout: LoadoutBombTank,
			TaskID: "strike-prep", TaskKind: "attack", TargetCoord: enemyCV.Coord,
			Coord: carrier.Coord, BaseRange: 14, MaxRange: 18, RemainingRange: 18,
			Fuel: Fuel{Internal: 14, Tank: 4, Reserve: 4},
		},
		CarrierID:    carrier.ID,
		ServiceTurns: 0,
	}
	readyForElevator := &AirUnit{
		AircraftState: AircraftState{
			ID: "us-need-lift", Faction: "A", Model: "SBD 无畏", Kind: "dive_bomber",
			Status: "service", Strength: 2, AntiShip: 3, Loadout: LoadoutBombTank,
			TaskID: "strike-lift", TaskKind: "attack", TargetCoord: enemyCV.Coord,
			Coord: carrier.Coord, BaseRange: 14, MaxRange: 18, RemainingRange: 18,
			Fuel: Fuel{Internal: 14, Tank: 4, Reserve: 4},
		},
		CarrierID:    carrier.ID,
		ServiceTurns: 1, // 整备已完成，本回合应被升降机拉去提升
	}
	// 敌方空袭机（AntiShip=0，确保 0 命中、无甲板损伤，纯靠"遭到空袭"本身打断起降）。
	enemyAttacker := &AirUnit{
		AircraftState: AircraftState{
			ID: "jp-raider", Faction: "B", Model: "A6M2 零战", Kind: "fighter",
			Status: "attack", Engaged: true, Strength: 2, AirCombat: 3, AntiShip: 0, Loadout: LoadoutTank,
			TaskID: "jp-raid", TaskKind: "attack", Coord: carrier.Coord, TargetCoord: carrier.Coord,
			TargetFleetID: FleetKey(carrier), BaseRange: 32, MaxRange: 48, RemainingRange: 20,
			Fuel: Fuel{Internal: 20, Reserve: 4},
		},
		CarrierID: enemyCV.ID,
	}
	state.Aircraft = map[string]*AirUnit{
		readyToLaunch.ID:    readyToLaunch,
		waitingToLand.ID:    waitingToLand,
		servicing.ID:        servicing,
		readyForElevator.ID: readyForElevator,
		enemyAttacker.ID:    enemyAttacker,
	}

	events := AdvanceAviation(&state)

	if !fleetUnderAirAttack(state, FleetKey(carrier)) {
		t.Fatal("遭到敌方空袭后应记录本回合舰队遭空袭标记")
	}
	if readyToLaunch.Status != "deck" {
		t.Fatalf("遭空袭当回合应暂停起飞，算子应留在甲板待命，实际状态 %s", readyToLaunch.Status)
	}
	if !airborne(waitingToLand) || !waitingToLand.Returning {
		t.Fatalf("遭空袭当回合应暂停降落，算子应留在上空盘旋等待，实际 status=%s returning=%v", waitingToLand.Status, waitingToLand.Returning)
	}
	foundLandingBlocked := false
	for _, ev := range events {
		if ev.Type == "air_landing_blocked" {
			foundLandingBlocked = true
		}
	}
	if !foundLandingBlocked {
		t.Fatalf("遭空袭阻断降落应生成 air_landing_blocked 事件：%+v", events)
	}
	if servicing.ServiceTurns < 1 {
		t.Fatalf("遭空袭不应打断机库整备进度，实际 ServiceTurns=%d", servicing.ServiceTurns)
	}
	if readyForElevator.Status != "elevator" {
		t.Fatalf("遭空袭不应打断升降机提升调度，实际状态 %s", readyForElevator.Status)
	}

	// 下一回合没有新空袭：降落与升降机完成恢复正常（同回合甲板先回收再放飞互斥，故待飞顺延一回合）。
	state.Turn++
	AdvanceAviation(&state)
	if airborne(waitingToLand) {
		t.Fatalf("下一回合应恢复着舰，实际 status=%s returning=%v", waitingToLand.Status, waitingToLand.Returning)
	}
	if readyForElevator.Status != "deck" {
		t.Fatalf("上一回合被升降机提升的算子应正常抵达甲板，实际状态 %s", readyForElevator.Status)
	}
	// 再下一回合：没有回收占甲板，原本停在甲板上的待飞算子正常起飞进入 CAP。
	state.Turn++
	AdvanceAviation(&state)
	if readyToLaunch.Status != "cap" {
		t.Fatalf("回收完成后应恢复起飞进入 CAP，实际状态 %s", readyToLaunch.Status)
	}
}

// TestGroundAirStrikeInterruptsCarrierOpsSameTurn 陆基空袭同样在当回合打断航母的起飞与降落。
func TestGroundAirStrikeInterruptsCarrierOpsSameTurn(t *testing.T) {
	state := sandboxState(t)
	state.Turn = 10
	state.Timeline = nil
	state.Night = false

	carrier := state.Units["a2-cv-01"]
	carrier.Card.HeavyAA = 0
	carrier.Card.LightAA = 0
	carrier.Card.DeckCapacity = 8
	carrier.Card.HangarCapacity = 24
	carrier.Deck = &FlightDeck{
		Length:    8,
		Elevators: []*AircraftElevator{{ID: "el-1", Capacity: 2, Status: "idle"}},
	}
	af := state.Airfields["af-b-sentry"]
	state.Units = map[string]*Unit{carrier.ID: carrier}
	state.GroundAir = map[string]*AirfieldAirUnit{
		"jp-land-raid": {
			AircraftState: AircraftState{
				ID: "jp-land-raid", Faction: "B", Model: "A6M2 零战", Kind: "fighter",
				Status: "attack", Engaged: true, Strength: 2, AntiShip: 0, Loadout: LoadoutTank,
				TaskID: "land-raid", TaskKind: "attack", Coord: carrier.Coord,
				TargetCoord: carrier.Coord, TargetFleetID: FleetKey(carrier),
				BaseRange: 32, MaxRange: 48, RemainingRange: 20, Fuel: Fuel{Internal: 20, Reserve: 4},
			},
			AirfieldID: af.ID,
		},
	}
	readyToLaunch := &AirUnit{
		AircraftState: AircraftState{
			ID: "us-deck-cap", Faction: "A", Model: "F4F 野猫", Kind: "fighter",
			Status: "deck", Strength: 2, AirCombat: 2, Loadout: LoadoutTank,
			TaskID: "cap-1", TaskKind: "cap", PatrolCoord: carrier.Coord,
			Coord: carrier.Coord, BaseRange: 13, MaxRange: 20, RemainingRange: 20,
			Fuel: Fuel{Internal: 13, Tank: 7, Reserve: 4},
		},
		CarrierID: carrier.ID,
	}
	waitingToLand := &AirUnit{
		AircraftState: AircraftState{
			ID: "us-ret-cap", Faction: "A", Model: "F4F 野猫", Kind: "fighter",
			Status: "recovery", Returning: true, Strength: 2, AirCombat: 2, Loadout: LoadoutTank,
			TaskID: "cap-2", TaskKind: "cap", Coord: carrier.Coord, OriginCoord: carrier.Coord,
			BaseRange: 13, MaxRange: 20, RemainingRange: 8, Fuel: Fuel{Internal: 8, Reserve: 4},
		},
		CarrierID:     carrier.ID,
		OriginFleetID: FleetKey(carrier),
		LandingWait:   true,
	}
	state.Aircraft = map[string]*AirUnit{readyToLaunch.ID: readyToLaunch, waitingToLand.ID: waitingToLand}

	ResolveOrders(&state, nil)

	if readyToLaunch.Status != "deck" {
		t.Fatalf("遭陆基空袭的当回合航母应暂停起飞，实际状态 %s", readyToLaunch.Status)
	}
	if !airborne(waitingToLand) || !waitingToLand.Returning {
		t.Fatalf("遭陆基空袭的当回合航母应暂停降落，实际 status=%s returning=%v", waitingToLand.Status, waitingToLand.Returning)
	}
}

// TestAirAttackInterruptsAirfieldLaunchAndLandingButKeepsPrep 机场遭到空袭（0 命中跑道）当回合暂停起飞与降落，整备与滑行不受影响。
func TestAirAttackInterruptsAirfieldLaunchAndLandingButKeepsPrep(t *testing.T) {
	state := sandboxState(t)
	state.Turn = 8
	state.Timeline = nil
	state.Night = false

	af := state.Airfields["af-a-lighthouse"]
	af.HeavyAA = 0
	af.LightAA = 0
	af.Strength = af.MaxStrength
	enemyCV := state.Units["b-cv-01"]
	state.Units = map[string]*Unit{enemyCV.ID: enemyCV}

	readyPlane := &AirfieldAirUnit{
		AircraftState: AircraftState{
			ID: "af-ready-cap", Faction: "A", Model: "F4F 野猫", Kind: "fighter",
			Status: "ready", Strength: 2, AirCombat: 2, Loadout: LoadoutTank,
			TaskID: "af-cap-1", TaskKind: "cap", PatrolCoord: af.Coord,
			Coord: af.Coord, BaseRange: 13, MaxRange: 20, RemainingRange: 20,
			Fuel: Fuel{Internal: 13, Tank: 7, Reserve: 4},
		},
		AirfieldID: af.ID,
	}
	returningPlane := &AirfieldAirUnit{
		AircraftState: AircraftState{
			ID: "af-ret-cap", Faction: "A", Model: "F4F 野猫", Kind: "fighter",
			Status: "cap", Returning: true, Strength: 2, AirCombat: 2, Loadout: LoadoutTank,
			TaskID: "af-cap-2", TaskKind: "cap", Coord: af.Coord, OriginCoord: af.Coord,
			BaseRange: 13, MaxRange: 20, RemainingRange: 8, Fuel: Fuel{Internal: 8, Reserve: 4},
		},
		AirfieldID: af.ID,
	}
	servicingPlane := &AirfieldAirUnit{
		AircraftState: AircraftState{
			ID: "af-servicing", Faction: "A", Model: "F4F 野猫", Kind: "fighter",
			Status: "service", Strength: 2, AirCombat: 2, Loadout: LoadoutTank,
			TaskID: "af-cap-3", TaskKind: "cap", PatrolCoord: af.Coord,
			Coord: af.Coord, BaseRange: 13, MaxRange: 20, RemainingRange: 20,
			Fuel: Fuel{Internal: 13, Tank: 7, Reserve: 4},
		},
		AirfieldID: af.ID,
	}
	state.GroundAir = map[string]*AirfieldAirUnit{
		readyPlane.ID:     readyPlane,
		returningPlane.ID: returningPlane,
		servicingPlane.ID: servicingPlane,
	}
	// 用 0 对地值空袭机进格空袭机场（不伤跑道，只触发"遭空袭"）。
	state.Aircraft = map[string]*AirUnit{
		"jp-af-raider": {
			AircraftState: AircraftState{
				ID: "jp-af-raider", Faction: "B", Model: "B5N2 九七舰攻", Kind: "torpedo_bomber",
				Status: "attack", Engaged: true, Strength: 2, AntiGround: 0, Loadout: LoadoutTorpedo,
				TaskID: "jp-af-raid", TaskKind: "attack", Coord: af.Coord, TargetCoord: af.Coord,
				BaseRange: 16, MaxRange: 16, RemainingRange: 10, Fuel: Fuel{Internal: 10, Reserve: 4},
			},
			CarrierID: enemyCV.ID,
		},
	}

	ResolveOrders(&state, nil)

	if !airfieldUnderAirAttack(state, af.ID) {
		t.Fatal("遭到敌方空袭的机场应记录遭空袭标记")
	}
	if readyPlane.Status != "ready" {
		t.Fatalf("遭空袭当回合机场应暂停起飞（留在跑道待命），实际状态 %s", readyPlane.Status)
	}
	if !returningPlane.Returning || !airborne(returningPlane) {
		t.Fatalf("遭空袭当回合机场应暂停降落（继续盘旋等待），实际 status=%s returning=%v", returningPlane.Status, returningPlane.Returning)
	}
	if servicingPlane.Status != "deck" {
		t.Fatalf("遭空袭（未中跑道）不应打断机场整备滑行，实际状态 %s", servicingPlane.Status)
	}

	// 下一回合恢复起飞与降落。
	state.Turn++
	ResolveOrders(&state, nil)
	if readyPlane.Status != "cap" {
		t.Fatalf("下一回合机场应恢复起飞，实际状态 %s", readyPlane.Status)
	}
	if airborne(returningPlane) {
		t.Fatalf("下一回合机场应恢复降落，实际状态 %s", returningPlane.Status)
	}
}
