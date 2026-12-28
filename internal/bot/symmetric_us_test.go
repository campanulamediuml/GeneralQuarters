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
	intent := strategy.newSymmetricUSCarrierIntent(snapshot, fleet, MovementIntent{})
	if intent.Kind == movementNightWithdraw || intent.Destination == "" {
		t.Fatalf("白天应进入美军短航程打击阵位：%+v", intent)
	}
	if distance := game.Distance(intent.Destination, "1111"); distance < 4 || distance > 10 {
		t.Fatalf("白天目的地 %s 与敌航母距离 %d 不符合接敌阵位", intent.Destination, distance)
	}
	snapshot.Clock.Night = true
	intent = strategy.newSymmetricUSCarrierIntent(snapshot, fleet, MovementIntent{})
	if intent.Kind != movementNightWithdraw {
		t.Fatalf("夜间应规避日军水面主力：%+v", intent)
	}
	if distance := game.Distance(intent.Destination, "1111"); distance < symmetricUSNightStandoff {
		t.Fatalf("夜间目的地 %s 与敌航母距离仅 %d", intent.Destination, distance)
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
