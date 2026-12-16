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

func TestFullDogfightAttackerActsInSecondRound(t *testing.T) {
	disablePilotTrigger(t)
	for seed := uint64(1); seed <= 128; seed++ {
		run := func(withdrawal bool) *AirUnit {
			attacker := &AirUnit{AircraftState: AircraftState{ID: "attacker", Faction: "A", Kind: "dive_bomber", Status: "attack", AirCombat: 10, Strength: 4}}
			defender := &AirUnit{AircraftState: AircraftState{ID: "defender", Faction: "B", Kind: "dive_bomber", Status: "cap", AirCombat: 0, Strength: 4}}
			state := State{RNGState: seed, Aircraft: map[string]*AirUnit{attacker.ID: attacker, defender.ID: defender}}
			if withdrawal {
				resolveWithdrawalDogfight(&state, []*AirUnit{attacker}, []*AirUnit{defender}, &AirCombatReport{})
			} else {
				resolveDogfight(&state, []*AirUnit{attacker}, []*AirUnit{defender}, &AirCombatReport{})
			}
			return state.Aircraft[defender.ID]
		}
		full := run(false)
		oneRound := run(true)
		if (full == nil || full.Returning) && oneRound != nil && !oneRound.Returning {
			return
		}
	}
	t.Fatal("完整遭遇空战没有体现攻击方的第二轮行动")
}

func TestCAPCanTargetAnyPositionInAttackFormation(t *testing.T) {
	disablePilotTrigger(t)
	for seed := uint64(1); seed <= 128; seed++ {
		first := &AirUnit{AircraftState: AircraftState{ID: "first", Faction: "A", Kind: "dive_bomber", Status: "attack", AirCombat: 0, Strength: 4}}
		last := &AirUnit{AircraftState: AircraftState{ID: "last", Faction: "A", Kind: "torpedo_bomber", Status: "attack", AirCombat: 0, Strength: 4}}
		escort := &AirUnit{AircraftState: AircraftState{ID: "escort", Faction: "A", Kind: "fighter", Status: "attack", AirCombat: 0, Strength: 4}}
		cap := &AirUnit{AircraftState: AircraftState{ID: "cap", Faction: "B", Kind: "fighter", Status: "cap", AirCombat: 10, Strength: 4}}
		attackers := []*AirUnit{first, last, escort}
		state := State{RNGState: seed, Doctrines: map[string]string{"A": "us", "B": "japan"}, Aircraft: map[string]*AirUnit{}}
		for _, aircraft := range append(attackers, cap) {
			state.Aircraft[aircraft.ID] = aircraft
		}
		resolveWithdrawalDogfight(&state, attackers, []*AirUnit{cap}, &AirCombatReport{})
		if last := state.Aircraft["last"]; last == nil || last.Returning {
			return
		}
	}
	t.Fatal("编队末尾的攻击机从未被 CAP 抽中，目标池不应受排列或列位置限制")
}

func TestCAPRandomlyTargetsEscortOrBomber(t *testing.T) {
	disablePilotTrigger(t)
	hitBomber, hitEscort := false, false
	for seed := uint64(1); seed <= 64; seed++ {
		state, _ := runWithdrawalCombat(seed, true, true)
		bomber := state.Aircraft["bomber"]
		hitBomber = hitBomber || bomber == nil || bomber.Returning
		escort := state.Aircraft["escort"]
		hitEscort = hitEscort || escort == nil || escort.Damaged || escort.Maintenance > 0
	}
	if !hitBomber || !hitEscort {
		t.Fatalf("CAP 应在护航和轰炸机之间随机选目标：命中轰炸机=%v，命中护航=%v", hitBomber, hitEscort)
	}
}
