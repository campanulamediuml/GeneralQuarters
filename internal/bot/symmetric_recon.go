package bot

import (
	"fmt"
	"hash/fnv"
	"sort"

	"generalquarters/internal/game"
)

// 对称海域的侦察：每支带水侦的舰队每天清晨 04:00 用自己的水侦开一个搜索组，方向按权重抽；
// 之后每隔几回合往同一个组里再补一架，组里的飞机各自整备、各自起飞，形成梯次。
// 岸基水侦只搜正面方向。引擎规定加入搜索组必须同舰队、每舰队最多同时两个组，“每支舰队一个组”正好。
const (
	symmetricReconStart    = "04:00" // 当天开始组织搜索的钟点
	symmetricReconInterval = 3       // 往搜索组里补一架的间隔（回合）
	symmetricReconGroupCap = 16      // 一个搜索组里同时最多几架
	symmetricReconBatch    = 6       // 每次补的水侦数 = 该来源水侦总数 ÷ 这个数向上取整（大编队一次多补几架）
)

// SymmetricReconPlan 是一个来源（舰队或基地）当天的搜索计划。
type SymmetricReconPlan struct {
	Day         int    `json:"day"`
	Heading     string `json:"heading"`
	LastAddTurn int    `json:"last_add_turn"`
}

// symmetricReconWeights 是方向权重：舰队 SE、E 各 50，NE、SW 各 10；岸基只搜 SE、E。美军镜像。
func (s *HeuristicStrategy) symmetricReconWeights(ground bool) map[string]int {
	mainA, mainB := "NW", "W"
	if s.symmetricJapan() {
		mainA, mainB = "SE", "E"
	}
	if ground {
		return map[string]int{mainA: 50, mainB: 50}
	}
	return map[string]int{mainA: 50, mainB: 50, "NE": 10, "SW": 10}
}

// symmetricReconHeading 按（当天，来源）哈希抽一个方向：同一回合重复规划结果不变，每天换一次。
func symmetricReconHeading(day int, source string, weights map[string]int) string {
	keys := make([]string, 0, len(weights))
	for key := range weights {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	total := 0
	for _, key := range keys {
		total += weights[key]
	}
	hash := fnv.New32a()
	fmt.Fprintf(hash, "%d|%s", day, source)
	roll := int(hash.Sum32() % uint32(total))
	for _, key := range keys {
		if roll < weights[key] {
			return key
		}
		roll -= weights[key]
	}
	return keys[0]
}

func (s *HeuristicStrategy) planSymmetricRecon(snapshot *Snapshot, memory *Memory, used map[string]bool) []game.Order {
	if snapshot.Clock == nil || snapshot.Clock.Time < symmetricReconStart {
		return nil
	}
	if memory.SymmetricRecon == nil {
		memory.SymmetricRecon = map[string]SymmetricReconPlan{}
	}
	// 现有的搜索组按来源归档；同一来源有多个时取飞机最多的那个。
	groups := map[string]*game.AirTask{}
	keep := func(source string, task *game.AirTask) {
		if current := groups[source]; current == nil || len(task.Aircraft) > len(current.Aircraft) {
			groups[source] = task
		}
	}
	for index := range snapshot.Aviation.Tasks {
		task := &snapshot.Aviation.Tasks[index]
		if task.Kind == "recon" && !task.Retired && task.FleetID != "" && len(task.Aircraft) > 0 {
			keep(task.FleetID, task)
		}
	}
	for index := range snapshot.GroundTasks {
		task := &snapshot.GroundTasks[index]
		if task.Kind == "recon" && !task.Retired && task.CarrierID != "" && len(task.Aircraft) > 0 {
			keep(task.CarrierID, task)
		}
	}
	// 只用水侦：舰载攻击机留给打击编队。按来源（舰队 / 基地）分组，并数清每个来源一共有几架。
	seaplanes := map[string][]game.AirUnit{}
	seaplaneTotal := map[string]int{}
	ground := map[string]bool{}
	for _, group := range reconCandidates(snapshot, used) {
		var aircraft game.AirUnit
		source := group.fleetID
		if len(group.carrier) > 0 {
			aircraft = group.carrier[0]
		} else if len(group.ground) > 0 {
			aircraft = group.ground[0]
			source = group.airfieldID
			ground[source] = true
		} else {
			continue
		}
		if source == "" || !aircraft.Seaplane {
			continue
		}
		seaplanes[source] = append(seaplanes[source], aircraft)
	}
	fleetByCarrier := carrierFleets(snapshot)
	for _, carrier := range snapshot.Aviation.Carriers {
		for _, aircraft := range carrier.Aircraft {
			if aircraft.Seaplane && aircraft.Kind == "recon" {
				if fleetID := fleetByCarrier[carrier.UnitID]; fleetID != "" {
					seaplaneTotal[fleetID]++
				}
			}
		}
	}
	for _, aircraft := range snapshot.GroundAircraft {
		if aircraft.Seaplane && aircraft.Kind == "recon" {
			seaplaneTotal[aircraft.CarrierID]++
		}
	}
	sources := make([]string, 0, len(seaplanes))
	for source := range seaplanes {
		sources = append(sources, source)
	}
	sort.Strings(sources)
	orders := []game.Order{}
	night := !serviceOpen(snapshot)
	for _, source := range sources {
		// 舰载水侦夜里不弹射，等作业开放再组织当天的搜索；岸基水侦夜里照飞。
		if night && !ground[source] {
			continue
		}
		plan, planned := memory.SymmetricRecon[source]
		if !planned || plan.Day != snapshot.Clock.Day {
			plan = SymmetricReconPlan{Day: snapshot.Clock.Day, Heading: symmetricReconHeading(snapshot.Clock.Day, source, s.symmetricReconWeights(ground[source])), LastAddTurn: -symmetricReconInterval}
		}
		task := groups[source]
		// 没有搜索组就开一个（先放一架）；组还在、方向就是今天抽的，隔几回合往里补一批。
		fresh := task == nil
		join := !fresh && task.Heading == plan.Heading && len(task.Aircraft) < symmetricReconGroupCap &&
			snapshot.Turn-plan.LastAddTurn >= symmetricReconInterval && symmetricReconJoinable(snapshot, task, source, ground[source])
		if !fresh && !join {
			// 组还是昨天的方向，或者组里第一架的母舰已经不在本队（沉了、被拆去撤退）：不再往里补，等它自己结束再开今天的。
			memory.SymmetricRecon[source] = plan
			continue
		}
		// 每次补几架按来源的水侦总数分摊：战列舰队 20 架一次补 4 架、水雷战队 8 架补 2 架，小队一次 1 架，保证每架都轮得上。
		// 新开组时先只放一架。
		step := 1
		if !fresh {
			if total := seaplaneTotal[source]; total > symmetricReconBatch {
				step = (total + symmetricReconBatch - 1) / symmetricReconBatch
			}
		}
		batch := seaplanes[source]
		if len(batch) > step {
			batch = batch[:step]
		}
		ids := make([]string, 0, len(batch))
		for _, aircraft := range batch {
			ids = append(ids, aircraft.ID)
			used[aircraft.ID] = true
		}
		order := game.Order{Type: "LAUNCH_RECON", AircraftIDs: ids}
		if fresh {
			order.Heading, order.SectorWidth = plan.Heading, 120
		} else {
			order.TaskID = task.ID
		}
		orders = append(orders, order)
		reserveReadyLaunches(snapshot, ids)
		plan.LastAddTurn = snapshot.Turn
		memory.SymmetricRecon[source] = plan
	}
	return orders
}

// symmetricReconJoinable 判断这个搜索组现在能不能往里加飞机。引擎按组里第一架飞机的母舰校验“同一舰队”，
// 母舰沉了或者被拆进撤退队都会被拒；岸基组没有这个限制。
func symmetricReconJoinable(snapshot *Snapshot, task *game.AirTask, source string, ground bool) bool {
	if ground {
		return true
	}
	if len(task.Aircraft) == 0 {
		return false
	}
	leader := task.Aircraft[0].CarrierID
	for _, fleet := range snapshot.OwnFleets() {
		for index := range fleet.Members {
			if fleet.Members[index].ID == leader {
				return fleet.FleetID == source
			}
		}
	}
	return false
}
