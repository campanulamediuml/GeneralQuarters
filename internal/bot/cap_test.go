package bot

import (
	"testing"

	"generalquarters/internal/game"
)

// 美军甲板热加油：落在甲板上的循环 CAP 很快会再次升空，要算进“升空途中”；
// 日机的 recovery 是在甲板上等升降机下降，后面还有整段机库流程，不算。
func TestCapAboutToFlyCountsDeckCyclePlanes(t *testing.T) {
	parked := game.AirUnit{}
	parked.Status = "recovery"
	parked.DeckCycle = true
	if !capAboutToFly(parked) {
		t.Fatal("甲板热加油的循环 CAP 应算作升空途中")
	}
	parked.DeckCycle = false
	if capAboutToFly(parked) {
		t.Fatal("等升降机下降的回收算子不应算作升空途中")
	}
}
