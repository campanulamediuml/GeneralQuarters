package gqcli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func newStateTestClient(t *testing.T) *Client {
	t.Helper()
	dir := filepath.Join("..", "..", ".gq", "tmp")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	stateDir, err := os.MkdirTemp(dir, "gqcli-state-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(stateDir) })
	client, err := NewClient(Config{StateDir: stateDir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)
	return client
}

func TestSummaryRejectsFullStateAndWaitReturnsOnlyChanges(t *testing.T) {
	client := newStateTestClient(t)
	initial := json.RawMessage(`{
		"room_id":"room-a","status":"running","turn":1,"phase":"battle","join_token":"SECRET",
		"you":{"id":"player-a","faction":"A","name":"A"},
		"players":[{"id":"player-a","faction":"A","ready":true,"connected":true}],
		"fleets":[
			{"id":"a-1","fleet_id":"TF17","fleet_name":"TF17","faction":"A","coord":"0203","members":[{"id":"a-1","card":{"gunnery":8}}]},
			{"id":"b-1","fleet_id":"TF8","fleet_name":"contact","faction":"B","coord":"0804","contact_level":2}
		],
		"aviation":{"carriers":[],"tasks":[{"id":"recon-old","kind":"recon","retired":true}]},"ground_tasks":[],
		"events":[{"id":10,"turn":1,"sequence":0,"type":"battle_start","text":"开战","created_at":"2026-01-01T00:00:00Z"}]
	}`)
	if err := client.replaceSnapshot(initial, true); err != nil {
		t.Fatal(err)
	}
	client.markDelivered()
	if _, err := client.state(context.Background(), stateParams{Section: "full"}); err == nil {
		t.Fatal("full 状态接口应该已被移除")
	}
	summary, err := client.state(context.Background(), stateParams{})
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(summary)
	if containsString(string(encoded), "gunnery") || containsString(string(encoded), "SECRET") || containsString(string(encoded), "join_token") {
		t.Fatalf("摘要携带了完整卡面或凭证：%s", encoded)
	}
	tasks := summary.(map[string]any)["air_tasks"].([]map[string]any)
	if len(tasks) != 1 || tasks[0]["id"] != "recon-old" || tasks[0]["retired"] != true {
		t.Fatalf("摘要没有保留侦察任务撤销状态：%#v", tasks)
	}
	fleet, err := client.state(context.Background(), stateParams{Section: "fleet", ID: "TF17"})
	if err != nil {
		t.Fatal(err)
	}
	if fleet == nil {
		t.Fatal("按 fleet_id 查询失败")
	}

	next := json.RawMessage(`{
		"room_id":"room-a","status":"running","turn":2,"phase":"battle","join_token":"SECRET",
		"you":{"id":"player-a","faction":"A","name":"A"},
		"players":[{"id":"player-a","faction":"A","ready":true,"connected":true}],
		"fleets":[
			{"id":"a-1","fleet_id":"TF17","fleet_name":"TF17","faction":"A","coord":"0204","members":[{"id":"a-1","card":{"gunnery":8}}]},
			{"id":"b-1","fleet_id":"TF8","fleet_name":"contact","faction":"B","coord":"0804","contact_level":2}
		],
		"aviation":{"carriers":[],"tasks":[{"id":"recon-old","kind":"recon","retired":true}]},"ground_tasks":[],
		"events":[
			{"id":10,"turn":1,"sequence":0,"type":"battle_start","text":"开战","created_at":"2026-01-01T00:00:00Z"},
			{"id":11,"turn":2,"sequence":1,"type":"unit_moved","text":"舰队移动","created_at":"2026-01-01T00:01:00Z"}
		]
	}`)
	if err := client.replaceSnapshot(next, false); err != nil {
		t.Fatal(err)
	}
	result, err := client.wait(context.Background(), waitParams{TimeoutMS: 100})
	if err != nil {
		t.Fatal(err)
	}
	waitResult := result.(map[string]any)
	if waitResult["changed"] != true || waitResult["revision"] != uint64(2) {
		t.Fatalf("等待结果不正确：%#v", waitResult)
	}
	sections := waitResult["changed_sections"].([]string)
	if !containsStringSlice(sections, "fleets") || !containsStringSlice(sections, "events") {
		t.Fatalf("缺少变化 section：%v", sections)
	}
	events := waitResult["events"].([]Event)
	if len(events) != 1 || events[0].ID != 11 {
		t.Fatalf("增量事件不正确：%v", events)
	}
	second, err := client.wait(context.Background(), waitParams{TimeoutMS: 10})
	if err != nil {
		t.Fatal(err)
	}
	if second.(map[string]any)["timed_out"] != true {
		t.Fatalf("没有新变化时应超时：%#v", second)
	}
}

func TestSnapshotIsPersistedAtomically(t *testing.T) {
	client := newStateTestClient(t)
	if err := client.replaceSnapshot(json.RawMessage(`{"turn":3,"events":[]}`), true); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(client.cfg.StateDir, "snapshot.json"))
	if err != nil {
		t.Fatal(err)
	}
	var snapshot map[string]any
	if err := json.Unmarshal(data, &snapshot); err != nil || snapshot["turn"] != float64(3) {
		t.Fatalf("持久化快照不正确：%s (%v)", data, err)
	}
}

func containsString(value, part string) bool {
	for index := 0; index+len(part) <= len(value); index++ {
		if value[index:index+len(part)] == part {
			return true
		}
	}
	return false
}

func containsStringSlice(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func TestWaitHonorsCancellation(t *testing.T) {
	client := newStateTestClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := client.wait(ctx, waitParams{TimeoutMS: 1000}); err == nil {
		t.Fatal("取消的 wait 不应成功")
	}
}

func TestCommandParamsRejectUnknownFields(t *testing.T) {
	var params commandParams
	if err := decodeParams(json.RawMessage(`{"type":"LAUNCH_RECON","recon_radius":4}`), &params); err == nil {
		t.Fatal("未知命令字段不应被静默忽略")
	}
}

func TestCreateParamsAcceptsBotOpponent(t *testing.T) {
	var params createParams
	if err := decodeParams(json.RawMessage(`{"scenario_id":"_santa_cruz","bot_opponent":true}`), &params); err != nil {
		t.Fatalf("应接受 bot_opponent 参数：%v", err)
	}
	if params.ScenarioID != "_santa_cruz" || !params.BotOpponent {
		t.Fatalf("解析结果不符合预期：%+v", params)
	}
}

func TestTaskAirborneDetectsGroundTasks(t *testing.T) {
	client := newStateTestClient(t)
	snapshot := json.RawMessage(`{
		"aviation":{"carriers":[],"tasks":[{"id":"cv-task","airborne_count":0}]},
		"ground_tasks":[{"id":"af-task-air","airborne_count":2},{"id":"af-task-ground","airborne_count":0}],
		"events":[]
	}`)
	if err := client.replaceSnapshot(snapshot, true); err != nil {
		t.Fatal(err)
	}
	if !client.taskAirborne("af-task-air") {
		t.Fatal("应识别出空中的机场打击任务")
	}
	if client.taskAirborne("af-task-ground") || client.taskAirborne("cv-task") {
		t.Fatal("未起飞的任务不应判为空中")
	}
}

func TestSummaryIncludesEntrySuppliesDeckCycleAndSubmarines(t *testing.T) {
	client := newStateTestClient(t)
	snapshot := json.RawMessage(`{
		"room_id":"room-sc","status":"running","turn":1,"phase":"deploy",
		"you":{"id":"player-a","faction":"A","name":"A"},
		"players":[{"id":"player-a","faction":"A","ready":false,"connected":true}],
		"fleets":[{"id":"a-1","fleet_id":"TF61","fleet_name":"TF61","faction":"A","coord":"5246","withdrawing":true}],
		"aviation":{"deck_cycle":true,"carriers":[],"tasks":[]},
		"ground_tasks":[],
		"entry":{"available":true,"deploying":false},
		"supply_bases":{"A":["3725"]},
		"base_supplies":{"3725":6},
		"shore_supplies":{"3624":2},
		"submarines":[{"id":"sub-1"},{"id":"sub-2"}],
		"events":[]
	}`)
	if err := client.replaceSnapshot(snapshot, true); err != nil {
		t.Fatal(err)
	}
	summary, err := client.state(context.Background(), stateParams{})
	if err != nil {
		t.Fatal(err)
	}
	view := summary.(map[string]any)
	if view["deck_cycle"] != true {
		t.Fatalf("摘要应包含 deck_cycle=true：%#v", view["deck_cycle"])
	}
	if view["submarines_count"] != 2 {
		t.Fatalf("摘要应包含 submarines_count=2：%#v", view["submarines_count"])
	}
	for _, key := range []string{"entry", "supply_bases", "base_supplies", "shore_supplies"} {
		if view[key] == nil {
			t.Fatalf("摘要缺少关键字段 %s", key)
		}
	}
	ownFleets := view["own_fleets"].([]map[string]any)
	if len(ownFleets) != 1 || ownFleets[0]["withdrawing"] != true {
		t.Fatalf("舰队摘要应包含 withdrawing：%#v", ownFleets)
	}
}

func TestRoomDeletedStopsReconnectAndWakesWait(t *testing.T) {
	client := newStateTestClient(t)
	if err := client.replaceSnapshot(json.RawMessage(`{"room_id":"room-del","turn":1,"events":[]}`), true); err != nil {
		t.Fatal(err)
	}
	client.markDelivered()
	client.mu.Lock()
	client.roomDeleted = true
	client.roomDeletedReason = "对局已被删除"
	client.signalLocked()
	client.mu.Unlock()

	res, err := client.wait(context.Background(), waitParams{TimeoutMS: 200})
	if err != nil {
		t.Fatal(err)
	}
	waitMap := res.(map[string]any)
	if waitMap["room_deleted"] != true || waitMap["room_deleted_reason"] != "对局已被删除" {
		t.Fatalf("wait 应返回房间已删除标记：%#v", waitMap)
	}
	if err := client.connect(context.Background()); err == nil {
		t.Fatal("房间已删除后 connect 应直接返回错误而不是重连")
	}
}

func TestPlayerStateUsesNeutralObservedDamageWithoutClaimHints(t *testing.T) {
	client := newStateTestClient(t)
	snapshot := json.RawMessage(`{
		"turn":9,"phase":"battle","you":{"faction":"A"},
		"fleets":[
			{"id":"contact-fleet-A-000001-marker","fleet_id":"fleet_9f4c2a71d83b6e105ca8f720","fleet_name":"敌方编队","faction":"B","coord":"0804","contact_level":4,"contact_bda_pending":true,
			 "members":[{"id":"b-1","fleet_id":"fleet_9f4c2a71d83b6e105ca8f720","name":"CV","type":"CV","faction":"B","coord":"0804","observed_tags":["burning"],"observed_hits":4}]}
		],
		"aviation":{"carriers":[],"tasks":[]},"ground_tasks":[],"ground_aircraft":[],"airfields":[],"events":[]
	}`)
	if err := client.replaceSnapshot(snapshot, true); err != nil {
		t.Fatal(err)
	}
	contacts, err := client.state(context.Background(), stateParams{Section: "contacts"})
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(contacts)
	text := string(encoded)
	if containsString(text, "claimed") || containsString(text, "unverified") || containsString(text, "未核实") || containsString(text, "虚报") {
		t.Fatalf("contacts 泄露内部战果申报机制：%s", text)
	}
	if !containsString(text, "fleet_9f4c2a71d83b6e105ca8f720") || containsString(text, "B-CV1") {
		t.Fatalf("contacts 应原样保留服务端公开舰队 ID：%s", text)
	}
	if !containsString(text, "observed_damage_report") || !containsString(text, "命中×4") || !containsString(text, "起火燃烧") {
		t.Fatalf("contacts 应保留玩家看到的战损：%s", text)
	}
	summary, err := client.state(context.Background(), stateParams{})
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ = json.Marshal(summary)
	text = string(encoded)
	if containsString(text, "claims_unverified") || containsString(text, "可能夸大或虚报") || containsString(text, "真实损失") {
		t.Fatalf("摘要提醒泄露内部战果申报机制：%s", text)
	}
	fleets, err := client.state(context.Background(), stateParams{Section: "fleets"})
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ = json.Marshal(fleets)
	text = string(encoded)
	if containsString(text, "claimed_") || !containsString(text, "observed_hits") || !containsString(text, "observed_tags") {
		t.Fatalf("原始 fleets section 应使用中性观测字段：%s", text)
	}
}
