package game

import "testing"

func TestStrikeTargetValidationAndInheritance(t *testing.T) {
	state := sandboxState(t)
	state.Contacts["B"] = map[string]*FleetContact{}
	first := Order{Type: "LAUNCH_STRIKE", AircraftID: "b-cv-01-dive_bomber-x1"}
	if err := ValidateAirOrder(state, "B", first); err != nil {
		t.Fatalf("允许先创建编队再设置目标：%v", err)
	}
	ApplyAirOrder(&state, first)
	strikeTaskID := state.Aircraft["b-cv-01-dive_bomber-x1"].TaskID
	target := Order{Type: "SET_STRIKE_TARGET", AircraftID: "b-cv-01-dive_bomber-x1", Coord: "0101"}
	// 没有情报的格子不能作为打击目标：攻击编队必须先由侦察机发现目标才能出击。
	if err := ValidateAirOrder(state, "B", target); err == nil {
		t.Fatal("没有情报的坐标不应允许派出攻击编队")
	}
	if err := ValidateAirOrder(state, "B", Order{Type: "SET_STRIKE_TARGET", AircraftID: "b-cv-01-dive_bomber-x1", Coord: "9999"}); err == nil {
		t.Fatal("越界坐标仍应被拒绝")
	}
	// 情报等级 1 的位置并不可靠（规则书 144 行）：玩家只能拿到"显示位置"，
	// 打击目标也必须是显示位置，用真实坐标反而会被判为不在情报范围内。
	contact := &FleetContact{FleetID: "TG-A", Faction: "A", Level: 1, Coord: "0202", Count: 14}
	state.Contacts["B"]["TG-A"] = contact
	displayed := intelDisplayCoord(*contact)
	target.Coord = displayed
	if err := ValidateAirOrder(state, "B", target); err != nil {
		t.Fatalf("已知目标未通过校验：%v", err)
	}
	ApplyAirOrder(&state, target)
	join := Order{Type: "LAUNCH_STRIKE", AircraftID: "b-cv-02-dive_bomber-x1", TaskID: strikeTaskID, Coord: "0101"}
	if err := ValidateAirOrder(state, "B", join); err != nil {
		t.Fatalf("加入已有编队失败：%v", err)
	}
	ApplyAirOrder(&state, join)
	for _, id := range []string{"b-cv-01-dive_bomber-x1", "b-cv-02-dive_bomber-x1"} {
		if state.Aircraft[id].TargetCoord != displayed {
			t.Fatalf("编队成员没有继承目标：%+v", state.Aircraft[id])
		}
	}
}

func TestGroundStrikeJoinInheritsTarget(t *testing.T) {
	state := coralCombatState(t)
	state.Turn = 30
	state.Night = false
	leader := state.GroundAir["af-b-rabaul-g3m-1"]
	joiner := state.GroundAir["af-b-rabaul-g3m-2"]
	leader.Status = "ready"
	leader.TaskID = "af-strike-target"
	leader.TaskKind = "attack"
	leader.TargetCoord = "1611"
	leader.TargetFleetID = "enemy-fleet"
	joiner.Status = "ready"
	joiner.TaskID = ""
	joiner.TaskKind = ""
	joiner.TargetCoord = ""
	joiner.TargetFleetID = ""

	order := Order{Type: "LAUNCH_STRIKE", AircraftID: joiner.ID, TaskID: leader.TaskID}
	if err := ValidateGroundAirOrder(state, order); err != nil {
		t.Fatalf("加入已有攻击编队失败：%v", err)
	}
	ApplyGroundAirOrder(&state, order)
	if joiner.TargetCoord != leader.TargetCoord || joiner.TargetFleetID != leader.TargetFleetID {
		t.Fatalf("机场算子没有继承编队目标：%+v", joiner)
	}
	if joiner.Status != "attack_holding" {
		t.Fatalf("继承目标后应立即起飞，实际状态为 %s", joiner.Status)
	}
}

func TestCarrierStrikeJoinInheritsTargetFleet(t *testing.T) {
	state := sandboxState(t)
	state.Contacts["B"] = map[string]*FleetContact{}
	leader := state.Aircraft["b-cv-01-dive_bomber-x1"]
	joiner := state.Aircraft["b-cv-02-dive_bomber-x1"]
	leader.Status = "deck"
	leader.TaskID = "strike-selected-fleet"
	leader.TaskKind = "attack"
	leader.TargetCoord = "0202"
	leader.TargetFleetID = "TG-A"
	joiner.Status = "deck"
	joiner.TaskID = ""
	joiner.TaskKind = ""
	joiner.TargetCoord = ""
	joiner.TargetFleetID = ""

	order := Order{Type: "LAUNCH_STRIKE", AircraftID: joiner.ID, TaskID: leader.TaskID}
	if err := ValidateAirOrder(state, "B", order); err != nil {
		t.Fatalf("加入已有攻击编队失败：%v", err)
	}
	ApplyAirOrder(&state, order)
	if joiner.TargetCoord != leader.TargetCoord || joiner.TargetFleetID != leader.TargetFleetID {
		t.Fatalf("舰载机没有完整继承编队目标：%+v", joiner)
	}
}

func TestAttackMovesTowardTargetAndConsumesRange(t *testing.T) {
	state := sandboxState(t)
	aircraft := &AirUnit{AircraftState: AircraftState{ID: "strike", Faction: "B", Model: "SB2C", Status: "attack", Coord: "0208", OriginCoord: "0208", TargetCoord: "0202", RemainingRange: 12, MaxRange: 12}}
	state.Aircraft["strike"] = aircraft
	advanceAttack(&state, aircraft)
	if aircraft.Coord != "0206" || aircraft.Range() != 10 {
		t.Fatalf("攻击编队移动或耗油错误：%+v", aircraft)
	}
	advanceAttack(&state, aircraft)
	events := advanceAttack(&state, aircraft)
	arrived := false
	for _, event := range events {
		if event.Type == "attack_arrived" {
			arrived = true
		}
	}
	// 同一回合里还可能有雷达拦截/改追目标的事件，不能要求事件列表恰好只有一条。
	if aircraft.Coord != "0202" || aircraft.Range() != 6 || !arrived {
		t.Fatalf("攻击编队没有抵达目标：%+v %+v", aircraft, events)
	}
}

// 准备打击：没选目标时，甲板上备好的飞机也只编入编队、留在甲板待命；
// 选定目标后的下一次结算才升空离场。
func TestAttackWaitsForTargetBeforeDeparture(t *testing.T) {
	state := sandboxState(t)
	state.Contacts["B"] = map[string]*FleetContact{}
	setAircraftReady(&state, "attack", "b-cv-01-dive_bomber-x1")
	plane := state.Aircraft["b-cv-01-dive_bomber-x1"]
	ApplyAirOrder(&state, Order{Type: "LAUNCH_STRIKE", AircraftID: "b-cv-01-dive_bomber-x1"})
	if plane.Status != "deck" || airborne(plane) || plane.TaskKind != "attack" {
		t.Fatalf("未设目标的编队应留在甲板待命，不该升空：%+v", plane)
	}
	state.Contacts["B"]["TG-A"] = &FleetContact{FleetID: "TG-A", Faction: "A", Level: 1, Coord: "0202", Count: 14}
	ApplyAirOrder(&state, Order{Type: "SET_STRIKE_TARGET", AircraftID: "b-cv-01-dive_bomber-x1", Coord: "0202"})
	AdvanceAviation(&state)
	if plane.Status != "attack" {
		t.Fatalf("设置目标后编队应在下一次结算升空离场：%+v", plane)
	}
}

// 盲打：目标 hex 上空没有舰队时，编队抵达后进行接敌判定并失败，不能发起空袭。
func TestBlindStrikeSearchesAndFailsOnEmptyHex(t *testing.T) {
	state := sandboxState(t)
	aircraft := &AirUnit{AircraftState: AircraftState{ID: "blind", Faction: "B", Model: "D3A", Kind: "dive_bomber", Status: "attack",
		Coord: "0404", OriginCoord: "0208", TargetCoord: "0404", RemainingRange: 12, MaxRange: 12, AntiShip: 4},
	}
	state.Aircraft[aircraft.ID] = aircraft
	events := tryEngage(&state, aircraft, "0404")
	if aircraft.Engaged {
		t.Fatal("空格子上空不应接敌成功")
	}
	found := false
	for _, event := range events {
		if event.Type == "attack_searching" {
			found = true
		}
	}
	if !found {
		t.Fatalf("应当产生搜索失败事件：%+v", events)
	}
}

// 盲打的坐标如果正好压着敌方舰队，同格基础 200%% 必中，接敌成功并把情报拉到 4。
func TestBlindStrikeEngagesWhenTargetIsThere(t *testing.T) {
	state := sandboxState(t)
	fleet := state.Units["a-bb-01"]
	const coord = "0404"
	for _, unit := range state.Units {
		if FleetKey(unit) == "TG-A" {
			unit.Coord = coord
		}
	}
	aircraft := &AirUnit{AircraftState: AircraftState{ID: "blind2", Faction: "B", Model: "D3A", Kind: "dive_bomber", Status: "attack",
		Coord: coord, OriginCoord: "0208", TargetCoord: coord, RemainingRange: 12, MaxRange: 12, AntiShip: 4},
	}
	state.Aircraft[aircraft.ID] = aircraft
	tryEngage(&state, aircraft, coord)
	if !aircraft.Engaged {
		t.Fatal("同格应当接敌成功")
	}
	if fleet == nil {
		t.Fatal("舰队丢失")
	}
	if contact := state.Contacts["B"]["TG-A"]; contact == nil || contact.Level != 4 {
		t.Fatalf("接敌成功后情报应提升到4：%+v", contact)
	}
}
