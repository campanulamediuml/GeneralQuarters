package game

import "testing"

func TestCoralAndSymmetricAircraftBaseRanges(t *testing.T) {
	for _, scenarioID := range []string{"_coral_real", "_symmetric"} {
		_, _, catalog, err := LoadScenario("../../content", scenarioID)
		if err != nil {
			t.Fatalf("加载%s失败：%v", scenarioID, err)
		}
		ranges := map[string]int{}
		for _, aircraft := range catalog.Air {
			if aircraft.Faction == "A" && (aircraft.ID == "fighter" || aircraft.ID == "torpedo_bomber") {
				ranges[aircraft.ID] = aircraft.Range
			}
		}
		if ranges["fighter"] != 15 {
			t.Errorf("%s 的 F4F 基础航程为 %d，期望 15", scenarioID, ranges["fighter"])
		}
		if ranges["torpedo_bomber"] != 9 {
			t.Errorf("%s 的 TBD 基础航程为 %d，期望 9", scenarioID, ranges["torpedo_bomber"])
		}
	}
}
