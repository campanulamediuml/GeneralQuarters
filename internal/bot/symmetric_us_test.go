package bot

import (
	"testing"

	"generalquarters/internal/game"
)

func symmetricUSStrategy(t *testing.T) *HeuristicStrategy {
	t.Helper()
	strategy, err := NewStrategy("symmetric_us")
	if err != nil {
		t.Fatal(err)
	}
	return strategy
}

func TestSymmetricUSDeploymentKeepsNewCarrierGroups(t *testing.T) {
	state := symmetricJapanState(t)
	strategy := symmetricUSStrategy(t)
	orders := strategy.Plan(snapshotFromEngineState(state, "A"), symmetricJapanMemory())
	if splits := ordersOfType(orders, "SPLIT_FLEET"); len(splits) != 0 {
		t.Fatalf("美军三航母大队应保持完整护航编成：%+v", splits)
	}
	for _, order := range orders {
		if err := applyBotOrderInSim(&state, "A", order); err != nil {
			t.Fatalf("部署命令被拒：%+v -> %v", order, err)
		}
	}
	fleets := snapshotFromEngineState(state, "A").OwnFleets()
	for fleetID, expected := range map[string]int{"A-CV1": 15, "A-CV2": 15, "A-BB1": 16, "A-TR1": 12, "A-TR2": 12} {
		found := false
		for _, fleet := range fleets {
			if fleet.FleetID == fleetID {
				found = true
				if len(fleet.Members) != expected {
					t.Fatalf("%s 应保持 %d 艘舰船，实际 %d", fleetID, expected, len(fleet.Members))
				}
			}
		}
		if !found {
			t.Fatalf("缺少编队 %s", fleetID)
		}
	}
}

func TestSymmetricUSCarrierClosesShortRangeByDayAndWithdrawsAtNight(t *testing.T) {
	strategy := symmetricUSStrategy(t)
	snapshot := symmetricJapanSnapshot("A")
	carrier := game.Unit{ID: "cv", Type: "CV", FleetID: "A-CV1", Faction: "A", Coord: "1717"}
	fleet := game.FleetGroup{ID: "cv", FleetID: "A-CV1", Faction: "A", Coord: "1717", Members: []game.Unit{carrier}}
	snapshot.Aviation.Carriers = []game.CarrierAirStatus{{UnitID: "cv", Aircraft: []game.AirUnit{{AircraftState: game.AircraftState{ID: "sbd", Kind: "dive_bomber", BaseRange: 14, AntiShip: 2}, CarrierID: "cv"}}}}
	snapshot.Fleets = []game.FleetGroup{
		fleet,
		{FleetID: "B-CV1", Faction: "B", Coord: "1111", ContactLevel: 4, ContactCapitals: []string{"carrier"}},
	}
	intent := strategy.newSymmetricUSCarrierIntent(snapshot, fleet, MovementIntent{}, nil)
	if intent.Kind == movementNightWithdraw || intent.Destination == "" {
		t.Fatalf("白天应进入美军短航程打击阵位：%+v", intent)
	}
	if distance := game.Distance(intent.Destination, "1111"); distance < 4 || distance > 10 {
		t.Fatalf("白天目的地 %s 与敌航母距离 %d 不符合接敌阵位", intent.Destination, distance)
	}
	snapshot.Clock.Night = true
	intent = strategy.newSymmetricUSCarrierIntent(snapshot, fleet, MovementIntent{}, nil)
	if intent.Kind != movementNightWithdraw {
		t.Fatalf("夜间应规避日军水面主力：%+v", intent)
	}
	if distance := game.Distance(intent.Destination, "1111"); distance < symmetricUSNightStandoff {
		t.Fatalf("夜间目的地 %s 与敌航母距离仅 %d", intent.Destination, distance)
	}
}

func TestSymmetricUSCarrierDangerOnlyCountsInsideSafeDistanceByDay(t *testing.T) {
	snapshot := symmetricJapanSnapshot("A")
	surface := game.FleetGroup{FleetID: "B-SF", Faction: "B", Coord: "1717", ContactLevel: 3, ContactCapitals: []string{"battleship"}}
	carriers := game.FleetGroup{FleetID: "B-CV1", Faction: "B", Coord: "1717", ContactLevel: 4, ContactCapitals: []string{"carrier"}}
	snapshot.Fleets = []game.FleetGroup{surface, carriers}
	at := func(distance int) string {
		for row := 1; row <= snapshot.Map.Rows; row++ {
			for col := 1; col <= snapshot.Map.Cols; col++ {
				if coord := game.Coord(row, col); game.Distance(coord, "1717") == distance {
					return coord
				}
			}
		}
		t.Fatalf("找不到离 1717 恰好 %d 格的格子", distance)
		return ""
	}
	// 白天：水面战只在同一格打，3 格安全距离之外不扣分，之内每近一格都扣；航母接触不算在这里。
	if got := symmetricUSCarrierDanger(snapshot, at(3)); got != 0 {
		t.Fatalf("白天离日军水面编队 3 格应算安全，实际扣 %d 分", got)
	}
	if got := symmetricUSCarrierDanger(snapshot, at(2)); got != 500 {
		t.Fatalf("白天离日军水面编队 2 格应扣 500 分，实际 %d", got)
	}
	// 夜里照旧躲远：航母要回撤，7 格内都算近。
	snapshot.Clock.Night = true
	if got := symmetricUSCarrierDanger(snapshot, at(7)); got != 800 {
		t.Fatalf("夜里离日军水面编队 7 格应扣 800 分，实际 %d", got)
	}
	// TG58.7 的口径没跟着变：白天 3 格仍然算近。
	snapshot.Clock.Night = false
	if got := symmetricUSDanger(snapshot, at(3)); got != 500 {
		t.Fatalf("TG58.7 白天离日军水面编队 3 格应扣 500 分，实际 %d", got)
	}
}

func TestSymmetricUSCarrierPressesToSafeDistanceFromSurfaceGroup(t *testing.T) {
	strategy := symmetricUSStrategy(t)
	carrier := game.Unit{ID: "cv", Type: "CV", FleetID: "A-CV1", Faction: "A", Coord: "1717"}
	fleet := game.FleetGroup{ID: "cv", FleetID: "A-CV1", Faction: "A", Coord: "1717", Members: []game.Unit{carrier}}
	snapshotWith := func(surface game.FleetGroup) *Snapshot {
		snapshot := symmetricJapanSnapshot("A")
		snapshot.Aviation.Carriers = []game.CarrierAirStatus{{UnitID: "cv", Aircraft: []game.AirUnit{{AircraftState: game.AircraftState{ID: "sbd", Kind: "dive_bomber", BaseRange: 14, AntiShip: 2}, CarrierID: "cv"}}}}
		snapshot.Fleets = []game.FleetGroup{fleet, surface}
		return snapshot
	}
	far := game.FleetGroup{FleetID: "B-SF", Faction: "B", Coord: "1111", ContactLevel: 3, ContactCapitals: []string{"battleship"}}
	// 白天、日军水面编队在打击半径之外：压到安全距离为止，不是停在打击圈边缘。
	intent := strategy.newSymmetricUSCarrierIntent(snapshotWith(far), fleet, MovementIntent{}, nil)
	if intent.Kind != movementApproach || intent.TargetFleetID != "B-SF" {
		t.Fatalf("手里只有日军水面编队时应朝它压过去，实际 %+v", intent)
	}
	if distance := game.Distance(intent.Destination, far.Coord); distance != symmetricUSSurfaceSafeDistance {
		t.Fatalf("白天目的地 %s 离日军水面编队 %d 格，应压到 %d 格安全距离", intent.Destination, distance, symmetricUSSurfaceSafeDistance)
	}
	// 水面编队贴到 2 格：退回安全距离，而不是像对航母那样一路退到打击半径之外。
	near := far
	near.Coord = "1516"
	if distance := game.Distance(near.Coord, fleet.Coord); distance >= symmetricUSSurfaceSafeDistance {
		t.Fatalf("夹具不对：日军水面编队应在 %d 格之内，实际 %d 格", symmetricUSSurfaceSafeDistance, distance)
	}
	intent = strategy.newSymmetricUSCarrierIntent(snapshotWith(near), fleet, MovementIntent{}, nil)
	if intent.Kind == movementWithdraw {
		t.Fatalf("日军水面编队贴近时不应像对航母那样后撤，实际 %+v", intent)
	}
	if distance := game.Distance(intent.Destination, near.Coord); distance < symmetricUSSurfaceSafeDistance {
		t.Fatalf("目的地 %s 离日军水面编队只有 %d 格，不到安全距离", intent.Destination, distance)
	}
	// 夜里照旧回撤：一回合只能在附近 6 格里挑目的地，所以看的是明显拉开，而不是一步到位退到 13 格外。
	nightly := snapshotWith(near)
	nightly.Clock.Night = true
	intent = strategy.newSymmetricUSCarrierIntent(nightly, fleet, MovementIntent{}, nil)
	if distance := game.Distance(intent.Destination, near.Coord); intent.Kind != movementNightWithdraw || distance <= game.Distance(fleet.Coord, near.Coord)+3 {
		t.Fatalf("夜里应离日军水面编队回撤，实际 %+v（目的地离它 %d 格）", intent, distance)
	}
}

func TestSymmetricUSSurfaceGroupHoldsOneAreaWithoutContact(t *testing.T) {
	strategy := symmetricUSStrategy(t)
	area := strategy.assignment("A-BB1").Area
	if area == "" {
		t.Fatal("TG58.7 没有任务区：没有任务区的舰队会在四个巡逻点之间轮换，相隔 5–8 格，走到半路就掉头")
	}
	for _, cell := range snapshotFromEngineState(symmetricJapanState(t), "A").Map.Cells {
		if cell.Coord == area {
			t.Fatalf("TG58.7 的任务区 %s 是%s，舰队到不了，只会在旁边打转", area, cell.Terrain)
		}
	}
	snapshot := symmetricJapanSnapshot("A")
	battleship := game.Unit{ID: "bb", Type: "BB", FleetID: "A-BB1", Faction: "A", Coord: area}
	snapshot.Fleets = []game.FleetGroup{{ID: "bb", FleetID: "A-BB1", Faction: "A", Coord: area, Members: []game.Unit{battleship}}}
	memory := symmetricJapanMemory()
	// 跨过巡逻点 8 回合一次的轮换边界；从第二回合起上一回合的目的地就是脚下这格，这正是原来被逼走的时刻。
	for _, turn := range []int{20, 28, 36, 44} {
		snapshot.Turn = turn
		orders := strategy.planMovement(snapshot, memory)
		if intent := memory.Movements["A-BB1"]; intent.Destination != area {
			t.Fatalf("第 %d 回合 TG58.7 没有接触时应守着自己的任务区 %s，实际目的地 %s", turn, area, intent.Destination)
		}
		for _, order := range orders {
			if order.Type == "SET_AUTO_NAV" {
				t.Fatalf("守在任务区的 TG58.7 不应再下航行命令：%+v", order)
			}
		}
	}
}

func TestSymmetricUSTransportWaitsForLateCommitWindow(t *testing.T) {
	strategy := symmetricUSStrategy(t)
	snapshot := symmetricJapanSnapshot("A")
	transport := game.Unit{ID: "tr", Type: "TRS", FleetID: "A-TR2", Faction: "A", Coord: "2525", Card: game.ShipCard{Cargo: 10}}
	snapshot.Fleets = []game.FleetGroup{{ID: "tr", FleetID: "A-TR2", Faction: "A", Coord: "2525", Members: []game.Unit{transport}}}
	fleet := snapshot.OwnFleets()[0]
	if destination := strategy.symmetricUSTransportDestination(snapshot, fleet); destination != fleet.Coord {
		t.Fatalf("前期没有水面威胁时运输队应保存货物并待机，实际目的地 %s", destination)
	}

	snapshot.Turn = symmetricUSTransportCommitTurn
	battleship := game.Unit{ID: "jp-bb", Type: "BB", FleetID: "B-SF", Faction: "B", Coord: "2323"}
	snapshot.Fleets = append(snapshot.Fleets, game.FleetGroup{FleetID: "B-SF", Faction: "B", Coord: "2323", ContactLevel: 4, ContactCapitals: []string{"battleship"}, Members: []game.Unit{battleship}})
	if destination := strategy.symmetricUSTransportDestination(snapshot, fleet); destination != symmetricUSObjectiveCoord {
		t.Fatalf("后期投送窗口开启后应强行前往目标，实际目的地 %s", destination)
	}
}

func TestSymmetricUSTransportAvoidsSurfaceThreat(t *testing.T) {
	strategy := symmetricUSStrategy(t)
	snapshot := symmetricJapanSnapshot("A")
	transport := game.Unit{ID: "tr", Type: "TRS", FleetID: "A-TR2", Faction: "A", Coord: "2525", Card: game.ShipCard{Cargo: 10}}
	battleship := game.Unit{ID: "jp-bb", Type: "BB", FleetID: "B-SF", Faction: "B", Coord: "2323"}
	snapshot.Fleets = []game.FleetGroup{
		{ID: "tr", FleetID: "A-TR2", Faction: "A", Coord: "2525", Members: []game.Unit{transport}},
		{FleetID: "B-SF", Faction: "B", Coord: "2323", ContactLevel: 4, ContactCapitals: []string{"battleship"}, Members: []game.Unit{battleship}},
	}
	destination := strategy.symmetricUSTransportDestination(snapshot, snapshot.OwnFleets()[0])
	if destination == symmetricUSObjectiveCoord {
		t.Fatalf("水面威胁逼近时不应继续直航：%s", destination)
	}
	if game.Distance(destination, "2323") <= game.Distance("2525", "2323") {
		t.Fatalf("运输队应拉远与日军水面群的距离，实际目的地 %s", destination)
	}
}

func TestSymmetricBotsCoordinateCarrierArrival(t *testing.T) {
	for _, test := range []struct {
		name     string
		strategy func(*testing.T) *HeuristicStrategy
		faction  string
		enemy    string
	}{
		{name: "japan", strategy: symmetricJapanStrategy, faction: "B", enemy: "A-CV1"},
		{name: "us", strategy: symmetricUSStrategy, faction: "A", enemy: "B-CV1"},
	} {
		t.Run(test.name, func(t *testing.T) {
			strategy := test.strategy(t)
			snapshot := symmetricJapanSnapshot(test.faction)
			target := strikeTarget{fleet: game.FleetGroup{FleetID: test.enemy, Coord: "2020"}}
			prepared := []preparedCarrierStrike{
				{candidate: carrierStrikeCandidate{target: target, coordinated: true}, eta: 12},
				{candidate: carrierStrikeCandidate{target: target, coordinated: true}, eta: 15},
			}
			memory := symmetricJapanMemory()
			plan := strategy.coordinatedArrivalPlan(snapshot, memory, prepared)
			if plan == nil || plan.ArriveTurn != 15 || plan.TargetFleetID != test.enemy {
				t.Fatalf("双航母群应协调到同一抵达回合：%+v", plan)
			}
		})
	}
}

func TestSymmetricUSSurfaceGroupClearsEnemyBeach(t *testing.T) {
	strategy := symmetricUSStrategy(t)
	snapshot := symmetricJapanSnapshot("A")
	fleet := symmetricSurfaceFleet("A", "A-BB1", "2424", "BB", "BB", "CA", "DD")
	snapshot.Fleets = []game.FleetGroup{fleet}
	// 对方投送点上有货：和日军对称，开进去岸轰清滩。
	snapshot.EnemyBaseSupplies = map[string]int{symmetricJapanObjectiveCoord: 20}
	memory := symmetricJapanMemory()
	orders := strategy.planMovement(snapshot, memory)
	if intent := memory.Movements["A-BB1"]; intent.Kind != movementShoreBombard || intent.Destination != symmetricJapanObjectiveCoord {
		t.Fatalf("战列舰队应去对方投送点清滩：%+v", intent)
	}
	sent := false
	for _, order := range orders {
		if order.Type == "SET_AUTO_NAV" && order.UnitID == fleet.ID {
			sent = true
			if order.Coord != symmetricJapanObjectiveCoord || order.Engagement != "aggressive" {
				t.Fatalf("清滩编队应开进投送点并逢敌必战：%+v", order)
			}
		}
	}
	if !sent {
		t.Fatal("没给战列舰队下航行命令")
	}
	// 刚轰过（混乱没清）：不再去。
	snapshot.Fleets[0].Confusion = 2
	strategy.planMovement(snapshot, memory)
	if intent := memory.Movements["A-BB1"]; intent.Kind == movementShoreBombard {
		t.Fatalf("混乱中的编队不该再去清滩：%+v", intent)
	}
}
