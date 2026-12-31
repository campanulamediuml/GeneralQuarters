package bot

import (
	"fmt"
	"strings"
	"testing"

	"generalquarters/internal/game"
)

// symmetricJapanStrikeAircraft 造一架日军舰载打击机：默认在机库里，整备进度由 serviced 决定。
func symmetricJapanStrikeAircraft(id, definition, kind string, loadout game.Loadout, serviced bool) game.AirUnit {
	turns := 0
	if serviced {
		turns = 1
	}
	return game.AirUnit{
		AircraftState:  game.AircraftState{ID: id, DefinitionID: definition, Faction: "B", Kind: kind, Status: "hangar", BaseRange: 23, Loadout: loadout, BombCapable: kind == "fighter", TorpedoCapable: kind == "torpedo_bomber"},
		CarrierID:      "cv",
		ServiceTurns:   turns,
		LoadoutOptions: []game.LoadoutOption{{ID: loadout}},
	}
}

// symmetricJapanBombers 造 n 架天山（挂鱼雷和副油箱）。
func symmetricJapanBombers(prefix string, n int, serviced bool) []game.AirUnit {
	aircraft := make([]game.AirUnit, 0, n)
	for index := 0; index < n; index++ {
		aircraft = append(aircraft, symmetricJapanStrikeAircraft(fmt.Sprintf("%s-b6n-%d", prefix, index), "b6n", "torpedo_bomber", game.LoadoutTorpedoTank, serviced))
	}
	return aircraft
}

// symmetricJapanStagedSnapshot 造一支日军航母队，机库里放着 aircraft，敌航母确认在 4 格外。
func symmetricJapanStagedSnapshot(t *testing.T, aircraft []game.AirUnit) (*HeuristicStrategy, *Snapshot, *Memory) {
	t.Helper()
	strategy := symmetricJapanStrategy(t)
	snapshot := symmetricJapanSnapshot("B")
	snapshot.Fleets = []game.FleetGroup{
		{ID: "cv", FleetID: "B-CV1", Faction: "B", Coord: "2020", Members: []game.Unit{{ID: "cv", Type: "CV", FleetID: "B-CV1", Faction: "B", Coord: "2020"}}},
		{FleetID: "A-CV", Faction: "A", Coord: "2422", ContactLevel: 3, ContactCapitals: []string{"carrier"}},
	}
	snapshot.Aviation.Carriers = []game.CarrierAirStatus{{UnitID: "cv", Faction: "B", DeckLength: 10, Aircraft: aircraft}}
	return strategy, snapshot, symmetricJapanMemory()
}

// symmetricJapanStageTask 把 aircraft 都登记成这支舰队的准备打击任务成员（整备完、没选目标）；
// 同 ID 的任务已存在就并进去。
func symmetricJapanStageTask(snapshot *Snapshot, taskID, fleetID string, aircraft []game.AirUnit) {
	var task *game.AirTask
	for index := range snapshot.Aviation.Tasks {
		if snapshot.Aviation.Tasks[index].ID == taskID {
			task = &snapshot.Aviation.Tasks[index]
			break
		}
	}
	if task == nil {
		snapshot.Aviation.Tasks = append(snapshot.Aviation.Tasks, game.AirTask{ID: taskID, Kind: "attack", FleetID: fleetID, Staged: true})
		task = &snapshot.Aviation.Tasks[len(snapshot.Aviation.Tasks)-1]
	}
	for index := range aircraft {
		aircraft[index].TaskID = taskID
		aircraft[index].TaskKind = "attack"
		aircraft[index].Status = "service"
		aircraft[index].ServiceTurns = 1
		task.Aircraft = append(task.Aircraft, aircraft[index])
	}
}

// 整队的打击机都进同一个准备打击任务：零战 52 留给 CAP 不参加；同一条命令只放同一作业阶段的算子；
// 没带任务 ID 的命令会新建编队，所以第一回合只建一个组，其余的下一回合再加进来。
func TestSymmetricJapanSaturationEnqueuesWholeFleetExceptZero52(t *testing.T) {
	strategy, snapshot, memory := symmetricJapanStagedSnapshot(t, nil)
	bombers := symmetricJapanBombers("cv", 6, false)
	zeros := make([]game.AirUnit, 0, 3)
	for index := 0; index < 3; index++ {
		zeros = append(zeros, symmetricJapanStrikeAircraft(fmt.Sprintf("cv-a6m2-%d", index), "a6m2", "fighter", game.LoadoutBombTank, false))
	}
	// 两架彗星已经在甲板上待命。
	dive := []game.AirUnit{symmetricJapanStrikeAircraft("cv-d4y-0", "d4y", "dive_bomber", game.LoadoutBombTank, true), symmetricJapanStrikeAircraft("cv-d4y-1", "d4y", "dive_bomber", game.LoadoutBombTank, true)}
	dive[0].Status, dive[1].Status = "ready", "ready"
	// 两架零战 52 也在机库里。
	capFighters := []game.AirUnit{symmetricJapanStrikeAircraft("cv-a6m5-0", "a6m5", "fighter", game.LoadoutAir, false), symmetricJapanStrikeAircraft("cv-a6m5-1", "a6m5", "fighter", game.LoadoutAir, false)}
	aircraft := append(append(append(append([]game.AirUnit{}, bombers...), zeros...), dive...), capFighters...)
	snapshot.Aviation.Carriers[0].Aircraft = aircraft
	hangar, dive := aircraft[:9], aircraft[9:11]

	orders := strategy.planStrikesWithMemory(snapshot, map[string]bool{}, memory)
	launched := ordersOfType(orders, "LAUNCH_STRIKE")
	if len(launched) != 1 || launched[0].TaskID != "" || launched[0].Coord != "" || launched[0].TargetFleetID != "" {
		t.Fatalf("第一回合应只建一个准备打击任务（不带目标，不放飞），实际 %+v", launched)
	}
	ids := launched[0].AircraftIDs
	if len(ids) != 9 {
		t.Fatalf("机库里的 6 架天山 + 3 架零战 21 应一起编入（9 架），实际 %d：%v", len(ids), ids)
	}
	for _, id := range ids {
		if strings.Contains(id, "a6m5") || strings.Contains(id, "d4y") {
			t.Fatalf("零战 52 留给 CAP、甲板上那组下一回合才加，不该在这条命令里：%v", ids)
		}
	}
	if len(ordersOfType(orders, "SET_STRIKE_TARGET")) != 0 {
		t.Fatalf("还有算子没进任务，不该选目标放飞：%+v", orders)
	}

	// 第二回合：机库那组已经在任务里整备完，甲板上的两架彗星追加进同一个任务；还是不放飞。
	symmetricJapanStageTask(snapshot, "strike-1", "B-CV1", hangar)
	symmetricJapanStageTask(snapshot, "strike-1", "B-CV1", zeros)
	orders = strategy.planStrikesWithMemory(snapshot, map[string]bool{}, memory)
	launched = ordersOfType(orders, "LAUNCH_STRIKE")
	if len(launched) != 1 || launched[0].TaskID != "strike-1" || len(launched[0].AircraftIDs) != 2 {
		t.Fatalf("甲板上待命的两架彗星应追加进准备打击任务，实际 %+v", launched)
	}
	if len(ordersOfType(orders, "SET_STRIKE_TARGET")) != 0 {
		t.Fatalf("刚追加的算子还没算进任务，这一回合不该放飞：%+v", orders)
	}

	// 第三回合：全队 11 架都在任务里、整备完毕，舰上一架不剩——选目标放飞，不再新建任务。
	symmetricJapanStageTask(snapshot, "strike-1", "B-CV1", dive)
	orders = strategy.planStrikesWithMemory(snapshot, map[string]bool{}, memory)
	targets := ordersOfType(orders, "SET_STRIKE_TARGET")
	if len(targets) != 1 || targets[0].TaskID != "strike-1" || targets[0].TargetFleetID != "A-CV" {
		t.Fatalf("集结完毕应对确认的美军航母选目标放飞，实际 %+v", targets)
	}
	if launched := ordersOfType(orders, "LAUNCH_STRIKE"); len(launched) != 0 {
		t.Fatalf("整队都在任务里了，不该再新建任务：%+v", launched)
	}
}

// 上一波还有飞机在外面时不算集结完毕；零战 52 在天上站 CAP 不算。
func TestSymmetricJapanSaturationWaitsForPreviousWave(t *testing.T) {
	aircraft := symmetricJapanBombers("cv", 8, true)
	strategy, snapshot, memory := symmetricJapanStagedSnapshot(t, aircraft)
	symmetricJapanStageTask(snapshot, "strike-1", "B-CV1", aircraft)
	cap := symmetricJapanStrikeAircraft("cv-a6m5-0", "a6m5", "fighter", game.LoadoutAir, true)
	cap.TaskID, cap.TaskKind, cap.Status = "cap-1", "cap", "cap"
	snapshot.Aviation.Carriers[0].Aircraft = append(snapshot.Aviation.Carriers[0].Aircraft, cap)
	orders := strategy.planStrikesWithMemory(snapshot, map[string]bool{}, memory)
	if len(ordersOfType(orders, "SET_STRIKE_TARGET")) != 1 {
		t.Fatalf("零战 52 在站 CAP 不影响集结，应照常放飞：%+v", orders)
	}
	// 一架上一波的天山还在外面：整队不算到齐，不放飞。
	old := symmetricJapanStrikeAircraft("cv-b6n-old", "b6n", "torpedo_bomber", game.LoadoutTorpedoTank, true)
	old.TaskID, old.TaskKind, old.Status = "wave-9", "attack", "attack"
	snapshot.Aviation.Carriers[0].Aircraft = append(snapshot.Aviation.Carriers[0].Aircraft, old)
	orders = strategy.planStrikesWithMemory(snapshot, map[string]bool{}, memory)
	if len(orders) != 0 {
		t.Fatalf("上一波还没回来，应等它而不出任何命令，实际 %+v", orders)
	}
}

// 两支航母队都集结完毕才同一轮放飞、打同一个目标；另一队没到齐时等它，等过上限就单独出击。
func TestSymmetricJapanSaturationTwoFleetsLaunchTogether(t *testing.T) {
	first := symmetricJapanBombers("cv1", 8, true)
	strategy, snapshot, memory := symmetricJapanStagedSnapshot(t, first)
	symmetricJapanStageTask(snapshot, "strike-1", "B-CV1", first)
	snapshot.Fleets = append(snapshot.Fleets, game.FleetGroup{ID: "cv2", FleetID: "B-CV2", Faction: "B", Coord: "2020", Members: []game.Unit{{ID: "cv2", Type: "CV", FleetID: "B-CV2", Faction: "B", Coord: "2020"}}})
	second := symmetricJapanBombers("cv2", 8, false)
	for index := range second {
		second[index].CarrierID = "cv2"
	}
	symmetricJapanStageTask(snapshot, "strike-2", "B-CV2", second)
	snapshot.Aviation.Carriers = append(snapshot.Aviation.Carriers, game.CarrierAirStatus{UnitID: "cv2", Faction: "B", DeckLength: 10, Aircraft: second})

	// 第二队有一架还没整备完：第一队等它，谁都不放。
	snapshot.Aviation.Tasks[1].Aircraft[0].ServiceTurns = 0
	snapshot.Aviation.Carriers[1].Aircraft[0].ServiceTurns = 0
	orders := strategy.planStrikesWithMemory(snapshot, map[string]bool{}, memory)
	if len(ordersOfType(orders, "SET_STRIKE_TARGET")) != 0 || memory.SymmetricJapanSaturationWait["B-CV1"] != 1 {
		t.Fatalf("另一队没集结完毕，第一队应等它（计 1 回合），实际命令 %+v、等待 %+v", orders, memory.SymmetricJapanSaturationWait)
	}
	// 等过上限：第一队单独出击，计数清掉。
	memory.SymmetricJapanSaturationWait["B-CV1"] = symmetricJapanSaturationPatience
	orders = strategy.planStrikesWithMemory(snapshot, map[string]bool{}, memory)
	targets := ordersOfType(orders, "SET_STRIKE_TARGET")
	if len(targets) != 1 || targets[0].TaskID != "strike-1" {
		t.Fatalf("等过上限后第一队应单独放飞，实际 %+v", targets)
	}
	if _, waiting := memory.SymmetricJapanSaturationWait["B-CV1"]; waiting {
		t.Fatalf("出击后等待计数应清掉：%+v", memory.SymmetricJapanSaturationWait)
	}
	// 第二队也整备完了：两队同一轮放、打同一个目标。
	snapshot.Aviation.Tasks[1].Aircraft[0].ServiceTurns = 1
	snapshot.Aviation.Carriers[1].Aircraft[0].ServiceTurns = 1
	orders = strategy.planStrikesWithMemory(snapshot, map[string]bool{}, memory)
	targets = ordersOfType(orders, "SET_STRIKE_TARGET")
	if len(targets) != 2 {
		t.Fatalf("两队都集结完毕应同一轮各放一波，实际 %+v", targets)
	}
	for _, order := range targets {
		if order.TargetFleetID != "A-CV" {
			t.Fatalf("两队应打同一个目标，实际 %+v", order)
		}
	}
}

// 集结完毕的编队也要够数才出：确认了航母 4 架攻击机就出，普通目标要凑够 8 架。
func TestSymmetricJapanSaturationMinimum(t *testing.T) {
	aircraft := symmetricJapanBombers("cv", 4, true)
	strategy, snapshot, memory := symmetricJapanStagedSnapshot(t, aircraft)
	symmetricJapanStageTask(snapshot, "strike-1", "B-CV1", aircraft)
	if orders := strategy.planStrikesWithMemory(snapshot, map[string]bool{}, memory); len(ordersOfType(orders, "SET_STRIKE_TARGET")) != 1 {
		t.Fatalf("确认了航母，4 架航程够的集结完毕就该出：%+v", orders)
	}
	// 只是看不出舰型的 2 级接触：4 架不够，攒到 8 架再出。
	snapshot.Fleets[1].ContactLevel, snapshot.Fleets[1].ContactCapitals = 2, nil
	if orders := strategy.planStrikesWithMemory(snapshot, map[string]bool{}, memory); len(ordersOfType(orders, "SET_STRIKE_TARGET")) != 0 {
		t.Fatalf("普通目标不足 8 架不该出：%+v", orders)
	}
	aircraft = symmetricJapanBombers("cv", 8, true)
	snapshot.Aviation.Carriers[0].Aircraft = aircraft
	snapshot.Aviation.Tasks = nil
	symmetricJapanStageTask(snapshot, "strike-1", "B-CV1", aircraft)
	if orders := strategy.planStrikesWithMemory(snapshot, map[string]bool{}, memory); len(ordersOfType(orders, "SET_STRIKE_TARGET")) != 1 {
		t.Fatalf("8 架集结完毕就该出：%+v", orders)
	}
}
