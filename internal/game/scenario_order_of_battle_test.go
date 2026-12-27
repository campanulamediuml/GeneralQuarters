package game

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestScenarioOrderOfBattleMatchesEveryPlayableScenario(t *testing.T) {
	for _, id := range []string{"_coral_real", "_midway", "_santa_cruz", "_marianas_historical", "_marianas", "_symmetric"} {
		t.Run(id, func(t *testing.T) {
			scenario, gameMap, catalog, err := LoadScenario("../../content", id)
			if err != nil {
				t.Fatal(err)
			}
			order, err := BuildScenarioOrderOfBattle(scenario, catalog)
			if err != nil {
				t.Fatal(err)
			}
			state, err := NewState(scenario, gameMap, catalog, 1)
			if err != nil {
				t.Fatal(err)
			}
			for _, faction := range []string{"A", "B"} {
				ships, planes := 0, 0
				for _, unit := range state.Units {
					if unit.Faction == faction {
						ships++
					}
				}
				for _, unit := range state.ReserveUnits {
					if unit.Faction == faction {
						ships++
					}
				}
				for _, aircraft := range state.Aircraft {
					if aircraft.Faction == faction {
						planes++
					}
				}
				for _, aircraft := range state.ReserveAircraft {
					if aircraft.Faction == faction {
						planes++
					}
				}
				for _, aircraft := range state.GroundAir {
					if aircraft.Faction == faction {
						planes++
					}
				}
				composition := order[faction]
				if composition == nil || composition.ShipCount != ships || composition.AircraftCount != planes {
					t.Fatalf("%s 编成数量不匹配：%+v，实际舰船%d飞机%d", faction, composition, ships, planes)
				}
			}
			encoded, err := json.Marshal(order)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(encoded), "coord") {
				t.Fatal("公开编成不应携带部署坐标")
			}
		})
	}
}

func TestSymmetricOrderOfBattleIncludesCarrierAirGroupsAndSkills(t *testing.T) {
	scenario, _, catalog, err := LoadScenario("../../content", "_symmetric")
	if err != nil {
		t.Fatal(err)
	}
	order, err := BuildScenarioOrderOfBattle(scenario, catalog)
	if err != nil {
		t.Fatal(err)
	}
	var fleet *ScenarioFleetComposition
	for index := range order["B"].Fleets {
		if order["B"].Fleets[index].ID == "B-CV1" {
			fleet = &order["B"].Fleets[index]
		}
	}
	if fleet == nil || fleet.Name != "机动部队（甲）" || fleet.ShipTypes["CV"] != 4 || fleet.ShipTypes["CVL"] != 2 || fleet.ShipTypes["BC"] != 2 || fleet.ShipTypes["DD"] != 6 {
		t.Fatalf("机动部队（甲）编成不正确：%+v", fleet)
	}
	var shokaku *ScenarioShipComposition
	for index := range fleet.Ships {
		if fleet.Ships[index].Name == "翔鹤" {
			shokaku = &fleet.Ships[index]
		}
	}
	if shokaku == nil || shokaku.AircraftCount != 18 {
		t.Fatalf("翔鹤舰载机数量不正确：%+v", shokaku)
	}
	groups := map[string]ScenarioAircraftGroup{}
	for _, group := range shokaku.Aircraft {
		groups[group.DefinitionID] = group
	}
	if groups["a6m5"].Count != 3 || groups["a6m5"].Skill != PilotVeteran || groups["d4y"].Count != 6 || groups["b6n"].Count != 6 {
		t.Fatalf("翔鹤航空队分组或熟练度不正确：%+v", shokaku.Aircraft)
	}
}
