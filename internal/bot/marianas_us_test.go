package bot

import (
	"encoding/json"
	"fmt"
	"os"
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

func TestMarianasUSMainGroupsScreenWesternApproach(t *testing.T) {
	strategy, err := NewStrategy("marianas_us")
	if err != nil {
		t.Fatal(err)
	}
	snapshot := marianasUSSnapshot()
	// 日军只从西南的 4221 出发，沿群岛西侧南下；三支主力分别到塞班西北、关岛正西、关岛以南。
	addMarianasCarrierFleet(snapshot, "TF58.1", "1580", 6, 2)
	addMarianasCarrierFleet(snapshot, "TF58.2", "2678", 6, 2)
	addMarianasCarrierFleet(snapshot, "TF58.4", "1680", 6, 2)
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	orders := ordersOfType(strategy.planMovement(snapshot, memory), "SET_AUTO_NAV")
	if len(orders) != 3 {
		t.Fatalf("三支主力舰队都应有前出航线：%+v", orders)
	}
	starts := map[string]string{"tf58.1-cv": "1580", "tf58.2-cv": "2678", "tf58.4-cv": "1680"}
	for _, order := range orders {
		area := strategy.assignment(strings.ToUpper(strings.TrimSuffix(order.UnitID, "-cv"))).Area
		start := starts[order.UnitID]
		row, col, _ := game.ParseCoord(order.Coord)
		startRow, startCol, _ := game.ParseCoord(start)
		if game.Distance(order.Coord, area) > game.Distance(start, area)-5 || col > startCol-5 || row < startRow-1 {
			t.Fatalf("%s 应驶向群岛西侧的 %s，实际 %s", order.UnitID, area, order.Coord)
		}
	}
	for fleetID, coord := range map[string]string{"TF58.1": "2353", "TF58.2": "3555", "TF58.4": "3250"} {
		heading := strategy.marianasReconHeading(snapshot, memory, reconGroup{fleetID: fleetID, coord: coord})
		switch heading {
		case "W", "SW", "NW", "S":
		default:
			t.Fatalf("%s 的侦察应朝日军来袭的西面，实际 %s", fleetID, heading)
		}
	}
	if strategy.assignment("TF58.1").Area == strategy.assignment("TF58.4").Area {
		t.Fatal("TF58.1 与 TF58.4 不应挤在同一个巡逻点")
	}
}

func TestMarianasUSMainHoldsBombersForApproachingCarriers(t *testing.T) {
	strategy, err := NewStrategy("marianas_us")
	if err != nil {
		t.Fatal(err)
	}
	snapshot := marianasUSSnapshot()
	addMarianasCarrierFleet(snapshot, "TF58.1", "2353", 6, 2)
	setMarianasAircraftRange(snapshot, 18)
	snapshot.Airfields = []game.Airfield{{ID: "saipan", Faction: "B", Coord: "2357", Type: game.AirfieldLarge, Strength: 0, MaxStrength: 15, Runways: 4}}
	radius := strategy.fleetStrikeRadius(snapshot, "TF58.1")
	if game.Distance("2353", "2357") > radius-2 || game.Distance("2353", "1448") <= radius-2 || game.Distance("2353", "1448") > radius+carrierHoldMargin {
		t.Fatal("测试坐标不符合“机场在打击范围内、航母接触在范围外但已逼近”的几何前提")
	}
	addCarrierContact(snapshot, "JP-CV", "1448")
	orders := ordersOfType(strategy.planStrikes(snapshot, map[string]bool{}), "LAUNCH_STRIKE")
	if len(orders) != 1 || orders[0].Coord != "" || orders[0].TargetFleetID != "" || len(orders[0].AircraftIDs) != 6 {
		t.Fatalf("航母接触逼近时应只编入准备打击编队，不派去压机场：%+v", orders)
	}
	armed := map[string]bool{}
	for _, order := range ordersOfType(strategy.planStrikes(snapshot, map[string]bool{}), "SET_LOADOUT") {
		for _, id := range order.AircraftIDs {
			armed[id] = true
		}
	}
	if len(armed) != len(orders[0].AircraftIDs) {
		t.Fatalf("待命编队应整备时挂好对舰挂载：%+v", armed)
	}

	snapshot.Fleets = snapshot.Fleets[:1]
	orders = ordersOfType(strategy.planStrikes(snapshot, map[string]bool{}), "LAUNCH_STRIKE")
	if len(orders) != 1 || orders[0].Coord != "2357" {
		t.Fatalf("没有航母接触时主力应照常压制机场：%+v", orders)
	}
	snapshot.Fleets = append(snapshot.Fleets, game.FleetGroup{ID: "JP-CV", FleetID: "JP-CV", Faction: "B", Coord: "1448", ContactLevel: 2, ContactCapitals: []string{"carrier"}, ContactSize: "large"})
	if orders = ordersOfType(strategy.planStrikes(snapshot, map[string]bool{}), "LAUNCH_STRIKE"); len(orders) != 1 || orders[0].Coord != "2357" {
		t.Fatalf("2 级情报不足以确认航母，不应扣住轰炸机：%+v", orders)
	}
	if game.Distance("2353", "1339") <= radius+carrierHoldMargin {
		t.Fatal("测试坐标不符合“航母接触远超打击范围”的几何前提")
	}
	snapshot.Fleets[1] = game.FleetGroup{ID: "JP-CV", FleetID: "JP-CV", Faction: "B", Coord: "1339", ContactLevel: 4, ContactCapitals: []string{"carrier"}, ContactSize: "large"}
	if orders = ordersOfType(strategy.planStrikes(snapshot, map[string]bool{}), "LAUNCH_STRIKE"); len(orders) != 1 || orders[0].Coord != "2357" {
		t.Fatalf("远超打击范围的航母接触还够不着，不应扣住轰炸机：%+v", orders)
	}
	snapshot.Fleets[1].Coord = "1950"
	if orders = ordersOfType(strategy.planStrikes(snapshot, map[string]bool{}), "LAUNCH_STRIKE"); len(orders) != 1 || orders[0].TargetFleetID != "JP-CV" {
		t.Fatalf("航母接触进入打击范围后应立即出击：%+v", orders)
	}
}

func TestMarianasUSCloseSupportStillSuppressesAirfieldNearCarrierContact(t *testing.T) {
	strategy, err := NewStrategy("marianas_us")
	if err != nil {
		t.Fatal(err)
	}
	snapshot := marianasUSSnapshot()
	addMarianasCarrierFleet(snapshot, "CVE1", "2353", 6, 2)
	setMarianasAircraftRange(snapshot, 18)
	snapshot.Airfields = []game.Airfield{{ID: "saipan", Faction: "B", Coord: "2357", Type: game.AirfieldLarge, Strength: 0, MaxStrength: 15, Runways: 4}}
	addCarrierContact(snapshot, "JP-CV", "1448")
	orders := ordersOfType(strategy.planStrikes(snapshot, map[string]bool{}), "LAUNCH_STRIKE")
	if len(orders) != 1 || orders[0].Coord != "2357" {
		t.Fatalf("压制岛屿是护航航母的本职，不受主力留手规则影响：%+v", orders)
	}
}

func TestMarianasUSStagedStrikeWaitsAndLaunchesWhenCarrierInRange(t *testing.T) {
	strategy, err := NewStrategy("marianas_us")
	if err != nil {
		t.Fatal(err)
	}
	snapshot := marianasUSSnapshot()
	carrier := addMarianasCarrierFleet(snapshot, "TF58.1", "2353", 0, 0)
	setMarianasAircraftRange(snapshot, 18)
	aircraft := []game.AirUnit{}
	for index := 0; index < 6; index++ {
		aircraft = append(aircraft, game.AirUnit{AircraftState: game.AircraftState{ID: fmt.Sprintf("TF58.1-d-%02d", index), Faction: "A", Kind: "dive_bomber", Status: "hangar", TaskID: "staged", BaseRange: 18, AntiShip: 3, AntiGround: 1, BombCapable: true, Loadout: game.LoadoutBombTank}, CarrierID: carrier.UnitID})
	}
	carrier.Aircraft = aircraft
	snapshot.Aviation.Carriers[0] = carrier
	snapshot.Aviation.Tasks = []game.AirTask{{ID: "staged", FleetID: "TF58.1", Kind: "attack", Aircraft: aircraft}}
	snapshot.Airfields = []game.Airfield{{ID: "saipan", Faction: "B", Coord: "2357", Type: game.AirfieldLarge, Strength: 0, MaxStrength: 15, Runways: 4}}
	addCarrierContact(snapshot, "JP-CV", "1448")
	if orders := strategy.planCarrierStrikes(snapshot, map[string]bool{}, nil); len(orders) != 0 {
		t.Fatalf("航母接触还在打击范围外时，待命编队应原地等待：%+v", orders)
	}
	snapshot.Fleets[1].Coord = "1950"
	orders := strategy.planCarrierStrikes(snapshot, map[string]bool{}, nil)
	if len(orders) != 1 || orders[0].Type != "SET_STRIKE_TARGET" || orders[0].TargetFleetID != "JP-CV" {
		t.Fatalf("待命编队应在航母进入范围的那一回合直接改目标出击：%+v", orders)
	}
	snapshot.Fleets[1].Coord = "1448"
	snapshot.Fleets[1].ContactStaleTurns = 3
	orders = strategy.planCarrierStrikes(snapshot, map[string]bool{}, nil)
	if len(orders) != 1 || orders[0].Type != "SET_STRIKE_TARGET" || orders[0].Coord != "2357" || orders[0].TargetFleetID != "" {
		t.Fatalf("航母接触丢失后，待命编队应转去压制够得着的机场：%+v", orders)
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
	screened := false
	_, destinationCol, _ := game.ParseCoord(intent.Destination)
	for _, island := range []string{"2763", "2863", "3162"} {
		_, islandCol, _ := game.ParseCoord(island)
		if distance := game.Distance(intent.Destination, island); distance >= 3 && distance <= 5 && destinationCol < islandCol {
			screened = true
		}
	}
	if !screened {
		t.Fatalf("战列舰大队应在登陆岛以西3到5 hex巡逻，而不是主力的远端巡逻点：%s", intent.Destination)
	}
	// 巡逻点会随回合在岛链上轮换，但始终不离岛链。
	for turn := 0; turn < 60; turn += 7 {
		snapshot.Turn = turn
		for index := 0; index < 6; index++ {
			waypoint := strategy.islandScreenWaypoint(snapshot, index)
			near := false
			_, col, _ := game.ParseCoord(waypoint)
			for _, island := range []string{"2763", "2863", "3162"} {
				_, islandCol, _ := game.ParseCoord(island)
				if distance := game.Distance(waypoint, island); distance >= 3 && distance <= 5 && col < islandCol {
					near = true
				}
			}
			if !near {
				t.Fatalf("第%d回合巡逻点 %s 不在岛链西侧3到5 hex", turn, waypoint)
			}
		}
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

func addSurfaceContact(snapshot *Snapshot, id, coord string) {
	snapshot.Fleets = append(snapshot.Fleets, game.FleetGroup{ID: id, FleetID: id, Faction: game.OppositeFaction(snapshot.Faction()), Coord: coord, ContactLevel: 4, ContactCapitals: []string{"battleship"}, ContactSize: "large"})
}

func supportSnapshot(t *testing.T, fleetID, coord string, bombers int) (*HeuristicStrategy, *Snapshot, game.FleetGroup) {
	t.Helper()
	strategy, err := NewStrategy("marianas_us")
	if err != nil {
		t.Fatal(err)
	}
	snapshot := marianasUSSnapshot()
	addMarianasCarrierFleet(snapshot, fleetID, coord, bombers, 2)
	addMarianasTransport(snapshot, "TRN1", "2763")
	return strategy, snapshot, snapshot.OwnFleets()[0]
}

func TestMarianasUSCVEWithdrawsFromSurfaceFleet(t *testing.T) {
	strategy, snapshot, fleet := supportSnapshot(t, "CVE1", "2465", 4)
	addSurfaceContact(snapshot, "JP-BB", "2864")
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{
		"CVE1": {Kind: movementBeachSupport, Destination: "2465", Objective: "2763", ReplanTurn: 40},
	}}
	intent := strategy.newMarianasMovementIntent(snapshot, memory, fleet, 0, true, memory.Movements["CVE1"])
	if intent.Kind != movementSupportWithdraw || intent.TargetFleetID != "JP-BB" {
		t.Fatalf("敌水面舰队进到6格内，护航航母群应后撤：%+v", intent)
	}
	if game.Distance(intent.Destination, "2864") <= game.Distance("2465", "2864") {
		t.Fatalf("后撤目的地没有拉开距离：%s", intent.Destination)
	}
	if game.Distance(intent.Destination, "2763") > supportLeash+2 {
		t.Fatalf("后撤不应跑出自己滩头太远：%s", intent.Destination)
	}
	// 常规重规划回合还没到，但威胁已经出现，当回合就要下发规避航线。
	orders := ordersOfType(strategy.planMovement(snapshot, memory), "SET_AUTO_NAV")
	if len(orders) != 1 || orders[0].Engagement != "avoid" || game.Distance(orders[0].Coord, "2864") <= 4 {
		t.Fatalf("护航航母群应立即避战脱离：%+v", orders)
	}
}

func TestMarianasUSCVEDoesNotShadowDistantBeachRaider(t *testing.T) {
	strategy, snapshot, fleet := supportSnapshot(t, "CVE1", "2465", 4)
	addSurfaceContact(snapshot, "JP-BB", "2757")
	intent := strategy.newMarianasMovementIntent(snapshot, &Memory{Contacts: map[string]ContactMemory{}}, fleet, 0, true, MovementIntent{})
	if intent.Kind != movementBeachSupport || game.Distance(intent.Destination, "2763") > 4 {
		t.Fatalf("敌舰还在6格外时护航航母群应留在滩头4 hex内，不主动对峙：%+v", intent)
	}
}

func TestMarianasUSBeachSupportShadowsAdjacentSurfaceFleet(t *testing.T) {
	strategy, snapshot, fleet := supportSnapshot(t, "TF58.3", "2767", 6)
	addSurfaceContact(snapshot, "JP-BB", "2867")
	intent := strategy.newMarianasMovementIntent(snapshot, &Memory{Contacts: map[string]ContactMemory{}}, fleet, 0, true, MovementIntent{})
	distance := game.Distance(intent.Destination, "2867")
	if intent.Kind != movementBeachIntercept || intent.TargetFleetID != "JP-BB" {
		t.Fatalf("白天敌水面舰队贴到身边，TF58.3 应进入对峙拦截：%+v", intent)
	}
	if intent.Destination == "2767" || distance < surfaceStandoff-1 || distance > surfaceStandoff+1 {
		t.Fatalf("对峙应保持约%d格而不是贴着敌舰：目的地 %s，距离 %d", surfaceStandoff, intent.Destination, distance)
	}
}

func TestMarianasUSBeachSupportMovesToMeetBeachRaider(t *testing.T) {
	strategy, snapshot, fleet := supportSnapshot(t, "TF58.3", "2767", 6)
	addSurfaceContact(snapshot, "JP-BB", "2757")
	intent := strategy.newMarianasMovementIntent(snapshot, &Memory{Contacts: map[string]ContactMemory{}}, fleet, 0, true, MovementIntent{})
	if intent.Kind != movementBeachIntercept || game.Distance(intent.Destination, "2757") >= game.Distance("2767", "2757") {
		t.Fatalf("敌水面舰队逼近支援的滩头，TF58.3 应前出对峙：%+v", intent)
	}
	if game.Distance(intent.Destination, "2763") > supportLeash-2 {
		t.Fatalf("前出拦截不应离开自己支援的滩头太远：%s", intent.Destination)
	}
}

func TestMarianasUSBeachSupportWithdrawsAtNight(t *testing.T) {
	strategy, snapshot, fleet := supportSnapshot(t, "TF58.3", "2767", 6)
	addSurfaceContact(snapshot, "JP-BB", "2867")
	snapshot.Clock.Night = true
	intent := strategy.newMarianasMovementIntent(snapshot, &Memory{Contacts: map[string]ContactMemory{}}, fleet, 0, true, MovementIntent{})
	if intent.Kind != movementSupportWithdraw || game.Distance(intent.Destination, "2867") <= game.Distance("2767", "2867") {
		t.Fatalf("夜间无法用舰载机对峙，TF58.3 应后撤脱离：%+v", intent)
	}
}

func TestMarianasUSBeachSupportWithdrawsFromCarrierFleet(t *testing.T) {
	strategy, snapshot, fleet := supportSnapshot(t, "TF58.3", "2767", 6)
	addCarrierContact(snapshot, "JP-CV", "2867")
	intent := strategy.newMarianasMovementIntent(snapshot, &Memory{Contacts: map[string]ContactMemory{}}, fleet, 0, true, MovementIntent{})
	if intent.Kind != movementSupportWithdraw || game.Distance(intent.Destination, "2867") <= 1 {
		t.Fatalf("贴到身边的是敌航母，TF58.3 不应对峙而应后撤：%+v", intent)
	}
}

func TestMarianasUSSupportHoldsDistanceWhileThreatRecentlySeen(t *testing.T) {
	strategy, snapshot, fleet := supportSnapshot(t, "CVE1", "2465", 4)
	memory := &Memory{Contacts: map[string]ContactMemory{
		"JP-BB": {FleetID: "JP-BB", Coord: "2864", LastSeenTurn: 29, ContactLevel: 4, ContactCapitals: []string{"battleship"}},
	}}
	intent := strategy.newMarianasMovementIntent(snapshot, memory, fleet, 0, true, MovementIntent{})
	if intent.Kind != movementSupportWithdraw {
		t.Fatalf("刚脱离目视的敌舰仍可能贴在旁边，不应立刻掉头回站位：%+v", intent)
	}
	stale := memory.Contacts["JP-BB"]
	stale.LastSeenTurn = 25
	memory.Contacts["JP-BB"] = stale
	intent = strategy.newMarianasMovementIntent(snapshot, memory, fleet, 0, true, MovementIntent{Kind: movementSupportWithdraw, Objective: "2763"})
	if intent.Kind != movementBeachSupport || game.Distance(intent.Destination, "2763") > 4 {
		t.Fatalf("敌舰离开后应回到滩头4 hex内的站位：%+v", intent)
	}
}

func TestMarianasUSBattleshipLineInterceptsBeachRaider(t *testing.T) {
	strategy, err := NewStrategy("marianas_us")
	if err != nil {
		t.Fatal(err)
	}
	snapshot := marianasUSSnapshot()
	unit := game.Unit{ID: "bb", Type: "BB", FleetID: "TF52", Faction: "A", Coord: "2346"}
	fleet := game.FleetGroup{ID: "bb", FleetID: "TF52", Faction: "A", Coord: "2346", MoveKnots: 19, Members: []game.Unit{unit}}
	snapshot.Fleets = []game.FleetGroup{fleet}
	memory := &Memory{Contacts: map[string]ContactMemory{}}
	addSurfaceContact(snapshot, "JP-BB", "2864")
	intent := strategy.newMarianasMovementIntent(snapshot, memory, fleet, 0, false, MovementIntent{})
	if intent.Kind != movementBeachDefense || intent.TargetFleetID != "JP-BB" || game.Distance(intent.Destination, "2864") >= 20 {
		t.Fatalf("敌水面舰队突滩时，战列舰大队应前往拦截：%+v", intent)
	}
	memory.Movements = map[string]MovementIntent{"TF52": intent}
	orders := ordersOfType(strategy.planMovement(snapshot, memory), "SET_AUTO_NAV")
	if len(orders) != 1 || orders[0].Engagement != "aggressive" {
		t.Fatalf("拦截突滩舰队应逢敌必战：%+v", orders)
	}
	addCarrierContact(snapshot, "JP-CV", "2866")
	intent = strategy.newMarianasMovementIntent(snapshot, memory, fleet, 0, false, MovementIntent{})
	if intent.Kind != movementPatrol {
		t.Fatalf("突滩舰队旁边有敌航母掩护时不应贸然扑上去：%+v", intent)
	}
	snapshot.Fleets = snapshot.Fleets[:1]
	addSurfaceContact(snapshot, "JP-DD", "2050")
	intent = strategy.newMarianasMovementIntent(snapshot, memory, fleet, 0, false, MovementIntent{})
	if intent.Kind != movementPatrol {
		t.Fatalf("远离滩头的水面舰队不触发岛链拦截：%+v", intent)
	}

	// 敌舰脱离目视后按航迹继续拦截，过太久才放弃。
	snapshot.Fleets = snapshot.Fleets[:1]
	memory.Contacts["JP-BB"] = ContactMemory{FleetID: "JP-BB", Coord: "2864", LastSeenTurn: 28, ContactLevel: 4, ContactCapitals: []string{"battleship"}}
	intent = strategy.newMarianasMovementIntent(snapshot, memory, fleet, 0, false, MovementIntent{})
	if intent.Kind != movementBeachDefense || intent.TargetFleetID != "JP-BB" {
		t.Fatalf("两回合前还在突滩的敌舰不应一脱离目视就放弃拦截：%+v", intent)
	}
	memory.Contacts["JP-BB"] = ContactMemory{FleetID: "JP-BB", Coord: "2864", LastSeenTurn: 20, ContactLevel: 4, ContactCapitals: []string{"battleship"}}
	intent = strategy.newMarianasMovementIntent(snapshot, memory, fleet, 0, false, MovementIntent{})
	if intent.Kind != movementPatrol {
		t.Fatalf("早已离开的敌舰不应继续拦截：%+v", intent)
	}
	// 敌舰停在自己的岛屿机场格里炮击时，水面交战要求同格，战列舰要敢于开进那一格。
	snapshot.Fleets = snapshot.Fleets[:1]
	delete(memory.Contacts, "JP-CA")
	snapshot.Map.Cells = []game.MapCell{{Coord: "2763", Terrain: "island"}}
	snapshot.Airfields = []game.Airfield{{ID: "saipan", Faction: "B", Coord: "2763", Type: game.AirfieldLarge}}
	fleet.Coord = "2762"
	addSurfaceContact(snapshot, "JP-BB", "2763")
	intent = strategy.newMarianasMovementIntent(snapshot, memory, fleet, 0, false, MovementIntent{})
	if intent.Kind != movementBeachDefense || intent.Destination != "2763" {
		t.Fatalf("突滩敌舰停在机场格时，战列舰应开进该格接战：%+v", intent)
	}
	snapshot.Fleets = snapshot.Fleets[:1]
	snapshot.Map.Cells = nil
	snapshot.Airfields = nil
	fleet.Coord = "2346"
	// 普通的近处接触走原有拦截，不升级成逢敌必战。
	addSurfaceContact(snapshot, "JP-CA", "2354")
	memory.Update(snapshot)
	intent = strategy.newMarianasMovementIntent(snapshot, memory, fleet, 0, false, MovementIntent{})
	if intent.Kind != movementSurfaceIntercept || intent.TargetFleetID != "JP-CA" {
		t.Fatalf("近处的普通接触应走原有拦截：%+v", intent)
	}
	memory.Movements = map[string]MovementIntent{"TF52": intent}
	orders = ordersOfType(strategy.planMovement(snapshot, memory), "SET_AUTO_NAV")
	if len(orders) != 1 || orders[0].Engagement != "advantage" {
		t.Fatalf("普通拦截保持优势交战，不改成逢敌必战：%+v", orders)
	}
}

func TestMarianasUSBattleshipLinePatrolsDueWestOnRealMap(t *testing.T) {
	strategy, err := NewStrategy("marianas_us")
	if err != nil {
		t.Fatal(err)
	}
	snapshot := marianasUSSnapshot()
	data, err := os.ReadFile("../../content/maps/_marianas/map.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &snapshot.Map); err != nil {
		t.Fatal(err)
	}
	snapshot.Turn = 0
	for fleetIndex, want := range map[int]string{0: "2759", 1: "2859", 2: "3158"} {
		if got := strategy.islandScreenWaypoint(snapshot, fleetIndex); got != want {
			t.Fatalf("第%d支战列舰大队的岛链巡逻点为 %s，期望 %s", fleetIndex, got, want)
		}
	}
}
