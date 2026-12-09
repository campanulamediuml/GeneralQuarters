package bot

import (
	"fmt"
	"strings"
	"testing"

	"generalquarters/internal/game"
)

func marianasUSSnapshot() *Snapshot {
	snapshot := marianasSnapshot()
	snapshot.You.Faction = "A"
	return snapshot
}

func addMarianasTransport(snapshot *Snapshot, fleetID, coord string) {
	unit := game.Unit{ID: fleetID + "-ship", Type: "TRS", FleetID: fleetID, Faction: snapshot.Faction(), Coord: coord, Card: game.ShipCard{Cargo: 6}}
	snapshot.Fleets = append(snapshot.Fleets, game.FleetGroup{ID: unit.ID, FleetID: fleetID, Faction: snapshot.Faction(), Coord: coord, Members: []game.Unit{unit}, MoveKnots: 12})
}

func TestMarianasUSProfileAssignments(t *testing.T) {
	strategy, err := NewStrategy("marianas_us")
	if err != nil {
		t.Fatal(err)
	}
	for _, fleetID := range []string{"TF58.1", "TF58.2"} {
		if got := strategy.assignment(fleetID).Role; got != "main" {
			t.Fatalf("%s 应主动前出搜索，角色为 %s", fleetID, got)
		}
	}
	if got := strategy.assignment("TF58.3").Role; got != "beach_support" {
		t.Fatalf("TF58.3 应承担滩头支援，角色为 %s", got)
	}
	for _, fleetID := range []string{"CVE1", "CVE2", "CVE3", "CVE4"} {
		if got := strategy.assignment(fleetID).Role; got != "landing_support" {
			t.Fatalf("%s 应承担登陆掩护，角色为 %s", fleetID, got)
		}
	}
	if got := strategy.assignment("TF52").Role; got != "surface_patrol" {
		t.Fatalf("TF52 应巡逻岛链，角色为 %s", got)
	}
}

func TestMarianasUSReconUsesCVESquadronsAndTF52Seaplanes(t *testing.T) {
	strategy, err := NewStrategy("marianas_us")
	if err != nil {
		t.Fatal(err)
	}
	snapshot := marianasUSSnapshot()
	addMarianasCarrierFleet(snapshot, "CVE1", "2760", 8, 0)
	unit := game.Unit{ID: "tf52-bb", Type: "BB", FleetID: "TF52", Faction: "A", Coord: "2957"}
	snapshot.Fleets = append(snapshot.Fleets, game.FleetGroup{ID: unit.ID, FleetID: "TF52", Faction: "A", Coord: "2957", Members: []game.Unit{unit}})
	carrier := game.CarrierAirStatus{UnitID: unit.ID, Faction: "A"}
	for index := 0; index < 4; index++ {
		carrier.Aircraft = append(carrier.Aircraft, game.AirUnit{AircraftState: game.AircraftState{ID: fmt.Sprintf("tf52-soc-%d", index), Faction: "A", Kind: "recon", Status: "hangar", BaseRange: 8, Seaplane: true}, CarrierID: unit.ID})
	}
	snapshot.Aviation.Carriers = append(snapshot.Aviation.Carriers, carrier)
	orders := strategy.planRecon(snapshot, &Memory{Contacts: map[string]ContactMemory{}}, map[string]bool{})
	counts := map[string][]int{}
	headings := map[string][]string{}
	for _, order := range orders {
		if order.SectorWidth != 120 || len(order.AircraftIDs) == 0 {
			t.Fatalf("侦察任务宽度或兵力错误：%+v", order)
		}
		source := "CVE1"
		if strings.HasPrefix(order.AircraftIDs[0], "tf52-") {
			source = "TF52"
		}
		counts[source] = append(counts[source], len(order.AircraftIDs))
		headings[source] = append(headings[source], order.Heading)
	}
	for _, source := range []string{"CVE1", "TF52"} {
		if len(counts[source]) != 2 || counts[source][0] != 2 || counts[source][1] != 2 {
			t.Fatalf("%s 应有两路各2个算子的侦察：%+v", source, orders)
		}
		if headings[source][0] == headings[source][1] {
			t.Fatalf("%s 两路侦察不能同向：%+v", source, orders)
		}
	}
}

func TestMarianasUSTransportsUseDistinctObjectives(t *testing.T) {
	strategy, err := NewStrategy("marianas_us")
	if err != nil {
		t.Fatal(err)
	}
	snapshot := marianasUSSnapshot()
	for _, fleetID := range []string{"TRN1", "TRN2", "TRN3"} {
		addMarianasTransport(snapshot, fleetID, "2384")
	}
	orders := strategy.planMovement(snapshot, &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}})
	got := map[string]string{}
	for _, order := range orders {
		got[order.UnitID] = order.Coord
	}
	for fleetID, objective := range map[string]string{"TRN1": "2763", "TRN2": "2863", "TRN3": "3162"} {
		if got[fleetID+"-ship"] != objective {
			t.Fatalf("%s 应驶向 %s，实际 %s", fleetID, objective, got[fleetID+"-ship"])
		}
		if ordersOfType(orders, "SET_AUTO_NAV")[0].Engagement != "avoid" {
			t.Fatal("运输队必须保持避战")
		}
	}
}

func TestMarianasUSMainGroupsUseNorthSouthAxes(t *testing.T) {
	strategy, err := NewStrategy("marianas_us")
	if err != nil {
		t.Fatal(err)
	}
	snapshot := marianasUSSnapshot()
	addMarianasCarrierFleet(snapshot, "TF58.1", "1858", 6, 2)
	addMarianasCarrierFleet(snapshot, "TF58.2", "3258", 6, 2)
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	orders := strategy.planMovement(snapshot, memory)
	if len(orders) != 2 {
		t.Fatalf("两支主力舰队都应有前出航线：%+v", orders)
	}
	northRow, _, _ := game.ParseCoord(orders[0].Coord)
	southRow, _, _ := game.ParseCoord(orders[1].Coord)
	if northRow >= 20 || southRow <= 30 {
		t.Fatalf("主力舰队没有分成南北两路：%+v", orders)
	}
	left := strategy.marianasReconHeading(snapshot, memory, reconGroup{fleetID: "TF58.1", coord: "2384"})
	right := strategy.marianasReconHeading(snapshot, memory, reconGroup{fleetID: "TF58.2", coord: "2384"})
	if left == right {
		t.Fatalf("南北两路不应重复搜索同一方向：%s", left)
	}
}

func TestMarianasUSCVEStaysNearAssignedBeach(t *testing.T) {
	strategy, err := NewStrategy("marianas_us")
	if err != nil {
		t.Fatal(err)
	}
	snapshot := marianasUSSnapshot()
	addMarianasCarrierFleet(snapshot, "CVE1", "2755", 4, 2)
	addMarianasTransport(snapshot, "TRN1", "2760")
	addMarianasTransport(snapshot, "TRN2", "4560")
	fleet := snapshot.OwnFleets()[0]
	intent := strategy.newMarianasMovementIntent(snapshot, &Memory{Contacts: map[string]ContactMemory{}}, fleet, 0, true, MovementIntent{})
	if intent.Kind != "beach_support" {
		t.Fatalf("护航航母没有进入滩头支援状态：%+v", intent)
	}
	if game.Distance(intent.Destination, "2763") > 4 {
		t.Fatalf("CVE1 应留在塞班4 hex内，而不是追随运输队位置：%s", intent.Destination)
	}
}

func TestMarianasUSLandingSupportPrioritizesNearbyFleetOverAirfield(t *testing.T) {
	strategy, err := NewStrategy("marianas_us")
	if err != nil {
		t.Fatal(err)
	}
	snapshot := marianasUSSnapshot()
	addMarianasCarrierFleet(snapshot, "CVE1", "2760", 6, 0)
	snapshot.Airfields = []game.Airfield{{ID: "saipan", Faction: "B", Coord: "2763", Type: game.AirfieldLarge, Runways: 4, Strength: 20}}
	addCarrierContact(snapshot, "JP-CV", "2761")
	orders := ordersOfType(strategy.planStrikes(snapshot, map[string]bool{}), "LAUNCH_STRIKE")
	if len(orders) != 1 || orders[0].Coord != "2761" || orders[0].TargetFleetID != "JP-CV" {
		t.Fatalf("登陆掩护群应优先攻击近处水面舰队：%+v", orders)
	}
	snapshot.Fleets = snapshot.Fleets[:1]
	orders = ordersOfType(strategy.planStrikes(snapshot, map[string]bool{}), "LAUNCH_STRIKE")
	if len(orders) != 1 || orders[0].Coord != "2763" || orders[0].TargetFleetID != "" {
		t.Fatalf("没有近处舰队时才应压制岛屿机场：%+v", orders)
	}
}

func TestMarianasUSTF52PatrolsIslandLine(t *testing.T) {
	strategy, err := NewStrategy("marianas_us")
	if err != nil {
		t.Fatal(err)
	}
	snapshot := marianasUSSnapshot()
	unit := game.Unit{ID: "bb", Type: "BB", FleetID: "TF52", Faction: "A", Coord: "2957"}
	fleet := game.FleetGroup{ID: "bb", FleetID: "TF52", Faction: "A", Coord: "2957", MoveKnots: 19, Members: []game.Unit{unit}}
	snapshot.Fleets = []game.FleetGroup{fleet}
	intent := strategy.newMarianasMovementIntent(snapshot, &Memory{Contacts: map[string]ContactMemory{}}, fleet, 0, false, MovementIntent{})
	if intent.Kind != "patrol" || intent.Destination == "" {
		t.Fatalf("TF52 应保持岛链巡逻：%+v", intent)
	}
}

func TestMarianasCarrierMovementAvoidsSeaplaneBase(t *testing.T) {
	strategy, err := NewStrategy("marianas_us")
	if err != nil {
		t.Fatal(err)
	}
	snapshot := marianasUSSnapshot()
	status := addMarianasCarrierFleet(snapshot, "CVE3", "3157", 0, 2)
	fleet := snapshot.OwnFleets()[0]
	snapshot.Airfields = []game.Airfield{{ID: "apra", Faction: "B", Coord: "3161", Type: game.AirfieldSeaplane, Runways: 3}}
	destination := strategy.scoredMovementDestination(snapshot, fleet, MovementIntent{}, func(coord string) int {
		return game.Distance(coord, "3161")
	})
	if destination == "3161" {
		t.Fatalf("航母不应把水上飞机基地设为机动目的地：%s", destination)
	}
	if destination == "" {
		t.Fatalf("应保留其他合法深水机动点：%+v", status)
	}
}

func TestMarianasAirfieldSuppressionResumesAtMinusFive(t *testing.T) {
	strategy, err := NewStrategy("marianas_us")
	if err != nil {
		t.Fatal(err)
	}
	snapshot := marianasUSSnapshot()
	addMarianasCarrierFleet(snapshot, "CVE1", "2760", 4, 0)
	snapshot.Airfields = []game.Airfield{{ID: "saipan", Faction: "B", Coord: "2763", Type: game.AirfieldLarge, Strength: 0, MaxStrength: 15, Runways: 0}}
	for _, test := range []struct {
		strength int
		want     bool
	}{{strength: 0, want: true}, {strength: -5, want: true}, {strength: -6, want: false}, {strength: -5, want: true}} {
		snapshot.Airfields[0].Strength = test.strength
		_, ok := strategy.selectStrikeTargetForRole(snapshot, "2760", nil, "landing_support")
		if ok != test.want {
			t.Fatalf("岛屿生命值%d时目标可用=%v，期望%v", test.strength, ok, test.want)
		}
	}
}

func TestMarianasUSMainPrioritizesBattleshipsWithinSevenOfIsland(t *testing.T) {
	strategy, err := NewStrategy("marianas_us")
	if err != nil {
		t.Fatal(err)
	}
	snapshot := marianasUSSnapshot()
	addCarrierContact(snapshot, "JP-CV", "1023")
	snapshot.Fleets = append(snapshot.Fleets, game.FleetGroup{ID: "JP-BB", FleetID: "JP-BB", Faction: "B", Coord: "2063", ContactLevel: 4, ContactCapitals: []string{"battleship"}})
	target, ok := strategy.selectStrikeTargetForRole(snapshot, "2755", nil, "main")
	if !ok || target.fleetID() != "JP-BB" {
		t.Fatalf("距岛7 hex的战列舰舰队应优先于航母：%+v", target)
	}
	snapshot.Fleets[1].Coord = "1963"
	target, _ = strategy.selectStrikeTargetForRole(snapshot, "2755", nil, "main")
	if target.fleetID() != "JP-CV" {
		t.Fatalf("距离正好8 hex不满足小于8，应恢复航母优先：%+v", target)
	}
}

func TestMarianasUSAirborneStrikeRetargetsFleetWithoutRecallingReturning(t *testing.T) {
	strategy, err := NewStrategy("marianas_us")
	if err != nil {
		t.Fatal(err)
	}
	snapshot := marianasUSSnapshot()
	addMarianasCarrierFleet(snapshot, "TF58.1", "1453", 0, 0)
	aircraft := game.AirUnit{AircraftState: game.AircraftState{ID: "strike-db", Faction: "A", Kind: "dive_bomber", Status: "attack", Coord: "1453", OriginCoord: "1453", RemainingRange: 18, TargetCoord: "0552", TaskID: "strike"}}
	snapshot.Aviation.Tasks = []game.AirTask{{ID: "strike", FleetID: "TF58.1", Kind: "attack", AirborneCount: 1, CurrentCoord: "1453", TargetCoord: "0552", Aircraft: []game.AirUnit{aircraft}}}
	addCarrierContact(snapshot, "JP-CV", "1457")
	orders := strategy.planAirborneRetargets(snapshot)
	if len(orders) != 1 || orders[0].Type != "RETARGET_AIR" || orders[0].TargetFleetID != "JP-CV" || orders[0].Coord != "1457" {
		t.Fatalf("在途编队应改派到新鲜航母目标：%+v", orders)
	}
	snapshot.Aviation.Tasks[0].Aircraft[0].Returning = true
	if orders := strategy.planAirborneRetargets(snapshot); len(orders) != 0 {
		t.Fatalf("返航中的算子不得重新改派攻击：%+v", orders)
	}
	snapshot.Aviation.Tasks[0].Aircraft[0].Returning = false
	snapshot.RadioUsed = []string{"strike"}
	if orders := strategy.planAirborneRetargets(snapshot); len(orders) != 0 {
		t.Fatalf("本回合已经使用过无线电的编队不得重复改派：%+v", orders)
	}
}

func TestMarianasUSWaitingStrikeRetargetsWithoutNewAircraft(t *testing.T) {
	strategy, err := NewStrategy("marianas_us")
	if err != nil {
		t.Fatal(err)
	}
	snapshot := marianasUSSnapshot()
	carrier := addMarianasCarrierFleet(snapshot, "TF58.1", "1453", 0, 0)
	aircraft := game.AirUnit{AircraftState: game.AircraftState{ID: "waiting-db", Faction: "A", Kind: "dive_bomber", Status: "ready", TaskID: "strike", BaseRange: 18, AntiShip: 3, AntiGround: 1, BombCapable: true, Loadout: game.LoadoutBombTank, TargetCoord: "0552"}, CarrierID: carrier.UnitID}
	carrier.Aircraft = []game.AirUnit{aircraft}
	snapshot.Aviation.Carriers[0] = carrier
	snapshot.Aviation.Tasks = []game.AirTask{{ID: "strike", FleetID: "TF58.1", Kind: "attack", TargetCoord: "0552", Aircraft: []game.AirUnit{aircraft}}}
	addCarrierContact(snapshot, "JP-CV", "1457")
	orders := strategy.planCarrierStrikes(snapshot, map[string]bool{}, nil)
	if len(orders) != 1 || orders[0].Type != "SET_STRIKE_TARGET" || orders[0].TargetFleetID != "JP-CV" {
		t.Fatalf("没有新增算子时也应重新评估已有甲板编队目标：%+v", orders)
	}
}

func TestMarianasUSBeachSupportKeepsChosenPosition(t *testing.T) {
	strategy, err := NewStrategy("marianas_us")
	if err != nil {
		t.Fatal(err)
	}
	snapshot := marianasUSSnapshot()
	addMarianasCarrierFleet(snapshot, "TF58.3", "2462", 0, 0)
	fleet := snapshot.OwnFleets()[0]
	for _, destination := range []string{"2462", "2463"} {
		previous := MovementIntent{Kind: movementBeachSupport, Destination: destination, Objective: "2763"}
		intent := strategy.newMarianasMovementIntent(snapshot, &Memory{Contacts: map[string]ContactMemory{}}, fleet, 0, true, previous)
		if intent.Destination != destination {
			t.Fatalf("合法的滩头支援阵位不应在相邻格反复切换：%s → %s", destination, intent.Destination)
		}
	}
}

func TestMarianasStrikeRangeKeepsManeuverMargin(t *testing.T) {
	strategy := marianasStrategy(t)
	aircraft := game.AirUnit{AircraftState: game.AircraftState{Kind: "dive_bomber", BaseRange: 18, BombCapable: true}, LoadoutOptions: []game.LoadoutOption{{ID: game.LoadoutBombTank}}}
	loadout, _ := botStrikeLoadout(aircraft, game.StrikeTargetShip)
	radius := game.SortieRangeForTask(aircraft.BaseRange, loadout, "attack") / 2
	if !strategy.strikeRangeAllows(aircraft, radius-2, game.StrikeTargetShip) || strategy.strikeRangeAllows(aircraft, radius-1, game.StrikeTargetShip) {
		t.Fatalf("马里亚纳空袭应保留2 hex机动余量，半径%d", radius)
	}
}

func TestMarianasUSMainGroupsCoordinateStrike(t *testing.T) {
	strategy, err := NewStrategy("marianas_us")
	if err != nil {
		t.Fatal(err)
	}
	snapshot := marianasUSSnapshot()
	addMarianasCarrierFleet(snapshot, "TF58.1", "1455", 6, 0)
	addMarianasCarrierFleet(snapshot, "TF58.2", "3555", 6, 0)
	addCarrierContact(snapshot, "JP-CV", "2555")
	orders := ordersOfType(strategy.planStrikes(snapshot, map[string]bool{}), "LAUNCH_STRIKE")
	if len(orders) != 2 || orders[0].TargetFleetID != "JP-CV" || orders[1].TargetFleetID != "JP-CV" {
		t.Fatalf("两路主力应协同攻击同一日军航母接触：%+v", orders)
	}
}

func TestMarianasUSCVEDoesNotChaseCarrierContact(t *testing.T) {
	strategy, err := NewStrategy("marianas_us")
	if err != nil {
		t.Fatal(err)
	}
	snapshot := marianasUSSnapshot()
	addMarianasCarrierFleet(snapshot, "CVE1", "2759", 4, 2)
	addMarianasTransport(snapshot, "TRN1", "2763")
	addCarrierContact(snapshot, "JP-CV", "1023")
	fleet := snapshot.OwnFleets()[0]
	intent := strategy.newMarianasMovementIntent(snapshot, &Memory{Contacts: map[string]ContactMemory{}}, fleet, 0, true, MovementIntent{})
	if intent.Kind != "beach_support" || game.Distance(intent.Destination, "2763") > 4 {
		t.Fatalf("护航航母应留在登陆舰队附近，不应追杀远程日军航母：%+v", intent)
	}
}

func TestMarianasUSMainPursuesDetectedJapaneseFleet(t *testing.T) {
	strategy, err := NewStrategy("marianas_us")
	if err != nil {
		t.Fatal(err)
	}
	snapshot := marianasUSSnapshot()
	addMarianasCarrierFleet(snapshot, "TF58.1", "1455", 12, 2)
	addCarrierContact(snapshot, "JP-CV", "1023")
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	memory.Update(snapshot)
	fleet := snapshot.OwnFleets()[0]
	intent := strategy.newMarianasMovementIntent(snapshot, memory, fleet, 0, true, MovementIntent{})
	if intent.Kind != "approach" || game.Distance(intent.Destination, "1023") >= game.Distance(fleet.Coord, "1023") {
		t.Fatalf("TF58.1应主动追杀已侦察到的日军舰队：%+v", intent)
	}
}

func TestMarianasUSCVLStaysWithinFourOfSupportedBeach(t *testing.T) {
	strategy, err := NewStrategy("marianas_us")
	if err != nil {
		t.Fatal(err)
	}
	snapshot := marianasUSSnapshot()
	addMarianasCarrierFleet(snapshot, "TF58.3", "3158", 6, 2)
	addMarianasTransport(snapshot, "TRN3", "2384")
	addCarrierContact(snapshot, "JP-CV", "1023")
	fleet := snapshot.OwnFleets()[0]
	intent := strategy.newMarianasMovementIntent(snapshot, &Memory{Contacts: map[string]ContactMemory{}}, fleet, 0, true, MovementIntent{})
	if intent.Kind != "beach_support" || game.Distance(intent.Destination, "3162") > 4 {
		t.Fatalf("TF58.3应留在关岛滩头4 hex内，不应向西追击：%+v", intent)
	}
	addMarianasTransport(snapshot, "TRN1", "2763")
	intent = strategy.newMarianasMovementIntent(snapshot, &Memory{Contacts: map[string]ContactMemory{}}, fleet, 0, true, intent)
	if intent.Objective != "3162" || game.Distance(intent.Destination, "3162") > 4 {
		t.Fatalf("其他运输队移动不应让CVL切换既定支援岛：%+v", intent)
	}
}

func TestMarianasUSCloseSupportOnlyAttacksNearbyFleet(t *testing.T) {
	strategy, err := NewStrategy("marianas_us")
	if err != nil {
		t.Fatal(err)
	}
	snapshot := marianasUSSnapshot()
	addMarianasCarrierFleet(snapshot, "TF58.3", "3158", 6, 0)
	addCarrierContact(snapshot, "JP-FAR", "1050")
	addCarrierContact(snapshot, "JP-NEAR", "3162")
	orders := ordersOfType(strategy.planStrikes(snapshot, map[string]bool{}), "LAUNCH_STRIKE")
	if len(orders) != 1 || orders[0].TargetFleetID != "JP-NEAR" {
		t.Fatalf("滩头支援群只应攻击近距离靠近的舰队：%+v", orders)
	}
}
