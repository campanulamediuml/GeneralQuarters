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
