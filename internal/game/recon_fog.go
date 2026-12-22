package game

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// —— Phase 4：侦察初报误报与补充侦察复核 ——

// ReconSource 描述本次发现/刷新的观测来源，用于区分单机初报与多源/跨回合复核。
type ReconSource struct {
	ObserverID string
	Kind       string // "air_recon" | "tracking" | "surface_recon" | "visual" | "strike" | "expose"
	Skill      string
	DirectMax  bool
	AllowBDA   bool
}

func reconMisidentEnabled(state State) bool {
	return !state.Fog.DisableReconMisident
}

func realShipTypes(members []Unit) []string {
	types := make([]string, 0, len(members))
	for _, m := range members {
		types = append(types, m.Type)
	}
	return types
}

func formatTypeSummary(types []string) string {
	if len(types) == 0 {
		return "未知编成"
	}
	counts := map[string]int{}
	for _, t := range types {
		if t == "" {
			t = "未知"
		}
		counts[t]++
	}
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if shipTypeRank(keys[i]) == shipTypeRank(keys[j]) {
			return keys[i] < keys[j]
		}
		return shipTypeRank(keys[i]) < shipTypeRank(keys[j])
	})
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%d×%s", counts[k], k))
	}
	return strings.Join(parts, "、")
}

// reconMisidentChance 计算未复核初报发生舰型误判的单舰概率（%）。
func reconMisidentChance(state State, coord string, skill string) float64 {
	chance := 18.0
	switch NormalizePilotSkill(skill) {
	case PilotRookie:
		chance += 12
	case PilotVeteran:
		chance -= 8
	case PilotAce:
		chance -= 12
	}
	switch weatherAt(state.Map, coord) {
	case "cloud":
		chance += 8
	case "rain", "storm":
		chance += 18
	}
	if state.Night {
		chance += 15
	}
	if chance < 4 {
		chance = 4
	}
	if chance > 45 {
		chance = 45
	}
	return chance
}

// confuseShipType 按史实太平洋海战典型误判矩阵混淆单个舰种（如油船/运输船误认为航母，重巡误认为战列舰）。
func confuseShipType(state *State, realType string) string {
	roll := probabilityRoll(&state.RNGState)
	switch realType {
	case "TRS":
		if roll < 35 {
			return "CVE"
		}
		if roll < 55 {
			return "CVL"
		}
		if roll < 70 {
			return "CV"
		}
		return "DD"
	case "CVE":
		if roll < 65 {
			return "CV"
		}
		return "TRS"
	case "CVL":
		if roll < 70 {
			return "CV"
		}
		return "CVE"
	case "CV":
		if roll < 60 {
			return "CVL"
		}
		return "BB"
	case "CA":
		if roll < 35 {
			return "BB"
		}
		if roll < 60 {
			return "BC"
		}
		return "CL"
	case "BC":
		if roll < 70 {
			return "BB"
		}
		return "CA"
	case "BB":
		if roll < 70 {
			return "CA"
		}
		return "CV"
	case "CL":
		if roll < 55 {
			return "CA"
		}
		return "DD"
	case "DD":
		if roll < 65 {
			return "CL"
		}
		return "TRS"
	default:
		return realType
	}
}

// applyReconObservationFog 在更新 FleetContact 后应用 Phase 4 初报误报与补充侦察复核逻辑。
// 返回需要播报的修正战报事件（仅 observer 可见）。
func applyReconObservationFog(state *State, observer string, contact *FleetContact, members []Unit, src ReconSource) []EngineEvent {
	if state == nil || contact == nil || len(members) == 0 {
		return nil
	}
	realTypes := realShipTypes(members)
	turn := state.Turn
	if turn <= 0 {
		turn = 1
	}

	// 记录独立观测来源与次数。
	isNewReport := contact.ReportCount == 0 ||
		(src.ObserverID != "" && src.ObserverID != contact.LastObserverID) ||
		(turn > contact.LastObserverTurn)
	if isNewReport {
		contact.ReportCount++
	}
	prevObserver := contact.LastObserverID
	prevTurn := contact.LastObserverTurn
	if src.ObserverID != "" {
		contact.LastObserverID = src.ObserverID
	}
	contact.LastObserverTurn = turn
	contact.ObservedTurn = turn

	if !reconMisidentEnabled(*state) {
		contact.Confirmed = true
		contact.ReportedCount = len(members)
		contact.ReportedTypes = realTypes
		contact.Misidentified = false
		return nil
	}

	// 复核条件：达到 4 级 / 直接接敌暴露 / 第二来源补充侦察 / 跨回合持续跟踪复核。
	wasConfirmed := contact.Confirmed
	wasMisidentified := contact.Misidentified
	prevReportedCount := contact.ReportedCount
	prevReportedTypes := append([]string(nil), contact.ReportedTypes...)

	verifiedBySecondSource := prevObserver != "" && src.ObserverID != "" && src.ObserverID != prevObserver
	verifiedByFollowUpTurn := prevTurn > 0 && turn > prevTurn && contact.ReportCount >= 2
	if contact.Level >= intelMaxLevel || src.DirectMax || src.Kind == "visual" || verifiedBySecondSource || verifiedByFollowUpTurn {
		contact.Confirmed = true
	}

	if contact.Confirmed {
		contact.ReportedCount = len(members)
		contact.ReportedTypes = realTypes
		contact.Misidentified = false
		if !wasConfirmed && wasMisidentified {
			oldDesc := fmt.Sprintf("%d艘", prevReportedCount)
			if len(prevReportedTypes) > 0 {
				oldDesc = fmt.Sprintf("%d艘（%s）", prevReportedCount, formatTypeSummary(prevReportedTypes))
			}
			return []EngineEvent{{
				Type:     "recon_corrected",
				Audience: observer,
				Text:     fmt.Sprintf("补充侦察复核修正%s敌舰队情报：此前初报%s有误，实为%d艘（%s）", contact.Coord, oldDesc, len(members), formatTypeSummary(realTypes)),
			}}
		}
		return nil
	}

	// 仍是单机初报（Confirmed == false，等级 1–3）：生成并冻结初报认知直到复核。
	if contact.Level <= 1 {
		contact.ReportedCount = len(members)
		contact.ReportedTypes = nil
		return nil
	}

	if contact.Level == 2 {
		if contact.ReportedCount <= 0 {
			delta := int(math.Round(float64(len(members)) * 0.30))
			if delta < 1 {
				delta = 1
			}
			reported := len(members)
			roll := probabilityRoll(&state.RNGState)
			if roll < 32 {
				reported += delta
			} else if roll < 58 {
				reported -= delta
			}
			if reported < 1 {
				reported = 1
			}
			contact.ReportedCount = reported
			contact.Misidentified = reported != len(members)
		}
		return nil
	}

	// Level == 3 未复核初报：生成带舰型混淆与轻微数量浮动的报告。
	if len(contact.ReportedTypes) == 0 {
		chance := reconMisidentChance(*state, members[0].Coord, src.Skill)
		reportedTypes := make([]string, 0, len(members))
		changed := false
		for _, m := range members {
			t := m.Type
			if probabilityRoll(&state.RNGState) < chance {
				confused := confuseShipType(state, m.Type)
				if confused != m.Type {
					t = confused
					changed = true
				}
			}
			reportedTypes = append(reportedTypes, t)
		}
		// 数量小概率 ±1 偏差（35%）。
		countRoll := probabilityRoll(&state.RNGState)
		if countRoll < 20 && len(reportedTypes) > 0 {
			extra := reportedTypes[len(reportedTypes)-1]
			reportedTypes = append(reportedTypes, extra)
			changed = true
		} else if countRoll < 35 && len(reportedTypes) > 1 {
			reportedTypes = reportedTypes[:len(reportedTypes)-1]
			changed = true
		}
		contact.ReportedTypes = reportedTypes
		contact.ReportedCount = len(reportedTypes)
		contact.Misidentified = changed || contact.ReportedCount != len(members)
	}
	return nil
}

// contactReportedCount 返回面向玩家展示的舰数（1-3 级未复核用 ReportedCount，复核/4 级用真实 Count）。
func contactReportedCount(contact FleetContact) int {
	if contact.Level < intelMaxLevel && !contact.Confirmed && contact.ReportedCount > 0 {
		return contact.ReportedCount
	}
	return contact.Count
}

// contactReportedTypes 返回面向玩家展示的 3 级舰种列表。
func contactReportedTypes(contact FleetContact) []string {
	if contact.Level < intelMaxLevel && !contact.Confirmed && len(contact.ReportedTypes) > 0 {
		return contact.ReportedTypes
	}
	types := make([]string, 0, len(contact.Members))
	for _, m := range contact.Members {
		types = append(types, m.Type)
	}
	return types
}

// clearPhantomContactsAt 当侦察机或水面舰复查某片海域时，解除落在该区域内的 1 级虚警。
func clearPhantomContactsAt(state *State, observer string, coords []string) []EngineEvent {
	if state == nil || observer == "" || len(coords) == 0 || len(state.Contacts[observer]) == 0 {
		return nil
	}
	inside := make(map[string]bool, len(coords))
	for _, c := range coords {
		inside[c] = true
	}
	ids := make([]string, 0)
	for id, contact := range state.Contacts[observer] {
		if contact != nil && contact.IsPhantom && (inside[contact.Coord] || inside[contact.DisplayCoord]) {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	events := []EngineEvent{}
	for _, id := range ids {
		contact := state.Contacts[observer][id]
		coord := contact.DisplayCoord
		if coord == "" {
			coord = contact.Coord
		}
		delete(state.Contacts[observer], id)
		delete(state.IntelStaleTurns, observer+"|"+id)
		events = append(events, EngineEvent{
			Type:     "recon_false_alarm",
			Audience: observer,
			Text:     fmt.Sprintf("补充侦察复查%s海域未发现目标，此前1级不明舰影确认为虚警", coord),
		})
	}
	return events
}

// maybeSpawnPhantomContact 在恶劣天气或远圈（ring >= 10）搜索未发现真实敌舰时，
// 以极低概率（4%，且同阵营全图至多 1 个）生成短暂存在的 1 级未证实舰影。
func maybeSpawnPhantomContact(state *State, observer, model string, coords []string, ring int) []EngineEvent {
	if state == nil || observer == "" || len(coords) == 0 || !reconMisidentEnabled(*state) {
		return nil
	}
	for _, existing := range state.Contacts[observer] {
		if existing != nil && existing.IsPhantom {
			return nil
		}
	}
	candidates := make([]string, 0)
	for _, c := range coords {
		if !inBounds(state.Map, c) || terrainAt(state.Map, c) != TerrainWater {
			continue
		}
		w := weatherAt(state.Map, c)
		if w == "rain" || w == "storm" || ring >= 10 {
			candidates = append(candidates, c)
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	if probabilityRoll(&state.RNGState) >= 4.0 {
		return nil
	}
	sort.Strings(candidates)
	pick := candidates[int(nextUint64(&state.RNGState)%uint64(len(candidates)))]
	turn := state.Turn
	if turn <= 0 {
		turn = 1
	}
	if state.Contacts == nil {
		state.Contacts = map[string]map[string]*FleetContact{}
	}
	if state.Contacts[observer] == nil {
		state.Contacts[observer] = map[string]*FleetContact{}
	}
	fleetID := fmt.Sprintf("phantom-%s-%d-%s", observer, turn, pick)
	contact := &FleetContact{
		FleetID:       fleetID,
		Faction:       OppositeFaction(observer),
		Level:         1,
		Coord:         pick,
		DisplayCoord:  pick,
		Heading:       "NE",
		Count:         1,
		ReportedCount: 1,
		ObservedTurn:  turn,
		Confirmed:     false,
		ReportCount:   1,
		IsPhantom:     true,
		ExpiresTurn:   turn + 4,
	}
	assignPublicFleetContactID(state, observer, contact)
	state.Contacts[observer][fleetID] = contact
	if state.IntelFresh == nil {
		state.IntelFresh = map[string]bool{}
	}
	state.IntelFresh[observer+"|"+fleetID] = true
	return []EngineEvent{{
		Type:     "recon_contact",
		Audience: observer,
		Text:     fmt.Sprintf("%s在%s海域疑见不明舰影（1级初报·未证实，需补充侦察复核）", model, pick),
	}}
}
