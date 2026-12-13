package game

import "testing"

func TestGenericTankReplacesTaskSpecificTankOptions(t *testing.T) {
	for _, kind := range []string{"fighter", "dive_bomber", "torpedo_bomber", "recon"} {
		options := LoadoutOptions(kind, false, 2, 2)
		tankOptions := 0
		for _, option := range options {
			if NormalizeLoadout(option) == LoadoutTank {
				tankOptions++
			}
			if option == LoadoutAirTank || option == LoadoutReconTank || option == LoadoutTransfer {
				t.Fatalf("%s 仍提供旧副油箱选项 %s", kind, option)
			}
		}
		if tankOptions != 1 {
			t.Fatalf("%s 应只有一个通用副油箱选项，实际 %d：%v", kind, tankOptions, options)
		}
	}
	for _, legacy := range []Loadout{LoadoutTank, LoadoutAirTank, LoadoutReconTank, LoadoutTransfer} {
		if got := legacy.Label(); got != "副油箱" {
			t.Fatalf("%s 显示为 %q，应为副油箱", legacy, got)
		}
	}
}

func TestTransferRangeBonusBelongsToTaskNotLoadout(t *testing.T) {
	normal := MountedFuelForTask(10, LoadoutTank, "recon")
	if normal.Available() != 15 || normal.Internal != 10 || normal.Tank != 5 {
		t.Fatalf("纯副油箱航程错误：%+v", normal)
	}
	transfer := MountedFuelForTask(10, LoadoutTank, "transfer")
	if transfer.Available() != 23 || transfer.Internal != 18 || transfer.Tank != 5 {
		t.Fatalf("转场任务航程或燃油分账错误：%+v", transfer)
	}
	transfer.DropTank()
	if transfer.Available() != 18 {
		t.Fatalf("抛弃副油箱不应撤销转场任务加成，剩余主航程=%d", transfer.Available())
	}
	if got := SortieRangeForTask(10, LoadoutTank, "cap"); got != 15 {
		t.Fatalf("CAP 应为纯副油箱 ×1.5（15），不应获得转场任务加成：%d", got)
	}
}

func TestNormalizeLegacyTankLoadoutsPreservesFuel(t *testing.T) {
	state := State{
		Aircraft: map[string]*AirUnit{
			"cap":      {AircraftState: AircraftState{Loadout: LoadoutAirTank, Fuel: Fuel{Tank: 2, Internal: 7, Reserve: 4}}},
			"transfer": {AircraftState: AircraftState{Loadout: LoadoutTransfer, Fuel: Fuel{Tank: 3, Internal: 19, Reserve: 4}}},
		},
		GroundAir: map[string]*AirfieldAirUnit{
			"recon": {AircraftState: AircraftState{Loadout: LoadoutReconTank, Fuel: Fuel{Tank: 4, Internal: 12, Reserve: 4}}},
		},
	}
	NormalizeLoadouts(&state)
	for id, aircraft := range state.Aircraft {
		if aircraft.Loadout != LoadoutTank {
			t.Fatalf("%s 未迁移为通用副油箱：%s", id, aircraft.Loadout)
		}
	}
	if state.GroundAir["recon"].Loadout != LoadoutTank {
		t.Fatal("岸基侦察副油箱未迁移")
	}
	if got := state.Aircraft["transfer"].Fuel.Available(); got != 22 {
		t.Fatalf("迁移不应重算现有燃油：%d", got)
	}
}

func TestNormalizeLegacyReserveAircraftBeforeMidwayEntry(t *testing.T) {
	state := State{
		Phase: PhaseBattle,
		Units: map[string]*Unit{}, Aircraft: map[string]*AirUnit{},
		ReserveUnits: map[string]*Unit{
			"cv": {ID: "cv", FleetID: "cv", Faction: "A", Type: "CV", Card: ShipCard{HangarCapacity: 10}},
		},
		ReserveAircraft: map[string]*AirUnit{
			"fighter": {AircraftState: AircraftState{ID: "fighter", Faction: "A", Kind: "fighter", Model: "F4F-4 野猫", Status: "hangar", AntiGround: 1}, CarrierID: "cv"},
			"bomber":  {AircraftState: AircraftState{ID: "bomber", Faction: "A", Kind: "dive_bomber", Model: "SBD-3 无畏", Status: "hangar", AntiGround: 2, AntiShip: 2}, CarrierID: "cv"},
		},
	}
	NormalizeLoadouts(&state)
	BeginEntryDeployment(&state, "A")
	if len(state.ReserveAircraft) != 0 {
		t.Fatal("预备队应全部进入正式舰载机列表")
	}
	for _, id := range []string{"fighter", "bomber"} {
		aircraft := state.Aircraft[id]
		if aircraft == nil || !aircraft.BombCapable {
			t.Fatalf("旧预备队%s进场后丢失炸弹能力：%+v", id, aircraft)
		}
	}
	view := VisibleAviation(state, "A")
	if len(view.Carriers) != 1 || len(view.Carriers[0].Aircraft) != 2 {
		t.Fatalf("进场飞机应出现在航母面板：%+v", view.Carriers)
	}
	for _, aircraft := range view.Carriers[0].Aircraft {
		if !containsLoadout(LoadoutOptionsWithSupply(aircraft.Kind, false, aircraft.AntiGround, aircraft.AntiShip, aircraft.BombCapable, false, Supply{}), LoadoutBombTank) {
			t.Fatalf("%s的航母面板没有普通炸弹：%+v", aircraft.Model, aircraft.LoadoutOptions)
		}
	}
}

func TestGenericTankSupportsCapReconAndEscort(t *testing.T) {
	cases := []struct {
		kind   string
		task   string
		target StrikeTarget
	}{
		{"fighter", "cap", StrikeTargetShip},
		{"fighter", "attack", StrikeTargetShip},
		{"recon", "recon", StrikeTargetShip},
		{"dive_bomber", "recon", StrikeTargetShip},
	}
	for _, item := range cases {
		if reason := loadoutTaskMismatch(item.kind, item.task, item.target, LoadoutTank); reason != "" {
			t.Fatalf("%s/%s 不应与通用副油箱冲突：%s", item.kind, item.task, reason)
		}
	}
	if reason := loadoutTaskMismatch("dive_bomber", "attack", StrikeTargetShip, LoadoutTank); reason == "" {
		t.Fatal("只有副油箱的轰炸机不应被判定为可执行对舰投弹")
	}
}
