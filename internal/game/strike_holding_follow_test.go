package game

import "testing"

func TestAttackHoldingFollowsCarrierAfterFleetMovement(t *testing.T) {
	state := sandboxState(t)
	carrier := state.Units["b-cv-01"]
	fleetID := FleetKey(carrier)
	for _, unit := range state.Units {
		if FleetKey(unit) != fleetID {
			continue
		}
		unit.MoveCooldown = 0
		unit.Card.SpeedClass = "fast"
		unit.Card.MoveCycle = []int{1}
	}
	moves := LegalMoves(state, carrier)
	if len(moves) == 0 {
		t.Fatal("高速航母舰队没有可用移动格")
	}
	destination := moves[0]
	origin := carrier.Coord

	holding := state.Aircraft["b-cv-01-dive_bomber-x1"]
	holding.Status = "attack_holding"
	holding.TaskID = "strike-follow"
	holding.TaskKind = "attack"
	holding.Coord = origin
	holding.OriginCoord = origin
	holding.TargetCoord = "0101"
	holding.SetRange(20)

	waiting := state.Aircraft["b-cv-01-dive_bomber-x2"]
	waiting.Status = "service"
	waiting.ServiceTurns = 0
	waiting.TaskID = holding.TaskID
	waiting.TaskKind = "attack"
	waiting.TargetCoord = holding.TargetCoord

	ResolveOrders(&state, []Order{{Type: "SET_MOVE", UnitID: carrier.ID, Coord: destination}})
	if carrier.Coord != destination {
		t.Fatalf("舰队没有按高速周期移动：coord=%s destination=%s", carrier.Coord, destination)
	}
	if holding.Status != "attack_holding" {
		t.Fatalf("测试编队应仍在等待集结，实际状态=%s", holding.Status)
	}
	if holding.Coord != destination {
		t.Fatalf("等待集结的打击编队留在旧位置：coord=%s carrier=%s", holding.Coord, carrier.Coord)
	}
	if holding.OriginCoord != origin {
		t.Fatalf("跟随母舰不应改写真实起飞点：origin=%s expected=%s", holding.OriginCoord, origin)
	}
	for _, task := range VisibleAviation(state, "B").Tasks {
		if task.ID == holding.TaskID && task.CurrentCoord != destination {
			t.Fatalf("任务卡没有使用跟随后的坐标：current=%s expected=%s", task.CurrentCoord, destination)
		}
	}
}

func TestReturningHoldingAircraftDoesNotSnapBackToCarrier(t *testing.T) {
	state := sandboxState(t)
	carrier := state.Units["b-cv-01"]
	plane := state.Aircraft["b-cv-01-dive_bomber-x1"]
	plane.Status = "attack_holding"
	plane.TaskID = "strike-return"
	plane.TaskKind = "attack"
	plane.Coord = "0506"
	plane.OriginCoord = carrier.Coord
	plane.TargetCoord = "0101"
	plane.Returning = true
	plane.SetRange(20)
	carrier.Coord = "0303"

	syncAttackHoldingPositions(&state)
	if plane.Coord == carrier.Coord {
		t.Fatalf("位置同步把返航中的算子拉回母舰：coord=%s", plane.Coord)
	}
	AdvanceAviation(&state)
	if plane.Coord == carrier.Coord {
		t.Fatalf("返航中的算子被错误拉回母舰：coord=%s", plane.Coord)
	}
}
