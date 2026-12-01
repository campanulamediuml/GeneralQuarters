package bot

import (
	"encoding/json"
	"os"
	"path/filepath"

	"generalquarters/internal/game"
)

type ContactMemory struct {
	FleetID         string   `json:"fleet_id"`
	Coord           string   `json:"coord"`
	Heading         string   `json:"heading"`
	LastSeenTurn    int      `json:"last_seen_turn"`
	ContactLevel    int      `json:"contact_level"`
	ContactSize     string   `json:"contact_size"`
	ContactCapitals []string `json:"contact_capitals,omitempty"`
	MoveKnots       int      `json:"move_knots"`
	Targeted        bool     `json:"targeted"`
}

type MovementIntent struct {
	Kind          string `json:"kind"`
	Destination   string `json:"destination"`
	TargetFleetID string `json:"target_fleet_id,omitempty"`
	ReplanTurn    int    `json:"replan_turn"`
}

type Memory struct {
	Contacts    map[string]ContactMemory  `json:"contacts"`
	Movements   map[string]MovementIntent `json:"movements"`
	ReconOffset int                       `json:"recon_offset"`
	Rationale   string                    `json:"rationale,omitempty"`
}

func loadMemory(stateDir string) (*Memory, error) {
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	data, err := os.ReadFile(filepath.Join(stateDir, "memory.json"))
	if os.IsNotExist(err) {
		return memory, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, memory); err != nil {
		return nil, err
	}
	if memory.Contacts == nil {
		memory.Contacts = map[string]ContactMemory{}
	}
	if memory.Movements == nil {
		memory.Movements = map[string]MovementIntent{}
	}
	return memory, nil
}

func (m *Memory) save(stateDir string) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(stateDir, "memory.json")
	temporary := path + ".tmp"
	if err := os.WriteFile(temporary, data, 0o600); err != nil {
		return err
	}
	return os.Rename(temporary, path)
}

func (m *Memory) Update(snapshot *Snapshot) {
	for _, fleet := range snapshot.Contacts() {
		contact := m.Contacts[fleet.FleetID]
		contact.FleetID = fleet.FleetID
		if fleet.Coord != "" {
			contact.Coord = fleet.Coord
		}
		if fleet.Heading != "" {
			contact.Heading = fleet.Heading
		}
		contact.LastSeenTurn = snapshot.Turn - fleet.ContactStaleTurns
		contact.ContactLevel = fleet.ContactLevel
		contact.ContactSize = fleet.ContactSize
		contact.ContactCapitals = fleet.ContactCapitals
		contact.MoveKnots = fleet.MoveKnots
		m.Contacts[fleet.FleetID] = contact
	}
}

func (m *Memory) MarkTargeted(tasks []game.AirTask) {
	for id, contact := range m.Contacts {
		contact.Targeted = false
		m.Contacts[id] = contact
	}
	for _, task := range tasks {
		if task.Kind != "attack" || task.Retired {
			continue
		}
		for _, aircraft := range task.Aircraft {
			if aircraft.TargetFleetID == "" {
				continue
			}
			contact := m.Contacts[aircraft.TargetFleetID]
			contact.FleetID = aircraft.TargetFleetID
			contact.Targeted = true
			m.Contacts[aircraft.TargetFleetID] = contact
		}
	}
}
