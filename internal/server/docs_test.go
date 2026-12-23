package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func newDocTestServer(t *testing.T) (*Server, *httptest.Server) {
	t.Helper()
	dir := t.TempDir()
	mustWrite := func(rel, content string) {
		t.Helper()
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("docs/rulebook.md", "# 9. 空袭\n内容\n")
	mustWrite("docs/api.md", "# General Quarters API\n\n## 3. 命令 RPC\n内容\n")
	mustWrite("docs/gq-api.md", "# General Quarters GQ 工具 API\n\n## 2. 工具调用\n内容\n")
	mustWrite("scenarios/_coral_real/scenario.json", `{"id":"_coral_real","name":"珊瑚海","year":1942,"max_turns":120}`)
	mustWrite("scenarios/_coral_real/brief.md", "珊瑚海公开说明\n")
	mustWrite("maps/_coral_real/map.json", `{"rows":40,"cols":30}`)
	mustWrite("units/sandbox.json", `{"aircraft":[{"id":"f6f","faction":"A","model":"F6F-5 地狱猫","kind":"fighter","strength":3,"range":15,"air_combat":5,"bomb_capable":true}]}`)
	mustWrite("scenarios/_marianas/scenario.json", `{"id":"_marianas","name":"马里亚纳","year":1944,"map":"big"}`)
	mustWrite("maps/big/map.json", `{"rows":60,"cols":89}`)
	// 没有 scenario.json 的目录不该出现在列表里。
	mustWrite("scenarios/_broken/README.txt", "broken")

	s := &Server{contentDir: dir}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/rulebook", s.rulebookDoc)
	mux.HandleFunc("GET /api/v1/api-docs", s.apiDocs)
	mux.HandleFunc("GET /api/v1/gq-api-docs", s.gqAPIDocs)
	mux.HandleFunc("GET /api/v1/airplanes", s.airplaneCatalog)
	mux.HandleFunc("GET /api/v1/scenarios", s.listScenarioDocs)
	mux.HandleFunc("GET /api/v1/scenarios/{id}/brief", s.scenarioBriefDoc)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return s, server
}

func getDocJSON(t *testing.T, url string) (int, map[string]any) {
	t.Helper()
	response, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var body map[string]any
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, body
}

func TestPublicDocEndpoints(t *testing.T) {
	_, server := newDocTestServer(t)

	status, rulebook := getDocJSON(t, server.URL+"/api/v1/rulebook")
	if status != 200 || rulebook["document"] != "rulebook" || rulebook["markdown"] != "# 9. 空袭\n内容\n" {
		t.Fatalf("规则书接口异常：%d %#v", status, rulebook)
	}

	// 两份文档分别服务客户端开发者与 gq 工具调用方，均直接读取数据目录。
	status, apiDocument := getDocJSON(t, server.URL+"/api/v1/api-docs")
	if status != 200 || apiDocument["document"] != "api" || apiDocument["markdown"] != "# General Quarters API\n\n## 3. 命令 RPC\n内容\n" {
		t.Fatalf("API 文档接口异常：%d %#v", status, apiDocument)
	}
	status, gqDocument := getDocJSON(t, server.URL+"/api/v1/gq-api-docs")
	if status != 200 || gqDocument["document"] != "gq-api" || gqDocument["markdown"] != "# General Quarters GQ 工具 API\n\n## 2. 工具调用\n内容\n" {
		t.Fatalf("GQ 工具文档接口异常：%d %#v", status, gqDocument)
	}
	airplaneStatus, airplanes := getDocJSON(t, server.URL+"/api/v1/airplanes")
	if airplaneStatus != 200 {
		t.Fatalf("飞机属性接口状态码：%d %#v", airplaneStatus, airplanes)
	}
	items := airplanes["airplanes"].([]any)
	fighter := items[0].(map[string]any)
	if airplanes["count"] != 1.0 || fighter["model"] != "F6F-5 地狱猫" || fighter["base_range"] != 15.0 || len(fighter["loadouts"].([]any)) != 3 {
		t.Fatalf("飞机属性接口异常：%d %#v", status, airplanes)
	}

	status, list := getDocJSON(t, server.URL+"/api/v1/scenarios")
	if status != 200 {
		t.Fatalf("剧本列表状态码：%d", status)
	}
	scenarioItems := list["scenarios"].([]any)
	if len(scenarioItems) != 2 {
		t.Fatalf("应只列出有效剧本：%#v", scenarioItems)
	}
	first := scenarioItems[0].(map[string]any)
	second := scenarioItems[1].(map[string]any)
	if first["id"] != "_coral_real" || second["id"] != "_marianas" {
		t.Fatalf("列表应按历史时间排序：%#v", items)
	}
	if first["map_rows"] != 40.0 || first["map_cols"] != 30.0 || first["has_brief"] != true || first["max_turns"] != 120.0 {
		t.Fatalf("剧本摘要字段不对：%#v", first)
	}
	if second["has_brief"] != false || second["map_rows"] != 60.0 || second["map_cols"] != 89.0 {
		t.Fatalf("无说明的剧本应标 has_brief=false：%#v", second)
	}

	status, brief := getDocJSON(t, server.URL+"/api/v1/scenarios/_coral_real/brief")
	if status != 200 || brief["name"] != "珊瑚海" || brief["markdown"] != "珊瑚海公开说明\n" {
		t.Fatalf("剧本说明接口异常：%d %#v", status, brief)
	}
	order := brief["order_of_battle"].(map[string]any)
	if order["A"].(map[string]any)["fleets"] == nil || order["B"].(map[string]any)["airfields"] == nil {
		t.Fatalf("剧本双方编成没有完整返回：%#v", brief)
	}
	if status, _ := getDocJSON(t, server.URL+"/api/v1/scenarios/_marianas/brief"); status != 404 {
		t.Fatalf("没有说明的剧本应返回 404，得到 %d", status)
	}
	if status, _ := getDocJSON(t, server.URL+"/api/v1/scenarios/bad!!id/brief"); status != 400 {
		t.Fatalf("非法剧本 ID 应返回 400，得到 %d", status)
	}
}
