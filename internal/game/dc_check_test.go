package game

import "testing"

// 老回归测试依赖固定随机序列，关闭熟练度触发即可保持原来的普通判定。
func disablePilotTrigger(t *testing.T) {
	t.Helper()
	previous := pilotTriggerRate
	pilotTriggerRate = 0
	t.Cleanup(func() { pilotTriggerRate = previous })
}

func TestPilotTriggerRate(t *testing.T) {
	state := State{RNGState: 20240619}
	passed := 0
	const rolls = 2000
	for range rolls {
		if pilotTrigger(&state) {
			passed++
		}
	}
	rate := float64(passed) / rolls * 100
	if rate < 47 || rate > 53 {
		t.Fatalf("熟练度触发率应接近 50%%，实际 %.1f%%", rate)
	}
}

func TestPilotSkillShiftsDiceTier(t *testing.T) {
	previous := pilotTriggerRate
	pilotTriggerRate = 100
	t.Cleanup(func() { pilotTriggerRate = previous })
	cases := map[string]DiceTier{
		PilotRookie:  DiceTier2Disadvantage,
		PilotRegular: DiceTierNormal,
		PilotVeteran: DiceTier2Advantage,
		PilotAce:     DiceTier3Advantage,
	}
	for skill, want := range cases {
		state := State{RNGState: 7}
		tier, triggered := rollPilotTier(&state, skill, DiceTierNormal)
		if !triggered || tier != want {
			t.Fatalf("%s 触发后应为 %s，实际 %s（triggered=%v）", skill, want, tier, triggered)
		}
	}
}

func TestPilotTriggerFailureKeepsBaseTier(t *testing.T) {
	previous := pilotTriggerRate
	pilotTriggerRate = 0
	t.Cleanup(func() { pilotTriggerRate = previous })
	for _, skill := range []string{PilotRookie, PilotRegular, PilotVeteran, PilotAce} {
		state := State{RNGState: 7}
		tier, triggered := rollPilotTier(&state, skill, DiceTier2Disadvantage)
		if triggered || tier != DiceTier2Disadvantage {
			t.Fatalf("%s 未触发时不应改变基础档位：%s", skill, tier)
		}
	}
}

// 美军侦察基础值 +10%：同样的目标、同样的机型，只有阵营不同。
func TestUSReconBaseBonus(t *testing.T) {
	state := State{RNGState: 1, Year: 1944, Doctrines: map[string]string{"A": "us", "B": "japan"},
		Map: MapDefinition{Rows: 3, Cols: 5}}
	members := []Unit{{ID: "t1", FleetID: "target", Faction: "B", Type: "DD", Coord: "0104"}}
	us := &AirUnit{AircraftState: AircraftState{OriginCoord: "0101", SectorWidth: 60, Faction: "A"}}
	jp := &AirUnit{AircraftState: AircraftState{OriginCoord: "0101", SectorWidth: 60, Faction: "B"}}
	diff := reconDetectionChance(state, us, members) - reconDetectionChance(state, jp, members)
	if diff != 10 {
		t.Fatalf("美军侦察基础值应比日军高 10 点，实际差 %v", diff)
	}
	// 地面机场侦察走同一个字段。
	groundDiff := groundReconChance(state, &AirfieldAirUnit{AircraftState: AircraftState{Faction: "A", SectorWidth: 60, OriginCoord: "0101"}}, members) -
		groundReconChance(state, &AirfieldAirUnit{AircraftState: AircraftState{Faction: "B", SectorWidth: 60, OriginCoord: "0101"}}, members)
	if groundDiff != 10 {
		t.Fatalf("陆基侦察也应带美军 +10，实际差 %v", groundDiff)
	}
}
