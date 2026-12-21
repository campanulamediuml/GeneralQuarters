package game

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

// resupplyState 搭一个"己方补给基地 + 停在基地里的运输队"的局面。
// 停留计数直接给 sessions，省掉逐回合推进。
func resupplyState(t *testing.T, sessions int) (State, *Airfield, *Unit) {
	t.Helper()
	state := sandboxState(t)
	base := state.Airfields["af-a-lighthouse"]
	state.SupplyBases = map[string][]string{"A": {base.Coord}}
	trs := &Unit{
		ID: "trs-base", FleetID: "TRS-BASE", FleetName: "补给队", Name: "运输船", Type: "TRS", Faction: "A",
		Coord: base.Coord, Strength: 2, MaxStrength: 2, Heading: "E",
		Card: ShipCard{Cargo: 3, SpeedClass: "normal", DamageControl: 3},
	}
	state.Units[trs.ID] = trs
	state.FleetStays = map[string]string{"TRS-BASE": base.Coord}
	state.FleetSessions = map[string]int{"TRS-BASE": sessions}
	state.ShoreSupplies = map[string]int{}
	state.RNGState = 52
	return state, base, trs
}

// 运输船停在剧本指定的己方补给基地：停满卸载间隔开始卸货，节奏和投送敌方机场完全一样
// （第 3、6、9…个停留回合各卸 1 点），货囤在基地上。
func TestTransportUnloadsIntoSupplyBaseOnShoreCadence(t *testing.T) {
	state, base, trs := resupplyState(t, 1)
	state.FleetSessions = map[string]int{}
	before := base.Strength

	// 停留不满间隔：不卸。
	resolveUnloading(&state)
	if shoreSupplies(state, "A", base.Coord) != 0 || trs.Card.Cargo != 3 {
		t.Fatalf("停留第 1 回合不应卸货：supplies=%d cargo=%d", shoreSupplies(state, "A", base.Coord), trs.Card.Cargo)
	}

	state, base, trs = resupplyState(t, defaultUnloadInterval)
	events := resolveUnloading(&state)
	if got := shoreSupplies(state, "A", base.Coord); got != 1 || trs.Card.Cargo != 2 {
		t.Fatalf("停满 %d 回合应卸 1 点：supplies=%d cargo=%d", defaultUnloadInterval, got, trs.Card.Cargo)
	}
	if !hasEvent(events, "supply_unloading") {
		t.Fatalf("应产生补给卸载战报：%+v", events)
	}
	if hasEvent(events, "fleet_exposed") {
		t.Fatalf("往己方补给基地卸货不应强制暴露：%+v", events)
	}
	if contact := state.Contacts["B"]["TRS-BASE"]; contact != nil && contact.Level >= intelMaxLevel {
		t.Fatalf("往己方补给基地卸货不应把舰队刷成 4 级情报：%+v", contact)
	}
	if base.Strength != before {
		t.Fatalf("往己方基地卸货不应损坏机场：%d -> %d", before, base.Strength)
	}

	// 卸空后和投送敌方机场一样强制撤离（每个卸货回合只卸 1 点，所以给 1 点货）。
	state, _, trs = resupplyState(t, defaultUnloadInterval)
	trs.Card.Cargo = 1
	events = resolveUnloading(&state)
	if trs.Card.Cargo != 0 {
		t.Fatalf("仅有的 1 点货应已卸完：cargo=%d", trs.Card.Cargo)
	}
	if !trs.Withdrawing || !hasEvent(events, "fleet_ordered_withdraw") {
		t.Fatalf("基地卸空后舰队应强制撤离：withdrawing=%v events=%+v", trs.Withdrawing, events)
	}
}

// 只有剧本指定的基地才收货：运输船停在普通己方机场格上不会把货白白卸掉。
func TestFriendlyAirfieldOutsideSupplyBasesIgnoresTransports(t *testing.T) {
	state, base, trs := resupplyState(t, defaultUnloadInterval)
	state.SupplyBases = nil
	events := resolveUnloading(&state)
	if trs.Card.Cargo != 3 || shoreSupplies(state, "A", base.Coord) != 0 || len(events) != 0 {
		t.Fatalf("普通己方机场不应收货：cargo=%d supplies=%d events=%+v", trs.Card.Cargo, shoreSupplies(state, "A", base.Coord), events)
	}
	// 基地表里写了坐标，但运输船停的那格不是基地：同样不收货。
	state.SupplyBases = map[string][]string{"A": {"0101"}}
	resolveUnloading(&state)
	if trs.Card.Cargo != 3 {
		t.Fatalf("停在非基地的己方机场格不应收货：cargo=%d", trs.Card.Cargo)
	}
}

// 基地物资和滩头物资在视图里分开：自己的基地存货、敌方基地存货各走各的字段。
func TestSupplyBaseVisibility(t *testing.T) {
	state, base, _ := resupplyState(t, defaultUnloadInterval)
	state.ShoreSupplies = map[string]int{"A|" + base.Coord: 7, "A|9999": 4}
	if own := VisibleShoreSupplies(state, "A"); len(own) != 1 || own["9999"] != 4 {
		t.Fatalf("滩头物资不应混进基地存货：%+v", own)
	}
	if bases := VisibleBaseSupplies(state, "A"); bases[base.Coord] != 7 {
		t.Fatalf("己方应看到自己的基地存货：%+v", bases)
	}
	if enemy := VisibleEnemyBaseSupplies(state, "B"); len(enemy) != 0 {
		t.Fatalf("未经侦察前不应透视敌方基地存货：%+v", enemy)
	}
	setAirfieldContact(&state, "B", base)
	if enemy := VisibleEnemyBaseSupplies(state, "B"); enemy[base.Coord] != 7 {
		t.Fatalf("侦察复查后对方应看到敌方基地上的存货 7：%+v", enemy)
	}
	if enemy := VisibleEnemyBaseSupplies(state, "A"); len(enemy) != 0 {
		t.Fatalf("没有敌方补给基地时不应有敌方基地物资：%+v", enemy)
	}
	if beach := VisibleEnemyShoreSupplies(state, "B"); len(beach) != 0 {
		t.Fatalf("基地存货不是卸在敌方机场上的滩头物资：%+v", beach)
	}
	contacts := VisibleAirfields(state, "B")
	for _, contact := range contacts {
		if contact.ID == base.ID && (contact.Supplies != 7 || contact.EnemySupplies != 0) {
			t.Fatalf("侦察后机场牌应带出基地存货 7：%+v", contact)
		}
	}
}

// 投送目标按基地现存物资结算：物资被打掉，目标就不再算完成。
func TestSupplyObjectiveCountsBaseStock(t *testing.T) {
	state, base, _ := resupplyState(t, defaultUnloadInterval)
	objective := Objective{ID: "hold", Kind: ObjectiveSupplies, Faction: "A", Coord: base.Coord, Value: 3, Points: 30}
	state.ShoreSupplies = map[string]int{"A|" + base.Coord: 3}
	if !objectiveCompleted(state, "A", objective) {
		t.Fatal("基地现存 3 点应完成投送目标")
	}
	state.Objectives = []Objective{objective}
	if scores := FinalVictoryPoints(state); scores["A"] != 30 || scores["B"] != 0 {
		t.Fatalf("完成投送目标应得 30 分：%+v", scores)
	}
	removeShoreSupplies(&state, "A", base.Coord, 1)
	if objectiveCompleted(state, "A", objective) {
		t.Fatal("基地物资被炮击打掉 1 点后不应再算完成")
	}
	if scores := FinalVictoryPoints(state); scores["A"] != 0 || scores["B"] != 30 {
		t.Fatalf("投送目标未完成应把 30 分判给阻止方：%+v", scores)
	}
}

// 落点池按五类目标的剩余点数加权；全部为空时固定落跑道。
func TestShoreTargetPoolWeightsAllRemainingTargets(t *testing.T) {
	airfield := &Airfield{Strength: 10, Coastal: 5, HeavyAA: 4, LightAA: 6}
	var rng uint64 = 20261211
	const draws = 70000
	counts := map[airStrikeTarget]int{}
	for i := 0; i < draws; i++ {
		counts[airStrikeTargetRoll(&rng, airfield, 20)]++
	}
	for target, want := range map[airStrikeTarget]float64{
		airStrikeRunway: 10.0 / 45, airStrikeCoastal: 5.0 / 45, airStrikeSupply: 20.0 / 45,
		airStrikeHeavyAA: 4.0 / 45, airStrikeLightAA: 6.0 / 45,
	} {
		if share := float64(counts[target]) / draws; share < want-0.02 || share > want+0.02 {
			t.Fatalf("落点 %v 的比例应约 %.3f，实际 %.3f（%+v）", target, want, share, counts)
		}
	}
	airfield.Strength, airfield.Coastal = -3, 0
	airfield.HeavyAA, airfield.LightAA = 0, 0
	for i := 0; i < 500; i++ {
		if got := airStrikeTargetRoll(&rng, airfield, 4); got != airStrikeSupply {
			t.Fatalf("其他目标都没有剩余点数时应全部落物资，实际 %v", got)
		}
	}
	for i := 0; i < 500; i++ {
		if got := airStrikeTargetRoll(&rng, airfield, 0); got != airStrikeRunway {
			t.Fatalf("所有目标都没有剩余点数时应固定落跑道，实际 %v", got)
		}
	}
}

// 炮击敌方补给基地：落点池里的物资只取对方存货，己方卸在这格上的滩头物资一发都不会打到。
func TestBombardmentOfEnemyBaseOnlyHitsEnemySupplies(t *testing.T) {
	state := sandboxState(t)
	base := state.Airfields["af-b-sentry"]
	state.SupplyBases = map[string][]string{"B": {base.Coord}}
	for _, unit := range state.Units {
		if FleetKey(unit) == "TG-A" {
			unit.Coord = base.Coord
			unit.Confusion = 0
		}
	}
	state.FleetStays = map[string]string{"TG-A": base.Coord}
	base.Coastal = 0
	base.Strength = 1
	base.HeavyAA, base.LightAA = 0, 0
	state.ShoreSupplies = map[string]int{"B|" + base.Coord: 40, "A|" + base.Coord: 6}
	state.RNGState = 52
	resolveShoreBombardment(&state)
	if got := shoreSupplies(state, "B", base.Coord); got >= 40 {
		t.Fatalf("炮击敌方基地应摧毁敌方基地物资：期望 <40，实际 %d", got)
	}
	if got := shoreSupplies(state, "A", base.Coord); got != 6 {
		t.Fatalf("炮击不应打掉己方卸在这格上的滩头物资：期望 6，实际 %d", got)
	}
	if base.Strength < airfieldMinStrength {
		t.Fatalf("机场生命值不应低于 %d：实际 %d", airfieldMinStrength, base.Strength)
	}
}

// 己方机场格上同时有自己的基地存货和敌方滩头物资：己方舰队清滩只打敌方的货。
func TestClearingBombardmentSparesOwnBaseSupplies(t *testing.T) {
	state, base, trs := resupplyState(t, 1)
	delete(state.Units, trs.ID)
	state.ShoreSupplies = map[string]int{"A|" + base.Coord: 7, "B|" + base.Coord: 5}
	for _, unit := range state.Units {
		if FleetKey(unit) == "TG-A" {
			unit.Coord = base.Coord
			unit.Confusion = 0
		}
	}
	state.FleetStays = map[string]string{"TG-A": base.Coord}
	strength, coastal := base.Strength, base.Coastal
	state.RNGState = 52
	events := resolveShoreBombardment(&state)
	if got := shoreSupplies(state, "B", base.Coord); got >= 5 {
		t.Fatalf("清滩应清掉敌方滩头物资：期望 <5，实际 %d", got)
	}
	if got := shoreSupplies(state, "A", base.Coord); got != 7 {
		t.Fatalf("清滩不应打掉自己基地的存货：期望 7，实际 %d", got)
	}
	if base.Strength != strength || base.Coastal != coastal {
		t.Fatalf("清滩不应损坏自家机场：生命 %d->%d 岸炮 %d->%d", strength, base.Strength, coastal, base.Coastal)
	}
	for _, event := range events {
		if event.Type == "shore_bombardment" && !strings.Contains(event.Text, "摧毁滩头物资") {
			t.Fatalf("清滩战报应写明摧毁的敌方物资：%s", event.Text)
		}
	}
}

func baseStrikeAttackers(airfield *Airfield, faction string, count int) map[string]*AirUnit {
	attackers := map[string]*AirUnit{}
	for i := 0; i < count; i++ {
		id := "base-atk-" + string(rune('a'+i))
		attackers[id] = &AirUnit{AircraftState: AircraftState{ID: id, Faction: faction, Kind: "dive_bomber", Model: "SB2C", Status: "attack",
			Strength: 2, AirCombat: 1, AntiShip: 4, AntiGround: 4, TaskID: "base-strike", TaskKind: "attack", Loadout: LoadoutBombTank,
			Coord: airfield.Coord, TargetCoord: airfield.Coord, RemainingRange: 8, MaxRange: 12}, CarrierID: "a2-cv-01"}
	}
	return attackers
}

// 空袭敌方补给基地：命中可落物资落点，只扣敌方的存货。
func TestGroundStrikeOnEnemyBaseHitsBaseSupplies(t *testing.T) {
	state := sandboxState(t)
	base := state.Airfields["af-b-sentry"]
	state.SupplyBases = map[string][]string{"B": {base.Coord}}
	base.Strength, base.Coastal = 10, 0
	base.HeavyAA, base.LightAA = 0, 0
	state.ShoreSupplies = map[string]int{"B|" + base.Coord: 200, "A|" + base.Coord: 6}
	state.Aircraft = baseStrikeAttackers(base, "A", 6)
	state.RNGState = 20241116
	resolveGroundStrike(&state, "base-strike", base.Coord)
	report := state.AirCombats[0]
	if report.SupplyLosses == 0 || report.SupplyStrike {
		t.Fatalf("空袭敌方基地应摧毁基地物资且不是清滩：%+v", report)
	}
	if got := shoreSupplies(state, "B", base.Coord); got != 200-report.SupplyLosses {
		t.Fatalf("敌方基地物资应正好减少被命中的点数：期望 %d，实际 %d", 200-report.SupplyLosses, got)
	}
	if got := shoreSupplies(state, "A", base.Coord); got != 6 {
		t.Fatalf("空袭不应打掉己方卸在这格上的滩头物资：期望 6，实际 %d", got)
	}
	if report.SupplyBefore != 200 || report.SupplyAfter != 200-report.SupplyLosses {
		t.Fatalf("报告应记录物资前后数量：%d → %d", report.SupplyBefore, report.SupplyAfter)
	}
	if !strings.Contains(report.Summary, "物资-") {
		t.Fatalf("战报应写明物资损失：%s", report.Summary)
	}
}

// 己方机场格上两种物资并存：清滩空袭只打敌方的货，自己的基地存货一点不少。
func TestClearingStrikeSparesOwnBaseSupplies(t *testing.T) {
	state, base, trs := resupplyState(t, 1)
	delete(state.Units, trs.ID)
	state.ShoreSupplies = map[string]int{"A|" + base.Coord: 7, "B|" + base.Coord: 3}
	plane := &AirUnit{AircraftState: AircraftState{ID: "clear-bomber", Faction: "A", Model: "SBD", Kind: "dive_bomber", Skill: PilotRegular,
		Status: "attack", Strength: 2, AntiGround: 30, TaskID: "clear-strike", TaskKind: "attack",
		Loadout: LoadoutBombTank, Coord: base.Coord, TargetCoord: base.Coord, MaxRange: 12, RemainingRange: 12}}
	state.Aircraft = map[string]*AirUnit{plane.ID: plane}
	state.RNGState = 17
	strength := base.Strength
	resolveGroundStrike(&state, plane.TaskID, base.Coord)
	report := state.AirCombats[0]
	if !report.SupplyStrike || report.SupplyLosses != 3 {
		t.Fatalf("清滩空袭应清掉全部 3 点敌方滩头物资：%+v", report)
	}
	if got := shoreSupplies(state, "A", base.Coord); got != 7 {
		t.Fatalf("清滩空袭不应打掉自己基地的存货：期望 7，实际 %d", got)
	}
	if base.Strength != strength {
		t.Fatalf("清滩空袭不应损坏自家机场：%d -> %d", strength, base.Strength)
	}
}

// 两个基地（机场格）相邻时舰队不能直接穿过去：必须先回到水域格，再进下一个基地。
func TestFleetsCannotStepBetweenAdjacentBases(t *testing.T) {
	state := sandboxState(t)
	base := state.Airfields["af-b-sentry"]
	// 在基地旁边的水格上再放一座机场，凑出"两个相邻的可达基地"。
	water := ""
	for _, neighbor := range Neighbors(base.Coord) {
		if terrainAt(state.Map, neighbor) == TerrainWater {
			water = neighbor
			break
		}
	}
	if water == "" {
		t.Skip("测试地图上基地旁边没有水域格")
	}
	state.Airfields["af-test-adjacent"] = &Airfield{ID: "af-test-adjacent", Faction: "B", Name: "相邻基地", Coord: water, Type: AirfieldMedium, Runways: 2, Strength: 10, MaxStrength: 10}
	if !fleetCanEnter(state, water, false) || !fleetCanEnter(state, base.Coord, false) {
		t.Fatal("前提：两座基地都应是不含航母的舰队可进入的格子")
	}
	unit := state.Units["a-bb-01"]
	for _, member := range state.Units {
		if FleetKey(member) == FleetKey(unit) {
			member.Coord = base.Coord
			member.Moved = false
			member.MoveCooldown = 0
			member.Destination = ""
		}
	}
	moves := LegalMoves(state, unit)
	if slices.Contains(moves, water) {
		t.Fatalf("不应允许从一座基地直接走进相邻基地：合法移动 %v", moves)
	}
	// 回到水域照常可以：至少有一个非基地邻格可走。
	back := ""
	for _, coord := range moves {
		if airfieldHexAt(state, coord) == nil {
			back = coord
			break
		}
	}
	if back == "" {
		t.Fatalf("基地旁边应有可回去的水域格：合法移动 %v", moves)
	}
	err := ValidateOrder(state, "A", Order{Type: "SET_MOVE", UnitID: unit.ID, Coord: water})
	if err == nil || !strings.Contains(err.Error(), "水域") {
		t.Fatalf("直接走进相邻基地应被拒绝并说明要先回水域，实际 %v", err)
	}
	if err := ValidateOrder(state, "A", Order{Type: "SET_MOVE", UnitID: unit.ID, Coord: back}); err != nil {
		t.Fatalf("从基地回到水域应被允许，实际 %v", err)
	}
	// 自动航行同样绕经水域：到相邻基地要两步。
	path, ok := shortestFleetPath(state, base.Coord, water, false)
	if !ok || len(path) != 2 {
		t.Fatalf("到相邻基地的航线应经水域共两步，实际 %v（可达 %v）", path, ok)
	}
	if err := ValidateOrder(state, "A", Order{Type: "SET_AUTO_NAV", UnitID: unit.ID, Coord: water}); err != nil {
		t.Fatalf("经水域前往相邻基地的自动航行应被允许，实际 %v", err)
	}
	// 已经回到水域之后，再进下一个基地是允许的。
	if !fleetCanStep(state, path[0], water, false) {
		t.Fatalf("从水域 %s 进入基地 %s 应被允许", path[0], water)
	}
}

// 剧本 JSON 里的 supply_bases 要一路接到对局状态：读进来、建对局、存档读回都不能丢。
func TestScenarioSupplyBasesWireIntoState(t *testing.T) {
	raw, err := os.ReadFile("../../content/scenarios/_symmetric/scenario.json")
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	document["supply_bases"] = map[string][]string{"A": {"3636"}}
	encoded, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	scenario, gameMap, catalog, err := LoadScenario("../../content", "_symmetric")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(encoded, &scenario); err != nil {
		t.Fatal(err)
	}
	state, err := NewState(scenario, gameMap, catalog, 7)
	if err != nil {
		t.Fatal(err)
	}
	base := supplyBaseAt(state, "A", "3636")
	if base == nil || base.Faction != "A" {
		t.Fatalf("剧本指定的补给基地应接到对局状态：%+v", state.SupplyBases)
	}
	// 存档往返：整份状态序列化再读回，基地表还在。
	saved, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	var restored State
	if err := json.Unmarshal(saved, &restored); err != nil {
		t.Fatal(err)
	}
	if supplyBaseAt(restored, "A", "3636") == nil || supplyBaseAt(restored, "B", "3636") != nil {
		t.Fatalf("存档读回后补给基地表应保持不变：%+v", restored.SupplyBases)
	}
}

// 走完整回合流程（不走直接的 resolveUnloading）：运输队停在补给基地，逐回合推进，
// 卸货节奏和投送敌方机场一致，中途不触发暴露。
func TestSupplyBaseUnloadRunsThroughTurnPipeline(t *testing.T) {
	state, base, trs := resupplyState(t, 1)
	state.FleetSessions = map[string]int{}
	base.Coastal = 0
	unloadTurns := []int{}
	for turn := 1; turn <= 10; turn++ {
		for _, event := range ResolveOrders(&state, nil) {
			if event.Type == "supply_unloading" {
				unloadTurns = append(unloadTurns, turn)
			}
			if event.Type == "fleet_exposed" && strings.Contains(event.Text, "补给队") {
				t.Fatalf("第 %d 回合补给队不应暴露：%s", turn, event.Text)
			}
		}
	}
	want := []int{4, 7, 10}
	if slices.Compare(unloadTurns, want) != 0 {
		t.Fatalf("补给基地卸货回合应为 %v，实际 %v", want, unloadTurns)
	}
	if trs.Card.Cargo != 0 || shoreSupplies(state, "A", base.Coord) != 3 || !trs.Withdrawing {
		t.Fatalf("卸货结果错误：cargo=%d supplies=%d withdrawing=%v", trs.Card.Cargo, shoreSupplies(state, "A", base.Coord), trs.Withdrawing)
	}
}

// emptyBaseScenario 以中途岛为底，把 2440 改成陆地并放一座没有跑道的日军机场：
// 它只是接收运输船投送的空机场，不起降、不修复。
func emptyBaseScenario(t *testing.T) (ScenarioDefinition, MapDefinition, UnitCatalog) {
	t.Helper()
	scenario, gameMap, catalog, err := LoadScenario("../../content", "_midway")
	if err != nil {
		t.Fatal(err)
	}
	gameMap.Cells = append(gameMap.Cells, MapCell{Coord: "2440", Terrain: "island", Name: "滩头"})
	encoded, err := json.Marshal(gameMap)
	if err != nil {
		t.Fatal(err)
	}
	// 地形表是读 JSON 时编译的：序列化再读一次，新加的陆地格才会进表。
	var remapped MapDefinition
	if err := json.Unmarshal(encoded, &remapped); err != nil {
		t.Fatal(err)
	}
	scenario.Airfields = append(scenario.Airfields, AirfieldDefinition{
		ID: "af-b-empty", Faction: "B", Name: "塔萨法隆加滩头", Coord: "2440", Type: AirfieldSmall, Coastal: 2,
	})
	scenario.SupplyBases = map[string][]string{"B": {"2440"}}
	scenario.Submarines = nil
	return scenario, remapped, catalog
}

// 0 跑道的普通机场可以建，不能配飞机；水上飞机基地的起降通道至少 1 条。
func TestEmptyAirfieldScenarioRules(t *testing.T) {
	scenario, gameMap, catalog := emptyBaseScenario(t)
	scenario.Airfields[len(scenario.Airfields)-1].Aircraft = []string{"midway-f2a-regular-1"}
	if _, err := NewState(scenario, gameMap, catalog, 3); err == nil || !strings.Contains(err.Error(), "没有跑道") {
		t.Fatalf("没有跑道的机场不应允许部署飞机，实际 %v", err)
	}
	scenario.Airfields[len(scenario.Airfields)-1].Aircraft = nil
	scenario.Airfields[len(scenario.Airfields)-1].Runways = 1
	scenario.Airfields = append(scenario.Airfields, AirfieldDefinition{
		ID: "af-b-empty-seaplane", Faction: "B", Name: "空水机基地", Coord: "2441", Type: AirfieldSeaplane, Runways: 0,
	})
	if _, err := NewState(scenario, gameMap, catalog, 3); err == nil || !strings.Contains(err.Error(), "跑道数量") {
		t.Fatalf("水上飞机基地没有起降通道不应通过校验，实际 %v", err)
	}
	scenario.Airfields = scenario.Airfields[:len(scenario.Airfields)-1]
	scenario.Airfields[len(scenario.Airfields)-1].Runways = 0
	state, err := NewState(scenario, gameMap, catalog, 3)
	if err != nil {
		t.Fatalf("0 跑道机场应能建局：%v", err)
	}
	empty := state.Airfields["af-b-empty"]
	if empty.MaxStrength != 0 || empty.Strength != 0 || empty.Picture != "" || airfieldOperatingLanes(empty) != 0 {
		t.Fatalf("空机场应为 0 生命值、无规模图标、无可用跑道：%+v", empty)
	}
	if !fleetCanEnter(state, "2440", false) || fleetCanEnter(state, "2440", true) {
		t.Fatal("空机场格应允许不含航母的舰队进入，含航母的舰队不能进")
	}
	for _, contact := range VisibleAirfields(state, "A") {
		if contact.ID == empty.ID && (contact.Supplies != 0 || contact.MaxRunways != 0) {
			t.Fatalf("机场情报应如实给出 0 条跑道：%+v", contact)
		}
	}
}

// 空机场就是补给基地：运输船停满间隔照常卸货。
func TestEmptyAirfieldWorksAsSupplyBase(t *testing.T) {
	scenario, gameMap, catalog := emptyBaseScenario(t)
	state, err := NewState(scenario, gameMap, catalog, 3)
	if err != nil {
		t.Fatal(err)
	}
	empty := state.Airfields["af-b-empty"]
	trs := &Unit{
		ID: "trs-empty", FleetID: "TRS-EMPTY", FleetName: "滩头补给队", Name: "运输船", Type: "TRS", Faction: "B",
		Coord: empty.Coord, Strength: 2, MaxStrength: 2, Heading: "E",
		Card: ShipCard{Cargo: 2, SpeedClass: "normal", DamageControl: 3},
	}
	state.Units[trs.ID] = trs
	state.FleetSessions = map[string]int{"TRS-EMPTY": unloadIntervalFor(state)}
	state.ShoreSupplies = map[string]int{}
	resolveUnloading(&state)
	if shoreSupplies(state, "B", empty.Coord) != 1 || trs.Card.Cargo != 1 {
		t.Fatalf("空机场应接收运输船投送：supplies=%d cargo=%d", shoreSupplies(state, "B", empty.Coord), trs.Card.Cargo)
	}
	setAirfieldContact(&state, "A", empty)
	if got := VisibleEnemyBaseSupplies(state, "A")[empty.Coord]; got != 1 {
		t.Fatalf("侦察复查后对方应看到空机场上的基地物资：实际 %d", got)
	}
}

// 空机场没有跑道可炸：炮击和空袭只会打掉物资和岸炮，生命值停在 0，也不会自己修复。
func TestEmptyAirfieldTakesNoRunwayDamage(t *testing.T) {
	scenario, gameMap, catalog := emptyBaseScenario(t)
	state, err := NewState(scenario, gameMap, catalog, 3)
	if err != nil {
		t.Fatal(err)
	}
	empty := state.Airfields["af-b-empty"]
	empty.Coastal = 0
	// 中途岛剧本里田中登陆舰队固定出生在 2440：同格有敌方舰队就不能岸轰，先把它们挪走。
	for id, unit := range state.Units {
		if unit.Coord == empty.Coord {
			delete(state.Units, id)
		}
	}
	raider := &Unit{
		ID: "a-bb-empty", FleetID: "BB-EMPTY", FleetName: "岸轰队", Name: "战列舰", Type: "BB", Faction: "A",
		Coord: empty.Coord, Strength: 10, MaxStrength: 10, Heading: "E",
		Card: ShipCard{Gunnery: 9, SpeedClass: "slow", DamageControl: 3},
	}
	state.Units[raider.ID] = raider
	state.FleetStays = map[string]string{"BB-EMPTY": empty.Coord}
	state.ShoreSupplies = map[string]int{"B|" + empty.Coord: 30}
	state.RNGState = 52
	resolveShoreBombardment(&state)
	if got := shoreSupplies(state, "B", empty.Coord); got >= 30 {
		t.Fatalf("炮击空机场应摧毁基地物资：期望 <30，实际 %d", got)
	}
	if empty.Strength != 0 {
		t.Fatalf("空机场没有跑道，生命值应停在 0：实际 %d", empty.Strength)
	}
	delete(state.Units, raider.ID)
	// 物资和岸炮都清空后，空袭命中固定落跑道，但空机场仍然不掉血。
	state.ShoreSupplies = map[string]int{}
	state.Aircraft = baseStrikeAttackers(empty, "A", 6)
	state.RNGState = 20241116
	resolveGroundStrike(&state, "base-strike", empty.Coord)
	if empty.Strength != 0 {
		t.Fatalf("空袭不应让空机场掉成负生命值：实际 %d", empty.Strength)
	}
	for turn := 0; turn < 20; turn++ {
		AdvanceAirfields(&state)
	}
	if empty.Strength != 0 {
		t.Fatalf("空机场不应自行修复：实际 %d", empty.Strength)
	}
}

// 带上物资的驱逐舰和运输船一样：能往补给基地卸货、被命中掉一半货、货卸空后随舰队撤离；
// 没带货的驱逐舰不受影响。
func TestDestroyerWithCargoUnloadsLikeTransport(t *testing.T) {
	state, base, trs := resupplyState(t, defaultUnloadInterval)
	delete(state.Units, trs.ID)
	loader := &Unit{
		ID: "dd-cargo", FleetID: "DD-EXPRESS", FleetName: "东京快车", Name: "晖", Type: "DD", Faction: "A",
		Coord: base.Coord, Strength: 1, MaxStrength: 1, Heading: "E",
		Card: ShipCard{Cargo: 2, SpeedClass: "fast", DamageControl: 2},
	}
	escort := &Unit{
		ID: "dd-escort", FleetID: "DD-EXPRESS", FleetName: "东京快车", Name: "电", Type: "DD", Faction: "A",
		Coord: base.Coord, Strength: 1, MaxStrength: 1, Heading: "E",
		Card: ShipCard{SpeedClass: "fast", DamageControl: 2},
	}
	state.Units[loader.ID] = loader
	state.Units[escort.ID] = escort
	// 停留计数按舰队记：换成这支驱逐舰分队，并算作已经停满卸载间隔。
	state.FleetStays = map[string]string{"DD-EXPRESS": base.Coord}
	state.FleetSessions = map[string]int{"DD-EXPRESS": defaultUnloadInterval}

	events := resolveUnloading(&state)
	if shoreSupplies(state, "A", base.Coord) != 1 || loader.Card.Cargo != 1 {
		t.Fatalf("带货的驱逐舰应在补给基地卸下 1 点：supplies=%d cargo=%d", shoreSupplies(state, "A", base.Coord), loader.Card.Cargo)
	}
	if !hasEvent(events, "supply_unloading") {
		t.Fatalf("应产生补给卸载战报：%+v", events)
	}
	if factionCargoLeft(state, "A") != 1 {
		t.Fatalf("剩余货物统计应包含带物资的驱逐舰：实际 %d", factionCargoLeft(state, "A"))
	}

	// 被炮弹命中：固定损失当前货物的一半，剩余按 int 截断（4 → 2）；没带货的驱逐舰不产生掉货战报。
	if len(applyTransportCargoLoss(escort)) != 0 {
		t.Fatal("没带货的驱逐舰不应产生掉货战报")
	}
	loader.Card.Cargo = 4
	lossEvents := applyHits(&state, []Hit{{AttackerID: "shore", AttackerType: "CA", TargetID: loader.ID, Cause: HitShell}})
	if loader.Card.Cargo != 2 || !hasEvent(lossEvents, "cargo_loss") {
		t.Fatalf("带货的驱逐舰被命中应损失一半货物：cargo=%d events=%+v", loader.Card.Cargo, lossEvents)
	}

	// 再挨两发：2 → 1 → 0。只剩 1 点货时被命中即全部损失，不会卡在 1 点打不掉。
	applyTransportCargoLoss(loader)
	applyTransportCargoLoss(loader)
	if loader.Card.Cargo != 0 {
		t.Fatalf("1 点货被命中应全部损失：cargo=%d", loader.Card.Cargo)
	}
	// 舰队里已经没有货，不会因为停在基地上再触发卸载。
	if got := len(resolveUnloading(&state)); got != 0 {
		t.Fatalf("没有货的舰队不应再卸载：%+v", events[:got])
	}

	// 最后一趟：卸空后全舰队强制撤离，包括没带货的护航驱逐舰（重置上方炮击测试可能造成的沉没/火灾）。
	loader.Strength = 1
	loader.Damage = nil
	loader.Card.Cargo = 1
	state.Units[loader.ID] = loader
	state.FleetSessions = map[string]int{"DD-EXPRESS": defaultUnloadInterval}
	resolveUnloading(&state)
	if loader.Card.Cargo != 0 || !loader.Withdrawing || !escort.Withdrawing {
		t.Fatalf("货卸空后全舰队应强制撤离：cargo=%d withdrawing=%v/%v", loader.Card.Cargo, loader.Withdrawing, escort.Withdrawing)
	}
}

// 初始防空值按 0.25 点步长标定；战损后继续保留两位小数，并按小数概率参与结算。
func TestAntiAirValuesUseQuarterPointSteps(t *testing.T) {
	scenario, gameMap, catalog, err := LoadScenario("../../content", "_symmetric")
	if err != nil {
		t.Fatal(err)
	}
	state, err := NewState(scenario, gameMap, catalog, 11)
	if err != nil {
		t.Fatal(err)
	}
	for _, unit := range state.Units {
		if unit.Card.HeavyAA < 0 || unit.Card.LightAA < 0 ||
			unit.Card.HeavyAA*4 != float64(int(unit.Card.HeavyAA*4)) || unit.Card.LightAA*4 != float64(int(unit.Card.LightAA*4)) {
			t.Fatalf("%s 的防空值应非负且以 0.25 为步长：%v / %v", unit.Name, unit.Card.HeavyAA, unit.Card.LightAA)
		}
	}
	for steps, want := range map[float64]float64{16: 14.4, 14.4: 12.96, 5: 4.5, 2: 1.8, 1: 0.9, 0: 0} {
		if got := reduceAA(steps); got != want {
			t.Fatalf("%v 点防空被打掉 10%% 后应保留小数为 %v，实际 %v", steps, want, got)
		}
	}
	ship := &Unit{ID: "aa-probe", FleetID: "aa-probe", Name: "探针", Type: "DD", Faction: "A", Strength: 5, MaxStrength: 5,
		Coord: "0101", Card: ShipCard{HeavyAA: 1, LightAA: 16, DamageControl: 99}}
	probe := State{RNGState: 3, Units: map[string]*Unit{ship.ID: ship}}
	applyGunOrBombHit(&probe, Hit{TargetID: ship.ID, Cause: HitShell})
	if ship.Card.HeavyAA != 0.9 || ship.Card.LightAA != 14.4 {
		t.Fatalf("命中后防空应保留小数：重 %v 轻 %v", ship.Card.HeavyAA, ship.Card.LightAA)
	}
	// 验证 0.5 点小数防空在多次结算中按约 50% 概率追加 1 次判定（而非旧的 0.5%）。
	extra := 0
	for seed := uint64(1); seed <= 400; seed++ {
		s := State{RNGState: seed * 9973}
		if rollFractionalCount(&s, 2.5) == 3 {
			extra++
		}
	}
	if extra < 160 || extra > 240 {
		t.Fatalf("2.5 点防空应约 50%% 概率判定 3 次，400 次中实际 %d 次", extra)
	}
}

// 按单位计分的补给目标：每 1 单位物资实时换取 PerUnitVP 分，被摧毁时同步回落，终局不发阻止分也不限战略胜利。
func TestSupplyPerUnitVP(t *testing.T) {
	state := State{
		Turn:     360,
		MaxTurns: 360,
		Units: map[string]*Unit{
			"a-1": {ID: "a-1", Faction: "A", Coord: "0101"},
			"b-1": {ID: "b-1", Faction: "B", Coord: "0102"},
		},
		ShoreSupplies: map[string]int{
			"A|3725": 12,
			"B|3624": 5,
		},
		Objectives: []Objective{
			{ID: "us-henderson", Text: "美军增援亨德森机场", Kind: ObjectiveSupplies, Coord: "3725", Faction: "A", PerUnitVP: 1},
			{ID: "jp-tassafaronga", Text: "日军增援塔萨法隆加", Kind: ObjectiveSupplies, Coord: "3624", Faction: "B", PerUnitVP: 1},
			{ID: "score", Kind: ObjectiveScore},
		},
	}

	vp := VictoryPoints(state)
	if vp["A"] != 12 || vp["B"] != 5 {
		t.Fatalf("实时按单位计分错误：%+v", vp)
	}
	finalVP := FinalVictoryPoints(state)
	if finalVP["A"] != 12 || finalVP["B"] != 5 {
		t.Fatalf("终局不应另发阻止分：%+v", finalVP)
	}
	outcome := EvaluateOutcome(state)
	if outcome == nil || outcome.Winner != "A" || outcome.Level != VictoryLevelStrategic {
		t.Fatalf("12:5 应判 A 方战略胜利：%+v", outcome)
	}

	// 物资被敌方炸掉后，VP 同步回落。
	state.ShoreSupplies["A|3725"] = 8
	vp = VictoryPoints(state)
	if vp["A"] != 8 {
		t.Fatalf("物资被炸掉后 VP 应实时回落为 8，实际 %v", vp["A"])
	}
}
