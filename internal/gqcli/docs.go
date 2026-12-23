package gqcli

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
)

// 公开文档入口：规则书与剧本说明都由服务端权威提供（改文档即时生效），
// CLI 只负责拉取和按章节切分，不在本地另存一份副本。

type rulebookSection struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Level int    `json:"level"`
	Chars int    `json:"chars"`
	start int
	end   int
}

var rulebookHeadingID = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)*)\.?\s*`)

func splitRulebook(markdown string) ([]rulebookSection, []string) {
	lines := strings.Split(markdown, "\n")
	sections := []rulebookSection{}
	for index, line := range lines {
		level := 0
		for level < len(line) && line[level] == '#' {
			level++
		}
		if level == 0 || level > 6 || len(line) <= level || line[level] != ' ' {
			continue
		}
		title := strings.TrimSpace(line[level:])
		id := ""
		if match := rulebookHeadingID.FindStringSubmatch(title); len(match) > 1 {
			id = match[1]
		}
		sections = append(sections, rulebookSection{
			ID: id, Title: title, Level: level, start: index,
		})
	}
	for i := range sections {
		end := len(lines)
		for j := i + 1; j < len(sections); j++ {
			if sections[j].Level <= sections[i].Level {
				end = sections[j].start
				break
			}
		}
		sections[i].end = end
		sections[i].Chars = len(strings.Join(lines[sections[i].start:end], "\n"))
	}
	return sections, lines
}

func (c *Client) rulebook(ctx context.Context, params rulebookParams) (any, error) {
	var response struct {
		Markdown string `json:"markdown"`
	}
	if err := c.getJSON(ctx, "/api/v1/rulebook", &response); err != nil {
		return nil, err
	}
	sections, lines := splitRulebook(response.Markdown)
	section := strings.TrimSpace(params.Section)
	if section == "" {
		// 默认只给目录：规则书很长，模型应按章节取，而不是每回合背一遍全文。
		catalog := []rulebookSection{}
		for _, item := range sections {
			if item.Level <= 2 {
				catalog = append(catalog, item)
			}
		}
		return map[string]any{
			"document": "rulebook", "total_chars": len(response.Markdown), "sections": catalog,
			"usage": "用 gq_rulebook 的 section 参数取某一章/节全文，例如 section=\"9\" 或 section=\"9.2\"；section=\"all\" 返回整本规则书",
		}, nil
	}
	if section == "all" {
		return map[string]any{"document": "rulebook", "section": "all", "markdown": response.Markdown}, nil
	}
	matched := []rulebookSection{}
	for _, item := range sections {
		if item.ID == section || strings.TrimSuffix(item.ID, ".") == strings.TrimSuffix(section, ".") {
			matched = []rulebookSection{item}
			break
		}
		if strings.Contains(item.Title, section) {
			matched = append(matched, item)
		}
	}
	if len(matched) == 0 {
		return nil, &ToolError{Message: "规则书里找不到这一节：" + section + "；不带 section 调用可看章节目录", Kind: "not_found"}
	}
	if len(matched) > 1 {
		titles := []string{}
		for _, item := range matched {
			titles = append(titles, item.Title)
		}
		return nil, &ToolError{Message: "这一节名称不唯一，请改用编号：" + strings.Join(titles, "；"), Kind: "validation"}
	}
	item := matched[0]
	return map[string]any{
		"document": "rulebook", "section": item.ID, "title": item.Title,
		"markdown": strings.Join(lines[item.start:item.end], "\n"),
	}, nil
}

func (c *Client) scenarioDoc(ctx context.Context, params scenarioDocParams) (any, error) {
	id := strings.TrimSpace(params.ScenarioID)
	if id == "" {
		// 已加入房间时默认看本局剧本；还没进房就给公开剧本列表。
		c.mu.Lock()
		var scenario struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(c.snapshot["scenario"], &scenario)
		c.mu.Unlock()
		id = scenario.ID
	}
	if id == "" || id == "list" {
		var list map[string]any
		if err := c.getJSON(ctx, "/api/v1/scenarios", &list); err != nil {
			return nil, err
		}
		list["usage"] = "用 gq_scenario 的 scenario_id 取某个剧本的说明与双方编成；已加入房间时不带参数即读本局剧本"
		return list, nil
	}
	var brief map[string]any
	if err := c.getJSON(ctx, "/api/v1/scenarios/"+id+"/brief", &brief); err != nil {
		return nil, err
	}
	brief["note"] = "包含双方开战前的完整编成（含初始待命部队）；实时位置、损伤和后续变化仍须通过 gq_state 与战争迷雾下的接触查询"
	return brief, nil
}
