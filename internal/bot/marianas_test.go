package bot

import (
	"fmt"
	"strings"
	"testing"

	"generalquarters/internal/game"
	"generalquarters/internal/gqcli"
)

func marianasStrategy(t *testing.T) *HeuristicStrategy {
	t.Helper()
	strategy, err := NewStrategy("marianas_japan")
	if err != nil {
		t.Fatal(err)
	}
	return strategy
}

func marianasSnapshot() *Snapshot {
	return &Snapshot{
		Summary: Summary{
			Turn: 30, Phase: game.PhaseBattle, Scenario: Scenario{ID: "_marianas"}, You: gqcli.Player{Faction: "B"},
			Objectives: []game.Objective{
				{ID: "landing-saipan", Kind: game.ObjectiveSupplies, Faction: "A", Coord: "2763", Value: 40},
				{ID: "landing-tinian", Kind: game.ObjectiveSupplies, Faction: "A", Coord: "2863", Value: 40},
				{ID: "landing-guam", Kind: game.ObjectiveSupplies, Faction: "A", Coord: "3162", Value: 40},
			},
		},
		Map:                game.MapDefinition{Rows: 60, Cols: 89},
		Clock:              &Clock{ServiceOpen: true, LaunchOpen: true, NightInTurns: -1},
		EnemyShoreSupplies: map[string]int{},
	}
}

func addMarianasCarrierFleet(snapshot *Snapshot, fleetID, coord string, bombers, fighters int) game.CarrierAirStatus {
	faction := snapshot.Faction()
	carrierID := strings.ToLower(fleetID) + "-cv"
	carrier := game.Unit{ID: carrierID, Type: "CV", FleetID: fleetID, Faction: faction, Coord: coord}
	snapshot.Fleets = append(snapshot.Fleets, game.FleetGroup{ID: carrierID, FleetID: fleetID, Faction: faction, Coord: coord, Members: []game.Unit{carrier}, MoveKnots: 25})
	status := game.CarrierAirStatus{UnitID: carrierID, Faction: faction, DeckLength: 8, DeckCapacity: 8}
	for index := 0; index < bombers; index++ {
		status.Aircraft = append(status.Aircraft, game.AirUnit{AircraftState: game.AircraftState{ID: fmt.Sprintf("%s-d-%02d", fleetID, index), Faction: faction, Kind: "dive_bomber", Status: "hangar", BaseRange: 40, AntiShip: 4, AntiGround: 4}, CarrierID: carrierID})
	}
	for index := 0; index < fighters; index++ {
		status.Aircraft = append(status.Aircraft, game.AirUnit{AircraftState: game.AircraftState{ID: fmt.Sprintf("%s-f-%02d", fleetID, index), Faction: faction, Kind: "fighter", Status: "hangar", BaseRange: 26, BombCapable: true}, CarrierID: carrierID})
	}
	snapshot.Aviation.Carriers = append(snapshot.Aviation.Carriers, status)
	return status
}

func addCarrierContact(snapshot *Snapshot, id, coord string) {
	snapshot.Fleets = append(snapshot.Fleets, game.FleetGroup{ID: id, FleetID: id, Faction: game.OppositeFaction(snapshot.Faction()), Coord: coord, ContactLevel: 4, ContactCapitals: []string{"carrier"}, ContactSize: "large"})
}

func setMarianasAircraftRange(snapshot *Snapshot, baseRange int) {
	for carrierIndex := range snapshot.Aviation.Carriers {
		for aircraftIndex := range snapshot.Aviation.Carriers[carrierIndex].Aircraft {
			snapshot.Aviation.Carriers[carrierIndex].Aircraft[aircraftIndex].BaseRange = baseRange
		}
	}
}

func ordersOfType(orders []game.Order, kind string) []game.Order {
	result := []game.Order{}
	for _, order := range orders {
		if order.Type == kind {
			result = append(result, order)
		}
	}
	return result
}

func TestMarianasDeploymentUsesTwoAxes(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	snapshot.Phase = game.PhaseDeploy
	for _, fleetID := range []string{"TG1", "TG2", "TG3", "TG4", "TG5"} {
		snapshot.Fleets = append(snapshot.Fleets, game.FleetGroup{ID: strings.ToLower(fleetID) + "-cv", FleetID: fleetID, Faction: "B", LegalMoves: []string{"1023", "1123", "4221", "4321", "4421"}})
	}
	orders := strategy.planDeployment(snapshot)
	got := map[string]string{}
	for _, order := range orders {
		got[order.UnitID] = order.Coord
	}
	for _, fleetID := range []string{"TG2", "TG3"} {
		unitID := strings.ToLower(fleetID) + "-cv"
		if got[unitID] != "1023" && got[unitID] != "1123" {
			t.Fatalf("%s 应部署到北路，实际 %s", fleetID, got[unitID])
		}
	}
	for _, fleetID := range []string{"TG1", "TG4", "TG5"} {
		unitID := strings.ToLower(fleetID) + "-cv"
		if got[unitID] != "4221" && got[unitID] != "4321" && got[unitID] != "4421" {
			t.Fatalf("%s 应部署到南路，实际 %s", fleetID, got[unitID])
		}
	}
}

func TestMarianasCarrierClearsOwnBeachSupplies(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	status := addMarianasCarrierFleet(snapshot, "TG1", "2760", 3, 0)
	for index := range status.Aircraft {
		status.Aircraft[index].Status = "ready"
	}
	snapshot.Aviation.Carriers[0] = status
	snapshot.Airfields = []game.Airfield{{ID: "saipan", Faction: "B", Coord: "2763", Type: game.AirfieldLarge, Runways: 4, Strength: 20}}
	snapshot.EnemyShoreSupplies["2763"] = 40
	addCarrierContact(snapshot, "TF58.1", "1050")
	orders := ordersOfType(strategy.planStrikes(snapshot, map[string]bool{}), "LAUNCH_STRIKE")
	if len(orders) != 1 || orders[0].Coord != "2763" || orders[0].TargetFleetID != "" {
		t.Fatalf("舰载机应优先清滩：%+v", orders)
	}
	if len(orders[0].AircraftIDs) != 3 {
		t.Fatalf("清滩应使用当前可起飞的算子：%+v", orders[0])
	}
}

func TestMarianasJapanTargetPriority(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	addCarrierContact(snapshot, "US-CVE", "3155")
	snapshot.Fleets = append(snapshot.Fleets,
		game.FleetGroup{ID: "US-BB", FleetID: "US-BB", Faction: "A", Coord: "3156", ContactLevel: 4, ContactCapitals: []string{"battleship"}},
		game.FleetGroup{ID: "US-DD", FleetID: "US-DD", Faction: "A", Coord: "3157", ContactLevel: 4},
	)
	target, ok := strategy.selectStrikeTargetForRole(snapshot, "3150", nil, "objective")
	if !ok || target.fleetID() != "US-CVE" {
		t.Fatalf("护航航母应与舰队航母一样优先于战列舰和其他舰队：%+v", target)
	}
	snapshot.Fleets[0].ContactCapitals = nil
	target, _ = strategy.selectStrikeTargetForRole(snapshot, "3150", nil, "objective")
	if target.fleetID() != "US-BB" {
		t.Fatalf("没有航母时应优先攻击战列舰：%+v", target)
	}
	snapshot.Fleets = snapshot.Fleets[2:]
	target, _ = strategy.selectStrikeTargetForRole(snapshot, "3150", nil, "objective")
	if target.fleetID() != "US-DD" {
		t.Fatalf("没有航母和战列舰时才应选择其他舰队：%+v", target)
	}
	snapshot.Airfields = []game.Airfield{{ID: "beach", Faction: "B", Coord: "3162", Type: game.AirfieldLarge, Runways: 4, Strength: 20}}
	snapshot.EnemyShoreSupplies["3162"] = 40
	addCarrierContact(snapshot, "US-CV", "3155")
	target, _ = strategy.selectStrikeTargetForRole(snapshot, "3150", nil, "main")
	if !target.supplyClearance || target.coord() != "3162" {
		t.Fatalf("射程内滩头必须优先于所有航母：%+v", target)
	}
}

func TestMarianasMainStrikeCoordinatesAnyAvailableMass(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	addMarianasCarrierFleet(snapshot, "TG2", "1850", 4, 0)
	addMarianasCarrierFleet(snapshot, "TG3", "2052", 4, 0)
	addCarrierContact(snapshot, "TF58.1", "2058")
	initial := ordersOfType(strategy.planStrikes(snapshot, map[string]bool{}), "LAUNCH_STRIKE")
	if len(initial) != 2 || len(initial[0].AircraftIDs) != 4 || len(initial[1].AircraftIDs) != 4 {
		t.Fatalf("合计8个攻击算子也应按实际窗口协同出击：%+v", initial)
	}
	snapshot = marianasSnapshot()
	addMarianasCarrierFleet(snapshot, "TG2", "1850", 6, 0)
	addMarianasCarrierFleet(snapshot, "TG3", "2052", 6, 0)
	addCarrierContact(snapshot, "TF58.1", "2058")
	orders := ordersOfType(strategy.planStrikes(snapshot, map[string]bool{}), "LAUNCH_STRIKE")
	if len(orders) != 2 {
		t.Fatalf("合计12个攻击算子应由两队协同出击：%+v", orders)
	}
	for _, order := range orders {
		if order.TargetFleetID != "TF58.1" || len(order.AircraftIDs) != 6 {
			t.Fatalf("集中空袭的目标或兵力错误：%+v", order)
		}
	}
}

func TestMarianasCarrierOutranksTransport(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	addMarianasCarrierFleet(snapshot, "TG4", "3150", 6, 0)
	addCarrierContact(snapshot, "TF58.1", "3155")
	snapshot.Fleets = append(snapshot.Fleets, game.FleetGroup{ID: "TRN", FleetID: "TRN", Faction: "A", Coord: "3162", ContactLevel: 4, Members: []game.Unit{{Type: "TRS", Card: game.ShipCard{Cargo: 6}}}})
	orders := ordersOfType(strategy.planStrikes(snapshot, map[string]bool{}), "LAUNCH_STRIKE")
	if len(orders) != 1 || orders[0].TargetFleetID != "TF58.1" {
		t.Fatalf("没有射程内滩头时，航母应优先于运输队：%+v", orders)
	}
}

func TestMarianasMainStrikeRequiresFreshContact(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	addMarianasCarrierFleet(snapshot, "TG2", "1850", 12, 0)
	addCarrierContact(snapshot, "TF58.1", "1858")
	snapshot.Fleets[1].ContactLevel = 2
	if orders := strategy.planStrikes(snapshot, map[string]bool{}); len(orders) != 0 {
		t.Fatalf("二级情报不应触发主力空袭：%+v", orders)
	}
	snapshot.Fleets[1].ContactLevel = 3
	snapshot.Fleets[1].ContactStaleTurns = 2
	if orders := strategy.planStrikes(snapshot, map[string]bool{}); len(orders) != 0 {
		t.Fatalf("过时报点不应触发主力空袭：%+v", orders)
	}
}

func TestMarianasWaveStartsInHangarAndCountsDeckBatches(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	status := addMarianasCarrierFleet(snapshot, "TG2", "1850", 12, 0)
	status.DeckLength = 4
	for index := 0; index < 6; index++ {
		status.Aircraft[index].Status = "ready"
	}
	snapshot.Aviation.Carriers[0] = status
	addCarrierContact(snapshot, "TF58.1", "1858")
	orders := ordersOfType(strategy.planStrikes(snapshot, map[string]bool{}), "LAUNCH_STRIKE")
	if len(orders) != 1 || len(orders[0].AircraftIDs) != 6 {
		t.Fatalf("应先以6个机库算子建立大编队：%+v", orders)
	}
	for _, id := range orders[0].AircraftIDs {
		aircraft := status.Aircraft[0]
		for _, candidate := range status.Aircraft {
			if candidate.ID == id {
				aircraft = candidate
			}
		}
		if aircraft.Status != "hangar" {
			t.Fatalf("仍有整备算子时不应让待发小队先行离场：%s", id)
		}
	}
	snapshot.Clock.NightInTurns = 10
	if strategy.waveNightSafe(snapshot, 2, nil, orders[0].AircraftIDs) {
		t.Fatal("12架规模的编队按4架甲板分批后，不应忽略额外放飞回合")
	}
}

func TestMarianasFourHeadwindCarriersLaunchThirtySix(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	fleet := game.FleetGroup{ID: "tg2-cv-0", FleetID: "TG2", Faction: "B", Coord: "1850", MoveKnots: 25}
	for carrierIndex := 0; carrierIndex < 4; carrierIndex++ {
		carrierID := fmt.Sprintf("tg2-cv-%d", carrierIndex)
		fleet.Members = append(fleet.Members, game.Unit{ID: carrierID, Type: "CV", FleetID: "TG2", Faction: "B", Coord: "1850"})
		carrier := game.CarrierAirStatus{
			UnitID: carrierID, Faction: "B", DeckLength: 9, DeckCapacity: 8,
			Elevators: []game.AircraftElevator{{ID: carrierID + "-e1", Capacity: 2, Status: "idle"}, {ID: carrierID + "-e2", Capacity: 2, Status: "idle"}, {ID: carrierID + "-e3", Capacity: 2, Status: "idle"}},
		}
		for aircraftIndex := 0; aircraftIndex < 9; aircraftIndex++ {
			carrier.Aircraft = append(carrier.Aircraft, game.AirUnit{AircraftState: game.AircraftState{ID: fmt.Sprintf("%s-d-%d", carrierID, aircraftIndex), Faction: "B", Kind: "dive_bomber", Status: "ready", BaseRange: 40, AntiShip: 4, AntiGround: 4}, CarrierID: carrierID})
		}
		snapshot.Aviation.Carriers = append(snapshot.Aviation.Carriers, carrier)
	}
	snapshot.Fleets = []game.FleetGroup{fleet}
	addCarrierContact(snapshot, "TF58.1", "1858")
	orders := ordersOfType(strategy.planStrikes(snapshot, map[string]bool{}), "LAUNCH_STRIKE")
	if len(orders) != 1 || len(orders[0].AircraftIDs) != 36 {
		t.Fatalf("四艘8甲板航母逆风应在一个窗口放飞36算子：%+v", orders)
	}
	if extra := carrierWaveExtraTurns(snapshot, nil, orders[0].AircraftIDs); extra != 0 {
		t.Fatalf("每艘恰好9个待发算子不应产生额外批次：%d", extra)
	}
	for carrierIndex := range snapshot.Aviation.Carriers {
		for aircraftIndex := range snapshot.Aviation.Carriers[carrierIndex].Aircraft {
			snapshot.Aviation.Carriers[carrierIndex].Aircraft[aircraftIndex].Status = "hangar"
		}
	}
	if extra := carrierWaveExtraTurns(snapshot, nil, orders[0].AircraftIDs); extra != 2 {
		t.Fatalf("每艘9个机库算子用2/2/2升降机应分两批并增加2回合：%d", extra)
	}
	for carrierIndex := range snapshot.Aviation.Carriers {
		snapshot.Aviation.Carriers[carrierIndex].Elevators[0].Status = "damaged"
	}
	if extra := carrierWaveExtraTurns(snapshot, nil, orders[0].AircraftIDs); extra != 4 {
		t.Fatalf("每艘损坏一部2算子升降机后，9算子应分三批并增加4回合：%d", extra)
	}
}

func TestMarianasReadyWaveRespectsRemainingDeckCapacity(t *testing.T) {
	snapshot := marianasSnapshot()
	status := addMarianasCarrierFleet(snapshot, "TG2", "1850", 6, 0)
	status.DeckLength = 4
	status.LaunchUsed = 2
	for index := range status.Aircraft {
		status.Aircraft[index].Status = "ready"
	}
	snapshot.Aviation.Carriers[0] = status
	ids := carrierIDs(status.Aircraft)
	got := capReadyLaunch(snapshot, "ready", ids)
	if len(got) != 2 {
		t.Fatalf("甲板4、本回合已放飞2时只能再放2，实际 %d", len(got))
	}
	status.LaunchUsed = 0
	snapshot.Aviation.Carriers[0] = status
	snapshot.pendingLaunch = map[string]int{status.UnitID: 2}
	got = capReadyLaunch(snapshot, "ready", ids)
	if len(got) != 2 {
		t.Fatalf("CAP已预定2个起飞位时也只能再放2，实际 %d", len(got))
	}
}

func TestMarianasMaintainsCAPAndArmsStrikeFighters(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	addMarianasCarrierFleet(snapshot, "TG2", "1850", 12, 4)
	snapshot.Fleets[0].Members = append(snapshot.Fleets[0].Members, game.Unit{ID: "tg2-scout", Type: "CA", FleetID: "TG2", Faction: "B", Coord: "1850"})
	snapshot.Aviation.Carriers = append(snapshot.Aviation.Carriers, game.CarrierAirStatus{UnitID: "tg2-scout", Aircraft: []game.AirUnit{
		{AircraftState: game.AircraftState{ID: "tg2-e13a-1", Faction: "B", Kind: "recon", Status: "hangar", BaseRange: 16, Seaplane: true}, CarrierID: "tg2-scout"},
		{AircraftState: game.AircraftState{ID: "tg2-e13a-2", Faction: "B", Kind: "recon", Status: "hangar", BaseRange: 16, Seaplane: true}, CarrierID: "tg2-scout"},
	}})
	addCarrierContact(snapshot, "TF58.1", "1858")
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	orders := strategy.Plan(snapshot, memory)
	caps := ordersOfType(orders, "LAUNCH_CAP")
	loadouts := ordersOfType(orders, "SET_LOADOUT")
	strikes := ordersOfType(orders, "LAUNCH_STRIKE")
	if len(caps) != 1 || len(caps[0].AircraftIDs) != 1 || caps[0].AircraftIDs[0] != "TG2-f-00" {
		t.Fatalf("CAP 分两批轮换，首批只放飞一半，剩下的战斗机留给下一批：%+v", orders)
	}
	for index, order := range orders {
		if order.Type == "LAUNCH_CAP" && (orders[index+1].Type != "SET_AIR_CYCLE" || orders[index+1].Cycle) {
			t.Fatalf("轮换的 CAP 由 Bot 掌握放飞时机，必须关闭自动循环：%+v", orders[index:index+2])
		}
	}
	if len(loadouts) != 1 || loadouts[0].Loadout != string(game.LoadoutBombTank) || len(loadouts[0].AircraftIDs) != 10 {
		t.Fatalf("对舰攻击机和剩余护航战斗机应统一挂炸弹副油箱：%+v", orders)
	}
	if len(strikes) != 1 || len(strikes[0].AircraftIDs) != 10 {
		t.Fatalf("双扇面侦察分出4个攻击算子后，剩余8个攻击算子和2个护航算子应组成大波次：%+v", strikes)
	}
	strikeIndex, loadoutIndex := -1, -1
	for index, order := range orders {
		if order.Type == "LAUNCH_STRIKE" {
			strikeIndex = index
		}
		if order.Type == "SET_LOADOUT" {
			loadoutIndex = index
		}
	}
	if strikeIndex < 0 || loadoutIndex < strikeIndex {
		t.Fatalf("机库算子必须先加入同一任务再换挂载，实际顺序：%+v", orders)
	}
}

func TestMarianasReadyStrikeDoesNotRearmDuringAssignment(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	status := addMarianasCarrierFleet(snapshot, "TG2", "1850", 12, 4)
	status.DeckLength = 30
	for index := range status.Aircraft {
		status.Aircraft[index].Status = "ready"
	}
	snapshot.Aviation.Carriers[0] = status
	addCarrierContact(snapshot, "TF58.1", "1858")
	orders := strategy.planStrikes(snapshot, map[string]bool{})
	if len(ordersOfType(orders, "LAUNCH_STRIKE")) != 1 {
		t.Fatalf("待发大波次未能建立：%+v", orders)
	}
	if got := ordersOfType(orders, "SET_LOADOUT"); len(got) != 0 {
		t.Fatalf("待发飞机不应在同批分配前临时换弹：%+v", got)
	}
}

func TestBotStrikeLoadoutUsesAvailableWeapons(t *testing.T) {
	options := []game.LoadoutOption{{ID: game.LoadoutTank}, {ID: game.LoadoutTorpedoTank}, {ID: game.LoadoutBombTank}}
	torpedo := game.AirUnit{AircraftState: game.AircraftState{Kind: "torpedo_bomber", TorpedoCapable: true, BaseRange: 20}, LoadoutOptions: options}
	if loadout, ok := botStrikeLoadout(torpedo, game.StrikeTargetShip); !ok || loadout != game.LoadoutTorpedoTank {
		t.Fatalf("鱼雷机对舰应从实际选项选择鱼雷：%s", loadout)
	}
	if loadout, ok := botStrikeLoadout(torpedo, game.StrikeTargetAir); !ok || loadout != game.LoadoutBombTank {
		t.Fatalf("鱼雷机对地应换炸弹：%s", loadout)
	}
	level := game.AirUnit{AircraftState: game.AircraftState{Kind: "level_bomber", TorpedoCapable: true, BaseRange: 20}, LoadoutOptions: options}
	if loadout, ok := botStrikeLoadout(level, game.StrikeTargetShip); !ok || loadout != game.LoadoutBombTank {
		t.Fatalf("水平轰炸机即使有鱼雷选项也应默认挂炸弹：%s", loadout)
	}
	unarmed := game.AirUnit{AircraftState: game.AircraftState{Kind: "level_bomber", BaseRange: 20}, LoadoutOptions: []game.LoadoutOption{{ID: game.LoadoutTank}}}
	if _, ok := botStrikeLoadout(unarmed, game.StrikeTargetShip); ok || rangeAllows(unarmed, 1, game.StrikeTargetShip) {
		t.Fatal("只有副油箱的攻击机不应被当作可出击攻击算子")
	}
}

func TestMarianasRetargetToBeachRearmsTorpedoBomber(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	carrier := addMarianasCarrierFleet(snapshot, "TG2", "1850", 3, 0)
	torpedo := game.AirUnit{AircraftState: game.AircraftState{ID: "TG2-t-00", Faction: "B", Kind: "torpedo_bomber", Status: "deck", TaskID: "strike-existing", BaseRange: 40, AntiShip: 4, AntiGround: 2, TorpedoCapable: true, Loadout: game.LoadoutTorpedoTank, TargetCoord: "1858", TargetFleetID: "TF58.1"}, CarrierID: carrier.UnitID}
	carrier.Aircraft = append(carrier.Aircraft, torpedo)
	snapshot.Aviation.Carriers[0] = carrier
	snapshot.Aviation.Tasks = []game.AirTask{{ID: "strike-existing", FleetID: "TG2", Kind: "attack", TargetCoord: "1858", Aircraft: []game.AirUnit{torpedo}}}
	addCarrierContact(snapshot, "TF58.1", "1858")
	snapshot.Airfields = []game.Airfield{{ID: "beach", Faction: "B", Coord: "1859", Type: game.AirfieldLarge, Runways: 4, Strength: 20}}
	snapshot.EnemyShoreSupplies["1859"] = 40
	orders := strategy.planStrikes(snapshot, map[string]bool{})
	targetIndex, rearmIndex := -1, -1
	for index, order := range orders {
		if order.Type == "SET_STRIKE_TARGET" {
			targetIndex = index
		}
		if order.Type == "SET_LOADOUT" && order.Loadout == string(game.LoadoutBombTank) {
			for _, id := range order.AircraftIDs {
				if id == torpedo.ID {
					rearmIndex = index
				}
			}
		}
	}
	if targetIndex < 0 || rearmIndex < targetIndex {
		t.Fatalf("鱼雷机改打滩头后应先改目标再换炸弹并重新整备：%+v", orders)
	}
}

func TestMarianasSeaplaneReconContinuesAtNight(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	snapshot.Clock = &Clock{Night: true, ServiceOpen: false, NightInTurns: 0}
	snapshot.Airfields = []game.Airfield{{ID: "seaplane", Faction: "B", Coord: "2663", Type: game.AirfieldSeaplane, Runways: 3}}
	snapshot.GroundAir = []game.AirfieldAirStatus{{UnitID: "seaplane", Faction: "B", Coord: "2663", Type: game.AirfieldSeaplane, Runways: 3}}
	snapshot.GroundAircraft = []game.AirUnit{
		{AircraftState: game.AircraftState{ID: "h8k", Faction: "B", Kind: "recon", Status: "hangar", Seaplane: true, BaseRange: 49}, CarrierID: "seaplane"},
		{AircraftState: game.AircraftState{ID: "g4m", Faction: "B", Kind: "level_bomber", Status: "hangar", BaseRange: 40}, CarrierID: "seaplane"},
	}
	unit := game.Unit{ID: "ship-scout", Type: "CA", FleetID: "TG2", Faction: "B", Coord: "1850"}
	snapshot.Fleets = append(snapshot.Fleets, game.FleetGroup{ID: unit.ID, FleetID: "TG2", Faction: "B", Coord: "1850", Members: []game.Unit{unit}})
	snapshot.Aviation.Carriers = append(snapshot.Aviation.Carriers, game.CarrierAirStatus{UnitID: unit.ID, Aircraft: []game.AirUnit{{AircraftState: game.AircraftState{ID: "ship-e13a", Faction: "B", Kind: "recon", Status: "hangar", Seaplane: true, BaseRange: 14}, CarrierID: unit.ID}}})
	orders := strategy.planRecon(snapshot, &Memory{Contacts: map[string]ContactMemory{}}, map[string]bool{})
	if len(orders) != 1 || len(orders[0].AircraftIDs) != 1 || orders[0].AircraftIDs[0] != "h8k" {
		t.Fatalf("夜间应继续水上飞机侦察：%+v", orders)
	}
}

func TestMarianasJapanApproachesBeachWhileAvoidingCarriers(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	status := addMarianasCarrierFleet(snapshot, "TG3", "2050", 12, 0)
	for index := range status.Aircraft {
		status.Aircraft[index].BaseRange = 23
	}
	snapshot.Aviation.Carriers[0] = status
	addCarrierContact(snapshot, "TF58.1", "2062")
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	fleet := snapshot.OwnFleets()[0]
	intent := strategy.newMarianasMovementIntent(snapshot, memory, fleet, 0, true, MovementIntent{})
	if intent.Kind == "withdraw" || game.Distance(intent.Destination, "2763") >= game.Distance(fleet.Coord, "2763") {
		t.Fatalf("安全距离外应向可覆盖滩头的位置推进：%+v", intent)
	}
	snapshot.Fleets[0].Coord = "2054"
	snapshot.Fleets[0].Members[0].Coord = "2054"
	fleet = snapshot.OwnFleets()[0]
	intent = strategy.newMarianasMovementIntent(snapshot, memory, fleet, 0, true, intent)
	if intent.Kind != "withdraw" || game.Distance(intent.Destination, "2062") <= 8 {
		t.Fatalf("进入美军航母威胁范围后应主动撤离：%+v", intent)
	}
}

func TestMarianasReconUsesTwoAttackAircraftPerSector(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	addMarianasCarrierFleet(snapshot, "TG2", "1850", 4, 0)
	for index := 0; index < 12; index++ {
		id := fmt.Sprintf("recon-%02d", index)
		snapshot.Aviation.Tasks = append(snapshot.Aviation.Tasks, game.AirTask{ID: id, FleetID: id, Kind: "recon", Aircraft: []game.AirUnit{{AircraftState: game.AircraftState{ID: id, Kind: "recon"}}}})
	}
	orders := strategy.planRecon(snapshot, &Memory{Contacts: map[string]ContactMemory{}}, map[string]bool{})
	if len(orders) != 2 {
		t.Fatalf("每个舰队应组织两个攻击机侦察扇面，实际%+v", orders)
	}
	for _, order := range orders {
		if len(order.AircraftIDs) != 2 || !strings.Contains(order.AircraftIDs[0], "-d-") || order.SectorWidth != 120 {
			t.Fatalf("每个扇面应有2个攻击机算子和120度宽度：%+v", order)
		}
	}
	if orders[0].Heading == orders[1].Heading {
		t.Fatalf("两个侦察扇面不能同向：%+v", orders)
	}
}

func TestMarianasReconFansOutBySource(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	memory := &Memory{Contacts: map[string]ContactMemory{}}
	left := strategy.marianasReconHeading(snapshot, memory, reconGroup{fleetID: "TG2", coord: "1850"})
	right := strategy.marianasReconHeading(snapshot, memory, reconGroup{fleetID: "TG3", coord: "1850"})
	if left == "" || right == "" || left == right {
		t.Fatalf("两个主攻群不应重复搜索同一扇面：%s / %s", left, right)
	}
}

func TestMarianasObjectiveThresholdEstimate(t *testing.T) {
	snapshot := marianasSnapshot()
	snapshot.EnemyShoreSupplies["2763"] = 24
	members := []game.Unit{}
	for index := 0; index < 12; index++ {
		members = append(members, game.Unit{Type: "TRS", Card: game.ShipCard{Cargo: 6}})
	}
	snapshot.Fleets = []game.FleetGroup{{FleetID: "TRN", Faction: "A", Coord: "2763", ContactLevel: 4, Members: members}}
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	memory.Update(snapshot)
	got := objectiveThresholdTurn(snapshot, memory, snapshot.Objectives[0])
	if got != snapshot.Turn+12 {
		t.Fatalf("24点物资、12艘运输船还需两轮卸载，预计回合错误：%d", got)
	}
	updateObjectiveEstimates(snapshot, memory)
	if snapshot.objectiveETAs["landing-saipan"] != got {
		t.Fatalf("倒计时没有接入战役目标状态：%v", snapshot.objectiveETAs)
	}
}

func TestMarianasSurfaceWaitsForNightAndUsesCover(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	snapshot.Clock.NightInTurns = 30
	addMarianasCarrierFleet(snapshot, "TG4", "3452", 0, 4)
	snapshot.Fleets = append(snapshot.Fleets,
		game.FleetGroup{ID: "bb", FleetID: "TG5", Faction: "B", Coord: "3357", MoveKnots: 23, Members: []game.Unit{{ID: "bb", Type: "BB", FleetID: "TG5", Faction: "B", Coord: "3357"}}},
		game.FleetGroup{ID: "TRN", FleetID: "TRN", Faction: "A", Coord: "3162", ContactLevel: 4, Members: []game.Unit{{Type: "TRS", Card: game.ShipCard{Cargo: 6}}}},
	)
	fleet := snapshot.OwnFleets()[1]
	snapshot.EnemyShoreSupplies["3162"] = 40
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	intent := strategy.newMarianasMovementIntent(snapshot, memory, fleet, 0, false, MovementIntent{})
	if intent.Kind != "day_screen" || intent.Destination == "3162" {
		t.Fatalf("白天提前到达时应留在掩护区：%+v", intent)
	}
	memory.Movements["TG5"] = intent
	orders := strategy.planSurfaceCover(snapshot, memory, map[string]bool{})
	if len(orders) != 2 || orders[0].Type != "LAUNCH_COVER" || orders[0].Coord != "3357" || !orders[1].Cycle {
		t.Fatalf("白天应为栗田安排循环空中掩护：%+v", orders)
	}
	snapshot.Clock.NightInTurns = 1
	intent = strategy.newMarianasMovementIntent(snapshot, memory, fleet, 0, false, intent)
	if intent.Kind != "night_flank" || intent.Destination == "3162" || len(intent.Waypoints) != 1 || intent.Waypoints[0] != "3162" {
		t.Fatalf("入夜窗口成熟后应经侧翼航路点突入滩头：%+v", intent)
	}
}

func TestMarianasMainGroupsFlankFromOppositeSides(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	addMarianasCarrierFleet(snapshot, "TG2", "1850", 12, 0)
	addMarianasCarrierFleet(snapshot, "TG3", "3450", 12, 0)
	setMarianasAircraftRange(snapshot, 12)
	addCarrierContact(snapshot, "TF58.1", "2460")
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	fleets := snapshot.OwnFleets()
	left := strategy.newMarianasMovementIntent(snapshot, memory, fleets[0], 0, true, MovementIntent{})
	right := strategy.newMarianasMovementIntent(snapshot, memory, fleets[1], 1, true, MovementIntent{})
	if left.Kind != "flank" || left.RouteGoal != "2763" || right.Kind != "flank" || right.RouteGoal != "3162" || len(left.Waypoints) != 1 || len(right.Waypoints) != 1 {
		t.Fatalf("主力航母群应生成通往各自滩头覆盖圈的两段侧翼航线：%+v / %+v", left, right)
	}
	leftSide := flankSide(fleets[0].Coord, "2763", left.Waypoints[0])
	rightSide := flankSide(fleets[1].Coord, "3162", right.Waypoints[0])
	if leftSide != -1 || rightSide != 1 {
		t.Fatalf("TG2/TG3应从南北两侧接敌，实际 %d / %d：%+v / %+v", leftSide, rightSide, left, right)
	}
}

func TestMarianasFlankRoutePersistsAndAdvances(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	addMarianasCarrierFleet(snapshot, "TG2", "1850", 12, 0)
	setMarianasAircraftRange(snapshot, 12)
	addCarrierContact(snapshot, "TF58.1", "2460")
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	memory.Update(snapshot)
	orders := strategy.planMovement(snapshot, memory)
	if len(orders) != 1 {
		t.Fatalf("应设置第一段侧翼航线：%+v", orders)
	}
	first := memory.Movements["TG2"]
	snapshot.Fleets[0].Destination = first.Destination
	snapshot.Turn += 6
	if orders := strategy.planMovement(snapshot, memory); len(orders) != 0 {
		t.Fatalf("常规重规划不应打断已承诺的侧翼航线：%+v", orders)
	}
	if got := memory.Movements["TG2"]; got.Destination != first.Destination || got.RouteGoal != first.RouteGoal {
		t.Fatalf("侧翼航线在途中被改变：%+v → %+v", first, got)
	}
	snapshot.Fleets[0].Coord = first.Destination
	snapshot.Fleets[0].Members[0].Coord = first.Destination
	snapshot.Fleets[0].Destination = ""
	orders = strategy.planMovement(snapshot, memory)
	if len(orders) != 1 || orders[0].Coord != first.Waypoints[0] {
		t.Fatalf("抵达侧向航路点后应接续最终待机点：原路线%+v，当前%+v，命令%+v", first, memory.Movements["TG2"], orders)
	}
	if got := memory.Movements["TG2"]; len(got.Waypoints) != 0 || got.RouteUntil != snapshot.Turn+12 {
		t.Fatalf("已接续的航路点不应重复执行，且下一段应获得新的机动窗口：%+v", got)
	}
}

func TestMarianasFlankRouteAvoidsNewObstacle(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	addMarianasCarrierFleet(snapshot, "TG2", "1850", 12, 0)
	setMarianasAircraftRange(snapshot, 12)
	addCarrierContact(snapshot, "TF58.1", "2460")
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	fleet := snapshot.OwnFleets()[0]
	initial := strategy.newMarianasMovementIntent(snapshot, memory, fleet, 0, true, MovementIntent{})
	snapshot.Map.Cells = []game.MapCell{{Coord: initial.Destination, Terrain: "land"}}
	replanned := strategy.newMarianasMovementIntent(snapshot, memory, fleet, 0, true, MovementIntent{})
	if replanned.Kind != "flank" || replanned.Destination == initial.Destination {
		t.Fatalf("原航路点变成陆地后应选择其他侧翼通道：%+v → %+v", initial, replanned)
	}
	if !botCoordPassable(snapshot, replanned.Destination, true) || !botCoordPassable(snapshot, replanned.Waypoints[0], true) {
		t.Fatalf("侧翼航线不能经过不可通行地形：%+v", replanned)
	}
}

func TestMarianasFlankRouteAbortsForFreshCloseThreat(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	addMarianasCarrierFleet(snapshot, "TG2", "1850", 12, 0)
	setMarianasAircraftRange(snapshot, 12)
	addCarrierContact(snapshot, "TF58.1", "2460")
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	strategy.planMovement(snapshot, memory)
	if memory.Movements["TG2"].Kind != "flank" {
		t.Fatalf("测试前应已建立侧翼航线：%+v", memory.Movements["TG2"])
	}
	addCarrierContact(snapshot, "US-CV-CLOSE", "1851")
	memory.Update(snapshot)
	orders := strategy.planMovement(snapshot, memory)
	intent := memory.Movements["TG2"]
	if intent.Kind != "withdraw" || intent.RouteGoal != "" || len(orders) != 1 {
		t.Fatalf("新鲜近距离航母威胁应中断迂回并撤离：%+v，%+v", intent, orders)
	}
}

func TestMarianasFlankRouteAvoidsThreatenedSide(t *testing.T) {
	strategy := marianasStrategy(t)
	strategy.profile.OpposingStrikeRadius = 3
	snapshot := marianasSnapshot()
	addMarianasCarrierFleet(snapshot, "TG2", "1850", 12, 0)
	addCarrierContact(snapshot, "TF58.1", "2460")
	fleet := snapshot.OwnFleets()[0]
	contact := estimatedContact{id: "TF58.1", coord: "2460"}
	initial, ok := strategy.newCarrierFlankIntent(snapshot, fleet, 0, contact, 18, 11, 22)
	if !ok {
		t.Fatal("测试前应能建立侧翼航线")
	}
	addCarrierContact(snapshot, "US-AMBUSH", initial.Waypoints[0])
	replanned, ok := strategy.newCarrierFlankIntent(snapshot, fleet, 0, contact, 18, 11, 22)
	if !ok || replanned.Destination == initial.Destination {
		t.Fatalf("侧向航路点出现新鲜航母威胁后应换路：%+v → %+v", initial, replanned)
	}
	if strategy.carrierFlankThreatCost(snapshot, replanned.Destination) >= strategy.carrierFlankThreatCost(snapshot, initial.Destination) {
		t.Fatalf("新航线没有降低威胁暴露：%+v → %+v", initial, replanned)
	}
}

func TestMarianasSurfacePursuesNearbyMainCarrierBeforeBeachRoute(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	snapshot.Clock = &Clock{Time: "04:00", Night: true, LaunchStart: "05:30", TurnMinutes: 20, NightInTurns: 0}
	unit := game.Unit{ID: "bb", Type: "BB", FleetID: "TG5", Faction: "B", Coord: "3357"}
	fleet := game.FleetGroup{ID: "bb", FleetID: "TG5", Faction: "B", Coord: "3357", MoveKnots: 23, Members: []game.Unit{unit}}
	snapshot.Fleets = []game.FleetGroup{fleet}
	snapshot.EnemyShoreSupplies["3162"] = 40
	addCarrierContact(snapshot, "CVE3", "3357")
	addCarrierContact(snapshot, "TF58.1", "3358")
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{
		"TG5": {Kind: "night_flank", Destination: "3356", Waypoints: []string{"3162"}, RouteGoal: "3162", RouteUntil: snapshot.Turn + 10},
	}}
	orders := strategy.planMovement(snapshot, memory)
	if len(orders) != 1 || orders[0].Type != "SET_AUTO_NAV" || orders[0].Coord != "3358" {
		t.Fatalf("近距离主力航母应打断滩头航线并优先于护航航母：%+v", orders)
	}
	intent := memory.Movements["TG5"]
	if intent.Kind != "carrier_pursuit" || intent.TargetFleetID != "TF58.1" || intent.Destination != "3358" {
		t.Fatalf("追击意图错误：%+v", intent)
	}
	snapshot.Fleets[0].Destination = "3358"
	if orders := strategy.planMovement(snapshot, memory); len(orders) != 0 {
		t.Fatalf("已经朝目标航行时不应重复下令：%+v", orders)
	}
}

func TestMarianasSurfaceCarrierPursuitKeepsCover(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	addMarianasCarrierFleet(snapshot, "TG4", "3452", 0, 4)
	unit := game.Unit{ID: "bb", Type: "BB", FleetID: "TG5", Faction: "B", Coord: "3357"}
	snapshot.Fleets = append(snapshot.Fleets, game.FleetGroup{ID: "bb", FleetID: "TG5", Faction: "B", Coord: "3357", MoveKnots: 23, Members: []game.Unit{unit}})
	memory := &Memory{Movements: map[string]MovementIntent{"TG5": {Kind: "carrier_pursuit", Destination: "3358", TargetFleetID: "CVE3"}}}
	orders := strategy.planSurfaceCover(snapshot, memory, map[string]bool{})
	if len(orders) != 2 || orders[0].Type != "LAUNCH_COVER" || orders[0].Coord != "3357" || !orders[1].Cycle {
		t.Fatalf("近距离追击航母时应继续保持循环空中掩护：%+v", orders)
	}
}

func TestMarianasSurfaceCarrierPursuitRanges(t *testing.T) {
	tests := []struct {
		name    string
		id      string
		coord   string
		level   int
		stale   int
		pursuit bool
	}{
		{name: "main at one", id: "TF58.1", coord: "3358", level: 4, pursuit: true},
		{name: "main at two", id: "TF58.1", coord: "3359", level: 4},
		{name: "escort at two", id: "CVE3", coord: "3359", level: 4, pursuit: true},
		{name: "escort at three", id: "CVE3", coord: "3360", level: 4},
		{name: "stale main", id: "TF58.1", coord: "3358", level: 4, stale: 1},
		{name: "unidentified main", id: "TF58.1", coord: "3358", level: 2},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			snapshot := marianasSnapshot()
			unit := game.Unit{ID: "bb", Type: "BB", FleetID: "TG5", Faction: "B", Coord: "3357"}
			fleet := game.FleetGroup{ID: "bb", FleetID: "TG5", Faction: "B", Coord: "3357", MoveKnots: 23, Members: []game.Unit{unit}}
			snapshot.Fleets = []game.FleetGroup{fleet}
			addCarrierContact(snapshot, test.id, test.coord)
			snapshot.Fleets[1].ContactLevel = test.level
			snapshot.Fleets[1].ContactStaleTurns = test.stale
			intent, ok := nearbyCarrierPursuitIntent(snapshot, fleet)
			if ok != test.pursuit {
				t.Fatalf("追击判定=%v，期望%v：%+v", ok, test.pursuit, intent)
			}
			if ok && intent.TargetFleetID != test.id {
				t.Fatalf("追击目标错误：%+v", intent)
			}
		})
	}
}

func TestMarianasSurfaceNightIgnoresCarrierThreatAtBeach(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	snapshot.Clock = &Clock{Night: true, NightInTurns: 0}
	unit := game.Unit{ID: "bb", Type: "BB", FleetID: "TG5", Faction: "B", Coord: "3357"}
	fleet := game.FleetGroup{ID: "bb", FleetID: "TG5", Faction: "B", Coord: "3357", MoveKnots: 23, Members: []game.Unit{unit}}
	snapshot.Fleets = []game.FleetGroup{fleet}
	snapshot.EnemyShoreSupplies = map[string]int{"2763": 40, "2863": 48, "3162": 54}
	addCarrierContact(snapshot, "TF58.3", "3162")
	addCarrierContact(snapshot, "CVE3", "3163")
	intent := strategy.newMarianasMovementIntent(snapshot, &Memory{Contacts: map[string]ContactMemory{}}, fleet, 0, false, MovementIntent{})
	if intent.Kind != "night_flank" || intent.RouteGoal != "3162" || len(intent.Waypoints) != 1 || intent.Waypoints[0] != "3162" {
		t.Fatalf("夜间不应因滩头航母接触放弃突入：%+v", intent)
	}
}

func TestMarianasSurfaceNightKeepsLockedBeach(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	snapshot.Clock = &Clock{Night: true, NightInTurns: 0}
	unit := game.Unit{ID: "bb", Type: "BB", FleetID: "TG5", Faction: "B", Coord: "3258"}
	fleet := game.FleetGroup{ID: "bb", FleetID: "TG5", Faction: "B", Coord: "3258", MoveKnots: 23, Members: []game.Unit{unit}}
	snapshot.Fleets = []game.FleetGroup{fleet}
	snapshot.EnemyShoreSupplies = map[string]int{"2763": 40, "2863": 48, "3162": 75}
	addCarrierContact(snapshot, "TF58.1", "3050")
	previous := MovementIntent{Kind: "night_flank", Destination: "3160", Waypoints: []string{"2763"}, RouteGoal: "2763", RouteUntil: snapshot.Turn + 10}
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{"TG5": previous}}
	memory.Update(snapshot)
	strategy.planMovement(snapshot, memory)
	if continued := memory.Movements["TG5"]; continued.Kind != "night_flank" || continued.RouteGoal != "2763" {
		t.Fatalf("远处夜间航母接触不应中断栗田的滩头航线：%+v", continued)
	}
	previous.Destination = "3160"
	previous.Waypoints = []string{"2763"}
	intent := strategy.newMarianasMovementIntent(snapshot, memory, fleet, 0, false, previous)
	if intent.RouteGoal != "2763" || intent.Kind != "night_flank" {
		t.Fatalf("其他滩头物资增加不应让夜间编队换掉既定目标：%+v", intent)
	}
	previous = MovementIntent{Kind: "night_intercept", Destination: "2763", ReplanTurn: snapshot.Turn}
	intent = strategy.newMarianasMovementIntent(snapshot, memory, fleet, 0, false, previous)
	if intent.RouteGoal != "2763" && intent.Destination != "2763" {
		t.Fatalf("直航突入状态也应保留原滩头：%+v", intent)
	}
}

func TestMarianasSurfaceDayWithdrawsAwayFromNearestCarrier(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	snapshot.Clock = &Clock{Time: "10:00", LaunchStart: "05:30", TurnMinutes: 20, NightInTurns: 30, ServiceOpen: true, LaunchOpen: true}
	unit := game.Unit{ID: "bb", Type: "BB", FleetID: "TG5", Faction: "B", Coord: "3357"}
	fleet := game.FleetGroup{ID: "bb", FleetID: "TG5", Faction: "B", Coord: "3357", MoveKnots: 23, Members: []game.Unit{unit}}
	snapshot.Fleets = []game.FleetGroup{fleet}
	snapshot.EnemyShoreSupplies["3162"] = 40
	addCarrierContact(snapshot, "TF58.1", "3467")
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	memory.Update(snapshot)
	nightRoute := MovementIntent{Kind: "night_flank", Destination: "3258", Waypoints: []string{"3162"}, RouteGoal: "3162", RouteUntil: snapshot.Turn + 10}
	intent := strategy.newMarianasMovementIntent(snapshot, memory, fleet, 0, false, nightRoute)
	if intent.Kind == "night_flank" || intent.RouteGoal != "" {
		t.Fatalf("天亮后不得继续执行夜间突入路线：%+v", intent)
	}
	if intent.Kind != "day_withdraw" || game.Distance(intent.Destination, "3467") <= game.Distance(fleet.Coord, "3467") {
		t.Fatalf("白天应向最近已知美军航母的反方向撤离：%+v", intent)
	}
}

func TestMarianasSurfaceBelowThresholdMovesToNextBeach(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	snapshot.Clock = &Clock{Time: "01:00", Night: true, LaunchStart: "05:30", TurnMinutes: 20, NightInTurns: 0}
	unit := game.Unit{ID: "bb", Type: "BB", FleetID: "TG5", Faction: "B", Coord: "2758"}
	fleet := game.FleetGroup{ID: "bb", FleetID: "TG5", Faction: "B", Coord: "2758", MoveKnots: 23, Members: []game.Unit{unit}}
	snapshot.Fleets = []game.FleetGroup{fleet}
	snapshot.EnemyShoreSupplies = map[string]int{"2763": 39, "2863": 40, "3162": 20}
	previous := MovementIntent{Kind: "night_intercept", Destination: "2763", ReplanTurn: snapshot.Turn}
	activeRoute := MovementIntent{Kind: "night_flank", Destination: "2759", Waypoints: []string{"2763"}, RouteGoal: "2763", RouteUntil: snapshot.Turn + 10}
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{"TG5": activeRoute}}
	strategy.planMovement(snapshot, memory)
	intent := memory.Movements["TG5"]
	if intent.Kind != "night_flank" || intent.RouteGoal != "2863" {
		t.Fatalf("当前滩头低于40后应转向下一个仍需阻止投送的滩头：%+v", intent)
	}
	snapshot.EnemyShoreSupplies["2863"] = 39
	intent = strategy.newMarianasMovementIntent(snapshot, &Memory{Contacts: map[string]ContactMemory{}}, fleet, 0, false, previous)
	if intent.Kind != "night_withdraw" {
		t.Fatalf("所有滩头都低于40后应撤离待机而不是继续恋战：%+v", intent)
	}
}

func TestMarianasSurfaceWithdrawsBeforeDawn(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	snapshot.Clock = &Clock{Time: "03:40", Night: true, LaunchStart: "05:30", TurnMinutes: 20, NightInTurns: 0}
	unit := game.Unit{ID: "bb", Type: "BB", FleetID: "TG5", Faction: "B", Coord: "2764"}
	fleet := game.FleetGroup{ID: "bb", FleetID: "TG5", Faction: "B", Coord: "2764", MoveKnots: 23, Members: []game.Unit{unit}}
	snapshot.Fleets = []game.FleetGroup{fleet}
	snapshot.EnemyShoreSupplies["2763"] = 60
	addCarrierContact(snapshot, "TF58.1", "2768")
	previous := MovementIntent{Kind: "night_flank", Destination: "2765", Waypoints: []string{"2763"}, RouteGoal: "2763", RouteUntil: snapshot.Turn + 10}
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	memory.Update(snapshot)
	intent := strategy.newMarianasMovementIntent(snapshot, memory, fleet, 0, false, previous)
	if intent.Kind != "dawn_withdraw" || game.Distance(intent.Destination, "2768") <= game.Distance(fleet.Coord, "2768") {
		t.Fatalf("天快亮时应向已知航母反方向撤离：%+v", intent)
	}
	snapshot.Clock.Time = "01:00"
	intent = strategy.newMarianasMovementIntent(snapshot, memory, fleet, 0, false, previous)
	if intent.Kind == "dawn_withdraw" {
		t.Fatalf("距离天亮尚早时不应提前结束夜间行动：%+v", intent)
	}
}

func TestMarianasSurfaceOpeningAdvancesToIslandStaging(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	snapshot.Clock = &Clock{Time: "05:30", LaunchStart: "05:30", TurnMinutes: 20, NightInTurns: 43, ServiceOpen: true, LaunchOpen: true}
	unit := game.Unit{ID: "bb", Type: "BB", FleetID: "TG5", Faction: "B", Coord: "3825"}
	fleet := game.FleetGroup{ID: "bb", FleetID: "TG5", Faction: "B", Coord: "3825", MoveKnots: 23, Members: []game.Unit{unit}}
	snapshot.Fleets = []game.FleetGroup{fleet}
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	intent := strategy.newMarianasMovementIntent(snapshot, memory, fleet, 0, false, MovementIntent{})
	if intent.Kind != "day_screen" || game.Distance(intent.Destination, "3162") >= game.Distance(fleet.Coord, "3162") {
		t.Fatalf("开局没有近敌时应向岛链前进待机：%+v", intent)
	}
	_, originCol, _ := game.ParseCoord(fleet.Coord)
	_, destinationCol, _ := game.ParseCoord(intent.Destination)
	if destinationCol <= originCol {
		t.Fatalf("开局不应向西撤回出生方向：%s → %s", fleet.Coord, intent.Destination)
	}
	addCarrierContact(snapshot, "TF58.1", "1060")
	memory.Update(snapshot)
	intent = strategy.newMarianasMovementIntent(snapshot, memory, fleet, 0, false, intent)
	if intent.Kind == "day_withdraw" {
		t.Fatalf("远处航母接触不应触发开局逃离：%+v", intent)
	}
}

func TestMarianasSurfaceCarrierWithdrawBoundaryIsTwelveHex(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	snapshot.Clock = &Clock{Time: "10:00", LaunchStart: "05:30", TurnMinutes: 20, NightInTurns: 30, ServiceOpen: true, LaunchOpen: true}
	unit := game.Unit{ID: "bb", Type: "BB", FleetID: "TG5", Faction: "B", Coord: "3357"}
	fleet := game.FleetGroup{ID: "bb", FleetID: "TG5", Faction: "B", Coord: "3357", MoveKnots: 23, Members: []game.Unit{unit}}
	snapshot.Fleets = []game.FleetGroup{fleet}
	snapshot.EnemyShoreSupplies["3162"] = 40
	addCarrierContact(snapshot, "TF58.1", "3369")
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	memory.Update(snapshot)
	intent := strategy.newMarianasMovementIntent(snapshot, memory, fleet, 0, false, MovementIntent{})
	if intent.Kind == "day_withdraw" {
		t.Fatalf("距离正好12 hex时不应无条件撤离：%+v", intent)
	}
	snapshot.Fleets[1].Coord = "3368"
	memory.Update(snapshot)
	intent = strategy.newMarianasMovementIntent(snapshot, memory, fleet, 0, false, intent)
	if intent.Kind != "day_withdraw" {
		t.Fatalf("距离小于12 hex时才应触发白天撤离：%+v", intent)
	}
}

func TestMarianasSurfaceDoesNotFleeEscortCarriers(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	snapshot.Clock = &Clock{Time: "10:00", LaunchStart: "05:30", TurnMinutes: 20, NightInTurns: 30, ServiceOpen: true, LaunchOpen: true}
	unit := game.Unit{ID: "bb", Type: "BB", FleetID: "TG5", Faction: "B", Coord: "3357"}
	fleet := game.FleetGroup{ID: "bb", FleetID: "TG5", Faction: "B", Coord: "3357", MoveKnots: 23, Members: []game.Unit{unit}}
	snapshot.Fleets = []game.FleetGroup{fleet}
	snapshot.EnemyShoreSupplies["3162"] = 40
	addCarrierContact(snapshot, "TF58.3", "3457")
	addCarrierContact(snapshot, "CVE3", "3358")
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	memory.Update(snapshot)
	intent := strategy.newMarianasMovementIntent(snapshot, memory, fleet, 0, false, MovementIntent{})
	if intent.Kind == "day_withdraw" {
		t.Fatalf("TF58.3/CVE不应触发栗田撤离：%+v", intent)
	}
	if threat, ok := nearestKnownMainCarrierCoord(snapshot, memory, fleet.Coord); ok || threat != "" {
		t.Fatalf("护航航母不应进入主力威胁选择：%s", threat)
	}
}

func TestMarianasSurfaceApproachStartsAtSixteen(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	snapshot.Clock = &Clock{Time: "15:40", LaunchStart: "05:30", TurnMinutes: 20, NightInTurns: 12, ServiceOpen: true, LaunchOpen: true}
	unit := game.Unit{ID: "bb", Type: "BB", FleetID: "TG5", Faction: "B", Coord: "3357"}
	fleet := game.FleetGroup{ID: "bb", FleetID: "TG5", Faction: "B", Coord: "3357", MoveKnots: 23, Members: []game.Unit{unit}}
	snapshot.Fleets = []game.FleetGroup{fleet}
	snapshot.EnemyShoreSupplies["3162"] = 40
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	intent := strategy.newMarianasMovementIntent(snapshot, memory, fleet, 0, false, MovementIntent{})
	if intent.Kind != "day_screen" {
		t.Fatalf("16:00前应保持在岛链附近待机：%+v", intent)
	}
	snapshot.Clock.Time = "16:00"
	intent = strategy.newMarianasMovementIntent(snapshot, memory, fleet, 0, false, intent)
	if intent.Kind != "night_flank" || intent.RouteGoal != "3162" {
		t.Fatalf("16:00起应开始向目标岛屿迂回突进：%+v", intent)
	}
}

func TestMarianasJapanDelaysFasterGroupForCommonArrival(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	addMarianasCarrierFleet(snapshot, "TG2", "1854", 6, 0)
	ready := snapshot.Aviation.Carriers[0]
	for index := range ready.Aircraft {
		ready.Aircraft[index].Status = "ready"
	}
	snapshot.Aviation.Carriers[0] = ready
	addMarianasCarrierFleet(snapshot, "TG3", "2052", 6, 0)
	addCarrierContact(snapshot, "TF58.1", "2058")
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	orders := ordersOfType(strategy.planStrikesWithMemory(snapshot, map[string]bool{}, memory), "LAUNCH_STRIKE")
	if memory.StrikePlan == nil || memory.StrikePlan.ArriveTurn != 35 {
		t.Fatalf("共同抵达回合应为35：%+v", memory.StrikePlan)
	}
	if len(orders) != 1 || !strings.Contains(orders[0].AircraftIDs[0], "TG3") {
		t.Fatalf("机库中的TG3决定共同窗口，已待发的TG2应推迟：%+v", orders)
	}
	snapshot.Turn = 33
	for index := range snapshot.Aviation.Carriers[1].Aircraft {
		snapshot.Aviation.Carriers[1].Aircraft[index].Status = "ready"
	}
	orders = ordersOfType(strategy.planStrikesWithMemory(snapshot, map[string]bool{}, memory), "LAUNCH_STRIKE")
	if len(orders) != 2 {
		t.Fatalf("理论抵达窗口一致后两队应同时组织出击：%+v；计划%+v；距离TG2=%d/TG3=%d", orders, memory.StrikePlan, game.Distance("1854", "2058"), game.Distance("2052", "2058"))
	}
}

func TestMarianasJapanTargetMovementRecomputesArrival(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	addMarianasCarrierFleet(snapshot, "TG2", "1850", 6, 0)
	addMarianasCarrierFleet(snapshot, "TG3", "2052", 6, 0)
	addCarrierContact(snapshot, "TF58.1", "2058")
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	strategy.planStrikesWithMemory(snapshot, map[string]bool{}, memory)
	initial := *memory.StrikePlan
	snapshot.Turn++
	snapshot.Fleets[2].Coord = "2065"
	strategy.planStrikesWithMemory(snapshot, map[string]bool{}, memory)
	if memory.StrikePlan.TargetCoord != "2065" || memory.StrikePlan.ArriveTurn <= initial.ArriveTurn {
		t.Fatalf("目标机动后应按新坐标重新计算抵达窗口：%+v → %+v", initial, memory.StrikePlan)
	}
}
