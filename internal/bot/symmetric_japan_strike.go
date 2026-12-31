package bot

import (
	"sort"

	"generalquarters/internal/game"
)

const (
	// symmetricJapanCAPFighter 是留给舰队上空 CAP 的机型（零战 52）：空战强、航程短，不参加打击集结。
	symmetricJapanCAPFighter = "a6m5"
	// symmetricJapanSaturationPatience 是一支航母队集结完毕后等另一支航母队的回合数上限。
	// 另一队的上一波还在返航、或者整备一直不齐时，等过这么多回合就单独出击，不陪它干等。
	symmetricJapanSaturationPatience = 12
)

// 对称海域日军航母队的打击：整队集结完毕后一轮放出，两支航母队同一轮出发。
//
// 引擎的攻击编队本来就是集中出击——全员整备完毕才一起提升、全员升空才离场，先升空的在舰队上空等。
// 以前每回合只把“先整备好的那一组”编进任务并立刻带着目标放飞，第一架一升空任务就关了，
// 后面整备好的只能另开一波：一支舰队的飞机被切成两三个小波，分别撞进美军的 CAP。
// 现在能出击的飞机（零战 52 留给 CAP）全部攒进同一个“准备打击”任务（没选目标，不放飞、不烧油），
// 舰上一架不剩、没有飞机在着舰或在外面、任务全员整备完毕，才算集结完毕；
// 两支航母队都集结完毕后同一轮选目标放飞，每队一波、两队同时压过去。

// symmetricJapanAssembly 是一支日军航母队这一回合的集结状态。
type symmetricJapanAssembly struct {
	fleet    game.FleetGroup
	task     *game.AirTask  // 准备打击任务（整备完待命、还没选目标）；nil 表示还没有
	members  []game.AirUnit // 任务里的算子
	incoming []game.AirUnit // 能出击、还没进任务的算子
	settling int            // 正在着舰的算子：下一回合才回到机库
	outside  int            // 上一波还在外面的算子
}

// assembled：舰上能出击的都在任务里、没有算子在着舰或在外面、任务全员整备完毕。
func (a *symmetricJapanAssembly) assembled() bool {
	return a.task != nil && len(a.incoming) == 0 && a.settling == 0 && a.outside == 0 && symmetricJapanServiced(a.members)
}

// busy：这支航母队还有打击机在整备、着舰或在外面，这一轮还没集结完。
func (a *symmetricJapanAssembly) busy() bool {
	return a.task != nil || len(a.incoming) > 0 || a.settling > 0 || a.outside > 0
}

// symmetricJapanServiced 判断编队算子是不是全部整备完毕（引擎的提升条件：整备完、无损伤、无检修，带着油弹）。
func symmetricJapanServiced(aircraft []game.AirUnit) bool {
	if len(aircraft) == 0 {
		return false
	}
	for _, item := range aircraft {
		if item.ServiceTurns < 1 || item.Damaged || item.Maintenance > 0 || item.Loadout == game.LoadoutNone {
			return false
		}
	}
	return true
}

// symmetricJapanStagedTask 找这支舰队的准备打击任务：一架都没升空、也还没选目标的攻击编队。
// 不用 unlaunchedStrikeTask：它只认“一架都没升空”，刚选了目标、正在提升的编队也会被它当成同一个。
func symmetricJapanStagedTask(tasks []game.AirTask, fleetID string) *game.AirTask {
	var best *game.AirTask
	for index := range tasks {
		task := &tasks[index]
		if task.Kind != "attack" || task.Retired || task.AirborneCount > 0 || airTaskHasTarget(task) || (task.FleetID != fleetID && task.CarrierID != fleetID) {
			continue
		}
		if best == nil || task.ID < best.ID {
			best = task
		}
	}
	return best
}

// symmetricJapanAssemble 清点一支航母队的打击机各在哪里。
func (s *HeuristicStrategy) symmetricJapanAssemble(snapshot *Snapshot, used map[string]bool, fleet game.FleetGroup) *symmetricJapanAssembly {
	assembly := &symmetricJapanAssembly{fleet: fleet, task: symmetricJapanStagedTask(snapshot.Aviation.Tasks, fleet.FleetID)}
	byCarrier := carrierFleets(snapshot)
	for _, carrier := range snapshot.Aviation.Carriers {
		if byCarrier[carrier.UnitID] != fleet.FleetID {
			continue
		}
		for _, aircraft := range carrier.Aircraft {
			if aircraft.Seaplane || !carrierStrikeAircraft(aircraft.Kind) || aircraft.DefinitionID == symmetricJapanCAPFighter {
				continue
			}
			if assembly.task != nil && aircraft.TaskID == assembly.task.ID {
				assembly.members = append(assembly.members, aircraft)
				continue
			}
			if aircraft.TaskID != "" || aircraft.Returning {
				assembly.outside++
				continue
			}
			// 在修、弹药打空还没整备的算子不参与，也不挡着集结：它们好了自然会进任务。
			if aircraft.Damaged || aircraft.Maintenance > 0 || aircraft.AmmoOut || used[aircraft.ID] {
				continue
			}
			if aircraft.Status == "recovery" {
				assembly.settling++
				continue
			}
			// 母舰做不了航空作业（起火、甲板被打坏）的算子这一轮出不去，不能让一艘船卡住整队。
			if !carrierAvailable(carrier) || !assignableStatus(aircraft.Status) {
				continue
			}
			assembly.incoming = append(assembly.incoming, aircraft)
		}
	}
	return assembly
}

// symmetricJapanEnqueue 把能出击的算子编进准备打击任务。引擎要求同一条命令里的算子处于同一作业阶段，
// 所以按状态分组；不带任务 ID 的命令会新建一个编队，所以第一回合只用最大的一组建任务，其余下一回合再加。
func (s *HeuristicStrategy) symmetricJapanEnqueue(snapshot *Snapshot, used map[string]bool, assembly *symmetricJapanAssembly, target strikeTarget) []game.Order {
	if len(assembly.incoming) == 0 {
		return nil
	}
	groups := map[string][]game.AirUnit{}
	keys := []string{}
	for _, aircraft := range assembly.incoming {
		key := aircraft.Status
		if aircraft.DeckService {
			key += "-deck"
		}
		if _, exists := groups[key]; !exists {
			keys = append(keys, key)
		}
		groups[key] = append(groups[key], aircraft)
	}
	sort.Strings(keys)
	if assembly.task == nil {
		largest := keys[0]
		for _, key := range keys {
			if len(groups[key]) > len(groups[largest]) {
				largest = key
			}
		}
		keys = []string{largest}
	}
	orders := []game.Order{}
	for _, key := range keys {
		ids := carrierIDs(groups[key])
		launch := game.Order{Type: "LAUNCH_STRIKE", AircraftIDs: ids}
		if assembly.task != nil {
			launch.TaskID = assembly.task.ID
		}
		orders = append(orders, launch)
		orders = append(orders, s.strikeLoadoutOrders(snapshot, ids, target)...)
		for _, id := range ids {
			used[id] = true
		}
	}
	return orders
}

// symmetricJapanLaunchable 判断集结完毕的编队这一轮能不能对目标出击：有足够多的攻击机航程够
// （先升空的要留在舰队上空等后面的，留出集结那几回合的航程），而且天黑前回得来。
func (s *HeuristicStrategy) symmetricJapanLaunchable(snapshot *Snapshot, assembly *symmetricJapanAssembly, target strikeTarget) bool {
	if target.coord() == "" {
		return false
	}
	distance := game.Distance(assembly.fleet.Coord, target.coord())
	// 整备完的算子还要提升一轮才上甲板，升降机和起飞容量不够的再顺延；先升空的要留在舰队上空
	// 等后面的，每回合烧 1 点航程。carrierWaveExtraTurns 把每一轮提升、放飞简单相加（一支舰队
	// 65 架给 6 回合），实测先升空的只等了 3 回合——各轮之间是流水线。等待发生在出发前、只烧一次，
	// 所以单程余量取它的四分之一（向上取整）。
	delay := (carrierWaveExtraTurns(snapshot, assembly.task, nil) + 3) / 4
	minimum := s.profile.MinimumStrike
	if symmetricJapanConfirmedCarrier(target) {
		minimum = symmetricJapanConfirmedCarrierMinimum
	}
	inRange := 0
	for _, aircraft := range assembly.members {
		if aircraft.Kind != "fighter" && s.strikeRangeAllows(aircraft, distance+delay, target.kind()) {
			inRange++
		}
	}
	if inRange < minimum {
		return false
	}
	return s.waveNightSafeAfter(snapshot, distance, assembly.task, nil, 1)
}

// planSymmetricJapanSaturation 处理对称海域日军航母队这一回合的打击集结。
func (s *HeuristicStrategy) planSymmetricJapanSaturation(snapshot *Snapshot, used map[string]bool, memory *Memory, fleets []game.FleetGroup) []game.Order {
	if memory != nil && memory.SymmetricJapanSaturationWait == nil {
		memory.SymmetricJapanSaturationWait = map[string]int{}
	}
	waits := map[string]int{}
	if memory != nil {
		for fleetID, turns := range memory.SymmetricJapanSaturationWait {
			waits[fleetID] = turns
		}
	}
	orders := []game.Order{}
	assemblies := []*symmetricJapanAssembly{}
	targets := []strikeTarget{}
	launchable := []bool{}
	for _, fleet := range fleets {
		assembly := s.symmetricJapanAssemble(snapshot, used, fleet)
		assemblies = append(assemblies, assembly)
		// 目标定了挂载才定得下来（天山打舰挂鱼雷、打机场挂炸弹）；还没目标就先按打舰准备。
		target, ok := s.selectStrikeTargetFiltered(snapshot, fleet.Coord, assembly.members, "main", false)
		if !ok {
			target = strikeTarget{}
		}
		targets = append(targets, target)
		orders = append(orders, s.symmetricJapanEnqueue(snapshot, used, assembly, target)...)
		// 待命期间受损、进了检修的成员永远凑不齐“全员整备完毕”，先撤出编队，别让整队卡在它身上。
		for _, aircraft := range assembly.members {
			if aircraft.Damaged || aircraft.Maintenance > 0 {
				orders = append(orders, game.Order{Type: "RETURN_TO_HANGAR", AircraftIDs: []string{aircraft.ID}})
			}
		}
		launchable = append(launchable, assembly.assembled() && ok && s.symmetricJapanLaunchable(snapshot, assembly, target))
	}
	// 两支都集结完毕：打同一个目标，饱和攻击才有意义。另一队够不着就各打各的。
	if len(assemblies) == 2 && launchable[0] && launchable[1] {
		first, second := targets[0], targets[1]
		if first.fleetID() != second.fleetID() || first.coord() != second.coord() {
			switch {
			case s.symmetricJapanLaunchable(snapshot, assemblies[1], first):
				targets[1] = first
			case s.symmetricJapanLaunchable(snapshot, assemblies[0], second):
				targets[0] = second
			}
		}
	}
	// 一支集结完毕、另一支还在整备或等上一波回来：等它，凑成同一轮。
	// 这一轮自己打不了的（目标过时、航程不够、天黑）不计数也不清零——已经等了多久接着算，
	// 不然目标距离在门槛附近来回跳时计数反复归零，永远等不到单独出击的那一天。
	for index, assembly := range assemblies {
		if !launchable[index] {
			continue
		}
		waiting := false
		for other, mate := range assemblies {
			if other == index || mate.assembled() || !mate.busy() {
				continue
			}
			waiting = true
		}
		if waiting && waits[assembly.fleet.FleetID] < symmetricJapanSaturationPatience {
			waits[assembly.fleet.FleetID]++
			continue
		}
		delete(waits, assembly.fleet.FleetID)
		ids := make([]string, 0, len(assembly.members))
		for _, aircraft := range assembly.members {
			ids = append(ids, aircraft.ID)
		}
		orders = append(orders, s.strikeLoadoutOrders(snapshot, ids, targets[index])...)
		orders = append(orders, setStrikeTargetOrder(assembly.task.ID, targets[index]))
	}
	if memory != nil {
		memory.SymmetricJapanSaturationWait = waits
	}
	return orders
}
