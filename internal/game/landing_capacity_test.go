package game

import (
	"strings"
	"testing"
)

func TestDeckSizedRecoveryKeepsTaskGroup(t *testing.T) {
	state := sandboxState(t)
	carrier := state.Units["b-cv-01"]
	carrier.Deck.Operation = ""
	carrier.Deck.Length = 1
	recon := &AirUnit{AircraftState: AircraftState{ID: "b-cv-04-dive_bomber-x1", Faction: "B", DefinitionID: "recon", Kind: "recon", Model: "F6F-5P", Status: "recon", Strength: 1, TaskID: "b-cv-04-dive_bomber-x1", TaskKind: "recon", Heading: "E", SectorWidth: 60, ReconRadius: 3, OriginCoord: carrier.Coord, Coord: carrier.Coord, Returning: true, MaxRange: 16, RemainingRange: 6}, CarrierID: carrier.ID}
	second := &AirUnit{AircraftState: AircraftState{ID: "air-b-11", Faction: "B", DefinitionID: "recon", Kind: "recon", Model: "F6F-5P", Status: "recon", Strength: 1, TaskID: "b-cv-04-dive_bomber-x1", TaskKind: "recon", Heading: "E", SectorWidth: 60, ReconRadius: 3, OriginCoord: carrier.Coord, Coord: carrier.Coord, Returning: true, MaxRange: 16, RemainingRange: 6}, CarrierID: carrier.ID}
	state.Aircraft = map[string]*AirUnit{recon.ID: recon, second.ID: second}
	current := 0
	for _, aircraft := range []*AirUnit{recon, second} {
		carrier.Deck.Operation = ""
		if landIfCapacity(&state, aircraft, carrier) {
			current++
		}
	}
	// 日军原母舰只是甲板占满时，第二架在原母舰上空等待，
	// 既不硬塞进这条甲板，也不改降僚舰或转场去机场。
	if current != 1 {
		t.Fatalf("甲板只有 1 位时应只降落 1 架，实际降落 %d", current)
	}
	if deckUsed(state, carrier.ID) != 1 {
		t.Fatalf("航母甲板只应接收 1 架：%d", deckUsed(state, carrier.ID))
	}
	if second.CarrierID != carrier.ID || second.Status != "recon" || !second.Returning {
		t.Fatalf("第二架应留在原母舰上空等待：%+v", second)
	}
	if diverted := state.GroundAir[second.ID]; diverted != nil {
		t.Fatalf("甲板满不该把飞机送去机场：%+v", diverted)
	}
	second.CarrierID = carrier.ID
	state.GroundAir[second.ID] = &AirfieldAirUnit{AircraftState: AircraftState{ID: second.ID, Faction: "B", Status: "recovery"}, AirfieldID: "af-b-sentry"}
	view := VisibleAviation(state, "B")
	// 剩余侦察机应把任务组保留下来，并显示已着舰等待下降的算子。
	if len(view.Tasks) != 1 || !strings.HasPrefix(view.Tasks[0].Name, "扇面侦察") {
		t.Fatalf("剩余侦察机应把任务组保留下来：%+v", view.Tasks)
	}
	landedInTask := false
	for _, item := range view.Tasks[0].Aircraft {
		if item.Status == "recovery" {
			landedInTask = true
		}
	}
	if !landedInTask {
		t.Fatalf("已着舰的算子应留在任务组里并显示 recovery：%+v", view.Tasks[0].Aircraft)
	}
}
