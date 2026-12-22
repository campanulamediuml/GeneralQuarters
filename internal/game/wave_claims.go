package game

import (
	"fmt"
	"math"
	"sort"
)

const japaneseWaveClaimRate = 0.12

type waveShipClaimResult struct {
	Sunk      int
	SunkTypes map[string]int
}

func japaneseWaveClaimMinimum(scale int) int {
	if scale <= 0 {
		return 0
	}
	return int(math.Floor(float64(scale)*japaneseWaveClaimRate + 0.5))
}

func waveClaimCandidates(ships []Unit) ([]Unit, bool) {
	carriers := make([]Unit, 0, len(ships))
	for _, ship := range ships {
		if isCarrierType(ship.Type) {
			carriers = append(carriers, ship)
		}
	}
	if len(carriers) > 0 {
		sort.Slice(carriers, func(i, j int) bool { return carriers[i].ID < carriers[j].ID })
		return carriers, true
	}
	candidates := append([]Unit(nil), ships...)
	sort.Slice(candidates, func(i, j int) bool {
		left, right := strikeShipWeight(candidates[i].Type), strikeShipWeight(candidates[j].Type)
		if left != right {
			return left > right
		}
		return candidates[i].ID < candidates[j].ID
	})
	return candidates, false
}

func ensureWaveClaimContact(state *State, observer, fleetID string, ships []Unit) *FleetContact {
	if state.Contacts == nil {
		state.Contacts = map[string]map[string]*FleetContact{}
	}
	if state.Contacts[observer] == nil {
		state.Contacts[observer] = map[string]*FleetContact{}
	}
	contact := state.Contacts[observer][fleetID]
	if contact == nil {
		contact = &FleetContact{FleetID: fleetID, Faction: ships[0].Faction, Level: 1, Coord: ships[0].Coord, DisplayCoord: ships[0].Coord, Count: len(ships)}
		assignPublicFleetContactID(state, observer, contact)
		state.Contacts[observer][fleetID] = contact
	}
	if contact.ShipClaims == nil {
		contact.ShipClaims = map[string]*ShipClaimState{}
	}
	return contact
}

func registerWaveSunkClaim(state *State, observer, fleetID string, ship Unit) {
	claimID := ship.ID
	for sequence := 2; state.ClaimedSinks[observer][claimID] != nil; sequence++ {
		claimID = fmt.Sprintf("%s#wave-%d", ship.ID, sequence)
	}
	registerSunkClaimWithID(state, observer, claimID, ship)
	if claimID != ship.ID {
		return
	}
	contact := ensureWaveClaimContact(state, observer, fleetID, []Unit{ship})
	claim := contact.ShipClaims[ship.ID]
	if claim == nil {
		claim = &ShipClaimState{}
		contact.ShipClaims[ship.ID] = claim
	}
	claim.Sunk = true
	claim.Turn = state.Turn
	claim.ObservedTurns = 0
}

// applyJapaneseWaveShipClaims 把一次攻击波次的规模折算成最低击沉报告数。
// 重复报沉拥有独立档案 ID，SourceShipID 用于核实时一起撤回；真实舰船和真实 RNG 均不被触碰。
func applyJapaneseWaveShipClaims(state *State, observer, fleetID string, ships []Unit, scale int, currentTypes map[string]int) waveShipClaimResult {
	result := waveShipClaimResult{SunkTypes: map[string]int{}}
	if state == nil || observer == "" || fleetID == "" || len(ships) == 0 || !bdaFogEnabled(*state) || doctrineOf(*state, observer) != DoctrineJapan {
		return result
	}
	minimum := japaneseWaveClaimMinimum(scale)
	if minimum <= 0 {
		return result
	}
	candidates, carriersOnly := waveClaimCandidates(ships)
	if len(candidates) == 0 {
		return result
	}
	current := 0
	if carriersOnly {
		for _, shipType := range []string{"CV", "CVL", "CVE"} {
			current += currentTypes[shipType]
		}
	} else {
		for _, count := range currentTypes {
			current += count
		}
	}
	if current >= minimum {
		return result
	}
	start := int(nextUint64(claimRNG(state)) % uint64(len(candidates)))
	for index := 0; current+index < minimum; index++ {
		ship := candidates[(start+index)%len(candidates)]
		registerWaveSunkClaim(state, observer, fleetID, ship)
		result.Sunk++
		result.SunkTypes[ship.Type]++
	}
	return result
}

func waveShipClaimText(result waveShipClaimResult) string {
	if result.Sunk <= 0 {
		return ""
	}
	text := fmt.Sprintf("击沉敌舰%d艘", result.Sunk)
	if breakdown := claimTypeBreakdown(result.SunkTypes); breakdown != "" {
		text += fmt.Sprintf("（%s）", breakdown)
	}
	return text
}
