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

func TestDamagedNonCarrierStaysInFleet(t *testing.T) {
	cases := []struct {
		name  string
		setup func(*Unit)
	}{
		{
			name: "损失80%生命值",
			setup: func(unit *Unit) {
				unit.Strength = unit.MaxStrength / 5
			},
		},
		{
			name: "起火燃烧",
			setup: func(unit *Unit) {
				EnsureDamage(unit).Fire = "burning"
			},
		},
		{
			name: "失去动力",
			setup: func(unit *Unit) {
				EnsureDamage(unit).Disabled = true
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			state := sandboxState(t)
			unit := state.Units["a-bb-01"]
			originFleet := FleetKey(unit)
			tc.setup(unit)
			events := resolveDetachments(&state)
			if len(events) != 0 {
				t.Fatalf("%s不应产生脱离事件：%+v", tc.name, events)
			}
			if unit.Withdrawing || FleetKey(unit) != originFleet {
				t.Fatalf("%s不应脱离主队：withdrawing=%v fleet=%s", tc.name, unit.Withdrawing, FleetKey(unit))
			}
			if escort := state.Units["a-dd-01"]; escort != nil && (escort.Withdrawing || FleetKey(escort) != originFleet) {
				t.Fatalf("%s不应带走护航舰：%+v", tc.name, escort)
			}
		})
	}
}
