package game

import "testing"

func TestDiceTierTableClampsAndLabels(t *testing.T) {
	cases := []struct {
		tier  DiceTier
		label string
	}{
		{DiceTier4Disadvantage, "4骰劣势"},
		{DiceTier3Disadvantage, "3骰劣势"},
		{DiceTier2Disadvantage, "2骰劣势"},
		{DiceTierNormal, "普通"},
		{DiceTier2Advantage, "2骰优势"},
		{DiceTier3Advantage, "3骰优势"},
		{DiceTier4Advantage, "4骰优势"},
	}
	for _, test := range cases {
		if got := test.tier.String(); got != test.label {
			t.Fatalf("档位 %d 文案应为 %s，实际 %s", test.tier, test.label, got)
		}
	}
	if got := DiceTierNormal.Shift(20); got != DiceTier4Advantage {
		t.Fatalf("升档应封顶到4骰优势，实际 %s", got)
	}
	if got := DiceTierNormal.Shift(-20); got != DiceTier4Disadvantage {
		t.Fatalf("降档应封底到4骰劣势，实际 %s", got)
	}
}

func TestStrikeModifiersShareDiceTierTable(t *testing.T) {
	previous := pilotTriggerRate
	pilotTriggerRate = 100
	t.Cleanup(func() { pilotTriggerRate = previous })
	cases := []struct {
		name    string
		skill   string
		night   bool
		loadout Loadout
		expect  DiceTier
	}{
		{"新手鱼雷机挂炸弹", PilotRookie, false, LoadoutBomb, DiceTier2Disadvantage},
		{"普通鱼雷机挂炸弹", PilotRegular, false, LoadoutBomb, DiceTierNormal},
		{"老兵鱼雷机挂炸弹", PilotVeteran, false, LoadoutBomb, DiceTier2Advantage},
		{"精锐鱼雷机挂炸弹", PilotAce, false, LoadoutBomb, DiceTier3Advantage},
		{"精锐鱼雷机挂炸弹夜间", PilotAce, true, LoadoutBomb, DiceTier2Advantage},
		{"新手鱼雷机挂炸弹夜间", PilotRookie, true, LoadoutBomb, DiceTier3Disadvantage},
		{"精锐挂鱼雷夜间升档", PilotAce, true, LoadoutTorpedo, DiceTier2Advantage},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			state := State{RNGState: 7, Night: test.night}
			attacker := &AirUnit{AircraftState: AircraftState{Kind: "torpedo_bomber", Loadout: test.loadout, Skill: test.skill}}
			tier, triggered := rollPilotTier(&state, test.skill, strikeBaseDiceTier(state, attacker))
			if !triggered || tier != test.expect {
				t.Fatalf("最终档位应为 %s，实际 %s", test.expect, tier)
			}
		})
	}
}

func TestDiceTierProbabilities(t *testing.T) {
	cases := []struct {
		tier DiceTier
		want float64
	}{
		{DiceTier4Disadvantage, 6.25},
		{DiceTier3Disadvantage, 12.5},
		{DiceTier2Disadvantage, 25},
		{DiceTierNormal, 50},
		{DiceTier2Advantage, 75},
		{DiceTier3Advantage, 87.5},
		{DiceTier4Advantage, 93.75},
	}
	const trials = 4000
	for _, test := range cases {
		state := State{RNGState: 424242}
		hits := 0
		for range trials {
			if hit, _ := rollDiceTier(&state, 50, test.tier); hit {
				hits++
			}
		}
		rate := float64(hits) / trials * 100
		if rate < test.want-2.5 || rate > test.want+2.5 {
			t.Fatalf("%s 命中率应接近 %.2f%%，实际 %.2f%%", test.tier, test.want, rate)
		}
	}
}

func TestGroundStrikePilotTierDoesNotAddAttempts(t *testing.T) {
	previous := pilotTriggerRate
	pilotTriggerRate = 100
	t.Cleanup(func() { pilotTriggerRate = previous })
	state := sandboxState(t)
	airfield := state.Airfields["af-b-sentry"]
	attacker := &AirUnit{AircraftState: AircraftState{ID: "ace-ground", Faction: "A", Kind: "dive_bomber", Model: "SB2C",
		Status: "attack", Skill: PilotAce, Strength: 2, AntiGround: 3, TaskID: "ground-task", TaskKind: "attack",
		Loadout: LoadoutBombTank, Coord: airfield.Coord, TargetCoord: airfield.Coord, RemainingRange: 8, MaxRange: 12}, CarrierID: "a2-cv-01",
	}
	state.Aircraft = map[string]*AirUnit{attacker.ID: attacker}
	resolveGroundStrike(&state, "ground-task", airfield.Coord)
	if len(state.AirCombats) == 0 {
		t.Fatal("没有生成对地报告")
	}
	report := state.AirCombats[len(state.AirCombats)-1]
	if report.BombAttempts != 3 {
		t.Fatalf("轰炸机普通炸弹应使用表列对地值，熟练度不应增加投弹次数，实际 %d", report.BombAttempts)
	}
}
