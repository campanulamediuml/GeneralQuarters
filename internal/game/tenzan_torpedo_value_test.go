package game

import (
	"bytes"
	"encoding/json"
	"testing"
)

// 天山（B6N2）单独设置了“挂鱼雷时的对舰值”：挂鱼雷 4，挂炸弹仍是表列的 3，
// 重型炸弹按通用规则在表列值上各加 1（对舰 4、对地 3）。三个用到天山的单位库一致。
func TestTenzanTorpedoAttackValues(t *testing.T) {
	for _, scenarioID := range []string{"_marianas", "_marianas_historical", "_symmetric"} {
		_, _, catalog, err := LoadScenario("../../content", scenarioID)
		if err != nil {
			t.Fatalf("加载 %s 失败：%v", scenarioID, err)
		}
		tenzan := aircraftDefinition(catalog, "b6n")
		if tenzan == nil {
			t.Fatalf("%s 的单位库里没有天山", scenarioID)
		}
		if tenzan.AntiShip != 3 || tenzan.AntiGround != 2 || tenzan.AntiShipTorpedo != 4 {
			t.Errorf("%s 天山应为对舰 3 / 鱼雷对舰 4 / 对地 2，实际 %d / %d / %d", scenarioID, tenzan.AntiShip, tenzan.AntiShipTorpedo, tenzan.AntiGround)
		}
		// 天山能选的每一种挂载都列在这里：对舰 / 对地
		want := map[string][2]int{
			"副油箱":       {0, 0},
			"反潜深弹（副油箱）": {0, 0},
			"反潜深弹":      {0, 0},
			"鱼雷（副油箱）":   {4, 0},
			"炸弹（副油箱）":   {3, 2},
			"重型炸弹":      {4, 3},
			"鱼雷":        {4, 0},
		}
		seen := map[string]bool{}
		for _, loadout := range LoadoutOptionsFor(tenzan.Kind, tenzan.Seaplane, tenzan.AntiGround, tenzan.AntiShip, tenzan.BombCapable, tenzan.TorpedoCapable) {
			label := loadout.Label()
			exp, ok := want[label]
			if !ok {
				t.Errorf("%s 天山多出一个没预料到的挂载：%s", scenarioID, label)
				continue
			}
			seen[label] = true
			got := [2]int{EffectiveAntiShipFor(tenzan.Kind, loadout, tenzan.AntiShip, tenzan.AntiShipTorpedo), EffectiveAntiGround(tenzan.Kind, loadout, tenzan.AntiGround)}
			if got != exp {
				t.Errorf("%s 天山挂%s应为对舰 %d / 对地 %d，实际 %d / %d", scenarioID, label, exp[0], exp[1], got[0], got[1])
			}
		}
		for label := range want {
			if !seen[label] {
				t.Errorf("%s 天山没有%s这个挂载", scenarioID, label)
			}
		}
	}
}

// “鱼雷对舰值”只影响设置了它的机型：全部剧本的全部机型，在它为 0 时新旧两个函数逐项相同。
// 老存档里没有这个字段，读出来是 0，也走这条路。
func TestTorpedoAttackValueLeavesOtherAircraftUnchanged(t *testing.T) {
	scenarios := []string{"_coral_real", "_midway", "_santa_cruz", "_marianas", "_marianas_historical", "_symmetric"}
	loadouts := []Loadout{LoadoutNone, LoadoutTank, LoadoutReconTank, LoadoutAirTank, LoadoutTransfer, LoadoutRecon, LoadoutAir,
		LoadoutTorpedoTank, LoadoutTorpedo, LoadoutBombTank, LoadoutBomb, LoadoutDepthChargeTank, LoadoutDepthCharge}
	set := 0
	checked := 0
	for _, scenarioID := range scenarios {
		_, _, catalog, err := LoadScenario("../../content", scenarioID)
		if err != nil {
			t.Fatalf("加载 %s 失败：%v", scenarioID, err)
		}
		for i := range catalog.Air {
			def := &catalog.Air[i]
			if def.AntiShipTorpedo != 0 {
				set++
				continue
			}
			for _, loadout := range loadouts {
				got, want := EffectiveAntiShipFor(def.Kind, loadout, def.AntiShip, def.AntiShipTorpedo), EffectiveAntiShip(def.Kind, loadout, def.AntiShip)
				if got != want {
					t.Errorf("%s %s 挂%s：没设置鱼雷对舰值，应为 %d，实际 %d", scenarioID, def.Model, loadout.Label(), want, got)
				}
				checked++
			}
		}
	}
	if checked == 0 {
		t.Fatal("没有检查到任何机型")
	}
	if set != 3 {
		t.Errorf("应只有三个单位库的天山设置了鱼雷对舰值，实际 %d 处", set)
	}
	// 纯函数层面的全组合：设了值也只改挂鱼雷这一种情况，其余挂载一律照旧
	kinds := []string{"fighter", "dive_bomber", "torpedo_bomber", "level_bomber", "medium_bomber", "heavy_bomber", "strategic_bomber", "recon"}
	for _, kind := range kinds {
		for _, base := range []int{0, 1, 2, 3, 4} {
			for _, torpedo := range []int{0, 1, 3, 4, 5} {
				for _, loadout := range loadouts {
					got, old := EffectiveAntiShipFor(kind, loadout, base, torpedo), EffectiveAntiShip(kind, loadout, base)
					if loadout.Weapon() != WeaponTorpedo {
						if got != old {
							t.Errorf("%s 挂%s：不是鱼雷挂载，结果不应受鱼雷对舰值影响（%d → %d）", kind, loadout.Label(), old, got)
						}
						continue
					}
					want := base
					if torpedo > 0 {
						want = torpedo
					}
					if got != want {
						t.Errorf("%s 挂%s：对舰基础 %d、鱼雷对舰 %d 时应为 %d，实际 %d", kind, loadout.Label(), base, torpedo, want, got)
					}
				}
			}
		}
	}
}

// 新开对局里，天山算子带着这个值，其余机型都是 0。
func TestTorpedoAttackValueInNewMatch(t *testing.T) {
	for _, scenarioID := range []string{"_marianas", "_marianas_historical", "_symmetric"} {
		scenario, gameMap, catalog, err := LoadScenario("../../content", scenarioID)
		if err != nil {
			t.Fatalf("加载 %s 失败：%v", scenarioID, err)
		}
		state, err := NewState(scenario, gameMap, catalog, 1)
		if err != nil {
			t.Fatalf("建 %s 对局失败：%v", scenarioID, err)
		}
		tenzan := 0
		check := func(core AircraftState) {
			if core.DefinitionID == "b6n" {
				tenzan++
				if core.AntiShip != 3 || core.AntiShipTorpedo != 4 || core.AntiGround != 2 {
					t.Errorf("%s 开局的天山 %s 应为对舰 3 / 鱼雷对舰 4 / 对地 2，实际 %d / %d / %d", scenarioID, core.ID, core.AntiShip, core.AntiShipTorpedo, core.AntiGround)
				}
				return
			}
			if core.AntiShipTorpedo != 0 {
				t.Errorf("%s 开局的 %s（%s）不是天山，却带着鱼雷对舰值 %d", scenarioID, core.Model, core.ID, core.AntiShipTorpedo)
			}
		}
		for id, aircraft := range state.Aircraft {
			if aircraft == nil {
				t.Fatalf("%s：舰载机 %s 是空指针", scenarioID, id)
			}
			check(aircraft.AircraftState)
		}
		for id, aircraft := range state.GroundAir {
			if aircraft == nil {
				t.Fatalf("%s：机场飞机 %s 是空指针", scenarioID, id)
			}
			check(aircraft.AircraftState)
		}
		if tenzan == 0 {
			t.Errorf("%s 开局没有任何天山算子，这项检查没有真正覆盖到天山", scenarioID)
		}
	}
}

// 飞机在航母和机场之间来回时这个值要跟着走：
// 机场算子上舰（boardGroundAircraftOnCarrier）和机场任务临时投影成舰载机（projectGroundTaskIntoAircraft）都走 groundAirUnit；
// 舰载机降到机场走的是另一段手工抄字段的代码。
func TestTorpedoAttackValueFollowsAircraftBetweenCarrierAndAirfield(t *testing.T) {
	ground := &AirfieldAirUnit{AircraftState: AircraftState{ID: "b6n-ground", DefinitionID: "b6n", Faction: "B", Kind: "torpedo_bomber", Model: "B6N2 天山",
		AntiShip: 3, AntiShipTorpedo: 4, AntiGround: 2, TorpedoCapable: true, Loadout: LoadoutTorpedo}}
	state := State{Aircraft: map[string]*AirUnit{}, GroundAir: map[string]*AirfieldAirUnit{"b6n-ground": ground}}
	carrier := &Unit{ID: "cv-1", Faction: "B", Coord: "A1", Deck: &FlightDeck{}}
	boardGroundAircraftOnCarrier(&state, ground, carrier)
	onboard := state.Aircraft["b6n-ground"]
	if onboard == nil {
		t.Fatal("机场天山上舰后，舰载机表里没有它")
	}
	if onboard.AntiShipTorpedo != 4 || EffectiveAntiShipFor(onboard.Kind, onboard.Loadout, onboard.AntiShip, onboard.AntiShipTorpedo) != 4 {
		t.Fatalf("机场天山上舰后挂鱼雷应仍为 4：鱼雷对舰值 %d", onboard.AntiShipTorpedo)
	}
	if _, still := state.GroundAir["b6n-ground"]; still {
		t.Error("机场天山上舰后应从机场表里移除")
	}

	// 机场任务结算时是临时投影，不改变机场表里的原算子
	ground.Status = "ready"
	unit := groundAirUnit(State{}, ground)
	if unit.AntiShipTorpedo != 4 || EffectiveAntiShipFor(unit.Kind, unit.Loadout, unit.AntiShip, unit.AntiShipTorpedo) != 4 {
		t.Errorf("机场天山投影成舰载机算子后挂鱼雷应仍为 4：鱼雷对舰值 %d", unit.AntiShipTorpedo)
	}
	if ground.AntiShipTorpedo != 4 || ground.AntiShip != 3 {
		t.Errorf("投影不应改动机场表里的原算子：对舰 %d / 鱼雷对舰 %d", ground.AntiShip, ground.AntiShipTorpedo)
	}
}

// “鱼雷对舰值”随算子存进对局状态：存档往返不丢；该字段出现之前的老存档没有它，读出来是 0，天山按表列的 3 结算。
func TestTorpedoAttackValueSurvivesSaveAndLoad(t *testing.T) {
	plane := AirUnit{AircraftState: AircraftState{ID: "b6n-1", DefinitionID: "b6n", Faction: "B", Kind: "torpedo_bomber", AntiShip: 3, AntiShipTorpedo: 4, AntiGround: 2, Loadout: LoadoutTorpedo}}
	raw, err := json.Marshal(&plane)
	if err != nil {
		t.Fatal(err)
	}
	var back AirUnit
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if back.AntiShipTorpedo != 4 || EffectiveAntiShipFor(back.Kind, back.Loadout, back.AntiShip, back.AntiShipTorpedo) != 4 {
		t.Fatalf("存档往返后天山挂鱼雷应仍为 4：序列化 %s，读回 %+v", raw, back.AircraftState)
	}

	// 机场算子同样带着它
	field := &AirfieldAirUnit{AircraftState: AircraftState{ID: "b6n-2", DefinitionID: "b6n", Faction: "B", Kind: "torpedo_bomber", AntiShip: 3, AntiShipTorpedo: 4, AntiGround: 2, Loadout: LoadoutTorpedo}, AirfieldID: "af-1"}
	raw, err = json.Marshal(field)
	if err != nil {
		t.Fatal(err)
	}
	var fieldBack AirfieldAirUnit
	if err := json.Unmarshal(raw, &fieldBack); err != nil {
		t.Fatal(err)
	}
	if fieldBack.AntiShipTorpedo != 4 {
		t.Fatalf("机场算子存档往返后鱼雷对舰值应仍为 4：%s", raw)
	}

	// 没设置该字段的算子：存档里不出现这个键，读回是 0
	other := AirUnit{AircraftState: AircraftState{ID: "b5n-1", Faction: "B", Kind: "torpedo_bomber", AntiShip: 2, AntiGround: 2, Loadout: LoadoutTorpedo}}
	raw, err = json.Marshal(&other)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte(`"anti_ship_torpedo"`)) {
		t.Fatalf("没设置鱼雷对舰值的算子，存档里不应出现这个键：%s", raw)
	}
	var otherBack AirUnit
	if err := json.Unmarshal(raw, &otherBack); err != nil {
		t.Fatal(err)
	}
	if got := EffectiveAntiShipFor(otherBack.Kind, otherBack.Loadout, otherBack.AntiShip, otherBack.AntiShipTorpedo); got != 2 {
		t.Fatalf("九七舰攻挂鱼雷应仍为 2，实际 %d", got)
	}

	// 老存档：天山身上没有这个键
	legacy := []byte(`{"id":"b6n-old","faction":"B","kind":"torpedo_bomber","anti_ship":3,"anti_ground":2,"loadout":"torpedo","bomb_capable":true,"torpedo_capable":true}`)
	var old AirUnit
	if err := json.Unmarshal(legacy, &old); err != nil {
		t.Fatal(err)
	}
	if old.AntiShipTorpedo != 0 {
		t.Fatalf("老存档里没有这个字段，读出来应为 0，实际 %d", old.AntiShipTorpedo)
	}
	if got := EffectiveAntiShipFor(old.Kind, old.Loadout, old.AntiShip, old.AntiShipTorpedo); got != 3 {
		t.Fatalf("老存档的天山挂鱼雷应仍按表列值 3，实际 %d", got)
	}
}

// 玩家视图里的算子：天山挂鱼雷时 anti_ship 是 4，挂炸弹时是 3。
func TestTorpedoAttackValueInPlayerView(t *testing.T) {
	plane := AirUnit{AircraftState: AircraftState{ID: "b6n-view", DefinitionID: "b6n", Faction: "B", Kind: "torpedo_bomber", Model: "B6N2 天山", AntiShip: 3, AntiShipTorpedo: 4, AntiGround: 2, Loadout: LoadoutTorpedo}}
	if got := withLoadoutAttack(plane).AntiShip; got != 4 {
		t.Errorf("视图里天山挂鱼雷的对舰应为 4，实际 %d", got)
	}
	plane.Loadout = LoadoutBombTank
	if got := withLoadoutAttack(plane).AntiShip; got != 3 {
		t.Errorf("视图里天山挂炸弹（副油箱）的对舰应为 3，实际 %d", got)
	}
	plane.Loadout = LoadoutTorpedoTank
	ground := AirfieldAirUnit{AircraftState: plane.AircraftState}
	if got := withLoadoutAttackGround(ground).AntiShip; got != 4 {
		t.Errorf("视图里（机场上的）天山挂鱼雷（副油箱）的对舰应为 4，实际 %d", got)
	}
}

// 机型目录（飞机属性表读的挂载明细）：天山挂鱼雷的两行是 4，炸弹两行照旧；摘要仍是表列的 3。
func TestTorpedoAttackValueInCatalog(t *testing.T) {
	catalog, err := LoadAircraftCatalog("../../content")
	if err != nil {
		t.Fatal(err)
	}
	tenzan := 0
	for _, entry := range catalog {
		if entry.ID != "b6n" || entry.Faction != "B" {
			continue
		}
		tenzan++
		if entry.AntiShip != 3 || entry.AntiGround != 2 {
			t.Errorf("目录里天山的摘要应为表列的对舰 3 / 对地 2，实际 %d / %d", entry.AntiShip, entry.AntiGround)
		}
		want := map[string][2]int{"鱼雷": {4, 0}, "鱼雷（副油箱）": {4, 0}, "炸弹（副油箱）": {3, 2}, "重型炸弹": {4, 3}}
		seen := map[string]bool{}
		for _, loadout := range entry.Loadouts {
			exp, ok := want[loadout.Label]
			if !ok {
				continue
			}
			seen[loadout.Label] = true
			if got := [2]int{loadout.AntiShip, loadout.AntiGround}; got != exp {
				t.Errorf("目录里天山挂%s应为对舰 %d / 对地 %d，实际 %d / %d", loadout.Label, exp[0], exp[1], got[0], got[1])
			}
		}
		for label := range want {
			if !seen[label] {
				t.Errorf("目录里天山的挂载明细缺少%s（所属剧本 %v）", label, entry.ScenarioIDs)
			}
		}
	}
	if tenzan == 0 {
		t.Error("机型目录里没有天山，这项检查没有真正覆盖到天山")
	}
}

func aircraftDefinition(catalog UnitCatalog, id string) *AircraftDefinition {
	for i := range catalog.Air {
		if catalog.Air[i].ID == id {
			return &catalog.Air[i]
		}
	}
	return nil
}

// marianasStrikeFixture 建一局马里亚纳，返回状态、一架在机库里的天山、一艘打不沉的美军战列舰。
func marianasStrikeFixture(t *testing.T) (*State, *AirUnit, *Unit) {
	t.Helper()
	scenario, gameMap, catalog, err := LoadScenario("../../content", "_marianas")
	if err != nil {
		t.Fatal(err)
	}
	return strikeFixture(t, scenario, gameMap, catalog)
}

func strikeFixture(t *testing.T, scenario ScenarioDefinition, gameMap MapDefinition, catalog UnitCatalog) (*State, *AirUnit, *Unit) {
	t.Helper()
	state, err := NewState(scenario, gameMap, catalog, 7)
	if err != nil {
		t.Fatal(err)
	}
	var tenzan *AirUnit
	for _, id := range sortedAirUnitIDs(state) {
		if aircraft := state.Aircraft[id]; aircraft != nil && aircraft.DefinitionID == "b6n" {
			tenzan = aircraft
			break
		}
	}
	if tenzan == nil {
		t.Fatal("马里亚纳开局没有天山")
	}
	var target *Unit
	for _, id := range sortedUnitIDs(state.Units) {
		unit := state.Units[id]
		if unit != nil && unit.Faction != tenzan.Faction && unit.Type == "BB" {
			target = unit
			break
		}
	}
	if target == nil {
		t.Fatal("马里亚纳开局没有美军战列舰")
	}
	// 目标结实到打不沉：保证全部攻击值都投出去，判定次数才等于攻击值
	target.Strength = 200
	return &state, tenzan, target
}

// torpedoStrike 让 attacker 以当前挂载对 target 投一次弹，返回结算日志。
func torpedoStrike(t *testing.T, state *State, attacker *AirUnit, target *Unit) StrikeRollLog {
	t.Helper()
	report := &AirCombatReport{}
	for _, event := range resolveBombingOn(state, attacker, target, false, false, report) {
		if event.Type == "strike_roll_log" {
			if event.StrikeRoll == nil {
				t.Fatalf("挂%s的结算日志是空的", attacker.Loadout.Label())
			}
			if int(report.BombAttempts) != len(event.StrikeRoll.Attempts) {
				t.Errorf("挂%s：报告里的投弹次数 %d 与日志里的判定次数 %d 不一致", attacker.Loadout.Label(), report.BombAttempts, len(event.StrikeRoll.Attempts))
			}
			return *event.StrikeRoll
		}
	}
	t.Fatalf("挂%s没有产生结算日志", attacker.Loadout.Label())
	return StrikeRollLog{}
}

// 真正的投弹结算用的也是这个值：天山挂鱼雷做 4 次判定（带不带副油箱都一样），
// 挂炸弹仍是 3 次、重型炸弹 4 次；该字段出现之前的老存档天山（值为 0）挂鱼雷仍是 3 次。
func TestTorpedoAttackValueInStrikeResolution(t *testing.T) {
	cases := []struct {
		loadout Loadout
		legacy  bool
		want    int
	}{
		{LoadoutTorpedo, false, 4},
		{LoadoutTorpedoTank, false, 4},
		{LoadoutBombTank, false, 3},
		{LoadoutBomb, false, 4},
		{LoadoutTorpedo, true, 3},
	}
	for _, tc := range cases {
		// 每种情况用一局新的对局，避免上一种情况的命中损伤影响下一种
		state, tenzan, target := marianasStrikeFixture(t)
		tenzan.Loadout = tc.loadout
		tenzan.Returning = false
		tenzan.Confusion = false
		if tc.legacy {
			tenzan.AntiShipTorpedo = 0
		}
		log := torpedoStrike(t, state, tenzan, target)
		note := ""
		if tc.legacy {
			note = "（老存档）"
		}
		if log.BaseAttack != tc.want || log.AttackValue != tc.want || len(log.Attempts) != tc.want {
			t.Errorf("天山%s挂%s：攻击值应为 %d、做 %d 次判定，实际基础 %d / 结算 %d / 判定 %d 次",
				note, tc.loadout.Label(), tc.want, tc.want, log.BaseAttack, log.AttackValue, len(log.Attempts))
		}
	}
}

// 现有剧本的天山全在航母上；开局建岸基飞机那段代码同样要带上这个值。
// 在剧本副本里给一个日军机场加一架天山（不改仓库里的剧本），它从机场出击结算时用的是 4。
func TestTorpedoAttackValueOnShoreBasedTenzan(t *testing.T) {
	scenario, gameMap, catalog, err := LoadScenario("../../content", "_marianas")
	if err != nil {
		t.Fatal(err)
	}
	tenzan := aircraftDefinition(catalog, "b6n")
	var shore *AirfieldDefinition
	for i := range scenario.Airfields {
		if airfield := &scenario.Airfields[i]; airfield.Faction == tenzan.Faction && len(airfield.Aircraft) > 0 {
			shore = airfield
			break
		}
	}
	if shore == nil {
		t.Fatal("马里亚纳没有带飞机的日军机场")
	}
	const id = "af-test-b6n-1"
	modified := scenario
	modified.Airfields = append([]AirfieldDefinition{}, scenario.Airfields...)
	for i := range modified.Airfields {
		if modified.Airfields[i].ID == shore.ID {
			modified.Airfields[i].Aircraft = append(append([]string{}, shore.Aircraft...), id)
		}
	}
	state, _, target := strikeFixture(t, modified, gameMap, catalog)
	if _, exists := state.GroundAir[id]; !exists {
		t.Fatalf("机场 %s（%s）上没有建出天山", shore.ID, shore.Name)
	}
	ground := state.GroundAir[id]
	if ground.AntiShip != 3 || ground.AntiShipTorpedo != 4 || ground.AntiGround != 2 {
		t.Fatalf("岸基天山应为对舰 3 / 鱼雷对舰 4 / 对地 2，实际 %d / %d / %d", ground.AntiShip, ground.AntiShipTorpedo, ground.AntiGround)
	}
	// 机场任务结算时临时投影成舰载机算子
	ground.Loadout = LoadoutTorpedo
	unit := groundAirUnit(*state, ground)
	state.Aircraft[id] = &unit
	if log := torpedoStrike(t, state, &unit, target); log.BaseAttack != 4 || len(log.Attempts) != 4 {
		t.Errorf("岸基天山挂鱼雷出击：攻击值应为 4、做 4 次判定，实际 %d / %d 次", log.BaseAttack, len(log.Attempts))
	}
}

// 舰载天山降到己方机场、再回到航母，来回都带着这个值。
func TestTorpedoAttackValueSurvivesLandingAtAirfield(t *testing.T) {
	state, tenzan, _ := marianasStrikeFixture(t)
	var airfield *Airfield
	for _, id := range sortedAirfieldIDs(*state) {
		if field := state.Airfields[id]; field != nil && field.Faction == tenzan.Faction && RunwaysAvailable(field.Strength, field.Runways) > 0 {
			airfield = field
			break
		}
	}
	if airfield == nil {
		t.Fatal("马里亚纳没有完好的日军机场")
	}
	landAtAirfield(state, tenzan, airfield)
	landed := state.GroundAir[tenzan.ID]
	if landed == nil {
		t.Fatal("天山没有降落到机场")
	}
	if landed.AntiShipTorpedo != 4 || landed.AntiShip != 3 {
		t.Fatalf("天山降落到机场后应为对舰 3 / 鱼雷对舰 4，实际 %d / %d", landed.AntiShip, landed.AntiShipTorpedo)
	}
	carrier := state.Units[tenzan.CarrierID]
	if carrier == nil {
		t.Fatal("天山原来所在的航母不在对局里")
	}
	boardGroundAircraftOnCarrier(state, landed, carrier)
	if back := state.Aircraft[tenzan.ID]; back == nil || back.AntiShipTorpedo != 4 {
		t.Fatalf("天山从机场回到航母后鱼雷对舰值应仍为 4")
	}
}
