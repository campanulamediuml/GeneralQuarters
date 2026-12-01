package server

import (
	"net/http"
	"strings"
	"testing"
)

func TestMidwayEntryDeploymentFlow(t *testing.T) {
	a, _, _, cleanup := setupTestServer(t)
	defer cleanup()
	created := createTestPlayerRoom(t, a, "_midway", "A", false)
	b := newTestClient(t, a.base)
	var joined roomResponse
	if status := b.call(t, http.MethodPost, "/api/v1/rooms/join", map[string]any{"name": "B", "token": created.JoinToken, "faction": "B"}, &joined); status != http.StatusOK {
		t.Fatalf("加入房间状态码%d", status)
	}

	initial := fetchViewMap(t, a, created.RoomID)
	entry, _ := initial["entry"].(map[string]any)
	if available, _ := entry["available"].(bool); !available {
		t.Fatal("中途岛美军开局应有待进场舰队")
	}
	for _, raw := range initial["units"].([]any) {
		unit, _ := raw.(map[string]any)
		if strings.HasPrefix(unit["id"].(string), "a-cv-") {
			t.Fatalf("点击进场前美军航母不该已经在场上：%+v", unit)
		}
	}
	placeSubmarines(t, a, created.RoomID)
	if status := a.call(t, http.MethodPost, "/api/v1/rooms/"+created.RoomID+"/ready", map[string]any{"ready": true}, nil); status != http.StatusOK {
		t.Fatalf("美军不进场也应能完成开局部署：%d", status)
	}
	placeSubmarines(t, b, created.RoomID)
	if status := b.call(t, http.MethodPost, "/api/v1/rooms/"+created.RoomID+"/ready", map[string]any{"ready": true}, nil); status != http.StatusOK {
		t.Fatalf("日军完成开局部署失败：%d", status)
	}
	if battle := fetchViewMap(t, a, created.RoomID); battle["phase"] != "battle" {
		t.Fatalf("未完成进场也应能正常开战：%v", battle["phase"])
	}

	// 对手先 ready，美军仍可在自己的操作阶段开始进场；部署未确认前不能结束回合。
	if status := b.call(t, http.MethodPost, "/api/v1/rooms/"+created.RoomID+"/ready", map[string]any{"ready": true}, nil); status != http.StatusOK {
		t.Fatalf("日军 ready 失败：%d", status)
	}
	if status := a.call(t, http.MethodPost, "/api/v1/rooms/"+created.RoomID+"/commands", map[string]any{"command_id": "entry-begin", "type": "BEGIN_ENTRY"}, nil); status != http.StatusOK {
		t.Fatalf("开始进场失败：%d", status)
	}
	deploying := fetchViewMap(t, a, created.RoomID)
	entry, _ = deploying["entry"].(map[string]any)
	if active, _ := entry["deploying"].(bool); !active || deploying["phase"] != "battle" {
		t.Fatalf("美军应进入单方部署且全局仍为 battle：%+v", deploying)
	}
	unitID, target := "", ""
	for _, raw := range deploying["units"].([]any) {
		unit, _ := raw.(map[string]any)
		if unit["id"] != "a-cv-enterprise" {
			continue
		}
		unitID = unit["id"].(string)
		from := unit["coord"].(string)
		for _, rawMove := range unit["legal_moves"].([]any) {
			if coord := rawMove.(string); coord != from {
				target = coord
				break
			}
		}
	}
	if unitID == "" || target == "" {
		t.Fatal("美军部署界面没有显示可拖动的 TF16")
	}
	enemy := fetchViewMap(t, b, created.RoomID)
	enemyEntry, _ := enemy["entry"].(map[string]any)
	if available, _ := enemyEntry["available"].(bool); available {
		t.Fatal("日军不应获得美军待命舰队")
	}
	for _, raw := range enemy["units"].([]any) {
		unit, _ := raw.(map[string]any)
		if strings.HasPrefix(unit["id"].(string), "a-cv-") {
			t.Fatalf("确认前日军不该看到美军进场航母：%+v", unit)
		}
	}
	for _, raw := range enemy["events"].([]any) {
		event, _ := raw.(map[string]any)
		if strings.Contains(event["text"].(string), "进入部署区") || event["type"] == "enemy_entry_reported" {
			t.Fatal("日军不应在美军确认前收到进场部署事件或战略通报")
		}
	}
	if status := a.call(t, http.MethodPost, "/api/v1/rooms/"+created.RoomID+"/ready", map[string]any{"ready": true}, nil); status != http.StatusBadRequest {
		t.Fatalf("确认进场前 ready 应被拒绝，实际%d", status)
	}
	if status := a.call(t, http.MethodPost, "/api/v1/rooms/"+created.RoomID+"/commands", map[string]any{"command_id": "entry-move", "type": "SET_MOVE", "unit_id": unitID, "coord": target}, nil); status != http.StatusOK {
		t.Fatalf("进场部署拖动失败：%d", status)
	}
	if !ownFleetAt(fetchViewMap(t, a, created.RoomID), "A", target) {
		t.Fatal("TF16 没有移动到选择的进场位置")
	}
	if status := a.call(t, http.MethodPost, "/api/v1/rooms/"+created.RoomID+"/commands", map[string]any{"command_id": "entry-confirm", "type": "CONFIRM_ENTRY"}, nil); status != http.StatusOK {
		t.Fatalf("确认进场失败：%d", status)
	}
	confirmed := fetchViewMap(t, a, created.RoomID)
	entry, _ = confirmed["entry"].(map[string]any)
	if active, _ := entry["deploying"].(bool); active {
		t.Fatal("确认后应退出单方部署")
	}
	if available, _ := entry["available"].(bool); available {
		t.Fatal("TF16/TF17 不该再次显示为可进场")
	}
	if entryLocked, _ := entry["locked"].(bool); !entryLocked {
		t.Fatal("确认进场后应标记本回合作业锁")
	}
	for _, raw := range confirmed["events"].([]any) {
		event, _ := raw.(map[string]any)
		if event["type"] == "enemy_entry_reported" {
			t.Fatal("发给日军的战略通报不该出现在美军私有视图")
		}
	}
	enemy = fetchViewMap(t, b, created.RoomID)
	noticeCount := 0
	for _, raw := range enemy["events"].([]any) {
		event, _ := raw.(map[string]any)
		if event["type"] != "enemy_entry_reported" {
			continue
		}
		noticeCount++
		if event["text"] != "情报通报：美军舰队已进入作战海域，概略方位已标入敌情图，具体编成不明，请组织侦察确认" {
			t.Fatalf("战略通报应提示概略方位但不泄露编成：%+v", event)
		}
	}
	if noticeCount != 1 {
		t.Fatalf("日军应持久保留且只收到一次战略通报，实际%d次", noticeCount)
	}
	contactCount := 0
	for _, raw := range enemy["units"].([]any) {
		unit, _ := raw.(map[string]any)
		if unit["faction"] != "A" {
			continue
		}
		level, _ := unit["contact_level"].(float64)
		if int(level) != 1 {
			t.Fatalf("美军进场舰队对日军应只显示1级情报：%+v", unit)
		}
		if unit["name"] != "敌方舰队" || unit["type"] != "" {
			t.Fatalf("1级情报不应泄露舰名和舰种：%+v", unit)
		}
		contactCount++
	}
	if contactCount != 2 {
		t.Fatalf("TF16与TF17应分别生成一个1级接触，实际%d", contactCount)
	}
	if status := a.call(t, http.MethodPost, "/api/v1/rooms/"+created.RoomID+"/ready", map[string]any{"ready": true}, nil); status != http.StatusOK {
		t.Fatalf("确认后结束回合失败：%d", status)
	}
	resolved := fetchViewMap(t, a, created.RoomID)
	if turn, _ := resolved["turn"].(float64); int(turn) != 2 {
		t.Fatalf("双方 ready 后应进入第2回合，实际%v", resolved["turn"])
	}
	if !ownFleetAt(resolved, "A", target) {
		t.Fatal("回合结算后进场舰队位置丢失")
	}
	resolvedEntry, _ := resolved["entry"].(map[string]any)
	if entryLocked, _ := resolvedEntry["locked"].(bool); entryLocked {
		t.Fatal("下一回合应解除进场作业锁")
	}
}
