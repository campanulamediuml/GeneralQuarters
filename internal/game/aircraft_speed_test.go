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
