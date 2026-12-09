package gqcli

import "testing"

func TestMergeViewPatchSupportsNestedEntitiesAndMaps(t *testing.T) {
	view := map[string]any{
		"turn": float64(1),
		"fleets": []any{
			map[string]any{"id": "a", "coord": "0101", "name": "第一舰队"},
		},
		"scores": map[string]any{"A": float64(1), "B": float64(2)},
	}
	patch := map[string]any{
		"turn": float64(2),
		"fleets": map[string]any{"upsert": []any{
			map[string]any{"id": "a", "coord": "0102"},
			map[string]any{"id": "b", "coord": "0201"},
		}},
		"scores": map[string]any{"set": map[string]any{"A": float64(3)}, "remove": []any{"B"}},
	}
	merged, err := mergeViewPatch(view, patch)
	if err != nil {
		t.Fatal(err)
	}
	root := merged.(map[string]any)
	if root["turn"] != float64(2) {
		t.Fatalf("普通字段没有更新：%v", root["turn"])
	}
	fleets := root["fleets"].([]any)
	if len(fleets) != 2 || fleets[0].(map[string]any)["name"] != "第一舰队" || fleets[0].(map[string]any)["coord"] != "0102" {
		t.Fatalf("实体补丁没有保留旧字段并更新坐标：%+v", fleets)
	}
	scores := root["scores"].(map[string]any)
	if scores["A"] != float64(3) {
		t.Fatalf("map set 没有生效：%+v", scores)
	}
	if _, exists := scores["B"]; exists {
		t.Fatalf("map remove 没有生效：%+v", scores)
	}
	removed, err := mergeViewPatch(root, map[string]any{"fleets": map[string]any{"remove": []any{"a"}}})
	if err != nil {
		t.Fatal(err)
	}
	fleets = removed.(map[string]any)["fleets"].([]any)
	if len(fleets) != 1 || fleets[0].(map[string]any)["id"] != "b" {
		t.Fatalf("实体 remove 没有生效：%+v", fleets)
	}
}

func TestMergeViewPatchRejectsIncompatibleBase(t *testing.T) {
	if _, err := mergeViewPatch("not-an-object", map[string]any{"turn": 2}); err == nil {
		t.Fatal("对象补丁不能合并进字符串")
	}
	if _, err := mergeViewPatch(map[string]any{}, map[string]any{"upsert": []any{}}); err == nil {
		t.Fatal("实体数组补丁不能合并进普通对象")
	}
	if _, err := mergeEntityPatch([]any{}, map[string]any{"upsert": []any{map[string]any{"coord": "0101"}}}); err != nil {
		t.Fatal("coord 是合法实体主键")
	}
}
