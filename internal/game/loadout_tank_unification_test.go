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
	if normal.Available() != 13 || normal.Internal != 10 || normal.Tank != 3 {
		t.Fatalf("普通副油箱航程错误：%+v", normal)
	}
	transfer := MountedFuelForTask(10, LoadoutTank, "transfer")
	if transfer.Available() != 22 || transfer.Internal != 19 || transfer.Tank != 3 {
		t.Fatalf("转场任务航程或燃油分账错误：%+v", transfer)
	}
	transfer.DropTank()
	if transfer.Available() != 19 {
		t.Fatalf("抛弃副油箱不应撤销转场任务加成，剩余主航程=%d", transfer.Available())
	}
	if got := SortieRangeForTask(10, LoadoutTank, "cap"); got != 13 {
		t.Fatalf("CAP 不应获得转场任务加成：%d", got)
	}
}

func TestNormalizeLegacyTankLoadoutsPreservesFuel(t *testing.T) {
	state := State{
		Aircraft: map[string]*AirUnit{
			"cap":      {Loadout: LoadoutAirTank, Fuel: Fuel{Tank: 2, Internal: 7, Reserve: 4}},
			"transfer": {Loadout: LoadoutTransfer, Fuel: Fuel{Tank: 3, Internal: 19, Reserve: 4}},
		},
		GroundAir: map[string]*AirfieldAirUnit{
			"recon": {Loadout: LoadoutReconTank, Fuel: Fuel{Tank: 4, Internal: 12, Reserve: 4}},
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
