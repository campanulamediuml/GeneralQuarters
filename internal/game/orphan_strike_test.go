package game

import "testing"

// 规则书 9.5：母舰沉没不召回已经在路上的打击编队，按原任务打完再走备降流程。
func TestOrphanStrikeKeepsFlyingToTarget(t *testing.T) {
	state := sandboxState(t)
	origin := state.Units["b-cv-01"]
	origin.Coord = "0101"
	plane := &AirUnit{AircraftState: AircraftState{
		ID: "orphan-strike", Faction: "B", Kind: "dive_bomber", Model: "D3A",
		Status: "attack", Strength: 4, AntiShip: 3, TaskID: "orphan-strike", TaskKind: "attack",
		Coord: "0303", OriginCoord: origin.Coord, RemainingRange: 20, MaxRange: 20, TargetCoord: "0301",
	}, CarrierID: origin.ID}
	state.Aircraft = map[string]*AirUnit{plane.ID: plane}
	sinkUnit(&state, origin)

	AdvanceAviation(&state)

	if plane.Returning || plane.Status != "attack" {
		t.Fatalf("母舰沉没后打击编队不应被召回：status=%s returning=%v", plane.Status, plane.Returning)
	}
	if Distance(plane.Coord, plane.TargetCoord) >= Distance("0303", plane.TargetCoord) {
		t.Fatalf("打击编队应继续飞向目标：coord=%s target=%s", plane.Coord, plane.TargetCoord)
	}
}

// 已接敌的孤儿打击编队照常结算空袭，之后才转入返航备降。
func TestOrphanStrikeResolvesThenDiverts(t *testing.T) {
	state := sandboxState(t)
	state.Turn = 5
	state.Timeline = nil
	state.Night = false
	origin := state.Units["b-cv-01"]
	sibling := state.Units["b-cv-02"]
	target := state.Units["a2-cv-01"]
	if origin == nil || sibling == nil || target == nil {
		t.Fatal("沙盒缺少测试用航母")
	}
	origin.Coord = "0101"
	sibling.Coord = "0105"
	target.Coord = "0808"
	target.Card.HeavyAA = 0
	target.Card.LightAA = 0
	origin.FleetID = "TG-ORPHAN"
	sibling.FleetID = "TG-ORPHAN"
	for id := range state.Units {
		if id != origin.ID && id != sibling.ID && id != target.ID {
			delete(state.Units, id)
		}
	}
	plane := &AirUnit{AircraftState: AircraftState{
		ID: "orphan-raid", Faction: "B", Kind: "dive_bomber", Model: "D3A",
		Status: "attack", Engaged: true, Striking: true, Strength: 4, AntiShip: 6, AirCombat: 1, Loadout: LoadoutBomb,
		TaskID: "orphan-raid", TaskKind: "attack", Coord: "0808", OriginCoord: origin.Coord,
		RemainingRange: 20, MaxRange: 20, TargetCoord: target.Coord, TargetFleetID: FleetKey(target),
	}, CarrierID: origin.ID}
	state.Aircraft = map[string]*AirUnit{plane.ID: plane}
	sinkUnit(&state, origin)

	events := AdvanceAviation(&state)

	if len(state.AirCombats) == 0 {
		t.Fatalf("孤儿打击编队应照常结算空袭：%+v", events)
	}
	if !plane.Returning {
		t.Fatalf("空袭结算后应转入返航：status=%s returning=%v", plane.Status, plane.Returning)
	}

	AdvanceAviation(&state)

	if plane.CarrierID != origin.ID {
		t.Fatalf("返回原舰队途中不应提前改绑其他航母：carrier=%s", plane.CarrierID)
	}
	if plane.Coord == sibling.Coord {
		t.Fatal("本用例应停留在返航途中，实际接舰由回收队列测试覆盖")
	}
}
