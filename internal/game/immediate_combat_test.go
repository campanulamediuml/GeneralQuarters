package game

import (
	"strings"
	"testing"
)

func TestGunneryResolvesHitsBeforeNextAttacker(t *testing.T) {
	first := &Unit{ID: "a1", FleetID: "A", Name: "第一艘战列舰", Type: "BB", Faction: "A", Coord: "0101", Strength: 6, MaxStrength: 6, Card: ShipCard{Gunnery: 256, DamageControl: 10}}
	second := &Unit{ID: "a2", FleetID: "A", Name: "第二艘战列舰", Type: "BB", Faction: "A", Coord: "0101", Strength: 6, MaxStrength: 6, Card: ShipCard{Gunnery: 256, DamageControl: 10}}
	target := &Unit{ID: "b", FleetID: "B", Name: "目标驱逐舰", Type: "DD", Faction: "B", Coord: "0101", Strength: 1, MaxStrength: 1, Card: ShipCard{DamageControl: 0}}
	state := State{RNGState: 42, Doctrines: map[string]string{}, Units: map[string]*Unit{first.ID: first, second.ID: second, target.ID: target}}

	hits, events := gunneryVolley(&state, []Unit{*first, *second}, []Unit{*target}, false)
	if len(hits) == 0 || state.Units[target.ID] != nil {
		t.Fatalf("交错齐射的命中应立即击沉目标：hits=%d target=%+v", len(hits), state.Units[target.ID])
	}
	if len(hits) > 20 {
		t.Fatalf("目标沉没后剩余炮弹应立即停止，不应继续向沉船累积命中：hits=%d", len(hits))
	}
	if !hasEvent(events, "gunnery_volley") {
		t.Fatal("应产生炮击战报")
	}
}

func TestBuildFiringScheduleInterleavesShips(t *testing.T) {
	state := State{RNGState: 17}
	order := buildFiringSchedule(&state, []int{3, 3})
	if len(order) != 6 {
		t.Fatalf("3+3 交错序列总长度应为 6，实际 %d", len(order))
	}
	// 每轮（每 2 槽）两艘船各开火 1 次：不会一艘连打 3 次再换下一艘。
	for round := 0; round < 3; round++ {
		a, b := order[round*2], order[round*2+1]
		if a == b {
			t.Fatalf("第 %d 轮应两舰各开火一次，实际序列 %v", round+1, order)
		}
	}
	// 不等开火次数（9 发 + 3 发）：3 发小船应均匀穿插在 9 发全程里，不会全挤在前 3 槽。
	uneven := buildFiringSchedule(&state, []int{9, 3})
	if len(uneven) != 12 {
		t.Fatalf("9+3 交错序列总长度应为 12，实际 %d", len(uneven))
	}
	smallPositions := []int{}
	for pos, idx := range uneven {
		if idx == 1 {
			smallPositions = append(smallPositions, pos)
		}
	}
	if len(smallPositions) != 3 || smallPositions[2] < 8 {
		t.Fatalf("3 发舰船应均匀分布到后段，实际位置 %v（全序列 %v）", smallPositions, uneven)
	}
}

func TestSurfaceBattleDoesNotSaveHitsFromSunkAttacker(t *testing.T) {
	covered := 0
	for seed := uint64(1); seed <= 30; seed++ {
		bb := &Unit{ID: "bb", FleetID: "A", FleetName: "田纳西", Name: "田纳西", Type: "BB", Faction: "A", Coord: "0101", Strength: 5, MaxStrength: 5, Card: ShipCard{Gunnery: 256, DamageControl: 10, SurfaceRadar: true}}
		ca := &Unit{ID: "ca", FleetID: "B", FleetName: "摩耶", Name: "摩耶", Type: "CA", Faction: "B", Coord: "0101", Strength: 1, MaxStrength: 1, Confusion: 2, Card: ShipCard{Gunnery: 9, DamageControl: 0}}
		state := State{RNGState: seed, Year: 1944, Doctrines: map[string]string{"A": "us"}, Units: map[string]*Unit{bb.ID: bb, ca.ID: ca}}
		factions := map[string][]Unit{"A": {*bb}, "B": {*ca}}

		events := resolveSurfaceBattle(&state, "0101", factions, map[string]bool{"A": true}, false)
		scores := scoresOf(t, events)
		if scores["田纳西"] <= scores["摩耶"] {
			continue
		}
		covered++
		if state.Units[ca.ID] != nil {
			t.Fatal("测试未击沉重巡，无法覆盖沉船攻击方的结算")
		}
		for _, event := range events {
			if event.Type == "gunnery_volley" && strings.HasPrefix(event.Text, ca.Name+"炮击") {
				t.Fatalf("已经沉没的%s仍留下事后炮击：%s", ca.Name, event.Text)
			}
			if event.Type == "critical_damage" && event.Text == bb.Name+"严重伤害判定：严重进水" {
				t.Fatal("重巡炮弹仍对战列舰抽出了严重进水")
			}
		}
	}
	if covered == 0 {
		t.Fatal("30 个种子里没有覆盖到战列舰先手击沉重巡的局面")
	}
}

func TestGunneryRetargetsAfterSinkingTarget(t *testing.T) {
	bb := &Unit{ID: "bb", FleetID: "A", Name: "华盛顿", Type: "BB", Faction: "A", Coord: "0101", Strength: 6, MaxStrength: 6, Card: ShipCard{Gunnery: 64, DamageControl: 6, SurfaceRadar: true}}
	dd1 := &Unit{ID: "dd1", FleetID: "B", Name: "敷波", Type: "DD", Faction: "B", Coord: "0101", Strength: 1, MaxStrength: 1, Card: ShipCard{DamageControl: 0}}
	dd2 := &Unit{ID: "dd2", FleetID: "B", Name: "绫波", Type: "DD", Faction: "B", Coord: "0101", Strength: 1, MaxStrength: 1, Card: ShipCard{DamageControl: 0}}
	dd3 := &Unit{ID: "dd3", FleetID: "B", Name: "浦波", Type: "DD", Faction: "B", Coord: "0101", Strength: 1, MaxStrength: 1, Card: ShipCard{DamageControl: 0}}
	state := State{
		RNGState:  7,
		Doctrines: map[string]string{"A": "us", "B": "japan"},
		Units:     map[string]*Unit{bb.ID: bb, dd1.ID: dd1, dd2.ID: dd2, dd3.ID: dd3},
	}

	_, events := gunneryVolley(&state, []Unit{*bb}, []Unit{*dd1, *dd2, *dd3}, false)
	if state.Units[dd1.ID] != nil || state.Units[dd2.ID] != nil || state.Units[dd3.ID] != nil {
		t.Fatalf("高炮击战列舰击沉首个目标后应转火击沉其余驱逐舰，当前存活：%d", len(state.Units)-1)
	}
	volleys := eventsOfType(events, "gunnery_volley")
	if len(volleys) != 3 {
		t.Fatalf("应依次对 3 艘驱逐舰各产生 1 条炮击战报，实际 %d 条：%v", len(volleys), volleys)
	}
	seenTargets := map[string]bool{}
	for _, ev := range volleys {
		for _, name := range []string{dd1.Name, dd2.Name, dd3.Name} {
			if strings.Contains(ev.Text, "炮击"+name) {
				seenTargets[name] = true
			}
		}
	}
	if len(seenTargets) != 3 {
		t.Fatalf("转火战报应覆盖全部 3 艘驱逐舰，实际：%v", seenTargets)
	}
}

func TestTorpedoResolvesHitsBeforeNextAttacker(t *testing.T) {
	covered := 0
	for seed := uint64(1); seed <= 100; seed++ {
		newAttacker := func(id string) *Unit {
			return &Unit{ID: id, FleetID: "A", Name: id, Type: "DD", Faction: "A", Coord: "0101", Strength: 2, MaxStrength: 2, Card: ShipCard{TorpedoSalvos: 1, DamageControl: 5}}
		}
		first, second := newAttacker("a1"), newAttacker("a2")
		target := &Unit{ID: "t", FleetID: "B", Name: "运输船", Type: "TRS", Faction: "B", Coord: "0101", Strength: 1, MaxStrength: 1, Card: ShipCard{SpeedClass: "slow", DamageControl: 5}}
		target.Damage = &ShipDamage{Disabled: true}
		state := State{RNGState: seed, Night: true, Year: 1944, Doctrines: map[string]string{"A": "us"}, Units: map[string]*Unit{first.ID: first, second.ID: second, target.ID: target}}
		_, events := torpedoVolley(&state, []Unit{*first, *second}, []Unit{*target})
		volleys := 0
		for _, event := range events {
			if event.Type == "torpedo_volley" {
				volleys++
			}
		}
		if state.Units[target.ID] == nil && volleys == 1 {
			covered++
		}
	}
	if covered == 0 {
		t.Fatal("没有覆盖第一艘舰鱼雷命中后立即击沉、第二艘舰停止射击的情况")
	}
}
