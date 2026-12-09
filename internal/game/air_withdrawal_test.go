package game

import "testing"

func runWithdrawalCombat(seed uint64, escorted, withdrawal bool) (State, AirCombatReport) {
	bomber := &AirUnit{AircraftState: AircraftState{ID: "bomber", Faction: "A", Kind: "dive_bomber", Model: "SBD", Status: "attack", TaskID: "strike", AirCombat: 0, Strength: 4}}
	cap := &AirUnit{AircraftState: AircraftState{ID: "cap", Faction: "B", Kind: "fighter", Model: "A6M", Status: "cap", TaskID: "cap", AirCombat: 10, Strength: 4}}
	attackers := []*AirUnit{bomber}
	state := State{
		RNGState:  seed,
		Year:      1943,
		Doctrines: map[string]string{"A": "us", "B": "japan"},
		Aircraft:  map[string]*AirUnit{"bomber": bomber, "cap": cap},
	}
	if escorted {
		escort := &AirUnit{AircraftState: AircraftState{ID: "escort", Faction: "A", Kind: "fighter", Model: "F4F", Status: "attack", TaskID: "strike", AirCombat: 0, Strength: 4}}
		attackers = append(attackers, escort)
		state.Aircraft[escort.ID] = escort
	}
	report := AirCombatReport{}
	if withdrawal {
		resolveWithdrawalDogfight(&state, attackers, []*AirUnit{cap}, &report)
	} else {
		resolveDogfight(&state, attackers, []*AirUnit{cap}, &report)
	}
	return state, report
}

func TestWithdrawalCAPDoesNotAttackTwice(t *testing.T) {
	disablePilotTrigger(t)
	fullCombatDidMore := false
	for seed := uint64(1); seed <= 64; seed++ {
		_, fullReport := runWithdrawalCombat(seed, false, false)
		_, withdrawalReport := runWithdrawalCombat(seed, false, true)
		fullHits := fullReport.AttackerLosses + fullReport.AttackerDisabled
		withdrawalHits := withdrawalReport.AttackerLosses + withdrawalReport.AttackerDisabled
		if withdrawalHits > fullHits {
			t.Fatalf("种子 %d：撤离空战的有效命中 %d 多于完整空战 %d", seed, withdrawalHits, fullHits)
		}
		if fullHits > withdrawalHits {
			fullCombatDidMore = true
		}
	}
	if !fullCombatDidMore {
		t.Fatal("完整空战没有体现第二次 CAP 攻击，测试前提不成立")
	}
}

func TestWithdrawalEscortScreensBomberFromSecondCAPAttack(t *testing.T) {
	disablePilotTrigger(t)
	fullCombatHitBomber := false
	for seed := uint64(1); seed <= 64; seed++ {
		fullState, _ := runWithdrawalCombat(seed, true, false)
		fullBomber := fullState.Aircraft["bomber"]
		if fullBomber == nil || fullBomber.Returning {
			fullCombatHitBomber = true
		}
		withdrawalState, _ := runWithdrawalCombat(seed, true, true)
		bomber := withdrawalState.Aircraft["bomber"]
		if bomber == nil || bomber.Returning {
			t.Fatalf("种子 %d：撤离阶段 CAP 攻击护航后仍第二次攻击了轰炸机", seed)
		}
	}
	if !fullCombatHitBomber {
		t.Fatal("完整空战没有第二次攻击轰炸机，测试前提不成立")
	}
}
