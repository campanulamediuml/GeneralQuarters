package server

import (
	"net/http"
	"strings"
	"testing"
)

func TestSurrenderIsImmediateAndAllowedAfterReady(t *testing.T) {
	a, _, _, cleanup := setupTestServer(t)
	defer cleanup()
	created := createTestPlayerRoom(t, a, "_coral_real", "A", false)
	b := newTestClient(t, a.base)
	joinTestRoom(t, b, created, "B")
	settleDeployment(t, created.RoomID, a, b)

	if status := a.call(t, http.MethodPost, "/api/v1/rooms/"+created.RoomID+"/ready", map[string]any{"ready": true}, nil); status != http.StatusOK {
		t.Fatalf("ready 失败：%d", status)
	}
	command := map[string]any{"command_id": "surrender-a-1", "type": "SURRENDER"}
	if status := a.call(t, http.MethodPost, "/api/v1/rooms/"+created.RoomID+"/commands", command, nil); status != http.StatusOK {
		t.Fatalf("ready 后仍应允许投降，状态码 %d", status)
	}

	var aView testView
	if status := a.call(t, http.MethodGet, "/api/v1/rooms/"+created.RoomID+"/state", nil, &aView); status != http.StatusOK {
		t.Fatalf("读取投降方终局状态失败：%d", status)
	}
	if aView.Outcome == nil || aView.Outcome.Winner != "B" || aView.Outcome.Level != "strategic" {
		t.Fatalf("A 投降后应由 B 战略胜利：%+v", aView.Outcome)
	}
	if !strings.Contains(aView.Outcome.Reason, "A方投降") || !strings.Contains(aView.Outcome.Reason, "当前 VP") {
		t.Fatalf("终局原因缺少投降和积分总结：%q", aView.Outcome.Reason)
	}
	for faction, score := range aView.Outcome.Scores {
		if aView.Scores[faction] != score {
			t.Fatalf("%s 的终局积分 %.2f 与当前积分 %.2f 不一致", faction, score, aView.Scores[faction])
		}
	}

	var bView testView
	if status := b.call(t, http.MethodGet, "/api/v1/rooms/"+created.RoomID+"/state", nil, &bView); status != http.StatusOK {
		t.Fatalf("读取对方终局状态失败：%d", status)
	}
	if bView.Outcome == nil || bView.Outcome.Reason != aView.Outcome.Reason || bView.Outcome.Winner != "B" {
		t.Fatalf("对手没有收到同一终局结果：%+v", bView.Outcome)
	}

	if status := a.call(t, http.MethodPost, "/api/v1/rooms/"+created.RoomID+"/commands", command, nil); status != http.StatusOK {
		t.Fatalf("相同 command_id 的投降重试应返回首次成功回执，状态码 %d", status)
	}
	other := map[string]any{"command_id": "surrender-a-2", "type": "SURRENDER"}
	if status := a.call(t, http.MethodPost, "/api/v1/rooms/"+created.RoomID+"/commands", other, nil); status != http.StatusBadRequest {
		t.Fatalf("新投降命令不能改写已有结果，状态码 %d", status)
	}
}
