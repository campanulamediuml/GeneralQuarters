package game

import "testing"

// 熟练度写在机场算子 ID 里：机种定义按 "-" 分段解析，熟练度也是一段。
func TestPilotSkillFromID(t *testing.T) {
	cases := map[string]string{
		"af-b-yap-a6m5-rookie-1":   PilotRookie,
		"af-b-saipan-a6m5-3":       PilotRegular,
		"af-b-rota-a6m5-veteran-2": PilotVeteran,
		"af-b-guam-p1y-ace-7":      PilotAce,
	}
	for id, want := range cases {
		if got := pilotSkillFromID(id); got != want {
			t.Fatalf("%s 熟练度应为 %s，实际 %s", id, want, got)
		}
	}
}

// 熟练度不改卡面数值，只在 50% 触发后移动统一七档表。
func TestPilotDiceAdvantageTiers(t *testing.T) {
	cases := map[string]struct {
		level int
		label string
	}{
		PilotRookie:  {-1, "50% 触发：降 1 档"},
		PilotRegular: {0, "不变"},
		PilotVeteran: {1, "50% 触发：升 1 档"},
		PilotAce:     {2, "50% 触发：升 2 档"},
	}
	for skill, want := range cases {
		if got := PilotDiceAdvantage(skill); got != want.level {
			t.Fatalf("%s 骰子档位应为 %d，实际 %d", skill, want.level, got)
		}
		if got := PilotAdvantageLabel(skill); got != want.label {
			t.Fatalf("%s 档位名应为 %s，实际 %s", skill, want.label, got)
		}
	}
	// 认不出来的写法按普通。
	if got := PilotDiceAdvantage("weird"); got != 0 {
		t.Fatalf("未知熟练度应按普通，实际 %d", got)
	}
}

func TestPilotSkillLabels(t *testing.T) {
	labels := map[string]string{
		PilotRookie:  "新手",
		PilotRegular: "普通",
		PilotVeteran: "老兵",
		PilotAce:     "精锐",
	}
	for skill, want := range labels {
		if got := PilotSkillLabel(skill); got != want {
			t.Errorf("%s 应显示为%s，实际%s", skill, want, got)
		}
	}
	if got := NormalizePilotSkill("精锐"); got != PilotAce {
		t.Errorf("新称谓应解析为ace，实际%s", got)
	}
	if got := NormalizePilotSkill("王牌"); got != PilotAce {
		t.Errorf("旧称谓仍应兼容解析为ace，实际%s", got)
	}
}

// 部署时把熟练度落到算子上：同一机型的不同熟练度卡面数值一样，
// 但 Skill 字段必须能投影出去，前端角标和临场判定都要认它。
func TestDeploymentAppliesPilotSkill(t *testing.T) {
	scenario := ScenarioDefinition{
		ID: "t", Version: 1, Units: "t",
		DeployZones: []DeployZone{{Faction: "A", Anchor: "0303", Radius: 2}},
		Deployments: []Deployment{{ID: "cv1", Faction: "A", Name: "航母", FleetID: "F", FleetName: "F", Ship: "cv"}},
		AirDeployments: []AirDeployment{
			{ID: "vet", Unit: "fighter", Carrier: "cv1", Skill: "veteran"},
			{ID: "rook", Unit: "fighter", Carrier: "cv1", Skill: "rookie"},
			{ID: "plain", Unit: "fighter", Carrier: "cv1"},
		},
	}
	gameMap := MapDefinition{ID: "t", Version: 1, Rows: 6, Cols: 6}
	catalog := UnitCatalog{Version: 1,
		Units: []UnitDefinition{{ID: "cv", Faction: "A", Type: "CV", Name: "航母", Strength: 4,
			Card: ShipCard{HangarCapacity: 10, DeckCapacity: 4, ElevatorCount: 1}}},
		Air: []AircraftDefinition{{ID: "fighter", Faction: "A", Name: "战斗机", Model: "F6F", Kind: "fighter", Strength: 2, Range: 10, AirCombat: 4}},
	}
	state, err := NewState(scenario, gameMap, catalog, 7)
	if err != nil {
		t.Fatalf("建状态失败：%v", err)
	}
	vet, rook, plain := state.Aircraft["vet"], state.Aircraft["rook"], state.Aircraft["plain"]
	if vet == nil || rook == nil || plain == nil {
		t.Fatal("熟练度部署没有生成算子")
	}
	if vet.Skill != PilotVeteran || vet.AirCombat != 4 {
		t.Fatalf("老兵卡面空战值仍是机型原值 4，实际 %s/%d", vet.Skill, vet.AirCombat)
	}
	if rook.Skill != PilotRookie || rook.AirCombat != 4 {
		t.Fatalf("新手卡面空战值仍是机型原值 4，实际 %s/%d", rook.Skill, rook.AirCombat)
	}
	if plain.Skill != PilotRegular || plain.AirCombat != 4 {
		t.Fatalf("缺省应是普通 4 空战，实际 %s/%d", plain.Skill, plain.AirCombat)
	}
	if PilotDiceAdvantage(vet.Skill) != 1 || PilotDiceAdvantage(rook.Skill) != -1 {
		t.Fatal("老兵/新手的骰子档位没有拉开")
	}
}
