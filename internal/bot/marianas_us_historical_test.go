package bot

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"generalquarters/internal/game"
)

func marianasHistoricalUSSnapshotForTest() *Snapshot {
	snapshot := marianasUSSnapshot()
	snapshot.Scenario.ID = "_marianas_historical"
	return snapshot
}

func marianasHistoricalUSMemory() *Memory {
	return &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}, Objectives: map[string]ObjectiveMemory{}}
}

func addHistoricalUSCarrier(snapshot *Snapshot, fleetID, coord string, bombers, fighters int, status string) {
	addMarianasCarrierFleet(snapshot, fleetID, coord, bombers, fighters)
	carrier := snapshot.Aviation.Carriers[len(snapshot.Aviation.Carriers)-1]
	for index := range carrier.Aircraft {
		carrier.Aircraft[index].Status = status
		carrier.Aircraft[index].BaseRange = 14
		if carrier.Aircraft[index].Kind == "dive_bomber" {
			carrier.Aircraft[index].BombCapable = true
		}
	}
	snapshot.Aviation.Carriers[len(snapshot.Aviation.Carriers)-1] = carrier
}

func addHistoricalUSContact(snapshot *Snapshot, fleetID, coord string, capitals ...string) {
	snapshot.Fleets = append(snapshot.Fleets, game.FleetGroup{ID: fleetID, FleetID: fleetID, Faction: "B", Coord: coord, ContactLevel: 4, ContactCapitals: capitals, ContactSize: "large"})
}

func TestMarianasHistoricalUSMainPrioritizesTG3AndCloses(t *testing.T) {
	strategy, err := NewStrategy("marianas_us")
	if err != nil {
		t.Fatal(err)
	}
	snapshot := marianasHistoricalUSSnapshotForTest()
	addHistoricalUSCarrier(snapshot, "TF58.1", "2050", 8, 0, "ready")
	addHistoricalUSContact(snapshot, "TG2", "2063", "carrier")
	addHistoricalUSContact(snapshot, "TG3", "2060", "carrier")
	addHistoricalUSContact(snapshot, "TG5", "2761", "battleship")
	memory := marianasHistoricalUSMemory()
	strategy.updateMarianasHistoricalUSOperation(snapshot, memory)
	if memory.MarianasHistoricalUS.TargetFleetID != "TG3" || memory.MarianasHistoricalUS.Phase != "close" {
		t.Fatalf("主力应优先接近TG3：%+v", memory.MarianasHistoricalUS)
	}
	intent := strategy.newMarianasHistoricalUSMainIntent(snapshot, memory, snapshot.OwnFleets()[0], MovementIntent{})
	if intent.Kind != movementApproach || intent.TargetFleetID != "TG3" {
		t.Fatalf("10–15 hex内应主动接近TG3：%+v", intent)
	}
	scores := map[string]int{}
	for _, contact := range snapshot.Contacts() {
		scores[contact.FleetID] = strategy.marianasHistoricalUSFleetTargetScore(snapshot, "main", contact)
	}
	if scores["TG3"] <= scores["TG2"] {
		t.Fatalf("主力目标评分应优先TG3：%v", scores)
	}
	if scores["TG3"] <= scores["TG5"] {
		t.Fatalf("主力不应因TG5靠近岛屿而放弃TG3：%v", scores)
	}
	innerTG5 := strategy.marianasHistoricalUSFleetTargetScore(snapshot, "beach_support", snapshot.Fleets[3])
	innerTG3 := strategy.marianasHistoricalUSFleetTargetScore(snapshot, "beach_support", snapshot.Fleets[2])
	if innerTG5 <= innerTG3 {
		t.Fatalf("内层部队应优先处理TG5：TG5=%d TG3=%d", innerTG5, innerTG3)
	}
}

func TestMarianasHistoricalUSMainReturnsBeyondHardLeash(t *testing.T) {
	strategy, _ := NewStrategy("marianas_us")
	snapshot := marianasHistoricalUSSnapshotForTest()
	addHistoricalUSCarrier(snapshot, "TF58.1", "1040", 8, 0, "ready")
	addHistoricalUSContact(snapshot, "TG3", "1045", "carrier")
	memory := marianasHistoricalUSMemory()
	strategy.updateMarianasHistoricalUSOperation(snapshot, memory)
	fleet := snapshot.OwnFleets()[0]
	intent := strategy.newMarianasHistoricalUSMainIntent(snapshot, memory, fleet, MovementIntent{})
	if intent.Kind != movementWithdraw || game.Distance(intent.Destination, memory.MarianasHistoricalUS.Objective) >= game.Distance(fleet.Coord, memory.MarianasHistoricalUS.Objective) {
		t.Fatalf("超过18 hex牵引绳后应回防责任岛：%+v objective=%s", intent, memory.MarianasHistoricalUS.Objective)
	}
}

func TestMarianasHistoricalUSMainStrikeCoordinatesFollowup(t *testing.T) {
	strategy, _ := NewStrategy("marianas_us")
	newSnapshot := func(count int) (*Snapshot, *Memory) {
		snapshot := marianasHistoricalUSSnapshotForTest()
		addHistoricalUSCarrier(snapshot, "TF58.1", "1850", count, 0, "ready")
		addHistoricalUSCarrier(snapshot, "TF58.2", "2052", count, 0, "ready")
		addHistoricalUSContact(snapshot, "TG3", "2056", "carrier")
		memory := marianasHistoricalUSMemory()
		strategy.updateMarianasHistoricalUSOperation(snapshot, memory)
		return snapshot, memory
	}
	snapshot, memory := newSnapshot(3)
	orders := ordersOfType(strategy.planCarrierStrikes(snapshot, map[string]bool{}, memory), "LAUNCH_STRIKE")
	targeted := []game.Order{}
	for _, order := range orders {
		if order.TargetFleetID != "" {
			targeted = append(targeted, order)
		}
	}
	if len(targeted) != 0 {
		t.Fatalf("合计6个攻击算子不应投入主力协同波：%+v", targeted)
	}
	snapshot, memory = newSnapshot(4)
	orders = ordersOfType(strategy.planCarrierStrikes(snapshot, map[string]bool{}, memory), "LAUNCH_STRIKE")
	if len(orders) != 1 || memory.StrikePlan == nil || memory.StrikePlan.TargetFleetID != "TG3" {
		t.Fatalf("合计8个攻击算子应建立协同计划：%+v plan=%+v", orders, memory.StrikePlan)
	}
	for index := range snapshot.Aviation.Carriers[0].Aircraft {
		snapshot.Aviation.Carriers[0].Aircraft[index].TaskID = "first-wave"
	}
	snapshot.Turn++
	strategy.updateMarianasHistoricalUSOperation(snapshot, memory)
	followup := ordersOfType(strategy.planCarrierStrikes(snapshot, map[string]bool{}, memory), "LAUNCH_STRIKE")
	if len(followup) != 1 || followup[0].TargetFleetID != "TG3" {
		t.Fatalf("后续协同波必须继续攻击TG3：%+v", followup)
	}
}

func TestMarianasHistoricalUSTransportLandingGate(t *testing.T) {
	strategy, _ := NewStrategy("marianas_us")
	snapshot := marianasHistoricalUSSnapshotForTest()
	addMarianasTransport(snapshot, "TRN1", "2384")
	addHistoricalUSCarrier(snapshot, "CVE1", "2760", 4, 2, "hangar")
	snapshot.Airfields = []game.Airfield{{ID: "af-b-saipan", Faction: "B", Coord: "2763", Type: game.AirfieldLarge, Runways: 4, Strength: 20, Coastal: 4}}
	transport := snapshot.OwnFleets()[0]
	holding := strategy.marianasHistoricalUSTransportDestination(snapshot, transport)
	if holding == "2763" || holding == "" {
		t.Fatalf("岸炮未清除时运输队应进入等待区：%s", holding)
	}
	_, holdCol, _ := game.ParseCoord(holding)
	if holdCol <= 63 {
		t.Fatalf("等待区应位于岛屿东侧：%s", holding)
	}
	states := strategy.marianasUSObjectiveStates(snapshot)
	if deadline := marianasUSLandingDeadline(snapshot, transport, states[0]); deadline >= marianasUSFinalLandingTurn {
		t.Fatalf("最后进场时间必须为慢速运输船预留航行和卸载时间：%d", deadline)
	}
	snapshot.Airfields[0].Coastal = 0
	snapshot.Airfields[0].Runways = 1
	if got := strategy.marianasHistoricalUSTransportDestination(snapshot, transport); got != "2763" {
		t.Fatalf("岸炮清除、机场压制且有空中掩护时应进场：%s", got)
	}
	addHistoricalUSContact(snapshot, "TG5", "2761", "battleship")
	if got := strategy.marianasHistoricalUSTransportDestination(snapshot, transport); got == "2763" {
		t.Fatal("近距水面威胁存在时不得强行进场")
	}
	snapshot.Fleets = snapshot.Fleets[:2]
	snapshot.Airfields[0].Coastal = 4
	snapshot.Airfields[0].Runways = 4
	snapshot.Turn = marianasUSFinalLandingTurn
	if got := strategy.marianasHistoricalUSTransportDestination(snapshot, transport); got != "2763" {
		t.Fatalf("最后时限且有空中掩护时应强制尝试登陆：%s", got)
	}
}

func TestMarianasHistoricalUSTF58_7InterceptsOnlyLandingRaiders(t *testing.T) {
	strategy, _ := NewStrategy("marianas_us")
	snapshot := marianasHistoricalUSSnapshotForTest()
	unit := game.Unit{ID: "tf58-7-bb", Type: "BB", FleetID: "TF58.7", Faction: "A", Coord: "2957"}
	fleet := game.FleetGroup{ID: unit.ID, FleetID: "TF58.7", Faction: "A", Coord: "2957", Members: []game.Unit{unit}, MoveKnots: 27}
	snapshot.Fleets = []game.FleetGroup{fleet}
	addHistoricalUSContact(snapshot, "TG5", "3160", "battleship")
	intent := strategy.newMarianasHistoricalUSBattlelineIntent(snapshot, marianasHistoricalUSMemory(), fleet, 0, MovementIntent{})
	if intent.Kind != movementBeachDefense || intent.TargetFleetID != "TG5" {
		t.Fatalf("TG5进入登陆区后TF58.7应积极拦截：%+v", intent)
	}
	snapshot.Fleets[1].Coord = "1020"
	intent = strategy.newMarianasHistoricalUSBattlelineIntent(snapshot, marianasHistoricalUSMemory(), fleet, 0, MovementIntent{})
	if intent.Kind != movementPatrol {
		t.Fatalf("远离登陆区的TG5不应牵走TF58.7：%+v", intent)
	}
}

func addHistoricalUSFireSupportFleet(snapshot *Snapshot, coord string) game.FleetGroup {
	unit := game.Unit{ID: "tf52-bb", Type: "BB", FleetID: "TF52", Faction: "A", Coord: coord}
	fleet := game.FleetGroup{ID: unit.ID, FleetID: "TF52", Faction: "A", Coord: coord, Members: []game.Unit{unit}, MoveKnots: 18}
	snapshot.Fleets = append(snapshot.Fleets, fleet)
	return fleet
}

func tf52NavOrders(strategy *HeuristicStrategy, snapshot *Snapshot, unitID string) []game.Order {
	result := []game.Order{}
	for _, order := range ordersOfType(strategy.planMovement(snapshot, marianasHistoricalUSMemory()), "SET_AUTO_NAV") {
		if order.UnitID == unitID {
			result = append(result, order)
		}
	}
	return result
}

func TestMarianasHistoricalUSTF52FireSupportFollowsLandingWindow(t *testing.T) {
	strategy, _ := NewStrategy("marianas_us")
	newSnapshot := func() (*Snapshot, game.FleetGroup) {
		snapshot := marianasHistoricalUSSnapshotForTest()
		addMarianasTransport(snapshot, "TRN1", "2384")
		addHistoricalUSCarrier(snapshot, "CVE1", "2760", 4, 2, "hangar")
		snapshot.Airfields = []game.Airfield{
			{ID: "af-b-saipan", Faction: "B", Coord: "2763", Type: game.AirfieldLarge, Runways: 4, Strength: 20, Coastal: 4},
			{ID: "af-b-tinian", Faction: "B", Coord: "2863", Type: game.AirfieldLarge, Runways: 4, Strength: 20, Coastal: 4},
			{ID: "af-b-guam", Faction: "B", Coord: "3162", Type: game.AirfieldLarge, Runways: 4, Strength: 20, Coastal: 4},
		}
		return snapshot, addHistoricalUSFireSupportFleet(snapshot, "2957")
	}

	// 塞班是下一个登陆目标：运输队还在等待区，TF52 就进驻清岸炮，让运输队能提前进场。
	snapshot, tf52 := newSnapshot()
	intent := strategy.newMarianasHistoricalUSMovementIntent(snapshot, marianasHistoricalUSMemory(), tf52, 1, false, MovementIntent{})
	if intent.Kind != movementBeachDefense || intent.Destination != "2763" {
		t.Fatalf("塞班是下一个登陆目标时TF52应进驻：%+v", intent)
	}
	orders := tf52NavOrders(strategy, snapshot, tf52.ID)
	if len(orders) != 1 || orders[0].Coord != "2763" {
		t.Fatalf("TF52 应收到进驻塞班的自动航行：%+v", orders)
	}

	// 已经停在机场格：不再下航行指令，让引擎按停留自动岸轰。
	snapshot.Fleets[len(snapshot.Fleets)-1].Coord = "2763"
	snapshot.Fleets[len(snapshot.Fleets)-1].Members[0].Coord = "2763"
	if orders := tf52NavOrders(strategy, snapshot, tf52.ID); len(orders) != 0 {
		t.Fatalf("已在滩头的TF52不应再收到航行指令：%+v", orders)
	}

	// 日军航母逼近滩头：撤回屏哨点。
	tf52.Coord = "2763"
	addHistoricalUSContact(snapshot, "TG3", "2060", "carrier")
	intent = strategy.newMarianasHistoricalUSMovementIntent(snapshot, marianasHistoricalUSMemory(), tf52, 1, false, MovementIntent{})
	if intent.Destination == "2763" {
		t.Fatalf("日军航母逼近时TF52不应停留在滩头：%+v", intent)
	}

	// 正在被时限赶着卸货的岛优先于"空袭打成了 ready"的下一个岛：岸炮没清完的滩头必须先护住。
	snapshot, tf52 = newSnapshot()
	snapshot.Fleets[0].Coord = "2763"
	snapshot.Fleets[0].Members[0].Coord = "2763"
	snapshot.Airfields[1].Coastal = 0
	snapshot.Airfields[1].Runways = 1
	intent = strategy.newMarianasHistoricalUSMovementIntent(snapshot, marianasHistoricalUSMemory(), tf52, 1, false, MovementIntent{})
	if intent.Destination != "2763" {
		t.Fatalf("运输队在塞班卸货时TF52不应被ready的天宁牵走：%+v", intent)
	}

	// 塞班完成、天宁 ready：转天宁。
	snapshot.ShoreSupplies = map[string]int{"2763": 40}
	intent = strategy.newMarianasHistoricalUSMovementIntent(snapshot, marianasHistoricalUSMemory(), tf52, 1, false, MovementIntent{})
	if intent.Destination != "2863" {
		t.Fatalf("塞班完成后TF52应转向天宁：%+v", intent)
	}
}

func TestMarianasHistoricalUSTF58_7JoinsFireSupportWhenNoRaider(t *testing.T) {
	strategy, _ := NewStrategy("marianas_us")
	snapshot := marianasHistoricalUSSnapshotForTest()
	addMarianasTransport(snapshot, "TRN1", "2384")
	addHistoricalUSCarrier(snapshot, "CVE1", "2760", 4, 2, "hangar")
	snapshot.Airfields = []game.Airfield{
		{ID: "af-b-saipan", Faction: "B", Coord: "2763", Type: game.AirfieldLarge, Runways: 4, Strength: 20, Coastal: 4},
		{ID: "af-b-tinian", Faction: "B", Coord: "2863", Type: game.AirfieldLarge, Runways: 4, Strength: 20, Coastal: 4},
		{ID: "af-b-guam", Faction: "B", Coord: "3162", Type: game.AirfieldLarge, Runways: 4, Strength: 20, Coastal: 4},
	}
	unit := game.Unit{ID: "tf58-7-bb", Type: "BB", FleetID: "TF58.7", Faction: "A", Coord: "2957"}
	fleet := game.FleetGroup{ID: unit.ID, FleetID: "TF58.7", Faction: "A", Coord: "2957", Members: []game.Unit{unit}, MoveKnots: 27}
	snapshot.Fleets = append(snapshot.Fleets, fleet)

	intent := strategy.newMarianasHistoricalUSBattlelineIntent(snapshot, marianasHistoricalUSMemory(), fleet, 0, MovementIntent{})
	if intent.Kind != movementBeachDefense || intent.Destination != "2763" {
		t.Fatalf("没有袭击舰队时TF58.7应参加对下一个登陆岛的火力压制：%+v", intent)
	}

	// 袭击舰队优先：先去拦截。
	addHistoricalUSContact(snapshot, "TG5", "3160", "battleship")
	intent = strategy.newMarianasHistoricalUSBattlelineIntent(snapshot, marianasHistoricalUSMemory(), fleet, 0, MovementIntent{})
	if intent.Kind != movementBeachDefense || intent.TargetFleetID != "TG5" || intent.Destination != "3160" {
		t.Fatalf("袭击舰队出现时TF58.7应先拦截：%+v", intent)
	}
}

func addHistoricalUSBattlelineFleet(snapshot *Snapshot, fleetID, coord string, knots int) game.FleetGroup {
	unit := game.Unit{ID: strings.ToLower(fleetID) + "-bb", Type: "BB", FleetID: fleetID, Faction: "A", Coord: coord}
	fleet := game.FleetGroup{ID: unit.ID, FleetID: fleetID, Faction: "A", Coord: coord, Members: []game.Unit{unit}, MoveKnots: knots}
	snapshot.Fleets = append(snapshot.Fleets, fleet)
	return fleet
}

func TestMarianasHistoricalUSBattlelineClearsNextIslandAhead(t *testing.T) {
	strategy, _ := NewStrategy("marianas_us")
	snapshot := marianasHistoricalUSSnapshotForTest()
	addMarianasTransport(snapshot, "TRN1", "2384")
	snapshot.Airfields = []game.Airfield{
		{ID: "af-b-saipan", Faction: "B", Coord: "2763", Type: game.AirfieldLarge, Runways: 1, Strength: 0, Coastal: 0},
		{ID: "af-b-tinian", Faction: "B", Coord: "2863", Type: game.AirfieldLarge, Runways: 4, Strength: 20, Coastal: 4},
		{ID: "af-b-guam", Faction: "B", Coord: "3162", Type: game.AirfieldLarge, Runways: 4, Strength: 20, Coastal: 4},
	}
	tf52 := addHistoricalUSFireSupportFleet(snapshot, "2763")
	battleline := addHistoricalUSBattlelineFleet(snapshot, "TF58.7", "2764", 27)

	// 塞班岸炮已清完、运输队还没卸满：TF52 留在塞班，战列线先去清天宁。
	intent := strategy.newMarianasHistoricalUSBattlelineIntent(snapshot, marianasHistoricalUSMemory(), battleline, 0, MovementIntent{})
	if intent.Kind != movementBeachDefense || intent.Destination != "2863" {
		t.Fatalf("主目标岛清完后TF58.7应提前去清天宁：%+v", intent)
	}
	if got := strategy.newMarianasHistoricalUSFireSupportIntent(snapshot, tf52, 1, MovementIntent{}); got.Destination != "2763" {
		t.Fatalf("TF52应留在主目标岛塞班：%+v", got)
	}

	// 天宁也清完：战列线继续去关岛。
	snapshot.Airfields[1].Coastal = 0
	snapshot.Airfields[1].Runways = 1
	intent = strategy.newMarianasHistoricalUSBattlelineIntent(snapshot, marianasHistoricalUSMemory(), battleline, 0, MovementIntent{})
	if intent.Destination != "3162" {
		t.Fatalf("天宁清完后TF58.7应继续去清关岛：%+v", intent)
	}

	// 三座岛都清完：战列线回到正在卸货的滩头。
	snapshot.Airfields[2].Coastal = 0
	snapshot.Airfields[2].Runways = 1
	snapshot.Fleets[0].Coord = "2763"
	snapshot.Fleets[0].Members[0].Coord = "2763"
	intent = strategy.newMarianasHistoricalUSBattlelineIntent(snapshot, marianasHistoricalUSMemory(), battleline, 0, MovementIntent{})
	if intent.Destination != "2763" {
		t.Fatalf("没有要清的岛时TF58.7应回到卸货的滩头：%+v", intent)
	}

	// TF52 贴脸的袭击舰队：先上去拦。
	addHistoricalUSContact(snapshot, "TG5", "2761", "battleship")
	post := ""
	for _, coord := range movementCandidates(snapshot, "2761", 2) {
		if game.Distance(coord, "2761") == 2 {
			post = coord
			break
		}
	}
	if post == "" {
		t.Fatal("袭击舰队两格外找不到水面格")
	}
	tf52.Coord = post
	snapshot.Fleets[1].Coord = post
	snapshot.Fleets[1].Members[0].Coord = post
	if got := strategy.newMarianasHistoricalUSFireSupportIntent(snapshot, tf52, 1, MovementIntent{}); got.TargetFleetID != "TG5" || got.Kind != movementBeachDefense || got.Destination == post {
		t.Fatalf("袭击舰队贴到两格内时TF52应先拦截：%+v", got)
	}
}

func TestMarianasHistoricalUSTransportEvadesAndKeepsReserveCargo(t *testing.T) {
	strategy, _ := NewStrategy("marianas_us")
	snapshot := marianasHistoricalUSSnapshotForTest()
	snapshot.Airfields = []game.Airfield{
		{ID: "af-b-saipan", Faction: "B", Coord: "2763", Type: game.AirfieldLarge, Runways: 1, Strength: 0, Coastal: 0},
		{ID: "af-b-tinian", Faction: "B", Coord: "2863", Type: game.AirfieldLarge, Runways: 4, Strength: 20, Coastal: 4},
	}
	addMarianasTransport(snapshot, "TRN1", "2763")
	addHistoricalUSCarrier(snapshot, "CVE1", "2760", 0, 2, "hangar")

	// 塞班刚到 40 点：不把余货卸空，离滩回待机点。
	snapshot.ShoreSupplies = map[string]int{"2763": 40}
	transport := snapshot.OwnFleets()[0]
	reserve := strategy.marianasHistoricalUSTransportDestination(snapshot, transport)
	if reserve == "" || reserve == "2763" {
		t.Fatalf("本岛投满后运输队应带着余货离滩：%s", reserve)
	}

	// 待机点旁边贴上来一支敌水面编队：立刻避让，远离对方和带岸炮的天宁。
	snapshot.Fleets[0].Coord = reserve
	snapshot.Fleets[0].Members[0].Coord = reserve
	near := ""
	for _, coord := range movementCandidates(snapshot, reserve, 2) {
		if game.Distance(coord, reserve) == 2 && coord != "2863" {
			near = coord
			break
		}
	}
	if near == "" {
		t.Fatalf("待机点 %s 周围找不到两格外的水面格", reserve)
	}
	addHistoricalUSContact(snapshot, "TG5", near, "cruiser")
	evade := strategy.marianasHistoricalUSTransportDestination(snapshot, transport)
	if evade == "" || evade == reserve {
		t.Fatalf("敌水面编队贴近待机点时运输队应避让：%s -> %s", reserve, evade)
	}
	if marianasUSConvoyHazard(snapshot, evade, "") >= marianasUSConvoyHazard(snapshot, reserve, "") {
		t.Fatalf("避让目的地的风险应低于原地：%d -> %d", marianasUSConvoyHazard(snapshot, reserve, ""), marianasUSConvoyHazard(snapshot, evade, ""))
	}

	// 天宁被日军打回阈值以下且岛已清完：余货去补投天宁，而不是回塞班待机。
	snapshot.Fleets = snapshot.Fleets[:2]
	snapshot.Fleets[0].Coord = "2768"
	snapshot.Fleets[0].Members[0].Coord = "2768"
	snapshot.ShoreSupplies = map[string]int{"2763": 40, "2863": 30}
	snapshot.Airfields[1].Coastal = 0
	snapshot.Airfields[1].Runways = 1
	addHistoricalUSCarrier(snapshot, "CVE2", "2860", 0, 2, "hangar")
	if got := strategy.marianasHistoricalUSTransportDestination(snapshot, transport); got != "2863" {
		t.Fatalf("天宁跌破阈值时余货应去补投：%s", got)
	}
}

func TestMarianasHistoricalUSEscortCarrierFollowsTransportAndCovers(t *testing.T) {
	strategy, _ := NewStrategy("marianas_us")
	memory := marianasHistoricalUSMemory()
	snapshot := marianasHistoricalUSSnapshotForTest()
	snapshot.Airfields = []game.Airfield{{ID: "af-b-saipan", Faction: "B", Coord: "2763", Type: game.AirfieldLarge, Runways: 4, Strength: 20, Coastal: 4}}
	addMarianasTransport(snapshot, "TRN1", "2384")
	snapshot.Fleets[0].Destination = "2382"
	addHistoricalUSCarrier(snapshot, "CVE1", "2386", 0, 4, "hangar")
	var cve game.FleetGroup
	for _, fleet := range snapshot.OwnFleets() {
		if fleet.FleetID == "CVE1" {
			cve = fleet
		}
	}

	// 运输队在航：护航航母贴着它的目的地，不再跑去目标岛 3 格外待机。
	intent := strategy.newMarianasMovementIntent(snapshot, memory, cve, 2, true, MovementIntent{})
	if game.Distance(intent.Destination, "2382") > 1 {
		t.Fatalf("护航航母应贴着运输队目的地：%+v", intent)
	}

	// 运输队进滩头卸货：航母不能进机场格，在相邻水面格待机。
	snapshot.Fleets[0].Coord = "2763"
	snapshot.Fleets[0].Members[0].Coord = "2763"
	snapshot.Fleets[0].Destination = ""
	for index := range snapshot.Fleets {
		if snapshot.Fleets[index].FleetID == "CVE1" {
			snapshot.Fleets[index].Coord = "2764"
			snapshot.Fleets[index].Members[0].Coord = "2764"
			cve = snapshot.Fleets[index]
		}
	}
	intent = strategy.newMarianasMovementIntent(snapshot, memory, cve, 2, true, MovementIntent{})
	if intent.Destination == "2763" || game.Distance(intent.Destination, "2763") != 1 {
		t.Fatalf("运输队在滩头时护航航母应在相邻水面格：%+v", intent)
	}

	// 运输队上空保持 2 架战斗机掩护（LAUNCH_COVER），不再只罩航母自己。
	snapshot.Fleets[0].Coord = "2384"
	snapshot.Fleets[0].Members[0].Coord = "2384"
	for index := range snapshot.Fleets {
		if snapshot.Fleets[index].FleetID == "CVE1" {
			snapshot.Fleets[index].Coord = "2386"
			snapshot.Fleets[index].Members[0].Coord = "2386"
		}
	}
	covers := ordersOfType(strategy.planSurfaceCover(snapshot, memory, map[string]bool{}), "LAUNCH_COVER")
	if len(covers) != 1 || covers[0].Coord != "2384" || len(covers[0].AircraftIDs) != 2 {
		t.Fatalf("护航航母应给运输队派 2 架掩护机：%+v", covers)
	}
}

func TestMarianasHistoricalUSIncomingRaidRaisesCAPRelay(t *testing.T) {
	strategy, _ := NewStrategy("marianas_us")
	newSnapshot := func() *Snapshot {
		snapshot := marianasHistoricalUSSnapshotForTest()
		addHistoricalUSCarrier(snapshot, "TF58.1", "2050", 0, 6, "hangar")
		return snapshot
	}
	snapshot := newSnapshot()
	baseline := ordersOfType(strategy.planCAP(snapshot, map[string]bool{}), "LAUNCH_CAP")
	if len(baseline) != 1 || len(baseline[0].AircraftIDs) != 1 {
		t.Fatalf("普通状态下首批CAP应为1：%+v", baseline)
	}
	contacts, _ := json.Marshal([]game.AirContact{{TaskID: "raid", Kind: "attack", Coord: "2052", SizeBand: game.AirSizeLarge}})
	snapshot.EnemyAir = contacts
	raised := ordersOfType(strategy.planCAP(snapshot, map[string]bool{}), "LAUNCH_CAP")
	if len(raised) != 1 || len(raised[0].AircraftIDs) != 2 {
		t.Fatalf("发现大型来袭编队后首批CAP应提高到2：%+v", raised)
	}
}

func TestMarianasHistoricalUSDiveBomberReconUsesBombTank(t *testing.T) {
	strategy, _ := NewStrategy("marianas_us")
	snapshot := marianasHistoricalUSSnapshotForTest()
	addHistoricalUSCarrier(snapshot, "TF58.1", "2353", 4, 0, "hangar")
	orders := strategy.planRecon(snapshot, marianasHistoricalUSMemory(), map[string]bool{})
	loadouts := ordersOfType(orders, "SET_LOADOUT")
	recons := ordersOfType(orders, "LAUNCH_RECON")
	if len(recons) != 2 || len(loadouts) != 2 {
		t.Fatalf("两路俯冲轰炸机侦察都应先设置带弹挂载：%+v", orders)
	}
	for _, order := range loadouts {
		if order.Loadout != string(game.LoadoutBombTank) || len(order.AircraftIDs) != 2 {
			t.Fatalf("带弹侦察挂载错误：%+v", order)
		}
	}
}

func TestMarianasHistoricalUSArmedReconDoesNotMixSeaplaneBatch(t *testing.T) {
	strategy, _ := NewStrategy("marianas_us")
	snapshot := marianasHistoricalUSSnapshotForTest()
	addHistoricalUSCarrier(snapshot, "TF58.1", "2353", 4, 0, "hangar")
	ship := game.Unit{ID: "tf58-ca", Type: "CA", FleetID: "TF58.1", Faction: "A", Coord: "2353"}
	snapshot.Fleets[0].Members = append(snapshot.Fleets[0].Members, ship)
	snapshot.Aviation.Carriers[0].Aircraft[0].Status = "ready"
	snapshot.Aviation.Carriers[0].Aircraft[0].Loadout = game.LoadoutBombTank
	snapshot.Aviation.Carriers[0].Aircraft[0].LoadoutManual = true
	snapshot.Aviation.Carriers[0].Aircraft[1].Status = "ready"
	snapshot.Aviation.Carriers[0].Aircraft[1].Loadout = game.LoadoutTank
	carrier := game.CarrierAirStatus{UnitID: ship.ID, Faction: "A"}
	for index := 0; index < 2; index++ {
		carrier.Aircraft = append(carrier.Aircraft, game.AirUnit{AircraftState: game.AircraftState{ID: fmt.Sprintf("os2u-%d", index), Faction: "A", Kind: "recon", Status: "hangar", BaseRange: 12, Seaplane: true}, CarrierID: ship.ID})
	}
	snapshot.Aviation.Carriers = append(snapshot.Aviation.Carriers, carrier)
	orders := ordersOfType(strategy.planRecon(snapshot, marianasHistoricalUSMemory(), map[string]bool{}), "LAUNCH_RECON")
	kinds := map[string]string{}
	statuses := map[string]string{}
	for _, air := range snapshot.Aviation.Carriers {
		for _, aircraft := range air.Aircraft {
			kinds[aircraft.ID] = aircraft.Kind
			statuses[aircraft.ID] = aircraft.Status
		}
	}
	for _, order := range orders {
		dive, seaplane := false, false
		first, second := false, false
		status := ""
		for _, id := range order.AircraftIDs {
			first = first || id == "TF58.1-d-00"
			second = second || id == "TF58.1-d-01"
			dive = dive || kinds[id] == "dive_bomber"
			seaplane = seaplane || kinds[id] == "recon"
			if status == "" {
				status = statuses[id]
			} else if status != statuses[id] {
				t.Fatalf("同一侦察批次不能混合作业阶段：%+v", order)
			}
		}
		if first && second {
			t.Fatalf("已挂弹和待挂弹飞机不能混入同一批次：%+v", order)
		}
		if dive && seaplane {
			t.Fatalf("带弹舰载机和水机不能混入同一作业批次：%+v", order)
		}
	}
}

func TestMarianasHistoricalUSDoesNotAffectFictionalScenario(t *testing.T) {
	strategy, _ := NewStrategy("marianas_us")
	snapshot := marianasUSSnapshot()
	memory := marianasHistoricalUSMemory()
	strategy.updateMarianasHistoricalUSOperation(snapshot, memory)
	if memory.MarianasHistoricalUS != nil {
		t.Fatal("架空马里亚纳不应进入历史美军状态机")
	}
}

func TestMarianasHistoricalUSOperationStateSerializable(t *testing.T) {
	memory := marianasHistoricalUSMemory()
	memory.MarianasHistoricalUS = &MarianasHistoricalUSState{Phase: "close", TargetFleetID: "TG3", TargetCoord: "2058"}
	data, err := json.Marshal(memory)
	if err != nil {
		t.Fatal(err)
	}
	decoded := &Memory{}
	if err := json.Unmarshal(data, decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.MarianasHistoricalUS == nil || decoded.MarianasHistoricalUS.TargetFleetID != "TG3" {
		t.Fatalf("历史美军状态必须能跨Bot进程保存：%s", data)
	}
}

func TestMarianasHistoricalUSSurfaceWaitsForCoastalSuppression(t *testing.T) {
	strategy, _ := NewStrategy("marianas_us")
	snapshot := marianasHistoricalUSSnapshotForTest()
	addMarianasTransport(snapshot, "TRN1", "2384")
	snapshot.Airfields = []game.Airfield{
		{ID: "af-b-saipan", Faction: "B", Coord: "2763", Type: game.AirfieldLarge, Runways: 4, Strength: 20, Coastal: 12},
		{ID: "af-b-tinian", Faction: "B", Coord: "2863", Type: game.AirfieldLarge, Runways: 4, Strength: 20, Coastal: 10},
		{ID: "af-b-guam", Faction: "B", Coord: "3162", Type: game.AirfieldLarge, Runways: 4, Strength: 20, Coastal: 12},
	}
	tf52 := addHistoricalUSFireSupportFleet(snapshot, "2765")
	battleline := addHistoricalUSBattlelineFleet(snapshot, "TF58.7", "2765", 27)
	addHistoricalUSCarrier(snapshot, "CVE1", "2769", 6, 4, "ready")
	carrier := snapshot.Aviation.Carriers[0]
	surface := map[string]game.FleetGroup{"TF52": tf52, "TF58.7": battleline}
	plan := func(fleet game.FleetGroup) MovementIntent {
		return strategy.newMarianasHistoricalUSMovementIntent(snapshot, marianasHistoricalUSMemory(), fleet, 0, false, MovementIntent{})
	}
	assertStaging := func(step string, fleet game.FleetGroup) {
		t.Helper()
		if intent := plan(fleet); intent.Destination == "2763" || game.Distance(intent.Destination, "2763") != marianasUSBombardStandoffDistance {
			t.Fatalf("%s：%s 岸炮未压制时应停在塞班外侧两格，实际 %+v", step, fleet.FleetID, intent)
		}
	}
	assertEnter := func(step string, fleet game.FleetGroup) {
		t.Helper()
		if intent := plan(fleet); intent.Destination != "2763" {
			t.Fatalf("%s：%s 应进驻塞班炮击，实际 %+v", step, fleet.FleetID, intent)
		}
	}

	// 护航航母还有轰炸机、塞班岸炮满编：两支水面舰队都在外侧等，不进去挨岸炮。
	for _, fleet := range surface {
		assertStaging("岸炮满编", fleet)
	}
	// 护航航母先压要炮击的岛：主目标塞班最优先。
	if bonus := strategy.marianasUSAirfieldStrikeBonus(snapshot, snapshot.Airfields[0], "landing_support"); bonus <= strategy.marianasUSAirfieldStrikeBonus(snapshot, snapshot.Airfields[2], "landing_support") {
		t.Fatalf("护航航母应优先压主目标岛塞班：saipan=%d guam=%d", bonus, strategy.marianasUSAirfieldStrikeBonus(snapshot, snapshot.Airfields[2], "landing_support"))
	}
	// 岸炮压到门数以下：立刻进驻。
	snapshot.Airfields[0].Coastal = marianasUSSurfaceBombardCoastalLimit
	for _, fleet := range surface {
		assertEnter("岸炮压制后", fleet)
	}
	// 护航航母的轰炸机都打光了：没人压制，不再等。
	snapshot.Airfields[0].Coastal = 12
	for index := range carrier.Aircraft {
		carrier.Aircraft[index].Damaged = true
	}
	snapshot.Aviation.Carriers[0] = carrier
	for _, fleet := range surface {
		assertEnter("无压制兵力", fleet)
	}
	// 拖到后期也不再等。
	for index := range carrier.Aircraft {
		carrier.Aircraft[index].Damaged = false
	}
	snapshot.Aviation.Carriers[0] = carrier
	snapshot.Turn = marianasUSForcedBombardTurn
	for _, fleet := range surface {
		assertEnter("后期强攻", fleet)
	}
	// 运输队已经被时限赶进滩头：岸炮没压下去也得进去清。
	snapshot.Turn = 30
	snapshot.Fleets[0].Coord = "2763"
	snapshot.Fleets[0].Members[0].Coord = "2763"
	for _, fleet := range surface {
		assertEnter("运输队在滩头", fleet)
	}

	// 塞班清完、战列线提前去天宁：护航航母跟着压天宁，不再回头炸已清完的塞班。
	snapshot.Fleets[0].Coord = "2384"
	snapshot.Fleets[0].Members[0].Coord = "2384"
	snapshot.Airfields[0].Coastal = 0
	snapshot.Airfields[0].Runways = 1
	saipan := strategy.marianasUSAirfieldStrikeBonus(snapshot, snapshot.Airfields[0], "landing_support")
	tinian := strategy.marianasUSAirfieldStrikeBonus(snapshot, snapshot.Airfields[1], "landing_support")
	if tinian <= saipan {
		t.Fatalf("塞班清完后护航航母应转去压战列线的下一座岛天宁：saipan=%d tinian=%d", saipan, tinian)
	}
	if intent := plan(battleline); intent.Destination == "2863" || game.Distance(intent.Destination, "2863") != marianasUSBombardStandoffDistance {
		t.Fatalf("天宁岸炮未压制时TF58.7应停在天宁外侧两格：%+v", intent)
	}
	snapshot.Airfields[1].Coastal = marianasUSSurfaceBombardCoastalLimit
	if intent := plan(battleline); intent.Destination != "2863" {
		t.Fatalf("天宁岸炮压制后TF58.7应进驻：%+v", intent)
	}
}

func TestMarianasHistoricalUSMainKeepsStandoffFromVagueContact(t *testing.T) {
	strategy, _ := NewStrategy("marianas_us")
	snapshot := marianasHistoricalUSSnapshotForTest()
	addHistoricalUSCarrier(snapshot, "TF58.1", "2353", 8, 4, "ready")
	snapshot.Fleets = append(snapshot.Fleets, game.FleetGroup{ID: "TG3", FleetID: "TG3", Faction: "B", Coord: "2356", ContactLevel: 1})
	snapshot.Clock.Night = true
	memory := marianasHistoricalUSMemory()
	strategy.updateMarianasHistoricalUSOperation(snapshot, memory)
	fleet := snapshot.OwnFleets()[0]

	// 空袭在途、原地待机：锚点在低等级接触那一侧时，不会为了回锚点挪进它的三格圈。
	_, destination := strategy.marianasUSHoldStation(snapshot, fleet, MovementIntent{Waypoints: []string{"2354"}})
	if game.Distance(destination, "2356") < marianasUSCarrierStandoff {
		t.Fatalf("航母编队待机时不应挪到低等级接触 %d 格内：%s", marianasUSCarrierStandoff, destination)
	}
}
