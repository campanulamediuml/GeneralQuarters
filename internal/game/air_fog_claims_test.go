package game

import (
	"encoding/json"
	"sort"
	"strings"
	"testing"
)

func claimState(t *testing.T, doctrines map[string]string) State {
	t.Helper()
	state := sandboxState(t)
	state.Doctrines = doctrines
	return state
}

// 击落声称 = (真实击落 + 退出战斗的一半) × 本次交战的阵营系数 + 按参战规模追加的虚报：
// 美军 1–2 倍、虚报 8%，日军 2–15 倍、虚报 30%；单次声称不超过参战敌机数的 5 倍。
func TestClaimedAirLossesFollowFactionMultiplier(t *testing.T) {
	run := func(doctrine string, destroyed, disabled, opposing int) (lo, hi, total int) {
		state := claimState(t, map[string]string{"B": doctrine})
		lo, hi = 1<<30, -1
		const trials = 600
		for i := 0; i < trials; i++ {
			state.RNGState = uint64(i+1)*2654435761 + 99
			claimed := rollClaimedAirLosses(&state, "B", destroyed, disabled, opposing, true)
			if claimed < lo {
				lo = claimed
			}
			if claimed > hi {
				hi = claimed
			}
			total += claimed
		}
		return lo, hi, total / trials
	}

	if lo, _, _ := run("us", 3, 0, 20); lo < 3 {
		t.Fatalf("美军声称不得低于真实击落：min=%d", lo)
	}
	// 美军：3 击落 × 1–2 = 3–6，再加 20 架参战的虚报 1–2（期望 1.6）。
	if _, hi, _ := run("us", 3, 0, 20); hi > 8 {
		t.Fatalf("美军声称不得超过真实击落的 2 倍加虚报：max=%d", hi)
	}
	if _, _, avg := run("us", 3, 0, 20); avg < 4 || avg > 7 {
		t.Fatalf("美军声称均值应约 6.1：avg=%d", avg)
	}
	// 日军：3 击落 × 2–15 = 6–45，再加 20 架参战的虚报 6（期望 6）。
	if lo, hi, avg := run("japan", 3, 0, 20); lo < 12 || hi > 51 || avg < 29 || avg > 34 {
		t.Fatalf("日军声称应落在 12–51 且均值约 31.5：min=%d max=%d avg=%d", lo, hi, avg)
	}
	// 退出战斗的敌机一半被当成击落：0 击落、4 架退出 → 美军 2–4，再加虚报 1–2。
	if lo, hi, _ := run("us", 0, 4, 20); lo < 3 || hi > 6 {
		t.Fatalf("退出战斗的一半应计入声称：min=%d max=%d", lo, hi)
	}
	// 没有击落也没有退出，只剩按参战规模追加的虚报：12 架参战 → 日军 3–4；未交战同样为 0。
	state := claimState(t, map[string]string{"B": "japan"})
	for seed := uint64(1); seed <= 200; seed++ {
		state.RNGState = seed
		if got := rollClaimedAirLosses(&state, "B", 0, 0, 12, true); got < 3 || got > 4 {
			t.Fatalf("没有击落时日军也该按参战规模虚报 3–4：got=%d", got)
		}
		if got := rollClaimedAirLosses(&state, "B", 4, 2, 12, false); got != 0 {
			t.Fatalf("未交战不该声称：got=%d", got)
		}
	}
	// 常识上限：参战敌机只有 4 架，日军击落 10 架（跨多次交战累计）也最多报 20。
	if _, hi, _ := run("japan", 10, 0, 4); hi > 20 {
		t.Fatalf("单次声称不得超过参战敌机数的 5 倍：max=%d", hi)
	}
}

// 虚报只看交战规模：单机接敌多半什么都不报，大机群交战一定报出一串击落。
func TestClaimedAirLossPaddingScalesWithEngagement(t *testing.T) {
	count := func(doctrine string, opposing int) (zeros, total, min, max int) {
		state := claimState(t, map[string]string{"B": doctrine})
		min = 1 << 30
		for seed := uint64(1); seed <= 2000; seed++ {
			state.RNGState = seed*7919 + 13
			got := rollClaimedAirLosses(&state, "B", 0, 0, opposing, true)
			total += got
			if got == 0 {
				zeros++
			}
			if got < min {
				min = got
			}
			if got > max {
				max = got
			}
		}
		return zeros, total, min, max
	}
	if zeros, total, min, max := count("us", 1); zeros < 1700 || total > 200 || min != 0 || max > 1 {
		t.Fatalf("美军对单机接敌应几乎不虚报：zeros=%d total=%d min=%d max=%d", zeros, total, min, max)
	}
	if zeros, total, _, _ := count("japan", 1); zeros < 1200 || zeros > 1500 || total > 900 {
		t.Fatalf("日军对单机接敌约三成报 1 架：zeros=%d total=%d", zeros, total)
	}
	if _, total, min, max := count("japan", 40); min != 12 || max > 13 || total < 24000 || total > 26000 {
		t.Fatalf("日军对 40 架应虚报 12–13：total=%d min=%d max=%d", total, min, max)
	}
}

func TestClaimedShipResultsTextIsAttackerFavorable(t *testing.T) {
	text := claimedShipResultText(&AirCombatReport{ClaimedSunk: 1, ClaimedSunkTypes: map[string]int{"CV": 1},
		ClaimedTagCounts: map[string]int{"burning": 2, "tilt": 1, "ammo_explosion": 1, "small_fire": 1}})
	if !strings.Contains(text, "击沉敌舰1艘（航母1）") || !strings.Contains(text, "另有小型火灾1艘") ||
		!strings.Contains(text, "另有起火燃烧2艘") || !strings.Contains(text, "另有弹药库爆炸1艘") || !strings.Contains(text, "另有进水倾斜1艘") {
		t.Fatalf("宣称文案不对：%q", text)
	}
	if strings.Contains(text, "未确认") || strings.Contains(text, "待核实") {
		t.Fatalf("玩家战果文案不应标注未确认或待核实：%q", text)
	}
	if claimedShipResultText(&AirCombatReport{}) != "" {
		t.Fatal("没有宣称就不该生成文案")
	}
	if text := claimTypeBreakdown(map[string]int{"DD": 2, "CV": 2, "BB": 1}); !strings.HasPrefix(text, "航母2") || !strings.Contains(text, "战列舰1") || !strings.HasSuffix(text, "驱逐舰2") {
		t.Fatalf("舰种明细顺序不对：%q", text)
	}
}

// strikeFleet 让 sandbox 里的 TG-A-CV 整支待在 0608，日军舰艇全部挪到 0101（脱离目视距离），
// 返回舰队的键和成员。
func strikeFleet(state *State, t *testing.T) (string, []Unit) {
	t.Helper()
	for _, unit := range state.Units {
		if unit != nil && unit.Faction == "B" {
			unit.Coord = "0101"
		}
	}
	carrier := state.Units["a2-cv-01"]
	carrier.Coord = "0608"
	fleetID := FleetKey(carrier)
	members := []Unit{}
	for _, unit := range state.Units {
		if unit != nil && unit.Faction == "A" && FleetKey(unit) == fleetID {
			unit.Coord = "0608"
			members = append(members, *unit)
		}
	}
	sort.Slice(members, func(i, j int) bool { return members[i].ID < members[j].ID })
	return fleetID, members
}

func japaneseStrike(task string) map[string]*AirUnit {
	return map[string]*AirUnit{
		task + "-a": {AircraftState: AircraftState{ID: task + "-a", Faction: "B", Model: "D3A", Kind: "dive_bomber", Loadout: LoadoutBomb, Status: "attack", Strength: 2, AirCombat: 2, AntiShip: 4, TaskID: task, TaskKind: "attack", Coord: "0608", TargetCoord: "0608", RemainingRange: 12, MaxRange: 12}, CarrierID: "b-cv-01"},
		task + "-b": {AircraftState: AircraftState{ID: task + "-b", Faction: "B", Model: "B5N", Kind: "torpedo_bomber", Loadout: LoadoutTorpedo, Status: "attack", Strength: 2, AirCombat: 2, AntiShip: 4, TaskID: task, TaskKind: "attack", Coord: "0608", TargetCoord: "0608", RemainingRange: 12, MaxRange: 12}, CarrierID: "b-cv-01"},
	}
}

// 走真实空袭流程：日军空袭美军航母编队，声称挂在日军对该舰队的情报上——
// 真实击沉一定被报沉；常规逐舰声称不重复，大规模波次可以重复报沉；声称命中数不设上限；
// 被报沉的舰在日军眼里消失，但在真实结算里仍然浮着；美军和观战者看不到任何一面之词。
func TestStrikeClaimsAttachToObserverIntel(t *testing.T) {
	claimedSunkAfloat, found := 0, 0
	for seed := uint64(1); seed <= 300 && (found < 6 || claimedSunkAfloat == 0); seed++ {
		state := sandboxState(t)
		state.Doctrines = map[string]string{"A": "us", "B": "japan"}
		fleetID, _ := strikeFleet(&state, t)
		state.Aircraft = japaneseStrike("strike-a")
		state.RNGState = seed
		events := resolveAirStrike(&state, "strike-a", "0608")
		if len(state.AirCombats) != 1 || state.AirCombats[0].BombAttempts == 0 {
			continue
		}
		raw := state.AirCombats[0]
		contact := state.Contacts["B"][fleetID]
		if contact == nil || len(contact.ShipClaims) == 0 {
			continue
		}
		found++
		if raw.ClaimedStrikeHits < 0 {
			t.Fatalf("声称命中数不能为负：%d", raw.ClaimedStrikeHits)
		}
		sunk := 0
		for shipID, claim := range contact.ShipClaims {
			if claim.Hits < 1 && !claim.Sunk {
				t.Fatalf("没有任何声称的舰不该挂在情报上：%s=%+v", shipID, claim)
			}
			if !claim.Sunk {
				continue
			}
			sunk++
			if unit := state.Units[shipID]; unit == nil || unit.Strength <= 0 {
				continue
			}
			claimedSunkAfloat++
			// 被报沉但实际浮着：日军投影里没有它，美军自己看得到。
			raiseContactToMax(&state, "B", fleetID, fleetMembers(&state, fleetID))
			for _, unit := range VisibleUnits(state, "B") {
				if unit.ID == shipID {
					t.Fatalf("被声称击沉的舰不应出现在日军的投影里：%s", shipID)
				}
			}
			if state.Units[shipID] == nil {
				t.Fatalf("声称击沉不得真的移除舰船：%s", shipID)
			}
		}
		if sunk != raw.ClaimedSunk {
			t.Fatalf("报告里的击沉数应等于情报里新报沉的舰数：report=%d intel=%d", raw.ClaimedSunk, sunk)
		}
		attackerText := ""
		for _, event := range events {
			if event.Type != "air_combat_resolved" {
				continue
			}
			if event.Audience == "B" {
				attackerText = event.Text
			} else if strings.Contains(event.Text, "击沉敌舰") || strings.Contains(event.Text, "另有") {
				t.Fatalf("日军的一面之词泄露给了 %s：%s", event.Audience, event.Text)
			}
		}
		if strings.Contains(attackerText, "未确认") || strings.Contains(attackerText, "待核实") || !strings.Contains(attackerText, "命中") {
			t.Fatalf("日军战报应直接给出玩家视角的命中与战果：%q", attackerText)
		}
	}
	if found == 0 {
		t.Fatal("300 个种子里没有出现带战果声称的空袭")
	}
	if claimedSunkAfloat == 0 {
		t.Fatal("300 个种子里日军从未虚报击沉一艘实际浮着的舰")
	}
}

// 权重池：航母、战列舰更容易被报"打沉、打瘫、打爆"；甲板摧毁只会安在航母头上；
// 被追加虚构战果的概率按舰种倍率放大（日军 50% 基础：航母 75%、驱逐舰 40%）。
func TestShipClaimProfileFavorsCapitals(t *testing.T) {
	if shipClaimProfileFor("CV").pool["deck_destroyed"] == 0 {
		t.Fatal("航母的权重池应包含甲板摧毁")
	}
	for _, shipType := range []string{"BB", "CA", "CL", "DD", "TRS"} {
		if shipClaimProfileFor(shipType).pool["deck_destroyed"] != 0 {
			t.Fatalf("%s 不该被报甲板摧毁", shipType)
		}
	}
	state := sandboxState(t)
	_, members := strikeFleet(&state, t)
	var cv, dd *Unit
	for i := range members {
		switch {
		case IsCarrier(&members[i]):
			cv = &members[i]
		case upperType(members[i].Type) == "DD" && dd == nil:
			dd = &members[i]
		}
	}
	if cv == nil || dd == nil {
		t.Fatalf("夹具需要同编队的航母与驱逐舰：%+v", members)
	}
	counts := map[string]int{}
	trials := 400
	for seed := uint64(1); seed <= uint64(trials); seed++ {
		state := sandboxState(t)
		state.Doctrines = map[string]string{"A": "us", "B": "japan"}
		state.RNGState = seed
		state.ClaimRNGState = seed
		report := &AirCombatReport{AttackerFaction: "B", DefenderFaction: "A", BombAttempts: 8}
		for _, ship := range members {
			report.TargetAllocations = append(report.TargetAllocations, StrikeAllocation{ShipID: ship.ID, Hits: 1})
		}
		applyStrikeShipClaims(&state, report, "fleet", members)
		contact := state.Contacts["B"]["fleet"]
		if contact == nil {
			continue
		}
		for _, ship := range []*Unit{cv, dd} {
			claim := contact.ShipClaims[ship.ID]
			if claim != nil && (claim.Sunk || claim.Crippled || len(claim.Tags) > 0) {
				counts[ship.ID]++
				if ship.ID == dd.ID && claim.Tags != nil {
					for _, tag := range claim.Tags {
						if tag == "deck_destroyed" {
							t.Fatal("驱逐舰被报了甲板摧毁")
						}
					}
				}
			}
		}
	}
	if counts[cv.ID] == 0 || counts[dd.ID] == 0 {
		t.Fatalf("两种舰都应出现过虚构战果：cv=%d dd=%d", counts[cv.ID], counts[dd.ID])
	}
	if float64(counts[cv.ID]) < float64(counts[dd.ID])*1.4 {
		t.Fatalf("航母被追加虚构战果应明显多于驱逐舰：cv=%d dd=%d", counts[cv.ID], counts[dd.ID])
	}
}

// 击沉权重按空袭目标选择的权重排序：航母最容易被报沉，战列舰次之，巡洋舰逐级下降，驱逐舰／运输船垫底。
func TestShipClaimSunkShareFollowsStrikeTargeting(t *testing.T) {
	order := []string{"CV", "BB", "CA", "CL", "DD"}
	shares := map[string]float64{}
	for _, shipType := range order {
		shares[shipType] = shipClaimSunkShare(shipType)
	}
	if shares["CV"] < 0.55 {
		t.Fatalf("被追加战果的航母应有一大半被报沉：%.3f", shares["CV"])
	}
	for i := 1; i < len(order); i++ {
		if shares[order[i-1]] <= shares[order[i]] {
			t.Fatalf("击沉占比应按 %s > %s 排序：%.3f vs %.3f", order[i-1], order[i], shares[order[i-1]], shares[order[i]])
		}
	}
	for _, shipType := range []string{"CVL", "CVE"} {
		if shares[shipType] = shipClaimSunkShare(shipType); shares[shipType] != shares["CV"] {
			t.Fatalf("%s 应与舰队航母同一权重池", shipType)
		}
	}
	// 日军 50% 基础 × 航母倍率 2 = 100%：被声称命中的航母必追加一条战果，其中约六成是击沉。
	if bias := shipClaimProfileFor("CV").bias; bias*50 > 100 || bias*50 < 99 {
		t.Fatalf("日军对被声称命中的航母应必追加战果：bias=%v", bias)
	}
}

// 同一支舰队短时间内挨两次空袭：第二波不会把已经报沉的舰再报一次，虚报不叠虚报；
// 真实结算照常——第一波被"报沉"的舰第二波仍然会被瞄准、命中、计入真实战果。
func TestSecondStrikeDoesNotDoubleClaimSunkShips(t *testing.T) {
	checked := 0
	for seed := uint64(1); seed <= 400 && checked < 5; seed++ {
		state := sandboxState(t)
		state.Doctrines = map[string]string{"A": "us", "B": "japan"}
		fleetID, members := strikeFleet(&state, t)
		state.RNGState = seed
		state.Aircraft = japaneseStrike("strike-a")
		resolveAirStrike(&state, "strike-a", "0608")
		contact := state.Contacts["B"][fleetID]
		if contact == nil {
			continue
		}
		firstSunk := map[string]bool{}
		for shipID, claim := range contact.ShipClaims {
			firstSunk[shipID] = claim.Sunk
		}
		if len(firstSunk) == 0 {
			continue
		}
		checked++
		state.Aircraft = japaneseStrike("strike-b")
		for _, unit := range members {
			if alive := state.Units[unit.ID]; alive != nil {
				alive.Coord = "0608"
			}
		}
		raw := len(state.AirCombats)
		resolveAirStrike(&state, "strike-b", "0608")
		if len(state.AirCombats) == raw {
			t.Fatalf("第二波空袭没有生成报告（seed=%d）", seed)
		}
		second := state.AirCombats[len(state.AirCombats)-1]
		secondSunk := 0
		for shipID, claim := range contact.ShipClaims {
			if firstSunk[shipID] && !claim.Sunk {
				t.Fatalf("第一波已报沉的舰在第二波后不应复活：%s", shipID)
			}
			if claim.Sunk && !firstSunk[shipID] {
				secondSunk++
			}
		}
		if secondSunk != second.ClaimedSunk {
			t.Fatalf("第二波报告的击沉数应只统计新报沉的舰：report=%d new=%d", second.ClaimedSunk, secondSunk)
		}
		for _, allocation := range second.TargetAllocations {
			if allocation.Hits > 0 && state.Units[allocation.ShipID] == nil {
				t.Fatalf("第二波命中了真实已不存在的舰：%s", allocation.ShipID)
			}
		}
	}
	if checked == 0 {
		t.Fatal("400 个种子里没有出现带战果声称的第一波空袭")
	}
}

// 核实：被连续观测的舰队逐回合掷骰，成功率按阵营逐回合上升（美军 50/75/100，日军 25/50/75/100）；
// 生成声称的那一回合不掷。核实后声称清除，被虚报击沉的舰重新出现，战报告知"此前报告不实"。
func TestShipClaimsVerifyUnderObservation(t *testing.T) {
	run := func(doctrine string, turns int) {
		state := sandboxState(t)
		state.Doctrines = map[string]string{"A": "us", "B": doctrine}
		fleetID, members := strikeFleet(&state, t)
		observer := "B"
		state.Turn = 10
		raiseContactToMax(&state, observer, fleetID, members)
		contact := state.Contacts[observer][fleetID]
		contact.ShipClaims = map[string]*ShipClaimState{
			"a2-cv-01":                 {Sunk: true, Hits: 3, Turn: state.Turn},
			members[len(members)-1].ID: {Tags: []string{"burning"}, Hits: 1, Turn: state.Turn},
		}
		if got := verifyShipClaims(&state, observer, contact, members); len(got) != 0 || len(contact.ShipClaims) != 2 {
			t.Fatalf("[%s] 生成声称的回合不应核实", doctrine)
		}
		corrected := false
		for step := 1; step <= 40; step++ {
			state.Turn = 10 + step
			events := verifyShipClaims(&state, observer, contact, members)
			for _, event := range events {
				if strings.Contains(event.Text, "仍在编队中") {
					corrected = true
				}
			}
			if len(contact.ShipClaims) == 0 {
				break
			}
		}
		if len(contact.ShipClaims) != 0 {
			t.Fatalf("[%s] 连续观测足够回合后声称应全部核实：%v", doctrine, contact.ShipClaims)
		}
		if !corrected {
			t.Fatalf("[%s] 虚报击沉被核实时应发出更正战报", doctrine)
		}
		if contact.ShipClaims != nil {
			t.Fatalf("[%s] 清空的声称表应释放", doctrine)
		}
	}
	run("us", 0)
	run("japan", 0)

	// 没被观测就不核实：回合推进但从不调用观测，声称原样挂着。
	state := sandboxState(t)
	state.Doctrines = map[string]string{"A": "us", "B": "us"}
	fleetID, members := strikeFleet(&state, t)
	raiseContactToMax(&state, "B", fleetID, members)
	contact := state.Contacts["B"][fleetID]
	contact.ShipClaims = map[string]*ShipClaimState{"a2-cv-01": {Sunk: true, Turn: 1}}
	// 本回合的"新情报"标记只属于建立接触的那一回合；之后没有侦察机也没有目视。
	for key := range state.IntelFresh {
		delete(state.IntelFresh, key)
	}
	for turn := 2; turn <= 6; turn++ {
		state.Turn = turn
		refreshContactMembers(&state)
		if contact.ShipClaims["a2-cv-01"] == nil {
			t.Fatal("没有侦察机或目视时声称不应被核实")
		}
	}

	// 侦察中断：核实进度清零，重新跟踪后从第一档概率重新开始。
	if contact.ShipClaims["a2-cv-01"].ObservedTurns != 0 {
		t.Fatalf("断开跟踪后核实进度应清零：turns=%d", contact.ShipClaims["a2-cv-01"].ObservedTurns)
	}
	contact.ShipClaims["a2-cv-01"].ObservedTurns = 2
	for key := range state.IntelFresh {
		delete(state.IntelFresh, key)
	}
	state.Turn = 9
	refreshContactMembers(&state)
	if got := contact.ShipClaims["a2-cv-01"].ObservedTurns; got != 0 {
		t.Fatalf("没有观测的回合不应推进核实进度：turns=%d", got)
	}
}

// 核实成功率 =（基础 + 每回合增量）× 观测机组熟练度 × 天气天色，不是固定几回合必过。
func TestShipClaimVerifyChanceAppliesSkillAndWeather(t *testing.T) {
	state := sandboxState(t)
	state.Doctrines = map[string]string{"A": "us", "B": "us"}
	fleetID, members := strikeFleet(&state, t)
	raiseContactToMax(&state, "B", fleetID, members)
	contact := state.Contacts["B"][fleetID]
	// 沙盘没有云：按晴天计。
	state.Map.Clouds = ""
	state.Map.Cells = nil
	if got := shipClaimVerifyChance(&state, "B", contact, 1); got != 50 {
		t.Fatalf("美军普通机组晴天第一回合应为 50%%：got=%v", got)
	}
	if got := shipClaimVerifyChance(&state, "B", contact, 3); got != 100 {
		t.Fatalf("美军普通机组晴天第三回合应为 100%%：got=%v", got)
	}
	// 精锐跟踪机：第一回合 75%。
	tracker := &AirUnit{AircraftState: AircraftState{ID: "tracker", Faction: "B", Model: "F6F", Kind: "fighter", Status: "recon", Skill: PilotAce, Strength: 2, TrackingFleetID: fleetID, Coord: members[0].Coord}, Launched: true}
	state.Aircraft["tracker"] = tracker
	if got := shipClaimVerifyChance(&state, "B", contact, 1); got != 75 {
		t.Fatalf("精锐机组第一回合应为 75%%：got=%v", got)
	}
	tracker.Skill = PilotRookie
	if got := shipClaimVerifyChance(&state, "B", contact, 1); got != 40 {
		t.Fatalf("新手机组第一回合应为 40%%：got=%v", got)
	}
	tracker.Skill = PilotRegular
	// 雨 ×0.5，夜间再 ×0.5。
	state.Map.Cells = []MapCell{{Coord: members[0].Coord, Weather: "rain"}}
	state.Night = true
	if got := shipClaimVerifyChance(&state, "B", contact, 1); got != 12.5 {
		t.Fatalf("雨夜第一回合应为 12.5%%：got=%v", got)
	}
	state.Night = false
	state.Doctrines["B"] = "japan"
	if got := shipClaimVerifyChance(&state, "B", contact, 1); got != 12.5 {
		t.Fatalf("日军雨中第一回合应为 12.5%%：got=%v", got)
	}
	state.Map.Cells = nil
	if got := shipClaimVerifyChance(&state, "B", contact, 2); got != 37.5 {
		t.Fatalf("日军晴天第二回合应为 37.5%%：got=%v", got)
	}
}

// 被声称击沉的舰在观测方投影里消失，编队规模同步缩减；声称的火灾／倾斜画在对应敌舰上。
func TestShipClaimsProjectOntoEnemyFleet(t *testing.T) {
	state := sandboxState(t)
	fleetID, members := strikeFleet(&state, t)
	raiseContactToMax(&state, "B", fleetID, members)
	contact := state.Contacts["B"][fleetID]
	sunkID, burningID := members[0].ID, members[len(members)-1].ID
	contact.ShipClaims = map[string]*ShipClaimState{
		sunkID:    {Sunk: true, Hits: 2, Turn: 1},
		burningID: {Tags: []string{"burning", "ammo_explosion"}, Hits: 4, Turn: 1},
	}
	state.Turn = 2
	refreshContactMembers(&state)
	if contact.Count != len(members)-1 {
		t.Fatalf("编队规模应按投影后的艘数记：count=%d want=%d", contact.Count, len(members)-1)
	}
	units := projectedContactUnitsFor(state, *contact)
	if len(units) != len(members)-1 {
		t.Fatalf("投影里不应出现被声称击沉的舰：got=%d want=%d", len(units), len(members)-1)
	}
	for _, unit := range units {
		if unit.ID == sunkID {
			t.Fatalf("被声称击沉的舰不应出现在投影里：%s", sunkID)
		}
		if unit.ID == burningID {
			if unit.Damage == nil || unit.Damage.Fire != "burning" || len(unit.ClaimedTags) != 2 || unit.ClaimedHits != 4 {
				t.Fatalf("声称的战果应画在敌舰投影上：%+v", unit.Damage)
			}
		} else if unit.ClaimedHits != 0 || len(unit.ClaimedTags) != 0 {
			t.Fatalf("没有声称的舰不应带声称标记：%s", unit.ID)
		}
	}
	encoded, err := json.Marshal(units)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "claimed_") || !strings.Contains(string(encoded), "observed_hits") || !strings.Contains(string(encoded), "observed_tags") {
		t.Fatalf("敌舰公开投影应只含中性观测字段：%s", encoded)
	}
}

// 损失台账按原因拆分；对局结束前敌方的原因明细不下发，终局后公开。
func TestAircraftLossLedgerSplitsByCause(t *testing.T) {
	state := sandboxState(t)
	state.AircraftRoster = map[string]AirUnit{
		"shot": {AircraftState: AircraftState{ID: "shot", Faction: "A", Model: "F6F", Kind: "fighter"}},
	}
	noteAircraftLossCause(&state, "shot", LossCauseAir)
	delete(state.Aircraft, "shot")
	settleAircraftLosses(&state)
	byCause := func(faction string) map[string]int {
		return VisibleLosses(state, faction)["A"].AircraftByCause
	}
	if got := byCause("A"); got[LossCauseAir] != 1 || got[LossCauseOther] != 0 {
		t.Fatalf("己方台账应按原因拆分：%v", got)
	}
	if got := byCause("B"); len(got) != 0 {
		t.Fatalf("对局结束前敌方损失原因不应下发：%v", got)
	}
	state.Outcome = &GameOutcome{Winner: "A", Reason: "test"}
	if got := byCause("B"); got[LossCauseAir] != 1 {
		t.Fatalf("终局后敌方损失原因应公开：%v", got)
	}
}

func TestFinishedOwnLedgerCarriesOpponentClaims(t *testing.T) {
	state := sandboxState(t)
	state.AirClaims = map[string]int{"A": 30, "B": 7}
	if got := VisibleLosses(state, "A")["A"].OpponentClaimedAircraft; got != 0 {
		t.Fatalf("对局结束前不应下发敌方对我方的声称击落数，实际 %d", got)
	}
	state.Outcome = &GameOutcome{Winner: "A", Reason: "test"}
	own := VisibleLosses(state, "A")
	if got := own["A"].OpponentClaimedAircraft; got != 7 {
		t.Fatalf("终局后己方台账应带敌方声称击落我方 7 个算子，实际 %d", got)
	}
	if got := own["B"].OpponentClaimedAircraft; got != 0 {
		t.Fatalf("敌方台账不应带 opponent_claimed_aircraft，实际 %d", got)
	}
	if got := VisibleLosses(state, "B")["B"].OpponentClaimedAircraft; got != 30 {
		t.Fatalf("终局后日军视角应带美军声称击落 30 个算子，实际 %d", got)
	}
}
