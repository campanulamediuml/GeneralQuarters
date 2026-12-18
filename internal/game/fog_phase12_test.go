package game

import (
	"fmt"
	"strings"
	"testing"
)

func TestConfirmedVPHidesEnemyAircraftUntilFinished(t *testing.T) {
	state := sandboxState(t)
	state.Objectives = []Objective{
		{ID: "deliver", Kind: ObjectiveSupplies, Faction: "B", Coord: "0608", Value: 10, Points: 20},
	}
	RecordShipLoss(&state, state.Units["a2-cv-01"])
	RecordShipLoss(&state, state.Units["b-cv-01"])
	confirmEnemyShipLoss(&state, "A", "b-cv-01")
	confirmEnemyShipLoss(&state, "B", "a2-cv-01")

	aLedger := ledgerFor(&state, "A")
	aLedger.Aircraft = append(aLedger.Aircraft, AircraftLoss{Model: "F6F", Kind: "fighter", Count: 4})
	aLedger.AircraftTotal = 4

	bLedger := ledgerFor(&state, "B")
	bLedger.Aircraft = append(bLedger.Aircraft, AircraftLoss{Model: "A6M", Kind: "fighter", Count: 8})
	bLedger.AircraftTotal = 8

	trueVP := VictoryPoints(state)
	aShipVP := float64(ShipVictoryPoints(state.Units["b-cv-01"].Type, state.Units["b-cv-01"].Card))
	bShipVP := float64(ShipVictoryPoints(state.Units["a2-cv-01"].Type, state.Units["a2-cv-01"].Card))
	if trueVP["A"] != aShipVP+8*scorePerAircraft || trueVP["B"] != bShipVP+4*scorePerAircraft {
		t.Fatalf("真实 VP 基准异常：got=%v want A=%.2f B=%.2f", trueVP, aShipVP+2, bShipVP+1)
	}

	// 对局中：A 视角不计入 B 的飞机损失分，但 B 得分栏计入 A 自己已知的损机分。
	vpA := ConfirmedVictoryPoints(state, "A")
	if vpA["A"] != aShipVP {
		t.Fatalf("对局中 A 视角的我方已确认 VP 不应包含敌机损失分：got=%.2f want=%.2f", vpA["A"], aShipVP)
	}
	if vpA["B"] != bShipVP+4*scorePerAircraft {
		t.Fatalf("对局中 A 视角的敌方栏应包含己方真实损机分：got=%.2f want=%.2f", vpA["B"], bShipVP+1)
	}
	for _, line := range ConfirmedScoreBreakdown(state, "A")["A"] {
		if line.Kind == "aircraft" {
			t.Fatalf("对局中 A 得分明细不应泄露敌机损失条目：%+v", line)
		}
	}

	// 对局中：B 视角对称，不含 A 的飞机损失分。
	vpB := ConfirmedVictoryPoints(state, "B")
	if vpB["B"] != bShipVP {
		t.Fatalf("对局中 B 视角的我方已确认 VP 不应包含敌机损失分：got=%.2f want=%.2f", vpB["B"], bShipVP)
	}
	if vpB["A"] != aShipVP+8*scorePerAircraft {
		t.Fatalf("对局中 B 视角的敌方栏应包含己方真实损机分：got=%.2f want=%.2f", vpB["A"], aShipVP+2)
	}

	// Phase 3 预留钩子：登记 ConfirmedLosses["A"] 后，未确认敌舰也不计入 A 视角 VP。
	state.ConfirmedLosses = map[string]*ConfirmedEnemyLosses{
		"A": {Ships: map[string]bool{}},
	}
	if got := ConfirmedVictoryPoints(state, "A")["A"]; got != 0 {
		t.Fatalf("未确认敌舰沉没不应计入已确认 VP：got=%.2f want=0", got)
	}
	state.ConfirmedLosses["A"].Ships["b-cv-01"] = true
	if got := ConfirmedVictoryPoints(state, "A")["A"]; got != aShipVP {
		t.Fatalf("确认敌舰沉没后应立即计入已确认 VP：got=%.2f want=%.2f", got, aShipVP)
	}

	// 任意终局（投降、目标达成或达到回合上限）：统一按 FinalVictoryPoints 100% 确认结算（规则书 14.1）。
	finalVP := FinalVictoryPoints(state)
	state.Outcome = &GameOutcome{Winner: "A", Reason: "test", Scores: finalVP}
	if got := ConfirmedVictoryPoints(state, "A"); got["A"] != finalVP["A"] || got["B"] != finalVP["B"] {
		t.Fatalf("终局应解锁完整终局真实 VP：got=%v want=%v", got, finalVP)
	}

	// 打满回合上限终局（TurnCap=true）：同样与 FinalVictoryPoints 一致。
	state.Outcome = &GameOutcome{Winner: "A", Reason: "turn cap", Scores: finalVP, TurnCap: true}
	if got := ConfirmedVictoryPoints(state, "A"); got["A"] != finalVP["A"] || got["B"] != finalVP["B"] {
		t.Fatalf("回合上限终局应与 FinalVictoryPoints 严格一致：got=%v want=%v", got, finalVP)
	}
}

func TestAirCombatFogClaimDistributionAndSkillBias(t *testing.T) {
	base := State{
		Map:      MapDefinition{Rows: 10, Cols: 10},
		RNGState: 101,
	}
	if got := rollClaimedAirLosses(&base, 2, 1, 0, true, "0101", nil, false); got != 0 {
		t.Fatalf("对手为 0 架时声称击落必为 0，实际 %d", got)
	}
	if got := rollClaimedAirLosses(&base, 2, 1, 5, false, "0101", nil, false); got != 0 {
		t.Fatalf("未交战时声称击落必为 0，实际 %d", got)
	}

	runAvg := func(skill string, night, aaOnly bool) (avg float64, sawDiff bool) {
		total := 0
		const trials = 500
		observers := []*AirUnit{{AircraftState: AircraftState{Skill: skill}}}
		if aaOnly {
			observers = nil
		}
		for i := 0; i < trials; i++ {
			st := State{
				Map:      MapDefinition{Rows: 10, Cols: 10},
				Night:    night,
				RNGState: uint64(i+1)*2654435761 + 99,
			}
			// 实际击落 1、打伤/驱散 3、对手总计 6 架
			claimed := rollClaimedAirLosses(&st, 1, 3, 6, true, "0101", observers, aaOnly)
			if claimed > 7 {
				t.Fatalf("声称击落超过上限 opposingTotal+max(1,destroyed)=7：got=%d", claimed)
			}
			if claimed != 1 {
				sawDiff = true
			}
			total += claimed
		}
		return float64(total) / trials, sawDiff
	}

	rookieAvg, rookieDiff := runAvg(PilotRookie, false, false)
	aceAvg, aceDiff := runAvg(PilotAce, false, false)
	nightAAAvg, _ := runAvg(PilotRegular, true, true)
	if !rookieDiff || !aceDiff {
		t.Fatalf("空战声称应存在误报波动：rookieDiff=%v aceDiff=%v", rookieDiff, aceDiff)
	}
	if rookieAvg <= aceAvg {
		t.Fatalf("新手误报率应高于精锐王牌：rookieAvg=%.2f aceAvg=%.2f", rookieAvg, aceAvg)
	}
	if nightAAAvg <= aceAvg {
		t.Fatalf("夜间纯防空误报率应高于晴天精锐空战：nightAAAvg=%.2f aceAvg=%.2f", nightAAAvg, aceAvg)
	}
}

func TestAirCombatProjectionAndEventAudienceIsolation(t *testing.T) {
	state := sandboxState(t)
	state.Aircraft = map[string]*AirUnit{
		"atk-1": {AircraftState: AircraftState{ID: "atk-1", Faction: "A", Model: "SB2C", Kind: "dive_bomber", Status: "attack", TaskID: "t1", TaskKind: "attack", Coord: "0608", TargetCoord: "0608", Strength: 2, AirCombat: 2, AntiShip: 4, MaxRange: 12, RemainingRange: 12, Engaged: true}, CarrierID: "a2-cv-01"},
		"atk-2": {AircraftState: AircraftState{ID: "atk-2", Faction: "A", Model: "F6F", Kind: "fighter", Status: "attack", TaskID: "t1", TaskKind: "attack", Coord: "0608", TargetCoord: "0608", Strength: 2, AirCombat: 6, MaxRange: 12, RemainingRange: 12, Engaged: true}, CarrierID: "a2-cv-01"},
		"cap-1": {AircraftState: AircraftState{ID: "cap-1", Faction: "B", Model: "A6M", Kind: "fighter", Status: "cap", TaskID: "c1", TaskKind: "cap", Coord: "0608", Strength: 2, AirCombat: 5, MaxRange: 12, RemainingRange: 12}, CarrierID: "b-cv-01"},
		"cap-2": {AircraftState: AircraftState{ID: "cap-2", Faction: "B", Model: "A6M", Kind: "fighter", Status: "cap", TaskID: "c1", TaskKind: "cap", Coord: "0608", Strength: 2, AirCombat: 5, MaxRange: 12, RemainingRange: 12}, CarrierID: "b-cv-01"},
	}
	state.Units["b-cv-01"].Coord = "0608"
	state.RNGState = 20260508

	events := AdvanceAviation(&state)
	if len(state.AirCombats) != 1 {
		t.Fatalf("期望生成 1 份空战报告，实际 %d", len(state.AirCombats))
	}
	raw := state.AirCombats[0]

	// 1. aircraft_hit 不能再以 Audience="all" 广播。
	seenA, seenB, seenSpec := false, false, false
	textA, textB := "", ""
	for _, ev := range events {
		if ev.Type == "aircraft_hit" && ev.Audience == "all" {
			t.Fatalf("aircraft_hit 不得广播给全场（会泄露敌机真实状态）：%+v", ev)
		}
		if ev.Type == "air_combat_resolved" {
			switch ev.Audience {
			case "A":
				seenA = true
				textA = ev.Text
				if !strings.Contains(ev.Text, "声称击落") {
					t.Fatalf("攻击方空战摘要应标注 CAP 为声称击落：%q", ev.Text)
				}
			case "B":
				seenB = true
				textB = ev.Text
				if !strings.Contains(ev.Text, "声称击落") {
					t.Fatalf("防御方空战摘要应标注来袭为声称击落：%q", ev.Text)
				}
			case "spectator":
				seenSpec = true
			case "all":
				t.Fatalf("开启空战迷雾时 air_combat_resolved 不得再发给 all：%+v", ev)
			}
		}
	}
	if !seenA || !seenB || !seenSpec {
		t.Fatalf("air_combat_resolved 应同时生成 A/B/spectator 三视角事件：A=%v B=%v spec=%v", seenA, seenB, seenSpec)
	}
	// 声称击落的主语是我方：攻击方声称击落 CAP，防守方 CAP 声称击落来袭。
	// 写反主语会让玩家把"我方声称的战果"读成"对方声称击落我方"。
	if !strings.Contains(textA, fmt.Sprintf("我方声称击落CAP %d", raw.ClaimedDefenderLosses)) {
		t.Fatalf("攻击方摘要应写我方声称击落 CAP：%q（ClaimedDefenderLosses=%d）", textA, raw.ClaimedDefenderLosses)
	}
	if !strings.Contains(textB, fmt.Sprintf("我方CAP声称击落来袭 %d", raw.ClaimedAttackerLosses)) {
		t.Fatalf("防守方摘要应写我方 CAP 声称击落来袭：%q（ClaimedAttackerLosses=%d）", textB, raw.ClaimedAttackerLosses)
	}
	// 攻击方对舰战果同样是注水宣称（只在有投弹时出现）；防守方投影不得携带该宣称。
	if raw.BombAttempts > 0 && !strings.Contains(textA, "宣称击沉敌舰") {
		t.Fatalf("有投弹时攻击方摘要应附宣称击沉/重创：%q", textA)
	}

	// 2. VisibleAirCombats 阵营投影校验。
	viewA := VisibleAirCombats(state, "A")[0]
	if !viewA.EnemyLossesEstimated || viewA.AttackerLosses != raw.AttackerLosses || viewA.DefenderLosses != raw.ClaimedDefenderLosses || viewA.DefenderDisabled != 0 || viewA.ClaimedAttackerLosses != 0 {
		t.Fatalf("攻击方视角空战报告投影异常：raw=%+v viewA=%+v", raw, viewA)
	}
	viewB := VisibleAirCombats(state, "B")[0]
	if !viewB.EnemyLossesEstimated || viewB.DefenderLosses != raw.DefenderLosses || viewB.AttackerLosses != raw.ClaimedAttackerLosses || viewB.AttackerDisabled != 0 || viewB.AttackerHits != nil || viewB.TargetAllocations != nil || viewB.ClaimedDefenderLosses != 0 {
		t.Fatalf("防御方视角空战报告投影异常：raw=%+v viewB=%+v", raw, viewB)
	}
	spec := SpectatorAirCombats(state)[0]
	if spec.EnemyLossesEstimated || spec.AttackerLosses != raw.AttackerLosses || spec.DefenderLosses != raw.DefenderLosses {
		t.Fatalf("观战视角空战报告应保留客观真实数据：raw=%+v spec=%+v", raw, spec)
	}

	// 3. 累计声称与台账投影校验。
	if state.AirClaims["A"] != raw.ClaimedDefenderLosses+raw.ClaimedGroundLosses {
		t.Fatalf("A 累计声称击落异常：got=%d want=%d", state.AirClaims["A"], raw.ClaimedDefenderLosses+raw.ClaimedGroundLosses)
	}
	if state.AirClaims["B"] != raw.ClaimedAttackerLosses {
		t.Fatalf("B 累计声称击落异常：got=%d want=%d", state.AirClaims["B"], raw.ClaimedAttackerLosses)
	}
	lossesA := VisibleLosses(state, "A")
	if lossesA["B"].ClaimedAircraft != state.AirClaims["A"] || lossesA["B"].AircraftTotal != 0 {
		t.Fatalf("对局中 A 看敌方台账应显示声称数且隐藏真实损机：%+v", lossesA["B"])
	}
	state.Outcome = &GameOutcome{Reason: "finished"}
	finalLossesA := VisibleLosses(state, "A")
	if finalLossesA["B"].ClaimedAircraft != state.AirClaims["A"] {
		t.Fatalf("终局后应保留声称数供复盘对照：%+v", finalLossesA["B"])
	}
}

func TestFogConfigBackendToggleFallsBackCleanly(t *testing.T) {
	state := sandboxState(t)
	state.Fog = FogConfig{DisableConfirmedVP: true, DisableAirCombatFog: true}

	bLedger := ledgerFor(&state, "B")
	bLedger.AircraftTotal = 4
	if got := ConfirmedVictoryPoints(state, "A")["A"]; got != 1.0 {
		t.Fatalf("后台关闭确认制 VP 时应回退实时计入敌机分：got=%.2f want=1.0", got)
	}

	report := AirCombatReport{
		ID: "r1", AttackerFaction: "A", DefenderFaction: "B",
		AttackerCount: 2, DefenderCount: 1,
		AttackerLosses: 1, DefenderLosses: 1,
		ClaimedAttackerLosses: 2, ClaimedDefenderLosses: 0,
		Summary: "raw",
	}
	state.AirCombats = []AirCombatReport{report}
	gotA := VisibleAirCombats(state, "A")[0]
	if gotA.DefenderLosses != 1 || gotA.EnemyLossesEstimated {
		t.Fatalf("后台关闭空战迷雾时应直接返回真实报告：%+v", gotA)
	}
}
