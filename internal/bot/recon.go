package bot

import (
	"sort"

	"generalquarters/internal/game"
)

type reconGroup struct {
	fleetID    string
	airfieldID string
	definition string
	kind       string
	status     string
	carrier    []game.AirUnit
	ground     []game.AirUnit
	coord      string
	baseRange  int
	seaplane   bool
}

func (s *HeuristicStrategy) planRecon(snapshot *Snapshot, memory *Memory, used map[string]bool) []game.Order {
	if !serviceOpen(snapshot) {
		return nil
	}
	active := activeReconTasks(snapshot)
	sourceCounts := reconSourceCounts(snapshot)
	orders := []game.Order{}
	for active < s.profile.ReconGroups {
		groups := reconCandidates(snapshot, used)
		carrierCount, groundCount := reconTaskCounts(snapshot)
		for _, order := range orders {
			if order.Type == "LAUNCH_RECON" {
				if len(order.AircraftIDs) > 0 && reconAircraftIsGround(snapshot, order.AircraftIDs[0]) {
					groundCount++
				} else {
					carrierCount++
				}
			}
		}
		preferCarrier := carrierCount < s.profile.ReconGroups/2
		if preferCarrier {
			groups = filterReconSource(groups, true)
		} else if groundCount < s.profile.ReconGroups/2 {
			groups = filterReconSource(groups, false)
		}
		if len(groups) == 0 {
			groups = reconCandidates(snapshot, used)
		}
		sort.SliceStable(groups, func(i, j int) bool {
			if preferCarrier && groups[i].seaplane != groups[j].seaplane {
				return groups[i].seaplane
			}
			if groups[i].baseRange != groups[j].baseRange {
				return groups[i].baseRange > groups[j].baseRange
			}
			if groups[i].kind != groups[j].kind {
				return groups[i].kind == "recon"
			}
			return groups[i].coord < groups[j].coord
		})
		launched := false
		for _, group := range groups {
			source := group.fleetID
			if source == "" {
				source = group.airfieldID
			}
			if sourceCounts[source] >= 2 {
				continue
			}
			heading := s.reconHeading(snapshot, memory, group.coord)
			if heading == "" {
				continue
			}
			width := 120
			if hasStaleContact(snapshot, memory) {
				width = 60
			}
			var aircraft game.AirUnit
			if len(group.carrier) > 0 {
				aircraft = group.carrier[0]
			} else {
				aircraft = group.ground[0]
			}
			used[aircraft.ID] = true
			orders = append(orders, game.Order{Type: "LAUNCH_RECON", AircraftIDs: []string{aircraft.ID}, Heading: heading, SectorWidth: width})
			sourceCounts[source]++
			active++
			memory.ReconOffset++
			launched = true
			break
		}
		if !launched {
			break
		}
	}
	return orders
}

func reconSourceCounts(snapshot *Snapshot) map[string]int {
	counts := map[string]int{}
	for _, task := range snapshot.Aviation.Tasks {
		if task.Kind == "recon" && !task.Retired && len(task.Aircraft) > 0 {
			counts[task.FleetID]++
		}
	}
	for _, task := range snapshot.GroundTasks {
		if task.Kind == "recon" && !task.Retired && len(task.Aircraft) > 0 {
			counts[task.CarrierID]++
		}
	}
	return counts
}

func reconAircraftIsGround(snapshot *Snapshot, id string) bool {
	for _, aircraft := range snapshot.GroundAircraft {
		if aircraft.ID == id {
			return true
		}
	}
	return false
}

func activeReconTasks(snapshot *Snapshot) int {
	count := 0
	for _, task := range snapshot.Aviation.Tasks {
		if task.Kind == "recon" && !task.Retired && len(task.Aircraft) > 0 {
			count++
		}
	}
	for _, task := range snapshot.GroundTasks {
		if task.Kind == "recon" && !task.Retired && len(task.AircraftIDs) > 0 {
			count++
		}
	}
	return count
}

func reconTaskCounts(snapshot *Snapshot) (int, int) {
	carrier, ground := 0, 0
	for _, task := range snapshot.Aviation.Tasks {
		if task.Kind == "recon" && !task.Retired && len(task.Aircraft) > 0 {
			carrier++
		}
	}
	for _, task := range snapshot.GroundTasks {
		if task.Kind == "recon" && !task.Retired && len(task.AircraftIDs) > 0 {
			ground++
		}
	}
	return carrier, ground
}

func filterReconSource(groups []reconGroup, carrier bool) []reconGroup {
	result := make([]reconGroup, 0, len(groups))
	for _, group := range groups {
		if (len(group.carrier) > 0) == carrier {
			result = append(result, group)
		}
	}
	return result
}

func reconCandidates(snapshot *Snapshot, used map[string]bool) []reconGroup {
	fleetByCarrier := carrierFleets(snapshot)
	groups := []reconGroup{}
	for _, carrier := range snapshot.Aviation.Carriers {
		if !carrierAvailable(carrier) {
			continue
		}
		for _, aircraft := range carrier.Aircraft {
			if used[aircraft.ID] || aircraft.TaskID != "" || aircraft.Damaged || aircraft.Maintenance > 0 || !searchAircraft(aircraft.Kind) || !assignableStatus(aircraft.Status) {
				continue
			}
			groups = append(groups, reconGroup{fleetID: fleetByCarrier[carrier.UnitID], definition: aircraft.DefinitionID, kind: aircraft.Kind, status: aircraft.Status, carrier: []game.AirUnit{aircraft}, coord: aircraft.Coord, baseRange: aircraft.BaseRange, seaplane: aircraft.Seaplane})
		}
	}
	for _, aircraft := range snapshot.GroundAircraft {
		if aircraft.Faction != snapshot.Faction() || !groundAirfieldAvailable(snapshot, aircraft.CarrierID) || used[aircraft.ID] || aircraft.TaskID != "" || aircraft.Damaged || aircraft.Maintenance > 0 || !searchAircraft(aircraft.Kind) || !assignableStatus(aircraft.Status) {
			continue
		}
		baseRange := aircraft.BaseRange
		if baseRange <= 0 {
			baseRange = aircraft.MaxRange
		}
		coord := groundAircraftCoord(snapshot, aircraft)
		groups = append(groups, reconGroup{airfieldID: aircraft.CarrierID, definition: aircraft.DefinitionID, kind: aircraft.Kind, status: aircraft.Status, ground: []game.AirUnit{aircraft}, coord: coord, baseRange: baseRange})
	}
	return groups
}

func (s *HeuristicStrategy) reconHeading(snapshot *Snapshot, memory *Memory, origin string) string {
	type candidate struct {
		coord string
		score int
	}
	candidates := []candidate{}
	for _, contact := range memory.Contacts {
		if contact.Coord == "" || contact.ContactLevel == 0 {
			continue
		}
		stale := snapshot.Turn - contact.LastSeenTurn
		if stale < 2 {
			continue
		}
		candidates = append(candidates, candidate{coord: estimateContactCoord(contact, snapshot.Turn), score: stale*10 + contact.ContactLevel})
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].score != candidates[j].score {
			return candidates[i].score > candidates[j].score
		}
		return candidates[i].coord < candidates[j].coord
	})
	if len(candidates) > 0 {
		target := candidates[memory.ReconOffset%len(candidates)]
		return headingBetween(origin, target.coord)
	}
	headings := s.profile.SearchHeadings[snapshot.Faction()]
	if len(headings) > 0 {
		return headings[memory.ReconOffset%len(headings)]
	}
	if area := s.profile.OperatingAreas[snapshot.Faction()]; area != "" {
		if heading := headingBetween(origin, area); heading != "" {
			return heading
		}
	}
	if heading := headingBetween(origin, mapCenter(snapshot.Map)); heading != "" {
		return heading
	}
	if snapshot.Faction() == "A" {
		return "E"
	}
	return "W"
}

func hasStaleContact(snapshot *Snapshot, memory *Memory) bool {
	for _, contact := range memory.Contacts {
		if contact.Coord != "" && contact.ContactLevel > 0 && snapshot.Turn-contact.LastSeenTurn >= 2 {
			return true
		}
	}
	return false
}

func headingBetween(from, to string) string {
	if from == "" || to == "" || from == to {
		return ""
	}
	best, bestDistance := "", 999
	for _, neighbor := range game.Neighbors(from) {
		if distance := game.Distance(neighbor, to); distance < bestDistance {
			best, bestDistance = neighbor, distance
		}
	}
	if best == "" {
		return ""
	}
	fr, fc, errFrom := game.ParseCoord(from)
	br, bc, errTo := game.ParseCoord(best)
	if errFrom != nil || errTo != nil {
		return ""
	}
	dr, dc := br-fr, bc-fc
	if dr == 0 && dc > 0 {
		return "E"
	}
	if dr == 0 && dc < 0 {
		return "W"
	}
	if dr < 0 && dc >= 0 {
		return "NE"
	}
	if dr < 0 {
		return "NW"
	}
	if dc >= 0 {
		return "SE"
	}
	return "SW"
}

func searchAircraft(kind string) bool {
	return kind == "recon" || kind == "dive_bomber" || kind == "torpedo_bomber"
}

func assignableStatus(status string) bool {
	return status == "hangar" || status == "service" || status == "deck" || status == "ready"
}

func carrierFleets(snapshot *Snapshot) map[string]string {
	result := map[string]string{}
	for _, fleet := range snapshot.OwnFleets() {
		for _, unit := range fleet.Members {
			result[unit.ID] = fleet.FleetID
		}
	}
	return result
}
