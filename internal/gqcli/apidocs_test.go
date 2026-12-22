package gqcli

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const testAPIDocRaw = `# General Quarters API

## 3. 命令 RPC

### 3.1 操作索引

全部 2 条命令只有这一张入口表。

| 想做的事 | 命令 §type§ | 必填 | 可选 |
|---|---|---|---|
| 战斗阶段规划移动 | §SET_MOVE§ | §unit_id, coord§ | — |
| 撤销移动规划 | §CLEAR_MOVE§ | §unit_id§ | — |
| 撤销无线电 | §CLEAR_MOVE§ | §task_id§ | — |

### 3.2 字段速查

| key | 类型 |
|---|---|
| §unit_id§ | string |

### 3.3 生效时机

| 命令 | 提交时 |
|---|---|
| §SET_MOVE§ | 保存规划 |

战斗阶段的 §SET_MOVE§ 只登记规划。

§§§json
{"type": "SET_MOVE"}
§§§

### 3.4 舰队命令

| 命令 | 必填 | 可选 | 说明 |
|---|---|---|---|
| §SET_MOVE§ | §unit_id, coord§ | — | 规划移动 |
| §CLEAR_MOVE§ | §unit_id§ | — | 撤销 |

## 4. Ready
`

// 占位符 § 在运行时换回反引号：Go 原始字符串里写不了反引号。
var testAPIDoc = strings.ReplaceAll(testAPIDocRaw, "§", "`")

// 不带任何字段的命令。
var noFieldCommands = map[string]bool{"BEGIN_ENTRY": true, "CONFIRM_ENTRY": true, "SURRENDER": true}

// 服务端实际接受的全部命令类型（internal/server/server.go 与 internal/game 的分派表）。
var engineCommandTypes = []string{
	"SET_MOVE", "CLEAR_MOVE", "SET_HEADING", "SET_AUTO_NAV", "SET_ENGAGEMENT",
	"MERGE_FLEET", "REORGANIZE_HEX", "SPLIT_FLEET", "BEGIN_ENTRY", "CONFIRM_ENTRY", "SURRENDER", "DEPLOY_SUB",
	"SET_LOADOUT", "LIFT_TO_DECK", "RETURN_TO_HANGAR", "RECOVER_AIR",
	"LAUNCH_CAP", "LAUNCH_COVER", "LAUNCH_RECON", "LAUNCH_STRIKE", "LAUNCH_ASW", "LAUNCH_TRANSFER",
	"SET_STRIKE_TARGET", "SET_STRIKE_DISPERSION", "PRIORITIZE_AIR_TASK", "SET_AIR_CYCLE",
	"RECALL_AIR", "RETASK_AIR", "RETARGET_AIR",
}

func newAPIDocTestClient(t *testing.T, markdown string) *Client {
	t.Helper()
	mux := newDocMux()
	mux.HandleFunc("GET /api/v1/gq-api-docs", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"document": "gq-api", "markdown": markdown})
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	client, err := NewClient(Config{StateDir: t.TempDir(), ServerURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)
	return client
}

func TestAPIDocCatalogAndCommand(t *testing.T) {
	client := newAPIDocTestClient(t, testAPIDoc)

	catalog, err := client.apiDoc(context.Background(), apiDocParams{})
	if err != nil {
		t.Fatal(err)
	}
	result := catalog.(map[string]any)
	if _, ok := result["markdown"]; ok {
		t.Fatal("默认不应返回文档全文")
	}
	operations := result["operations"].([]apiIndexRow)
	if len(operations) != 3 || operations[0].Type != "SET_MOVE" || operations[0].Required != "`unit_id, coord`" {
		t.Fatalf("操作索引解析不对：%#v", operations)
	}
	if operations[1].Intent != "撤销移动规划" || operations[2].Intent != "撤销无线电" {
		t.Fatalf("同一条命令的多行应都保留：%#v", operations)
	}
	sections := result["sections"].([]rulebookSection)
	ids := []string{}
	for _, section := range sections {
		ids = append(ids, section.ID)
	}
	if strings.Join(ids, ",") != "3,3.1,3.2,3.3,3.4,4" {
		t.Fatalf("目录应包含到三级标题：%v", ids)
	}

	// 按命令查：大小写不敏感，带反引号也行；索引行 + 详解行 + 正文段落都要有。
	detail, err := client.apiDoc(context.Background(), apiDocParams{Command: "`set_move`"})
	if err != nil {
		t.Fatal(err)
	}
	command := detail.(map[string]any)
	if len(command["operations"].([]apiIndexRow)) != 1 || len(command["details"].([]apiDetailRow)) != 1 {
		t.Fatalf("SET_MOVE 应各有一条索引行与详解行：%#v", command)
	}
	notes := command["notes"].([]string)
	if len(notes) != 1 || !strings.Contains(notes[0], "只登记规划") {
		t.Fatalf("正文段落应排除表格与代码块：%#v", notes)
	}

	if _, err := client.apiDoc(context.Background(), apiDocParams{Command: "LAUNCH_RECON"}); err == nil {
		t.Fatal("文档里没有的命令应报错")
	} else if toolErr, ok := err.(*ToolError); !ok || toolErr.Kind != "not_found" || !strings.Contains(toolErr.Message, "CLEAR_MOVE") {
		t.Fatalf("报错应列出可用命令：%v", err)
	}

	// 按节取全文。
	section, err := client.apiDoc(context.Background(), apiDocParams{Section: "3.2"})
	if err != nil {
		t.Fatal(err)
	}
	if markdown := section.(map[string]any)["markdown"].(string); !strings.Contains(markdown, "`unit_id`") || strings.Contains(markdown, "### 3.3") {
		t.Fatalf("3.2 节内容不对：%s", markdown)
	}
	if _, err := client.apiDoc(context.Background(), apiDocParams{Section: "9.9"}); err == nil {
		t.Fatal("不存在的节应报错")
	}
}

// 真实文档必须覆盖引擎的全部命令：索引表里能查到，详解表里有必填/可选字段。
// 引擎新增命令而忘了写文档时，这个测试会先红。
func TestRealAPIDocCoversEveryCommand(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "content", "docs", "gq-api.md"))
	if err != nil {
		t.Fatal(err)
	}
	sections, lines := splitRulebook(string(data))
	index := parseOperationIndex(sections, lines)
	details := parseCommandDetails(sections, lines)
	documented := map[string]bool{}
	for _, row := range index {
		if row.Required == "" || (row.Required == "—" && !noFieldCommands[row.Type]) {
			t.Errorf("3.1 索引里 %s 的必填列不能为空", row.Type)
		}
		documented[row.Type] = true
	}
	detailed := map[string]bool{}
	for _, row := range details {
		if row.Required == "" || row.Summary == "" {
			t.Errorf("%s 的详解行缺少必填或说明：%#v", row.Type, row)
		}
		detailed[row.Type] = true
	}
	for _, command := range engineCommandTypes {
		if !documented[command] {
			t.Errorf("3.1 操作索引缺少命令 %s", command)
		}
		if !detailed[command] {
			t.Errorf("3.4–3.6 详解表缺少命令 %s", command)
		}
	}
	for command := range documented {
		found := false
		for _, known := range engineCommandTypes {
			if known == command {
				found = true
			}
		}
		if !found {
			t.Errorf("文档里有引擎不认识的命令 %s", command)
		}
	}
	if len(knownCommands(index)) != len(engineCommandTypes) {
		t.Errorf("文档收录 %d 条命令，引擎有 %d 条", len(knownCommands(index)), len(engineCommandTypes))
	}
	// 字段速查必须覆盖命令结构体 Order 的全部 json key 和命令类型。
	orderKeys := orderJSONKeys(t)
	fieldSection := findSection(sections, "3.2")
	if fieldSection == nil {
		t.Fatal("文档缺少 3.2 字段速查")
	}
	documentedKeys := strings.Join(lines[fieldSection.start:fieldSection.end], "\n")
	for _, key := range append(orderKeys, "type") {
		if !strings.Contains(documentedKeys, "| `"+key+"` |") {
			t.Errorf("3.2 字段速查缺少 key %s", key)
		}
	}
}

func TestRealAPIDocExcludesTransportAndExplainsNormalizedView(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "content", "docs", "gq-api.md"))
	if err != nil {
		t.Fatal(err)
	}
	client := newAPIDocTestClient(t, string(data))
	result, err := client.apiDoc(context.Background(), apiDocParams{Section: "5"})
	if err != nil {
		t.Fatal(err)
	}
	markdown := result.(map[string]any)["markdown"].(string)
	for _, expected := range []string{
		"mine.fleet", "enemy.fleet", "event.aircombat", "event.airstrike",
		"before", "destroyed", "damaged", "disengaged", "remaining", "changed_paths",
	} {
		if !strings.Contains(markdown, expected) {
			t.Errorf("第 5 节缺少 %q", expected)
		}
	}
	if _, err := client.apiDoc(context.Background(), apiDocParams{Section: "5.3"}); err == nil {
		t.Fatal("gq_api 不应提供原始 WebSocket 战报协议章节")
	}
	all, err := client.apiDoc(context.Background(), apiDocParams{Section: "all"})
	if err != nil {
		t.Fatal(err)
	}
	text := all.(map[string]any)["markdown"].(string)
	for _, forbidden := range []string{"WebSocket", "WS RPC", "rpc_request", "state.patch", "Cookie", "/api/v1/rooms", "`command_id`", "`base_turn`"} {
		if strings.Contains(text, forbidden) {
			t.Errorf("gq_api 不应包含传输细节 %q：%s", forbidden, text)
		}
	}
}

// orderJSONKeys 从引擎的 Order 结构体里读出全部 json 字段名，文档不必手抄一份。
func orderJSONKeys(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "game", "types.go"))
	if err != nil {
		t.Fatal(err)
	}
	source := string(data)
	start := strings.Index(source, "type Order struct {")
	if start < 0 {
		t.Fatal("types.go 里找不到 Order 结构体")
	}
	block := source[start:]
	end := strings.Index(block, "\n}")
	if end < 0 {
		t.Fatal("Order 结构体没有结束")
	}
	block = block[:end]
	keys := []string{}
	for _, match := range regexp.MustCompile(`json:"([a-z_]+)"`).FindAllStringSubmatch(block, -1) {
		keys = append(keys, match[1])
	}
	if len(keys) == 0 {
		t.Fatal("没有从 Order 结构体解析出任何 json key")
	}
	return keys
}
