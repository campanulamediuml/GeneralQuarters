package game

import "testing"

func strikeReconState() State {
	return State{
		Map: MapDefinition{Rows: 8, Cols: 8}, RNGState: 42,
		Doctrines: map[string]string{"A": "us", "B": "japan"},
		Units:     map[string]*Unit{}, Aircraft: map[string]*AirUnit{}, GroundAir: map[string]*AirfieldAirUnit{},
	}
}

func addStrikeReconTarget(state *State, coord, faction string) {
	members := make([]Unit, 0, 20)
	for index := 0; index < 20; index++ {
		id := Coord(index/8+1, index%8+1) + "-target"
		state.Units[id] = &Unit{ID: id, Faction: faction, FleetID: "enemy", Type: "CA", Coord: coord, Strength: 4, MaxStrength: 4}
		members = append(members, *state.Units[id])
	}
}

func TestStrikeBomberSearchesCurrentAndThreeForwardHexes(t *testing.T) {
	tests := []struct {
		coord string
		found bool
	}{
		{coord: "0404", found: true},
		{coord: "0405", found: true},
		{coord: "0504", found: true},
		{coord: "0304", found: true},
		{coord: "0505", found: false},
	}
	for _, test := range tests {
		t.Run(test.coord, func(t *testing.T) {
			state := strikeReconState()
			addStrikeReconTarget(&state, test.coord, "A")
			aircraft := &AirUnit{AircraftState: AircraftState{ID: "bomber", Faction: "B", Model: "D3A", Kind: "dive_bomber", Status: "attack", Coord: "0404", OriginCoord: "0404", TargetCoord: "0404", Heading: "E"}}
			state.Aircraft[aircraft.ID] = aircraft

			searchStrikeAircraft(&state, aircraft)
			contact := state.Contacts["B"]["enemy"]
			if (contact != nil) != test.found {
				t.Fatalf("目标 %s 的发现结果错误：%+v", test.coord, contact)
			}
			if aircraft.TrackingFleetID != "" {
				t.Fatalf("攻击机不应持续跟踪：%s", aircraft.TrackingFleetID)
			}
		})
	}
}

func TestStrikeFighterDoesNotSearch(t *testing.T) {
	state := strikeReconState()
	addStrikeReconTarget(&state, "0404", "A")
	fighter := &AirUnit{AircraftState: AircraftState{ID: "fighter", Faction: "B", Kind: "fighter", Status: "attack", Coord: "0404", OriginCoord: "0404", Heading: "E"}}
	if events := searchStrikeAircraft(&state, fighter); len(events) != 0 {
		t.Fatalf("护航战斗机不应触发轰炸机搜索：%+v", events)
	}
	if state.Contacts["B"]["enemy"] != nil {
		t.Fatal("护航战斗机不应发现舰队")
	}
}

func TestEveryCarrierBomberSearchesWhenReturning(t *testing.T) {
	for _, returning := range []bool{false, true} {
		state := strikeReconState()
		addStrikeReconTarget(&state, "0404", "A")
		state.Units["cv"] = &Unit{ID: "cv", Faction: "B", FleetID: "home", Type: "CV", Coord: "0101", Strength: 4, MaxStrength: 4}
		for _, aircraft := range []*AirUnit{
			{AircraftState: AircraftState{ID: "bomber-1", Faction: "B", Model: "D3A 1", Kind: "dive_bomber"}},
			{AircraftState: AircraftState{ID: "bomber-2", Faction: "B", Model: "D3A 2", Kind: "dive_bomber"}},
			{AircraftState: AircraftState{ID: "escort", Faction: "B", Model: "A6M", Kind: "fighter"}},
		} {
			aircraft.CarrierID = "cv"
			aircraft.Status = "attack"
			aircraft.TaskID = "strike"
			aircraft.TaskKind = "attack"
			aircraft.Coord = "0404"
			aircraft.OriginCoord = "0404"
			aircraft.Heading = "E"
			aircraft.Returning = returning
			aircraft.MaxRange = 100
			aircraft.SetRange(100)
			state.Aircraft[aircraft.ID] = aircraft
		}

		events := AdvanceAviation(&state)
		searches := 0
		for _, event := range events {
			if event.Type == "attack_recon_searched" {
				searches++
			}
		}
		if searches != 2 {
			t.Fatalf("returning=%t 时应由两架轰炸机分别搜索，实际 %d 次", returning, searches)
		}
		if contact := state.Contacts["B"]["enemy"]; contact == nil || contact.Level != 1 {
			t.Fatalf("多机同回合发现仍应只提升一级：%+v", contact)
		}
		for _, aircraft := range state.Aircraft {
			if aircraft.TrackingFleetID != "" {
				t.Fatalf("%s 不应持续跟踪", aircraft.ID)
			}
		}
	}
}

func TestEveryGroundBomberSearches(t *testing.T) {
	state := strikeReconState()
	addStrikeReconTarget(&state, "0404", "B")
	for _, id := range []string{"ground-1", "ground-2"} {
		state.GroundAir[id] = &AirfieldAirUnit{AircraftState: AircraftState{ID: id, Faction: "A", Model: "B-25", Kind: "level_bomber", Status: "attack", TaskID: "ground-strike", TaskKind: "attack",
			Coord: "0404", OriginCoord: "0404", Heading: "E", MaxRange: 100, RemainingRange: 100},
		}
	}
	events := AdvanceGroundAir(&state)
	searches := 0
	for _, event := range events {
		if event.Type == "attack_recon_searched" {
			searches++
		}
	}
	if searches != 2 {
		t.Fatalf("两架岸基轰炸机应分别搜索，实际 %d 次", searches)
	}
	if contact := state.Contacts["A"]["enemy"]; contact == nil || contact.Level != 1 {
		t.Fatalf("岸基攻击机搜索未生成情报：%+v", contact)
	}
}
