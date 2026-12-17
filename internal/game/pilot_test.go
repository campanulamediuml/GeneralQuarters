package game

import (
	"math"
	"testing"
)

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

// 熟练度不改卡面数值或骰子档位，只在 50% 触发后乘本次攻击命中率。
func TestPilotAttackMultipliers(t *testing.T) {
	cases := map[string]struct {
		multiplier float64
		label      string
	}{
		PilotRookie:  {0.8, "50% 触发：命中 ×0.8"},
		PilotRegular: {1, "50% 触发：命中 ×1"},
		PilotVeteran: {1.25, "50% 触发：命中 ×1.25"},
		PilotAce:     {1.5, "50% 触发：命中 ×1.5"},
	}
	for skill, want := range cases {
		if got := PilotAttackMultiplier(skill); got != want.multiplier {
			t.Fatalf("%s 命中系数应为 %.2f，实际 %.2f", skill, want.multiplier, got)
		}
		if got := PilotAttackLabel(skill); got != want.label {
			t.Fatalf("%s 系数名应为 %s，实际 %s", skill, want.label, got)
		}
	}
	if got := PilotAttackMultiplier("weird"); got != 1 {
		t.Fatalf("未知熟练度应按普通，实际 %.2f", got)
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
func TestPilotReconMultiplierAppliesToDiscoveryAndTracking(t *testing.T) {
	state := State{Year: 1944, Doctrines: map[string]string{"B": "japan"}, Map: MapDefinition{Rows: 5, Cols: 5}}
	members := []Unit{{ID: "dd", Faction: "A", FleetID: "F", Type: "DD", Coord: "0104"}}
	carrier := &AirUnit{AircraftState: AircraftState{Faction: "B", OriginCoord: "0101", SectorWidth: 60}}
	ground := &AirfieldAirUnit{AircraftState: AircraftState{Faction: "B", OriginCoord: "0101", SectorWidth: 60}}
	carrierBase := reconDetectionChance(state, carrier, members)
	groundBase := groundReconChance(state, ground, members)
	carrierTrackingBase := trackingReconChance(state, carrier, members)
	groundTrackingBase := trackingReconChance(state, ground, members)
	for _, test := range []struct {
		skill string
		want  float64
	}{{PilotRookie, 0.8}, {PilotRegular, 1}, {PilotVeteran, 1.25}, {PilotAce, 1.5}} {
		if got := PilotReconMultiplier(test.skill); got != test.want {
			t.Fatalf("%s 侦察倍率应为 %.2f，实际 %.2f", test.skill, test.want, got)
		}
		carrier.Skill, ground.Skill = test.skill, test.skill
		checks := []struct {
			name      string
			got, base float64
		}{
			{"舰载发现", reconDetectionChance(state, carrier, members), carrierBase},
			{"陆基发现", groundReconChance(state, ground, members), groundBase},
			{"舰载跟踪", trackingReconChance(state, carrier, members), carrierTrackingBase},
			{"陆基跟踪", trackingReconChance(state, ground, members), groundTrackingBase},
		}
		for _, check := range checks {
			if want := check.base * test.want; math.Abs(check.got-want) > 1e-9 {
				t.Fatalf("%s %s最终成功率应为 %.3f，实际 %.3f", test.skill, check.name, want, check.got)
			}
		}
	}
	if got := pilotReconChance(90, PilotAce); got != 100 {
		t.Fatalf("精锐倍率后仍应封顶 100%%，实际 %.1f", got)
	}
	if got := pilotReconChance(-5, PilotRookie); got != 0 {
		t.Fatalf("负成功率应归零，实际 %.1f", got)
	}
}

func TestPilotReconMultiplierAppliesToAirfieldDiscovery(t *testing.T) {
	for seed := uint64(1); seed <= 1024; seed++ {
		probe := seed
		roll := probabilityRoll(&probe)
		if roll < 24 || roll >= 30 {
			continue
		}
		discovered := func(skill string) bool {
			airfield := &Airfield{ID: "af-a", Faction: "A", Coord: "0202", Name: "敌方机场"}
			state := State{RNGState: seed, Airfields: map[string]*Airfield{airfield.ID: airfield}}
			aircraft := &AirfieldAirUnit{AircraftState: AircraftState{Faction: "B", Skill: skill}}
			discoverEnemyAirfieldsAt(&state, aircraft, []string{airfield.Coord})
			return state.AirfieldContacts["B"][airfield.ID] != nil
		}
		if discovered(PilotRookie) || !discovered(PilotRegular) {
			t.Fatalf("机场发现骰值 %.2f：新手 30%%×0.8 应失败，普通 30%% 应成功", roll)
		}
		return
	}
	t.Fatal("找不到位于 24%–30% 的机场发现测试骰值")
}

func TestDogfightPilotSkillAffectsCarrierAndGround(t *testing.T) {
	previous := pilotTriggerRate
	pilotTriggerRate = 100
	t.Cleanup(func() { pilotTriggerRate = previous })
	const runs = 2000
	hitRates := map[string]float64{}
	for _, skill := range []string{PilotRookie, PilotRegular, PilotVeteran, PilotAce} {
		hitsBySource := map[string]int{}
		for _, source := range []string{"carrier", "ground"} {
			for seed := uint64(1); seed <= runs; seed++ {
				state := State{RNGState: seed, Year: 1944, Doctrines: map[string]string{"A": "us", "B": "japan"}, Aircraft: map[string]*AirUnit{}}
				attacker := &AirUnit{AircraftState: AircraftState{ID: "attacker", Faction: "A", Kind: "dive_bomber", Status: "attack", TaskID: "strike", Skill: skill, AirCombat: 3, Strength: 2}}
				if source == "ground" {
					ground := &AirfieldAirUnit{AircraftState: attacker.AircraftState, AirfieldID: "af-a"}
					projected := groundAirUnit(state, ground)
					attacker = &projected
				}
				defender := &AirUnit{AircraftState: AircraftState{ID: "defender", Faction: "B", Kind: "dive_bomber", Status: "cap", TaskID: "cap", Skill: PilotRegular, AirCombat: 2, Strength: 2}}
				state.Aircraft[attacker.ID] = attacker
				state.Aircraft[defender.ID] = defender
				resolveWithdrawalDogfight(&state, []*AirUnit{attacker}, []*AirUnit{defender}, &AirCombatReport{})
				if target := state.Aircraft[defender.ID]; target == nil || target.Returning {
					hitsBySource[source]++
				}
			}
		}
		if hitsBySource["carrier"] != hitsBySource["ground"] {
			t.Fatalf("%s 的舰载与陆基空战结果应一致：舰载命中 %d，陆基命中 %d", skill, hitsBySource["carrier"], hitsBySource["ground"])
		}
		hitRates[skill] = 100 * float64(hitsBySource["carrier"]) / runs
	}
	if !(hitRates[PilotRookie] < hitRates[PilotRegular] && hitRates[PilotRegular] < hitRates[PilotVeteran] && hitRates[PilotVeteran] < hitRates[PilotAce]) {
		t.Fatalf("新空战应体现新手＜普通＜老兵＜精锐：%v", hitRates)
	}
	t.Logf("舰载与陆基一致的有效命中率：新手 %.1f%%，普通 %.1f%%，老兵 %.1f%%，精锐 %.1f%%",
		hitRates[PilotRookie], hitRates[PilotRegular], hitRates[PilotVeteran], hitRates[PilotAce])
}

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
	if PilotAttackMultiplier(vet.Skill) != 1.25 || PilotAttackMultiplier(rook.Skill) != 0.8 {
		t.Fatal("老兵/新手的攻击命中系数没有拉开")
	}
}
