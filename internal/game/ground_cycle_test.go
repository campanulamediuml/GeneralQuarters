package game

import (
	"strings"
	"testing"
)

// advanceGroundUntil 推进机场地面作业与空中作业，直到算子进入期望状态或用尽回合。
func advanceGroundUntil(state *State, id, status string, turns int) []EngineEvent {
	events := []EngineEvent{}
	for turn := 0; turn < turns; turn++ {
		events = append(events, AdvanceAirfields(state)...)
		events = append(events, AdvanceGroundAir(state)...)
		if aircraft := state.GroundAir[id]; aircraft != nil && aircraft.Status == status {
			return events
		}
	}
	return events
}

func hasEvent(events []EngineEvent, kind string) bool {
	for _, event := range events {
		if event.Type == kind {
			return true
		}
	}
	return false
}

// 规则书 188 行：机场侦察机落地后必须带着原航向/扇面/半径重新整备、再次出动。
// 这是用户报的那个 bug：机场算子压根没有循环，落地之后任务参数被清空就再也飞不起来。
func TestGroundReconCycleRelaunchesWithSearchParams(t *testing.T) {
	state := coralCombatState(t)
	// 时间窗单独测，这里只验循环本身。
	state.Timeline = nil
	pby := state.GroundAir["af-a-vila-pby-1"]
	if pby == nil {
		t.Fatal("找不到维拉港 PBY")
	}
	airfield := airfieldFor(&state, pby.AirfieldID)
	pby.Status = "recon"
	pby.TaskID = "recon-vila"
	pby.TaskKind = "recon"
	pby.CycleKind = "recon"
	pby.CycleTaskID = "recon-vila"
	pby.CycleHeading = "W"
	pby.CycleSector = 60
	pby.Heading = "W"
	pby.SectorWidth = 60
	pby.ReconRadius = GroundReconRadius(pby)
	pby.Coord = airfield.Coord
	pby.OriginCoord = airfield.Coord
	pby.Returning = true
	pby.OnCycle = true
	pby.SetRange(2)

	if !hasEvent(advanceGroundUntil(&state, pby.ID, "service", 8), "air_cycle_restart") {
		t.Fatalf("机场侦察降落后应自动重新整备：status=%s", pby.Status)
	}
	if !pby.OnCycle || pby.TaskKind != "recon" || pby.TaskID != "recon-vila" {
		t.Fatalf("重新整备应恢复侦察任务与循环开关：%+v", pby)
	}
	if pby.DeckCycle || pby.DeckService {
		t.Fatalf("水上飞机流程不变，不应进入跑道热加油循环：%+v", pby)
	}
	limit := GroundReconRadius(pby)
	if pby.Heading != "W" || pby.SectorWidth != 60 || pby.ReconRadius != limit {
		t.Fatalf("循环丢了搜索参数（期望航向 W / 扇面 60 / 半径 %d）：%+v", limit, pby)
	}
	// 继续推进：它得真的再次升空，而不是永远停在跑道上整备。
	if !hasEvent(advanceGroundUntil(&state, pby.ID, "recon", 6), "air_launched") {
		t.Fatalf("循环中的机场侦察机应再次升空：status=%s", pby.Status)
	}
	if pby.OriginCoord != airfield.Coord {
		t.Fatalf("再次出动的起点应是原机场：%s", pby.OriginCoord)
	}
}

func TestGroundReconCycleHotRefuelsOnRunway(t *testing.T) {
	tests := []struct {
		name   string
		armed  bool
		expect Loadout
	}{
		{name: "普通侦察", expect: LoadoutTank},
		{name: "带弹侦察", armed: true, expect: LoadoutBombTank},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			state := coralCombatState(t)
			state.Timeline = nil
			plane := state.GroundAir["af-a-moresby-b17-1"]
			airfield := airfieldFor(&state, plane.AirfieldID)
			if test.armed {
				plane.Model = "SBD"
				plane.Kind = "dive_bomber"
			}
			plane.Status = "recon"
			plane.TaskID = "recon-moresby"
			plane.TaskKind = "recon"
			plane.CycleKind = "recon"
			plane.CycleTaskID = plane.TaskID
			plane.Heading = "NW"
			plane.SectorWidth = 120
			plane.CycleHeading = "NW"
			plane.CycleSector = 120
			plane.Coord = airfield.Coord
			plane.OriginCoord = airfield.Coord
			plane.Returning = true
			plane.OnCycle = true
			plane.CycleLoadout = test.expect
			plane.Loadout = test.expect
			plane.LoadoutManual = test.armed
			plane.SetRange(2)

			AdvanceGroundAir(&state)
			if plane.Status != "recovery" || !plane.DeckCycle {
				t.Fatalf("美军陆基侦察落地后应留在跑道：%+v", plane)
			}
			AdvanceAirfields(&state)
			if plane.Status != "service" || !plane.DeckService || plane.TaskKind != "recon" {
				t.Fatalf("下一回合应在跑道原地热加油整备：%+v", plane)
			}
			if plane.Heading != "NW" || plane.SectorWidth != 120 || plane.ReconDistance != 0 {
				t.Fatalf("跑道整备应恢复侦察参数：%+v", plane)
			}
			AdvanceAirfields(&state)
			if plane.Status != "recon" || plane.DeckCycle || plane.DeckService {
				t.Fatalf("跑道整备完成后应直接再次起飞：%+v", plane)
			}
			if plane.Loadout != test.expect || plane.LoadoutManual != test.armed {
				t.Fatalf("循环挂载错误：loadout=%s manual=%v", plane.Loadout, plane.LoadoutManual)
			}
		})
	}
}

func TestJapaneseGroundReconCycleReturnsToHangar(t *testing.T) {
	state := coralCombatState(t)
	state.Timeline = nil
	plane := state.GroundAir["af-b-rabaul-g3m-1"]
	airfield := airfieldFor(&state, plane.AirfieldID)
	plane.Status = "recon"
	plane.TaskID = "recon-rabaul"
	plane.TaskKind = "recon"
	plane.CycleKind = "recon"
	plane.CycleTaskID = plane.TaskID
	plane.Heading = "E"
	plane.SectorWidth = 60
	plane.CycleHeading = "E"
	plane.CycleSector = 60
	plane.Coord = airfield.Coord
	plane.OriginCoord = airfield.Coord
	plane.Returning = true
	plane.OnCycle = true
	plane.SetRange(2)

	AdvanceGroundAir(&state)
	if plane.Status != "recovery" || plane.DeckCycle {
		t.Fatalf("日军陆基侦察不应使用跑道热加油：%+v", plane)
	}
	AdvanceAirfields(&state)
	if plane.Status != "hangar" || plane.DeckService {
		t.Fatalf("日军陆基侦察应先回到机库：%+v", plane)
	}
}

// 机场 CAP 的循环：落回跑道后自动整备，并按原巡逻空域再飞回去。
func TestGroundCAPCycleKeepsPatrolCoord(t *testing.T) {
	state := coralCombatState(t)
	state.Timeline = nil
	p40 := state.GroundAir["af-a-moresby-p40-1"]
	if p40 == nil {
		t.Fatal("找不到莫尔兹比 P-40")
	}
	airfield := airfieldFor(&state, p40.AirfieldID)
	p40.Status = "cap"
	p40.TaskID = "af-" + airfield.ID + "-cap"
	p40.TaskKind = "cap"
	p40.CycleKind = "cap"
	p40.CycleTaskID = p40.TaskID
	p40.TargetCoord = airfield.Coord
	p40.CycleTarget = airfield.Coord
	p40.Coord = airfield.Coord
	p40.OriginCoord = airfield.Coord
	p40.Returning = true
	p40.OnCycle = true
	p40.SetRange(2)

	advanceGroundUntil(&state, p40.ID, "service", 8)
	if !p40.OnCycle || p40.TaskKind != "cap" {
		t.Fatalf("机场 CAP 落回跑道后应自动重新整备：%+v", p40)
	}
	if p40.TargetCoord != airfield.Coord {
		t.Fatalf("循环应回到原巡逻空域 %s：%s", airfield.Coord, p40.TargetCoord)
	}
	if !hasEvent(advanceGroundUntil(&state, p40.ID, "cap", 6), "air_launched") {
		t.Fatalf("循环中的机场 CAP 应再次升空：status=%s", p40.Status)
	}
}

// 规则书 191 行：机场算子也能从界面/接口开关循环，关掉之后落地不再自己出动。
func TestGroundCycleToggleCommand(t *testing.T) {
	state := coralCombatState(t)
	state.Timeline = nil
	pby := state.GroundAir["af-a-vila-pby-1"]
	pby.Status = "hangar"
	pby.TaskID = "recon-vila"
	pby.TaskKind = "recon"
	pby.Heading = "SW"
	pby.SectorWidth = 120

	order := Order{Type: "SET_AIR_CYCLE", AircraftID: pby.ID, Cycle: true}
	// 分派必须落到机场校验（airOrderIsGround 靠算子 ID 判断），否则命令会被当成舰载机。
	if err := ValidateOrder(state, "A", order); err != nil {
		t.Fatalf("机场算子的循环命令被拒绝：%v", err)
	}
	ApplyGroundAirOrder(&state, order)
	if !pby.OnCycle || pby.CycleKind != "recon" || pby.CycleHeading != "SW" || pby.CycleSector != 120 {
		t.Fatalf("开启循环应当记住侦察参数：%+v", pby)
	}

	off := Order{Type: "SET_AIR_CYCLE", AircraftID: pby.ID}
	if err := ValidateGroundAirOrder(state, off); err != nil {
		t.Fatalf("取消循环不应被拒绝：%v", err)
	}
	ApplyGroundAirOrder(&state, off)
	if pby.OnCycle || !pby.CycleOptOut {
		t.Fatalf("命令应当关闭循环并记下玩家选择：%+v", pby)
	}

	// 降落后不许自己恢复循环。
	pby.Status = "recon"
	pby.Returning = true
	pby.Coord = airfieldFor(&state, pby.AirfieldID).Coord
	advanceGroundUntil(&state, pby.ID, "hangar", 6)
	for turn := 0; turn < 3; turn++ {
		AdvanceAirfields(&state)
		AdvanceGroundAir(&state)
	}
	if pby.OnCycle || pby.Status != "hangar" {
		t.Fatalf("取消循环后不应自己再出动：status=%s on_cycle=%v", pby.Status, pby.OnCycle)
	}
}

// 没有可循环任务（例如停在机库、没编任务的战斗机）要明确拒绝，而不是默默什么都不做。
func TestGroundCycleRejectsNonCyclicTask(t *testing.T) {
	state := coralCombatState(t)
	state.Timeline = nil
	fighter := state.GroundAir["af-a-moresby-p40-1"]
	fighter.Status = "hangar"
	fighter.TaskID = ""
	fighter.TaskKind = ""
	fighter.CycleKind = ""
	order := Order{Type: "SET_AIR_CYCLE", AircraftID: fighter.ID, Cycle: true}
	err := ValidateGroundAirOrder(state, order)
	if err == nil || !strings.Contains(err.Error(), "没有可循环的任务") {
		t.Fatalf("没有任务时开启循环应被拒绝：%v", err)
	}
}

// 普通机场被打掉、跑道打光之后循环必须收手，并留下一条能看懂的说明。
func TestGroundCycleEndsWhenAirfieldLost(t *testing.T) {
	state := coralCombatState(t)
	state.Timeline = nil
	aircraft := state.GroundAir["af-a-moresby-b17-1"]
	aircraft.Status = "hangar"
	aircraft.OnCycle = true
	aircraft.CycleKind = "recon"
	aircraft.CycleHeading = "W"
	aircraft.CycleSector = 60
	state.Airfields[aircraft.AirfieldID].Strength = 0

	events := AdvanceGroundAir(&state)
	if aircraft.OnCycle {
		t.Fatal("普通机场跑道被打光后循环应当结束")
	}
	if !hasEvent(events, "air_cycle_end") {
		t.Fatal("循环结束应当留一条战报")
	}
}

// 陆基 CAP 任务卡的位置必须跟着飞机走：以前固定写机场坐标，
// 地图上那块 CAP 牌永远挂在机场上，看不出它到底飞去哪个空域值班。
func TestGroundCAPTaskFollowsAircraft(t *testing.T) {
	state := coralCombatState(t)
	state.Timeline = nil
	p40 := state.GroundAir["af-a-moresby-p40-1"]
	p40.Status = "cap"
	p40.TaskID = "af-af-a-moresby-cap"
	p40.TaskKind = "cap"
	p40.Coord = "1711"
	p40.TargetCoord = "1811"
	p40.OriginCoord = "1611"

	view := GroundAviationView(state, "A")
	for _, task := range view.Tasks {
		if task.ID != p40.TaskID {
			continue
		}
		if task.CurrentCoord != "1711" {
			t.Fatalf("CAP 任务位置应跟着飞机走：%s", task.CurrentCoord)
		}
		if task.TargetCoord != "1811" {
			t.Fatalf("CAP 任务应带上巡逻空域：%s", task.TargetCoord)
		}
		return
	}
	t.Fatal("找不到陆基 CAP 任务")
}

// 规则书 188 行对岸基同样成立：LAUNCH_* 新编入 CAP／掩护／反潜／侦察时自动进入任务循环，
// 不需要再补一条 SET_AIR_CYCLE；打击编队不循环。以前只有舰载 beginAirMission 开循环，
// 机场侦察机落地后就停在机库，表现就是"岸基侦察只飞一轮"。
func TestGroundLaunchEnablesTaskCycle(t *testing.T) {
	pick := func(state State, kind string) *AirfieldAirUnit {
		for _, id := range sortedGroundAirIDsAll(state) {
			aircraft := state.GroundAir[id]
			if aircraft != nil && aircraft.Faction == "A" && aircraft.Kind == kind && aircraft.Status == "hangar" && aircraft.TaskID == "" && !aircraft.Damaged && aircraft.Maintenance == 0 {
				return aircraft
			}
		}
		return nil
	}
	cases := []struct {
		kind      string
		order     Order
		wantCycle bool
	}{
		{"recon", Order{Type: "LAUNCH_RECON", Heading: "E", SectorWidth: 60}, true},
		{"fighter", Order{Type: "LAUNCH_CAP"}, true},
		{"level_bomber", Order{Type: "LAUNCH_ASW"}, true},
		{"fighter", Order{Type: "LAUNCH_COVER"}, true},
		{"dive_bomber", Order{Type: "LAUNCH_STRIKE"}, false},
	}
	for _, test := range cases {
		state := coralCombatState(t)
		state.Timeline = nil
		aircraft := pick(state, test.kind)
		if aircraft == nil {
			t.Fatalf("找不到可用的岸基 %s 算子", test.kind)
		}
		order := test.order
		order.AircraftIDs = []string{aircraft.ID}
		if err := ValidateGroundAirOrder(state, order); err != nil {
			t.Fatalf("%s 被拒：%v", order.Type, err)
		}
		ApplyGroundAirOrder(&state, order)
		if aircraft.OnCycle != test.wantCycle || aircraft.CycleOptOut {
			t.Fatalf("%s 后循环开关应为 %v（OnCycle=%v OptOut=%v）", order.Type, test.wantCycle, aircraft.OnCycle, aircraft.CycleOptOut)
		}
		if test.wantCycle {
			// 玩家点掉之后落地不能自己恢复：SET_AIR_CYCLE false 仍然关得掉。
			off := Order{Type: "SET_AIR_CYCLE", AircraftIDs: []string{aircraft.ID}, Cycle: false}
			if err := ValidateGroundAirOrder(state, off); err != nil {
				t.Fatalf("关闭循环被拒：%v", err)
			}
			ApplyGroundAirOrder(&state, off)
			if aircraft.OnCycle || !aircraft.CycleOptOut {
				t.Fatalf("SET_AIR_CYCLE false 后应保持关闭：%+v", aircraft)
			}
		}
	}
}
