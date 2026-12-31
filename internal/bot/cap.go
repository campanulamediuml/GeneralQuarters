package bot

import (
	"sort"
	"strings"

	"generalquarters/internal/game"
)

type capKey struct {
	owner, definition, status string
}

// capRelays 是每支舰队 CAP 的轮换批数：两批错开，一批落地整备时另一批仍在空中。
const capRelays = 2

// capReturnMargin 是 CAP 返航回母舰上空要留的航程，站班续航按扣掉它之后算。
const capReturnMargin = 2

// capWatch 是一支舰队当前的 CAP 值班情况。
type capWatch struct {
	onStation   int
	upSoon      int
	freshest    game.AirUnit
	hasFreshest bool
	// cycling 是降落中或已落地、自动循环仍开着的 CAP：落到机库就会自己再来一轮。
	cycling []game.AirUnit
	// held 是循环被 Bot 关掉、留在机库等放行的 CAP。
	held []game.AirUnit
}

// capAboutToFly 判断这架 CAP 是否已经在整备、提升或甲板上，很快就会升空。
// 升降机上的算子按油量区分：提升中的刚加满油，下降中的油已烧到返航线。
func capAboutToFly(aircraft game.AirUnit) bool {
	switch aircraft.Status {
	case "service", "deck", "ready":
		return true
	case "hangar":
		return aircraft.OnCycle
	case "recovery":
		// 美军甲板热加油：落在甲板上的循环 CAP 下一回合原地整备，当回合不放飞、再下一回合升空。
		return aircraft.DeckCycle
	case "elevator":
		return aircraft.AvailableRange() >= aircraft.MaxRange-capReturnMargin
	}
	return false
}

// relayDue 判断此刻该不该放下一批 CAP 升空：一支在岗、一支在升空途中都没有时立即放飞；
// 已有一批在升空途中时等着；否则等最新的一批飞掉一半站班续航再放，
// 这样两批的落地时间错开，不会出现整队同时返航、舰队上空一架战斗机都没有的空窗。
func (w *capWatch) relayDue() bool {
	if w.onStation+w.upSoon == 0 {
		return true
	}
	if w.upSoon > 0 || !w.hasFreshest {
		return false
	}
	left := w.freshest.AvailableRange() - capReturnMargin
	endurance := w.freshest.MaxRange - capReturnMargin
	if left < 0 {
		left = 0
	}
	if endurance <= 0 {
		return w.freshest.RemainingRange <= game.ReserveRange+8
	}
	return left*capRelays <= endurance
}

func (s *HeuristicStrategy) planCAP(snapshot *Snapshot, used map[string]bool) []game.Order {
	if !serviceOpen(snapshot) {
		return nil
	}
	fleetByCarrier := carrierFleets(snapshot)
	carrierCounts := map[string]int{}
	for _, fleet := range snapshot.OwnFleets() {
		for index := range fleet.Members {
			if game.IsCarrier(&fleet.Members[index]) {
				carrierCounts[fleet.FleetID]++
			}
		}
	}
	watches := map[string]*capWatch{}
	groups := map[capKey][]game.AirUnit{}
	// 甲板热加油的阵营：循环 CAP 落地两回合后自己再次升空，Bot 不攥着循环开关，只管首批错开。
	deckCycle := snapshot.Aviation.DeckCycle

	for _, carrier := range snapshot.Aviation.Carriers {
		if !carrierAvailable(carrier) {
			continue
		}
		fleetID := fleetByCarrier[carrier.UnitID]
		watch := watches[fleetID]
		if watch == nil {
			watch = &capWatch{}
			watches[fleetID] = watch
		}
		for _, aircraft := range carrier.Aircraft {
			switch {
			case aircraft.TaskKind != "cap" || aircraft.Damaged:
			case aircraft.Status == "cap" && !aircraft.Returning:
				watch.onStation++
				if !watch.hasFreshest || aircraft.AvailableRange() > watch.freshest.AvailableRange() {
					watch.freshest, watch.hasFreshest = aircraft, true
				}
			case capAboutToFly(aircraft):
				watch.upSoon++
			case deckCycle && aircraft.OnCycle:
				watch.upSoon++
			case aircraft.OnCycle:
				watch.cycling = append(watch.cycling, aircraft)
			default:
				watch.held = append(watch.held, aircraft)
			}
			if aircraft.Kind != "fighter" || used[aircraft.ID] || aircraft.TaskID != "" || aircraft.Damaged || aircraft.Maintenance > 0 || !assignableStatus(aircraft.Status) {
				continue
			}
			key := capKey{owner: fleetID, definition: aircraft.DefinitionID, status: aircraft.Status}
			groups[key] = append(groups[key], aircraft)
		}
	}
	orders := []game.Order{}
	fleetIDs := make([]string, 0, len(watches))
	for fleetID := range watches {
		fleetIDs = append(fleetIDs, fleetID)
	}
	sort.Strings(fleetIDs)
	for _, fleetID := range fleetIDs {
		watch := watches[fleetID]
		desired := carrierCounts[fleetID] * s.profile.CAPPerCarrier
		if (s.symmetricJapan() || s.symmetricUS()) && s.assignment(fleetID).Role == "main" {
			coord := marianasUSFleetCoord(snapshot, fleetID)
			if coord != "" && marianasUSIncomingAir(snapshot, coord, 8) {
				desired = carrierCounts[fleetID] * (s.profile.CAPPerCarrier + 1)
			}
		}
		if s.marianasHistoricalUSSnapshot(snapshot) && s.assignment(fleetID).Role == "main" {
			coord := marianasUSFleetCoord(snapshot, fleetID)
			if coord != "" && marianasUSIncomingAir(snapshot, coord, 6) {
				desired = carrierCounts[fleetID] * 3
			}
		}
		if s.assignment(fleetID).Role == "escort_carrier" && desired > 1 {
			desired = 1
		}
		if s.santaCruzUS() && s.assignment(fleetID).Role == "ferry_carrier" {
			desired = 0
		}
		missing := desired - watch.onStation - watch.upSoon
		budget := 0
		if missing > 0 && watch.relayDue() {
			budget = minInt(missing, (desired+capRelays-1)/capRelays)
		}
		// 降落中和已落地的 CAP：该接班的留着循环，落地后自己重新整备升空或由 Bot 打开循环放行；
		// 不该接班的关掉循环按在机库，免得它们和另一批同时落地、同时升空。
		hold, release := []string{}, []string{}
		for _, aircraft := range watch.cycling {
			if budget > 0 {
				budget--
				missing--
				continue
			}
			hold = append(hold, aircraft.ID)
		}
		for _, aircraft := range watch.held {
			if budget <= 0 {
				break
			}
			release = append(release, aircraft.ID)
			budget--
			missing--
		}
		if len(release) > 0 {
			orders = append(orders, game.Order{Type: "SET_AIR_CYCLE", AircraftIDs: release, Cycle: true})
		}
		if len(hold) > 0 {
			orders = append(orders, game.Order{Type: "SET_AIR_CYCLE", AircraftIDs: hold, Cycle: false})
		}
		if missing <= 0 {
			continue
		}
		keys := capKeysFor(groups, fleetID)
		if s.symmetricJapan() {
			// 对称海域日军的 CAP 用空战强的机型：零战 52（空战 4、航程 21）留在舰队上空，
			// 航程长的零战 21 留给打击编队挂炸弹出击。capKeysFor 默认按机型 ID 排序，零战 21 会排在前面。
			sort.SliceStable(keys, func(i, j int) bool {
				return groups[keys[i]][0].AirCombat > groups[keys[j]][0].AirCombat
			})
		}
		if budget > 0 {
			for _, key := range keys {
				if budget <= 0 {
					break
				}
				aircraft := groups[key]
				if len(aircraft) > budget {
					aircraft = aircraft[:budget]
				}
				budget -= len(aircraft)
				ids := carrierIDs(aircraft)
				orders = append(orders,
					game.Order{Type: "LAUNCH_CAP", AircraftIDs: ids},
					game.Order{Type: "SET_AIR_CYCLE", AircraftIDs: ids, Cycle: deckCycle},
				)
				reserveReadyLaunches(snapshot, ids)
				for _, id := range ids {
					used[id] = true
				}
				missing -= len(ids)
			}
		}
		// 还没轮到的空缺由后续批次补：把这些战斗机留给 CAP，不被打击编队抽去当护航。
		if missing > 0 {
			for _, key := range keys {
				for _, item := range groups[key] {
					if missing <= 0 {
						break
					}
					if !used[item.ID] {
						used[item.ID] = true
						missing--
					}
				}
			}
		}
	}

	groundCurrent := map[string]int{}
	groundGroups := map[capKey][]game.AirUnit{}
	for _, aircraft := range snapshot.GroundAircraft {
		if aircraft.Faction != snapshot.Faction() || !groundAirfieldAvailable(snapshot, aircraft.CarrierID) {
			continue
		}
		if aircraft.TaskKind == "cap" && !aircraft.CycleOptOut {
			groundCurrent[aircraft.CarrierID]++
		}
		if aircraft.Kind != "fighter" || used[aircraft.ID] || aircraft.TaskID != "" || aircraft.Damaged || aircraft.Maintenance > 0 || !assignableStatus(aircraft.Status) {
			continue
		}
		key := capKey{owner: aircraft.CarrierID, definition: aircraft.DefinitionID, status: aircraft.Status}
		groundGroups[key] = append(groundGroups[key], aircraft)
	}
	groundKeys := make([]capKey, 0, len(groundGroups))
	for key := range groundGroups {
		groundKeys = append(groundKeys, key)
	}
	sort.Slice(groundKeys, func(i, j int) bool {
		if groundKeys[i].owner != groundKeys[j].owner {
			return groundKeys[i].owner < groundKeys[j].owner
		}
		left, right := groundGroups[groundKeys[i]][0], groundGroups[groundKeys[j]][0]
		if left.AirCombat != right.AirCombat {
			return left.AirCombat > right.AirCombat
		}
		if groundKeys[i].definition != groundKeys[j].definition {
			return groundKeys[i].definition < groundKeys[j].definition
		}
		return groundKeys[i].status < groundKeys[j].status
	})
	for _, key := range groundKeys {
		aircraft := groundGroups[key]
		desiredGroundCAP := 2
		if s.coralUS() {
			if key.owner == "af-a-townsville" {
				continue
			}
			if key.owner == "af-a-moresby" {
				desiredGroundCAP = 4
			}
		} else if s.coralJapan() {
			if key.owner == "af-b-rabaul" && coralJapanLaeHealthy(snapshot) {
				continue
			}
			if key.owner == "af-b-lae" {
				desiredGroundCAP = 1
			}
		} else if s.midwayUS() {
			if key.owner == midwayEasternAirfieldID {
				desiredGroundCAP = 4
			}
		} else if s.santaCruzUS() {
			desiredGroundCAP = santaCruzUSGroundCAPDesired(key.owner)
		} else if s.santaCruzJapan() {
			desiredGroundCAP = santaCruzJapanGroundCAPDesired(key.owner)
		}
		if s.marianasHistoricalJapanSnapshot(snapshot) {
			desiredGroundCAP = marianasHistoricalJapanGroundCAPDesired(snapshot, key.owner)
		}
		missing := desiredGroundCAP - groundCurrent[key.owner]
		if missing <= 0 {
			continue
		}
		if len(aircraft) > missing {
			aircraft = aircraft[:missing]
		}
		ids := groundIDs(aircraft)
		orders = append(orders,
			game.Order{Type: "LAUNCH_CAP", AircraftIDs: ids},
			game.Order{Type: "SET_AIR_CYCLE", AircraftIDs: ids, Cycle: true},
		)
		reserveReadyLaunches(snapshot, ids)
		for _, id := range ids {
			used[id] = true
		}
		groundCurrent[key.owner] += len(ids)
	}
	return orders
}

// capKeysFor 按机型和整备状态列出这支舰队可用战斗机的分组，顺序固定，保证同一份快照给出同一批命令。
func capKeysFor(groups map[capKey][]game.AirUnit, fleetID string) []capKey {
	keys := make([]capKey, 0)
	for key := range groups {
		if key.owner == fleetID {
			keys = append(keys, key)
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].definition != keys[j].definition {
			return keys[i].definition < keys[j].definition
		}
		return keys[i].status < keys[j].status
	})
	return keys
}

func (s *HeuristicStrategy) planExistingCycles(snapshot *Snapshot) []game.Order {
	orders := []game.Order{}
	// 对称海域的搜索组靠每天重新组织、隔几回合补一架来轮换，不自动循环：否则昨天方向的组一直飞，今天抽的方向永远用不上。
	cycleRecon := !s.symmetricJapan() && !s.symmetricUS()
	for _, task := range snapshot.Aviation.Tasks {
		if task.Kind != "cap" && (task.Kind != "recon" || !cycleRecon) {
			continue
		}
		if task.Kind == "recon" && len(task.Aircraft) > 0 && task.Aircraft[0].SectorWidth > 0 && task.Aircraft[0].SectorWidth < 120 {
			continue
		}
		ids := []string{}
		for _, aircraft := range task.Aircraft {
			if !aircraft.OnCycle && !aircraft.CycleOptOut {
				ids = append(ids, aircraft.ID)
			}
		}
		for _, batch := range batches(ids, 20) {
			orders = append(orders, game.Order{Type: "SET_AIR_CYCLE", AircraftIDs: batch, Cycle: true})
		}
	}
	for _, task := range snapshot.GroundTasks {
		if task.Kind != "cap" && (task.Kind != "recon" || !cycleRecon) {
			continue
		}
		if task.Kind == "recon" && len(task.Aircraft) > 0 && task.Aircraft[0].SectorWidth > 0 && task.Aircraft[0].SectorWidth < 120 {
			continue
		}
		ids := []string{}
		for _, aircraft := range task.Aircraft {
			if !aircraft.OnCycle && !aircraft.CycleOptOut {
				ids = append(ids, aircraft.ID)
			}
		}
		for _, batch := range batches(ids, 20) {
			orders = append(orders, game.Order{Type: "SET_AIR_CYCLE", AircraftIDs: batch, Cycle: true})
		}
	}
	return orders
}

func carrierIDs(aircraft []game.AirUnit) []string {
	ids := make([]string, 0, len(aircraft))
	for _, item := range aircraft {
		ids = append(ids, item.ID)
	}
	sort.Strings(ids)
	return ids
}

func groundIDs(aircraft []game.AirUnit) []string {
	ids := make([]string, 0, len(aircraft))
	for _, item := range aircraft {
		ids = append(ids, item.ID)
	}
	sort.Strings(ids)
	return ids
}

func batches(ids []string, size int) [][]string {
	sort.Strings(ids)
	result := [][]string{}
	for len(ids) > 0 {
		count := size
		if len(ids) < count {
			count = len(ids)
		}
		result = append(result, ids[:count])
		ids = ids[count:]
	}
	return result
}

func joinKey(parts ...string) string { return strings.Join(parts, "\x00") }
