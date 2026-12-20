package gqcli

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"generalquarters/internal/game"
)

// currentAttention 给 ready 回执用：快照没变也能再算一份，开销只是几次 JSON 解析。
func (c *Client) currentAttention() []attentionItem {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.attentionLocked()
}

func (c *Client) attentionLocked() []attentionItem {
	if c.snapshot == nil {
		return []attentionItem{}
	}
	var you Player
	_ = json.Unmarshal(c.snapshot["you"], &you)
	var phase string
	_ = json.Unmarshal(c.snapshot["phase"], &phase)
	var fleets []game.FleetGroup
	_ = json.Unmarshal(c.snapshot["fleets"], &fleets)
	var aviation game.AviationView
	_ = json.Unmarshal(c.snapshot["aviation"], &aviation)
	var groundTasks []game.AirTask
	_ = json.Unmarshal(c.snapshot["ground_tasks"], &groundTasks)
	var groundAircraft []game.AirUnit
	_ = json.Unmarshal(c.snapshot["ground_aircraft"], &groundAircraft)
	var airfields []game.Airfield
	_ = json.Unmarshal(c.snapshot["airfields"], &airfields)
	var night bool
	_ = json.Unmarshal(c.snapshot["night"], &night)
	return buildAttention(briefingInput{
		phase: phase, faction: you.Faction, fleets: fleets, aviation: aviation, groundTasks: groundTasks,
		groundAircraft: groundAircraft, airfields: airfields, night: night,
	})
}

// 每回合简报：从私有快照本地推导"现在该注意什么"，不改服务端、不预判规则。
// attention 里的 command/preview 只是参数模板，仍需模型补齐 missing_params 后自行提交；
// 它们和直接手写命令走同一条服务端校验，这里不做任何前端式预检。
type attentionItem struct {
	Code    string         `json:"code"`
	Level   string         `json:"level"` // high = 不做会持续吃亏；info = 可供参考
	Text    string         `json:"text"`
	Command map[string]any `json:"command,omitempty"`
	Preview map[string]any `json:"preview,omitempty"`
	// MissingParams 列出模板里还缺、必须由模型决定的参数（例如侦察航向）。
	MissingParams []string `json:"missing_params,omitempty"`
}

type briefingInput struct {
	phase          string
	faction        string
	fleets         []game.FleetGroup
	aviation       game.AviationView
	groundTasks    []game.AirTask
	groundAircraft []game.AirUnit
	airfields      []game.Airfield
	night          bool
}

func buildAttention(in briefingInput) []attentionItem {
	if in.phase == game.PhaseDeploy {
		return []attentionItem{}
	}
	items := []attentionItem{}
	add := func(level, code, text string) *attentionItem {
		items = append(items, attentionItem{Code: code, Level: level, Text: text})
		return &items[len(items)-1]
	}

	tasks := make([]game.AirTask, 0, len(in.aviation.Tasks)+len(in.groundTasks))
	tasks = append(tasks, in.aviation.Tasks...)
	tasks = append(tasks, in.groundTasks...)
	seaplaneBases := map[string]bool{}
	for _, airfield := range in.airfields {
		if airfield.Faction == in.faction && game.NormalizeAirfieldType(airfield.Type) == game.AirfieldSeaplane && airfield.Runways > 0 {
			seaplaneBases[airfield.ID] = true
		}
	}
	groundIdle := idleGroundAircraft(in.groundAircraft)
	nightSeaplaneIdle := filterAircraft(groundIdle, func(a game.AirUnit) bool {
		return a.Seaplane && seaplaneBases[a.CarrierID] && reconCapable(a)
	})
	idle := idleAircraft(in.aviation)
	if in.night {
		idle = nightSeaplaneIdle
	} else {
		idle = append(idle, groundIdle...)
	}
	reconIdle := filterAircraft(idle, reconCapable)
	fighterIdle := filterAircraft(idle, func(a game.AirUnit) bool { return a.Kind == "fighter" })
	strikeIdle := filterAircraft(idle, strikeCapable)
	// 主提示之间不要抢同一批算子：侦察先挑，CAP 和打击模板跳过已被侦察选中的。
	reserved := map[string]bool{}
	takeIDs := func(list []game.AirUnit, limit int) []string {
		ids := []string{}
		for _, aircraft := range list {
			if len(ids) >= limit {
				break
			}
			if reserved[aircraft.ID] {
				continue
			}
			reserved[aircraft.ID] = true
			ids = append(ids, aircraft.ID)
		}
		return ids
	}

	reconActive := false
	capActive := false
	nightSeaplaneReconActive := false
	reconCycleOff := []string{}
	capCycleOff := []string{}
	for _, task := range tasks {
		switch task.Kind {
		case "recon":
			if task.Retired {
				continue
			}
			reconActive = true
			for _, aircraft := range task.Aircraft {
				baseSeaplane := aircraft.Seaplane && seaplaneBases[aircraft.CarrierID]
				if in.night && baseSeaplane {
					nightSeaplaneReconActive = true
				}
				if !aircraft.OnCycle && (!in.night || baseSeaplane) {
					reconCycleOff = append(reconCycleOff, aircraft.ID)
				}
			}
		case "cap":
			// 已建立 CAP 编队（含还在整备、尚未升空的）就算有安排：
			// 否则从下单到升空的好几个回合都会误报"没有 CAP"。
			if len(task.Aircraft) > 0 {
				capActive = true
			}
			if !in.night {
				for _, aircraft := range task.Aircraft {
					if !aircraft.OnCycle {
						capCycleOff = append(capCycleOff, aircraft.ID)
					}
				}
			}
		}
		if task.AirborneCount > 0 && (!task.NightSafe || task.LandsAtNight) {
			add("high", "night_risk", fmt.Sprintf("编队 %s（%s）按当前安排无法在天黑前安全回收，考虑提前返航或改降机场", task.ID, task.Name))
		}
		if task.Kind == "attack" && task.Staged && task.TargetCoord == "" {
			add("info", "staged_strike", fmt.Sprintf("打击编队 %s 仍处于准备打击（staged），没有目标就不会起飞；要出击先 gq_preview_strike 再 SET_STRIKE_TARGET", task.ID))
		}
		if task.Kind == "cap" || task.Kind == "cover" {
			empty := 0
			for _, aircraft := range task.Aircraft {
				if aircraft.AmmoOut {
					empty++
				}
			}
			if empty > 0 {
				add("info", "cap_ammo_empty", fmt.Sprintf("编队 %s（%s）有 %d 个战斗机算子已打空弹药、本场空战后脱离返航，落地整备后按自动循环再升空；期间 CAP 变薄，若有新空袭考虑补飞", task.ID, task.Name, empty))
			}
		}
		for _, aircraft := range task.Aircraft {
			if aircraft.CannotLand {
				add("high", "cannot_land", fmt.Sprintf("算子 %s 到点降不下去（机库/甲板已满），仍在空中消耗航程，需要改转场目标或腾出降落容量", aircraft.ID))
			}
		}
	}

	// 侦察是最优先提示：没有侦察就没有接触，没有接触就永远"没仗可打"。
	if !reconActive {
		item := add("high", "no_recon", "当前没有任何正在运行的侦察任务。不侦察就不会有敌情，请优先派侦察（LAUNCH_RECON），而不是直接 ready 等待")
		if len(reconIdle) > 0 {
			item.Command = map[string]any{"type": "LAUNCH_RECON", "aircraft_ids": takeIDs(reconIdle, 2), "sector_width": 120, "cycle": true}
			item.MissingParams = []string{"heading"}
		}
	}
	if len(reconCycleOff) > 0 {
		item := add("high", "recon_cycle_off", "有侦察算子未开自动循环：返航后不会再次出动，情报会断档。直接 SET_AIR_CYCLE 恢复循环，不要每回合手动重建侦察")
		item.Command = map[string]any{"type": "SET_AIR_CYCLE", "aircraft_ids": limitStringIDs(reconCycleOff, 20), "cycle": true}
	}
	if in.night && !nightSeaplaneReconActive && len(nightSeaplaneIdle) > 0 {
		item := add("high", "night_seaplane_recon", "夜间仍可从水上飞机基地安排侦察并维持自动循环，返回基地不判夜间摔毁（侦察效率为白天的 50%）。不要等到天亮，也不要反复手动重建任务")
		item.Command = map[string]any{"type": "LAUNCH_RECON", "aircraft_ids": aircraftIDs(nightSeaplaneIdle, 2), "sector_width": 120, "cycle": true}
		item.MissingParams = []string{"heading"}
	}
	if len(capCycleOff) > 0 {
		item := add("high", "cap_cycle_off", "有 CAP 算子未开自动循环：返航后掩护会中断。直接 SET_AIR_CYCLE 恢复循环，不要每回合手动 LAUNCH_CAP")
		item.Command = map[string]any{"type": "SET_AIR_CYCLE", "aircraft_ids": limitStringIDs(capCycleOff, 20), "cycle": true}
	}
	if len(in.aviation.Carriers) > 0 && !capActive {
		item := add("high", "no_cap", "没有任何 CAP 编队（含还在整备的）：航母舰队完全没有战斗机掩护。建议 LAUNCH_CAP 并保持 cycle=true")
		if len(fighterIdle) > 0 {
			item.Command = map[string]any{"type": "LAUNCH_CAP", "aircraft_ids": takeIDs(fighterIdle, 4), "cycle": true}
		}
	}
	for _, fleet := range in.fleets {
		if fleet.Faction == in.faction {
			continue
		}
		if fleet.ContactBDAPending {
			add("high", "bda_pending", fmt.Sprintf("对 %s（%s）的战损仍未核实（bda_pending），需要补充侦察才能确认真实损失", fleet.FleetID, fleet.Coord))
		} else if fleet.ContactStaleTurns >= 2 {
			item := add("high", "stale_contact", fmt.Sprintf("对 %s 的情报已 %d 回合未更新，位置与编成可能已失真，建议向 %s 方向补充侦察", fleet.FleetID, fleet.ContactStaleTurns, fleet.Coord))
			if len(reconIdle) > 0 {
				item.Command = map[string]any{"type": "LAUNCH_RECON", "aircraft_ids": aircraftIDs(reconIdle, 2), "sector_width": 120, "cycle": true}
				item.MissingParams = []string{"heading"}
			}
		}
	}
	if len(strikeIdle) > 0 {
		for _, fleet := range in.fleets {
			if fleet.Faction == in.faction || fleet.ContactLevel < 3 {
				continue
			}
			item := add("high", "strike_opportunity", fmt.Sprintf("已有 %d 个攻击算子闲置，且 %s（%s）情报 %d 级；可用 gq_preview_strike 估抵达/返航时刻后再决定是否出击", len(strikeIdle), fleet.FleetID, fleet.Coord, fleet.ContactLevel))
			item.Preview = map[string]any{"coord": fleet.Coord, "aircraft_ids": takeIDs(strikeIdle, 8)}
			break
		}
	}
	for _, carrier := range in.aviation.Carriers {
		if carrier.BlockedReason != "" {
			add("high", "carrier_blocked", fmt.Sprintf("%s 现在不能起降：%s。若因停船/风向导致作业长度不足，用 SET_HEADING 调向或 SET_MOVE 让航母重新在航", carrier.Name, carrier.BlockedReason))
		}
	}
	for _, fleet := range in.fleets {
		if fleet.Faction != in.faction || fleet.Withdrawing || fleet.MoveCooldown > 0 || fleet.Destination != "" || len(fleet.LegalMoves) == 0 {
			continue
		}
		add("info", "fleet_idle", fmt.Sprintf("%s 本回合可以移动但没有任何移动/自动航行安排；停船会逐回合削减航母作业长度", fleet.FleetID))
	}

	for _, fleet := range in.fleets {
		if fleet.Faction == in.faction {
			continue
		}
		if claims := claimedDamageSummary(fleet); len(claims) > 0 {
			add("info", "claims_unverified", fmt.Sprintf("对 %s（%s）的战果声称未经核实（可能夸大或虚报）：%s；派侦察机跟踪或保持目视可逐回合确认", fleet.FleetID, fleet.Coord, strings.Join(claims, "；")))
		}
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Level != items[j].Level && items[i].Level == "high" })
	if len(items) > 12 {
		items = items[:12]
	}
	return items
}

// taskCycle 与前端 AviationPanel 同一口径：编队里只要还有算子挂着自动循环就算开。
func taskCycle(task game.AirTask) bool {
	for _, aircraft := range task.Aircraft {
		if aircraft.OnCycle {
			return true
		}
	}
	return false
}

// idleAircraft 是没有挂到任何任务、也没在天上/检修的算子：真正"闲着能用"的部分。
func idleAircraft(view game.AviationView) []game.AirUnit {
	idle := []game.AirUnit{}
	for _, carrier := range view.Carriers {
		for _, aircraft := range carrier.Aircraft {
			if aircraft.TaskID != "" || aircraft.Damaged || aircraft.Maintenance > 0 {
				continue
			}
			switch aircraft.Status {
			case "hangar", "service", "deck":
				idle = append(idle, aircraft)
			}
		}
	}
	return idle
}

func idleGroundAircraft(aircraft []game.AirUnit) []game.AirUnit {
	idle := []game.AirUnit{}
	for _, item := range aircraft {
		if item.TaskID != "" || item.Damaged || item.Maintenance > 0 {
			continue
		}
		switch item.Status {
		case "hangar", "service", "deck", "ready":
			idle = append(idle, item)
		}
	}
	return idle
}

// reconCapable 与引擎 canSearch 同口径：没写 single_seat 时战斗机一律按单座处理。
func reconCapable(a game.AirUnit) bool {
	if a.SingleSeat != nil {
		return !*a.SingleSeat
	}
	return a.Kind != "fighter"
}

func strikeCapable(a game.AirUnit) bool {
	return a.BombCapable || a.TorpedoCapable || a.AntiShip > 0
}

func filterAircraft(list []game.AirUnit, keep func(game.AirUnit) bool) []game.AirUnit {
	result := []game.AirUnit{}
	for _, aircraft := range list {
		if keep(aircraft) {
			result = append(result, aircraft)
		}
	}
	return result
}

func aircraftIDs(list []game.AirUnit, limit int) []string {
	ids := []string{}
	for _, aircraft := range list {
		if len(ids) >= limit {
			break
		}
		ids = append(ids, aircraft.ID)
	}
	return ids
}

func limitStringIDs(ids []string, limit int) []string {
	if len(ids) > limit {
		return ids[:limit]
	}
	return ids
}

// fleetTaskRefs 回答"这支舰队现在有哪些任务正在运行"：舰载任务按 fleet_id 归属，
// 母舰被整编到别的舰队时也按母舰实际所在舰队兜底。
func fleetTaskRefs(fleet game.FleetGroup, tasks []game.AirTask) []map[string]any {
	refs := []map[string]any{}
	for _, task := range tasks {
		if task.Retired {
			continue
		}
		if !taskBelongsToFleet(task, fleet) {
			continue
		}
		refs = append(refs, map[string]any{
			"id": task.ID, "kind": task.Kind, "phase": task.Phase, "name": task.Name,
			"aircraft_count": len(task.Aircraft), "airborne_count": task.AirborneCount,
			"current_coord": task.CurrentCoord, "target_coord": task.TargetCoord,
			"heading": task.Heading, "sector_width": task.SectorWidth,
			"tracking_fleet_id": task.TrackingFleetID,
			"cycle":             taskCycle(task), "staged": task.Staged, "returning": task.Returning,
			"turns_to_target": task.TurnsToTarget, "turns_to_landed": task.TurnsToLanded,
			"night_safe": task.NightSafe, "night_margin": task.NightMargin,
			"wind_label": task.WindLabel, "wind_kts": task.WindKts, "ground_kts": task.GroundKts,
		})
	}
	return refs
}

func taskBelongsToFleet(task game.AirTask, fleet game.FleetGroup) bool {
	if task.FleetID != "" && task.FleetID == fleet.FleetID {
		return true
	}
	for _, carrierID := range task.CarrierIDs {
		for _, member := range fleet.Members {
			if member.ID == carrierID {
				return true
			}
		}
	}
	return false
}
