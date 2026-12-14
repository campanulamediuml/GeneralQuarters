package game

import (
	"fmt"
	"sort"
	"strings"
)

func bomberScouts(kind string) bool {
	switch kind {
	case "dive_bomber", "torpedo_bomber", "level_bomber", "medium_bomber", "heavy_bomber", "strategic_bomber":
		return true
	}
	return false
}

func strikeReconHeading(coord, heading, target string) string {
	if target != "" && target != coord {
		if toward := headingBetween(coord, target); toward != "" {
			return toward
		}
	}
	if ValidReconHeading(heading) {
		return heading
	}
	return "E"
}

func strikeReconCoords(gameMap MapDefinition, coord, heading string) []string {
	if !inBounds(gameMap, coord) {
		return []string{}
	}
	seen := map[string]bool{coord: true}
	for _, direction := range searchHeadings(heading) {
		if next := nextReconCoord(gameMap, coord, direction); next != "" {
			seen[next] = true
		}
	}
	coords := make([]string, 0, len(seen))
	for cell := range seen {
		coords = append(coords, cell)
	}
	sort.Strings(coords)
	return coords
}

func searchStrikeHexes(state *State, faction, model string, coords []string, observer *AirfieldAirUnit, detectionChance func([]Unit) float64) []EngineEvent {
	if len(coords) == 0 {
		return nil
	}
	inside := make(map[string]bool, len(coords))
	for _, coord := range coords {
		inside[coord] = true
	}
	groups := map[string][]Unit{}
	for _, unit := range state.Units {
		if unit != nil && unit.Faction != faction && inside[unit.Coord] {
			groups[FleetKey(unit)] = append(groups[FleetKey(unit)], *unit)
		}
	}
	events := []EngineEvent{{Type: "attack_recon_searched", Audience: faction, Text: fmt.Sprintf("%s搜索%s", model, strings.Join(coords, "、"))}}
	for _, fleetID := range sortedFleetIDs(groups) {
		members := groups[fleetID]
		sort.Slice(members, func(i, j int) bool { return members[i].ID < members[j].ID })
		chance := detectionChance(members)
		roll := probabilityRoll(&state.RNGState)
		if roll >= chance {
			continue
		}
		observerID := model
		skill := PilotRegular
		if observer != nil {
			if observer.ID != "" {
				observerID = observer.ID
			}
			skill = observer.Skill
		}
		level, fogEvents := recordContactWithSource(state, faction, fleetID, members, ReconSource{
			ObserverID: observerID,
			Kind:       "air_recon",
			Skill:      skill,
			AllowBDA:   true,
		})
		reportedCount := len(members)
		if c := state.Contacts[faction][fleetID]; c != nil {
			reportedCount = contactReportedCount(*c)
		}
		events = append(events, EngineEvent{Type: "recon_contact", Audience: faction, Text: fmt.Sprintf("%s发现敌方舰队：%d艘，情报等级%d（发现率%.1f%%，判定%.1f）", model, reportedCount, level, chance, roll)})
		events = append(events, fogEvents...)
	}
	events = append(events, clearPhantomContactsAt(state, faction, coords)...)
	events = append(events, observeWreckagesAt(state, faction, coords, false)...)
	return append(events, discoverEnemyAirfieldsAt(state, observer, coords)...)
}

func searchStrikeAircraft(state *State, aircraft *AirUnit) []EngineEvent {
	if state == nil || aircraft == nil || !bomberScouts(aircraft.Kind) || (aircraft.Status != "attack" && aircraft.Status != "transfer") {
		return nil
	}
	target := aircraft.TargetCoord
	if aircraft.Returning {
		if carrier := state.Units[aircraft.CarrierID]; carrier != nil {
			target = carrier.Coord
		}
	}
	heading := strikeReconHeading(aircraft.Coord, aircraft.Heading, target)
	coords := strikeReconCoords(state.Map, aircraft.Coord, heading)
	return searchStrikeHexes(state, aircraft.Faction, aircraft.Model, coords, groundAirView(aircraft), func(members []Unit) float64 {
		return reconDetectionChance(*state, aircraft, members)
	})
}

func searchGroundStrikeAircraft(state *State, aircraft *AirfieldAirUnit) []EngineEvent {
	if state == nil || aircraft == nil || !bomberScouts(aircraft.Kind) || (aircraft.Status != "attack" && aircraft.Status != "transfer") {
		return nil
	}
	target := aircraft.TargetCoord
	if aircraft.Returning {
		if airfield := airfieldFor(state, aircraft.AirfieldID); airfield != nil {
			target = airfield.Coord
		}
	}
	heading := strikeReconHeading(aircraft.Coord, aircraft.Heading, target)
	coords := strikeReconCoords(state.Map, aircraft.Coord, heading)
	return searchStrikeHexes(state, aircraft.Faction, aircraft.Model, coords, aircraft, func(members []Unit) float64 {
		return groundReconChance(*state, aircraft, members)
	})
}
