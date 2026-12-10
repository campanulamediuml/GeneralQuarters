package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"generalquarters/internal/store"
	"github.com/gorilla/websocket"
)

// readDeletedFrame 一直读到服务端明确告知"对局已删除"的那一帧。
func readDeletedFrame(t *testing.T, conn *websocket.Conn) {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	for {
		var envelope map[string]json.RawMessage
		if err := conn.ReadJSON(&envelope); err != nil {
			t.Fatalf("删除对局前连接就断了，没收到 room_deleted：%v", err)
		}
		if string(envelope["type"]) == `"room_deleted"` {
			// 通知送达之后连接才断：先关连接的话这一帧根本写不出去。
			var extra map[string]json.RawMessage
			if err := conn.ReadJSON(&extra); err == nil {
				t.Fatalf("对局删除后连接应当断开，却又收到一帧：%v", extra)
			}
			return
		}
	}
}

func roomRowCounts(t *testing.T, database *store.Store, roomID string) map[string]int {
	t.Helper()
	counts := map[string]int{}
	for _, table := range []string{"players", "orders", "turns", "events"} {
		var count int
		if err := database.DB.QueryRow("SELECT COUNT(*) FROM "+table+" WHERE room_id=?", roomID).Scan(&count); err != nil {
			t.Fatalf("统计 %s 失败：%v", table, err)
		}
		counts[table] = count
	}
	for _, table := range []string{"sessions", "commands"} {
		var count int
		if err := database.DB.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil {
			t.Fatalf("统计 %s 失败：%v", table, err)
		}
		counts[table] = count
	}
	return counts
}

// 房间和回放是同一份记录：删除一场没打完的对局，要连玩家、会话、命令、回合快照和战报
// 一起清掉，并把还连在房间里的玩家请出来。回放列表是公开的，所以凭证缺不得。
func TestDeleteRoomRemovesRecordAndDisconnectsPlayers(t *testing.T) {
	ctx := context.Background()
	database, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	app := New(database, testContentRoot(t), false, "")
	mux := http.NewServeMux()
	app.RegisterRoutes(mux)
	server := httptest.NewServer(mux)
	defer server.Close()
	owner := newTestClient(t, server.URL)
	stranger := newTestClient(t, server.URL)

	played := createTestRoom(t, owner, "_fixture", false)
	opponent := newTestClient(t, server.URL)
	joinTestRoom(t, opponent, played, "B")
	joinTestRoom(t, owner, played, "A")
	var initial testView
	if status := owner.call(t, http.MethodGet, "/api/v1/rooms/"+played.RoomID+"/state", nil, &initial); status != http.StatusOK {
		t.Fatalf("读取状态失败：%d", status)
	}
	if len(initial.Units) == 0 {
		t.Fatal("剧本没有可用的单位")
	}
	// 下一道立即生效的命令：命令回执和事件都要跟着房间一起被删。
	command := map[string]any{"command_id": "before-delete", "type": "SET_HEADING", "unit_id": initial.Units[0].ID, "heading": "E"}
	if status := owner.call(t, http.MethodPost, "/api/v1/rooms/"+played.RoomID+"/commands", command, nil); status != http.StatusOK {
		t.Fatalf("提交命令失败：%d", status)
	}
	conn := dialTestWS(t, owner, "/ws?room_id="+played.RoomID)
	defer conn.Close()
	seedPlayerView(t, conn, played.RoomID)

	// 另一场对局：owner 的会话 Cookie 现在属于这一场。
	other := createTestPlayerRoom(t, owner, "_fixture", "A", true)

	path := "/api/v1/rooms/" + played.RoomID
	if status := stranger.httpCall(t, http.MethodDelete, path, nil, nil); status != http.StatusForbidden {
		t.Fatalf("没有凭证不能删除对局，实际 %d", status)
	}
	if status := owner.httpCall(t, http.MethodDelete, path, nil, nil); status != http.StatusForbidden {
		t.Fatalf("会话属于别的对局时不能删除，实际 %d", status)
	}
	if status := stranger.httpCall(t, http.MethodDelete, path, map[string]string{"token": "AAAAAAAAAAAA"}, nil); status != http.StatusForbidden {
		t.Fatalf("token 不正确不能删除对局，实际 %d", status)
	}
	if _, err := database.Room(ctx, played.RoomID); err != nil {
		t.Fatalf("被拒绝的删除不该动房间：%v", err)
	}
	// 凭本场对局的玩家会话删除：不必再报 token。
	if status := owner.httpCall(t, http.MethodDelete, "/api/v1/rooms/"+other.RoomID, nil, nil); status != http.StatusOK {
		t.Fatalf("玩家会话删除自己的对局失败：%d", status)
	}

	// 凭 token 删除一场玩家还在线的对局。
	var deleted map[string]any
	if status := stranger.httpCall(t, http.MethodDelete, path, map[string]string{"token": played.JoinToken}, &deleted); status != http.StatusOK {
		t.Fatalf("凭 token 删除对局失败：%d", status)
	}
	if deleted["deleted"] != true {
		t.Fatalf("删除应答不正确：%+v", deleted)
	}
	// 在线玩家收到明确的"已删除"帧，而不是被无声踢掉后一遍遍重连。
	readDeletedFrame(t, conn)

	if _, err := database.Room(ctx, played.RoomID); err != sql.ErrNoRows {
		t.Fatalf("房间没有被删干净：%v", err)
	}
	if _, err := database.Room(ctx, other.RoomID); err != sql.ErrNoRows {
		t.Fatalf("房间没有被删干净：%v", err)
	}
	for _, roomID := range []string{played.RoomID, other.RoomID} {
		for table, count := range roomRowCounts(t, database, roomID) {
			if count != 0 {
				t.Fatalf("对局 %s 删除后 %s 还剩 %d 行", roomID, table, count)
			}
		}
	}
	if _, ok := app.actors.Load(played.RoomID); ok {
		t.Fatal("对局删除后房间 worker 还挂在内存里")
	}

	var list struct {
		Replays []store.ReplayInfo `json:"replays"`
	}
	if status := stranger.httpCall(t, http.MethodGet, "/api/v1/replays?limit=20", nil, &list); status != http.StatusOK {
		t.Fatalf("读取回放列表失败：%d", status)
	}
	for _, replay := range list.Replays {
		if replay.RoomID == played.RoomID || replay.RoomID == other.RoomID {
			t.Fatalf("已删除的对局还留在回放列表里：%+v", replay)
		}
	}
	if status := stranger.httpCall(t, http.MethodGet, "/api/v1/replays/"+played.RoomID+"/turns/1", nil, nil); status != http.StatusNotFound {
		t.Fatalf("已删除的对局不应再读到回放，实际 %d", status)
	}
	if status := stranger.httpCall(t, http.MethodDelete, path, map[string]string{"token": played.JoinToken}, nil); status != http.StatusNotFound {
		t.Fatalf("重复删除应返回 404，实际 %d", status)
	}
	// 被删掉的那场对局里，旧会话已经作废。
	if status := opponent.call(t, http.MethodGet, path+"/state", nil, nil); status == http.StatusOK {
		t.Fatal("对局删除后旧玩家会话不应再读到状态")
	}
}
