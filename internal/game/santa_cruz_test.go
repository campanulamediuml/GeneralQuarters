package game

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSantaCruzScenarioLoadsAndMatchesSpec(t *testing.T) {
	scenario, gameMap, catalog, err := LoadScenario("../../content", "_santa_cruz")
	if err != nil {
		t.Fatalf("加载圣克鲁斯剧本失败：%v", err)
	}
	if gameMap.Cols != 63 || gameMap.Rows != 77 {
		t.Fatalf("地图尺寸应为 63×77，实际 %d×%d", gameMap.Cols, gameMap.Rows)
	}
	if scenario.DayHours != 0 {
		t.Fatalf("应以 00:00 开局，实际 day_hours=%.1f", scenario.DayHours)
	}

	state, err := NewState(scenario, gameMap, catalog, 1026)
	if err != nil {
		t.Fatalf("建局失败：%v", err)
	}
	if state.Phase != PhaseDeploy {
		t.Fatalf("配置了 deploy_zones 应进入部署阶段，实际 %s", state.Phase)
	}

	// 检查全部舰船与飞机图片路径存在且防空为整数
	for _, unit := range state.Units {
		if unit.Card.Picture == "" {
			t.Fatalf("%s 缺少剪影图", unit.Name)
		}
		if _, err := os.Stat(filepath.Join("../../content", unit.Card.Picture)); err != nil {
			t.Fatalf("%s 剪影图不存在：%s", unit.Name, unit.Card.Picture)
		}
		if unit.Card.HeavyAA != float64(int(unit.Card.HeavyAA)) || unit.Card.LightAA != float64(int(unit.Card.LightAA)) {
			t.Fatalf("%s 防空应为整数：%v / %v", unit.Name, unit.Card.HeavyAA, unit.Card.LightAA)
		}
	}

	// 近藤本队带 110 点燃料进场，但可在锚地/油轮补到 400；共用船卡和同部署区的第二航空战队不受影响。
	kondoShips := 0
	for _, unit := range state.Units {
		if unit.FleetID == "KONDO" {
			kondoShips++
			if unit.Card.FuelCapacity != 400 || unit.Fuel != 110 {
				t.Fatalf("近藤舰队 %s 应为 110/400 点燃料，实际 %d/%d", unit.Name, unit.Fuel, unit.Card.FuelCapacity)
			}
		}
		if unit.FleetID == "CARVDIV2" && (unit.Card.FuelCapacity != 0 || unit.Fuel != 0) {
			t.Fatalf("第二航空战队不应跟着近藤本队限制燃料：%+v", unit)
		}
	}
	if kondoShips != 15 {
		t.Fatalf("近藤本队应为 15 艘，实际 %d", kondoShips)
	}

	// 核对机场岸炮：按 1942 年 10 月各基地史实配置门数与口径，塔萨法隆加及水上飞机基地为 0
	wantCoastal := map[string]struct {
		count     int
		caliber   float64
		fortified bool
	}{
		"af-b-rabaul":            {10, 8, true},
		"af-b-buka":              {4, 5.5, false},
		"af-a-henderson":         {4, 5, false},
		"af-a-espiritu-santo":    {8, 6, false},
		"af-a-efate":             {4, 6, false},
		"af-a-fiji":              {6, 6, false},
		"af-a-noumea":            {10, 8, true},
		"af-a-plaine-des-gaiacs": {4, 6, false},
	}
	for id, af := range state.Airfields {
		want := wantCoastal[id]
		if af.Coastal != want.count || af.CoastalCaliber != want.caliber || af.CoastalFortified != want.fortified {
			t.Fatalf("机场 %s(%s) 岸炮应为 %d-%g″(fortified=%v)，实际 %d-%g″(fortified=%v)", af.Name, id, want.count, want.caliber, want.fortified, af.Coastal, af.CoastalCaliber, af.CoastalFortified)
		}
	}
	if tas := state.Airfields["af-b-tassafaronga"]; tas == nil || tas.Coord != "3624" || tas.Runways != 0 {
		t.Fatalf("塔萨法隆加配置错误：%+v", tas)
	}

	// 核对三支固定美军编队的位置与关键属性
	checkUnit := func(id, coord string, hp, dc, cargo int, haa, laa float64, sr, ar, fc bool) {
		t.Helper()
		u := state.Units[id]
		if u == nil {
			t.Fatalf("缺少舰船 %s", id)
		}
		if u.Coord != coord || u.Strength != hp || u.Card.DamageControl != dc || u.Card.Cargo != cargo ||
			u.Card.HeavyAA != haa || u.Card.LightAA != laa ||
			u.Card.SurfaceRadar != sr || u.Card.AirRadar != ar || hasFireControlRadar(u) != fc {
			t.Fatalf("%s 属性不符：coord=%s hp=%d dc=%d cargo=%d aa=%.0f/%.0f radar=%v/%v/%v",
				u.Name, u.Coord, u.Strength, u.Card.DamageControl, u.Card.Cargo, u.Card.HeavyAA, u.Card.LightAA,
				u.Card.SurfaceRadar, u.Card.AirRadar, hasFireControlRadar(u))
		}
	}
	checkUnit("a-cve-copahee", "4527", 2, 1, 0, 0, 5, true, true, false)
	checkUnit("a-dd-fletcher", "4527", 1, 2, 0, 4, 4, true, true, true)
	checkUnit("a-dd-obannon", "4527", 1, 2, 0, 4, 4, true, true, true)

	checkUnit("a-dd-mcfarland", "4629", 1, 1, 1, 2, 2, false, false, false)
	checkUnit("a-dd-grayson", "4629", 1, 1, 1, 2, 2, false, true, false)
	checkUnit("a-ap-alchiba", "4629", 2, 0, 6, 1, 8, false, false, false)

	checkUnit("a-dd-meredith", "5441", 1, 1, 0, 2, 2, false, false, false)
	checkUnit("a-dd-nicholas", "5441", 1, 2, 0, 4, 4, true, true, true)
	checkUnit("a-ap-viro", "5441", 2, 0, 6, 1, 8, false, false, false)

	// 核对日军两支增援船队：瓜岛附近东京快车（3118）与拉包尔慢速运输队（2309）
	checkUnit("b-cl-sendai", "3118", 2, 2, 0, 2, 4, false, false, false)
	checkUnit("b-cl-yura", "3118", 2, 2, 0, 2, 4, false, false, false)
	checkUnit("b-dd-yudachi", "3118", 1, 1, 1, 2, 2, false, false, false)
	checkUnit("b-dd-shirayuki", "2309", 1, 1, 0, 2, 2, false, false, false)
	checkUnit("b-ap-azumasan", "2309", 2, 0, 6, 0, 2, false, false, false)

	// 核对近藤前进部队对空雷达：金刚、爱宕、高雄、妙高、摩耶有对空雷达；榛名、比睿、雾岛无
	for _, id := range []string{"b-bc-kongo", "b-ca-atago", "b-ca-takao", "b-ca-myoko", "b-ca-maya"} {
		u := state.Units[id]
		if u == nil || !u.Card.AirRadar || u.Card.SurfaceRadar {
			t.Fatalf("%s 应仅有对空雷达：air=%v surface=%v", id, u != nil && u.Card.AirRadar, u != nil && u.Card.SurfaceRadar)
		}
	}
	for _, id := range []string{"b-bc-haruna", "b-bc-hiei", "b-bc-kirishima"} {
		u := state.Units[id]
		if u == nil || u.Card.AirRadar {
			t.Fatalf("%s 不应有对空雷达", id)
		}
	}

	// 核对恩德尼与图拉吉各配 2 个 SOC 海鸥
	socCounts := map[string]int{}
	for _, ac := range state.GroundAir {
		if ac.DefinitionID == "soc" {
			socCounts[ac.AirfieldID]++
		}
	}
	if socCounts["af-a-ndeni"] != 2 || socCounts["af-a-tulagi"] != 2 {
		t.Fatalf("恩德尼与图拉吉应各配 2 SOC，实际 %+v", socCounts)
	}

	// 核对日军两个部署区已北移至 0919 / 1329
	anchors := map[string]string{}
	for _, zone := range scenario.DeployZones {
		anchors[zone.Group] = zone.Anchor
	}
	if anchors["kondo"] != "0919" || anchors["nagumo"] != "1329" {
		t.Fatalf("日军部署区锚点错误：%+v", anchors)
	}

	// 核对可部署潜艇数量：美军 12，日军 18
	subCounts := map[string]int{}
	for _, sub := range state.Submarines {
		if !sub.Reserve {
			subCounts[sub.Faction]++
		}
	}
	if subCounts["A"] != 12 || subCounts["B"] != 18 {
		t.Fatalf("可部署潜艇数量应为 A=12 / B=18，实际 %+v", subCounts)
	}

	// 核对补给基地与每单位 1 VP
	if !isSupplyBase(state, "A", "3725") || !isSupplyBase(state, "B", "3624") {
		t.Fatalf("补给基地配置错误：%+v", state.SupplyBases)
	}
	state.ShoreSupplies = map[string]int{"A|3725": 4, "B|3624": 3}
	vp := VictoryPoints(state)
	if vp["A"] != 4 || vp["B"] != 3 {
		t.Fatalf("每单位 1 VP 计分错误：%+v", vp)
	}
	if got := AircraftLossVictoryPoints(state, "B"); got != 0.5 {
		t.Fatalf("圣克鲁斯日军航空算子损失应记 0.5 VP，实际 %v", got)
	}
	if got := AircraftLossVictoryPoints(state, "A"); got != 0.25 {
		t.Fatalf("圣克鲁斯美军航空算子损失应仍记 0.25 VP，实际 %v", got)
	}
	state.Losses = map[string]*LossLedger{
		"A": {AircraftTotal: 4},
		"B": {AircraftTotal: 6},
	}
	vp = VictoryPoints(state)
	if vp["A"] != 7 || vp["B"] != 4 {
		t.Fatalf("含日军 0.5 航空战损的 VP 错误：%+v（期望 A=4+6*0.5=7, B=3+4*0.25=4）", vp)
	}
}

func TestSantaCruzCopaheeTransferStaysVisibleAfterLaunch(t *testing.T) {
	scenario, gameMap, catalog, err := LoadScenario("../../content", "_santa_cruz")
	if err != nil {
		t.Fatal(err)
	}
	state, err := NewState(scenario, gameMap, catalog, 42)
	if err != nil {
		t.Fatal(err)
	}
	carrier := state.Units["a-cve-copahee"]
	plane := state.Aircraft["a-cve-copahee-fighter-5"]
	if carrier == nil || plane == nil {
		t.Fatal("缺少科波西或其 F4F")
	}
	plane.Status = "ready"
	plane.TaskID = "copahee-henderson-transfer"
	plane.TaskKind = "transfer"
	plane.TargetCoord = "3725"
	applyLoadoutChoice(plane, LoadoutTank)
	launchAirTask(&state, []*AirUnit{plane})
	closeFinishedTasks(&state)
	if plane.TaskID != "copahee-henderson-transfer" || plane.TaskKind != "transfer" {
		t.Fatalf("转场起飞后任务被提前关闭：task=%q kind=%q", plane.TaskID, plane.TaskKind)
	}
	assertVisible := func(wantCoord string) {
		t.Helper()
		for _, task := range VisibleAviation(state, "A").Tasks {
			if task.ID != plane.TaskID {
				continue
			}
			if task.Kind != "transfer" || task.AirborneCount != 1 || task.CurrentCoord != wantCoord || task.TargetCoord != "3725" {
				t.Fatalf("科波西转场地图投影错误：%+v", task)
			}
			return
		}
		t.Fatal("科波西转场编队没有出现在地图航空投影中")
	}
	assertVisible(carrier.Coord)
	advanceTransfer(&state, plane)
	closeFinishedTasks(&state)
	if plane.Coord == carrier.Coord {
		t.Fatal("转场飞机没有向亨德森逐格飞行")
	}
	assertVisible(plane.Coord)
}
