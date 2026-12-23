package game

import (
	"fmt"
	"strings"
	"testing"
)

func fourteenPlaneCarrierState(t *testing.T) (State, *Unit, []string) {
	t.Helper()
	state := sandboxState(t)
	carrier := state.Units["b-cv-01"]
	for id, unit := range state.Units {
		if unit.Faction == carrier.Faction && IsCarrier(unit) && id != carrier.ID {
			delete(state.Units, id)
		}
	}
	carrier.Deck.Length = 9
	carrier.Deck.BaseLength = 9
	carrier.Card.DeckCapacity = 9
	if carrier.Card.HangarCapacity < 14 {
		carrier.Card.HangarCapacity = 14
	}
	template := state.Aircraft["b-cv-01-dive_bomber-x1"]
	state.Aircraft = map[string]*AirUnit{}
	ids := make([]string, 0, 14)
	for index := 0; index < 14; index++ {
		plane := *template
		plane.ID = fmt.Sprintf("strike-%02d", index+1)
		plane.CarrierID = carrier.ID
		plane.Coord = carrier.Coord
		plane.OriginCoord = carrier.Coord
		plane.TaskID = "strike-14"
		plane.TaskKind = "attack"
		plane.TargetCoord = "0202"
		plane.Status = "service"
		plane.ServiceTurns = 1
		plane.DeckArrived = false
		plane.LandingWait = false
		plane.Damaged = false
		plane.Maintenance = 0
		plane.OnCycle = false
		plane.CycleOptOut = true
		applyLoadoutChoice(&plane, LoadoutBombTank)
		state.Aircraft[plane.ID] = &plane
		ids = append(ids, plane.ID)
	}
	carrier.Card.Aircraft = len(ids)
	return state, carrier, ids
}

func TestCarrierStrikeLaunchAndDepartureTimeline(t *testing.T) {
	state, carrier, ids := fourteenPlaneCarrierState(t)
	initialRange := state.Aircraft[ids[0]].Range()

	AdvanceAviation(&state)
	for index, id := range ids {
		want := "service"
		if index < 6 {
			want = "elevator"
		}
		if state.Aircraft[id].Status != want {
			t.Fatalf("提升回合 %s 应为 %s，实际 %s", id, want, state.Aircraft[id].Status)
		}
	}

	AdvanceAviation(&state)
	for index, id := range ids {
		plane := state.Aircraft[id]
		switch {
		case index < 6:
			if plane.Status != "deck" || !plane.DeckArrived || plane.Range() != initialRange {
				t.Fatalf("首批提升后只能在甲板等待：%+v", plane)
			}
		case index < 9:
			if plane.Status != "elevator" {
				t.Fatalf("首批占用 6 个甲板位后，第二批只能提升 3 个：%+v", plane)
			}
		default:
			if plane.Status != "service" {
				t.Fatalf("剩余飞机应等待下一次提升：%+v", plane)
			}
		}
	}

	AdvanceAviation(&state)
	for index, id := range ids {
		plane := state.Aircraft[id]
		switch {
		case index < 6:
			if plane.Status != "attack_holding" || plane.Range() != initialRange {
				t.Fatalf("首批应在独立回合放飞且尚未耗油：%+v", plane)
			}
		case index < 9:
			if plane.Status != "deck" || !plane.DeckArrived {
				t.Fatalf("第二批提升后不能直接放飞：%+v", plane)
			}
		default:
			if plane.Status != "elevator" {
				t.Fatalf("首批放飞后最后 5 个算子应开始提升：%+v", plane)
			}
		}
	}

	AdvanceAviation(&state)
	for index, id := range ids {
		plane := state.Aircraft[id]
		switch {
		case index < 6:
			if plane.Status != "attack_holding" || plane.Range() != initialRange-1 {
				t.Fatalf("首批等待时应消耗 1 航程：%+v", plane)
			}
		case index < 9:
			if plane.Status != "attack_holding" || plane.Range() != initialRange {
				t.Fatalf("第二批应在独立回合放飞：%+v", plane)
			}
		default:
			if plane.Status != "deck" || !plane.DeckArrived {
				t.Fatalf("最后一批提升后不能直接放飞：%+v", plane)
			}
		}
	}

	AdvanceAviation(&state)
	for index, id := range ids {
		plane := state.Aircraft[id]
		if plane.Status != "attack" {
			t.Fatalf("全员升空后应转为统一离场状态：%+v", plane)
		}
		wantRange := initialRange
		if index < 6 {
			wantRange -= 2
		} else if index < 9 {
			wantRange--
		}
		if plane.Range() != wantRange {
			t.Fatalf("最后一批放飞时 %s 航程应为 %d，实际 %d", id, wantRange, plane.Range())
		}
	}

	AdvanceAviation(&state)
	for index, id := range ids {
		plane := state.Aircraft[id]
		if Distance(plane.Coord, carrier.Coord) != 2 {
			t.Fatalf("编队应在离场后的下一回合共同前进 2 hex：%s at %s", id, plane.Coord)
		}
		wantRange := initialRange - 2
		if index < 6 {
			wantRange -= 2
		} else if index < 9 {
			wantRange--
		}
		if plane.Range() != wantRange {
			t.Fatalf("共同前进后 %s 航程应为 %d，实际 %d", id, wantRange, plane.Range())
		}
	}
}

func TestCarrierLandingAndLoweringTimeline(t *testing.T) {
	state, carrier, ids := fourteenPlaneCarrierState(t)
	carrier.Card.Aircraft = 0
	for _, id := range ids {
		plane := state.Aircraft[id]
		plane.Status = "cap"
		plane.TaskKind = "cap"
		plane.TaskID = "recovery-14"
		plane.TargetCoord = ""
		plane.Returning = true
		plane.OnCycle = false
		plane.CycleOptOut = true
		plane.SetRange(30)
	}

	AdvanceAviation(&state)
	for _, id := range ids {
		plane := state.Aircraft[id]
		if plane.Status != "recovery" || !plane.Returning || !plane.LandingWait || plane.Range() != 30 {
			t.Fatalf("抵达回合只应进入等待降落队列：%+v", plane)
		}
	}

	AdvanceAviation(&state)
	for index, id := range ids {
		plane := state.Aircraft[id]
		switch {
		case index < 6:
			if plane.Status != "elevator" || plane.Returning {
				t.Fatalf("升降机容量内的 6 个算子应着舰并开始下降：%+v", plane)
			}
		case index < 9:
			if plane.Status != "recovery" || plane.Returning || plane.Range() != 30 {
				t.Fatalf("甲板容量内但升降机容量外的 3 个算子应留在甲板等待下降：%+v", plane)
			}
		default:
			if plane.Status != "recovery" || !plane.Returning || plane.Range() != 29 {
				t.Fatalf("甲板容量外的飞机应排队并耗油：%+v", plane)
			}
		}
	}

	AdvanceAviation(&state)
	for index, id := range ids {
		plane := state.Aircraft[id]
		switch {
		case index < 6:
			if plane.Status != "hangar" {
				t.Fatalf("本回合应完成首批下降：%+v", plane)
			}
		case index < 9:
			if plane.Status != "elevator" || plane.Returning {
				t.Fatalf("甲板等待的 3 个算子应接续下降：%+v", plane)
			}
		default:
			if plane.Status != "recovery" || !plane.Returning || plane.Range() != 28 {
				t.Fatalf("下降回合不应同时补降下一批：%+v", plane)
			}
		}
	}

	AdvanceAviation(&state)
	for index, id := range ids {
		plane := state.Aircraft[id]
		if index < 9 {
			if plane.Status != "hangar" {
				t.Fatalf("前两批 9 个算子应全部回到机库：%+v", plane)
			}
		} else if plane.Status != "recovery" || !plane.Returning || plane.Range() != 27 {
			t.Fatalf("最后 5 个算子应继续等待下一次着舰窗口：%+v", plane)
		}
	}

	AdvanceAviation(&state)
	for index, id := range ids {
		if index >= 9 && (state.Aircraft[id].Status != "elevator" || state.Aircraft[id].Returning) {
			t.Fatalf("最后 5 个算子应着舰并开始下降：%+v", state.Aircraft[id])
		}
	}
	AdvanceAviation(&state)
	for _, id := range ids {
		if plane := state.Aircraft[id]; plane == nil || plane.Status != "hangar" || plane.Returning {
			t.Fatalf("最终全部飞机应回到机库：%+v", plane)
		}
	}
	if carrier.Card.Aircraft != 14 {
		t.Fatalf("回收完成后在舰机数应为 14，实际 %d", carrier.Card.Aircraft)
	}
}

func TestCarrierLandingPrioritizesLowestRemainingRange(t *testing.T) {
	state, carrier, ids := fourteenPlaneCarrierState(t)
	carrier.Card.Aircraft = 0
	carrier.Deck.Length = 1
	carrier.Deck.BaseLength = 1
	carrier.Card.DeckCapacity = 1
	for _, id := range ids {
		plane := state.Aircraft[id]
		plane.Status = "recovery"
		plane.Returning = true
		plane.LandingWait = false
		plane.OnCycle = false
		plane.CycleOptOut = true
		plane.SetRange(30)
	}
	state.Aircraft[ids[1]].SetRange(2)
	state.Aircraft[ids[2]].SetRange(1)

	AdvanceAviation(&state)

	if plane := state.Aircraft[ids[2]]; plane.Status != "elevator" || plane.Returning || plane.Range() != 1 {
		t.Fatalf("剩余航程最低的算子应优先着舰且不额外耗油：%+v", plane)
	}
	if plane := state.Aircraft[ids[1]]; plane.Status != "recovery" || !plane.Returning || plane.Range() != 1 {
		t.Fatalf("次低油量算子应继续排队并消耗 1 航程：%+v", plane)
	}
	for _, id := range ids {
		if id == ids[1] || id == ids[2] {
			continue
		}
		if plane := state.Aircraft[id]; plane.Status != "recovery" || !plane.Returning || plane.Range() != 29 {
			t.Fatalf("高油量算子不应占用首个降落位置：%+v", plane)
		}
	}
	view := VisibleAviation(state, "B")
	if len(view.LandingQueues) != 1 || len(view.LandingQueues[0].Aircraft) != len(ids)-1 || view.LandingQueues[0].Aircraft[0].ID != ids[1] {
		t.Fatalf("界面降落队列也应按剩余航程升序排列：%+v", view.LandingQueues)
	}
}

func TestAutoCycleDoesNotRestartIntoNight(t *testing.T) {
	state := sandboxState(t)
	state.Timeline = &Timeline{TurnMinutes: 20, ServiceStart: "04:00", LaunchStart: "05:20", RecoverBy: "19:40"}
	state.TurnsPerDay = 72
	state.DayHours = 4
	state.Turn = 189
	state.Night = false
	plane := state.Aircraft["b-cv-01-fighter-x1"]
	plane.Status = "hangar"
	plane.OnCycle = true
	plane.CycleKind = "cap"
	plane.CycleTaskID = "cap-TG-B"
	plane.CycleOptOut = false
	if got := turnsUntilNight(state); got != 3 {
		t.Fatalf("测试时间线应在第 192 回合入夜，距天黑 %d 回合", got)
	}
	if events := restartCycledTask(&state, plane); len(events) != 0 {
		t.Fatalf("来不及完成整备、放飞、返航和下降时不应重启：%+v", events)
	}
	if plane.Status != "hangar" || !plane.OnCycle {
		t.Fatalf("应在机库等待而不是永久取消循环：%+v", plane)
	}

	state.Turn = 217
	restartCycledTask(&state, plane)
	if plane.Status != "service" || !plane.OnCycle {
		t.Fatalf("次日时间窗充足后应恢复自动整备：remaining=%d sortie=%d service=%v plane=%+v", turnsUntilNight(state), cycleSortieTurns(state, plane), state.ServiceWindowOpen(), plane)
	}
}

func TestNoNewLaunchWhenNextTurnIsNight(t *testing.T) {
	state := sandboxState(t)
	state.Timeline = &Timeline{TurnMinutes: 20, ServiceStart: "04:00", LaunchStart: "05:20", RecoverBy: "19:40"}
	state.TurnsPerDay = 72
	state.DayHours = 4
	state.Turn = 191
	state.Night = false
	plane := state.Aircraft["b-cv-01-fighter-x1"]
	setAircraftReady(&state, "cap", plane.ID)
	plane.TaskID = "cap-TG-B"
	plane.TaskKind = "cap"
	plane.DeckArrived = false

	events := launchReadyTasks(&state)
	if plane.Status != "deck" || plane.Launched || !hasEvent(events, "air_launch_delayed") {
		t.Fatalf("下一回合入夜时应取消新放飞：status=%s events=%+v", plane.Status, events)
	}
	order := Order{Type: "LAUNCH_CAP", AircraftID: plane.ID}
	plane.TaskID = ""
	plane.TaskKind = ""
	if err := ValidateAirOrder(state, "B", order); err == nil || !strings.Contains(err.Error(), "入夜") {
		t.Fatalf("手动直接起飞也应在临入夜时被拒绝：%v", err)
	}
}
