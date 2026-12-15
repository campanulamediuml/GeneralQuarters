package game

import (
	"fmt"
	"sort"
)

func resolveSurfaceEvasion(state *State, coord string, factions map[string][]Unit, ongoing bool) (bool, []EngineEvent) {
	if ongoing {
		return false, nil
	}
	names := make([]string, 0, len(factions))
	for faction := range factions {
		names = append(names, faction)
	}
	if len(names) != 2 {
		return false, nil
	}
	sort.Strings(names)
	fleets := []*battleFleet{}
	for _, faction := range names {
		fleets = append(fleets, battleFleetsOf(state, faction, factions[faction])...)
	}

	longRange := false
	events := []EngineEvent{}
	for _, defender := range fleets {
		if defender.moved {
			continue
		}
		setting := FleetEngagementSetting(*state, defender.key)
		if setting != EngageAdvantage && setting != EngageAvoid {
			continue
		}
		incoming := []*battleFleet{}
		enemyShips := 0
		for _, other := range fleets {
			if other.faction == defender.faction {
				continue
			}
			enemyShips = len(factions[other.faction])
			if other.moved {
				incoming = append(incoming, other)
			}
		}
		if len(incoming) == 0 || setting == EngageAdvantage && len(defender.members) > enemyShips {
			continue
		}
		pursuer := incoming[0]
		for _, candidate := range incoming[1:] {
			if candidate.knots > pursuer.knots || candidate.knots == pursuer.knots && candidate.key < pursuer.key {
				pursuer = candidate
			}
		}

		roll := d10(state)
		enemyRoll := d10(state)
		speedModifier := defender.knots - pursuer.knots
		total := roll + speedModifier
		difference := total - enemyRoll
		events = append(events, EngineEvent{
			Type:     "surface_evasion_roll",
			Audience: "all",
			Text: fmt.Sprintf("%s规避判定：1d10=%d，航速修正%+d（己方%d节/对方%s%d节），修正后%d；对方1d10=%d，点数差%+d",
				defender.name, roll, speedModifier, defender.knots, pursuer.name, pursuer.knots, total, enemyRoll, difference),
		})
		if difference >= 5 {
			if next := surfaceEscapeStep(*state, defender); next != "" {
				escapeSurfaceFleet(state, defender, next)
				removeFleetFromBattle(factions, defender)
				events = append(events, EngineEvent{Type: "surface_escape", Audience: "all", Text: fmt.Sprintf("%s规避成功，从%s撤离至%s并进入移动冷却", defender.name, coord, next)})
				continue
			}
		}
		if difference >= 2 {
			longRange = true
			events = append(events, EngineEvent{Type: "surface_long_range", Audience: "all", Text: fmt.Sprintf("%s未能完全脱离，本回合转为远距离交战：双方炮击与突袭鱼雷命中率×0.5（日军鱼雷不受影响）；下一回合进入近距离炮战", defender.name)})
			continue
		}
		events = append(events, EngineEvent{Type: "surface_evasion_failed", Audience: "all", Text: fmt.Sprintf("%s规避失败，进入近距离交战", defender.name)})
	}
	return longRange, events
}

func surfaceEscapeStep(state State, fleet *battleFleet) string {
	leader := fleetNavLeader(&state, fleet.key)
	if leader == nil {
		return ""
	}
	return withdrawStepWhere(state, leader, func(coord string) bool {
		return len(enemyUnitsAt(state, fleet.faction, coord)) == 0
	})
}

func escapeSurfaceFleet(state *State, fleet *battleFleet, next string) {
	for _, member := range fleet.members {
		unit := state.Units[member.ID]
		if unit == nil {
			continue
		}
		from := unit.Coord
		unit.Coord = next
		unit.Heading = headingBetween(from, next)
		unit.Moved = true
	}
	if leader := fleetNavLeader(state, fleet.key); leader != nil {
		ApplyMoveCooldown(state, leader)
	}
	clearFleetStay(state, fleet.key)
	RefreshDeckLengths(state)
}

func removeFleetFromBattle(factions map[string][]Unit, fleet *battleFleet) {
	remaining := make([]Unit, 0, len(factions[fleet.faction]))
	for _, unit := range factions[fleet.faction] {
		if FleetKey(&unit) != fleet.key {
			remaining = append(remaining, unit)
		}
	}
	if len(remaining) == 0 {
		delete(factions, fleet.faction)
		return
	}
	factions[fleet.faction] = remaining
}
