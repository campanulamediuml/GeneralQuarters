package game

import "testing"

// 起火燃烧的舰船主炮和鱼雷都不能开火；小型火灾不影响水面开火。
func TestBurningShipCannotFire(t *testing.T) {
	state := State{Map: MapDefinition{}, Doctrines: map[string]string{"A": "us", "B": "japan"}, RNGState: 99, Aircraft: map[string]*AirUnit{}}
	attacker := &Unit{ID: "a1", Faction: "A", FleetID: "fa", Type: "CA", Coord: "0101", Strength: 4, MaxStrength: 4, Card: ShipCard{Gunnery: 8, SpeedClass: "normal", TorpedoSalvos: 2}}
	target := &Unit{ID: "b1", Faction: "B", FleetID: "fb", Type: "BB", Coord: "0101", Strength: 6, MaxStrength: 6, Card: ShipCard{SpeedClass: "normal", DamageControl: 10}}
	state.Units = map[string]*Unit{attacker.ID: attacker, target.ID: target}
	attackers, enemies := []Unit{*attacker}, []Unit{*target}

	addFire(attacker, "burning")
	volley, events := gunneryVolley(&state, attackers, enemies, false)
	if len(volley) != 0 {
		t.Fatalf("起火燃烧的舰船不应有主炮命中，实际 %d", len(volley))
	}
	if !hasEvent(events, "guns_silenced_by_fire") {
		t.Fatal("起火燃烧时应给出主炮无法开火的战报")
	}
	torpedoHits, events := torpedoVolley(&state, attackers, enemies)
	if len(torpedoHits) != 0 {
		t.Fatalf("起火燃烧的舰船不应发射鱼雷，实际命中 %d", len(torpedoHits))
	}
	if state.Units[attacker.ID].Card.TorpedoSalvos != 2 {
		t.Fatal("起火燃烧时不应消耗鱼雷齐射")
	}
	if !hasEvent(events, "torpedo_silenced_by_fire") {
		t.Fatal("起火燃烧时应给出无法发射鱼雷的战报")
	}
	if torpedoReady(&state, attackers) {
		t.Fatal("只有起火燃烧舰船的舰队不应视为仍有鱼雷可射")
	}

	state.Units[attacker.ID].Damage = nil
	addFire(state.Units[attacker.ID], "small")
	hits := 0
	for i := 0; i < 50; i++ {
		volley, _ = gunneryVolley(&state, attackers, enemies, false)
		hits += len(volley)
	}
	if hits == 0 {
		t.Fatal("小型火灾不应阻止主炮开火")
	}
	if _, _ = torpedoVolley(&state, attackers, enemies); state.Units[attacker.ID].Card.TorpedoSalvos != 1 {
		t.Fatal("小型火灾不应阻止鱼雷齐射")
	}
	if !torpedoReady(&state, attackers) {
		t.Fatal("小型火灾期间舰队仍应有鱼雷可射")
	}
}
