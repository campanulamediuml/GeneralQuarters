package game

import (
	"fmt"
	"math"
)

// —— 攻击编队的"到点 / 落舰"时间预估 ——
//
// 只服务前端弹窗：玩家把飞机编进攻击编队、点完目标之后，弹窗要告诉他
// "几点能打到""几点能全部落回来"，而不是只靠卡片角上一行红字。
// 这是回合尺度的粗略模型，不参与结算：结算仍由各任务自己的推进代码负责。
//
// 估算链路（与引擎实际推进顺序一致）：
//   整备/提升（还没起飞的）→ 飞向目标（每回合 1–2 hex）→ 抵达后下一回合接敌并空袭
//   → 返航（每回合 1–2 hex）→ 着舰排队（甲板一次只收得下几个，升降机每回合再清几个）。

// etaClock 把"再过 turns 个回合"换算成当天时刻（"HH:MM"）。
// 剧本没有时间线（TurnsPerDay = 0）时返回空串：那种剧本没有"天黑"这回事。
func etaClock(state State, turns int) string {
	if state.TurnsPerDay <= 0 {
		return ""
	}
	if turns < 0 {
		turns = 0
	}
	minutesPerTurn := 1440 / state.TurnsPerDay
	total := int(math.Round(clockAt(state)*60)) + turns*minutesPerTurn
	total = ((total % 1440) + 1440) % 1440
	return fmt.Sprintf("%02d:%02d", total/60, total%60)
}

// carrierLaunchPrep 估算一架舰载机离舰还要几个回合：
// 甲板上的这回合就能走；机库里要 1 回合整备再上一次升降机；整备中的按剩余回合数算。
func carrierLaunchPrep(aircraft *AirUnit) int {
	if aircraft == nil || airborne(aircraft) {
		return 0
	}
	switch aircraft.Status {
	case "deck", "ready":
		return 0
	case "elevator":
		return 1
	case "recovery":
		// 刚落甲板：先下降一回合，再整备一回合，再提升一回合。
		return 3
	case "service":
		need := 1 - aircraft.ServiceTurns
		if need < 0 {
			need = 0
		}
		return need + 1
	}
	// 机库/待命：整备 1 回合 + 提升 1 回合。
	return 2
}

// EstimateCarrierStrike 返回舰载攻击编队"命中目标的回合数"和"最后一架落回母舰的回合数"，
// 都从当前回合算起（0 = 本回合结算就发生）。home 是回收母舰。
//
// 着舰排队按"甲板一次收得下几架 + 升降机每回合清几架"折算：一波 12 架回来、
// 甲板只剩 8 个空位、每回合能下降 6 架时，后 6 架要等下回合才落得下来。
func EstimateCarrierStrike(state State, members []*AirUnit, home *Unit) (int, int) {
	return estimateCarrierStrike(state, members, home, "")
}

// StrikePreview 是"目标还没下发"时的时间表：前端确认弹窗直接显示这几个字段，
// 字段名与任务卡上的预估一致。只读预估，不改任何状态——取消就是什么都不发。
type StrikePreview struct {
	TaskID        string `json:"task_id"`
	Coord         string `json:"coord"`
	TargetFleetID string `json:"target_fleet_id,omitempty"`
	TurnsToTarget int    `json:"turns_to_target"`
	TurnsToLanded int    `json:"turns_to_landed"`
	ETATarget     string `json:"eta_target"`
	ETALanded     string `json:"eta_landed"`
	LandsAtNight  bool   `json:"lands_at_night"`
	TurnsToDark   int    `json:"turns_to_dark"`
	NightSafe     bool   `json:"night_safe"`
}

func groundTaskNightLandingExempt(state State, members []*AirfieldAirUnit) bool {
	if len(members) == 0 {
		return false
	}
	for _, member := range members {
		if !fromSeaplaneBase(state, member) {
			return false
		}
	}
	return true
}

// PreviewStrike 估一支打击编队"如果现在去打 coord"的时间表。
// taskID 非空时估已有编队改打这个目标（准备打击选目标、更换目标都走这里），
// 否则按 ids 估一批还没编队的算子。目标的合法性按真正下发时的规矩校验，
// 这样弹窗里看到的错误和确认之后会遇到的错误是同一句。
func PreviewStrike(state State, faction, taskID string, ids []string, coord, targetFleetID string) (StrikePreview, error) {
	preview := StrikePreview{TaskID: taskID, Coord: coord, TargetFleetID: targetFleetID, TurnsToDark: -1, NightSafe: true}
	carrierMembers, groundMembers := []*AirUnit{}, []*AirfieldAirUnit{}
	if taskID != "" {
		carrierMembers = airTaskMembersEveryStatus(state, taskID)
		groundMembers = groundTaskMembersEveryStatus(state, taskID)
	} else {
		for _, id := range ids {
			if aircraft := state.Aircraft[id]; aircraft != nil {
				carrierMembers = append(carrierMembers, aircraft)
			} else if aircraft := state.GroundAir[id]; aircraft != nil {
				groundMembers = append(groundMembers, aircraft)
			}
		}
	}
	if len(carrierMembers)+len(groundMembers) == 0 {
		return preview, fmt.Errorf("没有可出动的航空算子")
	}
	for _, aircraft := range carrierMembers {
		if aircraft.TaskKind != "" && aircraft.TaskKind != string(MissionStrike) {
			return preview, fmt.Errorf("只有打击编队可以预估出击时间")
		}
		if aircraft.Faction != faction {
			return preview, fmt.Errorf("该航空任务不属于当前玩家")
		}
	}
	for _, aircraft := range groundMembers {
		if aircraft.TaskKind != "" && aircraft.TaskKind != string(MissionStrike) {
			return preview, fmt.Errorf("只有打击编队可以预估出击时间")
		}
		if aircraft.Faction != faction {
			return preview, fmt.Errorf("该航空任务不属于当前玩家")
		}
	}
	if targetFleetID != "" {
		if err := ValidateStrikeFleetTarget(state, faction, targetFleetID, coord); err != nil {
			return preview, err
		}
		// 点名舰队时真正会写进编队的是情报上的最新位置。
		if known, ok := strikeFleetCoord(state, faction, targetFleetID); ok {
			coord = known
		}
	} else if err := ValidateStrikeTarget(state, faction, coord); err != nil {
		return preview, err
	}
	toTarget, toLanded := 0, 0
	if len(carrierMembers) > 0 {
		home := state.Units[carrierMembers[0].CarrierID]
		if home == nil {
			return preview, fmt.Errorf("%s的母舰已不存在", carrierMembers[0].Model)
		}
		toTarget, toLanded = estimateCarrierStrike(state, carrierMembers, home, coord)
	}
	if len(groundMembers) > 0 {
		home := airfieldFor(&state, groundMembers[0].AirfieldID)
		if home == nil {
			return preview, fmt.Errorf("%s的机场已不存在", groundMembers[0].Model)
		}
		target, landed := estimateGroundStrike(state, groundMembers, home, coord)
		if target > toTarget {
			toTarget = target
		}
		if landed > toLanded {
			toLanded = landed
		}
	}
	eta := AirTask{}
	fillStrikeETA(state, &eta, toTarget, toLanded)
	preview.Coord = coord
	preview.TurnsToTarget, preview.TurnsToLanded = toTarget, toLanded
	preview.ETATarget, preview.ETALanded, preview.LandsAtNight = eta.ETATarget, eta.ETALanded, eta.LandsAtNight
	if state.TurnsPerDay > 0 {
		preview.TurnsToDark = turnsUntilNight(state)
		preview.NightSafe = preview.TurnsToDark-toLanded > 0
	}
	if len(carrierMembers) == 0 && groundTaskNightLandingExempt(state, groundMembers) {
		preview.NightSafe = true
	}
	return preview, nil
}

// estimateCarrierStrike 的 targetOverride 非空时（选目标前的预估）全组按它算，
// 为空时各算子用自己的目标。还没起飞的算子从母舰位置起飞。
func estimateCarrierStrike(state State, members []*AirUnit, home *Unit, targetOverride string) (int, int) {
	if home == nil || len(members) == 0 {
		return 0, 0
	}
	homeCoord := home.Coord
	deckLength, used := 0, 0
	if home.Deck != nil {
		deckLength = home.Deck.Length
	}
	used = deckUsed(state, home.ID)
	rate := elevatorBudget(home)
	if rate < 1 {
		rate = 1
	}
	free := deckLength - used
	toTarget, toLanded := 0, 0
	perHex := ktsPerHex(state)
	kts := formationCruiseKts(members)
	for index, member := range members {
		if member == nil {
			continue
		}
		prep := carrierLaunchPrep(member)
		target := member.TargetCoord
		if targetOverride != "" {
			target = targetOverride
		}
		origin := member.Coord
		if !airborne(member) || origin == "" {
			origin = homeCoord
		}
		strikeTurn := prep
		if member.Striking {
			// 已经在目标上空：下一回合发起空袭。
			strikeTurn = 1
		} else if member.Engaged {
			// 已接敌、还没进目标上空：进入一回合、空袭一回合。
			strikeTurn = 2
		} else {
			fly := 0
			if target != "" && origin != "" {
				fly = flightTurnsWind(state, Distance(origin, target), kts, perHex, origin, target)
			}
			// 飞抵之后：打舰队是进入目标上空、发起空袭两个回合；打机场是固定目标，抵达上空即接敌，下一回合就空袭。
			strikeTurn = prep + fly + strikeTurnsAfterArrival(state, member.Faction, member.TargetFleetID, target)
		}
		back := 0
		if target != "" && homeCoord != "" {
			back = flightTurnsWind(state, Distance(target, homeCoord), kts, perHex, target, homeCoord)
		}
		queue := 0
		if index+1 > free {
			queue = (index + 1 - free + rate - 1) / rate
		}
		// +1：着舰本身还排一个回合的余量，和 TurnsToLanded 的口径一致。
		landed := strikeTurn + back + 1 + queue
		if strikeTurn > toTarget {
			toTarget = strikeTurn
		}
		if landed > toLanded {
			toLanded = landed
		}
	}
	return toTarget, toLanded
}

// strikeTurnsAfterArrival 是编队飞抵目标之后还要几个回合才发起空袭（规则书 11.2）：
// 打舰队时飞抵相邻格的那一回合接敌，之后进入目标上空一回合、空袭一回合，共 2；打机场时抵达上空即接敌，下一回合空袭，共 1。
// 已接敌（Engaged）或已在目标上空（Striking）的编队由调用方另行处理。
func strikeTurnsAfterArrival(state State, faction, targetFleetID, target string) int {
	if targetFleetID != "" || target != "" && enemyFleetAtCoord(state, faction, target) != "" {
		return 2
	}
	return 1
}

// EstimateGroundStrike 返回机场攻击编队的"命中目标的回合数"和"最后一架落回机场的回合数"。
// 机场没有甲板升降机的瓶颈，但跑道一次也只能收那么多：按跑道数折算排队。
func EstimateGroundStrike(state State, members []*AirfieldAirUnit, airfield *Airfield) (int, int) {
	return estimateGroundStrike(state, members, airfield, "")
}

// estimateGroundStrike 的 targetOverride 含义同 estimateCarrierStrike。
func estimateGroundStrike(state State, members []*AirfieldAirUnit, airfield *Airfield, targetOverride string) (int, int) {
	if airfield == nil || len(members) == 0 {
		return 0, 0
	}
	homeCoord := airfield.Coord
	lanes := airfieldOperatingLanes(airfield)
	if lanes < 1 {
		lanes = 1
	}
	toTarget, toLanded := 0, 0
	perHex := ktsPerHex(state)
	kts := groundFormationCruiseKts(state, members)
	for index, member := range members {
		if member == nil {
			continue
		}
		prep := 0
		if !airborne(member) {
			// 机场算子落地即在机库，出击要一轮甲板准备/滑跑。
			prep = 1
		}
		target := member.TargetCoord
		if targetOverride != "" {
			target = targetOverride
		}
		origin := member.Coord
		if !airborne(member) || origin == "" {
			origin = homeCoord
		}
		strikeTurn := prep
		if member.Striking {
			// 已经在目标上空：下一回合发起空袭。
			strikeTurn = 1
		} else if member.Engaged {
			// 已接敌、还没进目标上空：进入一回合、空袭一回合。
			strikeTurn = 2
		} else if target == "" || member.Coord != target {
			fly := 0
			if target != "" && origin != "" {
				fly = flightTurnsWind(state, Distance(origin, target), kts, perHex, origin, target)
			}
			strikeTurn = prep + fly + strikeTurnsAfterArrival(state, member.Faction, member.TargetFleetID, target)
		}
		back := 0
		if target != "" && homeCoord != "" {
			back = flightTurnsWind(state, Distance(target, homeCoord), kts, perHex, target, homeCoord)
		}
		queue := index / lanes
		landed := strikeTurn + back + 1 + queue
		if strikeTurn > toTarget {
			toTarget = strikeTurn
		}
		if landed > toLanded {
			toLanded = landed
		}
	}
	return toTarget, toLanded
}

// fillStrikeETA 把预估回合数写成任务卡上的时刻字段。
// lands_at_night 用的是"落舰那一刻是不是夜间"，和 night_safe（有没有富余）分开：
// 前者回答"会不会摸黑着舰"，后者回答"要不要现在就返航"。
func fillStrikeETA(state State, task *AirTask, toTarget, toLanded int) {
	task.TurnsToTarget = toTarget
	task.TurnsToLanded = toLanded
	task.ETATarget = etaClock(state, toTarget)
	task.ETALanded = etaClock(state, toLanded)
	task.LandsAtNight = nightFallsWithinTurns(state, toLanded)
}
