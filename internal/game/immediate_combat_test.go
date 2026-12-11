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
		t.Fatalf("第一艘舰的命中应立即击沉目标：hits=%d target=%+v", len(hits), state.Units[target.ID])
	}
	volleys := 0
	for _, event := range events {
		if event.Type == "gunnery_volley" {
			volleys++
		}
	}
	if volleys != 1 {
		t.Fatalf("目标沉没后第二艘舰不应再向它开火，齐射次数=%d", volleys)
	}
}

func TestSurfaceBattleDoesNotSaveHitsFromSunkAttacker(t *testing.T) {
	bb := &Unit{ID: "bb", FleetID: "A", Name: "田纳西", Type: "BB", Faction: "A", Coord: "0101", Strength: 5, MaxStrength: 5, Card: ShipCard{Gunnery: 256, DamageControl: 10}}
	// 先手点数最低的舰队最后开火：重巡带着 10 点混乱，必定排在战列舰之后。
	ca := &Unit{ID: "ca", FleetID: "B", Name: "摩耶", Type: "CA", Faction: "B", Coord: "0101", Strength: 1, MaxStrength: 1, Confusion: 10, Card: ShipCard{Gunnery: 9, DamageControl: 0}}
	state := State{RNGState: 42, Doctrines: map[string]string{}, Units: map[string]*Unit{bb.ID: bb, ca.ID: ca}}
	factions := map[string][]Unit{"A": {*bb}, "B": {*ca}}

	events := resolveSurfaceBattle(&state, "0101", factions, map[string]bool{}, false)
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
