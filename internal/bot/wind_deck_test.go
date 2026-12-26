package bot

import (
	"testing"

	"generalquarters/internal/game"
)

func windDeckCarrierFleet(coord, heading string, windPoints int) game.FleetGroup {
	unit := game.Unit{ID: "cv-1", Type: "CV", FleetID: "TF58.1", Faction: "A", Coord: coord, Heading: heading, Deck: &game.FlightDeck{BaseLength: 8, Length: 8}}
	return game.FleetGroup{ID: unit.ID, FleetID: "TF58.1", Faction: "A", Coord: coord, Heading: heading, Members: []game.Unit{unit}, MoveKnots: 25, WindPoints: windPoints}
}

func TestCarrierDeckPenaltyPrefersIntoWindAndUnderway(t *testing.T) {
	strategy, _ := NewStrategy("marianas_us")
	snapshot := marianasHistoricalUSSnapshotForTest()
	snapshot.Wind = &game.WindView{Wind: "E"}
	fleet := windDeckCarrierFleet("2550", "W", 0)
	snapshot.Fleets = []game.FleetGroup{fleet}

	if stay := carrierDeckPenalty(snapshot, fleet, "2550"); stay != 32 {
		t.Fatalf("顺风且无操作点停船应为 (2+2)*8=32：%d", stay)
	}
	if stay := carrierDeckPenalty(snapshot, windDeckCarrierFleet("2550", "W", 2), "2550"); stay != 16 {
		t.Fatalf("顺风但在航应只有风向惩罚 2*8=16：%d", stay)
	}
	// 逆风在航的作业长度已被甲板长度封顶，这里仍按 +1 计入：这是有意留给逆风朝向的奖励，
	// Bot 靠它主动抢逆风朝向；拿掉会连带改变航母走位。
	if intoWind := carrierDeckPenalty(snapshot, windDeckCarrierFleet("2550", "E", 2), "2550"); intoWind != -8 {
		t.Fatalf("逆风在航应有 -8 奖励：%d", intoWind)
	}
	// 逆风停船：+1 抵消一部分停船扣减，只剩 1 点损失。
	if stay := carrierDeckPenalty(snapshot, windDeckCarrierFleet("2550", "E", 0), "2550"); stay != 8 {
		t.Fatalf("逆风停船应只剩 (2-1)*8=8 的惩罚：%d", stay)
	}

	// 目的地评分：战术分相同时，应选朝东（逆风）的相邻格，而不是原地顺风死停。
	fleet = windDeckCarrierFleet("2550", "W", 0)
	snapshot.Fleets = []game.FleetGroup{fleet}
	destination := strategy.scoredMovementDestination(snapshot, fleet, MovementIntent{}, func(string) int { return 0 })
	if destination == "2550" || headingBetween("2550", destination) != "E" {
		t.Fatalf("应向东（逆风）挪一格维持在航：%s", destination)
	}
}

func TestMarianasHistoricalUSHoldStationKeepsUnderway(t *testing.T) {
	strategy, _ := NewStrategy("marianas_us")
	snapshot := marianasHistoricalUSSnapshotForTest()
	snapshot.Wind = &game.WindView{Wind: "E"}

	// 还有操作点：停船，朝向交给 SET_HEADING。
	fleet := windDeckCarrierFleet("2550", "E", 2)
	snapshot.Fleets = []game.FleetGroup{fleet}
	waypoints, destination := strategy.marianasUSHoldStation(snapshot, fleet, MovementIntent{})
	if destination != "2550" || len(waypoints) != 1 || waypoints[0] != "2550" {
		t.Fatalf("有操作点时应原地待机并以当前位置为锚点：%v %s", waypoints, destination)
	}

	// 操作点耗尽：挪一格维持在航。
	fleet = windDeckCarrierFleet("2550", "E", 0)
	snapshot.Fleets = []game.FleetGroup{fleet}
	_, destination = strategy.marianasUSHoldStation(snapshot, fleet, MovementIntent{Kind: movementManeuver, Waypoints: []string{"2550"}})
	if destination == "2550" || game.Distance(destination, "2550") != 1 {
		t.Fatalf("操作点耗尽后应向相邻格挪一格：%s", destination)
	}

	// 已漂到锚点 2 格外：下一次挪动不得再远离锚点。
	fleet = windDeckCarrierFleet("2552", "E", 0)
	snapshot.Fleets = []game.FleetGroup{fleet}
	_, destination = strategy.marianasUSHoldStation(snapshot, fleet, MovementIntent{Kind: movementManeuver, Waypoints: []string{"2550"}})
	if game.Distance(destination, "2550") > 2 {
		t.Fatalf("漂移不得超过锚点 2 格：%s", destination)
	}
}
