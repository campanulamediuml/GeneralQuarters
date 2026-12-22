package game

import (
	"strings"
	"testing"
)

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
	// 目标舰队必须和 CAP 母舰同格，否则 CAP 不会进入拦截范围
	state.Units["b-cv-01"].Coord = "0608"
	strikeAircraft := func() map[string]*AirUnit {
		return map[string]*AirUnit{
			"strike-a": {AircraftState: AircraftState{ID: "strike-a", Faction: "A", Model: "SB2C", Kind: "dive_bomber", Status: "attack", Strength: 2, AirCombat: 2, AntiShip: 4, TaskID: "strike-a", TaskKind: "attack", Coord: "0608", TargetCoord: "0608", RemainingRange: 12, MaxRange: 12}, CarrierID: "a2-cv-01"},
			"strike-b": {AircraftState: AircraftState{ID: "strike-b", Faction: "A", Model: "SB2C", Kind: "dive_bomber", Status: "attack", Strength: 2, AirCombat: 2, AntiShip: 4, TaskID: "strike-a", TaskKind: "attack", Coord: "0608", TargetCoord: "0608", RemainingRange: 12, MaxRange: 12}, CarrierID: "a2-cv-01"},
			"escort-a": {AircraftState: AircraftState{ID: "escort-a", Faction: "A", Model: "F6F", Kind: "fighter", Status: "attack", Strength: 2, AirCombat: 5, TaskID: "strike-a", TaskKind: "attack", Coord: "0608", TargetCoord: "0608", RemainingRange: 13, MaxRange: 13}, CarrierID: "a2-cv-01"},
			"cap-b":    {AircraftState: AircraftState{ID: "cap-b", Faction: "B", Model: "A6M", Kind: "fighter", Status: "cap", Strength: 2, AirCombat: 5, TaskID: "cap-b", TaskKind: "cap", Coord: "0608", RemainingRange: 13, MaxRange: 13}, CarrierID: "b-cv-01"},
		}
	}
	disablePilotTrigger(t) // 这条回归依赖随机序列，先关掉 DC 掷骰
	state.Aircraft = strikeAircraft()
	state.RNGState = 1
	events := resolveAirStrike(&state, "strike-a", "0608")
	if len(state.AirCombats) != 1 {
		t.Fatalf("没有生成空战报告：%+v", events)
	}
	report := state.AirCombats[0]
	if report.AttackerCount != 3 || report.DefenderCount != 1 || report.AttackerFaction != "A" || report.DefenderFaction != "B" {
		t.Fatalf("空战报告双方错误：%+v", report)
	}
	for _, id := range []string{"strike-a", "strike-b", "escort-a"} {
		if aircraft := state.Aircraft[id]; aircraft != nil && !aircraft.Returning {
			t.Fatalf("%s 完成空袭后应返航：%+v", id, aircraft)
		}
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

func TestAmmunitionDepletionPerShot(t *testing.T) {
	// 阵营 A 用美军每次开火 10%、B 用日军 20%；没配 doctrine 的第三方走中立表 10%。
	doctrine := map[string]string{"A": "us", "B": "japan"}
	state := State{Doctrines: doctrine}
	for faction, want := range map[string]float64{"A": 10, "B": 20, "C": 10} {
		if got := ammunitionDepletionChance(state, faction); got != want {
			t.Fatalf("%s每次开火弹药耗尽率=%v，期望%v", faction, got, want)
		}
	}
}

// 每次开火独立判一次：单次攻击的耗尽率 ≈ 10%/20%，两轮的遭遇空战 ≈ 1-(1-p)^2。
func TestAmmunitionRollsOncePerShot(t *testing.T) {
	countDepleted := func(faction string, rounds int) int {
		depleted := 0
		for seed := uint64(1); seed <= 4000; seed++ {
			state := State{RNGState: seed, Doctrines: map[string]string{"A": "us", "B": "japan"}, Aircraft: map[string]*AirUnit{}}
			// 一个打两个弱靶：靶机对空 0 很难打中它，两个靶也够它两轮都有目标可开火。
			attacker := &AirUnit{AircraftState: AircraftState{ID: "f", Faction: faction, Kind: "fighter", AirCombat: 5, Strength: 4}}
			state.Aircraft[attacker.ID] = attacker
			var targets []*AirUnit
			for index := 0; index < 2; index++ {
				target := &AirUnit{AircraftState: AircraftState{ID: "t" + itoa(index), Faction: "B", Kind: "fighter", AirCombat: 0, Strength: 4}}
				state.Aircraft[target.ID] = target
				targets = append(targets, target)
			}
			report := &AirCombatReport{}
			if rounds == 1 {
				resolveWithdrawalDogfight(&state, []*AirUnit{attacker}, targets, report)
			} else {
				resolveDogfight(&state, []*AirUnit{attacker}, targets, report)
			}
			if attacker.AmmoOut {
				depleted++
			}
			// 打空的飞机本场结束一定脱离返航。
			if attacker.AmmoOut && !attacker.Returning {
				t.Fatal("打空的战斗机本场空战结束后应返航")
			}
		}
		return depleted
	}
	// 单轮就是一次判定；两轮接近两次判定，只是靶机偶尔会先把它打退或自己打光。
	for _, tc := range []struct {
		faction string
		rounds  int
		low, up float64
	}{
		{"A", 1, 8, 12}, {"B", 1, 17.5, 22.5}, {"A", 2, 15.5, 22}, {"B", 2, 31, 41},
	} {
		got := float64(countDepleted(tc.faction, tc.rounds)) / 40
		if got < tc.low || got > tc.up {
			t.Errorf("%s %d 轮：耗尽率 %.1f%%，期望 %.1f%%–%.1f%%", tc.faction, tc.rounds, got, tc.low, tc.up)
		}
	}
}

// 轰炸机不判弹药；劣势兵力比不改变耗尽率（美军 1 打 3 仍是每次开火 10%）。
func TestAmmunitionIgnoresRatioAndSkipsBombers(t *testing.T) {
	depleted, shots := 0, 0
	for seed := uint64(1); seed <= 3000; seed++ {
		state := State{RNGState: seed, Doctrines: map[string]string{"A": "us", "B": "japan"}, Aircraft: map[string]*AirUnit{}}
		fighter := &AirUnit{AircraftState: AircraftState{ID: "fighter", Faction: "A", Kind: "fighter", AirCombat: 9}}
		bomber := &AirUnit{AircraftState: AircraftState{ID: "bomber", Faction: "A", Kind: "dive_bomber", AirCombat: 9}}
		torpedo := &AirUnit{AircraftState: AircraftState{ID: "torpedo", Faction: "A", Kind: "torpedo_bomber", AirCombat: 9}}
		state.Aircraft[fighter.ID], state.Aircraft[bomber.ID], state.Aircraft[torpedo.ID] = fighter, bomber, torpedo
		var defenders []*AirUnit
		for _, id := range []string{"cap-a", "cap-b", "cap-c"} {
			aircraft := &AirUnit{AircraftState: AircraftState{ID: id, Faction: "B", Kind: "fighter", AirCombat: 0, Strength: 4}}
			state.Aircraft[id] = aircraft
			defenders = append(defenders, aircraft)
		}
		for _, attacker := range []*AirUnit{fighter, bomber, torpedo} {
			performAirAttack(&state, attacker, defenders, 0, nil, map[string]bool{}, &AirCombatReport{}, true)
			shots++
		}
		if bomber.AmmoOut || torpedo.AmmoOut {
			t.Fatal("轰炸机不进行弹药耗尽判定")
		}
		if fighter.AmmoOut {
			depleted++
		}
	}
	if got := float64(depleted) / 30; got < 8 || got > 12 {
		t.Fatalf("美军 1 打 3 时每次开火耗尽率 %.1f%%，应仍为 10%% 左右", got)
	}
	if shots != 9000 {
		t.Fatal("统计口径错误")
	}
}

// 打空的战斗机仍在场：先攻表里照样有它、仍是敌方目标，但两轮都打不出任何命中。
func TestEmptyFighterStaysInFightButCannotHit(t *testing.T) {
	run := func(ammoOut bool) (hits int) {
		for seed := uint64(1); seed <= 400; seed++ {
			state := State{RNGState: seed, Doctrines: map[string]string{"A": "us", "B": "japan"}, Aircraft: map[string]*AirUnit{}}
			attacker := &AirUnit{AircraftState: AircraftState{ID: "f", Faction: "A", Kind: "fighter", AirCombat: 9, AmmoOut: ammoOut, Strength: 4}}
			target := &AirUnit{AircraftState: AircraftState{ID: "t", Faction: "B", Kind: "fighter", AirCombat: 0, Strength: 4}}
			state.Aircraft[attacker.ID], state.Aircraft[target.ID] = attacker, target
			report := &AirCombatReport{}
			resolveDogfight(&state, []*AirUnit{attacker}, []*AirUnit{target}, report)
			// 靶机自己也会打空弹药返航，命中只看被打退的三种结果：撤退（进检修）、损伤、摧毁。
			if state.Aircraft[target.ID] == nil || target.Maintenance > 0 || target.Damaged {
				hits++
			}
		}
		return hits
	}
	if hits := run(true); hits != 0 {
		t.Fatalf("打空的战斗机不应造成命中，实际 %d 次", hits)
	}
	if hits := run(false); hits == 0 {
		t.Fatal("对照组应有命中，否则测试本身无效")
	}
}

func TestEmptyFighterCannotLaunchUntilRearmed(t *testing.T) {
	state := sandboxState(t)
	aircraft := state.Aircraft["b-cv-01-fighter-x1"]
	aircraft.AmmoOut = true
	err := ValidateAirOrder(state, "B", Order{Type: "LAUNCH_CAP", AircraftIDs: []string{aircraft.ID}})
	if err == nil || !strings.Contains(err.Error(), "打空弹药") {
		t.Fatalf("打空弹药的算子不应能再次出动，实际 %v", err)
	}
	// 落地即整备：回到甲板/机库时清掉标记。
	aircraft.Status = "cap"
	LandAircraft(&state, aircraft, state.Units[aircraft.CarrierID])
	if aircraft.AmmoOut {
		t.Fatal("落地后应清除弹药耗尽标记")
	}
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

func TestRecordAircraftLossSplitsDamageAndWithdrawal(t *testing.T) {
	report := &AirCombatReport{}
	damaged := &AirUnit{AircraftState: AircraftState{ID: "damaged"}}
	withdrawn := &AirUnit{AircraftState: AircraftState{ID: "withdrawn"}}
	destroyed := &AirUnit{AircraftState: AircraftState{ID: "destroyed"}}
	recordAircraftLoss(report, damaged, "损伤", true)
	recordAircraftLoss(report, damaged, "损伤", true)
	recordAircraftLoss(report, withdrawn, "撤退", true)
	recordAircraftLoss(report, destroyed, "摧毁", false)
	if report.AttackerDisabled != 2 || report.AttackerDamaged != 1 || report.AttackerWithdrawn != 1 || report.DefenderLosses != 1 {
		t.Fatalf("航空损失分类不正确：%+v", report)
	}
}
