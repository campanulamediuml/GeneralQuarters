package server

import (
	"context"
	"net/http"
	"testing"

	"generalquarters/internal/game"
)

func TestSurfaceBattleReportPlayerAndSpectatorSnapshots(t *testing.T) {
	a, _, database, cleanup := setupTestServer(t)
	defer cleanup()
	created := createTestRoom(t, a, "_fixture", false)
	room, err := database.Room(context.Background(), created.RoomID)
	if err != nil {
		t.Fatal(err)
	}
	ownBefore, ownAfter := game.SurfaceShipState{Strength: 6, MaxStrength: 6}, game.SurfaceShipState{Strength: 5, MaxStrength: 6, Fire: "small"}
	enemyBefore, enemyAfter := game.SurfaceShipState{Strength: 4, MaxStrength: 4}, game.SurfaceShipState{Strength: 3, MaxStrength: 4}
	room.State.SurfaceBattleReports = []game.SurfaceBattleReport{{
		ID: "surface-test", Turn: 3, Coord: "0101",
		Fleets: []game.SurfaceFleetReport{
			{FleetID: "af", FleetName: "美军战队", Faction: "A", TargetFleetID: "bf", Ships: []game.SurfaceBattleShip{{ID: "a-bb", Name: "华盛顿", Type: "BB", Faction: "A", Before: &ownBefore, After: &ownAfter}}},
			{FleetID: "bf", FleetName: "日军战队", Faction: "B", TargetFleetID: "af", Ships: []game.SurfaceBattleShip{{ID: "b-ca", Name: "摩耶", Type: "CA", Faction: "B", Before: &enemyBefore, After: &enemyAfter}}},
		},
		InitiativeOrder: []string{"af", "bf"},
		Actions: []game.SurfaceBattleAction{{
			Sequence: 1, Phase: "gunnery", Kind: "gunnery", AttackerFleetID: "af", AttackerID: "a-bb", AttackerName: "华盛顿", AttackerType: "BB", AttackerFaction: "A",
			TargetFleetID: "bf", TargetID: "b-ca", TargetName: "摩耶", TargetType: "CA", TargetFaction: "B", Shots: 8, Hits: 2, TargetBefore: &enemyBefore, TargetAfter: &enemyAfter,
		}},
		Summary: "真实炮战摘要",
	}}
	if room.State.Contacts == nil {
		room.State.Contacts = map[string]map[string]*game.FleetContact{}
	}
	room.State.Contacts["A"] = map[string]*game.FleetContact{"bf": {FleetID: "bf", Faction: "B", PublicID: "fleet_surface_enemy"}}
	if err := database.ReplaceState(context.Background(), created.RoomID, room.State); err != nil {
		t.Fatal(err)
	}
	b := newTestClient(t, a.base)
	joinTestRoom(t, a, created, "A")
	joinTestRoom(t, b, created, "B")

	var view struct {
		Reports []game.SurfaceBattleReport `json:"surface_battle_reports"`
	}
	if status := a.call(t, http.MethodGet, "/api/v1/rooms/"+created.RoomID+"/state", nil, &view); status != http.StatusOK {
		t.Fatalf("读取玩家炮战报告失败：%d", status)
	}
	if len(view.Reports) != 1 {
		t.Fatalf("玩家快照缺少炮战报告：%+v", view.Reports)
	}
	report := view.Reports[0]
	if report.Fleets[1].FleetID != "fleet_surface_enemy" || report.Fleets[1].Ships[0].Name != "CA" || report.Fleets[1].Ships[0].Before != nil || report.Fleets[1].Ships[0].After != nil {
		t.Fatalf("HTTP 玩家快照没有应用炮战迷雾：%+v", report)
	}
	if report.Actions[0].TargetFleetID != "fleet_surface_enemy" || report.Actions[0].TargetName != "CA" || report.Actions[0].TargetBefore != nil {
		t.Fatalf("HTTP 炮击动作没有同步脱敏：%+v", report.Actions[0])
	}
	if report.Fleets[0].Ships[0].After == nil || report.Fleets[0].Ships[0].After.Strength != 5 {
		t.Fatalf("本方舰船应保留真实战后状态：%+v", report.Fleets[0])
	}

	players, err := database.Players(context.Background(), created.RoomID)
	if err != nil {
		t.Fatal(err)
	}
	spectator := buildSpectateView(room, players, nil)["surface_battle_reports"].([]game.SurfaceBattleReport)
	if len(spectator) != 1 || spectator[0].Fleets[1].Ships[0].Name != "摩耶" || spectator[0].Fleets[1].Ships[0].After == nil || spectator[0].Summary != "真实炮战摘要" {
		t.Fatalf("观战快照应保留完整炮战报告：%+v", spectator)
	}
}
