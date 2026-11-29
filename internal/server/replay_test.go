package server

import (
	"net/http"
	"strconv"
	"testing"

	"generalquarters/internal/store"
)

func TestReplayListAndTurnSnapshots(t *testing.T) {
	player, _, _, cleanup := setupTestServer(t)
	defer cleanup()
	created := createTestPlayerRoom(t, player, "_fixture", "A", true)
	for step := 0; step < 3; step++ {
		if status := player.call(t, http.MethodPost, "/api/v1/rooms/"+created.RoomID+"/ready", map[string]any{"ready": true}, nil); status != http.StatusOK {
			t.Fatalf("推进对局第 %d 步失败：%d", step, status)
		}
	}

	anonymous := newTestClient(t, player.base)
	var list struct {
		Replays []store.ReplayInfo `json:"replays"`
	}
	if status := anonymous.call(t, http.MethodGet, "/api/v1/replays?limit=20", nil, &list); status != http.StatusOK {
		t.Fatalf("读取回放列表失败：%d", status)
	}
	if len(list.Replays) == 0 || list.Replays[0].RoomID != created.RoomID {
		t.Fatalf("回放列表缺少当前对局：%+v", list.Replays)
	}
	if list.Replays[0].Turn < 3 || len(list.Replays[0].Players) != 1 {
		t.Fatalf("回放列表进度或玩家不正确：%+v", list.Replays[0])
	}
	latestTurn := list.Replays[0].Turn
	viewedTurn := latestTurn - 1

	var replay struct {
		RoomID    string        `json:"room_id"`
		Status    string        `json:"status"`
		Turn      int           `json:"turn"`
		Spectator bool          `json:"spectator"`
		JoinToken string        `json:"join_token"`
		Events    []store.Event `json:"events"`
		Replay    struct {
			EarliestTurn int `json:"earliest_turn"`
			LatestTurn   int `json:"latest_turn"`
		} `json:"replay"`
	}
	path := "/api/v1/replays/" + created.RoomID + "/turns/" + strconv.Itoa(viewedTurn)
	if status := anonymous.call(t, http.MethodGet, path, nil, &replay); status != http.StatusOK {
		t.Fatalf("读取历史回合失败：%d", status)
	}
	if replay.RoomID != created.RoomID || replay.Status != "replay" || replay.Turn != viewedTurn || !replay.Spectator {
		t.Fatalf("历史观战视图不正确：%+v", replay)
	}
	if replay.Replay.EarliestTurn != 1 || replay.Replay.LatestTurn != latestTurn {
		t.Fatalf("回放边界不正确：%+v", replay.Replay)
	}
	if replay.JoinToken != "" {
		t.Fatal("回放快照不应返回房间邀请 token")
	}
	if len(replay.Events) == 0 {
		t.Fatal("历史回合缺少战报")
	}
	for _, event := range replay.Events {
		if event.Turn > viewedTurn {
			t.Fatalf("历史回放泄露后续战报：%+v", event)
		}
		if event.Turn == viewedTurn && event.Type == "turn_resolved" {
			t.Fatalf("进入回合时不应提前显示该回合的结算战报：%+v", event)
		}
	}

	var current struct {
		Turn int `json:"turn"`
	}
	if status := player.call(t, http.MethodGet, "/api/v1/rooms/"+created.RoomID+"/state", nil, &current); status != http.StatusOK || current.Turn != latestTurn {
		t.Fatalf("读取回放不应改变实时对局：status=%d turn=%d", status, current.Turn)
	}
	if status := anonymous.call(t, http.MethodGet, "/api/v1/replays/"+created.RoomID+"/turns/"+strconv.Itoa(latestTurn+1), nil, nil); status != http.StatusNotFound {
		t.Fatalf("未来回合应返回 404，实际 %d", status)
	}
	if status := anonymous.call(t, http.MethodGet, "/api/v1/replays/missing/turns/1", nil, nil); status != http.StatusNotFound {
		t.Fatalf("不存在的对局应返回 404，实际 %d", status)
	}
	if status := anonymous.call(t, http.MethodGet, "/api/v1/replays?limit=51", nil, nil); status != http.StatusBadRequest {
		t.Fatalf("非法列表上限应返回 400，实际 %d", status)
	}
}
