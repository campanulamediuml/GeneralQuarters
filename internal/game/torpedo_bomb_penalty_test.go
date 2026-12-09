package game

import "testing"

// 鱼雷机挂炸弹进行低空水平反舰投弹时使用 0.8 命中系数，不再附加骰子劣势。
func TestTorpedoBomberBombShipPenalty(t *testing.T) {
	state := coralCombatState(t)
	state.Night = false
	target := firstEnemyShip(&state, "A")
	if target == nil {
		t.Fatal("找不到参照舰")
	}
	torpedoBomb := &AirUnit{AircraftState: AircraftState{Kind: "torpedo_bomber", Loadout: LoadoutBomb}}
	diveBomb := &AirUnit{AircraftState: AircraftState{Kind: "dive_bomber", Loadout: LoadoutBomb}}
	reference := strikeHitChance(state, diveBomb, target, false, true)
	want := reference * torpedoBomberBombShipPenalty
	if got := strikeHitChance(state, torpedoBomb, target, false, true); got != want {
		t.Fatalf("鱼雷机挂炸弹命中率应为 %.2f%%，实际 %.2f%%", want, got)
	}
	if got := strikeBaseDiceTier(state, torpedoBomb); got != DiceTierNormal {
		t.Fatalf("鱼雷机挂炸弹不应附加骰子档位，实际%s", got)
	}
	withTorpedo := &AirUnit{AircraftState: AircraftState{Kind: "torpedo_bomber", Loadout: LoadoutTorpedo}}
	if got := strikeHitChance(state, withTorpedo, target, false, true); got != reference {
		t.Fatalf("挂鱼雷不应吃0.8系数：基准 %.2f%%，实际 %.2f%%", reference, got)
	}
}

func TestNightFleetStrikeUsesDiceTierTable(t *testing.T) {
	state := State{}
	dive := &AirUnit{AircraftState: AircraftState{Kind: "dive_bomber", Loadout: LoadoutBomb}}
	torpedoBomb := &AirUnit{AircraftState: AircraftState{Kind: "torpedo_bomber", Loadout: LoadoutBomb}}
	if got := strikeBaseDiceTier(state, dive); got != DiceTierNormal {
		t.Fatalf("白天普通对舰投弹应为普通档，实际%s", got)
	}
	if got := strikeBaseDiceTier(state, torpedoBomb); got != DiceTierNormal {
		t.Fatalf("白天鱼雷机挂炸弹应为普通档，实际%s", got)
	}
	state.Night = true
	if got := strikeBaseDiceTier(state, dive); got != DiceTier2Disadvantage {
		t.Fatalf("夜间俯冲轰炸应为2骰劣势，实际%s", got)
	}
	if got := strikeBaseDiceTier(state, torpedoBomb); got != DiceTier2Disadvantage {
		t.Fatalf("夜间鱼雷机挂炸弹只应附加夜间2骰劣势，实际%s", got)
	}
}
