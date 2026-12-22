package gqcli

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

func (c *Client) viewLocked(params stateParams) (any, error) {
	n, err := normalizeSnapshot(c.snapshot)
	if err != nil {
		return nil, err
	}
	if params.View != "" && params.View != "brief" && params.View != "full" {
		return nil, &ToolError{Message: "view 必须是 brief 或 full", Kind: "validation"}
	}
	if params.Offset < 0 || params.Limit < 0 || params.Limit > 500 {
		return nil, &ToolError{Message: "offset 不能为负，limit 必须在 0 到 500 之间", Kind: "validation"}
	}
	section := params.Section
	if section == "" {
		return map[string]any{
			"revision": c.revision, "connected": c.connected, "synced": c.synced,
			"game": c.gameViewLocked(n), "map": n.mapInfo(),
			"mine": n.mineOverview(), "enemy": n.enemyOverview(),
			"event": n.latestCombatEvents(),
		}, nil
	}
	switch section {
	case "game":
		return c.stateEnvelope(section, c.gameViewLocked(n), 0), nil
	case "map":
		return c.stateEnvelope(section, n.mapInfo(), 0), nil
	case "map.hex", "map.hex.weather", "map.hex.wind":
		return c.mapHexResult(n, params)
	case "mine":
		value := n.mineOverview()
		value["unit"] = n.queryEntities("mine.unit", params)
		value["air"] = n.queryEntities("mine.air", params)
		return c.stateEnvelope(section, value, 0), nil
	case "enemy":
		return c.stateEnvelope(section, n.enemyOverview(), 0), nil
	case "event":
		return c.stateEnvelope(section, map[string]any{"aircombat": n.aircombat, "airstrike": n.airstrike}, len(n.aircombat)+len(n.airstrike)), nil
	case "event.log":
		return c.stateEnvelope(section, n.queryEventLog(params), len(n.eventLog)), nil
	case "game.attention":
		return c.stateEnvelope(section, c.attentionLocked(), 0), nil
	case "game.plan":
		note := c.noteReminderLocked()
		return c.stateEnvelope(section, note, 0), nil
	case "mine.mission.contacts":
		if params.ID == "" {
			return nil, &ToolError{Message: section + " 需要任务 id", Kind: "validation"}
		}
		mission := n.mineMission[params.ID]
		if mission == nil {
			return nil, &ToolError{Message: "找不到航空任务：" + params.ID, Kind: "not_found"}
		}
		return c.stateEnvelope(section, mission["contacts"], 0), nil
	case "mine.fleet.members", "mine.fleet.missions", "mine.mission.aircraft":
		if params.ID == "" {
			return nil, &ToolError{Message: section + " 需要所属实体 id", Kind: "validation"}
		}
		related := n.relatedEntities(section, params.ID)
		if related == nil {
			return nil, &ToolError{Message: "找不到所属实体：" + params.ID, Kind: "not_found"}
		}
		return c.stateEnvelope(section, pageEntities(related, params.Offset, params.Limit), len(related)), nil
	}
	if n.collection(section) == nil {
		return nil, &ToolError{Message: "不支持的状态 section：" + section, Kind: "validation"}
	}
	if params.ID != "" {
		entity, err := n.singleEntity(section, params)
		if err != nil {
			return nil, err
		}
		return c.stateEnvelope(section, entity, 1), nil
	}
	entities := n.queryEntities(section, params)
	return c.stateEnvelope(section, entities, len(entities)), nil
}

func (c *Client) stateEnvelope(section string, value any, total int) map[string]any {
	result := map[string]any{
		"revision": c.revision, "synced": c.synced, "section": section, "value": value,
	}
	if total > 0 {
		result["total"] = total
	}
	return result
}

func (c *Client) gameViewLocked(n *normalizedSnapshot) map[string]any {
	result := map[string]any{}
	for _, key := range []string{
		"room_id", "status", "turn", "phase", "solo", "scenario", "you", "players",
		"objectives", "outcome", "orders", "clock", "night", "scores", "score_breakdown",
		"scores_final", "scores_note", "radio_used", "entry", "deploy_zone", "supply_bases",
		"base_supplies", "enemy_base_supplies", "shore_supplies", "enemy_shore_supplies", "losses",
		"submarines", "wreckages", "radio_tasks",
	} {
		if raw, ok := c.snapshot[key]; ok {
			var value any
			if json.Unmarshal(raw, &value) == nil {
				result[key] = value
			}
		}
	}
	var events []Event
	_ = json.Unmarshal(c.snapshot["events"], &events)
	if len(events) > 0 {
		result["latest_event_id"] = events[len(events)-1].ID
	} else {
		result["latest_event_id"] = 0
	}
	result["attention"] = c.attentionLocked()
	if note := c.noteReminderLocked(); note != nil {
		result["note"] = note
		if digest, ok := note["plan_digest"]; ok {
			result["plan_digest"] = digest
		}
	}
	if c.roomDeleted {
		result["room_deleted"] = true
		result["room_deleted_reason"] = c.roomDeletedReason
	}
	var you Player
	_ = json.Unmarshal(c.snapshot["you"], &you)
	if !you.Ready && len(result["attention"].([]attentionItem)) > 0 {
		result["attention_note"] = "尚未 ready：先处理这些事项；等待不会推进回合"
	}
	return result
}

func (n *normalizedSnapshot) mineOverview() map[string]any {
	byKind := map[string]int{}
	byStatus := map[string]int{}
	for _, aircraft := range n.mineAirBrief {
		byKind[stringValue(aircraft["kind"])]++
		byStatus[stringValue(aircraft["status"])]++
	}
	return map[string]any{
		"fleet": n.mineFleetBrief, "mission": n.mineMissionBrief, "base": n.mineBaseBrief,
		"deck_cycle": n.deckCycle,
		"counts": map[string]any{
			"units": len(n.mineUnit), "aircraft": len(n.mineAir),
			"aircraft_by_kind": byKind, "aircraft_by_status": byStatus,
		},
	}
}

func (n *normalizedSnapshot) enemyOverview() map[string]any {
	return map[string]any{"fleet": n.enemyFleetBrief, "air": n.enemyAir, "base": n.enemyBaseBrief}
}

func (c *Client) mapHexResult(n *normalizedSnapshot, params stateParams) (any, error) {
	ids := append([]string(nil), params.IDs...)
	if params.ID != "" {
		ids = append(ids, params.ID)
	}
	if len(ids) == 0 {
		return nil, &ToolError{Message: params.Section + " 需要 id 或 ids 指定 hex 坐标", Kind: "validation"}
	}
	result := entityMap{}
	for _, coord := range ids {
		hex, err := n.mapHex(coord)
		if err != nil {
			return nil, err
		}
		switch params.Section {
		case "map.hex.weather":
			hex = pickEntity(hex, "coord", "weather")
		case "map.hex.wind":
			hex = pickEntity(hex, "coord", "wind")
		}
		result[coord] = hex
	}
	if params.ID != "" && len(params.IDs) == 0 {
		return c.stateEnvelope(params.Section, result[params.ID], 1), nil
	}
	return c.stateEnvelope(params.Section, result, len(result)), nil
}

func (n *normalizedSnapshot) singleEntity(section string, params stateParams) (map[string]any, error) {
	source := n.collection(section)
	id := params.ID
	entity := source[id]
	if entity == nil {
		return nil, &ToolError{Message: fmt.Sprintf("找不到 %s 实体：%s", section, id), Kind: "not_found"}
	}
	entity = cloneEntity(entity)
	for _, expand := range strings.Split(params.Expand, ",") {
		switch strings.TrimSpace(expand) {
		case "members":
			if section == "mine.fleet" {
				entity["members"] = n.relatedEntities("mine.fleet.members", id)
			}
		case "missions":
			if section == "mine.fleet" {
				entity["missions"] = n.relatedEntities("mine.fleet.missions", id)
			}
		case "aircraft":
			if section == "mine.mission" {
				entity["aircraft"] = n.relatedEntities("mine.mission.aircraft", id)
			}
		case "contacts":
			if section == "mine.mission" {
				entity["contacts"] = entity["contacts"]
			}
		}
	}
	return entity, nil
}

func (n *normalizedSnapshot) relatedEntities(section, id string) entityMap {
	result := entityMap{}
	switch section {
	case "mine.fleet.members":
		fleet := n.mineFleet[id]
		if fleet == nil {
			return nil
		}
		for _, unitID := range stringIDs(fleet["member_ids"]) {
			if unit := n.mineUnit[unitID]; unit != nil {
				result[unitID] = unit
			}
		}
	case "mine.fleet.missions":
		fleet := n.mineFleet[id]
		if fleet == nil {
			return nil
		}
		for _, missionID := range stringIDs(fleet["mission_ids"]) {
			if mission := n.mineMission[missionID]; mission != nil {
				result[missionID] = mission
			}
		}
	case "mine.mission.aircraft":
		mission := n.mineMission[id]
		if mission == nil {
			return nil
		}
		for _, aircraftID := range stringIDs(mission["aircraft_ids"]) {
			if aircraft := n.mineAir[aircraftID]; aircraft != nil {
				result[aircraftID] = aircraft
			}
		}
	}
	return result
}

func stringIDs(value any) []string {
	switch ids := value.(type) {
	case []string:
		return ids
	case []any:
		result := make([]string, 0, len(ids))
		for _, id := range ids {
			result = append(result, stringValue(id))
		}
		return result
	default:
		return nil
	}
}

func (n *normalizedSnapshot) queryEntities(section string, params stateParams) entityMap {
	source := n.collection(section)
	if params.View != "full" {
		source = n.briefCollection(section)
	}
	allowedIDs := map[string]bool{}
	for _, id := range params.IDs {
		allowedIDs[id] = true
	}
	result := entityMap{}
	for id, entity := range source {
		if len(allowedIDs) > 0 && !allowedIDs[id] {
			continue
		}
		if entityMatches(entity, params) {
			result[id] = entity
		}
	}
	return pageEntities(result, params.Offset, params.Limit)
}

func entityMatches(entity map[string]any, params stateParams) bool {
	if params.Kind != "" && stringValue(entity["kind"]) != params.Kind && stringValue(entity["type"]) != params.Kind {
		return false
	}
	if params.MissionID != "" && stringValue(entity["mission_id"]) != params.MissionID {
		return false
	}
	if params.CarrierID != "" && stringValue(entity["carrier_id"]) != params.CarrierID {
		return false
	}
	if params.BaseID != "" && stringValue(entity["base_id"]) != params.BaseID {
		return false
	}
	if params.Idle {
		if stringValue(entity["mission_id"]) != "" || entity["damaged"] == true || intValue(entity["maintenance"]) > 0 {
			return false
		}
		switch stringValue(entity["status"]) {
		case "hangar", "service", "deck", "ready":
		default:
			return false
		}
	}
	if params.NeedsAttention && !entityNeedsAttention(entity) {
		return false
	}
	return true
}

func entityNeedsAttention(entity map[string]any) bool {
	for _, key := range []string{"cannot_land", "lands_at_night", "staged", "contact_bda_pending", "bda_pending", "damaged", "ammo_out"} {
		if entity[key] == true {
			return true
		}
	}
	if entity["night_safe"] == false && intValue(entity["airborne_count"]) > 0 {
		return true
	}
	kind := stringValue(entity["kind"])
	if (kind == "cap" || kind == "recon") && entity["cycle"] == false && entity["retired"] != true {
		return true
	}
	return intValue(entity["confusion"]) > 0
}

func pageEntities(source entityMap, offset, limit int) entityMap {
	if offset == 0 && limit == 0 {
		return source
	}
	ids := make([]string, 0, len(source))
	for id := range source {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	if offset > len(ids) {
		offset = len(ids)
	}
	end := len(ids)
	if limit > 0 && offset+limit < end {
		end = offset + limit
	}
	result := entityMap{}
	for _, id := range ids[offset:end] {
		result[id] = source[id]
	}
	return result
}

func (n *normalizedSnapshot) queryEventLog(params stateParams) []map[string]any {
	events := []map[string]any{}
	for _, event := range n.eventLog {
		if int64(intValue(event["id"])) > params.AfterID {
			events = append(events, event)
		}
	}
	limit := params.Limit
	if limit == 0 {
		limit = 50
	}
	if len(events) > limit {
		events = events[len(events)-limit:]
	}
	return events
}

func (c *Client) pendingEventsLocked(paths []string, newEvents []Event) map[string]any {
	result := map[string]any{"aircombat": entityMap{}, "airstrike": entityMap{}, "log": []map[string]any{}}
	n, err := normalizeSnapshot(c.snapshot)
	if err == nil {
		for _, path := range paths {
			for _, item := range []struct {
				prefix string
				source entityMap
				target string
			}{{"event.aircombat.", n.aircombat, "aircombat"}, {"event.airstrike.", n.airstrike, "airstrike"}} {
				if strings.HasPrefix(path, item.prefix) {
					id := strings.TrimPrefix(path, item.prefix)
					if event := item.source[id]; event != nil {
						result[item.target].(entityMap)[id] = event
					}
				}
			}
		}
	}
	log := []map[string]any{}
	for _, event := range newEvents {
		if quietEvent(event.Type) {
			continue
		}
		log = append(log, map[string]any{
			"id": event.ID, "turn": event.Turn, "sequence": event.Sequence,
			"type": event.Type, "text": event.Text,
		})
	}
	result["log"] = log
	return result
}
