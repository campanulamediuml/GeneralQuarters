package server

import (
	"testing"

	"generalquarters/internal/game"
	"generalquarters/internal/store"
)

func TestPrivateEventsMaskEnemyShipNamesWithoutMutatingStoredEvents(t *testing.T) {
	state := game.State{Units: map[string]*game.Unit{
		"a-cv": {ID: "a-cv", Name: "企业", Type: "CV", Faction: "A"},
		"b-cv": {ID: "b-cv", Name: "赤城", Type: "CV", Faction: "B"},
	}}
	stored := []store.Event{{ID: 1, Text: "企业攻击赤城"}}
	visible := privateEvents(state, "A", stored)
	if len(visible) != 1 || visible[0].Text != "企业攻击CV" {
		t.Fatalf("私有战报未按舰种脱敏：%+v", visible)
	}
	if stored[0].Text != "企业攻击赤城" {
		t.Fatal("私有战报投影修改了存储事件")
	}
}
