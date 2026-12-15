package bot

import (
	"testing"

	"generalquarters/internal/game"
	"generalquarters/internal/gqcli"
)

func coralStrategy(t *testing.T) *HeuristicStrategy {
	t.Helper()
	strategy, err := NewStrategy("coral")
	if err != nil {
		t.Fatal(err)
	}
	return strategy
}

func battleSnapshot() *Snapshot {
	return &Snapshot{
		Summary: Summary{Turn: 20, Phase: game.PhaseBattle, You: gqcli.Player{Faction: "A"}},
		Clock:   &Clock{ServiceOpen: true, NightInTurns: -1},
	}
}

func TestServiceWindowFollowsServerFlag(t *testing.T) {
	snapshot := battleSnapshot()
	snapshot.Clock.Night = true
	if !serviceOpen(snapshot) {
		t.Fatal("夜间时段内只要service_open=true就应允许整备")
	}
	snapshot.Clock.ServiceOpen = false
	if serviceOpen(snapshot) {
		t.Fatal("service_open=false时不应新建航空任务")
	}
}

func TestDeploymentPlacesEverySubmarine(t *testing.T) {
	strategy := coralStrategy(t)
	snapshot := &Snapshot{
		Summary:    Summary{Phase: game.PhaseDeploy, You: gqcli.Player{Faction: "A"}},
		Map:        game.MapDefinition{Rows: 5, Cols: 5},
		DeployZone: DeployZone{Cells: "1111111111111111111111111"},
	}
	for i := 0; i < 6; i++ {
		snapshot.Submarines = append(snapshot.Submarines, game.Submarine{ID: string(rune('a' + i)), Faction: "A"})
	}
	orders := strategy.planDeployment(snapshot)
	if len(orders) != 6 {
		t.Fatalf("应部署6艘潜艇，实际命令%d条", len(orders))
	}
	used := map[string]bool{}
	for _, order := range orders {
		if order.Type != "DEPLOY_SUB" || order.Coord == "" {
			t.Fatalf("潜艇部署命令错误：%+v", order)
		}
		if used[order.Coord] {
			t.Fatalf("潜艇部署格重复：%s", order.Coord)
		}
		used[order.Coord] = true
	}
}

func TestMarianasDeploymentUsesForwardSubmarinePatrols(t *testing.T) {
	for _, test := range []struct {
		profile  string
		faction  string
		count    int
		expected []string
	}{
		{profile: "marianas_japan", faction: "B", count: 24, expected: []string{"1850", "2052", "3550", "3452"}},
		{profile: "marianas_us", faction: "A", count: 28, expected: []string{"1635", "2250", "3935", "3549"}},
	} {
		t.Run(test.profile, func(t *testing.T) {
			strategy, err := NewStrategy(test.profile)
			if err != nil {
				t.Fatal(err)
			}
			snapshot := &Snapshot{
				Summary: Summary{Phase: game.PhaseDeploy, You: gqcli.Player{Faction: test.faction}},
				Map:     game.MapDefinition{Rows: 60, Cols: 89},
			}
			for index := 0; index < test.count; index++ {
				snapshot.Submarines = append(snapshot.Submarines, game.Submarine{ID: string(rune('a' + index)), Faction: test.faction})
			}
			orders := strategy.planDeployment(snapshot)
			if len(orders) != test.count {
				t.Fatalf("潜艇部署命令应为 %d 条，实际 %d", test.count, len(orders))
			}
			used := map[string]bool{}
			for index, order := range orders {
				if order.Type != "DEPLOY_SUB" || used[order.Coord] {
					t.Fatalf("潜艇部署命令错误或重复：%+v", order)
				}
				used[order.Coord] = true
				nearest := 1000
				for _, area := range test.expected {
					nearest = min(nearest, game.Distance(order.Coord, area))
				}
				if nearest > 2 {
					t.Errorf("%s 不在预定前出巡逻区：%s", order.UnitID, order.Coord)
				}
				if index < len(test.expected) && order.Coord != test.expected[index] {
					t.Errorf("第 %d 艘潜艇应先建立巡逻线 %s，实际 %s", index+1, test.expected[index], order.Coord)
				}
			}
		})
	}
}

func TestStrikeUsesMaximumNormalLoadedRange(t *testing.T) {
	strategy := coralStrategy(t)
	snapshot := battleSnapshot()
	carrier := game.Unit{ID: "cv", Type: "CV", FleetID: "F", Faction: "A", Coord: "0101"}
	snapshot.Fleets = []game.FleetGroup{
		{ID: "cv", FleetID: "F", Faction: "A", Coord: "0101", Members: []game.Unit{carrier}},
		{ID: "enemy", FleetID: "E", Faction: "B", Coord: "0115", ContactLevel: 3, ContactCapitals: []string{"carrier"}},
	}
	aircraft := []game.AirUnit{
		{AircraftState: game.AircraftState{ID: "d1", Faction: "A", Kind: "dive_bomber", Status: "hangar", BaseRange: 37, AntiShip: 4, AntiGround: 4}, CarrierID: "cv"},
		{AircraftState: game.AircraftState{ID: "d2", Faction: "A", Kind: "dive_bomber", Status: "hangar", BaseRange: 37, AntiShip: 4, AntiGround: 4}, CarrierID: "cv"},
	}
	snapshot.Aviation.Carriers = []game.CarrierAirStatus{{UnitID: "cv", Aircraft: aircraft}}
	orders := strategy.planStrikes(snapshot, map[string]bool{})
	if len(orders) != 1 || orders[0].Type != "LAUNCH_STRIKE" {
		t.Fatalf("最大正常航程内的远程空袭应被允许：%+v", orders)
	}
	if orders[0].TargetFleetID != "E" || len(orders[0].AircraftIDs) != 2 {
		t.Fatalf("空袭目标或编组错误：%+v", orders[0])
	}
	snapshot.Fleets[1].Coord = "0140"
	if orders := strategy.planStrikes(snapshot, map[string]bool{}); len(orders) != 0 {
		t.Fatalf("超出正常挂载航程的目标不应出击：%+v", orders)
	}
}

func TestStrikeRequiresUsableContact(t *testing.T) {
	strategy := coralStrategy(t)
	snapshot := battleSnapshot()
	snapshot.Fleets = []game.FleetGroup{{FleetID: "E", Faction: "B", Coord: "1010", ContactLevel: 0}}
	if _, ok := strategy.selectStrikeTarget(snapshot); ok {
		t.Fatal("没有有效接触时不应组织空袭")
	}
	snapshot.Fleets[0].ContactLevel = 1
	if _, ok := strategy.selectStrikeTarget(snapshot); !ok {
		t.Fatal("刚获得的一级接触可以作为低评分空袭候选")
	}
	snapshot.Fleets[0].ContactStaleTurns = 2
	if _, ok := strategy.selectStrikeTarget(snapshot); ok {
		t.Fatal("已经过期的一级接触不应触发空袭")
	}
}

func TestGroundCAPGroupsByAirfieldAndSkipsDestroyedRunways(t *testing.T) {
	strategy := coralStrategy(t)
	snapshot := battleSnapshot()
	snapshot.GroundAir = []game.AirfieldAirStatus{
		{UnitID: "af-1", Faction: "A", Runways: 3},
		{UnitID: "af-2", Faction: "A", Runways: 0},
	}
	snapshot.GroundAircraft = []game.AirUnit{
		{AircraftState: game.AircraftState{ID: "p40-1", DefinitionID: "p40", Faction: "A", Kind: "fighter", Status: "hangar"}, CarrierID: "af-1"},
		{AircraftState: game.AircraftState{ID: "p40-2", DefinitionID: "p40", Faction: "A", Kind: "fighter", Status: "hangar"}, CarrierID: "af-1"},
		{AircraftState: game.AircraftState{ID: "p40-3", DefinitionID: "p40", Faction: "A", Kind: "fighter", Status: "hangar"}, CarrierID: "af-2"},
	}
	orders := strategy.planCAP(snapshot, map[string]bool{})
	if len(orders) != 2 || orders[0].Type != "LAUNCH_CAP" {
		t.Fatalf("只有一个可用机场，应只生成一组CAP及循环命令：%+v", orders)
	}
	ids := orders[0].AircraftIDs
	if len(ids) != 2 || ids[0] != "p40-1" || ids[1] != "p40-2" {
		t.Fatalf("不同机场被错误合批或跑道毁损机场未跳过：%v", ids)
	}
}

func TestCarrierCAPSkipsBlockedDeck(t *testing.T) {
	strategy := coralStrategy(t)
	snapshot := battleSnapshot()
	carrier := game.Unit{ID: "cv", Type: "CV", FleetID: "F", Faction: "A"}
	snapshot.Fleets = []game.FleetGroup{{ID: "cv", FleetID: "F", Faction: "A", Members: []game.Unit{carrier}}}
	snapshot.Aviation.Carriers = []game.CarrierAirStatus{{
		UnitID: "cv", BlockedReason: "飞行甲板已被摧毁",
		Aircraft: []game.AirUnit{{AircraftState: game.AircraftState{ID: "f1", Faction: "A", Kind: "fighter", Status: "hangar"}, CarrierID: "cv"}},
	}}
	if orders := strategy.planCAP(snapshot, map[string]bool{}); len(orders) != 0 {
		t.Fatalf("甲板摧毁后不应反复提交CAP：%+v", orders)
	}
}

func TestFirstCarrierReconUsesFleetSeaplane(t *testing.T) {
	strategy := coralStrategy(t)
	snapshot := battleSnapshot()
	cv := game.Unit{ID: "cv", Type: "CV", FleetID: "F", Faction: "A", Coord: "1010"}
	ca := game.Unit{ID: "ca", Type: "CA", FleetID: "F", Faction: "A", Coord: "1010"}
	snapshot.Fleets = []game.FleetGroup{{ID: "cv", FleetID: "F", Faction: "A", Coord: "1010", Members: []game.Unit{cv, ca}}}
	snapshot.Aviation.Carriers = []game.CarrierAirStatus{
		{UnitID: "cv", Aircraft: []game.AirUnit{{AircraftState: game.AircraftState{ID: "sbd", Faction: "A", Kind: "dive_bomber", Status: "hangar", BaseRange: 13, Coord: "1010"}, CarrierID: "cv"}}},
		{UnitID: "ca", Aircraft: []game.AirUnit{{AircraftState: game.AircraftState{ID: "soc", Faction: "A", Kind: "recon", Status: "hangar", BaseRange: 9, Coord: "1010", Seaplane: true}, CarrierID: "ca"}}},
	}
	orders := strategy.planRecon(snapshot, &Memory{Contacts: map[string]ContactMemory{}}, map[string]bool{})
	if len(orders) == 0 || len(orders[0].AircraftIDs) != 1 || orders[0].AircraftIDs[0] != "soc" {
		t.Fatalf("首轮舰载侦察应使用舰队水上飞机：%+v", orders)
	}
}

func TestReconSkipsAircraftOnWithdrawingShip(t *testing.T) {
	strategy := coralStrategy(t)
	snapshot := battleSnapshot()
	bb := game.Unit{ID: "bb", Type: "BB", FleetID: "F-withdraw-bb", Faction: "A", Coord: "1010", Withdrawing: true}
	snapshot.Fleets = []game.FleetGroup{{ID: bb.FleetID, FleetID: bb.FleetID, Faction: "A", Coord: bb.Coord, Withdrawing: true, Members: []game.Unit{bb}}}
	snapshot.Aviation.Carriers = []game.CarrierAirStatus{{UnitID: bb.ID, Aircraft: []game.AirUnit{{
		AircraftState: game.AircraftState{ID: "os2u", Faction: "A", Kind: "recon", Status: "hangar", BaseRange: 9, Coord: bb.Coord, Seaplane: true}, CarrierID: bb.ID,
	}}}}
	orders := strategy.planRecon(snapshot, &Memory{Contacts: map[string]ContactMemory{}}, map[string]bool{})
	if len(orders) != 0 {
		t.Fatalf("强制撤离舰上的飞机不应再收到侦察起飞命令：%+v", orders)
	}
}

func TestReconFillsTwoSourceLanesWithoutAutomaticCycle(t *testing.T) {
	strategy := coralStrategy(t)
	snapshot := battleSnapshot()
	cv := game.Unit{ID: "cv", Type: "CV", FleetID: "F", Faction: "A", Coord: "1010"}
	ca := game.Unit{ID: "ca", Type: "CA", FleetID: "F", Faction: "A", Coord: "1010"}
	snapshot.Fleets = []game.FleetGroup{{ID: "cv", FleetID: "F", Faction: "A", Coord: "1010", Members: []game.Unit{cv, ca}}}
	snapshot.Aviation.Carriers = []game.CarrierAirStatus{{UnitID: "ca", Aircraft: []game.AirUnit{
		{AircraftState: game.AircraftState{ID: "soc-1", Faction: "A", Kind: "recon", Status: "hangar", BaseRange: 9, Coord: "1010", Seaplane: true}, CarrierID: "ca"},
		{AircraftState: game.AircraftState{ID: "soc-2", Faction: "A", Kind: "recon", Status: "hangar", BaseRange: 9, Coord: "1010", Seaplane: true}, CarrierID: "ca"},
		{AircraftState: game.AircraftState{ID: "soc-3", Faction: "A", Kind: "recon", Status: "hangar", BaseRange: 9, Coord: "1010", Seaplane: true}, CarrierID: "ca"},
	}}}
	orders := strategy.planRecon(snapshot, &Memory{Contacts: map[string]ContactMemory{}}, map[string]bool{})
	if len(orders) != 2 {
		t.Fatalf("同一舰队应立即补满两个侦察栏位，实际命令：%+v", orders)
	}
	for _, order := range orders {
		if order.Type != "LAUNCH_RECON" {
			t.Fatalf("侦察不应永远自动循环同一扇面：%+v", order)
		}
	}
}

func TestStrikeAttacksPublicAirfieldWithoutFleetContact(t *testing.T) {
	strategy := coralStrategy(t)
	snapshot := battleSnapshot()
	carrier := game.Unit{ID: "cv", Type: "CV", FleetID: "F", Faction: "A", Coord: "1010"}
	snapshot.Fleets = []game.FleetGroup{{ID: "cv", FleetID: "F", Faction: "A", Coord: "1010", Members: []game.Unit{carrier}}}
	snapshot.Airfields = []game.Airfield{{ID: "enemy-af", Faction: "B", Coord: "1015", Type: game.AirfieldLarge, Runways: 3, Strength: 10}}
	snapshot.Aviation.Carriers = []game.CarrierAirStatus{{UnitID: "cv", Aircraft: []game.AirUnit{
		{AircraftState: game.AircraftState{ID: "d1", Faction: "A", Kind: "dive_bomber", Status: "hangar", BaseRange: 37, AntiShip: 4, AntiGround: 4}, CarrierID: "cv"},
		{AircraftState: game.AircraftState{ID: "d2", Faction: "A", Kind: "dive_bomber", Status: "hangar", BaseRange: 37, AntiShip: 4, AntiGround: 4}, CarrierID: "cv"},
	}}}
	orders := strategy.planStrikes(snapshot, map[string]bool{})
	if len(orders) != 1 || orders[0].Coord != "1015" || orders[0].TargetFleetID != "" {
		t.Fatalf("没有舰队接触时也应压制公开机场：%+v", orders)
	}
}

func TestAirborneStrikeDoesNotBlockNextWave(t *testing.T) {
	strategy := coralStrategy(t)
	snapshot := battleSnapshot()
	carrier := game.Unit{ID: "cv", Type: "CV", FleetID: "F", Faction: "A", Coord: "1010"}
	snapshot.Fleets = []game.FleetGroup{
		{ID: "cv", FleetID: "F", Faction: "A", Coord: "1010", Members: []game.Unit{carrier}},
		{ID: "enemy", FleetID: "E", Faction: "B", Coord: "1015", ContactLevel: 4, ContactCapitals: []string{"carrier"}},
	}
	snapshot.Aviation.Tasks = []game.AirTask{{ID: "wave-1", FleetID: "F", Kind: "attack", AirborneCount: 8}}
	snapshot.Aviation.Carriers = []game.CarrierAirStatus{{UnitID: "cv", Aircraft: []game.AirUnit{
		{AircraftState: game.AircraftState{ID: "d1", Faction: "A", Kind: "dive_bomber", Status: "hangar", BaseRange: 37, AntiShip: 4, AntiGround: 4}, CarrierID: "cv"},
		{AircraftState: game.AircraftState{ID: "d2", Faction: "A", Kind: "dive_bomber", Status: "hangar", BaseRange: 37, AntiShip: 4, AntiGround: 4}, CarrierID: "cv"},
	}}}
	orders := strategy.planStrikes(snapshot, map[string]bool{})
	if len(orders) != 1 || orders[0].Type != "LAUNCH_STRIKE" || orders[0].TaskID == "wave-1" {
		t.Fatalf("在途第一波不应锁死第二波出击：%+v", orders)
	}
}

func TestGroundAirfieldsLaunchIndependentStrikes(t *testing.T) {
	strategy := coralStrategy(t)
	snapshot := battleSnapshot()
	snapshot.GroundAir = []game.AirfieldAirStatus{{UnitID: "af-1", Faction: "A", Runways: 3}, {UnitID: "af-2", Faction: "A", Runways: 3}}
	snapshot.Airfields = []game.Airfield{
		{ID: "enemy-af", Faction: "B", Coord: "1015", Type: game.AirfieldMedium, Runways: 2, Strength: 10},
		{ID: "af-1", Faction: "A", Coord: "1010", Type: game.AirfieldLarge, Runways: 3, Strength: 15},
		{ID: "af-2", Faction: "A", Coord: "1010", Type: game.AirfieldLarge, Runways: 3, Strength: 15},
	}
	for _, airfieldID := range []string{"af-1", "af-2"} {
		for index := 0; index < 2; index++ {
			snapshot.GroundAircraft = append(snapshot.GroundAircraft, game.AirUnit{AircraftState: game.AircraftState{ID: airfieldID + "-b" + string(rune('1'+index)), Faction: "A", Kind: "medium_bomber",
				Status: "hangar", Coord: "", BaseRange: 40, AntiShip: 3, AntiGround: 4}, CarrierID: airfieldID,
			})
		}
	}
	orders := strategy.planStrikes(snapshot, map[string]bool{})
	if len(orders) != 2 {
		t.Fatalf("不同机场应各自组织空袭，实际：%+v", orders)
	}
}

func TestStrikeDoesNotFixateOnSeaplaneBase(t *testing.T) {
	strategy := coralStrategy(t)
	snapshot := battleSnapshot()
	carrier := game.Unit{ID: "cv", Type: "CV", FleetID: "F", Faction: "A", Coord: "1010"}
	snapshot.Fleets = []game.FleetGroup{{ID: "cv", FleetID: "F", Faction: "A", Coord: "1010", Members: []game.Unit{carrier}}}
	snapshot.Airfields = []game.Airfield{{ID: "enemy-af", Faction: "B", Coord: "1015", Type: game.AirfieldSeaplane, Runways: 4, Strength: 20}}
	snapshot.Aviation.Carriers = []game.CarrierAirStatus{{UnitID: "cv", Aircraft: []game.AirUnit{
		{AircraftState: game.AircraftState{ID: "d1", Faction: "A", Kind: "dive_bomber", Status: "hangar", BaseRange: 37, AntiShip: 4, AntiGround: 4}, CarrierID: "cv"},
		{AircraftState: game.AircraftState{ID: "d2", Faction: "A", Kind: "dive_bomber", Status: "hangar", BaseRange: 37, AntiShip: 4, AntiGround: 4}, CarrierID: "cv"},
	}}}
	if orders := strategy.planStrikes(snapshot, map[string]bool{}); len(orders) != 0 {
		t.Fatalf("舰载主力不应反复消耗在低价值水上飞机基地：%+v", orders)
	}
}

// 甲板热加油的阵营：新放的 CAP 保持自动循环，返航的循环 CAP 算升空途中，Bot 不按住循环开关。
func TestDeckCycleFactionKeepsCAPCycleOn(t *testing.T) {
	strategy := marianasStrategy(t)
	fresh := func() (*Snapshot, []game.AirUnit) {
		snapshot := marianasUSSnapshot()
		carrier := addMarianasCarrierFleet(snapshot, "TF58.1", "2353", 0, 8)
		snapshot.Aviation.DeckCycle = true
		return snapshot, carrier.Aircraft
	}
	cycleOrders := func(orders []game.Order) map[string]bool {
		result := map[string]bool{}
		for _, order := range orders {
			if order.Type == "SET_AIR_CYCLE" {
				for _, id := range order.AircraftIDs {
					result[id] = order.Cycle
				}
			}
		}
		return result
	}

	snapshot, aircraft := fresh()
	orders := strategy.planCAP(snapshot, map[string]bool{})
	cycles := cycleOrders(orders)
	launched := ""
	for _, order := range orders {
		if order.Type == "LAUNCH_CAP" {
			launched = order.AircraftIDs[0]
		}
	}
	if launched == "" || !cycles[launched] {
		t.Fatalf("甲板循环阵营新放的 CAP 应保持自动循环：%+v", orders)
	}

	snapshot, aircraft = fresh()
	aircraft[0].Status, aircraft[0].TaskID, aircraft[0].TaskKind = "cap", "cap-TF58.1", "cap"
	aircraft[0].MaxRange, aircraft[0].RemainingRange = 22, 22
	aircraft[1].Status, aircraft[1].TaskID, aircraft[1].TaskKind = "cap", "cap-TF58.1", "cap"
	aircraft[1].Returning, aircraft[1].OnCycle = true, true
	aircraft[1].MaxRange, aircraft[1].RemainingRange = 22, 1
	if orders := strategy.planCAP(snapshot, map[string]bool{}); len(orders) != 0 {
		t.Fatalf("返航的循环 CAP 落地后在甲板上整备、很快再次升空，不应按住循环或另抽飞机：%+v", orders)
	}
}

func TestCarrierCAPRotatesInTwoRelays(t *testing.T) {
	strategy := marianasStrategy(t)
	fresh := func() (*Snapshot, []game.AirUnit) {
		snapshot := marianasUSSnapshot()
		carrier := addMarianasCarrierFleet(snapshot, "TF58.1", "2353", 0, 8)
		return snapshot, carrier.Aircraft
	}
	onStation := func(aircraft *game.AirUnit, remaining int) {
		aircraft.Status, aircraft.TaskID, aircraft.TaskKind = "cap", "cap-TF58.1", "cap"
		aircraft.MaxRange, aircraft.RemainingRange = 22, remaining
	}
	landed := func(aircraft *game.AirUnit, status string, cycle bool) {
		aircraft.Status, aircraft.TaskID, aircraft.TaskKind = status, "cap-TF58.1", "cap"
		aircraft.OnCycle, aircraft.MaxRange, aircraft.RemainingRange = cycle, 22, 17
	}
	launched := func(orders []game.Order) []string {
		for _, order := range orders {
			if order.Type == "LAUNCH_CAP" {
				return order.AircraftIDs
			}
		}
		return nil
	}

	snapshot, aircraft := fresh()
	used := map[string]bool{}
	orders := strategy.planCAP(snapshot, used)
	if ids := launched(orders); len(ids) != 1 || ids[0] != "TF58.1-f-00" {
		t.Fatalf("没有 CAP 在岗时先放飞第一批（一半）：%+v", orders)
	}
	if len(orders) != 2 || orders[1].Cycle {
		t.Fatalf("首批放飞后由 Bot 决定它落地后何时再飞，自动循环先关掉：%+v", orders)
	}
	if !used["TF58.1-f-01"] || used["TF58.1-f-02"] {
		t.Fatalf("第二批要用的战斗机应留给 CAP，其余仍可他用：used=%v f02=%v", used["TF58.1-f-01"], used["TF58.1-f-02"])
	}

	snapshot, aircraft = fresh()
	onStation(&aircraft[0], 22)
	if orders := strategy.planCAP(snapshot, map[string]bool{}); len(orders) != 0 {
		t.Fatalf("第一批刚升空、续航充足时不应急着放第二批：%+v", orders)
	}

	snapshot, aircraft = fresh()
	onStation(&aircraft[0], 13)
	if orders := strategy.planCAP(snapshot, map[string]bool{}); len(orders) != 0 {
		t.Fatalf("第一批续航还剩一半以上，第二批再等等：%+v", orders)
	}

	snapshot, aircraft = fresh()
	onStation(&aircraft[0], 12)
	used = map[string]bool{}
	orders = strategy.planCAP(snapshot, used)
	if ids := launched(orders); len(ids) != 1 || ids[0] != "TF58.1-f-01" {
		t.Fatalf("第一批飞掉一半续航后应放飞第二批：%+v", orders)
	}

	snapshot, aircraft = fresh()
	onStation(&aircraft[0], 22)
	aircraft[1].Status, aircraft[1].TaskID, aircraft[1].TaskKind = "service", "cap-TF58.1", "cap"
	if orders := strategy.planCAP(snapshot, map[string]bool{}); len(orders) != 0 {
		t.Fatalf("第二批已在升空途中时不应再放：%+v", orders)
	}

	snapshot, aircraft = fresh()
	onStation(&aircraft[0], 1)
	aircraft[0].Returning = true
	aircraft[0].OnCycle = true
	used = map[string]bool{}
	if orders := strategy.planCAP(snapshot, used); len(orders) != 0 || !used["TF58.1-f-01"] {
		t.Fatalf("循环开着的 CAP 返航后自己会再来一轮，算作下一批，不必另抽飞机也不必下命令：%+v used=%v", orders, used["TF58.1-f-01"])
	}

	snapshot, aircraft = fresh()
	onStation(&aircraft[0], 1)
	aircraft[0].Returning = true
	used = map[string]bool{}
	orders = strategy.planCAP(snapshot, used)
	if len(orders) != 1 || orders[0].Type != "SET_AIR_CYCLE" || !orders[0].Cycle || orders[0].AircraftIDs[0] != "TF58.1-f-00" {
		t.Fatalf("被按住的 CAP 返航时该轮到它接班，应重新打开循环而不是卡在机库：%+v", orders)
	}

	snapshot, aircraft = fresh()
	snapshot.Fleets[0].Members = append(snapshot.Fleets[0].Members, game.Unit{ID: "cv-2", Type: "CV", FleetID: "TF58.1", Faction: "A", Coord: "2353"})
	for index := 0; index < 4; index++ {
		landed(&aircraft[index], "recovery", true)
	}
	orders = strategy.planCAP(snapshot, map[string]bool{})
	if len(orders) != 1 || orders[0].Cycle || len(orders[0].AircraftIDs) != 2 || orders[0].AircraftIDs[0] != "TF58.1-f-02" {
		t.Fatalf("两批同时降落时只让一批自己再来一轮，另一批关掉循环按住：%+v", orders)
	}

	snapshot, aircraft = fresh()
	onStation(&aircraft[0], 22)
	landed(&aircraft[1], "recovery", true)
	landed(&aircraft[2], "hangar", false)
	landed(&aircraft[3], "elevator", false)
	aircraft[3].RemainingRange = 22
	orders = strategy.planCAP(snapshot, map[string]bool{})
	if len(orders) != 1 || orders[0].Cycle || orders[0].AircraftIDs[0] != "TF58.1-f-01" {
		t.Fatalf("还有一批在岗且续航充足时，落地的那批先按住；下降中的算机库、提升中的算升空途中：%+v", orders)
	}

	snapshot, aircraft = fresh()
	snapshot.Fleets[0].Members = append(snapshot.Fleets[0].Members, game.Unit{ID: "cv-2", Type: "CV", FleetID: "TF58.1", Faction: "A", Coord: "2353"})
	onStation(&aircraft[0], 12)
	landed(&aircraft[1], "elevator", false)
	used = map[string]bool{}
	orders = strategy.planCAP(snapshot, used)
	if len(orders) != 3 || !orders[0].Cycle || orders[0].AircraftIDs[0] != "TF58.1-f-01" || launched(orders) == nil || launched(orders)[0] != "TF58.1-f-02" || !used["TF58.1-f-03"] {
		t.Fatalf("该接班时先放行落地的一架，缺额再用新战斗机补，再往后的一批先留着不动：orders=%+v used03=%v", orders, used["TF58.1-f-03"])
	}

	snapshot, aircraft = fresh()
	onStation(&aircraft[0], 13)
	aircraft[0].MaxRange = 0
	if orders := strategy.planCAP(snapshot, map[string]bool{}); len(orders) != 0 {
		t.Fatalf("没有满油航程时按剩余航程兜底，13 点还没到换班线：%+v", orders)
	}
	aircraft[0].RemainingRange = 12
	if orders := strategy.planCAP(snapshot, map[string]bool{}); len(orders) == 0 {
		t.Fatalf("没有满油航程时剩余航程降到备用油加 8 应换班：%+v", orders)
	}
}
