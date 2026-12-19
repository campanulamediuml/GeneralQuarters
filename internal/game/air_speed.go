package game

// —— 飞机巡航速度 ——
//
// 飞机 JSON 可配 cruise_kts（巡航节）；没配时按机型取默认：普通飞机 150 节、水上飞机 125 节、双翼机 75 节。
// 25 海里/hex、20 分钟/回合时 75 节 = 每回合 1 hex，于是：
//   150 节 = 2 hex/回合；125 节 = 1.667 hex/回合（累加器跑出 1-2-2 / 2-2-1 的节律）；75 节 = 1 hex/回合。
// 速度只影响到位时间，不影响耗油（航程按格扣），所以同航程下飞得快只是来回更快。

const (
	defaultCruiseKts  = 150
	seaplaneCruiseKts = 125
	biplaneCruiseKts  = 75
	// hexNauticalMiles 是一格代表的海里数（规则书 30 行）。
	hexNauticalMiles = 25
	// defaultTurnMinutes 是没配 timeline 的剧本的回合长度。
	defaultTurnMinutes = 20
)

// resolveCruiseKts 把机型定义落到具体节速：显式配置优先，其次按机型标记取默认。
func resolveCruiseKts(configured int, seaplane, biplane bool) int {
	if configured > 0 {
		return configured
	}
	switch {
	case biplane:
		return biplaneCruiseKts
	case seaplane:
		return seaplaneCruiseKts
	}
	return defaultCruiseKts
}

// ktsPerHex 返回"多少节 = 每回合 1 hex"：按剧本回合长度换算，20 分钟回合就是 75 节。
func ktsPerHex(state State) int {
	minutes := defaultTurnMinutes
	if state.Timeline != nil && state.Timeline.TurnMinutes > 0 {
		minutes = state.Timeline.TurnMinutes
	}
	return hexNauticalMiles * 60 / minutes
}

// flightTurnsWind 是吃风的 ETA：地速 = 编队巡航 + 该航向上的风。
func flightTurnsWind(state State, distance, kts, perHex int, from, to string) int {
	return flightTurns(distance, kts+windAlong(state, from, to), perHex)
}

// flightTurns 估算飞完一段距离要几个回合：按平均速度取上整。
func flightTurns(distance, kts, perHex int) int {
	if distance <= 0 {
		return 0
	}
	if kts < 1 {
		kts = 1
	}
	return (distance*perHex + kts - 1) / kts
}

// defaultWindKnots 是剧本没配风速时的取值（太平洋信风 10–20 节的中间值）。
const defaultWindKnots = 15

// windKnots 返回剧本风速。
func windKnots(state State) int {
	if state.WindKnots > 0 {
		return state.WindKnots
	}
	return defaultWindKnots
}

// windAlong 返回风在航向上的地速分量（节）：顺风 +W、斜后 +W/3、斜前 −W/3、顶风 −W。
// 风按起点 hex 的六方位来向算（和地图上的风向箭头一致）；没有风向数据或航向无效时为 0。
func windAlong(state State, from, to string) int {
	if state.Wind == "" && state.WindField == nil {
		return 0
	}
	heading, ok := compassDegrees(headingBetween(from, to))
	if !ok || from == to {
		return 0
	}
	wind, ok := state.WindDirectionAt(from)
	if !ok {
		return 0
	}
	windDeg, ok := compassDegrees(wind)
	if !ok {
		return 0
	}
	w := windKnots(state)
	diff := normalizeDegrees(heading - windDeg)
	if diff > 180 {
		diff = 360 - diff
	}
	switch {
	case diff == 0:
		return -w
	case diff < 90:
		return -w / 3
	case diff < 180:
		return w / 3
	}
	return w
}

// aircraftLegTo 是算子此刻的航段终点：去程是目标格，返航是起飞点（母舰/机场所在格）；
// 已到目标上空悬停、或没有可用的终点时为空。
func aircraftLegTo(core *AircraftState) string {
	to := core.TargetCoord
	if to == core.Coord {
		to = ""
	}
	if core.Returning {
		to = core.OriginCoord
	}
	return to
}

// aircraftGroundKts 是算子此刻的空速加风：航向取当前位置到航段终点的方向。
func aircraftGroundKts(state State, core *AircraftState) int {
	to := aircraftLegTo(core)
	if to == "" {
		return aircraftCruiseKts(core)
	}
	return aircraftCruiseKts(core) + windAlong(state, core.Coord, to)
}

// windLabel 把航向风分量说成人话：满风速是顺风/逆风，三分之一是侧顺风/侧逆风，无风为空。
func windLabel(state State, wind int) string {
	switch {
	case wind >= windKnots(state):
		return "顺风"
	case wind > 0:
		return "侧顺风"
	case -wind >= windKnots(state):
		return "逆风"
	case wind < 0:
		return "侧逆风"
	}
	return ""
}

// formationGroundKts 把编队最慢成员的巡航和风分量合成地速（下限 1 节，和 aircraftStepsThisTurn 一致）。
func formationGroundKts(cruise, wind int) int {
	if cruise <= 0 {
		return 0
	}
	if ground := cruise + wind; ground > 0 {
		return ground
	}
	return 1
}

// legWindOf 是编队卡上显示的风分量：去程成员的航段优先（编队的"航向"是它正在执行的去向），
// 全员返航才看返航航段；悬停在目标上空、没有航段终点的成员不给风。
func legWindOf(state State, coords []coordLeg) int {
	for _, returning := range []bool{false, true} {
		for _, leg := range coords {
			if leg.to == "" || leg.returning != returning {
				continue
			}
			return windAlong(state, leg.from, leg.to)
		}
	}
	return 0
}

type coordLeg struct {
	from      string
	to        string
	returning bool
}

// taskWindAndGround 是舰载编队此刻的风分量与地速，口径与 taskStepsThisTurn 一致（最慢成员）。
func taskWindAndGround(state State, members []*AirUnit) (wind, ground int) {
	cruise := 0
	legs := []coordLeg{}
	for _, member := range members {
		if member == nil || !airborne(member) {
			continue
		}
		if k := aircraftCruiseKts(&member.AircraftState); cruise == 0 || k < cruise {
			cruise = k
		}
		legs = append(legs, coordLeg{member.Coord, aircraftLegTo(&member.AircraftState), member.Returning})
	}
	wind = legWindOf(state, legs)
	return wind, formationGroundKts(cruise, wind)
}

// groundTaskWindAndGround 是机场版。
func groundTaskWindAndGround(state State, members []*AirfieldAirUnit) (wind, ground int) {
	cruise := 0
	legs := []coordLeg{}
	for _, member := range members {
		if member == nil || !airborne(member) {
			continue
		}
		if k := groundCruiseKts(state, member); cruise == 0 || k < cruise {
			cruise = k
		}
		legs = append(legs, coordLeg{member.Coord, aircraftLegTo(&member.AircraftState), member.Returning})
	}
	wind = legWindOf(state, legs)
	return wind, formationGroundKts(cruise, wind)
}

// aircraftCruiseKts 返回这个算子的巡航节速；老存档没存节速时按机型标记现算并写回。
func aircraftCruiseKts(core *AircraftState) int {
	if core.CruiseKts <= 0 {
		core.CruiseKts = resolveCruiseKts(0, core.Seaplane, core.Biplane)
	}
	return core.CruiseKts
}

// taskStepsThisTurn 编队速度 = 最慢成员：同一任务里还在空中、没有返航的算子取最小步数，
// 护航战斗机不会飞到轰炸机前面。本机已在返航或没有任务时按自己的速度走。
func taskStepsThisTurn(state State, aircraft *AirUnit) int {
	steps := aircraftStepsThisTurn(state, &aircraft.AircraftState)
	if aircraft.Returning || aircraft.TaskID == "" {
		return steps
	}
	for _, member := range taskAircraft(state, aircraft.TaskID) {
		if member.ID == aircraft.ID || member.Returning || !airborne(member) {
			continue
		}
		if s := aircraftStepsThisTurn(state, &member.AircraftState); s < steps {
			steps = s
		}
	}
	return steps
}

// groundTaskStepsThisTurn 是机场版：同一机场任务里的空中算子取最小步数。
func groundTaskStepsThisTurn(state *State, aircraft *AirfieldAirUnit) int {
	steps := groundAirStepsThisTurn(state, aircraft)
	if aircraft.Returning || aircraft.TaskID == "" {
		return steps
	}
	for _, member := range groundTaskAircraft(*state, aircraft.TaskID) {
		if member.ID == aircraft.ID || member.Returning || !airborne(member) {
			continue
		}
		if s := groundAirStepsThisTurn(state, member); s < steps {
			steps = s
		}
	}
	return steps
}

// formationCruiseKts 是 ETA 估算用的编队巡航节速：同样取最慢成员。
func formationCruiseKts(members []*AirUnit) int {
	kts := 0
	for _, member := range members {
		if member == nil {
			continue
		}
		if k := aircraftCruiseKts(&member.AircraftState); kts == 0 || k < kts {
			kts = k
		}
	}
	return kts
}

// groundFormationCruiseKts 是机场版编队巡航节速。
func groundFormationCruiseKts(state State, members []*AirfieldAirUnit) int {
	kts := 0
	for _, member := range members {
		if member == nil {
			continue
		}
		if k := groundCruiseKts(state, member); kts == 0 || k < kts {
			kts = k
		}
	}
	return kts
}

// groundCruiseKts 返回机场算子的巡航节速：停在水机基地的按水上飞机算。
func groundCruiseKts(state State, aircraft *AirfieldAirUnit) int {
	if aircraft.CruiseKts <= 0 {
		aircraft.CruiseKts = resolveCruiseKts(0, unitIsSeaplane(state, aircraft), aircraft.Biplane)
	}
	return aircraft.CruiseKts
}

// aircraftStepsThisTurn 返回算子本回合能飞几格。小数速度靠累加器凑整：
// 每回合累加节速，凑满一 hex 的份额就多走一格，余数留到下回合。
// 同一回合内多次调用返回同一结果（接敌判定中途停步、后续按剩余步数继续走的逻辑依赖这一点）。
func aircraftStepsThisTurn(state State, core *AircraftState) int {
	// 键用 Turn+1：State 零值的 Turn 是 0，直接拿 Turn 比会在首回合撞上缓存的零值。
	if core.SpeedTurn == state.Turn+1 {
		return core.SpeedSteps
	}
	perHex := ktsPerHex(state)
	ground := aircraftGroundKts(state, core)
	if ground < 1 {
		ground = 1
	}
	core.SpeedAcc += ground
	steps := core.SpeedAcc / perHex
	core.SpeedAcc %= perHex
	core.SpeedTurn, core.SpeedSteps = state.Turn+1, steps
	return steps
}
