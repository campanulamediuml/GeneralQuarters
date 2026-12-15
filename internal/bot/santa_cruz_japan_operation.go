package bot

import (
	"math"

	"generalquarters/internal/game"
)

const (
	santaCruzJPSearchPhase     = "search"
	santaCruzJPCarrierPhase    = "carrier_battle"
	santaCruzJPIslandPhase     = "island_suppression"
	santaCruzJPProtectPhase    = "protect_score"
	santaCruzJPLastGamblePhase = "last_gamble"
)

func (s *HeuristicStrategy) updateSantaCruzJapanOperation(snapshot *Snapshot, memory *Memory) {
	if memory == nil {
		return
	}
	if memory.SantaCruzJapan == nil {
		memory.SantaCruzJapan = &SantaCruzJapanState{}
	}
	operation := memory.SantaCruzJapan
	operation.CarrierTargetFleetID = santaCruzJapanCarrierTarget(snapshot, operation.CarrierTargetFleetID)

	kondoPresent := false
	convoyHasCargo := false
	for _, fleet := range snapshot.OwnFleets() {
		if fleet.FleetID == "KONDO" {
			_, _, withdrawing := fleetRole(fleet)
			kondoPresent = !withdrawing
		}
		if fleet.FleetID == "RABAUL-CONVOY" && santaCruzFleetHasCargo(fleet) {
			convoyHasCargo = true
		}
	}
	if !kondoPresent {
		operation.KondoCommitted = false
	}
	if !convoyHasCargo {
		operation.ConvoyCommitted = false
	}

	switch {
	case santaCruzJPLastGamble(snapshot):
		operation.Phase = santaCruzJPLastGamblePhase
	case santaCruzJPProtectingScore(snapshot):
		operation.Phase = santaCruzJPProtectPhase
	case santaCruzJapanHasFreshCarrierContact(snapshot):
		operation.Phase = santaCruzJPCarrierPhase
	case operation.KondoCommitted || operation.ConvoyCommitted || snapshot.EnemyBaseSupplies[santaCruzHendersonCoord] > 0 || santaCruzJPHendersonSuppressed(snapshot) || santaCruzJPHendersonNeedsRecon(snapshot):
		operation.Phase = santaCruzJPIslandPhase
	default:
		operation.Phase = santaCruzJPSearchPhase
	}
}

func santaCruzJapanPhaseRationale(phase string) string {
	switch phase {
	case santaCruzJPCarrierPhase:
		return "集中四航母攻击同一美军航母，近藤继续准备夜间作战窗口"
	case santaCruzJPIslandPhase:
		return "联动岸轰、白昼空袭和运输突击，持续压制瓜岛"
	case santaCruzJPProtectPhase:
		return "保护塔萨法隆加现存物资，不为追击扩大风险"
	case santaCruzJPLastGamblePhase:
		return "终局比分落后，集中剩余兵力和运输船抢分"
	default:
		return "展开远程侦察，前推岸基航空兵并等待决战窗口"
	}
}

func santaCruzJapanCarrierTarget(snapshot *Snapshot, previous string) string {
	if previous != "" {
		if contact, ok := santaCruzJapanCarrierContact(snapshot, previous); ok && contact.ContactStaleTurns <= 1 {
			return previous
		}
	}
	origin := santaCruzJPMainPatrolWaypoints[0]
	for _, fleet := range snapshot.OwnFleets() {
		if fleet.FleetID == "NAGUMO" {
			origin = fleet.Coord
			break
		}
	}
	bestID := ""
	bestScore := -1 << 30
	for _, contact := range snapshot.Contacts() {
		if contact.Coord == "" || contact.ContactLevel < 3 || contact.ContactStaleTurns > 1 || !fleetHasCarrierContact(contact) {
			continue
		}
		score := contact.ContactLevel*20 - contact.ContactStaleTurns*60 - game.Distance(origin, contact.Coord)*8
		for _, member := range contact.Members {
			if !game.IsCarrier(&member) {
				continue
			}
			switch member.ObservedDamage {
			case "light":
				score += 20
			case "heavy":
				score += 80
			case "crippled":
				score += 140
			}
		}
		if score > bestScore || score == bestScore && contact.FleetID < bestID {
			bestID, bestScore = contact.FleetID, score
		}
	}
	return bestID
}

func santaCruzJapanCarrierContact(snapshot *Snapshot, fleetID string) (game.FleetGroup, bool) {
	for _, contact := range snapshot.Contacts() {
		if contact.FleetID == fleetID && contact.Coord != "" && contact.ContactLevel >= 3 && fleetHasCarrierContact(contact) {
			return contact, true
		}
	}
	return game.FleetGroup{}, false
}

func santaCruzJapanHasFreshCarrierContact(snapshot *Snapshot) bool {
	for _, contact := range snapshot.Contacts() {
		if contact.Coord != "" && contact.ContactLevel >= 3 && contact.ContactStaleTurns <= 1 && fleetHasCarrierContact(contact) {
			return true
		}
	}
	return false
}

func (s *HeuristicStrategy) santaCruzJapanLockedStrikeTarget(snapshot *Snapshot, memory *Memory, own game.FleetGroup, available []game.AirUnit, role string) (strikeTarget, bool) {
	if role != "main" && role != "carrier_div2" || memory == nil || memory.SantaCruzJapan == nil {
		return strikeTarget{}, false
	}
	contact, ok := santaCruzJapanCarrierContact(snapshot, memory.SantaCruzJapan.CarrierTargetFleetID)
	if !ok || contact.ContactStaleTurns > 1 {
		return strikeTarget{}, false
	}
	distance := game.Distance(own.Coord, contact.Coord)
	if !nightAllows(snapshot, distance) || !s.anyStrikeAircraftInRange(available, distance, game.StrikeTargetShip) {
		return strikeTarget{}, false
	}
	return strikeTarget{fleet: contact}, true
}

func santaCruzJPHendersonNeedsRecon(snapshot *Snapshot) bool {
	for _, airfield := range snapshot.Airfields {
		if airfield.Coord == santaCruzHendersonCoord || airfield.ID == santaCruzHendersonAirfieldID {
			return airfield.BDAPending || airfield.StaleTurns > 6
		}
	}
	return false
}

func santaCruzJPLastGamble(snapshot *Snapshot) bool {
	if snapshot.Turn < 300 {
		return false
	}
	faction := snapshot.Faction()
	return snapshot.Scores[faction] < snapshot.Scores[game.OppositeFaction(faction)]
}

func santaCruzJPProtectingScore(snapshot *Snapshot) bool {
	if snapshot.Turn < 240 || snapshot.BaseSupplies[santaCruzTassafarongaCoord] <= 0 {
		return false
	}
	faction := snapshot.Faction()
	return snapshot.Scores[faction] > snapshot.Scores[game.OppositeFaction(faction)]
}

func santaCruzJPKondoFuelAllows(fleet game.FleetGroup) bool {
	minimumFuel := -1
	for _, member := range fleet.Members {
		if member.Strength <= 0 || member.Card.FuelCapacity <= 0 {
			continue
		}
		if minimumFuel < 0 || member.Fuel < minimumFuel {
			minimumFuel = member.Fuel
		}
	}
	if minimumFuel < 0 {
		return true
	}
	interval := fleet.MoveInterval
	if interval <= 0 && len(fleet.MoveCycle) > 0 {
		total := 0
		for _, turn := range fleet.MoveCycle {
			total += turn
		}
		interval = int(math.Round(float64(total) / float64(len(fleet.MoveCycle))))
	}
	if interval <= 0 {
		interval = 3
	}
	outbound := game.Distance(fleet.Coord, santaCruzHendersonCoord)
	homeward := game.Distance(santaCruzHendersonCoord, santaCruzJPKondoHoldCoord)
	return minimumFuel >= (outbound+homeward)*interval+12
}

func santaCruzJPKondoBlocked(snapshot *Snapshot, kondo game.FleetGroup) bool {
	if game.Distance(kondo.Coord, santaCruzHendersonCoord) <= 2 {
		return false
	}
	for _, contact := range snapshot.Contacts() {
		if contact.Coord == "" || contact.ContactLevel < 3 || contact.ContactStaleTurns > 1 || !fleetHasCapitalContact(contact, "battleship") {
			continue
		}
		if game.Distance(contact.Coord, santaCruzHendersonCoord) <= 2 {
			return true
		}
	}
	return false
}

func santaCruzJPSlowConvoyWindow(snapshot *Snapshot, memory *Memory) bool {
	if memory != nil && memory.SantaCruzJapan != nil && (memory.SantaCruzJapan.ConvoyCommitted || memory.SantaCruzJapan.KondoCommitted) {
		return true
	}
	if santaCruzJPHendersonSuppressed(snapshot) || santaCruzJPLastGamble(snapshot) {
		return true
	}
	if memory == nil {
		return false
	}
	for _, contact := range snapshot.Contacts() {
		if contact.Coord == "" || contact.ContactLevel < 3 || contact.ContactStaleTurns > 2 || !fleetHasCapitalContact(contact, "battleship") || game.Distance(contact.Coord, santaCruzTassafarongaCoord) > 8 {
			continue
		}
		if memory.Contacts[contact.FleetID].Targeted {
			return true
		}
	}
	return false
}
