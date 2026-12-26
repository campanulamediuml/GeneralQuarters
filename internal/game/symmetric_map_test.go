package game

import (
	"reflect"
	"strings"
	"testing"
)

func symmetricMirrorCoord(t *testing.T, coord string) string {
	t.Helper()
	row, col, err := ParseCoord(coord)
	if err != nil {
		t.Fatalf("无效坐标 %s：%v", coord, err)
	}
	return Coord(41-row, 41-col)
}

// 对称海域 40×40：日军左上、美军右下，地形 / 部署区 / 水机基地 / 中央投送点全部中心对称。
func TestSymmetricScenarioLayout(t *testing.T) {
	scenario, gameMap, catalog, err := LoadScenario("../../content", "_symmetric")
	if err != nil {
		t.Fatalf("加载剧本失败：%v", err)
	}
	if gameMap.Rows != 40 || gameMap.Cols != 40 {
		t.Fatalf("地图尺寸为 %d×%d，期望 40×40", gameMap.Rows, gameMap.Cols)
	}
	cells := map[string]MapCell{}
	for _, cell := range gameMap.Cells {
		cells[cell.Coord] = cell
	}
	// 6 岛屿 + 16 浅滩；16 个暗礁已经改成 reef_edges 里的红线，不再占格子。
	if len(cells) != 22 {
		t.Fatalf("特殊地形格数量为 %d，期望 22", len(cells))
	}
	terrainCounts := map[string]int{}
	for coord, cell := range cells {
		terrainCounts[cell.Terrain]++
		mirror, ok := cells[symmetricMirrorCoord(t, coord)]
		if !ok || mirror.Terrain != cell.Terrain {
			t.Errorf("地形格 %s 没有同类型的中心对称格", coord)
		}
	}
	if terrainCounts["island"] != 6 || terrainCounts["reef"] != 0 || terrainCounts["shoal"] != 16 {
		t.Errorf("地形数量应为 6 岛屿＋16 浅滩（暗礁不是格子），实际 %v", terrainCounts)
	}
	// 16 处暗礁各是以原暗礁格为中心、沿北边界画的三格锯齿线（6 条边），仍然中心对称。
	edges := map[string]bool{}
	for _, edge := range gameMap.ReefEdges {
		edges[edge] = true
	}
	if len(edges) != 96 {
		t.Errorf("暗礁边应有 96 条，实际 %d", len(edges))
	}
	// 暗礁是线不是圈：没有任何格子被围死。
	for row := 1; row <= gameMap.Rows; row++ {
		for col := 1; col <= gameMap.Cols; col++ {
			if gameMap.ReefEnclosed(Coord(row, col)) {
				t.Errorf("%s 不该被暗礁围死，暗礁线不该锁住整格", Coord(row, col))
			}
		}
	}
	// 每条暗礁边都有中心对称的那条。
	for edge := range edges {
		parts := strings.Split(edge, "-")
		if len(parts) != 2 {
			t.Fatalf("暗礁边格式错误：%s", edge)
		}
		mirror := normalizedReefEdge(mustParseHex(t, symmetricMirrorCoord(t, parts[0])), mustParseHex(t, symmetricMirrorCoord(t, parts[1]))).String()
		if !edges[mirror] {
			t.Errorf("暗礁边 %s 没有中心对称的 %s", edge, mirror)
		}
	}
	if len(scenario.DeployZones) != 2 {
		t.Fatalf("部署区应为每方一个，实际 %+v", scenario.DeployZones)
	}
	zones := map[string]DeployZone{}
	for _, zone := range scenario.DeployZones {
		zones[zone.Faction] = zone
	}
	if zones["A"].Anchor != symmetricMirrorCoord(t, zones["B"].Anchor) || zones["A"].Radius != zones["B"].Radius {
		t.Errorf("部署区应中心对称：A %+v / B %+v", zones["A"], zones["B"])
	}
	if zones["B"].Anchor != "1111" || zones["A"].Anchor != "3030" {
		t.Errorf("日军应在左上 1111、美军在右下 3030，实际 B %s / A %s", zones["B"].Anchor, zones["A"].Anchor)
	}
	for _, base := range scenario.Airfields {
		if dist := Distance(base.Coord, zones[base.Faction].Anchor); dist <= zones[base.Faction].Radius {
			t.Errorf("水机基地 %s（%s）落在己方部署区内", base.ID, base.Coord)
		}
	}

	state, err := NewState(scenario, gameMap, catalog, 42)
	if err != nil {
		t.Fatalf("建局失败：%v", err)
	}
	if state.WeatherTurns != 6 || len(state.Map.Clouds) != 40*40 {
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
	if state.Year != 1943 || state.MaxTurns != 361 || state.FleetMaxShips != 45 {
		t.Fatalf("剧本应为 1943 年、361 回合，实际 %d / %d", state.Year, state.MaxTurns)
	}

	// 航母编队从部署区随机出生；运输船队固定出生在剧本写死的坐标（角落 / 接近中场），不参与部署区检查。
	fleets := map[string]struct {
		faction string
		name    string
		cv, cvl int
		bb, ca  int
		cl, dd  int
		trs     int
		coord   string
	}{
		"B-CV1":   {faction: "B", name: "机动部队（甲）", cv: 6, bb: 2, ca: 4, dd: 6},
		"B-CV2":   {faction: "B", name: "机动部队（乙）", cv: 6, bb: 2, ca: 4, dd: 6},
		"B-SF":    {faction: "B", name: "水面炮击舰队", bb: 4, ca: 4, dd: 6},
		"B-TORP":  {faction: "B", name: "第一水雷战队", ca: 4, dd: 4},
		"B-TORP2": {faction: "B", name: "第二水雷战队", ca: 4, dd: 4},
		"B-TORP3": {faction: "B", name: "水雷战队丙", cl: 2, dd: 4},
		"A-CV1":   {faction: "A", name: "TG1", cv: 3, bb: 2, ca: 3, cl: 6, dd: 10},
		"A-CV2":   {faction: "A", name: "TG2", cv: 3, bb: 2, ca: 3, cl: 6, dd: 10},
		"B-TR1":   {faction: "B", name: "外海运输船队", dd: 6, trs: 6, coord: "0101"},
		"B-TR2":   {faction: "B", name: "前卫运输船队", dd: 6, trs: 6, coord: "1616"},
		"A-TR1":   {faction: "A", name: "外海运输船队", dd: 6, trs: 6, coord: "4040"},
		"A-TR2":   {faction: "A", name: "前卫运输船队", dd: 6, trs: 6, coord: "2525"},
	}
	fleetCoord := map[string]string{}
	counts := map[string]map[string]int{}
	for _, unit := range state.Units {
		if fleetCoord[unit.FleetID] == "" {
			fleetCoord[unit.FleetID] = unit.Coord
		}
		if fleetCoord[unit.FleetID] != unit.Coord {
			t.Errorf("舰队 %s 的成员不在同一个 hex：%s vs %s", unit.FleetID, fleetCoord[unit.FleetID], unit.Coord)
		}
		if counts[unit.FleetID] == nil {
			counts[unit.FleetID] = map[string]int{}
		}
		counts[unit.FleetID][unit.Type]++
		if unit.Faction != fleets[unit.FleetID].faction {
			t.Errorf("%s 的阵营为 %s，期望 %s", unit.Name, unit.Faction, fleets[unit.FleetID].faction)
		}
	}
	if len(counts) != len(fleets) || len(state.Units) != 168 {
		t.Fatalf("应为日军 6 支战斗编队、美军 2 支战斗编队及双方各 2 支运输船队，共 168 艘舰船，实际 %d 支 %d 艘", len(counts), len(state.Units))
	}
	for fleetID, expected := range fleets {
		got := counts[fleetID]
		if got["CV"] != expected.cv || got["CVL"] != expected.cvl || got["BB"]+got["BC"] != expected.bb || got["CA"] != expected.ca || got["CL"] != expected.cl || got["DD"] != expected.dd || got["TRS"] != expected.trs {
			t.Errorf("%s 编成应为 %d CV＋%d CVL＋%d BB＋%d CA＋%d CL＋%d DD＋%d TRS，实际 %v", expected.name, expected.cv, expected.cvl, expected.bb, expected.ca, expected.cl, expected.dd, expected.trs, got)
		}
		if expected.coord != "" {
			leader := state.Units[firstUnitOfFleet(state, fleetID)]
			if fleetCoord[fleetID] != expected.coord || leader == nil || !leader.DeployFixed {
				t.Errorf("%s 应固定出生在 %s，实际 %s（固定=%v）", expected.name, expected.coord, fleetCoord[fleetID], leader != nil && leader.DeployFixed)
			}
			continue
		}
		zone := zones[expected.faction]
		moves := DeployMoves(state, state.Units[firstUnitOfFleet(state, fleetID)])
		initialFound := false
		for _, coord := range moves {
			if coord == fleetCoord[fleetID] {
				initialFound = true
				break
			}
		}
		if !initialFound {
			t.Errorf("舰队 %s 随机出生在部署区之外：%s", expected.name, fleetCoord[fleetID])
		}
		if Distance(fleetCoord[fleetID], zone.Anchor) > zone.Radius {
			t.Errorf("舰队 %s 的出生点 %s 距部署区锚点 %s 超过半径 %d", expected.name, fleetCoord[fleetID], zone.Anchor, zone.Radius)
		}
	}

	expectedCAs := map[string]struct {
		class   string
		picture string
	}{
		"sym-b-ca-07": {class: "高雄级", picture: "misc/image/ship/library/JAP_CA2_ship.png"},
		"sym-b-ca-08": {class: "妙高级", picture: "misc/image/ship/library/JAP_CA1_ship.png"},
		"sym-b-ca-09": {class: "妙高级", picture: "misc/image/ship/library/JAP_CA1_ship.png"},
		"sym-b-ca-10": {class: "妙高级", picture: "misc/image/ship/library/JAP_CA1_ship.png"},
		"sym-b-ca-11": {class: "妙高级", picture: "misc/image/ship/library/JAP_CA1_ship.png"},
		"sym-b-ca-12": {class: "古鹰级", picture: "misc/image/ship/library/JAP_CA1_ship.png"},
		"sym-b-ca-13": {class: "青叶级", picture: "misc/image/ship/library/JAP_CA1_ship.png"},
		"sym-b-ca-16": {class: "古鹰级", picture: "misc/image/ship/library/JAP_CA1_ship.png"},
		"sym-b-ca-17": {class: "青叶级", picture: "misc/image/ship/library/JAP_CA1_ship.png"},
		"sym-b-ca-14": {class: "利根级", picture: "misc/image/ship/library/JAP_CA10_ship.png"},
		"sym-b-ca-15": {class: "利根级", picture: "misc/image/ship/library/JAP_CA10_ship.png"},
		"sym-b-ca-18": {class: "伊吹级", picture: "misc/image/ship/library/JAP_CA3_ship.png"},
		"sym-b-ca-19": {class: "伊吹级", picture: "misc/image/ship/library/JAP_CA3_ship.png"},
		"sym-b-ca-20": {class: "最上级", picture: "misc/image/ship/library/JAP_CA3_ship.png"},
		"sym-b-ca-21": {class: "最上级", picture: "misc/image/ship/library/JAP_CA3_ship.png"},
		"sym-b-ca-22": {class: "最上级", picture: "misc/image/ship/library/JAP_CA3_ship.png"},
		"sym-b-ca-23": {class: "最上级", picture: "misc/image/ship/library/JAP_CA3_ship.png"},
	}
	checkedCAs := 0
	for _, definition := range catalog.Units {
		expected, ok := expectedCAs[definition.ID]
		if !ok {
			continue
		}
		checkedCAs++
		if definition.Type != "CA" || definition.Card.Class != expected.class || definition.Picture != expected.picture {
			t.Errorf("%s 应为 %s CA 且兵牌为 %s，实际类型=%s 舰级=%s 兵牌=%s", definition.Name, expected.class, expected.picture, definition.Type, definition.Card.Class, definition.Picture)
		}
	}
	if checkedCAs != len(expectedCAs) {
		t.Fatalf("新增重巡定义应有 %d 艘，实际 %d 艘", len(expectedCAs), checkedCAs)
	}

	expectedCLs := map[string]string{
		"sym-b-cl-01": "阿贺野级",
		"sym-b-cl-02": "阿贺野级",
		"sym-a-cl-01": "亚特兰大级",
		"sym-a-cl-02": "克利夫兰级",
		"sym-a-cl-03": "布鲁克林级",
		"sym-a-cl-04": "布鲁克林级",
		"sym-a-cl-05": "布鲁克林级",
		"sym-a-cl-06": "布鲁克林级",
		"sym-a-cl-07": "圣路易斯级",
		"sym-a-cl-08": "布鲁克林级",
		"sym-a-cl-09": "布鲁克林级",
		"sym-a-cl-10": "克利夫兰级",
		"sym-a-cl-11": "克利夫兰级",
		"sym-a-cl-12": "圣路易斯级",
	}
	for id, expectedClass := range expectedCLs {
		definition := state.Units[id]
		if definition == nil || definition.Type != "CL" || definition.Card.Class != expectedClass {
			t.Errorf("%s 应为 %s CL，实际 %+v", id, expectedClass, definition)
			continue
		}
		expectedGuns := 15
		expectedCaliber := 6.0
		if expectedClass == "克利夫兰级" {
			expectedGuns = 12
		} else if expectedClass == "阿贺野级" {
			expectedGuns = 6
		} else if expectedClass == "亚特兰大级" {
			expectedGuns = 16
			expectedCaliber = 5.0
		}
		if definition.Card.MainGunCount != expectedGuns || definition.Card.MainGunCaliber != expectedCaliber {
			t.Errorf("%s 的主炮应为 %d 门 %.1f 寸炮，实际 %d 门 %.1f 寸", definition.Name, expectedGuns, expectedCaliber, definition.Card.MainGunCount, definition.Card.MainGunCaliber)
		}
	}
	for _, definition := range catalog.Units {
		expectedClass, ok := expectedCLs[definition.ID]
		if !ok {
			continue
		}
		expectedPicture := "misc/image/ship/library/USA_CL3_ship.png"
		if expectedClass == "布鲁克林级" || expectedClass == "圣路易斯级" {
			expectedPicture = "misc/image/ship/library/USA_CL2_ship.png"
		} else if expectedClass == "亚特兰大级" {
			expectedPicture = "misc/image/ship/library/USA_CLAA1_ship.png"
		} else if expectedClass == "阿贺野级" {
			expectedPicture = "misc/image/ship/library/JAP_CL2_ship.png"
		}
		if definition.Card.Class != expectedClass || definition.Picture != expectedPicture {
			t.Errorf("%s 的舰级／兵牌应为 %s／%s，实际 %s／%s", definition.Name, expectedClass, expectedPicture, definition.Card.Class, definition.Picture)
		}
	}

	airfieldPairs := [][2]string{
		{"af-a-pby-3636", "af-b-h6k-0505"},
		{"af-a-pby-3727", "af-b-h6k-0414"},
		{"af-a-pby-2737", "af-b-h6k-1404"},
	}
	// 中央两个相邻的投送点：2021 只收日军的货，2120 只收美军的货，互为中心对称。
	depots := state.Airfields
	if depots["af-b-central-depot"] == nil || depots["af-a-central-depot"] == nil {
		t.Fatalf("缺少中央投送点：%v", depots)
	}
	jpDepot, usDepot := depots["af-b-central-depot"], depots["af-a-central-depot"]
	if jpDepot.Coord != "2021" || jpDepot.Faction != "B" || usDepot.Coord != "2120" || usDepot.Faction != "A" {
		t.Fatalf("投送点坐标或阵营错误：%+v / %+v", jpDepot, usDepot)
	}
	if Distance(jpDepot.Coord, usDepot.Coord) != 1 || usDepot.Coord != symmetricMirrorCoord(t, jpDepot.Coord) {
		t.Fatalf("两个投送点应相邻且中心对称：%s / %s", jpDepot.Coord, usDepot.Coord)
	}
	if !isSupplyBase(state, "B", "2021") || !isSupplyBase(state, "A", "2120") || isSupplyBase(state, "A", "2021") || isSupplyBase(state, "B", "2120") {
		t.Fatalf("投送点应只作为己方补给基地：%v", state.SupplyBases)
	}
	// 投送点是设防滩头：各 10 门 8 寸岸炮。
	for _, depot := range []*Airfield{jpDepot, usDepot} {
		if depot.Coastal != 10 || depot.CoastalCaliber != 8 {
			t.Errorf("投送点 %s 应有 10 门 8 寸岸炮，实际 %d 门 %.1f 寸", depot.Coord, depot.Coastal, depot.CoastalCaliber)
		}
	}
	if jpDepot.Runways != usDepot.Runways || jpDepot.Radar != usDepot.Radar || jpDepot.HeavyAA != usDepot.HeavyAA || jpDepot.LightAA != usDepot.LightAA || jpDepot.Coastal != usDepot.Coastal {
		t.Errorf("投送点属性不对称：%+v / %+v", jpDepot, usDepot)
	}
	if len(state.Airfields) != len(airfieldPairs)*2+2 {
		t.Fatalf("机场数量为 %d，期望 %d（三对水机基地＋两个投送点）", len(state.Airfields), len(airfieldPairs)*2+2)
	}
	for _, pair := range airfieldPairs {
		blue := state.Airfields[pair[0]]
		red := state.Airfields[pair[1]]
		if blue == nil || red == nil || blue.Coord != symmetricMirrorCoord(t, red.Coord) {
			t.Fatalf("基地位置不对称：%+v / %+v", blue, red)
		}
		if blue.Faction != "A" || red.Faction != "B" || blue.Type != "seaplane" || red.Type != "seaplane" {
			t.Errorf("基地阵营或类型错误：%+v / %+v", blue, red)
		}
		if blue.Runways != red.Runways || blue.Radar != red.Radar || blue.HeavyAA != red.HeavyAA || blue.LightAA != red.LightAA || blue.Coastal != red.Coastal || blue.HangarCapacity != red.HangarCapacity {
			t.Errorf("基地基础属性不对称：%+v / %+v", blue, red)
		}
	}
	actualGround := map[string]map[string]int{}
	for _, aircraft := range state.GroundAir {
		if aircraft.Skill != "regular" || !aircraft.Seaplane {
			t.Errorf("基地算子 %s 应为普通熟练度的水机：%+v", aircraft.ID, aircraft)
		}
		if actualGround[aircraft.AirfieldID] == nil {
			actualGround[aircraft.AirfieldID] = map[string]int{}
		}
		actualGround[aircraft.AirfieldID][aircraft.DefinitionID]++
	}
	expectedGround := map[string]map[string]int{}
	for _, pair := range airfieldPairs {
		expectedGround[pair[0]] = map[string]int{"pby": 3}
		expectedGround[pair[1]] = map[string]int{"h6k": 3}
	}
	if !reflect.DeepEqual(actualGround, expectedGround) {
		t.Errorf("基地驻机编成错误：实际 %v，期望 %v", actualGround, expectedGround)
	}
	if len(state.GroundAir) != 18 {
		t.Fatalf("基地驻机总数为 %d，期望 18", len(state.GroundAir))
	}
}

// 日军甲部队老兵、乙部队普通；美军约克城级老兵并带 SBD，埃塞克斯级普通并带 SB2C。
func TestSymmetricAirGroups(t *testing.T) {
	scenario, gameMap, catalog, err := LoadScenario("../../content", "_symmetric")
	if err != nil {
		t.Fatalf("加载剧本失败：%v", err)
	}
	state, err := NewState(scenario, gameMap, catalog, 42)
	if err != nil {
		t.Fatalf("建局失败：%v", err)
	}
	type group struct {
		name  string
		skill string
		air   map[string]int
	}
	carriers := map[string]group{
		"sym-b-cv-01": {"翔鹤", "veteran", map[string]int{"a6m2": 3, "a6m5": 3, "d4y": 6, "b6n": 6}},
		"sym-b-cv-02": {"瑞鹤", "veteran", map[string]int{"a6m2": 3, "a6m5": 3, "d4y": 6, "b6n": 6}},
		"sym-b-cv-03": {"天鹤", "veteran", map[string]int{"a6m2": 3, "a6m5": 3, "d4y": 6, "b6n": 6}},
		"sym-b-cv-04": {"海鹤", "veteran", map[string]int{"a6m2": 3, "a6m5": 3, "d4y": 6, "b6n": 6}},
		"sym-b-cv-05": {"大鹤", "regular", map[string]int{"a6m2": 3, "a6m5": 3, "d4y": 6, "b6n": 6}},
		"sym-b-cv-06": {"青鹤", "regular", map[string]int{"a6m2": 3, "a6m5": 3, "d4y": 6, "b6n": 6}},
		"sym-b-cv-07": {"飞鹤", "regular", map[string]int{"a6m2": 3, "a6m5": 3, "d4y": 6, "b6n": 6}},
		"sym-b-cv-08": {"云鹤", "regular", map[string]int{"a6m2": 3, "a6m5": 3, "d4y": 6, "b6n": 6}},
		"sym-b-cv-09": {"云龙", "veteran", map[string]int{"a6m2": 3, "a6m5": 3, "d4y": 5, "b6n": 5}},
		"sym-b-cv-11": {"天城", "veteran", map[string]int{"a6m2": 3, "a6m5": 3, "d4y": 5, "b6n": 5}},
		"sym-b-cv-10": {"葛城", "regular", map[string]int{"a6m2": 3, "a6m5": 3, "d4y": 5, "b6n": 5}},
		"sym-b-cv-12": {"阿苏", "regular", map[string]int{"a6m2": 3, "a6m5": 3, "d4y": 5, "b6n": 5}},
		"sym-a-cv-01": {"约克城", "veteran", map[string]int{"f6f": 11, "sbd5": 9, "tbf": 4}},
		"sym-a-cv-05": {"企业", "veteran", map[string]int{"f6f": 11, "sbd5": 9, "tbf": 4}},
		"sym-a-cv-06": {"大黄蜂", "veteran", map[string]int{"f6f": 11, "sbd5": 9, "tbf": 4}},
		"sym-a-cv-02": {"埃塞克斯", "regular", map[string]int{"f6f": 11, "sb2c": 9, "tbf": 4}},
		"sym-a-cv-03": {"邦克山", "regular", map[string]int{"f6f": 11, "sb2c": 9, "tbf": 4}},
		"sym-a-cv-04": {"无畏", "regular", map[string]int{"f6f": 11, "sb2c": 9, "tbf": 4}},
	}
	airGroups := map[string]map[string]int{}
	scouts := map[string]int{}
	for _, aircraft := range state.Aircraft {
		airGroups[aircraft.CarrierID] = initCount(airGroups[aircraft.CarrierID], aircraft.DefinitionID)
		if expected, ok := carriers[aircraft.CarrierID]; ok {
			if aircraft.Skill != expected.skill {
				t.Errorf("%s 的飞行员熟练度为 %q，期望 %s", aircraft.ID, aircraft.Skill, expected.skill)
			}
			continue
		}
		scouts[aircraft.Faction]++
		if aircraft.Kind != "recon" || !aircraft.Seaplane {
			t.Errorf("%s 应为舰载水侦：%+v", aircraft.ID, aircraft)
		}
		if aircraft.Faction == "B" && aircraft.Model != "E13A 零式水侦" || aircraft.Faction == "A" && aircraft.Model != "OS2U 翠鸟" {
			t.Errorf("舰载水侦机型不符：%s", aircraft.Model)
		}
	}
	if len(state.Aircraft) != 430 {
		t.Fatalf("舰载机与舰载水侦总数为 %d（运输船队不带飞机），期望 430", len(state.Aircraft))
	}
	if scouts["A"] != 22 || scouts["B"] != 56 {
		t.Errorf("舰载水侦应为美军 22、日军 56，实际 %v", scouts)
	}
	names := map[string]int{}
	for _, name := range strings.Fields("翔鹤 瑞鹤 天鹤 海鹤 大鹤 青鹤 飞鹤 云鹤 云龙 天城 葛城 阿苏 金刚 榛名 雾岛 比叡 大和 武藏 长门 陆奥 妙高 那智 足柄 羽黑 高雄 爱宕 摩耶 鸟海 古鹰 青叶 利根 筑摩 加古 衣笠 伊吹 笠置 最上 三隈 铃谷 熊野 能代 矢矧 岸波 冲波 长波 浜波 朝云 矶风 浦风 秋月 初月 若月 凉月 霜月 照月 朝霜 清霜 谷风 浜风 风云 岚 野分 时雨 舞风 春雨 凉风 岛风 白露 满潮 荒潮 朝潮 大潮 阳炎 不知火 早潮 初风 黑潮 亲潮 夏潮 雪风 天津风 时津风 矶波 浦波 崎户丸 大福丸 山浦丸 山月丸 日枝丸 玉津丸 山雾丸 金龙丸 高阳丸 爱国丸 佐仓丸 神州丸 约克城 企业 大黄蜂 埃塞克斯 邦克山 无畏 衣阿华 北卡罗来纳 威斯康星 华盛顿 巴尔的摩 波士顿 堪培拉 印第安纳波利斯 昆西 文森斯 圣胡安 布鲁克林 费城 菲尼克斯 火奴鲁鲁 圣路易斯 克利夫兰 萨凡纳 纳什维尔 休斯敦 迈阿密 海伦娜 贝尔 博伊德 布拉德福德 安东尼 康尼 霍普韦尔 布朗 伯恩斯 沙雷特 希格斯比 瓦兹沃思 史蒂文 尼古拉斯 谢瓦利埃 斯特朗 斯坦贝尔 康纳 霍尔 哈利根 哈拉登 弗莱彻 拉德纳 詹金斯 拉福莱特 查尔斯·奥斯本 康沃斯 奥班农 索夫利 沃勒 泰勒 斯宾塞 塞尔弗里奇 伦纳德伍德 巴尼特 海伍德 迪克曼 费兰 富勒 麦考利 内维尔 多延 比德尔 哈里斯 泽林") {
		names[name]++
	}
	seenNames := map[string]int{}
	for _, unit := range state.Units {
		if names[unit.Name] == 0 {
			t.Errorf("编成里出现了名单之外的舰名：%s", unit.Name)
		}
		seenNames[unit.Name]++
		if seenNames[unit.Name] > 1 {
			t.Errorf("舰名 %s 在对称海域中重复出现", unit.Name)
		}
	}
	for name, want := range names {
		if seenNames[name] != want {
			t.Errorf("舰名 %s 应出现 %d 次，实际 %d 次", name, want, seenNames[name])
		}
	}
	for ship, want := range map[string]struct {
		shipType string
		elev     int
	}{"翔鹤": {"CV", 3}, "天鹤": {"CV", 3}, "云鹤": {"CV", 3}, "云龙": {"CV", 2}, "阿苏": {"CV", 2}, "企业": {"CV", 3}, "无畏": {"CV", 3}, "长门": {"BB", 0}, "衣阿华": {"BB", 0}, "北卡罗来纳": {"BB", 0}, "威斯康星": {"BB", 0}, "华盛顿": {"BB", 0}, "金刚": {"BC", 0}, "比叡": {"BC", 0}, "大和": {"BB", 0}, "高雄": {"CA", 0}, "圣胡安": {"CL", 0}, "贝尔": {"DD", 0}} {
		unit := unitByName(state, ship)
		if unit == nil || unit.Type != want.shipType {
			t.Errorf("缺少 %s 或舰种应为 %s", ship, want.shipType)
			continue
		}
		if want.elev > 0 && (unit.Card.ElevatorCount != want.elev || len(unit.Deck.Elevators) != want.elev) {
			t.Errorf("%s 的升降机应为 %d 部，实际 %d", ship, want.elev, unit.Card.ElevatorCount)
		}
	}
	for id, expected := range carriers {
		carrier := state.Units[id]
		if carrier == nil || carrier.Name != expected.name {
			t.Errorf("航母 %s 应为 %s", id, expected.name)
			continue
		}
		want := 0
		for _, count := range expected.air {
			want += count
		}
		if !reflect.DeepEqual(airGroups[id], expected.air) {
			t.Errorf("%s 的机队为 %v，期望 %v", expected.name, airGroups[id], expected.air)
		}
		if carrier.Card.Aircraft != want || carrier.Card.Aircraft > carrier.Card.HangarCapacity {
			t.Errorf("%s 的舰载机数／机库容量为 %d／%d，期望编制 %d", expected.name, carrier.Card.Aircraft, carrier.Card.HangarCapacity, want)
		}
	}
}

// 对称海域防空按 1943 年 12 月武备标定，专用大口径高平炮每门 1 点、受限炮每门 0.5 点，
// 40mm 每门 0.5 点、25/20mm 每门 0.25 点。逐舰覆盖防止同级舰复制时漏改或混入其他年份配置。
func TestSymmetricAntiAircraft1943(t *testing.T) {
	scenario, gameMap, catalog, err := LoadScenario("../../content", "_symmetric")
	if err != nil {
		t.Fatalf("加载剧本失败：%v", err)
	}
	state, err := NewState(scenario, gameMap, catalog, 42)
	if err != nil {
		t.Fatalf("建局失败：%v", err)
	}
	type aaValues struct {
		heavy float64
		light float64
	}
	classes := map[string]aaValues{
		"B|翔鹤级": {16, 13.5}, "B|云龙级": {5, 6}, "B|金刚级": {8, 6.5}, "B|大和级": {12, 9}, "B|长门级": {8, 5.5},
		"B|朝潮级": {3, 1.5}, "B|阳炎级": {3, 1.5}, "B|夕云级": {3, 1.5}, "B|白露级": {2.5, 1.5},
		"B|秋月级": {8, 1}, "B|阿贺野级": {2, 1.5}, "B|高雄级": {8, 6.5}, "B|妙高级": {8, 6},
		"B|最上级": {8, 5}, "B|利根级": {8, 5}, "B|伊吹级": {8, 3}, "B|古鹰级": {2, 2}, "B|青叶级": {2, 2},
		"A|约克城级": {8, 32.5}, "A|埃塞克斯级": {12, 27.5}, "A|依阿华级": {20, 52.25},
		"A|北卡罗来纳级": {20, 41.5}, "A|巴尔的摩级": {12, 30}, "A|波特兰级": {4, 13},
		"A|亚特兰大级": {16, 9.25}, "A|布鲁克林级": {4, 11}, "A|圣路易斯级": {8, 11},
		"A|克利夫兰级": {12, 11}, "A|弗莱彻级": {5, 4.75},
	}
	ships := map[string]aaValues{
		"摩耶": {2, 4}, "鸟海": {2, 6.5}, "最上": {8, 9.5},
		"衣阿华": {20, 51}, "威斯康星": {20, 52.25}, "北卡罗来纳": {20, 41.5}, "华盛顿": {20, 46},
	}
	checked := 0
	for _, unit := range state.Units {
		if unit.Type == "TRS" {
			continue
		}
		want, ok := ships[unit.Name]
		if !ok {
			want, ok = classes[unit.Faction+"|"+unit.Card.Class]
		}
		if !ok {
			t.Errorf("%s（%s|%s）没有 1943 年防空标定", unit.Name, unit.Faction, unit.Card.Class)
			continue
		}
		if unit.Card.HeavyAA != want.heavy || unit.Card.LightAA != want.light {
			t.Errorf("%s 防空为 %.2f/%.2f，期望 %.2f/%.2f", unit.Name, unit.Card.HeavyAA, unit.Card.LightAA, want.heavy, want.light)
		}
		checked++
	}
	if checked != 144 {
		t.Fatalf("防空标定覆盖 %d 艘作战舰，期望 144", checked)
	}
}

func initCount(counts map[string]int, key string) map[string]int {
	if counts == nil {
		counts = map[string]int{}
	}
	counts[key]++
	return counts
}

func unitByName(state State, name string) *Unit {
	for _, unit := range state.Units {
		if unit.Name == name {
			return unit
		}
	}
	return nil
}

// 对称海域的投送任务：双方运输船队各 6 艘运输船、每艘 10 点货，只能卸在己方的中央投送点；
// 基地现存物资按每点 1 VP 实时计分，敌方运输船停在对方投送点上不卸货。
func TestSymmetricSupplyRun(t *testing.T) {
	scenario, gameMap, catalog, err := LoadScenario("../../content", "_symmetric")
	if err != nil {
		t.Fatalf("加载剧本失败：%v", err)
	}
	state, err := NewState(scenario, gameMap, catalog, 42)
	if err != nil {
		t.Fatalf("建局失败：%v", err)
	}
	for fleetID, depot := range map[string]string{"B-TR1": "2021", "B-TR2": "2021", "A-TR1": "2120", "A-TR2": "2120"} {
		cargo := 0
		for _, unit := range state.Units {
			if unit.FleetID != fleetID {
				continue
			}
			if unit.Type == "TRS" && unit.Card.Cargo != 10 {
				t.Fatalf("%s %s 应装 10 点物资，实际 %d", fleetID, unit.Name, unit.Card.Cargo)
			}
			if unit.Type == "TRS" {
				cargo += unit.Card.Cargo
			}
			unit.Coord = depot
		}
		if cargo != 60 {
			t.Fatalf("%s 运输船应共载 60 点物资，实际 %d", fleetID, cargo)
		}
		if state.FleetSessions == nil {
			state.FleetSessions = map[string]int{}
		}
		state.FleetSessions[fleetID] = 3
	}
	events := resolveUnloading(&state)
	if state.ShoreSupplies["B|2021"] != 12 || state.ShoreSupplies["A|2120"] != 12 {
		t.Fatalf("停留 3 回合后两支船队各应卸 6 点，实际日军 %d / 美军 %d：%v", state.ShoreSupplies["B|2021"], state.ShoreSupplies["A|2120"], events)
	}
	vp := VictoryPoints(state)
	if vp["A"] != 12 || vp["B"] != 12 {
		t.Fatalf("投送物资应按每点 1 VP 计分，实际 %+v", vp)
	}
	for _, event := range events {
		if event.Type == "fleet_exposed" {
			t.Fatalf("往己方投送点卸货不应暴露舰队：%s", event.Text)
		}
	}

	// 美军运输船队开到日军投送点上：停留再久也不卸货。
	for _, unit := range state.Units {
		if unit.FleetID == "A-TR2" {
			unit.Coord = "2021"
		}
	}
	state.FleetSessions["A-TR2"] = 9
	resolveUnloading(&state)
	if state.ShoreSupplies["A|2021"] != 0 {
		t.Fatalf("敌方运输船不该在对方投送点卸货，实际卸了 %d 点", state.ShoreSupplies["A|2021"])
	}
	depot := state.Airfields["af-b-central-depot"]
	if depot.Strength != depot.MaxStrength {
		t.Fatalf("敌方运输船停靠不应损坏投送点：%d/%d", depot.Strength, depot.MaxStrength)
	}

	// 物资被炸掉后 VP 同步回落：每少 1 点少 1 VP。
	before := VictoryPoints(state)
	removeShoreSupplies(&state, "B", "2021", 3)
	after := VictoryPoints(state)
	if before["B"]-after["B"] != 3 || before["A"] != after["A"] {
		t.Fatalf("基地物资减少 3 点后日军 VP 应少 3，实际 %+v → %+v", before, after)
	}
}

// 走完整回合流程再确认一次：运输船只能向己方滩头投送。同一回合里，停在己方投送点的船队正常卸货，
// 停在对方投送点的船队停留再久也一点不卸，也不会伤到对方投送点。
func TestSymmetricTransportsCannotDeliverToEnemyBeach(t *testing.T) {
	scenario, gameMap, catalog, err := LoadScenario("../../content", "_symmetric")
	if err != nil {
		t.Fatalf("加载剧本失败：%v", err)
	}
	state, err := NewState(scenario, gameMap, catalog, 7)
	if err != nil {
		t.Fatalf("建局失败：%v", err)
	}
	state.FleetSessions = map[string]int{}
	for _, unit := range state.Units {
		switch unit.FleetID {
		case "A-TR1":
			unit.Coord = "2120"
		case "A-TR2":
			unit.Coord = "2021"
		}
	}
	for turn := 1; turn <= 12; turn++ {
		for _, event := range ResolveOrders(&state, nil) {
			if event.Type == "supply_unloading" && strings.Contains(event.Text, "前卫运输船队") {
				t.Fatalf("第 %d 回合停在日军投送点的美军前卫运输船队不该卸货：%s", turn, event.Text)
			}
		}
	}
	if state.ShoreSupplies["A|2021"] != 0 {
		t.Fatalf("美军运输船不该在日军投送点留下物资，实际 %d 点", state.ShoreSupplies["A|2021"])
	}
	if state.ShoreSupplies["A|2120"] == 0 {
		t.Fatal("停在己方投送点的外海运输船队应该正常卸货")
	}
	depot := state.Airfields["af-b-central-depot"]
	if depot.Strength != depot.MaxStrength {
		t.Fatalf("对方运输船停靠不应损坏日军投送点：%d/%d", depot.Strength, depot.MaxStrength)
	}
}

func mustParseHex(t *testing.T, coord string) Hex {
	t.Helper()
	hex, err := ParseHex(coord)
	if err != nil {
		t.Fatalf("无效坐标 %s：%v", coord, err)
	}
	return hex
}
