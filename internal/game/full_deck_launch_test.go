package game

import "testing"

func TestFullDeckAircraftLaunchBeforeSubsequentLift(t *testing.T) {
	carrier := &Unit{
		ID: "cve", FleetID: "fleet", Faction: "A", Type: "CVE", Coord: "0101", Strength: 2, Heading: "E", WindPoints: 1,
		Card: ShipCard{HangarCapacity: 10, Aircraft: 4, DeckCapacity: 4, ElevatorCount: 1},
		Deck: &FlightDeck{
			Length: 4, BaseLength: 4,
			Elevators: []*AircraftElevator{{ID: "e1", Capacity: 2, Status: "idle"}},
		},
	}
	state := State{Wind: "NE", Units: map[string]*Unit{carrier.ID: carrier}, Aircraft: map[string]*AirUnit{}}
	for _, id := range []string{"p1", "p2", "p3", "p4"} {
		state.Aircraft[id] = &AirUnit{
			AircraftState: AircraftState{
				ID: id, Faction: "A", Model: "SBD", Kind: "dive_bomber", Status: "service",
				TaskID: "transfer", TaskKind: "transfer", TargetCoord: "0202", Loadout: LoadoutTank, MaxRange: 20, RemainingRange: 20,
			},
			CarrierID: carrier.ID, ServiceTurns: 1,
		}
	}

	scheduleElevators(&state)
	if got := len(carrier.Deck.Elevators[0].AircraftIDs); got != 2 {
		t.Fatalf("单部升降机每回合应提升 2 个转场算子，实际提升 %d", got)
	}

	launched := 0
	for range 4 {
		AdvanceAviation(&state)
	}
	for _, aircraft := range state.Aircraft {
		if airborne(aircraft) {
			launched++
		}
	}
	if launched != 4 {
		t.Fatalf("停满甲板的 4 个算子应能先全部放飞，再让后续编队继续提升，实际放飞 %d", launched)
	}
}

func TestDeckReadyAircraftLaunchWithoutElevatorCapacity(t *testing.T) {
	carrier := &Unit{
		ID: "cv", FleetID: "fleet", Faction: "A", Type: "CV", Coord: "0101", Strength: 4,
		Card: ShipCard{HangarCapacity: 18, Aircraft: 8, DeckCapacity: 8, ElevatorCount: 3},
		Deck: &FlightDeck{
			Length: 8, BaseLength: 8,
			Elevators: []*AircraftElevator{
				{ID: "e1", Capacity: 2, Status: "idle"},
				{ID: "e2", Capacity: 2, Status: "idle"},
				{ID: "e3", Capacity: 2, Status: "idle"},
			},
		},
	}
	state := State{Units: map[string]*Unit{carrier.ID: carrier}, Aircraft: map[string]*AirUnit{}}
	ids := []string{"p1", "p2", "p3", "p4", "p5", "p6", "p7", "p8"}
	for _, id := range ids {
		state.Aircraft[id] = &AirUnit{
			AircraftState: AircraftState{
				ID: id, Faction: "A", Model: "SBD", Kind: "dive_bomber", Status: "deck",
				TaskID: "transfer", TaskKind: "transfer", TargetCoord: "0202", Loadout: LoadoutTank, MaxRange: 20, RemainingRange: 20,
			},
			CarrierID: carrier.ID, ServiceTurns: 1,
		}
	}

	AdvanceAviation(&state)
	for _, id := range ids {
		if !airborne(state.Aircraft[id]) {
			t.Fatalf("甲板待发的 8 个算子不应受 6 个升降机名额限制：%s=%s", id, state.Aircraft[id].Status)
		}
	}
	for _, elevator := range carrier.Deck.Elevators {
		if elevator.Status != "idle" || len(elevator.AircraftIDs) != 0 {
			t.Fatalf("甲板直接起飞不应占用升降机：%+v", elevator)
		}
	}
}

func TestStoppedSideTailwindAtMinimumLaunchesThenLiftsOnePerTurn(t *testing.T) {
	carrier := &Unit{
		ID: "cv", FleetID: "fleet", Faction: "A", Type: "CV", Coord: "0101", Strength: 4, Heading: "SE", StopTurns: 4,
		Card: ShipCard{HangarCapacity: 10, Aircraft: 3, DeckCapacity: 4, ElevatorCount: 1},
		Deck: &FlightDeck{
			Length: 1, BaseLength: 4,
			Elevators: []*AircraftElevator{{ID: "e1", Capacity: 2, Status: "idle"}},
		},
	}
	state := State{Wind: "NE", Units: map[string]*Unit{carrier.ID: carrier}, Aircraft: map[string]*AirUnit{}}
	for index, id := range []string{"p1", "p2", "p3"} {
		status := "deck"
		if index == 2 {
			status = "service"
		}
		state.Aircraft[id] = &AirUnit{
			AircraftState: AircraftState{
				ID: id, Faction: "A", Model: "SBD", Kind: "dive_bomber", Status: status,
				TaskID: "transfer", TaskKind: "transfer", TargetCoord: "0202", Loadout: LoadoutTank, MaxRange: 20, RemainingRange: 20,
			},
			CarrierID: carrier.ID, ServiceTurns: 1,
		}
	}

	AdvanceAviation(&state)
	if !airborne(state.Aircraft["p1"]) || airborne(state.Aircraft["p2"]) || state.Aircraft["p3"].Status != "service" {
		t.Fatalf("停船侧顺风扣到 1 后应只放飞一架：p1=%s p2=%s p3=%s", state.Aircraft["p1"].Status, state.Aircraft["p2"].Status, state.Aircraft["p3"].Status)
	}
	AdvanceAviation(&state)
	if !airborne(state.Aircraft["p2"]) || state.Aircraft["p3"].Status != "elevator" {
		t.Fatalf("第二架放飞后，后续成员应在同回合开始提升：p2=%s p3=%s", state.Aircraft["p2"].Status, state.Aircraft["p3"].Status)
	}
}

// singleDeckCarrier 返回只带一艘 8 格甲板航母的沙盒对局：风从 SE 来，舰艏朝向由 heading 决定；
// underway 为真时舰队持有在航操作点数，否则按停船第 2 回合计。
func singleDeckCarrier(t *testing.T, heading string, underway bool) (State, *Unit) {
	t.Helper()
	state := sandboxState(t)
	carrier := state.Units["a2-cv-01"]
	if carrier == nil || !IsCarrier(carrier) {
		t.Fatal("沙盒缺少测试用航母 a2-cv-01")
	}
	state.Wind = "SE"
	state.Aircraft = map[string]*AirUnit{}
	for id, unit := range state.Units {
		if unit == nil {
			continue
		}
		if FleetKey(unit) == FleetKey(carrier) {
			// 在航看的是舰队里任意一艘的操作点数，整支舰队同停同走。
			unit.WindPoints = 0
			unit.StopTurns = 1
			if underway {
				unit.WindPoints = 1
				unit.StopTurns = 0
			}
		}
		// 美军返航机在原母舰收不了时会分流到同舰队的别的航母，这里只留一艘。
		if unit.Faction == carrier.Faction && IsCarrier(unit) && id != carrier.ID {
			delete(state.Units, id)
		}
	}
	carrier.Heading = heading
	carrier.Deck.BaseLength = 8
	RefreshDeckLengths(&state)
	return state, carrier
}

// 顺风停船作业长度 4：T1 放飞 4 架后，T2 要能把甲板上剩下的 4 架接着放飞。
// 结算时放飞的编队带着“刚放飞”显示标记进入下一回合（任务栏显示起飞中），
// 这个标记不能被当成“本回合已放飞”去占起飞容量；占容量的只有下命令时当场放飞的。
func TestLaunchValidationIgnoresPlanesLaunchedLastTurn(t *testing.T) {
	state, carrier := singleDeckCarrier(t, "NW", false)
	if carrier.Deck.Length != 4 {
		t.Fatalf("顺风停船第 2 回合作业长度应为 4，实际 %d", carrier.Deck.Length)
	}
	left := []*AirUnit{}
	for i := 0; i < 8; i++ {
		id := "p" + string(rune('0'+i))
		aircraft := &AirUnit{AircraftState: AircraftState{
			ID: id, Faction: carrier.Faction, Model: "SBD", Kind: "dive_bomber", Status: "deck",
			TaskID: "strike-1", TaskKind: "transfer", TargetCoord: "0202", Loadout: LoadoutTank, MaxRange: 20, RemainingRange: 20,
		}, CarrierID: carrier.ID, ServiceTurns: 1}
		state.Aircraft[id] = aircraft
		left = append(left, aircraft)
	}

	AdvanceAviation(&state)
	launched, waiting := 0, []*AirUnit{}
	for _, aircraft := range left {
		if airborne(aircraft) {
			launched++
		} else {
			waiting = append(waiting, aircraft)
		}
	}
	if launched != 4 || len(waiting) != 4 {
		t.Fatalf("T1 应放飞 4 架、留下 4 架，实际放飞 %d、留下 %d", launched, len(waiting))
	}
	// 结算时放飞的编队带着“刚放飞”显示标记进入新回合（任务栏显示起飞中），但它不该再占起飞容量。
	if !airborne(left[0]) || !left[0].Launched || left[0].LaunchedOnOrder {
		t.Fatalf("夹具：T1 结算时放飞的飞机在新回合里应已升空、带显示标记、不带容量标记：升空 %v、显示 %v、容量 %v",
			airborne(left[0]), left[0].Launched, left[0].LaunchedOnOrder)
	}
	if err := validateLaunchCapacity(state, waiting); err != nil {
		t.Fatalf("T2 再放飞剩下的 4 架不应被上一回合放飞的占用容量：%v", err)
	}

	AdvanceAviation(&state)
	for _, aircraft := range waiting {
		if !airborne(aircraft) {
			t.Fatalf("T2 应放飞甲板上剩下的算子：%s=%s", aircraft.ID, aircraft.Status)
		}
	}
}

// 逆风在航：修正后的作业长度不会超过真实甲板，是 8 而不是 9。
// 甲板摆满 8 架时一回合可以全部放飞，但既不能再降落也不能再提升。
func TestUnderwayHeadwindFullDeckLaunchesAllAndCannotRecover(t *testing.T) {
	state, carrier := singleDeckCarrier(t, "SE", true)
	if carrier.Deck.Length != 8 {
		t.Fatalf("逆风在航作业长度应等于真实甲板 8，实际 %d", carrier.Deck.Length)
	}
	if got := deckParkingLimit(state, carrier); got != 8 {
		t.Fatalf("逆风在航停机上限应等于真实甲板 8，实际 %d", got)
	}
	for i := 0; i < 8; i++ {
		id := "d" + string(rune('0'+i))
		state.Aircraft[id] = &AirUnit{AircraftState: AircraftState{
			ID: id, Faction: carrier.Faction, Model: "SBD", Kind: "dive_bomber", Status: "deck",
			TaskID: "strike-1", TaskKind: "transfer", TargetCoord: "0202", Loadout: LoadoutTank, MaxRange: 20, RemainingRange: 20,
		}, CarrierID: carrier.ID, ServiceTurns: 1}
	}
	if landing, lifting := deckLandingSpace(state, carrier), deckLiftSpace(state, carrier); landing != 0 || lifting != 0 {
		t.Fatalf("逆风在航甲板摆满时不应再降落或提升：降落 %d、提升 %d", landing, lifting)
	}
	if got := deckLaunchSpace(state, carrier); got != 8 {
		t.Fatalf("逆风在航甲板摆满时仍应有 8 个起飞位，实际 %d", got)
	}

	AdvanceAviation(&state)
	for id, aircraft := range state.Aircraft {
		if !airborne(aircraft) {
			t.Fatalf("逆风在航应一回合放飞甲板上全部 8 架：%s=%s", id, aircraft.Status)
		}
	}
}
