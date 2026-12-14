package bot

import (
	"strings"

	"generalquarters/internal/game"
)

// planCarrierWindHeading 在航母停船且本回合未规划移动时，选择逆风/侧逆风朝向并下 SET_HEADING。
// 这样航母在航保持移动节奏、停船转向争取甲板作业长度，不会因顺风/侧顺风停船丧失航空能力。
func (s *HeuristicStrategy) planCarrierWindHeading(snapshot *Snapshot, memory *Memory) []game.Order {
	_ = memory
	orders := []game.Order{}
	if snapshot.Wind == nil {
		return orders
	}
	plannedMove := map[string]bool{}
	for _, fleet := range snapshot.OwnFleets() {
		if fleet.Destination != "" && fleet.Coord != fleet.Destination && fleet.MoveCooldown <= 0 {
			plannedMove[fleet.FleetID] = true
		}
	}
	for _, windFleet := range snapshot.Wind.Fleets {
		if windFleet.FleetID == "" || !windFleet.HasCarrier || windFleet.Moved || windFleet.Changed || plannedMove[windFleet.FleetID] {
			continue
		}
		if windFleet.Underway || windFleet.WindPoints > 0 {
			continue
		}
		best := bestWindHeading(windFleet.Direction, windFleet.Heading)
		if best == "" || best == windFleet.Heading {
			continue
		}
		unitID := carrierFleetLeaderUnit(snapshot, windFleet.FleetID)
		if unitID == "" {
			continue
		}
		orders = append(orders, game.Order{Type: "SET_HEADING", UnitID: unitID, Heading: best})
	}
	return orders
}

func bestWindHeading(windDirection, current string) string {
	if windDirection == "" {
		return ""
	}
	candidates := []string{"NE", "E", "SE", "SW", "W", "NW"}
	for _, heading := range candidates {
		if heading == windDirection {
			return heading
		}
	}
	return current
}

func findSnapshotUnit(snapshot *Snapshot, unitID string) *game.Unit {
	for _, fleet := range snapshot.OwnFleets() {
		for i := range fleet.Members {
			if fleet.Members[i].ID == unitID {
				return &fleet.Members[i]
			}
		}
	}
	return nil
}

func carrierFleetLeaderUnit(snapshot *Snapshot, fleetID string) string {
	for _, fleet := range snapshot.OwnFleets() {
		if fleet.FleetID != fleetID {
			continue
		}
		for _, member := range fleet.Members {
			if member.Type == "CV" || member.Type == "CVL" || member.Type == "CVE" {
				return member.ID
			}
		}
		return fleet.ID
	}
	return ""
}

func windRelationForBot(wind, heading string) string {
	angles := map[string]int{"NE": 30, "E": 90, "SE": 150, "SW": 210, "W": 270, "NW": 330}
	windAngle, okWind := angles[strings.ToUpper(wind)]
	headingAngle, okHeading := angles[strings.ToUpper(heading)]
	if !okWind || !okHeading {
		return "none"
	}
	diff := (windAngle - headingAngle + 360) % 360
	step := (diff + 30) / 60 % 6
	switch step {
	case 0:
		return "para"
	case 1, 5:
		return "ortho"
	case 2, 4:
		return "meta"
	default:
		return "same"
	}
}
