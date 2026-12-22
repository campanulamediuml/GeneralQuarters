package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"generalquarters/internal/game"
	"generalquarters/internal/store"
)

func TestLevelFourContactShipNamesAcrossPlayerAndSpectatorViews(t *testing.T) {
	database, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	app := New(database, testContentRoot(t), false, "")
	mux := http.NewServeMux()
	app.RegisterRoutes(mux)
	httpServer := httptest.NewServer(mux)
	defer httpServer.Close()
	a := newTestClient(t, httpServer.URL)
	created := createTestPlayerRoom(t, a, "_fixture", "A", false)
	b := newTestClient(t, a.base)
	joinTestRoom(t, b, created, "B")

	ctx := context.Background()
	room, err := database.Room(ctx, created.RoomID)
	if err != nil {
		t.Fatal(err)
	}
	own := game.Unit{ID: "a-cv", FleetID: "A1", Name: "企业", Type: "CV", Faction: "A", Coord: "0101", Strength: 10, MaxStrength: 10}
	enemy := game.Unit{ID: "b-cv", FleetID: "B1", Name: "赤城", Type: "CV", Faction: "B", Coord: "3030", Strength: 10, MaxStrength: 10}
	room.State.Phase = "battle"
	room.State.Units = map[string]*game.Unit{"a-cv": &own, "b-cv": &enemy}
	room.State.Contacts = map[string]map[string]*game.FleetContact{
		"A": {"B1": {FleetID: "B1", PublicID: "fleet_9f4c2a71d83b6e105ca8f720", Faction: "B", Level: 4, Coord: "3030", DisplayCoord: "3030", Count: 1, Members: []game.Unit{enemy}}},
	}
	actor, err := app.actorRoom(created.RoomID)
	if err != nil {
		t.Fatal(err)
	}
	actor.room.State = room.State

	type identityView struct {
		Units  []game.Unit       `json:"units"`
		Fleets []game.FleetGroup `json:"fleets"`
	}
	var aView identityView
	if status := a.call(t, http.MethodGet, "/api/v1/rooms/"+created.RoomID+"/state", nil, &aView); status != http.StatusOK {
		t.Fatalf("读取 A 的 4 级敌情视图失败：%d", status)
	}
	if len(aView.Units) != 2 {
		t.Fatalf("A 应看到己方舰船和 4 级敌舰，实际：%+v", aView.Units)
	}
	for _, unit := range aView.Units {
		switch unit.ID {
		case "a-cv":
			if unit.Name != "企业" {
				t.Fatalf("A 的己方舰名被脱敏：%+v", unit)
			}
		case "b-cv":
			if unit.Name != "CV" || unit.ContactLevel != 4 {
				t.Fatalf("A 的 4 级敌舰应按舰种显示：%+v", unit)
			}
		}
	}
	for _, fleet := range aView.Fleets {
		if fleet.Faction == "B" && fleet.FleetID != "fleet_9f4c2a71d83b6e105ca8f720" {
			t.Fatalf("A 的敌方编队应使用连续接触公开 ID：%+v", fleet)
		}
		for _, member := range fleet.Members {
			if member.ID == "b-cv" && (member.Name != "CV" || member.FleetID != "fleet_9f4c2a71d83b6e105ca8f720") {
				t.Fatalf("A 的 4 级敌方编队泄漏真实身份：%+v", fleet)
			}
		}
	}

	var bView identityView
	if status := b.call(t, http.MethodGet, "/api/v1/rooms/"+created.RoomID+"/state", nil, &bView); status != http.StatusOK {
		t.Fatalf("读取 B 的己方视图失败：%d", status)
	}
	if len(bView.Units) != 1 || bView.Units[0].Name != "赤城" {
		t.Fatalf("B 应看到己方真实舰名：%+v", bView.Units)
	}

	players, err := database.Players(ctx, created.RoomID)
	if err != nil {
		t.Fatal(err)
	}
	spectator := buildSpectateView(room, players, nil)
	spectatorUnits := spectator["units"].([]game.Unit)
	if len(spectatorUnits) != 2 {
		t.Fatalf("观战应看到双方舰船：%+v", spectatorUnits)
	}
	for _, unit := range spectatorUnits {
		if unit.ID == "b-cv" && unit.Name != "赤城" {
			t.Fatalf("观战应保留真实舰名：%+v", unit)
		}
	}
	if room.State.Units["b-cv"].Name != "赤城" || room.State.Contacts["A"]["B1"].Members[0].Name != "赤城" {
		t.Fatal("生成私有或观战视图时修改了真实战局")
	}
}

func TestPrivateEventsMaskEnemyShipNamesWithoutMutatingStoredEvents(t *testing.T) {
	state := game.State{Units: map[string]*game.Unit{
		"a-cv": {ID: "a-cv", Name: "企业", Type: "CV", Faction: "A"},
		"b-cv": {ID: "b-cv", Name: "赤城", Type: "CV", Faction: "B"},
	}}
	stored := []store.Event{{ID: 1, Text: "企业攻击赤城"}}
	visible := privateEvents(state, "A", stored)
	if len(visible) != 1 || visible[0].Text != "企业攻击CV" {
		t.Fatalf("私有战报未按舰种脱敏：%+v", visible)
	}
	if stored[0].Text != "企业攻击赤城" {
		t.Fatal("私有战报投影修改了存储事件")
	}
}
