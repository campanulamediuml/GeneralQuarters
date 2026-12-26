package bot

import (
	"sort"

	"generalquarters/internal/game"
)

const (
	coralTransportHoldCoord  = "1623"
	coralMoresbyCoord        = "1611"
	coralLaeCoord            = "0910"
	coralMoresbyStrikeAnchor = "2118"
)

var coralMainPatrolWaypoints = []string{"2232", "2434", "2630", "2228"}

func (s *HeuristicStrategy) coralJapan() bool {
	return s.profile.Campaign == "coral_japan"
}

func (s *HeuristicStrategy) usesCampaignDoctrine() bool {
	return s.marianasCampaign() || s.coralJapan() || s.coralUS() || s.midwayCampaign() || s.santaCruzCampaign() || s.symmetricJapan() || s.symmetricUS()
}

func (s *HeuristicStrategy) transportDestination(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup) string {
	if s.symmetricJapan() {
		return s.symmetricJapanTransportDestination(snapshot, fleet)
	}
	if s.symmetricUS() {
		return s.symmetricUSTransportDestination(snapshot, fleet)
	}
	if s.marianasHistoricalUSSnapshot(snapshot) {
		return s.marianasHistoricalUSTransportDestination(snapshot, fleet)
	}
	if s.santaCruzUS() {
		return s.santaCruzUSTransportDestination(snapshot, memory, fleet)
	}
	if s.santaCruzJapan() {
		return s.santaCruzJapanTransportDestination(snapshot, memory, fleet)
	}
	destination := s.profile.ObjectiveAreas[snapshot.Faction()]
	if assignment := s.assignment(fleet.FleetID); assignment.Area != "" {
		destination = assignment.Area
	}
	if destination == "" {
		destination = mapCenter(snapshot.Map)
	}
	if s.midwayJapan() && destination != "" && fleet.Coord != destination {
		return s.midwayTransportDestination(snapshot, memory, fleet, destination)
	}
	if !s.coralJapan() || destination == "" || fleet.Coord == destination {
		return destination
	}
	return s.coralTransportDestination(snapshot, memory, fleet, destination)
}

func (s *HeuristicStrategy) coralTransportDestination(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, objective string) string {
	if !s.coralTransportShouldHold(snapshot, memory, fleet, objective) {
		// 已经出发、走到港外时机场还没被压住：原地等下一个压制窗口，不进港也不回头。
		if s.coralJapanTransportWaitsOffshore(snapshot, memory, fleet, objective) {
			return fleet.Coord
		}
		return objective
	}
	_, cargo := coralJapanTransportShips(fleet)
	hold := coralTransportHoldCoord
	airfield, airfieldKnown := coralJapanMoresby(snapshot)
	if cargo > 0 && snapshot.ShoreSupplies[objective] < coralSupplyBuffer && airfieldKnown && airfield.Coastal == 0 &&
		!s.coralJapanLandingCarrierThreat(snapshot, memory, fleet) && s.coralJapanTransportCoverReady(snapshot, fleet) {
		if _, threatened := coralJapanLandingSurfaceThreat(snapshot, memory, fleet); !threatened {
			hold = coralForwardHoldCoord
		}
	}
	threats := coralNearbyEnemyFleets(snapshot, fleet.Coord, 8)
	airThreats := []game.AirContact{}
	for _, contact := range coralJapanEnemyAir(snapshot) {
		if contact.Coord != "" && game.Distance(contact.Coord, fleet.Coord) <= 6 {
			airThreats = append(airThreats, contact)
		}
	}
	if len(threats) > 0 || len(airThreats) > 0 {
		return s.scoredMovementDestination(snapshot, fleet, MovementIntent{}, func(coord string) int {
			score := game.Distance(coord, hold) * 6
			for _, threat := range threats {
				if distance := game.Distance(coord, threat.Coord); distance < 10 {
					score += (10 - distance) * 120
				}
			}
			for _, threat := range airThreats {
				if distance := game.Distance(coord, threat.Coord); distance < 10 {
					weight := 50
					if threat.SizeBand == game.AirSizeLarge || threat.Count >= 5 {
						weight = 100
					}
					score += (10 - distance) * weight
				}
			}
			return score
		})
	}
	if game.Distance(fleet.Coord, hold) <= 1 {
		return fleet.Coord
	}
	return hold
}

func coralNearbyEnemyFleets(snapshot *Snapshot, origin string, radius int) []game.FleetGroup {
	result := []game.FleetGroup{}
	for _, contact := range snapshot.Contacts() {
		if contact.Coord == "" || contact.ContactLevel < 3 || contact.ContactStaleTurns > 2 {
			continue
		}
		if game.Distance(origin, contact.Coord) <= radius {
			result = append(result, contact)
		}
	}
	return result
}

func contactMemoryHasCarrier(contact ContactMemory) bool {
	for _, kind := range contact.ContactCapitals {
		if kind == "carrier" {
			return true
		}
	}
	return false
}

func (s *HeuristicStrategy) coralThreatChanged(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, carrier bool, intent MovementIntent) bool {
	if !s.coralJapan() || !carrier {
		return false
	}
	safeDistance := s.profile.OpposingStrikeRadius + 1
	if safeDistance <= 0 {
		safeDistance = 9
	}
	threats := coralCarrierThreats(snapshot, memory)
	for _, threat := range threats {
		threshold := safeDistance
		if s.assignment(fleet.FleetID).Role == "escort_carrier" {
			threshold = safeDistance + 1
		}
		if game.Distance(fleet.Coord, threat.coord) < threshold && intent.Kind != movementWithdraw {
			return true
		}
	}
	if intent.Kind == movementPatrol && len(threats) > 0 {
		return true
	}
	return false
}

func (s *HeuristicStrategy) newCoralJapanMovementIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, fleetIndex int, carrier bool, previous MovementIntent) MovementIntent {
	assignment := s.assignment(fleet.FleetID)
	if assignment.Role == "escort_carrier" && carrier {
		return s.newCoralEscortCarrierIntent(snapshot, memory, fleet, previous)
	}
	if carrier {
		return s.newCoralMainCarrierIntent(snapshot, memory, fleet, fleetIndex, previous)
	}
	if assignment.Role == "surface_screen" {
		return s.newCoralJapanSurfaceScreenIntent(snapshot, memory, fleet, previous)
	}
	intent := MovementIntent{Kind: movementEscort, ReplanTurn: snapshot.Turn + 3}
	if transport := nearestFriendlyTransport(snapshot, fleet); transport != "" {
		intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
			return absInt(game.Distance(coord, transport)-2) * 8
		})
		return intent
	}
	waypoint := s.coralPatrolWaypoint(snapshot, fleetIndex)
	intent.Kind = movementPatrol
	intent.Destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
		return game.Distance(coord, waypoint) * 8
	})
	return intent
}

func (s *HeuristicStrategy) newCoralMainCarrierIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, fleetIndex int, previous MovementIntent) MovementIntent {
	radius := s.fleetStrikeRadius(snapshot, fleet.FleetID)
	safeDistance := s.profile.OpposingStrikeRadius + 1
	if safeDistance <= 0 {
		safeDistance = 9
	}
	desired := maxInt(safeDistance, radius)
	carrierThreats := coralCarrierThreats(snapshot, memory)
	contact := bestCoralMainTarget(snapshot, memory, fleet)

	if snapshot.Turn >= coralEndgamePreserveTurn && snapshot.ShoreSupplies[coralMoresbyCoord] >= coralSupplyGoal && !coralJapanBeachCrisis(snapshot, memory) {
		return MovementIntent{Kind: movementWithdraw, Objective: coralMoresbyCoord, ReplanTurn: snapshot.Turn + 2,
			Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
				score := game.Distance(coord, coralEndgamePreserveAnchor) * 10
				for _, threat := range carrierThreats {
					if distance := game.Distance(coord, threat.coord); distance < safeDistance+3 {
						score += (safeDistance + 3 - distance) * 600
					}
				}
				return score
			})}
	}

	if len(carrierThreats) > 0 {
		tooClose := false
		for _, threat := range carrierThreats {
			if game.Distance(fleet.Coord, threat.coord) < safeDistance {
				tooClose = true
				break
			}
		}
		if nightOps(snapshot) {
			nightDistance := maxInt(desired+2, radius+3)
			return MovementIntent{
				Kind:          movementWithdraw,
				TargetFleetID: carrierThreats[0].id,
				ReplanTurn:    snapshot.Turn + 2,
				Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
					score := absInt(game.Distance(coord, carrierThreats[0].coord)-nightDistance) * 10
					for _, threat := range carrierThreats {
						if distance := game.Distance(coord, threat.coord); distance < safeDistance+2 {
							score += (safeDistance + 2 - distance) * 500
						}
					}
					return score
				}),
			}
		}
		if tooClose {
			return MovementIntent{
				Kind:          movementWithdraw,
				TargetFleetID: carrierThreats[0].id,
				ReplanTurn:    snapshot.Turn + 1,
				Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
					score := absInt(game.Distance(coord, carrierThreats[0].coord)-desired) * 12
					for _, threat := range carrierThreats {
						if distance := game.Distance(coord, threat.coord); distance < safeDistance {
							score += (safeDistance - distance) * 600
						}
					}
					return score
				}),
			}
		}
	}

	if contact.id != "" {
		distance := game.Distance(fleet.Coord, contact.coord)
		if nightOps(snapshot) {
			nightDistance := maxInt(desired+2, radius+2)
			return MovementIntent{
				Kind:          movementWithdraw,
				TargetFleetID: contact.id,
				ReplanTurn:    snapshot.Turn + 2,
				Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
					return absInt(game.Distance(coord, contact.coord)-nightDistance) * 10
				}),
			}
		}
		if distance <= radius && carrierStrikeActive(snapshot, fleet.FleetID) {
			return MovementIntent{
				Kind:          movementManeuver,
				TargetFleetID: contact.id,
				Destination:   fleet.Coord,
				ReplanTurn:    snapshot.Turn + 1,
			}
		}
		if distance > radius && contact.stale <= 1 && distance <= radius+10 {
			if flank, ok := s.newCarrierFlankIntent(snapshot, fleet, fleetIndex, contact, desired, safeDistance, radius+4); ok {
				return flank
			}
		}
		kind := movementManeuver
		if distance > radius {
			kind = movementApproach
		}
		return MovementIntent{
			Kind:          kind,
			TargetFleetID: contact.id,
			ReplanTurn:    snapshot.Turn + 2,
			Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
				score := absInt(game.Distance(coord, contact.coord)-desired) * 12
				for _, threat := range carrierThreats {
					if threatDist := game.Distance(coord, threat.coord); threatDist < safeDistance {
						score += (safeDistance - threatDist) * 600
					}
				}
				return score
			}),
		}
	}

	// 岸基机群无法独立维持压制，或登陆已经开始时，MO 才西进支援；
	// 其他时候留在东线保护投送走廊，不把双航母固定绑在滩头附近。
	if s.coralJapanNeedsCarrierAirfieldSupport(snapshot) && coralMoresbyActive(snapshot, -1) {
		targetDist := minInt(radius, 10)
		if targetDist <= 0 {
			targetDist = 10
		}
		if nightOps(snapshot) {
			targetDist = maxInt(targetDist, 10)
		}
		return MovementIntent{
			Kind:       movementSupport,
			Objective:  coralMoresbyCoord,
			ReplanTurn: snapshot.Turn + 2,
			Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
				score := absInt(game.Distance(coord, coralMoresbyCoord)-targetDist)*16 + game.Distance(coord, coralMoresbyStrikeAnchor)*5
				for _, threat := range carrierThreats {
					if threatDist := game.Distance(coord, threat.coord); threatDist < safeDistance {
						score += (safeDistance - threatDist) * 600
					}
				}
				return score
			}),
		}
	}

	waypoint := s.coralPatrolWaypoint(snapshot, fleetIndex)
	return MovementIntent{
		Kind:       movementPatrol,
		ReplanTurn: snapshot.Turn + 4,
		Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
			return game.Distance(coord, waypoint) * 8
		}),
	}
}

func (s *HeuristicStrategy) newCoralEscortCarrierIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, previous MovementIntent) MovementIntent {
	safeDistance := s.profile.OpposingStrikeRadius + 1
	if safeDistance <= 0 {
		safeDistance = 9
	}
	carrierThreats := coralCarrierThreats(snapshot, memory)
	for _, threat := range carrierThreats {
		if game.Distance(fleet.Coord, threat.coord) <= safeDistance {
			return MovementIntent{
				Kind:          movementWithdraw,
				TargetFleetID: threat.id,
				ReplanTurn:    snapshot.Turn + 1,
				Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
					score := game.Distance(coord, "1424") * 2
					for _, item := range carrierThreats {
						if distance := game.Distance(coord, item.coord); distance < safeDistance+2 {
							score += (safeDistance + 2 - distance) * 600
						}
					}
					return score
				}),
			}
		}
	}

	escortID := s.assignment(fleet.FleetID).EscortFleetID
	escortID = coralJapanCoveredTransportID(snapshot, escortID)
	escortCoord := ""
	if escortID != "" {
		for _, own := range snapshot.OwnFleets() {
			if own.FleetID != escortID {
				continue
			}
			_, _, withdrawing := fleetRole(own)
			if !withdrawing {
				escortCoord = own.Coord
			}
			break
		}
	}
	objective := s.assignment(fleet.FleetID).Objective
	if escortCoord != "" {
		return MovementIntent{
			Kind:       movementEscort,
			Objective:  escortCoord,
			ReplanTurn: snapshot.Turn + 2,
			Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
				score := absInt(game.Distance(coord, escortCoord)-2) * 14
				if objective != "" {
					if objDist := game.Distance(coord, objective); objDist < 4 {
						score += (4 - objDist) * 120
					}
				}
				for _, threat := range carrierThreats {
					if threatDist := game.Distance(coord, threat.coord); threatDist < safeDistance+1 {
						score += (safeDistance + 1 - threatDist) * 600
					}
				}
				return score
			}),
		}
	}

	anchor := nearestFriendlyCarrier(snapshot, fleet)
	if anchor == "" {
		anchor = "1628"
	}
	return MovementIntent{
		Kind:       movementSupport,
		Objective:  anchor,
		ReplanTurn: snapshot.Turn + 3,
		Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
			score := absInt(game.Distance(coord, anchor)-3) * 10
			for _, threat := range carrierThreats {
				if threatDist := game.Distance(coord, threat.coord); threatDist < safeDistance+1 {
					score += (safeDistance + 1 - threatDist) * 600
				}
			}
			return score
		}),
	}
}

func (s *HeuristicStrategy) coralPatrolWaypoint(snapshot *Snapshot, fleetIndex int) string {
	return coralMainPatrolWaypoints[(snapshot.Turn/12+fleetIndex)%len(coralMainPatrolWaypoints)]
}

func coralCarrierThreats(snapshot *Snapshot, memory *Memory) []estimatedContact {
	result := []estimatedContact{}
	seen := map[string]bool{}
	for _, contact := range snapshot.Contacts() {
		if contact.Coord == "" || contact.ContactLevel < 3 || contact.ContactStaleTurns > 1 || !fleetHasCarrierContact(contact) {
			continue
		}
		seen[contact.FleetID] = true
		result = append(result, estimatedContact{id: contact.FleetID, coord: contact.Coord, stale: contact.ContactStaleTurns, value: 120})
	}
	if memory != nil {
		for id, contact := range memory.Contacts {
			stale := snapshot.Turn - contact.LastSeenTurn
			if seen[id] || contact.Coord == "" || contact.ContactLevel < 3 || stale < 0 || stale > 3 || !contactMemoryHasCarrier(contact) {
				continue
			}
			result = append(result, estimatedContact{id: id, coord: estimateContactCoord(contact, snapshot.Turn), stale: stale, value: 120})
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].stale != result[j].stale {
			return result[i].stale < result[j].stale
		}
		return result[i].id < result[j].id
	})
	return result
}

func bestCoralMainTarget(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup) estimatedContact {
	best := estimatedContact{}
	bestScore := -1 << 30
	consider := func(id, coord string, level, stale int, capitals []string) {
		if id == "" || coord == "" || level < 3 || stale > 6 {
			return
		}
		hasCarrier := false
		value := 0
		for _, kind := range capitals {
			switch kind {
			case "carrier":
				hasCarrier = true
				value += 300
			case "battleship":
				value += 120
			case "heavy_cruiser":
				value += 50
			}
		}
		if !hasCarrier && stale > 2 {
			return
		}
		if hasCarrier && !coralJapanCarrierRelevant(snapshot, fleet.Coord, coord) {
			return
		}
		if !hasCarrier {
			relevant := game.Distance(fleet.Coord, coord) <= 8 || snapshot.ShoreSupplies[coralMoresbyCoord] > 0 && game.Distance(coord, coralMoresbyCoord) <= 8
			for _, own := range coralJapanTransportFleets(snapshot) {
				if game.Distance(own.Coord, coord) <= 8 {
					relevant = true
					break
				}
			}
			if !relevant {
				return
			}
		}
		score := value*10 - stale*25 - game.Distance(fleet.Coord, coord)*3
		if score > bestScore || (score == bestScore && id < best.id) {
			best = estimatedContact{id: id, coord: coord, stale: stale, value: value}
			bestScore = score
		}
	}
	seen := map[string]bool{}
	for _, contact := range snapshot.Contacts() {
		seen[contact.FleetID] = true
		consider(contact.FleetID, contact.Coord, contact.ContactLevel, contact.ContactStaleTurns, contact.ContactCapitals)
	}
	if memory != nil {
		for id, contact := range memory.Contacts {
			if seen[id] {
				continue
			}
			stale := maxInt(0, snapshot.Turn-contact.LastSeenTurn)
			consider(id, estimateContactCoord(contact, snapshot.Turn), contact.ContactLevel, stale, contact.ContactCapitals)
		}
	}
	return best
}

func (s *HeuristicStrategy) coralFleetTargetScoreForRole(snapshot *Snapshot, origin, role string, fleet game.FleetGroup) int {
	score := 20 + fleet.ContactLevel*12 - fleet.ContactStaleTurns*12
	for _, capital := range fleet.ContactCapitals {
		score += s.profile.TargetValues[capital]
	}
	if fleetHasTransport(fleet) {
		score += 80
	}
	carrier := fleetHasCarrierContact(fleet)
	carrierRelevant := carrier && coralJapanCarrierRelevant(snapshot, origin, fleet.Coord)
	surfaceThreat := !carrier && fleet.ContactLevel >= 3 && fleet.ContactStaleTurns <= 2 && fleet.Coord != ""
	if surfaceThreat {
		surfaceThreat = snapshot.ShoreSupplies[coralMoresbyCoord] > 0 && game.Distance(fleet.Coord, coralMoresbyCoord) <= 6
		for _, own := range snapshot.OwnFleets() {
			if fleetHasTransport(own) && own.Coord != "" && game.Distance(own.Coord, fleet.Coord) <= 6 {
				surfaceThreat = true
				break
			}
		}
	}
	if role == "ground" {
		if surfaceThreat {
			return 3400000 + score
		}
		if carrierRelevant && (game.Distance(origin, fleet.Coord) <= 10 || game.Distance(fleet.Coord, coralMoresbyCoord) <= 10) {
			return 4000000 + score
		}
		if carrier {
			return 1200000 + score
		}
		if fleetHasCapitalContact(fleet, "battleship") {
			return 1800000 + score
		}
		return 1000000 + score
	}
	if surfaceThreat {
		return 3500000 + score
	}
	if carrierRelevant {
		return 4000000 + score
	}
	if carrier {
		return 1200000 + score
	}
	if fleetHasCapitalContact(fleet, "battleship") {
		return 2000000 + score
	}
	return 1000000 + score
}

func coralMoresbyActive(snapshot *Snapshot, minStrength int) bool {
	for _, airfield := range snapshot.Airfields {
		if airfield.Coord == coralMoresbyCoord && airfield.Faction != snapshot.Faction() {
			return airfield.Runways > 0 && airfield.Strength >= minStrength
		}
	}
	return false
}

func coralJapanLaeHealthy(snapshot *Snapshot) bool {
	for _, airfield := range snapshot.Airfields {
		if airfield.ID == "af-b-lae" && airfield.Faction == snapshot.Faction() {
			return airfield.Runways > 0 && airfield.Strength >= 1
		}
	}
	return false
}

func coralJapanActiveLandBombers(snapshot *Snapshot) int {
	count := 0
	for _, aircraft := range snapshot.GroundAircraft {
		if aircraft.Faction != snapshot.Faction() || aircraft.Damaged || aircraft.Seaplane {
			continue
		}
		if aircraft.Kind != "fighter" && aircraft.Kind != "recon" && groundAirfieldAvailable(snapshot, aircraft.CarrierID) {
			count++
		}
	}
	return count
}

func (s *HeuristicStrategy) coralJapanNeedsCarrierAirfieldSupport(snapshot *Snapshot) bool {
	if !coralMoresbyActive(snapshot, -1) {
		return false
	}
	if snapshot.Turn < 120 && coralJapanActiveLandBombers(snapshot) >= 4 {
		return false
	}
	airfield, ok := coralJapanMoresby(snapshot)
	return ok && (airfield.Coastal > 0 || airfield.Strength >= 0)
}

func (s *HeuristicStrategy) coralMainHoldsAirfieldStrikes(snapshot *Snapshot, memory *Memory) bool {
	if memory != nil && memory.CoralJapan != nil && memory.CoralJapan.Phase == "preserve" {
		return true
	}
	if !s.coralJapanNeedsCarrierAirfieldSupport(snapshot) {
		return true
	}
	for _, contact := range snapshot.Contacts() {
		if contact.Coord == "" || contact.ContactLevel < 3 || contact.ContactStaleTurns > 1 || !fleetHasCarrierContact(contact) {
			continue
		}
		if coralJapanCarrierRelevant(snapshot, "", contact.Coord) {
			return true
		}
	}
	return false
}

// planCoralJapanTransfers 在莱城健康时将拉包尔（0224）的零战与陆攻前推合流到前沿机场莱城（0910），
// 距莫尔兹比仅 8 hex，可携 3–4 架精锐零战护航高频轮番压制莫尔兹比跑道与防空机群。
func (s *HeuristicStrategy) planCoralJapanTransfers(snapshot *Snapshot, used map[string]bool) []game.Order {
	if !s.coralJapan() || !serviceOpen(snapshot) || !coralJapanLaeHealthy(snapshot) {
		return nil
	}
	var rabaul game.Airfield
	foundRabaul := false
	for _, af := range snapshot.Airfields {
		if af.ID == "af-b-rabaul" && af.Faction == snapshot.Faction() && af.Coord != "" {
			rabaul = af
			foundRabaul = true
			break
		}
	}
	if !foundRabaul || !groundAirfieldAvailable(snapshot, "af-b-rabaul") {
		return nil
	}
	distance := game.Distance(rabaul.Coord, coralLaeCoord)
	flightTurns := (distance + 1) / 2
	if snapshot.Clock != nil && snapshot.Clock.NightInTurns >= 0 && snapshot.Clock.NightInTurns < flightTurns+6 {
		return nil
	}

	byStatus := map[string][]game.AirUnit{}
	for _, aircraft := range snapshot.GroundAircraft {
		if aircraft.Faction != snapshot.Faction() || aircraft.CarrierID != "af-b-rabaul" || aircraft.Seaplane || aircraft.Kind == "recon" {
			continue
		}
		if used[aircraft.ID] || aircraft.TaskID != "" || aircraft.Damaged || aircraft.Maintenance > 0 || !assignableStatus(aircraft.Status) {
			continue
		}
		limit := game.SortieRangeForTask(aircraft.BaseRange, game.LoadoutTank, "transfer")
		if distance > limit {
			continue
		}
		byStatus[aircraft.Status] = append(byStatus[aircraft.Status], aircraft)
	}
	statuses := make([]string, 0, len(byStatus))
	for status := range byStatus {
		statuses = append(statuses, status)
	}
	sort.Strings(statuses)
	orders := []game.Order{}
	for _, status := range statuses {
		group := byStatus[status]
		sort.Slice(group, func(i, j int) bool {
			// 优先先把零战前推去莱城给现有陆攻提供护航
			if (group[i].Kind == "fighter") != (group[j].Kind == "fighter") {
				return group[i].Kind == "fighter"
			}
			return group[i].ID < group[j].ID
		})
		if len(group) > 6 {
			group = group[:6]
		}
		ids := groundIDs(group)
		orders = append(orders, game.Order{Type: "LAUNCH_TRANSFER", AircraftIDs: ids, Coord: coralLaeCoord})
		for _, id := range ids {
			used[id] = true
		}
	}
	return orders
}

func (s *HeuristicStrategy) planCoralJapanRecon(snapshot *Snapshot, memory *Memory, used map[string]bool) []game.Order {
	night := !serviceOpen(snapshot)
	if night && !s.profile.NightSeaplaneRecon {
		return nil
	}
	sources := coralReconSources(snapshot, used, night)
	active := marianasActiveReconHeadings(snapshot)
	orders := []game.Order{}
	for _, source := range sources {
		if night && !source.ground {
			continue
		}
		existing := active[source.id]
		for len(existing) < 2 && len(source.aircraft) > 0 {
			group := pickSameReconBatch(source.aircraft, 2)
			if len(group) == 0 {
				break
			}
			ids := carrierIDs(group)
			heading, width := s.coralReconSector(snapshot, memory, source, existing)
			if heading == "" || stringInSlice(heading, existing) {
				break
			}
			orders = append(orders, game.Order{Type: "LAUNCH_RECON", AircraftIDs: ids, Heading: heading, SectorWidth: width})
			reserveReadyLaunches(snapshot, ids)
			for _, id := range ids {
				used[id] = true
			}
			source.aircraft = filterUsedAircraft(source.aircraft, used)
			existing = append(existing, heading)
			memory.ReconOffset++
		}
	}
	return orders
}

func pickSameReconBatch(aircraft []game.AirUnit, maxCount int) []game.AirUnit {
	if len(aircraft) == 0 || maxCount <= 0 {
		return nil
	}
	first := aircraft[0]
	result := []game.AirUnit{first}
	for _, candidate := range aircraft[1:] {
		if len(result) >= maxCount {
			break
		}
		if candidate.Status == first.Status && candidate.DefinitionID == first.DefinitionID {
			result = append(result, candidate)
		}
	}
	return result
}

func coralReconSources(snapshot *Snapshot, used map[string]bool, night bool) []marianasReconSource {
	fleetByCarrier := carrierFleets(snapshot)
	bySource := map[string][]game.AirUnit{}
	if !night {
		for _, carrier := range snapshot.Aviation.Carriers {
			if !carrierAvailable(carrier) {
				continue
			}
			fleetID := fleetByCarrier[carrier.UnitID]
			for _, aircraft := range carrier.Aircraft {
				if fleetID == "" || used[aircraft.ID] || aircraft.TaskID != "" || aircraft.Damaged || aircraft.Maintenance > 0 || aircraft.Kind != "recon" || !assignableStatus(aircraft.Status) {
					continue
				}
				bySource[fleetID] = append(bySource[fleetID], aircraft)
			}
		}
	}
	sources := []marianasReconSource{}
	for _, fleet := range snapshot.OwnFleets() {
		if len(bySource[fleet.FleetID]) > 0 {
			sources = append(sources, marianasReconSource{id: fleet.FleetID, coord: fleet.Coord, aircraft: bySource[fleet.FleetID]})
		}
	}
	ground := map[string][]game.AirUnit{}
	for _, aircraft := range snapshot.GroundAircraft {
		if aircraft.Faction != snapshot.Faction() || !groundAirfieldAvailable(snapshot, aircraft.CarrierID) || used[aircraft.ID] || aircraft.TaskID != "" || aircraft.Damaged || aircraft.Maintenance > 0 || aircraft.Kind != "recon" || !assignableStatus(aircraft.Status) {
			continue
		}
		if night && !aircraft.Seaplane {
			continue
		}
		ground[aircraft.CarrierID] = append(ground[aircraft.CarrierID], aircraft)
	}
	ids := make([]string, 0, len(ground))
	for id := range ground {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		sources = append(sources, marianasReconSource{id: id, coord: groundAircraftCoord(snapshot, ground[id][0]), ground: true, aircraft: ground[id]})
	}
	for index := range sources {
		sort.Slice(sources[index].aircraft, func(i, j int) bool {
			left, right := sources[index].aircraft[i], sources[index].aircraft[j]
			if left.BaseRange != right.BaseRange {
				return left.BaseRange > right.BaseRange
			}
			return left.ID < right.ID
		})
	}
	return sources
}

func (s *HeuristicStrategy) coralReconSector(snapshot *Snapshot, memory *Memory, source marianasReconSource, existing []string) (string, int) {
	focus := "2838"
	if !source.ground {
		if custom := s.assignment(source.id).SearchCenter; custom != "" {
			focus = custom
		}
	} else if source.id == "af-b-deboyne" {
		focus = "2422"
	}

	type staleCandidate struct {
		coord string
		score int
	}
	candidates := []staleCandidate{}
	if memory != nil {
		for _, contact := range memory.Contacts {
			if contact.Coord == "" || contact.ContactLevel == 0 {
				continue
			}
			stale := snapshot.Turn - contact.LastSeenTurn
			if stale < 2 || stale > 12 {
				continue
			}
			coord := estimateContactCoord(contact, snapshot.Turn)
			score := stale*10 + contact.ContactLevel*4 - game.Distance(source.coord, coord)
			if contactMemoryHasCarrier(contact) {
				score += 100
			}
			candidates = append(candidates, staleCandidate{coord: coord, score: score})
		}
	}
	offset := memory.ReconOffset + stableSourceOffset(source.id)
	if len(candidates) > 0 {
		sort.Slice(candidates, func(i, j int) bool {
			if candidates[i].score != candidates[j].score {
				return candidates[i].score > candidates[j].score
			}
			return candidates[i].coord < candidates[j].coord
		})
		for attempts := 0; attempts < 3; attempts++ {
			base := headingBetween(source.coord, candidates[(offset+attempts)%len(candidates)].coord)
			heading := fanHeading(base, offset+attempts)
			if heading != "" && !stringInSlice(heading, existing) {
				return heading, 60
			}
		}
	}

	base := headingBetween(source.coord, focus)
	for attempts := 0; attempts < 3; attempts++ {
		heading := fanHeading(base, offset+attempts)
		if heading != "" && !stringInSlice(heading, existing) {
			return heading, 120
		}
	}
	for _, heading := range s.profile.SearchHeadings[snapshot.Faction()] {
		if !stringInSlice(heading, existing) {
			return heading, 120
		}
	}
	return "", 120
}
