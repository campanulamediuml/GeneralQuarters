package game

import (
	"strings"
	"testing"
)

func TestSurrenderEndsGameAtCurrentScore(t *testing.T) {
	state := State{
		Turn:  9,
		Phase: PhaseBattle,
		Objectives: []Objective{
			{ID: "vp", Kind: ObjectiveScore},
			{ID: "supply", Kind: ObjectiveSupplies, Faction: "B", Coord: "1611", Value: 20, Points: 20},
		},
		Losses: map[string]*LossLedger{
			"A": {AircraftTotal: 2},
			"B": {Ships: []ShipLoss{{ID: "b-dd", Name: "潮", Type: "DD"}}, AircraftTotal: 5},
		},
	}

	events := Surrender(&state, "A")
	if len(events) != 1 || events[0].Type != "game_over" || events[0].Audience != "all" {
		t.Fatalf("投降应向双方发布一次终局事件：%+v", events)
	}
	outcome := state.Outcome
	if outcome == nil || outcome.Winner != "B" || outcome.Level != VictoryLevelStrategic || outcome.Turn != 9 || !outcome.TurnCap {
		t.Fatalf("投降结果错误：%+v", outcome)
	}
	// 规则书 14.1：投降同样按终局规则 100% 确认结算（含未完成普通投送目标的 20 点阻止分）：
	// A 击沉 B 的驱逐舰(1) + 击落 5 算子(1.25) + 阻止 B 投送(20) = 22.25；B 击落 A 2 算子 = 0.5。
	if outcome.Scores["A"] != 22.25 || outcome.Scores["B"] != 0.5 {
		t.Fatalf("投降没有按终局规则结算积分：%+v", outcome.Scores)
	}
	if !strings.Contains(outcome.Reason, "A方投降") || !strings.Contains(outcome.Reason, "终局 VP 22.25:0.5") {
		t.Fatalf("终局原因没有说明投降方和终局积分：%q", outcome.Reason)
	}
	if again := Surrender(&state, "B"); len(again) != 0 || state.Outcome != outcome {
		t.Fatal("重复投降不能覆盖首次结果或重复发布事件")
	}
}

func TestSurrenderValidationBypassesDeploymentLocksOnly(t *testing.T) {
	state := State{Phase: PhaseDeploy, EntryCompletedTurns: map[string]int{"A": 1}, Turn: 1}
	if err := ValidateOrder(state, "A", Order{Type: "SURRENDER"}); err != nil {
		t.Fatalf("部署阶段应允许投降：%v", err)
	}
	state.Phase = PhaseBattle
	if err := ValidateOrder(state, "A", Order{Type: "SURRENDER"}); err != nil {
		t.Fatalf("进场作业锁不应阻止投降：%v", err)
	}
	if err := ValidateOrder(state, "C", Order{Type: "SURRENDER"}); err == nil {
		t.Fatal("非法阵营不能投降")
	}
	state.Outcome = &GameOutcome{Winner: "B"}
	if err := ValidateOrder(state, "A", Order{Type: "SURRENDER"}); err == nil {
		t.Fatal("对局结束后不能重复投降")
	}
}
