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
