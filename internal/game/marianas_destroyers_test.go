package game

import "testing"

func TestMarianasUSFleetsHaveTwelveDestroyers(t *testing.T) {
	scenario, gameMap, catalog, err := LoadScenario("../../content", "_marianas")
	if err != nil {
		t.Fatalf("加载剧本失败：%v", err)
	}
	state, err := NewState(scenario, gameMap, catalog, 42)
	if err != nil {
		t.Fatalf("建局失败：%v", err)
	}

	counts := map[string]int{}
	for _, unit := range state.Units {
		if unit.Faction == "A" && unit.Type == "DD" {
			counts[FleetKey(unit)]++
		}
	}
	fleets := []string{"TF58.1", "TF58.2", "TF58.3", "TF52", "CVE1", "CVE2", "CVE3", "CVE4", "TRN1", "TRN2", "TRN3"}
	if len(counts) != len(fleets) {
		t.Fatalf("美军驱逐舰分布在 %d 支舰队，期望 %d 支：%v", len(counts), len(fleets), counts)
	}
	for _, fleet := range fleets {
		if counts[fleet] != 12 {
			t.Errorf("%s 有 %d 艘驱逐舰，期望 12 艘", fleet, counts[fleet])
		}
	}
}
