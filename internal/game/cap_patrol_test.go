package game

import (
	"strings"
	"testing"
)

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

// TestForwardInterceptNeedsRoundTripFuel 前出拦截的油量门槛：去程 + 回程 + 回到岗位后返航都要由主油覆盖。
// 舰载 CAP 守在母舰上空（回家距离 0），门槛就是往返；空中掩护还要留够从掩护点回母舰的油。
func TestForwardInterceptNeedsRoundTripFuel(t *testing.T) {
	state := sandboxState(t)
	state.Units["b-cv-01"].Coord = "0608"
	far := coordAtDistance(t, state, "0608", 2)
	cap := &AirUnit{AircraftState: AircraftState{ID: "cap-b", Faction: "B", Kind: "fighter", Model: "A6M", Status: "cap",
		Strength: 2, AirCombat: 5, TaskID: "cap-b", TaskKind: "cap", RemainingRange: 4, MaxRange: 13,
		PatrolCoord: "0608"}, CarrierID: "b-cv-01"}
	if !canForwardIntercept(state, cap, far) {
		t.Fatal("主油正好够往返的前出应放行")
	}
	cap.SetRange(3)
	if canForwardIntercept(state, cap, far) {
		t.Fatal("主油不够往返的前出应留在巡逻点")
	}
	// 上一波还没飞回岗位就再接一次：去程从前出点算，不再按岗位重复计费
	cap.ForwardCoord = far
	cap.SetRange(2)
	if !canForwardIntercept(state, cap, far) {
		t.Fatalf("已在前出点的 CAP 再接敌只需回程 2 格，主油 %d 应放行", cap.AvailableRange())
	}
	cap.SetRange(1)
	if canForwardIntercept(state, cap, far) {
		t.Fatal("前出点上主油不够回程的不应再接敌")
	}
	cap.ForwardCoord = ""
	// 空中掩护的岗位离母舰 2 格：回到掩护点后还得留够回母舰的油，门槛 = 去程 + 回程 + 2
	coverPoint := coordAtDistance(t, state, "0608", 1)
	cap.Status = "cover"
	cap.Coord = coverPoint
	cap.TargetCoord = coverPoint
	near := Neighbors(coverPoint)[0]
	cap.SetRange(2)
	if canForwardIntercept(state, cap, near) {
		t.Fatal("掩护机回到掩护点后不够回母舰的前出应拒绝")
	}
	cap.SetRange(3)
	if !canForwardIntercept(state, cap, near) {
		t.Fatal("掩护机主油够去程、回程和返航的前出应放行")
	}
	// 机场 CAP 的岗位是机场上空，投影后门槛同样是往返
	ground := &AirfieldAirUnit{AircraftState: AircraftState{ID: "g-cap", Faction: "B", Kind: "fighter", Model: "A6M", Status: "cap",
		Strength: 2, TaskID: "g-cap", TaskKind: "cap", Coord: "0608", TargetCoord: "0608", OriginCoord: "0608", RemainingRange: 3, MaxRange: 13},
		AirfieldID: "tst-af"}
	projected := groundAirUnit(state, ground)
	if canForwardIntercept(state, &projected, far) {
		t.Fatal("机场 CAP 主油不够往返的前出应留在机场上空")
	}
	projected.SetRange(4)
	if !canForwardIntercept(state, &projected, far) {
		t.Fatal("机场 CAP 主油够往返的前出应放行")
	}
}

// TestForwardInterceptChainLimitedToThreeHexesFromPatrol 连续前出可以利用当前位置继续接敌，
// 但 CAP 与空中掩护都不得借此跳到距巡逻岗位 3 hex 以外。
func TestForwardInterceptChainLimitedToThreeHexesFromPatrol(t *testing.T) {
	for _, status := range []string{"cap", "cover"} {
		t.Run(status, func(t *testing.T) {
			state := sandboxState(t)
			state.Units["b-cv-01"].Coord = "0608"
			cap := &AirUnit{AircraftState: AircraftState{ID: "cap-b", Faction: "B", Kind: "fighter", Model: "A6M", Status: status,
				Strength: 2, AirCombat: 5, TaskID: "cap-b", TaskKind: "cap", RemainingRange: 50, MaxRange: 50,
				PatrolCoord: "0608", TargetCoord: "0608", Coord: "0608"}, CarrierID: "b-cv-01", ForwardCoord: "0610"}
			state.Aircraft = map[string]*AirUnit{cap.ID: cap}

			withinLimit := "0611"
			if groups := capGroupsWithin(state, "B", withinLimit, 2); len(groups) != 1 {
				t.Fatalf("3 hex 接敌点应在当前前出点的单次调度范围内：%+v", groups)
			}
			if groups, held := capGroupsAbleToIntercept(state, capGroupsWithin(state, "B", withinLimit, 2), withinLimit); len(groups) != 1 || held != 0 {
				t.Fatalf("距巡逻岗位 3 hex 的接敌点应允许前出：groups=%d held=%d", len(groups), held)
			}

			beyondLimit := "0612"
			if groups := capGroupsWithin(state, "B", beyondLimit, 2); len(groups) != 1 {
				t.Fatalf("4 hex 接敌点应满足单次 2 hex 调度条件，才能验证总距离限制：%+v", groups)
			}
			if groups, held := capGroupsAbleToIntercept(state, capGroupsWithin(state, "B", beyondLimit, 2), beyondLimit); len(groups) != 0 || held != 0 {
				t.Fatalf("距巡逻岗位 4 hex 的接敌点应被总距离限制拦截：groups=%d held=%d", len(groups), held)
			}
		})
	}
}

// TestRadarContactHoldsCAPShortOfFuel 回归：雷达截获、引导也成功，但主油不够前出往返的 CAP 留在巡逻点，
// 不扣油、不接战；"已被提前发现"照常生效。
func TestRadarContactHoldsCAPShortOfFuel(t *testing.T) {
	for seed := uint64(1); seed <= 200; seed++ {
		state := sandboxState(t)
		state.Year = 1944
		state.Doctrines["B"] = DoctrineUS
		state.Units["b-cv-01"].Coord = "0608"
		far := coordAtDistance(t, state, "0608", 2)
		attacker := &AirUnit{AircraftState: AircraftState{ID: "atk", Faction: "A", Kind: "dive_bomber", Model: "SB2C", Status: "attack",
			Strength: 2, AirCombat: 1, AntiShip: 4, TaskID: "atk", TaskKind: "attack", Coord: far, TargetCoord: "0608", RemainingRange: 10, MaxRange: 12}, CarrierID: "a2-cv-01"}
		cap := &AirUnit{AircraftState: AircraftState{ID: "cap-b", Faction: "B", Kind: "fighter", Model: "A6M", Status: "cap",
			Strength: 2, AirCombat: 5, TaskID: "cap-b", TaskKind: "cap", RemainingRange: 3, MaxRange: 13,
			PatrolCoord: "0608"}, CarrierID: "b-cv-01"}
		state.Aircraft = map[string]*AirUnit{attacker.ID: attacker, cap.ID: cap}
		state.RNGState = seed
		events := interceptIncoming(&state, "A", far, []*AirUnit{attacker}, "B")
		if !hasEventType(events, "radar_contact") {
			continue
		}
		if hasEventType(events, "cap_intercepted") || len(state.AirCombats) != 0 {
			t.Fatalf("油不够的 CAP 不应被派出接敌：seed=%d events=%v", seed, events)
		}
		if !hasEventType(events, "cap_fuel_held") {
			t.Fatalf("应提示 CAP 因油量不足留在巡逻点：%v", events)
		}
		if cap.ForwardCoord != "" || cap.AvailableRange() != 3 {
			t.Fatalf("未前出的 CAP 不应被扣油或挪位：forward=%s range=%d", cap.ForwardCoord, cap.AvailableRange())
		}
		if !attacker.WarnedIntercept {
			t.Fatal("截获成功仍应标记\"已被提前发现\"")
		}
		return
	}
	t.Fatal("200 个种子里没有出现雷达截获 + 引导都通过的结算，用例前提不成立")
}

// TestRadarContactForwardsCAPWithRoundTripFuel 主油够往返的 CAP 照常前出：去程只扣去程的油，
// 回程下一回合补扣，回到巡逻点后主油耗尽才自动回收。
func TestRadarContactForwardsCAPWithRoundTripFuel(t *testing.T) {
	for seed := uint64(1); seed <= 400; seed++ {
		state := sandboxState(t)
		state.Year = 1944
		state.Doctrines["B"] = DoctrineUS
		state.Units["b-cv-01"].Coord = "0608"
		far := coordAtDistance(t, state, "0608", 2)
		attacker := &AirUnit{AircraftState: AircraftState{ID: "atk", Faction: "A", Kind: "dive_bomber", Model: "SB2C", Status: "attack",
			Strength: 1, AirCombat: 1, AntiShip: 4, TaskID: "atk", TaskKind: "attack", Coord: far, TargetCoord: "0608", RemainingRange: 10, MaxRange: 12}, CarrierID: "a2-cv-01"}
		cap := &AirUnit{AircraftState: AircraftState{ID: "cap-b", Faction: "B", Kind: "fighter", Model: "A6M", Status: "cap",
			Strength: 2, AirCombat: 5, TaskID: "cap-b", TaskKind: "cap", RemainingRange: 5, MaxRange: 13,
			PatrolCoord: "0608"}, CarrierID: "b-cv-01"}
		state.Aircraft = map[string]*AirUnit{attacker.ID: attacker, cap.ID: cap}
		state.RNGState = seed
		events := interceptIncoming(&state, "A", far, []*AirUnit{attacker}, "B")
		if !hasEventType(events, "cap_intercepted") {
			continue
		}
		if state.Aircraft[cap.ID] == nil || cap.Returning {
			continue // 被击落或被打回的另算，换一个种子
		}
		if cap.AvailableRange() != 3 || cap.ForwardCoord != far {
			t.Fatalf("前出 2 格应只扣去程：range=%d forward=%s", cap.AvailableRange(), cap.ForwardCoord)
		}
		delete(state.Aircraft, attacker.ID)
		events = AdvanceAviation(&state)
		if cap.Returning || cap.ForwardCoord != "" || cap.AvailableRange() != 1 {
			t.Fatalf("回程 2 格应一回合飞回巡逻点并扣回程的油：returning=%v forward=%s range=%d events=%v", cap.Returning, cap.ForwardCoord, cap.AvailableRange(), events)
		}
		AdvanceAviation(&state)
		if cap.AvailableRange() != 0 {
			t.Fatalf("巡逻一回合应扣 1：range=%d", cap.AvailableRange())
		}
		events = AdvanceAviation(&state)
		if !hasEventType(events, "cap_rtb") {
			t.Fatalf("主油耗尽后应自动回收：%v", events)
		}
		return
	}
	t.Fatal("400 个种子里没有出现雷达引导成功且 CAP 完好前出的结算，用例前提不成立")
}

// TestForwardedCAPRTBsWhenCarrierMovedAway 母舰在前出拦截期间开远：回到岗位后主油不够回家，
// 直接从接敌点返航，而不是烧备用油先绕回岗位。
func TestForwardedCAPRTBsWhenCarrierMovedAway(t *testing.T) {
	state := sandboxState(t)
	carrier := state.Units["b-cv-01"]
	carrier.Coord = "0608"
	far := coordAtDistance(t, state, "0608", 2)
	cap := &AirUnit{AircraftState: AircraftState{ID: "cap-b", Faction: "B", Kind: "fighter", Model: "A6M", Status: "cap",
		Strength: 2, AirCombat: 5, TaskID: "cap-b", TaskKind: "cap", Coord: "0608", RemainingRange: 3, MaxRange: 13,
		PatrolCoord: "0608"}, CarrierID: "b-cv-01", ForwardCoord: far}
	state.Aircraft = map[string]*AirUnit{cap.ID: cap}
	// 母舰开到离接敌点 4 格处：主油 3 不够先回岗位再回家
	carrier.Coord = coordAtDistance(t, state, far, 4)
	events := AdvanceAviation(&state)
	if !cap.Returning || cap.ForwardCoord != "" {
		t.Fatalf("母舰开远后应从前出点直接返航：returning=%v forward=%s", cap.Returning, cap.ForwardCoord)
	}
	if Distance(cap.Coord, carrier.Coord) >= 4 {
		t.Fatalf("返航应从接敌点朝母舰飞：coord=%s carrier=%s", cap.Coord, carrier.Coord)
	}
	found := false
	for _, event := range events {
		if event.Type == "cap_rtb" && strings.Contains(event.Text, "从接敌点直接返航") {
			found = true
		}
	}
	if !found {
		t.Fatalf("应报“从接敌点直接返航”：%v", events)
	}
}

// TestForwardedCAPReturnsStepByStepWhenCarrierMovedFar 母舰开远但油还够：回程逐格飞向前出点朝母舰的方向，
// 航线从前出点起算，而不是按算子自己的（母舰格）坐标原地打转。
func TestForwardedCAPReturnsStepByStepWhenCarrierMovedFar(t *testing.T) {
	state := sandboxState(t)
	carrier := state.Units["b-cv-01"]
	carrier.Coord = "0608"
	far := coordAtDistance(t, state, "0608", 2)
	cap := &AirUnit{AircraftState: AircraftState{ID: "cap-b", Faction: "B", Kind: "fighter", Model: "A6M", Status: "cap",
		Strength: 2, AirCombat: 5, TaskID: "cap-b", TaskKind: "cap", Coord: "0608", RemainingRange: 20, MaxRange: 20,
		PatrolCoord: "0608"}, CarrierID: "b-cv-01", ForwardCoord: far}
	state.Aircraft = map[string]*AirUnit{cap.ID: cap}
	carrier.Coord = coordAtDistance(t, state, far, 4)
	AdvanceAviation(&state)
	if cap.Returning || cap.ForwardCoord == "" {
		t.Fatalf("油够时应逐格飞回岗位：returning=%v forward=%s", cap.Returning, cap.ForwardCoord)
	}
	if Distance(cap.ForwardCoord, carrier.Coord) != 3 || cap.AvailableRange() != 19 {
		t.Fatalf("回程应朝母舰推进 1 格并扣 1：forward=%s range=%d", cap.ForwardCoord, cap.AvailableRange())
	}
}

// TestGroundCAPReturnsFromForwardIntercept 机场 CAP 前出拦截后，前出点和去程油量要写回机场算子，
// 下一回合从前出点飞回机场上空并扣回程的油。
func TestGroundCAPReturnsFromForwardIntercept(t *testing.T) {
	state := sandboxState(t)
	state.Airfields["tst-af"] = &Airfield{ID: "tst-af", Faction: "B", Name: "测试机场", Type: AirfieldMedium,
		Coord: "0608", Strength: 20, MaxStrength: 20, Runways: 2}
	cap := &AirfieldAirUnit{AircraftState: AircraftState{ID: "g-cap", Faction: "B", Kind: "fighter", Model: "A6M", Status: "cap",
		Strength: 2, AirCombat: 5, TaskID: "g-cap", TaskKind: "cap", Coord: "0608", TargetCoord: "0608", OriginCoord: "0608",
		RemainingRange: 10, MaxRange: 13}, AirfieldID: "tst-af"}
	state.GroundAir = map[string]*AirfieldAirUnit{cap.ID: cap}
	restore := projectGroundTaskIntoAircraft(&state, "g-cap")
	projected := state.Aircraft["g-cap"]
	projected.ForwardCoord = "0609"
	projected.Spend(1)
	restore()
	if cap.ForwardCoord != "0609" || cap.AvailableRange() != 9 {
		t.Fatalf("前出点和去程油量应写回机场算子：forward=%s range=%d", cap.ForwardCoord, cap.AvailableRange())
	}
	events := advanceGroundPatrol(&state, cap, "cap")
	if cap.Coord != "0608" || cap.ForwardCoord != "" || cap.AvailableRange() != 8 {
		t.Fatalf("机场 CAP 应从前出点飞回机场上空并扣回程：coord=%s forward=%s range=%d events=%v", cap.Coord, cap.ForwardCoord, cap.AvailableRange(), events)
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
