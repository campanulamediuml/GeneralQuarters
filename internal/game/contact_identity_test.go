package game

import (
	"encoding/json"
	"strings"
	"testing"
)

func contactIdentityState() State {
	enemy := &Unit{ID: "enemy-ship", FleetID: "B-CV1", FleetName: "机动部队（甲）", Name: "赤城", Type: "CV", Faction: "B", Coord: "0303", Strength: 4, MaxStrength: 4}
	return State{
		Turn:        1,
		Map:         MapDefinition{Rows: 8, Cols: 8},
		Units:       map[string]*Unit{enemy.ID: enemy},
		Aircraft:    map[string]*AirUnit{},
		GroundAir:   map[string]*AirfieldAirUnit{},
		Contacts:    map[string]map[string]*FleetContact{"A": {}},
		IntelFresh:  map[string]bool{},
		IntelRaised: map[string]bool{},
	}
}

func TestPublicFleetContactIDChangesAfterContactIsLost(t *testing.T) {
	state := contactIdentityState()
	members := []Unit{*state.Units["enemy-ship"]}
	recordContact(&state, "A", "B-CV1", members)
	contact := state.Contacts["A"]["B-CV1"]
	first := contact.PublicID
	if !strings.HasPrefix(first, "fleet_") || len(first) != 30 {
		t.Fatalf("公开接触 ID 应为中性随机字符串：%q", first)
	}

	state.Turn = 2
	resetIntelFresh(&state)
	recordContact(&state, "A", "B-CV1", members)
	if contact.PublicID != first {
		t.Fatalf("相邻回合连续观测不应换 ID：%s -> %s", first, contact.PublicID)
	}

	state.Turn = 4
	resetIntelFresh(&state)
	recordContact(&state, "A", "B-CV1", members)
	if contact.PublicID != first {
		t.Fatalf("旧情报尚未归零时重新观测不应换 ID：%s -> %s", first, contact.PublicID)
	}

	contact.Level = 1
	state.IntelStaleTurns = map[string]int{"A|B-CV1": contactDecayLimit(1)}
	resetIntelFresh(&state)
	decayContactIntel(&state)
	if state.Contacts["A"]["B-CV1"] != nil {
		t.Fatal("测试前提：旧接触应已随情报归零消失")
	}
	state.Turn = 5
	resetIntelFresh(&state)
	recordContact(&state, "A", "B-CV1", members)
	second := state.Contacts["A"]["B-CV1"].PublicID
	if second == first {
		t.Fatalf("接触归零后重新发现不应复用旧 ID：%s", first)
	}
}

func TestPublicFleetContactIDSurvivesContinuousTracking(t *testing.T) {
	state := contactIdentityState()
	members := []Unit{*state.Units["enemy-ship"]}
	recordContact(&state, "A", "B-CV1", members)
	contact := state.Contacts["A"]["B-CV1"]
	first := contact.PublicID
	state.Aircraft["tracker"] = &AirUnit{AircraftState: AircraftState{ID: "tracker", Faction: "A", Status: "recon", TrackingFleetID: "B-CV1", Coord: "0303", RemainingRange: 5}}

	state.Turn = 4
	resetIntelFresh(&state)
	recordContact(&state, "A", "B-CV1", members)
	if contact.PublicID != first {
		t.Fatalf("持续跟踪期间不应换公开 ID：%s -> %s", first, contact.PublicID)
	}
}

func TestFleetProjectionUsesPublicIDButKeepsObservedShipTypes(t *testing.T) {
	state := contactIdentityState()
	raiseContactToMax(&state, "A", "B-CV1", []Unit{*state.Units["enemy-ship"]})
	contact := state.Contacts["A"]["B-CV1"]
	fleets := VisibleFleets(state, "A")
	fleet := fleetByID(fleets, contact.PublicID)
	if fleet == nil || len(fleet.Members) != 1 {
		t.Fatalf("公开 ID 应能定位四级接触：%+v", fleets)
	}
	if fleet.Members[0].Type != "CV" || fleet.Members[0].Name != "CV" {
		t.Fatalf("四级接触仍应显示舰种并隐藏舰名：%+v", fleet.Members[0])
	}
	if fleet.Members[0].FleetID != contact.PublicID || fleet.Members[0].FleetName != "侦察接触 · 情报4" {
		t.Fatalf("成员投影仍带内部编队身份：%+v", fleet.Members[0])
	}
	encoded, _ := json.Marshal(fleet)
	if strings.Contains(string(encoded), "B-CV1") || strings.Contains(string(encoded), "机动部队") || strings.Contains(string(encoded), "赤城") {
		t.Fatalf("舰队投影泄露内部身份：%s", encoded)
	}
}

func TestPublicFleetIDWorksForStrikeCommandsAndTaskViews(t *testing.T) {
	state := sandboxState(t)
	fleetID := "TG-B"
	members := fleetMembers(&state, fleetID)
	raiseContactToMax(&state, "A", fleetID, members)
	contact := state.Contacts["A"][fleetID]
	publicID := contact.PublicID
	aircraft := state.Aircraft["a2-cv-01-dive_bomber-x1"]
	order := Order{Type: "LAUNCH_STRIKE", AircraftIDs: []string{aircraft.ID}, TargetFleetID: publicID}
	if err := ValidateAirOrder(state, "A", order); err != nil {
		t.Fatalf("公开舰队 ID 应能用于出击：%v", err)
	}
	ApplyAirOrder(&state, order)
	if aircraft.TargetFleetID != fleetID {
		t.Fatalf("服务端应把公开 ID 映射回真实 ID：%q", aircraft.TargetFleetID)
	}

	view := VisibleAviation(state, "A")
	var projected *AirUnit
	for _, task := range view.Tasks {
		for index := range task.Aircraft {
			if task.Aircraft[index].ID == aircraft.ID {
				projected = &task.Aircraft[index]
			}
		}
	}
	if projected == nil || projected.TargetFleetID != publicID {
		t.Fatalf("航空任务视图应使用公开目标 ID：%+v", projected)
	}
	if aircraft.TargetFleetID != fleetID {
		t.Fatal("任务投影不得改写内部目标")
	}

	preview, err := PreviewStrike(state, "A", "", []string{aircraft.ID}, "", publicID)
	if err != nil {
		t.Fatalf("公开舰队 ID 应能用于打击预估：%v", err)
	}
	if preview.TargetFleetID != publicID {
		t.Fatalf("打击预估不应回传真实舰队 ID：%+v", preview)
	}
}

func TestGroundAirProjectionUsesPublicFleetIDs(t *testing.T) {
	state := contactIdentityState()
	raiseContactToMax(&state, "A", "B-CV1", []Unit{*state.Units["enemy-ship"]})
	publicID := state.Contacts["A"]["B-CV1"].PublicID
	state.Airfields = map[string]*Airfield{"af": {ID: "af", Faction: "A", Coord: "0202", Type: AirfieldMedium}}
	state.GroundAir["ground"] = &AirfieldAirUnit{
		AircraftState: AircraftState{ID: "ground", Faction: "A", Kind: "dive_bomber", Status: "attack", TaskKind: "attack", TargetFleetID: "B-CV1", TrackingFleetID: "B-CV1"},
		AirfieldID:    "af",
	}

	status := VisibleGroundAir(state, "A")
	if len(status) != 1 || len(status[0].Aircraft) != 1 {
		t.Fatalf("机场算子投影缺失：%+v", status)
	}
	projected := status[0].Aircraft[0]
	if projected.TargetFleetID != publicID || projected.TrackingFleetID != publicID {
		t.Fatalf("ground_air 应使用公开舰队 ID：%+v", projected)
	}
	if state.GroundAir["ground"].TargetFleetID != "B-CV1" || state.GroundAir["ground"].TrackingFleetID != "B-CV1" {
		t.Fatal("ground_air 投影不得改写内部目标")
	}
}

func TestNormalizeFleetContactIDsAssignsStableIDsToLegacyContacts(t *testing.T) {
	state := contactIdentityState()
	state.Contacts["A"]["B-CV1"] = &FleetContact{FleetID: "B-CV1", Faction: "B", Level: 2, Coord: "0303"}
	NormalizeFleetContactIDs(&state)
	contact := state.Contacts["A"]["B-CV1"]
	if !strings.HasPrefix(contact.PublicID, "fleet_") || len(contact.PublicID) != 30 {
		t.Fatalf("旧接触应补发中性公开 ID：%+v", contact)
	}
	first := contact.PublicID
	NormalizeFleetContactIDs(&state)
	if contact.PublicID != first {
		t.Fatalf("重复读档不应改变公开 ID：%s -> %s", first, contact.PublicID)
	}
}
