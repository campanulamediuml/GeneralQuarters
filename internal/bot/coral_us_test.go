package bot

import (
	"fmt"
	"strings"
	"testing"

	"generalquarters/internal/game"
	"generalquarters/internal/gqcli"
)

func coralUSStrategy(t *testing.T) *HeuristicStrategy {
	t.Helper()
	strategy, err := NewStrategy("coral_us")
	if err != nil {
		t.Fatal(err)
	}
	return strategy
}

func coralUSSnapshot() *Snapshot {
	return &Snapshot{
		Summary: Summary{
			Turn: 40, Phase: game.PhaseBattle, Scenario: Scenario{ID: "_coral_real"}, You: gqcli.Player{Faction: "A"},
			Objectives: []game.Objective{
				{ID: "moresby-supply", Kind: game.ObjectiveSupplies, Faction: "B", Coord: "1611", Value: 20},
			},
		},
		Map:                game.MapDefinition{Rows: 52, Cols: 64},
		Clock:              &Clock{ServiceOpen: true, LaunchOpen: true, NightInTurns: 35, TurnMinutes: 20},
		EnemyShoreSupplies: map[string]int{},
	}
}

func addCoralUSCarrierFleet(snapshot *Snapshot, fleetID, coord string, diveBombers, torpedoBombers, fighters int) {
	carrierID := fleetID + "-cv"
	carrier := game.Unit{ID: carrierID, Type: "CV", FleetID: fleetID, Faction: "A", Coord: coord, Strength: 3}
	snapshot.Fleets = append(snapshot.Fleets, game.FleetGroup{
		ID: carrierID, FleetID: fleetID, Faction: "A", Coord: coord,
		Members: []game.Unit{carrier}, MoveKnots: 30,
	})
	status := game.CarrierAirStatus{UnitID: carrierID, Faction: "A", DeckLength: 8, DeckCapacity: 8}
	for i := 0; i < diveBombers; i++ {
		status.Aircraft = append(status.Aircraft, game.AirUnit{
			AircraftState: game.AircraftState{
				ID: fmt.Sprintf("%s-sbd-%02d", fleetID, i), DefinitionID: "dive_bomber", Faction: "A",
				Kind: "dive_bomber", Status: "hangar", BaseRange: 13, AntiShip: 2, AntiGround: 2, BombCapable: true,
			},
			CarrierID: carrierID,
		})
	}
	for i := 0; i < torpedoBombers; i++ {
		status.Aircraft = append(status.Aircraft, game.AirUnit{
			AircraftState: game.AircraftState{
				ID: fmt.Sprintf("%s-tbd-%02d", fleetID, i), DefinitionID: "torpedo_bomber", Faction: "A",
				Kind: "torpedo_bomber", Status: "hangar", BaseRange: 9, AntiShip: 1, AntiGround: 2, BombCapable: true, TorpedoCapable: true,
			},
			CarrierID: carrierID,
		})
	}
	for i := 0; i < fighters; i++ {
		status.Aircraft = append(status.Aircraft, game.AirUnit{
			AircraftState: game.AircraftState{
				ID: fmt.Sprintf("%s-f4f-%02d", fleetID, i), DefinitionID: "fighter", Faction: "A",
				Kind: "fighter", Status: "hangar", BaseRange: 15, AirCombat: 2, BombCapable: true,
			},
			CarrierID: carrierID,
		})
	}
	snapshot.Aviation.Carriers = append(snapshot.Aviation.Carriers, status)
	snapshot.Aviation.DeckCycle = true
}

func addEnemyCarrierContactForUS(snapshot *Snapshot, fleetID, coord string) {
	snapshot.Fleets = append(snapshot.Fleets, game.FleetGroup{
		ID: fleetID + "-cv", FleetID: fleetID, Faction: "B", Coord: coord,
		ContactLevel: 3, ContactStaleTurns: 0, ContactCapitals: []string{"carrier", "carrier"}, ContactSize: "large",
	})
}

func TestCoralUSDeploymentChokesDebyneAndForwardPositionsCarriers(t *testing.T) {
	strategy := coralUSStrategy(t)
	snapshot := coralUSSnapshot()
	snapshot.Phase = game.PhaseDeploy
	snapshot.Fleets = []game.FleetGroup{
		{ID: "tf11-cv", FleetID: "TF11", Faction: "A", LegalMoves: []string{"2644", "3454", "2745"}},
		{ID: "tf17-cv", FleetID: "TF17", Faction: "A", LegalMoves: []string{"2644", "3454", "2745"}},
		{ID: "tf44-ca", FleetID: "TF44", Faction: "A", LegalMoves: []string{"2644", "3454", "2745"}},
	}
	for i := 0; i < 6; i++ {
		snapshot.Submarines = append(snapshot.Submarines, game.Submarine{ID: fmt.Sprintf("us-sub-%d", i), Faction: "A"})
	}
	orders := strategy.planDeployment(snapshot)
	subs := []string{}
	moves := map[string]string{}
	for _, order := range orders {
		if order.Type == "DEPLOY_SUB" {
			subs = append(subs, order.Coord)
		}
		if order.Type == "SET_MOVE" {
			moves[order.UnitID] = order.Coord
		}
	}
	if len(subs) != 6 {
		t.Fatalf("应部署 6 艘 S 级潜艇，实际 %d", len(subs))
	}
	if subs[0] != "2022" || subs[1] != "2119" {
		t.Fatalf("前 2 艘潜艇应封锁德伯因南口 2022/2119，实际 %v", subs)
	}
	if moves["tf11-cv"] == "3454" || moves["tf17-cv"] == "3454" {
		t.Fatalf("航母不应部署到东南后方 3454，实际 %+v", moves)
	}
}

func TestCoralUSSBDRangeLayeringExcludesShortRangeTBDAtRange8AndStaging(t *testing.T) {
	strategy := coralUSStrategy(t)
	snapshot := coralUSSnapshot()
	addCoralUSCarrierFleet(snapshot, "TF17", "2428", 9, 3, 5)
	// 距离 8 hex 的日军航母（SBD 副油箱半径 8 可打，TBD 半径 5 不可打）
	addEnemyCarrierContactForUS(snapshot, "MO", "2436")

	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	orders := strategy.Plan(snapshot, memory)
	strikes := ordersOfType(orders, "LAUNCH_STRIKE")
	if len(strikes) != 1 || strikes[0].TargetFleetID != "MO" {
		t.Fatalf("距离 8 hex 时 TF17 应向 MO 发起远程 SBD 打击，实际 %+v", strikes)
	}
	sbdCount := 0
	for _, id := range strikes[0].AircraftIDs {
		if strings.Contains(id, "-tbd-") {
			t.Fatalf("距离 8 hex 的远程波次不应混入短腿 TBD：%v", strikes[0].AircraftIDs)
		}
		if strings.Contains(id, "-sbd-") {
			sbdCount++
		}
	}
	if sbdCount != 9 {
		t.Fatalf("应投入全部 9 架 SBD，实际 %d", sbdCount)
	}

	// 无敌舰目标时：机库预整备也不应把 TBD 混进远程骨干预备波
	snapshot2 := coralUSSnapshot()
	addCoralUSCarrierFleet(snapshot2, "TF11", "2428", 9, 3, 5)
	memory2 := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	orders2 := strategy.Plan(snapshot2, memory2)
	staged := ordersOfType(orders2, "LAUNCH_STRIKE")
	if len(staged) != 1 || staged[0].Coord != "" {
		t.Fatalf("无敌舰目标时应在机库预整备远程对舰波，实际 %+v", staged)
	}
	for _, id := range staged[0].AircraftIDs {
		if strings.Contains(id, "-tbd-") {
			t.Fatalf("机库预整备波次不应混入短腿 TBD：%v", staged[0].AircraftIDs)
		}
	}
}

func TestCoralUSNightPressClosesRangeToBreakKiting(t *testing.T) {
	strategy := coralUSStrategy(t)
	snapshot := coralUSSnapshot()
	snapshot.Clock = &Clock{ServiceOpen: false, LaunchOpen: false, Night: true, NightInTurns: -1, TurnMinutes: 20}
	addCoralUSCarrierFleet(snapshot, "TF11", "2629", 9, 3, 5)
	addCoralUSCarrierFleet(snapshot, "TF17", "2628", 9, 3, 4)
	// 日军 MO 位于 2639（距离 11 hex）
	addEnemyCarrierContactForUS(snapshot, "MO", "2639")

	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	orders := strategy.planMovement(snapshot, memory)
	navs := ordersOfType(orders, "SET_AUTO_NAV")
	if len(navs) != 2 {
		t.Fatalf("双航母夜间应协同前压卡位，实际 %+v", navs)
	}
	for _, nav := range navs {
		dist := game.Distance(nav.Coord, "2639")
		if dist < 6 || dist > 9 {
			t.Fatalf("夜间卡位目标 %s 距敌航母 %d hex，期望在 6–9 hex 内既避开夜战突袭又准备黎明贴脸", nav.Coord, dist)
		}
	}
}

func TestCoralUSSurfaceRaiderInterceptsTransportAndClearsBeach(t *testing.T) {
	strategy := coralUSStrategy(t)
	ca := game.Unit{ID: "a-ca-06", Type: "CA", FleetID: "TF44", Faction: "A", Coord: "2119"}
	snapshot := coralUSSnapshot()
	snapshot.Fleets = append(snapshot.Fleets, game.FleetGroup{
		ID: "a-ca-06", FleetID: "TF44", Faction: "A", Coord: "2119", Members: []game.Unit{ca}, MoveKnots: 30,
	})
	snapshot.EnemyShoreSupplies["1611"] = 6
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}

	navs := ordersOfType(strategy.planMovement(snapshot, memory), "SET_AUTO_NAV")
	if len(navs) != 1 || navs[0].Coord != "1611" || navs[0].Engagement != "aggressive" {
		t.Fatalf("莫尔兹比出现日军滩头物资且无敌航母威慑时，TF44 应积极直冲 1611 清滩，实际 %+v", navs)
	}

	// 清空滩头物资后，若发现逼近的日军运输队 6DS，TF44 应积极拦截
	snapshot.EnemyShoreSupplies["1611"] = 0
	snapshot.Fleets = append(snapshot.Fleets, game.FleetGroup{
		ID: "b-6ds-trs-01", FleetID: "6DS", Faction: "B", Coord: "1815",
		ContactLevel: 3, ContactStaleTurns: 0, Members: []game.Unit{{ID: "b-6ds-trs-01", Type: "TRS"}},
	})
	memory2 := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	navs2 := ordersOfType(strategy.planMovement(snapshot, memory2), "SET_AUTO_NAV")
	if len(navs2) != 1 || navs2[0].Coord != "1815" || navs2[0].Engagement != "aggressive" {
		t.Fatalf("发现日军运输队 6DS 时 TF44 应积极拦截，实际 %+v", navs2)
	}
}

func TestCoralUSTownsvilleTransfersToMoresbyAndMoresbyMaintainsFourCAP(t *testing.T) {
	strategy := coralUSStrategy(t)
	snapshot := coralUSSnapshot()
	snapshot.Airfields = []game.Airfield{
		{ID: "af-a-moresby", Faction: "A", Name: "莫尔兹比港机场", Coord: "1611", Type: game.AirfieldLarge, Runways: 3, Strength: 10},
		{ID: "af-a-townsville", Faction: "A", Name: "汤斯维尔机场", Coord: "4410", Type: game.AirfieldLarge, Runways: 3, Strength: 10},
	}
	for i := 1; i <= 4; i++ {
		snapshot.GroundAircraft = append(snapshot.GroundAircraft, game.AirUnit{
			AircraftState: game.AircraftState{
				ID: fmt.Sprintf("af-a-townsville-b17-%d", i), DefinitionID: "b17", Faction: "A",
				Kind: "strategic_bomber", Status: "hangar", BaseRange: 37, AntiShip: 1, AntiGround: 2, BombCapable: true,
			},
			CarrierID: "af-a-townsville",
		})
		snapshot.GroundAircraft = append(snapshot.GroundAircraft, game.AirUnit{
			AircraftState: game.AircraftState{
				ID: fmt.Sprintf("af-a-townsville-p40-%d", i), DefinitionID: "p40", Faction: "A",
				Kind: "fighter", Status: "hangar", BaseRange: 17, AirCombat: 2, BombCapable: true,
			},
			CarrierID: "af-a-townsville",
		})
	}
	for i := 1; i <= 5; i++ {
		snapshot.GroundAircraft = append(snapshot.GroundAircraft, game.AirUnit{
			AircraftState: game.AircraftState{
				ID: fmt.Sprintf("af-a-moresby-p39-%d", i), DefinitionID: "p39", Faction: "A",
				Kind: "fighter", Status: "hangar", BaseRange: 11, AirCombat: 1,
			},
			CarrierID: "af-a-moresby",
		})
	}
	snapshot.GroundAircraft = append(snapshot.GroundAircraft, game.AirUnit{
		AircraftState: game.AircraftState{
			ID: "af-a-moresby-p40-1", DefinitionID: "p40", Faction: "A",
			Kind: "fighter", Status: "hangar", BaseRange: 17, AirCombat: 2, BombCapable: true,
		},
		CarrierID: "af-a-moresby",
	})

	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	orders := strategy.Plan(snapshot, memory)

	moresbyCAP := 0
	for _, capOrder := range ordersOfType(orders, "LAUNCH_CAP") {
		for _, id := range capOrder.AircraftIDs {
			if strings.HasPrefix(id, "af-a-townsville-") {
				t.Fatalf("后方汤斯维尔不应留守 CAP 浪费 P-40：%v", capOrder.AircraftIDs)
			}
			if strings.HasPrefix(id, "af-a-moresby-") {
				moresbyCAP++
			}
		}
	}
	if moresbyCAP != 4 {
		t.Fatalf("莫尔兹比机场应维持 4 架 CAP，实际 %d", moresbyCAP)
	}

	transfers := ordersOfType(orders, "LAUNCH_TRANSFER")
	if len(transfers) == 0 || transfers[0].Coord != "1611" {
		t.Fatalf("汤斯维尔后方飞机应前推转场到莫尔兹比 1611，实际 %+v", transfers)
	}
}

func TestCoralUSCruiserSOCJoinsExistingSBDReconTaskWithoutConsumingSlot(t *testing.T) {
	strategy := coralUSStrategy(t)
	snapshot := coralUSSnapshot()
	cv := game.Unit{ID: "a-cv-01", Type: "CV", FleetID: "TF11", Faction: "A", Coord: "2428", Strength: 4}
	ca1 := game.Unit{ID: "a-ca-01", Type: "CA", FleetID: "TF11", Faction: "A", Coord: "2428", Strength: 3}
	ca2 := game.Unit{ID: "a-ca-02", Type: "CA", FleetID: "TF11", Faction: "A", Coord: "2428", Strength: 3}
	snapshot.Fleets = append(snapshot.Fleets, game.FleetGroup{
		ID: "a-cv-01", FleetID: "TF11", Faction: "A", Coord: "2428",
		Members: []game.Unit{cv, ca1, ca2}, MoveKnots: 30,
	})
	snapshot.Aviation.Carriers = []game.CarrierAirStatus{
		{
			UnitID: "a-cv-01", Faction: "A", DeckLength: 8, DeckCapacity: 8,
			Aircraft: []game.AirUnit{
				{AircraftState: game.AircraftState{ID: "a-cv-01-sbd-1", DefinitionID: "dive_bomber", Faction: "A", Kind: "dive_bomber", Status: "recon", TaskID: "recon-tf11-1", TaskKind: "recon", Heading: "NW", SectorWidth: 120, BaseRange: 13}, CarrierID: "a-cv-01"},
			},
		},
		{
			UnitID: "a-ca-01", Faction: "A", DeckLength: 1, DeckCapacity: 1,
			Aircraft: []game.AirUnit{
				{AircraftState: game.AircraftState{ID: "a-ca-01-soc-1", DefinitionID: "seaplane", Faction: "A", Kind: "recon", Seaplane: true, Status: "hangar", BaseRange: 9}, CarrierID: "a-ca-01"},
			},
		},
		{
			UnitID: "a-ca-02", Faction: "A", DeckLength: 1, DeckCapacity: 1,
			Aircraft: []game.AirUnit{
				{AircraftState: game.AircraftState{ID: "a-ca-02-soc-1", DefinitionID: "seaplane", Faction: "A", Kind: "recon", Seaplane: true, Status: "hangar", BaseRange: 9}, CarrierID: "a-ca-02"},
			},
		},
	}
	snapshot.Aviation.Tasks = []game.AirTask{
		{
			ID: "recon-tf11-1", Kind: "recon", FleetID: "TF11", Heading: "NW", SectorWidth: 120, AirborneCount: 1,
			Aircraft: []game.AirUnit{{AircraftState: game.AircraftState{ID: "a-cv-01-sbd-1", Kind: "dive_bomber", TaskID: "recon-tf11-1", TaskKind: "recon"}}},
		},
	}

	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	orders := strategy.planRecon(snapshot, memory, map[string]bool{})
	recons := ordersOfType(orders, "LAUNCH_RECON")
	if len(recons) != 1 {
		t.Fatalf("应派出一批 SOC 加入已有 SBD 侦察组，实际：%+v", recons)
	}
	if recons[0].TaskID != "recon-tf11-1" || recons[0].Heading != "" {
		t.Fatalf("SOC 应通过 TaskID 加入已有侦察组而不新开槽位，实际：%+v", recons[0])
	}
	if len(recons[0].AircraftIDs) != 2 {
		t.Fatalf("同舰队 2 架闲置 SOC 应合并加入该侦察组，实际：%v", recons[0].AircraftIDs)
	}
}

func TestCoralUSDaytimeRefusesToChaseFullStrengthKitingMO(t *testing.T) {
	strategy := coralUSStrategy(t)
	snapshot := coralUSSnapshot()
	addCoralUSCarrierFleet(snapshot, "TF11", "2626", 9, 3, 5)
	addCoralUSCarrierFleet(snapshot, "TF17", "2625", 9, 3, 4)
	// 白天距离 10 hex 的满编双航母 MO（我方打不到、对方正好放风筝）
	addEnemyCarrierContactForUS(snapshot, "MO", "2636")

	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	orders := strategy.planMovement(snapshot, memory)
	navs := ordersOfType(orders, "SET_AUTO_NAV")
	if len(navs) != 2 {
		t.Fatalf("双航母应同步做出规避移动，实际 %+v", navs)
	}
	if memory.Movements["TF11"].Kind != movementWithdraw {
		t.Fatalf("白天 10 hex 面对满编双航母 MO 不应硬冲吃风筝，期望 withdraw，实际 %+v", memory.Movements["TF11"])
	}
	for _, nav := range navs {
		if dist := game.Distance(nav.Coord, "2636"); dist < 12 {
			t.Fatalf("白天规避目标 %s 距 MO 仅 %d hex，应拉出 12 hex 以上脱离打击圈", nav.Coord, dist)
		}
	}

	// 若目标换成孤立单航母 6S（祥凤），2 CV 打 1 CVL 占优时应坚决压进吃掉
	snapshot2 := coralUSSnapshot()
	addCoralUSCarrierFleet(snapshot2, "TF11", "2626", 9, 3, 5)
	addCoralUSCarrierFleet(snapshot2, "TF17", "2625", 9, 3, 4)
	snapshot2.Fleets = append(snapshot2.Fleets, game.FleetGroup{
		ID: "6s-cvl", FleetID: "6S", Faction: "B", Coord: "2020",
		ContactLevel: 3, ContactStaleTurns: 0, ContactCapitals: []string{"carrier", "heavy_cruiser"}, ContactSize: "medium",
	})
	memory2 := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	_ = strategy.planMovement(snapshot2, memory2)
	if memory2.Movements["TF11"].Kind != movementApproach || game.Distance(memory2.Movements["TF11"].Destination, "2020") > 8 {
		t.Fatalf("面对孤立单航母 6S 时双航母应果断前压打击，实际 %+v", memory2.Movements["TF11"])
	}
}

func TestCoralUSAdvantagePreserveWithdrawsAndResumesOnMoresbyCrisis(t *testing.T) {
	strategy := coralUSStrategy(t)
	snapshot := coralUSSnapshot()
	snapshot.Scores = map[string]float64{"A": 18, "B": 4}
	addCoralUSCarrierFleet(snapshot, "TF11", "2628", 9, 3, 5)
	addCoralUSCarrierFleet(snapshot, "TF17", "2627", 9, 3, 4)
	// MO 就在 7 hex 附近，但美军战果已经明显领先且莫尔兹比安全 -> 优势撤退保全
	addEnemyCarrierContactForUS(snapshot, "MO", "2635")

	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	_ = strategy.planMovement(snapshot, memory)
	if memory.Movements["TF11"].Kind != movementWithdraw || memory.Movements["TF17"].Kind != movementWithdraw {
		t.Fatalf("明显领先且莫尔兹比安全时双航母应转入优势撤退保全，实际 TF11=%+v TF17=%+v", memory.Movements["TF11"], memory.Movements["TF17"])
	}
	if dist := game.Distance(memory.Movements["TF11"].Destination, "2635"); dist < 12 {
		t.Fatalf("优势撤退目标 %s 应明显拉开距 MO 的距离（>= 12 hex），实际 %d", memory.Movements["TF11"].Destination, dist)
	}

	// 一旦莫尔兹比出现滩头物资，立刻中止保全模式北上救火
	snapshot.Turn = 41
	snapshot.EnemyShoreSupplies["1611"] = 4
	snapshot.Fleets = snapshot.Fleets[:2] // 清除 MO 接触，专看救火响应
	_ = strategy.planMovement(snapshot, memory)
	if memory.Movements["TF11"].Kind == movementWithdraw {
		t.Fatalf("莫尔兹比出现日军滩头物资时应立刻中止保全撤退北上清滩，实际 %+v", memory.Movements["TF11"])
	}
}

func TestCoralUSHalfStrengthCarrierPreservesSelfAndSoloCVAvoidsTwoCV(t *testing.T) {
	strategy := coralUSStrategy(t)
	snapshot := coralUSSnapshot()
	snapshot.Clock = &Clock{ServiceOpen: false, LaunchOpen: false, Night: true, NightInTurns: -1, TurnMinutes: 20}
	addCoralUSCarrierFleet(snapshot, "TF11", "2628", 9, 3, 5)
	addCoralUSCarrierFleet(snapshot, "TF17", "2627", 9, 3, 4)
	// 列克星敦 4 血掉到 2 血（半血重创）
	snapshot.Fleets[0].Members[0].MaxStrength = 4
	snapshot.Fleets[0].Members[0].Strength = 2
	addEnemyCarrierContactForUS(snapshot, "MO", "2638")

	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	_ = strategy.planMovement(snapshot, memory)
	if memory.Movements["TF11"].Kind != movementWithdraw {
		t.Fatalf("列克星敦掉至半血 2/4 时应立刻提前止损脱离，实际 %+v", memory.Movements["TF11"])
	}
	if memory.Movements["TF17"].Kind != movementWithdraw {
		t.Fatalf("仅剩单艘健康约克城面对满编双航母 MO 时，不应夜间 1 打 2 硬刚，实际 %+v", memory.Movements["TF17"])
	}
}

func TestCoralUSBlindAirAttackEvadesWithoutEnemyCarrierContact(t *testing.T) {
	strategy := coralUSStrategy(t)
	snapshot := coralUSSnapshot()
	addCoralUSCarrierFleet(snapshot, "TF11", "3028", 9, 3, 5)
	addCoralUSCarrierFleet(snapshot, "TF17", "3027", 9, 3, 4)
	// 没有看到任何敌航母接触，但雷达发现来袭敌机群逼近 TF11 2 hex 内
	snapshot.EnemyAir = []byte(`[{"task_id":"jp-atk-1","faction":"B","kind":"attack","count":18,"coord":"2829","heading":"SW","target_coord":"3028","detected_by":"radar"}]`)

	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	_ = strategy.planMovement(snapshot, memory)
	if memory.Movements["TF11"].Kind != movementWithdraw {
		t.Fatalf("雷达发现来袭敌方攻击波且看不到可还手的敌航母时，TF11 应立即撤退脱离盲区，实际 %+v", memory.Movements["TF11"])
	}
}

func TestCoralUSEnemyReconTriggersEvasionAndCounterSearch(t *testing.T) {
	strategy := coralUSStrategy(t)
	snapshot := coralUSSnapshot()
	addCoralUSCarrierFleet(snapshot, "TF11", "3028", 9, 3, 5)
	addCoralUSCarrierFleet(snapshot, "TF17", "3027", 9, 3, 4)
	snapshot.Fleets = append(snapshot.Fleets, game.FleetGroup{
		ID: "a-ca-06", FleetID: "TF44", Faction: "A", Coord: "2620",
		Members: []game.Unit{{ID: "a-ca-06", Type: "CA", FleetID: "TF44", Faction: "A", Coord: "2620"}}, MoveKnots: 30,
	})
	// 雷达截获敌方侦察机逼近 TF11（距离 2）并向 SW 飞来（说明敌母舰/来向在 NE）
	snapshot.EnemyAir = []byte(`[{"task_id":"jp-rec-1","faction":"B","kind":"recon","count":2,"coord":"2829","heading":"SW","detected_by":"radar"}]`)

	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	orders := strategy.Plan(snapshot, memory)
	if memory.Movements["TF11"].Kind != movementWithdraw {
		t.Fatalf("敌方侦察机贴脸 2 hex 且无敌航母视野时，TF11 应立即撤退规避，实际 %+v", memory.Movements["TF11"])
	}
	foundCounterRecon := false
	for _, order := range ordersOfType(orders, "LAUNCH_RECON") {
		if order.Heading == "NE" && order.SectorWidth == 60 {
			foundCounterRecon = true
			break
		}
	}
	if !foundCounterRecon {
		t.Fatalf("截获向 SW 飞来的敌侦察机时，应沿反航向 NE 派出 60° 窄扇区反搜，实际侦察命令：%+v", ordersOfType(orders, "LAUNCH_RECON"))
	}

	// TF44 若被敌侦察机贴脸 3 hex 内也应主动规避
	snapshot.EnemyAir = []byte(`[{"task_id":"jp-rec-2","faction":"B","kind":"recon","count":1,"coord":"2421","heading":"SW","detected_by":"radar"}]`)
	memory2 := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	_ = strategy.planMovement(snapshot, memory2)
	if memory2.Movements["TF44"].Kind != movementWithdraw {
		t.Fatalf("TF44 被敌方侦察机逼近 3 hex 内时应主动规避，实际 %+v", memory2.Movements["TF44"])
	}
}

func TestCoralUSCarrierlessEscortSticksWithSurvivingCarrierAndTF44UsesSouthTransit(t *testing.T) {
	strategy := coralUSStrategy(t)
	snapshot := coralUSSnapshot()
	snapshot.Turn = 10
	// TF11 已失去航母，只剩重巡；TF17 航母仍在 3226；TF44 在部署区 3442
	snapshot.Fleets = append(snapshot.Fleets,
		game.FleetGroup{
			ID: "a-ca-01", FleetID: "TF11", Faction: "A", Coord: "3026",
			Members: []game.Unit{{ID: "a-ca-01", Type: "CA", FleetID: "TF11", Faction: "A", Coord: "3026"}}, MoveKnots: 30,
		},
		game.FleetGroup{
			ID: "a-ca-06", FleetID: "TF44", Faction: "A", Coord: "3442",
			Members: []game.Unit{{ID: "a-ca-06", Type: "CA", FleetID: "TF44", Faction: "A", Coord: "3442"}}, MoveKnots: 30,
		},
	)
	addCoralUSCarrierFleet(snapshot, "TF17", "3226", 9, 3, 4)

	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	_ = strategy.planMovement(snapshot, memory)
	if memory.Movements["TF11"].Kind != movementEscort {
		t.Fatalf("失去航母的 TF11 巡洋护卫队在白天应靠拢存活航母借 CAP，实际 %+v", memory.Movements["TF11"])
	}
	if memory.Movements["TF44"].Objective != coralUSRaiderTransitCoord {
		t.Fatalf("TF44 开局前 34 回合应先经西南外线 %s 绕行避开 MO 伏击圈，实际 %+v", coralUSRaiderTransitCoord, memory.Movements["TF44"])
	}
}

func TestCoralUSRaiderStaysHiddenInDayAndStrikesAtNight(t *testing.T) {
	strategy := coralUSStrategy(t)
	ca := game.Unit{ID: "a-ca-06", Type: "CA", FleetID: "TF44", Faction: "A", Coord: "2216"}

	// 1. 白天 6DS 远在德伯因 1623（距莫尔兹比 12+ hex）：TF44 绝不跨半张图硬冲送头
	snapshot := coralUSSnapshot()
	snapshot.Fleets = []game.FleetGroup{
		{ID: "a-ca-06", FleetID: "TF44", Faction: "A", Coord: "2216", Members: []game.Unit{ca}, MoveKnots: 30},
		{ID: "b-6ds-trs-01", FleetID: "6DS", Faction: "B", Coord: "1623", ContactLevel: 3, ContactStaleTurns: 0, Members: []game.Unit{{ID: "b-6ds-trs-01", Type: "TRS"}}},
	}
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	_ = strategy.planMovement(snapshot, memory)
	if memory.Movements["TF44"].Kind == movementNightIntercept {
		t.Fatalf("6DS 远在德伯因 1623 时 TF44 不应远距出击，实际 %+v", memory.Movements["TF44"])
	}

	// 2. 白天 6DS 位于 1919（距莫尔兹比 8 hex，尚未贴到 6 hex 家门口）：白天先潜伏不盲冲
	snapshot.Fleets[1].Coord = "1919"
	memory2 := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	_ = strategy.planMovement(snapshot, memory2)
	if memory2.Movements["TF44"].Kind == movementNightIntercept {
		t.Fatalf("白天 6DS 尚未贴近莫尔兹比 6 hex 内时，TF44 应昼伏待机而非送头，实际 %+v", memory2.Movements["TF44"])
	}

	// 3. 入夜后同样位于 1919 的 6DS：TF44 立刻高速夜袭拦截
	snapshot.Clock = &Clock{ServiceOpen: false, LaunchOpen: false, Night: true, NightInTurns: -1, TurnMinutes: 20}
	memory3 := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	navs := ordersOfType(strategy.planMovement(snapshot, memory3), "SET_AUTO_NAV")
	if len(navs) != 1 || navs[0].Coord != "1919" || navs[0].Engagement != "aggressive" {
		t.Fatalf("夜间 6DS 闯入莫尔兹比 10 hex 内时 TF44 应高速夜袭拦截，实际 %+v", navs)
	}
}

func TestCoralUSVsCoralJapanFullScenarioMatchup(t *testing.T) {
	scenario, gameMap, catalog, err := game.LoadScenario("../../content", "_coral_real")
	if err != nil {
		t.Fatalf("加载珊瑚海剧本失败：%v", err)
	}
	for _, seed := range []uint64{42, 101, 2026} {
		state, err := game.NewState(scenario, gameMap, catalog, seed)
		if err != nil {
			t.Fatalf("seed=%d 初始化失败：%v", seed, err)
		}
		usBot, err := NewStrategy("coral_us")
		if err != nil {
			t.Fatal(err)
		}
		jpBot, err := NewStrategy("coral_japan")
		if err != nil {
			t.Fatal(err)
		}
		usMem := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}, Objectives: map[string]ObjectiveMemory{}}
		jpMem := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}, Objectives: map[string]ObjectiveMemory{}}

		for _, side := range []struct {
			faction string
			bot     *HeuristicStrategy
			mem     *Memory
		}{{"A", usBot, usMem}, {"B", jpBot, jpMem}} {
			snap := snapshotFromEngineState(state, side.faction)
			for _, order := range side.bot.Plan(snap, side.mem) {
				if err := applyBotOrderInSim(&state, side.faction, order); err != nil {
					t.Fatalf("seed=%d %s 部署命令被拒：%+v -> %v", seed, side.faction, order, err)
				}
			}
		}
		game.StartBattle(&state)

		usOrders, usRejected := 0, 0
		usRecon, usStrike, usTransfer, usLoadout := 0, 0, 0, 0
		usCarrierStrikes, usGroundStrikes, usSetTarget := 0, 0, 0
		usHitMO, usHit6S, usHit6DS, usHitAirfield := 0, 0, 0, 0
		sunkLogged := map[string]bool{}
		jpRejected := 0
		for step := 0; step < 360 && state.Outcome == nil; step++ {
			usSnap := snapshotFromEngineState(state, "A")
			for _, order := range usBot.Plan(usSnap, usMem) {
				usOrders++
				switch order.Type {
				case "LAUNCH_RECON":
					usRecon++
				case "SET_STRIKE_TARGET":
					usSetTarget++
					switch order.TargetFleetID {
					case "MO":
						usHitMO++
					case "6S":
						usHit6S++
					case "6DS":
						usHit6DS++
					}
				case "LAUNCH_STRIKE":
					usStrike++
					if len(order.AircraftIDs) > 0 && strings.HasPrefix(order.AircraftIDs[0], "af-") {
						usGroundStrikes++
					} else if order.Coord != "" {
						usCarrierStrikes++
					}
					switch order.TargetFleetID {
					case "MO":
						usHitMO++
					case "6S":
						usHit6S++
					case "6DS":
						usHit6DS++
					case "":
						if order.Coord != "" {
							usHitAirfield++
						}
					}
				case "LAUNCH_TRANSFER":
					usTransfer++
				case "SET_LOADOUT":
					usLoadout++
				}
				if err := applyBotOrderInSim(&state, "A", order); err != nil {
					usRejected++
					if usRejected <= 10 {
						t.Logf("seed=%d 回合 %d 美军命令被拒：%+v -> %v", seed, state.Turn, order, err)
					}
				}
			}
			jpSnap := snapshotFromEngineState(state, "B")
			for _, order := range jpBot.Plan(jpSnap, jpMem) {
				if err := applyBotOrderInSim(&state, "B", order); err != nil {
					jpRejected++
					if jpRejected <= 5 {
						t.Logf("seed=%d 回合 %d 日军命令被拒：%+v -> %v", seed, state.Turn, order, err)
					}
				}
			}
			game.ResolveOrders(&state, nil)
			for _, id := range []string{"a-cv-01", "a-cv-02", "b-cv-01", "b-cv-02", "b-6s-cvl-01"} {
				u := state.Units[id]
				if (u == nil || u.Strength <= 0) && !sunkLogged[id] {
					sunkLogged[id] = true
					t.Logf("seed=%d 回合 %d 航母沉没：%s", seed, state.Turn, id)
				}
			}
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
		t.Logf("seed=%d 结束：turn=%d outcome=%+v VP(A=%.1f, B=%.1f) 滩头=%d 莫尔兹比HP=%d 存活航母(A=%d,B=%d) 美军命令=%d(被拒=%d recon=%d strike=%d[cv=%d,set=%d,af=%d -> MO=%d,6S=%d,6DS=%d,AF=%d] transfer=%d loadout=%d) 日军被拒=%d",
			seed, state.Turn, state.Outcome, scores["A"], scores["B"], delivered, moresby.Strength, usCVs, jpCVs,
			usOrders, usRejected, usRecon, usStrike, usCarrierStrikes, usSetTarget, usGroundStrikes, usHitMO, usHit6S, usHit6DS, usHitAirfield, usTransfer, usLoadout, jpRejected)
		if usRejected > 0 {
			t.Fatalf("seed=%d 美军命令不应被引擎拒绝，共被拒 %d/%d 条", seed, usRejected, usOrders)
		}
		if jpRejected > 0 {
			t.Fatalf("seed=%d 日军命令不应被引擎拒绝，共被拒 %d 条", seed, jpRejected)
		}
		if usRecon == 0 || usStrike == 0 || usTransfer == 0 || usLoadout == 0 {
			t.Fatalf("seed=%d 美军应完整执行侦察/打击/转场/换弹：recon=%d strike=%d transfer=%d loadout=%d",
				seed, usRecon, usStrike, usTransfer, usLoadout)
		}
	}
}
