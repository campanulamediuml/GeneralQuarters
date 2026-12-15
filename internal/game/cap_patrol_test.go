package game

import "testing"

// TestCAPProtectsSevenHexesAroundPatrol 规则：CAP 掩护自己所在 hex 及周围 1 hex（共 7 格），判定按巡逻点。
func TestCAPProtectsSevenHexesAroundPatrol(t *testing.T) {
	state := sandboxState(t)
	aircraft := &AirUnit{AircraftState: AircraftState{ID: "cap-1", Faction: "B", Kind: "fighter", Model: "A6M", Status: "cap",
		Strength: 2, AirCombat: 5, TaskID: "cap-b", TaskKind: "cap", RemainingRange: 10, MaxRange: 13,
		PatrolCoord: "0608"}, CarrierID: "b-cv-01",
	}
	state.Aircraft = map[string]*AirUnit{aircraft.ID: aircraft}
	state.Units["b-cv-01"].Coord = "0608" // CAP 现在锚定母舰当前位置
	// 巡逻点及周围 1 hex 内的攻击编队会被拦截
	if len(strikeCAPGroups(state, "B", "0608")) != 1 {
		t.Fatal("巡逻点上空应被 CAP 掩护")
	}
	neighbors := Neighbors("0608")
	if len(neighbors) != 6 {
		t.Fatalf("hex 周围应有 6 个邻格，实际 %d", len(neighbors))
	}
	for _, coord := range neighbors {
		if len(strikeCAPGroups(state, "B", coord)) != 1 {
			t.Fatalf("邻格 %s 应被 CAP 掩护", coord)
		}
	}
	if len(strikeCAPGroups(state, "B", "0405")) != 0 {
		t.Fatal("超过 1 hex 不应被掩护")
	}
}

// TestRadarContactForwardsCAP 雷达截获成功并过了年度引导判定时，CAP 自动前出最多 2 hex 拦截，并记录前出点。
// 雷达发现与引导都是概率，用例在种子序列里找一次两者都通过的结算。
func TestRadarContactForwardsCAP(t *testing.T) {
	for seed := uint64(1); seed <= 200; seed++ {
		state := sandboxState(t)
		state.Year = 1944
		state.Doctrines["B"] = DoctrineUS // 1944 年美军 60%，少试几个种子
		attacker := &AirUnit{AircraftState: AircraftState{ID: "atk", Faction: "A", Kind: "dive_bomber", Model: "SB2C", Status: "attack",
			Strength: 2, AirCombat: 1, AntiShip: 4, TaskID: "atk", TaskKind: "attack", Coord: "0608", TargetCoord: "0608", RemainingRange: 10, MaxRange: 12}, CarrierID: "a2-cv-01",
		}
		cap := &AirUnit{AircraftState: AircraftState{ID: "cap-b", Faction: "B", Kind: "fighter", Model: "A6M", Status: "cap",
			Strength: 2, AirCombat: 5, TaskID: "cap-b", TaskKind: "cap", RemainingRange: 12, MaxRange: 13,
			PatrolCoord: "0608"}, CarrierID: "b-cv-01",
		}
		state.Aircraft = map[string]*AirUnit{attacker.ID: attacker, cap.ID: cap}
		state.Units["b-cv-01"].Coord = "0608"
		state.RNGState = seed
		events := interceptIncoming(&state, "A", "0608", []*AirUnit{attacker}, "B")
		if !hasEventType(events, "cap_intercepted") {
			continue
		}
		if cap.ForwardCoord == "" && state.Aircraft[cap.ID] != nil {
			t.Fatal("前出拦截后应记录前出点（除非被击落）")
		}
		if len(state.AirCombats) != 1 || state.AirCombats[0].Target != "intercept" {
			t.Fatalf("应生成前出拦截报告：%+v", state.AirCombats)
		}
		return
	}
	t.Fatal("200 个种子里没有出现雷达发现 + 引导都通过的结算，用例前提不成立")
}

// TestRadarContactWithoutGuidanceHoldsCAP 雷达截获了但年度引导判定失败时 CAP 不前出，
// "已被提前发现"照常生效——看见是一回事，把 CAP 引过去是另一回事。
// 1941 年美军引导只有 5%，在种子序列里找一次"截获但未引导"的结算。
func TestRadarContactWithoutGuidanceHoldsCAP(t *testing.T) {
	state := sandboxState(t)
	state.Year = 1941
	state.Doctrines["B"] = DoctrineUS
	attacker := &AirUnit{AircraftState: AircraftState{ID: "atk", Faction: "A", Kind: "dive_bomber", Model: "SB2C", Status: "attack",
		Strength: 2, AirCombat: 1, AntiShip: 4, TaskID: "atk", TaskKind: "attack", Coord: "0608", TargetCoord: "0608", RemainingRange: 10, MaxRange: 12}, CarrierID: "a2-cv-01"}
	cap := &AirUnit{AircraftState: AircraftState{ID: "cap-b", Faction: "B", Kind: "fighter", Model: "A6M", Status: "cap",
		Strength: 2, AirCombat: 5, TaskID: "cap-b", TaskKind: "cap", RemainingRange: 12, MaxRange: 13,
		PatrolCoord: "0608"}, CarrierID: "b-cv-01"}
	state.Aircraft = map[string]*AirUnit{attacker.ID: attacker, cap.ID: cap}
	state.Units["b-cv-01"].Coord = "0608"
	for seed := uint64(1); seed <= 200; seed++ {
		state.RNGState = seed
		events := interceptIncoming(&state, "A", "0608", []*AirUnit{attacker}, "B")
		if !hasEventType(events, "radar_cap_held") {
			continue
		}
		if hasEventType(events, "cap_intercepted") || len(state.AirCombats) != 0 || cap.ForwardCoord != "" {
			t.Fatalf("引导失败后不应前出 CAP：seed=%d events=%v combats=%+v", seed, events, state.AirCombats)
		}
		if !attacker.WarnedIntercept {
			t.Fatal("截获成功应标记\"已被提前发现\"")
		}
		return
	}
	t.Fatal("200 个种子里没有出现截获后未引导的结算，用例前提不成立")
}

// TestCAPReturnsToPatrol 前出拦截后 CAP 自动返回巡逻点。
func TestCAPReturnsToPatrol(t *testing.T) {
	state := sandboxState(t)
	cap := &AirUnit{AircraftState: AircraftState{ID: "cap-b", Faction: "B", Kind: "fighter", Model: "A6M", Status: "cap",
		Strength: 2, AirCombat: 5, TaskID: "cap-b", TaskKind: "cap", RemainingRange: 12, MaxRange: 13,
		PatrolCoord: "0608"}, CarrierID: "b-cv-01",
		ForwardCoord: "0609"}
	state.Aircraft = map[string]*AirUnit{cap.ID: cap}
	state.Units["b-cv-01"].Coord = "0608"
	AdvanceAviation(&state)
	if cap.ForwardCoord != "" {
		t.Fatalf("前出 1 hex 应一回合内返回巡逻点：%s", cap.ForwardCoord)
	}
}

// TestCAPMissionCycleRestarts CAP 降落后自动重新整备（任务循环）。
func TestCAPMissionCycleRestarts(t *testing.T) {
	state := sandboxState(t)
	cap := &AirUnit{AircraftState: AircraftState{ID: "cap-b", Faction: "B", Kind: "fighter", Model: "A6M", Status: "cap",
		Strength: 2, AirCombat: 5, TaskID: "cap-b", TaskKind: "cap", Coord: "0208", Returning: true, RemainingRange: 3, MaxRange: 13}, CarrierID: "b-cv-01",
	}
	state.Aircraft = map[string]*AirUnit{cap.ID: cap}
	carrier := state.Units["b-cv-01"]
	carrier.Deck.Operation = ""
	AdvanceAviation(&state)
	if cap.Status != "recovery" || !cap.LandingWait {
		t.Fatalf("CAP 抵达后应先进入等待降落队列：%+v", cap)
	}
	AdvanceAviation(&state)
	// 返航入队 → 下一回合着舰(recovery) → 升降机下降(elevator) → 机库(hangar)
	switch cap.Status {
	case "recovery", "elevator", "hangar", "service":
	default:
		t.Fatalf("CAP 返航后应进入回收流程：%s", cap.Status)
	}
	if !cap.OnCycle {
		t.Fatal("CAP 应标记为任务循环")
	}
}
