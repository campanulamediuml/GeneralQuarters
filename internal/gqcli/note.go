package gqcli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const maxNoteBytes = 64 << 10

type noteRecord struct {
	noteWriteParams
	RoomID    string `json:"room_id"`
	Turn      int    `json:"turn"`
	Phase     string `json:"phase"`
	Revision  uint64 `json:"revision"`
	UpdatedAt string `json:"updated_at"`
}

func (c *Client) noteRead() (any, error) {
	roomID, _, _ := c.noteContext()
	if roomID == "" {
		return nil, &ToolError{Message: "尚未加入房间，无法确定要读取的作战笔记", Kind: "state"}
	}
	c.noteMu.Lock()
	defer c.noteMu.Unlock()
	note, exists, err := c.loadNote(roomID)
	if err != nil {
		return nil, err
	}
	if !exists {
		note.RoomID = roomID
	}
	return noteReadResult(note, exists), nil
}

func (c *Client) noteWrite(params noteWriteParams) (any, error) {
	if strings.TrimSpace(params.Goal) == "" || strings.TrimSpace(params.Plan) == "" {
		return nil, &ToolError{Message: "goal 和 plan 必填；assignments、commitments、rules、intel、contingencies、lessons 用于记录具体安排和关注事项", Kind: "validation"}
	}
	normalizeNoteLists(&params)
	roomID, turn, phase := c.noteContext()
	if roomID == "" {
		return nil, &ToolError{Message: "尚未加入房间，无法确定要保存的作战笔记", Kind: "state"}
	}
	c.noteMu.Lock()
	defer c.noteMu.Unlock()
	previous, _, err := c.loadNote(roomID)
	if err != nil {
		return nil, err
	}
	note := noteRecord{
		noteWriteParams: params, RoomID: roomID, Turn: turn, Phase: phase,
		Revision: previous.Revision + 1, UpdatedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}
	data, err := json.Marshal(note)
	if err != nil {
		return nil, err
	}
	if len(data) > maxNoteBytes {
		return nil, &ToolError{Message: "作战笔记最长 65536 字节，请保留当前有效的意图、计划和关注事项", Kind: "validation"}
	}
	path := c.notePath(roomID)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("创建作战笔记目录：%w", err)
	}
	if err := atomicWrite(path, data); err != nil {
		return nil, fmt.Errorf("保存作战笔记：%w", err)
	}
	return map[string]any{
		"saved": true, "room_id": roomID, "turn": turn, "phase": phase,
		"revision": note.Revision, "updated_at": note.UpdatedAt, "bytes": len(data),
		"message": "作战笔记已保存；下次可用 gq_note_read 读取",
	}, nil
}

func noteReadResult(note noteRecord, exists bool) map[string]any {
	normalizeNoteLists(&note.noteWriteParams)
	result := map[string]any{
		"room_id": note.RoomID, "exists": exists,
		"goal": note.Goal, "plan": note.Plan,
		"assignments": note.Assignments, "commitments": note.Commitments,
		"rules": note.Rules, "intel": note.Intel,
		"contingencies": note.Contingencies, "lessons": note.Lessons,
	}
	if !exists {
		result["reminder"] = "本房间还没有作战笔记，请用 gq_note_write 记录 goal、plan、assignments、commitments、rules、intel、contingencies 和 lessons"
		return result
	}
	result["turn"] = note.Turn
	result["phase"] = note.Phase
	result["revision"] = note.Revision
	result["updated_at"] = note.UpdatedAt
	return result
}

func normalizeNoteLists(note *noteWriteParams) {
	if note.Assignments == nil {
		note.Assignments = []map[string]any{}
	}
	if note.Commitments == nil {
		note.Commitments = []map[string]any{}
	}
	if note.Rules == nil {
		note.Rules = []map[string]any{}
	}
	if note.Intel == nil {
		note.Intel = []map[string]any{}
	}
	if note.Contingencies == nil {
		note.Contingencies = []map[string]any{}
	}
	if note.Lessons == nil {
		note.Lessons = []map[string]any{}
	}
}

func (c *Client) noteContext() (string, int, string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.noteContextLocked()
}

func (c *Client) noteContextLocked() (string, int, string) {
	roomID := ""
	if c.session != nil {
		roomID = c.session.RoomID
	}
	if roomID == "" {
		_ = json.Unmarshal(c.snapshot["room_id"], &roomID)
	}
	turn := 0
	phase := ""
	_ = json.Unmarshal(c.snapshot["turn"], &turn)
	_ = json.Unmarshal(c.snapshot["phase"], &phase)
	return roomID, turn, phase
}

func (c *Client) currentNoteReminder() map[string]any {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.noteReminderLocked()
}

func (c *Client) noteReminderLocked() map[string]any {
	roomID, turn, _ := c.noteContextLocked()
	if roomID == "" {
		return nil
	}
	c.noteMu.Lock()
	defer c.noteMu.Unlock()
	note, exists, err := c.loadNote(roomID)
	if err != nil {
		return map[string]any{
			"room_id": roomID, "exists": true, "needs_update": true, "reason": "read_error",
			"reminder": "作战笔记读取失败，请用 gq_note_read 检查；修复前不要覆盖原笔记",
		}
	}
	result := map[string]any{
		"room_id": roomID, "exists": exists, "current_turn": turn,
		"needs_update": !exists || note.Turn < turn,
	}
	if exists {
		result["saved_turn"] = note.Turn
		result["saved_phase"] = note.Phase
		result["revision"] = note.Revision
		result["updated_at"] = note.UpdatedAt
	}
	switch {
	case !exists:
		result["reason"] = "missing"
		result["reminder"] = "本房间还没有作战笔记：先用 gq_note_write 记录作战意图、计划和当前关注事项；每回合决策后更新"
	case note.Turn < turn:
		result["reason"] = "stale_turn"
		result["reminder"] = fmt.Sprintf("作战笔记保存于第 %d 回合：先用 gq_note_read 恢复思路，本回合决策后用 gq_note_write 更新意图、后续计划和关注事项", note.Turn)
	default:
		result["reason"] = "current"
		result["reminder"] = "本回合作战笔记已更新；可用 gq_note_read 查看，战况或计划变化时用 gq_note_write 修订"
	}
	return result
}

func (c *Client) loadNote(roomID string) (noteRecord, bool, error) {
	data, err := os.ReadFile(c.notePath(roomID))
	if errors.Is(err, fs.ErrNotExist) {
		return noteRecord{}, false, nil
	}
	if err != nil {
		return noteRecord{}, false, fmt.Errorf("读取作战笔记：%w", err)
	}
	var note noteRecord
	if err := json.Unmarshal(data, &note); err != nil {
		return noteRecord{}, true, fmt.Errorf("解析作战笔记：%w", err)
	}
	if note.RoomID != roomID {
		return noteRecord{}, true, fmt.Errorf("作战笔记房间标识不匹配")
	}
	return note, true, nil
}

func (c *Client) notePath(roomID string) string {
	return filepath.Join(c.cfg.StateDir, "notes", hashText(roomID)[:32]+".json")
}
