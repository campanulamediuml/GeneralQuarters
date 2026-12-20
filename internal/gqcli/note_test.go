package gqcli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gorilla/websocket"
)

const testStructuredNote = `{
	"goal":"击沉敌航母优先，保住本方甲板",
	"plan":"T40 前找到敌主力，T42 前后全甲板出击",
	"assignments":[
		{"id":"a1","unit":"R3","role":"search","sector":"040-080","until_turn":45},
		{"id":"a2","unit":"CAP-2","role":"cap","cover":"TF16"},
		{"id":"a3","unit":"Strike-1","role":"strike","target":"contact-7"}
	],
	"commitments":[{"id":"c1","text":"回收 Strike-1","due_turn":44}],
	"rules":[
		{"id":"r1","kind":"min_cap","fleet":"TF16","value":2},
		{"id":"r2","kind":"night_seaplane_recon","cycle":true}
	],
	"intel":[{"id":"i1","contact":"contact-7","text":"报沉 1 CV，未核实","conf":"claimed"}],
	"contingencies":[{"id":"x1","trigger":"确认敌航母位置","action":"全甲板出击"}],
	"lessons":[{"id":"l1","mistake":"手动重建 CAP","correction":"保持 SET_AIR_CYCLE 自动循环"}]
}`

func noteTestSnapshot(roomID string, turn int) json.RawMessage {
	data, _ := json.Marshal(map[string]any{
		"room_id": roomID, "status": "running", "turn": turn, "phase": "battle",
		"you":     map[string]any{"id": "player-a", "faction": "A", "ready": false},
		"players": []any{}, "fleets": []any{}, "aviation": map[string]any{"carriers": []any{}, "tasks": []any{}},
		"ground_tasks": []any{}, "events": []any{},
	})
	return data
}

func TestStructuredNoteRoundTripIsPerRoomAndPersistent(t *testing.T) {
	client := newStateTestClient(t)
	if err := client.replaceSnapshot(noteTestSnapshot("room-a", 40), true); err != nil {
		t.Fatal(err)
	}
	written, err := client.call(context.Background(), Request{Method: "gq.note.write", Params: json.RawMessage(testStructuredNote)})
	if err != nil {
		t.Fatal(err)
	}
	writeResult := written.(map[string]any)
	if writeResult["saved"] != true || writeResult["room_id"] != "room-a" || writeResult["turn"] != 40 || writeResult["revision"] != uint64(1) {
		t.Fatalf("写入回执不正确：%#v", writeResult)
	}

	read, err := client.call(context.Background(), Request{Method: "gq.note.read"})
	if err != nil {
		t.Fatal(err)
	}
	note := read.(map[string]any)
	if note["exists"] != true || note["goal"] != "击沉敌航母优先，保住本方甲板" || note["phase"] != "battle" {
		t.Fatalf("读取笔记不正确：%#v", note)
	}
	assignments := note["assignments"].([]map[string]any)
	if len(assignments) != 3 || assignments[0]["sector"] != "040-080" || assignments[2]["target"] != "contact-7" {
		t.Fatalf("结构化任务分配丢失：%#v", assignments)
	}
	if len(note["contingencies"].([]map[string]any)) != 1 || len(note["lessons"].([]map[string]any)) != 1 {
		t.Fatalf("预案或经验没有保存：%#v", note)
	}

	summary, err := client.state(context.Background(), stateParams{})
	if err != nil {
		t.Fatal(err)
	}
	reminder := summary.(map[string]any)["note"].(map[string]any)
	if reminder["needs_update"] != false || reminder["reason"] != "current" {
		t.Fatalf("当回合写入后不应再催更：%#v", reminder)
	}

	if err := client.replaceSnapshot(noteTestSnapshot("room-b", 3), false); err != nil {
		t.Fatal(err)
	}
	other, err := client.noteRead()
	if err != nil {
		t.Fatal(err)
	}
	if other.(map[string]any)["exists"] != false {
		t.Fatalf("另一个房间不应读到 room-a 的笔记：%#v", other)
	}
	if _, err := client.noteWrite(noteWriteParams{Goal: "守住中央", Plan: "持续侦察"}); err != nil {
		t.Fatal(err)
	}
	if err := client.replaceSnapshot(noteTestSnapshot("room-a", 41), false); err != nil {
		t.Fatal(err)
	}
	reminder = client.currentNoteReminder()
	if reminder["needs_update"] != true || reminder["reason"] != "stale_turn" || reminder["saved_turn"] != 40 {
		t.Fatalf("跨回合后应提示更新旧笔记：%#v", reminder)
	}

	files, err := os.ReadDir(filepath.Join(client.cfg.StateDir, "notes"))
	if err != nil || len(files) != 2 {
		t.Fatalf("每个房间应有独立笔记文件：files=%v err=%v", files, err)
	}
	restarted, err := NewClient(Config{StateDir: client.cfg.StateDir})
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	restored, err := restarted.noteRead()
	if err != nil {
		t.Fatal(err)
	}
	if restored.(map[string]any)["goal"] != "击沉敌航母优先，保住本方甲板" {
		t.Fatalf("重启后没有恢复房间笔记：%#v", restored)
	}
}

func TestNoteValidationAndEmptyRead(t *testing.T) {
	client := newStateTestClient(t)
	if _, err := client.noteRead(); err == nil {
		t.Fatal("未加入房间时不应读取笔记")
	}
	if err := client.replaceSnapshot(noteTestSnapshot("room-a", 1), true); err != nil {
		t.Fatal(err)
	}
	read, err := client.noteRead()
	if err != nil {
		t.Fatal(err)
	}
	empty := read.(map[string]any)
	if empty["exists"] != false || empty["room_id"] != "room-a" || len(empty["assignments"].([]map[string]any)) != 0 || len(empty["contingencies"].([]map[string]any)) != 0 {
		t.Fatalf("空笔记结构不正确：%#v", empty)
	}
	if _, err := client.call(context.Background(), Request{Method: "gq_note_write", Params: json.RawMessage(`{"goal":"只有目标"}`)}); err == nil {
		t.Fatal("缺少 plan 不应写入")
	}
	if _, err := client.call(context.Background(), Request{Method: "gq_note_write", Params: json.RawMessage(`{"goal":"目标","plan":"计划","content":"旧自由文本"}`)}); err == nil {
		t.Fatal("未知顶层字段不应被静默接受")
	}
	reminder := client.currentNoteReminder()
	if reminder["needs_update"] != true || reminder["reason"] != "missing" {
		t.Fatalf("缺少笔记时 state 应提醒：%#v", reminder)
	}
}

func TestNoteToolsOverStdio(t *testing.T) {
	client := newStateTestClient(t)
	if err := client.replaceSnapshot(noteTestSnapshot("room-a", 40), true); err != nil {
		t.Fatal(err)
	}
	var compactNote bytes.Buffer
	if err := json.Compact(&compactNote, []byte(testStructuredNote)); err != nil {
		t.Fatal(err)
	}
	invoke := func(request string) Response {
		t.Helper()
		var output bytes.Buffer
		if err := Serve(context.Background(), client, bytes.NewBufferString(request+"\n"), &output); err != nil {
			t.Fatal(err)
		}
		var response Response
		if err := json.Unmarshal(bytes.TrimSpace(output.Bytes()), &response); err != nil {
			t.Fatalf("stdio 响应不是 JSON：%s", output.String())
		}
		if !response.OK {
			t.Fatalf("stdio 调用失败：%#v", response.Error)
		}
		return response
	}
	invoke(`{"id":"write","method":"gq.note.write","params":` + compactNote.String() + `}`)
	readResponse := invoke(`{"id":"read","method":"gq_note_read","params":{}}`)
	read := readResponse.Result.(map[string]any)
	if read["goal"] != "击沉敌航母优先，保住本方甲板" {
		t.Fatalf("stdio 读取内容不正确：%#v", read)
	}
	stateResponse := invoke(`{"id":"state","method":"gq_state","params":{}}`)
	state := stateResponse.Result.(map[string]any)
	if state["note"].(map[string]any)["needs_update"] != false {
		t.Fatalf("stdio state 未返回正确笔记状态：%#v", state["note"])
	}
}

func TestReadyRemindsOnlyWhenNoteNeedsUpdate(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	host := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/api/v1/rooms/join":
			http.SetCookie(writer, &http.Cookie{Name: "gq_session", Value: "session-a"})
			_ = json.NewEncoder(writer).Encode(map[string]any{"room_id": "room-a", "player_id": "player-a", "faction": "A"})
		case "/ws":
			conn, err := upgrader.Upgrade(writer, request, nil)
			if err != nil {
				return
			}
			defer conn.Close()
			for {
				var call rpcRequest
				if err := conn.ReadJSON(&call); err != nil {
					return
				}
				if call.Method == http.MethodGet {
					writeRPC(t, conn, call.ID, string(noteTestSnapshot("room-a", 40)))
				} else {
					writeRPC(t, conn, call.ID, `{"ready":true}`)
				}
			}
		default:
			http.NotFound(writer, request)
		}
	}))
	defer host.Close()
	client := newStateTestClient(t)
	client.cfg.ServerURL = host.URL
	if _, err := client.join(context.Background(), joinParams{Token: "token", Faction: "A"}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.noteWrite(noteWriteParams{Goal: "寻找敌航母", Plan: "持续侦察"}); err != nil {
		t.Fatal(err)
	}
	current, err := client.ready(context.Background(), readyParams{})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := current.(map[string]any)["note"]; ok {
		t.Fatalf("本回合已更新笔记时 ready 不应重复提醒：%#v", current)
	}
	if err := client.replaceSnapshot(noteTestSnapshot("room-a", 41), false); err != nil {
		t.Fatal(err)
	}
	stale, err := client.ready(context.Background(), readyParams{})
	if err != nil {
		t.Fatal(err)
	}
	note := stale.(map[string]any)["note"].(map[string]any)
	if note["reason"] != "stale_turn" || note["needs_update"] != true {
		t.Fatalf("旧笔记应在 ready 回执中提醒：%#v", stale)
	}
}
