package gqcli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

func (c *Client) call(ctx context.Context, request Request) (any, error) {
	switch request.Method {
	case "gq_create":
		var params createParams
		if err := decodeParams(request.Params, &params); err != nil {
			return nil, err
		}
		return c.create(ctx, params)
	case "gq_join":
		var params joinParams
		if err := decodeParams(request.Params, &params); err != nil {
			return nil, err
		}
		return c.join(ctx, params)
	case "gq_state":
		var params stateParams
		if err := decodeParams(request.Params, &params); err != nil {
			return nil, err
		}
		return c.state(ctx, params)
	case "gq_command":
		var params commandParams
		if err := decodeParams(request.Params, &params); err != nil {
			return nil, err
		}
		return c.command(ctx, request.ID, request.Params, params)
	case "gq_ready":
		var params readyParams
		if err := decodeParams(request.Params, &params); err != nil {
			return nil, err
		}
		return c.ready(ctx, params)
	case "gq_preview_strike":
		var params previewStrikeParams
		if err := decodeParams(request.Params, &params); err != nil {
			return nil, err
		}
		return c.previewStrike(ctx, params)
	case "gq_wait":
		var params waitParams
		if err := decodeParams(request.Params, &params); err != nil {
			return nil, err
		}
		return c.wait(ctx, params)
	case "gq_note_read", "gq.note.read":
		return c.noteRead()
	case "gq_note_write", "gq.note.write":
		var params noteWriteParams
		if err := decodeParams(request.Params, &params); err != nil {
			return nil, err
		}
		return c.noteWrite(params)
	case "gq_rulebook":
		var params rulebookParams
		if err := decodeParams(request.Params, &params); err != nil {
			return nil, err
		}
		return c.rulebook(ctx, params)
	case "gq_api":
		var params apiDocParams
		if err := decodeParams(request.Params, &params); err != nil {
			return nil, err
		}
		return c.apiDoc(ctx, params)
	case "gq_scenario":
		var params scenarioDocParams
		if err := decodeParams(request.Params, &params); err != nil {
			return nil, err
		}
		return c.scenarioDoc(ctx, params)
	case "gq_airplanes", "gq.airplanes":
		var params airplanesParams
		if err := decodeParams(request.Params, &params); err != nil {
			return nil, err
		}
		return c.airplanes(ctx, params)
	case "gq_bot_snapshot":
		return c.botSnapshot()
	default:
		return nil, &ToolError{Message: "未知工具：" + request.Method, Kind: "protocol"}
	}
}

func (c *Client) create(ctx context.Context, params createParams) (any, error) {
	var result struct {
		RoomID    string `json:"room_id"`
		JoinToken string `json:"join_token"`
	}
	_, err := c.postJSON(ctx, "/api/v1/rooms", params, &result)
	if err != nil {
		return nil, err
	}
	return map[string]any{"room_id": result.RoomID, "join_token": result.JoinToken}, nil
}

func (c *Client) join(ctx context.Context, params joinParams) (any, error) {
	params.Token = strings.TrimSpace(params.Token)
	params.Faction = strings.ToUpper(strings.TrimSpace(params.Faction))
	if params.Token == "" || (params.Faction != "A" && params.Faction != "B") {
		return nil, &ToolError{Message: "token 必填，faction 必须是 A 或 B", Kind: "validation"}
	}
	c.mu.Lock()
	existing := c.session
	c.mu.Unlock()
	if existing != nil {
		return nil, &ToolError{Message: "此 CLI 已加入房间；如需恢复，请使用原状态目录启动，不要重复 join", Kind: "state"}
	}
	var result struct {
		RoomID   string `json:"room_id"`
		PlayerID string `json:"player_id"`
		Faction  string `json:"faction"`
	}
	cookies, err := c.postJSON(ctx, "/api/v1/rooms/join", params, &result)
	if err != nil {
		return nil, err
	}
	cookie := ""
	for _, item := range cookies {
		if item.Name == "gq_session" {
			cookie = item.Value
			break
		}
	}
	if cookie == "" {
		return nil, fmt.Errorf("加入响应没有 gq_session Cookie")
	}
	session := &Session{
		ServerURL: c.cfg.ServerURL, RoomID: result.RoomID,
		PlayerID: result.PlayerID, Faction: result.Faction, Cookie: cookie,
	}
	c.mu.Lock()
	c.session = session
	c.saveSessionLocked()
	c.mu.Unlock()
	response := map[string]any{
		"joined": true, "room_id": result.RoomID,
		"player_id": result.PlayerID, "faction": result.Faction,
	}
	if err := c.connect(ctx); err != nil {
		response["connected"] = false
		response["synced"] = false
		response["sync_error"] = err.Error()
		response["message"] = "已加入并保存会话，CLI 将在后台继续重连；不要重复 join"
		return response, nil
	}
	c.markDelivered()
	response["connected"] = true
	response["synced"] = true
	return response, nil
}

func (c *Client) command(ctx context.Context, key string, rawParams json.RawMessage, params commandParams) (any, error) {
	if params.Type == "" {
		return nil, &ToolError{Message: "命令 type 不能为空", Kind: "validation"}
	}
	c.commandMu.Lock()
	defer c.commandMu.Unlock()
	if err := c.connect(ctx); err != nil {
		return nil, err
	}
	fingerprint := hashText(string(rawParams))
	c.mu.Lock()
	session := c.session
	turn := 0
	if raw := c.snapshot["turn"]; len(raw) > 0 {
		_ = json.Unmarshal(raw, &turn)
	}
	c.mu.Unlock()
	if session == nil {
		return nil, &ToolError{Message: "尚未加入房间", Kind: "state"}
	}
	record := c.commands[key]
	if record != nil && record.Fingerprint != fingerprint {
		return nil, &ToolError{Message: "同一个 stdio 请求 ID 不能用于不同命令", Kind: "protocol"}
	}
	if record != nil && record.Done {
		if record.Error != nil {
			return nil, record.Error
		}
		return decodeResult(record.Response)
	}
	if record == nil {
		params.Type = strings.ToUpper(params.Type)
		commandID := hashText(session.PlayerID + "\x00" + key)[:32]
		body, err := json.Marshal(commandRequest{CommandID: "gq-" + commandID, BaseTurn: turn, commandParams: params})
		if err != nil {
			return nil, err
		}
		record = &commandRecord{Key: key, Fingerprint: fingerprint, Request: body}
		c.commands[key] = record
		c.saveCommand(record)
	}
	c.mu.Lock()
	conn := c.conn
	roomID := c.session.RoomID
	c.mu.Unlock()
	if conn == nil {
		return nil, &ToolError{Message: "WebSocket 尚未连接", Kind: "connection"}
	}
	body, err := conn.rpc(ctx, http.MethodPost, "/api/v1/rooms/"+roomID+"/commands", record.Request)
	if err != nil {
		if domain, ok := err.(*ToolError); ok && domain.Kind == "domain" && domain.Status != http.StatusServiceUnavailable {
			record.Error = domain
			record.Done = true
			c.saveCommand(record)
		}
		return nil, err
	}
	record.Response = append(json.RawMessage(nil), body...)
	record.Done = true
	c.saveCommand(record)
	result, err := decodeResult(body)
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (c *Client) ready(ctx context.Context, params readyParams) (any, error) {
	if err := c.connect(ctx); err != nil {
		return nil, err
	}
	ready := true
	if params.Ready != nil {
		ready = *params.Ready
	}
	c.mu.Lock()
	conn := c.conn
	roomID := c.session.RoomID
	turn := 0
	_ = json.Unmarshal(c.snapshot["turn"], &turn)
	c.mu.Unlock()
	if conn == nil {
		return nil, &ToolError{Message: "WebSocket 尚未连接", Kind: "connection"}
	}
	body, err := json.Marshal(readyRequest{BaseTurn: turn, Ready: ready})
	if err != nil {
		return nil, err
	}
	response, err := conn.rpc(ctx, http.MethodPost, "/api/v1/rooms/"+roomID+"/ready", body)
	if err != nil {
		return nil, err
	}
	result, err := decodeResult(response)
	if err != nil {
		return nil, err
	}
	if object, ok := result.(map[string]any); ok {
		attention := c.currentAttention()
		object["attention"] = attention
		if len(attention) > 0 {
			object["attention_note"] = "已 ready，本回合命令锁定。这些是 ready 前一直没处理的事项，下个回合请优先处理；它们只是本地摘要推导的提醒，不代表服务端判定"
		}
		if note := c.currentNoteReminder(); note["needs_update"] == true || note["needs_review"] == true {
			object["note"] = note
		}
	}
	return result, nil
}

// previewStrike 是只读的：服务端按"如果现在去打这个目标"算一份时间表，不改任何状态，
// 所以模型不打算出击时什么都不用撤。返回里附一条可直接提交给 gq_command 的确认命令。
func (c *Client) previewStrike(ctx context.Context, params previewStrikeParams) (any, error) {
	params.Coord = strings.TrimSpace(params.Coord)
	params.TaskID = strings.TrimSpace(params.TaskID)
	if params.Coord == "" || (params.TaskID == "" && len(params.AircraftIDs) == 0) {
		return nil, &ToolError{Message: "coord 必填，且 task_id 与 aircraft_ids 至少提供一个", Kind: "validation"}
	}
	if err := c.connect(ctx); err != nil {
		return nil, err
	}
	c.mu.Lock()
	session, conn := c.session, c.conn
	c.mu.Unlock()
	if session == nil {
		return nil, &ToolError{Message: "尚未加入房间", Kind: "state"}
	}
	if conn == nil {
		return nil, &ToolError{Message: "WebSocket 尚未连接", Kind: "connection"}
	}
	body, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	response, err := conn.rpc(ctx, http.MethodPost, "/api/v1/rooms/"+session.RoomID+"/strike_preview", body)
	if err != nil {
		return nil, err
	}
	result, err := decodeResult(response)
	if err != nil {
		return nil, err
	}
	preview, ok := result.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("预估回执不是 JSON 对象")
	}
	coord, _ := preview["coord"].(string)
	targetFleetID, _ := preview["target_fleet_id"].(string)
	// 还没编队的算子确认时是新建带目标的打击编队；已有编队只是设目标，空中的要走无线电。
	confirm := map[string]any{"type": "LAUNCH_STRIKE", "aircraft_ids": params.AircraftIDs, "coord": coord}
	if params.TaskID != "" {
		confirm = map[string]any{"type": "SET_STRIKE_TARGET", "aircraft_id": params.TaskID, "task_id": params.TaskID, "coord": coord}
		if c.taskAirborne(params.TaskID) {
			confirm["type"] = "RETARGET_AIR"
			delete(confirm, "aircraft_id")
		}
	}
	if targetFleetID != "" {
		confirm["target_fleet_id"] = targetFleetID
	}
	preview["read_only"] = true
	preview["confirm_command"] = confirm
	preview["note"] = "这只是预估，没有改变任何安排。决定出击时把 confirm_command 原样提交给 gq_command；放弃则不需要做任何事。"
	return preview, nil
}

// taskAirborne 按本地快照判断这支编队是否已经有算子在空中。
func (c *Client) taskAirborne(taskID string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	type airborneTask struct {
		ID            string `json:"id"`
		AirborneCount int    `json:"airborne_count"`
	}
	if raw := c.snapshot["aviation"]; len(raw) > 0 {
		var view struct {
			Tasks []airborneTask `json:"tasks"`
		}
		if json.Unmarshal(raw, &view) == nil {
			for _, task := range view.Tasks {
				if task.ID == taskID {
					return task.AirborneCount > 0
				}
			}
		}
	}
	if raw := c.snapshot["ground_tasks"]; len(raw) > 0 {
		var tasks []airborneTask
		if json.Unmarshal(raw, &tasks) == nil {
			for _, task := range tasks {
				if task.ID == taskID {
					return task.AirborneCount > 0
				}
			}
		}
	}
	return false
}

func decodeResult(data json.RawMessage) (any, error) {
	var result any
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, fmt.Errorf("解析命令回执：%w", err)
	}
	return result, nil
}

func hashText(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}
