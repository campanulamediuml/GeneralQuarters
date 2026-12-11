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

	// 核对机场岸炮：正规机场 8，亨德森 4，塔萨法隆加 0，水上飞机基地 0
	for id, af := range state.Airfields {
		wantCoastal := 8
		if id == "af-a-henderson" {
			wantCoastal = 4
		} else if id == "af-b-tassafaronga" || af.Type == AirfieldSeaplane {
			wantCoastal = 0
		}
		if af.Coastal != wantCoastal {
			t.Fatalf("机场 %s(%s) 岸炮应为 %d，实际 %d", af.Name, id, wantCoastal, af.Coastal)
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
}
