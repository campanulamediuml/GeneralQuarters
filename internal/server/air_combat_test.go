package server

import (
	"context"
	"net/http"
	"testing"

	"generalquarters/internal/game"
)

func TestAviationQueueThroughREST(t *testing.T) {
	client, _, _, cleanup := setupTestServer(t)
	defer cleanup()
	created := createTestPlayerRoom(t, client, "_fixture", "A", false)
	commands := []map[string]any{
		{"command_id": "cap-1", "type": "LAUNCH_CAP", "aircraft_ids": []string{"a2-cv-01-fighter-x1"}},
		{"command_id": "recon-1", "type": "LAUNCH_RECON", "aircraft_ids": []string{"a2-cv-04-dive_bomber-x1"}, "heading": "W", "sector_width": 60},
		{"command_id": "priority-1", "type": "PRIORITIZE_AIR_TASK", "aircraft_id": "a2-cv-04-dive_bomber-x1"},
	}
	for _, command := range commands {
		var response map[string]any
		if status := client.call(t, http.MethodPost, "/api/v1/rooms/"+created.RoomID+"/commands", command, &response); status != http.StatusOK {
			t.Fatalf("航空命令%s状态码%d：%+v", command["type"], status, response)
		}
	}
	var view testView
	if status := client.call(t, http.MethodGet, "/api/v1/rooms/"+created.RoomID+"/state", nil, &view); status != http.StatusOK {
		t.Fatal("读取航空队列失败")
	}
	if len(view.Aviation.Tasks) != 2 || view.Aviation.Tasks[0].Kind != "recon" || view.Aviation.Tasks[0].QueuePosition != 1 || view.Aviation.Tasks[1].QueuePosition != 2 {
		t.Fatalf("REST队列投影错误：%+v", view.Aviation.Tasks)
	}
}

func TestAirCombatResolutionThroughREST(t *testing.T) {
	client, _, database, cleanup := setupTestServer(t)
	defer cleanup()
	created := createTestRoom(t, client, "_fixture", true)
	room, err := database.Room(context.Background(), created.RoomID)
	if err != nil {
		t.Fatal(err)
	}
	room.State.Aircraft = map[string]*game.AirUnit{
		"strike-a": {AircraftState: game.AircraftState{ID: "strike-a", Faction: "A", Model: "SB2C", Kind: "dive_bomber", Status: "attack", Strength: 2, AirCombat: 2, AntiShip: 4, TaskID: "strike-a", TaskKind: "attack", Coord: "0608", TargetCoord: "0608", RemainingRange: 12, MaxRange: 12, Engaged: true}, CarrierID: "a2-cv-01"},
		"escort-a": {AircraftState: game.AircraftState{ID: "escort-a", Faction: "A", Model: "F6F", Kind: "fighter", Status: "attack", Strength: 2, AirCombat: 5, TaskID: "strike-a", TaskKind: "attack", Coord: "0608", TargetCoord: "0608", RemainingRange: 13, MaxRange: 13, Engaged: true}, CarrierID: "a2-cv-01"},
		"cap-b":    {AircraftState: game.AircraftState{ID: "cap-b", Faction: "B", Model: "A6M", Kind: "fighter", Status: "cap", Strength: 2, AirCombat: 5, TaskID: "cap-b", TaskKind: "cap", Coord: "0608", RemainingRange: 13, MaxRange: 13}, CarrierID: "b-cv-01"},
	}
	room.State.Units["b-cv-01"].Coord = "0608"
	room.State.RNGState = 42
	// 存档是 gzip blob，测试不该自己拼格式：用 store 提供的写入口把状态换掉。
	if err := database.ReplaceState(context.Background(), created.RoomID, room.State); err != nil {
		t.Fatal(err)
	}
	joinTestRoom(t, client, created, "A")
	// ready 只回一条回执，结算后的状态要另外拉。
	if status := client.call(t, http.MethodPost, "/api/v1/rooms/"+created.RoomID+"/ready", map[string]any{"ready": true}, nil); status != http.StatusOK {
		t.Fatalf("Ready结算状态码%d", status)
	}
	var resolved testView
	if status := client.call(t, http.MethodGet, "/api/v1/rooms/"+created.RoomID+"/state", nil, &resolved); status != http.StatusOK {
		t.Fatalf("结算后读状态码%d", status)
	}
	if resolved.Turn != 2 || len(resolved.AirCombats) != 1 {
		t.Fatalf("REST没有返回空战报告：回合%d 报告%+v", resolved.Turn, resolved.AirCombats)
	}
	report := resolved.AirCombats[0]
	if report.AttackerCount != 2 || report.DefenderCount != 0 || report.DefenderSizeBand != game.AirSizeSmall || report.AttackerFaction != "A" || report.DefenderFaction != "B" {
		t.Fatalf("REST空战报告应保留己方精确数量并隐藏敌方数量：%+v", report)
	}
	persisted, err := database.Room(context.Background(), created.RoomID)
	if err != nil {
		t.Fatal(err)
	}
	if len(persisted.State.AirCombats) != 1 || persisted.State.AirCombats[0].ID != report.ID || persisted.State.AirCombats[0].DefenderCount != 1 {
		t.Fatalf("空战报告没有按真实状态持久化：%+v", persisted.State.AirCombats)
	}
}

func TestCrossCarrierStrikeUsesSingleTaskThroughREST(t *testing.T) {
	client, _, _, cleanup := setupTestServer(t)
	defer cleanup()
	created := createTestPlayerRoom(t, client, "_fixture", "A", false)
	// 任务号是服务端发号器给的（task-<序号>-<类型>），客户端不该猜：
	// 第一次出击后先读一次状态，把 task_id 拿去加入后两架。
	first := map[string]any{"command_id": "strike-1", "type": "LAUNCH_STRIKE", "aircraft_ids": []string{"a2-cv-01-dive_bomber-x1"}}
	if status := client.call(t, http.MethodPost, "/api/v1/rooms/"+created.RoomID+"/commands", first, nil); status != http.StatusOK {
		t.Fatalf("首次攻击命令状态码%d", status)
	}
	var early testView
	if status := client.call(t, http.MethodGet, "/api/v1/rooms/"+created.RoomID+"/state", nil, &early); status != http.StatusOK {
		t.Fatal("读取首次攻击编队失败")
	}
	if len(early.Aviation.Tasks) != 1 {
		t.Fatalf("首次出击应该只有一个编队：%+v", early.Aviation.Tasks)
	}
	taskID := early.Aviation.Tasks[0].ID
	commands := []map[string]any{
		{"command_id": "strike-2", "type": "LAUNCH_STRIKE", "aircraft_ids": []string{"a2-cv-02-dive_bomber-x1"}, "task_id": taskID},
		{"command_id": "strike-3", "type": "LAUNCH_STRIKE", "aircraft_ids": []string{"a2-cv-03-dive_bomber-x1"}, "task_id": taskID},
	}
	for _, command := range commands {
		var response map[string]any
		if status := client.call(t, http.MethodPost, "/api/v1/rooms/"+created.RoomID+"/commands", command, &response); status != http.StatusOK {
			t.Fatalf("跨母舰攻击命令状态码%d：%+v", status, response)
		}
	}
	var view testView
	if status := client.call(t, http.MethodGet, "/api/v1/rooms/"+created.RoomID+"/state", nil, &view); status != http.StatusOK {
		t.Fatal("读取攻击编队失败")
	}
	if len(view.Aviation.Tasks) != 1 {
		t.Fatalf("同一攻击任务被拆成多个编队：%+v", view.Aviation.Tasks)
	}
	task := view.Aviation.Tasks[0]
	if task.ID != taskID || len(task.AircraftIDs) != 3 || len(task.CarrierIDs) != 3 {
		t.Fatalf("跨母舰没有加入同一task_id：%+v", task)
	}
}

// 准备打击走完整条 WebSocket 链路：拖进打击栏只建组（staged，算子不离舰），
// 选目标前的预估是只读 RPC——返回时间表，但编队仍然没有目标；确认后才下发 SET_STRIKE_TARGET。
func TestStrikePreviewThroughRPC(t *testing.T) {
	client, _, database, cleanup := setupTestServer(t)
	defer cleanup()
	created := createTestPlayerRoom(t, client, "_fixture", "A", false)
	room, err := database.Room(context.Background(), created.RoomID)
	if err != nil {
		t.Fatal(err)
	}
	// 机场始终可以直接打：夹具里挑一座对方机场当目标。
	target := ""
	for _, airfield := range room.State.Airfields {
		if airfield != nil && airfield.Faction != "A" {
			target = airfield.Coord
			break
		}
	}
	if target == "" {
		t.Fatal("夹具里应有一座对方机场")
	}

	stage := map[string]any{"command_id": "stage-1", "type": "LAUNCH_STRIKE", "aircraft_ids": []string{"a2-cv-01-dive_bomber-x1"}}
	var accepted map[string]any
	if status := client.call(t, http.MethodPost, "/api/v1/rooms/"+created.RoomID+"/commands", stage, &accepted); status != http.StatusOK {
		t.Fatalf("准备打击命令状态码%d：%+v", status, accepted)
	}
	path := "/api/v1/rooms/" + created.RoomID
	var staged testView
	if status := client.call(t, http.MethodGet, path+"/state", nil, &staged); status != http.StatusOK {
		t.Fatal("读取准备打击编队失败")
	}
	if len(staged.Aviation.Tasks) != 1 || !staged.Aviation.Tasks[0].Staged {
		t.Fatalf("拖进打击栏应建立准备打击编队：%+v", staged.Aviation.Tasks)
	}
	if staged.Aviation.Tasks[0].AirborneCount != 0 {
		t.Fatalf("准备打击不该有算子升空：%+v", staged.Aviation.Tasks[0])
	}
	taskID := staged.Aviation.Tasks[0].ID

	var preview game.StrikePreview
	if status := client.call(t, http.MethodPost, path+"/strike_preview", map[string]any{"task_id": taskID, "coord": target}, &preview); status != http.StatusOK {
		t.Fatalf("预估状态码%d：%+v", status, preview)
	}
	if preview.TurnsToTarget <= 0 || preview.TurnsToLanded <= preview.TurnsToTarget || preview.ETATarget == "" {
		t.Fatalf("预估时间表不完整：%+v", preview)
	}
	var untouched testView
	if status := client.call(t, http.MethodGet, path+"/state", nil, &untouched); status != http.StatusOK {
		t.Fatal("读取预估后的状态失败")
	}
	// 只读：预估过之后编队仍是准备打击，没有目标。
	if len(untouched.Aviation.Tasks) != 1 || !untouched.Aviation.Tasks[0].Staged || untouched.Aviation.Tasks[0].TargetCoord != "" {
		t.Fatalf("预估不该改动编队：%+v", untouched.Aviation.Tasks)
	}
	var rejected map[string]any
	if status := client.call(t, http.MethodPost, path+"/strike_preview", map[string]any{"task_id": taskID, "coord": "9999"}, &rejected); status != http.StatusConflict {
		t.Fatalf("地图外的目标应返回 409，实际 %d：%+v", status, rejected)
	}

	// 确认：真正下发目标，编队不再是准备打击。
	confirm := map[string]any{"command_id": "target-1", "type": "SET_STRIKE_TARGET", "aircraft_id": taskID, "task_id": taskID, "coord": target}
	if status := client.call(t, http.MethodPost, path+"/commands", confirm, &accepted); status != http.StatusOK {
		t.Fatalf("确认目标命令状态码%d：%+v", status, accepted)
	}
	var committed testView
	if status := client.call(t, http.MethodGet, path+"/state", nil, &committed); status != http.StatusOK {
		t.Fatal("读取确认后的编队失败")
	}
	if len(committed.Aviation.Tasks) != 1 || committed.Aviation.Tasks[0].Staged || committed.Aviation.Tasks[0].TargetCoord != target {
		t.Fatalf("确认后应成为正式打击编队：%+v", committed.Aviation.Tasks)
	}
}
