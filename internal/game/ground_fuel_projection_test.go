package game

import "testing"

func TestGroundStrikeProjectionPreservesFuelThroughBombingAndReturn(t *testing.T) {
	tests := []struct {
		name             string
		model            string
		loadout          Loadout
		fuel             Fuel
		wantAfterBombing int
		wantAfterReturn  int
	}{
		{name: "B-17", model: "B-17E 空中堡垒", loadout: LoadoutBombTank, fuel: Fuel{Internal: 34, Reserve: 4}, wantAfterBombing: 41, wantAfterReturn: 27},
		{name: "B-26", model: "B-26B 劫掠者", loadout: LoadoutTorpedoTank, fuel: Fuel{Internal: 17, Reserve: 4}, wantAfterBombing: 20, wantAfterReturn: 6},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			plane := &AirfieldAirUnit{AircraftState: AircraftState{ID: "ground-bomber", Faction: "A", Model: test.model,
				Status: "attack", TaskID: "strike", TaskKind: "attack", Loadout: test.loadout,
				Fuel: test.fuel, RemainingRange: test.fuel.Total()}, AirfieldID: "midway",
			}
			plane.RemainingRange = plane.Range()
			state := State{Aircraft: map[string]*AirUnit{}, GroundAir: map[string]*AirfieldAirUnit{plane.ID: plane}}
			restore := projectGroundTaskIntoAircraft(&state, plane.TaskID)
			projected := state.Aircraft[plane.ID]
			if projected.Fuel != test.fuel {
				t.Fatalf("投影丢失燃料账本：%+v → %+v", test.fuel, projected.Fuel)
			}
			markBombed(projected)
			projected.Returning = true
			restore()
			if !plane.Bombed || !plane.Returning {
				t.Fatalf("投弹或返航状态未回写：bombed=%t returning=%t", plane.Bombed, plane.Returning)
			}
			if got := plane.Range(); got != test.wantAfterBombing {
				t.Fatalf("投弹后的航程=%d，期望%d；燃料=%+v", got, test.wantAfterBombing, plane.Fuel)
			}
			plane.Spend(14)
			if got := plane.Range(); got != test.wantAfterReturn {
				t.Fatalf("返场后的航程=%d，期望%d；燃料=%+v", got, test.wantAfterReturn, plane.Fuel)
			}
		})
	}
}

func TestGroundProjectionPreservesTankDropAndReserve(t *testing.T) {
	plane := &AirfieldAirUnit{AircraftState: AircraftState{ID: "ground-bomber", Status: "attack", TaskID: "strike", TaskKind: "attack",
		Loadout: LoadoutBombTank, Fuel: Fuel{Tank: 2, Internal: 30, Reserve: ReserveRange}, RemainingRange: 32},
	}
	state := State{Aircraft: map[string]*AirUnit{}, GroundAir: map[string]*AirfieldAirUnit{plane.ID: plane}}
	restore := projectGroundTaskIntoAircraft(&state, plane.TaskID)
	projected := state.Aircraft[plane.ID]
	dropTank(projected)
	markBombed(projected)
	restore()
	if !plane.TankDropped || !plane.Bombed {
		t.Fatalf("抛油箱和投弹状态未回写：%+v", plane)
	}
	if plane.Fuel.Tank != 0 || plane.Fuel.Reserve != ReserveRange || plane.Range() != 36 {
		t.Fatalf("抛油箱或备用油账本损坏：%+v，航程%d", plane.Fuel, plane.Range())
	}
}

func TestGroundProjectionSupportsLegacyFlatRange(t *testing.T) {
	plane := &AirfieldAirUnit{AircraftState: AircraftState{ID: "legacy-b26", Status: "attack", TaskID: "strike", TaskKind: "attack",
		Loadout: LoadoutTorpedoTank, RemainingRange: 17},
	}
	state := State{Aircraft: map[string]*AirUnit{}, GroundAir: map[string]*AirfieldAirUnit{plane.ID: plane}}
	restore := projectGroundTaskIntoAircraft(&state, plane.TaskID)
	markBombed(state.Aircraft[plane.ID])
	restore()
	if got := plane.Range(); got != 20 {
		t.Fatalf("旧式平面账本投弹后航程=%d，期望20", got)
	}
	plane.Spend(14)
	if got := plane.Range(); got != 6 {
		t.Fatalf("旧式平面账本返场后航程=%d，期望6", got)
	}
}
