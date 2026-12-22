package game

import "fmt"

const maxSurfaceBattleReports = 20

type SurfaceShipState struct {
	Strength         int    `json:"strength"`
	MaxStrength      int    `json:"max_strength"`
	Fire             string `json:"fire,omitempty"`
	Disabled         bool   `json:"disabled,omitempty"`
	Tilt             bool   `json:"tilt,omitempty"`
	DeckDamaged      bool   `json:"deck_damaged,omitempty"`
	DeckDestroyed    bool   `json:"deck_destroyed,omitempty"`
	MainGunLoss      int    `json:"main_gun_loss,omitempty"`
	TorpedoDisabled  bool   `json:"torpedo_disabled,omitempty"`
	SurfaceRadarDown bool   `json:"surface_radar_disabled,omitempty"`
	FireControlDown  bool   `json:"fire_control_radar_disabled,omitempty"`
	Sunk             bool   `json:"sunk,omitempty"`
}

type SurfaceBattleShip struct {
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	Type    string            `json:"type"`
	Faction string            `json:"faction"`
	Picture string            `json:"picture,omitempty"`
	Before  *SurfaceShipState `json:"before,omitempty"`
	After   *SurfaceShipState `json:"after,omitempty"`
}

type SurfaceFleetReport struct {
	FleetID             string              `json:"fleet_id"`
	FleetName           string              `json:"fleet_name"`
	Faction             string              `json:"faction"`
	Moved               bool                `json:"moved"`
	Ships               []SurfaceBattleShip `json:"ships"`
	SurpriseChecked     bool                `json:"surprise_checked,omitempty"`
	SurpriseDie         int                 `json:"surprise_die,omitempty"`
	SurpriseScore       int                 `json:"surprise_score,omitempty"`
	SurpriseModifiers   []string            `json:"surprise_modifiers,omitempty"`
	SurpriseAttacker    bool                `json:"surprise_attacker,omitempty"`
	Surprised           bool                `json:"surprised,omitempty"`
	InitiativeDie       int                 `json:"initiative_die,omitempty"`
	InitiativeScore     int                 `json:"initiative_score,omitempty"`
	InitiativeModifiers []string            `json:"initiative_modifiers,omitempty"`
	TargetFleetID       string              `json:"target_fleet_id,omitempty"`
	PositionSeized      bool                `json:"position_seized,omitempty"`
	ConfusionDelta      int                 `json:"confusion_delta,omitempty"`
	ReportedSunk        int                 `json:"reported_sunk,omitempty"`
	ReportedSunkTypes   map[string]int      `json:"reported_sunk_types,omitempty"`
}

type SurfaceBattleAction struct {
	Sequence        int               `json:"sequence"`
	Phase           string            `json:"phase"`
	Kind            string            `json:"kind"`
	AttackerFleetID string            `json:"attacker_fleet_id"`
	AttackerID      string            `json:"attacker_id"`
	AttackerName    string            `json:"attacker_name"`
	AttackerType    string            `json:"attacker_type"`
	AttackerFaction string            `json:"attacker_faction"`
	TargetFleetID   string            `json:"target_fleet_id"`
	TargetID        string            `json:"target_id"`
	TargetName      string            `json:"target_name"`
	TargetType      string            `json:"target_type"`
	TargetFaction   string            `json:"target_faction"`
	Shots           int               `json:"shots"`
	Hits            int               `json:"hits"`
	ChancePercent   float64           `json:"chance_percent"`
	HalfGuns        bool              `json:"half_guns,omitempty"`
	LongRange       bool              `json:"long_range,omitempty"`
	TargetBefore    *SurfaceShipState `json:"target_before,omitempty"`
	TargetAfter     *SurfaceShipState `json:"target_after,omitempty"`
}

type SurfaceBattleTotals struct {
	GunneryShots int `json:"gunnery_shots"`
	GunneryHits  int `json:"gunnery_hits"`
	TorpedoShots int `json:"torpedo_shots"`
	TorpedoHits  int `json:"torpedo_hits"`
	ShipsSunk    int `json:"ships_sunk"`
}

type SurfaceBattleReport struct {
	ID              string                `json:"id"`
	Turn            int                   `json:"turn"`
	Coord           string                `json:"coord"`
	Night           bool                  `json:"night"`
	LongRange       bool                  `json:"long_range,omitempty"`
	Ongoing         bool                  `json:"ongoing"`
	CanSurprise     bool                  `json:"can_surprise"`
	Fleets          []SurfaceFleetReport  `json:"fleets"`
	InitiativeOrder []string              `json:"initiative_order,omitempty"`
	Actions         []SurfaceBattleAction `json:"actions"`
	Totals          SurfaceBattleTotals   `json:"totals"`
	Summary         string                `json:"summary"`
}

func surfaceShipSnapshot(unit *Unit) SurfaceShipState {
	if unit == nil {
		return SurfaceShipState{Sunk: true}
	}
	state := SurfaceShipState{Strength: unit.Strength, MaxStrength: unit.MaxStrength, Sunk: unit.Strength <= 0}
	if unit.Damage != nil {
		state.Fire = unit.Damage.Fire
		state.Disabled = unit.Damage.Disabled
		state.Tilt = unit.Damage.Tilt
		state.DeckDamaged = unit.Damage.DeckDamaged
		state.DeckDestroyed = unit.Damage.DeckDestroyed
		state.MainGunLoss = unit.Damage.MainGunLoss
		state.TorpedoDisabled = unit.Damage.TorpedoDisabled
		state.SurfaceRadarDown = unit.Damage.SurfaceRadarDisabled
		state.FireControlDown = unit.Damage.FireControlRadarDisabled
	}
	return state
}

func surfaceShipStateCopy(state *SurfaceShipState) *SurfaceShipState {
	if state == nil {
		return nil
	}
	copied := *state
	return &copied
}

func surfaceShipAfter(state *State, id string, before SurfaceShipState) *SurfaceShipState {
	if unit := state.Units[id]; unit != nil {
		after := surfaceShipSnapshot(unit)
		return &after
	}
	after := before
	after.Strength = 0
	after.Sunk = true
	return &after
}

func newSurfaceBattleReport(state *State, coord string, fleets []*battleFleet, ongoing, longRange bool) (SurfaceBattleReport, map[string]int) {
	state.SurfaceBattleSerial++
	report := SurfaceBattleReport{
		ID:        fmt.Sprintf("surface-battle-%d-%d", state.Turn, state.SurfaceBattleSerial),
		Turn:      state.Turn,
		Coord:     coord,
		Night:     state.Night,
		LongRange: longRange,
		Ongoing:   ongoing,
		Fleets:    make([]SurfaceFleetReport, 0, len(fleets)),
		Actions:   []SurfaceBattleAction{},
	}
	indices := map[string]int{}
	for _, fleet := range fleets {
		indices[fleet.key] = len(report.Fleets)
		entry := SurfaceFleetReport{
			FleetID:   fleet.key,
			FleetName: fleet.name,
			Faction:   fleet.faction,
			Moved:     fleet.moved,
			Ships:     make([]SurfaceBattleShip, 0, len(fleet.members)),
		}
		for _, member := range fleet.members {
			unit := state.Units[member.ID]
			if unit == nil {
				continue
			}
			before := surfaceShipSnapshot(unit)
			entry.Ships = append(entry.Ships, SurfaceBattleShip{
				ID: unit.ID, Name: unit.Name, Type: unit.Type, Faction: unit.Faction,
				Picture: unit.Card.Picture, Before: &before,
			})
		}
		report.Fleets = append(report.Fleets, entry)
	}
	return report, indices
}

func (report *SurfaceBattleReport) addActions(actions []SurfaceBattleAction, phase string) {
	for _, action := range actions {
		action.Sequence = len(report.Actions) + 1
		action.Phase = phase
		report.Actions = append(report.Actions, action)
		if action.Kind == "torpedo" {
			report.Totals.TorpedoShots += action.Shots
			report.Totals.TorpedoHits += action.Hits
		} else {
			report.Totals.GunneryShots += action.Shots
			report.Totals.GunneryHits += action.Hits
		}
	}
}

func appendSurfaceBattleReport(state *State, report SurfaceBattleReport) {
	for fleetIndex := range report.Fleets {
		fleet := &report.Fleets[fleetIndex]
		for shipIndex := range fleet.Ships {
			ship := &fleet.Ships[shipIndex]
			if ship.Before == nil {
				continue
			}
			ship.After = surfaceShipAfter(state, ship.ID, *ship.Before)
			if ship.After.Sunk {
				report.Totals.ShipsSunk++
			}
		}
	}
	report.Summary = fmt.Sprintf("%s水面炮战：炮击%d次命中%d，鱼雷%d枚命中%d，沉没%d艘",
		report.Coord, report.Totals.GunneryShots, report.Totals.GunneryHits,
		report.Totals.TorpedoShots, report.Totals.TorpedoHits, report.Totals.ShipsSunk)
	state.SurfaceBattleReports = append(state.SurfaceBattleReports, report)
	if len(state.SurfaceBattleReports) > maxSurfaceBattleReports {
		state.SurfaceBattleReports = state.SurfaceBattleReports[len(state.SurfaceBattleReports)-maxSurfaceBattleReports:]
	}
}

func cloneIntMap(source map[string]int) map[string]int {
	if source == nil {
		return nil
	}
	copied := make(map[string]int, len(source))
	for key, value := range source {
		copied[key] = value
	}
	return copied
}

func cloneSurfaceBattleReport(report SurfaceBattleReport) SurfaceBattleReport {
	copied := report
	copied.InitiativeOrder = append([]string(nil), report.InitiativeOrder...)
	copied.Fleets = make([]SurfaceFleetReport, len(report.Fleets))
	for fleetIndex, fleet := range report.Fleets {
		copied.Fleets[fleetIndex] = fleet
		copied.Fleets[fleetIndex].SurpriseModifiers = append([]string(nil), fleet.SurpriseModifiers...)
		copied.Fleets[fleetIndex].InitiativeModifiers = append([]string(nil), fleet.InitiativeModifiers...)
		copied.Fleets[fleetIndex].ReportedSunkTypes = cloneIntMap(fleet.ReportedSunkTypes)
		copied.Fleets[fleetIndex].Ships = make([]SurfaceBattleShip, len(fleet.Ships))
		for shipIndex, ship := range fleet.Ships {
			copied.Fleets[fleetIndex].Ships[shipIndex] = ship
			copied.Fleets[fleetIndex].Ships[shipIndex].Before = surfaceShipStateCopy(ship.Before)
			copied.Fleets[fleetIndex].Ships[shipIndex].After = surfaceShipStateCopy(ship.After)
		}
	}
	copied.Actions = make([]SurfaceBattleAction, len(report.Actions))
	for actionIndex, action := range report.Actions {
		copied.Actions[actionIndex] = action
		copied.Actions[actionIndex].TargetBefore = surfaceShipStateCopy(action.TargetBefore)
		copied.Actions[actionIndex].TargetAfter = surfaceShipStateCopy(action.TargetAfter)
	}
	return copied
}

func surfaceBattlePlayerSummary(report SurfaceBattleReport, faction string) string {
	gunneryShots, gunneryHits, torpedoShots, torpedoHits := 0, 0, 0, 0
	for _, action := range report.Actions {
		if action.AttackerFaction != faction {
			continue
		}
		if action.Kind == "torpedo" {
			torpedoShots += action.Shots
			torpedoHits += action.Hits
		} else {
			gunneryShots += action.Shots
			gunneryHits += action.Hits
		}
	}
	lost, reportedSunk := 0, 0
	for _, fleet := range report.Fleets {
		if fleet.Faction != faction {
			continue
		}
		reportedSunk += fleet.ReportedSunk
		for _, ship := range fleet.Ships {
			if ship.After != nil && ship.After.Sunk {
				lost++
			}
		}
	}
	summary := fmt.Sprintf("%s水面炮战：我方炮击%d次命中%d，鱼雷%d枚命中%d；我方沉没%d艘",
		report.Coord, gunneryShots, gunneryHits, torpedoShots, torpedoHits, lost)
	if reportedSunk > 0 {
		summary += fmt.Sprintf("；交战报告击沉敌舰%d艘", reportedSunk)
	}
	return summary
}

func projectSurfaceBattleReport(state State, faction string, report SurfaceBattleReport) SurfaceBattleReport {
	projected := cloneSurfaceBattleReport(report)
	fleetIDs := map[string]string{}
	for _, fleet := range report.Fleets {
		if fleet.Faction == faction {
			fleetIDs[fleet.FleetID] = fleet.FleetID
		} else {
			fleetIDs[fleet.FleetID] = publicFleetIDForObserver(state, faction, fleet.FleetID)
		}
	}
	projected.Totals.ShipsSunk = 0
	for fleetIndex := range projected.Fleets {
		fleet := &projected.Fleets[fleetIndex]
		fleet.FleetID = fleetIDs[fleet.FleetID]
		fleet.TargetFleetID = fleetIDs[fleet.TargetFleetID]
		if fleet.Faction == faction {
			for _, ship := range fleet.Ships {
				if ship.After != nil && ship.After.Sunk {
					projected.Totals.ShipsSunk++
				}
			}
			continue
		}
		fleet.FleetName = "敌方舰队"
		fleet.ConfusionDelta = 0
		fleet.ReportedSunk = 0
		fleet.ReportedSunkTypes = nil
		for shipIndex := range fleet.Ships {
			ship := &fleet.Ships[shipIndex]
			ship.Name = ship.Type
			ship.Before = nil
			ship.After = nil
		}
	}
	for index := range projected.InitiativeOrder {
		projected.InitiativeOrder[index] = fleetIDs[projected.InitiativeOrder[index]]
	}
	for actionIndex := range projected.Actions {
		action := &projected.Actions[actionIndex]
		action.AttackerFleetID = fleetIDs[action.AttackerFleetID]
		action.TargetFleetID = fleetIDs[action.TargetFleetID]
		if action.AttackerFaction != faction {
			action.AttackerName = action.AttackerType
		}
		if action.TargetFaction != faction {
			action.TargetName = action.TargetType
			action.TargetBefore = nil
			action.TargetAfter = nil
		}
	}
	projected.Summary = surfaceBattlePlayerSummary(projected, faction)
	return projected
}

func VisibleSurfaceBattles(state State, faction string) []SurfaceBattleReport {
	reports := []SurfaceBattleReport{}
	for _, report := range state.SurfaceBattleReports {
		participates := false
		for _, fleet := range report.Fleets {
			if fleet.Faction == faction {
				participates = true
				break
			}
		}
		if participates {
			reports = append(reports, projectSurfaceBattleReport(state, faction, report))
		}
	}
	return reports
}

func SpectatorSurfaceBattles(state State) []SurfaceBattleReport {
	reports := make([]SurfaceBattleReport, len(state.SurfaceBattleReports))
	for index, report := range state.SurfaceBattleReports {
		reports[index] = cloneSurfaceBattleReport(report)
	}
	return reports
}
