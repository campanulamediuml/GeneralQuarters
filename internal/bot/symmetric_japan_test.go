package bot

import (
	"strings"
	"testing"

	"generalquarters/internal/game"
	"generalquarters/internal/gqcli"
)

func symmetricJapanStrategy(t *testing.T) *HeuristicStrategy {
	t.Helper()
	strategy, err := NewStrategy("symmetric_japan")
	if err != nil {
		t.Fatal(err)
	}
	return strategy
}

func symmetricJapanMemory() *Memory {
	return &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}, Objectives: map[string]ObjectiveMemory{}}
}

func symmetricJapanState(t *testing.T) game.State {
	t.Helper()
	scenario, gameMap, catalog, err := game.LoadScenario("../../content", "_symmetric")
	if err != nil {
		t.Fatal(err)
	}
	state, err := game.NewState(scenario, gameMap, catalog, 42)
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func symmetricJapanSnapshot(faction string) *Snapshot {
	return &Snapshot{
		Summary: Summary{Turn: 20, Phase: game.PhaseBattle, Scenario: Scenario{ID: "_symmetric"}, You: gqcli.Player{Faction: faction}},
		Map:     game.MapDefinition{Rows: 40, Cols: 40},
		Clock:   &Clock{Time: "12:00", LaunchStart: "05:30", ServiceOpen: true, LaunchOpen: true, NightInTurns: 30, TurnMinutes: 20},
	}
}

func TestSymmetricJapanDeploymentKeepsCarrierScreensAndSurfaceOrder(t *testing.T) {
	state := symmetricJapanState(t)
	strategy := symmetricJapanStrategy(t)
	orders := strategy.Plan(snapshotFromEngineState(state, "B"), symmetricJapanMemory())
	if splits := ordersOfType(orders, "SPLIT_FLEET"); len(splits) != 0 {
		t.Fatalf("新编成应保留航母编队的重巡和驱逐舰防空屏：%+v", splits)
	}
	for _, order := range orders {
		if err := applyBotOrderInSim(&state, "B", order); err != nil {
			t.Fatalf("部署命令被拒：%+v -> %v", order, err)
		}
	}
	fleets := snapshotFromEngineState(state, "B").OwnFleets()
	for fleetID, expected := range map[string]int{"B-CV1": 13, "B-CV2": 13, "B-SF": 12, "B-TORP": 8, "B-TORP2": 8} {
		found := false
		for _, group := range fleets {
			if group.FleetID == fleetID {
				found = true
				if len(group.Members) != expected {
					t.Fatalf("%s 应保持 %d 艘舰船，实际 %d", fleetID, expected, len(group.Members))
				}
			}
		}
		if !found {
			t.Fatalf("缺少编队 %s", fleetID)
		}
	}
}

func TestSymmetricJapanStrikePrioritizesEnemySuppliesThenCarriers(t *testing.T) {
	strategy := symmetricJapanStrategy(t)
	snapshot := symmetricJapanSnapshot("B")
	snapshot.Fleets = []game.FleetGroup{
		{FleetID: "A-CV", Faction: "A", Coord: "3030", ContactLevel: 4, ContactCapitals: []string{"carrier"}},
		{FleetID: "A-TR", Faction: "A", Coord: "2525", ContactLevel: 4, ContactCapitals: []string{"transport"}},
	}
	snapshot.Airfields = []game.Airfield{{ID: "us-central", Faction: "A", Coord: symmetricJapanEnemyObjective, Runways: 0, Strength: 1}}
	snapshot.EnemyBaseSupplies = map[string]int{symmetricJapanEnemyObjective: 6}
	target, ok := strategy.selectStrikeTarget(snapshot)
	if !ok || !target.supplyClearance || target.coord() != symmetricJapanEnemyObjective {
		t.Fatalf("应优先削减美军中央物资：%+v", target)
	}
	snapshot.EnemyBaseSupplies = map[string]int{}
	target, ok = strategy.selectStrikeTarget(snapshot)
	if !ok || target.fleetID() != "A-CV" {
		t.Fatalf("没有物资目标时应优先攻击美军航母：%+v", target)
	}
}

func TestSymmetricJapanCarrierDayStandoffAndNightWithdrawal(t *testing.T) {
	strategy := symmetricJapanStrategy(t)
	snapshot := symmetricJapanSnapshot("B")
	carrier := game.Unit{ID: "cv", Type: "CV", FleetID: "B-CV1", Faction: "B", Coord: "2020"}
	fleet := game.FleetGroup{ID: "cv", FleetID: "B-CV1", Faction: "B", Coord: "2020", Members: []game.Unit{carrier}}
	snapshot.Aviation.Carriers = []game.CarrierAirStatus{{UnitID: "cv", Aircraft: []game.AirUnit{{AircraftState: game.AircraftState{ID: "d4y", Kind: "dive_bomber", BaseRange: 23, AntiShip: 2}, CarrierID: "cv"}}}}
	snapshot.Fleets = []game.FleetGroup{
		fleet,
		{FleetID: "A-CV", Faction: "A", Coord: "3030", ContactLevel: 4, ContactCapitals: []string{"carrier"}},
	}
	intent := strategy.newSymmetricJapanCarrierIntent(snapshot, fleet, MovementIntent{})
	if intent.Kind != movementManeuver {
		t.Fatalf("白天进入双方作战距离后应保持阵位：%+v", intent)
	}
	if distance := game.Distance(intent.Destination, "3030"); distance < 11 || distance > 13 {
		t.Fatalf("白天应维持约 12 hex 航程优势线，实际目的地 %s 距离 %d", intent.Destination, distance)
	}
	snapshot.Clock.Night = true
	intent = strategy.newSymmetricJapanCarrierIntent(snapshot, fleet, MovementIntent{})
	if intent.Kind != movementNightWithdraw {
		t.Fatalf("夜间航母群应主动拉开：%+v", intent)
	}
	if distance := game.Distance(intent.Destination, "3030"); distance < 16 {
		t.Fatalf("夜间航母群应拉到美军空袭圈外，实际目的地 %s 距离 %d", intent.Destination, distance)
	}
}

func TestSymmetricJapanSurfaceGroupAttacksAtNightAndScreensAtDawn(t *testing.T) {
	strategy := symmetricJapanStrategy(t)
	snapshot := symmetricJapanSnapshot("B")
	snapshot.Clock.Night = true
	battleship := game.Unit{ID: "bb", Type: "BB", FleetID: "B-CV1-s1", Faction: "B", Coord: "2020"}
	snapshot.Fleets = []game.FleetGroup{
		{ID: "bb", FleetID: "B-CV1-s1", Faction: "B", Coord: "2020", Members: []game.Unit{battleship}},
		{FleetID: "A-CV", Faction: "A", Coord: "2019", ContactLevel: 4, ContactCapitals: []string{"carrier"}},
	}
	memory := symmetricJapanMemory()
	orders := strategy.planMovement(snapshot, memory)
	intent := memory.Movements["B-CV1-s1"]
	if intent.Kind != movementTorpedoRun {
		t.Fatalf("夜间水面群应主动雷击接敌：%+v", intent)
	}
	if len(orders) == 0 || orders[0].Engagement != "aggressive" {
		t.Fatalf("夜间接敌必须使用积极交战：%+v", orders)
	}
	snapshot.Clock.Time = "04:00"
	snapshot.Clock.NightInTurns = 5
	fleet := snapshot.OwnFleets()[0]
	if intent := strategy.newSymmetricJapanSurfaceIntent(snapshot, fleet, MovementIntent{}); intent.Kind != movementTorpedoRun || intent.Destination != "2019" {
		t.Fatalf("拂晓前已经贴脸的航母照样打：%+v", intent)
	}
	snapshot.Fleets[1].Coord = "3030"
	if intent := strategy.newSymmetricJapanSurfaceIntent(snapshot, fleet, MovementIntent{}); intent.Kind != movementDawnWithdraw {
		t.Fatalf("拂晓前离得远的水面群应退出近距接战：%+v", intent)
	}
}

func TestSymmetricJapanSurfaceGroupChargesAdjacentContactByDay(t *testing.T) {
	strategy := symmetricJapanStrategy(t)
	snapshot := symmetricJapanSnapshot("B")
	cruiser := game.Unit{ID: "ca", Type: "CA", FleetID: "B-TORP", Faction: "B", Coord: "2020"}
	snapshot.Fleets = []game.FleetGroup{
		{ID: "ca", FleetID: "B-TORP", Faction: "B", Coord: "2020", Members: []game.Unit{cruiser}},
		{FleetID: "A-TR", Faction: "A", Coord: "2019", ContactLevel: 4, ContactCapitals: []string{"transport"}},
		{FleetID: "A-CV", Faction: "A", Coord: "2012", ContactLevel: 4, ContactCapitals: []string{"carrier"}},
	}
	memory := symmetricJapanMemory()
	orders := strategy.planMovement(snapshot, memory)
	// 嘴边的运输船先打：不为了远处更有价值的航母从它旁边跑开，白天也一样。
	intent := memory.Movements["B-TORP"]
	if intent.Kind != movementTorpedoRun || intent.TargetFleetID != "A-TR" || intent.Destination != "2019" {
		t.Fatalf("白天贴脸的敌舰队应直接撞进去打：%+v", intent)
	}
	if len(orders) != 1 || orders[0].Type != "SET_AUTO_NAV" || orders[0].Coord != "2019" || orders[0].Engagement != "aggressive" {
		t.Fatalf("贴脸接敌必须撞进目标格并逢敌必战：%+v", orders)
	}
	// 2 格同样算贴脸。
	snapshot.Fleets[1].Coord = "2018"
	strategy.planMovement(snapshot, memory)
	if intent := memory.Movements["B-TORP"]; intent.Destination != "2018" || intent.Kind != movementTorpedoRun {
		t.Fatalf("2 格内的敌舰队也算贴脸，应直接撞进去打：%+v", intent)
	}
	// 再远一点，白天照旧保持距离、躲开航母。
	snapshot.Fleets[1].Coord = "2017"
	orders = strategy.planMovement(snapshot, memory)
	if intent := memory.Movements["B-TORP"]; intent.Kind != movementDayScreen || intent.Destination == "2017" {
		t.Fatalf("白天没贴脸的水面群应保持距离：%+v", intent)
	}
	for _, order := range orders {
		if order.Type == "SET_AUTO_NAV" && order.Engagement == "aggressive" {
			t.Fatalf("没贴脸就不该逢敌必战：%+v", orders)
		}
	}
}

func TestSymmetricJapanSurfaceGroupStaysInItsAreaWithoutContact(t *testing.T) {
	strategy := symmetricJapanStrategy(t)
	area := strategy.assignment("B-SF").Area
	for _, cell := range snapshotFromEngineState(symmetricJapanState(t), "B").Map.Cells {
		if cell.Coord == area {
			t.Fatalf("战列舰队的任务区 %s 是%s，舰队到不了，只会在旁边打转", area, cell.Terrain)
		}
	}
	snapshot := symmetricJapanSnapshot("B")
	battleship := game.Unit{ID: "bb", Type: "BB", FleetID: "B-SF", Faction: "B", Coord: area}
	snapshot.Fleets = []game.FleetGroup{{ID: "bb", FleetID: "B-SF", Faction: "B", Coord: area, Members: []game.Unit{battleship}}}
	memory := symmetricJapanMemory()
	// 对称海域的意图每回合重算：第二次起上一回合的目的地就是脚下这格，这正是原来被逼走的时刻。
	for turn := 0; turn < 3; turn++ {
		orders := strategy.planMovement(snapshot, memory)
		if intent := memory.Movements["B-SF"]; intent.Destination != area {
			t.Fatalf("水面编队到达任务区后应留下待机，不该被逼到相邻格：%+v", intent)
		}
		for _, order := range orders {
			if order.Type == "SET_AUTO_NAV" {
				t.Fatalf("留在任务区的舰队不应再下航行命令：%+v", order)
			}
		}
	}
}

func TestSymmetricJapanTransportGoesDirectlyToCentralNorthIsland(t *testing.T) {
	strategy := symmetricJapanStrategy(t)
	snapshot := symmetricJapanSnapshot("B")
	transport := game.Unit{ID: "tr", Type: "TRS", FleetID: "B-TR2", Faction: "B", Coord: "1616", Card: game.ShipCard{Cargo: 10}}
	snapshot.Fleets = []game.FleetGroup{{ID: "tr", FleetID: "B-TR2", Faction: "B", Coord: "1616", Members: []game.Unit{transport}}}
	orders := strategy.planMovement(snapshot, symmetricJapanMemory())
	if len(orders) != 1 || orders[0].Type != "SET_AUTO_NAV" || orders[0].Coord != symmetricJapanObjectiveCoord || orders[0].Engagement != "avoid" {
		t.Fatalf("运输队应直航中央北岛并规避交战：%+v", orders)
	}
}

func TestSymmetricJapanTransportAvoidsSurfaceThreat(t *testing.T) {
	strategy := symmetricJapanStrategy(t)
	snapshot := symmetricJapanSnapshot("B")
	snapshot.Turn = 72
	transport := game.Unit{ID: "tr", Type: "TRS", FleetID: "B-TR2", Faction: "B", Coord: "1616", Card: game.ShipCard{Cargo: 10}}
	battleship := game.Unit{ID: "us-bb", Type: "BB", FleetID: "A-SF", Faction: "A", Coord: "1818"}
	snapshot.Fleets = []game.FleetGroup{
		{ID: "tr", FleetID: "B-TR2", Faction: "B", Coord: "1616", Members: []game.Unit{transport}},
		{FleetID: "A-SF", Faction: "A", Coord: "1818", ContactLevel: 4, ContactCapitals: []string{"battleship"}, Members: []game.Unit{battleship}},
	}
	destination := strategy.symmetricJapanTransportDestination(snapshot, snapshot.OwnFleets()[0])
	if destination == symmetricJapanObjectiveCoord {
		t.Fatalf("水面威胁逼近时不应继续直航：%s", destination)
	}
	if game.Distance(destination, "1818") <= game.Distance("1616", "1818") {
		t.Fatalf("运输队应拉远与美军水面群的距离，实际目的地 %s", destination)
	}
}

func TestSymmetricBotsRunFullMatchWithNewOrderOfBattle(t *testing.T) {
	state := symmetricJapanState(t)
	japan := symmetricJapanStrategy(t)
	us, err := NewStrategy("symmetric_us")
	if err != nil {
		t.Fatal(err)
	}
	japanMemory, usMemory := symmetricJapanMemory(), symmetricJapanMemory()
	for _, side := range []struct {
		faction  string
		strategy *HeuristicStrategy
		memory   *Memory
	}{{"A", us, usMemory}, {"B", japan, japanMemory}} {
		for _, order := range side.strategy.Plan(snapshotFromEngineState(state, side.faction), side.memory) {
			if err := applyBotOrderInSim(&state, side.faction, order); err != nil {
				t.Fatalf("部署命令被拒：%+v -> %v", order, err)
			}
		}
	}
	game.StartBattle(&state)
	aviationReady, usAviationReady := false, false
	supplyDelivered, usSupplyDelivered := false, false
	usTransportArrived := false
	for turn := 0; turn < 361 && state.Outcome == nil; turn++ {
		for _, side := range []struct {
			faction  string
			strategy *HeuristicStrategy
			memory   *Memory
		}{{"A", us, usMemory}, {"B", japan, japanMemory}} {
			for _, order := range side.strategy.Plan(snapshotFromEngineState(state, side.faction), side.memory) {
				if err := applyBotOrderInSim(&state, side.faction, order); err != nil {
					t.Fatalf("回合%d %s 命令 %+v 被拒：%v", state.Turn, side.faction, order, err)
				}
			}
		}
		if len(game.VisibleAviation(state, "B").Tasks) > 0 {
			aviationReady = true
		}
		if len(game.VisibleAviation(state, "A").Tasks) > 0 {
			usAviationReady = true
		}
		game.ResolveOrders(&state, nil)
		state.Turn++
		supplyDelivered = supplyDelivered || state.ShoreSupplies["B|"+symmetricJapanObjectiveCoord] > 0
		usSupplyDelivered = usSupplyDelivered || state.ShoreSupplies["A|"+symmetricUSObjectiveCoord] > 0
		if !usTransportArrived {
			for _, fleet := range snapshotFromEngineState(state, "A").OwnFleets() {
				if (fleet.FleetID == "A-TR1" || fleet.FleetID == "A-TR2") && fleet.Coord == symmetricUSObjectiveCoord {
					usTransportArrived = true
				}
			}
		}
	}
	if state.Outcome == nil {
		t.Fatal("361 回合后应已完成胜负结算")
	}
	if !aviationReady {
		t.Fatal("首日没有建立任何日军航空任务")
	}
	if !usAviationReady {
		t.Fatal("首日没有建立任何美军航空任务")
	}
	for _, fleetID := range []string{"B-TR1", "B-TR2"} {
		found := false
		for _, fleet := range snapshotFromEngineState(state, "B").OwnFleets() {
			if fleet.FleetID == fleetID {
				found = true
			}
		}
		if !found && !supplyDelivered {
			t.Fatalf("运输舰队 %s 在未产生投送物资时异常消失", fleetID)
		}
	}
	if !supplyDelivered {
		for _, fleet := range snapshotFromEngineState(state, "B").OwnFleets() {
			if fleet.FleetID == "B-TR1" || fleet.FleetID == "B-TR2" {
				t.Logf("运输队终局位置：%s %s，目的地 %s", fleet.FleetID, fleet.Coord, fleet.Destination)
			}
		}
		for _, unit := range state.Units {
			if unit.Coord == symmetricJapanObjectiveCoord {
				t.Logf("中央北岛终局舰船：%s %s %s", unit.Faction, unit.FleetID, unit.Name)
			}
		}
		t.Fatalf("整局应已向中央北岛实际投送物资：结束回合 %d，结果 %+v，岸头物资 %v", state.Turn, state.Outcome, state.ShoreSupplies)
	}
	if !usSupplyDelivered {
		for _, fleet := range snapshotFromEngineState(state, "A").OwnFleets() {
			if fleet.FleetID == "A-TR1" || fleet.FleetID == "A-TR2" {
				t.Logf("美军运输队终局位置：%s %s，目的地 %s", fleet.FleetID, fleet.Coord, fleet.Destination)
			}
		}
		if !usTransportArrived {
			t.Fatalf("美军运输队整局都没到过中央南岛：结束回合 %d，岸头物资 %v", state.Turn, state.ShoreSupplies)
		}
		// 到了投送点却没卸下货（被日军水面编队或空袭打掉）是正常战果，不算 Bot 流程出错。
		t.Logf("美军运输队到过中央南岛但没投送成功：结束回合 %d，岸头物资 %v", state.Turn, state.ShoreSupplies)
	}
	if !strings.Contains(japanMemory.Rationale, "航程优势") && !strings.Contains(japanMemory.Rationale, "夜战") && !strings.Contains(japanMemory.Rationale, "物资") {
		t.Fatalf("缺少对称海域日军策略说明：%q", japanMemory.Rationale)
	}
	if !strings.Contains(usMemory.Rationale, "CAP") && !strings.Contains(usMemory.Rationale, "雷达") && !strings.Contains(usMemory.Rationale, "物资") {
		t.Fatalf("缺少对称海域美军策略说明：%q", usMemory.Rationale)
	}
}
