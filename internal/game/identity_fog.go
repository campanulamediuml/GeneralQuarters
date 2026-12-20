package game

import (
	"sort"
	"strings"
)

func maskEnemyShipIdentity(unit Unit) Unit {
	unit.Name = unit.Type
	return unit
}

func enemyShipIdentities(state State, faction string) map[string]string {
	enemy := OppositeFaction(faction)
	identities := map[string]string{}
	for _, id := range sortedUnitIDs(state.Units) {
		unit := state.Units[id]
		if unit != nil && unit.Faction == enemy && unit.Name != "" && unit.Type != "" {
			identities[unit.Name] = unit.Type
		}
	}
	if ledger := state.Losses[enemy]; ledger != nil {
		for _, ship := range ledger.Ships {
			if ship.Name != "" && ship.Type != "" {
				identities[ship.Name] = ship.Type
			}
		}
		for _, ship := range ledger.Crippled {
			if ship.Name != "" && ship.Type != "" {
				identities[ship.Name] = ship.Type
			}
		}
	}
	wreckIDs := make([]string, 0, len(state.Wreckages))
	for id := range state.Wreckages {
		wreckIDs = append(wreckIDs, id)
	}
	sort.Strings(wreckIDs)
	for _, id := range wreckIDs {
		wreck := state.Wreckages[id]
		if wreck != nil && wreck.Faction == enemy && wreck.ShipName != "" && wreck.ShipType != "" {
			identities[wreck.ShipName] = wreck.ShipType
		}
	}
	for _, contacts := range state.Contacts {
		fleetIDs := make([]string, 0, len(contacts))
		for fleetID := range contacts {
			fleetIDs = append(fleetIDs, fleetID)
		}
		sort.Strings(fleetIDs)
		for _, fleetID := range fleetIDs {
			contact := contacts[fleetID]
			if contact == nil || contact.Faction != enemy {
				continue
			}
			for _, unit := range contact.Members {
				if unit.Name != "" && unit.Type != "" {
					identities[unit.Name] = unit.Type
				}
			}
		}
	}
	return identities
}

func MaskEnemyShipText(state State, faction, text string) string {
	if text == "" || (faction != "A" && faction != "B") {
		return text
	}
	identities := enemyShipIdentities(state, faction)
	names := make([]string, 0, len(identities))
	for name := range identities {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		if len(names[i]) == len(names[j]) {
			return names[i] < names[j]
		}
		return len(names[i]) > len(names[j])
	})
	for _, name := range names {
		text = strings.ReplaceAll(text, name, identities[name])
	}
	return text
}

func maskEnemyScoreBreakdown(state State, faction string, breakdown map[string][]ScoreLine) map[string][]ScoreLine {
	for side, lines := range breakdown {
		for index := range lines {
			lines[index].Text = MaskEnemyShipText(state, faction, lines[index].Text)
		}
		breakdown[side] = lines
	}
	return breakdown
}

func maskAirCombatShipIdentities(state State, faction string, report AirCombatReport) AirCombatReport {
	if report.DefenderFaction != faction {
		report.Ships = append([]AirShipCard(nil), report.Ships...)
		report.TargetAllocations = append([]StrikeAllocation(nil), report.TargetAllocations...)
		shipTypes := map[string]string{}
		for _, ship := range report.Ships {
			shipTypes[ship.ID] = ship.Type
		}
		for index := range report.Ships {
			report.Ships[index].Name = report.Ships[index].Type
		}
		for index := range report.TargetAllocations {
			if shipType := shipTypes[report.TargetAllocations[index].ShipID]; shipType != "" {
				report.TargetAllocations[index].ShipName = shipType
			} else {
				report.TargetAllocations[index].ShipName = MaskEnemyShipText(state, faction, report.TargetAllocations[index].ShipName)
			}
		}
	}
	report.TargetName = MaskEnemyShipText(state, faction, report.TargetName)
	report.Summary = MaskEnemyShipText(state, faction, report.Summary)
	report.AttackerSummary = MaskEnemyShipText(state, faction, report.AttackerSummary)
	report.DefenderSummary = MaskEnemyShipText(state, faction, report.DefenderSummary)
	return report
}
