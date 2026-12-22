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
	RoomID             string   `json:"room_id"`
	Turn               int      `json:"turn"`
	Phase              string   `json:"phase"`
	Revision           uint64   `json:"revision"`
	UpdatedAt          string   `json:"updated_at"`
	ContinuityWarnings []string `json:"continuity_warnings,omitempty"`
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
		return nil, &ToolError{Message: "goal 和 plan 必填；campaign、operations、assumptions 用于保持跨回合战役计划连续", Kind: "validation"}
	}
	normalizeNoteLists(&params)
	if err := validateNotePlan(&params); err != nil {
		return nil, err
	}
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
	warnings := continuityWarnings(previous.noteWriteParams, params, previous.Revision > 0)
	note := noteRecord{
		noteWriteParams: params, RoomID: roomID, Turn: turn, Phase: phase,
		Revision: previous.Revision + 1, UpdatedAt: time.Now().UTC().Format(time.RFC3339Nano),
		ContinuityWarnings: warnings,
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
	result := map[string]any{
		"saved": true, "room_id": roomID, "turn": turn, "phase": phase,
		"revision": note.Revision, "updated_at": note.UpdatedAt, "bytes": len(data),
		"decision_mode": note.DecisionMode, "plan_digest": planDigest(note, turn),
		"message": "作战笔记已保存；后续回合默认延续此计划，只有到达复核点或出现明确触发事件时才调整",
	}
	if len(warnings) > 0 {
		result["continuity_warnings"] = warnings
	}
	return result, nil
}

func noteReadResult(note noteRecord, exists bool) map[string]any {
	normalizeNoteLists(&note.noteWriteParams)
	result := map[string]any{
		"room_id": note.RoomID, "exists": exists,
		"goal": note.Goal, "plan": note.Plan,
		"decision_mode": note.DecisionMode, "campaign": note.Campaign,
		"operations": note.Operations, "assumptions": note.Assumptions,
		"next_review_turn": note.NextReviewTurn, "next_handoff": note.NextHandoff,
		"replan_reason": note.ReplanReason,
		"assignments":   note.Assignments, "commitments": note.Commitments,
		"rules": note.Rules, "intel": note.Intel,
		"contingencies": note.Contingencies, "lessons": note.Lessons,
		"continuity_warnings": note.ContinuityWarnings,
	}
	if !exists {
		result["reminder"] = "本房间还没有作战笔记，请用 gq_note_write 记录 campaign、operations、assumptions、next_review_turn 和 next_handoff，并保留原有 goal、plan 与任务信息"
		return result
	}
	result["turn"] = note.Turn
	result["phase"] = note.Phase
	result["revision"] = note.Revision
	result["updated_at"] = note.UpdatedAt
	return result
}

func normalizeNoteLists(note *noteWriteParams) {
	if note.DecisionMode == "" {
		note.DecisionMode = "execute"
	}
	if note.Campaign == nil {
		note.Campaign = map[string]any{}
	}
	if note.Operations == nil {
		note.Operations = []map[string]any{}
	}
	if note.Assumptions == nil {
		note.Assumptions = []map[string]any{}
	}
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

func validateNotePlan(note *noteWriteParams) error {
	note.DecisionMode = strings.ToLower(strings.TrimSpace(note.DecisionMode))
	switch note.DecisionMode {
	case "execute", "review", "replan":
	default:
		return &ToolError{Message: "decision_mode 必须是 execute、review 或 replan", Kind: "validation"}
	}
	if note.DecisionMode == "replan" && strings.TrimSpace(note.ReplanReason) == "" {
		return &ToolError{Message: "decision_mode=replan 时必须填写 replan_reason，说明触发事件、失效假设和被替换的计划", Kind: "validation"}
	}
	operationIDs := map[string]bool{}
	for _, operation := range note.Operations {
		id := noteMapString(operation, "id")
		if id == "" {
			return &ToolError{Message: "每个 operation 都必须有稳定 id，便于跨回合延续和局部调整", Kind: "validation"}
		}
		if operationIDs[id] {
			return &ToolError{Message: "operation id 重复：" + id, Kind: "validation"}
		}
		operationIDs[id] = true
		status := strings.ToLower(noteMapString(operation, "status"))
		if status == "" {
			status = "active"
			operation["status"] = status
		}
		switch status {
		case "planned", "active", "blocked", "completed", "aborted", "superseded":
		default:
			return &ToolError{Message: "operation " + id + " 的 status 无效；可用 planned、active、blocked、completed、aborted、superseded", Kind: "validation"}
		}
	}
	assumptionIDs := map[string]bool{}
	for _, assumption := range note.Assumptions {
		id := noteMapString(assumption, "id")
		if id == "" {
			return &ToolError{Message: "每个 assumption 都必须有稳定 id，便于把失效假设关联到受影响 operation", Kind: "validation"}
		}
		if assumptionIDs[id] {
			return &ToolError{Message: "assumption id 重复：" + id, Kind: "validation"}
		}
		assumptionIDs[id] = true
		if noteMapString(assumption, "status") == "" {
			assumption["status"] = "active"
		}
	}
	return nil
}

func continuityWarnings(previous, next noteWriteParams, hasPrevious bool) []string {
	warnings := []string{}
	if hasPrevious {
		nextIDs := map[string]bool{}
		for _, operation := range next.Operations {
			nextIDs[noteMapString(operation, "id")] = true
		}
		for _, operation := range previous.Operations {
			id := noteMapString(operation, "id")
			if operationOpen(operation) && id != "" && !nextIDs[id] {
				warnings = append(warnings, "未结束的 operation "+id+" 在新笔记中消失；若已调整计划，应保留该 id 并标记 aborted 或 superseded")
			}
		}
	}
	owners := map[string]string{}
	for _, operation := range next.Operations {
		if !operationOpen(operation) {
			continue
		}
		id := noteMapString(operation, "id")
		for _, asset := range noteStringList(operation["assets"]) {
			if owner := owners[asset]; owner != "" && owner != id {
				warnings = append(warnings, "资产 "+asset+" 同时分配给 "+owner+" 与 "+id+"；确认是否有意共享，避免重复占用")
			} else {
				owners[asset] = id
			}
		}
	}
	return warnings
}

func planDigest(note noteRecord, turn int) map[string]any {
	normalizeNoteLists(&note.noteWriteParams)
	active, planned, blocked := 0, 0, 0
	pendingReviews := []string{}
	overdueDeadlines := []string{}
	if note.NextReviewTurn > 0 && turn >= note.NextReviewTurn {
		pendingReviews = append(pendingReviews, "campaign")
	}
	for _, operation := range note.Operations {
		id := noteMapString(operation, "id")
		switch strings.ToLower(noteMapString(operation, "status")) {
		case "active":
			active++
		case "planned":
			planned++
		case "blocked":
			blocked++
		}
		if !operationOpen(operation) {
			continue
		}
		reviewTurn := noteMapInt(operation, "next_review_turn")
		if checkpoint, ok := operation["next_checkpoint"].(map[string]any); ok && reviewTurn == 0 {
			reviewTurn = noteMapInt(checkpoint, "turn")
		}
		if reviewTurn > 0 && turn >= reviewTurn {
			pendingReviews = append(pendingReviews, id)
		}
		if deadline := noteMapInt(operation, "deadline_turn"); deadline > 0 && turn > deadline {
			overdueDeadlines = append(overdueDeadlines, id)
		}
	}
	invalidated := []string{}
	for _, assumption := range note.Assumptions {
		id := noteMapString(assumption, "id")
		status := strings.ToLower(noteMapString(assumption, "status"))
		if status == "invalidated" {
			invalidated = append(invalidated, id)
			continue
		}
		if status == "active" {
			if verifyBy := noteMapInt(assumption, "verify_by_turn"); verifyBy > 0 && turn >= verifyBy {
				pendingReviews = append(pendingReviews, "assumption:"+id)
			}
		}
	}
	campaignRevision := note.Campaign["campaign_revision"]
	if campaignRevision == nil {
		campaignRevision = 0
	}
	return map[string]any{
		"campaign_revision": campaignRevision,
		"current_phase":     note.Campaign["current_phase"],
		"risk_posture":      note.Campaign["risk_posture"],
		"critical_path":     note.Campaign["critical_path"],
		"decision_mode":     note.DecisionMode,
		"next_review_turn":  note.NextReviewTurn,
		"next_handoff":      note.NextHandoff,
		"active_operations": active, "planned_operations": planned, "blocked_operations": blocked,
		"pending_reviews": pendingReviews, "overdue_deadlines": overdueDeadlines,
		"invalidated_assumptions": invalidated,
		"needs_review":            len(pendingReviews)+len(overdueDeadlines)+len(invalidated) > 0,
		"continuity_warnings":     note.ContinuityWarnings,
	}
}

func operationOpen(operation map[string]any) bool {
	switch strings.ToLower(noteMapString(operation, "status")) {
	case "", "planned", "active", "blocked":
		return true
	default:
		return false
	}
}

func noteMapString(values map[string]any, key string) string {
	value, _ := values[key].(string)
	return strings.TrimSpace(value)
}

func noteMapInt(values map[string]any, key string) int {
	switch value := values[key].(type) {
	case int:
		return value
	case int64:
		return int(value)
	case float64:
		return int(value)
	case json.Number:
		parsed, _ := value.Int64()
		return int(parsed)
	default:
		return 0
	}
}

func noteStringList(value any) []string {
	switch values := value.(type) {
	case []string:
		return values
	case []any:
		result := make([]string, 0, len(values))
		for _, value := range values {
			if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
				result = append(result, strings.TrimSpace(text))
			}
		}
		return result
	case string:
		if strings.TrimSpace(values) != "" {
			return []string{strings.TrimSpace(values)}
		}
	}
	return nil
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
		"needs_update": !exists || note.Turn < turn, "needs_review": false,
	}
	if exists {
		digest := planDigest(note, turn)
		result["saved_turn"] = note.Turn
		result["saved_phase"] = note.Phase
		result["revision"] = note.Revision
		result["updated_at"] = note.UpdatedAt
		result["plan_digest"] = digest
		result["needs_review"] = digest["needs_review"]
		if digest["needs_review"] == true {
			result["review_reminder"] = "有计划检查点、期限或假设需要复核：先比较预期与实际，再决定 execute、review 或 replan；局部调整不要重写无关战役计划"
		}
	}
	switch {
	case !exists:
		result["reason"] = "missing"
		result["reminder"] = "本房间还没有作战笔记：先用 gq_note_write 记录战役意图、operations、假设、检查点和下一回合接续事项"
	case note.Turn < turn:
		result["reason"] = "stale_turn"
		result["reminder"] = fmt.Sprintf("作战笔记保存于第 %d 回合：先用 gq_note_read 恢复同一计划，本回合默认 execute；保留未受影响的 campaign 与 operations，只更新进度、偏差和 next_handoff", note.Turn)
	default:
		result["reason"] = "current"
		result["reminder"] = "本回合作战笔记已更新；后续默认延续既有计划，到检查点或出现明确触发事件时再 review/replan"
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
