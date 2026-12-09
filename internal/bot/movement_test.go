package bot

import (
	"reflect"
	"testing"

	"generalquarters/internal/game"
)

func movementSnapshot(coord string) (*Snapshot, game.FleetGroup) {
	snapshot := battleSnapshot()
	snapshot.Map = game.MapDefinition{Rows: 30, Cols: 40}
	carrier := game.Unit{ID: "cv", Type: "CV", FleetID: "F", Faction: "A", Coord: coord}
	fleet := game.FleetGroup{ID: "cv", FleetID: "F", Faction: "A", Coord: coord, Members: []game.Unit{carrier}}
	snapshot.Fleets = []game.FleetGroup{fleet}
	snapshot.Aviation.Carriers = []game.CarrierAirStatus{{UnitID: "cv", Aircraft: []game.AirUnit{
		{AircraftState: game.AircraftState{ID: "sbd", Faction: "A", Kind: "dive_bomber", BaseRange: 13, AntiShip: 4, AntiGround: 4}, CarrierID: "cv"},
	}}}
	return snapshot, fleet
}

func TestCarrierApproachesContactOutsideStrikeRange(t *testing.T) {
	strategy := coralStrategy(t)
	snapshot, _ := movementSnapshot("1010")
	memory := &Memory{Contacts: map[string]ContactMemory{
		"E": {FleetID: "E", Coord: "1030", ContactLevel: 3, LastSeenTurn: snapshot.Turn, ContactCapitals: []string{"carrier"}},
	}}
	orders := strategy.planMovement(snapshot, memory)
	if len(orders) != 1 || orders[0].Type != "SET_AUTO_NAV" {
		t.Fatalf("航母应主动向远程接触推进：%+v", orders)
	}
	destination := orders[0].Coord
	if game.Distance(destination, "1030") >= game.Distance("1010", "1030") {
		t.Fatalf("机动目的地没有缩短空袭距离：%s", destination)
	}
	if memory.Movements["F"].Kind != "approach" {
		t.Fatalf("机动意图应为approach：%+v", memory.Movements["F"])
	}
}

func TestCarrierWithdrawsFromCloseContact(t *testing.T) {
	strategy := coralStrategy(t)
	snapshot, _ := movementSnapshot("1010")
	memory := &Memory{Contacts: map[string]ContactMemory{
		"E": {FleetID: "E", Coord: "1012", ContactLevel: 3, LastSeenTurn: snapshot.Turn},
	}}
	orders := strategy.planMovement(snapshot, memory)
	if len(orders) != 1 {
		t.Fatalf("近距离水面威胁应触发撤离：%+v", orders)
	}
	if game.Distance(orders[0].Coord, "1012") <= 2 {
		t.Fatalf("撤离目的地仍然过近：%s", orders[0].Coord)
	}
	if memory.Movements["F"].Kind != "withdraw" {
		t.Fatalf("机动意图应为withdraw：%+v", memory.Movements["F"])
	}
}

func TestMovementIntentIsStableUntilReplanTurn(t *testing.T) {
	strategy := coralStrategy(t)
	snapshot, _ := movementSnapshot("1010")
	memory := &Memory{Contacts: map[string]ContactMemory{
		"E": {FleetID: "E", Coord: "1030", ContactLevel: 3, LastSeenTurn: snapshot.Turn},
	}}
	_ = strategy.planMovement(snapshot, memory)
	first := memory.Movements["F"]
	snapshot.Turn++
	_ = strategy.planMovement(snapshot, memory)
	if !reflect.DeepEqual(memory.Movements["F"], first) {
		t.Fatalf("未到重规划回合不应改变机动意图：%+v → %+v", first, memory.Movements["F"])
	}
}

func TestPatrolMovesAgainAfterReachingWaypoint(t *testing.T) {
	strategy := coralStrategy(t)
	snapshot, fleet := movementSnapshot("2119")
	memory := &Memory{Contacts: map[string]ContactMemory{}}
	intent := strategy.newMovementIntent(snapshot, memory, fleet, 0, true, MovementIntent{Destination: "2119"})
	if intent.Kind != "patrol" || intent.Destination == "2119" {
		t.Fatalf("到达巡逻点后应在下次规划继续机动：%+v", intent)
	}
}

func TestContactEstimateUsesOnlyLastKnownTrack(t *testing.T) {
	contact := ContactMemory{Coord: "1010", Heading: "E", MoveKnots: 30, LastSeenTurn: 10}
	coord := estimateContactCoord(contact, 15)
	if coord == "1010" || game.Distance("1010", coord) > 6 {
		t.Fatalf("按航向和过期时间估计的位置异常：%s", coord)
	}
}

func TestTransportAvoidsSurfaceCombat(t *testing.T) {
	strategy := coralStrategy(t)
	snapshot := battleSnapshot()
	snapshot.Map = game.MapDefinition{Rows: 40, Cols: 40}
	transport := game.Unit{ID: "tr", Type: "TR", FleetID: "T", Faction: "A", Coord: "2020"}
	snapshot.Fleets = []game.FleetGroup{{ID: "tr", FleetID: "T", Faction: "A", Coord: "2020", Members: []game.Unit{transport}}}
	memory := &Memory{Contacts: map[string]ContactMemory{}}
	orders := strategy.planMovement(snapshot, memory)
	if len(orders) != 1 || orders[0].Engagement != "avoid" {
		t.Fatalf("运输编队必须避免水面交战：%+v", orders)
	}
}

func TestSurfaceFleetEscortsTransportWithoutContact(t *testing.T) {
	strategy := coralStrategy(t)
	snapshot := battleSnapshot()
	snapshot.Map = game.MapDefinition{Rows: 40, Cols: 40}
	cruiser := game.Unit{ID: "ca", Type: "CA", FleetID: "S", Faction: "A", Coord: "2030"}
	transport := game.Unit{ID: "tr", Type: "TR", FleetID: "T", Faction: "A", Coord: "2020"}
	snapshot.Fleets = []game.FleetGroup{
		{ID: "ca", FleetID: "S", Faction: "A", Coord: "2030", Members: []game.Unit{cruiser}},
		{ID: "tr", FleetID: "T", Faction: "A", Coord: "2020", Members: []game.Unit{transport}},
	}
	memory := &Memory{Contacts: map[string]ContactMemory{}}
	orders := strategy.planMovement(snapshot, memory)
	if memory.Movements["S"].Kind != "escort" {
		t.Fatalf("护航舰队没有接敌时也应靠近运输队：%+v", memory.Movements["S"])
	}
	if len(orders) < 2 || game.Distance(orders[0].Coord, "2020") >= game.Distance("2030", "2020") {
		t.Fatalf("护航舰队没有向运输队靠拢：%+v", orders)
	}
}
