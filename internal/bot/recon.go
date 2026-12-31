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
	if s.marianasCampaign() {
		return s.planMarianasRecon(snapshot, memory, used)
	}
	if s.coralJapan() {
		return s.planCoralJapanRecon(snapshot, memory, used)
	}
	if s.coralUS() {
		return s.planCoralUSRecon(snapshot, memory, used)
	}
	if s.midwayJapan() {
		return s.planMidwayJapanRecon(snapshot, memory, used)
	}
	if s.midwayUS() {
		return s.planMidwayUSRecon(snapshot, memory, used)
	}
	if s.santaCruzUS() {
		return s.planSantaCruzUSRecon(snapshot, memory, used)
	}
	if s.santaCruzJapan() {
		return s.planSantaCruzJapanRecon(snapshot, memory, used)
	}
	if s.symmetricJapan() || s.symmetricUS() {
		return s.planSymmetricRecon(snapshot, memory, used)
	}
	nightSeaplanes := (s.marianasJapan() || s.symmetricJapan() || s.symmetricUS()) && s.profile.NightSeaplaneRecon && !serviceOpen(snapshot)
	if !serviceOpen(snapshot) && !nightSeaplanes {
		return nil
	}
	active := activeReconTasks(snapshot)
	plannedBombers := 0
	candidateGroups := func() []reconGroup {
		groups := reconCandidates(snapshot, used)
		if nightSeaplanes {
			groups = filterReconGroups(groups, func(group reconGroup) bool {
				return group.airfieldID != "" && group.seaplane
			})
		}
		if s.marianasCampaign() {
			dedicated := filterReconGroups(groups, func(group reconGroup) bool { return group.kind == "recon" })
			if s.marianasJapan() && s.profile.BomberReconLimit > 0 && activeBomberReconTasks(snapshot)+plannedBombers < s.profile.BomberReconLimit {
				bombers := filterReconGroups(groups, func(group reconGroup) bool {
					return group.fleetID != "" && group.kind == "dive_bomber"
				})
				if (active >= s.profile.ReconGroups-s.profile.BomberReconLimit || len(dedicated) == 0) && len(bombers) > 0 {
					return bombers
				}
			}
			groups = dedicated
		}
		return groups
	}
	sourceCounts := reconSourceCounts(snapshot)
	orders := []game.Order{}
	for active < s.profile.ReconGroups {
		groups := candidateGroups()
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
			groups = candidateGroups()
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
			if s.marianasCampaign() {
				heading = s.marianasReconHeading(snapshot, memory, group)
			}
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
			reserveReadyLaunches(snapshot, []string{aircraft.ID})
			if aircraft.Kind != "recon" {
				plannedBombers++
			}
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

type marianasReconSource struct {
	id       string
	coord    string
	ground   bool
	aircraft []game.AirUnit
}

func (s *HeuristicStrategy) planMarianasRecon(snapshot *Snapshot, memory *Memory, used map[string]bool) []game.Order {
	night := !serviceOpen(snapshot)
	if night && (!s.marianasJapan() || !s.profile.NightSeaplaneRecon) {
		return nil
	}
	sources := marianasReconSources(snapshot, used)
	active := marianasActiveReconHeadings(snapshot)
	orders := []game.Order{}
	for _, source := range sources {
		if night && !source.ground {
			continue
		}
		existing := active[source.id]
		for len(existing) < 2 {
			planes, attack := splitMarianasReconAircraft(source.aircraft, night)
			seaplaneCount := len(planes) / (2 - len(existing))
			if len(planes)%(2-len(existing)) != 0 {
				seaplaneCount++
			}
			ids := carrierIDs(planes[:seaplaneCount])
			if s.marianasHistoricalUSSnapshot(snapshot) && len(attack) > 0 {
				ids = carrierIDs(marianasUSReconBatch(attack))
			} else if !night {
				ids = append(ids, carrierIDs(attack[:minInt(2, len(attack))])...)
			}
			if len(ids) == 0 || !night && len(planes) == 0 && len(attack) < 2 {
				break
			}
			group := reconGroup{fleetID: source.id, coord: source.coord}
			if source.ground {
				group.airfieldID = source.id
				group.fleetID = ""
			}
			heading := ""
			for attempts := 0; attempts < 3; attempts++ {
				heading = s.marianasReconHeading(snapshot, memory, group)
				if !stringInSlice(heading, existing) {
					break
				}
				memory.ReconOffset++
			}
			if heading == "" || stringInSlice(heading, existing) {
				break
			}
			if s.marianasHistoricalUSSnapshot(snapshot) {
				orders = append(orders, marianasUSArmedReconLoadout(snapshot, ids)...)
			}
			orders = append(orders, game.Order{Type: "LAUNCH_RECON", AircraftIDs: ids, Heading: heading, SectorWidth: 120})
			reserveReadyLaunches(snapshot, ids)
			for _, id := range ids {
				used[id] = true
			}
			source.aircraft = filterUsedAircraft(source.aircraft, used)
			existing = append(existing, heading)
			memory.ReconOffset++
		}
	}
	return orders
}

func marianasReconSources(snapshot *Snapshot, used map[string]bool) []marianasReconSource {
	fleetByCarrier := carrierFleets(snapshot)
	bySource := map[string][]game.AirUnit{}
	for _, carrier := range snapshot.Aviation.Carriers {
		if !carrierAvailable(carrier) {
			continue
		}
		fleetID := fleetByCarrier[carrier.UnitID]
		for _, aircraft := range carrier.Aircraft {
			if fleetID == "" || used[aircraft.ID] || aircraft.TaskID != "" || aircraft.Damaged || aircraft.Maintenance > 0 || !searchAircraft(aircraft.Kind) || !assignableStatus(aircraft.Status) {
				continue
			}
			bySource[fleetID] = append(bySource[fleetID], aircraft)
		}
	}
	sources := []marianasReconSource{}
	for _, fleet := range snapshot.OwnFleets() {
		sources = append(sources, marianasReconSource{id: fleet.FleetID, coord: fleet.Coord, aircraft: bySource[fleet.FleetID]})
	}
	ground := map[string][]game.AirUnit{}
	for _, aircraft := range snapshot.GroundAircraft {
		if aircraft.Faction != snapshot.Faction() || !groundAirfieldAvailable(snapshot, aircraft.CarrierID) || used[aircraft.ID] || aircraft.TaskID != "" || aircraft.Damaged || aircraft.Maintenance > 0 || !searchAircraft(aircraft.Kind) || !assignableStatus(aircraft.Status) {
			continue
		}
		ground[aircraft.CarrierID] = append(ground[aircraft.CarrierID], aircraft)
	}
	ids := make([]string, 0, len(ground))
	for id := range ground {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		sources = append(sources, marianasReconSource{id: id, coord: groundAircraftCoord(snapshot, ground[id][0]), ground: true, aircraft: ground[id]})
	}
	for index := range sources {
		sort.Slice(sources[index].aircraft, func(i, j int) bool { return sources[index].aircraft[i].ID < sources[index].aircraft[j].ID })
	}
	return sources
}

func marianasActiveReconHeadings(snapshot *Snapshot) map[string][]string {
	result := map[string][]string{}
	seenTask := map[string]bool{}
	fleetByCarrier := carrierFleets(snapshot)
	aircraftActiveInRecon := func(aircraft game.AirUnit) bool {
		if aircraft.TaskKind != "recon" || aircraft.TaskID == "" {
			return false
		}
		switch aircraft.Status {
		case "service", "deck", "ready", "recon", "cap", "asw", "attack_holding", "attack", "cover", "transfer":
			return true
		case "recovery":
			return aircraft.Returning
		}
		return false
	}
	recordSourceTask := func(source, taskID, heading string) {
		if source == "" || taskID == "" {
			return
		}
		key := source + "|" + taskID
		if seenTask[key] {
			return
		}
		seenTask[key] = true
		result[source] = append(result[source], heading)
	}
	for _, task := range snapshot.Aviation.Tasks {
		if task.Kind != "recon" || len(task.Aircraft) == 0 {
			continue
		}
		active := !task.Retired
		if !active {
			for _, aircraft := range task.Aircraft {
				if aircraftActiveInRecon(aircraft) {
					active = true
					break
				}
			}
		}
		if !active {
			continue
		}
		recorded := false
		for _, aircraft := range task.Aircraft {
			if !aircraftActiveInRecon(aircraft) {
				continue
			}
			if source := fleetByCarrier[aircraft.CarrierID]; source != "" {
				recordSourceTask(source, task.ID, aircraft.Heading)
				recorded = true
			}
		}
		if !recorded {
			source := task.FleetID
			if source == "" {
				source = fleetByCarrier[task.CarrierID]
			}
			if source == "" {
				source = task.Aircraft[0].OriginFleetID
			}
			if source == "" {
				source = task.CarrierID
			}
			recordSourceTask(source, task.ID, task.Aircraft[0].Heading)
		}
	}
	for _, task := range snapshot.GroundTasks {
		if task.Kind != "recon" || task.Retired || len(task.Aircraft) == 0 {
			continue
		}
		source := task.CarrierID
		if source == "" {
			source = task.FleetID
		}
		recordSourceTask(source, task.ID, task.Aircraft[0].Heading)
	}
	for _, carrier := range snapshot.Aviation.Carriers {
		fleetID := fleetByCarrier[carrier.UnitID]
		if fleetID == "" {
			continue
		}
		for _, aircraft := range carrier.Aircraft {
			if !aircraftActiveInRecon(aircraft) {
				continue
			}
			recordSourceTask(fleetID, aircraft.TaskID, aircraft.Heading)
		}
	}
	return result
}

func splitMarianasReconAircraft(aircraft []game.AirUnit, night bool) ([]game.AirUnit, []game.AirUnit) {
	planes, attack := []game.AirUnit{}, []game.AirUnit{}
	for _, item := range aircraft {
		if item.Seaplane {
			planes = append(planes, item)
		} else if !night && searchAircraft(item.Kind) {
			attack = append(attack, item)
		}
	}
	return planes, attack
}

func filterUsedAircraft(aircraft []game.AirUnit, used map[string]bool) []game.AirUnit {
	result := make([]game.AirUnit, 0, len(aircraft))
	for _, item := range aircraft {
		if !used[item.ID] {
			result = append(result, item)
		}
	}
	return result
}

func stringInSlice(value string, values []string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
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

func activeBomberReconTasks(snapshot *Snapshot) int {
	count := 0
	for _, task := range snapshot.Aviation.Tasks {
		if task.Kind != "recon" || task.Retired || len(task.Aircraft) == 0 {
			continue
		}
		if task.Aircraft[0].Kind != "recon" {
			count++
		}
	}
	return count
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
	return filterReconGroups(groups, func(group reconGroup) bool {
		return (len(group.carrier) > 0) == carrier
	})
}

func filterReconGroups(groups []reconGroup, keep func(reconGroup) bool) []reconGroup {
	result := make([]reconGroup, 0, len(groups))
	for _, group := range groups {
		if keep(group) {
			result = append(result, group)
		}
	}
	return result
}

func reconCandidates(snapshot *Snapshot, used map[string]bool) []reconGroup {
	fleetByCarrier := carrierFleets(snapshot)
	groups := []reconGroup{}
	for _, carrier := range snapshot.Aviation.Carriers {
		fleetID := fleetByCarrier[carrier.UnitID]
		if !carrierAvailable(carrier) || fleetID == "" {
			continue
		}
		for _, aircraft := range carrier.Aircraft {
			if used[aircraft.ID] || aircraft.TaskID != "" || aircraft.Damaged || aircraft.Maintenance > 0 || !searchAircraft(aircraft.Kind) || !assignableStatus(aircraft.Status) {
				continue
			}
			groups = append(groups, reconGroup{fleetID: fleetID, definition: aircraft.DefinitionID, kind: aircraft.Kind, status: aircraft.Status, carrier: []game.AirUnit{aircraft}, coord: aircraft.Coord, baseRange: aircraft.BaseRange, seaplane: aircraft.Seaplane})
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
		groups = append(groups, reconGroup{airfieldID: aircraft.CarrierID, definition: aircraft.DefinitionID, kind: aircraft.Kind, status: aircraft.Status, ground: []game.AirUnit{aircraft}, coord: coord, baseRange: baseRange, seaplane: aircraft.Seaplane})
	}
	return groups
}

func (s *HeuristicStrategy) reconHeading(snapshot *Snapshot, memory *Memory, origin string) string {
	type candidate struct {
		coord string
		score int
	}
	candidates := []candidate{}
	for _, fleet := range snapshot.Contacts() {
		if fleet.Coord == "" || fleet.ContactLevel == 0 {
			continue
		}
		if fleet.ContactBDAPending {
			candidates = append(candidates, candidate{coord: fleet.Coord, score: 80 + fleet.ContactLevel*6})
		} else if !fleet.ContactConfirmed && fleet.ContactLevel >= 2 {
			candidates = append(candidates, candidate{coord: fleet.Coord, score: 60 + fleet.ContactLevel*6})
		}
	}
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

func (s *HeuristicStrategy) marianasReconHeading(snapshot *Snapshot, memory *Memory, group reconGroup) string {
	focus := s.assignment(group.fleetID).SearchCenter
	if focus == "" {
		if snapshot.Faction() == "A" {
			focus = "1023"
		} else {
			focus = "3074"
		}
	}
	source := group.fleetID
	if source == "" {
		source = group.airfieldID
	}
	offset := memory.ReconOffset + stableSourceOffset(source)
	// 历史马里亚纳美军：守滩头时搜索转向东南的迂回扇区，出击时盯着目标位置。
	if s.marianasHistoricalUSSnapshot(snapshot) && memory.MarianasHistoricalUS != nil {
		switch memory.MarianasHistoricalUS.Posture {
		case "defend":
			focus = marianasUSFlankSearchFocus[offset%len(marianasUSFlankSearchFocus)]
		case "sortie":
			if memory.MarianasHistoricalUS.SortieCoord != "" {
				focus = memory.MarianasHistoricalUS.SortieCoord
			}
		}
	}
	type candidate struct {
		coord string
		score int
	}
	candidates := []candidate{}
	for _, fleet := range snapshot.Contacts() {
		if fleet.Coord == "" || fleet.ContactLevel == 0 {
			continue
		}
		if fleet.ContactBDAPending {
			candidates = append(candidates, candidate{coord: fleet.Coord, score: 85 + fleet.ContactLevel*6 - game.Distance(group.coord, fleet.Coord)})
		} else if !fleet.ContactConfirmed && fleet.ContactLevel >= 2 {
			candidates = append(candidates, candidate{coord: fleet.Coord, score: 65 + fleet.ContactLevel*6 - game.Distance(group.coord, fleet.Coord)})
		}
	}
	for _, contact := range memory.Contacts {
		if contact.Coord == "" || contact.ContactLevel == 0 {
			continue
		}
		stale := snapshot.Turn - contact.LastSeenTurn
		if stale < 2 {
			continue
		}
		coord := estimateContactCoord(contact, snapshot.Turn)
		score := stale*10 + contact.ContactLevel*3 - game.Distance(group.coord, coord) - game.Distance(focus, coord)/2
		candidates = append(candidates, candidate{coord: coord, score: score})
	}
	// 历史马里亚纳美军：大编队从来袭方向压过来而航母没被发现时，顺着方向搜过去，不调动航母；
	// 守滩头时东南扇区本身就是搜索焦点，不再叠加。
	if s.marianasHistoricalUSSnapshot(snapshot) && (memory.MarianasHistoricalUS == nil || memory.MarianasHistoricalUS.Posture != "defend") {
		for _, coord := range marianasUSRaidSearchFocus(snapshot) {
			candidates = append(candidates, candidate{coord: coord, score: 70 - game.Distance(group.coord, coord)})
		}
	}
	if len(candidates) > 0 {
		sort.Slice(candidates, func(i, j int) bool {
			if candidates[i].score != candidates[j].score {
				return candidates[i].score > candidates[j].score
			}
			return candidates[i].coord < candidates[j].coord
		})
		base := headingBetween(group.coord, candidates[offset%len(candidates)].coord)
		return fanHeading(base, offset)
	}
	base := headingBetween(group.coord, focus)
	if base == "" {
		headings := s.profile.SearchHeadings[snapshot.Faction()]
		if len(headings) == 0 {
			return ""
		}
		return headings[offset%len(headings)]
	}
	return fanHeading(base, offset)
}

func stableSourceOffset(id string) int {
	total := 0
	for _, char := range id {
		total += int(char)
	}
	return total
}

func fanHeading(base string, offset int) string {
	directions := []string{"E", "SE", "SW", "W", "NW", "NE"}
	index := -1
	for i, direction := range directions {
		if direction == base {
			index = i
			break
		}
	}
	if index < 0 {
		return base
	}
	spread := []int{0, -1, 1}[offset%3]
	return directions[(index+spread+len(directions))%len(directions)]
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
			if !unit.Withdrawing {
				result[unit.ID] = fleet.FleetID
			}
		}
	}
	return result
}
