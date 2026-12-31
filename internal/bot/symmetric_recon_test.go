package bot

import (
	"fmt"
	"strings"
	"testing"

	"generalquarters/internal/game"
)

// symmetricReconSnapshot 造对称海域的侦察快照：B-SF 有 ships 艘舰、每艘 perShip 架水侦（首舰再多一架俯冲轰炸机，
// 它不该被拉去侦察），岸基基地 af-b 有 ground 架水侦。所有飞机都在机库待命。
func symmetricReconSnapshot(t *testing.T, profile string, ships, perShip, ground int) (*HeuristicStrategy, *Snapshot) {
	t.Helper()
	strategy, err := NewStrategy(profile)
	if err != nil {
		t.Fatal(err)
	}
	faction := "B"
	fleetID := "B-SF"
	airfieldID := "af-b"
	if profile == "symmetric_us" {
		faction, fleetID, airfieldID = "A", "A-BB1", "af-a"
	}
	snapshot := symmetricJapanSnapshot(faction)
	snapshot.Clock.Day, snapshot.Clock.Time = 3, "04:00"
	seaplane := func(carrierID, id string) game.AirUnit {
		return game.AirUnit{AircraftState: game.AircraftState{ID: id, DefinitionID: "e13a", Faction: faction, Kind: "recon", Status: "hangar", MaxRange: 14, Seaplane: true}, CarrierID: carrierID}
	}
	members := make([]game.Unit, 0, ships)
	carriers := make([]game.CarrierAirStatus, 0, ships)
	for index := 0; index < ships; index++ {
		carrierID := fmt.Sprintf("%s-ship-%d", fleetID, index)
		members = append(members, game.Unit{ID: carrierID, Type: "BB", FleetID: fleetID, Faction: faction, Coord: "2020"})
		status := game.CarrierAirStatus{UnitID: carrierID}
		for n := 0; n < perShip; n++ {
			status.Aircraft = append(status.Aircraft, seaplane(carrierID, fmt.Sprintf("%s-recon-x%d", carrierID, n)))
		}
		if index == 0 {
			status.Aircraft = append(status.Aircraft, game.AirUnit{AircraftState: game.AircraftState{ID: fleetID + "-ship-0-dive-x0", DefinitionID: "d4y", Faction: faction, Kind: "dive_bomber", Status: "hangar", MaxRange: 14}, CarrierID: carrierID})
		}
		carriers = append(carriers, status)
	}
	snapshot.Fleets = []game.FleetGroup{{ID: members[0].ID, FleetID: fleetID, Faction: faction, Coord: "2020", Members: members}}
	snapshot.Aviation.Carriers = carriers
	for n := 0; n < ground; n++ {
		snapshot.GroundAircraft = append(snapshot.GroundAircraft, game.AirUnit{
			AircraftState: game.AircraftState{ID: fmt.Sprintf("%s-recon-x%d", airfieldID, n), DefinitionID: "h6k", Faction: faction, Kind: "recon", Status: "hangar", MaxRange: 48, Seaplane: true},
			CarrierID:     airfieldID,
		})
	}
	if ground > 0 {
		snapshot.GroundAir = []game.AirfieldAirStatus{{UnitID: airfieldID, Faction: faction, Coord: "1404", Runways: 1}}
	}
	return strategy, snapshot
}

func reconOrders(orders []game.Order) []game.Order {
	result := []game.Order{}
	for _, order := range orders {
		if order.Type == "LAUNCH_RECON" {
			result = append(result, order)
		}
	}
	return result
}

func TestSymmetricReconOpensOwnGroupPerSource(t *testing.T) {
	strategy, snapshot := symmetricReconSnapshot(t, "symmetric_japan", 2, 2, 3)
	memory := symmetricJapanMemory()
	// 04:00 之前作业窗口没开：舰载水侦不弹射，岸基水侦照飞。
	snapshot.Clock.Time, snapshot.Clock.ServiceOpen = "03:59", false
	orders := reconOrders(strategy.planRecon(snapshot, memory, map[string]bool{}))
	if len(orders) != 1 || !strings.HasPrefix(orders[0].AircraftIDs[0], "af-b-") {
		t.Fatalf("04:00 之前只有岸基水侦组织搜索，实际 %+v", orders)
	}
	if _, planned := memory.SymmetricRecon["B-SF"]; planned {
		t.Fatalf("舰载在作业窗口开放前不该记搜索计划：%+v", memory.SymmetricRecon)
	}
	snapshot.Clock.Time, snapshot.Clock.ServiceOpen = "04:00", true
	used := map[string]bool{}
	orders = reconOrders(strategy.planRecon(snapshot, memory, used))
	if len(orders) != 2 {
		t.Fatalf("舰队和基地各开一个搜索组，应共 2 条命令，实际 %+v", orders)
	}
	headings := map[string]string{}
	for _, order := range orders {
		if order.TaskID != "" || order.SectorWidth != 120 || len(order.AircraftIDs) != 1 {
			t.Fatalf("新组应先放一架、120 度扇面、不带 TaskID，实际 %+v", order)
		}
		id := order.AircraftIDs[0]
		if strings.HasPrefix(id, "af-b-") {
			if order.Heading != "SE" && order.Heading != "E" {
				t.Fatalf("岸基只搜 SE、E，实际 %s", order.Heading)
			}
			headings["af-b"] = order.Heading
			continue
		}
		switch order.Heading {
		case "SE", "E", "NE", "SW":
		default:
			t.Fatalf("舰载搜索组方向应在权重表里，实际 %s", order.Heading)
		}
		headings["B-SF"] = order.Heading
	}
	for _, id := range []string{"B-SF-ship-0-dive-x0", "af-b-recon-x1", "af-b-recon-x2"} {
		if used[id] {
			t.Fatalf("%s 不该被这次侦察占用", id)
		}
	}
	// 同一天重复规划：方向不变。
	repeat := map[string]string{}
	for _, order := range reconOrders(strategy.planRecon(snapshot, memory, map[string]bool{})) {
		if strings.HasPrefix(order.AircraftIDs[0], "af-b-") {
			repeat["af-b"] = order.Heading
		} else {
			repeat["B-SF"] = order.Heading
		}
	}
	if repeat["B-SF"] != headings["B-SF"] || repeat["af-b"] != headings["af-b"] {
		t.Fatalf("同一天方向应不变：%v vs %v", repeat, headings)
	}
	if memory.SymmetricRecon["B-SF"].Day != 3 || memory.SymmetricRecon["af-b"].Heading != headings["af-b"] {
		t.Fatalf("当天的搜索计划应记进记忆：%+v", memory.SymmetricRecon)
	}
}

func TestSymmetricReconGroundFliesFromTheFirstTurn(t *testing.T) {
	// 对称海域 00:00 开局、每回合 20 分钟：第 1 回合是夜里，岸基水侦立刻开组上天，不等 04:00；舰载水侦等作业窗口。
	for profile, front := range map[string][]string{"symmetric_japan": {"SE", "E"}, "symmetric_us": {"NW", "W"}} {
		strategy, snapshot := symmetricReconSnapshot(t, profile, 2, 2, 3)
		memory := symmetricJapanMemory()
		snapshot.Clock.Day, snapshot.Clock.Time, snapshot.Clock.ServiceOpen, snapshot.Clock.Night = 1, "00:00", false, true
		snapshot.Turn = 1
		orders := reconOrders(strategy.planRecon(snapshot, memory, map[string]bool{}))
		if len(orders) != 1 || strings.HasPrefix(orders[0].AircraftIDs[0], "-ship-") {
			t.Fatalf("%s：开局第一回合只有岸基水侦上天，实际 %+v", profile, orders)
		}
		order := orders[0]
		if order.TaskID != "" || order.SectorWidth != 120 || len(order.AircraftIDs) != 1 {
			t.Fatalf("%s：开局的新组应先放一架、120 度扇面、不带 TaskID，实际 %+v", profile, order)
		}
		if order.Heading != front[0] && order.Heading != front[1] {
			t.Fatalf("%s：岸基只搜 %v，实际 %s", profile, front, order.Heading)
		}
		if plan := memory.SymmetricRecon[snapshot.GroundAircraft[0].CarrierID]; plan.Day != 1 {
			t.Fatalf("%s：开局应记下第 1 天的搜索计划，实际 %+v", profile, plan)
		}
	}
}

func TestSymmetricReconRefillsTodaysGroupEveryThreeTurns(t *testing.T) {
	strategy, snapshot := symmetricReconSnapshot(t, "symmetric_japan", 10, 2, 0)
	memory := symmetricJapanMemory()
	snapshot.Turn = 100
	first := reconOrders(strategy.planRecon(snapshot, memory, map[string]bool{}))
	if len(first) != 1 {
		t.Fatalf("B-SF 应开一个组，实际 %+v", first)
	}
	heading := first[0].Heading
	// 组已经在快照里：第一架挂在 task-1 上，其余水侦还在机库。
	leader := snapshot.Aviation.Carriers[0].Aircraft[0]
	leader.TaskID, leader.TaskKind, leader.Status = "task-1", "recon", "recon"
	snapshot.Aviation.Carriers[0].Aircraft[0] = leader
	task := game.AirTask{ID: "task-1", Kind: "recon", FleetID: "B-SF", Heading: heading, Aircraft: []game.AirUnit{leader}}
	snapshot.Aviation.Tasks = []game.AirTask{task}

	snapshot.Turn = 102
	if orders := reconOrders(strategy.planRecon(snapshot, memory, map[string]bool{})); len(orders) != 0 {
		t.Fatalf("隔两回合不该补，实际 %+v", orders)
	}
	snapshot.Turn = 103
	orders := reconOrders(strategy.planRecon(snapshot, memory, map[string]bool{}))
	if len(orders) != 1 || orders[0].TaskID != "task-1" || len(orders[0].AircraftIDs) != 4 {
		t.Fatalf("隔三回合应往同一个组补 4 架（20 架水侦 ÷ 6 向上取整），实际 %+v", orders)
	}
	// 组站满上限就不再补。
	task.Aircraft = make([]game.AirUnit, 0, symmetricReconGroupCap)
	for n := 0; n < symmetricReconGroupCap; n++ {
		member := leader
		member.ID = fmt.Sprintf("member-%d", n)
		task.Aircraft = append(task.Aircraft, member)
	}
	snapshot.Aviation.Tasks = []game.AirTask{task}
	snapshot.Turn = 106
	if orders := reconOrders(strategy.planRecon(snapshot, memory, map[string]bool{})); len(orders) != 0 {
		t.Fatalf("组里站满 %d 架后不该再补，实际 %+v", symmetricReconGroupCap, orders)
	}
	// 组还是昨天的方向：不补，也不新开，等它自己结束。
	snapshot.Clock.Day = 4
	snapshot.Clock.Time = "04:00"
	snapshot.Turn = 172
	if orders := reconOrders(strategy.planRecon(snapshot, memory, map[string]bool{})); len(orders) != 0 {
		t.Fatalf("昨天方向的组还在时不该往里补、也不该另开，实际 %+v", orders)
	}
	// 昨天的组结束了：今天抽的方向才用上。
	snapshot.Aviation.Tasks = nil
	orders = reconOrders(strategy.planRecon(snapshot, memory, map[string]bool{}))
	if len(orders) != 1 || orders[0].TaskID != "" || orders[0].SectorWidth != 120 {
		t.Fatalf("昨天的组结束后应按今天的方向开新组，实际 %+v", orders)
	}
}

func TestSymmetricReconNightHoldsShipSeaplanesButGroundFlies(t *testing.T) {
	strategy, snapshot := symmetricReconSnapshot(t, "symmetric_japan", 2, 2, 3)
	snapshot.Clock.ServiceOpen = false
	snapshot.Clock.Time = "21:00"
	memory := symmetricJapanMemory()
	orders := reconOrders(strategy.planRecon(snapshot, memory, map[string]bool{}))
	if len(orders) != 1 || !strings.HasPrefix(orders[0].AircraftIDs[0], "af-b-") {
		t.Fatalf("夜里只有岸基水侦照飞，实际 %+v", orders)
	}
}

func TestSymmetricReconWaitsWhenGroupLeaderLeftTheFleet(t *testing.T) {
	strategy, snapshot := symmetricReconSnapshot(t, "symmetric_japan", 2, 1, 0)
	memory := symmetricJapanMemory()
	snapshot.Turn = 100
	first := reconOrders(strategy.planRecon(snapshot, memory, map[string]bool{}))
	leader := snapshot.Aviation.Carriers[0].Aircraft[0]
	leader.TaskID, leader.TaskKind, leader.Status = "task-1", "recon", "recon"
	snapshot.Aviation.Tasks = []game.AirTask{{ID: "task-1", Kind: "recon", FleetID: "B-SF", Heading: first[0].Heading, Aircraft: []game.AirUnit{leader}}}
	// 组里第一架的母舰被拆进了撤退队：引擎按它校验“同一舰队”，再往组里加会被拒。
	snapshot.Fleets = append(snapshot.Fleets, game.FleetGroup{ID: "B-SF-ship-0", FleetID: "B-retreat", Faction: "B", Coord: "2020", Members: []game.Unit{snapshot.Fleets[0].Members[0]}})
	snapshot.Fleets[0].Members = snapshot.Fleets[0].Members[1:]
	snapshot.Turn = 103
	// 拆出去的那艘舰带着组里的飞机自成一个来源，不该再给它开新组；剩下那艘的水侦等着。
	for _, order := range reconOrders(strategy.planRecon(snapshot, memory, map[string]bool{})) {
		if order.TaskID == "task-1" {
			t.Fatalf("组里第一架的母舰已不在本队，不该再往里加：%+v", order)
		}
	}
}

func TestSymmetricReconHeadingsFollowWeights(t *testing.T) {
	strategy := symmetricJapanStrategy(t)
	count := map[string]int{}
	const days = 1100
	for day := 1; day <= days; day++ {
		count[symmetricReconHeading(day, "B-SF", strategy.symmetricReconWeights(false))]++
	}
	if len(count) != 4 {
		t.Fatalf("舰载搜索组只应有四个方向，实际 %v", count)
	}
	// 权重 50 / 50 / 10 / 10 合计 120：SE、E 各占 41.7%，NE、SW 各占 8.3%。1100 天的 3σ 约为 4.5 和 2.7 个百分点。
	share := func(heading string) float64 { return float64(count[heading]) / days }
	for _, heading := range []string{"SE", "E"} {
		if share(heading) < 0.37 || share(heading) > 0.47 {
			t.Fatalf("%s 应约占 41.7%%（50/120），实际 %.1f%%", heading, share(heading)*100)
		}
	}
	for _, heading := range []string{"NE", "SW"} {
		if share(heading) < 0.055 || share(heading) > 0.11 {
			t.Fatalf("%s 应约占 8.3%%（10/120），实际 %.1f%%", heading, share(heading)*100)
		}
	}
	ground := map[string]int{}
	for day := 1; day <= days; day++ {
		ground[symmetricReconHeading(day, "af-b", strategy.symmetricReconWeights(true))]++
	}
	if len(ground) != 2 || ground["SE"] < days*0.45 || ground["E"] < days*0.45 {
		t.Fatalf("岸基搜索只应搜 SE、E 且各约一半，实际 %v", ground)
	}
	us := symmetricUSStrategy(t)
	usCount := map[string]int{}
	for day := 1; day <= days; day++ {
		usCount[symmetricReconHeading(day, "A-BB1", us.symmetricReconWeights(false))]++
	}
	if len(usCount) != 4 || usCount["SE"] != 0 || usCount["E"] != 0 ||
		usCount["NW"] < days*0.37 || usCount["NW"] > days*0.47 || usCount["W"] < days*0.37 || usCount["W"] > days*0.47 {
		t.Fatalf("美军应镜像为 NW、W 为主（各约 41.7%%），实际 %v", usCount)
	}
}

func TestSymmetricReconGroupsAreNotAutoCycled(t *testing.T) {
	strategy, snapshot := symmetricReconSnapshot(t, "symmetric_japan", 2, 2, 0)
	member := snapshot.Aviation.Carriers[0].Aircraft[0]
	member.TaskID, member.TaskKind, member.Status = "task-1", "recon", "recon"
	snapshot.Aviation.Tasks = []game.AirTask{{ID: "task-1", Kind: "recon", FleetID: "B-SF", Aircraft: []game.AirUnit{member}}}
	for _, order := range strategy.planExistingCycles(snapshot) {
		for _, id := range order.AircraftIDs {
			if id == member.ID {
				t.Fatalf("对称海域的搜索组靠每天重新组织来轮换，不该自动循环：%+v", order)
			}
		}
	}
	// CAP 照常循环。
	fighter := game.AirUnit{AircraftState: game.AircraftState{ID: "cap-1", Faction: "B", Kind: "fighter", TaskKind: "cap"}}
	snapshot.Aviation.Tasks = append(snapshot.Aviation.Tasks, game.AirTask{ID: "task-2", Kind: "cap", FleetID: "B-SF", Aircraft: []game.AirUnit{fighter}})
	cycled := false
	for _, order := range strategy.planExistingCycles(snapshot) {
		for _, id := range order.AircraftIDs {
			if id == fighter.ID && order.Cycle {
				cycled = true
			}
		}
	}
	if !cycled {
		t.Fatal("对称海域的 CAP 仍应自动循环")
	}
	// 其他剧本的搜索组照旧自动循环。
	other, err := NewStrategy("marianas_japan")
	if err != nil {
		t.Fatal(err)
	}
	snapshot.Aviation.Tasks = snapshot.Aviation.Tasks[:1]
	cycled = false
	for _, order := range other.planExistingCycles(snapshot) {
		for _, id := range order.AircraftIDs {
			if id == member.ID && order.Cycle {
				cycled = true
			}
		}
	}
	if !cycled {
		t.Fatal("其他剧本的搜索组仍应自动循环")
	}
}
