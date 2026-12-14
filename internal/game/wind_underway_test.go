package game

import "testing"

// —— 规则书 13.4：在航操作点数与双轨甲板模型 ——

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

func TestWindPointsUnderwayParaBoostsDeckLength(t *testing.T) {
	state, carrier := windUnderwayState("para", true)
	RefreshDeckLengths(&state)
	if got := carrier.Deck.Length; got != 9 {
		t.Fatalf("在航逆风作业长度应为 9，实际 %d", got)
	}
	if got := deckParkingLimit(state, carrier); got != 9 {
		t.Fatalf("在航逆风真实停机上限应为 9（超停1），实际 %d", got)
	}
}

func TestWindPointsStoppedParaNoBoost(t *testing.T) {
	state, carrier := windUnderwayState("para", false)
	RefreshDeckLengths(&state)
	if got := carrier.Deck.Length; got != 8 {
		t.Fatalf("停船逆风作业长度应为 8（无加成），实际 %d", got)
	}
	if got := deckParkingLimit(state, carrier); got != 8 {
		t.Fatalf("停船逆风真实停机上限应为 8，实际 %d", got)
	}
}

func TestWindPointsStoppedSameAllowsSingleSortie(t *testing.T) {
	state, carrier := windUnderwayState("same", false)
	RefreshDeckLengths(&state)
	if got := carrier.Deck.Length; got != 1 {
		t.Fatalf("停船顺风作业长度应为 1，实际 %d", got)
	}
	if got := deckLandingSpace(state, carrier); got != 1 {
		t.Fatalf("停船顺风空甲板应可降落 1 单位，实际 %d", got)
	}
	// 甲板上有 1 架待飞算子：可起飞但不可再降落。
	state.Aircraft["p1"] = &AirUnit{AircraftState: AircraftState{ID: "p1", Status: "deck"}, CarrierID: carrier.ID}
	if got := deckLaunchSpace(state, carrier); got != 1 {
		t.Fatalf("停船顺风仅 1 架待飞算子应可起飞，实际 %d", got)
	}
	if got := deckLandingSpace(state, carrier); got != 0 {
		t.Fatalf("停船顺风甲板有飞机时不应再允许降落，实际 %d", got)
	}
	// 甲板上有 2 架：本回合仍可先放飞 1 架，后续再逐架提升。
	state.Aircraft["p2"] = &AirUnit{AircraftState: AircraftState{ID: "p2", Status: "deck"}, CarrierID: carrier.ID}
	if got := deckLaunchSpace(state, carrier); got != 1 {
		t.Fatalf("停船顺风甲板有 2 架时仍应允许单架起飞，实际 %d", got)
	}
}

func TestWindPointsStoppedMetaConsumesTwoRealSlots(t *testing.T) {
	state, carrier := windUnderwayState("meta", false)
	RefreshDeckLengths(&state)
	if got := carrier.Deck.Length; got != 6 {
		t.Fatalf("停船侧顺风作业长度应为 6，实际 %d", got)
	}
	if got := deckReserveFor(state, carrier); got != 2 {
		t.Fatalf("停船侧顺风应预留 2 真实空位，实际 %d", got)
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

func TestOverparkAutoLowersNextTurn(t *testing.T) {
	state, carrier := windUnderwayState("para", true)
	RefreshDeckLengths(&state)
	// 甲板上停 9 架（超停 1）。
	for i := 0; i < 9; i++ {
		id := "p" + string(rune('0'+i))
		state.Aircraft[id] = &AirUnit{AircraftState: AircraftState{ID: id, Status: "deck", TaskKind: "cap", TaskID: "cap-1"}, CarrierID: carrier.ID}
	}
	updateOverparkLocks(&state)
	// 超停后应自动安排下降，甲板停机数回落到 8 或以下（升降机容量限制内）。
	if got := deckUsed(state, carrier.ID); got > 8 {
		t.Fatalf("超停后应自动降回真实长度以内，实际 %d", got)
	}
	if carrier.Deck.OverparkLocked {
		t.Fatal("超停自动降回后不应再锁定")
	}
}

func TestStoppedOrthoReserveOneSlot(t *testing.T) {
	state, carrier := windUnderwayState("ortho", false)
	RefreshDeckLengths(&state)
	if got := carrier.Deck.Length; got != 7 {
		t.Fatalf("停船侧逆风作业长度应为 7，实际 %d", got)
	}
	if got := deckReserveFor(state, carrier); got != 1 {
		t.Fatalf("停船侧逆风应预留 1 真实空位，实际 %d", got)
	}
}

func TestStoppedSameFullDeckAllowsSingleLaunch(t *testing.T) {
	state, carrier := windUnderwayState("same", false)
	RefreshDeckLengths(&state)
	for i := 0; i < 8; i++ {
		id := "p" + string(rune('0'+i))
		state.Aircraft[id] = &AirUnit{AircraftState: AircraftState{ID: id, Status: "deck"}, CarrierID: carrier.ID}
	}
	if got := deckLaunchSpace(state, carrier); got != 1 {
		t.Fatalf("停船顺风甲板停满时仍应允许单架起飞，实际 %d", got)
	}
	if got := deckLandingSpace(state, carrier); got != 0 {
		t.Fatalf("停船顺风甲板停满时不应允许降落，实际 %d", got)
	}
}
