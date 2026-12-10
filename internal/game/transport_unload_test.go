package game

import "testing"

// 卸载节奏：在敌方机场 hex 停满 3 回合才开始，之后每 3 回合卸 1 点（第 3、6、9…回合）。
// 每 1 点物资让机场生命值 -1，而不是卸一点就整座机场停摆。
func TestTransportUnloadsAutomaticallyAfterThreeTurns(t *testing.T) {
	state := sandboxState(t)
	airfield := state.Airfields["af-b-sentry"]
	// 这条用例只量卸货节奏：岸炮现在每回合都会轰格内的敌舰，留着它会把运输船先打沉。
	airfield.Coastal = 0
	before := airfield.Strength
	trs := &Unit{
		ID: "trs-test", FleetID: "TRS-A", FleetName: "运输队", Name: "运输船", Type: "TRS", Faction: "A",
		Coord: airfield.Coord, Strength: 2, MaxStrength: 2, Heading: "E",
		Card: ShipCard{Cargo: 3, SpeedClass: "normal", DamageControl: 3},
	}
	state.Units[trs.ID] = trs
	state.FleetStays = map[string]string{}
	state.FleetSessions = map[string]int{}
	state.ShoreSupplies = map[string]int{}
	state.RNGState = 52

	unloadTurns := []int{}
	for turn := 1; turn <= 10; turn++ {
		events := ResolveOrders(&state, nil)
		for _, event := range events {
			if event.Type == "troop_unloading" {
				unloadTurns = append(unloadTurns, turn)
			}
		}
	}
	want := []int{4, 7, 10}
	if len(unloadTurns) != len(want) {
		t.Fatalf("3 点物资应按每 3 回合 1 点卸完，实际卸货回合 %v", unloadTurns)
	}
	for i, turn := range want {
		if unloadTurns[i] != turn {
			t.Fatalf("卸货回合应为 %v，实际 %v", want, unloadTurns)
		}
	}
	if trs.Card.Cargo != 0 || shoreSupplies(state, "A", airfield.Coord) != 3 || !trs.Withdrawing {
		t.Fatalf("卸货结果错误：cargo=%d supplies=%d withdrawing=%v", trs.Card.Cargo, shoreSupplies(state, "A", airfield.Coord), trs.Withdrawing)
	}
	// 每点物资只扣 1 点机场生命值。
	wantStrength := before - 3
	if wantStrength < 0 {
		wantStrength = 0
	}
	if airfield.Strength != wantStrength {
		t.Fatalf("机场生命值应为 %d，实际 %d", wantStrength, airfield.Strength)
	}
}

// 风暴天卸载间隔翻倍：每 6 回合才卸 1 点。
func TestUnloadIntervalDoublesInStorm(t *testing.T) {
	for sessions := 3; sessions <= 12; sessions++ {
		due := unloadDue(sessions, true, defaultUnloadInterval)
		want := (sessions-3)%6 == 0
		if due != want {
			t.Fatalf("风暴天第 %d 回合卸货判定应为 %v，实际 %v", sessions, want, due)
		}
	}
	if !unloadDue(3, false, defaultUnloadInterval) || unloadDue(4, false, defaultUnloadInterval) || !unloadDue(6, false, defaultUnloadInterval) || !unloadDue(9, false, defaultUnloadInterval) {
		t.Fatal("正常天气应按每 3 回合卸 1 点")
	}
}

func TestMarianasTransportConfiguration(t *testing.T) {
	for sessions := 1; sessions <= 30; sessions++ {
		if got, want := unloadDue(sessions, false, 6), sessions >= 6 && (sessions-6)%6 == 0; got != want {
			t.Fatalf("马里亚纳第 %d 个停留回合卸货判定为 %v，期望 %v", sessions, got, want)
		}
		if got, want := unloadDue(sessions, true, 6), sessions >= 6 && (sessions-6)%12 == 0; got != want {
			t.Fatalf("马里亚纳风暴天第 %d 个停留回合卸货判定为 %v，期望 %v", sessions, got, want)
		}
	}

	scenario, gameMap, catalog, err := LoadScenario("../../content", "_marianas")
	if err != nil {
		t.Fatal(err)
	}
	state, err := NewState(scenario, gameMap, catalog, 42)
	if err != nil {
		t.Fatal(err)
	}
	if state.UnloadInterval != 6 || unloadIntervalFor(state) != 6 {
		t.Fatalf("马里亚纳卸载间隔为 %d，期望 6", state.UnloadInterval)
	}
	transports, cargo := 0, 0
	for _, unit := range state.Units {
		if unit.Type != "TRS" {
			continue
		}
		transports++
		cargo += unit.Card.Cargo
		if unit.Strength != 2 || unit.MaxStrength != 2 || unit.Card.DamageControl != 0 || unit.Card.HeavyAA != 1 || unit.Card.LightAA != 4 {
			t.Errorf("%s 属性为生命 %d/%d、损管 %d、防空 %.1f/%.1f", unit.Name, unit.Strength, unit.MaxStrength, unit.Card.DamageControl, unit.Card.HeavyAA, unit.Card.LightAA)
		}
	}
	if transports != 24 || cargo != 144 {
		t.Fatalf("马里亚纳运输船 %d 艘共 %d 点货物，期望 24 艘 144 点", transports, cargo)
	}
}

func TestCoralTransportConfiguration(t *testing.T) {
	scenario, gameMap, catalog, err := LoadScenario("../../content", "_coral_real")
	if err != nil {
		t.Fatal(err)
	}
	state, err := NewState(scenario, gameMap, catalog, 42)
	if err != nil {
		t.Fatal(err)
	}
	if state.UnloadInterval != 6 {
		t.Fatalf("珊瑚海卸载间隔为 %d，期望 6", state.UnloadInterval)
	}
	transports := 0
	for _, unit := range state.Units {
		if unit.Type != "TRS" {
			continue
		}
		transports++
		if unit.Strength != 2 || unit.MaxStrength != 2 || unit.Card.DamageControl != 0 || unit.Card.HeavyAA != 0 || unit.Card.LightAA != 1 {
			t.Errorf("%s 属性为生命 %d/%d、损管 %d、防空 %.1f/%.1f", unit.Name, unit.Strength, unit.MaxStrength, unit.Card.DamageControl, unit.Card.HeavyAA, unit.Card.LightAA)
		}
	}
	if transports != 10 {
		t.Fatalf("珊瑚海运输船数量为 %d，期望 10", transports)
	}
}
