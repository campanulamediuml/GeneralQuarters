package server

import (
	"context"
	"net/http"
	"strings"

	"generalquarters/internal/game"
	"generalquarters/internal/store"
)

// spectateView 读取玩家和战报，再投影成 WebSocket 观战连接的首帧与补丁底座。
func (s *Server) spectateView(ctx context.Context, room store.Room, players []store.Player) (map[string]any, error) {
	events, err := s.store.AllEvents(ctx, room.ID)
	if err != nil {
		return nil, err
	}
	view := buildSpectateView(room, players, events)
	// 观战视图和玩家视图用同一份展示文案字典：前端靠它把状态枚举翻成中文。
	view["display"] = s.display
	return view, nil
}

// buildSpectateView 把房间状态整理成观战页要的那一份 JSON 视图。
// 抽出来是为了能单独量它的开销：一次观战投影的重活几乎都在这里。
func buildSpectateView(room store.Room, players []store.Player, events []store.Event) map[string]any {
	state := room.State
	units := []game.Unit{}
	fleets := []game.FleetGroup{}
	airfields := []game.AirfieldContact{}
	groundAir := []game.AirfieldAirStatus{}
	groundTasks := spectatorGroundTasks(state)
	stays := map[string]string{}
	carriers := []game.CarrierAirStatus{}
	tasks := []game.AirTask{}
	combats := game.SpectatorAirCombats(state)
	for _, faction := range []string{"A", "B"} {
		for _, unit := range game.VisibleUnits(state, faction) {
			if unit.Faction == faction {
				units = append(units, unit)
			}
		}
		for _, fleet := range game.VisibleFleets(state, faction) {
			if fleet.Faction == faction {
				fleets = append(fleets, fleet)
			}
		}
		aviation := game.VisibleAviation(state, faction)
		for index := range aviation.Carriers {
			aviation.Carriers[index].Aircraft = spectatorFleetTargets(state, aviation.Carriers[index].Aircraft)
		}
		carriers = append(carriers, aviation.Carriers...)
		// 观战页把双方编队画在同一张图上，任务要带阵营才能按阵营上色；玩家视图里这个字段为空。
		for _, task := range aviation.Tasks {
			task.Faction = faction
			task.Aircraft = spectatorFleetTargets(state, task.Aircraft)
			tasks = append(tasks, task)
		}
		for _, airfield := range game.VisibleAirfields(state, faction) {
			if airfield.Faction == faction {
				airfields = append(airfields, airfield)
			}
		}
		groundAir = append(groundAir, game.VisibleGroundAir(state, faction)...)
		for fleetID, coord := range game.VisibleFleetStays(state, faction) {
			stays[fleetID] = coord
		}
	}
	losses := spectatorLosses(state)
	scores := game.VictoryPoints(state)
	scoreBreakdown := game.ScoreBreakdown(state)
	if state.Outcome != nil && state.Outcome.TurnCap {
		scores = game.FinalVictoryPoints(state)
		scoreBreakdown = game.FinalScoreBreakdown(state)
	}
	scenarioInfo := map[string]any{"id": state.ScenarioID, "name": state.ScenarioName, "description": state.Description}
	if len(state.AircraftLossVP) > 0 {
		scenarioInfo["aircraft_loss_vp"] = state.AircraftLossVP
	}
	response := map[string]any{
		"room_id": room.ID, "status": room.Status, "turn": room.Turn,
		"scenario":               scenarioInfo,
		"map":                    game.MapForView(state.Map),
		"units":                  units,
		"fleets":                 fleets,
		"aviation":               map[string]any{"carriers": carriers, "tasks": tasks},
		"airfields":              airfields,
		"ground_air":             groundAir,
		"ground_tasks":           groundTasks,
		"air_combats":            combats,
		"surface_battle_reports": game.SpectatorSurfaceBattles(state),
		"fleet_stays":            stays,
		"losses":                 losses,
		"scores":                 scores,
		"score_breakdown":        scoreBreakdown,
		"scores_final":           state.Outcome != nil,
		"objectives":             state.Objectives,
		"supply_bases":           nonNilSupplyBases(state.SupplyBases),
		"shore_supplies":         intMapSnapshot(state.ShoreSupplies),
		// 观战 token 提供双方潜艇的只读全知视图；玩家快照仍使用 VisibleSubmarines。
		"submarines":  game.SpectatorSubmarines(state),
		"sub_battles": game.VisibleSubBattles(state),
		"wreckages":   game.SpectatorWreckages(state),
		"outcome":     state.Outcome,
		"night":       state.Night,
		"clock":       game.Clock(state),
		// 和玩家视图一样发对象：前端按 wind.cells 画逐格风向箭头，发纯字符串时观战页拿不到逐格风。
		"wind":          game.WindView{Wind: game.PrevailingWind(state), Cells: game.WindCells(state)},
		"weather_cells": game.CloudCells(state.Map),
		"players":       playersSnapshot(players),
		"events":        spectatorEvents(events),
		"spectator":     true,
	}
	return response
}

// spectatorEvents 只给全知观战者真实战报和公共战报；A/B 的声称值与侦察情报只属于自己的视图。
func spectatorEvents(events []store.Event) []store.Event {
	filtered := make([]store.Event, 0, len(events))
	for _, event := range events {
		if event.Audience == "spectator" || event.Audience == "all" {
			filtered = append(filtered, event)
		}
	}
	return filtered
}

// intMapSnapshot 拷贝一份 map 给视图用：岸头物资会被卸载/岸轰改掉，
// 视图直接放房间内存里的那张表，"上一帧"就会跟着变，补丁算不出差异。
func intMapSnapshot(source map[string]int) map[string]int {
	if source == nil {
		return nil
	}
	copied := make(map[string]int, len(source))
	for key, value := range source {
		copied[key] = value
	}
	return copied
}

// spectatorLosses 合并双方的损失台账。
//
// VisibleLosses 会把"对方阵营的飞机损失"抹掉（盲棋：不能靠台账数出对手还剩多少飞机）。
// 观战要按阵营分别投影再合并，而且**自己那一份必须优先**：以前后处理的 B 视图
// 直接把 A 的飞机损失覆盖成空，观战页显示 A 一架飞机都没丢过。
func spectatorLosses(state game.State) map[string]game.LossLedger {
	return game.SpectatorLosses(state)
}

// spectatorGroundTasks 合并双方机场航空任务。观战页的基地侦察扇面、CAP 牌都从这份数据取；
// 私有快照按阵营各自投影，观战要两边都看，所以这里逐阵营合并并补上 faction 供上色。
func spectatorGroundTasks(state game.State) []game.AirTask {
	tasks := []game.AirTask{}
	for _, faction := range []string{"A", "B"} {
		for _, task := range game.GroundAviationView(state, faction).Tasks {
			task.Faction = faction
			task.Aircraft = spectatorFleetTargets(state, task.Aircraft)
			tasks = append(tasks, task)
		}
	}
	return tasks
}

// spectatorFleetTargets 把观战视图里打击算子的 target_fleet_id 换回舰队的真实编成 ID。
// 玩家视图里它是中性的公开接触 ID，不能靠它反推对手的编成；观战和回放本来就能看到每支舰队的
// 真实舰名和位置，页面上的舰队列表用的也是真实编成 ID——不换回来就对不上，同一格堆着几支舰队时
// 说不出这一波打的是哪一支。直接回查房间状态里的原始值，情报归零、接触消失之后也还对得上；
// 只动视图里的副本，房间状态不变。
func spectatorFleetTargets(state game.State, aircraft []game.AirUnit) []game.AirUnit {
	for index := range aircraft {
		if aircraft[index].TaskKind != string(game.MissionStrike) {
			continue
		}
		if source := state.Aircraft[aircraft[index].ID]; source != nil {
			aircraft[index].TargetFleetID = source.TargetFleetID
		} else if source := state.GroundAir[aircraft[index].ID]; source != nil {
			aircraft[index].TargetFleetID = source.TargetFleetID
		}
	}
	return aircraft
}

// resolveWatchRoom 把观战链接里的 token 解析成房间 ID。
// 前端 /watch/{token} 是 SPA 路由（不再是服务端渲染的独立页面）：
// 它先调这个接口拿 room_id，再连 /ws?mode=spectator 并 subscribe。
// token 无效/不存在一律 404，页面据此显示"观战链接无效"。
func (s *Server) resolveWatchRoom(w http.ResponseWriter, r *http.Request) {
	token := game.NormalizeToken(strings.TrimPrefix(r.URL.Path, "/api/v1/watch/"))
	if len(token) != 12 {
		writeError(w, http.StatusNotFound, "房间 token 无效")
		return
	}
	roomID, err := s.store.RoomIDByToken(r.Context(), token)
	if err != nil {
		writeError(w, http.StatusNotFound, "房间 token 无效")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"room_id": roomID})
}
