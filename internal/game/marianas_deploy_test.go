package game

import "testing"

// 马里亚纳日军的两个通用部署区位于 1023 和 4221 周围 6 hex，
// 每支舰队都可随机出生在任一区域。出生点必须是舰队能进去的水域：
// 不能是岛屿/暗礁，航母编队也不能落在浅滩。
func TestMarianasJapaneseSpawnInZones(t *testing.T) {
	scenario, gameMap, catalog, err := LoadScenario("../../content", "_marianas")
	if err != nil {
		t.Fatalf("加载剧本失败：%v", err)
	}
	for _, seed := range []uint64{1, 42, 777, 20261127} {
		checkJapaneseSpawns(t, scenario, gameMap, catalog, seed)
	}
}

func checkJapaneseSpawns(t *testing.T, scenario ScenarioDefinition, gameMap MapDefinition, catalog UnitCatalog, seed uint64) {
	t.Helper()
	state, err := NewState(scenario, gameMap, catalog, seed)
	if err != nil {
		t.Fatalf("建局失败：%v", err)
	}
	fleets := []string{"TG1", "TG2", "TG3", "TG4", "TG5"}
	carriers := map[string]bool{"TG1": true, "TG2": true, "TG3": true, "TG4": true}
	byFleet := map[string][]*Unit{}
	for _, unit := range state.Units {
		byFleet[unit.FleetID] = append(byFleet[unit.FleetID], unit)
	}
	occupied := map[string]string{}
	for _, fleet := range fleets {
		units := byFleet[fleet]
		if len(units) == 0 {
			t.Fatalf("找不到舰队 %s", fleet)
		}
		coord := units[0].Coord
		if Distance(coord, "1023") > 6 && Distance(coord, "4221") > 6 {
			t.Fatalf("%s 出生在 %s，不在两个通用部署区内", fleet, coord)
		}
		for _, unit := range units {
			if unit.Coord != coord {
				t.Fatalf("%s 的成员没有挤在同一格：%s vs %s", fleet, unit.Coord, coord)
			}
		}
		switch terrainAt(gameMap, coord) {
		case TerrainIsland, TerrainReef:
			t.Fatalf("%s 出生在不能进入的 %s（%s）", fleet, coord, terrainAt(gameMap, coord))
		}
		if carriers[fleet] && terrainAt(gameMap, coord) == TerrainShoal {
			t.Fatalf("%s 是航母编队，不能出生在浅滩 %s", fleet, coord)
		}
		if other, ok := occupied[coord]; ok {
			t.Fatalf("%s 和 %s 挤在同一个出生格 %s", fleet, other, coord)
		}
		occupied[coord] = fleet
	}
}
