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
	"decision_mode":"review",
	"campaign":{"theory_of_victory":"击沉敌航母后保住 VP 优势","current_phase":"carrier_decision","risk_posture":"decisive","critical_path":["op-main-strike"],"campaign_revision":3},
	"operations":[{"id":"op-main-strike","status":"active","intent":"集中主力突击敌航母","assets":["TF16","TF17"],"deadline_turn":50,"next_checkpoint":{"turn":42,"expected":"敌航母保持四级接触"},"next_review_turn":42,"progress":"打击编队整备中"}],
	"assumptions":[{"id":"asm-contact","statement":"T42 前仍能跟踪敌航母","basis":"当前四级接触","confidence":"medium","verify_by_turn":42,"invalidates":["op-main-strike"],"status":"active"}],
	"next_review_turn":42,
	"next_handoff":"先检查 op-main-strike 的接触与整备进度",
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
	campaign := note["campaign"].(map[string]any)
	operations := note["operations"].([]map[string]any)
	assumptions := note["assumptions"].([]map[string]any)
	if note["decision_mode"] != "review" || campaign["campaign_revision"] != float64(3) || len(operations) != 1 || operations[0]["id"] != "op-main-strike" || len(assumptions) != 1 || note["next_handoff"] == "" {
		t.Fatalf("连续规划字段没有完整保存：%#v", note)
	}

	summary, err := client.state(context.Background(), stateParams{})
	if err != nil {
		t.Fatal(err)
	}
	gameView := summary.(map[string]any)["game"].(map[string]any)
	reminder := gameView["note"].(map[string]any)
	if reminder["needs_update"] != false || reminder["reason"] != "current" || reminder["needs_review"] != false {
		t.Fatalf("当回合写入后不应再催更或复核：%#v", reminder)
	}
	digest := gameView["plan_digest"].(map[string]any)
	if digest["active_operations"] != 1 || digest["current_phase"] != "carrier_decision" || digest["next_handoff"] == "" {
		t.Fatalf("状态摘要没有返回连续计划摘要：%#v", digest)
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
	if _, err := client.call(context.Background(), Request{Method: "gq_note_write", Params: json.RawMessage(`{"goal":"目标","plan":"计划","decision_mode":"replan"}`)}); err == nil {
		t.Fatal("重规划缺少原因时不应写入")
	}
	if _, err := client.call(context.Background(), Request{Method: "gq_note_write", Params: json.RawMessage(`{"goal":"目标","plan":"计划","operations":[{"status":"active"}]}`)}); err == nil {
		t.Fatal("operation 缺少稳定 id 时不应写入")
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
	gameView := state["game"].(map[string]any)
	if gameView["note"].(map[string]any)["needs_update"] != false {
		t.Fatalf("stdio state 未返回正确笔记状态：%#v", gameView["note"])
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

func TestNotePlanReviewAndContinuityWarnings(t *testing.T) {
	client := newStateTestClient(t)
	if err := client.replaceSnapshot(noteTestSnapshot("room-plan", 40), true); err != nil {
		t.Fatal(err)
	}
	params := noteWriteParams{
		Goal: "守住中央投送点", Plan: "主力按关键路径推进", DecisionMode: "review",
		Campaign: map[string]any{"current_phase": "approach", "campaign_revision": 2},
		Operations: []map[string]any{
			{"id": "op-main", "status": "active", "assets": []string{"TF16"}, "deadline_turn": 40, "next_review_turn": 41},
			{"id": "op-reserve", "status": "planned", "assets": []string{"TF16"}},
		},
		Assumptions: []map[string]any{
			{"id": "asm-window", "status": "active", "verify_by_turn": 41},
			{"id": "asm-invalid", "status": "invalidated"},
		},
		NextReviewTurn: 41, NextHandoff: "复核主力航渡窗口",
	}
	written, err := client.noteWrite(params)
	if err != nil {
		t.Fatal(err)
	}
	if warnings := written.(map[string]any)["continuity_warnings"].([]string); len(warnings) != 1 {
		t.Fatalf("重复分配资产应产生一条提醒：%#v", written)
	}
	if err := client.replaceSnapshot(noteTestSnapshot("room-plan", 41), false); err != nil {
		t.Fatal(err)
	}
	reminder := client.currentNoteReminder()
	digest := reminder["plan_digest"].(map[string]any)
	if reminder["needs_review"] != true || len(digest["pending_reviews"].([]string)) != 3 || len(digest["overdue_deadlines"].([]string)) != 1 || len(digest["invalidated_assumptions"].([]string)) != 1 {
		t.Fatalf("到期检查点、期限与假设没有进入计划摘要：%#v", reminder)
	}
	replanned, err := client.noteWrite(noteWriteParams{
		Goal: params.Goal, Plan: "转向防守第二投送点", DecisionMode: "replan",
		ReplanReason:   "原航渡窗口已不可达，op-main 与 op-reserve 由新防守行动替换",
		Operations:     []map[string]any{{"id": "op-defense", "status": "active", "assets": []string{"TF17"}}},
		NextReviewTurn: 45, NextHandoff: "建立第二投送点防御",
	})
	if err != nil {
		t.Fatal(err)
	}
	warnings := replanned.(map[string]any)["continuity_warnings"].([]string)
	if len(warnings) != 2 {
		t.Fatalf("两个未结束 operation 无故消失都应提醒：%#v", replanned)
	}
	summary, err := client.state(context.Background(), stateParams{})
	if err != nil {
		t.Fatal(err)
	}
	persisted := summary.(map[string]any)["game"].(map[string]any)["plan_digest"].(map[string]any)["continuity_warnings"].([]string)
	if len(persisted) != 2 {
		t.Fatalf("连续性提醒没有随笔记保存：%#v", summary)
	}
}
