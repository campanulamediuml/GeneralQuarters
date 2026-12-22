package game

import (
	"crypto/sha256"
	"fmt"
	"sort"
)

func assignPublicFleetContactID(state *State, observer string, contact *FleetContact) {
	if state == nil || contact == nil {
		return
	}
	if state.FleetContactSerials == nil {
		state.FleetContactSerials = map[string]int{}
	}
	state.FleetContactSerials[observer]++
	seed := state.AirContactSeed
	if seed == 0 {
		seed = 0x6c8e9cf570932bd5
	}
	serial := state.FleetContactSerials[observer]
	digest := sha256.Sum256([]byte(fmt.Sprintf("%d|fleet-contact|%s|%d", seed, observer, serial)))
	contact.PublicID = fmt.Sprintf("fleet_%x", digest[:12])
}

func legacyPublicFleetContactID(contact FleetContact) string {
	digest := sha256.Sum256([]byte(contact.FleetID))
	return fmt.Sprintf("fleet_contact_%x", digest[:8])
}

func publicFleetContactID(contact FleetContact) string {
	if contact.PublicID != "" {
		return contact.PublicID
	}
	return legacyPublicFleetContactID(contact)
}

func NormalizeFleetContactIDs(state *State) {
	if state == nil {
		return
	}
	observers := make([]string, 0, len(state.Contacts))
	for observer := range state.Contacts {
		observers = append(observers, observer)
	}
	sort.Strings(observers)
	for _, observer := range observers {
		ids := make([]string, 0, len(state.Contacts[observer]))
		for id := range state.Contacts[observer] {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			contact := state.Contacts[observer][id]
			if contact != nil && contact.PublicID == "" {
				assignPublicFleetContactID(state, observer, contact)
			}
		}
	}
}

func fleetContactByPublicID(state State, observer, fleetID string) *FleetContact {
	if fleetID == "" {
		return nil
	}
	if contact := state.Contacts[observer][fleetID]; contact != nil {
		return contact
	}
	ids := make([]string, 0, len(state.Contacts[observer]))
	for id := range state.Contacts[observer] {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		contact := state.Contacts[observer][id]
		if contact != nil && publicFleetContactID(*contact) == fleetID {
			return contact
		}
	}
	return nil
}

func resolveEnemyFleetID(state State, observer, fleetID string) string {
	if contact := fleetContactByPublicID(state, observer, fleetID); contact != nil {
		return contact.FleetID
	}
	return fleetID
}

func publicFleetIDForObserver(state State, observer, fleetID string) string {
	if fleetID == "" {
		return ""
	}
	if contact := state.Contacts[observer][fleetID]; contact != nil {
		return publicFleetContactID(*contact)
	}
	return legacyPublicFleetContactID(FleetContact{FleetID: fleetID})
}

func publicAircraftFleetTargets(state State, faction string, aircraft AirUnit) AirUnit {
	if aircraft.TaskKind == string(MissionStrike) {
		aircraft.TargetFleetID = publicFleetIDForObserver(state, faction, aircraft.TargetFleetID)
	}
	aircraft.TrackingFleetID = publicFleetIDForObserver(state, faction, aircraft.TrackingFleetID)
	return aircraft
}

func publicGroundAircraftFleetTargets(state State, faction string, aircraft AirfieldAirUnit) AirfieldAirUnit {
	if aircraft.TaskKind == string(MissionStrike) {
		aircraft.TargetFleetID = publicFleetIDForObserver(state, faction, aircraft.TargetFleetID)
	}
	aircraft.TrackingFleetID = publicFleetIDForObserver(state, faction, aircraft.TrackingFleetID)
	return aircraft
}
