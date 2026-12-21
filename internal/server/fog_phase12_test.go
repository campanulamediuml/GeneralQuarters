package server

import (
	"context"
	"net/http"
	"testing"

	"generalquarters/internal/game"
)

func TestFogPhase12PlayerVsSpectatorSnapshots(t *testing.T) {
	a, _, database, cleanup := setupTestServer(t)
	defer cleanup()
	created := createTestRoom(t, a, "_fixture", false)
	room, err := database.Room(context.Background(), created.RoomID)
	if err != nil {
		t.Fatal(err)
	}
	room.State.Phase = "battle"
	room.State.Losses = map[string]*game.LossLedger{
		"A": {AircraftTotal: 2, Aircraft: []game.AircraftLoss{{Model: "F6F", Kind: "fighter", Count: 2}}},
		"B": {AircraftTotal: 6, Aircraft: []game.AircraftLoss{{Model: "A6M", Kind: "fighter", Count: 6}}},
	}
	room.State.AirClaims = map[string]int{"A": 9, "B": 3}
	room.State.AirCombats = []game.AirCombatReport{{
		ID:                    "ac-1",
		Turn:                  1,
		Coord:                 "0608",
		Target:                "group",
		AttackerFaction:       "A",
		DefenderFaction:       "B",
		AttackerCount:         4,
		DefenderCount:         3,
		AttackerLosses:        1,
		DefenderLosses:        2,
		DefenderDisabled:      1,
		ClaimedAttackerLosses: 3,
		ClaimedDefenderLosses: 4,
		Summary:               "真实摘要",
		AttackerSummary:       "攻击方声称摘要",
		DefenderSummary:       "防御方声称摘要",
	}}
	if err := database.ReplaceState(context.Background(), created.RoomID, room.State); err != nil {
		t.Fatal(err)
	}
	b := newTestClient(t, a.base)
	joinTestRoom(t, a, created, "A")
	joinTestRoom(t, b, created, "B")

	type fogView struct {
		Scores         map[string]float64          `json:"scores"`
		ScoresFinal    bool                        `json:"scores_final"`
		ScoreBreakdown map[string][]game.ScoreLine `json:"score_breakdown"`
		Losses         map[string]game.LossLedger  `json:"losses"`
		AirCombats     []game.AirCombatReport      `json:"air_combats"`
	}

	var aView fogView
	if status := a.call(t, http.MethodGet, "/api/v1/rooms/"+created.RoomID+"/state", nil, &aView); status != http.StatusOK {
		t.Fatalf("读取 A 视图失败：%d", status)
	}
	if aView.ScoresFinal {
		t.Fatal("对局未结束时 scores_final 应为 false")
	}
	// 声称制：A 声称击落 9 架（真实 6），按 9 × 0.25 = 2.25 计分。
	if aView.Scores["A"] != 2.25 {
		t.Fatalf("对局中 A 视图应按声称击落 9 架计分：got=%.2f want=2.25", aView.Scores["A"])
	}
	if aView.Scores["B"] != 0.5 {
		t.Fatalf("对局中 A 视图敌方栏应计入己方已知的 2 架飞机损失（0.5 分）：got=%.2f", aView.Scores["B"])
	}
	if aView.Losses["B"].AircraftTotal != 9 || aView.Losses["B"].ClaimedAircraft != 0 {
		t.Fatalf("对局中 A 看敌方台账应直接显示击落 9，不下发另一套声称字段：%+v", aView.Losses["B"])
	}
	if len(aView.AirCombats) != 1 || aView.AirCombats[0].AttackerCount != 4 || aView.AirCombats[0].DefenderCount != 0 || aView.AirCombats[0].DefenderSizeBand != game.AirSizeSmall || aView.AirCombats[0].DefenderLosses != 4 || aView.AirCombats[0].EnemyLossesEstimated || aView.AirCombats[0].ClaimedDefenderLosses != 0 || aView.AirCombats[0].Summary != "攻击方声称摘要" {
		t.Fatalf("A 视图空战报告应展示己方精确数量、敌方规模档位和直接击落数：%+v", aView.AirCombats)
	}

	// 观战视角始终看到真实 VP、真实台账与真实空战报告。
	players, err := database.Players(context.Background(), created.RoomID)
	if err != nil {
		t.Fatal(err)
	}
	spec := buildSpectateView(room, players, nil)
	specScores := spec["scores"].(map[string]float64)
	if specScores["A"] != 1.5 || specScores["B"] != 0.5 {
		t.Fatalf("观战视角应显示真实实时 VP（1.5 : 0.5）：%+v", specScores)
	}
	specCombats := spec["air_combats"].([]game.AirCombatReport)
	if len(specCombats) != 1 || specCombats[0].DefenderLosses != 2 || specCombats[0].EnemyLossesEstimated {
		t.Fatalf("观战视角空战报告应保留客观真值：%+v", specCombats)
	}

	// 终局后（B 投降），A 视图立刻解锁 100% 确认的最终 VP 与真实敌机损失，同时保留声称数供对照。
	if status := b.call(t, http.MethodPost, "/api/v1/rooms/"+created.RoomID+"/commands", map[string]any{"command_id": "surrender-b-1", "type": "SURRENDER"}, nil); status != http.StatusOK {
		t.Fatalf("B 投降失败：%d", status)
	}
	var aFinal fogView
	if status := a.call(t, http.MethodGet, "/api/v1/rooms/"+created.RoomID+"/state", nil, &aFinal); status != http.StatusOK {
		t.Fatalf("读取 A 终局视图失败：%d", status)
	}
	// 终局后（B 投降），A 视图立刻解锁 100% 确认的最终 VP（含真实敌机 1.5 + 阻止未完成投送 3 = 4.5）与真实敌机损失，同时保留声称数供对照。
	if !aFinal.ScoresFinal || aFinal.Scores["A"] != 4.5 || aFinal.Losses["B"].AircraftTotal != 6 || aFinal.Losses["B"].ClaimedAircraft != 9 {
		t.Fatalf("终局视图应解锁终局真实 VP（4.5）与真实敌机损失（6）并保留声称（9）：%+v", aFinal)
	}
}

func TestFogPhase34ServerWreckagesAndBDASnapshot(t *testing.T) {
	a, _, database, cleanup := setupTestServer(t)
	defer cleanup()
	created := createTestRoom(t, a, "_fixture", false)
	room, err := database.Room(context.Background(), created.RoomID)
	if err != nil {
		t.Fatal(err)
	}
	room.State.Phase = "battle"
	room.State.Turn = 5
	room.State.Losses = map[string]*game.LossLedger{
		"B": {
			ShipTotal: 1,
			Ships: []game.ShipLoss{{
				Turn: 5, ID: "b-ca-sunk", Name: "青叶", Type: "CA", Fleet: "MO",
			}},
		},
	}
	room.State.Wreckages = map[string]*game.Wreckage{
		"wreck-b-ca-sunk": {
			ID: "wreck-b-ca-sunk", ShipID: "b-ca-sunk", ShipName: "青叶", ShipType: "CA",
			Faction: "B", FleetID: "MO", Coord: "0506", Turn: 5, ExpiresTurn: 29,
			ObservedBy: map[string]bool{"B": true},
		},
	}
	if err := database.ReplaceState(context.Background(), created.RoomID, room.State); err != nil {
		t.Fatal(err)
	}
	b := newTestClient(t, a.base)
	joinTestRoom(t, a, created, "A")
	joinTestRoom(t, b, created, "B")

	type bdaView struct {
		Scores    map[string]float64         `json:"scores"`
		Losses    map[string]game.LossLedger `json:"losses"`
		Wreckages []game.Wreckage            `json:"wreckages"`
	}

	var aView, bView bdaView
	if status := a.call(t, http.MethodGet, "/api/v1/rooms/"+created.RoomID+"/state", nil, &aView); status != http.StatusOK {
		t.Fatalf("读取 A 视图失败：%d", status)
	}
	if status := b.call(t, http.MethodGet, "/api/v1/rooms/"+created.RoomID+"/state", nil, &bView); status != http.StatusOK {
		t.Fatalf("读取 B 视图失败：%d", status)
	}
	if aView.Scores["A"] != 0 || len(aView.Losses["B"].Ships) != 0 || len(aView.Wreckages) != 0 {
		t.Fatalf("未经 BDA 确认前，A 快照不应看到敌方沉船、残骸或计分：%+v", aView)
	}
	if len(bView.Losses["B"].Ships) != 1 || len(bView.Wreckages) != 1 {
		t.Fatalf("受击方 B 应能看到自己的沉船与残骸：%+v", bView)
	}
	players, err := database.Players(context.Background(), created.RoomID)
	if err != nil {
		t.Fatal(err)
	}
	spec := buildSpectateView(room, players, nil)
	specWrecks := spec["wreckages"].([]game.Wreckage)
	if len(specWrecks) != 1 || specWrecks[0].ShipID != "b-ca-sunk" {
		t.Fatalf("观战视角应直接看到全部残骸：%+v", specWrecks)
	}
}
