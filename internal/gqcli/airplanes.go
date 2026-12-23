package gqcli

import (
	"context"
	"strings"

	"generalquarters/internal/game"
)

func (c *Client) airplanes(ctx context.Context, params airplanesParams) (any, error) {
	if params.View != "" && params.View != "brief" && params.View != "full" {
		return nil, &ToolError{Message: "view 只能是 brief 或 full", Kind: "validation"}
	}
	params.Faction = strings.ToUpper(strings.TrimSpace(params.Faction))
	if params.Faction != "" && params.Faction != "A" && params.Faction != "B" {
		return nil, &ToolError{Message: "faction 只能是 A 或 B", Kind: "validation"}
	}
	var response struct {
		Airplanes []game.AircraftCatalogEntry `json:"airplanes"`
		RangeNote string                      `json:"range_note"`
	}
	if err := c.getJSON(ctx, "/api/v1/airplanes", &response); err != nil {
		return nil, err
	}
	id := strings.ToLower(strings.TrimSpace(params.ID))
	model := strings.ToLower(strings.TrimSpace(params.Model))
	loadout := game.NormalizeLoadout(game.Loadout(strings.TrimSpace(params.Loadout)))
	matched := []game.AircraftCatalogEntry{}
	for _, airplane := range response.Airplanes {
		if id != "" && strings.ToLower(airplane.ID) != id && strings.ToLower(airplane.Key) != id {
			continue
		}
		if model != "" && !strings.Contains(strings.ToLower(airplane.Model), model) && !strings.Contains(strings.ToLower(airplane.Name), model) {
			continue
		}
		if params.Faction != "" && airplane.Faction != params.Faction || params.Kind != "" && airplane.Kind != params.Kind {
			continue
		}
		if params.ScenarioID != "" && !airplaneScenarioListed(airplane.ScenarioIDs, params.ScenarioID) {
			continue
		}
		if params.Loadout != "" {
			selected := []game.AircraftLoadoutStats{}
			for _, item := range airplane.Loadouts {
				if item.ID == loadout {
					selected = append(selected, item)
				}
			}
			if len(selected) == 0 {
				continue
			}
			airplane.Loadouts = selected
		}
		matched = append(matched, airplane)
	}
	if id != "" && len(matched) == 0 {
		return nil, &ToolError{Message: "飞机目录里找不到这个 ID：" + params.ID, Kind: "not_found"}
	}
	detailed := params.View == "full" || id != "" || params.Loadout != ""
	result := map[string]any{
		"document": "airplanes", "count": len(matched), "view": map[bool]string{true: "full", false: "brief"}[detailed],
		"range_note": response.RangeNote,
		"scope_note": "属性是普通机组的机型基准，不含熟练度修正；挂载目录不含特定母舰或机场的弹药补给限制",
		"usage":      "用 id 查某个定义的完整挂载属性；model 支持型号模糊搜索；可组合 faction/scenario_id/kind/loadout 过滤；view=\"full\" 返回全部命中机型的挂载明细",
	}
	if detailed {
		result["airplanes"] = matched
		return result, nil
	}
	summaries := make([]map[string]any, 0, len(matched))
	for _, airplane := range matched {
		summaries = append(summaries, map[string]any{
			"key": airplane.Key, "id": airplane.ID, "faction": airplane.Faction, "model": airplane.Model,
			"name": airplane.Name, "kind": airplane.Kind, "kind_label": airplane.KindLabel,
			"strength": airplane.Strength, "base_range": airplane.BaseRange, "air_combat": airplane.AirCombat,
			"anti_ship": airplane.AntiShip, "anti_ground": airplane.AntiGround, "seaplane": airplane.Seaplane,
			"airfield_only": airplane.AirfieldOnly, "scenario_ids": airplane.ScenarioIDs,
		})
	}
	result["airplanes"] = summaries
	return result, nil
}

func airplaneScenarioListed(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}
