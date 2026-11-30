package game

import (
	"reflect"
	"testing"
)

func symmetricMirrorCoord(t *testing.T, coord string) string {
	t.Helper()
	row, col, err := ParseCoord(coord)
	if err != nil {
		t.Fatalf("无效坐标 %s：%v", coord, err)
	}
	return Coord(61-row, 61-col)
}

func TestSymmetricScenarioLayout(t *testing.T) {
	scenario, gameMap, catalog, err := LoadScenario("../../content", "_symmetric")
	if err != nil {
		t.Fatalf("加载剧本失败：%v", err)
	}
	if gameMap.Rows != 60 || gameMap.Cols != 60 {
		t.Fatalf("地图尺寸为 %d×%d，期望 60×60", gameMap.Rows, gameMap.Cols)
	}
	cells := map[string]MapCell{}
	for _, cell := range gameMap.Cells {
		cells[cell.Coord] = cell
	}
	if len(cells) != 54 {
		t.Fatalf("特殊地形格数量为 %d，期望 54", len(cells))
	}
	terrainCounts := map[string]int{}
	for coord, cell := range cells {
		terrainCounts[cell.Terrain]++
		mirror, ok := cells[symmetricMirrorCoord(t, coord)]
		if !ok || mirror.Terrain != cell.Terrain {
			t.Errorf("地形格 %s 没有同类型的中心对称格", coord)
		}
	}
	if terrainCounts["island"] != 6 || terrainCounts["reef"] != 24 || terrainCounts["shoal"] != 24 {
		t.Errorf("地形数量应为 6 岛屿＋24 暗礁＋24 浅滩，实际 %v", terrainCounts)
	}
	for _, zone := range scenario.DeployZones {
		found := false
		for _, other := range scenario.DeployZones {
			if other.Faction != zone.Faction && other.Anchor == symmetricMirrorCoord(t, zone.Anchor) && other.Radius == zone.Radius {
				found = true
			}
		}
		if !found {
			t.Errorf("%s 部署区缺少中心对称区域", zone.Faction)
		}
	}

	state, err := NewState(scenario, gameMap, catalog, 42)
	if err != nil {
		t.Fatalf("建局失败：%v", err)
	}
	if state.WeatherTurns != 6 || len(state.Map.Clouds) != 60*60 {
		t.Fatalf("对称剧本应启用初始云层：weather_turns=%d，云层长度=%d", state.WeatherTurns, len(state.Map.Clouds))
	}
	cloudCounts := [4]int{}
	for index := range len(state.Map.Clouds) {
		layers := int(state.Map.Clouds[index])
		if layers < 0 || layers >= len(cloudCounts) {
			t.Fatalf("开局云层数应为 0–3，实际 %d", layers)
		}
		cloudCounts[layers]++
	}
	if cloudCounts[1] == 0 || cloudCounts[2] == 0 || cloudCounts[3] == 0 {
		t.Fatalf("开局应包含多云、降雨和风暴，实际各档数量 %v", cloudCounts)
	}
	for fleet, anchors := range map[string][]string{
		"BLUE1": {"4349", "5216"},
		"BLUE2": {"4349", "5216"},
		"RED1":  {"1812", "0945"},
		"RED2":  {"1812", "0945"},
	} {
		unit := state.Units[firstUnitOfFleet(state, fleet)]
		moves := DeployMoves(state, unit)
		initialFound := false
		for _, coord := range moves {
			if coord == unit.Coord {
				initialFound = true
				break
			}
		}
		if !initialFound {
			t.Errorf("舰队 %s 随机出生在通用部署区之外：%s", fleet, unit.Coord)
		}
		for _, anchor := range anchors {
			found := false
			for _, coord := range moves {
				if coord == anchor {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("舰队 %s 的部署落点缺少 %s", fleet, anchor)
			}
		}
	}
	airfieldPairs := [][2]string{
		{"af-a-blue", "af-b-red"},
		{"af-a-blue-3644", "af-b-red-2517"},
		{"af-a-blue-4532", "af-b-red-1629"},
		{"af-a-pby-3131", "af-b-h6k-3030"},
		{"af-a-pby-4120", "af-b-h6k-2041"},
		{"af-a-pby-5060", "af-b-h6k-1101"},
	}
	if len(state.Airfields) != len(airfieldPairs)*2 {
		t.Fatalf("机场数量为 %d，期望 %d", len(state.Airfields), len(airfieldPairs)*2)
	}
	for _, pair := range airfieldPairs {
		blue := state.Airfields[pair[0]]
		red := state.Airfields[pair[1]]
		if blue == nil || red == nil || blue.Coord != symmetricMirrorCoord(t, red.Coord) {
			t.Fatalf("机场位置不对称：%+v / %+v", blue, red)
		}
		if blue.Faction != "A" || red.Faction != "B" {
			t.Errorf("机场阵营错误：%+v / %+v", blue, red)
		}
		if blue.Type != red.Type || blue.Runways != red.Runways || blue.Radar != red.Radar || blue.HeavyAA != red.HeavyAA || blue.LightAA != red.LightAA || blue.Coastal != red.Coastal || blue.HangarCapacity != red.HangarCapacity {
			t.Errorf("机场基础属性不对称：%+v / %+v", blue, red)
		}
	}
	carriers := map[string]struct {
		name                    string
		skill                   string
		fighters, dive, torpedo int
	}{
		"sym-a-cv-01": {name: "企业", skill: "veteran", fighters: 8, dive: 10, torpedo: 6},
		"sym-a-cv-02": {name: "大黄蜂", skill: "regular", fighters: 8, dive: 10, torpedo: 6},
		"sym-a-cv-03": {name: "约克城", skill: "veteran", fighters: 8, dive: 10, torpedo: 6},
		"sym-a-cv-04": {name: "萨拉托加", skill: "regular", fighters: 7, dive: 9, torpedo: 6},
		"sym-b-cv-01": {name: "赤城", skill: "ace", fighters: 6, dive: 7, torpedo: 4},
		"sym-b-cv-02": {name: "加贺", skill: "ace", fighters: 6, dive: 7, torpedo: 5},
		"sym-b-cv-03": {name: "飞龙", skill: "veteran", fighters: 5, dive: 7, torpedo: 4},
		"sym-b-cv-04": {name: "苍龙", skill: "veteran", fighters: 5, dive: 7, torpedo: 4},
	}
	for id, expected := range carriers {
		carrier := state.Units[id]
		if carrier == nil || carrier.Name != expected.name {
			t.Errorf("航母 %s 应为 %s", id, expected.name)
			continue
		}
		want := expected.fighters + expected.dive + expected.torpedo
		if carrier.Card.Aircraft != carrier.Card.HangarCapacity || carrier.Card.Aircraft != want {
			t.Errorf("%s 的舰载机数／机库容量为 %d／%d，期望满编 %d", expected.name, carrier.Card.Aircraft, carrier.Card.HangarCapacity, want)
		}
	}
	if state.Year != 1943 {
		t.Fatalf("剧本年份为 %d，期望 1943", state.Year)
	}
	if len(state.Aircraft) != 177 {
		t.Fatalf("航母舰载机与重巡水侦总数为 %d，期望 177", len(state.Aircraft))
	}
	airGroups := map[string]map[string]int{}
	for _, aircraft := range state.Aircraft {
		expectedSkill := "regular"
		if carrier, ok := carriers[aircraft.CarrierID]; ok {
			expectedSkill = carrier.skill
		}
		if aircraft.Skill != expectedSkill {
			t.Errorf("%s 的飞行员熟练度为 %q，期望 %s", aircraft.ID, aircraft.Skill, expectedSkill)
		}
		if airGroups[aircraft.CarrierID] == nil {
			airGroups[aircraft.CarrierID] = map[string]int{}
		}
		airGroups[aircraft.CarrierID][aircraft.Kind]++
	}
	for id, expected := range carriers {
		group := airGroups[id]
		if group["fighter"] != expected.fighters || group["dive_bomber"] != expected.dive || group["torpedo_bomber"] != expected.torpedo {
			t.Errorf("%s 的机队为 %d战斗机＋%d俯冲轰炸机＋%d鱼雷机，期望 %d＋%d＋%d", expected.name, group["fighter"], group["dive_bomber"], group["torpedo_bomber"], expected.fighters, expected.dive, expected.torpedo)
		}
	}
	expectedGround := map[string]map[string]int{
		"af-a-blue":      {"p40": 4, "b25": 2, "b26": 2},
		"af-a-blue-3644": {"p40": 4, "b25": 2, "b26": 2},
		"af-a-blue-4532": {"p40": 4, "b25": 2, "b26": 2},
		"af-b-red":       {"fighter": 4, "g4m": 8},
		"af-b-red-2517":  {"fighter": 4, "g4m": 8},
		"af-b-red-1629":  {"fighter": 4, "g4m": 8},
		"af-a-pby-3131":  {"pby": 3},
		"af-a-pby-4120":  {"pby": 3},
		"af-a-pby-5060":  {"pby": 3},
		"af-b-h6k-3030":  {"h6k": 3},
		"af-b-h6k-2041":  {"h6k": 3},
		"af-b-h6k-1101":  {"h6k": 3},
	}
	actualGround := map[string]map[string]int{}
	for _, aircraft := range state.GroundAir {
		if aircraft.Skill != "regular" {
			t.Errorf("机场算子 %s 的飞行员熟练度为 %q，期望 regular", aircraft.ID, aircraft.Skill)
		}
		if actualGround[aircraft.AirfieldID] == nil {
			actualGround[aircraft.AirfieldID] = map[string]int{}
		}
		actualGround[aircraft.AirfieldID][aircraft.DefinitionID]++
	}
	if !reflect.DeepEqual(actualGround, expectedGround) {
		t.Errorf("机场驻机编成错误：实际 %v，期望 %v", actualGround, expectedGround)
	}
	if len(state.GroundAir) != 78 {
		t.Fatalf("机场驻机总数为 %d，期望 78", len(state.GroundAir))
	}

	for _, fleetID := range []string{"BLUE1", "BLUE2", "RED1", "RED2"} {
		counts := map[string]int{}
		for _, unit := range state.Units {
			if unit.FleetID == fleetID {
				counts[unit.Type]++
			}
		}
		if counts["CV"] != 2 || counts["CA"] != 4 || counts["DD"] != 6 {
			t.Errorf("%s 编成应为 2 CV＋4 CA＋6 DD，实际 %v", fleetID, counts)
		}
	}
	for _, unit := range state.Units {
		switch unit.Type {
		case "CA":
			wantHeavyAA, wantLightAA := 2.0, 4.0
			if unit.Faction == "A" {
				wantHeavyAA, wantLightAA = 4, 12
			}
			if unit.Strength != 4 || unit.Card.DamageControl != 2 || unit.Card.HeavyAA != wantHeavyAA || unit.Card.LightAA != wantLightAA {
				t.Errorf("%s 的重巡属性不正确：防空 %.1f/%.1f，期望 %.1f/%.1f", unit.Name, unit.Card.HeavyAA, unit.Card.LightAA, wantHeavyAA, wantLightAA)
			}
			expectedModel := "OS2U 翠鸟"
			if unit.Faction == "B" {
				expectedModel = "E13A 零式水侦"
			}
			seaplanes := 0
			for _, aircraft := range state.Aircraft {
				if aircraft.CarrierID == unit.ID {
					seaplanes++
					if aircraft.Model != expectedModel || aircraft.Kind != "recon" || !aircraft.Seaplane {
						t.Errorf("%s 的水侦配置不正确：%+v", unit.Name, aircraft)
					}
				}
			}
			if seaplanes != 1 || unit.Card.Aircraft != 1 {
				t.Errorf("%s 应携带 1 架水侦，实际算子 %d、卡面 %d", unit.Name, seaplanes, unit.Card.Aircraft)
			}
		case "CV":
			if unit.Faction == "A" && (unit.Card.HeavyAA != 11 || unit.Card.LightAA != 24) {
				t.Errorf("%s 的美军航母防空为 %.1f/%.1f，期望 11/24", unit.Name, unit.Card.HeavyAA, unit.Card.LightAA)
			}
		case "DD":
			if unit.Card.HeavyAA != 2 || unit.Card.LightAA != 4 {
				t.Errorf("%s 的驱逐舰防空为 %.1f/%.1f，期望 2/4", unit.Name, unit.Card.HeavyAA, unit.Card.LightAA)
			}
		}
	}
}

func TestSymmetricShipSpeeds(t *testing.T) {
	scenario, gameMap, catalog, err := LoadScenario("../../content", "_symmetric")
	if err != nil {
		t.Fatalf("加载剧本失败：%v", err)
	}
	state, err := NewState(scenario, gameMap, catalog, 42)
	if err != nil {
		t.Fatalf("建局失败：%v", err)
	}

	escortCycle := []int{2, 2, 3}
	seenEscorts := map[string]bool{}
	for _, definition := range catalog.Units {
		switch definition.Type {
		case "CA", "CL", "DD":
			key := definition.Faction + "/" + definition.Type
			seenEscorts[key] = true
			if definition.Card.SpeedClass != "normal" || !reflect.DeepEqual(definition.Card.MoveCycle, escortCycle) {
				t.Errorf("%s %s 应为 32 节普通速度档，实际速度档 %s、周期 %v", definition.Faction, definition.Type, definition.Card.SpeedClass, definition.Card.MoveCycle)
			}
		}
	}
	for _, faction := range []string{"A", "B"} {
		for _, shipType := range []string{"CA", "CL", "DD"} {
			if !seenEscorts[faction+"/"+shipType] {
				t.Errorf("缺少 %s %s 的舰船定义", faction, shipType)
			}
		}
	}

	carrierCycles := map[string][]int{
		"sym-a-cv-01": {2, 2, 2, 3, 2, 2, 3},
		"sym-a-cv-02": {2, 2, 2, 3, 2, 2, 3},
		"sym-a-cv-03": {2, 2, 2, 3, 2, 2, 3},
		"sym-a-cv-04": {2, 2, 2, 3},
		"sym-b-cv-01": {2, 2, 3, 2, 3},
		"sym-b-cv-02": {2, 3, 3},
		"sym-b-cv-03": {2, 2, 2, 2, 3},
		"sym-b-cv-04": {2, 2, 2, 2, 2, 3},
	}
	for id, want := range carrierCycles {
		carrier := state.Units[id]
		if carrier == nil {
			t.Errorf("缺少航母 %s", id)
			continue
		}
		if carrier.Card.SpeedClass != "normal" || !reflect.DeepEqual(carrier.Card.MoveCycle, want) {
			t.Errorf("%s 的现实航速配置错误：速度档 %s、周期 %v，期望 normal、%v", carrier.Name, carrier.Card.SpeedClass, carrier.Card.MoveCycle, want)
		}
	}
}

func TestSymmetricShipRadars(t *testing.T) {
	_, _, catalog, err := LoadScenario("../../content", "_symmetric")
	if err != nil {
		t.Fatalf("加载剧本失败：%v", err)
	}
	for _, definition := range catalog.Units {
		switch definition.Faction {
		case "A":
			if definition.Card.FireControlRadar != nil && *definition.Card.FireControlRadar {
				t.Errorf("美军 %s 不应配置火控雷达", definition.Name)
			}
		case "B":
			if definition.Card.SurfaceRadar || definition.Card.AirRadar {
				t.Errorf("日军 %s 不应配置水面搜索雷达或对空雷达：surface=%t air=%t", definition.Name, definition.Card.SurfaceRadar, definition.Card.AirRadar)
			}
		}
	}
}
