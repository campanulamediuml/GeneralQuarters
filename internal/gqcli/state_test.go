package gqcli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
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

func TestNormalizedStateAndWaitReturnsOnlyChanges(t *testing.T) {
	client := newStateTestClient(t)
	initial := json.RawMessage(`{
		"room_id":"room-a","status":"running","turn":1,"phase":"battle","join_token":"SECRET",
		"you":{"id":"player-a","faction":"A","ready":true},
		"players":[{"id":"player-a","faction":"A","ready":true,"connected":true}],
		"map":{"id":"test","rows":3,"cols":4,"cells":[{"coord":"0203","terrain":"sea"},{"coord":"0204","terrain":"sea"}],"reef_edges":["0203-0204"]},
		"weather_cells":"00000020","wind":{"cells":"00000010"},
		"fleets":[
			{"id":"a-1","fleet_id":"TF17","fleet_name":"TF17","faction":"A","coord":"0203","members":[{"id":"a-1","fleet_id":"TF17","card":{"gunnery":8}}]},
			{"id":"b-1","fleet_id":"fleet_public_1","fleet_name":"敌方编队","faction":"B","coord":"0804","contact_level":2}
		],
		"aviation":{"carriers":[],"tasks":[{"id":"recon-old","kind":"recon","retired":true,"sector_hexes":["0101","0102"],"recon_sectors":[{"aircraft_id":"a1","recon_radius":4,"sector_hexes":["0101","0102"]}],"aircraft":[{"id":"a1","task_id":"recon-old","status":"recon"}]}]},"ground_tasks":[],
		"events":[{"id":10,"turn":1,"sequence":0,"type":"battle_start","text":"开战","created_at":"2026-01-01T00:00:00Z"}]
	}`)
	if err := client.replaceSnapshot(initial, true); err != nil {
		t.Fatal(err)
	}
	client.markDelivered()
	if _, err := client.state(context.Background(), stateParams{Section: "full"}); err == nil {
		t.Fatal("旧 full 状态接口应该已移除")
	}
	summary, err := client.state(context.Background(), stateParams{})
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(summary)
	if containsString(string(encoded), "gunnery") || containsString(string(encoded), "SECRET") || containsString(string(encoded), "join_token") || containsString(string(encoded), "sector_hexes") {
		t.Fatalf("默认简报携带了完整卡面、凭证或侦察几何：%s", encoded)
	}
	root := summary.(map[string]any)
	if root["game"].(map[string]any)["turn"] != float64(1) {
		t.Fatalf("game 元数据缺失：%#v", root["game"])
	}
	mine := root["mine"].(map[string]any)
	if mine["fleet"].(entityMap)["TF17"] == nil || mine["mission"].(entityMap)["recon-old"] == nil {
		t.Fatalf("己方实体没有按 ID 规范化：%#v", mine)
	}
	if root["enemy"].(map[string]any)["fleet"].(entityMap)["fleet_public_1"] == nil {
		t.Fatalf("敌方接触没有按公开 ID 规范化：%#v", root["enemy"])
	}

	fleet, err := client.state(context.Background(), stateParams{Section: "mine.fleet", ID: "TF17", Expand: "members,missions"})
	if err != nil {
		t.Fatal(err)
	}
	fleetValue := fleet.(map[string]any)["value"].(map[string]any)
	if fleetValue["members"].(entityMap)["a-1"] == nil || fleetValue["missions"].(entityMap)["recon-old"] != nil {
		t.Fatalf("fleet expand 应展开成员并排除 retired 任务：%#v", fleetValue)
	}
	missionDetail, err := client.state(context.Background(), stateParams{Section: "mine.mission", ID: "recon-old"})
	if err != nil || !containsString(mustJSON(missionDetail), "recon_radius") || containsString(mustJSON(missionDetail), "sector_hexes") {
		t.Fatalf("完整任务应保留扇面参数并省略逐格几何：%s (%v)", mustJSON(missionDetail), err)
	}
	members, err := client.state(context.Background(), stateParams{Section: "mine.fleet.members", ID: "TF17"})
	if err != nil || !containsString(mustJSON(members), "gunnery") {
		t.Fatalf("成员详情没有保留己方完整卡面：%s (%v)", mustJSON(members), err)
	}
	hex, err := client.state(context.Background(), stateParams{Section: "map.hex", ID: "0203"})
	if err != nil {
		t.Fatal(err)
	}
	hexValue := hex.(map[string]any)["value"].(map[string]any)
	if hexValue["weather"] != "rain" || hexValue["wind"] != "E" {
		t.Fatalf("hex 天气或风场不正确：%#v", hexValue)
	}
	openSea, err := client.state(context.Background(), stateParams{Section: "map.hex", ID: "0304"})
	if err != nil || openSea.(map[string]any)["value"].(map[string]any)["terrain"] != "sea" {
		t.Fatalf("未显式列出的合法普通格应回退为海洋：%s (%v)", mustJSON(openSea), err)
	}

	next := json.RawMessage(`{
		"room_id":"room-a","status":"running","turn":2,"phase":"battle","join_token":"SECRET",
		"you":{"id":"player-a","faction":"A","ready":true},
		"players":[{"id":"player-a","faction":"A","ready":true,"connected":true}],
		"fleets":[
			{"id":"a-1","fleet_id":"TF17","fleet_name":"TF17","faction":"A","coord":"0204","members":[{"id":"a-1","fleet_id":"TF17","card":{"gunnery":8}}]},
			{"id":"b-1","fleet_id":"fleet_public_1","fleet_name":"敌方编队","faction":"B","coord":"0804","contact_level":2}
		],
		"aviation":{"carriers":[],"tasks":[{"id":"recon-old","kind":"recon","retired":true,"sector_hexes":["0101","0102"],"recon_sectors":[{"aircraft_id":"a1","recon_radius":4,"sector_hexes":["0101","0102"]}],"aircraft":[{"id":"a1","task_id":"recon-old","status":"recon"}]}]},"ground_tasks":[],
		"events":[
			{"id":10,"turn":1,"sequence":0,"type":"battle_start","text":"开战"},
			{"id":11,"turn":2,"sequence":1,"type":"unit_moved","text":"舰队移动"}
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
	paths := waitResult["changed_paths"].([]string)
	if !containsStringSlice(paths, "mine.fleet.TF17") || !containsStringSlice(paths, "game.turn") {
		t.Fatalf("缺少实体级变化路径：%v", paths)
	}
	events := waitResult["event"].(map[string]any)["log"].([]map[string]any)
	if len(events) != 1 || events[0]["id"] != int64(11) || events[0]["text"] != "舰队移动" {
		t.Fatalf("增量事件不正确：%#v", events)
	}
	second, err := client.wait(context.Background(), waitParams{TimeoutMS: 10})
	if err != nil {
		t.Fatal(err)
	}
	if second.(map[string]any)["timed_out"] != true {
		t.Fatalf("没有新变化时应超时：%#v", second)
	}
}

func TestBotSnapshotPreservesRawDecisionFields(t *testing.T) {
	client := newStateTestClient(t)
	initial := json.RawMessage(`{
		"room_id":"room-a","status":"running","turn":7,"phase":"battle","join_token":"SECRET",
		"scenario":{"id":"_symmetric"},"you":{"faction":"B"},"players":[],
		"objectives":[],"outcome":null,"map":{"id":"map","rows":30,"cols":40,"cells":[{"coord":"0101","terrain":"island"}]},
		"fleets":[{"id":"b-cv","fleet_id":"B-CV1","faction":"B","members":[{"id":"b-cv","card":{"gunnery":8}}]}],
		"aviation":{"carriers":[{"unit_id":"b-cv","aircraft":[{"id":"plane-1","status":"ready"}]}],"tasks":[]},
		"airfields":[{"id":"base-1","faction":"B"}],"ground_aircraft":[],"ground_air":[],"ground_tasks":[],
		"submarines":[],"shore_supplies":{"B|0101":3},"enemy_shore_supplies":{"0102":4},
		"base_supplies":{"0101":5},"enemy_base_supplies":{"0102":6},"scores":{"B":2},
		"clock":{"time":"05:20","service_open":true},"deploy_zone":{"anchor":"0101"},
		"entry":{"available":true},"enemy_air":[],"radio_used":[],"wind":{"wind":"SE","cells":"0"},
		"events":[{"id":1,"text":"不应复制到Bot决策快照"}]
	}`)
	if err := client.replaceSnapshot(initial, true); err != nil {
		t.Fatal(err)
	}
	result, err := client.call(context.Background(), Request{Method: "gq_bot_snapshot"})
	if err != nil {
		t.Fatal(err)
	}
	root := result.(map[string]any)
	for _, key := range []string{
		"room_id", "status", "turn", "phase", "scenario", "you", "players", "objectives", "outcome",
		"map", "fleets", "aviation", "airfields", "ground_aircraft", "ground_air", "ground_tasks",
		"submarines", "shore_supplies", "enemy_shore_supplies", "base_supplies", "enemy_base_supplies",
		"scores", "clock", "deploy_zone", "entry", "enemy_air", "radio_used", "wind",
	} {
		if _, ok := root[key]; !ok {
			t.Errorf("Bot快照缺少字段 %s", key)
		}
	}
	encoded, _ := json.Marshal(root)
	if containsString(string(encoded), "SECRET") || containsString(string(encoded), "不应复制") {
		t.Fatalf("Bot快照携带了凭证或无关事件：%s", encoded)
	}
	if !containsString(string(root["fleets"].(json.RawMessage)), "gunnery") || !containsString(string(root["aviation"].(json.RawMessage)), "plane-1") {
		t.Fatalf("Bot快照没有保留完整舰队或航空数据：%s", encoded)
	}
}

func TestAirstrikeWaitReturnsOneAggregateInsteadOfAircraftDetails(t *testing.T) {
	client := newStateTestClient(t)
	base := `{"turn":41,"phase":"battle","you":{"faction":"A","ready":true},"fleets":[],"aviation":{"carriers":[],"tasks":[]},"ground_tasks":[],"events":[]}`
	if err := client.replaceSnapshot(json.RawMessage(base), true); err != nil {
		t.Fatal(err)
	}
	client.markDelivered()
	allocations := []string{}
	for index := 0; index < 30; index++ {
		allocations = append(allocations, fmt.Sprintf(`{"attacker":"a%d","model":"SB2C","ship_id":"b-cv","ship_name":"CV","hits":1,"attempts":4}`, index))
	}
	noisyEvents := []string{}
	for index := 0; index < 30; index++ {
		noisyEvents = append(noisyEvents,
			fmt.Sprintf(`{"id":%d,"turn":42,"type":"aircraft_hit","text":"SB2C航空算子被命中：摧毁"}`, index+1),
			fmt.Sprintf(`{"id":%d,"turn":42,"type":"strike_bombing","text":"SB2C攻击CV：命中率50%%，命中1次"}`, index+101),
		)
	}
	next := fmt.Sprintf(`{
		"turn":42,"phase":"battle","you":{"faction":"A","ready":true},"fleets":[],"aviation":{"carriers":[],"tasks":[]},"ground_tasks":[],
		"air_combats":[{
			"id":"strike-42","turn":42,"coord":"0804","target":"group","attacker_faction":"A","defender_faction":"B",
			"attacker_count":30,"defender_count":0,"defender_size_band":"medium","attacker_losses":2,"defender_losses":8,
			"attacker_damaged":1,"attacker_withdrawn":3,"strike_hits":30,"bomb_attempts":120,
			"bombers":[{"attacker":"a1","model":"SB2C"}],"attacker_hits":[{"attacker":"a1","model":"SB2C","outcome":"摧毁"}],
			"target_allocations":[%s],"ships":[{"id":"b-cv","name":"CV","type":"CV","picture":"secret-ui-path"}],"summary":"空袭结束"
		}],
		"events":[%s,{"id":301,"turn":42,"type":"air_combat_resolved","text":"重复空战摘要"},{"id":302,"turn":42,"type":"air_strike_resolved","text":"重复空袭摘要"},{"id":303,"turn":42,"type":"unit_destroyed","text":"CV沉没"}]
	}`, strings.Join(allocations, ","), strings.Join(noisyEvents, ","))
	if err := client.replaceSnapshot(json.RawMessage(next), false); err != nil {
		t.Fatal(err)
	}
	result, err := client.wait(context.Background(), waitParams{TimeoutMS: 100})
	if err != nil {
		t.Fatal(err)
	}
	event := result.(map[string]any)["event"].(map[string]any)
	strikes := event["airstrike"].(entityMap)
	if len(strikes) != 1 || len(event["aircombat"].(entityMap)) != 0 {
		t.Fatalf("一次带 CAP 空袭应只生成一个 airstrike：%#v", event)
	}
	strike := strikes["strike-42"]
	mine := strike["result"].(map[string]any)["mine"].(map[string]any)["aircraft"].(map[string]any)
	if mine["before"] != 30 || mine["destroyed"] != 2 || mine["damaged"] != 1 || mine["disengaged"] != 3 || mine["remaining"] != 28 {
		t.Fatalf("空袭前后本方状态变化不正确：%#v", mine)
	}
	enemy := strike["result"].(map[string]any)["enemy"].(map[string]any)
	if enemy["aircraft"].(map[string]any)["destroyed"] != 8 || enemy["ships"].(map[string]any)["hits"] != 30 {
		t.Fatalf("敌方聚合战果不正确：%#v", enemy)
	}
	if len(event["log"].([]map[string]any)) != 1 {
		t.Fatalf("逐机事件和重复结算摘要应被过滤：%#v", event["log"])
	}
	encoded := mustJSON(event)
	for _, forbidden := range []string{"target_allocations", "attacker_hits", "bombers", "secret-ui-path", "aircraft_hit", "strike_bombing", "claimed_", "unverified"} {
		if containsString(encoded, forbidden) {
			t.Fatalf("聚合事件包含明细或内部字段 %s：%s", forbidden, encoded)
		}
	}
}

func TestStandaloneAirCombatUsesAggregateEvent(t *testing.T) {
	client := newStateTestClient(t)
	snapshot := json.RawMessage(`{
		"turn":9,"phase":"battle","you":{"faction":"A"},
		"air_combats":[{"id":"cap-9","turn":9,"coord":"0404","attacker_faction":"B","defender_faction":"A",
			"attacker_size_band":"large","defender_count":12,"attacker_losses":9,"defender_losses":2,"defender_damaged":1,"defender_withdrawn":2}],
		"fleets":[],"aviation":{"carriers":[],"tasks":[]},"ground_tasks":[],"events":[]
	}`)
	if err := client.replaceSnapshot(snapshot, true); err != nil {
		t.Fatal(err)
	}
	result, err := client.state(context.Background(), stateParams{Section: "event.aircombat", ID: "cap-9"})
	if err != nil {
		t.Fatal(err)
	}
	event := result.(map[string]any)["value"].(map[string]any)
	mine := event["result"].(map[string]any)["mine"].(map[string]any)["aircraft"].(map[string]any)
	if mine["before"] != 12 || mine["destroyed"] != 2 || mine["damaged"] != 1 || mine["disengaged"] != 2 || mine["remaining"] != 10 {
		t.Fatalf("独立空战聚合结果不正确：%#v", event)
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
	if json.Unmarshal(data, &snapshot) != nil || snapshot["turn"] != float64(3) {
		t.Fatalf("持久化快照不正确：%s (%v)", data, err)
	}
}

func containsString(value, part string) bool {
	return strings.Contains(value, part)
}

func mustJSON(value any) string {
	data, _ := json.Marshal(value)
	return string(data)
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
	if client.taskAirborne("af-task-ground") {
		t.Fatal("未起飞的任务不应判为空中")
	}
}

func TestSummaryIncludesGameSuppliesAndDeckCycle(t *testing.T) {
	client := newStateTestClient(t)
	snapshot := json.RawMessage(`{
		"room_id":"room-sc","status":"running","turn":1,"phase":"deploy",
		"you":{"id":"player-a","faction":"A","name":"A"},
		"players":[{"id":"player-a","faction":"A","ready":false,"connected":true}],
		"fleets":[{"id":"a-1","fleet_id":"TF61","fleet_name":"TF61","faction":"A","coord":"5246","withdrawing":true}],
		"aviation":{"deck_cycle":true,"carriers":[],"tasks":[]}, "ground_tasks":[],
		"entry":{"available":true,"deploying":false}, "supply_bases":{"A":["3725"]},
		"base_supplies":{"3725":6}, "shore_supplies":{"3624":2}, "submarines":[{"id":"sub-1"},{"id":"sub-2"}], "events":[]
	}`)
	if err := client.replaceSnapshot(snapshot, true); err != nil {
		t.Fatal(err)
	}
	summary, err := client.state(context.Background(), stateParams{})
	if err != nil {
		t.Fatal(err)
	}
	view := summary.(map[string]any)
	gameView := view["game"].(map[string]any)
	for _, key := range []string{"entry", "supply_bases", "base_supplies", "shore_supplies", "submarines"} {
		if gameView[key] == nil {
			t.Fatalf("game 缺少关键字段 %s：%#v", key, gameView)
		}
	}
	ownFleet := view["mine"].(map[string]any)["fleet"].(entityMap)["TF61"]
	if ownFleet["withdrawing"] != true {
		t.Fatalf("舰队摘要应包含 withdrawing：%#v", ownFleet)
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
		"fleets":[{"id":"contact-fleet-marker","fleet_id":"fleet_9f4c2a71d83b6e105ca8f720","fleet_name":"敌方编队","faction":"B","coord":"0804","contact_level":4,"contact_bda_pending":true,
			"members":[{"id":"b-1","fleet_id":"fleet_9f4c2a71d83b6e105ca8f720","name":"CV","type":"CV","faction":"B","coord":"0804","observed_tags":["burning"],"observed_hits":4}]}],
		"aviation":{"carriers":[],"tasks":[]},"ground_tasks":[],"ground_aircraft":[],"airfields":[],"events":[]
	}`)
	if err := client.replaceSnapshot(snapshot, true); err != nil {
		t.Fatal(err)
	}
	contacts, err := client.state(context.Background(), stateParams{Section: "enemy.fleet"})
	if err != nil {
		t.Fatal(err)
	}
	text := mustJSON(contacts)
	if containsString(text, "claimed") || containsString(text, "unverified") || containsString(text, "未核实") || containsString(text, "虚报") {
		t.Fatalf("contacts 泄露内部战果申报机制：%s", text)
	}
	if !containsString(text, "fleet_9f4c2a71d83b6e105ca8f720") || containsString(text, "B-CV1") {
		t.Fatalf("contacts 应原样保留服务端公开舰队 ID：%s", text)
	}
	if !containsString(text, "observed_damage_report") || !containsString(text, "命中×4") || !containsString(text, "起火燃烧") {
		t.Fatalf("contacts 应保留玩家看到的战损：%s", text)
	}
}

func TestFleetWindAndDeckModifierAreFlattened(t *testing.T) {
	client := newStateTestClient(t)
	snapshot := json.RawMessage(`{
		"turn":9,"phase":"battle","you":{"faction":"A"},
		"fleets":[{"id":"cv1","fleet_id":"TF16","fleet_name":"TF16","faction":"A","coord":"0202","heading":"NE","underway":false,"members":[{"id":"cv1","fleet_id":"TF16"}]}],
		"wind":{"wind":"SW","cells":"","fleets":[{"fleet_id":"TF16","heading":"NE","direction":"SW","relation":"para","has_carrier":true,"deck_modifier":-1,"changed":true,"moved":false,"wind_points":0,"underway":false,"stop_penalty":2}]},
		"aviation":{"carriers":[],"tasks":[]},"ground_tasks":[],"events":[]
	}`)
	if err := client.replaceSnapshot(snapshot, true); err != nil {
		t.Fatal(err)
	}
	result, err := client.state(context.Background(), stateParams{Section: "mine.fleet", ID: "TF16"})
	if err != nil {
		t.Fatal(err)
	}
	fleet := result.(map[string]any)["value"].(map[string]any)
	if fleet["wind_direction"] != "SW" || fleet["wind_relation"] != "para" || fleet["wind_relation_label"] != "逆风" ||
		fleet["deck_modifier"] != -1 || fleet["stop_penalty"] != 2 || fleet["heading_changed"] != true || fleet["moved"] != false {
		t.Fatalf("舰队风场与统一甲板修正没有正确合并：%#v", fleet)
	}
	for _, unwanted := range []string{"carrier_decks", "base_length", "effective_length"} {
		if _, exists := fleet[unwanted]; exists {
			t.Fatalf("舰队摘要不应展开逐航母甲板字段 %s：%#v", unwanted, fleet)
		}
	}
}
