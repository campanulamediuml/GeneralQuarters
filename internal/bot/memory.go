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

type MovementKind string

const (
	movementApproach         MovementKind = "approach"
	movementWithdraw         MovementKind = "withdraw"
	movementManeuver         MovementKind = "maneuver"
	movementScreen           MovementKind = "screen"
	movementEscort           MovementKind = "escort"
	movementSupport          MovementKind = "support"
	movementPatrol           MovementKind = "patrol"
	movementFlank            MovementKind = "flank"
	movementBeachSupport     MovementKind = "beach_support"
	movementBeachIntercept   MovementKind = "beach_intercept"
	movementSupportWithdraw  MovementKind = "support_withdraw"
	movementSurfaceIntercept MovementKind = "surface_intercept"
	movementBeachDefense     MovementKind = "beach_defense"
	movementCarrierPursuit   MovementKind = "carrier_pursuit"
	movementNightWithdraw    MovementKind = "night_withdraw"
	movementDayWithdraw      MovementKind = "day_withdraw"
	movementDayScreen        MovementKind = "day_screen"
	movementNightIntercept   MovementKind = "night_intercept"
	movementNightFlank       MovementKind = "night_flank"
	movementDawnWithdraw     MovementKind = "dawn_withdraw"
	movementTorpedoRun       MovementKind = "torpedo_run"
	movementShoreBombard     MovementKind = "shore_bombard"
)

func (k MovementKind) needsSurfaceCover() bool {
	switch k {
	case movementDayScreen, movementDayWithdraw, movementNightIntercept, movementNightFlank, movementCarrierPursuit:
		return true
	}
	return false
}

type MovementIntent struct {
	Kind          MovementKind `json:"kind"`
	Destination   string       `json:"destination"`
	TargetFleetID string       `json:"target_fleet_id,omitempty"`
	ReplanTurn    int          `json:"replan_turn"`
	Waypoints     []string     `json:"waypoints,omitempty"`
	RouteGoal     string       `json:"route_goal,omitempty"`
	RouteUntil    int          `json:"route_until,omitempty"`
	Objective     string       `json:"objective,omitempty"`
	// Hold 为原地停船：取消还在执行的自动航行，本回合不挪动。
	Hold bool `json:"hold,omitempty"`
}

type CoordinatedStrikePlan struct {
	TargetFleetID string `json:"target_fleet_id"`
	TargetCoord   string `json:"target_coord"`
	ArriveTurn    int    `json:"arrive_turn"`
}

type ObjectiveMemory struct {
	EnemySupplies      int `json:"enemy_supplies"`
	LastUnloadTurn     int `json:"last_unload_turn,omitempty"`
	FirstTransportTurn int `json:"first_transport_turn,omitempty"`
	LastTransportTurn  int `json:"last_transport_turn,omitempty"`
}

type EnemyReconSighting struct {
	TaskID       string `json:"task_id"`
	Coord        string `json:"coord"`
	Heading      string `json:"heading"`
	Returning    bool   `json:"returning,omitempty"`
	LastSeenTurn int    `json:"last_seen_turn"`
}

type SantaCruzJapanState struct {
	Phase                string `json:"phase,omitempty"`
	CarrierTargetFleetID string `json:"carrier_target_fleet_id,omitempty"`
	KondoCommitted       bool   `json:"kondo_committed,omitempty"`
	ConvoyCommitted      bool   `json:"convoy_committed,omitempty"`
}

type CoralJapanState struct {
	Phase              string `json:"phase,omitempty"`
	SuppressedSince    int    `json:"suppressed_since,omitempty"`
	LastOwnSupplies    int    `json:"last_own_supplies,omitempty"`
	LastSupplyDropTurn int    `json:"last_supply_drop_turn,omitempty"`
	LandingCommitted   bool   `json:"landing_committed,omitempty"`
	// LandingUnderway 表示运输队已经出发去莫尔兹比。此后机场强度暂时回到 0 以上、时间预算的估算在临界处
	// 翻转，都不再让它回头；投送够了、货不够了或者运输队打光了才清掉。
	LandingUnderway bool `json:"landing_underway,omitempty"`
}

type MarianasHistoricalJapanState struct {
	Phase         string `json:"phase,omitempty"`
	ObjectiveID   string `json:"objective_id,omitempty"`
	Objective     string `json:"objective,omitempty"`
	TargetFleetID string `json:"target_fleet_id,omitempty"`
	TargetCoord   string `json:"target_coord,omitempty"`
	// Doctrine 是航母编队的战术：frontal 为远程集中大编队，flank 为南路迂回打运输队。
	Doctrine string `json:"doctrine,omitempty"`
	// FlankWaves / FlankStruck 记录本轮迂回已经放出去的攻击波，凑满就见好就收。
	FlankWaves     int      `json:"flank_waves,omitempty"`
	FlankStruck    []string `json:"flank_struck,omitempty"`
	FlankRestUntil int      `json:"flank_rest_until,omitempty"`
	FlankStage     string   `json:"flank_stage,omitempty"`
	// ForwardSeenTurn 是最近一次确认美军航母大队离开滩头、前压出来的回合。
	ForwardSeenTurn int `json:"forward_seen_turn,omitempty"`
}

type MarianasHistoricalUSState struct {
	Phase         string `json:"phase,omitempty"`
	ObjectiveID   string `json:"objective_id,omitempty"`
	Objective     string `json:"objective,omitempty"`
	TargetFleetID string `json:"target_fleet_id,omitempty"`
	TargetCoord   string `json:"target_coord,omitempty"`
	// Posture 是主力的姿态：screen 前出封锁，defend 回守滩头，sortie 主动出击。
	Posture string `json:"posture,omitempty"`
	// FlankWarnTurn 是最近一次发现日军迂回迹象的回合，之后一段时间都按守滩头打。
	FlankWarnTurn int `json:"flank_warn_turn,omitempty"`
	// SortieCoord / SortieTurn 是最近一次日军远程消耗迹象指向的位置和回合。
	SortieCoord string `json:"sortie_coord,omitempty"`
	SortieTurn  int    `json:"sortie_turn,omitempty"`
}

type Memory struct {
	Contacts                map[string]ContactMemory      `json:"contacts"`
	Movements               map[string]MovementIntent     `json:"movements"`
	Objectives              map[string]ObjectiveMemory    `json:"objectives,omitempty"`
	EnemyRecons             map[string]EnemyReconSighting `json:"enemy_recons,omitempty"`
	ReconOffset             int                           `json:"recon_offset"`
	StrikePlan              *CoordinatedStrikePlan        `json:"strike_plan,omitempty"`
	SantaCruzJapan          *SantaCruzJapanState          `json:"santa_cruz_japan,omitempty"`
	CoralJapan              *CoralJapanState              `json:"coral_japan,omitempty"`
	MarianasHistoricalJapan *MarianasHistoricalJapanState `json:"marianas_historical_japan,omitempty"`
	MarianasHistoricalUS    *MarianasHistoricalUSState    `json:"marianas_historical_us,omitempty"`
	SymmetricRecon          map[string]SymmetricReconPlan `json:"symmetric_recon,omitempty"`
	// SymmetricJapanSaturationWait 记对称海域日军每支航母队集结完毕后等另一支的回合数（舰队 ID → 回合数）。
	SymmetricJapanSaturationWait map[string]int `json:"symmetric_japan_saturation_wait,omitempty"`
	// SymmetricUSPairingUntil 记对称海域美军两支航母队靠拢到第几回合为止（发现日军航母队或攻击编队后保持一段）。
	SymmetricUSPairingUntil int    `json:"symmetric_us_pairing_until,omitempty"`
	Rationale               string `json:"rationale,omitempty"`
}

func loadMemory(stateDir string) (*Memory, error) {
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}, Objectives: map[string]ObjectiveMemory{}}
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
	if memory.Objectives == nil {
		memory.Objectives = map[string]ObjectiveMemory{}
	}
	if memory.SymmetricRecon == nil {
		memory.SymmetricRecon = map[string]SymmetricReconPlan{}
	}
	if memory.EnemyRecons == nil {
		memory.EnemyRecons = map[string]EnemyReconSighting{}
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
	if m.Objectives == nil {
		m.Objectives = map[string]ObjectiveMemory{}
	}
	for _, objective := range snapshot.Objectives {
		if objective.Kind != game.ObjectiveSupplies || objective.Faction == "" || objective.Faction == snapshot.Faction() || objective.Coord == "" {
			continue
		}
		state := m.Objectives[objective.ID]
		supplies := snapshot.EnemyShoreSupplies[objective.Coord]
		if supplies > state.EnemySupplies || supplies > 0 && state.LastUnloadTurn == 0 {
			state.LastUnloadTurn = snapshot.Turn
		}
		state.EnemySupplies = supplies
		transportPresent := false
		for _, fleet := range snapshot.Contacts() {
			if fleet.Coord == objective.Coord && fleetHasTransport(fleet) {
				transportPresent = true
				break
			}
		}
		if transportPresent {
			if state.LastTransportTurn == 0 || snapshot.Turn-state.LastTransportTurn > 1 {
				state.FirstTransportTurn = snapshot.Turn
			}
			state.LastTransportTurn = snapshot.Turn
		} else if state.LastTransportTurn > 0 && snapshot.Turn-state.LastTransportTurn > 1 {
			state.FirstTransportTurn = 0
			state.LastTransportTurn = 0
		}
		m.Objectives[objective.ID] = state
	}
	if m.EnemyRecons == nil {
		m.EnemyRecons = map[string]EnemyReconSighting{}
	}
	for _, air := range coralUSEnemyAirContacts(snapshot) {
		if !enemyAirIsSmall(air) || air.TaskID == "" || air.Coord == "" {
			continue
		}
		m.EnemyRecons[air.TaskID] = EnemyReconSighting{
			TaskID:       air.TaskID,
			Coord:        air.Coord,
			Heading:      air.Heading,
			Returning:    air.Returning,
			LastSeenTurn: snapshot.Turn,
		}
	}
	for id, sighting := range m.EnemyRecons {
		if snapshot.Turn-sighting.LastSeenTurn > 18 {
			delete(m.EnemyRecons, id)
		}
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
