package game

import "testing"

func TestCoralAndSymmetricAircraftBaseRanges(t *testing.T) {
	for _, scenarioID := range []string{"_coral_real"} {
		_, _, catalog, err := LoadScenario("../../content", scenarioID)
		if err != nil {
			t.Fatalf("加载%s失败：%v", scenarioID, err)
		}
		ranges := map[string]int{}
		for _, aircraft := range catalog.Air {
			if aircraft.Faction == "A" && (aircraft.ID == "fighter" || aircraft.ID == "dive_bomber" || aircraft.ID == "torpedo_bomber") {
				ranges[aircraft.ID] = aircraft.Range
			}
		}
		if ranges["fighter"] != 13 {
			t.Errorf("%s 的 F4F 基础航程为 %d，期望 13", scenarioID, ranges["fighter"])
		}
		if ranges["dive_bomber"] != 14 {
			t.Errorf("%s 的 SBD 基础航程为 %d，期望 14", scenarioID, ranges["dive_bomber"])
		}
		if ranges["torpedo_bomber"] != 9 {
			t.Errorf("%s 的 TBD 基础航程为 %d，期望 9", scenarioID, ranges["torpedo_bomber"])
		}
	}
	for _, tc := range []struct {
		scenario string
		id       string
		want     int
	}{
		{"_midway", "fighter", 13},
		{"_midway", "f4f3", 13},
		{"_midway", "dive_bomber", 14},
		{"_midway", "sbd2", 14},
		{"_santa_cruz", "fighter", 13},
		{"_santa_cruz", "dive_bomber", 14},
		{"_marianas_historical", "sbd5", 14},
		{"_symmetric", "f6f", 15},
		{"_symmetric", "sb2c", 14},
		{"_symmetric", "sbd5", 14},
		{"_symmetric", "tbf", 14},
	} {
		_, _, catalog, err := LoadScenario("../../content", tc.scenario)
		if err != nil {
			t.Fatalf("加载%s失败：%v", tc.scenario, err)
		}
		found := false
		for _, aircraft := range catalog.Air {
			if aircraft.Faction == "A" && aircraft.ID == tc.id {
				found = true
				if aircraft.Range != tc.want {
					t.Errorf("%s 的 %s(%s) 基础航程为 %d，期望 %d", tc.scenario, aircraft.Model, tc.id, aircraft.Range, tc.want)
				}
			}
		}
		if !found {
			t.Errorf("%s 缺少美军机种 %s", tc.scenario, tc.id)
		}
	}
}
