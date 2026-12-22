package gqcli

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"generalquarters/internal/game"
)

type entityMap map[string]map[string]any

type normalizedSnapshot struct {
	faction   string
	turn      int
	deckCycle bool

	mapDef       game.MapDefinition
	weatherCells string
	wind         game.WindView

	mineFleet        entityMap
	mineFleetBrief   entityMap
	mineUnit         entityMap
	mineUnitBrief    entityMap
	mineAir          entityMap
	mineAirBrief     entityMap
	mineMission      entityMap
	mineMissionBrief entityMap
	mineBase         entityMap
	mineBaseBrief    entityMap

	enemyFleet      entityMap
	enemyFleetBrief entityMap
	enemyAir        entityMap
	enemyBase       entityMap
	enemyBaseBrief  entityMap

	aircombat entityMap
	airstrike entityMap
	eventLog  []map[string]any

	aircraftMission map[string]string
}

func normalizeSnapshot(snapshot map[string]json.RawMessage) (*normalizedSnapshot, error) {
	n := &normalizedSnapshot{
		mineFleet: entityMap{}, mineFleetBrief: entityMap{},
		mineUnit: entityMap{}, mineUnitBrief: entityMap{},
		mineAir: entityMap{}, mineAirBrief: entityMap{},
		mineMission: entityMap{}, mineMissionBrief: entityMap{},
		mineBase: entityMap{}, mineBaseBrief: entityMap{},
		enemyFleet: entityMap{}, enemyFleetBrief: entityMap{},
		enemyAir: entityMap{}, enemyBase: entityMap{}, enemyBaseBrief: entityMap{},
		aircombat: entityMap{}, airstrike: entityMap{}, eventLog: []map[string]any{},
		aircraftMission: map[string]string{},
	}
	var you Player
	decodeSnapshot(snapshot, "you", &you)
	n.faction = you.Faction
	decodeSnapshot(snapshot, "turn", &n.turn)
	decodeSnapshot(snapshot, "map", &n.mapDef)
	decodeSnapshot(snapshot, "weather_cells", &n.weatherCells)
	decodeSnapshot(snapshot, "wind", &n.wind)

	var fleets []game.FleetGroup
	if err := decodeSnapshot(snapshot, "fleets", &fleets); err != nil {
		return nil, fmt.Errorf("解析舰队视图：%w", err)
	}
	var units []game.Unit
	if err := decodeSnapshot(snapshot, "units", &units); err != nil {
		return nil, fmt.Errorf("解析舰船视图：%w", err)
	}
	for _, unit := range units {
		if unit.Faction == n.faction {
			n.addMineUnit(unit)
		}
	}
	for _, fleet := range fleets {
		id := fleetIdentity(fleet)
		if id == "" {
			continue
		}
		if fleet.Faction == n.faction {
			entity := fleetEntity(fleet)
			memberIDs := make([]string, 0, len(fleet.Members))
			for _, unit := range fleet.Members {
				if unit.ID == "" {
					continue
				}
				memberIDs = append(memberIDs, unit.ID)
				if unit.FleetID == "" {
					unit.FleetID = id
					unit.FleetName = fleet.FleetName
				}
				n.addMineUnit(unit)
			}
			sort.Strings(memberIDs)
			entity["member_ids"] = memberIDs
			entity["mission_ids"] = []string{}
			n.mineFleet[id] = entity
			n.mineFleetBrief[id] = cloneEntity(entity)
			continue
		}
		members := entityMap{}
		for _, unit := range fleet.Members {
			if unit.ID != "" {
				members[unit.ID] = observedUnitEntity(unit)
			}
		}
		entity := fleetEntity(fleet)
		entity["members"] = members
		if damage := observedDamageSummary(fleet); len(damage) > 0 {
			entity["observed_damage_report"] = damage
		}
		n.enemyFleet[id] = entity
		brief := cloneEntity(entity)
		delete(brief, "members")
		n.enemyFleetBrief[id] = brief
	}

	for _, fleetWind := range n.wind.Fleets {
		fleet := n.mineFleet[fleetWind.FleetID]
		if fleet == nil {
			continue
		}
		fleet["wind_direction"] = fleetWind.Direction
		fleet["wind_relation"] = fleetWind.Relation
		fleet["wind_relation_label"] = windRelationLabel(fleetWind.Relation)
		fleet["deck_modifier"] = fleetWind.DeckModifier
		fleet["stop_penalty"] = fleetWind.StopPenalty
		fleet["heading_changed"] = fleetWind.Changed
		fleet["moved"] = fleetWind.Moved
		fleet["wind_points"] = fleetWind.WindPoints
		fleet["underway"] = fleetWind.Underway
		n.mineFleetBrief[fleetWind.FleetID] = cloneEntity(fleet)
	}

	var aviation game.AviationView
	if err := decodeSnapshot(snapshot, "aviation", &aviation); err != nil {
		return nil, fmt.Errorf("解析舰载航空视图：%w", err)
	}
	n.deckCycle = aviation.DeckCycle
	var groundTasks []game.AirTask
	if err := decodeSnapshot(snapshot, "ground_tasks", &groundTasks); err != nil {
		return nil, fmt.Errorf("解析机场任务视图：%w", err)
	}
	var groundAircraft []game.AirUnit
	if err := decodeSnapshot(snapshot, "ground_aircraft", &groundAircraft); err != nil {
		return nil, fmt.Errorf("解析机场算子视图：%w", err)
	}
	for _, carrier := range aviation.Carriers {
		for _, aircraft := range carrier.Aircraft {
			n.addMineAir(aircraft, false)
		}
	}
	for _, queue := range aviation.LandingQueues {
		for _, aircraft := range queue.Aircraft {
			n.addMineAir(aircraft, false)
		}
	}
	for _, aircraft := range groundAircraft {
		n.addMineAir(aircraft, true)
	}
	for _, task := range aviation.Tasks {
		n.addMineTask(task, false)
	}
	for _, task := range groundTasks {
		n.addMineTask(task, true)
	}

	for _, carrier := range aviation.Carriers {
		unit := n.mineUnit[carrier.UnitID]
		if unit == nil {
			continue
		}
		carrierMap := genericEntity(carrier)
		for _, key := range []string{"hangar_used", "hangar_capacity", "deck_length", "deck_capacity", "deck_used", "launch_used", "operation", "blocked_reason", "prevented_by", "elevators"} {
			if value, ok := carrierMap[key]; ok {
				unit[key] = value
			}
		}
		n.mineUnitBrief[carrier.UnitID] = mineUnitBrief(unit)
	}

	for id, fleet := range n.mineFleet {
		missionIDs := []string{}
		for _, task := range aviation.Tasks {
			if !task.Retired && taskBelongsToFleet(task, fleetGroupByID(fleets, id)) {
				missionIDs = append(missionIDs, task.ID)
			}
		}
		sort.Strings(missionIDs)
		fleet["mission_ids"] = missionIDs
		n.mineFleetBrief[id] = cloneEntity(fleet)
	}

	var groundAir []game.AirfieldAirStatus
	decodeSnapshot(snapshot, "ground_air", &groundAir)
	groundStatus := map[string]game.AirfieldAirStatus{}
	for _, status := range groundAir {
		groundStatus[status.UnitID] = status
		for _, aircraft := range status.Aircraft {
			if _, exists := n.mineAir[aircraft.ID]; !exists && status.Faction == n.faction {
				n.addMineAir(game.AirUnit{AircraftState: aircraft.AircraftState, CarrierID: aircraft.AirfieldID}, true)
			}
		}
	}
	var airfields []game.Airfield
	if err := decodeSnapshot(snapshot, "airfields", &airfields); err != nil {
		return nil, fmt.Errorf("解析基地视图：%w", err)
	}
	for _, airfield := range airfields {
		if airfield.ID == "" {
			continue
		}
		entity := genericEntity(airfield)
		delete(entity, "picture")
		delete(entity, "runway_operations")
		aircraftIDs := []string{}
		for id, aircraft := range n.mineAir {
			if aircraft["base_id"] == airfield.ID {
				aircraftIDs = append(aircraftIDs, id)
			}
		}
		sort.Strings(aircraftIDs)
		entity["aircraft_ids"] = aircraftIDs
		if airfield.Faction == n.faction {
			if status, ok := groundStatus[airfield.ID]; ok {
				statusMap := genericEntity(status)
				for _, key := range []string{"hangar_used", "hangar_capacity", "enemy_supplies", "supplies", "supply_damage", "max_runways"} {
					if value, exists := statusMap[key]; exists {
						entity[key] = value
					}
				}
			}
			n.mineBase[airfield.ID] = entity
			n.mineBaseBrief[airfield.ID] = baseBrief(entity)
		} else {
			n.enemyBase[airfield.ID] = entity
			n.enemyBaseBrief[airfield.ID] = baseBrief(entity)
		}
	}

	var enemyAir []game.AirContact
	decodeSnapshot(snapshot, "enemy_air", &enemyAir)
	for _, contact := range enemyAir {
		if contact.TaskID == "" {
			continue
		}
		entity := genericEntity(contact)
		entity["id"] = contact.TaskID
		delete(entity, "task_id")
		delete(entity, "pictures")
		delete(entity, "count")
		n.enemyAir[contact.TaskID] = entity
	}

	var reports []game.AirCombatReport
	if err := decodeSnapshot(snapshot, "air_combats", &reports); err != nil {
		return nil, fmt.Errorf("解析航空战斗视图：%w", err)
	}
	for _, report := range reports {
		if report.ID == "" {
			continue
		}
		if isAirstrikeReport(report) {
			n.airstrike[report.ID] = n.combatEvent(report, true)
		} else {
			n.aircombat[report.ID] = n.combatEvent(report, false)
		}
	}
	var events []Event
	decodeSnapshot(snapshot, "events", &events)
	for _, event := range events {
		if quietEvent(event.Type) {
			continue
		}
		n.eventLog = append(n.eventLog, map[string]any{
			"id": event.ID, "turn": event.Turn, "sequence": event.Sequence,
			"type": event.Type, "text": event.Text,
		})
	}
	return n, nil
}

func decodeSnapshot(snapshot map[string]json.RawMessage, key string, target any) error {
	raw := snapshot[key]
	if len(raw) == 0 {
		return nil
	}
	return json.Unmarshal(raw, target)
}

func genericEntity(value any) map[string]any {
	data, err := json.Marshal(value)
	if err != nil {
		return map[string]any{}
	}
	entity := map[string]any{}
	if json.Unmarshal(data, &entity) != nil {
		return map[string]any{}
	}
	return entity
}

func cloneEntity(entity map[string]any) map[string]any {
	clone := make(map[string]any, len(entity))
	for key, value := range entity {
		clone[key] = value
	}
	return clone
}

func pickEntity(entity map[string]any, keys ...string) map[string]any {
	result := map[string]any{}
	for _, key := range keys {
		if value, ok := entity[key]; ok {
			result[key] = value
		}
	}
	return result
}

func fleetIdentity(fleet game.FleetGroup) string {
	if fleet.FleetID != "" {
		return fleet.FleetID
	}
	return fleet.ID
}

func fleetGroupByID(fleets []game.FleetGroup, id string) game.FleetGroup {
	for _, fleet := range fleets {
		if fleetIdentity(fleet) == id {
			return fleet
		}
	}
	return game.FleetGroup{}
}

func fleetEntity(fleet game.FleetGroup) map[string]any {
	id := fleetIdentity(fleet)
	return map[string]any{
		"id": id, "fleet_name": fleet.FleetName, "faction": fleet.Faction,
		"coord": fleet.Coord, "heading": fleet.Heading, "count": fleet.Count,
		"strength": fleet.Strength, "max_strength": fleet.MaxStrength,
		"move_cooldown": fleet.MoveCooldown, "move_interval": fleet.MoveInterval,
		"move_knots": fleet.MoveKnots, "underway": fleet.Underway,
		"confusion": fleet.Confusion, "withdrawing": fleet.Withdrawing,
		"destination": fleet.Destination, "engagement": fleet.Engagement,
		"effective_heavy_aa": fleet.EffectiveHeavyAA,
		"contact_level":      fleet.ContactLevel, "contact_stale_turns": fleet.ContactStaleTurns,
		"contact_size": fleet.ContactSize, "contact_capitals": fleet.ContactCapitals,
		"contact_confirmed": fleet.ContactConfirmed, "contact_bda_pending": fleet.ContactBDAPending,
		"contact_observed_turn": fleet.ContactObservedTurn, "legal_moves": fleet.LegalMoves,
	}
}

func (n *normalizedSnapshot) addMineUnit(unit game.Unit) {
	if unit.ID == "" {
		return
	}
	entity := genericEntity(unit)
	n.mineUnit[unit.ID] = entity
	n.mineUnitBrief[unit.ID] = mineUnitBrief(entity)
}

func mineUnitBrief(entity map[string]any) map[string]any {
	return pickEntity(entity,
		"id", "fleet_id", "fleet_name", "name", "type", "coord", "heading",
		"strength", "max_strength", "effective_speed", "move_cooldown", "withdrawing",
		"destination", "engagement", "damage", "operation", "blocked_reason",
		"hangar_used", "hangar_capacity", "deck_length", "deck_used", "launch_used",
	)
}

func observedUnitEntity(unit game.Unit) map[string]any {
	return map[string]any{
		"id": unit.ID, "fleet_id": unit.FleetID, "name": unit.Name, "type": unit.Type,
		"coord": unit.Coord, "observed_damage": unit.ObservedDamage,
		"damage_masked": unit.DamageMasked, "observed_tags": unit.ClaimedTags,
		"observed_hits": unit.ClaimedHits,
	}
}

func observedDamageSummary(fleet game.FleetGroup) []string {
	names := map[string]string{"small_fire": "小型火灾", "burning": "起火燃烧", "ammo_explosion": "弹药库爆炸", "tilt": "进水倾斜", "deck_destroyed": "甲板摧毁（瘫痪）"}
	out := []string{}
	for _, member := range fleet.Members {
		parts := []string{}
		if member.ClaimedHits > 0 {
			parts = append(parts, fmt.Sprintf("命中×%d", member.ClaimedHits))
		}
		for _, tag := range member.ClaimedTags {
			parts = append(parts, names[tag])
		}
		if len(parts) > 0 {
			out = append(out, fmt.Sprintf("%s（%s）：%s", member.Name, member.Type, strings.Join(parts, "、")))
		}
	}
	return out
}

func (n *normalizedSnapshot) addMineAir(aircraft game.AirUnit, ground bool) {
	if aircraft.ID == "" {
		return
	}
	entity := genericEntity(aircraft)
	entity["mission_id"] = aircraft.TaskID
	delete(entity, "task_id")
	for _, key := range []string{"picture", "picture_mode", "speed_acc", "speed_turn", "speed_steps", "loss_cause", "night_warned", "warned_intercept"} {
		delete(entity, key)
	}
	if ground {
		entity["base_id"] = aircraft.CarrierID
		delete(entity, "carrier_id")
	}
	n.mineAir[aircraft.ID] = entity
	n.mineAirBrief[aircraft.ID] = pickEntity(entity,
		"id", "model", "kind", "skill", "status", "strength", "carrier_id", "base_id", "mission_id",
		"coord", "origin_coord", "target_coord", "target_fleet_id", "loadout", "loadout_label",
		"remaining_range", "max_range", "air_combat", "anti_ship", "anti_ground",
		"returning", "damaged", "maintenance", "on_cycle", "ammo_out", "cannot_land",
	)
	if aircraft.TaskID != "" {
		n.aircraftMission[aircraft.ID] = aircraft.TaskID
	}
}

func (n *normalizedSnapshot) addMineTask(task game.AirTask, ground bool) {
	if task.ID == "" {
		return
	}
	for _, aircraft := range task.Aircraft {
		n.addMineAir(aircraft, ground)
		n.aircraftMission[aircraft.ID] = task.ID
	}
	aircraftIDs := append([]string(nil), task.AircraftIDs...)
	if len(aircraftIDs) == 0 {
		for _, aircraft := range task.Aircraft {
			aircraftIDs = append(aircraftIDs, aircraft.ID)
		}
	}
	sort.Strings(aircraftIDs)
	for _, id := range aircraftIDs {
		n.aircraftMission[id] = task.ID
	}
	entity := map[string]any{
		"id": task.ID, "kind": task.Kind, "phase": task.Phase, "name": task.Name,
		"carrier_id": task.CarrierID, "carrier_ids": task.CarrierIDs, "fleet_id": task.FleetID,
		"aircraft_ids": aircraftIDs, "aircraft_count": len(aircraftIDs), "airborne_count": task.AirborneCount,
		"origin_coord": task.OriginCoord, "current_coord": task.CurrentCoord, "target_coord": task.TargetCoord,
		"priority": task.Priority, "staged": task.Staged, "disperse": task.Disperse,
		"returning": task.Returning, "retired": task.Retired, "cycle": taskCycle(task),
		"heading": task.Heading, "sector_width": task.SectorWidth,
		"recon_radius": task.ReconRadius, "recon_distance": task.ReconDistance,
		"tracking_fleet_id": task.TrackingFleetID, "cannot_land": task.CannotLand,
		"return_turns": task.ReturnTurns, "turns_to_dark": task.TurnsToDark,
		"night_margin": task.NightMargin, "turns_to_target": task.TurnsToTarget,
		"turns_to_landed": task.TurnsToLanded, "eta_target": task.ETATarget,
		"eta_landed": task.ETALanded, "night_safe": task.NightSafe, "lands_at_night": task.LandsAtNight,
		"wind_kts": task.WindKts, "wind_label": task.WindLabel, "ground_kts": task.GroundKts,
		"contacts": missionContacts(task, n.turn),
	}
	if ground {
		baseID := task.CarrierID
		if baseID == "" && len(task.Aircraft) > 0 {
			baseID = task.Aircraft[0].CarrierID
		}
		entity["base_id"] = baseID
		delete(entity, "carrier_id")
	}
	sectors := []map[string]any{}
	for _, sector := range task.ReconSectors {
		sectors = append(sectors, map[string]any{
			"aircraft_id": sector.AircraftID, "status": sector.Status,
			"origin_coord": sector.OriginCoord, "current_coord": sector.CurrentCoord,
			"heading": sector.Heading, "sector_width": sector.SectorWidth,
			"recon_radius": sector.ReconRadius, "recon_distance": sector.ReconDistance,
			"returning": sector.Returning, "tracking_fleet_id": sector.TrackingFleetID,
			"cannot_land": sector.CannotLand,
		})
	}
	entity["recon_sectors"] = sectors
	n.mineMission[task.ID] = entity
	brief := cloneEntity(entity)
	delete(brief, "carrier_ids")
	delete(brief, "recon_sectors")
	n.mineMissionBrief[task.ID] = brief
}

func missionContacts(task game.AirTask, turn int) map[string]any {
	contacts := map[string]any{}
	add := func(id string) {
		if id != "" {
			contacts[id] = map[string]any{"kind": "fleet", "relation": "tracking", "observed_turn": turn}
		}
	}
	add(task.TrackingFleetID)
	for _, sector := range task.ReconSectors {
		add(sector.TrackingFleetID)
	}
	return contacts
}

func baseBrief(entity map[string]any) map[string]any {
	return pickEntity(entity,
		"id", "name", "coord", "type", "runways", "max_runways", "strength", "max_strength",
		"hangar_used", "hangar_capacity", "ops_remaining", "contact_level", "observed_turn",
		"stale_turns", "bda_pending", "supplies", "enemy_supplies", "aircraft_ids",
	)
}

func isAirstrikeReport(report game.AirCombatReport) bool {
	return report.Target != "" || report.BombAttempts > 0 || report.StrafeAttempts > 0 || report.SupplyStrike
}

func (n *normalizedSnapshot) combatEvent(report game.AirCombatReport, strike bool) map[string]any {
	ownAttacker := report.AttackerFaction == n.faction
	var before, destroyed, damaged, withdrawn int
	var enemyDestroyed int
	var ownBand, enemyBand string
	if ownAttacker {
		before, destroyed = report.AttackerCount, report.AttackerLosses
		damaged, withdrawn = report.AttackerDamaged, report.AttackerWithdrawn
		enemyDestroyed, enemyBand = report.DefenderLosses, report.DefenderSizeBand
		ownBand = report.AttackerSizeBand
	} else {
		before, destroyed = report.DefenderCount, report.DefenderLosses
		damaged, withdrawn = report.DefenderDamaged, report.DefenderWithdrawn
		enemyDestroyed, enemyBand = report.AttackerLosses, report.AttackerSizeBand
		ownBand = report.DefenderSizeBand
	}
	mine := map[string]any{}
	if before > 0 || destroyed > 0 {
		mine["aircraft"] = ownAircraftResult(before, destroyed, damaged, withdrawn)
	}
	enemy := map[string]any{}
	if enemyBand != "" || enemyDestroyed > 0 {
		enemy["aircraft"] = map[string]any{"size_band": enemyBand, "destroyed": enemyDestroyed}
	}
	event := map[string]any{
		"id": report.ID, "engagement_id": report.ID, "turn": report.Turn, "coord": report.Coord,
		"result": map[string]any{"mine": mine, "enemy": enemy},
	}
	if ownBand != "" {
		event["own_size_band"] = ownBand
	}
	if missionID := n.reportMissionID(report); missionID != "" {
		event["mission_id"] = missionID
	}
	if targetID := n.reportTargetFleetID(report); targetID != "" {
		event["target_id"] = targetID
	}
	if report.Summary != "" {
		event["summary"] = report.Summary
	}
	if !strike {
		return event
	}
	if report.DefenderCount > 0 || report.DefenderSizeBand != "" {
		event["aircombat"] = map[string]any{"occurred": true}
	}
	targets := n.reportTargets(report, ownAttacker)
	if len(targets) > 0 || report.StrikeHits > 0 || report.ShipsHit > 0 {
		ships := map[string]any{"hits": report.StrikeHits}
		if report.ShipsHit > 0 {
			ships["ships_hit"] = report.ShipsHit
		}
		if report.DamageHits > 0 {
			ships["damage_hits"] = report.DamageHits
		}
		if len(targets) > 0 {
			ships["targets"] = targets
		}
		if ownAttacker {
			enemy["ships"] = ships
		} else {
			mine["ships"] = ships
		}
	}
	if report.Target == string(game.StrikeTargetAir) || report.AirfieldHit > 0 || report.SupplyStrike {
		base := map[string]any{"hits": report.AirfieldHit}
		if report.GroundLoss > 0 {
			base["aircraft_destroyed"] = report.GroundLoss
		}
		if report.GroundDamaged > 0 && !ownAttacker {
			base["aircraft_damaged"] = report.GroundDamaged
		}
		if !ownAttacker {
			base["runway_hits"] = report.AirfieldRunwayHits
			base["before"] = report.AirfieldBefore
			base["after"] = report.AirfieldAfter
			base["runways_before"] = report.AirfieldRunwaysBefore
			base["runways_after"] = report.AirfieldRunwaysAfter
		}
		if report.SupplyStrike {
			base["supplies_destroyed"] = report.SupplyLosses
			if !ownAttacker {
				base["supplies_before"] = report.SupplyBefore
				base["supplies_after"] = report.SupplyAfter
			}
		}
		if ownAttacker {
			enemy["base"] = base
		} else {
			mine["base"] = base
		}
	}
	return event
}

func ownAircraftResult(before, destroyed, damaged, withdrawn int) map[string]any {
	remaining := before - destroyed
	if remaining < 0 {
		remaining = 0
	}
	return map[string]any{
		"before": before, "destroyed": destroyed, "damaged": damaged,
		"disengaged": withdrawn, "remaining": remaining,
	}
}

func (n *normalizedSnapshot) reportMissionID(report game.AirCombatReport) string {
	for _, allocation := range report.TargetAllocations {
		if id := n.aircraftMission[allocation.Attacker]; id != "" {
			return id
		}
	}
	for _, bomber := range report.Bombers {
		if id := n.aircraftMission[bomber.Attacker]; id != "" {
			return id
		}
	}
	return ""
}

func (n *normalizedSnapshot) reportTargetFleetID(report game.AirCombatReport) string {
	shipIDs := map[string]bool{}
	for _, allocation := range report.TargetAllocations {
		shipIDs[allocation.ShipID] = true
	}
	for _, ship := range report.Ships {
		shipIDs[ship.ID] = true
	}
	for id, unit := range n.mineUnit {
		if shipIDs[id] {
			return stringValue(unit["fleet_id"])
		}
	}
	for fleetID, fleet := range n.enemyFleet {
		members, _ := fleet["members"].(map[string]map[string]any)
		if genericMembers, ok := fleet["members"].(entityMap); ok {
			members = genericMembers
		}
		for id := range members {
			if shipIDs[id] {
				return fleetID
			}
		}
	}
	return ""
}

func (n *normalizedSnapshot) reportTargets(report game.AirCombatReport, ownAttacker bool) entityMap {
	targets := entityMap{}
	cards := map[string]game.AirShipCard{}
	for _, card := range report.Ships {
		cards[card.ID] = card
	}
	for _, allocation := range report.TargetAllocations {
		if allocation.ShipID == "" {
			continue
		}
		target := targets[allocation.ShipID]
		if target == nil {
			target = map[string]any{"id": allocation.ShipID, "name": allocation.ShipName, "hits": 0}
			if card, ok := cards[allocation.ShipID]; ok {
				target["name"] = card.Name
				target["type"] = card.Type
				target["before_strength"] = card.Strength
			}
			targets[allocation.ShipID] = target
		}
		target["hits"] = intValue(target["hits"]) + allocation.Hits
	}
	for id, target := range targets {
		if ownAttacker {
			delete(target, "before_strength")
			if observed, ok := n.observedEnemyUnit(id); ok {
				target["observed_damage"] = observed["observed_damage"]
				target["observed_tags"] = observed["observed_tags"]
			}
			continue
		}
		if unit, ok := n.mineUnit[id]; ok {
			target["after_strength"] = unit["strength"]
			target["sunk"] = false
		} else {
			target["after_strength"] = 0
			target["sunk"] = true
		}
	}
	return targets
}

func (n *normalizedSnapshot) observedEnemyUnit(id string) (map[string]any, bool) {
	for _, fleet := range n.enemyFleet {
		switch members := fleet["members"].(type) {
		case entityMap:
			if unit := members[id]; unit != nil {
				return unit, true
			}
		case map[string]map[string]any:
			if unit := members[id]; unit != nil {
				return unit, true
			}
		}
	}
	return nil, false
}

func stringValue(value any) string {
	text, _ := value.(string)
	return text
}

func intValue(value any) int {
	switch number := value.(type) {
	case int:
		return number
	case int64:
		return int(number)
	case float64:
		return int(number)
	default:
		return 0
	}
}

var quietEventTypes = map[string]bool{
	"aircraft_hit": true, "strike_bombing": true, "air_combat_resolved": true,
	"air_strike_resolved": true, "cap_intercepted": true, "heavy_aa": true,
	"light_aa": true, "tank_dropped": true, "bomb_jettisoned": true,
	"air_ammunition_empty": true, "air_confusion": true, "air_cap_unavailable": true,
	"air_landed": true, "air_landed_airfield": true, "air_recovery_queued": true,
	"air_cycle_restart": true, "air_cycle_end": true, "air_landing_overdue": true,
	"recon_step_searched": true, "attack_recon_searched": true,
}

func quietEvent(eventType string) bool {
	return quietEventTypes[eventType]
}

func (n *normalizedSnapshot) latestCombatEvents() map[string]any {
	latest := -1
	for _, events := range []entityMap{n.aircombat, n.airstrike} {
		for _, event := range events {
			if turn := intValue(event["turn"]); turn > latest {
				latest = turn
			}
		}
	}
	filter := func(events entityMap) entityMap {
		result := entityMap{}
		for id, event := range events {
			if intValue(event["turn"]) == latest {
				result[id] = event
			}
		}
		return result
	}
	return map[string]any{"aircombat": filter(n.aircombat), "airstrike": filter(n.airstrike)}
}

func (n *normalizedSnapshot) collection(path string) entityMap {
	switch path {
	case "mine.fleet", "mine.fleet.missions":
		return n.mineFleet
	case "mine.unit", "mine.fleet.members":
		return n.mineUnit
	case "mine.air", "mine.mission.aircraft":
		return n.mineAir
	case "mine.mission":
		return n.mineMission
	case "mine.base":
		return n.mineBase
	case "enemy.fleet":
		return n.enemyFleet
	case "enemy.air":
		return n.enemyAir
	case "enemy.base":
		return n.enemyBase
	case "event.aircombat":
		return n.aircombat
	case "event.airstrike":
		return n.airstrike
	default:
		return nil
	}
}

func (n *normalizedSnapshot) briefCollection(path string) entityMap {
	switch path {
	case "mine.fleet":
		return n.mineFleetBrief
	case "mine.unit", "mine.fleet.members":
		return n.mineUnitBrief
	case "mine.air", "mine.mission.aircraft":
		return n.mineAirBrief
	case "mine.mission", "mine.fleet.missions":
		return n.mineMissionBrief
	case "mine.base":
		return n.mineBaseBrief
	case "enemy.fleet":
		return n.enemyFleetBrief
	case "enemy.base":
		return n.enemyBaseBrief
	default:
		return n.collection(path)
	}
}

func (n *normalizedSnapshot) mapInfo() map[string]any {
	return map[string]any{
		"id": n.mapDef.ID, "name": n.mapDef.Name, "rows": n.mapDef.Rows,
		"cols": n.mapDef.Cols, "hex_count": n.mapDef.Rows * n.mapDef.Cols,
		"query": "用 section=map.hex id=坐标 查询单个 hex；可用 ids 批量查询",
	}
}

func (n *normalizedSnapshot) mapHex(coord string) (map[string]any, error) {
	row, col, err := game.ParseCoord(coord)
	if err != nil || row < 1 || row > n.mapDef.Rows || col < 1 || col > n.mapDef.Cols {
		return nil, &ToolError{Message: "找不到地图 hex：" + coord, Kind: "not_found"}
	}
	cell := game.MapCell{Coord: coord, Terrain: "sea"}
	for _, configured := range n.mapDef.Cells {
		if configured.Coord == coord {
			cell = configured
			break
		}
	}
	entity := map[string]any{"coord": coord, "terrain": cell.Terrain, "weather": cell.Weather, "name": cell.Name}
	index := (row-1)*n.mapDef.Cols + col - 1
	if index >= 0 && index < len(n.weatherCells) {
		entity["weather"] = weatherName(n.weatherCells[index])
	}
	if index >= 0 && index < len(n.wind.Cells) {
		entity["wind"] = windDirection(n.wind.Cells[index])
	}
	reefs := []string{}
	for _, edge := range n.mapDef.ReefEdges {
		parts := strings.Split(edge, "-")
		if len(parts) == 2 && (parts[0] == coord || parts[1] == coord) {
			reefs = append(reefs, edge)
		}
	}
	entity["reef_edges"] = reefs
	return entity, nil
}

func weatherName(code byte) string {
	switch code {
	case '1':
		return game.WeatherCloud
	case '2':
		return game.WeatherRain
	case '3':
		return game.WeatherStorm
	default:
		return game.WeatherClear
	}
}

func windRelationLabel(relation string) string {
	switch relation {
	case "same":
		return "顺风"
	case "para":
		return "逆风"
	case "ortho":
		return "侧向逆风"
	case "meta":
		return "侧向顺风"
	default:
		return "无风"
	}
}

func windDirection(code byte) string {
	directions := []string{"NE", "E", "SE", "SW", "W", "NW"}
	if code < '0' || code > '5' {
		return ""
	}
	return directions[code-'0']
}

func (n *normalizedSnapshot) collections() map[string]entityMap {
	return map[string]entityMap{
		"mine.fleet": n.mineFleet, "mine.unit": n.mineUnit, "mine.air": n.mineAir,
		"mine.mission": n.mineMission, "mine.base": n.mineBase,
		"enemy.fleet": n.enemyFleet, "enemy.air": n.enemyAir, "enemy.base": n.enemyBase,
		"event.aircombat": n.aircombat, "event.airstrike": n.airstrike,
	}
}

func changedSnapshotPaths(before, after map[string]json.RawMessage) []string {
	paths := map[string]bool{}
	oldView, oldErr := normalizeSnapshot(before)
	newView, newErr := normalizeSnapshot(after)
	if oldErr == nil && newErr == nil {
		oldCollections, newCollections := oldView.collections(), newView.collections()
		for path, next := range newCollections {
			previous := oldCollections[path]
			ids := map[string]bool{}
			for id := range previous {
				ids[id] = true
			}
			for id := range next {
				ids[id] = true
			}
			for id := range ids {
				if !reflect.DeepEqual(previous[id], next[id]) {
					paths[path+"."+id] = true
				}
			}
		}
	}
	entitySections := map[string]bool{
		"fleets": true, "units": true, "aviation": true, "ground_air": true, "ground_aircraft": true,
		"ground_tasks": true, "airfields": true, "enemy_air": true, "air_combats": true,
	}
	for key, next := range after {
		if entitySections[key] {
			continue
		}
		if reflect.DeepEqual(before[key], next) {
			continue
		}
		switch key {
		case "map":
			paths["map"] = true
		case "weather_cells":
			paths["map.weather"] = true
		case "wind":
			paths["map.wind"] = true
		case "events":
			paths["event.log"] = true
		case "display", "join_token":
		default:
			paths["game."+key] = true
		}
	}
	for key := range before {
		if _, ok := after[key]; !ok {
			paths["game."+key] = true
		}
	}
	result := make([]string, 0, len(paths))
	for path := range paths {
		result = append(result, path)
	}
	sort.Strings(result)
	return result
}
