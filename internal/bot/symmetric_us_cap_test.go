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

func TestSymmetricUSCAPLaunchesAllEighteenByDefault(t *testing.T) {
	strategy, snapshot := symmetricUSCAPSnapshot(t, 11)
	orders := strategy.planCAP(snapshot, map[string]bool{})
	// 平时每艘 6 架、一次放满，不分批轮换。
	if launched := len(capOrderIDs(orders, false)); launched != 18 {
		t.Fatalf("平时每艘 6 架应一次放满 18 架，实际 %d：%+v", launched, orders)
	}
	if len(capOrderIDs(orders, true)) != 0 {
		t.Fatalf("美军没有甲板热加油，CAP 不开自动循环、由 Bot 排班：%+v", orders)
	}
}

func TestSymmetricUSCAPRaisesToTwentySevenWhenEnemyCarriersConfirmed(t *testing.T) {
	strategy, snapshot := symmetricUSCAPSnapshot(t, 11)
	snapshot.Fleets = append(snapshot.Fleets, game.FleetGroup{FleetID: "B-CV", Faction: "B", Coord: "1519", ContactLevel: 3, ContactCapitals: []string{"carrier"}})
	if launched := len(capOrderIDs(strategy.planCAP(snapshot, map[string]bool{}), false)); launched != 27 {
		t.Fatalf("确认日军航母后每艘 9 架、一次放满 27 架，实际 %d", launched)
	}
	// 只有 2 级、看不出舰型时不算确认。
	snapshot.Fleets[1].ContactLevel = 2
	snapshot.Fleets[1].ContactCapitals = nil
	if launched := len(capOrderIDs(strategy.planCAP(snapshot, map[string]bool{}), false)); launched != 18 {
		t.Fatalf("没确认航母时应回到每艘 6 架（18），实际 %d", launched)
	}
}

// 日军的攻击编队（5 架以上）进 8 格：全军升空，每艘航母留 1 架（33 架里放 30）。
// 侦察机组再大、返航中的、或者只有两三架的小攻击波都不算。
func TestSymmetricUSCAPSurgesToThirtyWhenRaidCloses(t *testing.T) {
	strategy, snapshot := symmetricUSCAPSnapshot(t, 11)
	raid := func(contact string) int {
		snapshot.EnemyAir = []byte(`[` + contact + `]`)
		orders := strategy.planCAP(snapshot, map[string]bool{})
		if len(capOrderIDs(orders, true)) != 0 {
			t.Fatalf("紧急升空时不应再按平时的节奏放循环 CAP：%+v", orders)
		}
		return len(capOrderIDs(orders, false))
	}
	large := `{"coord":"2019","faction":"B","kind":"attack","count":0,"size_band":"large"}`
	surge := raid(large)
	if surge != 30 {
		t.Fatalf("日军大攻击编队进 8 格应全军升空 30 架（每艘留 1 架），实际 %d", surge)
	}
	snapshot.EnemyAir = []byte(`[` + large + `]`)
	launched := capOrderIDs(strategy.planCAP(snapshot, map[string]bool{}), false)
	kept := map[string]int{}
	for _, carrier := range snapshot.Aviation.Carriers {
		for _, aircraft := range carrier.Aircraft {
			found := false
			for _, id := range launched {
				found = found || id == aircraft.ID
			}
			if !found {
				kept[carrier.UnitID]++
			}
		}
	}
	if len(kept) != 3 {
		t.Fatalf("三艘航母各应留 1 架，实际留下的分布 %+v", kept)
	}
	for carrierID, n := range kept {
		if n != 1 {
			t.Fatalf("%s 应只留 1 架，实际 %d", carrierID, n)
		}
	}
	// 同一份快照重复规划结果不变。
	snapshot.EnemyAir = []byte(`[` + large + `]`)
	if again := capOrderIDs(strategy.planCAP(snapshot, map[string]bool{}), false); fmt.Sprint(again) != fmt.Sprint(launched) {
		t.Fatalf("同一回合重复规划应给出同一批：%v vs %v", launched, again)
	}
	for name, contact := range map[string]string{
		"8 格外的大攻击编队":  `{"coord":"0909","faction":"B","kind":"attack","count":0,"size_band":"large"}`,
		"8 格内的日军侦察机组": `{"coord":"2019","faction":"B","kind":"recon","count":12,"size_band":"large"}`,
		"8 格内的小攻击波":   `{"coord":"2019","faction":"B","kind":"attack","count":2,"size_band":"small"}`,
		"返航中的大攻击编队":   `{"coord":"2019","faction":"B","kind":"attack","count":0,"size_band":"large","returning":true}`,
	} {
		if n := raid(contact); n != 18 {
			t.Fatalf("%s 不该触发全军升空，应按平时放 18 架，实际 %d", name, n)
		}
	}
	// 中编队（5–8 架）的攻击编队也算。
	if n := raid(`{"coord":"2019","faction":"B","kind":"attack","count":6,"size_band":"medium"}`); n != 30 {
		t.Fatalf("日军中编队攻击编队进 8 格也应全军升空 30 架，实际 %d", n)
	}
}

// 美军两支航母队平时各走各的；侦察确认了日军航母队后靠拢到同一格或相邻格（一队上空的 CAP 才能掩护
// 另一队），并保持一段——接触一过时就散开的话，日军的下一波可能已经在路上（舰艇雷达 5 格内才发现机群）。
func TestSymmetricUSCarrierPairsUpWhenEnemyCarriersAreFound(t *testing.T) {
	strategy := symmetricUSStrategy(t)
	snapshot := symmetricJapanSnapshot("A")
	carrier := game.Unit{ID: "cv1", Type: "CV", FleetID: "A-CV1", Faction: "A", Coord: "2522"}
	fleet := game.FleetGroup{ID: "cv1", FleetID: "A-CV1", Faction: "A", Coord: "2522", Members: []game.Unit{carrier}}
	snapshot.Aviation.Carriers = []game.CarrierAirStatus{{UnitID: "cv1", DeckLength: 10, Aircraft: []game.AirUnit{{AircraftState: game.AircraftState{ID: "cv1-sbd", DefinitionID: "sb2c", Kind: "dive_bomber", BaseRange: 14, AntiShip: 2}, CarrierID: "cv1"}}}}
	// 伴队在 2722（比本队离敌航母 1622 更远两格）；敌航母起初只有 2 级接触，看不出舰型。
	partner := game.FleetGroup{ID: "cv2", FleetID: "A-CV2", Faction: "A", Coord: "2722", Members: []game.Unit{{ID: "cv2", Type: "CV", FleetID: "A-CV2", Faction: "A", Coord: "2722"}}}
	snapshot.Fleets = []game.FleetGroup{fleet, partner, {FleetID: "B-CV", Faction: "B", Coord: "1622", ContactLevel: 2}}
	enemy := &snapshot.Fleets[2]
	memory := symmetricJapanMemory()

	// 还没确认日军航母：不靠拢，站位只看敌航母。
	intent := strategy.newSymmetricUSCarrierIntent(snapshot, fleet, MovementIntent{}, memory)
	if game.Distance(intent.Destination, "1622") >= game.Distance("2722", "1622") {
		t.Fatalf("没发现日军航母时两支航母队各走各的，目的地 %s 应朝敌航母", intent.Destination)
	}
	if memory.SymmetricUSPairingUntil != 0 {
		t.Fatalf("没有威胁不该进入靠拢期：%d", memory.SymmetricUSPairingUntil)
	}

	// 3 级接触确认了航母：靠拢到伴队旁边，从这一回合起保持 symmetricUSPairingHold 回合。
	enemy.ContactLevel, enemy.ContactCapitals = 3, []string{"carrier"}
	intent = strategy.newSymmetricUSCarrierIntent(snapshot, fleet, MovementIntent{}, memory)
	if distance := game.Distance(intent.Destination, "2722"); distance > 1 {
		t.Fatalf("确认日军航母后应靠拢到伴队同一格或相邻，目的地 %s 离伴队 %d 格", intent.Destination, distance)
	}
	if memory.SymmetricUSPairingUntil != snapshot.Turn+symmetricUSPairingHold {
		t.Fatalf("靠拢应保持到回合 %d，实际记到 %d", snapshot.Turn+symmetricUSPairingHold, memory.SymmetricUSPairingUntil)
	}

	// 接触消失后保持期内照样靠拢：没有舰队接触时走巡逻分支，也不回自己的任务区。
	snapshot.Fleets = snapshot.Fleets[:2]
	snapshot.Turn += symmetricUSPairingHold
	intent = strategy.newSymmetricUSCarrierIntent(snapshot, fleet, MovementIntent{}, memory)
	if distance := game.Distance(intent.Destination, "2722"); distance > 1 {
		t.Fatalf("保持期内接触消失也应继续靠拢，目的地 %s 离伴队 %d 格", intent.Destination, distance)
	}
	// 过了截止回合：散开，各回任务区。
	snapshot.Turn++
	intent = strategy.newSymmetricUSCarrierIntent(snapshot, fleet, MovementIntent{}, memory)
	if distance := game.Distance(intent.Destination, "2722"); distance <= 1 {
		t.Fatalf("过了保持期应散开，目的地 %s 不该还贴着伴队", intent.Destination)
	}

	// 没有舰队接触，但看到了日军攻击编队：同样靠拢；已经在返航的不算。
	snapshot.Turn = 21
	for _, returning := range []bool{false, true} {
		memory = symmetricJapanMemory()
		snapshot.EnemyAir = []byte(fmt.Sprintf(`[{"coord":"2019","faction":"B","kind":"attack","count":0,"size_band":"large","returning":%t}]`, returning))
		intent = strategy.newSymmetricUSCarrierIntent(snapshot, fleet, MovementIntent{}, memory)
		distance := game.Distance(intent.Destination, "2722")
		if !returning && distance > 1 {
			t.Fatalf("看到日军攻击编队应靠拢，目的地 %s 离伴队 %d 格", intent.Destination, distance)
		}
		if returning && (distance <= 1 || memory.SymmetricUSPairingUntil != 0) {
			t.Fatalf("返航中的日军攻击编队不算威胁，不该靠拢（目的地 %s，靠拢到 %d）", intent.Destination, memory.SymmetricUSPairingUntil)
		}
	}

	// 另一支舰队没有航母了，就不该再当伴队。
	snapshot.EnemyAir = nil
	snapshot.Fleets[1].Members = []game.Unit{{ID: "dd", Type: "DD", FleetID: "A-CV2", Faction: "A", Coord: "2722"}}
	snapshot.Fleets = append(snapshot.Fleets, *enemy)
	if strategy.symmetricUSPartnerCoord(snapshot, "A-CV1", memory) != "" {
		t.Fatal("另一支舰队没有航母了就不该再当伴队")
	}
}
