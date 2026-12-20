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

func TestSymmetricJapanDeploymentSplitsSurfaceGroupsWithoutStrandingCarriers(t *testing.T) {
	state := symmetricJapanState(t)
	strategy := symmetricJapanStrategy(t)
	orders := strategy.Plan(snapshotFromEngineState(state, "B"), symmetricJapanMemory())
	splits := ordersOfType(orders, "SPLIT_FLEET")
	if len(splits) != 2 {
		t.Fatalf("两支混合编队都应拆出独立水面战斗群：%+v", orders)
	}
	for _, order := range orders {
		if err := applyBotOrderInSim(&state, "B", order); err != nil {
			t.Fatalf("部署拆分命令被拒：%+v -> %v", order, err)
		}
	}
	for _, fleetID := range []string{"B-CV1", "B-CV2"} {
		fleet := snapshotFromEngineState(state, "B").OwnFleets()
		found := false
		for _, group := range fleet {
			if group.FleetID != fleetID {
				continue
			}
			found = true
			carriers, escorts := 0, 0
			for _, member := range group.Members {
				if game.IsCarrier(&member) {
					carriers++
				} else if member.Type == "DD" {
					escorts++
				}
			}
			if carriers == 0 || escorts != carriers {
				t.Fatalf("%s 应为每艘航母保留一艘驱逐舰：航母 %d，护航 %d", fleetID, carriers, escorts)
			}
		}
		if !found {
			t.Fatalf("拆分后缺少航母群 %s", fleetID)
		}
	}
	for fleetID, expected := range map[string]int{"B-CV1-s1": 10, "B-CV2-s1": 11} {
		found := false
		for _, group := range snapshotFromEngineState(state, "B").OwnFleets() {
			if group.FleetID != fleetID {
				continue
			}
			found = true
			if len(group.Members) != expected {
				t.Fatalf("%s 应有 %d 艘水面舰，实际 %d", fleetID, expected, len(group.Members))
			}
			torpedoes := false
			for _, member := range group.Members {
				torpedoes = torpedoes || member.Card.TorpedoSalvos > 0
			}
			if !torpedoes {
				t.Fatalf("%s 没有雷击能力", fleetID)
			}
		}
		if !found {
			t.Fatalf("拆分后缺少水面群 %s", fleetID)
		}
	}
	if orders := strategy.planSymmetricJapanDeployment(snapshotFromEngineState(state, "B")); len(orders) != 0 {
		t.Fatalf("已经完成拆分后不应重复拆分：%+v", orders)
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
		{FleetID: "A-CV", Faction: "A", Coord: "3030", ContactLevel: 4, ContactCapitals: []string{"carrier"}},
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
	intent = strategy.newSymmetricJapanSurfaceIntent(snapshot, snapshot.OwnFleets()[0], MovementIntent{})
	if intent.Kind != movementDawnWithdraw {
		t.Fatalf("拂晓前水面群应退出近距接战：%+v", intent)
	}
}

func TestSymmetricJapanTransportGoesDirectlyToCentralNorthIsland(t *testing.T) {
	strategy := symmetricJapanStrategy(t)
	snapshot := symmetricJapanSnapshot("B")
	transport := game.Unit{ID: "tr", Type: "TRS", FleetID: "B-TR2", Faction: "B", Coord: "1616", Card: game.ShipCard{Cargo: 10}}
	snapshot.Fleets = []game.FleetGroup{{ID: "tr", FleetID: "B-TR2", Faction: "B", Coord: "1616", Members: []game.Unit{transport}}}
	if orders := strategy.planMovement(snapshot, symmetricJapanMemory()); len(orders) != 0 {
		t.Fatalf("首日前卫队应在 1616 待机，实际命令：%+v", orders)
	}
	snapshot.Turn = 72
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

func TestSymmetricJapanBotRunsFullMatchAgainstDefaultUS(t *testing.T) {
	state := symmetricJapanState(t)
	japan := symmetricJapanStrategy(t)
	us, err := NewStrategy("default")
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
	aviationReady, supplyDelivered := false, false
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
		game.ResolveOrders(&state, nil)
		state.Turn++
		supplyDelivered = supplyDelivered || state.ShoreSupplies["B|"+symmetricJapanObjectiveCoord] > 0
	}
	if state.Outcome == nil {
		t.Fatal("361 回合后应已完成胜负结算")
	}
	if !aviationReady {
		t.Fatal("首日没有建立任何日军航空任务")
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
		t.Fatal("整局应已向中央北岛实际投送物资")
	}
	if !strings.Contains(japanMemory.Rationale, "航程优势") && !strings.Contains(japanMemory.Rationale, "夜战") && !strings.Contains(japanMemory.Rationale, "物资") {
		t.Fatalf("缺少对称海域日军策略说明：%q", japanMemory.Rationale)
	}
}
