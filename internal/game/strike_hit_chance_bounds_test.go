package game

import (
	"strings"
	"testing"
)

// 对舰投弹的命中率界限：鱼雷、炸弹的所有削减和加成做完之后最低 5%、最高 75%（规则书 11.5）。
// 极坏条件下各种投弹方式都降到下限 5%，不再出现 0%。
func TestStrikeHitChanceFloor(t *testing.T) {
	// 有 CAP 在场、降雨、攻击机混乱、目标是快速驱逐舰、轻防空 49（每满 7 点减 5%）
	rain := State{Map: MapDefinition{Rows: 4, Cols: 4, Cells: []MapCell{{Coord: "0202", Terrain: "sea", Weather: "rain"}}}}
	dd := &Unit{Type: "DD", Coord: "0202", Card: ShipCard{SpeedClass: "fast", LightAA: 49}}
	attackers := map[string]*AirUnit{
		"俯冲轰炸机挂炸弹":    {AircraftState: AircraftState{Kind: "dive_bomber", Loadout: LoadoutBomb, Damaged: true}, Confusion: true},
		"鱼雷机挂鱼雷":      {AircraftState: AircraftState{Kind: "torpedo_bomber", Loadout: LoadoutTorpedo, Damaged: true}, Confusion: true},
		"鱼雷机挂炸弹":      {AircraftState: AircraftState{Kind: "torpedo_bomber", Loadout: LoadoutBombTank, Damaged: true}, Confusion: true},
		"水平轰炸机挂炸弹":    {AircraftState: AircraftState{Kind: "level_bomber", Loadout: LoadoutBomb, Damaged: true}, Confusion: true},
		"战略轰炸机":       {AircraftState: AircraftState{Kind: "strategic_bomber", HighAltitudeBomber: true, Loadout: LoadoutBomb, Damaged: true}, Confusion: true},
		"战斗机挂炸弹（副油箱）": {AircraftState: AircraftState{Kind: "fighter", Loadout: LoadoutBombTank, Damaged: true}, Confusion: true},
	}
	for name, attacker := range attackers {
		if got := strikeHitChance(rain, attacker, dd, false, true); got != 5 {
			t.Errorf("%s 在极坏条件下应为下限 5%%，实际 %.1f%%", name, got)
		}
	}

	// 下限只兜住掉到 5% 以下的：目标上空没有 CAP（+5%）时，轻防空 35 让 30% 正好剩 5%，42 让它掉到 0%
	clear := State{Map: MapDefinition{Rows: 4, Cols: 4, Cells: []MapCell{{Coord: "0101", Terrain: "sea"}}}}
	dive := &AirUnit{AircraftState: AircraftState{Kind: "dive_bomber", Loadout: LoadoutBomb}}
	for lightAA, want := range map[float64]float64{0: 30, 21: 15, 28: 10, 35: 5, 42: 5, 49: 5} {
		ship := &Unit{Coord: "0101", Card: ShipCard{SpeedClass: "normal", LightAA: lightAA}}
		if got := strikeHitChance(clear, dive, ship, false, false); got != want {
			t.Errorf("目标轻防空 %.0f、无 CAP 时命中率应为 %.0f%%，实际 %.1f%%", lightAA, want, got)
		}
	}
	// 有 CAP 在场、目标轻防空为 0：25% 原样保留
	ship := &Unit{Coord: "0101", Card: ShipCard{SpeedClass: "normal"}}
	if got := strikeHitChance(clear, dive, ship, false, true); got != 25 {
		t.Errorf("有 CAP、目标无轻防空时命中率应为 25%%，实际 %.1f%%", got)
	}
	// 范围内的值不被改动：慢速目标、混编、无 CAP → 25 + 5 + 10 + 5 = 45
	slow := &Unit{Coord: "0101", Card: ShipCard{SpeedClass: "slow"}}
	if got := strikeHitChance(clear, dive, slow, true, false); got != 45 {
		t.Errorf("慢速目标、混编、无 CAP 时命中率应为 45%%，实际 %.1f%%", got)
	}
}

func TestClampStrikeHitChance(t *testing.T) {
	for _, tc := range []struct {
		in, want float64
	}{
		{-35, 5}, {0, 5}, {4.9, 5}, {5, 5}, {5.1, 5.1}, {12.5, 12.5}, {55, 55}, {74.9, 74.9}, {75, 75}, {75.1, 75}, {82.5, 75}, {100, 75},
	} {
		if got := clampStrikeHitChance(tc.in); got != tc.want {
			t.Errorf("clampStrikeHitChance(%.1f) 应为 %.1f，实际 %.1f", tc.in, tc.want, got)
		}
	}
	if strikeHitChanceFloor != 5 || strikeHitChanceCeiling != 75 {
		t.Fatalf("对舰投弹命中率界限应为 5%%–75%%，实际常量 %.0f–%.0f", strikeHitChanceFloor, strikeHitChanceCeiling)
	}
}

// 熟练度的临场发挥也是削减和加成的一部分：乘成之后仍在 5%–75% 之内。
func TestStrikeAttackChanceStaysInBoundsAfterSkill(t *testing.T) {
	previous := pilotTriggerRate
	t.Cleanup(func() { pilotTriggerRate = previous })

	// 必触发
	pilotTriggerRate = 100
	for _, tc := range []struct {
		skill string
		base  float64
		want  float64
	}{
		{PilotAce, 55, 75}, // 55 × 1.5 = 82.5，压回上限
		{PilotAce, 30, 45},
		{PilotAce, 5, 7.5},
		{PilotVeteran, 55, 68.75},
		{PilotVeteran, 25, 31.25},
		{PilotRegular, 55, 55},
		{PilotRookie, 30, 24},
		{PilotRookie, 25, 20},
		{PilotRookie, 5, 5}, // 5 × 0.8 = 4，抬回下限
	} {
		state := State{RNGState: 1}
		got, triggered := strikeAttackChance(&state, &AirUnit{AircraftState: AircraftState{Skill: tc.skill}}, tc.base)
		if !triggered || got != tc.want {
			t.Errorf("%s 机组、基础 %.0f%%：触发后应为 %.2f%%，实际 %.2f%%（触发=%v）", tc.skill, tc.base, tc.want, got, triggered)
		}
	}

	// 必不触发：原样返回
	pilotTriggerRate = 0
	for _, base := range []float64{5, 25, 55, 75} {
		state := State{RNGState: 1}
		got, triggered := strikeAttackChance(&state, &AirUnit{AircraftState: AircraftState{Skill: PilotAce}}, base)
		if triggered || got != base {
			t.Errorf("不触发时基础 %.0f%% 应原样返回，实际 %.2f%%（触发=%v）", base, got, triggered)
		}
	}
}

// 走真实的投弹结算：打一艘轻防空高到把命中率压到 0% 的美军战列舰，命中率是 5%，而且确实会命中。
func TestStrikeFloorAppliesInResolution(t *testing.T) {
	scenario, gameMap, catalog, err := LoadScenario("../../content", "_marianas")
	if err != nil {
		t.Fatal(err)
	}
	state, err := NewState(scenario, gameMap, catalog, 7)
	if err != nil {
		t.Fatal(err)
	}
	state.Night = false
	var tenzan *AirUnit
	for _, id := range sortedAirUnitIDs(state) {
		if aircraft := state.Aircraft[id]; aircraft != nil && aircraft.DefinitionID == "b6n" {
			tenzan = aircraft
			break
		}
	}
	if tenzan == nil {
		t.Fatal("马里亚纳开局没有天山")
	}
	tenzan.Loadout, tenzan.Returning, tenzan.Confusion = LoadoutTorpedo, false, false
	var target *Unit
	for _, id := range sortedUnitIDs(state.Units) {
		unit := state.Units[id]
		// 轻防空至少 42：无 CAP 时 25 + 5 − 30 = 0%，没有下限的话一次都命中不了
		if unit != nil && unit.Faction != tenzan.Faction && unit.Type == "BB" && unit.Card.LightAA >= 42 && unit.Card.SpeedClass != "fast" {
			target = unit
			break
		}
	}
	if target == nil {
		t.Fatal("马里亚纳开局没有轻防空 42 以上的美军战列舰")
	}
	target.Strength = 200 // 打不沉，保证每次投弹都把 4 点攻击值投完

	report := &AirCombatReport{}
	first := ""
	for round := 0; round < 100; round++ {
		events := resolveBombingOn(&state, tenzan, target, false, false, report)
		for _, event := range events {
			if first == "" && event.Type == "strike_roll_log" {
				if event.StrikeRoll == nil || event.StrikeRoll.Chance != 5 {
					t.Fatalf("首次投弹的命中率应为下限 5%%，实际 %+v", event.StrikeRoll)
				}
			}
			if first == "" && event.Type == "strike_bombing" && strings.Contains(event.Text, "命中率") {
				first = event.Text
			}
		}
	}
	if !strings.Contains(first, "命中率5.0%") {
		t.Fatalf("战报里的命中率应为 5.0%%：%s", first)
	}
	// 400 次判定、每次至少 5%：没有下限时是 0 次
	if report.StrikeHits == 0 {
		t.Fatalf("命中率保底 5%% 时 %d 次投弹应至少命中一次（%s）", report.BombAttempts, first)
	}
}

// 这个界限只管对舰投弹：炸弹打机场和空战的命中率照旧可以到 0% 或 100%。
func TestStrikeBoundsLeaveGroundAttackAndAirCombatAlone(t *testing.T) {
	rain := State{Map: MapDefinition{Rows: 4, Cols: 4, Cells: []MapCell{{Coord: "0202", Terrain: "sea", Weather: "rain"}}}}
	airfield := &Airfield{ID: "af", Coord: "0202", LightAA: 49}
	bomber := &AirfieldAirUnit{AircraftState: AircraftState{Kind: "level_bomber", Loadout: LoadoutBomb}}
	if got := groundHitChance(rain, airfield, bomber, true); got != 0 {
		t.Errorf("炸弹打机场不受对舰命中率界限影响：轻防空 49、降雨时应为 0%%，实际 %.1f%%", got)
	}
	// 空战直接用熟练度函数，没有这个夹取：固定成必不触发，返回值就是传入的值
	previous := pilotTriggerRate
	pilotTriggerRate = 0
	t.Cleanup(func() { pilotTriggerRate = previous })
	for _, base := range []float64{0, 5, 82.5, 100} {
		if got, _ := rollPilotAttackChance(&State{RNGState: 1}, PilotAce, base); got != base {
			t.Errorf("熟练度函数本身不应夹取：%.1f%% 应原样返回，实际 %.1f%%", base, got)
		}
	}
}

// 结算路径上熟练度乘成之后也夹：新手机组打命中率压到下限的目标，临场发挥必触发时
// 每次判定仍是 5%，不是 5 × 0.8 = 4%。用固定种子跑 20000 次判定来区分：5% 期望命中 1000 次，4% 期望 800 次。
func TestStrikeFloorHoldsAfterSkillInResolution(t *testing.T) {
	previous := pilotTriggerRate
	pilotTriggerRate = 100
	t.Cleanup(func() { pilotTriggerRate = previous })

	scenario, gameMap, catalog, err := LoadScenario("../../content", "_marianas")
	if err != nil {
		t.Fatal(err)
	}
	state, err := NewState(scenario, gameMap, catalog, 7)
	if err != nil {
		t.Fatal(err)
	}
	state.Night = false
	var tenzan *AirUnit
	for _, id := range sortedAirUnitIDs(state) {
		if aircraft := state.Aircraft[id]; aircraft != nil && aircraft.DefinitionID == "b6n" {
			tenzan = aircraft
			break
		}
	}
	if tenzan == nil {
		t.Fatal("马里亚纳开局没有天山")
	}
	tenzan.Loadout, tenzan.Returning, tenzan.Confusion, tenzan.Skill = LoadoutTorpedo, false, false, PilotRookie
	// 对舰值改成 1：每次投弹只做一次判定，投完立刻恢复目标，保证每次判定面对的都是完好的目标
	tenzan.AntiShip, tenzan.AntiShipTorpedo = 1, 0
	var target *Unit
	for _, id := range sortedUnitIDs(state.Units) {
		unit := state.Units[id]
		if unit != nil && unit.Faction != tenzan.Faction && unit.Type == "BB" && unit.Card.LightAA >= 42 {
			target = unit
			break
		}
	}
	if target == nil {
		t.Fatal("马里亚纳开局没有轻防空 42 以上的美军战列舰")
	}
	target.Strength = 200
	pristine := *target

	report := &AirCombatReport{}
	for call := 0; call < 20000; call++ {
		events := resolveBombingOn(&state, tenzan, target, false, false, report)
		if call == 0 {
			for _, event := range events {
				if event.Type == "strike_roll_log" && (event.StrikeRoll == nil || event.StrikeRoll.Chance != 5 || !event.StrikeRoll.PilotTriggered) {
					t.Fatalf("首次投弹应是下限 5%% 且临场发挥触发，实际 %+v", event.StrikeRoll)
				}
			}
		}
		// 命中会打掉轻防空、造成进水，命中率就不再是下限了：每次投完恢复原状。
		// Damage 是指针，副本和目标共用同一个损伤对象，光赋值恢复清不掉进水，要整个丢掉让它重建。
		*target = pristine
		target.Damage = nil
	}
	if report.BombAttempts != 20000 {
		t.Fatalf("应做 20000 次判定，实际 %d", report.BombAttempts)
	}
	// 5% 期望命中约 1000 次、4% 约 800 次，取中间的 900 作界线
	if report.StrikeHits < 900 || report.StrikeHits > 1100 {
		t.Fatalf("新手机组触发后每次判定应正好是不低于 5%%：20000 次判定命中 %d 次（5%% 期望约 1000，4%% 期望约 800）", report.StrikeHits)
	}
	t.Logf("20000 次判定命中 %d 次（%.2f%%）", report.StrikeHits, float64(report.StrikeHits)/200)
}
