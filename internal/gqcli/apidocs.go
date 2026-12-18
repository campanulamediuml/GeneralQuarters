package gqcli

import (
	"context"
	"regexp"
	"strings"
)

// 接口文档入口：与规则书一样由服务端权威提供（content/docs/api.md），
// CLI 只拉取并切分。三种用法：
//   - 不带参数：章节目录 + 3.1 节"操作索引"（做某件事发哪条命令、必填/可选字段）；
//   - command="SET_MOVE"：这条命令在索引与详解表里的行，加上正文里提到它的全部段落；
//   - section="3.5"：某一节全文。

type apiDocParams struct {
	Command string `json:"command"`
	Section string `json:"section"`
}

type apiIndexRow struct {
	Intent   string `json:"intent"`
	Type     string `json:"type"`
	Required string `json:"required"`
	Optional string `json:"optional"`
}

type apiDetailRow struct {
	Type     string `json:"type"`
	Section  string `json:"section"`
	Required string `json:"required"`
	Optional string `json:"optional"`
	Summary  string `json:"summary"`
}

var commandCode = regexp.MustCompile("^`([A-Z][A-Z_]*)`$")

// tableCells 解析一行 Markdown 表格；不是表格行时返回 nil。
func tableCells(line string) []string {
	if !strings.HasPrefix(line, "|") {
		return nil
	}
	parts := strings.Split(strings.TrimSpace(line), "|")
	cells := []string{}
	for _, part := range parts[1 : len(parts)-1] {
		cells = append(cells, strings.TrimSpace(part))
	}
	return cells
}

// isSeparator 判断是否为 Markdown 表格的 |---|---| 分隔行。
func isSeparator(cells []string) bool {
	if len(cells) == 0 {
		return false
	}
	for _, cell := range cells {
		if !strings.HasPrefix(cell, "-") {
			return false
		}
	}
	return true
}

// tablesInSection 返回某一节范围内的全部表格，每张表只含数据行（去掉表头与分隔行）。
func tablesInSection(lines []string, section rulebookSection) [][][]string {
	tables := [][][]string{}
	current := [][]string{}
	for _, line := range lines[section.start:section.end] {
		cells := tableCells(line)
		if cells == nil {
			if len(current) > 0 {
				tables = append(tables, current)
			}
			current = [][]string{}
			continue
		}
		if isSeparator(cells) || (len(current) == 0 && isHeader(cells)) {
			continue
		}
		current = append(current, cells)
	}
	if len(current) > 0 {
		tables = append(tables, current)
	}
	return tables
}

// isHeader 识别本文档用到的表头首列。
func isHeader(cells []string) bool {
	switch cells[0] {
	case "命令", "想做的事", "key":
		return true
	}
	return false
}

// findSection 按 "3.1" 这样的编号找节。
func findSection(sections []rulebookSection, id string) *rulebookSection {
	for i := range sections {
		if sections[i].ID == id {
			return &sections[i]
		}
	}
	return nil
}

// parseOperationIndex 解析 3.1 节的操作索引表：想做的事 | 命令 | 必填 | 可选。
func parseOperationIndex(sections []rulebookSection, lines []string) []apiIndexRow {
	section := findSection(sections, "3.1")
	if section == nil {
		return nil
	}
	rows := []apiIndexRow{}
	for _, table := range tablesInSection(lines, *section) {
		for _, cells := range table {
			if len(cells) < 4 {
				continue
			}
			match := commandCode.FindStringSubmatch(cells[1])
			if match == nil {
				continue
			}
			rows = append(rows, apiIndexRow{Intent: cells[0], Type: match[1], Required: cells[2], Optional: cells[3]})
		}
	}
	return rows
}

// parseCommandDetails 解析 3.4–3.6 节的命令详解表：命令 | 必填 | 可选 | 说明。
func parseCommandDetails(sections []rulebookSection, lines []string) []apiDetailRow {
	rows := []apiDetailRow{}
	for _, id := range []string{"3.4", "3.5", "3.6"} {
		section := findSection(sections, id)
		if section == nil {
			continue
		}
		for _, table := range tablesInSection(lines, *section) {
			for _, cells := range table {
				if len(cells) < 4 {
					continue
				}
				match := commandCode.FindStringSubmatch(cells[0])
				if match == nil {
					continue
				}
				rows = append(rows, apiDetailRow{Type: match[1], Section: id, Required: cells[1], Optional: cells[2], Summary: cells[3]})
			}
		}
	}
	return rows
}

// commandNotes 收集第 3 节正文（不含表格、标题、代码块）里以 `命令` 形式提到该命令的段落。
func commandNotes(sections []rulebookSection, lines []string, command string) []string {
	section := findSection(sections, "3")
	if section == nil {
		return nil
	}
	needle := "`" + command + "`"
	notes := []string{}
	fenced := false
	for _, line := range lines[section.start:section.end] {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			fenced = !fenced
			continue
		}
		if fenced || trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "|") {
			continue
		}
		if strings.Contains(line, needle) {
			notes = append(notes, trimmed)
		}
	}
	return notes
}

func knownCommands(index []apiIndexRow) []string {
	seen := map[string]bool{}
	commands := []string{}
	for _, row := range index {
		if !seen[row.Type] {
			seen[row.Type] = true
			commands = append(commands, row.Type)
		}
	}
	return commands
}

func (c *Client) apiDoc(ctx context.Context, params apiDocParams) (any, error) {
	var response struct {
		Markdown string `json:"markdown"`
	}
	if err := c.getJSON(ctx, "/api/v1/api-docs", &response); err != nil {
		return nil, err
	}
	sections, lines := splitRulebook(response.Markdown)
	command := strings.ToUpper(strings.TrimSpace(strings.Trim(strings.TrimSpace(params.Command), "`")))
	section := strings.TrimSpace(params.Section)
	if command != "" {
		index := parseOperationIndex(sections, lines)
		if len(index) == 0 {
			return nil, &ToolError{Message: "服务端的接口文档没有 3.1 操作索引表，无法按命令查询；用 section 取整节", Kind: "not_found"}
		}
		operations := []apiIndexRow{}
		details := []apiDetailRow{}
		for _, row := range index {
			if row.Type == command {
				operations = append(operations, row)
			}
		}
		for _, row := range parseCommandDetails(sections, lines) {
			if row.Type == command {
				details = append(details, row)
			}
		}
		if len(operations) == 0 && len(details) == 0 {
			return nil, &ToolError{Message: "接口文档里没有这条命令：" + command + "；可用命令：" + strings.Join(knownCommands(index), "、"), Kind: "not_found"}
		}
		return map[string]any{
			"document": "api", "command": command,
			"operations": operations, "details": details, "notes": commandNotes(sections, lines, command),
			"usage": "operations 是这条命令能做的事；details 是必填/可选字段与约束；notes 是正文中提到它的段落。字段含义用 gq_api section=\"3.2\" 查",
		}, nil
	}
	if section == "" {
		// 默认只给目录 + 操作索引：模型据此选命令，再按 command 或 section 深入。
		catalog := []rulebookSection{}
		for _, item := range sections {
			if item.Level <= 3 && item.ID != "" {
				catalog = append(catalog, item)
			}
		}
		return map[string]any{
			"document": "api", "total_chars": len(response.Markdown),
			"sections": catalog, "operations": parseOperationIndex(sections, lines),
			"usage": "operations 列出做某件事该发哪条命令及必填/可选字段；用 gq_api 的 command 参数（如 command=\"LAUNCH_RECON\"）取某条命令的约束与相关说明，用 section 参数（如 section=\"3.2\"）取字段速查或某一节全文，section=\"all\" 返回整份文档",
		}, nil
	}
	if section == "all" {
		return map[string]any{"document": "api", "section": "all", "markdown": response.Markdown}, nil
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
		return nil, &ToolError{Message: "接口文档里找不到这一节：" + section + "；不带参数调用可看章节目录", Kind: "not_found"}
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
		"document": "api", "section": item.ID, "title": item.Title,
		"markdown": strings.Join(lines[item.start:item.end], "\n"),
	}, nil
}
