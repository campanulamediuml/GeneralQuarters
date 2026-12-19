package game

import "testing"

// 巡律：普通飞机 150 节 = 恒 2 hex/回合；水上飞机 125 节 = 1.667 hex/回合，累加器跑出 1-2-2 的节律；
// 双翼机 75 节 = 1 hex/回合。同一回合内重复调用结果不变（接敌停步后按剩余步数续走依赖这一点）。
func TestAircraftCruiseCadence(t *testing.T) {
	state := sandboxState(t)
	state.Turn = 5
	for _, tc := range []struct {
		core  AircraftState
		want  int
		label string
	}{{AircraftState{Seaplane: true}, 125, "水上飞机"}, {AircraftState{Biplane: true}, 75, "双翼机"}, {AircraftState{}, 150, "普通飞机"}, {AircraftState{Seaplane: true, Biplane: true}, 75, "双翼水机"}} {
		if got := aircraftCruiseKts(&tc.core); got != tc.want {
			t.Fatalf("%s巡航应为 %d 节，实际 %d", tc.label, tc.want, got)
		}
	}
	if got := resolveCruiseKts(200, false, false); got != 200 {
		t.Fatalf("JSON 配置应优先：%d", got)
	}

	seaplane := &AirUnit{AircraftState: AircraftState{Seaplane: true}}
	total, pattern := 0, []int{}
	for turn := 0; turn < 6; turn++ {
		state.Turn++
		steps := aircraftStepsThisTurn(state, &seaplane.AircraftState)
		if again := aircraftStepsThisTurn(state, &seaplane.AircraftState); again != steps {
			t.Fatalf("同一回合内重复调用结果应一致：%d vs %d", steps, again)
		}
		pattern = append(pattern, steps)
		total += steps
	}
	if total != 10 {
		t.Fatalf("125 节 6 回合应走 10 格，实际 %d（%v）", total, pattern)
	}
	normal := &AirUnit{AircraftState: AircraftState{}}
	for turn := 0; turn < 3; turn++ {
		state.Turn++
		if got := aircraftStepsThisTurn(state, &normal.AircraftState); got != 2 {
			t.Fatalf("普通飞机应恒为 2 格：%d", got)
		}
	}
	if flightTurns(5, 125, 75) != 3 || flightTurns(6, 150, 75) != 3 {
		t.Fatal("ETA 估算应与平均速度一致")
	}
}

// State 零值（Turn=0）不能被步数缓存当成"本回合已算过"而返回 0 步。
func TestAircraftStepsZeroTurnState(t *testing.T) {
	state := State{Map: MapDefinition{Rows: 12, Cols: 12}}
	plane := &AirUnit{AircraftState: AircraftState{Seaplane: true}}
	if got := aircraftStepsThisTurn(state, &plane.AircraftState); got != 1 {
		t.Fatalf("零值 State 首回合水机应走 1 格，实际 %d", got)
	}
	normal := &AirUnit{AircraftState: AircraftState{}}
	if got := aircraftStepsThisTurn(state, &normal.AircraftState); got != 2 {
		t.Fatalf("零值 State 首回合普通飞机应走 2 格，实际 %d", got)
	}
}

// 编队速度 = 最慢成员：F6F（180 节）护航 TBF（145 节）时，战斗机不能飞到轰炸机前面；
// 返航中的成员脱离编队按自己的速度走。
func TestFormationSpeedIsSlowestMember(t *testing.T) {
	state := sandboxState(t)
	state.Turn = 5
	state.Timeline = nil
	state.Night = false
	carrier := state.Units["b-cv-01"]
	carrier.Coord = "0101"
	carrier.FleetID = "TG-HOME"
	for id := range state.Units {
		if id != carrier.ID {
			delete(state.Units, id)
		}
	}
	state.Units["b-dd-home"] = &Unit{ID: "b-dd-home", Faction: "B", Type: "DD", Coord: "0101", FleetID: "TG-HOME"}
	fighter := &AirUnit{AircraftState: AircraftState{ID: "esc", Faction: "B", Kind: "fighter", Model: "F6F", Status: "attack", Strength: 1,
		CruiseKts: 180, TaskID: "strike", TaskKind: "attack", Coord: "0101", OriginCoord: "0101", TargetCoord: "0901", RemainingRange: 40, MaxRange: 40}}
	bomber := &AirUnit{AircraftState: AircraftState{ID: "tb", Faction: "B", Kind: "torpedo_bomber", Model: "TBF", Status: "attack", Strength: 1, AntiShip: 3,
		CruiseKts: 145, TaskID: "strike", TaskKind: "attack", Coord: "0101", OriginCoord: "0101", TargetCoord: "0901", RemainingRange: 40, MaxRange: 40}}
	state.Aircraft = map[string]*AirUnit{fighter.ID: fighter, bomber.ID: bomber}

	for turn := 0; turn < 3; turn++ {
		state.Turn++
		if got := taskStepsThisTurn(state, fighter); got != aircraftStepsThisTurn(state, &bomber.AircraftState) {
			t.Fatalf("T%d 战斗机应按编队（最慢成员）步数走：%d vs 轰炸机 %d", state.Turn, got, aircraftStepsThisTurn(state, &bomber.AircraftState))
		}
		if got := fighter.SpeedSteps; got < 2 {
			t.Fatalf("前置条件：180 节的战斗机自己每回合至少 2 格，实际 %d", got)
		}
	}
	if got := formationCruiseKts([]*AirUnit{fighter, bomber}); got != 145 {
		t.Fatalf("ETA 估算应取编队最慢成员 145 节，实际 %d", got)
	}

	loner := &AirUnit{AircraftState: AircraftState{ID: "esc-return", Faction: "B", Kind: "fighter", Status: "attack", Returning: true, CruiseKts: 180,
		TaskID: "strike", TaskKind: "attack", Coord: "0301", TargetCoord: "0901", RemainingRange: 40, MaxRange: 40}}
	state.Aircraft[loner.ID] = loner
	state.Turn++
	if got := taskStepsThisTurn(state, loner); got != 2 {
		t.Fatalf("返航中的成员按自己的速度走（180 节 → 2 格），实际 %d", got)
	}
}

// 风对地速：顺风 +W、斜后 +W/3、斜前 −W/3、顶风 −W（默认 15 节，剧本 wind_knots 可配）；
// 没有风向的剧本不受影响；ETA 估算同样吃风。
func TestWindChangesGroundSpeed(t *testing.T) {
	nowind := sandboxState(t)
	if got := windAlong(nowind, "0301", "0309"); got != 0 {
		t.Fatalf("没有风向的剧本不应有风修正：%d", got)
	}
	state := nowind
	state.Wind = "E"
	state.WindField = &WindField{Version: windFieldVersion, BaseDeg: 90} // 风从东来

	from := "0305"
	headingOf := map[string]string{}
	for _, n := range Neighbors(from) {
		headingOf[headingBetween(from, n)] = n
	}
	for heading, want := range map[string]int{"E": -15, "W": 15, "NE": -5, "SE": -5, "NW": 5, "SW": 5} {
		to, ok := headingOf[heading]
		if !ok {
			t.Fatalf("夹具缺方向 %s：%v", heading, headingOf)
		}
		if got := windAlong(state, from, to); got != want {
			t.Fatalf("航向 %s 应得 %+d，实际 %+d", heading, want, got)
		}
	}
	state.WindKnots = 30
	if got := windAlong(state, from, headingOf["E"]); got != -30 || windAlong(state, from, headingOf["NE"]) != -10 {
		t.Fatalf("风速 30 节应等比放大：%d/%d", got, windAlong(state, from, headingOf["NE"]))
	}
	state.WindKnots = 0

	fly := func(game *State, start, target string) int {
		plane := &AirUnit{AircraftState: AircraftState{ID: "tbf-" + start + target, CruiseKts: 145, Coord: start, TargetCoord: target}}
		total := 0
		for turn := 0; turn < 4; turn++ {
			game.Turn++
			total += aircraftStepsThisTurn(*game, &plane.AircraftState)
			plane.Coord = start // 只看步数节律，不让它到达终点
		}
		return total
	}
	if east, plain, west := fly(&state, "0301", "0309"), fly(&nowind, "0301", "0309"), fly(&state, "0309", "0301"); !(east < plain) || !(plain < west) {
		t.Fatalf("顶风 %d 格 < 无风 %d 格 < 顺风 %d 格 应成立", east, plain, west)
	}
	if got := flightTurnsWind(state, 8, 145, 75, "0301", "0309"); got != 5 {
		t.Fatalf("顶风 8 格 ETA 应为 5 回合：%d", got)
	}
	if got := flightTurnsWind(state, 8, 145, 75, "0309", "0301"); got != 4 {
		t.Fatalf("顺风 8 格 ETA 应为 4 回合：%d", got)
	}
}

// 编队卡上的"顺风 +15 · 地速 160 节"必须和实际推进用的风分量、地速是同一套口径。
func TestAviationViewExposesWindOnFormationCard(t *testing.T) {
	state := sandboxState(t)
	state.Wind = "E"
	state.WindField = &WindField{Version: windFieldVersion, BaseDeg: 90} // 风从东来
	from := "0305"
	west := ""
	for _, n := range Neighbors(from) {
		if headingBetween(from, n) == "W" {
			west = n
		}
	}
	if west == "" {
		t.Fatal("夹具缺正西邻格")
	}
	carrier := state.Units["b-cv-04"]
	carrier.Coord = from
	strike := func(id string, core AircraftState) *AirUnit {
		plane := &AirUnit{AircraftState: core, CarrierID: carrier.ID}
		plane.CruiseKts = 145
		plane.SetRange(20)
		return plane
	}
	core := func(id, status string) AircraftState {
		return AircraftState{ID: id, Faction: "B", Kind: "torpedo_bomber", Model: "TBF", Status: status, Strength: 1,
			TaskID: "air-strike", TaskKind: "attack", OriginCoord: from}
	}
	outbound := strike("out", core("out", "attack"))
	outbound.Coord, outbound.TargetCoord = from, west
	homebound := strike("back", core("back", "recovery"))
	homebound.Coord, homebound.Returning = west, true
	aboard := strike("home", core("home", "hangar"))
	aboard.Coord = from

	check := func(wantWind int, wantLabel string, wantGround int) {
		t.Helper()
		view := VisibleAviation(state, "B")
		for _, task := range view.Tasks {
			if task.ID != "air-strike" {
				continue
			}
			if task.WindKts != wantWind || task.WindLabel != wantLabel || task.GroundKts != wantGround {
				t.Fatalf("风 %+d/%q 地速 %d，应为 %+d/%q/%d", task.WindKts, task.WindLabel, task.GroundKts, wantWind, wantLabel, wantGround)
			}
			return
		}
		t.Fatal("视图里没有打击任务")
	}
	state.Aircraft = map[string]*AirUnit{"out": outbound, "back": homebound, "home": aboard}
	check(15, "顺风", 160) // 甲板上的不算，去程的打头，返航的更慢不拖累显示
	state.Aircraft = map[string]*AirUnit{"back": homebound}
	check(-15, "逆风", 130)
	state.Aircraft = map[string]*AirUnit{"home": aboard}
	check(0, "", 0)
	state.Wind, state.WindField = "", nil
	state.Aircraft = map[string]*AirUnit{"out": outbound}
	check(0, "", 145)
}
