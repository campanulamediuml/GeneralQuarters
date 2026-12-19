package game

import (
	"sort"
	"testing"
)

// 航空任务优先级按舰队各自编号：另一支舰队的任务置顶，不会把这支舰队的队列往后挤。
func TestAirTaskPriorityIsPerFleet(t *testing.T) {
	state := sandboxState(t)
	// 把一艘航母拆到同阵营的另一支舰队。
	state.Units["a2-cv-04"].FleetID = "TG-A-2"
	recon := func(id string) {
		ApplyAirOrder(&state, Order{Type: "LAUNCH_RECON", AircraftID: id, Heading: "W", SectorWidth: 60})
	}
	recon("a2-cv-01-dive_bomber-x1")
	recon("a2-cv-01-dive_bomber-x2")
	recon("a2-cv-04-dive_bomber-x1")
	want := map[string]int{"a2-cv-01-dive_bomber-x1": 1, "a2-cv-01-dive_bomber-x2": 2, "a2-cv-04-dive_bomber-x1": 1}
	for id, priority := range want {
		if got := state.Aircraft[id].Priority; got != priority {
			t.Fatalf("%s 优先级应为 %d（各舰队从 1 起编），实际 %d", id, priority, got)
		}
	}
	// 置顶 TG-A-CV 的第二个任务：只有同舰队的第一个任务被挤到 2，TG-A-2 的任务原地不动。
	ApplyAirOrder(&state, Order{Type: "PRIORITIZE_AIR_TASK", AircraftID: "a2-cv-01-dive_bomber-x2"})
	want = map[string]int{"a2-cv-01-dive_bomber-x1": 2, "a2-cv-01-dive_bomber-x2": 1, "a2-cv-04-dive_bomber-x1": 1}
	for id, priority := range want {
		if got := state.Aircraft[id].Priority; got != priority {
			t.Fatalf("置顶后 %s 优先级应为 %d，实际 %d", id, priority, got)
		}
	}
	// 任务栏按舰队分组，队列号是舰队内序号。
	positions := map[string]int{}
	for _, task := range VisibleAviation(state, "A").Tasks {
		for _, id := range task.AircraftIDs {
			positions[id] = task.QueuePosition
		}
	}
	wantPositions := map[string]int{"a2-cv-01-dive_bomber-x1": 2, "a2-cv-01-dive_bomber-x2": 1, "a2-cv-04-dive_bomber-x1": 1}
	for id, position := range wantPositions {
		if got := positions[id]; got != position {
			t.Fatalf("%s 队列位置应为 %d，实际 %d（全部 %v）", id, position, got, positions)
		}
	}
}

// 机场编队的优先级同理按机场各自编号；置顶时同机场已经排 1 的编队也会被挤到 2，不再并列。
func TestGroundAirTaskPriorityIsPerAirfield(t *testing.T) {
	state := coralCombatState(t)
	byAirfield := map[string][]*AirfieldAirUnit{}
	for _, id := range sortedGroundAirIDsByFaction(state, "A") {
		aircraft := state.GroundAir[id]
		byAirfield[aircraft.AirfieldID] = append(byAirfield[aircraft.AirfieldID], aircraft)
	}
	ids := make([]string, 0, len(byAirfield))
	for id := range byAirfield {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return len(byAirfield[ids[i]]) > len(byAirfield[ids[j]]) })
	if len(ids) < 2 || len(byAirfield[ids[0]]) < 2 {
		t.Fatalf("珊瑚海美军需要两个机场且其中一个至少两架飞机，实际 %v", ids)
	}
	busy, quiet := byAirfield[ids[0]], byAirfield[ids[1]]
	first, second, other := busy[0], busy[1], quiet[0]
	for index, aircraft := range []*AirfieldAirUnit{first, second, other} {
		aircraft.TaskID = "p-" + aircraft.ID
		aircraft.TaskKind = "strike"
		aircraft.Status = "hangar"
		aircraft.Priority = index + 1
	}
	ApplyGroundAirOrder(&state, Order{Type: "PRIORITIZE_AIR_TASK", AircraftID: second.ID})
	if second.Priority != 1 {
		t.Fatalf("置顶的编队应为 1，实际 %d", second.Priority)
	}
	if first.Priority != 2 {
		t.Fatalf("同机场原排 1 的编队应被挤到 2，实际 %d", first.Priority)
	}
	if other.Priority != 3 {
		t.Fatalf("别的机场的编队不该受影响，应保持 3，实际 %d", other.Priority)
	}
	positions := map[string]int{}
	for _, task := range GroundAviationView(state, "A").Tasks {
		for _, aircraft := range task.Aircraft {
			positions[aircraft.ID] = task.QueuePosition
		}
	}
	if positions[second.ID] != 1 || positions[first.ID] != 2 || positions[other.ID] != 1 {
		t.Fatalf("队列号应为机场内序号 1/2/1，实际 %v", positions)
	}
}
