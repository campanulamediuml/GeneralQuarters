package game

import (
	"reflect"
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
		}
	}
	expectedFleets := map[string]int{
		"TF58.1": 23, "TF58.2": 20, "TF58.3": 22, "TF58.4": 21, "TF58.7": 24,
		"TF52": 19, "CVE1": 10, "CVE2": 9, "TRN1": 24, "TRN2": 24, "TRN3": 24,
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
	for name, fleetID := range map[string]string{
		"大黄蜂": "TF58.1", "约克城": "TF58.1", "贝劳伍德": "TF58.1", "巴丹": "TF58.1",
		"邦克山": "TF58.2", "黄蜂": "TF58.2", "卡伯特": "TF58.2", "蒙特雷": "TF58.2",
		"企业": "TF58.3", "列克星敦": "TF58.3", "圣哈辛托": "TF58.3", "普林斯顿": "TF58.3",
		"埃塞克斯": "TF58.4", "兰利": "TF58.4", "考彭斯": "TF58.4",
		"大凤": "TG3", "翔鹤": "TG3", "瑞鹤": "TG3", "隼鹰": "TG2", "飞鹰": "TG2", "龙凤": "TG2",
		"千岁": "TG4", "千代田": "TG4", "瑞凤": "TG4", "大和": "TG5", "武藏": "TG5", "长门": "TG2",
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
	if len(catalog.Air) != 19 {
		t.Fatalf("历史单位库应包含新增的 SBD-5，共 19 种飞机，实际 %d", len(catalog.Air))
	}
}
