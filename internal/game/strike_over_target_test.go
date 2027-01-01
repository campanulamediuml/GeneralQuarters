package game

import "testing"

// 规则书 11.2：接敌成功之后分两步——下一回合进入目标上空（挪过去、扣 1 点航程，不空袭），
// 再下一回合才发起空袭（空袭本身再扣 1 点航程）。接敌时已经在目标上空的（同格接敌、打击机场）
// 不用再花一回合进入。

// overTargetSandbox 造一个只有一艘无防空敌舰和一架已接敌打击机的局面：敌舰在 0808，飞机在 planeCoord。
func overTargetSandbox(t *testing.T, planeCoord string) (*State, *AirUnit, *Unit) {
	t.Helper()
	state := sandboxState(t)
	state.Turn = 5
	state.Timeline = nil
	state.Night = false
	origin := state.Units["b-cv-01"]
	target := state.Units["a2-cv-01"]
	if origin == nil || target == nil {
		t.Fatal("沙盒缺少测试用航母")
	}
	origin.Coord = "0101"
	target.Coord = "0808"
	target.Card.HeavyAA = 0
	target.Card.LightAA = 0
	for id := range state.Units {
		if id != origin.ID && id != target.ID {
			delete(state.Units, id)
		}
	}
	plane := &AirUnit{AircraftState: AircraftState{
		ID: "raid", Faction: "B", Kind: "dive_bomber", Model: "D3A",
		Status: "attack", Engaged: true, Strength: 4, AntiShip: 6, AirCombat: 1, Loadout: LoadoutBomb,
		TaskID: "raid", TaskKind: "attack", Coord: planeCoord, OriginCoord: origin.Coord,
		RemainingRange: 20, MaxRange: 20, TargetCoord: target.Coord, TargetFleetID: FleetKey(target),
	}, CarrierID: origin.ID}
	state.Aircraft = map[string]*AirUnit{plane.ID: plane}
	return &state, plane, target
}

func hasStrikeEvent(events []EngineEvent, kind string) bool {
	for _, event := range events {
		if event.Type == kind {
			return true
		}
	}
	return false
}

// 在相邻格接敌：下一回合只进入目标上空，再下一回合才空袭；两回合各扣 1 点航程。
func TestEngagedStrikeEntersTargetTurnBeforeStriking(t *testing.T) {
	state, plane, _ := overTargetSandbox(t, "0807")
	before := plane.Range()

	events := advanceAttack(state, plane)
	if plane.Coord != "0808" || !plane.Engaged || !plane.Striking {
		t.Fatalf("接敌后的下一回合应进入目标上空：coord=%s engaged=%v striking=%v", plane.Coord, plane.Engaged, plane.Striking)
	}
	if plane.Range() != before-1 {
		t.Fatalf("进入目标上空应扣 1 点航程：%d → %d", before, plane.Range())
	}
	if len(state.AirCombats) != 0 || plane.Bombed || !hasStrikeEvent(events, "attack_over_target") {
		t.Fatalf("进入目标上空的这一回合不应发起空袭：战报 %d，bombed=%v，事件 %+v", len(state.AirCombats), plane.Bombed, events)
	}

	events = advanceAttack(state, plane)
	if len(state.AirCombats) != 1 || !plane.Bombed {
		t.Fatalf("进入目标上空后的下一回合应发起空袭：战报 %d，bombed=%v，事件 %+v", len(state.AirCombats), plane.Bombed, events)
	}
	if hasStrikeEvent(events, "attack_over_target") {
		t.Fatalf("空袭回合不应再报进入目标上空：%+v", events)
	}
	// 空袭本身扣 1 点航程，投弹后按扣完的航程转轻载（+20%）。
	if want := LightLoadRange(before - 2); plane.Range() != want {
		t.Fatalf("空袭回合应再扣 1 点航程后转轻载：期望 %d，实际 %d", want, plane.Range())
	}
	if plane.Engaged || plane.Striking {
		t.Fatalf("空袭发起后接敌状态应结束：engaged=%v striking=%v", plane.Engaged, plane.Striking)
	}
	if !plane.Returning {
		t.Fatal("空袭后编队应转入返航")
	}
}

// 接敌时就已经在目标格上空：不用再花一回合进入，下一回合直接空袭，空袭本身扣 1 点航程。
func TestEngagedStrikeAlreadyOverTargetStrikesNextTurn(t *testing.T) {
	state, plane, _ := overTargetSandbox(t, "0808")
	before := plane.Range()

	events := advanceAttack(state, plane)
	if len(state.AirCombats) != 1 || !plane.Bombed || hasStrikeEvent(events, "attack_over_target") {
		t.Fatalf("已在目标上空的接敌编队下一回合应直接空袭：战报 %d，bombed=%v，事件 %+v", len(state.AirCombats), plane.Bombed, events)
	}
	if want := LightLoadRange(before - 1); plane.Range() != want {
		t.Fatalf("空袭本身应只扣 1 点航程再转轻载：期望 %d，实际 %d", want, plane.Range())
	}
}

// 已在目标上空、等下一回合空袭的编队（Striking）：本回合空袭，不再重走进入那一步。
func TestStrikingOverTargetStrikesThisTurn(t *testing.T) {
	state, plane, _ := overTargetSandbox(t, "0808")
	plane.Striking = true
	before := plane.Range()

	events := advanceAttack(state, plane)
	if len(state.AirCombats) != 1 || !plane.Bombed || plane.Engaged || plane.Striking {
		t.Fatalf("已在目标上空待命的编队本回合应空袭：战报 %d，bombed=%v，engaged=%v，striking=%v，事件 %+v", len(state.AirCombats), plane.Bombed, plane.Engaged, plane.Striking, events)
	}
	if want := LightLoadRange(before - 1); plane.Range() != want {
		t.Fatalf("空袭本身应扣 1 点航程再转轻载：期望 %d，实际 %d", want, plane.Range())
	}
}

// 接敌发生在飞行推进阶段，敌舰在同回合稍后的移动阶段还可能挪一格：进入目标上空之前按最新情报校正一次。
func TestEngagedStrikeTracksTargetBeforeEntering(t *testing.T) {
	state, plane, target := overTargetSandbox(t, "0807")
	target.Coord = "0809"
	key := FleetKey(target)
	state.Contacts = map[string]map[string]*FleetContact{"B": {key: {FleetID: key, Faction: "A", Level: 4, Coord: "0809", Count: 1}}}

	events := advanceAttack(state, plane)
	if plane.TargetCoord != "0809" || plane.Coord != "0809" || !plane.Striking {
		t.Fatalf("进入目标上空前应按最新情报追到 0809：target=%s coord=%s striking=%v", plane.TargetCoord, plane.Coord, plane.Striking)
	}
	if !hasStrikeEvent(events, "strike_retarget") || !hasStrikeEvent(events, "attack_over_target") {
		t.Fatalf("应先报按情报改目标、再报进入目标上空：%+v", events)
	}
	if len(state.AirCombats) != 0 {
		t.Fatalf("进入目标上空的这一回合不应空袭：战报 %d", len(state.AirCombats))
	}
	// 再下一回合在新位置空袭。
	advanceAttack(state, plane)
	if len(state.AirCombats) != 1 {
		t.Fatalf("进入目标上空后的下一回合应空袭：战报 %d", len(state.AirCombats))
	}
}

// 目标在编队进入目标上空之后、空袭之前挪走了：空袭回合打不到，编队作废接敌状态重新搜索，不会卡死。
func TestStrikingOverTargetLostTargetResumesSearch(t *testing.T) {
	state, plane, target := overTargetSandbox(t, "0808")
	plane.Striking = true
	target.Coord = "0101" // 开出了目视范围，也离开了原目标格
	for id := range state.Contacts["B"] {
		delete(state.Contacts["B"], id)
	}

	events := advanceAttack(state, plane)
	if plane.Engaged || plane.Striking {
		t.Fatalf("目标已不在，接敌状态应作废：engaged=%v striking=%v", plane.Engaged, plane.Striking)
	}
	if !hasStrikeEvent(events, "attack_target_lost") || len(state.AirCombats) != 0 {
		t.Fatalf("应报目标丢失并继续搜索、不产生空袭：战报 %d，事件 %+v", len(state.AirCombats), events)
	}
}

// 出击预览：飞抵之后打舰队还要两个回合（进入目标上空、空袭），打机场一个回合；已接敌的编队剩 2、已在目标上空的剩 1。
func TestStrikeTimelineCountsOverTargetTurn(t *testing.T) {
	if strikeTurnsAfterArrival(State{}, "B", "TG-A", "0808") != 2 {
		t.Fatal("打舰队：飞抵之后应再算 2 回合")
	}
	if strikeTurnsAfterArrival(State{}, "B", "", "") != 1 {
		t.Fatal("打机场：飞抵之后应再算 1 回合")
	}
	state, plane, target := overTargetSandbox(t, "0303")
	home := state.Units[plane.CarrierID]
	if strikeTurnsAfterArrival(*state, "B", "", target.Coord) != 2 {
		t.Fatal("目标格上有敌舰（没点名舰队）也应按打舰队算 2 回合")
	}
	// 还没接敌的编队：同一个目标格，格上有敌舰（先进入目标上空再空袭）比空格（当固定目标打）多 1 回合。
	plane.Engaged = false
	toFleet, _ := EstimateCarrierStrike(*state, []*AirUnit{plane}, home)
	plane.TargetFleetID = ""
	delete(state.Units, target.ID)
	toFixed, _ := EstimateCarrierStrike(*state, []*AirUnit{plane}, home)
	if toFleet-toFixed != 1 {
		t.Fatalf("同样距离下打舰队应比打固定目标多 1 回合：%d vs %d", toFleet, toFixed)
	}
	plane.TargetFleetID = FleetKey(target)
	flying, _ := EstimateCarrierStrike(*state, []*AirUnit{plane}, home)
	plane.Engaged = true
	engaged, _ := EstimateCarrierStrike(*state, []*AirUnit{plane}, home)
	plane.Striking = true
	over, _ := EstimateCarrierStrike(*state, []*AirUnit{plane}, home)
	if engaged != 2 || over != 1 || flying <= engaged {
		t.Fatalf("预览回合数：还在飞 %d、已接敌 %d（应为 2）、已在目标上空 %d（应为 1）", flying, engaged, over)
	}
}

// 机场是固定目标：抵达上空即接敌，编队已经在目标上空，按“已在目标上空”记——预览只算 1 回合，下一回合直接对地攻击。
func TestAirfieldTargetEngagesAlreadyOverTarget(t *testing.T) {
	state := sandboxState(t)
	airfield := state.Airfields["af-a-lighthouse"]
	if airfield == nil {
		t.Fatal("沙盒剧本应部署美军灯塔岛机场")
	}
	aircraft := state.Aircraft["b-cv-01-dive_bomber-x1"]
	aircraft.Status = "attack"
	aircraft.Launched = true
	aircraft.TaskID = "strike-airfield"
	aircraft.TaskKind = "attack"
	aircraft.Coord = airfield.Coord
	aircraft.OriginCoord = airfield.Coord
	aircraft.TargetCoord = airfield.Coord

	AdvanceAviation(&state)

	aircraft = state.Aircraft["b-cv-01-dive_bomber-x1"]
	if !aircraft.Engaged || !aircraft.Striking {
		t.Fatalf("抵达机场上空接敌时应按已在目标上空记：engaged=%v striking=%v", aircraft.Engaged, aircraft.Striking)
	}
	home := state.Units[aircraft.CarrierID]
	if home == nil {
		t.Fatal("沙盒缺少母舰")
	}
	if toTarget, _ := EstimateCarrierStrike(state, []*AirUnit{aircraft}, home); toTarget != 1 {
		t.Fatalf("已在机场上空的编队预览应只剩 1 回合，实际 %d", toTarget)
	}
}

// 召回、无线电改派任务都要连同“已在目标上空”一起清掉：只清接敌标记的话，带着残留的编队会被预览算成下一回合就空袭。
func TestRecallAndRetaskClearStriking(t *testing.T) {
	state, plane, _ := overTargetSandbox(t, "0808")
	home := state.Units[plane.CarrierID]
	plane.Striking = true
	if toTarget, _ := EstimateCarrierStrike(*state, []*AirUnit{plane}, home); toTarget != 1 {
		t.Fatalf("待命在目标上空的编队预览应为 1 回合，实际 %d", toTarget)
	}

	recallCarrierAircraft(plane)
	if plane.Engaged || plane.Striking {
		t.Fatalf("召回后应清掉接敌状态：engaged=%v striking=%v", plane.Engaged, plane.Striking)
	}

	plane.Engaged, plane.Striking, plane.Returning = true, true, false
	retaskRadio(state, "B", Order{TaskKind: "transfer", Coord: home.Coord}, []*AirUnit{plane}, nil, 1, 100)
	if plane.TaskKind != "transfer" || plane.Engaged || plane.Striking {
		t.Fatalf("无线电改派转场后应清掉接敌状态：kind=%q engaged=%v striking=%v", plane.TaskKind, plane.Engaged, plane.Striking)
	}

	ground := &AirfieldAirUnit{AircraftState: AircraftState{Engaged: true, Striking: true}}
	recallGroundAircraft(ground)
	if ground.Engaged || ground.Striking {
		t.Fatalf("岸基编队召回后应清掉接敌状态：engaged=%v striking=%v", ground.Engaged, ground.Striking)
	}
}
