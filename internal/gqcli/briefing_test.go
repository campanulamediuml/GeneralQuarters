package gqcli

import (
	"context"
	"encoding/json"
	"testing"

	"generalquarters/internal/game"
)

func newBriefingClient(t *testing.T, snapshot string) *Client {
	t.Helper()
	client := newStateTestClient(t)
	if err := client.replaceSnapshot(json.RawMessage(snapshot), true); err != nil {
		t.Fatal(err)
	}
	return client
}

func attentionCodes(t *testing.T, client *Client) ([]attentionItem, map[string]attentionItem) {
	t.Helper()
	summary, err := client.state(context.Background(), stateParams{})
	if err != nil {
		t.Fatal(err)
	}
	items, ok := summary.(map[string]any)["game"].(map[string]any)["attention"].([]attentionItem)
	if !ok {
		t.Fatalf("摘要没有 attention：%#v", summary)
	}
	byCode := map[string]attentionItem{}
	for _, item := range items {
		byCode[item.Code] = item
	}
	return items, byCode
}

func TestAttentionWarnsWhenNoReconAndNoCAP(t *testing.T) {
	client := newBriefingClient(t, `{
		"status":"running","turn":3,"phase":"battle",
		"you":{"id":"player-a","faction":"A","ready":false},
		"fleets":[{"id":"cv1","fleet_id":"TF16","faction":"A","coord":"0202","members":[{"id":"cv1"}]}],
		"aviation":{"carriers":[{"unit_id":"cv1","name":"企业","faction":"A","aircraft":[
			{"id":"f1","kind":"fighter","model":"F6F-5","status":"hangar","single_seat":true},
			{"id":"f2","kind":"fighter","model":"F6F-5","status":"hangar","single_seat":true},
			{"id":"s1","kind":"dive_bomber","model":"SBD-5","status":"hangar","single_seat":false,"bomb_capable":true,"anti_ship":2}
		]}],"tasks":[]},
		"ground_tasks":[]
	}`)
	_, byCode := attentionCodes(t, client)
	recon, ok := byCode["no_recon"]
	if !ok {
		t.Fatalf("没有侦察任务时应提示 no_recon：%#v", byCode)
	}
	if recon.Level != "high" || recon.Command["type"] != "LAUNCH_RECON" || recon.Command["cycle"] != true {
		t.Fatalf("no_recon 模板不对：%#v", recon)
	}
	ids := recon.Command["aircraft_ids"].([]string)
	if len(ids) != 1 || ids[0] != "s1" {
		t.Fatalf("单座战斗机不应被选进侦察模板：%#v", ids)
	}
	if len(recon.MissingParams) != 1 || recon.MissingParams[0] != "heading" {
		t.Fatalf("侦察模板应要求模型补航向：%#v", recon.MissingParams)
	}
	cap, ok := byCode["no_cap"]
	if !ok || cap.Command["type"] != "LAUNCH_CAP" || len(cap.Command["aircraft_ids"].([]string)) != 2 {
		t.Fatalf("空闲战斗机应触发 no_cap 并给出模板：%#v", byCode)
	}
	if _, ok := byCode["recon_cycle_off"]; ok {
		t.Fatal("完全没有侦察时不应再提示 recon_cycle_off")
	}
	client.mu.Lock()
	wait := client.connectionResultLocked(true)
	client.mu.Unlock()
	if _, ok := wait["game"].(map[string]any)["attention_note"]; !ok {
		t.Fatal("未 ready 时等待结果应在 game 中附 attention_note")
	}
}

func TestAttentionClearsWithCyclicReconAndAirborneCAP(t *testing.T) {
	client := newBriefingClient(t, `{
		"status":"running","turn":3,"phase":"battle",
		"you":{"id":"player-a","faction":"A","ready":true},
		"fleets":[{"id":"cv1","fleet_id":"TF16","faction":"A","coord":"0202","members":[{"id":"cv1"}]}],
		"aviation":{"carriers":[{"unit_id":"cv1","name":"企业","faction":"A"}],"tasks":[
			{"id":"r1","kind":"recon","fleet_id":"TF16","carrier_id":"cv1","carrier_ids":["cv1"],"airborne_count":1,"night_safe":true,"heading":"NE",
				"aircraft":[{"id":"s1","status":"recon","on_cycle":true}]},
			{"id":"c1","kind":"cap","fleet_id":"TF16","carrier_id":"cv1","carrier_ids":["cv1"],"airborne_count":0,"night_safe":true,
				"aircraft":[{"id":"f1","status":"cap","on_cycle":true}]}
		]},
		"ground_tasks":[]
	}`)
	_, byCode := attentionCodes(t, client)
	for _, code := range []string{"no_recon", "recon_cycle_off", "no_cap", "cap_cycle_off", "night_risk"} {
		if _, ok := byCode[code]; ok {
			t.Fatalf("侦察与 CAP 正常时不应出现 %s", code)
		}
	}
	summary, err := client.state(context.Background(), stateParams{})
	if err != nil {
		t.Fatal(err)
	}
	mine := summary.(map[string]any)["mine"].(map[string]any)
	own := mine["fleet"].(entityMap)
	if len(own) != 1 {
		t.Fatalf("己方舰队摘要缺失：%#v", own)
	}
	missionIDs := stringIDs(own["TF16"]["mission_ids"])
	if len(missionIDs) != 2 {
		t.Fatalf("舰队应挂 2 支运行中的任务：%#v", own["TF16"])
	}
	tasks := mine["mission"].(entityMap)
	if tasks["r1"]["id"] != "r1" || tasks["r1"]["cycle"] != true || tasks["r1"]["heading"] != "NE" {
		t.Fatalf("任务摘要缺少持续指令：%#v", tasks["r1"])
	}
	client.mu.Lock()
	wait := client.connectionResultLocked(true)
	client.mu.Unlock()
	if _, ok := wait["game"].(map[string]any)["attention_note"]; ok {
		t.Fatal("已 ready 后等待不应再附 attention_note")
	}
}

func TestAttentionFlagsReconCycleOffStaleContactAndStrike(t *testing.T) {
	client := newBriefingClient(t, `{
		"status":"running","turn":8,"phase":"battle",
		"you":{"id":"player-a","faction":"A","ready":false},
		"fleets":[
			{"id":"cv1","fleet_id":"TF16","faction":"A","coord":"0202","members":[{"id":"cv1"}]},
			{"id":"b-1","fleet_id":"TF8","faction":"B","coord":"0804","contact_level":3,"contact_stale_turns":3}
		],
		"aviation":{"carriers":[{"unit_id":"cv1","name":"企业","faction":"A","aircraft":[
			{"id":"s1","kind":"dive_bomber","model":"SBD-5","status":"hangar","single_seat":false,"bomb_capable":true,"anti_ship":2}
		]}],"tasks":[
			{"id":"r1","kind":"recon","fleet_id":"TF16","airborne_count":0,"night_safe":true,
				"aircraft":[{"id":"s9","status":"hangar","on_cycle":false,"cycle_opt_out":true}]}
		]},
		"ground_tasks":[]
	}`)
	_, byCode := attentionCodes(t, client)
	if _, ok := byCode["recon_cycle_off"]; !ok {
		t.Fatalf("侦察循环关闭应提示 recon_cycle_off：%#v", byCode)
	}
	if _, ok := byCode["stale_contact"]; !ok {
		t.Fatalf("情报过期应提示 stale_contact：%#v", byCode)
	}
	strike, ok := byCode["strike_opportunity"]
	if !ok {
		t.Fatalf("有 3 级接触和闲置攻击机应提示 strike_opportunity：%#v", byCode)
	}
	if strike.Preview["coord"] != "0804" {
		t.Fatalf("strike_opportunity 应给出可直接预估的目标：%#v", strike.Preview)
	}
	if _, ok := byCode["no_recon"]; ok {
		t.Fatal("已有侦察任务时不应再提示 no_recon")
	}
}

func TestReconCapableMatchesEngineSingleSeatFallback(t *testing.T) {
	// 没写 single_seat 的战斗机（现有机型库里 F4F/F6F 就是这样）必须按单座排除，
	// 否则侦察模板会选中根本不能侦察的战斗机。
	fighter := game.AirUnit{AircraftState: game.AircraftState{Kind: "fighter"}}
	if reconCapable(fighter) {
		t.Fatal("缺省 single_seat 的战斗机不应被选为侦察机")
	}
	multiSeat := game.AirUnit{AircraftState: game.AircraftState{Kind: "fighter", SingleSeat: boolPtr(false)}}
	if !reconCapable(multiSeat) {
		t.Fatal("双座战斗机应能侦察")
	}
	singleSeat := game.AirUnit{AircraftState: game.AircraftState{Kind: "dive_bomber", SingleSeat: boolPtr(true)}}
	if reconCapable(singleSeat) {
		t.Fatal("显式单座飞机不应被选为侦察机")
	}
	bomber := game.AirUnit{AircraftState: game.AircraftState{Kind: "dive_bomber"}}
	if !reconCapable(bomber) {
		t.Fatal("双座俯冲轰炸机应能侦察")
	}
}

func boolPtr(value bool) *bool { return &value }

func TestAttentionSkipsDeployPhase(t *testing.T) {
	client := newBriefingClient(t, `{
		"status":"deploy","turn":0,"phase":"deploy",
		"you":{"id":"player-a","faction":"A","ready":false},
		"fleets":[{"id":"cv1","fleet_id":"TF16","faction":"A","coord":"0202","members":[{"id":"cv1"}]}],
		"aviation":{"carriers":[{"unit_id":"cv1","name":"企业","faction":"A"}],"tasks":[]},
		"ground_tasks":[]
	}`)
	items, _ := attentionCodes(t, client)
	if len(items) != 0 {
		t.Fatalf("部署阶段不应出现战斗提示：%#v", items)
	}
}

func TestAttentionRestoresManualReconAndCAPCycles(t *testing.T) {
	client := newBriefingClient(t, `{
		"status":"running","turn":9,"phase":"battle","night":false,
		"you":{"id":"player-a","faction":"A","ready":false},
		"fleets":[{"id":"cv1","fleet_id":"TF16","faction":"A","coord":"0202","members":[{"id":"cv1"}]}],
		"aviation":{"carriers":[{"unit_id":"cv1","name":"企业","faction":"A"}],"tasks":[
			{"id":"r1","kind":"recon","fleet_id":"TF16","night_safe":true,"aircraft":[{"id":"s1","status":"recon","on_cycle":true}]},
			{"id":"r2","kind":"recon","fleet_id":"TF16","night_safe":true,"aircraft":[{"id":"s2","status":"recon","on_cycle":false}]},
			{"id":"c1","kind":"cap","fleet_id":"TF16","night_safe":true,"aircraft":[{"id":"f1","status":"cap","on_cycle":false}]}
		]},
		"ground_tasks":[]
	}`)
	_, byCode := attentionCodes(t, client)
	recon, ok := byCode["recon_cycle_off"]
	if !ok || recon.Command["type"] != "SET_AIR_CYCLE" || recon.Command["cycle"] != true {
		t.Fatalf("部分侦察循环关闭也应给出恢复模板：%#v", byCode)
	}
	if ids := recon.Command["aircraft_ids"].([]string); len(ids) != 1 || ids[0] != "s2" {
		t.Fatalf("侦察循环模板应只包含未循环算子：%#v", recon.Command)
	}
	cap, ok := byCode["cap_cycle_off"]
	if !ok || cap.Command["type"] != "SET_AIR_CYCLE" || cap.Command["cycle"] != true {
		t.Fatalf("CAP 循环关闭应给出恢复模板：%#v", byCode)
	}
	if ids := cap.Command["aircraft_ids"].([]string); len(ids) != 1 || ids[0] != "f1" {
		t.Fatalf("CAP 循环模板算子不正确：%#v", cap.Command)
	}
}

func TestAttentionUsesSeaplaneBaseReconAtNight(t *testing.T) {
	client := newBriefingClient(t, `{
		"status":"running","turn":24,"phase":"battle","night":true,
		"you":{"id":"player-a","faction":"A","ready":false},
		"fleets":[],
		"airfields":[{"id":"sp-a","faction":"A","name":"沙洲","coord":"2459","type":"seaplane","runways":4}],
		"ground_aircraft":[
			{"id":"pby-1","carrier_id":"sp-a","faction":"A","kind":"recon","seaplane":true,"status":"hangar","single_seat":false},
			{"id":"pby-2","carrier_id":"sp-a","faction":"A","kind":"recon","seaplane":true,"status":"ready","single_seat":false}
		],
		"aviation":{"carriers":[{"unit_id":"cv1","name":"企业","faction":"A","aircraft":[
			{"id":"sbd","kind":"dive_bomber","status":"hangar","single_seat":false,"bomb_capable":true}
		]}],"tasks":[]},
		"ground_tasks":[]
	}`)
	_, byCode := attentionCodes(t, client)
	night, ok := byCode["night_seaplane_recon"]
	if !ok || night.Command["type"] != "LAUNCH_RECON" || night.Command["cycle"] != true {
		t.Fatalf("夜间基地水机可用时应提示持续侦察：%#v", byCode)
	}
	if ids := night.Command["aircraft_ids"].([]string); len(ids) != 2 || ids[0] != "pby-1" || ids[1] != "pby-2" {
		t.Fatalf("夜间模板应只选基地水机：%#v", night.Command)
	}
	if !containsString(night.Text, "50%") || !containsString(night.Text, "不判夜间摔毁") {
		t.Fatalf("夜间提示应准确说明收益与效率：%s", night.Text)
	}
	noRecon := byCode["no_recon"]
	if ids := noRecon.Command["aircraft_ids"].([]string); len(ids) != 2 || ids[0] != "pby-1" {
		t.Fatalf("no_recon 在夜间不应推荐普通舰载机：%#v", noRecon.Command)
	}
}

func TestAttentionNightSeaplaneCycleDoesNotRecommendNewTask(t *testing.T) {
	client := newBriefingClient(t, `{
		"status":"running","turn":25,"phase":"battle","night":true,
		"you":{"id":"player-a","faction":"A","ready":false},
		"fleets":[],
		"airfields":[{"id":"sp-a","faction":"A","coord":"2459","type":"seaplane","runways":4}],
		"ground_aircraft":[{"id":"pby-2","carrier_id":"sp-a","faction":"A","kind":"recon","seaplane":true,"status":"hangar"}],
		"aviation":{"carriers":[],"tasks":[]},
		"ground_tasks":[{"id":"af-r1","kind":"recon","night_safe":true,"aircraft":[
			{"id":"pby-1","carrier_id":"sp-a","kind":"recon","seaplane":true,"status":"recon","on_cycle":false}
		]}]
	}`)
	_, byCode := attentionCodes(t, client)
	if _, ok := byCode["night_seaplane_recon"]; ok {
		t.Fatalf("已有夜间基地水机侦察时不应要求新建任务：%#v", byCode)
	}
	cycle, ok := byCode["recon_cycle_off"]
	if !ok || cycle.Command["type"] != "SET_AIR_CYCLE" {
		t.Fatalf("已有夜间水机任务应恢复循环而非重建：%#v", byCode)
	}
}
