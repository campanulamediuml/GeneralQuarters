package game

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestAirCombatPlayerPerspectivesHideEnemyCountsAndRealAttackerHits(t *testing.T) {
	raw := AirCombatReport{
		ID: "perspective", Target: "group", AttackerFaction: "A", DefenderFaction: "B",
		AttackerCount: 30, DefenderCount: 6,
		AttackerLosses: 1, DefenderLosses: 2,
		ClaimedAttackerLosses: 9, ClaimedDefenderLosses: 12,
		BombAttempts: 30, StrikeHits: 3, ShipHits: 3, ShipsHit: 2, DamageHits: 2,
		ClaimedStrikeHits: 11,
		Ships:             []AirShipCard{{ID: "b-cv", Name: "赤城", Type: "CV"}, {ID: "b-bb", Name: "大和", Type: "BB"}},
		Bombers:           []AirHitDetail{{Attacker: "a-1", Model: "SB2C"}, {Attacker: "a-2", Model: "TBF"}},
		TargetAllocations: []StrikeAllocation{
			{Attacker: "a-1", Model: "SB2C", ShipID: "b-cv", ShipName: "赤城", Hits: 2, Attempts: 4},
			{Attacker: "a-2", Model: "TBF", ShipID: "b-bb", ShipName: "大和", Hits: 1, Attempts: 3},
		},
		ClaimedTargetAllocations: []StrikeAllocation{
			{Attacker: "a-1", Model: "SB2C", ShipID: "b-cv", ShipName: "赤城", Hits: 8},
			{Attacker: "a-2", Model: "TBF", ShipID: "b-bb", ShipName: "大和", Hits: 3},
		},
		AttackerSummary: "攻击方战报", DefenderSummary: "防守方战报", Summary: "真实战报",
	}
	state := State{AirCombats: []AirCombatReport{raw}}

	attacker := VisibleAirCombats(state, "A")[0]
	if attacker.AttackerCount != 30 || attacker.AttackerSizeBand != AirSizeLarge {
		t.Fatalf("攻击方应看到己方精确数量：%+v", attacker)
	}
	if attacker.DefenderCount != 0 || attacker.DefenderSizeBand != AirSizeMedium {
		t.Fatalf("攻击方只能看到敌方 CAP 规模档位：%+v", attacker)
	}
	if attacker.AttackerLosses != 1 || attacker.DefenderLosses != 12 {
		t.Fatalf("攻击方损失口径错误：%+v", attacker)
	}
	if attacker.StrikeHits != 11 || attacker.ShipsHit != 0 || attacker.DamageHits != 0 || len(attacker.TargetAllocations) != 2 {
		t.Fatalf("攻击方只应看到申报命中：%+v", attacker)
	}
	for _, allocation := range attacker.TargetAllocations {
		switch allocation.ShipID {
		case "b-cv":
			if allocation.Hits != 8 || allocation.ShipName != "CV" {
				t.Fatalf("攻击方航母申报投影错误：%+v", allocation)
			}
		case "b-bb":
			if allocation.Hits != 3 || allocation.ShipName != "BB" {
				t.Fatalf("攻击方战列舰申报投影错误：%+v", allocation)
			}
		}
	}

	defender := VisibleAirCombats(state, "B")[0]
	if defender.DefenderCount != 6 || defender.DefenderSizeBand != AirSizeMedium {
		t.Fatalf("防守方应看到己方 CAP 精确数量：%+v", defender)
	}
	if defender.AttackerCount != 0 || defender.AttackerSizeBand != AirSizeLarge || len(defender.Bombers) != 0 {
		t.Fatalf("防守方只能看到来袭编队规模档位：%+v", defender)
	}
	if defender.AttackerLosses != 9 || defender.DefenderLosses != 2 || defender.StrikeHits != 3 || defender.ShipsHit != 2 || defender.DamageHits != 2 {
		t.Fatalf("防守方应看到己方真实命中与损失：%+v", defender)
	}
	if len(defender.TargetAllocations) != 2 {
		t.Fatalf("防守方应保留逐舰真实命中：%+v", defender.TargetAllocations)
	}
	for _, allocation := range defender.TargetAllocations {
		if allocation.Attacker != "" || allocation.Model != "" || allocation.Attempts != 0 {
			t.Fatalf("守方逐舰命中不得反推敌方攻击算子：%+v", allocation)
		}
		if allocation.ShipID == "b-cv" && allocation.Hits != 2 || allocation.ShipID == "b-bb" && allocation.Hits != 1 {
			t.Fatalf("守方逐舰真实命中错误：%+v", allocation)
		}
	}

	spectator := SpectatorAirCombats(state)[0]
	if spectator.AttackerCount != 30 || spectator.DefenderCount != 6 || spectator.StrikeHits != 3 || spectator.TargetAllocations[0].Hits != 2 {
		t.Fatalf("观战报告应保留真实数量与命中：%+v", spectator)
	}
	if state.AirCombats[0].AttackerCount != 30 || state.AirCombats[0].DefenderCount != 6 || state.AirCombats[0].TargetAllocations[0].Hits != 2 {
		t.Fatal("玩家投影写回了真实空战报告")
	}
	encoded, err := json.Marshal(attacker)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(encoded, []byte(`"winner"`)) || bytes.Contains(encoded, []byte(`"claimed_target_allocations"`)) {
		t.Fatalf("玩家报告包含胜负或内部申报明细：%s", encoded)
	}
}

func TestStrikeClaimsProvidePerShipAttackerAnimation(t *testing.T) {
	ships := []Unit{
		{ID: "b-cv", FleetID: "B1", Faction: "B", Type: "CV", Name: "赤城", Coord: "0202", Strength: 4, MaxStrength: 4},
		{ID: "b-bb", FleetID: "B1", Faction: "B", Type: "BB", Name: "大和", Coord: "0202", Strength: 8, MaxStrength: 8},
	}
	state := State{
		Turn: 4, RNGState: 77,
		Units: map[string]*Unit{"b-cv": &ships[0], "b-bb": &ships[1]},
	}
	report := AirCombatReport{
		AttackerFaction: "A", DefenderFaction: "B", AttackerCount: 4,
		Bombers:           []AirHitDetail{{Attacker: "a-1", Model: "SB2C"}},
		TargetAllocations: []StrikeAllocation{{Attacker: "a-1", Model: "SB2C", ShipID: "b-cv", ShipName: "赤城", Hits: 2, Attempts: 4}},
	}
	applyStrikeShipClaims(&state, &report, "B1", ships)
	total := 0
	for _, allocation := range report.ClaimedTargetAllocations {
		total += allocation.Hits
		if allocation.ShipID == "b-cv" && (allocation.Attacker != "a-1" || allocation.Model != "SB2C" || allocation.Hits < 2) {
			t.Fatalf("真实命中舰的申报动画条目错误：%+v", allocation)
		}
	}
	if total != report.ClaimedStrikeHits {
		t.Fatalf("逐舰申报合计 %d 与总申报 %d 不一致", total, report.ClaimedStrikeHits)
	}
	if report.TargetAllocations[0].Hits != 2 {
		t.Fatal("申报动画条目修改了真实逐舰命中")
	}
}

func TestAirCombatWithoutCAPHasEmptyDefenderSizeBand(t *testing.T) {
	state := State{AirCombats: []AirCombatReport{{
		ID: "no-cap", Target: "group", AttackerFaction: "A", DefenderFaction: "B",
		AttackerCount: 3, DefenderCount: 0, ClaimedStrikeHits: 2,
		ClaimedTargetAllocations: []StrikeAllocation{{ShipID: "b-cv", ShipName: "赤城", Hits: 2}},
	}}}
	for _, faction := range []string{"A", "B"} {
		report := VisibleAirCombats(state, faction)[0]
		if report.DefenderCount != 0 || report.DefenderSizeBand != "" {
			t.Fatalf("%s 视角的无 CAP 报告不应生成规模档位：%+v", faction, report)
		}
		if faction == "A" && (report.StrikeHits != 2 || len(report.TargetAllocations) != 1 || report.TargetAllocations[0].Hits != 2) {
			t.Fatalf("未投弹时申报命中也应与攻击方摘要一致：%+v", report)
		}
	}
}
