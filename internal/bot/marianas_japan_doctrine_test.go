package bot

import (
	"testing"

	"generalquarters/internal/game"
)

func doctrineJapanPlan(t *testing.T, strategy *HeuristicStrategy, snapshot *Snapshot, memory *Memory, fleetID string) MovementIntent {
	t.Helper()
	memory.Update(snapshot)
	strategy.updateMarianasHistoricalJapanOperation(snapshot, memory)
	for _, fleet := range snapshot.OwnFleets() {
		if fleet.FleetID == fleetID {
			return strategy.newMarianasHistoricalJapanCarrierIntent(snapshot, memory, fleet, MovementIntent{})
		}
	}
	t.Fatalf("找不到舰队 %s", fleetID)
	return MovementIntent{}
}

func TestMarianasHistoricalJapanFrontalKeepsStandoffFromEveryCarrierGroup(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasHistoricalJapanSnapshot()
	addMarianasCarrierFleet(snapshot, "TG3", "2050", 12, 0)
	setHistoricalJapanAircraft(snapshot, 0, 23, "ready")
	addCarrierContact(snapshot, "TF58.1", "2058")
	addCarrierContact(snapshot, "TF58.2", "2453")
	memory := marianasHistoricalJapanMemory()
	intent := doctrineJapanPlan(t, strategy, snapshot, memory, "TG3")
	if memory.MarianasHistoricalJapan.Doctrine != "frontal" {
		t.Fatalf("美军守在滩头时应采用正面战术：%+v", memory.MarianasHistoricalJapan)
	}
	if game.Distance(intent.Destination, "2058") < marianasJapanCarrierStandoff {
		t.Fatalf("正面战术的站位不该贴到锁定目标 12 格以内：%+v", intent)
	}
	// 另一个美军航母大队就在 5 格外，一步迈不出 12 格，至少要往远离它的方向走。
	if game.Distance(intent.Destination, "2453") <= game.Distance("2050", "2453") {
		t.Fatalf("不应朝旁边的美军航母大队靠近：%+v", intent)
	}
	if game.Distance(intent.Destination, "2058") > marianasJapanStandoffBand(14)+1 {
		t.Fatalf("离锁定目标也不该退到打击半径外：%+v", intent)
	}
}

func TestMarianasHistoricalJapanNightAvoidsRememberedCarrierPosition(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasHistoricalJapanSnapshot()
	snapshot.Clock.Night = true
	addMarianasCarrierFleet(snapshot, "TG3", "2454", 8, 0)
	setHistoricalJapanAircraft(snapshot, 0, 23, "ready")
	memory := marianasHistoricalJapanMemory()
	memory.Contacts["TF58.1"] = ContactMemory{FleetID: "TF58.1", Coord: "2254", LastSeenTurn: snapshot.Turn - 20, ContactLevel: 2, ContactCapitals: []string{"carrier"}}
	intent := doctrineJapanPlan(t, strategy, snapshot, memory, "TG3")
	if got := game.Distance(intent.Destination, "2254"); got < 6 || got <= game.Distance("2454", "2254") {
		t.Fatalf("夜间应离开 20 回合前发现美军航母的位置，实际目的地距该点 %d 格：%+v", got, intent)
	}
	if danger := marianasJapanCarrierDanger(snapshot, memory, "2354", ""); danger == 0 {
		t.Fatal("记忆中的美军航母位置周围应有危险区")
	}
}

func TestMarianasHistoricalJapanSwitchesToFlankWhenUSCarriersPushForward(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasHistoricalJapanSnapshot()
	addMarianasCarrierFleet(snapshot, "TG3", "3625", 8, 0)
	setHistoricalJapanAircraft(snapshot, 0, 23, "ready")
	addCarrierContact(snapshot, "TF58.1", "1840")
	memory := marianasHistoricalJapanMemory()
	doctrineJapanPlan(t, strategy, snapshot, memory, "TG3")
	if memory.MarianasHistoricalJapan.Doctrine != "flank" || memory.MarianasHistoricalJapan.Phase != "flank" {
		t.Fatalf("美军航母大队离开滩头前压时应转入迂回：%+v", memory.MarianasHistoricalJapan)
	}
	snapshot.Fleets = snapshot.Fleets[:len(snapshot.Fleets)-1]
	addCarrierContact(snapshot, "TF58.1", "2253")
	memory = marianasHistoricalJapanMemory()
	intent := doctrineJapanPlan(t, strategy, snapshot, memory, "TG3")
	if memory.MarianasHistoricalJapan.Doctrine != "frontal" || intent.Objective != "" {
		t.Fatalf("美军航母大队守在塞班外时应回到正面战术：%+v %+v", memory.MarianasHistoricalJapan, intent)
	}
}

func flankJapanSnapshot(t *testing.T, strategy *HeuristicStrategy, fleetCoord string) (*Snapshot, *Memory, []game.AirUnit) {
	t.Helper()
	strategy.marianasJapanDoctrineOverride = "flank"
	snapshot := marianasHistoricalJapanSnapshot()
	addMarianasCarrierFleet(snapshot, "TG3", fleetCoord, 12, 0)
	setHistoricalJapanAircraft(snapshot, 0, 23, "ready")
	addCarrierContact(snapshot, "TF58.3", "3062")
	memory := marianasHistoricalJapanMemory()
	memory.Update(snapshot)
	strategy.updateMarianasHistoricalJapanOperation(snapshot, memory)
	return snapshot, memory, marianasJapanAvailableCarrierAircraft(snapshot, "TG3")
}

func TestMarianasHistoricalJapanFlankStrikesTransportsThenEscortCarriersOnly(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot, memory, aircraft := flankJapanSnapshot(t, strategy, marianasJapanFlankAnchors["TG3"])
	addCarrierContact(snapshot, "CVE2", "3564")
	addHistoricalJapanTransport(snapshot, "3162")
	target, ok := strategy.selectStrikeTargetForRole(snapshot, marianasJapanFlankAnchors["TG3"], aircraft, "main")
	if !ok || target.fleetID() != "TRN-TEST" {
		t.Fatalf("迂回时应优先打运输队，实际%+v", target)
	}
	snapshot.Fleets = snapshot.Fleets[:len(snapshot.Fleets)-1]
	target, ok = strategy.selectStrikeTargetForRole(snapshot, marianasJapanFlankAnchors["TG3"], aircraft, "main")
	if !ok || target.fleetID() != "CVE2" {
		t.Fatalf("没有运输队时应打护航航母群，实际%+v", target)
	}
	snapshot.Fleets = snapshot.Fleets[:len(snapshot.Fleets)-1]
	if target, ok := strategy.selectStrikeTargetForRole(snapshot, marianasJapanFlankAnchors["TG3"], aircraft, "main"); ok {
		t.Fatalf("迂回时不得硬刚美军航母战斗群，实际%+v", target)
	}
	for _, order := range ordersOfType(strategy.planCarrierStrikes(snapshot, map[string]bool{}, memory), "LAUNCH_STRIKE") {
		if order.TargetFleetID != "" || order.Coord != "" {
			t.Fatalf("只剩航母战斗群时不应放飞打击波：%+v", order)
		}
	}
}

func TestMarianasHistoricalJapanFlankFollowsSouthernRouteAndHoldsUntilArrived(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot, memory, _ := flankJapanSnapshot(t, strategy, "3625")
	intent := doctrineJapanPlan(t, strategy, snapshot, memory, "TG3")
	if intent.Objective != marianasJapanFlankAnchors["TG3"] || game.Distance(intent.Destination, "4040") >= game.Distance("3625", "4040") {
		t.Fatalf("未到位时应沿南路航线下一个航路点走：%+v", intent)
	}
	if memory.MarianasHistoricalJapan.FlankStage != "approach" || !marianasJapanFlankRetiring(memory.MarianasHistoricalJapan, snapshot.Turn) && marianasJapanFlankReady(snapshot, memory.MarianasHistoricalJapan) {
		t.Fatalf("远离阵位时不应进入打击阶段：%+v", memory.MarianasHistoricalJapan)
	}
	addHistoricalJapanTransport(snapshot, "3162")
	for _, order := range ordersOfType(strategy.planCarrierStrikes(snapshot, map[string]bool{}, memory), "LAUNCH_STRIKE") {
		if order.TargetFleetID != "" || order.Coord != "" {
			t.Fatalf("迂回途中即使发现运输队也不应放飞打击波：%+v", order)
		}
	}
	snapshot.Fleets = snapshot.Fleets[:len(snapshot.Fleets)-1]
}

func TestMarianasHistoricalJapanFlankRetiresAfterTwoWaves(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot, memory, _ := flankJapanSnapshot(t, strategy, marianasJapanFlankAnchors["TG3"])
	state := memory.MarianasHistoricalJapan
	if state.FlankStage != "" && state.FlankStage != "approach" && state.FlankStage != "strike" {
		t.Fatalf("到位后的阶段不对：%+v", state)
	}
	addHistoricalJapanTransport(snapshot, "3162")
	orders := ordersOfType(strategy.planCarrierStrikes(snapshot, map[string]bool{}, memory), "LAUNCH_STRIKE")
	if len(orders) == 0 {
		t.Fatal("到位且有运输队时应放飞第一波")
	}
	snapshot.Fleets = snapshot.Fleets[:len(snapshot.Fleets)-1]
	state.FlankWaves = marianasJapanFlankWaves
	state.FlankRestUntil = snapshot.Turn + marianasJapanFlankRestTurns
	intent := doctrineJapanPlan(t, strategy, snapshot, memory, "TG3")
	rear := marianasJapanFlankRear["TG3"]
	if intent.Kind != movementWithdraw || game.Distance(intent.Destination, rear) >= game.Distance(marianasJapanFlankAnchors["TG3"], rear) {
		t.Fatalf("放完两波应见好就收、撤向休整位：%+v", intent)
	}
	if marianasJapanFlankReady(snapshot, memory.MarianasHistoricalJapan) {
		t.Fatal("休整期间不应继续出击")
	}
}
