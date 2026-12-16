package game

import "testing"

// TestSecondSmallFireEscalatesToBurning 小型火灾在同一回合内再次触发就升级为起火燃烧
// （规则书 432 行"本回合内再次触发小型火灾时，转为起火燃烧"）。
func TestSecondSmallFireEscalatesToBurning(t *testing.T) {
	state := sandboxState(t)
	unit := state.Units["a-bb-01"]
	addFire(unit, "small")
	if unit.Damage.Fire != "small" || unit.Damage.SmallFireHits != 1 {
		t.Fatalf("第一次小型火灾应只点小火：%+v", unit.Damage)
	}
	addFire(unit, "small")
	if unit.Damage.Fire != "burning" {
		t.Fatalf("第二次小型火灾应升级为起火燃烧：%+v", unit.Damage)
	}
}

// TestSmallFireLastsThroughFollowingTurn 小火覆盖受损回合和下一回合，到再下一回合开始才扑灭。
// 下一回合的触发计数重新开始，不会把上一轮的小火算成当回合第一次触发。
func TestSmallFireLastsThroughFollowingTurn(t *testing.T) {
	state := sandboxState(t)
	unit := state.Units["a-bb-01"]
	addFire(unit, "small")
	AdvanceShipConditions(&state)
	if unit.Damage.Fire != "small" || unit.Damage.SmallFireHits != 0 {
		t.Fatalf("小火应持续到下一回合，并重置当回合触发计数：%+v", unit.Damage)
	}
	addFire(unit, "small")
	if unit.Damage.Fire != "small" || unit.Damage.SmallFireHits != 1 {
		t.Fatalf("下一回合第一次触发仍应是小火：%+v", unit.Damage)
	}
	AdvanceShipConditions(&state)
	if unit.Damage.Fire != "" || unit.Damage.SmallFireHits != 0 || unit.Damage.SmallFireTurns != 0 {
		t.Fatalf("小火应在再下一回合开始扑灭：%+v", unit.Damage)
	}
}

func TestDeckDamageStartsDCTAfterFollowingTurn(t *testing.T) {
	state := sandboxState(t)
	carrier := state.Units["a2-cv-01"]
	carrier.Card.DamageControl = 10
	damageFlightDeck(carrier)

	events := AdvanceShipConditions(&state)
	if !carrier.Damage.DeckDamaged || hasEvent(events, "deck_repaired") || hasEvent(events, "deck_repair_failed") {
		t.Fatalf("甲板受损后的下一回合不应开始 DCT：damage=%+v events=%v", carrier.Damage, events)
	}
	events = AdvanceShipConditions(&state)
	if carrier.Damage.DeckDamaged || !hasEvent(events, "deck_repaired") {
		t.Fatalf("再下一回合应进行 DCT 并修复：damage=%+v events=%v", carrier.Damage, events)
	}
}

func TestDeckDamageFailedDCTPersists(t *testing.T) {
	state := sandboxState(t)
	carrier := state.Units["a2-cv-01"]
	carrier.Card.DamageControl = 0
	damageFlightDeck(carrier)
	AdvanceShipConditions(&state)

	events := AdvanceShipConditions(&state)
	if !carrier.Damage.DeckDamaged || !hasEvent(events, "deck_repair_failed") {
		t.Fatalf("DCT 失败后甲板应保持受损：damage=%+v events=%v", carrier.Damage, events)
	}
	events = AdvanceShipConditions(&state)
	if !carrier.Damage.DeckDamaged || !hasEvent(events, "deck_repair_failed") {
		t.Fatalf("修复失败后应每回合继续 DCT：damage=%+v events=%v", carrier.Damage, events)
	}
}

// TestCarrierWithdrawsWhenDisabled 航母失去动力时撤离；低生命和起火本身仍不是撤离条件。
func TestCarrierWithdrawsWhenDisabled(t *testing.T) {
	state := sandboxState(t)
	carrier := state.Units["a2-cv-01"]
	if carrier == nil || !IsCarrier(carrier) {
		t.Fatal("沙盒剧本应有美军航母 a2-cv-01")
	}
	carrier.Strength = 1
	damage := EnsureDamage(carrier)
	damage.Fire = "burning"
	damage.Disabled = true
	resolveDetachments(&state)
	if !state.Units["a2-cv-01"].Withdrawing {
		t.Fatal("航母失去动力后应进入撤离状态")
	}
}

// TestNonCarrierDoesNotWithdrawWithBurning 非航母起火燃烧也不会自动脱离主队。
func TestNonCarrierDoesNotWithdrawWithBurning(t *testing.T) {
	state := sandboxState(t)
	unit := state.Units["a-bb-01"]
	EnsureDamage(unit).Fire = "burning"
	resolveDetachments(&state)
	if state.Units["a-bb-01"].Withdrawing {
		t.Fatal("非航母起火燃烧不应强制脱离")
	}
}

// TestBurningFireDualDCT 起火燃烧每回合投两颗 DCT：全过扑灭、全不过扣 1 血且继续燃烧、一过一不过继续燃烧不扣血也不抽严重伤害。
func TestBurningFireDualDCT(t *testing.T) {
	// 1) 两颗全过（DC=10）：直接扑灭，不掉血。
	{
		state := State{RNGState: 1, Units: map[string]*Unit{
			"bb": {ID: "bb", Name: "华盛顿", Type: "BB", Faction: "A", Strength: 6, MaxStrength: 6, Card: ShipCard{DamageControl: 10}, Damage: &ShipDamage{Fire: "burning"}},
		}}
		events := AdvanceShipConditions(&state)
		if state.Units["bb"].Damage.Fire != "" || state.Units["bb"].Strength != 6 || !hasEvent(events, "fire_extinguished") {
			t.Fatalf("双 DCT 全过应扑灭且不掉血：unit=%+v events=%v", state.Units["bb"], events)
		}
	}
	// 2) 两颗全不过（DC=0）：不秒沉 6 血船，改为生命值 -1 且继续燃烧；1 血船归零沉没。
	{
		state := State{RNGState: 1, Units: map[string]*Unit{
			"bb": {ID: "bb", Name: "华盛顿", Type: "BB", Faction: "A", Strength: 6, MaxStrength: 6, Card: ShipCard{DamageControl: 0}, Damage: &ShipDamage{Fire: "burning"}},
			"dd": {ID: "dd", Name: "沃克", Type: "DD", Faction: "A", Strength: 1, MaxStrength: 1, Card: ShipCard{DamageControl: 0}, Damage: &ShipDamage{Fire: "burning"}},
		}}
		events := AdvanceShipConditions(&state)
		bb := state.Units["bb"]
		if bb == nil || bb.Strength != 5 || bb.Damage.Fire != "burning" {
			t.Fatalf("双 DCT 全不过应扣 1 血并继续燃烧，不应秒沉满血战列舰：bb=%+v events=%v", bb, events)
		}
		if state.Units["dd"] != nil {
			t.Fatalf("1 血驱逐舰双 DCT 全不过扣 1 血后应沉没：dd=%+v", state.Units["dd"])
		}
		if !hasEvent(events, "fire_out_of_control") {
			t.Fatalf("双 DCT 全不过应记录 fire_out_of_control：%v", events)
		}
	}
	// 3) 一过一不过（DC=5，遍历种子覆盖混合结果）：继续燃烧、不扣血、不抽严重伤害。
	{
		mixed := 0
		for seed := uint64(1); seed <= 100; seed++ {
			probe := State{RNGState: seed}
			first, second := d10(&probe), d10(&probe)
			if (first <= 5) == (second <= 5) {
				continue
			}
			mixed++
			state := State{RNGState: seed, Units: map[string]*Unit{
				"bb": {ID: "bb", Name: "华盛顿", Type: "BB", Faction: "A", Strength: 6, MaxStrength: 6, Card: ShipCard{DamageControl: 5}, Damage: &ShipDamage{Fire: "burning"}},
			}}
			events := AdvanceShipConditions(&state)
			bb := state.Units["bb"]
			if bb == nil || bb.Strength != 6 || bb.Damage.Fire != "burning" || hasEvent(events, "critical_damage") || hasEvent(events, "fire_out_of_control") || hasEvent(events, "fire_extinguished") {
				t.Fatalf("一过一不过应继续燃烧且无额外损伤：bb=%+v events=%v", bb, events)
			}
		}
		if mixed == 0 {
			t.Fatal("100 个种子里未覆盖到一过一不过的情况")
		}
	}
}
