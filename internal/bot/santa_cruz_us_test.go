package bot

import (
	"fmt"
	"strings"
	"testing"

	"generalquarters/internal/game"
	"generalquarters/internal/gqcli"
)

func santaCruzUSStrategy(t *testing.T) *HeuristicStrategy {
	t.Helper()
	strategy, err := NewStrategy("santa_cruz_us")
	if err != nil {
		t.Fatal(err)
	}
	return strategy
}

func santaCruzUSSnapshot() *Snapshot {
	return &Snapshot{
		Summary: Summary{
			Turn: 20, Phase: game.PhaseBattle, Scenario: Scenario{ID: "_santa_cruz"}, You: gqcli.Player{Faction: "A"},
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

func TestSantaCruzUSCopaheeMovesSEAndTransfersF4FThenRelaysSantoSBD(t *testing.T) {
	strategy := santaCruzUSStrategy(t)
	snapshot := santaCruzUSSnapshot()
	snapshot.Airfields = []game.Airfield{
		{ID: santaCruzHendersonAirfieldID, Faction: "A", Coord: santaCruzHendersonCoord, Type: game.AirfieldMedium, Runways: 2, Strength: 10},
		{ID: santaCruzSantoAirfieldID, Faction: "A", Coord: santaCruzSantoCoord, Type: game.AirfieldLarge, Runways: 3, Strength: 15},
	}
	// 1. 科波西在 4527 初始格：第一步机动应向东南（靠近 4935）推进
	copahee := game.Unit{ID: "a-cve-copahee", Type: "CVE", FleetID: santaCruzCopaheeFleetID, Faction: "A", Coord: santaCruzCopaheeStartCoord, Strength: 2}
	snapshot.Fleets = []game.FleetGroup{
		{ID: copahee.ID, FleetID: santaCruzCopaheeFleetID, Faction: "A", Coord: santaCruzCopaheeStartCoord, Members: []game.Unit{copahee}},
	}
	mem := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	intent := strategy.newSantaCruzUSCopaheeIntent(snapshot, mem, snapshot.Fleets[0], MovementIntent{})
	if game.Distance(intent.Destination, santaCruzCopaheeStageCoord) >= game.Distance(santaCruzCopaheeStartCoord, santaCruzCopaheeStageCoord) {
		t.Fatalf("科波西应向东南跳板区 4935 机动，实际目的地 %s", intent.Destination)
	}

	// 2. 科波西已东南机动至 4935：先将自带 5 架 F4F 转场出舰（腾空机库，绝不留科波西飞 CAP）
	snapshot.Fleets = nil
	snapshot.Aviation.Carriers = nil
	addCoralUSCarrierFleet(snapshot, "TF16", "3638", 8, 2, 9)
	addCoralUSCarrierFleet(snapshot, "TF17", "3639", 5, 4, 9)
	snapshot.Aviation.Carriers[0].Type = "CV"
	snapshot.Aviation.Carriers[0].HangarCapacity = 24
	snapshot.Aviation.Carriers[0].HangarUsed = 19
	snapshot.Aviation.Carriers[1].Type = "CV"
	snapshot.Aviation.Carriers[1].HangarCapacity = 24
	snapshot.Aviation.Carriers[1].HangarUsed = 18

	copahee.Coord = santaCruzCopaheeStageCoord
	snapshot.Fleets = append(snapshot.Fleets, game.FleetGroup{
		ID: copahee.ID, FleetID: santaCruzCopaheeFleetID, Faction: "A", Coord: santaCruzCopaheeStageCoord, Members: []game.Unit{copahee},
	})
	copaheeAir := []game.AirUnit{}
	for i := 1; i <= 5; i++ {
		copaheeAir = append(copaheeAir, game.AirUnit{
			AircraftState: game.AircraftState{
				ID: fmt.Sprintf("a-cve-copahee-fighter-%d", i), DefinitionID: "fighter", Faction: "A",
				Kind: "fighter", Status: "hangar", BaseRange: 15, AirCombat: 2,
			},
			CarrierID: copahee.ID,
		})
	}
	snapshot.Aviation.Carriers = append(snapshot.Aviation.Carriers, game.CarrierAirStatus{
		UnitID: copahee.ID, Faction: "A", Type: "CVE", HangarCapacity: 7, HangarUsed: 5, DeckLength: 4, DeckCapacity: 4, Aircraft: copaheeAir,
	})
	// 桑托待命 4 架 SBD，同时验证：科波西当前 5/7，仅允许先送 2 架（不超 7），且科波西绝不飞 CAP。
	for i := 1; i <= 4; i++ {
		snapshot.GroundAircraft = append(snapshot.GroundAircraft, game.AirUnit{
			AircraftState: game.AircraftState{
				ID: fmt.Sprintf("af-a-espiritu-santo-dive_bomber-%d", i), DefinitionID: "dive_bomber", Faction: "A",
				Kind: "dive_bomber", Status: "hangar", BaseRange: 13, AntiShip: 2, AntiGround: 2, BombCapable: true,
			},
			CarrierID: santaCruzSantoAirfieldID,
		})
	}
	used := map[string]bool{}
	capOrders := strategy.planCAP(snapshot, used)
	for _, order := range capOrders {
		for _, id := range order.AircraftIDs {
			if strings.HasPrefix(id, "a-cve-copahee-") {
				t.Fatalf("科波西 F4F 不应被拉去飞 CAP，而应留作转场：%+v", order)
			}
		}
	}
	transferOrders := strategy.planSantaCruzUSTransfers(snapshot, used)
	copaheeF4FTransferred := 0
	santoToCopahee := 0
	for _, order := range transferOrders {
		if order.Type != "LAUNCH_TRANSFER" {
			continue
		}
		for _, id := range order.AircraftIDs {
			if strings.HasPrefix(id, "a-cve-copahee-fighter-") {
				copaheeF4FTransferred++
			}
			if strings.HasPrefix(id, "af-a-espiritu-santo-dive_bomber-") && order.TargetFleetID == santaCruzCopaheeFleetID {
				santoToCopahee++
			}
		}
	}
	if copaheeF4FTransferred != 5 {
		t.Fatalf("科波西东南机动后应把全部 5 架 F4F 安排转场，实际 %d 架，命令 %+v", copaheeF4FTransferred, transferOrders)
	}
	if santoToCopahee != 2 {
		t.Fatalf("科波西机库 5/7 时，桑托应先踩跳板送 2 架 SBD（不超容量），实际 %d 架，命令 %+v", santoToCopahee, transferOrders)
	}

	// 3. 当 SBD 落到科波西后，科波西应优先将其接力转场到最缺 SBD 的 TF17（大黄蜂）
	snapshot.Aviation.Carriers[2].Aircraft = []game.AirUnit{
		{
			AircraftState: game.AircraftState{
				ID: "santo-sbd-relayed-1", DefinitionID: "dive_bomber", Faction: "A",
				Kind: "dive_bomber", Status: "hangar", BaseRange: 13, AntiShip: 2, AntiGround: 2,
			},
			CarrierID: copahee.ID,
		},
	}
	snapshot.Aviation.Carriers[2].HangarUsed = 1
	snapshot.GroundAircraft = nil
	relayOrders := strategy.planSantaCruzUSTransfers(snapshot, map[string]bool{})
	relayedToTF17 := false
	for _, order := range relayOrders {
		if order.Type == "LAUNCH_TRANSFER" && order.TargetFleetID == "TF17" && len(order.AircraftIDs) == 1 && order.AircraftIDs[0] == "santo-sbd-relayed-1" {
			relayedToTF17 = true
		}
	}
	if !relayedToTF17 {
		t.Fatalf("科波西收到桑托 SBD 后应接力转场至 TF17 大黄蜂，实际命令 %+v", relayOrders)
	}
}

func TestSantaCruzUSReconCoversNorthAndNorthwestAndB17StrikesEnemyCarrier(t *testing.T) {
	strategy := santaCruzUSStrategy(t)
	snapshot := santaCruzUSSnapshot()
	snapshot.Airfields = []game.Airfield{
		{ID: santaCruzNdeniAirfieldID, Faction: "A", Coord: santaCruzNdeniCoord, Type: game.AirfieldSeaplane, Runways: 4, Strength: 10},
		{ID: santaCruzLuganvilleAirfieldID, Faction: "A", Coord: santaCruzLuganvilleCoord, Type: game.AirfieldSeaplane, Runways: 4, Strength: 10},
		{ID: santaCruzSantoAirfieldID, Faction: "A", Coord: santaCruzSantoCoord, Type: game.AirfieldLarge, Runways: 3, Strength: 15},
	}
	snapshot.GroundAircraft = []game.AirUnit{
		{AircraftState: game.AircraftState{ID: "af-a-ndeni-soc-1", DefinitionID: "soc", Faction: "A", Kind: "recon", Seaplane: true, Status: "hangar", BaseRange: 9}, CarrierID: santaCruzNdeniAirfieldID},
		{AircraftState: game.AircraftState{ID: "af-a-ndeni-soc-2", DefinitionID: "soc", Faction: "A", Kind: "recon", Seaplane: true, Status: "hangar", BaseRange: 9}, CarrierID: santaCruzNdeniAirfieldID},
		{AircraftState: game.AircraftState{ID: "af-a-luganville-pby-1", DefinitionID: "pby", Faction: "A", Kind: "recon", Seaplane: true, Status: "hangar", BaseRange: 40}, CarrierID: santaCruzLuganvilleAirfieldID},
		{AircraftState: game.AircraftState{ID: "af-a-luganville-pby-2", DefinitionID: "pby", Faction: "A", Kind: "recon", Seaplane: true, Status: "hangar", BaseRange: 40}, CarrierID: santaCruzLuganvilleAirfieldID},
		{AircraftState: game.AircraftState{ID: "af-a-luganville-pby-3", DefinitionID: "pby", Faction: "A", Kind: "recon", Seaplane: true, Status: "hangar", BaseRange: 40}, CarrierID: santaCruzLuganvilleAirfieldID},
		{AircraftState: game.AircraftState{ID: "af-a-luganville-pby-4", DefinitionID: "pby", Faction: "A", Kind: "recon", Seaplane: true, Status: "hangar", BaseRange: 40}, CarrierID: santaCruzLuganvilleAirfieldID},
	}
	for i := 1; i <= 10; i++ {
		snapshot.GroundAircraft = append(snapshot.GroundAircraft, game.AirUnit{
			AircraftState: game.AircraftState{
				ID: fmt.Sprintf("af-a-espiritu-santo-b17-%d", i), DefinitionID: "b17", Faction: "A",
				Kind: "strategic_bomber", Status: "hangar", BaseRange: 37, AntiShip: 1, AntiGround: 2, BombCapable: true, AirfieldOnly: true,
			},
			CarrierID: santaCruzSantoAirfieldID,
		})
	}
	// 南云主力航母南下进入圣克鲁斯以北（3335，距桑托 5341 为 21 hex <= B-17 24 hex 打卡半径）
	addEnemyCarrierContactForUS(snapshot, "NAGUMO", "3335")

	mem := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	used := map[string]bool{}
	reconOrders := strategy.planSantaCruzUSRecon(snapshot, mem, used)
	ndeniHeadings := map[string]bool{}
	luganvilleHeadings := map[string]bool{}
	b17ReconCount := 0
	for _, order := range reconOrders {
		if order.Type != "LAUNCH_RECON" || len(order.AircraftIDs) == 0 {
			continue
		}
		first := order.AircraftIDs[0]
		switch {
		case strings.HasPrefix(first, "af-a-ndeni-"):
			ndeniHeadings[order.Heading] = true
		case strings.HasPrefix(first, "af-a-luganville-"):
			luganvilleHeadings[order.Heading] = true
		case strings.HasPrefix(first, "af-a-espiritu-santo-b17-"):
			b17ReconCount += len(order.AircraftIDs)
		}
	}
	if !ndeniHeadings["NW"] || !ndeniHeadings["NE"] {
		t.Fatalf("恩德尼 SOC 应持续覆盖圣克鲁斯西北与以北(NW/NE)，实际 %v", ndeniHeadings)
	}
	if !luganvilleHeadings["NW"] || !luganvilleHeadings["NE"] {
		t.Fatalf("卢甘维尔 PBY 应持续覆盖圣克鲁斯西北与以北(NW/NE)，实际 %v", luganvilleHeadings)
	}
	if b17ReconCount == 0 || b17ReconCount > 4 {
		t.Fatalf("桑托 B-17 应抽 2–4 架广搜、其余留作打卡，实际侦察 %d 架", b17ReconCount)
	}

	strikeOrders := strategy.planGroundStrikes(snapshot, used)
	b17StruckNagumo := false
	for _, order := range strikeOrders {
		if order.Type == "LAUNCH_STRIKE" && order.TargetFleetID == "NAGUMO" && len(order.AircraftIDs) >= 4 {
			b17StruckNagumo = true
		}
	}
	if !b17StruckNagumo {
		t.Fatalf("桑托剩余 B-17 应主动打卡进入 24 hex 半径内的南云航母，实际打击命令 %+v", strikeOrders)
	}
}

func TestSantaCruzUSTF61CoordinatedCarrierHunt(t *testing.T) {
	strategy := santaCruzUSStrategy(t)
	snapshot := santaCruzUSSnapshot()
	addCoralUSCarrierFleet(snapshot, "TF16", "3436", 10, 2, 10)
	addCoralUSCarrierFleet(snapshot, "TF17", "3536", 10, 4, 10)
	// 南云出现在圣克鲁斯以北 2733（距 TF16 约 8 hex，在 SBD/TBF 打击圈内）
	addEnemyCarrierContactForUS(snapshot, "NAGUMO", "2733")
	mem := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	mem.Update(snapshot)

	orders := strategy.planMovement(snapshot, mem)
	_ = orders
	tf16Dest := mem.Movements["TF16"].Destination
	tf17Dest := mem.Movements["TF17"].Destination
	if tf16Dest == "" || tf17Dest == "" {
		t.Fatalf("TF16/TF17 应生成协同机动目的地：TF16=%+v TF17=%+v", mem.Movements["TF16"], mem.Movements["TF17"])
	}
	if gap := game.Distance(tf16Dest, tf17Dest); gap > 1 {
		t.Fatalf("TF61 双航母应保持 <=1 hex 紧密协同共享联防 CAP，实际间距 %d（TF16=%s TF17=%s）", gap, tf16Dest, tf17Dest)
	}
	if dist := game.Distance(tf16Dest, "2733"); dist < 5 || dist > 8 {
		t.Fatalf("TF16 应卡在 5–8 hex 有效打击圈抓南云航母，实际距 2733 为 %d hex（dest=%s）", dist, tf16Dest)
	}
}

func TestSantaCruzUSFullScenarioSimulationZeroRejections(t *testing.T) {
	scenario, gameMap, catalog, err := game.LoadScenario("../../content", "_santa_cruz")
	if err != nil {
		t.Fatalf("加载圣克鲁斯剧本失败：%v", err)
	}
	state, err := game.NewState(scenario, gameMap, catalog, 42)
	if err != nil {
		t.Fatalf("初始化圣克鲁斯状态失败：%v", err)
	}
	usBot := santaCruzUSStrategy(t)
	jpBot, err := NewStrategy("default")
	if err != nil {
		t.Fatal(err)
	}
	usMem := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}, Objectives: map[string]ObjectiveMemory{}}
	jpMem := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}, Objectives: map[string]ObjectiveMemory{}}

	usRej, jpRej := 0, 0
	copaheeTransfers := 0
	copaheeHendersonMapFrames := 0
	santoToCopaheeTransfers := 0
	copaheeToMainTransfers := 0
	fijiPBYTransfers := 0
	b17Strikes := 0
	tf61Strikes := 0

	runSide := func(faction string, bot *HeuristicStrategy, mem *Memory) {
		snap := snapshotFromEngineState(state, faction)
		for _, order := range bot.Plan(snap, mem) {
			err := applyBotOrderInSim(&state, faction, order)
			if err != nil {
				if faction == "A" {
					usRej++
					if usRej <= 10 {
						t.Logf("[T%d A] 命令被拒：%+v -> %v", state.Turn, order, err)
					}
				} else {
					jpRej++
				}
				continue
			}
			if faction == "A" {
				if order.Type == "LAUNCH_TRANSFER" && len(order.AircraftIDs) > 0 {
					first := order.AircraftIDs[0]
					if strings.HasPrefix(first, "a-cve-copahee-") {
						copaheeTransfers += len(order.AircraftIDs)
					}
					if strings.HasPrefix(first, "af-a-espiritu-santo-") && order.TargetFleetID == santaCruzCopaheeFleetID {
						santoToCopaheeTransfers += len(order.AircraftIDs)
					}
					if order.TargetFleetID == "TF16" || order.TargetFleetID == "TF17" {
						copaheeToMainTransfers += len(order.AircraftIDs)
					}
					if strings.HasPrefix(first, "af-a-fiji-seaplane-") {
						fijiPBYTransfers += len(order.AircraftIDs)
					}
				}
				if order.Type == "LAUNCH_STRIKE" && len(order.AircraftIDs) > 0 && order.Coord != "" {
					first := order.AircraftIDs[0]
					if strings.Contains(first, "-b17-") {
						b17Strikes++
					}
					if strings.HasPrefix(first, "a-cv-enterprise-") || strings.HasPrefix(first, "a-cv-hornet-") {
						tf61Strikes++
					}
				}
				if order.Type == "SET_STRIKE_TARGET" && order.Coord != "" {
					tf61Strikes++
				}
			}
		}
	}

	runSide("A", usBot, usMem)
	runSide("B", jpBot, jpMem)
	game.StartBattle(&state)

	copaheeCoordAtT40 := ""
	for step := 0; step < 216 && state.Outcome == nil; step++ {
		runSide("A", usBot, usMem)
		runSide("B", jpBot, jpMem)
		game.ResolveOrders(&state, nil)
		state.Turn++
		for _, task := range game.VisibleAviation(state, "A").Tasks {
			if task.Kind != "transfer" || task.AirborneCount == 0 || task.CurrentCoord == "" || task.TargetCoord != santaCruzHendersonCoord {
				continue
			}
			for _, aircraft := range task.Aircraft {
				if strings.HasPrefix(aircraft.ID, "a-cve-copahee-fighter-") {
					copaheeHendersonMapFrames++
					break
				}
			}
		}
		if state.Turn == 40 {
			if u := state.Units["a-cve-copahee"]; u != nil {
				copaheeCoordAtT40 = u.Coord
			}
		}
	}

	scores := game.VictoryPoints(state)
	entAir, horAir, copAir := 0, 0, 0
	for _, a := range state.Aircraft {
		if a == nil {
			continue
		}
		switch a.CarrierID {
		case "a-cv-enterprise":
			entAir++
		case "a-cv-hornet":
			horAir++
		case "a-cve-copahee":
			copAir++
		}
	}
	t.Logf("圣克鲁斯美军实盘(216T): VP(A=%.1f, B=%.1f) 亨德森物资=%d 塔萨法隆加物资=%d 科波西T40=%s 科波西转出=%d 桑托跳科波西=%d 科波西转主力=%d 斐济PBY前推=%d B17打卡=%d TF61出击=%d 机群(企业=%d 大黄蜂=%d 科波西=%d) 拒绝(A=%d, B=%d)",
		scores["A"], scores["B"],
		game.VisibleBaseSupplies(state, "A")["3725"], game.VisibleBaseSupplies(state, "B")["3624"],
		copaheeCoordAtT40, copaheeTransfers, santoToCopaheeTransfers, copaheeToMainTransfers, fijiPBYTransfers, b17Strikes, tf61Strikes, entAir, horAir, copAir, usRej, jpRej)

	if usRej > 0 {
		t.Fatalf("圣克鲁斯美军 AI 存在 %d 条被拒绝命令", usRej)
	}
	if copaheeCoordAtT40 == "" || copaheeCoordAtT40 == santaCruzCopaheeStartCoord {
		t.Fatalf("科波西未向东南机动：T40=%s", copaheeCoordAtT40)
	}
	if copaheeTransfers < 5 {
		t.Fatalf("科波西 F4F 未能转场离舰，实际 %d", copaheeTransfers)
	}
	if copaheeHendersonMapFrames == 0 {
		t.Fatal("科波西飞往亨德森的转场编队从未出现在地图航空投影中")
	}
	if santoToCopaheeTransfers < 8 {
		t.Fatalf("桑托舰载机未能踩科波西转场，实际 %d", santoToCopaheeTransfers)
	}
	if copaheeToMainTransfers < 8 {
		t.Fatalf("科波西未能将跳板机群接力转场至 TF16/TF17 主力航母，实际 %d", copaheeToMainTransfers)
	}
	if fijiPBYTransfers < 4 {
		t.Fatalf("斐济 PBY 未能前推，实际 %d", fijiPBYTransfers)
	}
}

func TestSantaCruzUSHendersonPrioritizesTokyoExpressAndTF64AvoidsNightTorpedoTrap(t *testing.T) {
	strategy := santaCruzUSStrategy(t)
	snapshot := santaCruzUSSnapshot()
	snapshot.Airfields = []game.Airfield{
		{ID: santaCruzHendersonAirfieldID, Faction: "A", Coord: santaCruzHendersonCoord, Type: game.AirfieldMedium, Runways: 2, Strength: 10},
		{ID: santaCruzTassafarongaID, Faction: "B", Coord: santaCruzTassafarongaCoord, Type: game.AirfieldMedium, Runways: 0, Strength: 0},
	}
	snapshot.EnemyBaseSupplies[santaCruzTassafarongaCoord] = 8
	snapshot.GroundAircraft = []game.AirUnit{
		{
			AircraftState: game.AircraftState{
				ID: "af-a-henderson-sbd-1", DefinitionID: "dive_bomber", Faction: "A",
				Kind: "dive_bomber", Status: "ready", BaseRange: 13, AntiShip: 2, AntiGround: 2, BombCapable: true,
			},
			CarrierID: santaCruzHendersonAirfieldID,
		},
		{
			AircraftState: game.AircraftState{
				ID: "af-a-henderson-sbd-2", DefinitionID: "dive_bomber", Faction: "A",
				Kind: "dive_bomber", Status: "ready", BaseRange: 13, AntiShip: 2, AntiGround: 2, BombCapable: true,
			},
			CarrierID: santaCruzHendersonAirfieldID,
		},
	}

	tokyoLvl4 := game.FleetGroup{
		ID: "b-cl-sendai", FleetID: "TOKYO-EXPRESS", Faction: "B", Coord: "3220", ContactLevel: 4,
		Members: []game.Unit{
			{ID: "b-cl-sendai", Type: "CL", Faction: "B", Coord: "3220", Strength: 2},
			{ID: "b-dd-akatsuki", Type: "DD", Faction: "B", Coord: "3220", Strength: 1, Card: game.ShipCard{Cargo: 1}},
			{ID: "b-dd-ikazuchi", Type: "DD", Faction: "B", Coord: "3220", Strength: 1, Card: game.ShipCard{Cargo: 1}},
		},
	}
	kondo := game.FleetGroup{
		ID: "b-bb-kongo", FleetID: "KONDO", Faction: "B", Coord: "3123", ContactLevel: 4,
		ContactCapitals: []string{"battleship"},
		Members: []game.Unit{
			{ID: "b-bb-kongo", Type: "BB", Faction: "B", Coord: "3123", Strength: 4},
		},
	}
	snapshot.Fleets = []game.FleetGroup{kondo, tokyoLvl4}

	// 1. 4 级带货东京快车：亨德森 2 架 SBD 应优先出击东京快车，压过战列舰和塔萨法隆加物资。
	orders := strategy.planGroundStrikes(snapshot, map[string]bool{})
	if len(orders) != 1 || orders[0].Type != "LAUNCH_STRIKE" || orders[0].Coord != "" || orders[0].TargetFleetID != "TOKYO-EXPRESS" {
		t.Fatalf("4 级带货东京快车应被亨德森 2 架 SBD 优先空袭，实际指令：%+v", orders)
	}

	// 2. 3 级接触（无 Cargo 字段）且逼近瓜岛的 CL+DD 东京快车：同样应压过战列舰和塔萨法隆加物资。
	tokyoLvl3 := game.FleetGroup{
		ID: "contact-TOKYO-EXPRESS-01", FleetID: "TOKYO-EXPRESS", Faction: "B", Coord: "3321", ContactLevel: 3,
		Members: []game.Unit{
			{ID: "contact-TOKYO-EXPRESS-01", Type: "CL", Faction: "B", Coord: "3321"},
			{ID: "contact-TOKYO-EXPRESS-02", Type: "DD", Faction: "B", Coord: "3321"},
			{ID: "contact-TOKYO-EXPRESS-03", Type: "DD", Faction: "B", Coord: "3321"},
		},
	}
	snapshot.Fleets = []game.FleetGroup{kondo, tokyoLvl3}
	orders = strategy.planGroundStrikes(snapshot, map[string]bool{})
	if len(orders) != 1 || orders[0].Type != "LAUNCH_STRIKE" || orders[0].Coord != "" || orders[0].TargetFleetID != "TOKYO-EXPRESS" {
		t.Fatalf("3 级逼近瓜岛的东京快车应被亨德森优先空袭，实际指令：%+v", orders)
	}

	// 3. 4 级确认已卸空货物的东京快车：不再触发 2 架快反门槛；补足 4 架 SBD 后应优先转打战列舰，不再追空船。
	tokyoEmpty := tokyoLvl4
	tokyoEmpty.Members = []game.Unit{
		{ID: "b-cl-sendai", Type: "CL", Faction: "B", Coord: "3220", Strength: 2},
		{ID: "b-dd-akatsuki", Type: "DD", Faction: "B", Coord: "3220", Strength: 1},
		{ID: "b-dd-ikazuchi", Type: "DD", Faction: "B", Coord: "3220", Strength: 1},
	}
	snapshot.Fleets = []game.FleetGroup{kondo, tokyoEmpty}
	if orders = strategy.planGroundStrikes(snapshot, map[string]bool{}); len(orders) != 0 {
		t.Fatalf("4 级卸空货的东京快车不应再触发 2 架快反门槛去砸战列舰/空船，实际指令：%+v", orders)
	}
	snapshot.GroundAircraft = append(snapshot.GroundAircraft,
		game.AirUnit{
			AircraftState: game.AircraftState{
				ID: "af-a-henderson-sbd-3", DefinitionID: "dive_bomber", Faction: "A",
				Kind: "dive_bomber", Status: "ready", BaseRange: 13, AntiShip: 2, AntiGround: 2, BombCapable: true,
			},
			CarrierID: santaCruzHendersonAirfieldID,
		},
		game.AirUnit{
			AircraftState: game.AircraftState{
				ID: "af-a-henderson-sbd-4", DefinitionID: "dive_bomber", Faction: "A",
				Kind: "dive_bomber", Status: "ready", BaseRange: 13, AntiShip: 2, AntiGround: 2, BombCapable: true,
			},
			CarrierID: santaCruzHendersonAirfieldID,
		},
	)
	orders = strategy.planGroundStrikes(snapshot, map[string]bool{})
	if len(orders) != 1 || orders[0].Coord != "" || orders[0].TargetFleetID != "KONDO" {
		t.Fatalf("4 级确认卸空货的东京快车不应压过战列舰，实际指令：%+v", orders)
	}

	// 4. 夜间 TF64 华盛顿仍不得主动去撞纯 CL+DD 东京快车（避免吃夜间鱼雷突袭）；白天落单则允许拦截。
	snapshot.Fleets = []game.FleetGroup{tokyoLvl4}
	tf64 := game.FleetGroup{
		ID: "a-bb-washington", FleetID: "TF64", Faction: "A", Coord: "3927",
		Members: []game.Unit{{ID: "a-bb-washington", Type: "BB", FleetID: "TF64", Faction: "A", Coord: "3927", Strength: 5}},
	}
	if target, ok := bestSantaCruzUSTF64Target(snapshot, nil, tf64); !ok || target.id != "TOKYO-EXPRESS" {
		t.Fatalf("白天 TF64 华盛顿应能拦截瓜岛周边的东京快车，实际：ok=%v target=%+v", ok, target)
	}
	snapshot.Clock = &Clock{Night: true, ServiceOpen: false, LaunchOpen: false, NightInTurns: 0, TurnMinutes: 20}
	if target, ok := bestSantaCruzUSTF64Target(snapshot, nil, tf64); ok {
		t.Fatalf("夜间 TF64 华盛顿不应主动去撞纯 CL+DD 东京快车吃雷击突袭，实际锁定：%+v", target)
	}
}

func TestSantaCruzUSVilaTransfersPBYAndTF64IgnoresReconAndMainAmbushesEastOfSantaCruz(t *testing.T) {
	strategy := santaCruzUSStrategy(t)
	snapshot := santaCruzUSSnapshot()
	snapshot.Airfields = []game.Airfield{
		{ID: santaCruzNdeniAirfieldID, Faction: "A", Coord: santaCruzNdeniCoord, Type: game.AirfieldSeaplane, Runways: 4, Strength: 20},
		{ID: santaCruzLuganvilleAirfieldID, Faction: "A", Coord: santaCruzLuganvilleCoord, Type: game.AirfieldSeaplane, Runways: 4, Strength: 20},
		{ID: santaCruzVilaAirfieldID, Faction: "A", Coord: santaCruzVilaCoord, Type: game.AirfieldSeaplane, Runways: 4, Strength: 20},
	}
	for i := 1; i <= 4; i++ {
		snapshot.GroundAircraft = append(snapshot.GroundAircraft, game.AirUnit{
			AircraftState: game.AircraftState{
				ID: fmt.Sprintf("af-a-vila-pby-%d", i), DefinitionID: "pby", Faction: "A",
				Kind: "recon", Status: "hangar", BaseRange: 40, Seaplane: true, AirfieldOnly: true,
			},
			CarrierID: santaCruzVilaAirfieldID,
		})
	}

	// 1. 维拉港 4 架 PBY 不应原地放飞侦察，而是对半分拆 2 架转恩德尼(3937) + 2 架转卢甘维尔(5340)。
	used := map[string]bool{}
	reconOrders := strategy.planSantaCruzUSRecon(snapshot, &Memory{Contacts: map[string]ContactMemory{}}, used)
	if len(reconOrders) != 0 {
		t.Fatalf("维拉港 PBY 应留给转场前推，不应在 6044 原地起飞侦察：%+v", reconOrders)
	}
	transferOrders := strategy.planSantaCruzUSTransfers(snapshot, used)
	toNdeni, toLuganville := 0, 0
	for _, order := range transferOrders {
		if order.Type != "LAUNCH_TRANSFER" {
			continue
		}
		if order.Coord == santaCruzNdeniCoord {
			toNdeni += len(order.AircraftIDs)
		}
		if order.Coord == santaCruzLuganvilleCoord {
			toLuganville += len(order.AircraftIDs)
		}
	}
	if toNdeni != 2 || toLuganville != 2 {
		t.Fatalf("维拉港 4 架 PBY 应按 2+2 分别转场恩德尼(3937)和卢甘维尔(5340)，实际 ndeni=%d luganville=%d orders=%+v", toNdeni, toLuganville, transferOrders)
	}

	// 2. TF64 华盛顿白天遇到敌方侦察机路过 2 hex 内时不应撤退，继续直冲 3624 炮击塔萨法隆加；
	//    但遇到真正敌攻击波逼近 3 hex 时应触发避险。
	snapshot.EnemyBaseSupplies[santaCruzTassafarongaCoord] = 12
	tf64 := game.FleetGroup{
		ID: "a-bb-washington", FleetID: "TF64", Faction: "A", Coord: "4028",
		Members: []game.Unit{{ID: "a-bb-washington", Type: "BB", FleetID: "TF64", Faction: "A", Coord: "4028", Strength: 6}},
	}
	snapshot.Fleets = []game.FleetGroup{tf64}
	snapshot.EnemyAir = []byte(`[{"faction":"B","kind":"recon","coord":"3927","count":2}]`)
	mem := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	intent := strategy.newSantaCruzUSTF64Intent(snapshot, mem, tf64, MovementIntent{})
	if intent.Kind != movementNightIntercept || intent.Destination != santaCruzTassafarongaCoord {
		t.Fatalf("白天路过敌侦察机不应打断 TF64 炮击塔萨法隆加，实际：%+v", intent)
	}
	snapshot.EnemyAir = []byte(`[{"faction":"B","kind":"attack","coord":"3927","target_coord":"4028","count":6}]`)
	intent = strategy.newSantaCruzUSTF64Intent(snapshot, mem, tf64, MovementIntent{})
	if intent.Kind != movementWithdraw {
		t.Fatalf("敌攻击波贴脸时 TF64 白天应避险，实际：%+v", intent)
	}

	// 3. 美军航母埋伏在圣克鲁斯(3937)以东（距恩德尼/卢甘维尔均在 PBY 26 hex 侦察圈内，且距南云区 2835 > 16 hex 在 E13A 侦察圈外）。
	wp := santaCruzUSPatrolWaypoint(snapshot)
	if game.Distance(wp, santaCruzNdeniCoord) > 14 || game.Distance(wp, santaCruzLuganvilleCoord) > 16 {
		t.Fatalf("埋伏点 %s 应在圣克鲁斯(3937)以东且在 PBY 覆盖内", wp)
	}
	if game.Distance(wp, "2835") <= 16 {
		t.Fatalf("埋伏点 %s 应处于日军 E13A(16 hex) 侦察范围之外，实际距 2835=%d", wp, game.Distance(wp, "2835"))
	}
}

func TestSantaCruzUSOpeningAssemblyMergesTF61AndReinforcesTF64(t *testing.T) {
	scenario, gameMap, catalog, err := game.LoadScenario("../../content", "_santa_cruz")
	if err != nil {
		t.Fatal(err)
	}
	state, err := game.NewState(scenario, gameMap, catalog, 42)
	if err != nil {
		t.Fatal(err)
	}
	strategy := santaCruzUSStrategy(t)
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}, Objectives: map[string]ObjectiveMemory{}}
	orders := strategy.Plan(snapshotFromEngineState(state, "A"), memory)
	reorganizations := 0
	for _, order := range orders {
		if order.Type == "REORGANIZE_HEX" {
			reorganizations++
		}
		if err := applyBotOrderInSim(&state, "A", order); err != nil {
			t.Fatalf("开局集结命令 %s 被拒：%v", order.Type, err)
		}
	}
	if reorganizations != 1 {
		t.Fatalf("开局应只执行一次三队整编，实际 %d", reorganizations)
	}

	counts := map[string]int{}
	coords := map[string]string{}
	for _, unit := range state.Units {
		if unit.Faction != "A" || unit.Strength <= 0 {
			continue
		}
		switch unit.FleetID {
		case "TF16", "TF17", "TF64":
			counts[unit.FleetID]++
			coords[unit.FleetID] = unit.Coord
		}
	}
	if counts["TF16"] != 20 || counts["TF17"] != 0 || counts["TF64"] != 13 {
		t.Fatalf("整编后应为 TF16=20、TF17=0、TF64=13，实际 %+v", counts)
	}
	if coords["TF16"] == "" || coords["TF16"] != coords["TF64"] {
		t.Fatalf("三队应先在同格完成整编：%+v", coords)
	}
	for _, id := range []string{"a-cv-enterprise", "a-cv-hornet", "a-bb-south-dakota"} {
		if state.Units[id].FleetID != "TF16" {
			t.Fatalf("%s 应留在双航母主队", id)
		}
	}
	for _, id := range []string{"a-dd-morris", "a-dd-mustin", "a-dd-russell"} {
		if state.Units[id].FleetID != "TF64" {
			t.Fatalf("溢出的 %s 应转给 TF64，实际 %s", id, state.Units[id].FleetID)
		}
	}
	if state.Units["a-bb-washington"].FleetID != "TF64" {
		t.Fatal("华盛顿应继续担任 TF64 主力")
	}
}
