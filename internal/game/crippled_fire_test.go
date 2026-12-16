package game

import "testing"

func TestSmallFireDoesNotDetachShip(t *testing.T) {
	state := sandboxState(t)
	unit := state.Units["a-bb-01"]
	addFire(unit, "small")
	resolveDetachments(&state)
	if unit.Withdrawing {
		t.Fatal("小型火灾不应触发撤离")
	}
	AdvanceShipConditions(&state)
	if unit.Damage.Fire != "small" {
		t.Fatalf("小型火灾在下一回合仍应持续：%+v", unit.Damage)
	}
	AdvanceShipConditions(&state)
	if unit.Damage.Fire != "" {
		t.Fatalf("小型火灾应在再下一回合开始扑灭：%+v", unit.Damage)
	}
}

func TestFloodingAndTiltDoNotDetachShip(t *testing.T) {
	state := sandboxState(t)
	unit := state.Units["a-bb-01"]
	damage := EnsureDamage(unit)
	damage.Flooding = []int{1, 2, 3}
	damage.Tilt = true
	resolveDetachments(&state)
	if unit.Withdrawing {
		t.Fatal("进水、倾斜的舰船不应自动脱离")
	}
}

func TestNonCarrierCombatWithdrawalThresholds(t *testing.T) {
	cases := []struct {
		name      string
		setup     func(*Unit)
		withdraws bool
	}{
		{
			name: "生命值恰好20%不撤离",
			setup: func(unit *Unit) {
				unit.MaxStrength = 10
				unit.Strength = 2
			},
		},
		{
			name: "生命值低于20%撤离",
			setup: func(unit *Unit) {
				unit.MaxStrength = 10
				unit.Strength = 1
			},
			withdraws: true,
		},
		{
			name: "失去动力撤离",
			setup: func(unit *Unit) {
				EnsureDamage(unit).Disabled = true
			},
			withdraws: true,
		},
		{
			name: "进水超过损管导致失去动力撤离",
			setup: func(unit *Unit) {
				unit.Card.DamageControl = 1
				EnsureDamage(unit).Flooding = []int{2, 2}
			},
			withdraws: true,
		},
		{
			name: "主炮恰好损失75%不撤离",
			setup: func(unit *Unit) {
				unit.Card.MainGunCount = 1
				EnsureDamage(unit).MainGunLoss = 3
			},
		},
		{
			name: "主炮损失超过75%撤离",
			setup: func(unit *Unit) {
				unit.Card.MainGunCount = 2
				EnsureDamage(unit).MainGunLoss = 7
			},
			withdraws: true,
		},
		{
			name: "起火燃烧本身不撤离",
			setup: func(unit *Unit) {
				EnsureDamage(unit).Fire = "burning"
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			state := sandboxState(t)
			unit := state.Units["a-bb-01"]
			escort := state.Units["a-dd-01"]
			originFleet := FleetKey(unit)
			tc.setup(unit)
			events := resolveDetachments(&state)
			if unit.Withdrawing != tc.withdraws {
				t.Fatalf("撤离状态错误：withdrawing=%v events=%+v", unit.Withdrawing, events)
			}
			if !tc.withdraws {
				if len(events) != 0 || FleetKey(unit) != originFleet {
					t.Fatalf("不应脱离主队：fleet=%s events=%+v", FleetKey(unit), events)
				}
				return
			}
			if FleetKey(unit) == originFleet || unit.Destination != "" || !hasEvent(events, "unit_detached") {
				t.Fatalf("受创舰应脱离主队进入自动撤离：%+v events=%+v", unit, events)
			}
			if !escort.Withdrawing || FleetKey(escort) != FleetKey(unit) || !hasEvent(events, "unit_escort_detached") {
				t.Fatalf("受创舰应带一艘驱逐舰护航撤离：%+v events=%+v", escort, events)
			}
			if repeated := resolveDetachments(&state); hasEvent(repeated, "unit_detached") {
				t.Fatalf("已经撤离的舰船不应重复脱离：%+v", repeated)
			}
		})
	}
}

func TestCarrierCombatWithdrawalConditions(t *testing.T) {
	cases := []struct {
		name      string
		setup     func(*Unit)
		withdraws bool
	}{
		{name: "飞行甲板摧毁撤离", setup: func(unit *Unit) { EnsureDamage(unit).DeckDestroyed = true }, withdraws: true},
		{name: "失去动力撤离", setup: func(unit *Unit) { EnsureDamage(unit).Disabled = true }, withdraws: true},
		{name: "单纯生命值低于20%不撤离", setup: func(unit *Unit) { unit.MaxStrength, unit.Strength = 10, 1 }},
		{name: "单纯主炮损失不撤离", setup: func(unit *Unit) {
			unit.Card.MainGunCount = 2
			EnsureDamage(unit).MainGunLoss = 7
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			state := sandboxState(t)
			carrier := state.Units["a2-cv-01"]
			originFleet := FleetKey(carrier)
			tc.setup(carrier)
			events := resolveDetachments(&state)
			if carrier.Withdrawing != tc.withdraws {
				t.Fatalf("航母撤离状态错误：withdrawing=%v events=%+v", carrier.Withdrawing, events)
			}
			if !tc.withdraws {
				if FleetKey(carrier) != originFleet {
					t.Fatalf("航母不应脱离主队：%s → %s", originFleet, FleetKey(carrier))
				}
				return
			}
			if FleetKey(carrier) == originFleet || !hasEvent(events, "unit_detached") {
				t.Fatalf("航母满足条件后应脱离并强制撤离：%+v", carrier)
			}
		})
	}
}

func TestCombatWithdrawalWithoutAvailableDestroyer(t *testing.T) {
	state := sandboxState(t)
	unit := state.Units["a-bb-01"]
	originFleet := FleetKey(unit)
	unit.MaxStrength, unit.Strength = 10, 1
	for _, member := range fleetMembers(&state, originFleet) {
		if member.Type == "DD" {
			state.Units[member.ID].Withdrawing = true
		}
	}

	events := resolveDetachments(&state)
	if !unit.Withdrawing || hasEvent(events, "unit_escort_detached") {
		t.Fatalf("没有可用驱逐舰时受创舰仍应撤离，但不应生成护航舰：%+v", events)
	}
	if len(fleetMembers(&state, FleetKey(unit))) != 1 {
		t.Fatal("没有可用驱逐舰时撤离编队应只有受创舰")
	}
}

func TestMainGunDamageAccumulatesTowardForcedWithdrawal(t *testing.T) {
	state := sandboxState(t)
	unit := state.Units["a-bb-01"]
	unit.Card.MainGunCount = 4
	for lost := 1; lost <= 3; lost++ {
		applySevereDamageResult(&state, unit, "main_gun_damage")
		resolveDetachments(&state)
		if unit.Withdrawing || EnsureDamage(unit).MainGunLoss != lost {
			t.Fatalf("损失%d/4门主炮不应撤离：%+v", lost, unit)
		}
	}
	applySevereDamageResult(&state, unit, "main_gun_damage")
	events := resolveDetachments(&state)
	if !unit.Withdrawing || unit.Card.MainGunCount != 0 || unit.Damage.MainGunLoss != 4 || !hasEvent(events, "unit_detached") {
		t.Fatalf("主炮全部损毁后应强制撤离：%+v events=%+v", unit, events)
	}
}
