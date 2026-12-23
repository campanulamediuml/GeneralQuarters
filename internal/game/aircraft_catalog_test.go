package game

import "testing"

func TestAircraftCatalogUsesDefinitionsAndLoadoutRules(t *testing.T) {
	catalog, err := LoadAircraftCatalog("../../content")
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog) < 40 {
		t.Fatalf("飞机目录不完整：%d", len(catalog))
	}
	var f6f *AircraftCatalogEntry
	keys := map[string]bool{}
	pbyVariants := 0
	for index := range catalog {
		aircraft := &catalog[index]
		if keys[aircraft.Key] {
			t.Fatalf("目录 key 重复：%s", aircraft.Key)
		}
		keys[aircraft.Key] = true
		if aircraft.ID == "f6f" && aircraft.Faction == "A" {
			f6f = aircraft
		}
		if aircraft.ID == "pby" && aircraft.Faction == "A" {
			pbyVariants++
		}
	}
	if f6f == nil || f6f.Model != "F6F-5 地狱猫" || f6f.Strength != 3 || f6f.BaseRange != 15 || f6f.AirCombat != 5 {
		t.Fatalf("F6F 基础属性不正确：%+v", f6f)
	}
	loadouts := map[Loadout]AircraftLoadoutStats{}
	for _, loadout := range f6f.Loadouts {
		loadouts[loadout.ID] = loadout
	}
	if got := loadouts[LoadoutTank]; got.Range != 23 || got.AirCombat != 5 || got.AntiShip != 0 || got.AntiGround != 0 {
		t.Fatalf("F6F 副油箱属性不正确：%+v", got)
	}
	if got := loadouts[LoadoutBombTank]; got.Range != 20 || got.AntiShip != 1 || got.AntiGround != 1 {
		t.Fatalf("F6F 炸弹属性不正确：%+v", got)
	}
	if pbyVariants < 2 {
		t.Fatalf("同 ID 的剧本差异应保留为不同条目：%d", pbyVariants)
	}
}
