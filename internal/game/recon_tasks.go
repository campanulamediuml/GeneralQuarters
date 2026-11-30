package game

import "sort"

func reconTaskID(aircraft *AirUnit) string {
	if aircraft == nil {
		return ""
	}
	if aircraft.TaskKind == string(MissionRecon) && aircraft.TaskID != "" {
		return aircraft.TaskID
	}
	if aircraft.CycleKind == string(MissionRecon) {
		return aircraft.CycleTaskID
	}
	return ""
}

func pruneEmptyReconTasks(state *State) {
	if state == nil {
		return
	}
	used := map[string]bool{}
	for _, aircraft := range state.Aircraft {
		if aircraft == nil {
			continue
		}
		if aircraft.TaskKind == string(MissionRecon) && aircraft.TaskID != "" {
			used[aircraft.TaskID] = true
		}
		if aircraft.OnCycle && aircraft.CycleKind == string(MissionRecon) && aircraft.CycleTaskID != "" {
			used[aircraft.CycleTaskID] = true
		}
	}
	for id := range state.ReconTasks {
		if !used[id] {
			delete(state.ReconTasks, id)
		}
	}
	for id := range state.RetiredReconTasks {
		if !used[id] {
			delete(state.RetiredReconTasks, id)
		}
	}
}

func ensureReconTaskTemplates(state *State) {
	if state == nil {
		return
	}
	pruneEmptyReconTasks(state)
	if !state.ServiceWindowOpen() {
		return
	}
	if state.ReconTasks == nil {
		state.ReconTasks = map[string]*ReconTaskTemplate{}
	}
	for _, id := range sortedAirUnitIDs(*state) {
		aircraft := state.Aircraft[id]
		taskID := reconTaskID(aircraft)
		if taskID == "" || state.RetiredReconTasks[taskID] || state.ReconTasks[taskID] != nil {
			continue
		}
		carrier := state.Units[aircraft.CarrierID]
		if carrier == nil {
			continue
		}
		heading, sector, radius := aircraft.Heading, aircraft.SectorWidth, aircraft.ReconRadius
		if aircraft.TaskKind != string(MissionRecon) {
			heading, sector = aircraft.CycleHeading, aircraft.CycleSector
		}
		if !ValidReconHeading(heading) {
			heading = "W"
		}
		if sector != 120 {
			sector = 60
		}
		lane := aircraft.TaskLane
		if lane < 1 || lane > taskLaneCount {
			lane = len(reconTemplatesForFleet(state, FleetKey(carrier))) + 1
			if lane > taskLaneCount {
				lane = taskLaneCount
			}
		}
		state.ReconTasks[taskID] = &ReconTaskTemplate{
			ID: taskID, Faction: aircraft.Faction, FleetID: FleetKey(carrier),
			Heading: heading, SectorWidth: sector, ReconRadius: radius,
			Priority: aircraft.Priority, Lane: lane,
		}
	}
}

func sortedReconTaskTemplates(state *State) []*ReconTaskTemplate {
	ids := make([]string, 0, len(state.ReconTasks))
	for id := range state.ReconTasks {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	templates := make([]*ReconTaskTemplate, 0, len(ids))
	for _, id := range ids {
		if template := state.ReconTasks[id]; template != nil {
			templates = append(templates, template)
		}
	}
	return templates
}

func reconTemplatesForFleet(state *State, fleetID string) []*ReconTaskTemplate {
	templates := []*ReconTaskTemplate{}
	for _, template := range sortedReconTaskTemplates(state) {
		if template.FleetID == fleetID && !state.RetiredReconTasks[template.ID] {
			templates = append(templates, template)
		}
	}
	sort.SliceStable(templates, func(i, j int) bool {
		if templates[i].Lane == templates[j].Lane {
			return templates[i].ID < templates[j].ID
		}
		return templates[i].Lane < templates[j].Lane
	})
	return templates
}

func syncReconTaskTemplate(state *State, aircraft *AirUnit) {
	if state == nil || aircraft == nil || aircraft.TaskKind != string(MissionRecon) || aircraft.TaskID == "" {
		return
	}
	carrier := state.Units[aircraft.CarrierID]
	if carrier == nil {
		return
	}
	if state.ReconTasks == nil {
		state.ReconTasks = map[string]*ReconTaskTemplate{}
	}
	template := state.ReconTasks[aircraft.TaskID]
	if template == nil {
		template = &ReconTaskTemplate{ID: aircraft.TaskID}
		state.ReconTasks[aircraft.TaskID] = template
	}
	template.Faction = aircraft.Faction
	template.FleetID = FleetKey(carrier)
	template.Heading = aircraft.Heading
	template.SectorWidth = aircraft.SectorWidth
	template.ReconRadius = aircraft.ReconRadius
	template.Priority = aircraft.Priority
	template.Lane = aircraft.TaskLane
	delete(state.RetiredReconTasks, aircraft.TaskID)
}

func cloneReconTaskToFleet(state *State, source *ReconTaskTemplate, fleetID string) *ReconTaskTemplate {
	copy := *source
	copy.ID = newFlightTag(state)
	copy.FleetID = fleetID
	if state.ReconTasks == nil {
		state.ReconTasks = map[string]*ReconTaskTemplate{}
	}
	state.ReconTasks[copy.ID] = &copy
	return &copy
}

func fleetHasAviationShip(state State, fleetID string) bool {
	for _, unit := range state.Units {
		if unit != nil && FleetKey(unit) == fleetID && unit.Card.HangarCapacity > 0 {
			return true
		}
	}
	return false
}

func splitFleetReconTasks(state *State, oldFleetID, newFleetID string) {
	defer pruneEmptyReconTasks(state)
	templates := reconTemplatesForFleet(state, oldFleetID)
	if len(templates) == 0 {
		return
	}
	if !fleetHasAviationShip(*state, oldFleetID) {
		for _, template := range templates {
			template.FleetID = newFleetID
		}
		return
	}
	for _, template := range templates {
		cloneReconTaskToFleet(state, template, newFleetID)
	}
}

func normalizeFleetReconLanes(state *State, fleetID string) {
	for index, template := range reconTemplatesForFleet(state, fleetID) {
		template.Lane = index + 1
		for _, aircraft := range state.Aircraft {
			if aircraft.TaskID == template.ID || aircraft.CycleTaskID == template.ID {
				aircraft.TaskLane = template.Lane
			}
		}
	}
}

func retireReconTask(state *State, taskID string) {
	if taskID == "" {
		return
	}
	if state.RetiredReconTasks == nil {
		state.RetiredReconTasks = map[string]bool{}
	}
	state.RetiredReconTasks[taskID] = true
	delete(state.ReconTasks, taskID)
}

func limitFleetReconTasks(state *State, fleetID string) {
	templates := reconTemplatesForFleet(state, fleetID)
	if len(templates) <= taskLaneCount {
		normalizeFleetReconLanes(state, fleetID)
		return
	}
	// 先按 ID 固定输入顺序，再用对局 RNG 洗牌，保证相同存档和种子可以重放。
	sort.Slice(templates, func(i, j int) bool { return templates[i].ID < templates[j].ID })
	for index := len(templates) - 1; index > 0; index-- {
		other := int(nextUint64(&state.RNGState) % uint64(index+1))
		templates[index], templates[other] = templates[other], templates[index]
	}
	for index, template := range templates {
		if index >= taskLaneCount {
			retireReconTask(state, template.ID)
		}
	}
	normalizeFleetReconLanes(state, fleetID)
	for _, id := range sortedAirUnitIDs(*state) {
		aircraft := state.Aircraft[id]
		if state.RetiredReconTasks[reconTaskID(aircraft)] && !airborne(aircraft) {
			joinRandomFleetReconTask(state, aircraft, state.Units[aircraft.CarrierID])
		}
	}
}

func mergeFleetReconTasks(state *State, sourceFleetIDs []string, targetFleetID string) {
	defer pruneEmptyReconTasks(state)
	seen := map[string]bool{}
	for _, fleetID := range sourceFleetIDs {
		if seen[fleetID] {
			continue
		}
		seen[fleetID] = true
		for _, template := range reconTemplatesForFleet(state, fleetID) {
			template.FleetID = targetFleetID
		}
	}
	limitFleetReconTasks(state, targetFleetID)
}

func reorganizeFleetReconTasks(state *State, sourceFleetIDs, targetFleetIDs []string) {
	defer pruneEmptyReconTasks(state)
	if len(targetFleetIDs) == 0 {
		return
	}
	if len(targetFleetIDs) == 1 {
		mergeFleetReconTasks(state, sourceFleetIDs, targetFleetIDs[0])
		return
	}
	if len(sourceFleetIDs) == 1 {
		sourceID := sourceFleetIDs[0]
		templates := reconTemplatesForFleet(state, sourceID)
		primary := targetFleetIDs[0]
		for _, targetID := range targetFleetIDs {
			if targetID == sourceID {
				primary = sourceID
			}
		}
		for _, template := range templates {
			template.FleetID = primary
		}
		for _, targetID := range targetFleetIDs {
			if targetID == primary {
				continue
			}
			for _, template := range templates {
				cloneReconTaskToFleet(state, template, targetID)
			}
		}
		for _, targetID := range targetFleetIDs {
			limitFleetReconTasks(state, targetID)
		}
		return
	}

	// 多支来源舰队同时拆成多队：每支目标舰队都得到全部模板的副本，再各自随机保留两个。
	catalog := []*ReconTaskTemplate{}
	seen := map[string]bool{}
	for _, sourceID := range sourceFleetIDs {
		for _, template := range reconTemplatesForFleet(state, sourceID) {
			if seen[template.ID] {
				continue
			}
			seen[template.ID] = true
			copy := *template
			catalog = append(catalog, &copy)
		}
	}
	for taskID := range seen {
		retireReconTask(state, taskID)
	}
	for _, targetID := range targetFleetIDs {
		for _, template := range catalog {
			cloneReconTaskToFleet(state, template, targetID)
		}
		limitFleetReconTasks(state, targetID)
	}
	for _, id := range sortedAirUnitIDs(*state) {
		aircraft := state.Aircraft[id]
		if state.RetiredReconTasks[reconTaskID(aircraft)] && !airborne(aircraft) {
			joinRandomFleetReconTask(state, aircraft, state.Units[aircraft.CarrierID])
		}
	}
}

func joinRandomFleetReconTask(state *State, aircraft *AirUnit, carrier *Unit) bool {
	return joinFleetReconTask(state, aircraft, carrier, false)
}

func joinMatchingFleetReconTask(state *State, aircraft *AirUnit, carrier *Unit) bool {
	return joinFleetReconTask(state, aircraft, carrier, true)
}

func joinFleetReconTask(state *State, aircraft *AirUnit, carrier *Unit, matchSource bool) bool {
	if state == nil || aircraft == nil || carrier == nil {
		return false
	}
	templates := reconTemplatesForFleet(state, FleetKey(carrier))
	oldTaskID := reconTaskID(aircraft)
	if len(templates) == 0 && matchSource {
		// 拆分后原飞机仍在原任务中，本分队不预先保留空模板；飞机返航加入时再创建本地任务。
		if source := state.ReconTasks[oldTaskID]; source != nil {
			created := cloneReconTaskToFleet(state, source, FleetKey(carrier))
			created.Lane = 1
			templates = []*ReconTaskTemplate{created}
		}
	}
	if len(templates) == 0 {
		return false
	}
	targetIndex := 0
	if matchSource {
		if source := state.ReconTasks[oldTaskID]; source != nil {
			matching := []*ReconTaskTemplate{}
			for _, template := range templates {
				if template.Heading == source.Heading && template.SectorWidth == source.SectorWidth {
					matching = append(matching, template)
				}
			}
			if len(matching) > 0 {
				templates = matching
			}
		}
	} else {
		targetIndex = int(nextUint64(&state.RNGState) % uint64(len(templates)))
	}
	target := templates[targetIndex]
	aircraft.TaskID = target.ID
	aircraft.TaskKind = string(MissionRecon)
	aircraft.TaskLane = target.Lane
	aircraft.Priority = target.Priority
	aircraft.Heading = target.Heading
	aircraft.SectorWidth = target.SectorWidth
	aircraft.ReconRadius = target.ReconRadius
	aircraft.CycleKind = string(MissionRecon)
	aircraft.CycleTaskID = target.ID
	aircraft.CycleHeading = target.Heading
	aircraft.CycleSector = target.SectorWidth
	aircraft.CycleTarget = ""
	aircraft.CyclePatrol = ""
	aircraft.OnCycle = true
	aircraft.CycleOptOut = false
	if oldTaskID != "" && oldTaskID != target.ID {
		used := false
		for _, other := range state.Aircraft {
			if other.TaskID == oldTaskID || other.CycleTaskID == oldTaskID {
				used = true
				break
			}
		}
		if !used {
			delete(state.RetiredReconTasks, oldTaskID)
		}
	}
	return true
}

func reconTaskNeedsLocalJoin(state *State, aircraft *AirUnit, carrier *Unit) bool {
	if state == nil || aircraft == nil || carrier == nil {
		return false
	}
	taskID := reconTaskID(aircraft)
	if taskID == "" {
		return false
	}
	if state.RetiredReconTasks[taskID] {
		return true
	}
	template := state.ReconTasks[taskID]
	return template != nil && template.FleetID != FleetKey(carrier)
}
