package bot

import (
	"encoding/json"
	"fmt"
	"testing"

	"generalquarters/internal/game"
	"generalquarters/internal/gqcli"
)

func coralJapanStrategy(t *testing.T) *HeuristicStrategy {
	t.Helper()
	strategy, err := NewStrategy("coral_japan")
	if err != nil {
		t.Fatal(err)
	}
	return strategy
}

func coralJapanSnapshot() *Snapshot {
	return &Snapshot{
		Summary: Summary{
			Turn: 40, Phase: game.PhaseBattle, Scenario: Scenario{ID: "_coral_real"}, You: gqcli.Player{Faction: "B"},
			Objectives: []game.Objective{
				{ID: "moresby-supply", Kind: game.ObjectiveSupplies, Faction: "B", Coord: "1611", Value: 20},
			},
		},
		Map:   game.MapDefinition{Rows: 52, Cols: 64},
		Clock: &Clock{ServiceOpen: true, LaunchOpen: true, NightInTurns: 35, TurnMinutes: 20},
	}
}

func addCoralCarrierFleet(snapshot *Snapshot, fleetID, coord string, diveBombers, torpedoBombers, fighters int) {
	carrierID := fleetID + "-cv"
	carrier := game.Unit{ID: carrierID, Type: "CV", FleetID: fleetID, Faction: "B", Coord: coord}
	snapshot.Fleets = append(snapshot.Fleets, game.FleetGroup{
		ID: carrierID, FleetID: fleetID, Faction: "B", Coord: coord,
		Members: []game.Unit{carrier}, MoveKnots: 30,
	})
	status := game.CarrierAirStatus{UnitID: carrierID, Faction: "B", DeckLength: 8, DeckCapacity: 8}
	for i := 0; i < diveBombers; i++ {
		status.Aircraft = append(status.Aircraft, game.AirUnit{
			AircraftState: game.AircraftState{
				ID: fmt.Sprintf("%s-d3a-%02d", fleetID, i), DefinitionID: "dive_bomber", Faction: "B",
				Kind: "dive_bomber", Status: "hangar", BaseRange: 16, AntiShip: 2, AntiGround: 2, BombCapable: true,
			},
			CarrierID: carrierID,
		})
	}
	for i := 0; i < torpedoBombers; i++ {
		status.Aircraft = append(status.Aircraft, game.AirUnit{
			AircraftState: game.AircraftState{
				ID: fmt.Sprintf("%s-b5n-%02d", fleetID, i), DefinitionID: "torpedo_bomber", Faction: "B",
				Kind: "torpedo_bomber", Status: "hangar", BaseRange: 16, AntiShip: 2, AntiGround: 2, BombCapable: true, TorpedoCapable: true,
			},
			CarrierID: carrierID,
		})
	}
	for i := 0; i < fighters; i++ {
		status.Aircraft = append(status.Aircraft, game.AirUnit{
			AircraftState: game.AircraftState{
				ID: fmt.Sprintf("%s-a6m-%02d", fleetID, i), DefinitionID: "fighter", Faction: "B",
				Kind: "fighter", Status: "hangar", BaseRange: 32, AirCombat: 3,
			},
			CarrierID: carrierID,
		})
	}
	snapshot.Aviation.Carriers = append(snapshot.Aviation.Carriers, status)
}

func addCoralEscortCover(snapshot *Snapshot, coord string) {
	carrier := game.Unit{ID: "6s-cvl", Type: "CVL", FleetID: "6S", Faction: "B", Coord: coord, Strength: 2, MaxStrength: 2}
	snapshot.Fleets = append(snapshot.Fleets, game.FleetGroup{
		ID: carrier.ID, FleetID: "6S", Faction: "B", Coord: coord, Members: []game.Unit{carrier}, MoveKnots: 28,
	})
	snapshot.Aviation.Carriers = append(snapshot.Aviation.Carriers, game.CarrierAirStatus{
		UnitID: carrier.ID, Faction: "B", DeckLength: 6, DeckCapacity: 6,
		Aircraft: []game.AirUnit{
			{AircraftState: game.AircraftState{ID: "shoho-a6m-cover", DefinitionID: "fighter", Faction: "B", Kind: "fighter", Status: "hangar", BaseRange: 32, AirCombat: 3}, CarrierID: carrier.ID},
		},
	})
}

func TestCoralJapanDeploymentSplitsAxesAndForwardSubs(t *testing.T) {
	strategy := coralJapanStrategy(t)
	snapshot := coralJapanSnapshot()
	snapshot.Phase = game.PhaseDeploy
	snapshot.Fleets = []game.FleetGroup{
		{ID: "mo-cv", FleetID: "MO", Faction: "B", LegalMoves: []string{"1132", "1024", "0926"}},
		{ID: "6s-cvl", FleetID: "6S", Faction: "B", LegalMoves: []string{"1132", "1024", "0926"}},
		{ID: "6ds-cl", FleetID: "6DS", Faction: "B", LegalMoves: []string{"1132", "1024", "0926"}},
	}
	for i := 0; i < 6; i++ {
		snapshot.Submarines = append(snapshot.Submarines, game.Submarine{ID: fmt.Sprintf("sub-%d", i), Faction: "B"})
	}

	orders := strategy.planDeployment(snapshot)
	moves := map[string]string{}
	subs := []string{}
	for _, order := range orders {
		if order.Type == "SET_MOVE" {
			moves[order.UnitID] = order.Coord
		}
		if order.Type == "DEPLOY_SUB" {
			subs = append(subs, order.Coord)
		}
	}
	if moves["mo-cv"] != "1132" {
		t.Fatalf("MO 应部署在偏向东线 2232 的 1132，实际 %s", moves["mo-cv"])
	}
	if moves["6ds-cl"] != "1024" {
		t.Fatalf("6DS 应部署在最靠近莫尔兹比的 1024，实际 %s", moves["6ds-cl"])
	}
	if len(subs) != 6 {
		t.Fatalf("应部署 6 艘潜艇，实际 %d", len(subs))
	}
	expected := []string{"2536", "2732", "2326", "2840"}
	for i, want := range expected {
		if subs[i] != want {
			t.Fatalf("第 %d 艘潜艇应部署在前出巡逻点 %s，实际 %s", i+1, want, subs[i])
		}
	}
}

func TestCoralJapanMainCarrierKitesAtStandOffAndStrikesAtRange10(t *testing.T) {
	strategy := coralJapanStrategy(t)
	snapshot := coralJapanSnapshot()
	addCoralCarrierFleet(snapshot, "MO", "2232", 5, 6, 8)
	// 距离 10 hex 的美军航母（2232 到 2242 正好 10 hex）
	addCarrierContact(snapshot, "TF11", "2242")

	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	orders := strategy.Plan(snapshot, memory)

	strikes := ordersOfType(orders, "LAUNCH_STRIKE")
	if len(strikes) != 1 || strikes[0].TargetFleetID != "TF11" {
		t.Fatalf("MO 在 10 hex 黄金距离应向 TF11 发起满编打击，实际：%+v", strikes)
	}
	if len(strikes[0].AircraftIDs) < 11 {
		t.Fatalf("MO 满编打击应包含全部可用攻击机及护航，实际仅 %d 架", len(strikes[0].AircraftIDs))
	}
	loadouts := ordersOfType(orders, "SET_LOADOUT")
	if len(loadouts) == 0 {
		t.Fatalf("MO 对舰攻击波应自动配置带副油箱的对舰挂载，实际未下发 SET_LOADOUT")
	}

	// 美军航母逼近至 7 hex（进入美军 SBD 8 hex 打击圈）：MO 必须立刻后撤脱离
	snapshot2 := coralJapanSnapshot()
	addCoralCarrierFleet(snapshot2, "MO", "2232", 5, 6, 8)
	addCarrierContact(snapshot2, "TF11", "2239")
	memory2 := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	orders2 := strategy.planMovement(snapshot2, memory2)
	navs := ordersOfType(orders2, "SET_AUTO_NAV")
	if len(navs) != 1 {
		t.Fatalf("MO 被敌航母贴到 7 hex 时应立刻机动脱离，实际：%+v", navs)
	}
	if got := game.Distance(navs[0].Coord, "2239"); got < 9 {
		t.Fatalf("MO 后撤目标 %s 仍离敌航母过近（%d hex，期望 >= 9）", navs[0].Coord, got)
	}
}

func TestCoralJapanMainAndGroundBombersPrepareMoresbyTogether(t *testing.T) {
	strategy := coralJapanStrategy(t)
	snapshot := coralJapanSnapshot()
	snapshot.Turn = 120
	addCoralCarrierFleet(snapshot, "MO", "1816", 5, 6, 6)
	snapshot.Airfields = []game.Airfield{
		{ID: "af-a-moresby", Faction: "A", Name: "莫尔兹比港机场", Coord: "1611", Type: game.AirfieldLarge, Runways: 3, Strength: 10},
		{ID: "af-b-lae", Faction: "B", Name: "莱城机场", Coord: "0910", Type: game.AirfieldMedium, Runways: 2, Strength: 10},
	}
	for i := 0; i < 4; i++ {
		snapshot.GroundAircraft = append(snapshot.GroundAircraft, game.AirUnit{
			AircraftState: game.AircraftState{
				ID: fmt.Sprintf("lae-g4m-%d", i), DefinitionID: "g4m", Faction: "B",
				Kind: "torpedo_bomber", Status: "hangar", BaseRange: 40, AntiShip: 2, AntiGround: 2, BombCapable: true, TorpedoCapable: true,
			},
			CarrierID: "af-b-lae",
		})
	}

	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	orders := strategy.Plan(snapshot, memory)
	strikes := ordersOfType(orders, "LAUNCH_STRIKE")

	moHitAirfield := false
	laeHitMoresby := false
	for _, order := range strikes {
		if len(order.AircraftIDs) == 0 {
			continue
		}
		if order.AircraftIDs[0][:2] == "MO" {
			if order.Coord == "1611" {
				moHitAirfield = true
			}
		}
		if order.AircraftIDs[0][:3] == "lae" && order.Coord == "1611" {
			laeHitMoresby = true
		}
	}
	if !moHitAirfield {
		t.Fatalf("无敌航母威胁时 MO 应与岸基航空兵并行压制莫尔兹比：%+v", strikes)
	}
	if !laeHitMoresby {
		t.Fatalf("莱城陆攻应负责压制莫尔兹比机场 1611：%+v", strikes)
	}
	dispersed := ordersOfType(orders, "SET_STRIKE_DISPERSION")
	if len(dispersed) == 0 || !dispersed[0].Disperse {
		t.Fatalf("莫尔兹比准备阶段应按甲板批次持续出击，实际 %+v", orders)
	}
}

func TestCoralJapanEscortCarrierCoversTransportAndEvadesEnemyCV(t *testing.T) {
	strategy := coralJapanStrategy(t)
	snapshot := coralJapanSnapshot()
	shoho := game.Unit{ID: "6s-cvl", Type: "CVL", FleetID: "6S", Faction: "B", Coord: "1625"}
	trs := game.Unit{ID: "6ds-trs", Type: "TRS", FleetID: "6DS", Faction: "B", Coord: "1623"}
	snapshot.Fleets = []game.FleetGroup{
		{ID: "6s-cvl", FleetID: "6S", Faction: "B", Coord: "1625", Members: []game.Unit{shoho}, MoveKnots: 28},
		{ID: "6ds-trs", FleetID: "6DS", Faction: "B", Coord: "1623", Members: []game.Unit{trs}, MoveKnots: 12},
	}
	snapshot.Aviation.Carriers = []game.CarrierAirStatus{{
		UnitID: "6s-cvl", Faction: "B", DeckLength: 6, DeckCapacity: 6,
		Aircraft: []game.AirUnit{
			{AircraftState: game.AircraftState{ID: "shoho-a5m-1", DefinitionID: "a5m", Faction: "B", Kind: "fighter", Status: "hangar", BaseRange: 13, AirCombat: 1}, CarrierID: "6s-cvl"},
			{AircraftState: game.AircraftState{ID: "shoho-a6m-1", DefinitionID: "fighter", Faction: "B", Kind: "fighter", Status: "hangar", BaseRange: 32, AirCombat: 3}, CarrierID: "6s-cvl"},
			{AircraftState: game.AircraftState{ID: "shoho-a6m-2", DefinitionID: "fighter", Faction: "B", Kind: "fighter", Status: "hangar", BaseRange: 32, AirCombat: 3}, CarrierID: "6s-cvl"},
			{AircraftState: game.AircraftState{ID: "shoho-b5n-1", DefinitionID: "torpedo_bomber", Faction: "B", Kind: "torpedo_bomber", Status: "hangar", BaseRange: 16, AntiShip: 2}, CarrierID: "6s-cvl"},
		},
	}}

	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	orders := strategy.Plan(snapshot, memory)
	caps := ordersOfType(orders, "LAUNCH_CAP")
	covers := ordersOfType(orders, "LAUNCH_COVER")
	if len(caps) != 1 || len(caps[0].AircraftIDs) != 1 || caps[0].AircraftIDs[0] != "shoho-a5m-1" {
		t.Fatalf("祥凤自身 CAP 应保留 1 架 A5M，实际：%+v", caps)
	}
	if len(covers) != 1 || covers[0].Coord != "1623" || len(covers[0].AircraftIDs) != 2 {
		t.Fatalf("祥凤应派 2 架零战为 6DS(1623) 提供空中掩护，实际：%+v", covers)
	}

	// 敌方航母出现在 8 hex 内时，6S 应主动回避，不送人头
	addCarrierContact(snapshot, "TF17", "2325")
	orders2 := strategy.planMovement(snapshot, memory)
	evaded := false
	for _, nav := range ordersOfType(orders2, "SET_AUTO_NAV") {
		if nav.UnitID == "6s-cvl" && game.Distance(nav.Coord, "2325") > game.Distance("1625", "2325") {
			evaded = true
		}
	}
	if !evaded {
		t.Fatalf("敌航母逼近至 7 hex 时 6S 应主动拉开距离，实际：%+v", orders2)
	}
}

func TestCoralJapanTransportRequiresSuppressionCoastalClearanceAndCover(t *testing.T) {
	strategy := coralJapanStrategy(t)
	newSnapshot := func() (*Snapshot, *Memory) {
		snapshot := coralJapanSnapshot()
		snapshot.Turn = 100
		trs := game.Unit{ID: "6ds-trs", Type: "TRS", FleetID: "6DS", Faction: "B", Coord: "1623", Card: game.ShipCard{Cargo: 6}}
		members := []game.Unit{trs}
		for i := 1; i < 4; i++ {
			members = append(members, game.Unit{ID: fmt.Sprintf("6ds-trs-%d", i), Type: "TRS", FleetID: "6DS", Faction: "B", Coord: "1623", Card: game.ShipCard{Cargo: 6}})
		}
		snapshot.Fleets = []game.FleetGroup{{ID: trs.ID, FleetID: "6DS", Faction: "B", Coord: "1623", Members: members, MoveKnots: 12, MoveCycle: []int{6, 6, 6, 7}}}
		snapshot.Airfields = []game.Airfield{{ID: "af-a-moresby", Faction: "A", Coord: "1611", Type: game.AirfieldLarge, Runways: 0, Strength: -5}}
		addCoralEscortCover(snapshot, "1623")
		return snapshot, &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	}
	destination := func(snapshot *Snapshot, memory *Memory) string {
		navs := ordersOfType(strategy.planMovement(snapshot, memory), "SET_AUTO_NAV")
		for _, nav := range navs {
			if nav.UnitID == "6ds-trs" {
				return nav.Coord
			}
		}
		return "1623"
	}

	snapshot, memory := newSnapshot()
	if got := destination(snapshot, memory); got != "1611" {
		t.Fatalf("岸炮清零、机场压瘫且掩护就位后应允许登陆，实际目的格 %s（ready=%v cargo=%d cover=%v bufferTime=%v goalTime=%v carrier=%v）", got,
			strategy.coralJapanLandingReady(snapshot, memory, snapshot.Fleets[0]), coralJapanRemainingCargo(snapshot),
			strategy.coralJapanTransportCoverReady(snapshot, snapshot.Fleets[0]), coralJapanLandingTimeAllows(snapshot, snapshot.Fleets[0], coralSupplyBuffer),
			coralJapanLandingTimeAllows(snapshot, snapshot.Fleets[0], coralSupplyGoal), strategy.coralJapanLandingCarrierThreat(snapshot, memory, snapshot.Fleets[0]))
	}

	snapshot, memory = newSnapshot()
	snapshot.Airfields[0].Coastal = 4
	if got := destination(snapshot, memory); got == "1611" {
		t.Fatal("岸炮未清零时不得进入莫尔兹比")
	}

	snapshot, memory = newSnapshot()
	snapshot.Turn = 350
	if got := destination(snapshot, memory); got == "1611" {
		t.Fatal("超过登陆时间窗口后不得沿用旧规则强行冲滩")
	}

	snapshot, memory = newSnapshot()
	snapshot.Airfields[0].Runways, snapshot.Airfields[0].Strength = 3, 5
	if got := destination(snapshot, memory); got != coralForwardHoldCoord {
		t.Fatalf("岸炮已清但航空兵未解决时应只前推待机，不得卸载，实际目的格 %s", got)
	}

	snapshot, memory = newSnapshot()
	snapshot.EnemyAir, _ = json.Marshal([]game.AirContact{{Kind: "cap", Coord: "1611", SizeBand: game.AirSizeLarge}})
	if got := destination(snapshot, memory); got == "1611" {
		t.Fatal("莫尔兹比仍有大规模 CAP 时不得登陆")
	}

	snapshot, memory = newSnapshot()
	snapshot.EnemyAir, _ = json.Marshal([]game.AirContact{{Coord: "1823", SizeBand: game.AirSizeLarge}})
	if got := destination(snapshot, memory); got == "1611" {
		t.Fatal("已发现大型敌方编队接近运输队时不得继续登陆")
	}

	snapshot, memory = newSnapshot()
	addCarrierContact(snapshot, "TF11", "2223")
	if got := destination(snapshot, memory); got == "1611" {
		t.Fatal("美军航母覆盖运输走廊时不得登陆")
	}

	snapshot, memory = newSnapshot()
	snapshot.Fleets = append(snapshot.Fleets, game.FleetGroup{ID: "tf44-ca", FleetID: "TF44", Faction: "A", Coord: "2023", ContactLevel: 3, ContactCapitals: []string{"heavy_cruiser"}})
	if got := destination(snapshot, memory); got == "1611" {
		t.Fatal("美军水面舰队能够截击运输队时不得登陆")
	}

	snapshot, memory = newSnapshot()
	snapshot.Fleets = snapshot.Fleets[:1]
	snapshot.Aviation.Carriers = nil
	if got := destination(snapshot, memory); got == "1611" {
		t.Fatal("祥凤掩护未就位时不得登陆")
	}
}

func TestCoralJapanReconNeverConsumesBombersOrLandAttackers(t *testing.T) {
	strategy := coralJapanStrategy(t)
	snapshot := coralJapanSnapshot()
	addCoralCarrierFleet(snapshot, "MO", "2232", 4, 4, 4)
	snapshot.Airfields = []game.Airfield{
		{ID: "af-b-lae", Faction: "B", Coord: "0910", Type: game.AirfieldMedium, Runways: 2, Strength: 10},
		{ID: "af-b-tulagi", Faction: "B", Coord: "1541", Type: game.AirfieldSeaplane, Runways: 4, Strength: 10},
	}
	snapshot.GroundAircraft = []game.AirUnit{
		{AircraftState: game.AircraftState{ID: "lae-g4m-1", DefinitionID: "g4m", Faction: "B", Kind: "torpedo_bomber", Status: "hangar", BaseRange: 40}, CarrierID: "af-b-lae"},
		{AircraftState: game.AircraftState{ID: "tulagi-h6k-1", DefinitionID: "h6k", Faction: "B", Kind: "recon", Seaplane: true, Status: "hangar", BaseRange: 48}, CarrierID: "af-b-tulagi"},
		{AircraftState: game.AircraftState{ID: "tulagi-e13a-1", DefinitionID: "seaplane", Faction: "B", Kind: "recon", Seaplane: true, Status: "hangar", BaseRange: 14}, CarrierID: "af-b-tulagi"},
	}
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	orders := strategy.planRecon(snapshot, memory, map[string]bool{})
	if len(orders) != 2 {
		t.Fatalf("图拉吉应按机型分别派出 H6K 和 E13A 共 2 组侦察，实际 %d：%+v", len(orders), orders)
	}
	for _, order := range orders {
		for _, id := range order.AircraftIDs {
			if id == "lae-g4m-1" || id[:2] == "MO" {
				t.Fatalf("侦察不应抽调陆攻或航母攻击机：%s", id)
			}
		}
	}
}

func jsonCopy(src any, dst any) {
	data, _ := json.Marshal(src)
	_ = json.Unmarshal(data, dst)
}

// windViewForSim 给模拟快照补上风场视图，让甲板风向评分在整局对跑里生效。
func windViewForSim(state game.State, faction string) *game.WindView {
	var view game.WindView
	jsonCopy(game.VisibleWind(state, faction), &view)
	return &view
}

func snapshotFromEngineState(state game.State, faction string) *Snapshot {
	var clock *Clock
	if clockRaw := game.Clock(state); clockRaw != nil {
		var c Clock
		jsonCopy(clockRaw, &c)
		clock = &c
	}
	var deployZone DeployZone
	if zone := game.DeployZoneView(state, faction); zone != nil {
		jsonCopy(zone, &deployZone)
	}
	var entry Entry
	jsonCopy(game.EntryDeploymentView(state, faction), &entry)
	var airfields []game.Airfield
	jsonCopy(game.VisibleAirfields(state, faction), &airfields)
	enemyAirBytes, _ := json.Marshal(game.VisibleEnemyAir(state, faction))
	return &Snapshot{
		Summary: Summary{
			Turn:       state.Turn,
			Phase:      state.Phase,
			Scenario:   Scenario{ID: state.ScenarioID, Name: state.ScenarioName},
			You:        gqcli.Player{Faction: faction},
			Objectives: state.Objectives,
			Outcome:    state.Outcome,
		},
		Map:                game.MapForView(state.Map),
		Wind:               windViewForSim(state, faction),
		Fleets:             game.VisibleFleets(state, faction),
		Aviation:           game.VisibleAviation(state, faction),
		Airfields:          airfields,
		GroundAircraft:     game.GroundAircraftView(state, faction),
		GroundAir:          game.VisibleGroundAir(state, faction),
		GroundTasks:        game.GroundAviationView(state, faction).Tasks,
		Submarines:         game.VisibleSubmarines(state, faction),
		ShoreSupplies:      game.VisibleShoreSupplies(state, faction),
		EnemyShoreSupplies: game.VisibleEnemyShoreSupplies(state, faction),
		BaseSupplies:       game.VisibleBaseSupplies(state, faction),
		EnemyBaseSupplies:  game.VisibleEnemyBaseSupplies(state, faction),
		Scores:             game.VictoryPoints(state),
		Clock:              clock,
		DeployZone:         deployZone,
		Entry:              entry,
		EnemyAir:           enemyAirBytes,
		RadioUsed:          game.VisibleRadioUsage(state, faction),
	}
}

func applyBotOrderInSim(state *game.State, faction string, order game.Order) error {
	if err := game.ValidateOrder(*state, faction, order); err != nil {
		return err
	}
	switch order.Type {
	case "SET_HEADING":
		game.SetFleetHeading(state, game.FleetKey(state.Units[order.UnitID]), order.Heading)
	case "SET_LOADOUT":
		game.ApplyLoadoutOrder(state, order)
	case "SET_AUTO_NAV":
		game.ApplyNavOrder(state, order)
	case "SET_ENGAGEMENT":
		game.ApplyEngagementOrder(state, order)
	case "DEPLOY_SUB":
		game.ApplySubDeploy(state, order)
	case "SPLIT_FLEET":
		game.ApplySplitFleet(state, order)
	case "BEGIN_ENTRY":
		game.BeginEntryDeployment(state, faction)
	case "CONFIRM_ENTRY":
		game.ConfirmEntryDeployment(state, faction)
	case "SET_MOVE":
		if state.Phase == game.PhaseDeploy || game.InEntryDeployment(*state, faction) {
			game.ApplyDeployMove(state, order)
		}
	case "LAUNCH_CAP", "LAUNCH_ASW", "LAUNCH_RECON", "LAUNCH_STRIKE", "LAUNCH_COVER", "LAUNCH_TRANSFER", "PREPARE_AIR", "LIFT_TO_DECK", "RETURN_TO_HANGAR", "RECOVER_AIR", "PRIORITIZE_AIR_TASK", "SET_STRIKE_TARGET", "SET_STRIKE_DISPERSION", "ARM_AIR", "SET_AIR_CYCLE":
		if game.IsAirfieldOrder(*state, order) {
			game.ApplyGroundAirOrder(state, order)
		} else {
			game.ApplyAirOrder(state, order)
		}
	default:
		game.ApplyImmediateOrganization(state, order)
	}
	return nil
}

func TestCoralJapanRabaulTransfersToLaeAndLaePrioritizesMoresbyWithFullEscort(t *testing.T) {
	strategy := coralJapanStrategy(t)
	snapshot := coralJapanSnapshot()
	snapshot.Airfields = []game.Airfield{
		{ID: "af-a-moresby", Faction: "A", Name: "莫尔兹比港机场", Coord: "1611", Type: game.AirfieldLarge, Runways: 3, Strength: 10},
		{ID: "af-b-rabaul", Faction: "B", Name: "拉包尔机场", Coord: "0224", Type: game.AirfieldMedium, Runways: 2, Strength: 10},
		{ID: "af-b-lae", Faction: "B", Name: "莱城机场", Coord: "0910", Type: game.AirfieldMedium, Runways: 2, Strength: 10},
	}
	for i := 1; i <= 5; i++ {
		snapshot.GroundAircraft = append(snapshot.GroundAircraft, game.AirUnit{
			AircraftState: game.AircraftState{
				ID: fmt.Sprintf("rabaul-a6m-%d", i), DefinitionID: "a6m", Faction: "B",
				Kind: "fighter", Status: "hangar", BaseRange: 32, AirCombat: 3,
			},
			CarrierID: "af-b-rabaul",
		})
		snapshot.GroundAircraft = append(snapshot.GroundAircraft, game.AirUnit{
			AircraftState: game.AircraftState{
				ID: fmt.Sprintf("lae-g4m-%d", i), DefinitionID: "g4m", Faction: "B",
				Kind: "torpedo_bomber", Status: "hangar", BaseRange: 40, AntiShip: 2, AntiGround: 2, BombCapable: true, TorpedoCapable: true,
			},
			CarrierID: "af-b-lae",
		})
	}
	for i := 1; i <= 5; i++ {
		snapshot.GroundAircraft = append(snapshot.GroundAircraft, game.AirUnit{
			AircraftState: game.AircraftState{
				ID: fmt.Sprintf("lae-a6m-%d", i), DefinitionID: "a6m", Faction: "B",
				Kind: "fighter", Status: "hangar", BaseRange: 32, AirCombat: 3,
			},
			CarrierID: "af-b-lae",
		})
	}
	// 场上存在外围美军巡洋舰接触和 24 hex 外的远海美军航母接触：莱城陆攻不应被分心，应继续全力砸莫尔兹比
	snapshot.Fleets = append(snapshot.Fleets,
		game.FleetGroup{ID: "tf44-ca", FleetID: "TF44", Faction: "A", Coord: "2216", ContactLevel: 3, ContactStaleTurns: 0, ContactCapitals: []string{"heavy_cruiser"}},
		game.FleetGroup{ID: "tf17-cv", FleetID: "TF17", Faction: "A", Coord: "3220", ContactLevel: 3, ContactStaleTurns: 0, ContactCapitals: []string{"carrier"}},
	)

	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	orders := strategy.Plan(snapshot, memory)

	for _, capOrder := range ordersOfType(orders, "LAUNCH_CAP") {
		for _, id := range capOrder.AircraftIDs {
			if id[:6] == "rabaul" {
				t.Fatalf("莱城健康时拉包尔不应留守本地 CAP，应前推支援莱城：%+v", capOrder)
			}
		}
	}
	transfers := ordersOfType(orders, "LAUNCH_TRANSFER")
	if len(transfers) == 0 || transfers[0].Coord != "0910" {
		t.Fatalf("拉包尔零战/陆攻应转场前推合流到莱城 0910，实际 %+v", transfers)
	}
	strikes := ordersOfType(orders, "LAUNCH_STRIKE")
	if len(strikes) != 1 || strikes[0].Coord != "1611" {
		t.Fatalf("莫尔兹比未压瘫时莱城陆攻应全力集火 1611 而非去追外围水面舰，实际 %+v", strikes)
	}
	escortCount := 0
	for _, id := range strikes[0].AircraftIDs {
		if len(id) >= 7 && id[:7] == "lae-a6m" {
			escortCount++
		}
	}
	if escortCount != 4 {
		t.Fatalf("莱城留 1 架 CAP 后其余 4 架零战应全部护航陆攻强攻莫尔兹比，实际 %d 架：%v", escortCount, strikes[0].AircraftIDs)
	}
}

func TestCoralJapanMainSupportsMoresbyWhenGroundBombersAreInsufficient(t *testing.T) {
	strategy := coralJapanStrategy(t)
	snapshot := coralJapanSnapshot()
	snapshot.Turn = 145
	addCoralCarrierFleet(snapshot, "MO", "2118", 5, 6, 8)
	snapshot.Airfields = []game.Airfield{
		{ID: "af-a-moresby", Faction: "A", Name: "莫尔兹比港机场", Coord: "1611", Type: game.AirfieldLarge, Runways: 3, Strength: 10},
		{ID: "af-b-lae", Faction: "B", Name: "莱城机场", Coord: "0910", Type: game.AirfieldMedium, Runways: 2, Strength: 10},
	}
	for i := 0; i < 2; i++ {
		snapshot.GroundAircraft = append(snapshot.GroundAircraft, game.AirUnit{
			AircraftState: game.AircraftState{
				ID: fmt.Sprintf("lae-g4m-%d", i), DefinitionID: "g4m", Faction: "B",
				Kind: "torpedo_bomber", Status: "hangar", BaseRange: 40, AntiShip: 2, AntiGround: 2, BombCapable: true,
			},
			CarrierID: "af-b-lae",
		})
	}
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	orders := strategy.Plan(snapshot, memory)
	moHitMoresby := false
	for _, strike := range ordersOfType(orders, "LAUNCH_STRIKE") {
		if len(strike.AircraftIDs) > 0 && strike.AircraftIDs[0][:2] == "MO" && strike.Coord == "1611" {
			moHitMoresby = true
		}
	}
	if !moHitMoresby {
		t.Fatalf("岸基攻击机不足且莫尔兹比仍活跃时，MO 应出动舰载机协助压制 1611，实际 %+v", ordersOfType(orders, "LAUNCH_STRIKE"))
	}
	if memory.Movements["MO"].Kind != movementSupport || memory.Movements["MO"].Objective != "1611" {
		t.Fatalf("岸基攻击机不足且莫尔兹比活跃时，MO 应转入压制莫尔兹比阵位，实际 %+v", memory.Movements["MO"])
	}
}

func TestCoralJapanFullScenarioExecution(t *testing.T) {
	scenario, gameMap, catalog, err := game.LoadScenario("../../content", "_coral_real")
	if err != nil {
		t.Fatalf("加载珊瑚海剧本失败：%v", err)
	}
	// 这些随机整局用于检查侦察、打击、护航与登陆闸门在长期对抗中不会失效。
	// 是否卸载由战场条件决定；满足全部许可后的实际投送由确定性整局单独验证。
	for _, seed := range []uint64{1, 5, 7, 42, 101, 2026} {
		state, err := game.NewState(scenario, gameMap, catalog, seed)
		if err != nil {
			t.Fatalf("seed=%d 初始化珊瑚海状态失败：%v", seed, err)
		}
		usBot, err := NewStrategy("coral")
		if err != nil {
			t.Fatal(err)
		}
		jpBot, err := NewStrategy("coral_japan")
		if err != nil {
			t.Fatal(err)
		}
		usMem := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}, Objectives: map[string]ObjectiveMemory{}}
		jpMem := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}, Objectives: map[string]ObjectiveMemory{}}

		// 部署阶段
		for _, side := range []struct {
			faction string
			bot     *HeuristicStrategy
			mem     *Memory
		}{{"A", usBot, usMem}, {"B", jpBot, jpMem}} {
			snap := snapshotFromEngineState(state, side.faction)
			for _, order := range side.bot.Plan(snap, side.mem) {
				if err := applyBotOrderInSim(&state, side.faction, order); err != nil && side.faction == "B" {
					t.Fatalf("seed=%d 日军部署命令被引擎拒绝：%+v -> %v", seed, order, err)
				}
			}
		}
		game.StartBattle(&state)

		jpOrdersTotal := 0
		jpRejected := 0
		jpReconOrders := 0
		jpStrikeOrders := 0
		jpCoverOrders := 0
		jpLoadoutOrders := 0
		for step := 0; step < 360 && state.Outcome == nil; step++ {
			usSnap := snapshotFromEngineState(state, "A")
			for _, order := range usBot.Plan(usSnap, usMem) {
				_ = applyBotOrderInSim(&state, "A", order)
			}
			jpSnap := snapshotFromEngineState(state, "B")
			for _, order := range jpBot.Plan(jpSnap, jpMem) {
				jpOrdersTotal++
				switch order.Type {
				case "LAUNCH_RECON":
					jpReconOrders++
				case "LAUNCH_STRIKE":
					jpStrikeOrders++
				case "LAUNCH_COVER":
					jpCoverOrders++
				case "SET_LOADOUT":
					jpLoadoutOrders++
				}
				if err := applyBotOrderInSim(&state, "B", order); err != nil {
					jpRejected++
					if jpRejected <= 10 {
						t.Logf("seed=%d 回合 %d 日军命令被拒：%+v -> %v", seed, state.Turn, order, err)
					}
				}
			}
			game.ResolveOrders(&state, nil)
			state.Turn++
		}
		scores := game.VictoryPoints(state)
		moresby := state.Airfields["af-a-moresby"]
		delivered := state.ShoreSupplies["B|1611"]
		usCVs, jpCVs := 0, 0
		for _, u := range state.Units {
			if game.IsCarrier(u) && u.Strength > 0 {
				if u.Faction == "A" {
					usCVs++
				} else {
					jpCVs++
				}
			}
		}
		t.Logf("seed=%d 珊瑚海实盘结束：turn=%d outcome=%+v VP(A=%.1f, B=%.1f) 滩头物资=%d 莫尔兹比HP=%d 存活航母(A=%d,B=%d) 日军命令=%d(被拒=%d recon=%d strike=%d cover=%d loadout=%d)",
			seed, state.Turn, state.Outcome, scores["A"], scores["B"], delivered, moresby.Strength, usCVs, jpCVs,
			jpOrdersTotal, jpRejected, jpReconOrders, jpStrikeOrders, jpCoverOrders, jpLoadoutOrders)

		if jpReconOrders == 0 || jpStrikeOrders == 0 || jpCoverOrders == 0 || jpLoadoutOrders == 0 {
			t.Fatalf("seed=%d 日军应完整执行侦察/打击/护航掩护/换弹逻辑：recon=%d strike=%d cover=%d loadout=%d",
				seed, jpReconOrders, jpStrikeOrders, jpCoverOrders, jpLoadoutOrders)
		}
		if jpRejected > 0 {
			t.Fatalf("seed=%d 日军命令不应被引擎拒绝，共被拒 %d/%d 条", seed, jpRejected, jpOrdersTotal)
		}
	}
}
