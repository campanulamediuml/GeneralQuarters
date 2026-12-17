package game

import (
	"fmt"
	"math"
	"sort"
)

// —— 舰队侦查（规则书 575–585 行）——
//
// 水面舰队每回合对周围 1 hex 内的每个敌方舰队各掷一次，成功则情报等级 +1。
// 1 hex 内同时存在自动目视接触与舰队侦察判定，但同一回合合计最多提升 1 级；
// 对海搜索雷达提供相应的发现率加成。
//
// 判定顺序按舰队 ID 排序，保证同种子两局事件顺序一致。

// surfaceReconChance 计算一次舰队侦查的成功率。observer 是侦查方的水面舰队（机场侦查时为空），
// target 是被侦查的敌方舰队。
func surfaceReconChance(state State, observer, target []Unit) float64 {
	chance := 50.0
	// 美军水面瞭望/雷达体系侦察基础值 +10%；observer 为空时（机场雷达）由调用方补。
	if len(observer) > 0 {
		chance += rulesFor(state, observer[0].Faction).ReconBaseBonus
	}
	if len(target) > 0 {
		// 天气按目标上空的 hex 判定：雾里找船和被找是同一件事。
		switch weatherAt(state.Map, target[0].Coord) {
		case "cloud":
			chance -= 10
		case "rain":
			chance -= 15
		case "storm":
			chance -= 20
		}
	}
	if state.Night {
		chance -= 10
	}
	if hasSurfaceRadar(observer) {
		chance += 20
	}
	// 己方舰队船只每艘 +1%：编队越大，警戒面越宽。
	chance += float64(len(observer))
	for _, unit := range target {
		if isCapitalShip(unit.Type) {
			chance += 2
		} else {
			chance++
		}
		if unit.Damage == nil {
			continue
		}
		if unit.Damage.OilLeak {
			chance += 10
		}
		if unit.Damage.Fire != "" {
			chance += 20
		}
	}
	// 天气只按档扣点，不再乘系数：这个额外的 ×0.5/×0.35/×0.2 只给航空侦察，
	// 水面舰队的瞭望和雷达在同一片云底下不会同样"瞎掉"。
	return math.Max(0, math.Min(100, chance))
}

func fleetGroups(state *State) map[string][]Unit {
	groups := map[string][]Unit{}
	for _, unit := range state.Units {
		key := FleetKey(unit)
		groups[key] = append(groups[key], *unit)
	}
	for key := range groups {
		members := groups[key]
		sort.Slice(members, func(i, j int) bool { return members[i].ID < members[j].ID })
		groups[key] = members
	}
	return groups
}

func resolveSurfaceRecon(state *State) []EngineEvent {
	events := []EngineEvent{}
	groups := fleetGroups(state)
	ids := sortedFleetIDs(groups)
	for _, observerID := range ids {
		observer := groups[observerID]
		if len(observer) == 0 {
			continue
		}
		faction := observer[0].Faction
		for _, targetID := range ids {
			if targetID == observerID {
				continue
			}
			target := groups[targetID]
			if len(target) == 0 || target[0].Faction == faction {
				continue
			}
			// 只管相邻一圈；自动目视与本次侦察命中仍受每回合最多 +1 级限制。
			if Distance(observer[0].Coord, target[0].Coord) != 1 {
				continue
			}
			chance := surfaceReconChance(*state, observer, target)
			roll := probabilityRoll(&state.RNGState)
			if roll >= chance {
				// 失败不写日志：相邻舰队每回合都要掷一次，写出来会淹没真正的事件。
				continue
			}
			level, fogEvents := recordContactWithSource(state, faction, targetID, target, ReconSource{
				ObserverID: observerID,
				Kind:       "surface_recon",
				Skill:      PilotRegular,
				AllowBDA:   true,
			})
			reportedCount := len(target)
			if c := state.Contacts[faction][targetID]; c != nil {
				reportedCount = contactReportedCount(*c)
			}
			targetLabel := "敌方舰队"
			if level >= intelMaxLevel {
				targetLabel = target[0].FleetName
			}
			events = append(events, EngineEvent{Type: "surface_recon", Audience: faction, Text: fmt.Sprintf("舰队侦查发现%s在%s（%d艘），情报等级升至%d（成功率%.1f%%，判定%.1f）", targetLabel, target[0].Coord, reportedCount, level, chance, roll)})
			events = append(events, fogEvents...)
		}
		// 水面舰队顺带检查本格与相邻 1 hex 内的沉船残骸、虚警与敌方机场（近距目视可更新机场 BDA）。
		nearbyCoords := []string{observer[0].Coord}
		for _, n := range Neighbors(observer[0].Coord) {
			if inBounds(state.Map, n) {
				nearbyCoords = append(nearbyCoords, n)
			}
		}
		events = append(events, clearPhantomContactsAt(state, faction, nearbyCoords)...)
		events = append(events, observeWreckagesAt(state, faction, nearbyCoords, true)...)
		for _, id := range sortedAirfieldIDs(*state) {
			af := state.Airfields[id]
			if af == nil || af.Faction == faction || Distance(observer[0].Coord, af.Coord) > visualContactRange {
				continue
			}
			if bdaEvents := refreshAirfieldContactBDA(state, faction, af, "近距目视"); len(bdaEvents) > 0 {
				events = append(events, bdaEvents...)
			}
		}
	}
	// 机场侦查（规则书 575 行）：机场必须装备对海搜索雷达才能做这项工作。
	// 按机场 ID 排序遍历：每个机场都要掷一次骰，map 顺序会让 RNG 消耗顺序每次不同。
	for _, airfieldID := range sortedAirfieldIDs(*state) {
		airfield := state.Airfields[airfieldID]
		if airfield == nil || !airfield.Radar {
			continue
		}
		for _, targetID := range ids {
			target := groups[targetID]
			if len(target) == 0 || target[0].Faction == airfield.Faction {
				continue
			}
			if Distance(airfield.Coord, target[0].Coord) != 1 {
				continue
			}
			// 机场没有舰船，observer 传空：少掉"己方舰队船只每艘+1%"，但机场已校验装备对海雷达（+20%）
			// 并按机场阵营补上侦察基础加成。
			chance := math.Min(100, surfaceReconChance(*state, nil, target)+20+rulesFor(*state, airfield.Faction).ReconBaseBonus)
			roll := probabilityRoll(&state.RNGState)
			if roll >= chance {
				continue
			}
			level, fogEvents := recordContactWithSource(state, airfield.Faction, targetID, target, ReconSource{
				ObserverID: airfield.ID,
				Kind:       "surface_recon",
				Skill:      PilotRegular,
				AllowBDA:   true,
			})
			reportedCount := len(target)
			if c := state.Contacts[airfield.Faction][targetID]; c != nil {
				reportedCount = contactReportedCount(*c)
			}
			targetLabel := "敌方舰队"
			if level >= intelMaxLevel {
				targetLabel = target[0].FleetName
			}
			events = append(events, EngineEvent{Type: "surface_recon", Audience: airfield.Faction, Text: fmt.Sprintf("%s对海雷达发现%s在%s（%d艘），情报等级升至%d", airfield.Name, targetLabel, target[0].Coord, reportedCount, level)})
			events = append(events, fogEvents...)
		}
	}
	return events
}
