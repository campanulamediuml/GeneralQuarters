package game

import "testing"

func hasEventType(events []EngineEvent, kind string) bool {
	for _, event := range events {
		if event.Type == kind {
			return true
		}
	}
	return false
}

// farWaterCoord 找一格离防守方所有单位和机场都超过对空雷达探测半径（5 格）的水面，
// 用来摆"雷达够不着"的来袭编队；near 限定它在这点附近，方便从真实的机场起飞。
func farWaterCoord(t *testing.T, state State, near, defender string, within int) string {
	t.Helper()
	// 地图数据只逐格列出陆地和特殊格，水面是默认值：候选点从陆地格及其邻格里取。
	candidates := []string{}
	for _, cell := range state.Map.Cells {
		candidates = append(candidates, cell.Coord)
		candidates = append(candidates, Neighbors(cell.Coord)...)
	}
	for _, coord := range candidates {
		if terrainAt(state.Map, coord) != TerrainWater || Distance(near, coord) > within {
			continue
		}
		clear := true
		for _, unit := range state.Units {
			if unit.Faction == defender && Distance(unit.Coord, coord) <= 5 {
				clear = false
				break
			}
		}
		for _, airfield := range state.Airfields {
			if airfield != nil && airfield.Faction == defender && Distance(airfield.Coord, coord) <= 5 {
				clear = false
				break
			}
		}
		if clear {
			return coord
		}
	}
	t.Fatal("地图上找不到一块远离防守方的水域")
	return ""
}

// 回归：陆基打击编队在途中同样要接受敌方雷达发现判定和 CAP 前出拦截（规则书 11.3）。
// 以前这一步只接在舰载路径上，陆攻队飞到美军头顶都没有掷过一次雷达骰，
// "提前发现 → 损管 +1" 也从不生效。
func TestGroundStrikeInterceptedByRadar(t *testing.T) {
	state := sandboxState(t)
	state.Year = 1944 // 1944 年美军引导成功率 60%；夹具剧本是 1942 年，只有 10%
	// 美军航母停在 0606：机载雷达 1 格内表值 90%，再加一座 1 格内表值 100% 的机场雷达兜底。
	// 单机编队只吃表值的 10%（9% + 10%），1944 年引导 60%，下面按种子重掷到截获 + 引导成功为止。
	state.Units["a2-cv-01"].Coord = "0606"
	state.Airfields["tst-radar"] = &Airfield{ID: "tst-radar", Faction: "A", Name: "测试雷达站", Type: AirfieldMedium,
		Coord: "0606", Radar: true, Strength: 20, MaxStrength: 20, Runways: 2}
	cap := &AirUnit{AircraftState: AircraftState{ID: "tst-cap", Faction: "A", Kind: "fighter", Model: "F6F", Status: "cap",
		Strength: 2, AirCombat: 1, TaskID: "tst-cap", TaskKind: "cap", Coord: "0606", TargetCoord: "0606", OriginCoord: "0606",
		RemainingRange: 20, MaxRange: 20}, CarrierID: "a2-cv-01"}
	state.Aircraft = map[string]*AirUnit{cap.ID: cap}

	bomber := &AirfieldAirUnit{AircraftState: AircraftState{ID: "g-strike", Faction: "B", Kind: "level_bomber", Model: "G4M2", Status: "attack",
		Strength: 5, AirCombat: 1, AntiShip: 4, TaskID: "g-strike", TaskKind: "attack", Coord: "0607", OriginCoord: "0608",
		TargetCoord: "0602", RemainingRange: 30, MaxRange: 30, Loadout: LoadoutBombTank}, AirfieldID: "tst-airfield"}
	state.GroundAir = map[string]*AirfieldAirUnit{bomber.ID: bomber}

	events := []EngineEvent{}
	for seed := uint64(1); seed <= 2000; seed++ {
		state.RNGState = seed
		bomber.WarnedIntercept = false
		events = advanceGroundAttack(&state, bomber)
		if hasEventType(events, "radar_contact") && hasEventType(events, "cap_intercepted") {
			break
		}
	}
	if !hasEventType(events, "radar_contact") || !hasEventType(events, "cap_intercepted") {
		t.Fatalf("陆基打击编队应触发雷达截获和 CAP 前出：%v", events)
	}
	if len(state.AirCombats) != 1 || state.AirCombats[0].Target != "intercept" {
		t.Fatalf("应生成一份雷达引导拦截报告：%+v", state.AirCombats)
	}
	if len(state.AirCombats[0].AttackerModels) == 0 {
		t.Fatal("拦截报告里应有来袭的陆攻编队")
	}
	// 拦截是投影进舰载机算子打的：打完必须撤干净，"已被提前发现"要写回机场算子。
	if state.Aircraft[bomber.ID] != nil {
		t.Fatal("拦截结算后不应把陆基算子残留在 state.Aircraft 里")
	}
	survivor := state.GroundAir[bomber.ID]
	if survivor != nil && !survivor.WarnedIntercept {
		t.Fatalf("被雷达截获的陆基算子应带上\"已被提前发现\"：%+v", survivor)
	}
	if cap.ForwardCoord == "" && state.Aircraft[cap.ID] != nil {
		t.Fatal("CAP 前出拦截后应记录前出点")
	}
}

// 防守方没有任何雷达够得着时：不掷骰、不生成拦截、也不往战报里刷"雷达未能截获"。
func TestStrikeBeyondRadarRollsNothing(t *testing.T) {
	state := coralCombatState(t)
	bomber := state.GroundAir["af-b-rabaul-g3m-1"]
	if bomber == nil {
		t.Fatal("找不到拉包尔的一式陆攻")
	}
	airfield := state.Airfields[bomber.AirfieldID]
	far := farWaterCoord(t, state, airfield.Coord, "A", 2)
	bomber.TaskID = "g-far"
	bomber.TaskKind = "attack"
	bomber.Status = "attack"
	bomber.Returning = false
	bomber.Coord = far
	bomber.OriginCoord = airfield.Coord
	for _, unit := range state.Units {
		if unit.Faction == "A" {
			bomber.TargetCoord = unit.Coord
			break
		}
	}
	bomber.SetRange(60)
	events := advanceGroundAttack(&state, bomber)
	for _, event := range events {
		if event.Type == "radar_missed" || event.Type == "radar_contact" || event.Type == "cap_intercepted" {
			t.Fatalf("雷达够不着的编队不应出现雷达拦截事件：%+v", event)
		}
	}
	if len(state.AirCombats) != 0 {
		t.Fatalf("雷达够不着的编队不应被拦截：%+v", state.AirCombats)
	}
}

// "被雷达提前发现"只属于一次空袭：结算时让对面损管 +1，结算完就清掉。
// 以前从不清零，一架飞机只要被发现过一次，之后每一波出击都白送对面损管 +1。
func TestStrikeConsumesWarnedIntercept(t *testing.T) {
	state := sandboxState(t)
	state.Units["b-cv-01"].Coord = "0608"
	attacker := &AirUnit{AircraftState: AircraftState{ID: "strike-a", Faction: "A", Model: "SB2C", Kind: "dive_bomber", Status: "attack",
		Strength: 2, AirCombat: 2, AntiShip: 4, TaskID: "strike-a", TaskKind: "attack", Coord: "0608", TargetCoord: "0608",
		RemainingRange: 12, MaxRange: 12, WarnedIntercept: true}, CarrierID: "a2-cv-01"}
	state.Aircraft = map[string]*AirUnit{attacker.ID: attacker}

	resolveAirStrike(&state, "strike-a", "0608")
	if len(state.AirCombats) != 1 || !state.AirCombats[0].Detected {
		t.Fatalf("被雷达截获过的空袭应记为提前发现：%+v", state.AirCombats)
	}
	if state.Aircraft[attacker.ID] != nil && attacker.WarnedIntercept {
		t.Fatal("空袭结算完应清掉\"已被提前发现\"")
	}
}

// 回归：甲板被占满时的提示只数真的占着甲板位的算子。"准备打击"的飞机整备完留在机库，
// 以前按 status 把机库里整备待命的打击算子也算成"占着甲板"，提示指着无辜的飞机。
func TestCarrierPreventedByIgnoresHangarPreparedStrike(t *testing.T) {
	state := sandboxState(t)
	carrier := state.Units["b-cv-01"]
	ids := []string{}
	for id, aircraft := range state.Aircraft {
		if aircraft.CarrierID == carrier.ID {
			ids = append(ids, id)
		}
	}
	view := VisibleAviation(state, "B")
	deckLength := 0
	for _, item := range view.Carriers {
		if item.UnitID == carrier.ID {
			deckLength = item.DeckLength
		}
	}
	if deckLength == 0 || len(ids) <= deckLength {
		t.Fatalf("夹具不足以摆满甲板：飞机 %d 架，甲板 %d", len(ids), deckLength)
	}
	// 前 deckLength 架是停满了甲板的 CAP；多出来的那架是机库里整备待命、还没选目标的打击算子。
	for index, id := range ids {
		aircraft := state.Aircraft[id]
		aircraft.Returning = false
		if index < deckLength {
			aircraft.Status = "deck"
			aircraft.TaskKind = "cap"
			aircraft.TargetCoord = carrier.Coord
			continue
		}
		aircraft.Status = "service"
		aircraft.ServiceTurns = 1
		aircraft.DeckService = false
		aircraft.TaskKind = "attack"
		aircraft.TargetCoord = ""
	}
	prevented := func() string {
		for _, item := range VisibleAviation(state, "B").Carriers {
			if item.UnitID == carrier.ID {
				if item.DeckUsed < item.DeckLength {
					t.Fatalf("前提不成立：甲板没有被占满（%d/%d）", item.DeckUsed, item.DeckLength)
				}
				return item.PreventedBy
			}
		}
		t.Fatal("投影里找不到航母")
		return ""
	}
	if text := prevented(); text != "" {
		t.Fatalf("机库里待命的准备打击算子不该被说成占着甲板：%s", text)
	}
	// 真有一架没有目标的打击算子停在甲板上时，提示要指出来。
	state.Aircraft[ids[deckLength]].Status = "deck"
	if text := prevented(); text == "" {
		t.Fatal("甲板上的无目标打击算子应在提示里指出")
	}
}
