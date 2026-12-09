package game

import (
	"strings"
	"testing"
)

func prepareCarrierReturnOpportunity(t *testing.T) (State, *AirUnit, *Unit, string) {
	t.Helper()
	state := sandboxState(t)
	carrier := state.Units["a2-cv-01"]
	aircraft := &AirUnit{AircraftState: AircraftState{ID: "return-strike", Faction: "A", Model: "SBD", Kind: "dive_bomber",
		Status: "attack", Strength: 2, AntiShip: 4, AntiGround: 2, TaskID: "return-strike", TaskKind: "attack",
		Coord: "0608", OriginCoord: carrier.Coord, Returning: true, OpportunityAttack: true,
		Loadout: LoadoutBomb, RemainingRange: 20, MaxRange: 20}, CarrierID: carrier.ID,
	}
	state.Aircraft = map[string]*AirUnit{aircraft.ID: aircraft}
	enemy := state.Units["b2-bb-01"]
	for _, unit := range state.Units {
		if FleetKey(unit) == FleetKey(enemy) {
			unit.Card.HeavyAA = 0
			unit.Card.LightAA = 0
		}
	}
	next := nextFlightCoord(state, aircraft, carrier.Coord)
	if next == "" {
		t.Fatal("返航路径没有下一格")
	}
	for _, unit := range state.Units {
		if FleetKey(unit) == FleetKey(enemy) {
			unit.Coord = next
		}
	}
	return state, aircraft, carrier, next
}

func TestCarrierStrikeAttacksFleetPassedDuringReturn(t *testing.T) {
	state, aircraft, _, encounter := prepareCarrierReturnOpportunity(t)
	events := advanceAircraftReturn(&state, aircraft)
	if aircraft.Coord != encounter {
		t.Fatalf("编队应在遭遇格%s攻击，实际%s", encounter, aircraft.Coord)
	}
	if len(state.AirCombats) != 1 {
		t.Fatalf("经过敌方舰队所在格应发动一次空袭，实际%d次", len(state.AirCombats))
	}
	if !aircraft.Returning || aircraft.OpportunityAttack || !aircraft.Bombed {
		t.Fatalf("机会攻击后应耗掉挂载并继续返航：%+v", aircraft)
	}
	found := false
	for _, event := range events {
		if event.Type == "attack_return_opportunity" && strings.Contains(event.Text, "接敌成功") && strings.Contains(event.Text, "成功率") {
			found = true
		}
	}
	if !found {
		t.Fatalf("缺少含接敌判定的返航机会攻击战报：%+v", events)
	}
	advanceAircraftReturn(&state, aircraft)
	if len(state.AirCombats) != 1 {
		t.Fatal("同一波挂载不能重复发动机会攻击")
	}
}

func TestCompletedStrikeDoesNotAttackAgainDuringReturn(t *testing.T) {
	state, aircraft, _, encounter := prepareCarrierReturnOpportunity(t)
	aircraft.OpportunityAttack = false
	aircraft.Bombed = true
	advanceAircraftReturn(&state, aircraft)
	if len(state.AirCombats) != 0 {
		t.Fatal("已经完成投弹的返航编队不能再次攻击")
	}
	if aircraft.Coord == encounter {
		t.Fatal("没有触发攻击的编队应继续返航")
	}
}

func TestGroundStrikeAttacksFleetPassedDuringReturn(t *testing.T) {
	state, carrierPlane, _, encounter := prepareCarrierReturnOpportunity(t)
	delete(state.Aircraft, carrierPlane.ID)
	home := &Airfield{ID: "return-home", Faction: "A", Type: "small", Coord: "0202", Strength: 3, MaxStrength: 3, Runways: 1}
	state.Airfields[home.ID] = home
	probe := &AirUnit{AircraftState: AircraftState{ID: "ground-path", Faction: "A", Coord: carrierPlane.Coord}}
	encounter = nextFlightCoord(state, probe, home.Coord)
	for _, unit := range state.Units {
		if FleetKey(unit) == FleetKey(state.Units["b2-bb-01"]) {
			unit.Coord = encounter
		}
	}
	aircraft := &AirfieldAirUnit{AircraftState: AircraftState{ID: "ground-return-strike", Faction: "A", Model: "SBD", Kind: "dive_bomber",
		Status: "attack", Strength: 2, AntiShip: 4, AntiGround: 2, TaskID: "ground-return-strike", TaskKind: "attack",
		Coord: carrierPlane.Coord, OriginCoord: home.Coord, Returning: true, OpportunityAttack: true,
		Loadout: LoadoutBomb, RemainingRange: 20, MaxRange: 20}, AirfieldID: home.ID,
	}
	state.GroundAir = map[string]*AirfieldAirUnit{aircraft.ID: aircraft}
	events := advanceGroundAirReturn(&state, aircraft)
	if len(events) == 0 || len(state.AirCombats) != 1 {
		t.Fatalf("岸基编队返航经过敌舰时应发动机会攻击：events=%+v reports=%d", events, len(state.AirCombats))
	}
	if aircraft.Coord != encounter || !aircraft.Returning || aircraft.OpportunityAttack {
		t.Fatalf("岸基机会攻击后的状态错误：%+v", aircraft)
	}
	if len(state.Aircraft) != 0 {
		t.Fatalf("空袭结束后不能残留岸基投影：%+v", state.Aircraft)
	}
	advanceGroundAirReturn(&state, aircraft)
	if len(state.AirCombats) != 1 {
		t.Fatal("岸基编队不能重复发动机会攻击")
	}
}
