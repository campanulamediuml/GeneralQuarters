package bot

import (
	"sort"

	"generalquarters/internal/game"
)

func (s *HeuristicStrategy) planDeployment(snapshot *Snapshot) []game.Order {
	return s.planDeploymentWithMemory(snapshot, nil)
}

func (s *HeuristicStrategy) planDeploymentWithMemory(snapshot *Snapshot, memory *Memory) []game.Order {
	if s.midwayUS() && snapshot.Entry.Deploying {
		return s.planMidwayUSEntryDeployment(snapshot, memory)
	}
	orders := []game.Order{}
	used := map[string]bool{}
	fleets := snapshot.OwnFleets()
	if s.santaCruzUS() {
		if assembly, ok := s.planSantaCruzUSAssembly(snapshot); ok {
			orders = append(orders, assembly...)
			fleets = nil
		}
	}
	sort.Slice(fleets, func(i, j int) bool { return fleets[i].FleetID < fleets[j].FleetID })
	for _, fleet := range fleets {
		coord := s.bestDeploymentCoord(snapshot, fleet, used)
		if coord == "" || coord == fleet.Coord {
			continue
		}
		orders = append(orders, game.Order{Type: "SET_MOVE", UnitID: fleet.ID, Coord: coord})
		used[coord] = true
	}
	if snapshot.Phase != game.PhaseDeploy {
		return orders
	}
	candidates := s.submarineDeploymentCoords(snapshot)
	undeployed := []game.Submarine{}
	for _, submarine := range snapshot.Submarines {
		if submarine.Faction == snapshot.Faction() && !submarine.Reserve && !submarine.Deployed {
			undeployed = append(undeployed, submarine)
		}
	}
	sort.Slice(undeployed, func(i, j int) bool { return undeployed[i].ID < undeployed[j].ID })
	for index, submarine := range undeployed {
		if index >= len(candidates) {
			break
		}
		coord := candidates[index]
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

func (s *HeuristicStrategy) submarineDeploymentCoords(snapshot *Snapshot) []string {
	areas := s.profile.PatrolAreas[snapshot.Faction()]
	if len(areas) == 0 {
		return deploymentZoneCoords(snapshot)
	}
	terrain := map[string]string{}
	for _, cell := range snapshot.Map.Cells {
		terrain[cell.Coord] = cell.Terrain
	}
	byArea := make([][]string, len(areas))
	for index, area := range areas {
		row, col, err := game.ParseCoord(area)
		if err != nil {
			continue
		}
		for candidateRow := max(1, row-2); candidateRow <= min(snapshot.Map.Rows, row+2); candidateRow++ {
			for candidateCol := max(1, col-2); candidateCol <= min(snapshot.Map.Cols, col+2); candidateCol++ {
				coord := game.Coord(candidateRow, candidateCol)
				if game.Distance(area, coord) > 2 || terrain[coord] != "" && terrain[coord] != "water" && terrain[coord] != "shoal" {
					continue
				}
				byArea[index] = append(byArea[index], coord)
			}
		}
		sort.Slice(byArea[index], func(i, j int) bool {
			left, right := byArea[index][i], byArea[index][j]
			return game.Distance(area, left) < game.Distance(area, right) ||
				game.Distance(area, left) == game.Distance(area, right) && left < right
		})
	}
	result := []string{}
	used := map[string]bool{}
	for depth := 0; ; depth++ {
		added := false
		for _, candidates := range byArea {
			if depth < len(candidates) && !used[candidates[depth]] {
				result = append(result, candidates[depth])
				used[candidates[depth]] = true
				added = true
			}
		}
		if !added {
			break
		}
	}
	if len(result) == 0 {
		return deploymentZoneCoords(snapshot)
	}
	return result
}
