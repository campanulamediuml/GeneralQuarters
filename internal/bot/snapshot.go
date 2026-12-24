package bot

import (
	"context"
	"encoding/json"
	"fmt"

	"generalquarters/internal/game"
	"generalquarters/internal/gqcli"
)

type Scenario struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Summary struct {
	Revision   int64             `json:"revision"`
	RoomID     string            `json:"room_id"`
	Status     string            `json:"status"`
	Turn       int               `json:"turn"`
	Phase      string            `json:"phase"`
	Scenario   Scenario          `json:"scenario"`
	You        gqcli.Player      `json:"you"`
	Players    []gqcli.Player    `json:"players"`
	Objectives []game.Objective  `json:"objectives"`
	Outcome    *game.GameOutcome `json:"outcome"`
}

type Clock struct {
	Day          int    `json:"day"`
	Time         string `json:"time"`
	Night        bool   `json:"night"`
	ServiceOpen  bool   `json:"service_open"`
	LaunchOpen   bool   `json:"launch_open"`
	ServiceStart string `json:"service_start"`
	LaunchStart  string `json:"launch_start"`
	RecoverBy    string `json:"recover_by"`
	TurnMinutes  int    `json:"turn_minutes"`
	NightInTurns int    `json:"night_in_turns"`
}

type DeployZone struct {
	Anchor string `json:"anchor"`
	Radius int    `json:"radius"`
	Cells  string `json:"cells"`
}

type Entry struct {
	Available bool `json:"available"`
	Deploying bool `json:"deploying"`
	Locked    bool `json:"locked"`
}

type Snapshot struct {
	Summary
	Map                game.MapDefinition
	Fleets             []game.FleetGroup
	Aviation           game.AviationView
	Airfields          []game.Airfield
	GroundAircraft     []game.AirUnit
	GroundAir          []game.AirfieldAirStatus
	GroundTasks        []game.AirTask
	Submarines         []game.Submarine
	ShoreSupplies      map[string]int
	EnemyShoreSupplies map[string]int
	BaseSupplies       map[string]int
	EnemyBaseSupplies  map[string]int
	Scores             map[string]float64
	Clock              *Clock
	DeployZone         DeployZone
	Entry              Entry
	EnemyAir           json.RawMessage
	RadioUsed          []string
	Wind               *game.WindView
	pendingLaunch      map[string]int
	objectiveETAs      map[string]int
}

func loadSnapshot(ctx context.Context, client *cliClient) (*Snapshot, error) {
	var snapshot Snapshot
	if err := client.call(ctx, "gq_bot_snapshot", map[string]any{}, &snapshot); err != nil {
		return nil, fmt.Errorf("读取Bot快照：%w", err)
	}
	return &snapshot, nil
}

func (s *Snapshot) Faction() string { return s.You.Faction }

func (s *Snapshot) OwnFleets() []game.FleetGroup {
	result := make([]game.FleetGroup, 0)
	for _, fleet := range s.Fleets {
		if fleet.Faction == s.Faction() {
			result = append(result, fleet)
		}
	}
	return result
}

func (s *Snapshot) Contacts() []game.FleetGroup {
	result := make([]game.FleetGroup, 0)
	for _, fleet := range s.Fleets {
		if fleet.Faction != s.Faction() {
			result = append(result, fleet)
		}
	}
	return result
}

func groundAircraftCoord(snapshot *Snapshot, aircraft game.AirUnit) string {
	if aircraft.Coord != "" {
		return aircraft.Coord
	}
	for _, airfield := range snapshot.Airfields {
		if airfield.ID == aircraft.CarrierID {
			return airfield.Coord
		}
	}
	return ""
}

func carrierAvailable(carrier game.CarrierAirStatus) bool {
	return carrier.BlockedReason == ""
}

func reserveReadyLaunches(snapshot *Snapshot, ids []string) {
	if snapshot.pendingLaunch == nil {
		snapshot.pendingLaunch = map[string]int{}
	}
	selected := map[string]bool{}
	for _, id := range ids {
		selected[id] = true
	}
	for _, carrier := range snapshot.Aviation.Carriers {
		for _, aircraft := range carrier.Aircraft {
			if selected[aircraft.ID] && (aircraft.Status == "ready" || aircraft.Status == "deck") {
				snapshot.pendingLaunch[aircraft.CarrierID]++
			}
		}
	}
}

func groundAirfieldAvailable(snapshot *Snapshot, id string) bool {
	for _, airfield := range snapshot.GroundAir {
		if airfield.UnitID == id {
			return airfield.Runways > 0
		}
	}
	for _, airfield := range snapshot.Airfields {
		if airfield.ID == id {
			return airfield.Runways > 0
		}
	}
	return false
}
