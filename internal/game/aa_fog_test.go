package game

import (
	"strings"
	"testing"
)

// 防守方只拿声称击落：真实防空命中次数与重/轻防空击落明细不能出现在报告、摘要和事件里。
func TestDefenderNeverSeesRealAAHits(t *testing.T) {
	state := sandboxState(t)
	state.Turn = 5
	state.Timeline = nil
	state.Night = false
	target := state.Units["a2-cv-01"]
	origin := state.Units["b-cv-01"]
	if target == nil || origin == nil {
		t.Fatal("沙盒缺少测试用航母")
	}
	target.Coord = "0808"
	target.Card.HeavyAA = 600
	target.Card.LightAA = 0
	origin.Coord = "0101"
	state.Units = map[string]*Unit{target.ID: target, origin.ID: origin}
	state.Aircraft = map[string]*AirUnit{}
	for i := 0; i < 6; i++ {
		plane := &AirUnit{AircraftState: AircraftState{
			ID: "jp-raider-" + string(rune('a'+i)), Faction: "B", Kind: "dive_bomber", Model: "D3A",
			Status: "attack", Engaged: true, Striking: true, Strength: 3, AntiShip: 4, AirCombat: 1, Loadout: LoadoutBomb,
			TaskID: "jp-raid", TaskKind: "attack", Coord: "0808", OriginCoord: origin.Coord,
			RemainingRange: 20, MaxRange: 20, TargetCoord: target.Coord, TargetFleetID: FleetKey(target),
		}, CarrierID: origin.ID}
		state.Aircraft[plane.ID] = plane
	}

	events := AdvanceAviation(&state)

	if len(state.AirCombats) == 0 {
		t.Fatal("应有空袭结算报告")
	}
	raw := state.AirCombats[len(state.AirCombats)-1]
	if raw.AAHits == 0 {
		t.Fatalf("测试前提：重防空应有命中，实际 %d", raw.AAHits)
	}
	if strings.Contains(raw.DefenderSummary, "防空命中") {
		t.Fatalf("防守方摘要不应出现真实防空命中：%s", raw.DefenderSummary)
	}
	if !strings.Contains(raw.AttackerSummary, "防空命中") {
		t.Fatalf("攻击方摘要应保留自己被命中的次数：%s", raw.AttackerSummary)
	}

	defView := VisibleAirCombats(state, "A")
	if len(defView) == 0 || defView[0].AAHits != 0 || defView[0].AirfieldHeavyAA != 0 || defView[0].AirfieldLightAA != 0 {
		t.Fatalf("防守方报告不应带真实防空数据：%+v", defView)
	}
	if defView[0].AttackerLosses != raw.ClaimedAttackerLosses || defView[0].EnemyLossesEstimated || defView[0].ClaimedAttackerLosses != 0 {
		t.Fatalf("防守方应只收到直接的击落数，不带估计标记或另一套声称字段：%+v", defView[0])
	}
	atkView := VisibleAirCombats(state, "B")
	if len(atkView) == 0 || atkView[0].AAHits != raw.AAHits {
		t.Fatalf("攻击方应看到真实防空命中：%+v", atkView)
	}
	spec := SpectatorAirCombats(state)
	if spec[len(spec)-1].AAHits != raw.AAHits {
		t.Fatalf("观战者应看到真实防空命中：%+v", spec[len(spec)-1])
	}

	sawHeavyAA := map[string]bool{}
	for _, event := range events {
		if event.Type == "heavy_aa" {
			sawHeavyAA[event.Audience] = true
		}
		if event.Audience == "A" || event.Audience == "all" {
			if strings.Contains(event.Text, "防空命中") {
				t.Fatalf("防守方/公共事件不应出现真实防空命中：[%s] %s", event.Audience, event.Text)
			}
		}
	}
	if sawHeavyAA["A"] || sawHeavyAA["all"] || !sawHeavyAA["B"] || !sawHeavyAA["spectator"] {
		t.Fatalf("重防空命中事件应只给攻击方与观战者：%v", sawHeavyAA)
	}
}
