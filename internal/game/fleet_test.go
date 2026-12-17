package game

import "testing"

// 主队只剩航母时整个主队强制撤退（规则书 6.1 节）。
func TestFleetWithOnlyCarriersForcesWithdrawal(t *testing.T) {
	state := sandboxState(t)
	state.Units["a2-cv-01"].Destination = "0202"
	removable := []string{}
	for id, unit := range state.Units {
		if FleetKey(unit) == "TG-A-CV" && unit.Type != "CV" {
			removable = append(removable, id)
		}
	}
	for _, id := range removable {
		delete(state.Units, id)
	}
	events := resolveDetachments(&state)
	found := false
	for _, event := range events {
		if event.Type == "fleet_forced_withdraw" {
			found = true
		}
	}
	if !found {
		t.Fatalf("只剩航母的主队没有强制撤退：%+v", events)
	}
	if !state.Units["a2-cv-01"].Withdrawing {
		t.Fatal("航母应当进入撤退状态")
	}
	if state.Units["a2-cv-01"].Destination != "" {
		t.Fatalf("强制撤离时应清除原有自动航行目的地：%q", state.Units["a2-cv-01"].Destination)
	}
}

// 退避队每回合向地图边缘移动，抵达边缘后消失（规则书 403 行）。
func TestWithdrawingFleetMovesToEdgeAndDisappears(t *testing.T) {
	state := sandboxState(t)
	bb := state.Units["a-bb-01"]
	bb.Coord = "0102"
	bb.Heading = "NE"
	bb.Withdrawing = true
	bb.FleetID = "TG-A"
	// 把同队其他船挪走，避免它们一起被处理
	for _, unit := range state.Units {
		if unit.Faction == "A" && FleetKey(unit) == "TG-A" && unit.ID != bb.ID {
			unit.Withdrawing = true
		}
	}
	events := advanceTowardEdge(&state)
	found := false
	for _, event := range events {
		if event.Type == "fleet_withdrawn" {
			found = true
		}
	}
	if !found {
		t.Fatalf("边缘的退避队没有撤出战场：%+v", events)
	}
	if state.Units["a-bb-01"] != nil {
		t.Fatal("撤出战场的舰队应当消失")
	}
}

// 运输船在敌方机场 hex 停留满 3 回合后开始卸载，每回合 1 点（规则书 495–497 行）。
func TestTransportUnloadsAfterThreeTurns(t *testing.T) {
	state := sandboxState(t)
	addTransport(t, &state, "a-trs-01", "0207")
	if state.FleetStays == nil {
		state.FleetStays = map[string]string{}
	}
	if state.FleetSessions == nil {
		state.FleetSessions = map[string]int{}
	}
	state.FleetStays["TG-TRS"] = "0207"
	state.FleetSessions["TG-TRS"] = 2
	if events := resolveUnloading(&state); len(events) != 0 {
		t.Fatalf("停留不满 3 回合就开始卸载：%+v", events)
	}
	state.FleetSessions["TG-TRS"] = 3
	events := resolveUnloading(&state)
	// 卸载的舰队同时会向敌方完全暴露（规则书 535 行），所以这里只筛卸载事件本身。
	if !hasEvent(events, "troop_unloading") {
		t.Fatalf("停留满 3 回合没有卸载：%+v", events)
	}
	if supply := shoreSupplies(state, "A", "0207"); supply != 1 {
		t.Fatalf("滩头物资数量错误：%d", supply)
	}
	if state.Units["a-trs-01"].Card.Cargo != 2 {
		t.Fatalf("运输船货量没有减少：%d", state.Units["a-trs-01"].Card.Cargo)
	}
}

// 卸空后舰队强制撤离。
func TestTransportWithdrawsWhenEmpty(t *testing.T) {
	state := sandboxState(t)
	addTransport(t, &state, "a-trs-01", "0207")
	state.Units["a-trs-01"].Card.Cargo = 1
	if state.FleetStays == nil {
		state.FleetStays = map[string]string{}
	}
	if state.FleetSessions == nil {
		state.FleetSessions = map[string]int{}
	}
	state.FleetStays["TG-TRS"] = "0207"
	state.FleetSessions["TG-TRS"] = 3
	resolveUnloading(&state)
	if !state.Units["a-trs-01"].Withdrawing {
		t.Fatal("运输船卸空后没有撤离")
	}
}

// 舰队在同一 hex 连续停留才累计停留回合数；换 hex 后从到达当回合算第 1 回合。
func TestFleetSessionsCountConsecutiveStays(t *testing.T) {
	state := sandboxState(t)
	state.FleetStays = map[string]string{"TG-A": "0202"}
	state.FleetSessions = map[string]int{"TG-A": 2}
	trackFleetSessions(&state)
	if state.FleetSessions["TG-A"] != 3 {
		t.Fatalf("连续停留没有累计：%d", state.FleetSessions["TG-A"])
	}
	state.FleetStays["TG-A"] = "0203"
	trackFleetSessions(&state)
	if state.FleetSessions["TG-A"] != 1 {
		t.Fatalf("换 hex 后停留计数应从 1 重新算：%d", state.FleetSessions["TG-A"])
	}
}

func TestBombHitCanPenetrateHangarAndDestroyAircraft(t *testing.T) {
	for seed := uint64(1); seed <= 100; seed++ {
		state := sandboxState(t)
		state.RNGState = seed
		carrier := state.Units["a2-cv-01"]
		carrier.Card.DamageControl = 10
		for _, id := range []string{"a2-cv-01-fighter-x1", "a2-cv-01-fighter-x2", "a2-cv-01-dive_bomber-x1"} {
			aircraft := state.Aircraft[id]
			aircraft.Armed = true
			aircraft.Status = "hangar"
			aircraft.TaskKind = "attack"
			aircraft.Loadout = LoadoutBombTank
		}
		before := carrier.Card.Aircraft
		events := carrierDeckHitEffect(&state, carrier, HitBomb, false, true)
		penetrated := false
		for _, event := range events {
			penetrated = penetrated || event.Type == "hangar_penetrated"
		}
		if !penetrated {
			continue
		}
		lost := before - carrier.Card.Aircraft
		if lost < 2 || lost > 4 {
			t.Fatalf("机库穿透后应摧毁 2–4 个算子，实际 %d", lost)
		}
		if EnsureDamage(carrier).Fire == "" {
			t.Fatal("挂弹机库被穿透后应引起小型火灾")
		}
		return
	}
	t.Fatal("100 个种子中没有出现机库穿透")
}

// 整装待发 = 有挂载 + 整备回合走完 + 没损伤/检修（规则书 421–423 行），
// 和任务类型无关：机库里选好挂载整备完就是待发。
func TestArmedFlagFollowsService(t *testing.T) {
	state := sandboxState(t)
	fighter := state.Aircraft["a2-cv-01-fighter-x1"]
	fighter.Status = "hangar"
	fighter.Loadout = LoadoutAirTank
	fighter.ServiceTurns = 0
	syncArmedAircraft(&state, nil)
	if fighter.Armed {
		t.Fatal("还没整备的算子不应标记为整装待发")
	}
	fighter.ServiceTurns = 1
	syncArmedAircraft(&state, nil)
	if !fighter.Armed {
		t.Fatal("整备完成的算子应标记为整装待发")
	}
	fighter.Loadout = LoadoutNone
	syncArmedAircraft(&state, nil)
	if fighter.Armed {
		t.Fatal("卸掉挂载之后不应再是整装待发")
	}
	if fighter.ServiceTurns != 1 {
		t.Fatalf("整备进度不该被 Armed 同步改动：%d", fighter.ServiceTurns)
	}
}

// 带火灾的舰队无法岸轰（规则书 432 行）。
func TestBurningFleetCannotBombard(t *testing.T) {
	state := sandboxState(t)
	unit := state.Units["a-bb-01"]
	unit.Coord = "0207"
	if state.FleetStays == nil {
		state.FleetStays = map[string]string{}
	}
	state.FleetStays["TG-A"] = "0207"
	// 把主队其余船只挪开，避免同 hex 的判定受干扰
	for _, member := range state.Units {
		if member.Faction == "A" && FleetKey(member) == "TG-A" && member.ID != unit.ID {
			member.Coord = "0303"
		}
	}
	if canBombard(state, unit) == nil {
		t.Fatal("条件满足时应当可以岸轰")
	}
	EnsureDamage(unit).Fire = "small"
	if canBombard(state, unit) != nil {
		t.Fatal("起火燃烧中不应能岸轰")
	}
}

func addTransport(t *testing.T, state *State, id, coord string) {
	t.Helper()
	state.Units[id] = &Unit{
		ID: id, DefinitionID: "trs", FleetID: "TG-TRS", FleetName: "运输船队", Name: "运输船",
		Type: "TRS", Faction: "A", Coord: coord, Heading: "NE", Strength: 2, MaxStrength: 2,
		Card: ShipCard{Cargo: 3, DamageControl: 4, SpeedClass: "slow"},
	}
}

func TestWithdrawingFleetRejectsPlayerControl(t *testing.T) {
	state := sandboxState(t)
	carrier := state.Units["a2-cv-01"]
	for id, unit := range state.Units {
		if FleetKey(unit) == "TG-A-CV" && unit.Type != "CV" {
			delete(state.Units, id)
		}
	}
	resolveDetachments(&state)
	if !carrier.Withdrawing {
		t.Fatal("仅剩航母的编队应进入强制撤离")
	}

	// LegalMoves 必须为空，VisibleFleets 应暴露 withdrawing=true。
	if moves := LegalMoves(state, carrier); len(moves) != 0 {
		t.Fatalf("强制撤离舰队不应有合法手动移动格：%v", moves)
	}
	foundFleet := false
	for _, fleet := range VisibleFleets(state, "A") {
		if fleet.FleetID == FleetKey(carrier) {
			foundFleet = true
			if !fleet.Withdrawing {
				t.Fatal("VisibleFleets 应标记撤离舰队 withdrawing=true")
			}
		}
	}
	if !foundFleet {
		t.Fatal("VisibleFleets 中找不到强制撤离舰队")
	}

	neighbor := ""
	for _, coord := range Neighbors(carrier.Coord) {
		if fleetCanStep(state, carrier.Coord, coord, true) {
			neighbor = coord
			break
		}
	}
	if neighbor == "" {
		t.Fatal("找不到相邻可通行水域")
	}

	// 把另一支正常舰队放到同格，用于测合并与整编。
	normal := state.Units["a-bb-01"]
	normalFleetID := FleetKey(normal)
	for _, unit := range state.Units {
		if FleetKey(unit) == normalFleetID {
			unit.Coord = carrier.Coord
		}
	}

	// 找一架该撤离航母机库里的战斗机测舰载航空与换挂载。
	var fighter *AirUnit
	for _, air := range state.Aircraft {
		if air.CarrierID == carrier.ID && air.Kind == "fighter" {
			fighter = air
			break
		}
	}
	if fighter == nil {
		t.Fatal("找不到撤离航母上的战斗机")
	}

	rejected := []struct {
		name  string
		order Order
	}{
		{name: "SET_MOVE", order: Order{Type: "SET_MOVE", UnitID: carrier.ID, Coord: neighbor}},
		{name: "CLEAR_MOVE", order: Order{Type: "CLEAR_MOVE", UnitID: carrier.ID}},
		{name: "SET_AUTO_NAV", order: Order{Type: "SET_AUTO_NAV", UnitID: carrier.ID, Coord: neighbor}},
		{name: "SET_ENGAGEMENT", order: Order{Type: "SET_ENGAGEMENT", UnitID: carrier.ID, Engagement: "avoid"}},
		{name: "SET_HEADING", order: Order{Type: "SET_HEADING", UnitID: carrier.ID, Heading: "W"}},
		{name: "SPLIT_FLEET", order: Order{Type: "SPLIT_FLEET", UnitID: carrier.ID, SplitIDs: []string{carrier.ID}}},
		{name: "MERGE_FLEET_SRC", order: Order{Type: "MERGE_FLEET", UnitID: carrier.ID, TargetUnitID: normal.ID}},
		{name: "MERGE_FLEET_DST", order: Order{Type: "MERGE_FLEET", UnitID: normal.ID, TargetUnitID: carrier.ID}},
		{name: "LIFT_TO_DECK", order: Order{Type: "LIFT_TO_DECK", AircraftID: fighter.ID}},
		{name: "LAUNCH_CAP", order: Order{Type: "LAUNCH_CAP", AircraftID: fighter.ID}},
		{name: "SET_LOADOUT", order: Order{Type: "SET_LOADOUT", AircraftID: fighter.ID, Loadout: string(LoadoutTank)}},
	}
	for _, tc := range rejected {
		if err := ValidateOrder(state, "A", tc.order); err == nil {
			t.Fatalf("%s 应拒绝强制撤离中的舰队", tc.name)
		}
	}

	// 同格整编：试图把撤离航母并入正常舰队必须拒绝。
	badAssign := map[string]string{}
	for _, unit := range state.Units {
		if unit.Faction == "A" && unit.Coord == carrier.Coord {
			badAssign[unit.ID] = normalFleetID
		}
	}
	if err := ValidateOrder(state, "A", Order{Type: "REORGANIZE_HEX", Coord: carrier.Coord, Assignments: badAssign}); err == nil {
		t.Fatal("REORGANIZE_HEX 不应允许把强制撤离舰并入正常舰队")
	}

	// 同格整编：保持撤离航母不动，仅整编同格其他正常舰队应允许，且撤离航母不受影响也不被加锁。
	keepAssign := map[string]string{}
	for _, unit := range state.Units {
		if unit.Faction == "A" && unit.Coord == carrier.Coord {
			if unit.Withdrawing {
				keepAssign[unit.ID] = FleetKey(unit)
			} else {
				keepAssign[unit.ID] = normalFleetID
			}
		}
	}
	carrier.MoveCooldown = 0
	if err := ValidateOrder(state, "A", Order{Type: "REORGANIZE_HEX", Coord: carrier.Coord, Assignments: keepAssign}); err != nil {
		t.Fatalf("同格正常舰队整编不应被路过的撤离舰阻断：%v", err)
	}
	ApplyImmediateOrganization(&state, Order{Type: "REORGANIZE_HEX", Coord: carrier.Coord, Assignments: keepAssign})
	if carrier.MoveCooldown != 0 || !carrier.Withdrawing {
		t.Fatalf("同格正常舰队整编不应改写撤离舰状态：cooldown=%d withdrawing=%v", carrier.MoveCooldown, carrier.Withdrawing)
	}

	// 若同格只有撤离舰队，REORGANIZE_HEX 应拒绝。
	for id, unit := range state.Units {
		if unit.Faction == "A" && unit.Coord == carrier.Coord && !unit.Withdrawing {
			delete(state.Units, id)
		}
	}
	onlyWithdraw := map[string]string{carrier.ID: FleetKey(carrier)}
	if err := ValidateOrder(state, "A", Order{Type: "REORGANIZE_HEX", Coord: carrier.Coord, Assignments: onlyWithdraw}); err == nil {
		t.Fatal("仅含撤离舰队的 hex 不应允许 REORGANIZE_HEX")
	}

	// 兜底执行层：即使强行写入 Destination 或绕过 ValidateOrder 调结算，自动航行和手动移动都不会执行。
	originCoord := carrier.Coord
	carrier.Destination = neighbor
	if events := resolveAutoNavigation(&state); len(events) != 0 || carrier.Coord != originCoord {
		t.Fatalf("强制撤离舰队不应执行自动航行：coord=%s events=%+v", carrier.Coord, events)
	}
	if events := ApplyImmediateMove(&state, Order{Type: "SET_MOVE", UnitID: carrier.ID, Coord: neighbor}); len(events) != 0 || carrier.Coord != originCoord {
		t.Fatalf("强制撤离舰队不应执行立即移动：coord=%s events=%+v", carrier.Coord, events)
	}
}
