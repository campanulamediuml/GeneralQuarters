package gqcli

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"generalquarters/internal/game"
)

const testRulebook = `# General Quarters 规则书

# 1. 总则
总则内容
## 1.1 目的
目的内容
# 9. 空袭
空袭章引言
## 9.2 空袭接敌流程
接敌内容
## 9.5 投弹
投弹内容
# 14. 战果计分与战争迷雾
计分内容
`

func newDocTestClient(t *testing.T) *Client {
	t.Helper()
	server := httptest.NewServer(newDocMux())
	t.Cleanup(server.Close)
	client, err := NewClient(Config{StateDir: t.TempDir(), ServerURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)
	return client
}

// newDocMux 是公开文档接口的假服务端；gq_api 测试再挂载独立工具文档端点。
func newDocMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/rulebook", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"document": "rulebook", "markdown": testRulebook})
	})
	mux.HandleFunc("GET /api/v1/scenarios", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"scenarios": []map[string]any{{"id": "_coral_real", "name": "珊瑚海"}}})
	})
	mux.HandleFunc("GET /api/v1/scenarios/_coral_real/brief", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "_coral_real", "name": "珊瑚海", "markdown": "公开说明", "order_of_battle": map[string]any{"A": map[string]any{"ship_count": 12}, "B": map[string]any{"ship_count": 15}}})
	})
	mux.HandleFunc("GET /api/v1/scenarios/_midway/brief", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "_midway", "name": "中途岛", "markdown": "中途岛说明"})
	})
	mux.HandleFunc("GET /api/v1/airplanes", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"range_note": "航程不是作战半径",
			"airplanes": []map[string]any{{
				"key": "f6f", "id": "f6f", "faction": "A", "model": "F6F-5 地狱猫", "name": "战斗机", "kind": "fighter", "kind_label": "战斗机",
				"strength": 3, "base_range": 15, "air_combat": 5, "anti_ship": 0, "anti_ground": 0, "scenario_ids": []string{"_symmetric"},
				"loadouts": []map[string]any{{"id": "tank", "label": "副油箱", "range": 23, "air_combat": 5, "anti_ship": 0, "anti_ground": 0}, {"id": "bomb+tank", "label": "炸弹（副油箱）", "range": 20, "air_combat": 5, "anti_ship": 1, "anti_ground": 1}},
			}},
		})
	})
	return mux
}

func TestRulebookCatalogAndSections(t *testing.T) {
	client := newDocTestClient(t)
	result, err := client.rulebook(context.Background(), rulebookParams{})
	if err != nil {
		t.Fatal(err)
	}
	catalog := result.(map[string]any)
	if _, ok := catalog["markdown"]; ok {
		t.Fatal("默认不应返回规则书全文")
	}
	sections := catalog["sections"].([]rulebookSection)
	if len(sections) != 7 {
		t.Fatalf("目录应含一级和二级标题：%#v", sections)
	}
	if sections[0].ID != "" || sections[1].ID != "1" || sections[4].ID != "9.2" {
		t.Fatalf("章节编号解析不对：%#v", sections)
	}

	section, err := client.rulebook(context.Background(), rulebookParams{Section: "9.2"})
	if err != nil {
		t.Fatal(err)
	}
	body := section.(map[string]any)
	if body["title"] != "9.2 空袭接敌流程" || body["markdown"] != "## 9.2 空袭接敌流程\n接敌内容" {
		t.Fatalf("按小节取内容不对：%#v", body)
	}

	chapter, err := client.rulebook(context.Background(), rulebookParams{Section: "9"})
	if err != nil {
		t.Fatal(err)
	}
	markdown := chapter.(map[string]any)["markdown"].(string)
	if !containsString(markdown, "空袭章引言") || !containsString(markdown, "投弹内容") || containsString(markdown, "计分内容") {
		t.Fatalf("整章应包含小节且不越界：%s", markdown)
	}

	all, err := client.rulebook(context.Background(), rulebookParams{Section: "all"})
	if err != nil || all.(map[string]any)["markdown"] != testRulebook {
		t.Fatalf("all 应返回全文：%#v %v", all, err)
	}
	if _, err := client.rulebook(context.Background(), rulebookParams{Section: "不存在的一章"}); err == nil {
		t.Fatal("未知章节应报错")
	}
}

func TestAirplaneCatalogQueries(t *testing.T) {
	client := newDocTestClient(t)
	brief, err := client.call(context.Background(), Request{Method: "gq.airplanes"})
	if err != nil {
		t.Fatal(err)
	}
	briefResult := brief.(map[string]any)
	if briefResult["count"] != 1 || briefResult["view"] != "brief" {
		t.Fatalf("飞机摘要回执不正确：%#v", briefResult)
	}
	summary := briefResult["airplanes"].([]map[string]any)[0]
	if summary["model"] != "F6F-5 地狱猫" || summary["strength"] != 3 {
		t.Fatalf("飞机基础属性缺失：%#v", summary)
	}
	if _, exists := summary["loadouts"]; exists {
		t.Fatalf("默认摘要不应返回逐挂载明细：%#v", summary)
	}

	detailed, err := client.call(context.Background(), Request{Method: "gq_airplanes", Params: json.RawMessage(`{"id":"f6f","loadout":"bomb+tank"}`)})
	if err != nil {
		t.Fatal(err)
	}
	airplanes := detailed.(map[string]any)["airplanes"].([]game.AircraftCatalogEntry)
	if len(airplanes) != 1 || len(airplanes[0].Loadouts) != 1 || airplanes[0].Loadouts[0].Range != 20 || airplanes[0].Loadouts[0].AntiShip != 1 {
		t.Fatalf("按 ID 与挂载查询不正确：%#v", detailed)
	}
	if _, err := client.call(context.Background(), Request{Method: "gq.airplanes", Params: json.RawMessage(`{"id":"missing"}`)}); err == nil {
		t.Fatal("未知机型 ID 应报错")
	}
	if _, err := client.call(context.Background(), Request{Method: "gq.airplanes", Params: json.RawMessage(`{"faction":"C"}`)}); err == nil {
		t.Fatal("非法阵营应报错")
	}
}

func TestScenarioDocDefaultsToCurrentRoom(t *testing.T) {
	client := newDocTestClient(t)
	list, err := client.scenarioDoc(context.Background(), scenarioDocParams{})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := list.(map[string]any)["scenarios"]; !ok {
		t.Fatalf("未加入房间时应返回剧本列表：%#v", list)
	}

	if err := client.replaceSnapshot(json.RawMessage(`{"scenario":{"id":"_midway","name":"中途岛"}}`), true); err != nil {
		t.Fatal(err)
	}
	brief, err := client.scenarioDoc(context.Background(), scenarioDocParams{})
	if err != nil {
		t.Fatal(err)
	}
	if brief.(map[string]any)["id"] != "_midway" {
		t.Fatalf("已加入房间时应默认读本局剧本：%#v", brief)
	}
	other, err := client.scenarioDoc(context.Background(), scenarioDocParams{ScenarioID: "_coral_real"})
	if err != nil || other.(map[string]any)["markdown"] != "公开说明" {
		t.Fatalf("指定剧本读取失败：%#v %v", other, err)
	}
	order := other.(map[string]any)["order_of_battle"].(map[string]any)
	if order["A"].(map[string]any)["ship_count"] != 12.0 || order["B"].(map[string]any)["ship_count"] != 15.0 {
		t.Fatalf("gq_scenario 没有透传双方编成：%#v", other)
	}
	if _, err := client.scenarioDoc(context.Background(), scenarioDocParams{ScenarioID: "_unknown"}); err == nil {
		t.Fatal("未知剧本应报错")
	}
}
