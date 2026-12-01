package bot

import (
	"sort"

	"generalquarters/internal/game"
)

type strikeTarget struct {
	fleet    game.FleetGroup
	airfield game.Airfield
	score    int
}

func (t strikeTarget) coord() string {
	if t.fleet.FleetID != "" {
		return t.fleet.Coord
	}
	return t.airfield.Coord
}

func (t strikeTarget) fleetID() string { return t.fleet.FleetID }

func (t strikeTarget) kind() game.StrikeTarget {
	if t.airfield.ID != "" {
		return game.StrikeTargetAir
	}
	return game.StrikeTargetShip
}

func (s *HeuristicStrategy) planStrikes(snapshot *Snapshot, used map[string]bool) []game.Order {
	if !serviceOpen(snapshot) {
		return nil
	}
	orders := s.planCarrierStrikes(snapshot, used)
	orders = append(orders, s.planGroundStrikes(snapshot, used)...)
	return orders
}

func (s *HeuristicStrategy) selectStrikeTarget(snapshot *Snapshot) (strikeTarget, bool) {
	return s.selectStrikeTargetFrom(snapshot, "", nil)
}

func (s *HeuristicStrategy) selectStrikeTargetFrom(snapshot *Snapshot, origin string, aircraft []game.AirUnit) (strikeTarget, bool) {
	best := strikeTarget{}
	consider := func(candidate strikeTarget, coord string) {
		if coord == "" {
			return
		}
		if origin != "" {
			distance := game.Distance(origin, coord)
			if !nightAllows(snapshot, distance) || !anyAircraftInRange(aircraft, distance, candidate.kind()) {
				return
			}
			candidate.score -= distance * 2
		}
		if best.coord() == "" || candidate.score > best.score || (candidate.score == best.score && candidate.coord() < best.coord()) {
			best = candidate
		}
	}
	for _, fleet := range snapshot.Contacts() {
		if fleet.Coord == "" || fleet.ContactLevel < 1 || fleet.ContactStaleTurns > 4 || (fleet.ContactLevel == 1 && fleet.ContactStaleTurns > 1) {
			continue
		}
		score := 20 + fleet.ContactLevel*12 - fleet.ContactStaleTurns*12
		for _, capital := range fleet.ContactCapitals {
			score += s.profile.TargetValues[capital]
		}
		for _, member := range fleet.Members {
			if member.Type == "TR" || member.Type == "AP" || member.Type == "AK" {
				score += 80
				break
			}
		}
		if fleet.ContactSize == "large" {
			score += 15
		}
		consider(strikeTarget{fleet: fleet, score: score}, fleet.Coord)
	}
	for _, airfield := range snapshot.Airfields {
		if airfield.Faction == snapshot.Faction() || airfield.Coord == "" || airfield.Runways <= 0 || airfield.Strength < 0 || airfield.Type == game.AirfieldSeaplane {
			continue
		}
		score := 45 + airfield.Runways*4
		switch airfield.Type {
		case game.AirfieldLarge:
			score += 30
		case game.AirfieldMedium:
			score += 20
		}
		consider(strikeTarget{airfield: airfield, score: score}, airfield.Coord)
	}
	return best, best.coord() != ""
}

func (s *HeuristicStrategy) planCarrierStrikes(snapshot *Snapshot, used map[string]bool) []game.Order {
	orders := []game.Order{}
	fleetByCarrier := carrierFleets(snapshot)
	for _, own := range snapshot.OwnFleets() {
		available := []game.AirUnit{}
		for _, carrier := range snapshot.Aviation.Carriers {
			if !carrierAvailable(carrier) || fleetByCarrier[carrier.UnitID] != own.FleetID {
				continue
			}
			for _, aircraft := range carrier.Aircraft {
				if used[aircraft.ID] || aircraft.TaskID != "" || aircraft.Damaged || aircraft.Maintenance > 0 || aircraft.Seaplane || !assignableStatus(aircraft.Status) || !carrierStrikeAircraft(aircraft.Kind) {
					continue
				}
				available = append(available, aircraft)
			}
		}
		target, ok := s.selectStrikeTargetFrom(snapshot, own.Coord, available)
		if !ok {
			continue
		}
		byStatus := map[string][]game.AirUnit{}
		distance := game.Distance(own.Coord, target.coord())
		for _, aircraft := range available {
			if rangeAllows(aircraft, distance, target.kind()) {
				byStatus[aircraft.Status] = append(byStatus[aircraft.Status], aircraft)
			}
		}
		status := largestCarrierStrikeStatus(byStatus, s.profile.MinimumStrike)
		if status == "" {
			continue
		}
		ids := strikeIDs(byStatus[status], s.profile.MaximumStrike, escortsForStrike(byStatus[status]))
		if len(ids) == 0 {
			continue
		}
		for _, id := range ids {
			used[id] = true
		}
		task := unlaunchedStrikeTask(snapshot.Aviation.Tasks, own.FleetID)
		if task != nil {
			if task.TargetCoord != target.coord() {
				orders = append(orders, setStrikeTargetOrder(task.ID, target))
			}
			orders = append(orders, game.Order{Type: "LAUNCH_STRIKE", AircraftIDs: ids, TaskID: task.ID})
			continue
		}
		orders = append(orders, launchStrikeOrder(ids, target))
	}
	return orders
}

func (s *HeuristicStrategy) planGroundStrikes(snapshot *Snapshot, used map[string]bool) []game.Order {
	groups := map[string][]game.AirUnit{}
	coords := map[string]string{}
	for _, aircraft := range snapshot.GroundAircraft {
		if aircraft.Faction != snapshot.Faction() || !groundAirfieldAvailable(snapshot, aircraft.CarrierID) || used[aircraft.ID] || aircraft.TaskID != "" || aircraft.Damaged || aircraft.Maintenance > 0 || aircraft.Seaplane || !assignableStatus(aircraft.Status) || !groundStrikeAircraft(aircraft.Kind) {
			continue
		}
		key := joinKey(aircraft.CarrierID, aircraft.Status)
		groups[key] = append(groups[key], aircraft)
		coords[key] = groundAircraftCoord(snapshot, aircraft)
	}
	keys := make([]string, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	orders := []game.Order{}
	for _, key := range keys {
		available := groups[key]
		target, ok := s.selectStrikeTargetFrom(snapshot, coords[key], available)
		if !ok {
			continue
		}
		distance := game.Distance(coords[key], target.coord())
		candidates := make([]game.AirUnit, 0, len(available))
		for _, aircraft := range available {
			if rangeAllows(aircraft, distance, target.kind()) {
				candidates = append(candidates, aircraft)
			}
		}
		if attackerCount(candidates) < s.profile.MinimumStrike {
			continue
		}
		ids := strikeIDs(candidates, s.profile.MaximumStrike, escortsForStrike(candidates))
		for _, id := range ids {
			used[id] = true
		}
		airfieldID := candidates[0].CarrierID
		task := unlaunchedStrikeTask(snapshot.GroundTasks, airfieldID)
		if task != nil {
			if task.TargetCoord != target.coord() {
				orders = append(orders, setStrikeTargetOrder(task.ID, target))
			}
			orders = append(orders, game.Order{Type: "LAUNCH_STRIKE", AircraftIDs: ids, TaskID: task.ID})
			continue
		}
		orders = append(orders, launchStrikeOrder(ids, target))
	}
	return orders
}

func unlaunchedStrikeTask(tasks []game.AirTask, ownerID string) *game.AirTask {
	var best *game.AirTask
	for index := range tasks {
		task := &tasks[index]
		if task.Kind != "attack" || task.Retired || task.AirborneCount > 0 || (task.FleetID != ownerID && task.CarrierID != ownerID) {
			continue
		}
		if best == nil || task.ID < best.ID {
			best = task
		}
	}
	return best
}

func setStrikeTargetOrder(taskID string, target strikeTarget) game.Order {
	return game.Order{Type: "SET_STRIKE_TARGET", AircraftID: taskID, TaskID: taskID, Coord: target.coord(), TargetFleetID: target.fleetID()}
}

func launchStrikeOrder(ids []string, target strikeTarget) game.Order {
	return game.Order{Type: "LAUNCH_STRIKE", AircraftIDs: ids, Coord: target.coord(), TargetFleetID: target.fleetID()}
}

func largestCarrierStrikeStatus(groups map[string][]game.AirUnit, minimum int) string {
	best, bestScore := "", -1
	for status, aircraft := range groups {
		attackers, fighters := attackerCount(aircraft), fighterCount(aircraft)
		if attackers < minimum {
			continue
		}
		score := attackers*10 + min(fighters, 2)
		if score > bestScore || (score == bestScore && status < best) {
			best, bestScore = status, score
		}
	}
	return best
}

func attackerCount(aircraft []game.AirUnit) int {
	count := 0
	for _, item := range aircraft {
		if item.Kind != "fighter" {
			count++
		}
	}
	return count
}

func fighterCount(aircraft []game.AirUnit) int { return len(aircraft) - attackerCount(aircraft) }

func escortsForStrike(aircraft []game.AirUnit) int {
	fighters := fighterCount(aircraft)
	if fighters <= 2 {
		return 0
	}
	return min(2, maxInt(1, attackerCount(aircraft)/4))
}

func strikeIDs(aircraft []game.AirUnit, maximum, escorts int) []string {
	attackers, fighters := []game.AirUnit{}, []game.AirUnit{}
	for _, item := range aircraft {
		if item.Kind == "fighter" {
			fighters = append(fighters, item)
		} else {
			attackers = append(attackers, item)
		}
	}
	sort.Slice(attackers, func(i, j int) bool { return attackers[i].ID < attackers[j].ID })
	sort.Slice(fighters, func(i, j int) bool { return fighters[i].ID < fighters[j].ID })
	if len(attackers) > maximum {
		attackers = attackers[:maximum]
	}
	ids := carrierIDs(attackers)
	if escorts > len(fighters) {
		escorts = len(fighters)
	}
	ids = append(ids, carrierIDs(fighters[:escorts])...)
	return ids
}

func anyAircraftInRange(aircraft []game.AirUnit, distance int, target game.StrikeTarget) bool {
	if len(aircraft) == 0 {
		return true
	}
	for _, item := range aircraft {
		if rangeAllows(item, distance, target) {
			return true
		}
	}
	return false
}

func rangeAllows(aircraft game.AirUnit, distance int, target game.StrikeTarget) bool {
	loadout := game.LoadoutForTaskFor(aircraft.Kind, aircraft.Seaplane, aircraft.AntiGround, aircraft.AntiShip, "attack", target, aircraft.TorpedoCapable)
	return distance <= game.SortieRangeForTask(aircraft.BaseRange, loadout, "attack")/2
}

func nightAllows(snapshot *Snapshot, distance int) bool {
	if snapshot.Clock == nil || snapshot.Clock.NightInTurns < 0 {
		return true
	}
	return snapshot.Clock.NightInTurns >= distance+5
}

func carrierStrikeAircraft(kind string) bool {
	return kind == "fighter" || kind == "dive_bomber" || kind == "torpedo_bomber"
}

func groundStrikeAircraft(kind string) bool {
	switch kind {
	case "fighter", "dive_bomber", "torpedo_bomber", "medium_bomber", "strategic_bomber", "level_bomber":
		return true
	default:
		return false
	}
}
