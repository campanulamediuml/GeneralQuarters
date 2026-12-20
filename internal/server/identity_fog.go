package server

import (
	"generalquarters/internal/game"
	"generalquarters/internal/store"
)

func privateEvents(state game.State, faction string, events []store.Event) []store.Event {
	copied := append([]store.Event(nil), events...)
	for index := range copied {
		copied[index].Text = game.MaskEnemyShipText(state, faction, copied[index].Text)
	}
	return copied
}
