package gqcli

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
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

// newDocMux 是公开文档接口的假服务端；接口文档测试再往里挂 /api/v1/api-docs。
func newDocMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/rulebook", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"document": "rulebook", "markdown": testRulebook})
	})
	mux.HandleFunc("GET /api/v1/scenarios", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"scenarios": []map[string]any{{"id": "_coral_real", "name": "珊瑚海"}}})
	})
	mux.HandleFunc("GET /api/v1/scenarios/_coral_real/brief", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "_coral_real", "name": "珊瑚海", "markdown": "公开说明"})
	})
	mux.HandleFunc("GET /api/v1/scenarios/_midway/brief", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "_midway", "name": "中途岛", "markdown": "中途岛说明"})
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
	if _, err := client.scenarioDoc(context.Background(), scenarioDocParams{ScenarioID: "_unknown"}); err == nil {
		t.Fatal("未知剧本应报错")
	}
}
