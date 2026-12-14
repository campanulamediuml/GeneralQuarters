package game

import (
	"strings"
	"testing"
)

func TestGroundTransferLeavesReturningMembersOutOfGroupResolution(t *testing.T) {
	home := &Airfield{ID: "home", Faction: "A", Name: "原机场", Coord: "0201", Type: AirfieldMedium, Runways: 1, Strength: 5, MaxStrength: 5}
	destination := &Airfield{ID: "destination", Faction: "A", Name: "目的机场", Coord: "0301", Type: AirfieldMedium, Runways: 1, Strength: 5, MaxStrength: 5}
	leader := &AirfieldAirUnit{AircraftState: AircraftState{
		ID: "leader", Faction: "A", Model: "SBD", Kind: "dive_bomber", Status: "transfer", TaskID: "transfer", TaskKind: "transfer",
		Coord: destination.Coord, OriginCoord: home.Coord, TargetCoord: destination.Coord, MaxRange: 20, RemainingRange: 20,
	}, AirfieldID: home.ID}
	returning := &AirfieldAirUnit{AircraftState: AircraftState{
		ID: "returning", Faction: "A", Model: "SBD", Kind: "dive_bomber", Status: "transfer", TaskID: "transfer", TaskKind: "transfer",
		Coord: home.Coord, OriginCoord: home.Coord, TargetCoord: home.Coord, Returning: true, MaxRange: 20, RemainingRange: 20,
	}, AirfieldID: home.ID}
	state := State{
		Map:       MapDefinition{Rows: 5, Cols: 5},
		Airfields: map[string]*Airfield{home.ID: home, destination.ID: destination},
		GroundAir: map[string]*AirfieldAirUnit{leader.ID: leader, returning.ID: returning},
	}

	advanceGroundTransfer(&state, leader)
	if returning.Coord != home.Coord || returning.AirfieldID != home.ID || !returning.Returning {
		t.Fatalf("返航成员不应被转场编队带走：%+v", returning)
	}
	if leader.AirfieldID != destination.ID || leader.Returning {
		t.Fatalf("未返航成员仍应正常抵达目的地：%+v", leader)
	}
}

func TestGroundTransferExplicitFleetIgnoresCoLocatedAirfield(t *testing.T) {
	airfield := &Airfield{ID: "af", Faction: "A", Name: "同格机场", Coord: "0301", Type: AirfieldMedium, Runways: 1, Strength: 5, MaxStrength: 5}
	target := &Unit{ID: "cv-target", FleetID: "target-fleet", Faction: "A", Type: "CV", Name: "目标航母", Coord: airfield.Coord, Strength: 4, Card: ShipCard{HangarCapacity: 5}, Deck: &FlightDeck{}}
	other := &Unit{ID: "cv-other", FleetID: "other-fleet", Faction: "A", Type: "CV", Name: "其他航母", Coord: airfield.Coord, Strength: 4, Card: ShipCard{HangarCapacity: 5}, Deck: &FlightDeck{}}
	plane := &AirfieldAirUnit{AircraftState: AircraftState{
		ID: "plane", Faction: "A", Model: "SBD", Kind: "dive_bomber", Status: "transfer", TaskID: "transfer", TaskKind: "transfer",
		Coord: airfield.Coord, OriginCoord: "0201", TargetCoord: airfield.Coord, TargetFleetID: target.FleetID, MaxRange: 20, RemainingRange: 20,
	}, AirfieldID: "home"}
	state := State{
		Map:       MapDefinition{Rows: 5, Cols: 5},
		Airfields: map[string]*Airfield{airfield.ID: airfield},
		Units:     map[string]*Unit{target.ID: target, other.ID: other},
		Aircraft:  map[string]*AirUnit{},
		GroundAir: map[string]*AirfieldAirUnit{plane.ID: plane},
	}

	advanceGroundTransfer(&state, plane)
	boarded := state.Aircraft[plane.ID]
	if boarded == nil || boarded.CarrierID != target.ID || state.GroundAir[plane.ID] != nil {
		t.Fatalf("显式点选舰队时必须登上该舰队航母，而不是同格机场或其他舰队：boarded=%+v ground=%+v", boarded, state.GroundAir[plane.ID])
	}
	if target.Card.Aircraft != 1 || other.Card.Aircraft != 0 {
		t.Fatalf("航母接收方错误：target=%d other=%d", target.Card.Aircraft, other.Card.Aircraft)
	}
}

func submarineAirfieldState(seed uint64) (State, *Submarine, *Unit) {
	coord := "0202"
	escort := &Unit{ID: "dd", FleetID: "fleet", Faction: "B", Type: "DD", Coord: coord, Strength: 1, Card: ShipCard{DepthCharges: 2, SpeedClass: "normal"}}
	sub := &Submarine{ID: "sub", Faction: "A", Name: "潜艇", Coord: coord, Deployed: true, Discovered: true, DiscoveredBy: escort.Faction, TrackedFleetID: escort.FleetID}
	state := State{
		Map:        MapDefinition{Rows: 4, Cols: 4, Cells: []MapCell{{Coord: coord, Terrain: "island"}}},
		Airfields:  map[string]*Airfield{"af": {ID: "af", Faction: "B", Coord: coord}},
		Units:      map[string]*Unit{escort.ID: escort},
		Submarines: map[string]*Submarine{sub.ID: sub},
		RNGState:   seed,
	}
	return state, sub, escort
}

func TestSubmarineCanEnterAirfieldHexAndReceivesBeachModifiers(t *testing.T) {
	state, sub, escort := submarineAirfieldState(1)
	if !submarineCanEnter(state, sub.Coord) {
		t.Fatal("邻近开阔水面的机场格应允许潜艇进入")
	}
	fleet := fleetMembers(&state, escort.FleetID)
	if got := subBattleModifiers(state, sub, fleet); got != 2 {
		t.Fatalf("机场滩头的潜艇战修正应为 +2，实际 %+d", got)
	}

	foundMissReport := false
	for seed := uint64(1); seed <= 20 && !foundMissReport; seed++ {
		state, sub, _ = submarineAirfieldState(seed)
		events := resolveDepthChargeTracking(&state, sub)
		for _, event := range events {
			if event.Type != "depth_charge" {
				continue
			}
			foundMissReport = true
			if !strings.Contains(event.Text, "命中率10%") {
				t.Fatalf("机场滩头的深弹命中率应为 5%%+5%%=10%%，实际战报：%s", event.Text)
			}
		}
	}
	if !foundMissReport {
		t.Fatal("测试种子未产生深弹未命中战报，无法核对命中率")
	}
}

func TestSplitWithoutWorkingSonarKeepsSubmarineTrackingOnMainFleet(t *testing.T) {
	main := &Unit{ID: "main-dd", FleetID: "fleet", Faction: "A", Type: "DD", Coord: "0101", Strength: 1, Card: ShipCard{DepthCharges: 2}}
	damaged := &Unit{ID: "damaged-dd", FleetID: "fleet", Faction: "A", Type: "DD", Coord: "0101", Strength: 1, Card: ShipCard{DepthCharges: 2}, Damage: &ShipDamage{SonarDisabled: true}}
	sub := &Submarine{ID: "sub", Faction: "B", Coord: "0101", Deployed: true, Discovered: true, DiscoveredBy: "A", TrackedFleetID: "fleet"}
	state := State{
		Units:      map[string]*Unit{main.ID: main, damaged.ID: damaged},
		Submarines: map[string]*Submarine{sub.ID: sub},
	}

	ApplySplitFleet(&state, Order{Type: "SPLIT_FLEET", UnitID: main.ID, SplitIDs: []string{damaged.ID}})
	if sub.TrackedFleetID != "fleet" {
		t.Fatalf("拆出的分队声呐损坏，没有可用反潜舰，追踪权应留在主队，实际转给 %s", sub.TrackedFleetID)
	}
	if damaged.FleetID == "fleet" {
		t.Fatal("测试前提：驱逐舰仍应正常拆出，只是不能接收反潜追踪权")
	}
}

func TestNonDeliveryTurnDoesNotExposeUnloadingFleet(t *testing.T) {
	state, airfield := shoreTestState(t)
	addTransport(t, &state, "a-trs-01", airfield.Coord)
	ensureFleetTracking(&state)
	state.FleetStays["TG-TRS"] = airfield.Coord
	state.FleetSessions["TG-TRS"] = 4
	transport := state.Units["a-trs-01"]

	events := resolveUnloading(&state)
	if transport.Card.Cargo != 3 {
		t.Fatalf("非卸货回合不应减少货物，实际 %d", transport.Card.Cargo)
	}
	if hasEvent(events, "fleet_exposed") || hasEvent(events, "troop_unloading") || len(events) != 0 {
		t.Fatalf("非卸货回合不应生成卸载或暴露战报：%+v", events)
	}
	if contact := state.Contacts["B"]["TG-TRS"]; contact != nil {
		t.Fatalf("非卸货回合不应生成或刷新 4 级情报：%+v", contact)
	}
}
