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

func TestCAPZeroMainFuelQueuesAndLandsNextTurn(t *testing.T) {
	state := sandboxState(t)
	aircraft := state.Aircraft["b-cv-01-fighter-x1"]
	mother := state.Units[aircraft.CarrierID]
	aircraft.Status = "cap"
	aircraft.TaskID = "cap-test"
	aircraft.TaskKind = "cap"
	aircraft.Coord = mother.Coord
	aircraft.OriginCoord = mother.Coord
	aircraft.OnCycle = false
	aircraft.CycleOptOut = true
	aircraft.Fuel = Fuel{Reserve: ReserveRange}
	aircraft.RemainingRange = 0

	AdvanceAviation(&state)
	if !aircraft.Returning || aircraft.Status != "recovery" || !aircraft.LandingWait {
		t.Fatalf("主油耗尽的 CAP 应在当回合进入降落队列：%+v", aircraft)
	}
	if aircraft.ReserveLeft() != ReserveRange || aircraft.RemainingRange != 0 {
		t.Fatalf("进入降落队列不应消耗备用油：reserve=%d display=%d", aircraft.ReserveLeft(), aircraft.RemainingRange)
	}

	AdvanceAviation(&state)
	plane := state.Aircraft[aircraft.ID]
	if plane == nil {
		t.Fatal("0 主油、满备用油的 CAP 下一回合应安全着舰")
	}
	if plane.Status == "recovery" || plane.Returning {
		t.Fatalf("CAP 下一回合应完成着舰：%+v", plane)
	}
	if plane.ReserveLeft() != ReserveRange || plane.RemainingRange != 0 {
		t.Fatalf("安全着舰不应消耗备用油：reserve=%d display=%d", plane.ReserveLeft(), plane.RemainingRange)
	}
}

func TestCAPOnlySpendsReserveWhileWaitingToLand(t *testing.T) {
	state := sandboxState(t)
	aircraft := state.Aircraft["b-cv-01-fighter-x1"]
	carrier := state.Units[aircraft.CarrierID]
	aircraft.Status = "cap"
	aircraft.TaskID = "cap-test"
	aircraft.TaskKind = "cap"
	aircraft.Coord = carrier.Coord
	aircraft.OriginCoord = carrier.Coord
	aircraft.OnCycle = false
	aircraft.CycleOptOut = true
	aircraft.Fuel = Fuel{Reserve: ReserveRange}
	aircraft.RemainingRange = 0

	AdvanceAviation(&state)
	for remaining := ReserveRange - 1; remaining >= 0; remaining-- {
		carrier.Deck.Operation = "launch"
		AdvanceAviation(&state)
		plane := state.Aircraft[aircraft.ID]
		if plane == nil || plane.Status != "recovery" || !plane.Returning {
			t.Fatalf("甲板占用时 CAP 应继续排队：%+v", plane)
		}
		if plane.ReserveLeft() != remaining || plane.RemainingRange != 0 {
			t.Fatalf("排队回合 %d 的备用油或显示错误：reserve=%d display=%d", remaining, plane.ReserveLeft(), plane.RemainingRange)
		}
	}

	carrier.Deck.Operation = "launch"
	AdvanceAviation(&state)
	plane := state.Aircraft[aircraft.ID]
	if plane == nil || plane.ReserveLeft() != -1 || plane.RemainingRange != -1 {
		t.Fatalf("备用油耗尽后继续排队应显示 -1：%+v", plane)
	}
}
