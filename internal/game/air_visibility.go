package game

import (
	"crypto/sha256"
	"fmt"
	"math"
	"sort"
)

// —— 敌方飞行编队的可见性与战争迷雾 ——
//
// 默认规则（真实迷雾，除非后台 Fog.DisableAirCombatFog=true）：
//   - 未与我方 CAP 接敌的探测（雷达、侦察机搜索扇面、非战斗目视）只报告规模档位：
//     「小编队」（1–4 算子）「中编队」（5–8 算子）或「大编队」（9+ 算子），不暴露精确数量、机型、任务类型、
//     预定目标格或返航状态；
//   - 只有当回合发生 CAP 接敌（前出拦截、空袭头顶 CAP 交战、CAP 驱离侦察机）时，
//     我方才判明迎战那批编队的机型；数量始终只给档位（1–4 / 5–8 / 9+），不给精确算子数；
//   - 已经脱离返航（Returning=true）的敌方编队或被打散脱离的成员不再可见、不再追踪；
//   - 不再“一经发现永久跟踪”：每回合按当前实时雷达/侦察/目视/当回合 CAP 接敌重算，
//     敌方编队离开探测范围或脱离后下一回合即从视野消失。

// 规模档位只分三档，接敌判明后也只给档位不给精确数：
// 否则同一支常驻 CAP 每回合被接敌一次，两次判明数一减就是真实损失，声称击落就穿帮。
const (
	AirSizeSmall      = "small"
	AirSizeMedium     = "medium"
	AirSizeLarge      = "large"
	airMediumMinCount = 5
	airLargeMinCount  = 9
)

// AirContact 是"我看到的一支敌方飞行编队"。
type AirContact struct {
	TaskID  string   `json:"task_id"`
	Faction string   `json:"faction"`
	Kind    string   `json:"kind,omitempty"`
	Models  []string `json:"models,omitempty"`
	// Pictures 是这些机型的素材路径（content/ 相对路径）：仅在 CAP 接敌判明后下发。
	Pictures      []string `json:"pictures,omitempty"`
	Count         int      `json:"count,omitempty"`
	SizeBand      string   `json:"size_band,omitempty"` // small / large
	Identified    bool     `json:"identified,omitempty"`
	Coord         string   `json:"coord"`
	Heading       string   `json:"heading,omitempty"`
	TargetCoord   string   `json:"target_coord,omitempty"`
	DetectedBy    string   `json:"detected_by"` // radar / recon / visual / cap
	Turn          int      `json:"turn"`
	Returning     bool     `json:"returning,omitempty"`
	AttackHolding bool     `json:"attack_holding,omitempty"`
}

// AirCAPEngagement 记录某回合 CAP 与敌方飞行编队接敌时判明的机型与数量。
// 仅在接敌当回合生效；敌方脱离后不顺延。
type AirCAPEngagement struct {
	TaskID   string   `json:"task_id"`
	Faction  string   `json:"faction"`
	Coord    string   `json:"coord"`
	Turn     int      `json:"turn"`
	Count    int      `json:"count"`
	Models   []string `json:"models,omitempty"`
	Pictures []string `json:"pictures,omitempty"`
}

func airSizeBand(count int) string {
	if count >= airLargeMinCount {
		return AirSizeLarge
	}
	if count >= airMediumMinCount {
		return AirSizeMedium
	}
	return AirSizeSmall
}

func airSizeBandLabel(band string) string {
	switch band {
	case AirSizeLarge:
		return "大编队"
	case AirSizeMedium:
		return "中编队"
	}
	return "小编队"
}

func airVisibilityFogEnabled(state State) bool {
	return !state.Fog.DisableAirCombatFog
}

func cloneStrings(src []string) []string {
	if len(src) == 0 {
		return nil
	}
	out := make([]string, len(src))
	copy(out, src)
	return out
}

// recordCAPAirEngagement 在我方 CAP 与敌方编队接敌时，记录当回合判明的机型与迎战规模。
func recordCAPAirEngagement(state *State, observer string, attackers []*AirUnit, coord string) {
	if state == nil || observer == "" || len(attackers) == 0 {
		return
	}
	type agg struct {
		faction  string
		count    int
		models   map[string]bool
		pictures map[string]bool
	}
	byTask := map[string]*agg{}
	for _, unit := range attackers {
		if unit == nil || unit.Faction == "" || unit.Faction == observer || unit.TaskID == "" {
			continue
		}
		entry := byTask[unit.TaskID]
		if entry == nil {
			entry = &agg{
				faction:  unit.Faction,
				models:   map[string]bool{},
				pictures: map[string]bool{},
			}
			byTask[unit.TaskID] = entry
		}
		entry.count++
		if unit.Model != "" {
			entry.models[unit.Model] = true
		}
		if unit.Picture != "" {
			entry.pictures[unit.Picture] = true
		}
	}
	if len(byTask) == 0 {
		return
	}
	if state.AirCAPEngagements == nil {
		state.AirCAPEngagements = map[string]map[string]*AirCAPEngagement{}
	}
	if state.AirCAPEngagements[observer] == nil {
		state.AirCAPEngagements[observer] = map[string]*AirCAPEngagement{}
	}
	for taskID, entry := range byTask {
		models := make([]string, 0, len(entry.models))
		for m := range entry.models {
			models = append(models, m)
		}
		sort.Strings(models)
		pictures := make([]string, 0, len(entry.pictures))
		for p := range entry.pictures {
			pictures = append(pictures, p)
		}
		sort.Strings(pictures)
		state.AirCAPEngagements[observer][taskID] = &AirCAPEngagement{
			TaskID:   taskID,
			Faction:  entry.faction,
			Coord:    coord,
			Turn:     state.Turn,
			Count:    entry.count,
			Models:   models,
			Pictures: pictures,
		}
	}
}

func pruneExpiredCAPEngagements(state *State) {
	if state == nil || len(state.AirCAPEngagements) == 0 {
		return
	}
	for observer, entries := range state.AirCAPEngagements {
		for taskID, eng := range entries {
			if eng == nil || eng.Turn != state.Turn {
				delete(entries, taskID)
			}
		}
		if len(entries) == 0 {
			delete(state.AirCAPEngagements, observer)
		}
	}
}

// markAirContact 记录"观察者阵营已经发现该编队"。
func markAirContact(state *State, observer, taskID, how string) bool {
	if observer == "" || taskID == "" {
		return false
	}
	if state.AirContacts == nil {
		state.AirContacts = map[string]map[string]*AirContact{}
	}
	if state.AirContacts[observer] == nil {
		state.AirContacts[observer] = map[string]*AirContact{}
	}
	if _, seen := state.AirContacts[observer][taskID]; seen {
		return false
	}
	state.AirContacts[observer][taskID] = &AirContact{TaskID: taskID, DetectedBy: how, Turn: state.Turn}
	return true
}

func collectTaskAirSnapshot(state *State, aircraft *AircraftState, excludeReturning bool) (count int, models []string, pictures []string) {
	modelSet := map[string]bool{}
	pictureSet := map[string]bool{}
	forEachTaskAircraft(state, aircraft.TaskID, func(source Aircraft) {
		member := source.Core()
		if member.Faction != aircraft.Faction || member.TaskID == "" || !airborne(source) {
			return
		}
		if excludeReturning && member.Returning {
			return
		}
		if member.Model != "" {
			modelSet[member.Model] = true
		}
		if member.Picture != "" {
			pictureSet[member.Picture] = true
		}
		count++
	})
	if count == 0 {
		return 0, nil, nil
	}
	models = make([]string, 0, len(modelSet))
	for name := range modelSet {
		models = append(models, name)
	}
	sort.Strings(models)
	pictures = make([]string, 0, len(pictureSet))
	for path := range pictureSet {
		pictures = append(pictures, path)
	}
	sort.Strings(pictures)
	return count, models, pictures
}

// revealAirTask 把编队的当前信息写进观察者的联系人。
func revealAirTask(state *State, observer string, source Aircraft, how string) {
	aircraft := source.Core()
	if aircraft == nil || aircraft.Faction == observer || observer == "" {
		return
	}
	fogOn := airVisibilityFogEnabled(*state)
	if fogOn && aircraft.Returning {
		return
	}
	count, names, picturePaths := collectTaskAirSnapshot(state, aircraft, fogOn)
	if count == 0 {
		return
	}
	markAirContact(state, observer, aircraft.TaskID, how)
	contact := state.AirContacts[observer][aircraft.TaskID]
	contact.Faction = aircraft.Faction
	contact.Coord = taskCoordOf(source)
	contact.Heading = aircraft.Heading
	contact.Turn = state.Turn
	contact.DetectedBy = how
	contact.SizeBand = airSizeBand(count)

	if !fogOn {
		contact.Models = names
		contact.Pictures = picturePaths
		contact.Count = count
		contact.Identified = true
		contact.Kind = aircraft.TaskKind
		contact.TargetCoord = aircraft.TargetCoord
		contact.Returning = aircraft.Returning
		contact.AttackHolding = aircraft.Status == "attack_holding"
		return
	}

	// 真实迷雾：只有 CAP 接敌（how == "cap" 或当回合已有 CAP 接敌记录）才判明机型；
	// 数量始终只给档位（1–4 / 5–8 / 9+），不给精确算子数。
	eng := state.AirCAPEngagements[observer][aircraft.TaskID]
	if how == "cap" || (eng != nil && eng.Turn == state.Turn) {
		contact.Identified = true
		contact.DetectedBy = "cap"
		contact.Count = 0
		if eng != nil && eng.Turn == state.Turn && eng.Count > 0 {
			contact.SizeBand = airSizeBand(eng.Count)
			contact.Models = cloneStrings(eng.Models)
			contact.Pictures = cloneStrings(eng.Pictures)
		} else {
			contact.SizeBand = airSizeBand(count)
			contact.Models = names
			contact.Pictures = picturePaths
		}
	} else {
		contact.Identified = false
		contact.Count = 0
		contact.Models = nil
		contact.Pictures = nil
	}
	contact.Kind = ""
	contact.TargetCoord = ""
	contact.Returning = false
	contact.AttackHolding = false
}

// taskCoordOf 返回算子当前所在空域：空中用 Coord，CAP 用巡逻/前出点。
func taskCoordOf(source Aircraft) string {
	aircraft := source.Core()
	if aircraft == nil {
		return ""
	}
	if aircraft.Coord != "" {
		return aircraft.Coord
	}
	return aircraft.PatrolCoord
}

// visibleAirTaskFaction 判断 observer 能否看到这一支编队。
func visibleAirTaskFaction(state State, observer string, source Aircraft) bool {
	aircraft := source.Core()
	if aircraft == nil || observer == "" || aircraft.Faction == observer {
		return false
	}
	if state.AirContacts[observer] != nil && state.AirContacts[observer][aircraft.TaskID] != nil {
		return true
	}
	return false
}

// rollRadarDetectionAt 让 observer 的舰船与机场雷达对 coord 处、共 count 架未脱离的敌方编队
// 做一次探测判定：每部雷达各自按 detectionChance 掷一次，任一成功即发现。
func rollRadarDetectionAt(state *State, observer, coord string, count int) (bool, string) {
	if state == nil || observer == "" || coord == "" {
		return false, ""
	}
	for _, id := range sortedUnitIDs(state.Units) {
		ship := state.Units[id]
		if ship.Faction != observer {
			continue
		}
		hasRadar := ship.Card.AirRadar && !EnsureDamage(ship).AirRadarDisabled
		chance := detectionChance(*state, radarDetectionChance(*state, ship, Distance(ship.Coord, coord)), hasRadar, count, coord)
		if chance <= 0 {
			continue
		}
		if probabilityRoll(&state.RNGState) <= chance {
			return true, ship.Name
		}
	}
	airfieldIDs := make([]string, 0, len(state.Airfields))
	for id := range state.Airfields {
		airfieldIDs = append(airfieldIDs, id)
	}
	sort.Strings(airfieldIDs)
	for _, id := range airfieldIDs {
		airfield := state.Airfields[id]
		if airfield == nil || airfield.Faction != observer {
			continue
		}
		// 机场用自己的雷达表（美军 100/80/60/40/20，日军 80/60/40/20/0），
		// 没装雷达就只走"1 hex 内 30%"那一行，并且吃天气惩罚。
		distance := Distance(airfield.Coord, coord)
		base := airfieldRadarChance(*state, airfield.Faction, distance)
		if !airfield.Radar {
			base = noRadarChance(distance)
		}
		chance := detectionChance(*state, base, airfield.Radar, count, coord)
		if chance <= 0 {
			continue
		}
		if probabilityRoll(&state.RNGState) <= chance {
			return true, airfield.Name
		}
	}
	return false, ""
}

// detectAirTaskByRadar 让 observer 的舰船与机场雷达对敌方编队做一次发现判定。
// 雷达设备判定沿用 radarDetectionChance 的距离表（规则书 707–722 行）。
func detectAirTaskByRadar(state *State, observer string, source Aircraft) []EngineEvent {
	aircraft := source.Core()
	if aircraft == nil || aircraft.Faction == observer {
		return nil
	}
	if airVisibilityFogEnabled(*state) && aircraft.Returning {
		return nil
	}
	coord := taskCoordOf(source)
	if coord == "" {
		return nil
	}
	count := 0
	forEachTaskAircraft(state, aircraft.TaskID, func(member Aircraft) {
		if airborne(member) && !member.Core().Returning {
			count++
		}
	})
	detected, detectorName := rollRadarDetectionAt(state, observer, coord, count)
	if !detected {
		return nil
	}
	before := visibleAirTaskFaction(*state, observer, source)
	revealAirTask(state, observer, source, "radar")
	if !before {
		contact := state.AirContacts[observer][aircraft.TaskID]
		label := "飞行编队"
		if airVisibilityFogEnabled(*state) && contact != nil {
			label = airSizeBandLabel(contact.SizeBand)
		}
		return []EngineEvent{{Type: "air_contact", Audience: observer, Text: fmt.Sprintf("%s雷达发现敌方%s：%s", detectorName, label, coord)}}
	}
	return nil
}

// airVisibilityFactor 是来袭编队规模对雷达发现率的系数（规则书 11.3）：
// 单机只有表值的 10%，每多一架吃掉剩余差距的 5%，渐近表值的 85%。
func airVisibilityFactor(count int) float64 {
	if count < 1 {
		count = 1
	}
	return 0.1 + 0.75*(1-math.Pow(0.95, float64(count-1)))
}

// detectionChance 把探测表值乘上来袭编队规模和敌机所在格的天气。
// 有雷达的单位：晴 1、多云 0.5、降雨 0.25、风暴 0.25；没有雷达的：晴 1、多云 0.5、降雨 0.25、风暴 0.1。
func detectionChance(state State, base float64, hasRadar bool, count int, coord string) float64 {
	chance := base * airVisibilityFactor(count)
	if hasRadar {
		return applyRadarWeatherToDetection(chance, weatherAt(state.Map, coord))
	}
	return applyWeatherToDetection(chance, weatherAt(state.Map, coord))
}

// applyWeatherToDetection 给未装备雷达的观察者套天气惩罚。
func applyWeatherToDetection(chance float64, weather string) float64 {
	switch weather {
	case "cloud":
		return chance * 0.5
	case "rain":
		return chance * 0.25
	case "storm":
		return chance * 0.1
	}
	return chance
}

// applyRadarWeatherToDetection 给装备雷达的观察者套天气惩罚：雷达受降雨影响，风暴不再额外减弱。
func applyRadarWeatherToDetection(chance float64, weather string) float64 {
	switch weather {
	case "cloud":
		return chance * 0.5
	case "rain", "storm":
		return chance * 0.25
	}
	return chance
}

// refreshKnownAirContacts 刷新已有接触（在 DisableAirCombatFog=true 时保留旧的持续跟踪；
// 默认迷雾模式下只清理已降落/已脱离返航的接触）。
func refreshKnownAirContacts(state *State) {
	fogOn := airVisibilityFogEnabled(*state)
	for observer, contacts := range state.AirContacts {
		for taskID, contact := range contacts {
			count := 0
			var leader Aircraft
			forEachTaskAircraft(state, taskID, func(source Aircraft) {
				member := source.Core()
				if member.Faction != contact.Faction || !airborne(source) {
					return
				}
				if fogOn && member.Returning {
					return
				}
				count++
				if leader == nil {
					leader = source
				}
			})
			if leader == nil || count == 0 {
				delete(contacts, taskID)
				continue
			}
			if !fogOn {
				revealAirTask(state, observer, leader, contact.DetectedBy)
				continue
			}
			// 迷雾模式下只有当回合刚接敌、或仍在探测范围内的编队才会刷新，其余直接移除。
			eng := state.AirCAPEngagements[observer][taskID]
			if eng != nil && eng.Turn == state.Turn {
				revealAirTask(state, observer, leader, "cap")
				continue
			}
			delete(contacts, taskID)
		}
		if len(contacts) == 0 {
			delete(state.AirContacts, observer)
		}
	}
}

func activeObservers(state State) []string {
	observers := map[string]bool{}
	for faction := range state.Doctrines {
		observers[faction] = true
	}
	for _, unit := range state.Units {
		if unit.Faction != "" {
			observers[unit.Faction] = true
		}
	}
	out := make([]string, 0, len(observers))
	for faction := range observers {
		out = append(out, faction)
	}
	sort.Strings(out)
	return out
}

// resolveAirVisibility 每回合刷新敌方编队的可见性：
//   - 默认迷雾模式：按本回合实时探测（CAP 接敌 / 雷达 / 侦察扇面 / 空中目视）重建可见列表，
//     脱离返航（Returning=true）的敌机与离开探测范围的编队不再可见、不再持续跟踪。
//   - DisableAirCombatFog 模式：保留旧的首次发现后持续跟踪行为。
func resolveAirVisibility(state *State) []EngineEvent {
	if !airVisibilityFogEnabled(*state) {
		return resolveAirVisibilityLegacy(state)
	}
	pruneExpiredCAPEngagements(state)
	events := []EngineEvent{}
	prevContacts := state.AirContacts
	state.AirContacts = map[string]map[string]*AirContact{}

	observers := activeObservers(*state)
	coverage := map[string]map[string]bool{}

	// 按 TaskID 汇总本回合仍在空中且未脱离返航的编队代表，确保每个编队每回合只做一次雷达判定。
	type taskEntry struct {
		leader  Aircraft
		members []Aircraft
	}
	taskOrder := []string{}
	tasks := map[string]*taskEntry{}
	forEachAircraft(state, func(source Aircraft) {
		aircraft := source.Core()
		if !airborne(source) || aircraft.TaskID == "" || aircraft.Returning {
			return
		}
		entry := tasks[aircraft.TaskID]
		if entry == nil {
			entry = &taskEntry{leader: source}
			tasks[aircraft.TaskID] = entry
			taskOrder = append(taskOrder, aircraft.TaskID)
		}
		entry.members = append(entry.members, source)
	})

	for _, taskID := range taskOrder {
		entry := tasks[taskID]
		leader := entry.leader
		aircraft := leader.Core()
		coord := taskCoordOf(leader)
		if coord == "" {
			continue
		}
		for _, observer := range observers {
			if observer == aircraft.Faction {
				continue
			}
			wasVisible := prevContacts != nil && prevContacts[observer] != nil && prevContacts[observer][taskID] != nil

			// 1) 本回合 CAP 已接敌：直接判明机型与迎战规模（仅限仍未脱离的编队）。
			if eng := state.AirCAPEngagements[observer][taskID]; eng != nil && eng.Turn == state.Turn {
				revealAirTask(state, observer, leader, "cap")
				continue
			}

			// 2) 本回合雷达实时探测（每个编队每回合判定一次）。
			if detected, detectorName := rollRadarDetectionAt(state, observer, coord, len(entry.members)); detected {
				revealAirTask(state, observer, leader, "radar")
				if !wasVisible {
					if contact := state.AirContacts[observer][taskID]; contact != nil {
						events = append(events, EngineEvent{
							Type:     "air_contact",
							Audience: observer,
							Text:     fmt.Sprintf("%s雷达发现敌方%s：%s", detectorName, airSizeBandLabel(contact.SizeBand), coord),
						})
					}
				}
				continue
			}

			// 3) 本回合侦察机扇面扫过。
			covered := coverage[observer]
			if covered == nil {
				covered = reconCoveredCells(*state, observer)
				coverage[observer] = covered
			}
			reconHit := false
			for _, member := range entry.members {
				if covered[taskCoordOf(member)] {
					reconHit = true
					break
				}
			}
			if reconHit {
				revealAirTask(state, observer, leader, "recon")
				if !wasVisible {
					if contact := state.AirContacts[observer][taskID]; contact != nil {
						events = append(events, EngineEvent{
							Type:     "air_contact",
							Audience: observer,
							Text:     fmt.Sprintf("侦察机发现敌方%s：%s", airSizeBandLabel(contact.SizeBand), coord),
						})
					}
				}
				continue
			}

			// 4) 本回合空中目视接触（双方编队同格或相邻）。
			visualHit := false
			for _, member := range entry.members {
				if visualContact(*state, observer, member) {
					visualHit = true
					break
				}
			}
			if visualHit {
				revealAirTask(state, observer, leader, "visual")
				if !wasVisible {
					if contact := state.AirContacts[observer][taskID]; contact != nil {
						events = append(events, EngineEvent{
							Type:     "air_contact",
							Audience: observer,
							Text:     fmt.Sprintf("目视发现敌方%s：%s", airSizeBandLabel(contact.SizeBand), coord),
						})
					}
				}
			}
		}
	}
	return events
}

func resolveAirVisibilityLegacy(state *State) []EngineEvent {
	events := []EngineEvent{}
	refreshKnownAirContacts(state)
	observers := activeObservers(*state)
	coverage := map[string]map[string]bool{}
	radarChecked := map[string]bool{}
	forEachAircraft(state, func(source Aircraft) {
		aircraft := source.Core()
		if !airborne(source) || aircraft.TaskID == "" {
			return
		}
		lead := !radarChecked[aircraft.TaskID]
		radarChecked[aircraft.TaskID] = true
		for _, observer := range observers {
			if observer == aircraft.Faction {
				continue
			}
			if lead && !visibleAirTaskFaction(*state, observer, source) {
				events = append(events, detectAirTaskByRadar(state, observer, source)...)
			}
			covered := coverage[observer]
			if covered == nil {
				covered = reconCoveredCells(*state, observer)
				coverage[observer] = covered
			}
			if covered[taskCoordOf(source)] {
				before := visibleAirTaskFaction(*state, observer, source)
				revealAirTask(state, observer, source, "recon")
				if !before {
					events = append(events, EngineEvent{Type: "air_contact", Audience: observer, Text: "侦察机发现敌方飞行编队：" + taskCoordOf(source)})
				}
			}
			if visualContact(*state, observer, source) {
				before := visibleAirTaskFaction(*state, observer, source)
				revealAirTask(state, observer, source, "visual")
				if !before {
					events = append(events, EngineEvent{Type: "air_contact", Audience: observer, Text: "目视发现敌方飞行编队：" + taskCoordOf(source)})
				}
			}
		}
	})
	return events
}

// reconCoveredCells 返回 observer 本回合所有侦察机真正扫过的格子。
//
// 只能算扇面，不能算"以顶点为圆心、半径等于已飞距离的整圆"：
// 以前第二段判定是 Distance(origin, coord) <= ReconDistance，等于一架往东飞的
// 侦察机把西边同样远的空域也照亮了——敌方编队隔着十几个 hex 被发现，
// 还找不到是谁看见的。判断要跟规则一致：只有航向扇面内、飞过的距离圈以内才算。
func reconCoveredCells(state State, observer string) map[string]bool {
	covered := map[string]bool{}
	forEachAircraft(&state, func(source Aircraft) {
		aircraft := source.Core()
		if aircraft.Faction != observer || aircraft.Status != "recon" {
			return
		}
		origin := aircraft.OriginCoord
		current := aircraft.Coord
		if origin == "" || current == "" {
			return
		}
		// 这一回合正在判定的那一圈（含向前一格），和 UI 上高亮的搜索带是同一块。
		for _, cell := range ReconScannedRingHexes(state.Map, origin, current, aircraft.Heading, aircraft.SectorWidth, aircraft.ReconRadius) {
			covered[cell] = true
		}
		// 已经飞过的整块扇面：半径取已飞距离，但仍受航向和扇面限制。
		radius := aircraft.ReconDistance
		if radius > aircraft.ReconRadius {
			radius = aircraft.ReconRadius
		}
		if radius > 0 {
			for _, cell := range ReconScanBandHexes(state.Map, origin, aircraft.Heading, aircraft.SectorWidth, radius) {
				covered[cell] = true
			}
		}
	})
	return covered
}

// visualContact 判断 observer 的某支编队是否与目标编队同格或相邻。
func visualContact(state State, observer string, source Aircraft) bool {
	target := taskCoordOf(source)
	if target == "" {
		return false
	}
	found := false
	forEachAircraft(&state, func(other Aircraft) {
		if found || other.Core().Faction != observer || !airborne(other) {
			return
		}
		coord := taskCoordOf(other)
		if coord != "" && Distance(coord, target) <= 1 {
			found = true
		}
	})
	return found
}

// publicAirContactID 给玩家一个稳定编号，不暴露内部任务类型或所属舰队。
func publicAirContactID(state State, observer, taskID string) string {
	seed := state.AirContactSeed
	if seed == 0 {
		seed = 0x6c8e9cf570932bd5
	}
	digest := sha256.Sum256([]byte(fmt.Sprintf("%d|%s|%s", seed, observer, taskID)))
	return fmt.Sprintf("air-contact-%x", digest[:8])
}

// VisibleEnemyAir 返回 observer 已发现的敌方飞行编队（深拷贝切片，保持值快照语义）。
func VisibleEnemyAir(state State, observer string) []AirContact {
	result := []AirContact{}
	contacts := state.AirContacts[observer]
	if len(contacts) == 0 {
		return result
	}
	ids := make([]string, 0, len(contacts))
	for id := range contacts {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	fogOn := airVisibilityFogEnabled(state)
	for _, id := range ids {
		contact := contacts[id]
		if contact == nil || contact.Coord == "" {
			continue
		}
		if contact.Count == 0 && contact.SizeBand == "" {
			continue
		}
		copied := *contact
		copied.Models = cloneStrings(contact.Models)
		copied.Pictures = cloneStrings(contact.Pictures)
		if copied.SizeBand == "" && copied.Count > 0 {
			copied.SizeBand = airSizeBand(copied.Count)
		}
		if fogOn {
			copied.TaskID = publicAirContactID(state, observer, id)
			copied.TargetCoord = ""
			copied.Kind = ""
			copied.Returning = false
			copied.AttackHolding = false
			if !copied.Identified {
				copied.Count = 0
				copied.Models = nil
				copied.Pictures = nil
			}
		}
		result = append(result, copied)
	}
	return result
}
