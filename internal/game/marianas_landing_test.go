package game

import "testing"

// TestMarianasLandingGroups 校验马里亚纳新加的三个登陆运输队：每队 8 艘慢速运输船 + 12 艘驱逐舰，
// 以及塞班/天宁/关岛各 40 点的投送目标；并且真的能在关岛卸到 40 点。
func TestMarianasLandingGroups(t *testing.T) {
	scenario, gameMap, catalog, err := LoadScenario("../../content", "_marianas")
	if err != nil {
		t.Fatalf("加载剧本失败：%v", err)
	}
	state, err := NewState(scenario, gameMap, catalog, 42)
	if err != nil {
		t.Fatalf("建局失败：%v", err)
	}

	groups := map[string]struct{ trs, dd int }{}
	for _, unit := range state.Units {
		if unit.FleetID == "" || len(unit.FleetID) < 3 || unit.FleetID[:3] != "TRN" {
			continue
		}
		group := groups[unit.FleetID]
		switch unit.Type {
		case "TRS":
			group.trs++
			if unit.Card.Cargo <= 0 {
				t.Fatalf("%s 没有货", unit.Name)
			}
			if unit.Card.SpeedClass != "very_slow" {
				t.Fatalf("%s 不是极慢运输船：%s", unit.Name, unit.Card.SpeedClass)
			}
		case "DD":
			group.dd++
		}
		groups[unit.FleetID] = group
	}
	if len(groups) != 3 {
		t.Fatalf("运输队数量=%d，期望 3", len(groups))
	}
	for id, group := range groups {
		if group.trs != 8 || group.dd != 12 {
			t.Fatalf("%s 编成 %d 运输 + %d 驱逐，期望 8+12", id, group.trs, group.dd)
		}
		// 运输船单舰现实航速约 14 节（5,5,6 交替），20 艘的运输队是大型编队，再 -2 节 = 12 节。
		leader := state.Units[firstUnitOfFleet(state, id)]
		if knots := FleetCycleKnots(state, leader); knots != 12 {
			t.Fatalf("%s 航速 %d 节，20 艘的运输队应为 14-2=12 节", id, knots)
		}
	}

	// 舰队航母：企业号就是原来的提康德罗加（us-cv-07），航空队 10 F6F + 8 SB2C + 6 TBF。
	enterprise := state.Units["us-cv-07"]
	if enterprise == nil || enterprise.Name != "企业" {
		t.Fatalf("us-cv-07 应该是企业号，实际 %+v", enterprise)
	}
	for _, id := range []string{"us-cv-01", "us-cv-07", "us-cv-08"} {
		counts := map[string]int{}
		wantSkill := PilotVeteran
		if id == "us-cv-07" {
			wantSkill = PilotAce
		}
		for _, aircraft := range state.Aircraft {
			if aircraft.CarrierID == id {
				counts[aircraft.DefinitionID]++
				if aircraft.Skill != wantSkill {
					t.Fatalf("%s 的 %s 熟练度为 %s，期望 %s", id, aircraft.ID, aircraft.Skill, wantSkill)
				}
			}
		}
		if counts["f6f"] != 10 || counts["sb2c"] != 8 || counts["tbf"] != 6 {
			t.Fatalf("%s 航空队 %v，期望 10 F6F + 8 SB2C + 6 TBF", id, counts)
		}
	}

	// 日军五支任务群：甲/乙/丙/丁四支航母群 + 栗田的第一游击部队（含架空复活的陆奥）。
	// 舰名逐个点名，免得以后重排编成时数字对上了、船却放错了群。
	fleetWant := map[string]struct {
		size    int
		capital []string
	}{
		"TG1": {11, []string{"天城", "葛城", "云龙", "信浓"}},
		"TG2": {13, []string{"赤城", "加贺", "飞龙", "苍龙", "金刚", "榛名"}},
		"TG3": {13, []string{"翔鹤", "瑞鹤", "大凤", "龙凤"}},
		"TG4": {14, []string{"千岁", "千代田", "飞鹰", "隼鹰", "瑞凤", "扶桑", "山城"}},
		"TG5": {19, []string{"大和", "武藏", "陆奥", "长门", "比叡", "雾岛", "伊势", "日向"}},
	}
	for fleet, want := range fleetWant {
		if got := factionFleetSize(state, fleet); got != want.size {
			t.Fatalf("%s %d 艘，期望 %d", fleet, got, want.size)
		}
		for _, name := range want.capital {
			found := false
			for _, unit := range state.Units {
				if unit.FleetID == fleet && unit.Name == name {
					found = true
				}
			}
			if !found {
				t.Fatalf("%s 缺少 %s", fleet, name)
			}
		}
	}
	// 陆奥是架空的复活船（史实 1943-06 主炮弹药库自爆）。金刚级四艘按战列巡洋舰（BC）算，
	// 所以日军重舰是 8 艘战列舰 + 4 艘战巡 = 12 艘。
	battleships, battlecruisers := 0, 0
	for _, unit := range state.Units {
		if unit.Faction != "B" {
			continue
		}
		switch unit.Type {
		case "BB":
			battleships++
		case "BC":
			battlecruisers++
		}
	}
	if battleships != 8 || battlecruisers != 4 {
		t.Fatalf("日军重舰 %d 战列舰 + %d 战巡，期望 8 + 4", battleships, battlecruisers)
	}
	// 丁部队的轻航母屏护：铃谷/熊野 + 阿贺野 + 4 驱逐。
	for _, name := range []string{"铃谷", "熊野", "阿贺野"} {
		found := false
		for _, unit := range state.Units {
			if unit.FleetID == "TG4" && unit.Name == name {
				found = true
			}
		}
		if !found {
			t.Fatalf("丁部队缺少 %s", name)
		}
	}
	// 信浓带 12 个算子（4 零战 + 4 彗星 + 4 天山），三艘轻航母各 7 个。
	jpCounts := map[string]map[string]int{}
	for _, aircraft := range state.Aircraft {
		if aircraft.CarrierID == "jp-cv-10" || aircraft.CarrierID == "jp-cvl-01" || aircraft.CarrierID == "jp-cvl-02" || aircraft.CarrierID == "jp-cvl-03" {
			if jpCounts[aircraft.CarrierID] == nil {
				jpCounts[aircraft.CarrierID] = map[string]int{}
			}
			jpCounts[aircraft.CarrierID][aircraft.DefinitionID]++
		}
	}
	if c := jpCounts["jp-cv-10"]; c["a6m5"] != 4 || c["d4y"] != 4 || c["b6n"] != 4 {
		t.Fatalf("信浓航空队 %v，期望 4/4/4", c)
	}
	for _, id := range []string{"jp-cvl-01", "jp-cvl-02", "jp-cvl-03"} {
		if c := jpCounts[id]; c["a6m5"] != 3 || c["d4y"] != 2 || c["b6n"] != 2 {
			t.Fatalf("%s 航空队 %v，期望 3/2/2", id, c)
		}
	}

	// 九座陆上机场按 1944 年 6 月史实配置门数与口径，水上飞机基地不带岸炮。
	wantCoastal := map[string]struct {
		count     int
		caliber   float64
		fortified bool
	}{
		"af-b-saipan": {12, 8, true},
		"af-b-tinian": {10, 5.5, true},
		"af-b-guam":   {12, 8, true},
		"af-b-rota":   {4, 5, false},
		"af-b-yap":    {6, 5.5, false},
		"af-b-palau":  {10, 6, true},
		"af-b-truk":   {16, 8, true},
		"af-b-iwo":    {10, 5.5, true},
		"af-b-davao":  {10, 6, false},
	}
	for id, want := range wantCoastal {
		if airfield := state.Airfields[id]; airfield == nil || airfield.Coastal != want.count || airfield.CoastalCaliber != want.caliber || airfield.CoastalFortified != want.fortified {
			t.Fatalf("%s 岸炮应为 %d-%g″(fortified=%v)，实际 %+v", id, want.count, want.caliber, want.fortified, airfield)
		}
	}
	for _, id := range []string{"af-b-saipan-sea", "af-b-guam-sea", "af-b-palau-sea"} {
		if airfield := state.Airfields[id]; airfield == nil || airfield.Coastal != 0 || airfield.CoastalCaliber != 0 {
			t.Fatalf("%s 水上基地不该有岸炮：%+v", id, airfield)
		}
	}
	// 一座岛一格：机场压在岛上，塞班 2763、天宁 2863、罗塔 2961、关岛 3162。
	for id, coord := range map[string]string{"af-b-saipan": "2763", "af-b-tinian": "2863", "af-b-rota": "2961", "af-b-guam": "3162"} {
		if airfield := state.Airfields[id]; airfield == nil || airfield.Coord != coord {
			t.Fatalf("%s 应该在 %s：%+v", id, coord, airfield)
		}
	}
	// 水上飞机基地停在岛外侧：塞班 2663、阿普拉 3161。
	for id, coord := range map[string]string{"af-b-saipan-sea": "2663", "af-b-guam-sea": "3161"} {
		if airfield := state.Airfields[id]; airfield == nil || airfield.Coord != coord {
			t.Fatalf("%s 应该在 %s：%+v", id, coord, airfield)
		}
	}
	// 四座岛机场旁边都得留一格开阔水面，不然舰队进不去、登陆和岸轰全都做不了（规则书 304 行）。
	for _, id := range []string{"af-b-saipan", "af-b-tinian", "af-b-rota", "af-b-guam"} {
		airfield := state.Airfields[id]
		if airfield == nil {
			t.Fatalf("缺少 %s", id)
		}
		if !fleetCanEnter(state, airfield.Coord, false) {
			t.Fatalf("%s 的 %s 没有开阔水面通道，舰队进不去，也就没法登陆/岸轰", id, airfield.Coord)
		}
	}
	terrain := map[string]string{}
	for _, cell := range state.Map.Cells {
		terrain[cell.Coord] = cell.Terrain
	}
	for coord, expected := range map[string]string{
		"2863": "island", "2961": "island", "3162": "island",
		"2962": "water", "2964": "water", "3063": "water", "3064": "water", "3160": "water", "3261": "water", "3361": "water", "3362": "water", "3461": "water", "3462": "water",
	} {
		if actual := terrain[coord]; actual != expected {
			t.Fatalf("%s 地形应为 %s，实际 %s", coord, expected, actual)
		}
	}
	// 更早版本并掉的岛格仍然都是海。
	for _, coord := range []string{"2862", "2963", "3061", "3260"} {
		if terrain[coord] == "island" {
			t.Fatalf("%s 不应该还是岛", coord)
		}
	}

	// 89×60 的地图（2026-11 左侧加宽 19 列、右侧砍掉 10 列），加上特鲁克/硫磺岛两座日军基地。
	if state.Map.Rows != 60 || state.Map.Cols != 89 {
		t.Fatalf("地图尺寸 %dx%d，期望 60x89", state.Map.Rows, state.Map.Cols)
	}
	if state.Airfields["af-b-truk"] == nil || state.Airfields["af-b-iwo"] == nil {
		t.Fatal("缺少特鲁克/硫磺岛机场")
	}
	if state.GroundAir["af-b-iwo-a6m5-1"] == nil || state.GroundAir["af-b-iwo-g4m2-1"] == nil {
		t.Fatal("硫磺岛没有驻机")
	}
	if state.GroundAir["af-b-truk-a6m5-1"] == nil || state.GroundAir["af-b-truk-g4m2-1"] == nil {
		t.Fatal("特鲁克没有驻机")
	}
	// 达沃是日军在菲律宾的航空中心：大型机场，6 零战 52 + 3 银河 + 3 一式陆攻。
	davao := state.Airfields["af-b-davao"]
	if davao == nil || davao.Type != AirfieldLarge || davao.Coord != "4815" {
		t.Fatalf("达沃机场不对：%+v", davao)
	}
	counts := map[string]int{}
	for _, aircraft := range state.GroundAir {
		if aircraft.AirfieldID == "af-b-davao" {
			counts[aircraft.DefinitionID]++
		}
	}
	if counts["a6m5"] != 6 || counts["g4m2"] != 3 || counts["p1y"] != 3 {
		t.Fatalf("达沃驻机 %v，期望 6 零战 52 + 3 银河 + 3 一式陆攻", counts)
	}
	// 日军只有一个通用部署区：所有舰队都在区内随机出生，并在部署阶段于区内自由调整。
	for _, fleet := range []string{"TG1", "TG2", "TG3", "TG4", "TG5"} {
		unit := state.Units[firstUnitOfFleet(state, fleet)]
		if unit == nil {
			t.Fatalf("缺少舰队 %s", fleet)
		}
		if Distance(unit.Coord, "4221") > 6 {
			t.Fatalf("%s 出生在通用部署区 4221 之外：%s", fleet, unit.Coord)
		}
		moves := DeployMoves(state, unit)
		for _, anchor := range []string{"4221"} {
			found := false
			for _, coord := range moves {
				if coord == anchor {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("%s 不能使用通用部署区 %s", fleet, anchor)
			}
		}
	}
	zones := deployZonesFor(state.DeployZones, "A")
	if len(zones) != 1 || zones[0].Anchor != "3074" {
		t.Fatalf("美军部署区不对：%+v", zones)
	}

	supplyTargets := map[string]bool{}
	for _, objective := range state.Objectives {
		if objective.Kind == ObjectiveSupplies && objective.Faction == "A" && objective.Value == 40 {
			supplyTargets[objective.Coord] = true
		}
	}
	for _, coord := range []string{"2763", "2863", "3162"} {
		if !supplyTargets[coord] {
			t.Fatalf("缺少 %s 的 40 点投送目标", coord)
		}
	}

	// 把关岛目标队放到关岛机场格，按六回合间隔卸货：8 艘一轮卸 8 点，第五轮到 40 点。
	const fleet = "TRN1"
	for _, unit := range state.Units {
		if unit.FleetID == fleet {
			unit.Coord = "3162"
		}
	}
	if state.FleetSessions == nil {
		state.FleetSessions = map[string]int{}
	}
	for sessions := 1; sessions <= 30; sessions++ {
		state.FleetSessions[fleet] = sessions
		resolveUnloading(&state)
	}
	if got := state.ShoreSupplies["A|3162"]; got < 40 {
		t.Fatalf("关岛累计只卸下 %d 点，没到 40", got)
	}
	for _, objective := range state.Objectives {
		if objective.Kind == ObjectiveSupplies && objective.Coord == "3162" {
			if !objectiveCompleted(state, "A", objective) {
				t.Fatalf("关岛卸到 %d 点了，目标仍未完成", state.ShoreSupplies["A|3162"])
			}
		}
	}
}

func factionFleetSize(state State, fleetID string) int {
	count := 0
	for _, unit := range state.Units {
		if unit.FleetID == fleetID {
			count++
		}
	}
	return count
}

func firstUnitOfFleet(state State, fleetID string) string {
	for id, unit := range state.Units {
		if unit.FleetID == fleetID {
			return id
		}
	}
	return ""
}

// TF58.3 是六艘独立级轻航母：独立、普林斯顿、贝劳伍德、考彭斯、蒙特雷、兰利。
// 每艘 7 个 F6F + 2 个 TBF，队里另有 12 艘弗莱彻级。
func TestMarianasLightCarrierGroup(t *testing.T) {
	scenario, gameMap, catalog, err := LoadScenario("../../content", "_marianas")
	if err != nil {
		t.Fatalf("加载剧本失败：%v", err)
	}
	state, err := NewState(scenario, gameMap, catalog, 42)
	if err != nil {
		t.Fatalf("建局失败：%v", err)
	}
	want := map[string]bool{"独立": true, "普林斯顿": true, "贝劳伍德": true, "考彭斯": true, "蒙特雷": true, "兰利": true}
	found := map[string]bool{}
	cvl, dd := 0, 0
	for _, unit := range state.Units {
		if unit.FleetID != "TF58.3" {
			continue
		}
		switch unit.Type {
		case "CVL":
			cvl++
			found[unit.Name] = true
		case "DD":
			dd++
		}
	}
	if cvl != 6 || dd != 12 {
		t.Fatalf("TF58.3 编成 %d 轻航母 + %d 驱逐，期望 6 + 12", cvl, dd)
	}
	for name := range want {
		if !found[name] {
			t.Fatalf("TF58.3 缺少 %s", name)
		}
	}
	for _, unit := range state.Units {
		if unit.FleetID != "TF58.3" || unit.Type != "CVL" {
			continue
		}
		if unit.Strength != 2 || unit.MaxStrength != 2 || unit.Card.DamageControl != 2 || unit.Card.HeavyAA != 6 || unit.Card.LightAA != 12 {
			t.Fatalf("%s 生命/损管/防空 %d/%d/%.0f/%.0f，期望 2/2/6/12", unit.Name, unit.Strength, unit.Card.DamageControl, unit.Card.HeavyAA, unit.Card.LightAA)
		}
		if unit.Card.HangarCapacity != 9 || unit.Card.Aircraft != 9 {
			t.Fatalf("%s 机库 %d/%d，期望 9/9", unit.Name, unit.Card.Aircraft, unit.Card.HangarCapacity)
		}
	}
}

func TestMarianasCarriersHaveNoGuns(t *testing.T) {
	scenario, gameMap, catalog, err := LoadScenario("../../content", "_marianas")
	if err != nil {
		t.Fatalf("加载剧本失败：%v", err)
	}
	state, err := NewState(scenario, gameMap, catalog, 42)
	if err != nil {
		t.Fatalf("建局失败：%v", err)
	}
	for _, unit := range state.Units {
		if unit.Type != "CV" && unit.Type != "CVL" && unit.Type != "CVE" {
			continue
		}
		if unit.Card.MainGunCount != 0 || unit.Card.Gunnery != 0 {
			t.Fatalf("%s 主炮/炮击 %d/%d，期望 0/0", unit.Name, unit.Card.MainGunCount, unit.Card.Gunnery)
		}
	}
}

func TestMarianasLandingVPTransfersInRealTime(t *testing.T) {
	scenario, gameMap, catalog, err := LoadScenario("../../content", "_marianas")
	if err != nil {
		t.Fatalf("加载剧本失败：%v", err)
	}
	state, err := NewState(scenario, gameMap, catalog, 42)
	if err != nil {
		t.Fatalf("建局失败：%v", err)
	}
	for _, objective := range state.Objectives {
		if objective.Kind == ObjectiveSupplies && (objective.Points != 40 || objective.PenaltyVP != 40 || objective.ContestedVP || objective.BonusVP) {
			t.Fatalf("三岛必须使用40点初始持有分并保留战略胜利限制：%+v", objective)
		}
	}
	expect := func(wantA, wantB float64) {
		t.Helper()
		if got := VictoryPoints(state); got["A"] != wantA || got["B"] != wantB {
			t.Fatalf("实时VP应为 %.1f:%.1f，实际 %v", wantA, wantB, got)
		}
		if got := FinalVictoryPoints(state); got["A"] != wantA || got["B"] != wantB {
			t.Fatalf("终局不应重复计算三岛VP，期望 %.1f:%.1f，实际 %v", wantA, wantB, got)
		}
	}
	state.ShoreSupplies = map[string]int{}
	expect(0, 120)
	breakdown := ScoreBreakdown(state)
	if len(breakdown["B"]) != 3 {
		t.Fatalf("观战明细初始应显示日军持有三岛各40分：%+v", breakdown)
	}
	for _, line := range breakdown["B"] {
		if line.Kind != "supply" || line.Points != 40 {
			t.Fatalf("三岛初始持有分明细错误：%+v", line)
		}
	}
	state.ShoreSupplies["A|2763"] = 40
	expect(40, 80)
	state.ShoreSupplies["A|2863"] = 48
	state.ShoreSupplies["A|3162"] = 54
	expect(120, 0)
	if !factionCompletedSupplyObjective(state, "A") {
		t.Fatal("完成全部三岛后仍应满足美军战略胜利条件")
	}
	state.ShoreSupplies["A|2863"] = 39
	expect(80, 40)
	if factionCompletedSupplyObjective(state, "A") {
		t.Fatal("任意一岛被打回40以下后应恢复战略胜利限制")
	}
}
