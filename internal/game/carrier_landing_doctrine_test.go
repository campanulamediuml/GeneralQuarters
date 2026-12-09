package game

import "testing"

func carrierLandingDoctrineState(faction string) (State, *Unit, *Unit) {
	original := &Unit{ID: "cv-1", FleetID: "fleet", Faction: faction, Type: "CV", Name: "原母舰", Coord: "0101", Card: ShipCard{HangarCapacity: 10}, Deck: &FlightDeck{Length: 1}}
	alternate := &Unit{ID: "cv-2", FleetID: "fleet", Faction: faction, Type: "CV", Name: "僚舰", Coord: "0101", Card: ShipCard{HangarCapacity: 10}, Deck: &FlightDeck{Length: 6}}
	state := State{Units: map[string]*Unit{original.ID: original, alternate.ID: alternate}, Aircraft: map[string]*AirUnit{}}
	return state, original, alternate
}

func TestAmericanRecoveryUsesAnyAvailableCarrierInFleet(t *testing.T) {
	state, original, alternate := carrierLandingDoctrineState("A")
	plane := &AirUnit{AircraftState: AircraftState{ID: "us-cap", Faction: "A", Model: "F4F", Status: "recovery", Coord: original.Coord, Returning: true}, CarrierID: original.ID, OriginCarrierID: original.ID}
	state.Aircraft[plane.ID] = plane
	if host := landingCarrier(&state, plane, original); host != alternate {
		t.Fatalf("美军应能在原母舰可降时选择空位更多的同舰队航母：%+v", host)
	}
}

func TestAmericanRecoveryNeverUsesSeaplaneCruiser(t *testing.T) {
	state, original, alternate := carrierLandingDoctrineState("A")
	cruiser := &Unit{ID: "ca-1", FleetID: "fleet", Faction: "A", Type: "CA", Name: "重巡", Coord: original.Coord, Card: ShipCard{HangarCapacity: 100}, Deck: &FlightDeck{Length: 100}}
	state.Units[cruiser.ID] = cruiser
	original.Deck.Operation = "launch"
	plane := &AirUnit{AircraftState: AircraftState{ID: "us-sbd", Faction: "A", Model: "SBD", Kind: "dive_bomber", Status: "recovery", Coord: original.Coord, Returning: true, MaxRange: 10, RemainingRange: 5}, CarrierID: original.ID, OriginCarrierID: original.ID, OriginFleetID: original.FleetID}
	state.Aircraft[plane.ID] = plane

	if CanLandAircraft(state, cruiser) {
		t.Fatal("带水上飞机设施的重巡不能接收舰载机")
	}
	advanceAircraftReturn(&state, plane)
	if state.Aircraft[plane.ID] == nil || plane.CarrierID != alternate.ID {
		t.Fatalf("SBD 应备降同舰队航母，实际接收舰为 %s", plane.CarrierID)
	}
	if cruiser.Card.Aircraft != 0 {
		t.Fatalf("SBD 不应计入重巡在舰机数：%d", cruiser.Card.Aircraft)
	}
}

func TestJapaneseRecoveryStillPrefersOriginalCarrier(t *testing.T) {
	state, original, alternate := carrierLandingDoctrineState("B")
	plane := &AirUnit{AircraftState: AircraftState{ID: "jp-cap", Faction: "B", Model: "A6M2", Status: "recovery", Coord: original.Coord, Returning: true}, CarrierID: original.ID, OriginCarrierID: original.ID}
	state.Aircraft[plane.ID] = plane
	if host := landingCarrier(&state, plane, original); host != original {
		t.Fatalf("日军原母舰可降时不应改降僚舰：got=%v want=%v", host, original)
	}
	_ = alternate
}

func TestJapaneseDamagedAircraftCrashesOnAlternateCarrier(t *testing.T) {
	state, original, alternate := carrierLandingDoctrineState("B")
	original.Deck.Operation = "launch"
	plane := &AirUnit{AircraftState: AircraftState{ID: "jp-damaged", Faction: "B", Model: "D3A1", Status: "recovery", Coord: original.Coord, Returning: true, Damaged: true, MaxRange: 10, RemainingRange: 5}, CarrierID: original.ID, OriginCarrierID: original.ID, OriginFleetID: original.FleetID}
	state.Aircraft[plane.ID] = plane

	events := advanceAircraftReturn(&state, plane)
	if state.Aircraft[plane.ID] != nil {
		t.Fatal("日军受损飞机在非出击母舰着舰时应坠毁")
	}
	if !hasEvent(events, "damaged_diversion_crash") {
		t.Fatalf("应生成受损备降坠毁战报：%+v", events)
	}
	if alternate.Card.Aircraft != 0 {
		t.Fatalf("坠毁飞机不应计入接收舰机库：%d", alternate.Card.Aircraft)
	}
}

func TestJapaneseDamagedAircraftCanLandOnOriginalCarrier(t *testing.T) {
	state, original, _ := carrierLandingDoctrineState("B")
	plane := &AirUnit{AircraftState: AircraftState{ID: "jp-home", Faction: "B", Model: "D3A1", Status: "recovery", Coord: original.Coord, Returning: true, Damaged: true, MaxRange: 10, RemainingRange: 5}, CarrierID: original.ID, OriginCarrierID: original.ID}
	state.Aircraft[plane.ID] = plane

	advanceAircraftReturn(&state, plane)
	if state.Aircraft[plane.ID] == nil || plane.CarrierID != original.ID {
		t.Fatal("日军受损飞机返回原母舰不应触发异舰坠毁")
	}
}

func TestJapaneseDamagedLegacyReturnKeepsOriginBeforeDiversion(t *testing.T) {
	state, original, _ := carrierLandingDoctrineState("B")
	plane := &AirUnit{AircraftState: AircraftState{ID: "jp-legacy", Faction: "B", Model: "B5N2", Status: "recovery", Coord: original.Coord, Returning: true, Damaged: true, MaxRange: 10, RemainingRange: 5}, CarrierID: original.ID, OriginFleetID: original.FleetID}
	state.Aircraft[plane.ID] = plane
	delete(state.Units, original.ID)

	events := advanceAircraftReturn(&state, plane)
	if state.Aircraft[plane.ID] != nil || !hasEvent(events, "damaged_diversion_crash") {
		t.Fatalf("旧存档也应在备降改绑前保留原母舰并判异舰坠毁：%+v", events)
	}
}

func TestJapaneseUndamagedAircraftCanUseAlternateCarrier(t *testing.T) {
	state, original, alternate := carrierLandingDoctrineState("B")
	original.Deck.Operation = "launch"
	plane := &AirUnit{AircraftState: AircraftState{ID: "jp-undamaged", Faction: "B", Model: "D3A1", Status: "recovery", Coord: original.Coord, Returning: true, MaxRange: 10, RemainingRange: 5}, CarrierID: original.ID, OriginCarrierID: original.ID, OriginFleetID: original.FleetID}
	state.Aircraft[plane.ID] = plane

	advanceAircraftReturn(&state, plane)
	if state.Aircraft[plane.ID] == nil || plane.CarrierID != alternate.ID {
		t.Fatal("日军未受损飞机在原母舰无法起降时仍应可备降僚舰")
	}
}

func TestLaunchRecordsSortieCarrier(t *testing.T) {
	state, original, _ := carrierLandingDoctrineState("B")
	plane := &AirUnit{AircraftState: AircraftState{ID: "jp-launch", Faction: "B", Model: "A6M2", Status: "ready", TaskID: "cap", TaskKind: "cap"}, CarrierID: original.ID}
	state.Aircraft[plane.ID] = plane
	launchAirTask(&state, []*AirUnit{plane})
	if plane.OriginCarrierID != original.ID || plane.OriginFleetID != original.FleetID {
		t.Fatalf("放飞时应记录本次出击母舰与舰队：%+v", plane)
	}
}
