package bot

import (
	"fmt"
	"strings"
	"testing"

	"generalquarters/internal/game"
	"generalquarters/internal/gqcli"
)

func santaCruzJapanStrategy(t *testing.T) *HeuristicStrategy {
	t.Helper()
	strategy, err := NewStrategy("santa_cruz_japan")
	if err != nil {
		t.Fatal(err)
	}
	return strategy
}

func santaCruzJapanSnapshot() *Snapshot {
	return &Snapshot{
		Summary: Summary{
			Turn: 20, Phase: game.PhaseBattle, Scenario: Scenario{ID: "_santa_cruz"}, You: gqcli.Player{Faction: "B"},
			Objectives: []game.Objective{
				{ID: "us-henderson-supply", Kind: game.ObjectiveSupplies, Faction: "A", Coord: "3725", PerUnitVP: 1},
				{ID: "jp-tassafaronga-supply", Kind: game.ObjectiveSupplies, Faction: "B", Coord: "3624", PerUnitVP: 1},
			},
		},
		Map:                game.MapDefinition{Rows: 77, Cols: 63},
		Clock:              &Clock{ServiceOpen: true, LaunchOpen: true, NightInTurns: 38, TurnMinutes: 20},
		EnemyShoreSupplies: map[string]int{},
		EnemyBaseSupplies:  map[string]int{},
		BaseSupplies:       map[string]int{},
	}
}

func TestSantaCruzUSTF64HuntsTransportsAndAvoidsHeavyJPStack(t *testing.T) {
	strategy := santaCruzUSStrategy(t)
	snapshot := santaCruzUSSnapshot()
	snapshot.Clock = &Clock{Night: true, ServiceOpen: false, TurnMinutes: 20}
	tf64 := game.FleetGroup{
		ID: "a-bb-washington", FleetID: "TF64", Faction: "A", Coord: "3927",
		Members: []game.Unit{{ID: "a-bb-washington", Type: "BB", FleetID: "TF64", Faction: "A", Coord: "3927", Strength: 6}},
	}
	snapshot.Fleets = []game.FleetGroup{
		tf64,
		// 日军三队叠在 3826/3825 形成 40 艘大集群
		{ID: "b-bc-kongo", FleetID: "KONDO", Faction: "B", Coord: "3726", ContactLevel: 3, ContactStaleTurns: 0, ContactCapitals: []string{"battleship", "battleship", "heavy_cruiser"}, ContactSize: "large", Members: make([]game.Unit, 15)},
		{ID: "b-bc-hiei", FleetID: "VANGUARD", Faction: "B", Coord: "3726", ContactLevel: 3, ContactStaleTurns: 0, ContactCapitals: []string{"battleship", "battleship", "heavy_cruiser"}, ContactSize: "large", Members: make([]game.Unit, 13)},
		// 落单的拉包尔运输船队
		{ID: "b-ap-azumasan", FleetID: "RABAUL-CONVOY", Faction: "B", Coord: "3423", ContactLevel: 3, ContactStaleTurns: 0, Members: []game.Unit{{ID: "b-ap-azumasan", Type: "TRS", Faction: "B", Coord: "3423"}}},
	}
	mem := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	intent := strategy.newSantaCruzUSTF64Intent(snapshot, mem, tf64, MovementIntent{})
	if intent.Kind != movementNightIntercept || intent.TargetFleetID != "RABAUL-CONVOY" {
		t.Fatalf("华盛顿 TF64 应避开近藤+阿部大集群并专杀落单拉包尔运输队，实际 %+v", intent)
	}

	// 若场上只有叠格大集群没有运输队，TF64 绝不硬撞
	snapshot.Fleets = snapshot.Fleets[:3]
	intent = strategy.newSantaCruzUSTF64Intent(snapshot, mem, tf64, MovementIntent{})
	if intent.Kind == movementNightIntercept {
		t.Fatalf("华盛顿 TF64 不应拿单队硬撞日军 28 艘主力大集群，实际 %+v", intent)
	}

	snapshot.Fleets = []game.FleetGroup{tf64, snapshot.Fleets[1]}
	intent = strategy.newSantaCruzUSTF64Intent(snapshot, mem, tf64, MovementIntent{})
	if intent.Kind != movementNightIntercept || intent.TargetFleetID != "KONDO" {
		t.Fatalf("加强后的 TF64 应在亨德森近郊拦截单独逼近的近藤，实际 %+v", intent)
	}
}

func TestSantaCruzJapanTransfersRabaulToBukaAndFlyingBoatsToRekata(t *testing.T) {
	strategy := santaCruzJapanStrategy(t)
	snapshot := santaCruzJapanSnapshot()
	snapshot.Airfields = []game.Airfield{
		{ID: santaCruzRabaulAirfieldID, Faction: "B", Coord: santaCruzRabaulCoord, Type: game.AirfieldMedium, Runways: 2, Strength: 10},
		{ID: santaCruzBukaAirfieldID, Faction: "B", Coord: santaCruzBukaCoord, Type: game.AirfieldMedium, Runways: 2, Strength: 10},
		{ID: santaCruzRabaulSPAirfieldID, Faction: "B", Coord: santaCruzRabaulSPCoord, Type: game.AirfieldSeaplane, Runways: 4, Strength: 10},
		{ID: santaCruzRekataAirfieldID, Faction: "B", Coord: santaCruzRekataCoord, Type: game.AirfieldSeaplane, Runways: 4, Strength: 10},
	}
	for i := 1; i <= 6; i++ {
		snapshot.GroundAircraft = append(snapshot.GroundAircraft, game.AirUnit{
			AircraftState: game.AircraftState{ID: fmt.Sprintf("af-b-rabaul-fighter-ace-%d", i), DefinitionID: "fighter", Faction: "B", Kind: "fighter", Status: "hangar", BaseRange: 32, AirCombat: 3},
			CarrierID:     santaCruzRabaulAirfieldID,
		})
	}
	for i := 1; i <= 4; i++ {
		snapshot.GroundAircraft = append(snapshot.GroundAircraft, game.AirUnit{
			AircraftState: game.AircraftState{ID: fmt.Sprintf("af-b-rabaul-g4m-%d", i), DefinitionID: "g4m", Faction: "B", Kind: "torpedo_bomber", Status: "hangar", BaseRange: 40, AntiShip: 2, AntiGround: 2, BombCapable: true, AirfieldOnly: true},
			CarrierID:     santaCruzRabaulAirfieldID,
		})
	}
	snapshot.GroundAircraft = append(snapshot.GroundAircraft,
		game.AirUnit{AircraftState: game.AircraftState{ID: "af-b-rabaul-seaplane-h8k-1", DefinitionID: "h8k", Faction: "B", Kind: "recon", Seaplane: true, Status: "hangar", BaseRange: 49}, CarrierID: santaCruzRabaulSPAirfieldID},
		game.AirUnit{AircraftState: game.AircraftState{ID: "af-b-rabaul-seaplane-h6k-1", DefinitionID: "h6k", Faction: "B", Kind: "recon", Seaplane: true, Status: "hangar", BaseRange: 48}, CarrierID: santaCruzRabaulSPAirfieldID},
	)

	orders := strategy.planSantaCruzJapanTransfers(snapshot, map[string]bool{})
	toBukaFighters, toBukaG4M, toRekataBoats := 0, 0, 0
	for _, order := range orders {
		if order.Type != "LAUNCH_TRANSFER" {
			continue
		}
		for _, id := range order.AircraftIDs {
			if order.Coord == santaCruzBukaCoord && strings.Contains(id, "fighter") {
				toBukaFighters++
			}
			if order.Coord == santaCruzBukaCoord && strings.Contains(id, "g4m") {
				toBukaG4M++
			}
			if order.Coord == santaCruzRekataCoord && (strings.Contains(id, "h8k") || strings.Contains(id, "h6k")) {
				toRekataBoats++
			}
		}
	}
	if toBukaFighters != 4 || toBukaG4M != 4 {
		t.Fatalf("拉包尔应留 2 零战守家并将 4 零战 + 4 G4M 前推布卡，实际 零战=%d G4M=%d", toBukaFighters, toBukaG4M)
	}
	if toRekataBoats != 2 {
		t.Fatalf("拉包尔大艇应前推莱卡塔 3121，实际 %d", toRekataBoats)
	}
}

func TestSantaCruzJapanKondoNightBombardmentAndDawnWithdraw(t *testing.T) {
	strategy := santaCruzJapanStrategy(t)
	snapshot := santaCruzJapanSnapshot()
	snapshot.Airfields = []game.Airfield{
		{ID: santaCruzHendersonAirfieldID, Faction: "A", Coord: santaCruzHendersonCoord, Type: game.AirfieldMedium, Runways: 2, Strength: 8},
	}
	kondo := game.FleetGroup{
		ID: "b-bc-kongo", FleetID: "KONDO", Faction: "B", Coord: "3124",
		Members: []game.Unit{{ID: "b-bc-kongo", Type: "BC", FleetID: "KONDO", Faction: "B", Coord: "3124", Strength: 5}},
	}
	snapshot.Fleets = []game.FleetGroup{kondo}
	mem := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}

	// 深夜 00:20：冲向亨德森 3725 夜间岸轰
	snapshot.Clock = &Clock{Night: true, Time: "00:20", LaunchStart: "05:20", TurnMinutes: 20}
	intent := strategy.newSantaCruzJPKondoIntent(snapshot, mem, kondo, MovementIntent{})
	if intent.Kind != movementNightIntercept || intent.Destination != santaCruzHendersonCoord {
		t.Fatalf("近藤深夜应直插亨德森 3725 岸轰，实际 %+v", intent)
	}

	// 临近拂晓 04:00（距 05:20 仅 4 回合 <= 8）：果断北撤避开白天美机
	snapshot.Clock = &Clock{Night: true, Time: "04:00", LaunchStart: "05:20", TurnMinutes: 20}
	intent = strategy.newSantaCruzJPKondoIntent(snapshot, mem, kondo, MovementIntent{})
	if intent.Kind != movementDawnWithdraw {
		t.Fatalf("近藤临近拂晓应北撤避开白天美机反击，实际 %+v", intent)
	}
}

func runSantaCruzMatchupSim(t *testing.T, seed uint64) (winner, level string, vpA, vpB float64, usCVs, jpCVs, usSup, jpSup, usRej, jpRej int) {
	t.Helper()
	scenario, gameMap, catalog, err := game.LoadScenario("../../content", "_santa_cruz")
	if err != nil {
		t.Fatalf("加载圣克鲁斯剧本失败：%v", err)
	}
	state, err := game.NewState(scenario, gameMap, catalog, seed)
	if err != nil {
		t.Fatalf("初始化圣克鲁斯状态失败：%v", err)
	}
	usBot := santaCruzUSStrategy(t)
	jpBot := santaCruzJapanStrategy(t)
	usMem := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}, Objectives: map[string]ObjectiveMemory{}}
	jpMem := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}, Objectives: map[string]ObjectiveMemory{}}

	runSide := func(faction string, bot *HeuristicStrategy, mem *Memory) int {
		rejected := 0
		snap := snapshotFromEngineState(state, faction)
		for _, order := range bot.Plan(snap, mem) {
			if err := applyBotOrderInSim(&state, faction, order); err != nil {
				rejected++
				if rejected <= 5 {
					t.Logf("[seed=%d T%d %s] 命令被拒：%+v -> %v", seed, state.Turn, faction, order, err)
				}
			}
		}
		return rejected
	}

	usRej += runSide("A", usBot, usMem)
	jpRej += runSide("B", jpBot, jpMem)
	game.StartBattle(&state)

	peakUSSupplies, peakJPSupplies := 0, 0
	minHendersonHP := 10
	kondoHendersonTurns, tokyoBaseTurns, convoyBaseTurns := 0, 0, 0
	phaseTurns := map[string]int{}
	for step := 0; step < 360 && state.Outcome == nil; step++ {
		usRej += runSide("A", usBot, usMem)
		jpRej += runSide("B", jpBot, jpMem)
		if jpMem.SantaCruzJapan != nil {
			phaseTurns[jpMem.SantaCruzJapan.Phase]++
		}
		game.ResolveOrders(&state, nil)
		state.Turn++
		peakUSSupplies = maxInt(peakUSSupplies, game.VisibleBaseSupplies(state, "A")[santaCruzHendersonCoord])
		peakJPSupplies = maxInt(peakJPSupplies, game.VisibleBaseSupplies(state, "B")[santaCruzTassafarongaCoord])
		if af := state.Airfields[santaCruzHendersonAirfieldID]; af != nil {
			minHendersonHP = minInt(minHendersonHP, af.Strength)
		}
		at := map[string]string{}
		for _, unit := range state.Units {
			if unit != nil && unit.Strength > 0 {
				at[unit.FleetID] = unit.Coord
			}
		}
		if at["KONDO"] == santaCruzHendersonCoord {
			kondoHendersonTurns++
		}
		if at["TOKYO-EXPRESS"] == santaCruzTassafarongaCoord {
			tokyoBaseTurns++
		}
		if at["RABAUL-CONVOY"] == santaCruzTassafarongaCoord {
			convoyBaseTurns++
		}
	}
	scores := game.VictoryPoints(state)
	vpA, vpB = scores["A"], scores["B"]
	if state.Outcome != nil {
		winner = state.Outcome.Winner
		level = string(state.Outcome.Level)
	}
	usSup = game.VisibleBaseSupplies(state, "A")[santaCruzHendersonCoord]
	jpSup = game.VisibleBaseSupplies(state, "B")[santaCruzTassafarongaCoord]
	for _, u := range state.Units {
		if u == nil || u.Strength <= 0 || !game.IsCarrier(u) {
			continue
		}
		if u.Faction == "A" && u.Type == "CV" {
			usCVs++
		} else if u.Faction == "B" {
			jpCVs++
		}
	}
	hendHP := 0
	if af := state.Airfields[santaCruzHendersonAirfieldID]; af != nil {
		hendHP = af.Strength
	}
	washAlive := state.Units["a-bb-washington"] != nil && state.Units["a-bb-washington"].Strength > 0
	kondoFuel, kondoCoord := -1, ""
	if kondo := state.Units["b-bc-kongo"]; kondo != nil {
		kondoFuel, kondoCoord = kondo.Fuel, kondo.Coord
	}
	t.Logf("圣克鲁斯双边实盘 seed=%d：winner=%s(%s) VP(A=%.1f, B=%.1f) 物资(美=%d/%d, 日=%d/%d) 亨德森HP(最低=%d,终局=%d) 近藤岛格=%d 东京泊港=%d 慢船泊港=%d 近藤终局=%s油%d 阶段=%v 存活航母(美CV=%d/2, 日=%d/4) 华盛顿存活=%v 拒绝(A=%d, B=%d)",
		seed, winner, level, vpA, vpB, usSup, peakUSSupplies, jpSup, peakJPSupplies, minHendersonHP, hendHP, kondoHendersonTurns, tokyoBaseTurns, convoyBaseTurns, kondoCoord, kondoFuel, phaseTurns, usCVs, jpCVs, washAlive, usRej, jpRej)
	return
}

func TestSantaCruzUSVsJapanFullMatchup(t *testing.T) {
	for _, seed := range []uint64{42, 101, 2026, 1942, 7, 88} {
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) {
			_, _, _, _, _, _, _, _, usRej, jpRej := runSantaCruzMatchupSim(t, seed)
			if usRej > 0 || jpRej > 0 {
				t.Fatalf("seed=%d 存在被拒绝命令：美军=%d 日军=%d", seed, usRej, jpRej)
			}
		})
	}
}

func TestSantaCruzJapanOperationUsesFreshContactsInsteadOfFixedTurns(t *testing.T) {
	strategy := santaCruzJapanStrategy(t)
	snapshot := santaCruzJapanSnapshot()
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	strategy.updateSantaCruzJapanOperation(snapshot, memory)
	if memory.SantaCruzJapan.Phase != santaCruzJPSearchPhase {
		t.Fatalf("开局没有接触时应处于搜索展开，实际 %s", memory.SantaCruzJapan.Phase)
	}
	if strategy.santaCruzJapanMainHoldsAirfieldStrikes(snapshot, memory) {
		t.Fatal("没有新鲜航母接触时，不应再因固定回合禁止攻击亨德森")
	}

	snapshot.Turn = 200
	snapshot.Fleets = []game.FleetGroup{{FleetID: "TF16", Faction: "A", Coord: "3436", ContactLevel: 3, ContactStaleTurns: 0, ContactCapitals: []string{"carrier"}}}
	strategy.updateSantaCruzJapanOperation(snapshot, memory)
	if memory.SantaCruzJapan.Phase != santaCruzJPCarrierPhase || memory.SantaCruzJapan.CarrierTargetFleetID != "TF16" {
		t.Fatalf("新鲜航母接触应进入航母决战并锁定目标：%+v", memory.SantaCruzJapan)
	}
	if !strategy.santaCruzJapanMainHoldsAirfieldStrikes(snapshot, memory) {
		t.Fatal("新鲜航母接触出现时应保留主力舰载机用于对舰")
	}

	snapshot.Fleets = append(snapshot.Fleets, game.FleetGroup{FleetID: "TF17", Faction: "A", Coord: "2733", ContactLevel: 4, ContactStaleTurns: 0, ContactCapitals: []string{"carrier"}})
	strategy.updateSantaCruzJapanOperation(snapshot, memory)
	if memory.SantaCruzJapan.CarrierTargetFleetID != "TF16" {
		t.Fatalf("更近的新接触不应立即打断既有齐射目标，实际 %+v", memory.SantaCruzJapan)
	}

	snapshot.Fleets[0].ContactStaleTurns = 3
	strategy.updateSantaCruzJapanOperation(snapshot, memory)
	if memory.SantaCruzJapan.CarrierTargetFleetID != "TF17" {
		t.Fatalf("原目标情报过期后应切换到仍有新鲜情报的航母，实际 %+v", memory.SantaCruzJapan)
	}
}

func TestSantaCruzJapanCoordinatesCarrierArrival(t *testing.T) {
	strategy := santaCruzJapanStrategy(t)
	memory := &Memory{}
	target := strikeTarget{fleet: game.FleetGroup{FleetID: "TF16", Coord: "3436"}}
	prepared := []preparedCarrierStrike{
		{candidate: carrierStrikeCandidate{target: target, coordinated: true}, eta: 3},
		{candidate: carrierStrikeCandidate{target: target, coordinated: true}, eta: 5},
	}
	plan := strategy.coordinatedArrivalPlan(santaCruzJapanSnapshot(), memory, prepared)
	if plan == nil || plan.TargetFleetID != "TF16" || plan.ArriveTurn != 5 {
		t.Fatalf("圣克鲁斯日军应协调四航母到达时间，实际 %+v", plan)
	}
}

func TestSantaCruzJapanConvoyWaitsForConfirmedWindow(t *testing.T) {
	strategy := santaCruzJapanStrategy(t)
	snapshot := santaCruzJapanSnapshot()
	snapshot.Turn = 200
	snapshot.Airfields = []game.Airfield{{ID: santaCruzHendersonAirfieldID, Faction: "A", Coord: santaCruzHendersonCoord, Type: game.AirfieldMedium, Runways: 2, Strength: 10}}
	convoy := game.FleetGroup{
		ID: "b-ap-azumasan", FleetID: "RABAUL-CONVOY", Faction: "B", Coord: santaCruzJPConvoyHoldCoord,
		Members: []game.Unit{{ID: "b-ap-azumasan", Type: "TRS", Faction: "B", Coord: santaCruzJPConvoyHoldCoord, Strength: 2, Card: game.ShipCard{Cargo: 6}}},
	}
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	if destination := strategy.santaCruzJapanTransportDestination(snapshot, memory, convoy); destination != santaCruzJPConvoyHoldCoord {
		t.Fatalf("亨德森完好时慢船不应因超过固定回合出击，实际 %s", destination)
	}

	snapshot.Airfields[0].Runways = 0
	snapshot.Airfields[0].Strength = -3
	snapshot.Airfields[0].ObservedTurn = snapshot.Turn
	if destination := strategy.santaCruzJapanTransportDestination(snapshot, memory, convoy); destination != santaCruzTassafarongaCoord {
		t.Fatalf("最新侦察确认亨德森瘫痪后慢船应出击，实际 %s", destination)
	}
	if !memory.SantaCruzJapan.ConvoyCommitted {
		t.Fatal("慢船进入窗口后应记录作战承诺")
	}

	snapshot.Airfields[0].BDAPending = true
	if destination := strategy.santaCruzJapanTransportDestination(snapshot, memory, convoy); destination != santaCruzTassafarongaCoord {
		t.Fatalf("已经出航的慢船不应仅因 BDA 待核实而反复改令，实际 %s", destination)
	}
	freshMemory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	if destination := strategy.santaCruzJapanTransportDestination(snapshot, freshMemory, convoy); destination == santaCruzTassafarongaCoord {
		t.Fatal("岸轰后的旧情报不能让尚未出击的慢船把目标视为已确认瘫痪")
	}
	freshMemory.SantaCruzJapan = &SantaCruzJapanState{KondoCommitted: true}
	if destination := strategy.santaCruzJapanTransportDestination(snapshot, freshMemory, convoy); destination != santaCruzTassafarongaCoord {
		t.Fatalf("近藤已经开始岸轰时，慢船应共享同一作战窗口，实际 %s", destination)
	}
}

func TestSantaCruzJapanKondoHonorsFuelAndNightCommitment(t *testing.T) {
	strategy := santaCruzJapanStrategy(t)
	snapshot := santaCruzJapanSnapshot()
	snapshot.Clock = &Clock{Night: true, Time: "00:20", LaunchStart: "05:20", TurnMinutes: 20}
	snapshot.Airfields = []game.Airfield{{ID: santaCruzHendersonAirfieldID, Faction: "A", Coord: santaCruzHendersonCoord, Type: game.AirfieldMedium, Runways: 2, Strength: 8}}
	kondo := game.FleetGroup{
		ID: "b-bc-kongo", FleetID: "KONDO", Faction: "B", Coord: "3124", MoveInterval: 2,
		Members: []game.Unit{{ID: "b-bc-kongo", Type: "BC", FleetID: "KONDO", Faction: "B", Coord: "3124", Strength: 5, Fuel: 10, Card: game.ShipCard{FuelCapacity: 400}}},
	}
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	if intent := strategy.newSantaCruzJPKondoIntent(snapshot, memory, kondo, MovementIntent{}); intent.Destination == santaCruzHendersonCoord {
		t.Fatalf("燃料不足以完成往返时不应承诺岸轰：%+v", intent)
	}

	kondo.Coord = santaCruzHendersonCoord
	kondo.Confusion = 4
	kondo.Members[0].Coord = santaCruzHendersonCoord
	kondo.Members[0].Fuel = 60
	memory.SantaCruzJapan.KondoCommitted = true
	intent := strategy.newSantaCruzJPKondoIntent(snapshot, memory, kondo, MovementIntent{})
	if intent.Kind != movementNightIntercept || intent.Destination != santaCruzHendersonCoord {
		t.Fatalf("近藤应在安全夜间窗口等待混乱消退并继续岸轰，实际 %+v", intent)
	}
}

func TestSantaCruzJapanHendersonStrikeRequiresEscort(t *testing.T) {
	strategy := santaCruzJapanStrategy(t)
	snapshot := santaCruzJapanSnapshot()
	snapshot.Airfields = []game.Airfield{
		{ID: santaCruzBukaAirfieldID, Faction: "B", Coord: santaCruzBukaCoord, Type: game.AirfieldMedium, Runways: 2, Strength: 10},
		{ID: santaCruzHendersonAirfieldID, Faction: "A", Coord: santaCruzHendersonCoord, Type: game.AirfieldMedium, Runways: 2, Strength: 10},
	}
	for i := 1; i <= 2; i++ {
		snapshot.GroundAircraft = append(snapshot.GroundAircraft, game.AirUnit{
			AircraftState: game.AircraftState{ID: fmt.Sprintf("buka-g4m-%d", i), DefinitionID: "g4m", Faction: "B", Kind: "torpedo_bomber", Status: "ready", BaseRange: 40, AntiGround: 2, BombCapable: true, AirfieldOnly: true},
			CarrierID:     santaCruzBukaAirfieldID,
		})
	}
	if orders := strategy.planGroundStrikes(snapshot, map[string]bool{}); len(orders) != 0 {
		t.Fatalf("没有零战护航时不应派 G4M 强闯亨德森，实际 %+v", orders)
	}
	snapshot.GroundAircraft = append(snapshot.GroundAircraft, game.AirUnit{
		AircraftState: game.AircraftState{ID: "buka-zero-1", DefinitionID: "a6m", Faction: "B", Kind: "fighter", Status: "ready", BaseRange: 32, AirCombat: 3},
		CarrierID:     santaCruzBukaAirfieldID,
	})
	orders := strategy.planGroundStrikes(snapshot, map[string]bool{})
	if len(orders) == 0 || orders[0].Type != "LAUNCH_STRIKE" || len(orders[0].AircraftIDs) != 3 {
		t.Fatalf("有护航后应组织两架 G4M 与零战共同出击，实际 %+v", orders)
	}
}

func TestSantaCruzJapanReconPrioritizesHendersonBDA(t *testing.T) {
	strategy := santaCruzJapanStrategy(t)
	snapshot := santaCruzJapanSnapshot()
	snapshot.Airfields = []game.Airfield{{ID: santaCruzHendersonAirfieldID, Faction: "A", Coord: santaCruzHendersonCoord, Runways: 0, Strength: -3, BDAPending: true}}
	source := marianasReconSource{id: santaCruzRekataAirfieldID, coord: santaCruzRekataCoord, ground: true}
	heading, width := strategy.santaCruzJapanReconSector(snapshot, &Memory{Contacts: map[string]ContactMemory{}}, source, nil)
	expected := fanHeading(headingBetween(source.coord, santaCruzHendersonCoord), stableSourceOffset(source.id))
	if heading != expected || width != 60 {
		t.Fatalf("亨德森战损待核实后应安排朝向机场的窄扇区补充侦察，实际 heading=%s width=%d，期望 %s", heading, width, expected)
	}
}

func TestSantaCruzJapanOperationEndgamePosture(t *testing.T) {
	strategy := santaCruzJapanStrategy(t)
	snapshot := santaCruzJapanSnapshot()
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	snapshot.Turn = 250
	snapshot.Scores = map[string]float64{"A": 20, "B": 30}
	snapshot.BaseSupplies[santaCruzTassafarongaCoord] = 12
	strategy.updateSantaCruzJapanOperation(snapshot, memory)
	if memory.SantaCruzJapan.Phase != santaCruzJPProtectPhase {
		t.Fatalf("领先且已有基地物资时应转入护分，实际 %s", memory.SantaCruzJapan.Phase)
	}

	snapshot.Turn = 310
	snapshot.Scores["B"] = 10
	strategy.updateSantaCruzJapanOperation(snapshot, memory)
	if memory.SantaCruzJapan.Phase != santaCruzJPLastGamblePhase {
		t.Fatalf("终局落后时应转入最后抢分，实际 %s", memory.SantaCruzJapan.Phase)
	}
	if !santaCruzJPSlowConvoyWindow(snapshot, &Memory{}) {
		t.Fatal("终局落后应允许慢船承担风险出击")
	}
}
