package bot

import (
	"fmt"
	"testing"

	"generalquarters/internal/game"
)

// symmetricUSCAPSnapshot 造一支三艘航母的美军航母队，每艘 perCarrier 架 F6F 在机库待命。
func symmetricUSCAPSnapshot(t *testing.T, perCarrier int) (*HeuristicStrategy, *Snapshot) {
	t.Helper()
	strategy := symmetricUSStrategy(t)
	snapshot := symmetricJapanSnapshot("A")
	members := make([]game.Unit, 0, 3)
	carriers := make([]game.CarrierAirStatus, 0, 3)
	for index := 0; index < 3; index++ {
		carrierID := fmt.Sprintf("cv%d", index)
		members = append(members, game.Unit{ID: carrierID, Type: "CV", FleetID: "A-CV1", Faction: "A", Coord: "2522"})
		status := game.CarrierAirStatus{UnitID: carrierID, DeckLength: 10}
		for n := 0; n < perCarrier; n++ {
			status.Aircraft = append(status.Aircraft, game.AirUnit{AircraftState: game.AircraftState{ID: fmt.Sprintf("%s-f6f-x%d", carrierID, n), DefinitionID: "f6f", Faction: "A", Kind: "fighter", Status: "hangar", AirCombat: 3}, CarrierID: carrierID})
		}
		carriers = append(carriers, status)
	}
	snapshot.Fleets = []game.FleetGroup{{ID: "cv0", FleetID: "A-CV1", Faction: "A", Coord: "2522", Members: members}}
	snapshot.Aviation.Carriers = carriers
	return strategy, snapshot
}

// capOrderIDs 返回 LAUNCH_CAP 放飞的战斗机，按紧跟的那条 SET_AIR_CYCLE 的开关分开：
// 没有甲板热加油的阵营 Bot 放的是 Cycle:false（落地后由 Bot 重新排班再放行）。
func capOrderIDs(orders []game.Order, cycle bool) []string {
	ids := []string{}
	for index, order := range orders {
		if order.Type != "LAUNCH_CAP" {
			continue
		}
		follows := index+1 < len(orders) && orders[index+1].Type == "SET_AIR_CYCLE" && orders[index+1].Cycle == cycle
		if follows {
			ids = append(ids, order.AircraftIDs...)
		}
	}
	return ids
}

func TestSymmetricUSCAPKeepsSixPerCarrierByDefault(t *testing.T) {
	strategy, snapshot := symmetricUSCAPSnapshot(t, 11)
	orders := strategy.planCAP(snapshot, map[string]bool{})
	// 两批轮换：第一批是上限的一半 = 3 艘 × 6 ÷ 2。
	if launched := len(capOrderIDs(orders, false)); launched != 9 {
		t.Fatalf("平时每艘 6 架、分两批轮换，首批应放 9 架，实际 %d：%+v", launched, orders)
	}
	if len(capOrderIDs(orders, true)) != 0 {
		t.Fatalf("美军没有甲板热加油，平时放的 CAP 不开自动循环、由 Bot 排班：%+v", orders)
	}
}

func TestSymmetricUSCAPRaisesToNineWhenEnemyCarriersConfirmed(t *testing.T) {
	strategy, snapshot := symmetricUSCAPSnapshot(t, 11)
	snapshot.Fleets = append(snapshot.Fleets, game.FleetGroup{FleetID: "B-CV", Faction: "B", Coord: "1519", ContactLevel: 3, ContactCapitals: []string{"carrier"}})
	if launched := len(capOrderIDs(strategy.planCAP(snapshot, map[string]bool{}), false)); launched != 14 {
		t.Fatalf("确认日军航母后每艘 9 架、首批应放 14 架（27 ÷ 2 向上取整），实际 %d", launched)
	}
	// 只有 2 级、看不出舰型时不算确认。
	snapshot.Fleets[1].ContactLevel = 2
	snapshot.Fleets[1].ContactCapitals = nil
	if launched := len(capOrderIDs(strategy.planCAP(snapshot, map[string]bool{}), false)); launched != 9 {
		t.Fatalf("没确认航母时应回到每艘 6 架（首批 9），实际 %d", launched)
	}
}

func TestSymmetricUSEmergencyCAPLaunchesEverythingButKeepsOneOrTwo(t *testing.T) {
	strategy, snapshot := symmetricUSCAPSnapshot(t, 11)
	// 一支日军大机群（攻击任务）进 8 格。
	snapshot.EnemyAir = []byte(`[{"coord":"2019","faction":"B","kind":"attack","count":0,"size_band":"large"}]`)
	orders := strategy.planCAP(snapshot, map[string]bool{})
	surge := capOrderIDs(orders, false)
	if len(capOrderIDs(orders, true)) != 0 {
		t.Fatalf("紧急升空时不应再按平时的节奏放循环 CAP：%+v", orders)
	}
	// 每艘航母留 1–2 架：33 架里升空 27–30 架。
	if len(surge) < 27 || len(surge) > 30 {
		t.Fatalf("全军升空应放 27–30 架（每艘留 1–2 架），实际 %d", len(surge))
	}
	for _, carrier := range snapshot.Aviation.Carriers {
		launched := 0
		for _, aircraft := range carrier.Aircraft {
			for _, id := range surge {
				if id == aircraft.ID {
					launched++
				}
			}
		}
		if kept := len(carrier.Aircraft) - launched; kept < 1 || kept > 2 {
			t.Fatalf("%s 应留 1–2 架，实际留 %d 架", carrier.UnitID, kept)
		}
	}
	// 同一份快照重复规划结果不变。
	again := capOrderIDs(strategy.planCAP(snapshot, map[string]bool{}), false)
	if fmt.Sprint(again) != fmt.Sprint(surge) {
		t.Fatalf("同一回合重复规划应给出同一批：%v vs %v", surge, again)
	}
	// 大机群在 8 格外不触发：回到平时的节奏（首批 9 架），而不是全军升空的 27–30 架。
	snapshot.EnemyAir = []byte(`[{"coord":"0909","faction":"B","kind":"attack","count":0,"size_band":"large"}]`)
	if game.Distance("2522", "0909") <= symmetricUSAlertRadius {
		t.Fatalf("测试前提：0909 应在 %d 格外，实际 %d 格", symmetricUSAlertRadius, game.Distance("2522", "0909"))
	}
	if launched := len(capOrderIDs(strategy.planCAP(snapshot, map[string]bool{}), false)); launched != 9 {
		t.Fatalf("大机群还在远处时不应紧急升空，应按平时放 9 架，实际 %d", launched)
	}
}

// 美军两支航母队要贴着走：另一队还在时，航母队的站位选在它旁边（同一格或相邻），
// 这样一队上空的 CAP 能掩护另一队——CAP 只接目标格及邻近 1 格内的空袭。
// 场景特意让伴队站在“离敌航母更远”的方向：不看伴队的话目的地会朝敌航母那边挪。
func TestSymmetricUSCarrierStaysBesideItsPartner(t *testing.T) {
	strategy := symmetricUSStrategy(t)
	snapshot := symmetricJapanSnapshot("A")
	carrier := game.Unit{ID: "cv1", Type: "CV", FleetID: "A-CV1", Faction: "A", Coord: "2522"}
	fleet := game.FleetGroup{ID: "cv1", FleetID: "A-CV1", Faction: "A", Coord: "2522", Members: []game.Unit{carrier}}
	snapshot.Aviation.Carriers = []game.CarrierAirStatus{{UnitID: "cv1", DeckLength: 10, Aircraft: []game.AirUnit{{AircraftState: game.AircraftState{ID: "cv1-sbd", DefinitionID: "sb2c", Kind: "dive_bomber", BaseRange: 14, AntiShip: 2}, CarrierID: "cv1"}}}}
	// 伴队在 2722（比本队离敌航母 1622 更远两格）。
	snapshot.Fleets = []game.FleetGroup{
		fleet,
		{ID: "cv2", FleetID: "A-CV2", Faction: "A", Coord: "2722", Members: []game.Unit{{ID: "cv2", Type: "CV", FleetID: "A-CV2", Faction: "A", Coord: "2722"}}},
		{FleetID: "B-CV", Faction: "B", Coord: "1622", ContactLevel: 4, ContactCapitals: []string{"carrier"}},
	}
	intent := strategy.newSymmetricUSCarrierIntent(snapshot, fleet, MovementIntent{})
	if distance := game.Distance(intent.Destination, "2722"); distance > 1 {
		t.Fatalf("另一支航母队还在时，应贴着它站位（同一格或相邻），目的地 %s 离伴队 %d 格", intent.Destination, distance)
	}
	// 伴队没了（航母全沉或被拆掉），不再受这条约束：目的地回到只看敌航母的位置。
	snapshot.Fleets[1].Members = []game.Unit{{ID: "dd", Type: "DD", FleetID: "A-CV2", Faction: "A", Coord: "2722"}}
	if strategy.symmetricUSPartnerCoord(snapshot, "A-CV1") != "" {
		t.Fatal("另一支舰队没有航母了就不该再当伴队")
	}
	intent = strategy.newSymmetricUSCarrierIntent(snapshot, fleet, MovementIntent{})
	if game.Distance(intent.Destination, "1622") >= game.Distance("2722", "1622") {
		t.Fatalf("没有伴队时站位应只看敌航母（朝它靠近到打击距离），目的地 %s", intent.Destination)
	}
}
