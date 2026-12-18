package bot

import (
	"encoding/json"
	"strings"
	"testing"

	"generalquarters/internal/game"
)

func usDoctrinePlan(t *testing.T, strategy *HeuristicStrategy, snapshot *Snapshot, memory *Memory, fleetID string) MovementIntent {
	t.Helper()
	memory.Update(snapshot)
	strategy.updateMarianasHistoricalUSOperation(snapshot, memory)
	for _, fleet := range snapshot.OwnFleets() {
		if fleet.FleetID == fleetID {
			return strategy.newMarianasHistoricalUSMainIntent(snapshot, memory, fleet, MovementIntent{})
		}
	}
	t.Fatalf("找不到舰队 %s", fleetID)
	return MovementIntent{}
}

func removeUSDoctrineContact(snapshot *Snapshot, fleetID string) {
	fleets := snapshot.Fleets[:0]
	for _, fleet := range snapshot.Fleets {
		if fleet.FleetID != fleetID {
			fleets = append(fleets, fleet)
		}
	}
	snapshot.Fleets = fleets
}

func TestMarianasHistoricalUSDefendsBeachheadWhenJapanCarriersFlank(t *testing.T) {
	strategy, _ := NewStrategy("marianas_us")
	snapshot := marianasHistoricalUSSnapshotForTest()
	addHistoricalUSCarrier(snapshot, "TF58.1", "2353", 8, 4, "ready")
	addHistoricalUSCarrier(snapshot, "TF58.2", "3555", 8, 4, "ready")
	addHistoricalUSCarrier(snapshot, "TF58.4", "3250", 8, 4, "ready")
	addCarrierContact(snapshot, "TG3", "3866")
	memory := marianasHistoricalUSMemory()

	intent := usDoctrinePlan(t, strategy, snapshot, memory, "TF58.1")
	state := memory.MarianasHistoricalUS
	if state.Posture != "defend" || state.TargetFleetID != "TG3" {
		t.Fatalf("日军航母出现在关岛东南应转入守滩头：%+v", state)
	}
	station := marianasUSDefendStations["TF58.1"]
	if intent.Kind != movementScreen || game.Distance(intent.Destination, station) >= game.Distance("2353", station) {
		t.Fatalf("守滩头时 TF58.1 应驶向岛链南侧的守备点 %s：%+v", station, intent)
	}
	// 目标在 15 格内：接近逻辑优先，TF58.2 直接压上去。
	if intent := usDoctrinePlan(t, strategy, snapshot, memory, "TF58.2"); intent.Kind != movementApproach || intent.TargetFleetID != "TG3" {
		t.Fatalf("锁定目标在 15 格内时 TF58.2 应接近：%+v", intent)
	}
	station = marianasUSDefendStations["TF58.4"]
	if intent := usDoctrinePlan(t, strategy, snapshot, memory, "TF58.4"); game.Distance(intent.Destination, station) >= game.Distance("3250", station) {
		t.Fatalf("目标在 15 格外时 TF58.4 应回守备点 %s：%+v", station, intent)
	}

	// 迹象消失后一段时间仍守滩头，之后回到前出封锁。
	removeUSDoctrineContact(snapshot, "TG3")
	snapshot.Turn += 40
	if intent := usDoctrinePlan(t, strategy, snapshot, memory, "TF58.1"); memory.MarianasHistoricalUS.Posture != "defend" || game.Distance(intent.Destination, "2666") >= game.Distance("2353", "2666") {
		t.Fatalf("迹象消失 40 回合后仍应守滩头：%+v %+v", memory.MarianasHistoricalUS, intent)
	}
	snapshot.Turn = snapshot.Turn + 60
	if intent := usDoctrinePlan(t, strategy, snapshot, memory, "TF58.1"); memory.MarianasHistoricalUS.Posture != "screen" || game.Distance(intent.Destination, "2353") != 0 {
		t.Fatalf("迹象消失够久后应回到西侧封锁站位：%+v %+v", memory.MarianasHistoricalUS, intent)
	}
}

func TestMarianasHistoricalUSDefendsWhenFlankRaidsApproachAndSearchesSoutheast(t *testing.T) {
	strategy, _ := NewStrategy("marianas_us")
	snapshot := marianasHistoricalUSSnapshotForTest()
	addHistoricalUSCarrier(snapshot, "TF58.1", "2353", 8, 4, "ready")
	memory := marianasHistoricalUSMemory()
	usDoctrinePlan(t, strategy, snapshot, memory, "TF58.1")
	if memory.MarianasHistoricalUS.Posture != "screen" {
		t.Fatalf("没有迹象时应前出封锁：%+v", memory.MarianasHistoricalUS)
	}
	for offset := 0; offset < 3; offset++ {
		memory.ReconOffset = offset
		heading := strategy.marianasReconHeading(snapshot, memory, reconGroup{fleetID: "TF58.1", coord: "2353"})
		if heading != fanHeading(headingBetween("2353", "4221"), offset+stableSourceOffset("TF58.1")) {
			t.Fatalf("封锁时侦察应朝日军来袭的西面，实际 %s", heading)
		}
	}

	contacts, _ := json.Marshal([]game.AirContact{{TaskID: "raid", Kind: "attack", Coord: "3565", SizeBand: game.AirSizeLarge}})
	snapshot.EnemyAir = contacts
	usDoctrinePlan(t, strategy, snapshot, memory, "TF58.1")
	if memory.MarianasHistoricalUS.Posture != "defend" {
		t.Fatalf("大编队从东南方向逼近应转入守滩头：%+v", memory.MarianasHistoricalUS)
	}
	memory.ReconOffset = 0
	heading := strategy.marianasReconHeading(snapshot, memory, reconGroup{fleetID: "TF58.1", coord: "2353"})
	focus := marianasUSFlankSearchFocus[stableSourceOffset("TF58.1")%len(marianasUSFlankSearchFocus)]
	if heading == "W" || heading == "NW" || heading != fanHeading(headingBetween("2353", focus), stableSourceOffset("TF58.1")) {
		t.Fatalf("守滩头时侦察应转向东南的迂回扇区 %s，实际 %s", focus, heading)
	}
	// 从西侧来的空袭不是迂回迹象。
	contacts, _ = json.Marshal([]game.AirContact{{TaskID: "raid", Kind: "attack", Coord: "1848", SizeBand: game.AirSizeLarge}})
	snapshot.EnemyAir = contacts
	memory = marianasHistoricalUSMemory()
	usDoctrinePlan(t, strategy, snapshot, memory, "TF58.1")
	if memory.MarianasHistoricalUS.Posture != "screen" {
		t.Fatalf("西侧来的空袭不应触发守滩头：%+v", memory.MarianasHistoricalUS)
	}
}

func TestMarianasHistoricalUSLostCarriersDoNotRaiseFlankWarning(t *testing.T) {
	strategy, _ := NewStrategy("marianas_us")
	snapshot := marianasHistoricalUSSnapshotForTest()
	addHistoricalUSCarrier(snapshot, "TF58.1", "2353", 8, 4, "ready")
	memory := marianasHistoricalUSMemory()
	memory.Contacts["TG3"] = ContactMemory{FleetID: "TG3", Coord: "2052", LastSeenTurn: snapshot.Turn - 10, ContactLevel: 3, ContactCapitals: []string{"carrier"}}
	usDoctrinePlan(t, strategy, snapshot, memory, "TF58.1")
	if memory.MarianasHistoricalUS.Posture != "screen" {
		t.Fatalf("只是失联不算迂回迹象，否则主力会一直守在滩头不朝西搜索：%+v", memory.MarianasHistoricalUS)
	}
	// 但在迂回扇区里见过就记得：迹象消失后一段时间内仍然守滩头。
	memory.Contacts["TG3"] = ContactMemory{FleetID: "TG3", Coord: "3866", LastSeenTurn: snapshot.Turn - 10, ContactLevel: 3, ContactCapitals: []string{"carrier"}}
	usDoctrinePlan(t, strategy, snapshot, memory, "TF58.1")
	if memory.MarianasHistoricalUS.FlankWarnTurn != snapshot.Turn {
		t.Fatalf("记忆里的迂回扇区接触应记为迂回迹象：%+v", memory.MarianasHistoricalUS)
	}
	memory.Contacts["TG3"] = ContactMemory{FleetID: "TG3", Coord: "3866", LastSeenTurn: snapshot.Turn - 20, ContactLevel: 3, ContactCapitals: []string{"carrier"}}
	snapshot.Turn += 5
	if intent := usDoctrinePlan(t, strategy, snapshot, memory, "TF58.1"); memory.MarianasHistoricalUS.Posture != "defend" || game.Distance(intent.Destination, "2666") >= game.Distance("2353", "2666") {
		t.Fatalf("迹象消失后一段时间内应守滩头：%+v %+v", memory.MarianasHistoricalUS, intent)
	}
}

func TestMarianasHistoricalUSSortiesTowardDistantCarrier(t *testing.T) {
	strategy, _ := NewStrategy("marianas_us")
	snapshot := marianasHistoricalUSSnapshotForTest()
	addHistoricalUSCarrier(snapshot, "TF58.1", "2353", 8, 4, "ready")
	addCarrierContact(snapshot, "TG3", "0648")
	memory := marianasHistoricalUSMemory()
	if game.Distance("2353", "0648") <= marianasUSJapanStrikeRadius {
		t.Fatal("测试坐标应在 15 格外")
	}
	intent := usDoctrinePlan(t, strategy, snapshot, memory, "TF58.1")
	if memory.MarianasHistoricalUS.Posture != "sortie" || intent.Kind != movementApproach || intent.Objective != "0648" {
		t.Fatalf("日军航母在 15 格外应主动出击：%+v %+v", memory.MarianasHistoricalUS, intent)
	}
	if game.Distance(intent.Destination, "0648") >= game.Distance("2353", "0648") {
		t.Fatalf("出击应朝目标推进：%+v", intent)
	}

	// 目标脱离视野后，沿最后已知位置继续推进一段时间，然后回到封锁站位。
	removeUSDoctrineContact(snapshot, "TG3")
	snapshot.Turn += 5
	if intent := usDoctrinePlan(t, strategy, snapshot, memory, "TF58.1"); memory.MarianasHistoricalUS.Posture != "sortie" || game.Distance(intent.Destination, "0648") >= game.Distance("2353", "0648") {
		t.Fatalf("目标刚脱离视野时应继续出击：%+v %+v", memory.MarianasHistoricalUS, intent)
	}
	snapshot.Turn += 25
	if intent := usDoctrinePlan(t, strategy, snapshot, memory, "TF58.1"); memory.MarianasHistoricalUS.Posture != "screen" || game.Distance(intent.Destination, "2353") != 0 {
		t.Fatalf("迹象消失后应回到封锁站位：%+v %+v", memory.MarianasHistoricalUS, intent)
	}
}

func TestMarianasHistoricalUSSearchesAlongIncomingRaidBearingWithoutMoving(t *testing.T) {
	strategy, _ := NewStrategy("marianas_us")
	snapshot := marianasHistoricalUSSnapshotForTest()
	addHistoricalUSCarrier(snapshot, "TF58.1", "2353", 8, 4, "ready")
	memory := marianasHistoricalUSMemory()
	before := strategy.marianasReconHeading(snapshot, memory, reconGroup{fleetID: "TF58.1", coord: "2353"})
	// 空袭从东北方向压过来：和默认朝西的搜索无关。
	contacts, _ := json.Marshal([]game.AirContact{{TaskID: "raid", Kind: "attack", Coord: "1856", SizeBand: game.AirSizeLarge}})
	snapshot.EnemyAir = contacts
	intent := usDoctrinePlan(t, strategy, snapshot, memory, "TF58.1")
	if memory.MarianasHistoricalUS.Posture != "screen" || game.Distance(intent.Destination, "2353") != 0 {
		t.Fatalf("只凭来袭方向不应调动航母：%+v %+v", memory.MarianasHistoricalUS, intent)
	}
	focus := marianasUSRaidSearchFocus(snapshot)
	if len(focus) != 1 || game.Distance(focus[0], "1856") < marianasUSSortieProjection-1 || game.Distance("2353", focus[0]) <= game.Distance("2353", "1856") {
		t.Fatalf("搜索焦点应从来袭编队再往外推：%v", focus)
	}
	memory.ReconOffset = 0
	heading := strategy.marianasReconHeading(snapshot, memory, reconGroup{fleetID: "TF58.1", coord: "2353"})
	if heading != fanHeading(headingBetween("2353", focus[0]), stableSourceOffset("TF58.1")) || heading == before {
		t.Fatalf("侦察应顺来袭方向搜索：before=%s after=%s", before, heading)
	}
	// 返航中的编队不算来袭。
	contacts, _ = json.Marshal([]game.AirContact{{TaskID: "raid", Kind: "attack", Coord: "1856", SizeBand: game.AirSizeLarge, Returning: true}})
	snapshot.EnemyAir = contacts
	if got := marianasUSRaidSearchFocus(snapshot); len(got) != 0 {
		t.Fatalf("返航编队不应成为搜索焦点：%v", got)
	}
}

func TestMarianasHistoricalUSSortieReachesBeyondSoftLeash(t *testing.T) {
	strategy, _ := NewStrategy("marianas_us")
	snapshot := marianasHistoricalUSSnapshotForTest()
	addHistoricalUSCarrier(snapshot, "TF58.1", "2353", 8, 4, "ready")
	addCarrierContact(snapshot, "TG3", "0140")
	memory := marianasHistoricalUSMemory()
	// 推进到离塞班 16 格处（软牵引绳 12 之外），目标还在西北，不能被软牵引绳拽回去。
	for index := range snapshot.Fleets {
		if snapshot.Fleets[index].FleetID == "TF58.1" {
			snapshot.Fleets[index].Coord = "1650"
			for member := range snapshot.Fleets[index].Members {
				snapshot.Fleets[index].Members[member].Coord = "1650"
			}
		}
	}
	if game.Distance("1650", "2763") <= marianasUSSoftLeash || game.Distance("1650", "0140") <= marianasUSJapanStrikeRadius {
		t.Fatal("测试位置应在软牵引绳之外、目标在 15 格外")
	}
	intent := usDoctrinePlan(t, strategy, snapshot, memory, "TF58.1")
	if intent.Kind != movementApproach || intent.Objective != "0140" || game.Distance(intent.Destination, "0140") >= game.Distance("1650", "0140") {
		t.Fatalf("出击时不应被软牵引绳拽回登陆岛：%+v", intent)
	}
}

func TestMarianasHistoricalUSMainHoldsAtNight(t *testing.T) {
	strategy, _ := NewStrategy("marianas_us")
	snapshot := marianasHistoricalUSSnapshotForTest()
	snapshot.Clock.Night = true
	addHistoricalUSCarrier(snapshot, "TF58.1", "2353", 8, 4, "ready")
	for index := range snapshot.Fleets {
		if snapshot.Fleets[index].FleetID == "TF58.1" {
			snapshot.Fleets[index].Destination = "2358"
		}
	}
	addHistoricalUSContact(snapshot, "TG5", "2355", "battleship")
	intent := strategy.newMarianasHistoricalUSMainIntent(snapshot, marianasHistoricalUSMemory(), snapshot.OwnFleets()[0], MovementIntent{})
	if !intent.Hold || intent.Destination != "" {
		t.Fatalf("夜间主力应原地停船：%+v", intent)
	}
	memory := marianasHistoricalUSMemory()
	memory.Update(snapshot)
	strategy.updateMarianasHistoricalUSOperation(snapshot, memory)
	orders := planMovementForTest(strategy, snapshot, memory, "TF58.1")
	if len(orders) != 1 || orders[0].Coord != "" || orders[0].Engagement != "avoid" {
		t.Fatalf("夜间应取消还在执行的自动航行并保持避战：%+v", orders)
	}

	// 白天：已知战列舰编队 2 格外，站位要挪到 8 格外。
	snapshot.Clock.Night = false
	snapshot.Fleets[0].Destination = ""
	intent = strategy.newMarianasHistoricalUSMainIntent(snapshot, memory, snapshot.OwnFleets()[0], MovementIntent{})
	if intent.Hold || game.Distance(intent.Destination, "2355") <= game.Distance("2353", "2355") {
		t.Fatalf("白天应远离已知敌水面编队：%+v", intent)
	}
}

func planMovementForTest(strategy *HeuristicStrategy, snapshot *Snapshot, memory *Memory, fleetID string) []game.Order {
	result := []game.Order{}
	for _, order := range ordersOfType(strategy.planMovement(snapshot, memory), "SET_AUTO_NAV") {
		if strings.HasPrefix(order.UnitID, strings.ToLower(fleetID)) {
			result = append(result, order)
		}
	}
	return result
}
