package gqcli

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestPatchAppliesLocallyWithoutSnapshotRefresh(t *testing.T) {
	sendPatch := make(chan struct{})
	finished := make(chan struct{})
	upgrader := websocket.Upgrader{EnableCompression: true, CheckOrigin: func(*http.Request) bool { return true }}
	host := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/api/v1/rooms/join":
			http.SetCookie(writer, &http.Cookie{Name: "gq_session", Value: "session-a"})
			writer.Header().Set("Content-Type", "application/json")
			_, _ = writer.Write([]byte(`{"room_id":"room-a","player_id":"player-a","faction":"A"}`))
		case "/ws":
			if !strings.Contains(request.Header.Get("Sec-WebSocket-Extensions"), "permessage-deflate") {
				t.Errorf("CLI 没有请求 WebSocket 压缩：%q", request.Header.Get("Sec-WebSocket-Extensions"))
			}
			conn, err := upgrader.Upgrade(writer, request, nil)
			if err != nil {
				return
			}
			defer conn.Close()
			var initial rpcRequest
			if err := conn.ReadJSON(&initial); err != nil || !strings.HasSuffix(initial.Path, "/state") {
				t.Errorf("首个 RPC 不是 GET state：%v, %#v", err, initial)
				return
			}
			writeRPC(t, conn, initial.ID, `{"turn":1,"phase":"battle","you":{"id":"player-a","faction":"A"},"fleets":[],"events":[{"id":1,"turn":1,"type":"battle_start","text":"开战"}]}`)
			<-sendPatch
			if err := conn.WriteJSON(map[string]any{"type": "state", "patch": map[string]any{"turn": 2}}); err != nil {
				return
			}
			<-finished
		default:
			http.NotFound(writer, request)
		}
	}))
	defer host.Close()
	defer close(finished)
	client := newStateTestClient(t)
	client.cfg.ServerURL = host.URL
	if _, err := client.join(context.Background(), joinParams{Token: "token", Faction: "A"}); err != nil {
		t.Fatal(err)
	}
	waitResult := make(chan any, 1)
	waitError := make(chan error, 1)
	go func() {
		result, err := client.wait(context.Background(), waitParams{TimeoutMS: 2000})
		if err != nil {
			waitError <- err
			return
		}
		waitResult <- result
	}()
	close(sendPatch)
	select {
	case err := <-waitError:
		t.Fatal(err)
	case result := <-waitResult:
		object := result.(map[string]any)
		var turn int
		raw, _ := json.Marshal(object["turn"])
		_ = json.Unmarshal(raw, &turn)
		if turn != 2 || object["resynced"] != false {
			t.Fatalf("补丁合并结果不正确：%#v", object)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("等待补丁合并超时")
	}
}

func writeRPC(t *testing.T, conn *websocket.Conn, id string, body string) {
	t.Helper()
	if err := conn.WriteJSON(rpcResponse{Type: "rpc_response", ID: id, Status: http.StatusOK, Body: json.RawMessage(body)}); err != nil {
		t.Errorf("写 RPC 响应失败：%v", err)
	}
}

// gq_preview_strike 只读：只发 strike_preview，不碰 commands；回执里带一条可原样提交的确认命令。
func TestPreviewStrikeIsReadOnlyAndReturnsConfirmCommand(t *testing.T) {
	previewRequests := make(chan rpcRequest, 2)
	commandRequests := make(chan rpcRequest, 2)
	finished := make(chan struct{})
	upgrader := websocket.Upgrader{EnableCompression: true, CheckOrigin: func(*http.Request) bool { return true }}
	host := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/api/v1/rooms/join":
			http.SetCookie(writer, &http.Cookie{Name: "gq_session", Value: "session-a"})
			writer.Header().Set("Content-Type", "application/json")
			_, _ = writer.Write([]byte(`{"room_id":"room-a","player_id":"player-a","faction":"A"}`))
		case "/ws":
			conn, err := upgrader.Upgrade(writer, request, nil)
			if err != nil {
				return
			}
			defer conn.Close()
			var request rpcRequest
			for {
				if err := conn.ReadJSON(&request); err != nil {
					return
				}
				switch {
				case strings.HasSuffix(request.Path, "/state"):
					writeRPC(t, conn, request.ID, `{"turn":1,"phase":"battle","you":{"id":"player-a","faction":"A"},"fleets":[],"events":[],"aviation":{"tasks":[{"id":"staged-1","kind":"attack","staged":true,"airborne_count":0}]},"ground_tasks":[]}`)
				case strings.HasSuffix(request.Path, "/strike_preview"):
					previewRequests <- request
					writeRPC(t, conn, request.ID, `{"task_id":"staged-1","coord":"0207","turns_to_target":7,"turns_to_landed":12,"eta_target":"14:20","eta_landed":"16:00","lands_at_night":false,"turns_to_dark":23,"night_safe":true}`)
				default:
					commandRequests <- request
					writeRPC(t, conn, request.ID, `{}`)
				}
			}
		default:
			http.NotFound(writer, request)
		}
	}))
	defer host.Close()
	defer close(finished)
	client := newStateTestClient(t)
	client.cfg.ServerURL = host.URL
	if _, err := client.join(context.Background(), joinParams{Token: "token", Faction: "A"}); err != nil {
		t.Fatal(err)
	}
	result, err := client.call(context.Background(), Request{Method: "gq_preview_strike", Params: json.RawMessage(`{"task_id":"staged-1","coord":"0207"}`)})
	if err != nil {
		t.Fatal(err)
	}
	preview := result.(map[string]any)
	if preview["read_only"] != true || preview["eta_target"] != "14:20" {
		t.Fatalf("预估回执不正确：%#v", preview)
	}
	// 还没升空的编队：确认命令是设目标，不是无线电。
	if confirm := preview["confirm_command"].(map[string]any); confirm["type"] != "SET_STRIKE_TARGET" || confirm["task_id"] != "staged-1" || confirm["coord"] != "0207" {
		t.Fatalf("确认命令不正确：%#v", confirm)
	}
	sent := <-previewRequests
	if sent.Method != http.MethodPost || !strings.HasSuffix(sent.Path, "/rooms/room-a/strike_preview") {
		t.Fatalf("预估请求不正确：%+v", sent)
	}
	if string(sent.Body) != `{"task_id":"staged-1","aircraft_ids":null,"coord":"0207","target_fleet_id":""}` {
		t.Fatalf("预估请求体不正确：%s", sent.Body)
	}
	select {
	case request := <-commandRequests:
		t.Fatalf("只读预估不该提交命令：%+v", request)
	default:
	}
	if _, err := client.call(context.Background(), Request{Method: "gq_preview_strike", Params: json.RawMessage(`{"coord":"0207"}`)}); err == nil {
		t.Fatal("没有 task_id 也没有 aircraft_ids 时应被拒绝")
	}
}
