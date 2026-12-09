package bot

import (
	"sort"

	"generalquarters/internal/game"
)

func (s *HeuristicStrategy) planDeployment(snapshot *Snapshot) []game.Order {
	orders := []game.Order{}
	used := map[string]bool{}
	fleets := snapshot.OwnFleets()
	sort.Slice(fleets, func(i, j int) bool { return fleets[i].FleetID < fleets[j].FleetID })
	for _, fleet := range fleets {
		coord := s.bestDeploymentCoord(snapshot, fleet, used)
		if coord == "" || coord == fleet.Coord {
			continue
		}
		orders = append(orders, game.Order{Type: "SET_MOVE", UnitID: fleet.ID, Coord: coord})
		used[coord] = true
	}
	candidates := deploymentZoneCoords(snapshot)
	undeployed := []game.Submarine{}
	for _, submarine := range snapshot.Submarines {
		if submarine.Faction == snapshot.Faction() && !submarine.Reserve && !submarine.Deployed {
			undeployed = append(undeployed, submarine)
		}
	}
	sort.Slice(undeployed, func(i, j int) bool { return undeployed[i].ID < undeployed[j].ID })
	for index, submarine := range undeployed {
		if len(candidates) == 0 {
			break
		}
		position := (index*2 + 1) * len(candidates) / (len(undeployed)*2 + 1)
		coord := candidates[position]
		orders = append(orders, game.Order{Type: "DEPLOY_SUB", UnitID: submarine.ID, Coord: coord})
	}
	return orders
}

func (s *HeuristicStrategy) bestDeploymentCoord(snapshot *Snapshot, fleet game.FleetGroup, used map[string]bool) string {
	area := s.profile.OperatingAreas[snapshot.Faction()]
	if assignment, ok := s.profile.FleetAssignments[fleet.FleetID]; ok && assignment.Area != "" {
		area = assignment.Area
	}
	best, bestScore := "", int(^uint(0)>>1)
	for _, coord := range fleet.LegalMoves {
		if used[coord] {
			continue
		}
		score := 0
		if area != "" {
			score = game.Distance(coord, area)
		}
		if score < bestScore || (score == bestScore && coord < best) {
			best, bestScore = coord, score
		}
	}
	return best
}

func deploymentZoneCoords(snapshot *Snapshot) []string {
	rows, cols := snapshot.Map.Rows, snapshot.Map.Cols
	if rows <= 0 || cols <= 0 || len(snapshot.DeployZone.Cells) < rows*cols {
		return nil
	}
	result := []string{}
	for row := 1; row <= rows; row++ {
		for col := 1; col <= cols; col++ {
			if snapshot.DeployZone.Cells[(row-1)*cols+col-1] == '1' {
				result = append(result, game.Coord(row, col))
			}
		}
	}
	return result
}
