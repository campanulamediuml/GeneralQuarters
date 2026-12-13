package game

import (
	"fmt"
	"strings"
	"testing"
)

// 岸炮是每回合的常备火力，不是"只有挨岸轰才还击":舰队停在机场格上,
// 哪怕这一回合什么都没打（比如刚打完一轮、正在混乱里等冷却），岸炮照样开火。
func TestCoastalFireFiresEveryTurn(t *testing.T) {
	state := sandboxState(t)
	airfield := state.Airfields["af-b-sentry"]
	airfield.Coastal = 40
	state.Units["a-dd-coastal"] = &Unit{
		ID: "a-dd-coastal", FleetID: "TRS-A", FleetName: "运输队", Name: "驱逐舰", Type: "DD",
		Faction: "A", Coord: airfield.Coord, Strength: 200, MaxStrength: 200,
		Card: ShipCard{DamageControl: 20},
	}
	state.RNGState = 11
	for turn := 1; turn <= 3; turn++ {
		events := resolveCoastalFire(&state)
		found := false
		for _, event := range events {
			if event.Type == "coastal_fire" {
				found = true
			}
		}
		if !found {
			t.Fatalf("第 %d 回合岸炮没有开火", turn)
		}
	}
}

// 岸炮只打敌人：自家舰队停在自家机场格上不会被自己的岸炮轰。
func TestCoastalFireSparesOwnShips(t *testing.T) {
	state := sandboxState(t)
	airfield := state.Airfields["af-b-sentry"]
	airfield.Coastal = 40
	state.Units["b-cl-owned"] = &Unit{
		ID: "b-cl-owned", FleetID: "B-OWN", FleetName: "自家编队", Name: "轻巡", Type: "CL",
		Faction: airfield.Faction, Coord: airfield.Coord, Strength: 5, MaxStrength: 5,
		Card: ShipCard{DamageControl: 5},
	}
	state.RNGState = 11
	for _, event := range resolveCoastalFire(&state) {
		if event.Type == "coastal_fire" {
			t.Fatalf("自家舰船不该被自家岸炮轰击：%s", event.Text)
		}
	}
}

// 岸炮打空以后就不再开火。
func TestCoastalFireStopsAtZero(t *testing.T) {
	state := sandboxState(t)
	airfield := state.Airfields["af-b-sentry"]
	airfield.Coastal = 0
	state.Units["a-ca-coastal"] = &Unit{
		ID: "a-ca-coastal", FleetID: "TRS-A", FleetName: "运输队", Name: "重巡", Type: "CA",
		Faction: "A", Coord: airfield.Coord, Strength: 200, MaxStrength: 200,
		Card: ShipCard{DamageControl: 20},
	}
	state.RNGState = 11
	if events := resolveCoastalFire(&state); len(events) != 0 {
		t.Fatalf("岸炮清零后不该再有射击事件：%+v", events)
	}
}

// 同一格里有两支敌方舰队时，岸炮对每一支各打一遍（两条事件），
// 不是把整格的舰船混在一起只开一轮。
func TestCoastalFireHitsEachFleetOnce(t *testing.T) {
	state := sandboxState(t)
	airfield := state.Airfields["af-b-sentry"]
	airfield.Coastal = 40
	state.Units["a-fleet-one"] = &Unit{
		ID: "a-fleet-one", FleetID: "TF-ONE", FleetName: "第一编队", Name: "驱逐舰", Type: "DD",
		Faction: "A", Coord: airfield.Coord, Strength: 200, MaxStrength: 200,
		Card: ShipCard{DamageControl: 20},
	}
	state.Units["a-fleet-two"] = &Unit{
		ID: "a-fleet-two", FleetID: "TF-TWO", FleetName: "第二编队", Name: "驱逐舰", Type: "DD",
		Faction: "A", Coord: airfield.Coord, Strength: 200, MaxStrength: 200,
		Card: ShipCard{DamageControl: 20},
	}
	state.RNGState = 11
	volleys := 0
	for _, event := range resolveCoastalFire(&state) {
		if event.Type == "coastal_fire" {
			volleys++
		}
	}
	if volleys != 2 {
		t.Fatalf("两支舰队应当各打一轮，实际 %d 轮", volleys)
	}
}

func TestCoastalTargetWeights(t *testing.T) {
	if got := coastalTargetWeight("TRS"); got != 20 {
		t.Fatalf("运输船权重应为 20，实际 %d", got)
	}
	for _, unitType := range []string{"BB", "BC", "CA", "CL", "DD", "CV", "CVL", "CVE"} {
		if got := coastalTargetWeight(unitType); got != 5 {
			t.Fatalf("%s 权重应为 5，实际 %d", unitType, got)
		}
	}
}

func TestCoastalTargetSelectionUsesAggregateWeights(t *testing.T) {
	state := &State{RNGState: 19, Units: map[string]*Unit{}}
	members := make([]*Unit, 0, 15)
	for i := 0; i < 10; i++ {
		unit := shellTestShip(fmt.Sprintf("trs-%d", i), "TRS", 4, 5)
		state.Units[unit.ID] = unit
		members = append(members, unit)
	}
	for i := 0; i < 5; i++ {
		unit := shellTestShip(fmt.Sprintf("dd-%d", i), "DD", 2, 5)
		state.Units[unit.ID] = unit
		members = append(members, unit)
	}

	transportHits := 0
	const draws = 20000
	for i := 0; i < draws; i++ {
		target := selectCoastalTarget(state, members)
		if target == nil {
			t.Fatal("有存活舰船时必须能抽中目标")
		}
		if target.Type == "TRS" {
			transportHits++
		}
	}
	share := float64(transportHits) / draws
	want := 200.0 / 225.0
	if share < want-0.02 || share > want+0.02 {
		t.Fatalf("运输船总权重应为 200/225，实际命中占比 %.3f", share)
	}

	for _, unit := range members {
		if unit.Type == "TRS" {
			delete(state.Units, unit.ID)
		}
	}
	for i := 0; i < 100; i++ {
		if target := selectCoastalTarget(state, members); target == nil || target.Type == "TRS" {
			t.Fatalf("运输船沉没后应立即退出目标池：%+v", target)
		}
	}
}

func TestCoastalFireUsesHeavyCruiserDamageRestrictions(t *testing.T) {
	hits := 0
	for seed := uint64(1); seed <= 200; seed++ {
		state := sandboxState(t)
		airfield := state.Airfields["af-b-sentry"]
		airfield.Coastal = 1
		bb := &Unit{ID: "bb", FleetID: "A", FleetName: "战列舰队", Name: "战列舰", Type: "BB", Faction: "A", Coord: airfield.Coord, Strength: 6, MaxStrength: 6}
		state.Units = map[string]*Unit{bb.ID: bb}
		state.RNGState = seed
		events := resolveCoastalFire(&state)
		for _, event := range events {
			if event.Type == "coastal_fire" {
				hits++
			}
			if event.Type == "critical_damage" && (strings.Contains(event.Text, "严重进水") || strings.Contains(event.Text, "弹药爆炸")) {
				t.Fatalf("重巡档次的岸炮不应对战列舰抽出致命条目：%+v", event)
			}
		}
		if state.Units[bb.ID] == nil {
			t.Fatalf("岸炮不得绕过舰种限制击沉满血战列舰（种子 %d）", seed)
		}
	}
	if hits == 0 {
		t.Fatal("测试没有实际抽中岸炮命中，前提不成立")
	}
}

func TestCoastalGunClassAndExpectedShots(t *testing.T) {
	cases := []struct {
		caliber   float64
		wantClass string
		guns      int
		wantShots float64
	}{
		{14, "BB", 4, 4.0},
		{11, "BB", 4, 4.0},
		{8, "CA", 8, 10.0},
		{7, "CA", 4, 5.0},
		{6, "CL", 6, 10.5},
		{5.5, "CL", 4, 7.0},
		{5, "DD", 4, 9.0},
		{0, "CA", 6, 7.5}, // 未显式配置口径的老存档默认 8"（CA 档次）
	}
	for _, tc := range cases {
		af := &Airfield{Coastal: tc.guns, CoastalCaliber: tc.caliber}
		gotCal := coastalGunCaliber(af)
		if gotClass := coastalGunClass(gotCal); gotClass != tc.wantClass {
			t.Fatalf("口径 %g″ 应映射到 %s，实际 %s", tc.caliber, tc.wantClass, gotClass)
		}
		if gotShots := coastalExpectedShots(af); gotShots != tc.wantShots {
			t.Fatalf("岸炮 %d-%g″ 期望开火次数应为 %.2f，实际 %.2f", tc.guns, tc.caliber, tc.wantShots, gotShots)
		}
	}
	if got := coastalGunCaliber(&Airfield{Coastal: 0, CoastalCaliber: 8}); got != 0 {
		t.Fatalf("岸炮清零后有效口径应为 0，实际 %g", got)
	}
}

func TestCoastalFireSmallCaliberRespectsDeckWashCapAgainstBB(t *testing.T) {
	hits := 0
	for seed := uint64(1); seed <= 200; seed++ {
		state := sandboxState(t)
		airfield := state.Airfields["af-b-sentry"]
		airfield.Coastal = 4
		airfield.CoastalCaliber = 5 // 5" = DD 档次，打 BB 高 3 档：封船体/主炮/进水/弹药/起火/损管
		bb := &Unit{
			ID: "bb", FleetID: "A", FleetName: "战列舰队", Name: "战列舰", Type: "BB",
			Faction: "A", Coord: airfield.Coord, Strength: 6, MaxStrength: 6,
			Card: ShipCard{MainGunCount: 9, MainGunCaliber: 16, DamageControl: 1},
		}
		state.Units = map[string]*Unit{bb.ID: bb}
		state.RNGState = seed
		for _, event := range resolveCoastalFire(&state) {
			if event.Type == "coastal_fire" {
				hits++
				if !strings.Contains(event.Text, "4-5″") || !strings.Contains(event.Text, "9次判定") {
					t.Fatalf("5 寸 4 门岸炮应按 DD 射速 9 次判定并标明口径：%s", event.Text)
				}
			}
			if event.Type == "critical_damage" {
				for _, forbidden := range []string{"船体损伤", "主炮毁坏", "严重进水", "弹药爆炸", "起火燃烧", "损管能力降低"} {
					if strings.Contains(event.Text, forbidden) {
						t.Fatalf("5 寸岸炮打 BB 不应触发高 3 档封禁条目 %q：%+v", forbidden, event)
					}
				}
			}
		}
		if state.Units[bb.ID] == nil || bb.Strength != 6 {
			t.Fatalf("5 寸岸炮打 BB 不应造成直伤掉血或击沉（种子 %d，剩余血量 %d）", seed, bb.Strength)
		}
	}
	if hits == 0 {
		t.Fatal("测试未触发 5 寸岸炮命中")
	}
}

func TestCoastalFireHeavyCaliberAppliesMultipleCaliberDCTResolutions(t *testing.T) {
	// 14" 要塞炮（BB 档次，14/5=2.8 次 DCT）命中 1 血高损管以外的 DD（0 损管），
	// 单次命中即可触发 64% 直伤或多次 DCT 严重伤害。
	sunkHeavy, sunkLight := 0, 0
	const trials = 300
	for seed := uint64(1); seed <= trials; seed++ {
		run := func(caliber float64) bool {
			state := sandboxState(t)
			airfield := state.Airfields["af-b-sentry"]
			airfield.Coastal = 2
			airfield.CoastalCaliber = caliber
			dd := &Unit{
				ID: "dd", FleetID: "A", FleetName: "驱逐队", Name: "驱逐舰", Type: "DD",
				Faction: "A", Coord: airfield.Coord, Strength: 2, MaxStrength: 2,
				Card: ShipCard{DamageControl: 1},
			}
			state.Units = map[string]*Unit{dd.ID: dd}
			state.RNGState = seed
			resolveCoastalFire(&state)
			return state.Units[dd.ID] == nil
		}
		if run(14) {
			sunkHeavy++
		}
		if run(5) {
			sunkLight++
		}
	}
	if sunkHeavy == 0 {
		t.Fatal("14 寸重型岸炮对低损管驱逐舰应能造成显著击沉")
	}
	// 2 门 14 寸（2 发）单发直伤 64% + 2.8 次 DCT，应能稳定击沉不少 DD
	if sunkHeavy < trials/10 {
		t.Fatalf("14 寸重岸炮击沉率偏低：%d/%d（5 寸对比 %d/%d）", sunkHeavy, trials, sunkLight, trials)
	}
}

func TestFortifiedCoastalBatteryOnlyDestroys25Percent(t *testing.T) {
	state := &State{RNGState: 42}
	af := &Airfield{ID: "fort", Coastal: 10000, CoastalCaliber: 8, CoastalFortified: true}
	destroyed, blocked := 0, 0
	const draws = 10000
	for i := 0; i < draws; i++ {
		d, b := hitCoastalBattery(state, af)
		if d {
			destroyed++
		}
		if b {
			blocked++
		}
	}
	if destroyed+blocked != draws {
		t.Fatalf("每次命中应要么摧毁要么被掩体挡住：destroyed=%d blocked=%d", destroyed, blocked)
	}
	share := float64(destroyed) / draws
	if share < 0.23 || share > 0.27 {
		t.Fatalf("有掩体岸炮摧毁率应约 25%%，实际 %.4f", share)
	}
	if af.Coastal != 10000-destroyed {
		t.Fatalf("岸炮剩余门数不匹配：want=%d got=%d", 10000-destroyed, af.Coastal)
	}

	// 普通岸炮每次命中必然摧毁 1 门
	plain := &Airfield{ID: "plain", Coastal: 5, CoastalCaliber: 6}
	for i := 0; i < 5; i++ {
		d, b := hitCoastalBattery(state, plain)
		if !d || b {
			t.Fatalf("普通岸炮应每次命中直接摧毁：d=%v b=%v", d, b)
		}
	}
	if plain.Coastal != 0 {
		t.Fatalf("普通岸炮命中 5 次后应归零，实际 %d", plain.Coastal)
	}
}

func TestBombardmentAgainstFortifiedCoastalReportsBlockedHits(t *testing.T) {
	state := sandboxState(t)
	airfield := state.Airfields["af-b-sentry"]
	airfield.Strength = 0 // 跑道清零，落点全部落到岸炮
	airfield.Coastal = 50
	airfield.CoastalCaliber = 8
	airfield.CoastalFortified = true
	bb := &Unit{
		ID: "a-bb-fort", FleetID: "BB-A", FleetName: "战列舰队", Name: "华盛顿", Type: "BB",
		Faction: "A", Coord: airfield.Coord, Strength: 6, MaxStrength: 6,
		Card: ShipCard{MainGunCount: 9, MainGunCaliber: 16, DamageControl: 6},
	}
	state.Units = map[string]*Unit{bb.ID: bb}
	state.FleetStays = map[string]string{"BB-A": airfield.Coord}
	state.RNGState = 101

	events := resolveShoreBombardment(&state)
	foundBlocked := false
	for _, ev := range events {
		if ev.Type == "shore_bombardment" && strings.Contains(ev.Text, "掩体挡住") {
			foundBlocked = true
		}
	}
	if !foundBlocked {
		t.Fatalf("岸轰永备掩体岸炮应记录掩体挡住战报：%+v", events)
	}
}
