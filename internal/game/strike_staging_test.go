package game

import "testing"

// sandboxStrikeTarget 给 faction 挑一个服务端认可打击的坐标：优先用情报上的舰队位置，
// 没有情报就退到对方机场（机场始终可以直接打）。
func sandboxStrikeTarget(t *testing.T, state State, faction string) string {
	t.Helper()
	for _, contact := range state.Contacts[faction] {
		if contact != nil && contact.Level > 0 && contact.Faction != faction {
			return intelDisplayCoord(*contact)
		}
	}
	for _, airfield := range state.Airfields {
		if airfield != nil && airfield.Faction != faction {
			return airfield.Coord
		}
	}
	t.Fatal("沙盒里没有可打击的目标")
	return ""
}

func findAirTask(view AviationView, taskID string) *AirTask {
	for index := range view.Tasks {
		if view.Tasks[index].ID == taskID {
			return &view.Tasks[index]
		}
	}
	return nil
}

// 准备打击：甲板上已经挂弹待发的飞机拖进打击栏，只编入编队、原地待命。
// 以前它一拖进去就升空，在舰队上空烧油等目标。
func TestStagedStrikeKeepsReadyDeckAircraftAboard(t *testing.T) {
	state := sandboxState(t)
	target := sandboxStrikeTarget(t, state, "A")
	setAircraftReady(&state, "attack", "a2-cv-01-dive_bomber-x1")
	plane := state.Aircraft["a2-cv-01-dive_bomber-x1"]
	order := Order{Type: "LAUNCH_STRIKE", AircraftIDs: []string{plane.ID}, Lane: 1}
	if err := ValidateAirOrder(state, "A", order); err != nil {
		t.Fatalf("准备打击被拒：%v", err)
	}
	ApplyAirOrder(&state, order)
	if plane.TaskKind != "attack" || plane.TaskID == "" || plane.Status != "deck" || airborne(plane) {
		t.Fatalf("未选目标的打击编队应留在甲板待命：kind=%s task=%q status=%s", plane.TaskKind, plane.TaskID, plane.Status)
	}
	task := findAirTask(VisibleAviation(state, "A"), plane.TaskID)
	if task == nil || !task.Staged || task.TargetCoord != "" {
		t.Fatalf("视图应把没选目标的打击编队标成准备打击：%+v", task)
	}
	// 不选目标，结算几个回合也不放飞。
	for turn := 0; turn < 3; turn++ {
		AdvanceAviation(&state)
	}
	if airborne(plane) {
		t.Fatalf("没选目标不该放飞，实际 %s", plane.Status)
	}
	// 选定目标之后的下一次结算才起飞（单机成队，升空即离场）。
	ApplyAirOrder(&state, Order{Type: "SET_STRIKE_TARGET", AircraftID: plane.TaskID, TaskID: plane.TaskID, Coord: target})
	AdvanceAviation(&state)
	if !airborne(plane) {
		t.Fatalf("选定目标后应从甲板起飞，实际 %s", plane.Status)
	}
	if staged := findAirTask(VisibleAviation(state, "A"), plane.TaskID); staged == nil || staged.Staged {
		t.Fatalf("已有目标的编队不再是准备打击：%+v", staged)
	}
}

// 机库里的准备打击：照常整备，整备完留在机库；选定目标后才进升降机。
func TestStagedStrikeStaysInHangarUntilTargetChosen(t *testing.T) {
	state := sandboxState(t)
	target := sandboxStrikeTarget(t, state, "A")
	ids := []string{"a2-cv-01-dive_bomber-x1", "a2-cv-01-dive_bomber-x2"}
	ApplyAirOrder(&state, Order{Type: "LAUNCH_STRIKE", AircraftIDs: ids})
	taskID := state.Aircraft[ids[0]].TaskID
	scheduleElevators(&state)
	scheduleElevators(&state)
	for _, id := range ids {
		plane := state.Aircraft[id]
		if plane.Status != "service" || plane.ServiceTurns != 1 {
			t.Fatalf("准备打击应整备完留在机库：%s status=%s turns=%d", id, plane.Status, plane.ServiceTurns)
		}
	}
	ApplyAirOrder(&state, Order{Type: "SET_STRIKE_TARGET", AircraftID: taskID, TaskID: taskID, Coord: target})
	scheduleElevators(&state)
	for _, id := range ids {
		if plane := state.Aircraft[id]; plane.Status != "elevator" {
			t.Fatalf("选定目标后整组应一起提升：%s status=%s", id, plane.Status)
		}
	}
}

// 放飞窗口没开（04:00–05:20）时，带目标的打击照旧被拒；准备打击不起飞，所以照常可以编组。
func TestStagingStrikeIgnoresLaunchWindow(t *testing.T) {
	state := sandboxState(t)
	state.Timeline = &Timeline{TurnMinutes: 20, ServiceStart: "04:00", LaunchStart: "05:20", RecoverBy: "19:40"}
	state.TurnsPerDay = 72
	state.DayHours = 4.5
	state.Turn = 1
	if !state.ServiceWindowOpen() || state.LaunchWindowOpen() {
		t.Fatalf("前置条件：应在整备窗口内、放飞窗口外")
	}
	target := sandboxStrikeTarget(t, state, "A")
	setAircraftReady(&state, "attack", "a2-cv-01-dive_bomber-x1")
	plane := state.Aircraft["a2-cv-01-dive_bomber-x1"]
	staging := Order{Type: "LAUNCH_STRIKE", AircraftIDs: []string{plane.ID}}
	if err := ValidateAirOrder(state, "A", staging); err != nil {
		t.Fatalf("准备打击不放飞，不该受放飞窗口限制：%v", err)
	}
	ApplyAirOrder(&state, staging)
	if airborne(plane) || plane.Status != "deck" {
		t.Fatalf("准备打击应留在甲板，实际 %s", plane.Status)
	}
	if err := ValidateAirOrder(state, "A", Order{Type: "LAUNCH_STRIKE", AircraftIDs: []string{plane.ID}, Coord: target}); err == nil {
		t.Fatal("带目标的打击要立刻起飞，放飞窗口外仍应被拒")
	}
}

// 选目标前的预估：不改状态，数字和确认之后任务卡上的预估一致；目标不合法时和真正下发报同一句。
func TestPreviewStrikeMatchesCommittedTimeline(t *testing.T) {
	state := sandboxState(t)
	state.TurnsPerDay = 72
	state.DayHours = 12
	target := sandboxStrikeTarget(t, state, "A")
	setAircraftReady(&state, "attack", "a2-cv-01-dive_bomber-x1")
	plane := state.Aircraft["a2-cv-01-dive_bomber-x1"]
	ApplyAirOrder(&state, Order{Type: "LAUNCH_STRIKE", AircraftIDs: []string{plane.ID}})

	preview, err := PreviewStrike(state, "A", plane.TaskID, nil, target, "")
	if err != nil {
		t.Fatalf("预估失败：%v", err)
	}
	if plane.TargetCoord != "" || airborne(plane) {
		t.Fatalf("预估不能改状态：target=%q status=%s", plane.TargetCoord, plane.Status)
	}
	if preview.TurnsToTarget <= 0 || preview.TurnsToLanded <= preview.TurnsToTarget || preview.ETATarget == "" || preview.ETALanded == "" {
		t.Fatalf("预估时间表不完整：%+v", preview)
	}

	ApplyAirOrder(&state, Order{Type: "SET_STRIKE_TARGET", AircraftID: plane.TaskID, TaskID: plane.TaskID, Coord: target})
	task := findAirTask(VisibleAviation(state, "A"), plane.TaskID)
	if task == nil {
		t.Fatal("确认后编队应仍在任务栏")
	}
	if task.TurnsToTarget != preview.TurnsToTarget || task.TurnsToLanded != preview.TurnsToLanded {
		t.Fatalf("弹窗与任务卡预估不一致：弹窗 %d/%d，任务卡 %d/%d", preview.TurnsToTarget, preview.TurnsToLanded, task.TurnsToTarget, task.TurnsToLanded)
	}

	if _, err := PreviewStrike(state, "A", plane.TaskID, nil, "9999", ""); err == nil {
		t.Fatal("不在地图内的目标应被拒绝")
	}
	if _, err := PreviewStrike(state, "B", plane.TaskID, nil, target, ""); err == nil {
		t.Fatal("不能预估对方的编队")
	}
}
