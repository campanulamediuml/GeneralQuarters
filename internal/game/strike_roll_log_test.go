package game

import "testing"

func TestStrikeRollLogRecordsEachAttempt(t *testing.T) {
	disablePilotTrigger(t)
	state := sandboxState(t)
	attacker := &AirUnit{AircraftState: AircraftState{ID: "log-tbf", Faction: "A", Model: "TBF", Kind: "torpedo_bomber", Skill: PilotRookie,
		Status: "attack", TaskID: "strike-log", AntiShip: 3, Loadout: LoadoutTorpedoTank},
	}
	state.Aircraft = map[string]*AirUnit{attacker.ID: attacker}
	target := state.Units["b-cv-01"]
	target.Strength, target.MaxStrength = 99, 99
	target.Card.DamageControl = 99
	report := AirCombatReport{TargetAllocations: []StrikeAllocation{{Attacker: attacker.ID, Model: attacker.Model, ShipID: target.ID, ShipName: target.Name}}}
	state.RNGState = 42

	events := resolveBombingOn(&state, attacker, target, true, false, &report)
	var rollLog *StrikeRollLog
	battleEvents := 0
	for _, event := range events {
		if event.StrikeRoll != nil {
			rollLog = event.StrikeRoll
		}
		if event.Type == "strike_bombing" {
			battleEvents++
		}
	}
	if rollLog == nil {
		t.Fatal("没有生成逐骰日志")
	}
	if battleEvents != 1 {
		t.Fatalf("普通投弹战报数量变为%d", battleEvents)
	}
	if rollLog.AttackerID != attacker.ID || rollLog.TargetID != target.ID || rollLog.Loadout != LoadoutTorpedoTank {
		t.Fatalf("日志无法对应攻击机、目标和挂载：%+v", rollLog)
	}
	if rollLog.BaseAttack != 3 || rollLog.AttackValue != 3 || rollLog.PilotTriggered || rollLog.Dice != 1 || rollLog.DiceTier != 0 || rollLog.Advantage {
		t.Fatalf("攻击值或骰子档位记录错误：%+v", rollLog)
	}
	if len(rollLog.Attempts) != 3 {
		t.Fatalf("应记录3次投弹，实际%d", len(rollLog.Attempts))
	}
	hits := 0
	for index, attempt := range rollLog.Attempts {
		if attempt.Attack != index+1 || len(attempt.Rolls) != 1 {
			t.Fatalf("第%d次投弹记录错误：%+v", index+1, attempt)
		}
		wantHit := attempt.Rolls[0] < rollLog.Chance
		if attempt.Hit != wantHit {
			t.Fatalf("骰值%.4f与概率%.1f的结果应为%v，实际%v", attempt.Rolls[0], rollLog.Chance, wantHit, attempt.Hit)
		}
		if attempt.Hit {
			hits++
		}
	}
	if hits != rollLog.Hits || rollLog.Hits != report.TargetAllocations[0].Hits {
		t.Fatalf("逐骰命中数与汇总不一致：attempts=%d log=%d report=%d", hits, rollLog.Hits, report.TargetAllocations[0].Hits)
	}
}

func TestStrikeRollLogRecordsTriggeredPilotWithoutChangingDiceTier(t *testing.T) {
	previous := pilotTriggerRate
	pilotTriggerRate = 100
	t.Cleanup(func() { pilotTriggerRate = previous })
	state := sandboxState(t)
	attacker := &AirUnit{AircraftState: AircraftState{ID: "log-ace", Faction: "A", Model: "SBD", Kind: "dive_bomber", Skill: PilotAce,
		Status: "attack", TaskID: "strike-log-ace", AntiShip: 3, Loadout: LoadoutBombTank},
	}
	state.Aircraft = map[string]*AirUnit{attacker.ID: attacker}
	target := state.Units["b-cv-01"]
	target.Strength, target.MaxStrength = 99, 99
	target.Card.DamageControl = 99
	report := AirCombatReport{TargetAllocations: []StrikeAllocation{{Attacker: attacker.ID, Model: attacker.Model, ShipID: target.ID, ShipName: target.Name}}}

	events := resolveBombingOn(&state, attacker, target, false, false, &report)
	var rollLog *StrikeRollLog
	for _, event := range events {
		if event.StrikeRoll != nil {
			rollLog = event.StrikeRoll
		}
	}
	if rollLog == nil {
		t.Fatal("没有生成逐骰日志")
	}
	if !rollLog.PilotTriggered || rollLog.DiceTier != int(DiceTierNormal) || rollLog.Dice != 1 || rollLog.Advantage {
		t.Fatalf("精锐触发后应只修正命中率，不改变普通骰子档位：%+v", rollLog)
	}
	if rollLog.AttackValue != 3 || len(rollLog.Attempts) != 3 || report.BombAttempts != 3 {
		t.Fatalf("轰炸机普通炸弹应使用表列攻击值，熟练度不应增加投弹次数：attack=%d attempts=%d report=%d", rollLog.AttackValue, len(rollLog.Attempts), report.BombAttempts)
	}
	for _, attempt := range rollLog.Attempts {
		if len(attempt.Rolls) != 1 {
			t.Fatalf("熟练度不再增加骰子，实际记录应为单骰：%+v", attempt)
		}
		wantHit := attempt.Rolls[0] < rollLog.Chance*PilotAttackMultiplier(PilotAce)
		if attempt.Hit != wantHit {
			t.Fatalf("精锐触发后的命中应按基础命中率×1.5计算：%+v", attempt)
		}
	}
}
