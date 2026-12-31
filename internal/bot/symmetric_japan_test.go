package bot

import (
	"encoding/json"
	"fmt"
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

func TestSymmetricJapanStrikePrioritizesConfirmedCarriersThenSupplies(t *testing.T) {
	strategy := symmetricJapanStrategy(t)
	snapshot := symmetricJapanSnapshot("B")
	snapshot.Fleets = []game.FleetGroup{
		{FleetID: "A-CV", Faction: "A", Coord: "3030", ContactLevel: 4, ContactCapitals: []string{"carrier"}},
		{FleetID: "A-BB", Faction: "A", Coord: "2525", ContactLevel: 4, ContactCapitals: []string{"battleship"}},
	}
	snapshot.Airfields = []game.Airfield{{ID: "us-central", Faction: "A", Coord: symmetricJapanEnemyObjective, Runways: 0, Strength: 1}}
	snapshot.EnemyBaseSupplies = map[string]int{symmetricJapanEnemyObjective: 6}
	// 确认了的航母会跑，物资随时能打：航母先打。
	target, ok := strategy.selectStrikeTarget(snapshot)
	if !ok || target.fleetID() != "A-CV" {
		t.Fatalf("确认了的美军航母应排在投送点物资之前：%+v", target)
	}
	// 航母没确认（只看得出是水面舰队）时，物资优先于其他水面目标。
	snapshot.Fleets[0].ContactCapitals = nil
	target, ok = strategy.selectStrikeTarget(snapshot)
	if !ok || !target.supplyClearance || target.coord() != symmetricJapanEnemyObjective {
		t.Fatalf("没有确认航母时应优先削减美军中央物资：%+v", target)
	}
	// 2 级接触就值得打，不等升到 3 级；战列舰队比看不出舰型的水面目标值钱。
	snapshot.EnemyBaseSupplies = map[string]int{}
	snapshot.Fleets[0].ContactLevel = 2
	snapshot.Fleets[1].ContactLevel = 2
	snapshot.Fleets[1].ContactCapitals = nil
	target, ok = strategy.selectStrikeTarget(snapshot)
	if !ok || target.fleetID() == "" {
		t.Fatalf("没有物资时 2 级接触的水面目标也应成为打击目标：%+v", target)
	}
	if target.fleetID() != "A-BB" && target.fleetID() != "A-CV" {
		t.Fatalf("目标应是两支 2 级接触之一，实际 %+v", target)
	}
	// 过了时的 2 级接触不算。
	snapshot.Fleets[0].ContactStaleTurns = 2
	snapshot.Fleets[1].ContactStaleTurns = 2
	if _, ok = strategy.selectStrikeTarget(snapshot); ok {
		t.Fatal("过时的 2 级接触不应成为打击目标")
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
	if distance := game.Distance(intent.Destination, "3030"); distance != symmetricJapanDayStandoff {
		t.Fatalf("白天应守在 %d 格上，实际目的地 %s 距离 %d", symmetricJapanDayStandoff, intent.Destination, distance)
	}
	// 太近（美军攻击机够得着）就退回保持距离，不退得更远。
	snapshot.Fleets[1].Coord = "2624"
	if game.Distance(fleet.Coord, "2624") >= symmetricJapanDayStandoff-2 {
		t.Fatalf("测试前提：敌航母应在 %d 格内，实际 %d", symmetricJapanDayStandoff-2, game.Distance(fleet.Coord, "2624"))
	}
	intent = strategy.newSymmetricJapanCarrierIntent(snapshot, fleet, MovementIntent{})
	if intent.Kind != movementWithdraw || game.Distance(intent.Destination, "2624") != symmetricJapanDayStandoff {
		t.Fatalf("敌航母贴上来时应退到 %d 格、而不是更远：%+v", symmetricJapanDayStandoff, intent)
	}
	// 夜里只比白天稍远，仍在自己的打击半径里：天亮后马上能出波，不会每天上午往回跑。
	snapshot.Fleets[1].Coord = "3030"
	snapshot.Clock.Night = true
	intent = strategy.newSymmetricJapanCarrierIntent(snapshot, fleet, MovementIntent{})
	if intent.Kind != movementNightWithdraw {
		t.Fatalf("夜间航母群应稍作拉开：%+v", intent)
	}
	if distance := game.Distance(intent.Destination, "3030"); distance != symmetricJapanNightStandoff || distance > strategy.fleetStrikeRadius(snapshot, "B-CV1") {
		t.Fatalf("夜间应守在 %d 格（不超过打击半径 %d），实际目的地 %s 距离 %d", symmetricJapanNightStandoff, strategy.fleetStrikeRadius(snapshot, "B-CV1"), intent.Destination, distance)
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

// symmetricJapanCAPSnapshot 造一支两种零战都有的对称海域日军航母队。零战 21 的算子 ID 排在零战 52 前面，
// 这正是原来 CAP 先用它的原因。
func symmetricJapanCAPSnapshot(t *testing.T) (*HeuristicStrategy, *Snapshot) {
	t.Helper()
	strategy := symmetricJapanStrategy(t)
	snapshot := symmetricJapanSnapshot("B")
	members := make([]game.Unit, 0, 5)
	carriers := make([]game.CarrierAirStatus, 0, 5)
	fighter := func(carrierID, id, definition string, airCombat int) game.AirUnit {
		return game.AirUnit{AircraftState: game.AircraftState{ID: id, DefinitionID: definition, Faction: "B", Kind: "fighter", Status: "ready", AirCombat: airCombat}, CarrierID: carrierID}
	}
	for index := 0; index < 5; index++ {
		carrierID := fmt.Sprintf("cv%d", index)
		members = append(members, game.Unit{ID: carrierID, Type: "CV", FleetID: "B-CV1", Faction: "B", Coord: "2020"})
		carriers = append(carriers, game.CarrierAirStatus{UnitID: carrierID})
	}
	carriers[0].Aircraft = []game.AirUnit{
		fighter("cv0", "cv0-a6m2-x0", "a6m2", 3), fighter("cv0", "cv0-a6m2-x1", "a6m2", 3), fighter("cv0", "cv0-a6m2-x2", "a6m2", 3),
		fighter("cv0", "cv0-a6m5-x0", "a6m5", 4), fighter("cv0", "cv0-a6m5-x1", "a6m5", 4),
	}
	carriers[1].Aircraft = []game.AirUnit{
		fighter("cv1", "cv1-a6m5-x0", "a6m5", 4), fighter("cv1", "cv1-a6m5-x1", "a6m5", 4), fighter("cv1", "cv1-a6m5-x2", "a6m5", 4),
	}
	snapshot.Fleets = []game.FleetGroup{{ID: "cv0", FleetID: "B-CV1", Faction: "B", Coord: "2020", Members: members}}
	snapshot.Aviation.Carriers = carriers
	return strategy, snapshot
}

func capLaunchedIDs(orders []game.Order) []string {
	ids := []string{}
	for _, order := range orders {
		if order.Type == "LAUNCH_CAP" {
			ids = append(ids, order.AircraftIDs...)
		}
	}
	return ids
}

func TestSymmetricJapanCAPUsesZero52AndStaysThin(t *testing.T) {
	strategy, snapshot := symmetricJapanCAPSnapshot(t)
	used := map[string]bool{}
	launched := capLaunchedIDs(strategy.planCAP(snapshot, used))
	// 航母守在屏卫距离上，平时每艘只留一架：5 架分两批轮换，第一批 3 架。
	if len(launched) != 3 {
		t.Fatalf("平时 CAP 应每艘航母一架、分两批轮换：%v", launched)
	}
	for _, id := range launched {
		if !strings.Contains(id, "a6m5") {
			t.Fatalf("CAP 应使用空战更强的零战 52：%v", launched)
		}
	}
	for _, id := range []string{"cv0-a6m2-x0", "cv0-a6m2-x1", "cv0-a6m2-x2"} {
		if used[id] {
			t.Fatalf("零战 21 应留给打击编队，不被 CAP 占用：%v", launched)
		}
	}
	// 大机群来袭时翻倍：零战 52 全部升空，不够的后续批次才轮到零战 21。
	snapshot.EnemyAir = json.RawMessage(`[{"coord":"2022","kind":"attack","count":6}]`)
	used = map[string]bool{}
	launched = capLaunchedIDs(strategy.planCAP(snapshot, used))
	if len(launched) != 5 {
		t.Fatalf("来袭时 CAP 应翻倍到每艘两架：%v", launched)
	}
	for _, id := range launched {
		if !strings.Contains(id, "a6m5") {
			t.Fatalf("来袭时仍应先用零战 52：%v", launched)
		}
	}
	if !used["cv0-a6m2-x0"] {
		t.Fatal("零战 52 不够时零战 21 应预留给后续 CAP 批次")
	}
}

// symmetricSurfaceFleet 造一支带主炮的水面编队。
func symmetricSurfaceFleet(faction, fleetID, coord string, types ...string) game.FleetGroup {
	members := make([]game.Unit, 0, len(types))
	for index, kind := range types {
		members = append(members, game.Unit{ID: fmt.Sprintf("%s-%d", fleetID, index), Type: kind, FleetID: fleetID, Faction: faction, Coord: coord, Card: game.ShipCard{MainGunCount: 8}})
	}
	return game.FleetGroup{ID: members[0].ID, FleetID: fleetID, Faction: faction, Coord: coord, Members: members}
}

func TestSymmetricJapanSurfaceGroupClearsEnemyBeach(t *testing.T) {
	strategy := symmetricJapanStrategy(t)
	snapshot := symmetricJapanSnapshot("B")
	battleships := symmetricSurfaceFleet("B", "B-SF", "1718", "BB", "BB", "CA", "DD")
	cruisers := symmetricSurfaceFleet("B", "B-TORP", "2018", "CA", "DD")
	snapshot.Fleets = []game.FleetGroup{battleships, cruisers}
	memory := symmetricJapanMemory()
	// 对方投送点上有货：派含战列舰的那支去岸轰清滩，其余照旧守任务区。
	snapshot.EnemyBaseSupplies = map[string]int{symmetricJapanEnemyObjective: 20}
	orders := strategy.planMovement(snapshot, memory)
	if intent := memory.Movements["B-SF"]; intent.Kind != movementShoreBombard || intent.Destination != symmetricJapanEnemyObjective {
		t.Fatalf("战列舰队应去对方投送点清滩：%+v", intent)
	}
	sent := false
	for _, order := range orders {
		if order.Type != "SET_AUTO_NAV" {
			continue
		}
		if order.UnitID == cruisers.ID {
			t.Fatalf("只派一支，水雷战队不该跟去：%+v", order)
		}
		if order.UnitID == battleships.ID {
			sent = true
			if order.Coord != symmetricJapanEnemyObjective || order.Engagement != "aggressive" {
				t.Fatalf("清滩编队应开进投送点并逢敌必战：%+v", order)
			}
		}
	}
	if !sent {
		t.Fatal("没给战列舰队下航行命令")
	}
	// 嘴边有敌舰队时先打它。
	snapshot.Fleets = append(snapshot.Fleets, game.FleetGroup{FleetID: "A-TR1", Faction: "A", Coord: "2019", ContactLevel: 4, ContactCapitals: []string{"transport"}})
	strategy.planMovement(snapshot, memory)
	if intent := memory.Movements["B-TORP"]; intent.Kind != movementTorpedoRun || intent.TargetFleetID != "A-TR1" {
		t.Fatalf("嘴边的敌舰队先打，不去清滩：%+v", intent)
	}
	// 战列舰队刚轰过（混乱没清）：换离投送点最近的水雷战队去。
	snapshot.Fleets = []game.FleetGroup{battleships, cruisers}
	battleships.Confusion = 3
	snapshot.Fleets[0] = battleships
	strategy.planMovement(snapshot, memory)
	if intent := memory.Movements["B-SF"]; intent.Kind == movementShoreBombard {
		t.Fatalf("混乱中的编队不该再去清滩：%+v", intent)
	}
	if intent := memory.Movements["B-TORP"]; intent.Kind != movementShoreBombard {
		t.Fatalf("应改派离投送点最近的水雷战队：%+v", intent)
	}
	// 既不知道有货、对方运输队也不在：不去。
	battleships.Confusion = 0
	snapshot.Fleets[0] = battleships
	snapshot.EnemyBaseSupplies = nil
	strategy.planMovement(snapshot, memory)
	for _, fleetID := range []string{"B-SF", "B-TORP"} {
		if intent := memory.Movements[fleetID]; intent.Kind == movementShoreBombard {
			t.Fatalf("不知道对方投送点有货、运输队也不在，不该去：%+v", intent)
		}
	}
	// 对方运输队停在投送点旁：值得去看一眼。
	snapshot.Fleets = append(snapshot.Fleets, game.FleetGroup{FleetID: "A-TR1", Faction: "A", Coord: "2118", ContactLevel: 4, ContactCapitals: []string{"transport"}})
	strategy.planMovement(snapshot, memory)
	if intent := memory.Movements["B-SF"]; intent.Kind != movementShoreBombard {
		t.Fatalf("对方运输队停在投送点旁，应去看一眼：%+v", intent)
	}
	// 已经到跟前（1 格内）：快照刚刷新过，没货就是没货，不在岸炮底下干等。
	battleships.Coord = "2020"
	for index := range battleships.Members {
		battleships.Members[index].Coord = "2020"
	}
	snapshot.Fleets[0] = battleships
	strategy.planMovement(snapshot, memory)
	if intent := memory.Movements["B-SF"]; intent.Kind == movementShoreBombard {
		t.Fatalf("到跟前看清没货就该走：%+v", intent)
	}
	// 停在投送点格里、有货、没混乱：停住等引擎岸轰。
	snapshot.Fleets = []game.FleetGroup{battleships, cruisers}
	snapshot.EnemyBaseSupplies = map[string]int{symmetricJapanEnemyObjective: 20}
	battleships.Coord = symmetricJapanEnemyObjective
	for index := range battleships.Members {
		battleships.Members[index].Coord = symmetricJapanEnemyObjective
	}
	snapshot.Fleets[0] = battleships
	strategy.planMovement(snapshot, memory)
	if intent := memory.Movements["B-SF"]; intent.Kind != movementShoreBombard || !intent.Hold {
		t.Fatalf("到了投送点应停住等岸轰：%+v", intent)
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

// transportClosest 返回该方运输队离这个坐标的最近距离；没有运输队了返回 99。
func transportClosest(state game.State, faction, coord string) int {
	closest := 99
	for _, fleet := range snapshotFromEngineState(state, faction).OwnFleets() {
		if strings.Contains(fleet.FleetID, "TR") {
			if distance := game.Distance(fleet.Coord, coord); distance < closest {
				closest = distance
			}
		}
	}
	return closest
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
	// 对方水面编队会蹲在投送点拦截，运输队被挡在外面、半路或点上被打掉都是正常战果，不算 Bot 流程出错；
	// 只要走近过投送点（出发时 29 格，威胁回避会把运输队挡在 12 格外）就说明流程走通了。
	japanTransportClosest, usTransportClosest := 99, 99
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
		if closest := transportClosest(state, "A", symmetricUSObjectiveCoord); closest < usTransportClosest {
			usTransportClosest = closest
		}
		if closest := transportClosest(state, "B", symmetricJapanObjectiveCoord); closest < japanTransportClosest {
			japanTransportClosest = closest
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
	// 运输队在半路或投送点被打掉都是正常战果；从没走近过投送点才算流程出错。
	for _, fleetID := range []string{"B-TR1", "B-TR2"} {
		found := false
		for _, fleet := range snapshotFromEngineState(state, "B").OwnFleets() {
			if fleet.FleetID == fleetID {
				found = true
				t.Logf("运输队终局位置：%s %s，目的地 %s", fleet.FleetID, fleet.Coord, fleet.Destination)
			}
		}
		if !found {
			t.Logf("运输舰队 %s 已不存在（投送成功 %v，离投送点最近 %d 格）", fleetID, supplyDelivered, japanTransportClosest)
		}
	}
	if !supplyDelivered {
		for _, unit := range state.Units {
			if unit.Coord == symmetricJapanObjectiveCoord {
				t.Logf("中央北岛终局舰船：%s %s %s", unit.Faction, unit.FleetID, unit.Name)
			}
		}
		if japanTransportClosest > 12 {
			t.Fatalf("日军运输队整局都没走近过中央北岛（最近 %d 格）：结束回合 %d，结果 %+v，岸头物资 %v", japanTransportClosest, state.Turn, state.Outcome, state.ShoreSupplies)
		}
		t.Logf("日军运输队没投送成功（离投送点最近 %d 格）：结束回合 %d，结果 %+v，岸头物资 %v", japanTransportClosest, state.Turn, state.Outcome, state.ShoreSupplies)
	}
	if !usSupplyDelivered {
		for _, fleet := range snapshotFromEngineState(state, "A").OwnFleets() {
			if fleet.FleetID == "A-TR1" || fleet.FleetID == "A-TR2" {
				t.Logf("美军运输队终局位置：%s %s，目的地 %s", fleet.FleetID, fleet.Coord, fleet.Destination)
			}
		}
		if usTransportClosest > 12 {
			t.Fatalf("美军运输队整局都没走近过中央南岛（最近 %d 格）：结束回合 %d，岸头物资 %v", usTransportClosest, state.Turn, state.ShoreSupplies)
		}
		t.Logf("美军运输队没投送成功（离投送点最近 %d 格）：结束回合 %d，岸头物资 %v", usTransportClosest, state.Turn, state.ShoreSupplies)
	}
	if !strings.Contains(japanMemory.Rationale, "航程优势") && !strings.Contains(japanMemory.Rationale, "夜战") && !strings.Contains(japanMemory.Rationale, "物资") {
		t.Fatalf("缺少对称海域日军策略说明：%q", japanMemory.Rationale)
	}
	if !strings.Contains(usMemory.Rationale, "CAP") && !strings.Contains(usMemory.Rationale, "雷达") && !strings.Contains(usMemory.Rationale, "物资") {
		t.Fatalf("缺少对称海域美军策略说明：%q", usMemory.Rationale)
	}
}

// 确认了航母就直接开始准备：手里有 4 架航程够的攻击机就出波，不再等凑够 8 架；普通目标照旧要 8 架。
func TestSymmetricJapanConfirmedCarrierLaunchesWithFourAircraft(t *testing.T) {
	strategy := symmetricJapanStrategy(t)
	snapshot := symmetricJapanSnapshot("B")
	carrier := game.Unit{ID: "cv", Type: "CV", FleetID: "B-CV1", Faction: "B", Coord: "2020"}
	fleet := game.FleetGroup{ID: "cv", FleetID: "B-CV1", Faction: "B", Coord: "2020", Members: []game.Unit{carrier}}
	status := game.CarrierAirStatus{UnitID: "cv", DeckLength: 10}
	for n := 0; n < 4; n++ {
		status.Aircraft = append(status.Aircraft, game.AirUnit{AircraftState: game.AircraftState{ID: fmt.Sprintf("cv-b6n-x%d", n), DefinitionID: "b6n", Faction: "B", Kind: "torpedo_bomber", Status: "hangar", BaseRange: 23}, CarrierID: "cv", LoadoutOptions: []game.LoadoutOption{{ID: game.LoadoutTorpedoTank}}})
	}
	snapshot.Fleets = []game.FleetGroup{fleet}
	snapshot.Aviation.Carriers = []game.CarrierAirStatus{status}
	if game.Distance("2020", "2625") > strategy.fleetStrikeRadius(snapshot, "B-CV1") {
		t.Fatalf("测试前提：目标应在打击半径内，距离 %d、半径 %d", game.Distance("2020", "2625"), strategy.fleetStrikeRadius(snapshot, "B-CV1"))
	}
	candidate := carrierStrikeCandidate{fleet: fleet, aircraft: status.Aircraft, target: strikeTarget{fleet: game.FleetGroup{FleetID: "A-CV", Faction: "A", Coord: "2725", ContactLevel: 3, ContactCapitals: []string{"carrier"}}}}
	if _, ok := strategy.prepareCarrierStrike(snapshot, candidate); !ok {
		t.Fatal("确认了航母，手里 4 架航程够的就该直接开始准备")
	}
	// 只是战列舰队、或航母还没确认（2 级看不出舰型）：仍要凑够 8 架。
	for _, capitals := range [][]string{{"battleship"}, nil} {
		candidate.target.fleet.ContactCapitals = capitals
		candidate.target.fleet.ContactLevel = 2
		if _, ok := strategy.prepareCarrierStrike(snapshot, candidate); ok {
			t.Fatalf("普通目标不足 8 架不该出波：%v", capitals)
		}
	}
}
