package game

import (
	"strings"
	"testing"
)

// 对局中的战果分是声称制：敌机按我方声称击落计分，敌舰被飞行员报沉即计分，
// 核实不实才回退；终局后才换成 100% 真实的最终比分。
func TestReportedVPCountsClaimsUntilFinished(t *testing.T) {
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

	// A 声称击落 5 架（真实 8），B 声称击落 20 架（真实 4，日军注水）。
	state.AirClaims = map[string]int{"A": 5, "B": 20}

	// 对局中 A 视角：我方分 = 已确认敌舰 + 声称击落 5；敌方分 = 我方真实损舰 + 我方真实损机 4。
	vpA := ReportedVictoryPoints(state, "A")
	if vpA["A"] != aShipVP+5*scorePerAircraft {
		t.Fatalf("对局中 A 视角的我方分应按声称击落计：got=%.2f want=%.2f", vpA["A"], aShipVP+5*scorePerAircraft)
	}
	if vpA["B"] != bShipVP+4*scorePerAircraft {
		t.Fatalf("对局中 A 视角的敌方栏应包含己方真实损机分：got=%.2f want=%.2f", vpA["B"], bShipVP+1)
	}
	aircraftLines := 0
	for _, line := range ReportedScoreBreakdown(state, "A")["A"] {
		if line.Kind == "aircraft" {
			aircraftLines++
			if line.Count != 5 || strings.Contains(line.Text, "8") {
				t.Fatalf("敌机条目应是声称击落 5，不得泄露真实 8：%+v", line)
			}
		}
	}
	if aircraftLines != 1 {
		t.Fatalf("A 得分明细应恰好有一条声称击落条目，实际 %d", aircraftLines)
	}

	// 对局中 B 视角对称：B 按 20 架注水计分，A 栏含 A 自己真实损失的 8 架。
	vpB := ReportedVictoryPoints(state, "B")
	if vpB["B"] != bShipVP+20*scorePerAircraft {
		t.Fatalf("对局中 B 视角的我方分应按声称击落计：got=%.2f want=%.2f", vpB["B"], bShipVP+5)
	}
	if vpB["A"] != aShipVP+8*scorePerAircraft {
		t.Fatalf("对局中 B 视角的敌方栏应包含己方真实损机分：got=%.2f want=%.2f", vpB["A"], aShipVP+2)
	}

	// 真实台账里有、但既没确认也没被报沉的敌舰：对局中不计分。
	state.ConfirmedLosses["A"].Ships = map[string]bool{}
	if got := ReportedVictoryPoints(state, "A")["A"]; got != 5*scorePerAircraft {
		t.Fatalf("未确认也未被报沉的敌舰不应计分：got=%.2f want=%.2f", got, 5*scorePerAircraft)
	}

	// 任意终局（投降、目标达成或达到回合上限）：统一按 FinalVictoryPoints 100% 真实结算（规则书 14.1）。
	finalVP := FinalVictoryPoints(state)
	state.Outcome = &GameOutcome{Winner: "A", Reason: "test", Scores: finalVP}
	if got := ReportedVictoryPoints(state, "A"); got["A"] != finalVP["A"] || got["B"] != finalVP["B"] {
		t.Fatalf("终局应解锁完整终局真实 VP：got=%v want=%v", got, finalVP)
	}

	// 打满回合上限终局（TurnCap=true）：同样与 FinalVictoryPoints 一致。
	state.Outcome = &GameOutcome{Winner: "A", Reason: "turn cap", Scores: finalVP, TurnCap: true}
	if got := ReportedVictoryPoints(state, "A"); got["A"] != finalVP["A"] || got["B"] != finalVP["B"] {
		t.Fatalf("回合上限终局应与 FinalVictoryPoints 严格一致：got=%v want=%v", got, finalVP)
	}
}

func TestFogConfigBackendToggleFallsBackCleanly(t *testing.T) {
	state := sandboxState(t)
	state.Fog = FogConfig{DisableConfirmedVP: true, DisableAirCombatFog: true}

	bLedger := ledgerFor(&state, "B")
	bLedger.AircraftTotal = 4
	if got := ReportedVictoryPoints(state, "A")["A"]; got != 1.0 {
		t.Fatalf("后台关闭确认制 VP 时应回退实时计入真实敌机分：got=%.2f want=1.0", got)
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
