package game

import "fmt"

// —— 任务循环（规则书 188–191 行）——
//
// 规则书 188 行："编入CAP、反潜巡逻、侦查任务的飞机将会自动进行任务循环。"
// 空中掩护按同一套机制循环（用户要求）：在掩护点值班的编队降落后自动重新整备、
// 再次飞回掩护点，直到航程不够、母舰不可用、需要修理或玩家取消。
//
// 规则书 190 行："主动回收的飞机会取消循环任务。"
// 规则书 191 行："点击算子可以让多个算子或本飞机算子开启或关闭自动任务循环。"
//
// 落地时 LandAircraft 会调用 clearAirTask 把航向/扇面/半径/掩护点全部清空，
// 所以循环参数必须在落地之前抄一份到 Cycle* 字段里，否则"再飞一次"只能飞一个空任务。

// cycleKindForStatus 把"在空中的任务状态"映射成循环类型。空串表示这个状态不参与循环。
func cycleKindForStatus(status string) string {
	switch MissionKind(status) {
	case MissionCap:
		return string(MissionCap)
	case MissionCover:
		return string(MissionCover)
	case MissionRecon:
		return string(MissionRecon)
	case MissionASW:
		return string(MissionASW)
	}
	return ""
}

// cyclicTaskKind 判断某类任务是否支持自动循环。
func cyclicTaskKind(kind string) bool {
	switch MissionKind(kind) {
	case MissionCap, MissionCover, MissionASW, MissionRecon:
		return true
	}
	return false
}

// rememberCycleParams 在落地前抄一份循环参数。
// 不动开关：玩家点掉循环之后，落地不能偷偷又把它打开（规则书 191 行），
// 只有重新编任务（configureAirTask）或玩家主动点开才会恢复循环。
func rememberCycleParams(aircraft *AirUnit, kind string) {
	if aircraft == nil || !cyclicTaskKind(kind) {
		return
	}
	aircraft.CycleKind = kind
	aircraft.CycleTaskID = aircraft.TaskID
	aircraft.CycleHeading = aircraft.Heading
	aircraft.CycleSector = aircraft.SectorWidth
	aircraft.CycleTarget = aircraft.TargetCoord
	aircraft.CycleLoadout = aircraft.Loadout
	aircraft.CyclePatrol = aircraft.PatrolCoord
}

// enableTaskCycle 打开循环开关并记住参数（新编任务、玩家点开、无线电改令）。
func enableTaskCycle(aircraft *AirUnit, kind string) {
	if aircraft == nil || !cyclicTaskKind(kind) {
		return
	}
	rememberCycleParams(aircraft, kind)
	aircraft.OnCycle = true
	aircraft.CycleOptOut = false
}

// disarmTaskCycle 关闭循环开关（主动回收、玩家点击取消、循环无法继续）。
func disarmTaskCycle(aircraft *AirUnit) {
	if aircraft == nil {
		return
	}
	aircraft.OnCycle = false
	aircraft.CycleOptOut = true
}

// canRestartCycle 判断这架飞机能否重新开始一轮循环，返回不能继续的原因。
func canRestartCycle(state State, aircraft *AirUnit) (bool, string) {
	carrier := state.Units[aircraft.CarrierID]
	if carrier == nil {
		return false, "母舰已沉没"
	}
	if !AviationAvailable(carrier) {
		return false, "母舰损伤，无法进行航空作业"
	}
	switch aircraft.CycleKind {
	case "cap", "cover":
		if aircraft.Kind != "fighter" {
			return false, "机型不能执行战斗机任务"
		}
	case "asw":
		if aircraft.Kind == "fighter" {
			return false, "战斗机不能执行反潜巡逻"
		}
	case "recon":
		if !canSearch(*aircraft) {
			return false, "机型不能执行搜索"
		}
		if !ValidReconHeading(aircraft.CycleHeading) {
			return false, "没有保存侦察航向，无法重新出动"
		}
		// 半径不可设置、每次都由机型算出来，这里不再拿旧值去比上限——
		// 老任务里存着改规则前的大半径，一比就会把循环判成"航程不够"直接掐掉。
	default:
		return false, "任务类型不支持循环"
	}
	return true, ""
}

// cycleSortieTurns 估算"这一轮循环任务从放飞到达成再飞回来"要几个回合，
// 用来判断天黑前还值不值得放出去。按刚起飞的状态推算，不看当前燃油。
func cycleSortieTurns(state State, aircraft *AirUnit) int {
	if aircraft == nil {
		return 0
	}
	probe := *aircraft
	probe.Status = aircraft.CycleKind
	probe.Coord = aircraft.Coord
	if carrier := state.Units[aircraft.CarrierID]; carrier != nil {
		probe.Coord = carrier.Coord
	}
	probe.ReconDistance = 0
	probe.TrackingFleetID = ""
	// 侦察半径只有"机型上限"这一个来源，落地被 clearAirTask 清成 0 也不用另存一份。
	if aircraft.CycleKind == "recon" && canArmedDiveBomberRecon(state, aircraft.Faction, aircraft.Kind, aircraft.CycleLoadout) {
		probe.Loadout = LoadoutBombTank
	}
	probe.ReconRadius = ReconRadiusFor(state, probe)
	if probe.Status == "cover" {
		probe.TargetCoord = coverCycleTarget(state, aircraft)
	}
	return TurnsToLanded(state, &probe)
}

// restartCycledTask 让已经落回机库的循环算子重新进入整备。
// 返回事件；不能继续时关闭循环并给出一条说明，避免玩家以为它还在自动值班。
func restartCycledTask(state *State, aircraft *AirUnit) []EngineEvent {
	if aircraft == nil || !aircraft.OnCycle || aircraft.Status != "hangar" {
		return nil
	}
	// 损伤/检修的飞机留在机库修，修好之后还能继续循环。
	if aircraft.Damaged || aircraft.Maintenance > 0 {
		return nil
	}
	// 时间窗没开（珊瑚海 04:00 之前 / 19:40 之后）就趴着等，不算失败。
	if !state.ServiceWindowOpen() {
		return nil
	}
	if carrierOnFire(*state, aircraft) {
		return nil
	}
	// 从本回合整备开始，依次预留提升、甲板待命后放飞、至少一回合执勤与返航、
	// 排队着舰以及下降回机库的时间。完整流程排不进今天就留在机库，保留循环但不高频刷提示。
	const preparationAndLoweringTurns = 4
	requiredTurns := preparationAndLoweringTurns + cycleSortieTurns(*state, aircraft)
	if requiredTurns >= turnsUntilNight(*state) {
		return nil
	}
	ok, reason := canRestartCycle(*state, aircraft)
	if !ok {
		disarmTaskCycle(aircraft)
		return []EngineEvent{{Type: "air_cycle_end", Audience: aircraft.Faction, Text: fmt.Sprintf("%s的%s循环结束：%s", aircraft.Model, cycleKindName(aircraft.CycleKind), reason)}}
	}
	carrier := state.Units[aircraft.CarrierID]
	kind := aircraft.CycleKind
	taskID := aircraft.CycleTaskID
	if taskID == "" {
		taskID = newFlightTag(state)
	}
	priority := cycleTaskPriority(state, aircraft, taskID)
	// 重新挂载前先清干净上一轮的任务参数：任务类型和参数在下面按 Cycle* 重设。
	mission := MissionKind(kind)
	clearAirTask(aircraft)
	aircraft.TaskID = taskID
	aircraft.TaskKind = string(mission)
	aircraft.Priority = priority
	aircraft.Status = "service"
	aircraft.ServiceTurns = 0
	aircraft.Returning = false
	aircraft.Engaged = false
	aircraft.Confusion = false
	aircraft.Coord = carrier.Coord
	aircraft.CannotLand = false
	switch mission {
	case MissionCap:
		patrol := aircraft.CyclePatrol
		if patrol == "" {
			patrol = carrier.Coord
		}
		assignCapMission(aircraft, patrol)
	case MissionRecon:
		// 侦察半径不可设置：老存档里可能存着 0 或旧值，一律重置成机型上限。
		assignReconMission(aircraft, aircraft.CycleHeading, aircraft.CycleSector)
		aircraft.ReconDistance = 0
		aircraft.OriginCoord = carrier.Coord
		aircraft.TrackingFleetID = ""
	case MissionCover:
		assignCoverMission(aircraft, coverCycleTarget(*state, aircraft))
		aircraft.CycleTarget = aircraft.TargetCoord
		bindCoverTarget(*state, &aircraft.AircraftState, aircraft.TargetCoord, aircraft.CoverFleetID)
	case MissionASW:
		assignAswMission(aircraft, carrier.Coord)
	}
	if mission == MissionRecon && canArmedDiveBomberRecon(*state, aircraft.Faction, aircraft.Kind, aircraft.CycleLoadout) {
		applyLoadoutChoice(aircraft, LoadoutBombTank)
		aircraft.LoadoutManual = true
		aircraft.ReconRadius = ReconRadiusFor(*state, *aircraft)
	} else {
		applyLoadout(*state, aircraft)
	}
	return []EngineEvent{{Type: "air_cycle_restart", Audience: aircraft.Faction, Text: fmt.Sprintf("%s完成上一轮%s任务，重新进入机库整备准备再次出动", aircraft.Model, cycleKindName(kind))}}
}

// cycleTaskPriority 取循环任务新一轮的优先级：沿用同组其他成员或侦察模板的，否则排到队尾。
func cycleTaskPriority(state *State, aircraft *AirUnit, taskID string) int {
	priority := nextAirTaskPriority(state, taskFleetKey(*state, aircraft))
	if members := taskAircraft(*state, taskID); len(members) > 0 && members[0].Priority > 0 {
		priority = members[0].Priority
	} else if template := state.ReconTasks[taskID]; template != nil && template.Priority > 0 {
		priority = template.Priority
	}
	return priority
}

// —— 甲板循环（美军甲板热加油）——
//
// 美军舰载机的 CAP／空中掩护／侦察循环不回机库：着舰后留在甲板上，下一回合原地热加油整备，
// 再下一回合直接再次放飞。日军以及美军的反潜循环照旧下降回机库，走完整的机库整备流程。

// deckCyclePrepTurns 是甲板循环从开始甲板整备到再次放飞占的回合数：甲板整备 1 回合、放飞 1 回合。
const deckCyclePrepTurns = 2

// deckCycleKind 判断这类循环任务能不能留在甲板上热加油整备。
func deckCycleKind(kind string) bool {
	return kind == string(MissionCap) || kind == string(MissionCover) || kind == string(MissionRecon)
}

// markDeckCycleLanding 在循环算子着舰时记下"留在甲板上"的意向。
// 只是意向：甲板腾不出位置、来不及再飞一轮时由 scheduleDeckCycle 撤回。
func markDeckCycleLanding(state State, aircraft *AirUnit, kind string) {
	if !aircraft.OnCycle || aircraft.Seaplane || aircraft.Damaged || aircraft.Maintenance > 0 || !deckCycleKind(kind) {
		return
	}
	if rulesFor(state, aircraft.Faction).DeckCycle {
		aircraft.DeckCycle = true
	}
}

// deckCycleViable 判断停在甲板上的循环算子此刻还能不能继续走甲板循环：
// 循环还开着、飞机没受损、母舰能作业、天黑前来得及再飞一轮。
// serviceIn 是距开始甲板整备还有几个回合。
func deckCycleViable(state State, aircraft *AirUnit, serviceIn int) bool {
	if aircraft == nil || !aircraft.DeckCycle || !aircraft.OnCycle || aircraft.Damaged || aircraft.Maintenance > 0 {
		return false
	}
	if !deckCycleKind(aircraft.CycleKind) || !rulesFor(state, aircraft.Faction).DeckCycle {
		return false
	}
	if !state.ServiceWindowOpen() || carrierOnFire(state, aircraft) {
		return false
	}
	if ok, _ := canRestartCycle(state, aircraft); !ok {
		return false
	}
	// 甲板整备、放飞、至少一回合执勤与返航、着舰都得排在入夜之前。
	return serviceIn+deckCyclePrepTurns+cycleSortieTurns(state, aircraft) < turnsUntilNight(state)
}

// scheduleDeckCycle 决定这艘航母甲板上等热加油的循环算子谁留下、谁让位。
// 停着的循环算子可以占满整张甲板，多出来的照常下降回机库；甲板位同时也是打击编队的提升位
// 和返航着舰位，留多少给它们由玩家自己取舍。来不及再飞一轮或母舰不能作业的也在这里撤回。
func scheduleDeckCycle(state State, carrier *Unit) {
	candidates := []*AirUnit{}
	for _, id := range sortedAirUnitIDs(state) {
		aircraft := state.Aircraft[id]
		if aircraft == nil || aircraft.CarrierID != carrier.ID || !aircraft.DeckCycle || airborne(aircraft) {
			continue
		}
		serviceIn := 0
		if aircraft.Status == "recovery" {
			serviceIn = 1
		}
		if !deckCycleViable(state, aircraft, serviceIn) {
			aircraft.DeckCycle = false
			continue
		}
		candidates = append(candidates, aircraft)
	}
	// 上限按真实停机区算：停船扣减和风向压缩的是每回合作业量，不是停机位。
	parking := carrier.Deck.BaseLength
	if parking <= 0 {
		parking = carrier.Deck.Length
	}
	yield := len(candidates) - parking
	for index := 0; index < yield; index++ {
		aircraft := candidates[index]
		aircraft.DeckCycle = false
		if aircraft.Status == "service" {
			aircraft.Status = "recovery"
			aircraft.DeckService = false
			aircraft.ServiceTurns = 0
		}
	}
}

// restartCycledTaskOnDeck 让留在甲板上的循环算子原地开始甲板热加油整备。
// 整备完成的当回合直接再次放飞，不再经过升降机、机库和甲板待命。
func restartCycledTaskOnDeck(state *State, aircraft *AirUnit) []EngineEvent {
	carrier := state.Units[aircraft.CarrierID]
	kind := aircraft.CycleKind
	taskID := aircraft.TaskID
	if taskID == "" {
		taskID = aircraft.CycleTaskID
	}
	if taskID == "" {
		taskID = newFlightTag(state)
	}
	aircraft.TaskID = taskID
	aircraft.TaskKind = kind
	aircraft.Priority = cycleTaskPriority(state, aircraft, taskID)
	aircraft.Status = "service"
	aircraft.DeckService = true
	aircraft.ServiceTurns = 0
	aircraft.Returning = false
	aircraft.Engaged = false
	aircraft.Confusion = false
	aircraft.Coord = carrier.Coord
	aircraft.LandingWait = false
	aircraft.CannotLand = false
	switch MissionKind(kind) {
	case MissionCap:
		patrol := aircraft.CyclePatrol
		if patrol == "" {
			patrol = carrier.Coord
		}
		assignCapMission(aircraft, patrol)
	case MissionCover:
		assignCoverMission(aircraft, coverCycleTarget(*state, aircraft))
		aircraft.CycleTarget = aircraft.TargetCoord
		bindCoverTarget(*state, &aircraft.AircraftState, aircraft.TargetCoord, aircraft.CoverFleetID)
	case MissionRecon:
		assignReconMission(aircraft, aircraft.CycleHeading, aircraft.CycleSector)
		aircraft.ReconDistance = 0
		aircraft.OriginCoord = carrier.Coord
		aircraft.TrackingFleetID = ""
	}
	// 着舰后机上还是上一轮烧剩的油：按任务重新配满；带弹侦察继续保留炸弹和副油箱。
	aircraft.LoadoutManual = false
	aircraft.Armed = false
	if MissionKind(kind) == MissionRecon && canArmedDiveBomberRecon(*state, aircraft.Faction, aircraft.Kind, aircraft.CycleLoadout) {
		applyLoadoutChoice(aircraft, LoadoutBombTank)
		aircraft.LoadoutManual = true
		aircraft.ReconRadius = ReconRadiusFor(*state, *aircraft)
	} else {
		applyLoadout(*state, aircraft)
	}
	return []EngineEvent{{Type: "air_cycle_restart", Audience: aircraft.Faction, Text: fmt.Sprintf("%s留在甲板热加油整备，准备再次执行%s任务", aircraft.Model, cycleKindName(kind))}}
}

// coverCycleTarget 决定空中掩护编队下一轮飞到哪：原掩护舰队还在就继续掩护它（用它现在的位置）；
// 否则退回"离原掩护点最近的友军舰队"，自己舰队排最后；实在没有就守原掩护点。
// 掩护点是一个固定 hex，但舰队会动；直接复用旧 hex 会出现"飞机去掩护一片空海"。
func coverCycleTarget(state State, aircraft *AirUnit) string {
	if coord := friendlyFleetKeyCoord(state, aircraft.Faction, aircraft.CoverFleetID); coord != "" {
		return coord
	}
	own := FleetKey(state.Units[aircraft.CarrierID])
	best := ""
	bestDistance := 0
	seen := map[string]bool{}
	for _, id := range sortedUnitIDs(state.Units) {
		unit := state.Units[id]
		if unit == nil || unit.Faction != aircraft.Faction {
			continue
		}
		key := FleetKey(unit)
		if seen[key] {
			continue
		}
		seen[key] = true
		distance := Distance(aircraft.CycleTarget, unit.Coord)
		if key == own {
			// 自己的舰队排在最后：只有在没有别的舰队可掩护时才拿它当掩护点。
			distance += 1000
		}
		if best == "" || distance < bestDistance {
			best = unit.Coord
			bestDistance = distance
		}
	}
	if best == "" {
		return aircraft.CycleTarget
	}
	return best
}

// cycleEnabledKinds 返回当前阵营里处于循环状态的任务类型集合，只用于面板/测试。
func cycleEnabledKinds(state State, faction string) map[string]int {
	counts := map[string]int{}
	for _, aircraft := range state.Aircraft {
		if aircraft == nil || aircraft.Faction != faction || !aircraft.OnCycle {
			continue
		}
		counts[aircraft.CycleKind]++
	}
	return counts
}
