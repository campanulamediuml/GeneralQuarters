package game

import "testing"

func TestMarianasEscortCarrierAirGroups(t *testing.T) {
	scenario, gameMap, catalog, err := LoadScenario("../../content", "_marianas")
	if err != nil {
		t.Fatalf("加载剧本失败：%v", err)
	}
	state, err := NewState(scenario, gameMap, catalog, 42)
	if err != nil {
		t.Fatalf("建局失败：%v", err)
	}

	airGroups := map[string]map[string]int{}
	for _, aircraft := range state.Aircraft {
		carrier := state.Units[aircraft.CarrierID]
		if carrier == nil || carrier.Type != "CVE" {
			continue
		}
		if airGroups[carrier.ID] == nil {
			airGroups[carrier.ID] = map[string]int{}
		}
		airGroups[carrier.ID][aircraft.Kind]++
	}
	carriers := 0
	for _, carrier := range state.Units {
		if carrier.Type != "CVE" {
			continue
		}
		carriers++
		if carrier.Card.HangarCapacity != 7 || carrier.Card.Aircraft != 7 {
			t.Errorf("%s 机库/驻机为 %d/%d，期望 7/7", carrier.Name, carrier.Card.HangarCapacity, carrier.Card.Aircraft)
		}
		group := airGroups[carrier.ID]
		if group["fighter"] != 3 || group["torpedo_bomber"] != 4 {
			t.Errorf("%s 航空编成是 %d FM-2 + %d TBF，期望 3 + 4", carrier.Name, group["fighter"], group["torpedo_bomber"])
		}
	}
	if carriers != 16 {
		t.Fatalf("护航航母数量为 %d，期望 16", carriers)
	}
}
