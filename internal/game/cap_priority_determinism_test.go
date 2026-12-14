package game

import "testing"

func TestCAPPriorityNormalizationKeepsZeroRegardlessOfMapOrder(t *testing.T) {
	carrier := &Unit{
		ID: "cv", FleetID: "fleet", Faction: "A", Type: "CV",
		Card: ShipCard{HangarCapacity: 10, DeckCapacity: 4, ElevatorCount: 1},
	}
	state := State{Units: map[string]*Unit{carrier.ID: carrier}, Aircraft: map[string]*AirUnit{}}
	priorities := map[string]int{"p1": 5, "p2": 5, "p3": 0}
	for _, id := range []string{"p1", "p2", "p3"} {
		state.Aircraft[id] = &AirUnit{AircraftState: AircraftState{ID: id, Faction: "A", TaskID: "cap-fleet", TaskKind: "cap"}, CarrierID: carrier.ID}
	}

	for range 100 {
		for id, priority := range priorities {
			state.Aircraft[id].Priority = priority
		}
		EnsureAviation(&state)
		for id, aircraft := range state.Aircraft {
			if aircraft.Priority != 0 {
				t.Fatalf("同组 CAP 存在 0 优先级时必须稳定归一为 0：%s=%d", id, aircraft.Priority)
			}
		}
	}
}
