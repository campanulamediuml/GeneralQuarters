package game

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestMarianasHistoricalPreservesMapDeploymentAndObjectives(t *testing.T) {
	base, baseMap, _, err := LoadScenario("../../content", "_marianas")
	if err != nil {
		t.Fatal(err)
	}
	scenario, gameMap, catalog, err := LoadScenario("../../content", "_marianas_historical")
	if err != nil {
		t.Fatal(err)
	}
	if scenario.Map != base.Map || !reflect.DeepEqual(gameMap, baseMap) {
		t.Fatal("历史编成必须沿用现有马里亚纳地图")
	}
	if !reflect.DeepEqual(scenario.DeployZones, base.DeployZones) {
		t.Fatalf("部署区发生变化：%+v", scenario.DeployZones)
	}
	if !reflect.DeepEqual(scenario.Objectives, base.Objectives) {
		t.Fatalf("胜利条件发生变化：%+v", scenario.Objectives)
	}
	if scenario.MaxTurns != base.MaxTurns || !reflect.DeepEqual(scenario.Timeline, base.Timeline) ||
		scenario.UnloadInterval != base.UnloadInterval || !reflect.DeepEqual(scenario.WithdrawDirections, base.WithdrawDirections) ||
		!reflect.DeepEqual(scenario.Submarines, base.Submarines) {
		t.Fatal("历史编成必须沿用回合、时间线、卸载、撤离与潜艇设置")
	}
	if _, err := NewState(scenario, gameMap, catalog, 42); err != nil {
		t.Fatalf("历史编成应能完整实例化：%v", err)
	}
}

func TestMarianasHistoricalOrderOfBattle(t *testing.T) {
	scenario, _, catalog, err := LoadScenario("../../content", "_marianas_historical")
	if err != nil {
		t.Fatal(err)
	}
	definitions := map[string]UnitDefinition{}
	for _, definition := range catalog.Units {
		definitions[definition.ID] = definition
	}
	fleetCounts := map[string]int{}
	fastCarrierTypes := map[string]int{}
	japaneseTypes := map[string]int{}
	supportTypes := map[string]int{}
	supportEscorts := 0
	names := map[string]string{}
	for _, deployment := range scenario.Deployments {
		definition := definitions[deployment.Ship]
		fleetCounts[deployment.FleetID]++
		names[deployment.Name] = deployment.FleetID
		switch deployment.FleetID {
		case "TF58.1", "TF58.2", "TF58.3", "TF58.4", "TF58.7":
			fastCarrierTypes[definition.Type]++
		}
		if deployment.Faction == "B" {
			japaneseTypes[definition.Type]++
		} else if !strings.HasPrefix(deployment.FleetID, "TF58") {
			if strings.HasPrefix(deployment.ID, "us-de-") {
				supportEscorts++
			} else {
				supportTypes[definition.Type]++
			}
		}
	}
	expectedFleets := map[string]int{
		"TF58.1": 23, "TF58.2": 20, "TF58.3": 22, "TF58.4": 21, "TF58.7": 24,
		"TF52": 31, "CVE1": 10, "CVE2": 11, "TRN1": 30, "TRN2": 29, "TRN3": 29,
		"TG3": 13, "TG2": 13, "TG4": 8, "TG5": 15,
	}
	if !reflect.DeepEqual(fleetCounts, expectedFleets) {
		t.Fatalf("舰队规模不符合历史编成：%+v", fleetCounts)
	}
	expectedFastCarrierTypes := map[string]int{"CV": 7, "CVL": 8, "BB": 7, "CA": 8, "CL": 13, "DD": 67}
	if !reflect.DeepEqual(fastCarrierTypes, expectedFastCarrierTypes) {
		t.Fatalf("TF58 舰种统计错误：%+v", fastCarrierTypes)
	}
	expectedJapaneseTypes := map[string]int{"CV": 5, "CVL": 4, "BB": 3, "BC": 2, "CA": 11, "CL": 2, "DD": 22}
	if !reflect.DeepEqual(japaneseTypes, expectedJapaneseTypes) {
		t.Fatalf("日军舰种统计错误：%+v", japaneseTypes)
	}
	expectedSupportTypes := map[string]int{"BB": 7, "CA": 1, "CL": 2, "CVE": 9, "DD": 69, "TRS": 24}
	if !reflect.DeepEqual(supportTypes, expectedSupportTypes) || supportEscorts != 28 {
		t.Fatalf("登陆支援舰种统计错误：%+v，护航驱逐舰 %d", supportTypes, supportEscorts)
	}
	for name, fleetID := range map[string]string{
		"大黄蜂": "TF58.1", "约克城": "TF58.1", "贝劳伍德": "TF58.1", "巴丹": "TF58.1",
		"邦克山": "TF58.2", "黄蜂": "TF58.2", "卡伯特": "TF58.2", "蒙特雷": "TF58.2",
		"企业": "TF58.3", "列克星敦": "TF58.3", "圣哈辛托": "TF58.3", "普林斯顿": "TF58.3",
		"埃塞克斯": "TF58.4", "兰利": "TF58.4", "考彭斯": "TF58.4",
		"大凤": "TG3", "翔鹤": "TG3", "瑞鹤": "TG3", "隼鹰": "TG2", "飞鹰": "TG2", "龙凤": "TG2",
		"千岁": "TG4", "千代田": "TG4", "瑞凤": "TG4", "大和": "TG5", "武藏": "TG5", "长门": "TG2",
		"波特兰": "TF52", "火奴鲁鲁": "TF52", "圣路易斯": "TF52",
		"珊瑚海": "CVE2", "科雷希多": "CVE2", "厄文": "CVE1", "欧文": "TF58.2",
	} {
		if names[name] != fleetID {
			t.Errorf("%s 应属于 %s，实际 %s", name, fleetID, names[name])
		}
	}
	for _, name := range []string{"赤城", "加贺", "苍龙", "飞龙", "云龙", "天城", "葛城", "信浓", "陆奥", "伊势", "日向", "扶桑", "山城", "谷风", "水无月", "白露", "春云", "早波", "富兰克林", "汉考克", "马萨诸塞", "密西西比", "圣洛"} {
		if _, exists := names[name]; exists {
			t.Errorf("%s 不应出现在 1944 年 6 月 19 日历史编成", name)
		}
	}
}

func TestMarianasHistoricalCarrierAirGroups(t *testing.T) {
	scenario, _, catalog, err := LoadScenario("../../content", "_marianas_historical")
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]string{}
	for _, deployment := range scenario.Deployments {
		names[deployment.ID] = deployment.Name
	}
	counts := map[string]map[string]int{}
	skills := map[string]string{}
	for _, deployment := range scenario.AirDeployments {
		carrier := names[deployment.Carrier]
		if counts[carrier] == nil {
			counts[carrier] = map[string]int{}
		}
		counts[carrier][deployment.Unit]++
		skills[carrier] = deployment.Skill
	}
	for carrier, want := range map[string]int{"企业": 7, "列克星敦": 8, "约克城": 1} {
		if got := counts[carrier]["sbd5"]; got != want {
			t.Errorf("%s 的 SBD-5 算子应为 %d，实际 %d", carrier, want, got)
		}
	}
	for _, carrier := range []string{"千岁", "千代田", "瑞凤"} {
		if counts[carrier]["d4y"] != 0 || counts[carrier]["b5n2"] != 2 || counts[carrier]["b6n"] != 1 {
			t.Errorf("第3航空战队的机型配置错误：%s %+v", carrier, counts[carrier])
		}
		if skills[carrier] != "rookie" {
			t.Errorf("第634航空队应为新手，实际 %s", skills[carrier])
		}
	}
	for _, carrier := range []string{"大凤", "翔鹤", "瑞鹤"} {
		if skills[carrier] != "regular" {
			t.Errorf("第601航空队应为普通，实际 %s", skills[carrier])
		}
	}
	if counts["珊瑚海"]["fm2"] != 2 || counts["珊瑚海"]["sbd5"] != 1 || counts["珊瑚海"]["tbf"] != 4 {
		t.Errorf("珊瑚海航空队配置错误：%+v", counts["珊瑚海"])
	}
	if counts["科雷希多"]["fm2"] != 4 || counts["科雷希多"]["tbf"] != 3 {
		t.Errorf("科雷希多航空队配置错误：%+v", counts["科雷希多"])
	}
	if len(catalog.Air) != 23 {
		t.Fatalf("历史单位库应包含 SBD-5 与四种新增岸基机型，共 23 种飞机，实际 %d", len(catalog.Air))
	}
	for _, unit := range catalog.Units {
		if unit.ID != "us-cv-06" {
			continue
		}
		if unit.Card.Class != "埃塞克斯级" || unit.Picture != "misc/image/ship/library/USA_CV5_ship.png" {
			t.Errorf("列克星敦（CV-16）应使用埃塞克斯级卡面与素材：%+v", unit)
		}
	}
}

func TestMarianasHistoricalLandBasedAirGroups(t *testing.T) {
	scenario, gameMap, catalog, err := LoadScenario("../../content", "_marianas_historical")
	if err != nil {
		t.Fatal(err)
	}
	state, err := NewState(scenario, gameMap, catalog, 42)
	if err != nil {
		t.Fatal(err)
	}
	expected := map[string]map[string]int{
		"af-b-truk":   {"a6m22": 4, "a6m5": 2, "b5n2": 6, "d4y": 3, "g4m2": 2},
		"af-b-saipan": {"a6m5": 4, "a6m22": 2, "b5n2": 7, "g4m2": 2},
		"af-b-rota":   {"a6m22": 5, "a6m5": 4, "b5n2": 3},
		"af-b-guam":   {"a6m22": 9, "a6m5": 6, "b5n2": 2, "d3a1": 4},
		"af-b-tinian": {"a6m22": 4, "a6m5": 2, "d4y": 3, "b5n2": 5},
		"af-b-iwo":    {"a6m22": 3, "b5n2": 2, "d3a1": 4, "j2m": 2},
		"af-b-yap":    {"a6m2": 5, "ki43": 2, "p1y": 3, "ki51": 3},
	}
	for airfieldID, want := range expected {
		got := map[string]int{}
		for _, aircraft := range state.GroundAir {
			if aircraft.AirfieldID == airfieldID {
				got[aircraft.DefinitionID]++
				if (airfieldID == "af-b-rota" || airfieldID == "af-b-yap") && aircraft.Skill != PilotRookie {
					t.Errorf("%s 应保持新手熟练度，实际 %s", aircraft.ID, aircraft.Skill)
				}
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s 驻机错误：实际 %+v，期望 %+v", airfieldID, got, want)
		}
	}
	for _, airfield := range scenario.Airfields {
		if airfield.ID == "af-b-rota" && airfield.Type != AirfieldMedium {
			t.Errorf("罗塔配置 B5N 后应为中型机场，实际 %s", airfield.Type)
		}
	}
}

func TestMarianasHistoricalNewAircraftStatsAndPictures(t *testing.T) {
	_, _, catalog, err := LoadScenario("../../content", "_marianas_historical")
	if err != nil {
		t.Fatal(err)
	}
	type stats struct {
		strength, baseRange, airCombat, antiShip, antiGround int
		picture                                              string
	}
	expected := map[string]stats{
		"a6m22": {1, 22, 3, 0, 0, "misc/image/aircraft/a6m2.png"},
		"j2m":   {3, 17, 4, 0, 0, "misc/image/aircraft/j2m.png"},
		"ki43":  {1, 14, 3, 0, 0, "misc/image/aircraft/ki43.png"},
		"ki51":  {2, 9, 0, 1, 1, "misc/image/aircraft/ki51.png"},
	}
	for id, want := range expected {
		aircraft := catalogAirByID(t, catalog.Air, id)
		got := stats{aircraft.Strength, aircraft.Range, aircraft.AirCombat, aircraft.AntiShip, aircraft.AntiGround, aircraft.Picture}
		if got != want {
			t.Errorf("%s 数值或素材错误：实际 %+v，期望 %+v", id, got, want)
		}
		if _, err := os.Stat("../../content/" + aircraft.Picture); err != nil {
			t.Errorf("%s 素材不可读：%v", id, err)
		}
	}
}

func TestMarianasHistoricalShipRefits(t *testing.T) {
	_, _, catalog, err := LoadScenario("../../content", "_marianas_historical")
	if err != nil {
		t.Fatal(err)
	}
	expected := map[string]struct {
		class   string
		guns    int
		caliber float64
	}{
		"jp-ca-03": {class: "最上级（航空改装）", guns: 6, caliber: 8},
		"jp-ca-06": {class: "高雄级（防空改装）", guns: 8, caliber: 8},
		"jp-ca-08": {class: "最上级", guns: 10, caliber: 8},
		"jp-ca-09": {class: "最上级", guns: 10, caliber: 8},
		"jp-ca-10": {class: "利根级", guns: 8, caliber: 8},
		"jp-ca-11": {class: "利根级", guns: 8, caliber: 8},
		"jp-dd-01": {class: "朝潮级", guns: 4, caliber: 5},
		"jp-dd-02": {class: "阳炎级", guns: 4, caliber: 5},
		"jp-dd-12": {class: "夕云级", guns: 6, caliber: 5},
		"jp-dd-14": {class: "白露级", guns: 4, caliber: 5},
		"jp-dd-20": {class: "夕云级", guns: 6, caliber: 5},
		"us-bb-09": {class: "田纳西级", guns: 12, caliber: 14},
		"us-bb-10": {class: "科罗拉多级", guns: 8, caliber: 16},
		"us-ca-09": {class: "波特兰级", guns: 9, caliber: 8},
		"us-cl-01": {class: "亚特兰大级", guns: 16, caliber: 5},
		"us-cl-13": {class: "亚特兰大级", guns: 16, caliber: 5},
		"us-cl-14": {class: "布鲁克林级", guns: 15, caliber: 6},
		"us-cl-15": {class: "圣路易斯级", guns: 15, caliber: 6},
		"us-de-01": {class: "约翰·C·巴特勒级", guns: 3, caliber: 3},
	}
	for _, unit := range catalog.Units {
		want, ok := expected[unit.ID]
		if !ok {
			continue
		}
		if unit.Card.Class != want.class || unit.Card.MainGunCount != want.guns || unit.Card.MainGunCaliber != want.caliber {
			t.Errorf("%s 的历史卡面错误：%+v", unit.Name, unit.Card)
		}
		delete(expected, unit.ID)
	}
	if len(expected) != 0 {
		t.Errorf("缺少历史舰船定义：%+v", expected)
	}
}
