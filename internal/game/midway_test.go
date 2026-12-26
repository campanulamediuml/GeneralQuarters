package game

import (
	"reflect"
	"strings"
	"testing"
)

func TestMidwayScenarioLayout(t *testing.T) {
	scenario, gameMap, catalog, err := LoadScenario("../../content", "_midway")
	if err != nil {
		t.Fatalf("加载中途岛剧本失败：%v", err)
	}
	if gameMap.Rows != 40 || gameMap.Cols != 80 || len(gameMap.Cells) != 2 {
		t.Fatalf("中途岛地图应为40×80且只有两个特殊格，实际%d×%d、%d格", gameMap.Rows, gameMap.Cols, len(gameMap.Cells))
	}
	terrain := map[string]string{}
	for _, cell := range gameMap.Cells {
		terrain[cell.Coord] = cell.Terrain
	}
	if !reflect.DeepEqual(terrain, map[string]string{"2458": "island", "2459": "shoal"}) {
		t.Fatalf("中途岛地形错误：%v", terrain)
	}
	if len(scenario.DeployZones) != 5 || scenario.DeployZones[0].Faction != "A" || scenario.DeployZones[0].Anchor != "2458" || scenario.DeployZones[0].Radius != 16 {
		t.Fatalf("美军部署区应为中途岛2458周围16hex：%+v", scenario.DeployZones)
	}
	for index, anchor := range map[int]string{1: "1323", 2: "3523"} {
		zone := scenario.DeployZones[index]
		if zone.Faction != "B" || zone.Anchor != anchor || zone.Radius != 5 || zone.Group != "nagumo" || Distance(anchor, "2458") != 40 {
			t.Fatalf("南云南北部署区配置错误：%+v", zone)
		}
	}
	for index, anchor := range map[int]string{3: "1812", 4: "3213"} {
		zone := scenario.DeployZones[index]
		if zone.Faction != "B" || zone.Anchor != anchor || zone.Radius != 6 || zone.Group != "kondo" || Distance(anchor, "2458") != 49 {
			t.Fatalf("近藤部署区应为距中途岛49hex的%s周围6hex：%+v", anchor, zone)
		}
	}

	state, err := NewState(scenario, gameMap, catalog, 42)
	if err != nil {
		t.Fatalf("中途岛建局失败：%v", err)
	}
	kido := state.Units["b-cv-akagi"]
	if kido == nil || kido.DeployZoneGroup != "nagumo" || Distance(kido.Coord, "2458") < 35 || Distance(kido.Coord, "2458") > 45 {
		t.Fatalf("南云出生点应在南北专属区且距中途岛35–45hex：%+v", kido)
	}
	if knots := FleetCycleKnots(state, kido); knots != 26 {
		t.Fatalf("南云19艘舰队应为26节，实际%d", knots)
	}
	if len(state.Units) != 62 || len(state.Aircraft) != 82 || len(state.ReserveUnits) != 25 || len(state.ReserveAircraft) != 66 || len(state.GroundAir) != 33 || len(state.Submarines) != 19 {
		t.Fatalf("中途岛初始规模错误：场上舰船%d、场上舰上算子%d、待命舰船%d、待命舰上算子%d、岸基算子%d、潜艇%d", len(state.Units), len(state.Aircraft), len(state.ReserveUnits), len(state.ReserveAircraft), len(state.GroundAir), len(state.Submarines))
	}
	expectedFleets := map[string]map[string]int{
		"TF16":       {"CV": 2, "CA": 5, "CL": 1, "DD": 9},
		"TF17":       {"CV": 1, "CA": 2, "DD": 5},
		"KIDO_BUTAI": {"CV": 4, "BB": 2, "CA": 2, "DD": 11},
		"KONDO":      {"BB": 2, "CA": 8, "CL": 1, "CVL": 1, "DD": 8},
		"TANAKA":     {"CL": 1, "DD": 10, "TRS": 12},
	}
	allUnits := map[string]*Unit{}
	for id, unit := range state.Units {
		allUnits[id] = unit
	}
	for id, unit := range state.ReserveUnits {
		allUnits[id] = unit
	}
	expectedShipStats := map[string]struct {
		strength, damageControl int
		heavyAA, lightAA        float64
		gunnery                 int
	}{
		"CV":  {3, 4, 5, 16, 0},
		"CVL": {3, 4, 5, 16, 0},
		"BB":  {5, 4, 4, 5, 14},
		"CA":  {3, 3, 3, 16, 8},
		"CL":  {2, 2, 8, 4, 6},
		"DD":  {1, 1, 2, 4, 5},
	}
	for id, unit := range allUnits {
		expected, ok := expectedShipStats[unit.Type]
		if !ok {
			continue
		}
		switch id {
		case "b-cv-akagi":
			expected.strength, expected.damageControl = 4, 2
			expected.heavyAA, expected.lightAA = 3, 7
		case "b-cv-kaga":
			expected.strength, expected.damageControl = 4, 2
			expected.heavyAA, expected.lightAA = 8, 7
		case "b-cv-hiryu", "b-cv-soryu":
			expected.strength, expected.damageControl = 2, 2
			expected.heavyAA, expected.lightAA = 6, 7
		case "b-ca-tone", "b-ca-chikuma":
			expected.heavyAA, expected.lightAA = 4, 3
		}
		if unit.Strength != expected.strength || unit.Card.DamageControl != expected.damageControl || unit.Card.HeavyAA != expected.heavyAA || unit.Card.LightAA != expected.lightAA || unit.Card.Gunnery != expected.gunnery {
			t.Errorf("%s舰种数值错误：生命%d 损管%d 防空%.0f/%.0f 火炮%d", id, unit.Strength, unit.Card.DamageControl, unit.Card.HeavyAA, unit.Card.LightAA, unit.Card.Gunnery)
		}
	}
	for fleetID, expected := range expectedFleets {
		actual := map[string]int{}
		for _, unit := range allUnits {
			if unit.FleetID == fleetID {
				actual[unit.Type]++
			}
		}
		if !reflect.DeepEqual(actual, expected) {
			t.Errorf("%s编成错误：实际%v，期望%v", fleetID, actual, expected)
		}
	}

	for _, carrierID := range []string{"b-atago", "b-chokai", "b-myoko", "b-haguro", "b-ca-kumano", "b-ca-suzuya", "b-ca-mikuma", "b-ca-mogami"} {
		if allUnits[carrierID] == nil {
			t.Errorf("近藤部队缺少%s", carrierID)
			continue
		}
		count := 0
		for _, aircraft := range state.Aircraft {
			if aircraft.CarrierID == carrierID && aircraft.Seaplane {
				count++
			}
		}
		if count != 1 {
			t.Errorf("%s应搭载1个水上侦察机算子，实际%d", carrierID, count)
		}
	}

	for _, unit := range allUnits {
		if unit.FleetID != "KONDO" {
			continue
		}
		if unit.DeployZoneGroup != "kondo" || (Distance(unit.Coord, "1812") > 6 && Distance(unit.Coord, "3213") > 6) {
			t.Errorf("%s应在近藤南北专属区：%+v", unit.ID, unit)
		}
	}
	for _, coord := range DeployMoves(state, state.Units["b-kongo"]) {
		if Distance(coord, "1812") > 6 && Distance(coord, "3213") > 6 {
			t.Errorf("近藤不能拖出南北专属区：%s", coord)
		}
	}
	for _, coord := range DeployMoves(state, kido) {
		if Distance(coord, "1812") <= 6 || Distance(coord, "3213") <= 6 {
			t.Errorf("南云不能使用近藤部署区：%s", coord)
		}
	}
	kondo := state.Units["b-kongo"]
	if knots := FleetCycleKnots(state, kondo); knots != 26 {
		t.Errorf("近藤20艘舰队应为26节，实际%d", knots)
	}
	bestDistance := -1
	for _, coord := range DeployMoves(state, kondo) {
		distance := Distance(coord, "2458")
		if bestDistance < 0 || distance < bestDistance {
			bestDistance = distance
		}
	}
	cycle := FleetMoveCycle(state, kondo)
	arrivalTurn := 1
	for move := 1; move < bestDistance; move++ {
		arrivalTurn += cycle[(move-1)%len(cycle)]
	}
	if bestDistance != 43 || arrivalTurn != 121 {
		t.Errorf("近藤最佳路线应在第121回合（Day 2 20:00）抵达：最近%dhex，第%d回合", bestDistance, arrivalTurn)
	}

	if state.FleetMaxShips != 23 || state.UnloadInterval != 6 || state.MaxTurns != 216 {
		t.Errorf("田中船团上限、卸货节奏或回合上限错误：舰队%d、卸货%d、回合%d", state.FleetMaxShips, state.UnloadInterval, state.MaxTurns)
	}
	supplyFound := false
	for _, objective := range state.Objectives {
		if objective.Kind == ObjectiveSupplies && objective.Faction == "B" && objective.Coord == "2458" && objective.Value == 20 && objective.Points == 40 && objective.BonusVP && objective.PenaltyVP == 1 && !objective.ContestedVP {
			supplyFound = true
		}
	}
	if !supplyFound {
		t.Error("缺少中途岛20点物资、美军初始1 VP与日军40点额外VP的投送目标")
	}
	if scores := VictoryPoints(state); scores["A"] != 1 || scores["B"] != 0 {
		t.Errorf("中途岛初始应为美军1 VP、日军0 VP，实际%v", scores)
	}
	if outcome := victoryPointOutcome(state, VictoryPoints(state), "测试", true); outcome.Winner != "A" || outcome.Level != VictoryLevelStrategic {
		t.Errorf("双方没有战果时美军应以1:0战略胜利：%+v", outcome)
	}
	if scores := FinalVictoryPoints(state); scores["A"] != 1 || scores["B"] != 0 {
		t.Errorf("未完成投送时美军应保留初始1 VP，实际%v", scores)
	}
	state.ShoreSupplies = map[string]int{"B|2458": 20}
	if scores := VictoryPoints(state); scores["A"] != 0 || scores["B"] != 40 {
		t.Errorf("投送完成后应扣除美军1 VP并给日军40 VP，实际%v", scores)
	}
	if scores := FinalVictoryPoints(state); scores["A"] != 0 || scores["B"] != 40 {
		t.Errorf("终局不应重复计算投送VP，实际%v", scores)
	}
	delete(state.ShoreSupplies, "B|2458")
	if scores := VictoryPoints(state); scores["A"] != 1 || scores["B"] != 0 {
		t.Errorf("滩头物资被清除后美军应恢复初始1 VP，实际%v", scores)
	}
	if outcome := victoryPointOutcome(state, map[string]float64{"A": 10, "B": 30}, "测试", true); outcome.Winner != "B" || outcome.Level != VictoryLevelStrategic {
		t.Errorf("中途岛未完成投送也应只按VP判定战略胜利：%+v", outcome)
	}
	transportCount := 0
	for _, unit := range allUnits {
		if unit.FleetID != "TANAKA" {
			continue
		}
		if unit.Coord != "2440" || !unit.DeployFixed || Distance(unit.Coord, "2458") != 18 {
			t.Errorf("%s应固定出生2440（距中途岛18hex）且不可调整：%+v", unit.ID, unit)
		}
		if unit.Type != "TRS" {
			continue
		}
		transportCount++
		if unit.Strength != 2 || unit.Card.DamageControl != 0 || unit.Card.HeavyAA != 0 || unit.Card.LightAA != 1 || unit.Card.Cargo != 6 || CycleKnots(unit.Card.MoveCycle) != 10 {
			t.Errorf("%s运输船数值错误：%+v", unit.ID, unit)
		}
	}
	if transportCount != 12 {
		t.Errorf("田中船团应有12艘运输船，实际%d", transportCount)
	}
	if knots := FleetCycleKnots(state, state.Units["b-cl-jintsu"]); knots != 8 {
		t.Errorf("23艘田中船团应为8节，实际%d", knots)
	}
	if moves := LegalMoves(state, state.Units["b-cl-jintsu"]); len(moves) != 0 {
		t.Errorf("固定船团部署阶段不该有落点：%v", moves)
	}
	if err := ValidateOrder(state, "B", Order{Type: "SET_MOVE", UnitID: "b-cl-jintsu", Coord: "2439"}); err == nil {
		t.Error("固定船团部署阶段不应允许拖动")
	}

	carriers := map[string]map[string]int{
		"a-cv-enterprise": {"fighter": 7, "dive_bomber": 10, "torpedo_bomber": 3},
		"a-cv-hornet":     {"fighter": 7, "dive_bomber": 9, "torpedo_bomber": 4},
		"a-cv-yorktown":   {"fighter": 6, "dive_bomber": 10, "torpedo_bomber": 3},
		"b-cv-akagi":      {"fighter": 6, "dive_bomber": 4, "torpedo_bomber": 5},
		"b-cv-kaga":       {"fighter": 7, "dive_bomber": 5, "torpedo_bomber": 7},
		"b-cv-hiryu":      {"fighter": 5, "dive_bomber": 5, "torpedo_bomber": 4},
		"b-cv-soryu":      {"fighter": 5, "dive_bomber": 4, "torpedo_bomber": 4, "recon": 1},
		"b-zuiho":         {"fighter": 3, "torpedo_bomber": 3},
	}
	// 机库容量：飞龙、苍龙是 16 个算子，开局只搭载 14；其余各舰开局满载，机库容量等于载机数。
	hangars := map[string]int{
		"a-cv-enterprise": 20,
		"a-cv-hornet":     20,
		"a-cv-yorktown":   19,
		"b-cv-akagi":      15,
		"b-cv-kaga":       19,
		"b-cv-hiryu":      16,
		"b-cv-soryu":      16,
		"b-zuiho":         6,
	}
	airGroups := map[string]map[string]int{}
	allAircraft := map[string]*AirUnit{}
	for id, aircraft := range state.Aircraft {
		allAircraft[id] = aircraft
	}
	for id, aircraft := range state.ReserveAircraft {
		allAircraft[id] = aircraft
	}
	for _, aircraft := range allAircraft {
		if airGroups[aircraft.CarrierID] == nil {
			airGroups[aircraft.CarrierID] = map[string]int{}
		}
		airGroups[aircraft.CarrierID][aircraft.Kind]++
	}
	for carrierID, expected := range carriers {
		if !reflect.DeepEqual(airGroups[carrierID], expected) {
			t.Errorf("%s载机错误：实际%v，期望%v", carrierID, airGroups[carrierID], expected)
		}
		total := 0
		for _, count := range expected {
			total += count
		}
		if capacity := allUnits[carrierID].Card.HangarCapacity; capacity != hangars[carrierID] || total > capacity {
			t.Errorf("%s机库容量%d，期望%d，实际载机%d", carrierID, capacity, hangars[carrierID], total)
		}
	}
	expectedCarrierSkills := map[string]map[string]string{
		"a-cv-enterprise": {"fighter": "regular", "dive_bomber": "veteran", "torpedo_bomber": "regular"},
		"a-cv-hornet":     {"fighter": "regular", "dive_bomber": "regular", "torpedo_bomber": "regular"},
		"a-cv-yorktown":   {"fighter": "veteran", "dive_bomber": "veteran", "torpedo_bomber": "veteran"},
	}
	for _, aircraft := range allAircraft {
		expected, ok := expectedCarrierSkills[aircraft.CarrierID][aircraft.Kind]
		if ok && aircraft.Skill != expected {
			t.Errorf("%s熟练度应为%s，实际%s", aircraft.ID, expected, aircraft.Skill)
		}
	}
	if recon := state.Aircraft["b-cv-soryu-recon-x1"]; recon == nil || recon.Picture != "misc/image/aircraft/d4y.png" || recon.Seaplane {
		t.Errorf("苍龙D4Y1侦察机配置错误：%+v", recon)
	}
	if a5m := state.Aircraft["b-zuiho-a5m-x1"]; a5m == nil || a5m.Model != "A5M4 九六舰战" || a5m.Picture != "misc/image/aircraft/a5m.png" {
		t.Errorf("瑞凤A5M4配置错误：%+v", a5m)
	}
	for _, id := range []string{"b-bb-haruna", "b-bb-kirishima"} {
		if unit := state.Units[id]; unit == nil || unit.Card.Picture != "misc/image/ship/library/JAP_BC1_ship.png" {
			t.Errorf("%s应使用金刚级剪影：%+v", id, unit)
		}
	}

	expectedGround := map[string]int{"f2a": 5, "f4f3": 2, "sbd2": 5, "sb2u": 5, "b17": 5, "b26": 1, "tbf": 2, "pby": 8}
	actualGround := map[string]int{}
	for _, aircraft := range state.GroundAir {
		actualGround[aircraft.DefinitionID]++
		if aircraft.Seaplane != (aircraft.DefinitionID == "pby") {
			t.Errorf("%s水上/陆基属性错误", aircraft.ID)
		}
		expectedSkill := PilotRegular
		if aircraft.DefinitionID == "sbd2" {
			expectedSkill = PilotRookie
		}
		if aircraft.Skill != expectedSkill {
			t.Errorf("%s熟练度应为%s，实际%s", aircraft.ID, expectedSkill, aircraft.Skill)
		}
	}
	if !reflect.DeepEqual(actualGround, expectedGround) {
		t.Errorf("中途岛岸基航空错误：实际%v，期望%v", actualGround, expectedGround)
	}
	for _, aircraft := range state.GroundAir {
		switch aircraft.DefinitionID {
		case "f2a":
			if aircraft.AirCombat != 1 || aircraft.Strength != 2 || aircraft.MaxRange != 11 || aircraft.Picture != "misc/image/aircraft/f2a.png" {
				t.Errorf("F2A数值或图片错误：%+v", aircraft)
			}
		case "sb2u":
			if aircraft.AirCombat != 0 || aircraft.Strength != 1 || aircraft.AntiGround != 1 || aircraft.AntiShip != 1 || aircraft.MaxRange != 15 || aircraft.Picture != "misc/image/aircraft/sb2u.png" {
				t.Errorf("SB2U数值或图片错误：%+v", aircraft)
			}
		}
	}
	for faction, expected := range map[string]int{"A": 12, "B": 1} {
		deployable, reserve := 0, 0
		for _, submarine := range state.Submarines {
			if submarine.Faction == faction {
				if submarine.Reserve {
					reserve++
				} else {
					deployable++
				}
			}
		}
		if deployable != expected || reserve != submarineReserveCount {
			t.Errorf("%s潜艇应为可部署%d、预备%d，实际%d/%d", faction, expected, submarineReserveCount, deployable, reserve)
		}
	}
	eastern := state.Airfields["af-midway-eastern"]
	lagoon := state.Airfields["af-midway-lagoon"]
	if eastern == nil || eastern.Coord != "2458" || eastern.Type != AirfieldLarge || eastern.Runways != 3 || !eastern.Radar || eastern.HeavyAA != 6 || eastern.LightAA != 20 || eastern.Coastal != 6 || eastern.CoastalCaliber != 5 {
		t.Errorf("东岛机场配置错误：%+v", eastern)
	}
	if lagoon == nil || lagoon.Coord != "2459" || lagoon.Type != AirfieldSeaplane || lagoon.Coastal != 4 || lagoon.CoastalCaliber != 7 {
		t.Errorf("沙洲水上飞机基地配置错误：%+v", lagoon)
	}
	StartBattle(&state)
	if moves := LegalMoves(state, state.Units["b-cl-jintsu"]); len(moves) == 0 {
		t.Error("固定出生只在部署阶段锁位置，开战后应能正常机动")
	}
}

func TestMidwayEntryRevealsEverySplitFleetAtLevelOne(t *testing.T) {
	scenario, gameMap, catalog, err := LoadScenario("../../content", "_midway")
	if err != nil {
		t.Fatal(err)
	}
	if scenario.EntryContactLevel != 1 {
		t.Fatalf("中途岛应配置进场1级情报，实际%d", scenario.EntryContactLevel)
	}
	state, err := NewState(scenario, gameMap, catalog, 42)
	if err != nil {
		t.Fatal(err)
	}
	StartBattle(&state)
	BeginEntryDeployment(&state, "A")
	splits := []Order{
		{Type: "SPLIT_FLEET", UnitID: "a-cv-enterprise", SplitIDs: []string{"a-dd-phelps"}},
		{Type: "SPLIT_FLEET", UnitID: "a-cv-enterprise", SplitIDs: []string{"a-dd-worden"}},
		{Type: "SPLIT_FLEET", UnitID: "a-cv-enterprise", SplitIDs: []string{"a-dd-monaghan"}},
		{Type: "SPLIT_FLEET", UnitID: "a-cv-yorktown", SplitIDs: []string{"a-dd-morris"}},
		{Type: "SPLIT_FLEET", UnitID: "a-cv-yorktown", SplitIDs: []string{"a-dd-hughes"}},
	}
	for _, order := range splits {
		if err := ValidateOrder(state, "A", order); err != nil {
			t.Fatalf("进场部署中拆分舰队被拒绝：%v", err)
		}
		ApplySplitFleet(&state, order)
	}
	events := ConfirmEntryDeployment(&state, "A")
	contacts := state.Contacts["B"]
	wantFleets := []string{"TF16", "TF16-s1", "TF16-s2", "TF16-s3", "TF17", "TF17-s1", "TF17-s2"}
	if len(contacts) != len(wantFleets) {
		t.Fatalf("7支实际进场编队应产生7条情报，实际%d：%+v", len(contacts), contacts)
	}
	for _, fleetID := range wantFleets {
		contact := contacts[fleetID]
		if contact == nil || contact.Level != 1 {
			t.Fatalf("%s应获得1级情报：%+v", fleetID, contact)
		}
		members := fleetMembers(&state, fleetID)
		if len(members) == 0 || contact.Coord != members[0].Coord {
			t.Fatalf("%s情报没有对应真实进场舰队：%+v", fleetID, contact)
		}
		display := intelDisplayCoord(*contact)
		if Distance(display, contact.Coord) < 1 || Distance(display, contact.Coord) > 2 {
			t.Fatalf("%s一级情报应有1–2hex位置误差：真实%s 显示%s", fleetID, contact.Coord, display)
		}
	}
	markers := 0
	for _, unit := range VisibleUnits(state, "B") {
		if unit.Faction == "A" && unit.ContactLevel == 1 {
			markers++
			if unit.Name != "敌方舰队" || unit.Type != "" || unit.Strength != 0 {
				t.Fatalf("1级接触泄露了舰种或编成：%+v", unit)
			}
		}
	}
	if markers != len(wantFleets) {
		t.Fatalf("日军地图应看到7个一级接触标记，实际%d", markers)
	}
	foundReport := false
	for _, event := range events {
		if event.Type == "entry_contacts_reported" && event.Audience == "B" {
			foundReport = true
		}
	}
	if !foundReport {
		t.Fatalf("日军没有收到进场接触通报：%+v", events)
	}
}

func TestMidwayOpeningEntryContactsWaitForBattle(t *testing.T) {
	scenario, gameMap, catalog, err := LoadScenario("../../content", "_midway")
	if err != nil {
		t.Fatal(err)
	}
	state, err := NewState(scenario, gameMap, catalog, 43)
	if err != nil {
		t.Fatal(err)
	}
	BeginEntryDeployment(&state, "A")
	ConfirmEntryDeployment(&state, "A")
	if len(state.Contacts["B"]) != 0 {
		t.Fatal("开局部署确认时不应提前向日军显示接触")
	}
	StartBattle(&state)
	if len(state.Contacts["B"]) != 2 || state.Contacts["B"]["TF16"].Level != 1 || state.Contacts["B"]["TF17"].Level != 1 {
		t.Fatalf("开战时应生成TF16与TF17两条一级情报：%+v", state.Contacts["B"])
	}
}

func TestMidwayDeploymentZoneGroups(t *testing.T) {
	scenario, gameMap, catalog, err := LoadScenario("../../content", "_midway")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for seed := uint64(1); seed <= 40; seed++ {
		state, err := NewState(scenario, gameMap, catalog, seed)
		if err != nil {
			t.Fatal(err)
		}
		kido := state.Units["b-cv-akagi"]
		switch {
		case Distance(kido.Coord, "1323") <= 5:
			seen["north"] = true
		case Distance(kido.Coord, "3523") <= 5:
			seen["south"] = true
		default:
			t.Fatalf("种子%d南云出生在南北区之外：%s", seed, kido.Coord)
		}
		kondo := state.Units["b-kongo"]
		switch {
		case kondo != nil && Distance(kondo.Coord, "1812") <= 6:
			seen["kondo-north"] = true
		case kondo != nil && Distance(kondo.Coord, "3213") <= 6:
			seen["kondo-south"] = true
		default:
			t.Fatalf("种子%d近藤出生在南北区之外：%+v", seed, kondo)
		}
		if tanaka := state.Units["b-cl-jintsu"]; tanaka == nil || tanaka.Coord != "2440" {
			t.Fatalf("种子%d田中固定出生点错误：%+v", seed, tanaka)
		}
	}
	if !seen["north"] || !seen["south"] || !seen["kondo-north"] || !seen["kondo-south"] {
		t.Fatalf("40个种子未覆盖南云与近藤的南北部署区：%v", seen)
	}
}

func TestMidwayUSCarrierFleetsMustDeployDispersed(t *testing.T) {
	scenario, gameMap, catalog, err := LoadScenario("../../content", "_midway")
	if err != nil {
		t.Fatal(err)
	}
	if scenario.DeployMinCarrierDistance["A"] != 3 {
		t.Fatalf("中途岛美军应配置最小 3 hex 分散部署距离，实际 %+v", scenario.DeployMinCarrierDistance)
	}
	for seed := uint64(1); seed <= 25; seed++ {
		state, err := NewState(scenario, gameMap, catalog, seed)
		if err != nil {
			t.Fatal(err)
		}
		tf16 := state.ReserveUnits["a-cv-enterprise"]
		tf17 := state.ReserveUnits["a-cv-yorktown"]
		if tf16 == nil || tf17 == nil {
			t.Fatalf("种子%d美军待命航母缺失", seed)
		}
		if d := Distance(tf16.Coord, tf17.Coord); d < 3 {
			t.Fatalf("种子%d初始分配的 TF16(%s) 与 TF17(%s) 间距 %d < 3", seed, tf16.Coord, tf17.Coord, d)
		}
	}

	state, err := NewState(scenario, gameMap, catalog, 42)
	if err != nil {
		t.Fatal(err)
	}
	StartBattle(&state)
	BeginEntryDeployment(&state, "A")
	tf16 := state.Units["a-cv-enterprise"]
	tf17 := state.Units["a-cv-yorktown"]

	// DeployMoves 必须过滤掉距 TF16 < 3 的所有格位（既不能同格也不能相邻 1–2 格）
	for _, coord := range DeployMoves(state, tf17) {
		if d := Distance(coord, tf16.Coord); d < 3 {
			t.Fatalf("TF17 DeployMoves 不应包含距 TF16(%s) 仅 %d hex 的格位 %s", tf16.Coord, d, coord)
		}
	}

	// 强制把 TF17 拖到 TF16 同格或相邻 1 hex 必须被 ValidateOrder 明确拒绝
	if err := ValidateOrder(state, "A", Order{Type: "SET_MOVE", UnitID: tf17.ID, Coord: tf16.Coord}); err == nil {
		t.Fatal("不应允许把 TF17 部署到 TF16 同一格")
	}
	for _, neighbor := range Neighbors(tf16.Coord) {
		if Distance(neighbor, "2458") <= 16 && neighbor != "2458" && neighbor != "2459" {
			err := ValidateOrder(state, "A", Order{Type: "SET_MOVE", UnitID: tf17.ID, Coord: neighbor})
			if err == nil || !strings.Contains(err.Error(), "分散部署") {
				t.Fatalf("贴邻 TF16 的部署应返回分散部署拒绝，实际：%v", err)
			}
			break
		}
	}

	// 进场期间把 TF16 拆成两支含航母编队后停在同一格，未拉开前不能 CONFIRM_ENTRY
	split := Order{Type: "SPLIT_FLEET", UnitID: tf16.ID, SplitIDs: []string{"a-cv-hornet", "a-dd-phelps", "a-dd-worden"}}
	if err := ValidateOrder(state, "A", split); err != nil {
		t.Fatalf("进场拆出大黄蜂分队应合法：%v", err)
	}
	ApplySplitFleet(&state, split)
	if err := ValidateOrder(state, "A", Order{Type: "CONFIRM_ENTRY"}); err == nil || !strings.Contains(err.Error(), "分散部署") {
		t.Fatalf("两支航母编队停在同格时不应允许 CONFIRM_ENTRY，实际：%v", err)
	}

	// 把新拆出的大黄蜂分队拖到合法分散位置（距 TF16 与 TF17 均 >= 3 hex）后，CONFIRM_ENTRY 恢复允许
	hornet := state.Units["a-cv-hornet"]
	hornetMoves := DeployMoves(state, hornet)
	if len(hornetMoves) == 0 {
		t.Fatal("大黄蜂分队应有可用的分散部署格")
	}
	if err := ValidateOrder(state, "A", Order{Type: "SET_MOVE", UnitID: hornet.ID, Coord: hornetMoves[0]}); err != nil {
		t.Fatalf("把大黄蜂分队移到合法分散格失败：%v", err)
	}
	ApplyDeployMove(&state, Order{Type: "SET_MOVE", UnitID: hornet.ID, Coord: hornetMoves[0]})
	if err := ValidateOrder(state, "A", Order{Type: "CONFIRM_ENTRY"}); err != nil {
		t.Fatalf("所有航母编队均拉开 >= 3 hex 后应允许 CONFIRM_ENTRY：%v", err)
	}
}
