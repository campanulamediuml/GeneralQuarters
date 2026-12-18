package bot

import (
	"fmt"
	"strings"
	"testing"

	"generalquarters/internal/game"
)

func marianasHistoricalJapanSnapshot() *Snapshot {
	snapshot := marianasSnapshot()
	snapshot.Scenario.ID = "_marianas_historical"
	return snapshot
}

func marianasHistoricalJapanMemory() *Memory {
	return &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}, Objectives: map[string]ObjectiveMemory{}}
}

func setHistoricalJapanAircraft(snapshot *Snapshot, carrierIndex, baseRange int, status string) {
	carrier := snapshot.Aviation.Carriers[carrierIndex]
	for index := range carrier.Aircraft {
		carrier.Aircraft[index].BaseRange = baseRange
		carrier.Aircraft[index].Status = status
		carrier.Aircraft[index].ID = fmt.Sprintf("%s-r%d-%d", carrier.UnitID, baseRange, index)
	}
	snapshot.Aviation.Carriers[carrierIndex] = carrier
}

func addHistoricalJapanTransport(snapshot *Snapshot, coord string) {
	snapshot.Fleets = append(snapshot.Fleets, game.FleetGroup{
		ID: "TRN-TEST", FleetID: "TRN-TEST", Faction: "A", Coord: coord, ContactLevel: 4,
		Members: []game.Unit{{ID: "trn-test", Type: "TRS", Faction: "A", Coord: coord, Card: game.ShipCard{Cargo: 6}}},
	})
}

func TestMarianasHistoricalJapanRangeBands(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasHistoricalJapanSnapshot()
	addMarianasCarrierFleet(snapshot, "TG3", "2750", 8, 0)
	setHistoricalJapanAircraft(snapshot, 0, 23, "ready")
	addCarrierContact(snapshot, "TF58.1", "2763")
	aircraft := marianasJapanAvailableCarrierAircraft(snapshot, "TG3")
	target, ok := strategy.selectStrikeTargetForRole(snapshot, "2750", aircraft, "main")
	if !ok || target.fleetID() != "TF58.1" {
		t.Fatalf("13 hex 的新鲜航母接触应进入优势打击窗口：%+v", target)
	}
	target.fleet.Coord = "2765"
	if strategy.marianasJapanStrikeRangeAllows(snapshot, aircraft[0], 14, target) {
		t.Fatal("非危机时不应消耗2 hex回收余量攻击14 hex目标")
	}
	snapshot.EnemyShoreSupplies["2763"] = 32
	addHistoricalJapanTransport(snapshot, "2763")
	target.fleet.Coord = "2764"
	target.fleet.ContactLevel = 4
	target.fleet.ContactStaleTurns = 0
	if !strategy.marianasJapanStrikeRangeAllows(snapshot, aircraft[0], 14, target) {
		t.Fatal("危机岛掩护航母处于新鲜4级情报时，应允许使用15 hex实际半径")
	}
}

func TestMarianasHistoricalJapanTG4DoesNotShareB6NRangeWithB5N(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasHistoricalJapanSnapshot()
	addMarianasCarrierFleet(snapshot, "TG4", "2750", 2, 0)
	carrier := snapshot.Aviation.Carriers[0]
	carrier.Aircraft[0].BaseRange = 23
	carrier.Aircraft[0].Status = "ready"
	carrier.Aircraft[0].ID = "b6n"
	carrier.Aircraft[1].BaseRange = 16
	carrier.Aircraft[1].Status = "ready"
	carrier.Aircraft[1].ID = "b5n"
	snapshot.Aviation.Carriers[0] = carrier
	target := strikeTarget{fleet: game.FleetGroup{FleetID: "TF58.1", Coord: "2759", ContactLevel: 4}}
	if strategy.marianasJapanStrikeRangeAllows(snapshot, carrier.Aircraft[1], 9, target) {
		t.Fatal("B5N实际半径10、保留2 hex后不应参加9 hex普通远程波")
	}
	if !strategy.marianasJapanStrikeRangeAllows(snapshot, carrier.Aircraft[0], 9, target) {
		t.Fatal("同队的B6N应能独立参加9 hex远程波")
	}
	if got := strategy.marianasJapanFleetRadius(snapshot, "TG4", false); got != 8 {
		t.Fatalf("TG4近岛机动半径应由B5N决定为8，实际%d", got)
	}
	if got := strategy.marianasJapanFleetRadius(snapshot, "TG4", true); got != 13 {
		t.Fatalf("TG4远程B6N半径应为13，实际%d", got)
	}
}

func TestMarianasHistoricalJapanCounterstrikeAndWithdrawal(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasHistoricalJapanSnapshot()
	addMarianasCarrierFleet(snapshot, "TG3", "2050", 8, 0)
	setHistoricalJapanAircraft(snapshot, 0, 23, "ready")
	addCarrierContact(snapshot, "TF58.1", "2058")
	memory := marianasHistoricalJapanMemory()
	strategy.updateMarianasHistoricalJapanOperation(snapshot, memory)
	intent := strategy.newMarianasHistoricalJapanCarrierIntent(snapshot, memory, snapshot.OwnFleets()[0], MovementIntent{})
	if memory.MarianasHistoricalJapan.Phase != "counterstrike" || intent.Kind == movementWithdraw {
		t.Fatalf("8个就绪攻击算子遇到8 hex美军航母应准备反击，phase=%+v intent=%+v", memory.MarianasHistoricalJapan, intent)
	}
	setHistoricalJapanAircraft(snapshot, 0, 23, "hangar")
	strategy.updateMarianasHistoricalJapanOperation(snapshot, memory)
	intent = strategy.newMarianasHistoricalJapanCarrierIntent(snapshot, memory, snapshot.OwnFleets()[0], MovementIntent{})
	if intent.Kind != movementWithdraw {
		t.Fatalf("尚未集结的打击波进入双方射程时应侧向脱离，实际%+v", intent)
	}
}

func TestMarianasHistoricalJapanBreakthroughSplitsMainAndTG4Targets(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasHistoricalJapanSnapshot()
	addMarianasCarrierFleet(snapshot, "TG3", "2750", 12, 0)
	setHistoricalJapanAircraft(snapshot, 0, 23, "ready")
	addCarrierContact(snapshot, "TF58.1", "2758")
	addHistoricalJapanTransport(snapshot, "2763")
	snapshot.Airfields = []game.Airfield{{ID: "af-b-saipan", Faction: "B", Coord: "2763", Type: game.AirfieldLarge, Runways: 4, Strength: 20}}
	snapshot.EnemyShoreSupplies["2763"] = 32
	memory := marianasHistoricalJapanMemory()
	strategy.updateMarianasHistoricalJapanOperation(snapshot, memory)
	if memory.MarianasHistoricalJapan.Phase != "breakthrough" || memory.MarianasHistoricalJapan.TargetFleetID != "TF58.1" {
		t.Fatalf("危机岛应由掩护航母触发破封：%+v", memory.MarianasHistoricalJapan)
	}
	intent := strategy.newMarianasHistoricalJapanCarrierIntent(snapshot, memory, snapshot.OwnFleets()[0], MovementIntent{})
	if intent.Kind == movementWithdraw {
		t.Fatalf("破封时不得因美军进入8 hex而后撤：%+v", intent)
	}
	aircraft := marianasJapanAvailableCarrierAircraft(snapshot, "TG3")
	mainTarget, _ := strategy.selectStrikeTargetForRole(snapshot, "2750", aircraft, "main")
	objectiveTarget, _ := strategy.selectStrikeTargetForRole(snapshot, "2750", aircraft, "objective")
	if mainTarget.fleetID() != "TF58.1" {
		t.Fatalf("主力应攻击破封航母，实际%+v", mainTarget)
	}
	if objectiveTarget.fleetID() != "TRN-TEST" {
		t.Fatalf("近岛部队应攻击危机岛运输队，实际%+v", objectiveTarget)
	}
}

func TestMarianasHistoricalJapanStrikeMassThreshold(t *testing.T) {
	strategy := marianasStrategy(t)
	newSnapshot := func(perFleet int) (*Snapshot, *Memory) {
		snapshot := marianasHistoricalJapanSnapshot()
		addMarianasCarrierFleet(snapshot, "TG2", "1850", perFleet, 0)
		addMarianasCarrierFleet(snapshot, "TG3", "2052", perFleet, 0)
		setHistoricalJapanAircraft(snapshot, 0, 23, "ready")
		setHistoricalJapanAircraft(snapshot, 1, 23, "ready")
		addCarrierContact(snapshot, "TF58.1", "2058")
		memory := marianasHistoricalJapanMemory()
		strategy.updateMarianasHistoricalJapanOperation(snapshot, memory)
		return snapshot, memory
	}
	snapshot, memory := newSnapshot(7)
	if orders := ordersOfType(strategy.planCarrierStrikes(snapshot, map[string]bool{}, memory), "LAUNCH_STRIKE"); len(orders) != 0 {
		t.Fatalf("合计14个攻击算子不够一个集中大编队，不应零星投入：%+v", orders)
	}
	snapshot, memory = newSnapshot(8)
	orders := ordersOfType(strategy.planCarrierStrikes(snapshot, map[string]bool{}, memory), "LAUNCH_STRIKE")
	if len(orders) != 1 || memory.StrikePlan == nil || memory.StrikePlan.TargetFleetID != "TF58.1" {
		t.Fatalf("合计16个远程攻击算子应建立TG2/TG3协同计划：%+v plan=%+v", orders, memory.StrikePlan)
	}
	for index := range snapshot.Aviation.Carriers[0].Aircraft {
		snapshot.Aviation.Carriers[0].Aircraft[index].TaskID = "first-wave"
	}
	snapshot.Turn++
	strategy.updateMarianasHistoricalJapanOperation(snapshot, memory)
	followup := ordersOfType(strategy.planCarrierStrikes(snapshot, map[string]bool{}, memory), "LAUNCH_STRIKE")
	if len(followup) != 1 || followup[0].TargetFleetID != "TF58.1" || !strings.HasPrefix(followup[0].AircraftIDs[0], "tg3-") {
		t.Fatalf("协同计划的后续波次必须按同一目标放飞：%+v", followup)
	}
}

func TestMarianasHistoricalJapanTG4OnlyAddsLongRangeAircraft(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasHistoricalJapanSnapshot()
	addMarianasCarrierFleet(snapshot, "TG3", "2050", 8, 0)
	setHistoricalJapanAircraft(snapshot, 0, 23, "ready")
	addMarianasCarrierFleet(snapshot, "TG4", "2051", 9, 0)
	for index := range snapshot.Aviation.Carriers[1].Aircraft {
		aircraft := &snapshot.Aviation.Carriers[1].Aircraft[index]
		aircraft.Status = "ready"
		aircraft.BaseRange = 16
		aircraft.ID = fmt.Sprintf("b5n-%d", index)
		if index < 3 {
			aircraft.BaseRange = 23
			aircraft.ID = fmt.Sprintf("b6n-%d", index)
		}
	}
	addCarrierContact(snapshot, "TF58.1", "2060")
	memory := marianasHistoricalJapanMemory()
	strategy.updateMarianasHistoricalJapanOperation(snapshot, memory)
	strategy.planCarrierStrikes(snapshot, map[string]bool{}, memory)
	for index := range snapshot.Aviation.Carriers[0].Aircraft {
		snapshot.Aviation.Carriers[0].Aircraft[index].TaskID = "first-wave"
	}
	snapshot.Turn++
	strategy.updateMarianasHistoricalJapanOperation(snapshot, memory)
	orders := ordersOfType(strategy.planCarrierStrikes(snapshot, map[string]bool{}, memory), "LAUNCH_STRIKE")
	foundTG4 := false
	for _, order := range orders {
		if len(order.AircraftIDs) == 0 || !strings.HasPrefix(order.AircraftIDs[0], "b6n-") && !strings.HasPrefix(order.AircraftIDs[0], "b5n-") {
			continue
		}
		foundTG4 = true
		if len(order.AircraftIDs) != 3 {
			t.Fatalf("TG4只应加入3个B6N，实际%+v", order.AircraftIDs)
		}
		for _, id := range order.AircraftIDs {
			if strings.HasPrefix(id, "b5n-") {
				t.Fatalf("B5N不应借B6N航程参加9 hex远程波：%+v", order.AircraftIDs)
			}
		}
	}
	if !foundTG4 {
		t.Fatalf("TG4的B6N应加入主力波，实际%+v", orders)
	}
}

func TestMarianasHistoricalJapanAirfieldEvacuation(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasHistoricalJapanSnapshot()
	snapshot.Airfields = []game.Airfield{
		{ID: "af-b-saipan", Faction: "B", Coord: "2763", Type: game.AirfieldLarge, Runways: 1, Strength: 5, MaxStrength: 20, HangarCapacity: 24},
		{ID: "af-b-yap", Faction: "B", Coord: "4245", Type: game.AirfieldMedium, Runways: 3, Strength: 15, MaxStrength: 15, HangarCapacity: 18},
	}
	snapshot.GroundAir = []game.AirfieldAirStatus{
		{UnitID: "af-b-saipan", Runways: 1, HangarUsed: 1, HangarCapacity: 24},
		{UnitID: "af-b-yap", Runways: 3, HangarUsed: 0, HangarCapacity: 18},
	}
	snapshot.GroundAircraft = []game.AirUnit{{AircraftState: game.AircraftState{ID: "af-b-saipan-a6m5-1", Faction: "B", Kind: "fighter", Status: "hangar", BaseRange: 21}, CarrierID: "af-b-saipan"}}
	addCarrierContact(snapshot, "TF58.1", "2755")
	orders := strategy.planMarianasHistoricalJapanTransfers(snapshot, map[string]bool{})
	if len(orders) != 1 || orders[0].Coord != "4245" {
		t.Fatalf("受损且只剩一条跑道的前线机场应提前撤往安全机场：%+v", orders)
	}
	snapshot.Airfields[0].Runways = 0
	snapshot.GroundAir[0].Runways = 0
	if orders := strategy.planMarianasHistoricalJapanTransfers(snapshot, map[string]bool{}); len(orders) != 0 {
		t.Fatalf("无跑道机场已经不能转场，不应产生必被拒绝的命令：%+v", orders)
	}
}

func TestMarianasHistoricalJapanDoesNotAffectFictionalScenario(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	memory := marianasHistoricalJapanMemory()
	strategy.updateMarianasHistoricalJapanOperation(snapshot, memory)
	if memory.MarianasHistoricalJapan != nil {
		t.Fatal("架空马里亚纳不应进入历史剧本专用状态机")
	}
}

func TestMarianasHistoricalJapanMainWithoutLongRangeAttackersWithdraws(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasHistoricalJapanSnapshot()
	addMarianasCarrierFleet(snapshot, "TG3", "2050", 4, 0)
	setHistoricalJapanAircraft(snapshot, 0, 9, "ready")
	addCarrierContact(snapshot, "TF58.1", "2070")
	memory := marianasHistoricalJapanMemory()
	strategy.updateMarianasHistoricalJapanOperation(snapshot, memory)
	intent := strategy.newMarianasHistoricalJapanCarrierIntent(snapshot, memory, snapshot.OwnFleets()[0], MovementIntent{})
	if intent.Kind != movementWithdraw {
		t.Fatalf("远程攻击机耗尽后不应继续接近美军航母：%+v", intent)
	}
}

func TestMarianasHistoricalJapanStagesMainStrikeBeforeContact(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasHistoricalJapanSnapshot()
	addMarianasCarrierFleet(snapshot, "TG3", "2050", 4, 0)
	setHistoricalJapanAircraft(snapshot, 0, 23, "hangar")
	memory := marianasHistoricalJapanMemory()
	strategy.updateMarianasHistoricalJapanOperation(snapshot, memory)
	orders := ordersOfType(strategy.planCarrierStrikes(snapshot, map[string]bool{}, memory), "LAUNCH_STRIKE")
	if len(orders) != 1 || len(orders[0].AircraftIDs) != 4 || orders[0].Coord != "" || orders[0].TargetFleetID != "" {
		t.Fatalf("未发现目标时应只建立机库准备任务，不盲飞：%+v", orders)
	}
}

func TestMarianasHistoricalJapanDoesNotBombEmptyOwnAirfield(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasHistoricalJapanSnapshot()
	addMarianasCarrierFleet(snapshot, "TG3", "2050", 8, 0)
	setHistoricalJapanAircraft(snapshot, 0, 23, "ready")
	snapshot.Airfields = []game.Airfield{{ID: "af-b-saipan", Faction: "B", Coord: "2763", Type: game.AirfieldLarge, Runways: 4, Strength: 20}}
	addCarrierContact(snapshot, "TF58.1", "2058")
	target, ok := strategy.selectStrikeTargetForRole(snapshot, "2050", marianasJapanAvailableCarrierAircraft(snapshot, "TG3"), "main")
	if !ok || target.fleetID() != "TF58.1" {
		t.Fatalf("无滩头物资的己方机场不能成为攻击目标：%+v", target)
	}
}

func TestMarianasHistoricalJapanCarrierAvoidsSurfaceBlockade(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasHistoricalJapanSnapshot()
	addMarianasCarrierFleet(snapshot, "TG3", "2050", 8, 0)
	setHistoricalJapanAircraft(snapshot, 0, 23, "ready")
	snapshot.Fleets = append(snapshot.Fleets, game.FleetGroup{ID: "TF58.7", FleetID: "TF58.7", Faction: "A", Coord: "2056", ContactLevel: 4, ContactCapitals: []string{"battleship"}})
	memory := marianasHistoricalJapanMemory()
	strategy.updateMarianasHistoricalJapanOperation(snapshot, memory)
	intent := strategy.newMarianasHistoricalJapanCarrierIntent(snapshot, memory, snapshot.OwnFleets()[0], MovementIntent{})
	if intent.Destination == "2056" || game.Distance(intent.Destination, "2056") < 6 {
		t.Fatalf("航母不应直接撞入水面封锁线：%+v", intent)
	}
}

func TestMarianasHistoricalJapanUSFullScenarioMatchup(t *testing.T) {
	scenario, gameMap, catalog, err := game.LoadScenario("../../content", "_marianas_historical")
	if err != nil {
		t.Fatalf("加载历史马里亚纳剧本失败：%v", err)
	}
	for _, seed := range []uint64{42, 101, 2026} {
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) {
			state, err := game.NewState(scenario, gameMap, catalog, seed)
			if err != nil {
				t.Fatal(err)
			}
			usBot, err := NewStrategy("marianas_us")
			if err != nil {
				t.Fatal(err)
			}
			jpBot := marianasStrategy(t)
			usMem := marianasHistoricalJapanMemory()
			jpMem := marianasHistoricalJapanMemory()
			for _, side := range []struct {
				faction string
				bot     *HeuristicStrategy
				memory  *Memory
			}{{"A", usBot, usMem}, {"B", jpBot, jpMem}} {
				for _, order := range side.bot.Plan(snapshotFromEngineState(state, side.faction), side.memory) {
					if err := applyBotOrderInSim(&state, side.faction, order); err != nil {
						t.Fatalf("部署命令被拒：%+v -> %v", order, err)
					}
				}
			}
			game.StartBattle(&state)
			usRejected, jpRejected := 0, 0
			jpStrikes, jpTransfers := 0, 0
			phases := map[string]int{}
			maxSupplies := map[string]int{}
			completed := map[string]bool{}
			for step := 0; step < 360 && state.Outcome == nil; step++ {
				usSnapshot := snapshotFromEngineState(state, "A")
				for _, order := range usBot.Plan(usSnapshot, usMem) {
					if err := applyBotOrderInSim(&state, "A", order); err != nil {
						usRejected++
						if usRejected <= 3 {
							t.Logf("回合%d美军命令被拒：%+v -> %v", state.Turn, order, err)
						}
					}
				}
				jpSnapshot := snapshotFromEngineState(state, "B")
				for coord, supplies := range jpSnapshot.EnemyShoreSupplies {
					maxSupplies[coord] = maxInt(maxSupplies[coord], supplies)
					if supplies >= 40 {
						completed[coord] = true
					}
				}
				for _, order := range jpBot.Plan(jpSnapshot, jpMem) {
					switch order.Type {
					case "LAUNCH_STRIKE":
						jpStrikes++
					case "LAUNCH_TRANSFER":
						jpTransfers++
					}
					if err := applyBotOrderInSim(&state, "B", order); err != nil {
						jpRejected++
						if jpRejected <= 5 {
							t.Logf("回合%d日军命令被拒：%+v -> %v", state.Turn, order, err)
						}
					}
				}
				if jpMem.MarianasHistoricalJapan != nil {
					phases[jpMem.MarianasHistoricalJapan.Phase]++
				}
				game.ResolveOrders(&state, nil)
				state.Turn++
			}
			scores := game.VictoryPoints(state)
			transportSurvivors := map[string]int{}
			for _, unit := range state.Units {
				if unit.Faction == "A" && unit.Type == "TRS" && unit.Strength > 0 {
					transportSurvivors[unit.FleetID]++
				}
			}
			finalSupplies := snapshotFromEngineState(state, "B").EnemyShoreSupplies
			usCarriers, jpCarriers := 0, 0
			for _, unit := range state.Units {
				if !game.IsCarrier(unit) || unit.Strength <= 0 {
					continue
				}
				if unit.Faction == "A" {
					usCarriers++
				} else {
					jpCarriers++
				}
			}
			t.Logf("历史马里亚纳 seed=%d turn=%d outcome=%+v VP(A=%.1f,B=%.1f) 最高投送=%v 当前投送=%v 曾完成=%v 运输船存活=%v 存活航母(A=%d,B=%d) 日军phase=%v strike=%d transfer=%d 拒绝(A=%d,B=%d)",
				seed, state.Turn, state.Outcome, scores["A"], scores["B"], maxSupplies, finalSupplies, completed, transportSurvivors, usCarriers, jpCarriers, phases, jpStrikes, jpTransfers, usRejected, jpRejected)
			if usRejected > 0 || jpRejected > 0 {
				t.Fatalf("整局存在被拒绝命令：美军%d，日军%d", usRejected, jpRejected)
			}
		})
	}
}
