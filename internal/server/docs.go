package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// 公开文档接口：规则书、API 文档和各剧本的公开说明。
// 内容直接读数据目录（content/docs/rulebook.md、content/docs/api.md、content/scenarios/<id>/brief.md），
// 和机型默认库一样改文件即生效，不需要重启。
// 这里只提供公开文字，绝不返回双方编成、部署等内部剧本数据。

func validScenarioDocID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			continue
		}
		return false
	}
	return true
}

func readPublicDoc(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func (s *Server) rulebookDoc(w http.ResponseWriter, r *http.Request) {
	markdown, err := readPublicDoc(filepath.Join(s.contentDir, "docs", "rulebook.md"))
	if err != nil {
		writeError(w, http.StatusNotFound, "规则书文档不可用")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"document": "rulebook", "markdown": markdown})
}

// apiDocs 下发完整游戏协议文档（content/docs/api.md），供客户端开发者查阅。
func (s *Server) apiDocs(w http.ResponseWriter, r *http.Request) {
	markdown, err := readPublicDoc(filepath.Join(s.contentDir, "docs", "api.md"))
	if err != nil {
		writeError(w, http.StatusNotFound, "API 文档不可用")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"document": "api", "markdown": markdown})
}

// gqAPIDocs 下发独立的 gq 工具文档，内容只描述模型实际可调用的工具、命令字段和规范化状态。
func (s *Server) gqAPIDocs(w http.ResponseWriter, r *http.Request) {
	markdown, err := readPublicDoc(filepath.Join(s.contentDir, "docs", "gq-api.md"))
	if err != nil {
		writeError(w, http.StatusNotFound, "GQ 工具文档不可用")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"document": "gq-api", "markdown": markdown})
}

type scenarioDocSummary struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Year        int    `json:"year"`
	Description string `json:"description,omitempty"`
	MaxTurns    int    `json:"max_turns"`
	MapRows     int    `json:"map_rows"`
	MapCols     int    `json:"map_cols"`
	HasBrief    bool   `json:"has_brief"`
}

func (s *Server) listScenarioDocs(w http.ResponseWriter, r *http.Request) {
	entries, err := os.ReadDir(filepath.Join(s.contentDir, "scenarios"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取剧本目录失败")
		return
	}
	list := []scenarioDocSummary{}
	for _, entry := range entries {
		if !entry.IsDir() || !validScenarioDocID(entry.Name()) {
			continue
		}
		id := entry.Name()
		var scenario struct {
			Name        string `json:"name"`
			Year        int    `json:"year"`
			Description string `json:"description"`
			MaxTurns    int    `json:"max_turns"`
			Map         string `json:"map"`
		}
		data, err := os.ReadFile(filepath.Join(s.contentDir, "scenarios", id, "scenario.json"))
		if err != nil || json.Unmarshal(data, &scenario) != nil {
			continue
		}
		mapID := scenario.Map
		if mapID == "" {
			mapID = id
		}
		var gameMap struct {
			Rows int `json:"rows"`
			Cols int `json:"cols"`
		}
		if mapData, err := os.ReadFile(filepath.Join(s.contentDir, "maps", mapID, "map.json")); err == nil {
			_ = json.Unmarshal(mapData, &gameMap)
		}
		_, briefErr := os.Stat(filepath.Join(s.contentDir, "scenarios", id, "brief.md"))
		list = append(list, scenarioDocSummary{
			ID: id, Name: scenario.Name, Year: scenario.Year, Description: scenario.Description,
			MaxTurns: scenario.MaxTurns, MapRows: gameMap.Rows, MapCols: gameMap.Cols,
			HasBrief: briefErr == nil,
		})
	}
	// 与首页一致：按历史时间排列，同年按 ID 保证稳定。
	sort.Slice(list, func(i, j int) bool {
		if list[i].Year != list[j].Year {
			return list[i].Year < list[j].Year
		}
		return list[i].ID < list[j].ID
	})
	writeJSON(w, http.StatusOK, map[string]any{"scenarios": list})
}

func (s *Server) scenarioBriefDoc(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validScenarioDocID(id) {
		writeError(w, http.StatusBadRequest, "剧本 ID 无效")
		return
	}
	markdown, err := readPublicDoc(filepath.Join(s.contentDir, "scenarios", id, "brief.md"))
	if err != nil {
		writeError(w, http.StatusNotFound, "该剧本没有公开说明："+id)
		return
	}
	name := ""
	if data, err := os.ReadFile(filepath.Join(s.contentDir, "scenarios", id, "scenario.json")); err == nil {
		var scenario struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(data, &scenario) == nil {
			name = scenario.Name
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "name": name, "markdown": strings.TrimSpace(markdown) + "\n"})
}
