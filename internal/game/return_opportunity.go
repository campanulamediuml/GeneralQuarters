package game

import "fmt"

func returnOpportunityMembers(state State, aircraft *AirUnit) []*AirUnit {
	if aircraft == nil || !aircraft.Returning || aircraft.TaskKind != "attack" || !aircraft.OpportunityAttack || aircraft.Bombed {
		return nil
	}
	members := []*AirUnit{aircraft}
	if aircraft.TaskID != "" {
		members = taskAircraft(state, aircraft.TaskID)
	}
	eligible := []*AirUnit{}
	for _, member := range members {
		if member.Status == "attack" && member.Returning && member.OpportunityAttack && !member.Bombed &&
			!member.Damaged && member.Maintenance == 0 && member.Coord == aircraft.Coord {
			eligible = append(eligible, member)
		}
	}
	return eligible
}

func resolveReturnOpportunity(state *State, aircraft *AirUnit) ([]EngineEvent, bool) {
	eligible := returnOpportunityMembers(*state, aircraft)
	if len(eligible) == 0 {
		return nil, false
	}
	coord := aircraft.Coord
	fleetID := ""
	if enemy := enemyUnitsAt(*state, aircraft.Faction, coord); len(enemy) > 0 {
		fleetID = FleetKey(&enemy[0])
	}
	airfield := (*Airfield)(nil)
	chance, roll := 0.0, 0.0
	if fleetID != "" {
		chance = engageChanceAgainstFleet(*state, aircraft.Faction, coord, fleetID, coord, eligible)
		roll = probabilityRoll(&state.RNGState)
		if roll > chance {
			return []EngineEvent{{Type: "attack_return_opportunity_failed", Audience: aircraft.Faction,
				Text: fmt.Sprintf("%s返航途中在%s遭遇敌方舰队，但接敌失败（成功率%.0f%%，判定%.0f），继续返航", formationLabel(eligible), coord, chance, roll)}}, false
		}
	} else {
		airfield = strikeAirfieldAt(*state, aircraft.Faction, coord)
		if airfield == nil {
			return nil, false
		}
		canAttackGround := false
		for _, member := range eligible {
			if member.Loadout.Weapon() != WeaponTorpedo {
				canAttackGround = true
				break
			}
		}
		if !canAttackGround {
			return nil, false
		}
	}
	for _, member := range eligible {
		member.Returning = false
		member.TargetCoord = coord
		member.TargetFleetID = fleetID
	}
	var events []EngineEvent
	targetName := "敌方舰队"
	if airfield != nil {
		targetName = airfield.Name
		events = resolveGroundStrike(state, aircraft.TaskID, coord)
	} else {
		events = resolveAirStrike(state, aircraft.TaskID, coord)
	}
	if len(events) == 0 {
		for _, member := range eligible {
			member.Returning = true
		}
		return nil, false
	}
	for _, member := range eligible {
		if state.Aircraft[member.ID] != nil {
			member.Returning = true
			member.OpportunityAttack = false
			member.Engaged = false
		}
	}
	text := fmt.Sprintf("%s返航途中在%s遭遇%s，发动机会攻击", formationLabel(eligible), coord, targetName)
	if fleetID != "" {
		text = fmt.Sprintf("%s返航途中在%s遭遇敌方舰队，接敌成功（成功率%.0f%%，判定%.0f），发动机会攻击", formationLabel(eligible), coord, chance, roll)
	}
	notice := EngineEvent{Type: "attack_return_opportunity", Audience: aircraft.Faction, Text: text}
	return append([]EngineEvent{notice}, events...), true
}

func resolveGroundReturnOpportunity(state *State, aircraft *AirfieldAirUnit) ([]EngineEvent, bool) {
	if aircraft == nil || !aircraft.Returning || aircraft.TaskKind != "attack" || !aircraft.OpportunityAttack || aircraft.Bombed {
		return nil, false
	}
	restore := projectGroundTaskIntoAircraft(state, aircraft.TaskID)
	defer restore()
	projected := state.Aircraft[aircraft.ID]
	if projected == nil {
		return nil, false
	}
	return resolveReturnOpportunity(state, projected)
}
