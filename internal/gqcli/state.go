package gqcli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
)

func (c *Client) replaceSnapshot(data json.RawMessage, resync bool) error {
	var next map[string]json.RawMessage
	if err := json.Unmarshal(data, &next); err != nil {
		return fmt.Errorf("解析全量状态：%w", err)
	}
	var events []Event
	if raw := next["events"]; len(raw) > 0 {
		if err := json.Unmarshal(raw, &events); err != nil {
			return fmt.Errorf("解析事件：%w", err)
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	changed := resync || !snapshotsEqual(c.snapshot, next)
	newEvents := make([]Event, 0)
	for _, event := range events {
		if event.ID > c.lastEventID {
			newEvents = append(newEvents, event)
		}
	}
	if len(newEvents) > 0 && c.lastEventID > 0 && len(events) == 100 && events[0].ID > c.lastEventID+1 {
		c.eventUncertain = true
	}
	if changed {
		if !resync && c.snapshot != nil {
			for _, path := range changedSnapshotPaths(c.snapshot, next) {
				c.pendingPaths[path] = true
			}
		}
		c.revision++
		c.snapshot = next
		c.snapshotRaw = append(c.snapshotRaw[:0], data...)
	}
	c.pendingResync = c.pendingResync || resync
	for _, event := range newEvents {
		if event.ID > c.lastEventID {
			c.lastEventID = event.ID
		}
	}
	if c.session != nil {
		c.session.LastEventID = c.lastEventID
		c.saveSessionLocked()
	}
	if changed {
		if err := atomicWrite(filepath.Join(c.cfg.StateDir, "snapshot.json"), data); err != nil {
			c.logger.Printf("保存快照失败：%v", err)
		}
	}
	if len(newEvents) > 0 {
		c.appendEvents(newEvents)
	}
	c.signalLocked()
	return nil
}

func snapshotsEqual(left, right map[string]json.RawMessage) bool {
	if len(left) != len(right) {
		return false
	}
	for key, value := range left {
		other, ok := right[key]
		if !ok || !bytes.Equal(value, other) {
			return false
		}
	}
	return true
}

func (c *Client) appendEvents(events []Event) {
	file, err := os.OpenFile(filepath.Join(c.cfg.StateDir, "events.jsonl"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		c.logger.Printf("保存事件日志失败：%v", err)
		return
	}
	defer file.Close()
	encoder := json.NewEncoder(file)
	for _, event := range events {
		if err := encoder.Encode(event); err != nil {
			c.logger.Printf("写入事件日志失败：%v", err)
			return
		}
	}
}

func (c *Client) markDelivered() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.deliveredRevision = c.revision
	c.waitEventID = c.lastEventID
	c.waitConnected = c.connected
	c.pendingPaths = map[string]bool{}
	c.pendingResync = false
	c.eventUncertain = false
}

func (c *Client) wait(ctx context.Context, params waitParams) (any, error) {
	timeout := time.Duration(params.TimeoutMS) * time.Millisecond
	if params.TimeoutMS == 0 {
		timeout = 30 * time.Second
	}
	if timeout < 0 || timeout > 5*time.Minute {
		return nil, &ToolError{Message: "timeout_ms 必须在 0 到 300000 之间", Kind: "validation"}
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		c.mu.Lock()
		if c.shouldDeliverLocked() {
			result := c.waitResultLocked(false)
			c.mu.Unlock()
			return result, nil
		}
		change := c.changeCh
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timer.C:
			c.mu.Lock()
			result := c.connectionResultLocked(true)
			c.mu.Unlock()
			return result, nil
		case <-change:
		case <-c.stopCh:
			return nil, context.Canceled
		}
	}
}

func (c *Client) shouldDeliverLocked() bool {
	return c.revision > c.deliveredRevision || c.lastEventID > c.waitEventID || c.pendingResync || c.connected != c.waitConnected || c.roomDeleted
}

func (c *Client) connectionResultLocked(timedOut bool) map[string]any {
	result := map[string]any{
		"changed":   false,
		"timed_out": timedOut,
		"revision":  c.revision,
		"connected": c.connected,
		"synced":    c.synced,
	}
	if c.roomDeleted {
		result["room_deleted"] = true
		result["room_deleted_reason"] = c.roomDeletedReason
	}
	c.addCurrentMetaLocked(result)
	return result
}

func (c *Client) waitResultLocked(timedOut bool) map[string]any {
	result := c.connectionResultLocked(timedOut)
	result["changed"] = c.revision > c.deliveredRevision || c.lastEventID > c.waitEventID || c.pendingResync
	result["connection_changed"] = c.connected != c.waitConnected
	result["resynced"] = c.pendingResync
	result["event_history_uncertain"] = c.eventUncertain
	paths := make([]string, 0, len(c.pendingPaths))
	for path := range c.pendingPaths {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	result["changed_paths"] = paths

	newEvents := make([]Event, 0)
	if c.snapshot != nil {
		var current []Event
		_ = json.Unmarshal(c.snapshot["events"], &current)
		for _, event := range current {
			if event.ID > c.waitEventID {
				newEvents = append(newEvents, event)
			}
		}
	}
	result["event"] = c.pendingEventsLocked(paths, newEvents)
	c.deliveredRevision = c.revision
	c.waitEventID = c.lastEventID
	c.waitConnected = c.connected
	c.pendingPaths = map[string]bool{}
	c.pendingResync = false
	c.eventUncertain = false
	return result
}

func (c *Client) addCurrentMetaLocked(result map[string]any) {
	if c.snapshot == nil {
		return
	}
	n, err := normalizeSnapshot(c.snapshot)
	if err != nil {
		result["view_error"] = err.Error()
		return
	}
	result["game"] = c.gameViewLocked(n)
}

func (c *Client) botSnapshot() (any, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.snapshot == nil {
		return nil, &ToolError{Message: "尚无状态快照，请先加入房间并等待同步", Kind: "state"}
	}
	result := map[string]any{"revision": c.revision, "synced": c.synced}
	for _, key := range []string{
		"room_id", "status", "turn", "phase", "scenario", "you", "players", "objectives", "outcome",
		"map", "fleets", "aviation", "airfields", "ground_aircraft", "ground_air", "ground_tasks",
		"submarines", "shore_supplies", "enemy_shore_supplies", "base_supplies", "enemy_base_supplies",
		"scores", "clock", "deploy_zone", "entry", "enemy_air", "radio_used", "wind",
	} {
		if raw, ok := c.snapshot[key]; ok {
			result[key] = raw
		}
	}
	return result, nil
}

func (c *Client) state(ctx context.Context, params stateParams) (any, error) {
	if params.Refresh {
		if err := c.refresh(ctx); err != nil {
			return nil, err
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.snapshot == nil {
		return nil, &ToolError{Message: "尚无状态快照，请先加入房间并等待同步", Kind: "state"}
	}
	return c.viewLocked(params)
}
