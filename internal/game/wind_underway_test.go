package game

import "testing"

// —— 规则书 5.4：在航操作点数与双轨甲板模型 ——

func windUnderwayState(relation string, underway bool) (State, *Unit) {
	state := State{
		Wind:     "SE",
		Units:    map[string]*Unit{},
		Aircraft: map[string]*AirUnit{},
	}
	heading := "SE"
	switch relation {
	case "para":
		heading = "SE"
	case "ortho":
		heading = "E"
	case "meta":
		heading = "W"
	case "same":
		heading = "NW"
	}
	carrier := &Unit{
		ID: "cv-1", FleetID: "fleet", Faction: "A", Type: "CV", Name: "测试航母",
		Coord: "0101", Heading: heading,
		Card: ShipCard{HangarCapacity: 20},
		Deck: &FlightDeck{Length: 8, BaseLength: 8, Elevators: []*AircraftElevator{{ID: "e1", Capacity: 4, Status: "idle"}}},
	}
	if underway {
		carrier.WindPoints = 2
		carrier.MoveCooldown = 1
	}
	state.Units[carrier.ID] = carrier
	return state, carrier
}

func TestWindPointsUnderwayParaCapsAtRealDeckLength(t *testing.T) {
	state, carrier := windUnderwayState("para", true)
	RefreshDeckLengths(&state)
	// 修正后的作业长度不超过真实甲板：逆风的 +1 在航时被甲板长度封顶，不会再多出停机位。
	if got := carrier.Deck.Length; got != 8 {
		t.Fatalf("在航逆风作业长度应等于真实甲板 8，实际 %d", got)
	}
	if got := deckParkingLimit(state, carrier); got != 8 {
		t.Fatalf("在航逆风停机上限应等于真实甲板 8，实际 %d", got)
	}
}

func TestWindPointsStoppedParaFirstTurnKeepsBaseLength(t *testing.T) {
	state, carrier := windUnderwayState("para", false)
	RefreshDeckLengths(&state)
	if got := carrier.Deck.Length; got != 8 {
		t.Fatalf("停船首回合逆风作业长度应为 8（风向+1抵消停船-1），实际 %d", got)
	}
	if got := deckParkingLimit(state, carrier); got != 8 {
		t.Fatalf("停船逆风真实停机上限应为 8，实际 %d", got)
	}
	AdvanceMovementCooldown(&state)
	RefreshDeckLengths(&state)
	if got := carrier.Deck.Length; got != 7 {
		t.Fatalf("停船第 2 回合逆风作业长度应为 7，实际 %d", got)
	}
}

func TestWindPointsStoppedSameStartsAtFive(t *testing.T) {
	state, carrier := windUnderwayState("same", false)
	RefreshDeckLengths(&state)
	if got := carrier.Deck.Length; got != 5 {
		t.Fatalf("停船首回合顺风作业长度应为 5（8-2-1），实际 %d", got)
	}
	if got := deckLandingSpace(state, carrier); got != 5 {
		t.Fatalf("停船顺风空甲板首回合应可降落 5 单位，实际 %d", got)
	}
	// 甲板上已有 1 架：还可起飞/降落 4 架。
	state.Aircraft["p1"] = &AirUnit{AircraftState: AircraftState{ID: "p1", Status: "deck"}, CarrierID: carrier.ID}
	if got := deckLaunchSpace(state, carrier); got != 5 {
		t.Fatalf("停船顺风首回合应有 5 个起飞位，实际 %d", got)
	}
	if got := deckLandingSpace(state, carrier); got != 4 {
		t.Fatalf("甲板有 1 架时应剩 4 个降落位，实际 %d", got)
	}
	state.Aircraft["p2"] = &AirUnit{AircraftState: AircraftState{ID: "p2", Status: "deck"}, CarrierID: carrier.ID}
	if got := deckLiftSpace(state, carrier); got != 3 {
		t.Fatalf("甲板有 2 架时应还能提升 3 架，实际 %d", got)
	}
}

func TestWindPointsStoppedMetaLength(t *testing.T) {
	state, carrier := windUnderwayState("meta", false)
	RefreshDeckLengths(&state)
	if got := carrier.Deck.Length; got != 6 {
		t.Fatalf("停船首回合侧顺风作业长度应为 6，实际 %d", got)
	}
	if got := deckReserveFor(state, carrier); got != 1 {
		t.Fatalf("侧顺风应预留 1 真实空位，实际 %d", got)
	}
}

func TestWindPointsUnderwaySameConsumesTwoRealSlots(t *testing.T) {
	state, carrier := windUnderwayState("same", true)
	RefreshDeckLengths(&state)
	if got := carrier.Deck.Length; got != 6 {
		t.Fatalf("在航顺风作业长度应为 6，实际 %d", got)
	}
	if got := deckReserveFor(state, carrier); got != 2 {
		t.Fatalf("在航顺风应预留 2 真实空位，实际 %d", got)
	}
}

func TestWindPointsResetOnMovableTurn(t *testing.T) {
	state, carrier := windUnderwayState("para", true)
	if !FleetUnderway(state, "fleet") {
		t.Fatal("持有操作点数时应在航")
	}
	AdvanceMovementCooldown(&state)
	if carrier.WindPoints != 0 {
		t.Fatalf("冷却归零后操作点数应归零，实际 %d", carrier.WindPoints)
	}
	if FleetUnderway(state, "fleet") {
		t.Fatal("操作点数归零后应为停船")
	}
}

func TestWindPointsGrantedOnMove(t *testing.T) {
	state, carrier := windUnderwayState("para", false)
	carrier.Card.SpeedClass = "normal"
	ApplyMoveCooldown(&state, carrier)
	if carrier.WindPoints <= 0 {
		t.Fatalf("移动后应获得在航操作点数，实际 %d", carrier.WindPoints)
	}
}

func TestStoppedOrthoReservesNoRealSlot(t *testing.T) {
	state, carrier := windUnderwayState("ortho", false)
	RefreshDeckLengths(&state)
	if got := carrier.Deck.Length; got != 7 {
		t.Fatalf("停船侧逆风作业长度应为 7，实际 %d", got)
	}
	// 侧逆风的作业长度不超过真实甲板，跑道位已经计入作业长度，不再额外占真实停机位。
	if got := deckReserveFor(state, carrier); got != 0 {
		t.Fatalf("侧逆风不应额外预留真实空位，实际 %d", got)
	}
}

func TestUnderwayParaFullDeckCannotLandOrLift(t *testing.T) {
	state, carrier := windUnderwayState("para", true)
	RefreshDeckLengths(&state)
	for i := 0; i < 7; i++ {
		id := "p" + string(rune('0'+i))
		state.Aircraft[id] = &AirUnit{AircraftState: AircraftState{ID: id, Status: "deck"}, CarrierID: carrier.ID}
	}
	// 逆风在航作业长度等于真实甲板：停了 7 架还能再降落或提升最后 1 架。
	if got := deckLandingSpace(state, carrier); got != 1 {
		t.Fatalf("逆风在航停了 7 架时应还能再降 1 架，实际 %d", got)
	}
	if got := deckLiftSpace(state, carrier); got != 1 {
		t.Fatalf("逆风在航停了 7 架时应还能再提升 1 架，实际 %d", got)
	}
	state.Aircraft["p7"] = &AirUnit{AircraftState: AircraftState{ID: "p7", Status: "recovery"}, CarrierID: carrier.ID}
	if deckLandingSpace(state, carrier) != 0 || deckLiftSpace(state, carrier) != 0 {
		t.Fatal("逆风在航甲板停满 8 架后不能再降落或提升")
	}
}

func TestStoppedSameFullDeckCanOnlyLaunch(t *testing.T) {
	state, carrier := windUnderwayState("same", false)
	RefreshDeckLengths(&state)
	for i := 0; i < 8; i++ {
		id := "p" + string(rune('0'+i))
		state.Aircraft[id] = &AirUnit{AircraftState: AircraftState{ID: id, Status: "deck"}, CarrierID: carrier.ID}
	}
	if got := deckLaunchSpace(state, carrier); got != 5 {
		t.Fatalf("停船顺风甲板停满时仍应允许已有算子起飞，实际 %d", got)
	}
	if got := deckLandingSpace(state, carrier); got != 0 {
		t.Fatalf("停船顺风甲板停满时不应允许降落，实际 %d", got)
	}
	if got := deckLiftSpace(state, carrier); got != 0 {
		t.Fatalf("停船顺风甲板停满时不应继续提升，实际 %d", got)
	}
}

func TestStoppedPenaltyCapsAtTwoAndMovementResets(t *testing.T) {
	state, carrier := windUnderwayState("same", false)
	for _, want := range []int{5, 4, 4, 4} {
		RefreshDeckLengths(&state)
		if carrier.Deck.Length != want {
			t.Fatalf("连续停船顺风作业长度错误：期望 %d，实际 %d（停留计数 %d）", want, carrier.Deck.Length, carrier.StopTurns)
		}
		AdvanceMovementCooldown(&state)
	}
	carrier.Card.SpeedClass = "normal"
	ApplyMoveCooldown(&state, carrier)
	if carrier.StopTurns != 0 {
		t.Fatalf("移动应重置停船计数，实际 %d", carrier.StopTurns)
	}
	RefreshDeckLengths(&state)
	if carrier.Deck.Length != 6 {
		t.Fatalf("移动后在航顺风应恢复为基础长度-2，实际 %d", carrier.Deck.Length)
	}
	for carrier.MoveCooldown > 0 {
		AdvanceMovementCooldown(&state)
	}
	RefreshDeckLengths(&state)
	if carrier.Deck.Length != 5 {
		t.Fatalf("再次停船顺风应从 5 重新开始，实际 %d", carrier.Deck.Length)
	}
}

func TestStoppedPenaltyIgnoresHeading(t *testing.T) {
	for relation, want := range map[string]int{"para": 8, "ortho": 7, "meta": 6, "same": 5} {
		state, carrier := windUnderwayState(relation, false)
		RefreshDeckLengths(&state)
		if carrier.Deck.Length != want {
			t.Fatalf("停船首回合%s作业长度应为 %d，实际 %d", relation, want, carrier.Deck.Length)
		}
	}
	// 调整朝向只换风向修正，不清零停船扣减。
	state, carrier := windUnderwayState("same", false)
	AdvanceMovementCooldown(&state)
	RefreshDeckLengths(&state)
	if carrier.Deck.Length != 4 {
		t.Fatalf("停船第 2 回合顺风作业长度应为 4，实际 %d", carrier.Deck.Length)
	}
	if events := SetFleetHeading(&state, "fleet", "SE"); len(events) != 1 {
		t.Fatalf("停船舰队应可调整朝向：%+v", events)
	}
	if carrier.StopTurns == 0 {
		t.Fatal("调整朝向不应重置停船扣减计数")
	}
	RefreshDeckLengths(&state)
	if carrier.Deck.Length != 7 {
		t.Fatalf("转向逆风后作业长度应为 7（8+1-2），实际 %d", carrier.Deck.Length)
	}
}

func TestStoppedSmallCarrierTailwindCannotOperate(t *testing.T) {
	state := State{Wind: "SE", Units: map[string]*Unit{}, Aircraft: map[string]*AirUnit{}}
	carrier := &Unit{
		ID: "cve", FleetID: "fleet", Faction: "A", Type: "CVE", Coord: "0101", Heading: "NW",
		Card: ShipCard{HangarCapacity: 10},
		Deck: &FlightDeck{Length: 4, BaseLength: 4, Elevators: []*AircraftElevator{{ID: "e1", Capacity: 4, Status: "idle"}}},
	}
	state.Units[carrier.ID] = carrier
	RefreshDeckLengths(&state)
	if carrier.Deck.Length != 1 {
		t.Fatalf("4 格甲板顺风停船首回合作业长度应为 1，实际 %d", carrier.Deck.Length)
	}
	AdvanceMovementCooldown(&state)
	RefreshDeckLengths(&state)
	if carrier.Deck.Length != 0 {
		t.Fatalf("4 格甲板顺风停船第 2 回合作业长度应为 0，实际 %d", carrier.Deck.Length)
	}
	state.Aircraft["p1"] = &AirUnit{AircraftState: AircraftState{ID: "p1", Status: "deck"}, CarrierID: carrier.ID}
	if deckLandingSpace(state, carrier) != 0 || deckLiftSpace(state, carrier) != 0 {
		t.Fatal("作业长度为 0 时不应允许降落或提升")
	}
	carrier.WindPoints = 2
	RefreshDeckLengths(&state)
	if carrier.Deck.Length != 2 {
		t.Fatalf("顺风在航作业长度应为 2，实际 %d", carrier.Deck.Length)
	}
}

func TestWindViewReportsStopPenalty(t *testing.T) {
	state, carrier := windUnderwayState("same", false)
	state.HeadingChanged = map[string]bool{}
	AdvanceMovementCooldown(&state)
	RefreshDeckLengths(&state)
	view := VisibleWind(state, "A")
	if len(view.Fleets) != 1 {
		t.Fatalf("应只返回己方一支舰队的风向视图：%+v", view.Fleets)
	}
	fleet := view.Fleets[0]
	if fleet.Underway || fleet.StopPenalty != 2 || fleet.DeckModifier != -4 {
		t.Fatalf("停船第 2 回合顺风应为扣减 2、合计 -4，实际 %+v", fleet)
	}
	if carrier.Deck.Length != 8+fleet.DeckModifier {
		t.Fatalf("视图修正 %d 与作业长度 %d 对不上", fleet.DeckModifier, carrier.Deck.Length)
	}
	carrier.WindPoints = 3
	RefreshDeckLengths(&state)
	fleet = VisibleWind(state, "A").Fleets[0]
	if !fleet.Underway || fleet.StopPenalty != 0 || fleet.DeckModifier != -2 {
		t.Fatalf("在航顺风应无停船扣减、合计 -2，实际 %+v", fleet)
	}
}
