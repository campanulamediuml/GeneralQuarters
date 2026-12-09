package gqcli

import (
	"encoding/json"
	"fmt"
	"strconv"
)

func (c *Client) applySnapshotPatch(data []byte) error {
	var envelope struct {
		Patch json.RawMessage `json:"patch"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil || len(envelope.Patch) == 0 {
		return fmt.Errorf("补丁格式无效")
	}
	c.mu.Lock()
	raw := append([]byte{}, c.snapshotRaw...)
	synced := c.synced
	c.mu.Unlock()
	if !synced || len(raw) == 0 {
		return fmt.Errorf("补丁缺少全量底座")
	}
	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()
	var view map[string]any
	if err := json.Unmarshal(raw, &view); err != nil {
		return fmt.Errorf("解析补丁底座：%w", err)
	}
	var patch any
	if err := json.Unmarshal(envelope.Patch, &patch); err != nil {
		return fmt.Errorf("解析补丁：%w", err)
	}
	merged, err := mergeViewPatch(view, patch)
	if err != nil {
		return err
	}
	next, err := json.Marshal(merged)
	if err != nil {
		return fmt.Errorf("编码合并状态：%w", err)
	}
	return c.replaceSnapshot(next, false)
}

func mergeViewPatch(target, patch any) (any, error) {
	switch base := target.(type) {
	case []any:
		patchMap, ok := patch.(map[string]any)
		if !ok || !hasAnyKey(patchMap, "upsert", "remove") {
			return patch, nil
		}
		return mergeEntityPatch(base, patchMap)
	case map[string]any:
		patchMap, ok := patch.(map[string]any)
		if !ok {
			return patch, nil
		}
		set, hasSet := patchMap["set"].(map[string]any)
		remove, hasRemove := patchStringList(patchMap["remove"])
		if hasSet || hasRemove {
			for key, value := range set {
				merged, err := mergeViewPatch(base[key], value)
				if err != nil {
					return nil, err
				}
				base[key] = merged
			}
			for _, key := range remove {
				delete(base, key)
			}
			return base, nil
		}
		if hasAnyKey(patchMap, "upsert", "remove") {
			return nil, fmt.Errorf("实体补丁需要数组底座")
		}
		for key, value := range patchMap {
			current, exists := base[key]
			if !exists {
				base[key] = value
				continue
			}
			merged, err := mergeViewPatch(current, value)
			if err != nil {
				return nil, err
			}
			base[key] = merged
		}
		return base, nil
	default:
		if _, ok := patch.(map[string]any); ok && target != nil {
			return nil, fmt.Errorf("对象补丁与现有值类型不匹配")
		}
		return patch, nil
	}
}

func mergeEntityPatch(target []any, patch map[string]any) ([]any, error) {
	positions := map[string]int{}
	for index, item := range target {
		if object, ok := item.(map[string]any); ok {
			positions[patchEntityKey(object)] = index
		}
	}
	if patch["upsert"] != nil {
		upsert, ok := patch["upsert"].([]any)
		if !ok {
			return nil, fmt.Errorf("upsert 不是数组")
		}
		for _, item := range upsert {
			object, ok := item.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("upsert 元素不是对象")
			}
			key := patchEntityKey(object)
			if key == "" {
				return nil, fmt.Errorf("实体补丁缺少主键")
			}
			if index, exists := positions[key]; exists {
				merged, err := mergeViewPatch(target[index], object)
				if err != nil {
					return nil, err
				}
				target[index] = merged
				continue
			}
			positions[key] = len(target)
			target = append(target, object)
		}
	}
	remove, _ := patchStringList(patch["remove"])
	for _, key := range remove {
		index, exists := positions[key]
		if !exists {
			continue
		}
		target = append(target[:index], target[index+1:]...)
		delete(positions, key)
		for other, position := range positions {
			if position > index {
				positions[other] = position - 1
			}
		}
	}
	return target, nil
}

func patchEntityKey(item map[string]any) string {
	for _, field := range []string{"id", "unit_id", "task_id", "carrier_id", "fleet_id", "coord"} {
		switch value := item[field].(type) {
		case string:
			if value != "" {
				return value
			}
		case float64:
			return strconv.FormatInt(int64(value), 10)
		}
	}
	return ""
}

func patchStringList(value any) ([]string, bool) {
	if value == nil {
		return nil, false
	}
	if values, ok := value.([]string); ok {
		return values, true
	}
	values, ok := value.([]any)
	if !ok {
		return nil, false
	}
	result := make([]string, 0, len(values))
	for _, value := range values {
		text, ok := value.(string)
		if !ok {
			return nil, false
		}
		result = append(result, text)
	}
	return result, true
}

func hasAnyKey(values map[string]any, keys ...string) bool {
	for _, key := range keys {
		if _, ok := values[key]; ok {
			return true
		}
	}
	return false
}
