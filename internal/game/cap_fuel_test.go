package game

import "testing"

// TestCAPReturnsHomeWhenFuelRunsLow 回归：CAP 油量不够往返时必须自动返航。
// 之前 cap 分支无条件 Spend(1)，飞机一路烧到航程 -5 才被移除，事件只写"燃油耗尽被摧毁"。
func TestCAPReturnsHomeWhenFuelRunsLow(t *testing.T) {
	state := sandboxState(t)
	aircraft := state.Aircraft["b-cv-01-fighter-x1"]
	mother := state.Units[aircraft.CarrierID]
	aircraft.Status = "cap"
	aircraft.Launched = true
	aircraft.TaskID = "cap-test"
	aircraft.TaskKind = "cap"
	aircraft.Coord = mother.Coord
	aircraft.OriginCoord = mother.Coord
	aircraft.SetRange(rtbDistance(state, aircraft))

	AdvanceAviation(&state)

	if !aircraft.Returning {
		t.Fatalf("CAP 剩余航程刚好等于返航距离时应自动返航：%+v", aircraft)
	}
}

// TestCAPReinforcementKeepsIndependentFuel 后加入的满油 CAP 不继承老组余油，两组各自消耗。
func TestCAPReinforcementKeepsIndependentFuel(t *testing.T) {
	state := sandboxState(t)
	carrier := state.Units["b-cv-01"]
	veteran := state.Aircraft["b-cv-01-fighter-x1"]
	veteran.Status = "cap"
	veteran.Launched = true
	veteran.TaskID = "cap-TG-B"
	veteran.TaskKind = "cap"
	veteran.Coord = carrier.Coord
	veteran.OriginCoord = carrier.Coord
	veteran.SetRange(3)

	reinforcement := state.Aircraft["b-cv-01-fighter-x2"]
	reinforcement.Status = "deck"
	reinforcement.ServiceTurns = 1
	reinforcement.Launched = false
	applyLoadoutChoice(reinforcement, LoadoutAir)
	reinforcement.LoadoutManual = true
	order := Order{Type: "LAUNCH_CAP", AircraftID: reinforcement.ID}
	if err := ValidateAirOrder(state, "B", order); err != nil {
		t.Fatalf("新 CAP 算子加入失败：%v", err)
	}
	ApplyAirOrder(&state, order)
	fullRange := reinforcement.MaxRange
	if veteran.Range() != 3 || reinforcement.Range() != fullRange {
		t.Fatalf("加入 CAP 时余油被同步：老组=%d，新组=%d/%d", veteran.Range(), reinforcement.Range(), fullRange)
	}

	AdvanceAviation(&state)
	if veteran.Range() != 2 || reinforcement.Range() != fullRange-1 {
		t.Fatalf("CAP 推进后两者应独立耗油：老组=%d（期望2），新组=%d（期望%d）", veteran.Range(), reinforcement.Range(), fullRange-1)
	}
}

// TestCAPKeepsPatrollingWithFuel 油量充足时 CAP 不应提前返航。
func TestCAPKeepsPatrollingWithFuel(t *testing.T) {
	state := sandboxState(t)
	aircraft := state.Aircraft["b-cv-01-fighter-x1"]
	mother := state.Units[aircraft.CarrierID]
	aircraft.Status = "cap"
	aircraft.Launched = true
	aircraft.TaskID = "cap-test"
	aircraft.TaskKind = "cap"
	aircraft.Coord = mother.Coord
	aircraft.OriginCoord = mother.Coord
	aircraft.SetRange(rtbDistance(state, aircraft) + 5)

	AdvanceAviation(&state)

	if aircraft.Returning {
		t.Fatalf("油量充足时 CAP 应继续巡逻：%+v", aircraft)
	}
}
