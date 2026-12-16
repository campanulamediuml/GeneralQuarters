package game

import "testing"

func TestAirCombatChanceTable(t *testing.T) {
	cases := []struct {
		difference int
		want       float64
	}{
		{-8, 5}, {-3, 10}, {-2, 15}, {-1, 20}, {0, 25}, {1, 35}, {2, 45}, {3, 55}, {4, 65}, {5, 75}, {6, 85}, {9, 95},
	}
	for _, test := range cases {
		if got := airCombatChance(test.difference, 0); got != test.want {
			t.Fatalf("差值%d命中率=%v，期望%v", test.difference, got, test.want)
		}
	}
}

func TestDogfightInitiativeUsesAirCombatAndRandomizesTies(t *testing.T) {
	lowActedFirst := false
	firstByID := map[string]bool{}
	for seed := uint64(1); seed <= 128; seed++ {
		low := &AirUnit{AircraftState: AircraftState{ID: "low", Kind: "dive_bomber", AirCombat: 0}}
		high := &AirUnit{AircraftState: AircraftState{ID: "high", Kind: "fighter", AirCombat: 3}}
		state := State{RNGState: seed}
		rolls := rollDogfightInitiative(&state, []*AirUnit{low}, []*AirUnit{high})
		if len(rolls) != 2 || rolls[0].score < rolls[1].score {
			t.Fatalf("先攻排序错误：%+v", rolls)
		}
		for _, roll := range rolls {
			die := roll.score - roll.aircraft.AirCombat
			if die < 1 || die > 6 {
				t.Fatalf("先攻应由 1D6+对空值组成：%+v", roll)
			}
		}
		if rolls[0].aircraft.ID == "low" && rolls[0].score > rolls[1].score {
			lowActedFirst = true
		}

		a := &AirUnit{AircraftState: AircraftState{ID: "a", Kind: "fighter", AirCombat: 3}}
		b := &AirUnit{AircraftState: AircraftState{ID: "b", Kind: "fighter", AirCombat: 3}}
		state = State{RNGState: seed}
		rolls = rollDogfightInitiative(&state, []*AirUnit{a}, []*AirUnit{b})
		if rolls[0].score == rolls[1].score {
			firstByID[rolls[0].aircraft.ID] = true
		}
	}
	if !lowActedFirst {
		t.Fatal("低对空算子从未凭骰点取得先攻")
	}
	if !firstByID["a"] || !firstByID["b"] {
		t.Fatalf("同点应随机决定先后，实际先手机分布：%v", firstByID)
	}
}

func TestStrikeAllowsEscortFighters(t *testing.T) {
	state := sandboxState(t)
	order := Order{Type: "LAUNCH_STRIKE", AircraftIDs: []string{"b-cv-01-fighter-x1", "b-cv-01-dive_bomber-x1"}}
	if err := ValidateAirOrder(state, "B", order); err != nil {
		t.Fatalf("护航战斗机不能加入攻击编队：%v", err)
	}
}

func TestAirStrikeResolvesCAPAndReturns(t *testing.T) {
	state := sandboxState(t)
	state.Aircraft = map[string]*AirUnit{
		"strike-a": {AircraftState: AircraftState{ID: "strike-a", Faction: "A", Model: "SB2C", Kind: "dive_bomber", Status: "attack", Strength: 2, AirCombat: 2, AntiShip: 4, TaskID: "strike-a", TaskKind: "attack", Coord: "0608", TargetCoord: "0608", RemainingRange: 12, MaxRange: 12}, CarrierID: "a2-cv-01"},
		"strike-b": {AircraftState: AircraftState{ID: "strike-b", Faction: "A", Model: "SB2C", Kind: "dive_bomber", Status: "attack", Strength: 2, AirCombat: 2, AntiShip: 4, TaskID: "strike-a", TaskKind: "attack", Coord: "0608", TargetCoord: "0608", RemainingRange: 12, MaxRange: 12}, CarrierID: "a2-cv-01"},
		"escort-a": {AircraftState: AircraftState{ID: "escort-a", Faction: "A", Model: "F6F", Kind: "fighter", Status: "attack", Strength: 2, AirCombat: 5, TaskID: "strike-a", TaskKind: "attack", Coord: "0608", TargetCoord: "0608", RemainingRange: 13, MaxRange: 13}, CarrierID: "a2-cv-01"},
		"cap-b":    {AircraftState: AircraftState{ID: "cap-b", Faction: "B", Model: "A6M", Kind: "fighter", Status: "cap", Strength: 2, AirCombat: 5, TaskID: "cap-b", TaskKind: "cap", Coord: "0608", RemainingRange: 13, MaxRange: 13}, CarrierID: "b-cv-01"},
	}
	// 目标舰队必须和 CAP 母舰同格，否则 CAP 不会进入拦截范围
	state.Units["b-cv-01"].Coord = "0608"
	disablePilotTrigger(t) // 这条回归依赖固定随机序列，先关掉 DC 掷骰
	state.RNGState = 1
	events := resolveAirStrike(&state, "strike-a", "0608")
	if len(state.AirCombats) != 1 {
		t.Fatalf("没有生成空战报告：%+v", events)
	}
	report := state.AirCombats[0]
	if report.AttackerCount != 3 || report.DefenderCount != 1 || report.AttackerFaction != "A" || report.DefenderFaction != "B" {
		t.Fatalf("空战报告双方错误：%+v", report)
	}
	switch report.Winner {
	case "A", "draw":
	case "B":
		t.Fatalf("仍有攻击机/护航机存活且 CAP 被打退时不应判 CAP 获胜：%+v", report)
	}
	// 回归点：获胜方不能因为攻击机"标记返航"就判成全灭
	if alive := len(activeAircraft(&state, []*AirUnit{state.Aircraft["escort-a"], state.Aircraft["strike-b"]})); alive > 0 && report.Winner != "A" && report.Winner != "draw" {
		t.Fatalf("幸存攻击机被返航状态误判为全灭：%+v", report)
	}
	if contact := state.Contacts["A"]["TG-B"]; contact == nil || contact.Level != 4 {
		t.Fatalf("空袭接敌后情报没有提升到4：%+v", contact)
	}
	if attacker := state.Aircraft["strike-a"]; attacker != nil && !attacker.Returning {
		t.Fatalf("完成空袭后攻击机没有返航：%+v", attacker)
	}
	if len(events) == 0 || events[len(events)-1].Type != "air_strike_resolved" {
		t.Fatalf("缺少空袭完成战报：%+v", events)
	}
}

func TestAirStrikeWithoutCAPSkipsDogfightReport(t *testing.T) {
	state := sandboxState(t)
	state.Aircraft = map[string]*AirUnit{
		"strike-a": {AircraftState: AircraftState{ID: "strike-a", Faction: "A", Model: "TBF", Kind: "torpedo_bomber", Status: "attack", Strength: 2, AirCombat: 1, AntiShip: 5, TaskID: "strike-a", TaskKind: "attack", Coord: "0608", TargetCoord: "0608", RemainingRange: 12, MaxRange: 12}, CarrierID: "a2-cv-01"},
	}
	state.RNGState = 7
	resolveAirStrike(&state, "strike-a", "0608")
	// 没有 CAP 时仍会生成对舰攻击报告（前端据此播放对舰攻击动画），但不包含 CAP 损失。
	if len(state.AirCombats) != 1 || state.AirCombats[0].DefenderCount != 0 {
		t.Fatalf("没有CAP时应生成不含CAP的对舰攻击报告：%+v", state.AirCombats)
	}
	if attacker := state.Aircraft["strike-a"]; attacker != nil && !attacker.Returning {
		t.Fatalf("无CAP空袭后没有返航：%+v", attacker)
	}
}

func TestAttackReturnLandsAndClearsConfusion(t *testing.T) {
	state := sandboxState(t)
	aircraft := &AirUnit{AircraftState: AircraftState{ID: "strike-a", Faction: "A", Model: "SB2C", Kind: "dive_bomber", Status: "attack", Strength: 2, TaskID: "strike-a", TaskKind: "attack", Coord: "0608", TargetCoord: "0608", RemainingRange: 6, MaxRange: 12, Returning: true}, CarrierID: "a2-cv-01", Confusion: true}
	state.Aircraft = map[string]*AirUnit{aircraft.ID: aircraft}
	carrier := state.Units[aircraft.CarrierID]
	carrier.Deck.Operation = ""
	// 返航要绕开岛屿（0607），距离比直线更远，需要更多回合；油料不够就补满（本用例只验证降落与混乱清除）。
	for range 8 {
		aircraft.SetRange(aircraft.MaxRange)
		advanceAircraftReturn(&state, aircraft)
		carrier.Deck.Operation = ""
	}
	// 着舰即退出打击编队：算子回甲板/机库由回收面板展示，编队牌只留还在空中的人。
	// 任务参数（目标/航程等）同样必须清空。
	if aircraft.Status != "recovery" || aircraft.Confusion || aircraft.TaskID != "" || aircraft.TargetCoord != "" || aircraft.Coord != "" {
		t.Fatalf("返航降落状态错误：%+v", aircraft)
	}
}

func TestAviationQueuePositionsFollowPriority(t *testing.T) {
	state := sandboxState(t)
	ApplyAirOrder(&state, Order{Type: "LAUNCH_CAP", AircraftID: "b-cv-01-fighter-x1"})
	ApplyAirOrder(&state, Order{Type: "LAUNCH_RECON", AircraftID: "b-cv-04-dive_bomber-x1", Heading: "W", SectorWidth: 60})
	view := VisibleAviation(state, "B")
	if len(view.Tasks) != 2 || view.Tasks[0].QueuePosition != 1 || view.Tasks[1].QueuePosition != 2 {
		t.Fatalf("队列位置不连续：%+v", view.Tasks)
	}
	ApplyAirOrder(&state, Order{Type: "PRIORITIZE_AIR_TASK", AircraftID: "b-cv-04-dive_bomber-x1"})
	view = VisibleAviation(state, "B")
	if view.Tasks[0].Kind != "recon" || view.Tasks[0].QueuePosition != 1 || view.Tasks[1].QueuePosition != 2 {
		t.Fatalf("优先级调整后队列错误：%+v", view.Tasks)
	}
}

func TestAmmunitionDepletionThresholds(t *testing.T) {
	cases := []struct {
		faction  string
		own      int
		opposing int
		want     float64
	}{
		{"A", 5, 1, 10}, {"A", 3, 1, 25}, {"A", 2, 1, 50}, {"A", 1, 2, 75},
		{"B", 6, 1, 10}, {"B", 4, 1, 25}, {"B", 2, 1, 50}, {"B", 1, 2, 75},
	}
	// 阵营 A 用美军曲线、B 用日军曲线：国家差异全部来自 FactionRules。
	doctrine := map[string]string{"A": "us", "B": "japan"}
	for _, test := range cases {
		state := State{Doctrines: doctrine}
		if got := ammunitionDepletionChance(state, test.faction, test.own, test.opposing); got != test.want {
			t.Fatalf("%s弹药比例%d/%d=%v，期望%v", test.faction, test.own, test.opposing, got, test.want)
		}
	}
}

func TestAmmunitionRatioIncludesBombers(t *testing.T) {
	for seed := uint64(1); seed <= 1024; seed++ {
		probe := seed
		roll := probabilityRoll(&probe)
		if roll < 50 || roll >= 75 {
			continue
		}
		fighter := &AirUnit{AircraftState: AircraftState{ID: "fighter", Faction: "A", Kind: "fighter"}}
		bomber := &AirUnit{AircraftState: AircraftState{ID: "bomber", Faction: "A", Kind: "dive_bomber"}}
		torpedo := &AirUnit{AircraftState: AircraftState{ID: "torpedo", Faction: "A", Kind: "torpedo_bomber"}}
		attackers := []*AirUnit{fighter, bomber, torpedo}
		defenders := []*AirUnit{}
		state := State{RNGState: seed, Doctrines: map[string]string{"A": "us", "B": "japan"}, Aircraft: map[string]*AirUnit{}}
		for _, aircraft := range attackers {
			state.Aircraft[aircraft.ID] = aircraft
		}
		for _, id := range []string{"cap-a", "cap-b", "cap-c"} {
			aircraft := &AirUnit{AircraftState: AircraftState{ID: id, Faction: "B", Kind: "fighter"}}
			state.Aircraft[id] = aircraft
			defenders = append(defenders, aircraft)
		}
		resolveAmmunition(&state, attackers, defenders, &AirCombatReport{})
		if fighter.Returning {
			t.Fatalf("骰值 %.2f 位于 50%%–75%%：3:3 不应耗尽，旧战斗机口径 1:3 会错误耗尽", roll)
		}
		if bomber.Returning || torpedo.Returning {
			t.Fatal("轰炸机只计入兵力比例，不应进行弹药耗尽判定")
		}
		return
	}
	t.Fatal("找不到位于 50%–75% 的测试骰值")
}

func TestStrikeWeightsAndHitModifiers(t *testing.T) {
	weights := map[string]int{"BB": 10, "BC": 10, "CV": 100, "CA": 3, "CL": 1, "DD": 1, "TRS": 11}
	for shipType, want := range weights {
		if got := strikeShipWeight(shipType); got != want {
			t.Fatalf("%s目标权重=%d，期望%d", shipType, got, want)
		}
	}
	state := sandboxState(t)
	attacker := &AirUnit{AircraftState: AircraftState{Kind: "dive_bomber"}}
	target := state.Units["b-cv-01"]
	// 基础 25 + 无CAP 5 + 混合编队 10 − 轻防空每 7 点扣 5；航速正常不修正。
	// 这里按角色卡现算，避免以后调整防空数值时把测试改成"改期望"。
	want := 25.0 + 5 + 10 - float64(int(target.Card.LightAA/7)*5)
	if got := strikeHitChance(state, attacker, target, true, false); got != want {
		t.Fatalf("混合编队且无CAP时命中率=%v，期望%v", got, want)
	}
	wantNoMixed := 25.0 - float64(int(target.Card.LightAA/7)*5)
	if got := strikeHitChance(state, attacker, target, false, true); got != wantNoMixed {
		t.Fatalf("轻防空修正错误：%v（期望%v）", got, wantNoMixed)
	}
	attacker.Confusion = true
	state.Map.Cells = append(state.Map.Cells, MapCell{Coord: target.Coord, Weather: "rain"})
	if got := strikeHitChance(state, attacker, target, false, true); got != 5 {
		t.Fatalf("天气和混乱没有正确降低命中率：%v", got)
	}
}

func TestLightAAModifiers(t *testing.T) {
	state := sandboxState(t)
	target := state.Units["a2-cv-01"]
	torpedo := &AirUnit{AircraftState: AircraftState{Kind: "torpedo_bomber"}}
	// 美国航母额外并入同格最高友舰轻防空；0602 还有三条航母，轻防空与目标相同。
	wantTorpedo := target.Card.LightAA*2 + carrierLightAABoost(state, target)
	if got := lightAAValue(state, torpedo, target); got != wantTorpedo {
		t.Fatalf("鱼雷机与美国航母轻防空修正=%v，期望%v", got, wantTorpedo)
	}
	// 复合编队缩的是命中率，不是骰子数（规则书 712 行：最终结算值×0.5）。
	dive := &AirUnit{AircraftState: AircraftState{Kind: "dive_bomber"}}
	wantDive := target.Card.LightAA + carrierLightAABoost(state, target)
	if got := lightAAValue(state, dive, target); got != wantDive {
		t.Fatalf("俯冲轰炸机轻防空点数=%v，期望%v", got, wantDive)
	}
	base := aaHitChance(state, target.Coord, false, target.Faction)
	if got := lightAAHitChance(state, target, dive, false); got != base {
		t.Fatalf("非复合编队命中率=%v，期望%v", got, base)
	}
	if got := lightAAHitChance(state, target, dive, true); got != base/2 {
		t.Fatalf("复合编队轻防空命中率应减半：%v，期望%v", got, base/2)
	}
	// 纯鱼雷机编队：整副骰子的命中率翻倍（规则书 673 行）。
	if got := lightAAHitChance(state, target, torpedo, false); got != base*2 {
		t.Fatalf("纯鱼雷机编队命中率=%v，期望%v", got, base*2)
	}
	// 鱼雷机 ×2 与复合编队 ×0.5 互相抵消。
	if got := lightAAHitChance(state, target, torpedo, true); got != base {
		t.Fatalf("复合编队中的鱼雷机命中率=%v，期望%v", got, base)
	}
}

func TestAAWeatherAndVTModifiers(t *testing.T) {
	state := sandboxState(t)
	state.Year = 1943
	state.Map.Cells = append(state.Map.Cells, MapCell{Coord: "0608", Weather: "rain"})
	if got := aaHitChance(state, "0608", true, "A"); got != 4 {
		t.Fatalf("降雨盟军重防空=%v，期望4", got)
	}
	if got := aaHitChance(state, "0608", false, "B"); got != 2 {
		t.Fatalf("降雨轻防空=%v，期望2", got)
	}
	state.Map.Cells[len(state.Map.Cells)-1].Weather = "storm"
	if got := aaHitChance(state, "0608", true, "A"); got != 3 {
		t.Fatalf("风暴盟军重防空=%v，期望3", got)
	}
}

func TestAircraftHitTableProducesAllOutcomes(t *testing.T) {
	for strength := 1; strength <= 4; strength++ {
		expected := map[string]bool{"撤退": false, "损伤": false, "摧毁": false}
		if strength == 4 {
			expected["无效果"] = false
		}
		for seed := uint64(1); seed <= 2000; seed++ {
			aircraft := &AirUnit{AircraftState: AircraftState{ID: "target", Model: "F6F", Strength: strength}}
			state := State{Aircraft: map[string]*AirUnit{aircraft.ID: aircraft}, RNGState: seed}
			outcome, _ := applyAircraftHit(&state, aircraft)
			if _, ok := expected[outcome]; ok {
				expected[outcome] = true
			}
		}
		for outcome, found := range expected {
			if !found {
				t.Fatalf("机体强度%d没有覆盖%s结果", strength, outcome)
			}
		}
	}
}

func TestAircraftRetreatAndDamageJettisonLoadout(t *testing.T) {
	for _, testCase := range []struct {
		faction  string
		doctrine string
	}{
		{faction: "A", doctrine: "us"},
		{faction: "B", doctrine: "japan"},
	} {
		foundOutcomes := map[string]bool{}
		damageLightLoad := map[bool]bool{}
		for seed := uint64(1); seed <= 1000; seed++ {
			aircraft := &AirUnit{AircraftState: AircraftState{
				ID: "target", Faction: testCase.faction, Model: "SBD", Strength: 2,
				Loadout: LoadoutBombTank, Fuel: Fuel{Tank: 3, Internal: 10, Reserve: 4}, RemainingRange: 17,
			}}
			state := State{
				Aircraft:  map[string]*AirUnit{aircraft.ID: aircraft},
				Doctrines: map[string]string{testCase.faction: testCase.doctrine},
				RNGState:  seed,
			}
			outcome, _ := applyAircraftHit(&state, aircraft)
			if outcome != "撤退" && outcome != "损伤" {
				continue
			}
			foundOutcomes[outcome] = true
			if !aircraft.Returning || aircraft.Loadout != LoadoutNone || aircraft.Fuel.Tank != 0 || !aircraft.TankDropped {
				t.Fatalf("%s后应抛弃全部挂载并立即返航：%+v", outcome, aircraft)
			}
			if aircraft.Bombed {
				t.Fatalf("抛弃挂载不应记为已经投弹：%+v", aircraft)
			}
			if outcome == "撤退" && aircraft.Range() != 12 {
				t.Fatalf("撤退算子应固定获得轻载航程：%d，期望 12", aircraft.Range())
			}
			if outcome == "损伤" {
				if got := aircraft.Range(); got != 10 && got != 12 {
					t.Fatalf("损伤算子轻载航程错误：%d，应为 10 或 12", got)
				}
				damageLightLoad[aircraft.Range() == 12] = true
			}
		}
		if !foundOutcomes["撤退"] || !foundOutcomes["损伤"] {
			t.Fatalf("%s 未覆盖撤退与损伤：%v", testCase.doctrine, foundOutcomes)
		}
		if !damageLightLoad[true] || !damageLightLoad[false] {
			t.Fatalf("%s 损伤后的轻载概率判定未覆盖两种结果：%v", testCase.doctrine, damageLightLoad)
		}
	}
}

func TestStrikeCAPGroupsUseDistanceAndPrivacy(t *testing.T) {
	state := sandboxState(t)
	state.Units["b-cv-01"].Coord = "0608"
	state.Units["b2-bb-01"].Coord = "0607"
	state.Aircraft["cap-near"] = &AirUnit{AircraftState: AircraftState{ID: "cap-near", Faction: "B", Status: "cap", TaskID: "cap-near"}, CarrierID: "b-cv-01"}
	state.Aircraft["cap-far"] = &AirUnit{AircraftState: AircraftState{ID: "cap-far", Faction: "B", Status: "cap", TaskID: "cap-far"}, CarrierID: "b2-bb-01"}
	groups := strikeCAPGroups(state, "B", "0608")
	if len(groups) != 2 || groups[0][0].ID != "cap-near" || groups[1][0].ID != "cap-far" {
		t.Fatalf("CAP增援顺序错误：%+v", groups)
	}
	state.AirCombats = []AirCombatReport{{ID: "visible", AttackerFaction: "A", DefenderFaction: "B"}, {ID: "hidden", AttackerFaction: "B", DefenderFaction: "B"}}
	visible := VisibleAirCombats(state, "A")
	if len(visible) != 1 || visible[0].ID != "visible" {
		t.Fatalf("空战报告隐私过滤错误：%+v", visible)
	}
}
