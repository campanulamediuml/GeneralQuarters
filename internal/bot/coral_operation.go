package bot

import (
	"encoding/json"
	"sort"
	"strings"

	"generalquarters/internal/game"
)

const (
	coralScenarioMaxTurns      = 360
	coralUnloadInterval        = 6
	coralSupplyGoal            = 20
	coralSupplyBuffer          = 24
	coralFirstWaveTransports   = 5
	coralForwardHoldCoord      = "1616"
	coralLandingSafetyMargin   = 18
	coralSurfaceScreenCoord    = "2018"
	coralEndgamePreserveTurn   = 300
	coralEndgamePreserveAnchor = "2838"
)

func coralJapanTransportFleet(fleetID string) bool {
	return fleetID == "6DS" || strings.HasPrefix(fleetID, "6DS-s")
}

func coralJapanTransportShips(fleet game.FleetGroup) (int, int) {
	count, cargo := 0, 0
	for _, member := range fleet.Members {
		if !fleetHasDedicatedTransport(game.FleetGroup{Members: []game.Unit{member}}) {
			continue
		}
		count++
		cargo += maxInt(0, member.Card.Cargo)
	}
	return count, cargo
}

func coralJapanTransportFleets(snapshot *Snapshot) []game.FleetGroup {
	result := []game.FleetGroup{}
	for _, fleet := range snapshot.OwnFleets() {
		if !coralJapanTransportFleet(fleet.FleetID) {
			continue
		}
		_, _, withdrawing := fleetRole(fleet)
		if !withdrawing {
			result = append(result, fleet)
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].FleetID < result[j].FleetID })
	return result
}

func coralJapanRemainingCargo(snapshot *Snapshot) int {
	total := snapshot.ShoreSupplies[coralMoresbyCoord]
	for _, fleet := range coralJapanTransportFleets(snapshot) {
		_, cargo := coralJapanTransportShips(fleet)
		total += cargo
	}
	return total
}

func coralJapanActiveTransport(snapshot *Snapshot) (game.FleetGroup, bool) {
	fleets := coralJapanTransportFleets(snapshot)
	best := game.FleetGroup{}
	bestScore := -1
	for _, fleet := range fleets {
		_, cargo := coralJapanTransportShips(fleet)
		score := 0
		if fleet.FleetID == "6DS" {
			score += 2
		}
		if cargo > 0 {
			score += 4
		}
		if fleet.Destination == coralMoresbyCoord {
			score += 12
		}
		if fleet.Coord == coralMoresbyCoord {
			score += 20
		}
		if score > bestScore || score == bestScore && fleet.FleetID < best.FleetID {
			best, bestScore = fleet, score
		}
	}
	return best, best.FleetID != ""
}

func coralJapanCoveredTransportID(snapshot *Snapshot, fallback string) string {
	if active, ok := coralJapanActiveTransport(snapshot); ok {
		return active.FleetID
	}
	return fallback
}

func coralJapanMoresby(snapshot *Snapshot) (game.Airfield, bool) {
	for _, airfield := range snapshot.Airfields {
		if airfield.Coord == coralMoresbyCoord && airfield.Faction != snapshot.Faction() {
			return airfield, true
		}
	}
	return game.Airfield{}, false
}

func coralJapanMoresbySuppressed(snapshot *Snapshot) bool {
	airfield, ok := coralJapanMoresby(snapshot)
	return ok && (airfield.Strength < 0 || airfield.Runways <= 0)
}

func coralJapanEnemyAir(snapshot *Snapshot) []game.AirContact {
	if len(snapshot.EnemyAir) == 0 || string(snapshot.EnemyAir) == "null" {
		return nil
	}
	var contacts []game.AirContact
	if err := json.Unmarshal(snapshot.EnemyAir, &contacts); err != nil {
		return nil
	}
	return contacts
}

func coralJapanMoresbyCAPThreat(snapshot *Snapshot) bool {
	for _, contact := range coralJapanEnemyAir(snapshot) {
		if contact.Kind != "cap" || contact.Coord == "" || game.Distance(contact.Coord, coralMoresbyCoord) > 1 {
			continue
		}
		if contact.SizeBand == game.AirSizeLarge || contact.Count > 2 {
			return true
		}
	}
	return false
}

func coralJapanSurfaceContacts(snapshot *Snapshot, memory *Memory) []estimatedContact {
	result := []estimatedContact{}
	seen := map[string]bool{}
	for _, contact := range snapshot.Contacts() {
		seen[contact.FleetID] = true
		if contact.Coord == "" || contact.ContactLevel < 3 || contact.ContactStaleTurns > 2 || fleetHasCarrierContact(contact) {
			continue
		}
		result = append(result, estimatedContact{id: contact.FleetID, coord: contact.Coord, stale: contact.ContactStaleTurns})
	}
	if memory != nil {
		for id, contact := range memory.Contacts {
			stale := snapshot.Turn - contact.LastSeenTurn
			if seen[id] || contact.Coord == "" || contact.ContactLevel < 3 || stale < 0 || stale > 4 {
				continue
			}
			carrier := false
			for _, kind := range contact.ContactCapitals {
				carrier = carrier || kind == "carrier"
			}
			if !carrier {
				result = append(result, estimatedContact{id: id, coord: estimateContactCoord(contact, snapshot.Turn), stale: stale})
			}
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

func coralJapanLandingSurfaceThreat(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup) (estimatedContact, bool) {
	best := estimatedContact{}
	bestScore := 1 << 30
	for _, contact := range coralJapanSurfaceContacts(snapshot, memory) {
		fleetDistance := game.Distance(fleet.Coord, contact.coord)
		beachDistance := game.Distance(coralMoresbyCoord, contact.coord)
		if fleetDistance > 8 && beachDistance > 7 {
			continue
		}
		score := minInt(fleetDistance, beachDistance)*10 + contact.stale
		if score < bestScore || score == bestScore && contact.id < best.id {
			best, bestScore = contact, score
		}
	}
	return best, best.id != ""
}

func (s *HeuristicStrategy) coralJapanLandingCarrierThreat(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup) bool {
	radius := s.profile.OpposingStrikeRadius + 2
	if radius <= 0 {
		radius = 10
	}
	for _, threat := range coralCarrierThreats(snapshot, memory) {
		if game.Distance(fleet.Coord, threat.coord) <= radius || game.Distance(coralMoresbyCoord, threat.coord) <= radius {
			return true
		}
	}
	return false
}

func (s *HeuristicStrategy) coralJapanTransportCoverReady(snapshot *Snapshot, fleet game.FleetGroup) bool {
	for _, task := range snapshot.Aviation.Tasks {
		if task.Kind != "cover" || task.Retired || task.TargetCoord != fleet.Coord {
			continue
		}
		for _, aircraft := range task.Aircraft {
			if !aircraft.Returning && !aircraft.Damaged {
				return true
			}
		}
	}
	for _, own := range snapshot.OwnFleets() {
		carrier, _, withdrawing := fleetRole(own)
		radius := coverRadiusForFleet(snapshot, own.FleetID)
		if !carrier || withdrawing || radius <= 0 || game.Distance(own.Coord, fleet.Coord) > radius {
			continue
		}
		fleetByCarrier := carrierFleets(snapshot)
		for _, status := range snapshot.Aviation.Carriers {
			if fleetByCarrier[status.UnitID] != own.FleetID || !carrierAvailable(status) {
				continue
			}
			for _, aircraft := range status.Aircraft {
				if aircraft.Kind == "fighter" && !aircraft.Damaged && aircraft.Maintenance == 0 {
					return true
				}
			}
		}
	}
	return false
}

func coralJapanAverageMoveCycle(fleet game.FleetGroup) float64 {
	total := 0
	for _, interval := range fleet.MoveCycle {
		if interval > 0 {
			total += interval
		}
	}
	if total == 0 || len(fleet.MoveCycle) == 0 {
		return 6.25
	}
	return float64(total) / float64(len(fleet.MoveCycle))
}

func coralJapanLandingTimeAllows(snapshot *Snapshot, fleet game.FleetGroup, target int) bool {
	remainingSupply := maxInt(0, target-snapshot.ShoreSupplies[coralMoresbyCoord])
	transportCount, _ := coralJapanTransportShips(fleet)
	if fleet.FleetID == "6DS" {
		transportCount = minInt(transportCount, coralFirstWaveTransports)
	}
	if transportCount <= 0 {
		transportCount = 1
	}
	waves := (remainingSupply + transportCount - 1) / transportCount
	distance := game.Distance(fleet.Coord, coralMoresbyCoord)
	travel := int(float64(distance)*coralJapanAverageMoveCycle(fleet) + 0.999)
	travel += distance / 3
	needed := travel + waves*coralUnloadInterval + coralLandingSafetyMargin
	return snapshot.Turn+needed <= coralScenarioMaxTurns
}

// coralJapanLandingSafe 是出发前和途中都要满足的条件：货够、掌握莫尔兹比情报、岸炮清零、滩头没有敌方 CAP、
// 没有航母 / 水面 / 空中威胁、运输队有掩护。机场是否被压制和时间预算只决定能不能出发，见 coralJapanLandingReady。
func (s *HeuristicStrategy) coralJapanLandingSafe(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup) bool {
	if coralJapanRemainingCargo(snapshot) < coralSupplyGoal {
		return false
	}
	airfield, ok := coralJapanMoresby(snapshot)
	if !ok || airfield.Coastal > 0 || coralJapanMoresbyCAPThreat(snapshot) {
		return false
	}
	if s.coralJapanLandingCarrierThreat(snapshot, memory, fleet) {
		return false
	}
	for _, contact := range coralJapanEnemyAir(snapshot) {
		if (contact.SizeBand == game.AirSizeLarge || contact.Count >= 5) && contact.Coord != "" && game.Distance(contact.Coord, fleet.Coord) <= 4 {
			return false
		}
	}
	if _, threatened := coralJapanLandingSurfaceThreat(snapshot, memory, fleet); threatened {
		return false
	}
	return s.coralJapanTransportCoverReady(snapshot, fleet)
}

// coralJapanLandingReady 判断运输队能不能出发去莫尔兹比：航道安全、机场已被压制，并且时间还够投送。
func (s *HeuristicStrategy) coralJapanLandingReady(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup) bool {
	return s.coralJapanLandingSafe(snapshot, memory, fleet) && coralJapanMoresbySuppressed(snapshot) &&
		(coralJapanLandingTimeAllows(snapshot, fleet, coralSupplyBuffer) || coralJapanLandingTimeAllows(snapshot, fleet, coralSupplyGoal))
}

func coralJapanLandingUnderway(memory *Memory) bool {
	return memory != nil && memory.CoralJapan != nil && memory.CoralJapan.LandingUnderway
}

// coralJapanTransportWaitsOffshore：已经出发的运输队走到了港外，可机场还没被压住。这时既不进港也不回头，
// 原地等下一个压制窗口。光把目的地定成原地不够——planMovement 只在目的地变了的时候才下命令，
// 去莫尔兹比的自动航行还在生效，所以那边还要照这个判断把航行取消掉。
func (s *HeuristicStrategy) coralJapanTransportWaitsOffshore(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, objective string) bool {
	return objective == coralMoresbyCoord && fleet.Coord != objective && game.Distance(fleet.Coord, objective) <= 1 &&
		!coralJapanMoresbySuppressed(snapshot) && !s.coralTransportShouldHold(snapshot, memory, fleet, objective)
}

func (s *HeuristicStrategy) coralJapanReserveShouldCommit(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup) bool {
	if snapshot.ShoreSupplies[coralMoresbyCoord] >= coralSupplyBuffer || coralJapanBeachCrisis(snapshot, memory) {
		return false
	}
	for _, main := range coralJapanTransportFleets(snapshot) {
		if main.FleetID != "6DS" {
			continue
		}
		_, cargo := coralJapanTransportShips(main)
		if cargo > 0 && main.Destination == coralMoresbyCoord {
			return false
		}
	}
	return s.coralJapanLandingReady(snapshot, memory, fleet)
}

func (s *HeuristicStrategy) coralTransportShouldHold(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, objective string) bool {
	_, cargo := coralJapanTransportShips(fleet)
	if snapshot.ShoreSupplies[objective] >= coralSupplyBuffer || cargo <= 0 {
		return true
	}
	if coralJapanRemainingCargo(snapshot) < coralSupplyGoal {
		return true
	}
	if s.assignment(fleet.FleetID).Role == "transport_reserve" {
		return !s.coralJapanReserveShouldCommit(snapshot, memory, fleet)
	}
	// 已经出发的运输队不再每回合重问“现在能不能登陆”。机场强度在 0 附近抖动是常态（空袭压下去、
	// 工程兵修回来），时间预算的估算到了临界处也会一格一翻；每回合都按它掉头，运输队就会在半路和
	// 待机点之间来回折返直到终局。出发后只对真正的威胁反应，走到港外等下一个压制窗口。
	if snapshot.Turn < coralEndgamePreserveTurn && coralJapanLandingUnderway(memory) && s.coralJapanLandingSafe(snapshot, memory, fleet) {
		return false
	}
	return !s.coralJapanLandingReady(snapshot, memory, fleet)
}

func (s *HeuristicStrategy) updateCoralJapanOperation(snapshot *Snapshot, memory *Memory) {
	if !s.coralJapan() || memory == nil {
		return
	}
	if memory.CoralJapan == nil {
		memory.CoralJapan = &CoralJapanState{}
	}
	state := memory.CoralJapan
	supplies := snapshot.ShoreSupplies[coralMoresbyCoord]
	if supplies < state.LastOwnSupplies {
		state.LastSupplyDropTurn = snapshot.Turn
	}
	state.LastOwnSupplies = supplies
	if coralJapanMoresbySuppressed(snapshot) {
		if state.SuppressedSince == 0 {
			state.SuppressedSince = snapshot.Turn
		}
	} else {
		state.SuppressedSince = 0
	}
	state.LandingCommitted = state.LandingUnderway
	for _, fleet := range coralJapanTransportFleets(snapshot) {
		if fleet.Coord == coralMoresbyCoord || fleet.Destination == coralMoresbyCoord {
			state.LandingCommitted, state.LandingUnderway = true, true
			break
		}
	}
	if state.LandingUnderway && (supplies >= coralSupplyBuffer || coralJapanRemainingCargo(snapshot) < coralSupplyGoal || len(coralJapanTransportFleets(snapshot)) == 0) {
		state.LandingUnderway = false
	}
	switch {
	case supplies > 0 && coralJapanBeachCrisis(snapshot, memory):
		state.Phase = "defend"
	case supplies >= coralSupplyGoal && snapshot.Turn >= coralEndgamePreserveTurn:
		state.Phase = "preserve"
	case supplies > 0:
		state.Phase = "defend"
	case state.LandingCommitted:
		state.Phase = "land"
	case coralJapanMoresbySuppressed(snapshot):
		state.Phase = "ready"
	default:
		state.Phase = "suppress"
	}
}

func coralJapanPhaseRationale(state *CoralJapanState) string {
	if state == nil {
		return ""
	}
	switch state.Phase {
	case "ready":
		return "莫尔兹比已被压制，等待岸炮清零、航道安全与空中掩护就位"
	case "land":
		return "登陆条件成熟，第一梯队进入莫尔兹比，预备运输队继续待机"
	case "defend":
		return "保护投送走廊和滩头库存，舰队不固定驻守物资格"
	case "preserve":
		return "投送目标已达成，保存航母和剩余运输船直至终局"
	default:
		return "运输队前推待机，岸基航空兵压制莫尔兹比并优先清除岸炮"
	}
}

func coralJapanBeachCrisis(snapshot *Snapshot, memory *Memory) bool {
	if snapshot.ShoreSupplies[coralMoresbyCoord] <= 0 {
		return false
	}
	if memory != nil && memory.CoralJapan != nil {
		drop := memory.CoralJapan.LastSupplyDropTurn
		if drop > 0 && snapshot.Turn-drop <= 4 {
			return true
		}
	}
	for _, contact := range coralJapanSurfaceContacts(snapshot, memory) {
		if game.Distance(contact.coord, coralMoresbyCoord) <= 6 {
			return true
		}
	}
	for _, contact := range coralJapanEnemyAir(snapshot) {
		if contact.SizeBand != game.AirSizeLarge && contact.Count < 5 {
			continue
		}
		if contact.TargetCoord == coralMoresbyCoord || contact.Coord != "" && game.Distance(contact.Coord, coralMoresbyCoord) <= 2 {
			return true
		}
	}
	return false
}

func coralJapanLandingOperationActive(snapshot *Snapshot) bool {
	if snapshot.ShoreSupplies[coralMoresbyCoord] > 0 {
		return true
	}
	for _, fleet := range coralJapanTransportFleets(snapshot) {
		_, cargo := coralJapanTransportShips(fleet)
		if cargo > 0 && (fleet.Coord == coralMoresbyCoord || fleet.Destination == coralMoresbyCoord) {
			return true
		}
	}
	return false
}

func (s *HeuristicStrategy) planCoralJapanOrganization(snapshot *Snapshot, memory *Memory) ([]game.Order, map[string]bool) {
	if !s.coralJapan() || snapshot.Phase != game.PhaseBattle {
		return nil, nil
	}
	for _, fleet := range snapshot.OwnFleets() {
		if fleet.FleetID != "6S" {
			continue
		}
		carrier, _, withdrawing := fleetRole(fleet)
		if !carrier || withdrawing || len(fleet.Members) < 2 {
			continue
		}
		ids := []string{}
		escorts := 0
		for _, member := range fleet.Members {
			if game.IsCarrier(&member) {
				continue
			}
			if member.Type == "DD" {
				escorts++
				continue
			}
			ids = append(ids, member.ID)
		}
		if escorts == 0 && len(ids) > 0 {
			ids = ids[:len(ids)-1]
		}
		if len(ids) > 0 && len(ids) < len(fleet.Members) {
			sort.Strings(ids)
			return []game.Order{{Type: "SPLIT_FLEET", UnitID: fleet.ID, SplitIDs: ids}}, map[string]bool{"6S": true}
		}
	}
	for _, fleet := range coralJapanTransportFleets(snapshot) {
		if fleet.FleetID != "6DS" || fleet.Coord == coralMoresbyCoord || !s.coralJapanLandingReady(snapshot, memory, fleet) {
			continue
		}
		transports := []string{}
		for _, member := range fleet.Members {
			if fleetHasDedicatedTransport(game.FleetGroup{Members: []game.Unit{member}}) {
				transports = append(transports, member.ID)
			}
		}
		if len(transports) <= coralFirstWaveTransports {
			continue
		}
		sort.Strings(transports)
		reserve := append([]string(nil), transports[coralFirstWaveTransports:]...)
		// 拆出的预备队和留下的第一波都要各自满足护航要求（每 2 艘运输船 1 艘护航舰）：
		// 给预备队配足自己的驱逐舰，主队留下巡洋舰和其余驱逐舰；护航舰不够就不拆。
		destroyers := []string{}
		otherEscorts := 0
		for _, member := range fleet.Members {
			if fleetHasDedicatedTransport(game.FleetGroup{Members: []game.Unit{member}}) || game.IsCarrier(&member) {
				continue
			}
			if member.Type == "DD" {
				destroyers = append(destroyers, member.ID)
			} else {
				otherEscorts++
			}
		}
		reserveEscorts := (len(reserve) + 1) / 2
		mainEscorts := (len(transports) - len(reserve) + 1) / 2
		if len(destroyers) < reserveEscorts || len(destroyers)-reserveEscorts+otherEscorts < mainEscorts {
			continue
		}
		sort.Strings(destroyers)
		reserve = append(reserve, destroyers[:reserveEscorts]...)
		sort.Strings(reserve)
		return []game.Order{{Type: "SPLIT_FLEET", UnitID: fleet.ID, SplitIDs: reserve}}, map[string]bool{"6DS": true}
	}
	return nil, nil
}

func (s *HeuristicStrategy) newCoralJapanSurfaceScreenIntent(snapshot *Snapshot, memory *Memory, fleet game.FleetGroup, previous MovementIntent) MovementIntent {
	protected := coralTransportHoldCoord
	if active, ok := coralJapanActiveTransport(snapshot); ok {
		protected = active.Coord
	}
	if snapshot.ShoreSupplies[coralMoresbyCoord] > 0 {
		protected = coralMoresbyCoord
	}
	best := estimatedContact{}
	bestScore := 1 << 30
	for _, contact := range coralJapanSurfaceContacts(snapshot, memory) {
		distance := game.Distance(contact.coord, protected)
		beachDistance := game.Distance(contact.coord, coralMoresbyCoord)
		if distance > 12 && (snapshot.ShoreSupplies[coralMoresbyCoord] == 0 || beachDistance > 10) {
			continue
		}
		score := minInt(distance, beachDistance)*10 + contact.stale
		if score < bestScore || score == bestScore && contact.id < best.id {
			best, bestScore = contact, score
		}
	}
	if best.id != "" {
		urgent := nightOps(snapshot) || game.Distance(best.coord, protected) <= 5 || snapshot.ShoreSupplies[coralMoresbyCoord] > 0 && game.Distance(best.coord, coralMoresbyCoord) <= 6
		if urgent {
			destination := best.coord
			if !botCoordPassable(snapshot, destination, false) && !surfaceFleetCanEnter(snapshot, destination) {
				destination = s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
					return game.Distance(coord, best.coord) * 20
				})
			}
			return MovementIntent{Kind: movementNightIntercept, TargetFleetID: best.id, Objective: coralMoresbyCoord, Destination: destination, ReplanTurn: snapshot.Turn + 1}
		}
		return MovementIntent{Kind: movementScreen, TargetFleetID: best.id, Objective: coralMoresbyCoord, ReplanTurn: snapshot.Turn + 1,
			Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
				return game.Distance(coord, best.coord)*6 + absInt(game.Distance(coord, protected)-3)*8
			})}
	}
	airfield, airfieldKnown := coralJapanMoresby(snapshot)
	bombardmentCommitted := previous.Kind == movementNightIntercept && previous.Destination == coralMoresbyCoord
	carrierThreat := false
	for _, threat := range coralCarrierThreats(snapshot, memory) {
		if game.Distance(threat.coord, fleet.Coord) <= 10 || game.Distance(threat.coord, coralMoresbyCoord) <= 10 {
			carrierThreat = true
			break
		}
	}
	if airfieldKnown && (airfield.Coastal > 0 || !coralJapanMoresbySuppressed(snapshot)) && !coralJapanLandingOperationActive(snapshot) &&
		(nightOps(snapshot) || bombardmentCommitted) && !carrierThreat && !coralJapanMoresbyCAPThreat(snapshot) {
		return MovementIntent{Kind: movementNightIntercept, Objective: coralMoresbyCoord, Destination: coralMoresbyCoord, ReplanTurn: snapshot.Turn + 1}
	}
	return MovementIntent{Kind: movementScreen, Objective: coralMoresbyCoord, ReplanTurn: snapshot.Turn + 2,
		Destination: s.scoredMovementDestination(snapshot, fleet, previous, func(coord string) int {
			return game.Distance(coord, coralSurfaceScreenCoord)*8 + absInt(game.Distance(coord, protected)-4)*5
		})}
}

func (s *HeuristicStrategy) planCoralJapanBeachCover(snapshot *Snapshot, memory *Memory, used map[string]bool) []game.Order {
	if !s.coralJapan() || !serviceOpen(snapshot) || nightOps(snapshot) || !coralJapanLandingOperationActive(snapshot) {
		return nil
	}
	desired := 2
	if coralJapanBeachCrisis(snapshot, memory) {
		desired = 4
	}
	current := 0
	for _, task := range snapshot.Aviation.Tasks {
		if task.Kind == "cover" && !task.Retired && game.Distance(task.TargetCoord, coralMoresbyCoord) <= 1 {
			current += len(task.Aircraft)
		}
	}
	missing := desired - current
	if missing <= 0 {
		return nil
	}
	// 掩护只能指向己方舰队或己方机场：认滩头上（或紧邻）的己方登陆编队；
	// 滩头机场已被我方占领时也可以直接掩护机场。两者都没有就不派。
	targetFleet := ""
	for _, fleet := range snapshot.OwnFleets() {
		if fleet.FleetID != "MO" && game.Distance(fleet.Coord, coralMoresbyCoord) <= 1 {
			targetFleet = fleet.FleetID
			if targetFleet == "" {
				targetFleet = fleet.ID
			}
			break
		}
	}
	ownAirfield := false
	for _, airfield := range snapshot.Airfields {
		if airfield.Coord == coralMoresbyCoord && airfield.Faction == snapshot.Faction() {
			ownAirfield = true
			break
		}
	}
	if targetFleet == "" && !ownAirfield {
		return nil
	}
	fleetByCarrier := carrierFleets(snapshot)
	origin := ""
	for _, fleet := range snapshot.OwnFleets() {
		if fleet.FleetID == "MO" {
			origin = fleet.Coord
			break
		}
	}
	if origin == "" {
		return nil
	}
	distance := game.Distance(origin, coralMoresbyCoord)
	groups := map[capKey][]game.AirUnit{}
	for _, carrier := range snapshot.Aviation.Carriers {
		if !carrierAvailable(carrier) || fleetByCarrier[carrier.UnitID] != "MO" {
			continue
		}
		for _, aircraft := range carrier.Aircraft {
			if aircraft.Kind != "fighter" || used[aircraft.ID] || aircraft.TaskID != "" || aircraft.Damaged || aircraft.Maintenance > 0 || !assignableStatus(aircraft.Status) {
				continue
			}
			rangeWithTank := game.SortieRangeForTask(aircraft.BaseRange, game.LoadoutTank, "cover")
			if distance > rangeWithTank/2-2 || !s.waveNightSafe(snapshot, distance, nil, nil) {
				continue
			}
			key := capKey{owner: "MO", definition: aircraft.DefinitionID, status: aircraft.Status}
			groups[key] = append(groups[key], aircraft)
		}
	}
	for _, key := range capKeysFor(groups, "MO") {
		if missing <= 0 {
			break
		}
		aircraft := groups[key]
		if len(aircraft) > missing {
			aircraft = aircraft[:missing]
		}
		ids := carrierIDs(aircraft)
		reserveReadyLaunches(snapshot, ids)
		for _, id := range ids {
			used[id] = true
		}
		missing -= len(ids)
		return []game.Order{
			{Type: "LAUNCH_COVER", AircraftIDs: ids, Coord: coralMoresbyCoord, TargetFleetID: targetFleet},
			{Type: "SET_AIR_CYCLE", AircraftIDs: ids, Cycle: true},
		}
	}
	return nil
}

func coralJapanCarrierRelevant(snapshot *Snapshot, origin, coord string) bool {
	if origin != "" && game.Distance(origin, coord) <= 14 || game.Distance(coord, coralMoresbyCoord) <= 12 {
		return true
	}
	for _, fleet := range coralJapanTransportFleets(snapshot) {
		if game.Distance(fleet.Coord, coord) <= 10 {
			return true
		}
	}
	return false
}
