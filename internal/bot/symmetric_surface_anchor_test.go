package bot

import (
	"testing"

	"generalquarters/internal/game"
)

// 回归：白天掩护是“跟着目标保持 8 格”，以前没有活动范围约束——美军航母被逼近就后撤，
// 水面编队追着它保持距离，被一路牵出任务区、走出己方航母的打击圈，还永远打不到。
func TestSymmetricJapanSurfaceScreenStaysNearTaskArea(t *testing.T) {
	strategy := symmetricJapanStrategy(t)
	snapshot := symmetricJapanSnapshot("B")
	battleship := game.Unit{ID: "bb", Type: "BB", FleetID: "B-SF", Faction: "B", Coord: "1718"}
	snapshot.Fleets = []game.FleetGroup{
		{ID: "bb", FleetID: "B-SF", Faction: "B", Coord: "1718", Members: []game.Unit{battleship}},
		{FleetID: "A-CV", Faction: "A", Coord: "3118", ContactLevel: 4, ContactCapitals: []string{"carrier"}},
	}
	if game.Distance("1718", "3118") < 13 {
		t.Fatalf("测试前提：目标应在任务区 13 格外，实际 %d", game.Distance("1718", "3118"))
	}
	intent := strategy.newSymmetricJapanSurfaceIntent(snapshot, snapshot.Fleets[0], MovementIntent{})
	if intent.Kind != movementDayScreen || intent.TargetFleetID != "A-CV" {
		t.Fatalf("白天有接触时应保持距离掩护：%+v", intent)
	}
	if distance := game.Distance(intent.Destination, "1718"); distance > 1 {
		t.Fatalf("目标远在任务区外时不该被它牵着走：目的地 %s 离任务区 %d 格", intent.Destination, distance)
	}
	// 目标贴近任务区时照旧让开、保持距离，不被锚钉死。
	snapshot.Fleets[1].Coord = "2118"
	intent = strategy.newSymmetricJapanSurfaceIntent(snapshot, snapshot.Fleets[0], MovementIntent{})
	if distance := game.Distance(intent.Destination, snapshot.Fleets[1].Coord); distance < symmetricJapanSurfaceDay {
		t.Fatalf("敌航母贴近时应在 %d 格外保持距离，目的地 %s 离它 %d 格", symmetricJapanSurfaceDay, intent.Destination, distance)
	}

	// 夜里的突击是有意离开任务区去打，不受锚约束。
	snapshot.Fleets[1].Coord = "2018"
	snapshot.Clock.Night, snapshot.Clock.Time = true, "22:00"
	intent = strategy.newSymmetricJapanSurfaceIntent(snapshot, snapshot.Fleets[0], MovementIntent{})
	if intent.Kind != movementTorpedoRun {
		t.Fatalf("夜里天亮前赶得到就该突击：%+v", intent)
	}
	if game.Distance(intent.Destination, "2018") >= game.Distance("1718", "2018") {
		t.Fatalf("突击的目的地应朝目标去：目的地 %s 离目标 %d 格，当前位置离目标 %d 格", intent.Destination, game.Distance(intent.Destination, "2018"), game.Distance("1718", "2018"))
	}
}

func TestSymmetricUSSurfaceScreenStaysNearTaskArea(t *testing.T) {
	strategy := symmetricUSStrategy(t)
	snapshot := symmetricJapanSnapshot("A")
	battleship := game.Unit{ID: "bb", Type: "BB", FleetID: "A-BB1", Faction: "A", Coord: "2424"}
	snapshot.Fleets = []game.FleetGroup{
		{ID: "bb", FleetID: "A-BB1", Faction: "A", Coord: "2424", Members: []game.Unit{battleship}},
		{FleetID: "B-CV", Faction: "B", Coord: "1024", ContactLevel: 4, ContactCapitals: []string{"carrier"}},
	}
	if game.Distance("2424", "1024") < 13 {
		t.Fatalf("测试前提：目标应在任务区 13 格外，实际 %d", game.Distance("2424", "1024"))
	}
	intent := strategy.newSymmetricUSSurfaceIntent(snapshot, snapshot.Fleets[0], MovementIntent{})
	if intent.Kind != movementDayScreen || intent.TargetFleetID != "B-CV" {
		t.Fatalf("白天有接触时应保持距离掩护：%+v", intent)
	}
	if distance := game.Distance(intent.Destination, "2424"); distance > 1 {
		t.Fatalf("目标远在任务区外时不该被它牵着走：目的地 %s 离任务区 %d 格", intent.Destination, distance)
	}
}
