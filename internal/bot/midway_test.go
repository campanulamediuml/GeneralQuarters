package bot

import (
	"fmt"
	"testing"

	"generalquarters/internal/game"
	"generalquarters/internal/gqcli"
)

func midwayJapanStrategy(t *testing.T) *HeuristicStrategy {
	t.Helper()
	strategy, err := NewStrategy("midway_japan")
	if err != nil {
		t.Fatal(err)
	}
	return strategy
}

func midwayUSStrategy(t *testing.T) *HeuristicStrategy {
	t.Helper()
	strategy, err := NewStrategy("midway_us")
	if err != nil {
		t.Fatal(err)
	}
	return strategy
}

func TestMidwayUSDelaysEntryUntilMidwayRadarDetectsFirstWave(t *testing.T) {
	strategy := midwayUSStrategy(t)
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}

	deploySnap := &Snapshot{
		Summary: Summary{Turn: 0, Phase: game.PhaseDeploy, Scenario: Scenario{ID: "_midway"}, You: gqcli.Player{Faction: "A"}},
		Entry:   Entry{Available: true},
	}
	if strategy.ShouldEnter(deploySnap, memory) {
		t.Fatal("开局部署阶段美军不应提前进场暴露舰队位置")
	}

	// 即使首日夜里已探明南云逼近 18 hex，但南云尚未空袭中途岛：继续静默潜伏，诱使南云放出第一波打岛！
	quietSnap := &Snapshot{
		Summary: Summary{Turn: 80, Phase: game.PhaseBattle, Scenario: Scenario{ID: "_midway"}, You: gqcli.Player{Faction: "A"}},
		Clock:   &Clock{Night: true, ServiceOpen: false, Time: "02:20", LaunchStart: "04:30", TurnMinutes: 20},
		Entry:   Entry{Available: true},
		Fleets: []game.FleetGroup{
			{FleetID: "KIDO_BUTAI", Faction: "B", Coord: "2044", ContactLevel: 3, ContactStaleTurns: 0, ContactCapitals: []string{"carrier", "carrier", "carrier", "carrier"}},
		},
	}
	if strategy.ShouldEnter(quietSnap, memory) {
		t.Fatal("南云第一波空袭中途岛尚未被雷达发现前，美军应保持潜伏不提前亮牌")
	}

	// 中途岛雷达探测到南云第一波攻击编队逼近 2458：立即进场，下一回合直接起 CAP 并放飞 SBD 攻击南云！
	radarSnap := &Snapshot{
		Summary:  Summary{Turn: 90, Phase: game.PhaseBattle, Scenario: Scenario{ID: "_midway"}, You: gqcli.Player{Faction: "A"}},
		Clock:    &Clock{Night: false, ServiceOpen: true, Time: "05:40", LaunchStart: "04:30", NightInTurns: 40, TurnMinutes: 20},
		Entry:    Entry{Available: true},
		EnemyAir: []byte(`[{"task_id":"jp-wave-1","faction":"B","kind":"attack","count":24,"coord":"2254","heading":"SE","target_coord":"2458","detected_by":"radar","returning":false}]`),
		Fleets: []game.FleetGroup{
			{FleetID: "KIDO_BUTAI", Faction: "B", Coord: "2050", ContactLevel: 3, ContactStaleTurns: 0, ContactCapitals: []string{"carrier", "carrier", "carrier", "carrier"}},
		},
	}
	if !strategy.ShouldEnter(radarSnap, memory) {
		t.Fatal("中途岛雷达截获南云第一波来袭编队时，美军应立即触发伏击进场")
	}
}

func TestMidwayUSEntryDeploymentFlanksNagumoWithDispersedFormation(t *testing.T) {
	strategy := midwayUSStrategy(t)
	legalMoves := []string{}
	for row := 8; row <= 40; row++ {
		for col := 42; col <= 74; col++ {
			coord := game.Coord(row, col)
			if coord != "2458" && coord != "2459" && game.Distance(coord, "2458") <= 16 {
				legalMoves = append(legalMoves, coord)
			}
		}
	}
	snap := &Snapshot{
		Summary: Summary{Turn: 80, Phase: game.PhaseBattle, Scenario: Scenario{ID: "_midway"}, You: gqcli.Player{Faction: "A"}},
		Entry:   Entry{Deploying: true},
		Fleets: []game.FleetGroup{
			{ID: "a-cv-enterprise", FleetID: "TF16", Faction: "A", Coord: "2470", LegalMoves: legalMoves},
			{ID: "a-cv-yorktown", FleetID: "TF17", Faction: "A", Coord: "2474", LegalMoves: legalMoves},
			{FleetID: "KIDO_BUTAI", Faction: "B", Coord: "1842", ContactLevel: 3, ContactStaleTurns: 0, ContactCapitals: []string{"carrier", "carrier", "carrier", "carrier"}},
		},
	}
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	orders := strategy.Plan(snap, memory)

	moves := map[string]string{}
	confirmed := false
	for _, order := range orders {
		if order.Type == "SET_MOVE" {
			moves[order.UnitID] = order.Coord
		}
		if order.Type == "CONFIRM_ENTRY" {
			confirmed = true
		}
	}
	if !confirmed {
		t.Fatal("进场部署后应下发 CONFIRM_ENTRY")
	}
	tf16, tf17 := moves["a-cv-enterprise"], moves["a-cv-yorktown"]
	if tf16 == "" || tf17 == "" {
		t.Fatalf("应同时部署 TF16 和 TF17，实际 %v", moves)
	}
	if dist := game.Distance(tf16, "1842"); dist < 5 || dist > 7 {
		t.Fatalf("TF16 伏击点应卡在距南云 5–7 hex，实际 %s（距离 %d）", tf16, dist)
	}
	if gap := game.Distance(tf16, tf17); gap < midwayUSMinCarrierDeployGap || gap > 5 {
		t.Fatalf("TF17 应遵循 1942 分散部署规则与 TF16 保持 3–5 hex 间距，实际 %s vs %s（距离 %d）", tf16, tf17, gap)
	}
}

func TestMidwayUSEntryTargetsReconVacuumFlank(t *testing.T) {
	strategy := midwayUSStrategy(t)
	legalMoves := []string{}
	for row := 8; row <= 40; row++ {
		for col := 42; col <= 74; col++ {
			coord := game.Coord(row, col)
			if coord != "2458" && coord != "2459" && game.Distance(coord, "2458") <= 16 {
				legalMoves = append(legalMoves, coord)
			}
		}
	}
	// 南云在 2448（正西 10 hex），日军侦察机全部在北翼 NE/E 扫描：美军应主动避开北翼，压向南翼侦察真空（row > 24）空降！
	northCoveredSnap := &Snapshot{
		Summary:  Summary{Turn: 88, Phase: game.PhaseBattle, Scenario: Scenario{ID: "_midway"}, You: gqcli.Player{Faction: "A"}},
		Entry:    Entry{Deploying: true},
		EnemyAir: []byte(`[{"task_id":"r1","faction":"B","kind":"recon","count":1,"coord":"1852","heading":"NE","returning":false},{"task_id":"r2","faction":"B","kind":"recon","count":3,"coord":"2154","heading":"E","returning":false}]`),
		Fleets: []game.FleetGroup{
			{ID: "a-cv-enterprise", FleetID: "TF16", Faction: "A", Coord: "2470", LegalMoves: legalMoves},
			{ID: "a-cv-yorktown", FleetID: "TF17", Faction: "A", Coord: "2471", LegalMoves: legalMoves},
			{FleetID: "KIDO_BUTAI", Faction: "B", Coord: "2448", ContactLevel: 3, ContactStaleTurns: 0, ContactCapitals: []string{"carrier", "carrier", "carrier", "carrier"}},
		},
	}
	ordersSouth := strategy.Plan(northCoveredSnap, &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}})
	tf16South := ""
	for _, o := range ordersSouth {
		if o.Type == "SET_MOVE" && o.UnitID == "a-cv-enterprise" {
			tf16South = o.Coord
		}
	}
	rowSouth, _, _ := game.ParseCoord(tf16South)
	if rowSouth <= 24 {
		t.Fatalf("日军侦察集中在北翼 NE/E 时，美军应压向南翼侦察真空（row > 24），实际空降 %s", tf16South)
	}

	// 反过来日军侦察机全部在南翼 SE/E 扫描：美军应自动避开南翼，压向北翼侦察真空（row < 24）空降！
	southCoveredSnap := &Snapshot{
		Summary:  Summary{Turn: 88, Phase: game.PhaseBattle, Scenario: Scenario{ID: "_midway"}, You: gqcli.Player{Faction: "A"}},
		Entry:    Entry{Deploying: true},
		EnemyAir: []byte(`[{"task_id":"r3","faction":"B","kind":"recon","count":1,"coord":"3052","heading":"SE","returning":false},{"task_id":"r4","faction":"B","kind":"recon","count":3,"coord":"2754","heading":"E","returning":false}]`),
		Fleets: []game.FleetGroup{
			{ID: "a-cv-enterprise", FleetID: "TF16", Faction: "A", Coord: "2470", LegalMoves: legalMoves},
			{ID: "a-cv-yorktown", FleetID: "TF17", Faction: "A", Coord: "2471", LegalMoves: legalMoves},
			{FleetID: "KIDO_BUTAI", Faction: "B", Coord: "2448", ContactLevel: 3, ContactStaleTurns: 0, ContactCapitals: []string{"carrier", "carrier", "carrier", "carrier"}},
		},
	}
	ordersNorth := strategy.Plan(southCoveredSnap, &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}})
	tf16North := ""
	for _, o := range ordersNorth {
		if o.Type == "SET_MOVE" && o.UnitID == "a-cv-enterprise" {
			tf16North = o.Coord
		}
	}
	rowNorth, _, _ := game.ParseCoord(tf16North)
	if rowNorth >= 24 {
		t.Fatalf("日军侦察集中在南翼 SE/E 时，美军应压向北翼侦察真空（row < 24），实际空降 %s", tf16North)
	}
}

func TestMidwayJapanHoldsAirfieldStrikesWhenUSEntryContactAppears(t *testing.T) {
	strategy := midwayJapanStrategy(t)
	snap := &Snapshot{
		Summary: Summary{Turn: 86, Phase: game.PhaseBattle, Scenario: Scenario{ID: "_midway"}, You: gqcli.Player{Faction: "B"}},
		Map:     game.MapDefinition{Rows: 40, Cols: 80},
		Clock:   &Clock{ServiceOpen: true, LaunchOpen: true, NightInTurns: 40, TurnMinutes: 20},
		Airfields: []game.Airfield{
			{ID: "af-midway-eastern", Faction: "A", Name: "中途岛东岛机场", Coord: "2458", Type: game.AirfieldLarge, Runways: 3, Strength: 10},
		},
	}
	addCoralCarrierFleet(snap, "KIDO_BUTAI", "1849", 10, 10, 16)
	// 美军刚刚进场，日军只拿到 1 级接触
	snap.Fleets = append(snap.Fleets, game.FleetGroup{
		FleetID: "TF16", Faction: "A", Coord: "1656", ContactLevel: 1, ContactStaleTurns: 0,
	})
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	orders := strategy.Plan(snap, memory)

	for _, strike := range ordersOfType(orders, "LAUNCH_STRIKE") {
		if strike.Coord == "2458" {
			t.Fatalf("收到美军进场 1 级接触时，南云不应再把舰载机派去炸中途岛：%+v", strike)
		}
	}
	// 没有发现任何美军接触时，南云允许用半数兵力（<= 16 攻击机）压制中途岛，保留反舰预备队
	snapNoUS := &Snapshot{
		Summary: Summary{Turn: 86, Phase: game.PhaseBattle, Scenario: Scenario{ID: "_midway"}, You: gqcli.Player{Faction: "B"}},
		Map:     game.MapDefinition{Rows: 40, Cols: 80},
		Clock:   &Clock{ServiceOpen: true, LaunchOpen: true, NightInTurns: 40, TurnMinutes: 20},
		Airfields: []game.Airfield{
			{ID: "af-midway-eastern", Faction: "A", Name: "中途岛东岛机场", Coord: "2458", Type: game.AirfieldLarge, Runways: 3, Strength: 10},
		},
	}
	addCoralCarrierFleet(snapNoUS, "KIDO_BUTAI", "1950", 18, 18, 22)
	memory2 := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	orders2 := strategy.Plan(snapNoUS, memory2)
	strikes := ordersOfType(orders2, "LAUNCH_STRIKE")
	if len(strikes) != 1 || strikes[0].Coord != "2458" {
		t.Fatalf("未发现美军时南云应派半数兵力压制中途岛 2458，实际 %+v", strikes)
	}
	if len(strikes[0].AircraftIDs) > 25 {
		t.Fatalf("对中途岛压制波应保留半数攻击机作反舰预备队（总机数 <= 25），实际派出 %d 架", len(strikes[0].AircraftIDs))
	}
}

func runMidwayMatchupSim(t *testing.T, seed uint64) (winner string, level string, vpA, vpB float64, entryTurn int, delivered int, usCVs, jpCVs int, usRej, jpRej int) {
	t.Helper()
	scenario, gameMap, catalog, err := game.LoadScenario("../../content", "_midway")
	if err != nil {
		t.Fatalf("加载中途岛剧本失败：%v", err)
	}
	state, err := game.NewState(scenario, gameMap, catalog, seed)
	if err != nil {
		t.Fatalf("初始化中途岛状态失败：%v", err)
	}
	usBot := midwayUSStrategy(t)
	jpBot := midwayJapanStrategy(t)
	usMem := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}, Objectives: map[string]ObjectiveMemory{}}
	jpMem := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}, Objectives: map[string]ObjectiveMemory{}}

	runSide := func(faction string, bot *HeuristicStrategy, mem *Memory) int {
		rejected := 0
		snap := snapshotFromEngineState(state, faction)
		if snap.Entry.Available && !snap.Entry.Deploying && !snap.Entry.Locked {
			mem.Update(snap)
			if bot.ShouldEnter(snap, mem) {
				if err := applyBotOrderInSim(&state, faction, game.Order{Type: "BEGIN_ENTRY"}); err != nil {
					rejected++
					t.Logf("[seed=%d T%d %s] BEGIN_ENTRY 失败：%v", seed, state.Turn, faction, err)
				} else {
					if faction == "A" {
						entryTurn = state.Turn
					}
					snap = snapshotFromEngineState(state, faction)
				}
			}
		}
		if snap.Entry.Locked {
			return rejected
		}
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

	// 部署阶段
	usRej += runSide("A", usBot, usMem)
	jpRej += runSide("B", jpBot, jpMem)
	game.StartBattle(&state)

	minDist2458 := 999
	minEasternHP := 15
	airfieldStrikes := 0
	fleetStrikes := 0
	for step := 0; step < 216 && state.Outcome == nil; step++ {
		usRej += runSide("A", usBot, usMem)
		jpOrders := func() []game.Order {
			snap := snapshotFromEngineState(state, "B")
			if snap.Entry.Locked {
				return nil
			}
			orders := jpBot.Plan(snap, jpMem)
			for _, order := range orders {
				if order.Type == "LAUNCH_STRIKE" || order.Type == "SET_STRIKE_TARGET" {
					if order.Coord == "2458" {
						airfieldStrikes++
					} else if order.Coord != "" {
						fleetStrikes++
					}
				}
				if err := applyBotOrderInSim(&state, "B", order); err != nil {
					jpRej++
					if jpRej <= 5 {
						t.Logf("[seed=%d T%d B] 命令被拒：%+v -> %v", seed, state.Turn, order, err)
					}
				}
			}
			return orders
		}()
		_ = jpOrders
		if akagi := state.Units["b-cv-akagi"]; akagi != nil && akagi.Strength > 0 {
			if d := game.Distance(akagi.Coord, "2458"); d < minDist2458 {
				minDist2458 = d
			}
		}
		if af := state.Airfields["af-midway-eastern"]; af != nil && af.Strength < minEasternHP {
			minEasternHP = af.Strength
		}
		game.ResolveOrders(&state, nil)
		state.Turn++
	}
	scores := game.VictoryPoints(state)
	vpA, vpB = scores["A"], scores["B"]
	if state.Outcome != nil {
		winner = state.Outcome.Winner
		level = string(state.Outcome.Level)
	}
	delivered = state.ShoreSupplies["B|2458"]
	for _, u := range state.Units {
		if game.IsCarrier(u) && u.Strength > 0 {
			if u.Faction == "A" {
				usCVs++
			} else if u.Type == "CV" {
				jpCVs++
			}
		}
	}
	eastern := state.Airfields["af-midway-eastern"]
	t.Logf("中途岛实盘 seed=%d：winner=%s(%s) VP(A=%.1f, B=%.1f) 美军进场T%d 滩头=%d 东岛HP=%d(最低%d) 南云距2458最近=%d(打岛=%d 打舰=%d) 存活重航母(A=%d/3, B=%d/4) 拒绝(A=%d, B=%d)",
		seed, winner, level, vpA, vpB, entryTurn, delivered, eastern.Strength, minEasternHP, minDist2458, airfieldStrikes, fleetStrikes, usCVs, jpCVs, usRej, jpRej)
	return
}

func TestMidwayUSVsMidwayJapanFullScenarioMatchup(t *testing.T) {
	for _, seed := range []uint64{42, 101, 2026, 1942, 7, 88} {
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) {
			_, _, _, _, entryTurn, _, _, _, usRej, jpRej := runMidwayMatchupSim(t, seed)
			if usRej > 0 || jpRej > 0 {
				t.Fatalf("seed=%d 存在被拒绝命令：美军=%d 日军=%d", seed, usRej, jpRej)
			}
			if entryTurn <= 0 {
				t.Fatalf("seed=%d 美军未能按伏击策略在战斗中进场", seed)
			}
		})
	}
}
