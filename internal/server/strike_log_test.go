package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"generalquarters/internal/game"
)

func TestStrikeRollLogSavedOutsideBattleReports(t *testing.T) {
	logDir := t.TempDir()
	client, _, database, cleanup := setupTestServer(t, func(app *Server) {
		app.logDir = logDir
		app.resolveOrders = func(*game.State, []game.Order) []game.EngineEvent {
			return []game.EngineEvent{
				{Type: "strike_roll_log", StrikeRoll: &game.StrikeRollLog{
					AttackerID: "tbf-1", AttackerModel: "TBF", TargetID: "bb-1", TargetName: "大和",
					Loadout: game.LoadoutTorpedoTank, AttackValue: 1, Chance: 20, Dice: 1, Hits: 1,
					Attempts: []game.StrikeRollAttempt{{Attack: 1, Rolls: []float64{12.5}, Hit: true}},
				}},
				{Type: "turn_resolved", Text: "普通战报", Audience: "all"},
			}
		}
	})
	defer cleanup()
	created := createTestPlayerRoom(t, client, "_fixture", "A", true)
	settleDeployment(t, created.RoomID, client)
	if status := client.call(t, "POST", "/api/v1/rooms/"+created.RoomID+"/ready", map[string]any{"ready": true}, nil); status != 200 {
		t.Fatalf("回合结算状态码%d", status)
	}

	path := filepath.Join(logDir, game.NormalizeToken(created.JoinToken), "strike-rolls.jsonl")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取逐骰日志失败：%v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 1 {
		t.Fatalf("日志应有1行，实际%d：%s", len(lines), data)
	}
	var record strikeRollFileRecord
	if err := json.Unmarshal([]byte(lines[0]), &record); err != nil {
		t.Fatal(err)
	}
	if record.RoomToken != created.JoinToken || record.Turn != 1 || record.AttackerID != "tbf-1" || len(record.Attempts) != 1 || record.Attempts[0].Rolls[0] != 12.5 {
		t.Fatalf("日志关联信息或骰值错误：%+v", record)
	}

	var diagnosticEvents int
	if err := database.DB.QueryRow("SELECT COUNT(*) FROM events WHERE room_id=? AND type='strike_roll_log'", created.RoomID).Scan(&diagnosticEvents); err != nil {
		t.Fatal(err)
	}
	if diagnosticEvents != 0 {
		t.Fatalf("逐骰日志不应进入战报数据库，实际%d条", diagnosticEvents)
	}
}
