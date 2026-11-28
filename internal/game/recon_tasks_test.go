package game

import (
	"fmt"
	"sort"
	"strings"
	"testing"
)

func reconOrganizationState(seed uint64) State {
	state := State{
		RNGState: seed, Doctrines: map[string]string{},
		Units: map[string]*Unit{}, Aircraft: map[string]*AirUnit{},
		ReconTasks: map[string]*ReconTaskTemplate{}, RetiredReconTasks: map[string]bool{},
	}
	for _, carrier := range []*Unit{
		shellTestShip("cv-a", "CV", 4, 4), shellTestShip("cv-b", "CV", 4, 4),
	} {
		carrier.Coord = "0303"
		carrier.Card.HangarCapacity = 8
		carrier.Card.ElevatorCount = 1
		carrier.Deck = &FlightDeck{Length: 4, BaseLength: 4, Elevators: []*AircraftElevator{{ID: carrier.ID + "-el", Status: "idle", Capacity: 4}}}
		state.Units[carrier.ID] = carrier
	}
	state.Units["cv-a"].FleetID = "fleet-a"
	state.Units["cv-b"].FleetID = "fleet-b"
	for _, escort := range []*Unit{shellTestShip("dd-a", "DD", 2, 4), shellTestShip("dd-b", "DD", 2, 4)} {
		escort.Coord = "0303"
		state.Units[escort.ID] = escort
	}
	state.Units["dd-a"].FleetID = "fleet-a"
	state.Units["dd-b"].FleetID = "fleet-b"
	for _, item := range []struct {
		id, fleet, carrier, heading string
		lane                        int
	}{
		{id: "a-w", fleet: "fleet-a", carrier: "cv-a", heading: "W", lane: 1},
		{id: "a-nw", fleet: "fleet-a", carrier: "cv-a", heading: "NW", lane: 2},
		{id: "b-sw", fleet: "fleet-b", carrier: "cv-b", heading: "SW", lane: 1},
		{id: "b-ne", fleet: "fleet-b", carrier: "cv-b", heading: "NE", lane: 2},
	} {
		state.ReconTasks[item.id] = &ReconTaskTemplate{
			ID: item.id, Faction: "A", FleetID: item.fleet, Heading: item.heading,
			SectorWidth: 60, ReconRadius: 8, Priority: item.lane, Lane: item.lane,
		}
		planeID := item.id + "-plane"
		state.Aircraft[planeID] = &AirUnit{
			ID: planeID, CarrierID: item.carrier, Faction: "A", Kind: "dive_bomber", Model: "SBD",
			Status: "recon", TaskID: item.id, TaskKind: "recon", TaskLane: item.lane,
			Coord: "0404", OriginCoord: "0303", Heading: item.heading, SectorWidth: 60, ReconRadius: 8,
			MaxRange: 16, RemainingRange: 12, Priority: item.lane,
			OnCycle: true, CycleKind: "recon", CycleTaskID: item.id, CycleHeading: item.heading, CycleSector: 60,
		}
	}
	return state
}

func retainedReconTaskIDs(state State, fleetID string) []string {
	ids := []string{}
	for id, template := range state.ReconTasks {
		if template.FleetID == fleetID && !state.RetiredReconTasks[id] {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}

func TestMergeFleetRandomlyKeepsTwoReconTasks(t *testing.T) {
	signatures := map[string]bool{}
	for seed := uint64(1); seed <= 12; seed++ {
		state := reconOrganizationState(seed)
		ApplyImmediateOrganization(&state, Order{Type: "MERGE_FLEET", UnitID: "cv-a", TargetUnitID: "cv-b"})
		retained := retainedReconTaskIDs(state, "fleet-b")
		if len(retained) != 2 || len(state.ReconTasks) != 2 {
			t.Fatalf("合并后应只保留两个侦察模板，实际 %v", retained)
		}
		if len(state.RetiredReconTasks) != 2 {
			t.Fatalf("另外两个模板应被撤销，实际 %v", state.RetiredReconTasks)
		}
		for _, aircraft := range state.Aircraft {
			if aircraft.Status != "recon" || !airborne(aircraft) {
				t.Fatalf("合并不应中断正在执行的侦察：%+v", aircraft)
			}
		}
		view := VisibleAviation(state, "A")
		visible := 0
		for _, task := range view.Tasks {
			if task.FleetID == "fleet-b" && !task.Retired {
				visible++
			}
		}
		if visible != 2 {
			t.Fatalf("面板投影应只有两个保留任务，实际 %d", visible)
		}
		signatures[strings.Join(retained, ",")] = true
	}
	if len(signatures) < 2 {
		t.Fatalf("保留任务应使用对局 RNG 随机选择，实际始终为 %v", signatures)
	}
}

func TestReorganizeHexMergeAlsoKeepsTwoReconTasks(t *testing.T) {
	state := reconOrganizationState(21)
	ApplyImmediateOrganization(&state, Order{
		Type: "REORGANIZE_HEX", Coord: "0303",
		Assignments: map[string]string{"cv-a": "fleet-b", "cv-b": "fleet-b", "dd-a": "fleet-b", "dd-b": "fleet-b"},
	})
	if got := retainedReconTaskIDs(state, "fleet-b"); len(got) != 2 {
		t.Fatalf("REORGANIZE_HEX 合并后应只保留两个侦察模板，实际 %v", got)
	}
	if len(state.RetiredReconTasks) != 2 {
		t.Fatalf("REORGANIZE_HEX 合并应撤销另外两个模板，实际 %v", state.RetiredReconTasks)
	}
}

func TestSplitFleetCopiesReconTasksWithoutCopyingAircraft(t *testing.T) {
	state := reconOrganizationState(31)
	for id, template := range state.ReconTasks {
		if template.FleetID == "fleet-b" {
			delete(state.ReconTasks, id)
			delete(state.Aircraft, id+"-plane")
		}
	}
	delete(state.Units, "cv-b")
	movedCarrier := shellTestShip("cv-a2", "CV", 4, 4)
	movedCarrier.FleetID = "fleet-a"
	movedCarrier.Coord = "0303"
	movedCarrier.Card.HangarCapacity = 8
	movedCarrier.Card.ElevatorCount = 1
	movedCarrier.Deck = &FlightDeck{Length: 4, BaseLength: 4, Elevators: []*AircraftElevator{{ID: "cv-a2-el", Status: "idle", Capacity: 4}}}
	state.Units[movedCarrier.ID] = movedCarrier
	state.Aircraft["a-nw-plane"].CarrierID = movedCarrier.ID

	ApplySplitFleet(&state, Order{Type: "SPLIT_FLEET", UnitID: "cv-a", SplitIDs: []string{movedCarrier.ID}})
	newFleetID := FleetKey(movedCarrier)
	oldTasks := retainedReconTaskIDs(state, "fleet-a")
	newTasks := retainedReconTaskIDs(state, newFleetID)
	if len(oldTasks) != 2 || len(newTasks) != 2 || len(state.ReconTasks) != 4 {
		t.Fatalf("拆分应由两个模板复制成四个，实际旧 %v 新 %v", oldTasks, newTasks)
	}
	if len(state.Aircraft) != 2 {
		t.Fatalf("复制任务不能复制飞机，实际有 %d 个算子", len(state.Aircraft))
	}
	for _, id := range newTasks {
		if heading := state.ReconTasks[id].Heading; heading != "W" && heading != "NW" {
			t.Fatalf("复制模板参数错误：%+v", state.ReconTasks[id])
		}
		if len(taskAircraft(state, id)) != 0 {
			t.Fatalf("复制出来的模板不应直接占有原飞机：%s", id)
		}
	}
	if got := state.Aircraft["a-nw-plane"].TaskID; got != "a-nw" {
		t.Fatalf("正在执行任务的飞机仍应保留原任务，实际 %s", got)
	}
}

func TestRetiredReconAircraftJoinsRandomRetainedCycleAfterLanding(t *testing.T) {
	state := reconOrganizationState(41)
	ApplyImmediateOrganization(&state, Order{Type: "MERGE_FLEET", UnitID: "cv-a", TargetUnitID: "cv-b"})
	retained := retainedReconTaskIDs(state, "fleet-b")
	var aircraft *AirUnit
	for _, id := range sortedAirUnitIDs(state) {
		if state.RetiredReconTasks[state.Aircraft[id].TaskID] {
			aircraft = state.Aircraft[id]
			break
		}
	}
	if aircraft == nil {
		t.Fatal("找不到被撤销任务的空中飞机")
	}
	carrier := state.Units[aircraft.CarrierID]
	aircraft.Coord = carrier.Coord
	aircraft.OnCycle = false
	aircraft.CycleOptOut = true
	landOnCarrier(&state, aircraft, carrier)

	if got := aircraft.TaskID; got != retained[0] && got != retained[1] {
		t.Fatalf("降落后应随机加入两个保留任务之一，实际 %s", got)
	}
	if !aircraft.OnCycle || aircraft.CycleOptOut || aircraft.CycleTaskID != aircraft.TaskID {
		t.Fatalf("降落后应自动进入新任务循环：%+v", aircraft)
	}
	template := state.ReconTasks[aircraft.TaskID]
	if aircraft.CycleHeading != template.Heading || aircraft.CycleSector != template.SectorWidth {
		t.Fatalf("新循环应继承保留任务的航向和扇面：%+v", aircraft)
	}
	aircraft.Status = "hangar"
	restartCycledTask(&state, aircraft)
	if aircraft.Status != "service" || aircraft.TaskID != template.ID || aircraft.Heading != template.Heading {
		t.Fatalf("保留任务没有驱动下一轮整备：%+v", aircraft)
	}
}

func TestSplitReconTemplateAcceptsAircraftAndLandingJoinsLocalCopy(t *testing.T) {
	state := reconOrganizationState(51)
	for id, template := range state.ReconTasks {
		if template.FleetID == "fleet-b" {
			delete(state.ReconTasks, id)
			delete(state.Aircraft, id+"-plane")
		}
	}
	delete(state.Units, "cv-b")
	movedCarrier := shellTestShip("cv-a2", "CV", 4, 4)
	movedCarrier.FleetID = "fleet-a"
	movedCarrier.Coord = "0303"
	movedCarrier.Card.HangarCapacity = 8
	movedCarrier.Card.ElevatorCount = 1
	movedCarrier.Deck = &FlightDeck{Length: 4, BaseLength: 4, Elevators: []*AircraftElevator{{ID: "cv-a2-el", Status: "idle", Capacity: 4}}}
	state.Units[movedCarrier.ID] = movedCarrier
	state.Aircraft["a-nw-plane"].CarrierID = movedCarrier.ID
	ApplySplitFleet(&state, Order{Type: "SPLIT_FLEET", UnitID: "cv-a", SplitIDs: []string{movedCarrier.ID}})
	newFleetID := FleetKey(movedCarrier)
	newTasks := retainedReconTaskIDs(state, newFleetID)

	aircraft := state.Aircraft["a-nw-plane"]
	aircraft.Coord = movedCarrier.Coord
	landOnCarrier(&state, aircraft, movedCarrier)
	if got := aircraft.TaskID; got != newTasks[0] && got != newTasks[1] {
		t.Fatalf("拆分后飞机降落应加入本分队的任务副本，实际 %s", got)
	}
	if state.ReconTasks[aircraft.TaskID].Heading != "NW" {
		t.Fatalf("应加入同方向的复制模板，实际 %s", state.ReconTasks[aircraft.TaskID].Heading)
	}

	newPlane := &AirUnit{ID: "new-plane", CarrierID: movedCarrier.ID, Faction: "A", Kind: "dive_bomber", Model: "SBD", Status: "hangar", BaseRange: 12}
	state.Aircraft[newPlane.ID] = newPlane
	ApplyAirOrder(&state, Order{Type: "LAUNCH_RECON", AircraftIDs: []string{newPlane.ID}, TaskID: newTasks[0]})
	if newPlane.TaskID != newTasks[0] || newPlane.Heading != state.ReconTasks[newTasks[0]].Heading {
		t.Fatalf("空任务模板应能接受飞机并继承参数：%+v", newPlane)
	}
}

func TestReconTemplateIDsRemainUnique(t *testing.T) {
	state := reconOrganizationState(61)
	seen := map[string]bool{}
	for id := range state.ReconTasks {
		seen[id] = true
	}
	for index := 0; index < 20; index++ {
		id := newFlightTag(&state)
		if seen[id] {
			t.Fatalf("任务 ID 重复：%s", id)
		}
		seen[id] = true
		state.ReconTasks[id] = &ReconTaskTemplate{ID: id, Faction: "A", FleetID: fmt.Sprintf("fleet-%d", index)}
	}
}
