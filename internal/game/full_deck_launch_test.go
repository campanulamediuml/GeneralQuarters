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
