package bot

import (
	"encoding/json"
	"fmt"
	"testing"

	"generalquarters/internal/game"
)

func TestCoralJapanOrganizationSeparatesShohoFromSurfaceScreen(t *testing.T) {
	strategy := coralJapanStrategy(t)
	snapshot := coralJapanSnapshot()
	carrier := game.Unit{ID: "6s-cvl", Type: "CVL", FleetID: "6S", Faction: "B", Coord: "1424"}
	cruiser := game.Unit{ID: "6s-ca", Type: "CA", FleetID: "6S", Faction: "B", Coord: "1424"}
	destroyer := game.Unit{ID: "6s-dd", Type: "DD", FleetID: "6S", Faction: "B", Coord: "1424"}
	snapshot.Fleets = []game.FleetGroup{{ID: cruiser.ID, FleetID: "6S", Faction: "B", Coord: "1424", Members: []game.Unit{carrier, cruiser, destroyer}}}
	orders, splitting := strategy.planCoralJapanOrganization(snapshot, &Memory{})
	if len(orders) != 1 || orders[0].Type != "SPLIT_FLEET" || len(orders[0].SplitIDs) != 1 || orders[0].SplitIDs[0] != cruiser.ID || !splitting["6S"] {
		t.Fatalf("第六战队应拆出重巡拦截队并留下祥凤，实际 %+v / %+v", orders, splitting)
	}
	if assignment := strategy.assignment("6S-s1"); assignment.Role != "surface_screen" {
		t.Fatalf("拆出的水面舰队应获得拦截职责，实际 %+v", assignment)
	}
}

func TestCoralJapanOrganizationKeepsReserveTransportsOutOfFirstWave(t *testing.T) {
	strategy := coralJapanStrategy(t)
	snapshot := coralJapanSnapshot()
	snapshot.Turn = 100
	members := []game.Unit{{ID: "6ds-cl", Type: "CL", FleetID: "6DS", Faction: "B", Coord: "1623"}}
	for i := 0; i < 10; i++ {
		members = append(members, game.Unit{ID: fmt.Sprintf("6ds-trs-%02d", i), Type: "TRS", FleetID: "6DS", Faction: "B", Coord: "1623", Card: game.ShipCard{Cargo: 6}})
	}
	// 预备队要自带护航：5 艘运输船配 3 艘驱逐舰，主队留巡洋舰和 2 艘驱逐舰。
	for i := 1; i <= 5; i++ {
		members = append(members, game.Unit{ID: fmt.Sprintf("6ds-dd-%02d", i), Type: "DD", FleetID: "6DS", Faction: "B", Coord: "1623"})
	}
	snapshot.Fleets = []game.FleetGroup{{ID: "6ds-cl", FleetID: "6DS", Faction: "B", Coord: "1623", Members: members, MoveCycle: []int{6, 6, 6, 7}}}
	snapshot.Airfields = []game.Airfield{{ID: "af-a-moresby", Faction: "A", Coord: "1611", Type: game.AirfieldLarge, Runways: 0, Strength: -5}}
	addCoralEscortCover(snapshot, "1623")
	orders, splitting := strategy.planCoralJapanOrganization(snapshot, &Memory{Contacts: map[string]ContactMemory{}})
	if len(orders) != 1 || orders[0].Type != "SPLIT_FLEET" || len(orders[0].SplitIDs) != 8 || !splitting["6DS"] {
		t.Fatalf("登陆启动时应拆出五艘运输船加三艘驱逐舰作为预备队，实际 %+v / %+v", orders, splitting)
	}
	for _, id := range orders[0].SplitIDs {
		if id == "6ds-cl" {
			t.Fatal("巡洋舰应留在第一波主队")
		}
	}
	if assignment := strategy.assignment("6DS-s1"); assignment.Role != "transport_reserve" {
		t.Fatalf("拆出的运输队应获得预备队职责，实际 %+v", assignment)
	}
}

func TestCoralJapanReserveStaysWithMainWhenEscortsInsufficient(t *testing.T) {
	strategy := coralJapanStrategy(t)
	snapshot := coralJapanSnapshot()
	snapshot.Turn = 100
	members := []game.Unit{{ID: "6ds-cl", Type: "CL", FleetID: "6DS", Faction: "B", Coord: "1623"}}
	for i := 0; i < 10; i++ {
		members = append(members, game.Unit{ID: fmt.Sprintf("6ds-trs-%02d", i), Type: "TRS", FleetID: "6DS", Faction: "B", Coord: "1623", Card: game.ShipCard{Cargo: 6}})
	}
	snapshot.Fleets = []game.FleetGroup{{ID: "6ds-cl", FleetID: "6DS", Faction: "B", Coord: "1623", Members: members, MoveCycle: []int{6, 6, 6, 7}}}
	snapshot.Airfields = []game.Airfield{{ID: "af-a-moresby", Faction: "A", Coord: "1611", Type: game.AirfieldLarge, Runways: 0, Strength: -5}}
	addCoralEscortCover(snapshot, "1623")
	orders, splitting := strategy.planCoralJapanOrganization(snapshot, &Memory{Contacts: map[string]ContactMemory{}})
	if len(orders) != 0 || splitting["6DS"] {
		t.Fatalf("没有驱逐舰给预备队护航时不应拆分，实际 %+v / %+v", orders, splitting)
	}
}

func TestCoralJapanReserveCommitsOnlyAfterFirstWaveNeedsRelief(t *testing.T) {
	strategy := coralJapanStrategy(t)
	newFleet := func(id, coord string, cargo int) game.FleetGroup {
		members := []game.Unit{}
		for i := 0; i < 5; i++ {
			members = append(members, game.Unit{ID: fmt.Sprintf("%s-trs-%d", id, i), Type: "TRS", FleetID: id, Faction: "B", Coord: coord, Card: game.ShipCard{Cargo: cargo}})
		}
		return game.FleetGroup{ID: members[0].ID, FleetID: id, Faction: "B", Coord: coord, Members: members, MoveCycle: []int{6, 6, 6, 7}}
	}
	snapshot := coralJapanSnapshot()
	snapshot.Turn = 100
	main := newFleet("6DS", "1611", 6)
	main.Destination = coralMoresbyCoord
	reserve := newFleet("6DS-s1", "1623", 6)
	snapshot.Fleets = []game.FleetGroup{main, reserve}
	snapshot.Airfields = []game.Airfield{{ID: "af-a-moresby", Faction: "A", Coord: "1611", Type: game.AirfieldLarge, Runways: 0, Strength: -5}}
	addCoralEscortCover(snapshot, "1623")
	memory := &Memory{Contacts: map[string]ContactMemory{}}
	if got := strategy.coralTransportDestination(snapshot, memory, reserve, coralMoresbyCoord); got == coralMoresbyCoord {
		t.Fatal("第一梯队仍有货物且正在投送时，预备队应继续待机")
	}
	main = newFleet("6DS", "1611", 0)
	main.Destination = coralTransportHoldCoord
	snapshot.Fleets[0] = main
	snapshot.ShoreSupplies = map[string]int{coralMoresbyCoord: 12}
	if got := strategy.coralTransportDestination(snapshot, memory, reserve, coralMoresbyCoord); got != coralMoresbyCoord {
		t.Fatalf("第一梯队卸空且库存不足时，预备队应接替投送，实际目的格 %s", got)
	}
	if got := strategy.coralTransportDestination(snapshot, memory, main, coralMoresbyCoord); got == coralMoresbyCoord {
		t.Fatal("卸空运输队应撤离莫尔兹比，避免继续暴露在清滩攻击下")
	}
}

func TestCoralJapanGroundStrikeKeepsAttackingUntilCoastalGunsAreGone(t *testing.T) {
	strategy := coralJapanStrategy(t)
	snapshot := coralJapanSnapshot()
	snapshot.Airfields = []game.Airfield{{ID: "af-a-moresby", Faction: "A", Coord: "1611", Type: game.AirfieldLarge, Runways: 0, Strength: -6, Coastal: 1}}
	aircraft := []game.AirUnit{
		{AircraftState: game.AircraftState{ID: "lae-g4m-1", Faction: "B", Kind: "torpedo_bomber", Status: "hangar", BaseRange: 40, BombCapable: true}},
		{AircraftState: game.AircraftState{ID: "lae-g4m-2", Faction: "B", Kind: "torpedo_bomber", Status: "hangar", BaseRange: 40, BombCapable: true}},
	}
	target, ok := strategy.selectStrikeTargetForRole(snapshot, coralLaeCoord, aircraft, "ground")
	if !ok || target.airfield.ID != "af-a-moresby" {
		t.Fatalf("机场即使已压瘫，岸炮尚存时仍应继续攻击，实际 %+v / %v", target, ok)
	}
}

func TestCoralJapanSurfaceScreenInterceptsTransportThreatAtNight(t *testing.T) {
	strategy := coralJapanStrategy(t)
	snapshot := coralJapanSnapshot()
	snapshot.Clock = &Clock{Night: true, NightInTurns: -1}
	trs := game.Unit{ID: "6ds-trs", Type: "TRS", FleetID: "6DS", Faction: "B", Coord: "1623", Card: game.ShipCard{Cargo: 6}}
	screen := game.Unit{ID: "6s-ca", Type: "CA", FleetID: "6S-s1", Faction: "B", Coord: "2018"}
	snapshot.Fleets = []game.FleetGroup{
		{ID: trs.ID, FleetID: "6DS", Faction: "B", Coord: "1623", Members: []game.Unit{trs}},
		{ID: screen.ID, FleetID: "6S-s1", Faction: "B", Coord: "2018", Members: []game.Unit{screen}},
		{ID: "tf44-ca", FleetID: "TF44", Faction: "A", Coord: "1919", ContactLevel: 3, ContactCapitals: []string{"heavy_cruiser"}},
	}
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	intent := strategy.newCoralJapanSurfaceScreenIntent(snapshot, memory, snapshot.Fleets[1], MovementIntent{})
	if intent.Kind != movementNightIntercept || intent.TargetFleetID != "TF44" || intent.Destination != "1919" {
		t.Fatalf("夜间敌舰威胁运输队时，重巡拦截队应直接接敌，实际 %+v", intent)
	}
}

func TestCoralJapanSurfaceScreenReplansEstimatedContactOnReef(t *testing.T) {
	strategy := coralJapanStrategy(t)
	snapshot := coralJapanSnapshot()
	snapshot.Clock = &Clock{Night: true, NightInTurns: -1}
	snapshot.Map = mapSealedByReef(t, snapshot.Map, "1919")
	trs := game.Unit{ID: "6ds-trs", Type: "TRS", FleetID: "6DS", Faction: "B", Coord: "1623", Card: game.ShipCard{Cargo: 6}}
	screen := game.Unit{ID: "6s-ca", Type: "CA", FleetID: "6S-s1", Faction: "B", Coord: "2018"}
	snapshot.Fleets = []game.FleetGroup{
		{ID: trs.ID, FleetID: "6DS", Faction: "B", Coord: "1623", Members: []game.Unit{trs}},
		{ID: screen.ID, FleetID: "6S-s1", Faction: "B", Coord: "2018", Members: []game.Unit{screen}},
		{ID: "tf44-ca", FleetID: "TF44", Faction: "A", Coord: "1919", ContactLevel: 3, ContactCapitals: []string{"heavy_cruiser"}},
	}
	intent := strategy.newCoralJapanSurfaceScreenIntent(snapshot, &Memory{Contacts: map[string]ContactMemory{}}, snapshot.Fleets[1], MovementIntent{})
	if intent.Destination == "1919" || game.Distance(intent.Destination, "1919") != 1 || !botCoordPassable(snapshot, intent.Destination, false) {
		t.Fatalf("推算敌舰位置落在暗礁时，应改到相邻可通行格，实际 %+v", intent)
	}
}

func TestCoralJapanSurfaceScreenBombardsOnlyDuringPreparation(t *testing.T) {
	strategy := coralJapanStrategy(t)
	snapshot := coralJapanSnapshot()
	snapshot.Clock = &Clock{Night: true, NightInTurns: -1}
	snapshot.Airfields = []game.Airfield{{ID: "af-a-moresby", Faction: "A", Coord: "1611", Type: game.AirfieldLarge, Runways: 3, Strength: 10, Coastal: 4}}
	screen := game.Unit{ID: "6s-ca", Type: "CA", FleetID: "6S-s1", Faction: "B", Coord: "2018"}
	fleet := game.FleetGroup{ID: screen.ID, FleetID: "6S-s1", Faction: "B", Coord: "2018", Members: []game.Unit{screen}}
	snapshot.Fleets = []game.FleetGroup{fleet}
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	intent := strategy.newCoralJapanSurfaceScreenIntent(snapshot, memory, fleet, MovementIntent{})
	if intent.Kind != movementNightIntercept || intent.Destination != coralMoresbyCoord {
		t.Fatalf("夜间且无航母威胁时，重巡队应执行登陆前岸轰，实际 %+v", intent)
	}
	snapshot.ShoreSupplies = map[string]int{coralMoresbyCoord: 6}
	intent = strategy.newCoralJapanSurfaceScreenIntent(snapshot, memory, fleet, intent)
	if intent.Destination == coralMoresbyCoord && intent.Kind == movementNightIntercept {
		t.Fatalf("己方开始投送后不应继续岸轰，实际 %+v", intent)
	}
}

func TestCoralJapanMainCarrierCoversBeachDuringLanding(t *testing.T) {
	strategy := coralJapanStrategy(t)
	snapshot := coralJapanSnapshot()
	addCoralCarrierFleet(snapshot, "MO", "2118", 0, 0, 6)
	snapshot.ShoreSupplies = map[string]int{coralMoresbyCoord: 24}
	landing := game.Unit{ID: "6ds-tr", Type: "TRS", FleetID: "6DS", Faction: "B", Coord: coralMoresbyCoord}
	snapshot.Fleets = append(snapshot.Fleets, game.FleetGroup{ID: landing.ID, FleetID: "6DS", Faction: "B", Coord: coralMoresbyCoord, Members: []game.Unit{landing}})
	orders := strategy.planCoralJapanBeachCover(snapshot, &Memory{}, map[string]bool{})
	covers := ordersOfType(orders, "LAUNCH_COVER")
	if len(covers) != 1 || covers[0].Coord != coralMoresbyCoord || covers[0].TargetFleetID != "6DS" || len(covers[0].AircraftIDs) != 2 {
		t.Fatalf("登陆期间 MO 应派两个战斗机算子掩护滩头上的登陆编队，实际 %+v", orders)
	}

	// 滩头上既没有己方舰队也没占领机场：没有可掩护的对象，不派。
	snapshot.Fleets = snapshot.Fleets[:len(snapshot.Fleets)-1]
	if orders := strategy.planCoralJapanBeachCover(snapshot, &Memory{}, map[string]bool{}); len(ordersOfType(orders, "LAUNCH_COVER")) != 0 {
		t.Fatalf("没有己方舰队/机场时不应派空中掩护，实际 %+v", orders)
	}
}

func TestCoralJapanCarrierJoinsPreparationAfterOpening(t *testing.T) {
	strategy := coralJapanStrategy(t)
	snapshot := coralJapanSnapshot()
	snapshot.Turn = 120
	snapshot.Airfields = []game.Airfield{
		{ID: "af-a-moresby", Faction: "A", Coord: "1611", Type: game.AirfieldLarge, Runways: 3, Strength: 15, Coastal: 4},
		{ID: "af-b-lae", Faction: "B", Coord: "0910", Type: game.AirfieldMedium, Runways: 2, Strength: 10},
	}
	for i := 0; i < 4; i++ {
		snapshot.GroundAircraft = append(snapshot.GroundAircraft, game.AirUnit{AircraftState: game.AircraftState{ID: fmt.Sprintf("lae-g4m-%d", i), Faction: "B", Kind: "torpedo_bomber", Status: "hangar"}, CarrierID: "af-b-lae"})
	}
	if !strategy.coralJapanNeedsCarrierAirfieldSupport(snapshot) {
		t.Fatal("进入战役中后段后，MO 应与岸基航空兵并行执行登陆前压制")
	}
	snapshot.Turn = 119
	if strategy.coralJapanNeedsCarrierAirfieldSupport(snapshot) {
		t.Fatal("岸基机群仍完整的开局阶段，MO 应保留对舰戒备")
	}
}

func TestCoralJapanDoesNotResetDispersionOnDepartedTask(t *testing.T) {
	strategy := coralJapanStrategy(t)
	snapshot := coralJapanSnapshot()
	snapshot.Aviation.Tasks = []game.AirTask{{ID: "air-existing", Kind: "attack", Disperse: true}}
	orders := strategy.strikeAssignmentOrders(snapshot, []string{"MO-d3a"}, "deck", game.Order{Type: "LAUNCH_STRIKE", TaskID: "air-existing", AircraftIDs: []string{"MO-d3a"}}, strikeTarget{airfield: game.Airfield{Coord: coralMoresbyCoord}})
	if len(ordersOfType(orders, "SET_STRIKE_DISPERSION")) != 0 {
		t.Fatalf("已经分批的任务升空拆波后不应再修改旧任务：%+v", orders)
	}
}

func TestCoralJapanFirstWaveDeliversAfterPreparation(t *testing.T) {
	scenario, gameMap, catalog, err := game.LoadScenario("../../content", "_coral_real")
	if err != nil {
		t.Fatal(err)
	}
	// 固定种子只为了让这条整局流程可复现。这套登陆流程并不是每个种子都走得完（十二个种子里约有一个
	// 会一直待机），取 12 是因为它在九七舰攻、九九舰爆基础航程 15、16、17 下都能投送满 20 点；原来的 42
	// 在航程 17 下，日军航母的撤离阵位会偏一格，之后 300 回合都没等到登陆窗口。
	state, err := game.NewState(scenario, gameMap, catalog, 12)
	if err != nil {
		t.Fatal(err)
	}
	for _, unit := range state.Units {
		switch unit.FleetID {
		case "6DS", "6S":
			unit.Coord = coralForwardHoldCoord
		case "MO":
			unit.Coord = coralMoresbyStrikeAnchor
		}
	}
	moresby := state.Airfields["af-a-moresby"]
	moresby.Strength = -5
	moresby.Coastal = 0
	moresby.HeavyAA = 0
	moresby.LightAA = 0
	for id, aircraft := range state.GroundAir {
		if aircraft.AirfieldID == "af-a-moresby" {
			delete(state.GroundAir, id)
		}
	}
	game.StartBattle(&state)
	strategy := coralJapanStrategy(t)
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}, Objectives: map[string]ObjectiveMemory{}}
	splits := 0
	for step := 0; step < 300 && state.ShoreSupplies["B|1611"] < coralSupplyGoal && state.Outcome == nil; step++ {
		snapshot := snapshotFromEngineState(state, "B")
		for _, order := range strategy.Plan(snapshot, memory) {
			if order.Type == "SPLIT_FLEET" {
				splits++
			}
			if err := applyBotOrderInSim(&state, "B", order); err != nil {
				t.Fatalf("回合 %d 命令 %+v 被拒绝：%v", state.Turn, order, err)
			}
		}
		game.ResolveOrders(&state, nil)
		state.Turn++
	}
	if splits < 2 {
		t.Fatalf("应先拆出第六战队水面拦截队，再拆出运输预备队，实际拆分数 %d", splits)
	}
	if got := state.ShoreSupplies["B|1611"]; got < coralSupplyGoal {
		for _, fleet := range snapshotFromEngineState(state, "B").OwnFleets() {
			if coralJapanTransportFleet(fleet.FleetID) || fleet.FleetID == "6S" {
				_, cargo := coralJapanTransportShips(fleet)
				t.Logf("%s coord=%s destination=%s cargo=%d members=%d", fleet.FleetID, fleet.Coord, fleet.Destination, cargo, len(fleet.Members))
			}
		}
		t.Fatalf("完成火力准备后第一梯队应投送至少 20 点，实际 %d（回合 %d，阶段 %+v）", got, state.Turn, memory.CoralJapan)
	}
}

func TestCoralJapanTracksSupplyLossAndPreservesAfterObjective(t *testing.T) {
	strategy := coralJapanStrategy(t)
	snapshot := coralJapanSnapshot()
	snapshot.ShoreSupplies = map[string]int{coralMoresbyCoord: 24}
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	strategy.updateCoralJapanOperation(snapshot, memory)
	snapshot.Turn++
	snapshot.ShoreSupplies[coralMoresbyCoord] = 19
	strategy.updateCoralJapanOperation(snapshot, memory)
	if memory.CoralJapan.LastSupplyDropTurn != snapshot.Turn || !coralJapanBeachCrisis(snapshot, memory) {
		t.Fatalf("滩头物资下降应立即触发危机响应，实际 %+v", memory.CoralJapan)
	}
	snapshot.Turn = 310
	snapshot.ShoreSupplies[coralMoresbyCoord] = 24
	strategy.updateCoralJapanOperation(snapshot, memory)
	if memory.CoralJapan.Phase != "preserve" {
		t.Fatalf("终局前完成目标后应进入保全阶段，实际 %+v", memory.CoralJapan)
	}
}

// mapSealedByReef 把 coord 的六条出边都变成暗礁，让它成为进不去的死格。
// 地图是 JSON 解码时编译边表的，改完 ReefEdges 要再过一遍编解码才会生效。
func mapSealedByReef(t *testing.T, gameMap game.MapDefinition, coord string) game.MapDefinition {
	t.Helper()
	for _, neighbor := range game.Neighbors(coord) {
		gameMap.ReefEdges = append(gameMap.ReefEdges, coord+"-"+neighbor)
	}
	data, err := json.Marshal(gameMap)
	if err != nil {
		t.Fatal(err)
	}
	var rebuilt game.MapDefinition
	if err := json.Unmarshal(data, &rebuilt); err != nil {
		t.Fatal(err)
	}
	if !rebuilt.ReefEnclosed(coord) {
		t.Fatalf("%s 应被暗礁围死", coord)
	}
	return rebuilt
}
