package game

import (
	"fmt"
	"testing"
)

type dogfightComparisonCase struct {
	name                       string
	bombers, escorts, caps     int
	bomberCombat, escortCombat int
	capCombat                  int
}

type dogfightComparisonMetrics struct {
	bomberCasualties float64
	escortCasualties float64
	capDestroyed     float64
}

func resolveLegacyDogfightPhaseForComparison(state *State, attackers, defenders []*AirUnit, report *AirCombatReport, withdrawal bool) {
	escorts := []*AirUnit{}
	bombers := []*AirUnit{}
	for _, aircraft := range attackers {
		if aircraft.Kind == "fighter" {
			escorts = append(escorts, aircraft)
		} else {
			bombers = append(bombers, aircraft)
		}
	}
	columns := len(bombers)
	if columns < len(attackers) {
		columns = len(attackers)
	}
	if columns < 1 {
		columns = 1
	}
	type column struct {
		cap    []*AirUnit
		escort []*AirUnit
		bomber []*AirUnit
	}
	cols := make([]column, columns)
	for index, aircraft := range bombers {
		cols[index%columns].bomber = append(cols[index%columns].bomber, aircraft)
	}
	for index, aircraft := range escorts {
		cols[index%columns].escort = append(cols[index%columns].escort, aircraft)
	}
	for index, aircraft := range defenders {
		cols[index%columns].cap = append(cols[index%columns].cap, aircraft)
	}
	hitUnits := map[string]bool{}
	bomberPenalty, capBonus := 0, 0
	if len(escorts) == 0 {
		bomberPenalty, capBonus = -1, 1
	}
	pilotTiers := rollPilotTiers(state, attackers, defenders)
	for _, col := range cols {
		for _, escort := range col.escort {
			performAirAttack(state, escort, col.cap, 0, pilotTiers, hitUnits, report, true)
		}
		targets := col.escort
		if len(targets) == 0 {
			targets = col.bomber
		}
		for _, cap := range col.cap {
			performAirAttack(state, cap, targets, 0, pilotTiers, hitUnits, report, false)
		}
		for _, bomber := range col.bomber {
			performAirAttack(state, bomber, col.cap, bomberPenalty, pilotTiers, hitUnits, report, true)
		}
		if !withdrawal {
			for _, cap := range col.cap {
				performAirAttack(state, cap, col.bomber, capBonus, pilotTiers, hitUnits, report, false)
			}
		}
	}
	for _, aircraft := range attackers {
		if strikeBomber(aircraft) && operationalAircraft(state, aircraft) && !hitUnits[aircraft.ID] && !aircraft.Confusion && probabilityRoll(&state.RNGState) < 25 {
			aircraft.Confusion = true
		}
	}
	resolveAmmunition(state, attackers, defenders, report)
}

func resolveLegacyDogfightForComparison(state *State, attackers, defenders []*AirUnit, report *AirCombatReport) {
	resolveLegacyDogfightPhaseForComparison(state, attackers, defenders, report, false)
}

func runDogfightComparison(test dogfightComparisonCase, modern bool, seed uint64) dogfightComparisonMetrics {
	state := State{
		RNGState:  seed,
		Year:      1942,
		Doctrines: map[string]string{"A": "us", "B": "japan"},
		Aircraft:  map[string]*AirUnit{},
	}
	attackers := []*AirUnit{}
	bombers := []*AirUnit{}
	escorts := []*AirUnit{}
	defenders := []*AirUnit{}
	add := func(id, faction, kind string, combat int) *AirUnit {
		aircraft := &AirUnit{AircraftState: AircraftState{ID: id, Faction: faction, Kind: kind, Status: "attack", TaskID: id, AirCombat: combat, Strength: 2}}
		if faction == "B" {
			aircraft.Status = "cap"
		}
		state.Aircraft[id] = aircraft
		return aircraft
	}
	for index := 0; index < test.bombers; index++ {
		aircraft := add("bomber-"+string(rune('a'+index)), "A", "dive_bomber", test.bomberCombat)
		attackers = append(attackers, aircraft)
		bombers = append(bombers, aircraft)
	}
	for index := 0; index < test.escorts; index++ {
		aircraft := add("escort-"+string(rune('a'+index)), "A", "fighter", test.escortCombat)
		attackers = append(attackers, aircraft)
		escorts = append(escorts, aircraft)
	}
	for index := 0; index < test.caps; index++ {
		aircraft := add("cap-"+string(rune('a'+index)), "B", "fighter", test.capCombat)
		defenders = append(defenders, aircraft)
	}
	report := &AirCombatReport{}
	if modern {
		resolveDogfight(&state, attackers, defenders, report)
	} else {
		resolveLegacyDogfightForComparison(&state, attackers, defenders, report)
	}
	casualties := func(group []*AirUnit) float64 {
		count := 0
		for _, aircraft := range group {
			current := state.Aircraft[aircraft.ID]
			if current == nil || current.Returning {
				count++
			}
		}
		if len(group) == 0 {
			return 0
		}
		return float64(count) / float64(len(group))
	}
	return dogfightComparisonMetrics{
		bomberCasualties: casualties(bombers),
		escortCasualties: casualties(escorts),
		capDestroyed:     float64(report.DefenderLosses) / float64(len(defenders)),
	}
}

func TestDogfightRuleComparison(t *testing.T) {
	disablePilotTrigger(t)
	cases := []dogfightComparisonCase{
		{name: "无护航：4攻击机对2CAP", bombers: 4, caps: 2, bomberCombat: 1, escortCombat: 3, capCombat: 4},
		{name: "少量护航：4攻击机+2护航对2CAP", bombers: 4, escorts: 2, caps: 2, bomberCombat: 1, escortCombat: 3, capCombat: 4},
		{name: "充足护航：4攻击机+4护航对4CAP", bombers: 4, escorts: 4, caps: 4, bomberCombat: 1, escortCombat: 3, capCombat: 4},
		{name: "护航性能优势：4攻击机+4护航对4CAP", bombers: 4, escorts: 4, caps: 4, bomberCombat: 2, escortCombat: 5, capCombat: 2},
	}
	const runs = 2000
	modernByCase := map[string]dogfightComparisonMetrics{}
	for _, test := range cases {
		legacyTotal, modernTotal := dogfightComparisonMetrics{}, dogfightComparisonMetrics{}
		for seed := uint64(1); seed <= runs; seed++ {
			legacy := runDogfightComparison(test, false, seed)
			modern := runDogfightComparison(test, true, seed)
			legacyTotal.bomberCasualties += legacy.bomberCasualties
			legacyTotal.escortCasualties += legacy.escortCasualties
			legacyTotal.capDestroyed += legacy.capDestroyed
			modernTotal.bomberCasualties += modern.bomberCasualties
			modernTotal.escortCasualties += modern.escortCasualties
			modernTotal.capDestroyed += modern.capDestroyed
		}
		average := func(total dogfightComparisonMetrics) dogfightComparisonMetrics {
			return dogfightComparisonMetrics{
				bomberCasualties: 100 * total.bomberCasualties / runs,
				escortCasualties: 100 * total.escortCasualties / runs,
				capDestroyed:     100 * total.capDestroyed / runs,
			}
		}
		legacyAverage, modernAverage := average(legacyTotal), average(modernTotal)
		modernByCase[test.name] = modernAverage
		t.Logf("%s\n  旧规则：轰炸机退出 %.1f%%，护航退出 %.1f%%，CAP摧毁 %.1f%%\n  新规则：轰炸机退出 %.1f%%，护航退出 %.1f%%，CAP摧毁 %.1f%%",
			test.name,
			legacyAverage.bomberCasualties, legacyAverage.escortCasualties, legacyAverage.capDestroyed,
			modernAverage.bomberCasualties, modernAverage.escortCasualties, modernAverage.capDestroyed)
	}
	unescorted := modernByCase[cases[0].name]
	escorted := modernByCase[cases[1].name]
	if escorted.bomberCasualties >= unescorted.bomberCasualties {
		t.Fatalf("新规则下护航应摊薄 CAP 对轰炸机的火力：无护航 %.1f%%，有护航 %.1f%%", unescorted.bomberCasualties, escorted.bomberCasualties)
	}
	if escorted.bomberCasualties <= 0 || escorted.escortCasualties <= 0 {
		t.Fatalf("CAP 应能随机命中护航或轰炸机：%+v", escorted)
	}
}

type mixedDogfightMetrics struct {
	exits      map[string]int
	destroyed  map[string]int
	zeroExit   int
	zeroKilled int
}

func runMixedHellcatDogfight(zeroModel string, zeroStrength int, modern bool, seed uint64) mixedDogfightMetrics {
	state := State{
		RNGState:  seed,
		Year:      1944,
		Doctrines: map[string]string{"A": "us", "B": "japan"},
		Aircraft:  map[string]*AirUnit{},
	}
	attackers := []*AirUnit{}
	for _, spec := range []struct {
		id, model, kind  string
		combat, strength int
	}{
		{id: "f6f", model: "F6F-5 地狱猫", kind: "fighter", combat: 5, strength: 3},
		{id: "sb2c", model: "SB2C-4 地狱俯冲者", kind: "dive_bomber", combat: 2, strength: 2},
		{id: "tbf", model: "TBF", kind: "torpedo_bomber", combat: 1, strength: 3},
	} {
		aircraft := &AirUnit{AircraftState: AircraftState{ID: spec.id, Faction: "A", Model: spec.model, Kind: spec.kind, Status: "attack", TaskID: "strike", AirCombat: spec.combat, Strength: spec.strength}}
		state.Aircraft[spec.id] = aircraft
		attackers = append(attackers, aircraft)
	}
	defenders := []*AirUnit{}
	for index := 0; index < len(attackers); index++ {
		id := "zero-" + string(rune('a'+index))
		aircraft := &AirUnit{AircraftState: AircraftState{ID: id, Faction: "B", Model: zeroModel, Kind: "fighter", Status: "cap", TaskID: "cap", AirCombat: 3, Strength: zeroStrength}}
		state.Aircraft[id] = aircraft
		defenders = append(defenders, aircraft)
	}
	report := &AirCombatReport{}
	if modern {
		resolveDogfight(&state, attackers, defenders, report)
		resolveWithdrawalDogfight(&state, attackers, defenders, report)
	} else {
		resolveLegacyDogfightPhaseForComparison(&state, attackers, defenders, report, false)
		resolveLegacyDogfightPhaseForComparison(&state, attackers, defenders, report, true)
	}
	metrics := mixedDogfightMetrics{exits: map[string]int{}, destroyed: map[string]int{}}
	for _, id := range []string{"f6f", "sb2c", "tbf"} {
		aircraft := state.Aircraft[id]
		if aircraft == nil {
			metrics.exits[id] = 1
			metrics.destroyed[id] = 1
		} else if aircraft.Returning {
			metrics.exits[id] = 1
		}
	}
	for _, aircraft := range defenders {
		current := state.Aircraft[aircraft.ID]
		if current == nil {
			metrics.zeroExit++
			metrics.zeroKilled++
		} else if current.Returning {
			metrics.zeroExit++
		}
	}
	return metrics
}

func TestDogfightMixedHellcatStrikeAgainstEqualZeros(t *testing.T) {
	disablePilotTrigger(t)
	const runs = 5000
	for _, zero := range []struct {
		name     string
		strength int
	}{{name: "A6M2 零战21", strength: 1}, {name: "A6M5 零战52", strength: 2}} {
		for _, modern := range []bool{false, true} {
			total := mixedDogfightMetrics{exits: map[string]int{}, destroyed: map[string]int{}}
			for seed := uint64(1); seed <= runs; seed++ {
				result := runMixedHellcatDogfight(zero.name, zero.strength, modern, seed)
				for _, id := range []string{"f6f", "sb2c", "tbf"} {
					total.exits[id] += result.exits[id]
					total.destroyed[id] += result.destroyed[id]
				}
				total.zeroExit += result.zeroExit
				total.zeroKilled += result.zeroKilled
			}
			rule := "旧规则"
			if modern {
				rule = "新规则"
			}
			t.Logf("%s，%s：F6F退出/击毁 %.1f%%/%.1f%%，SB2C %.1f%%/%.1f%%，TBF %.1f%%/%.1f%%；零战平均每场退出 %.2f、击毁 %.2f（共3算子）",
				zero.name, rule,
				100*float64(total.exits["f6f"])/runs, 100*float64(total.destroyed["f6f"])/runs,
				100*float64(total.exits["sb2c"])/runs, 100*float64(total.destroyed["sb2c"])/runs,
				100*float64(total.exits["tbf"])/runs, 100*float64(total.destroyed["tbf"])/runs,
				float64(total.zeroExit)/runs, float64(total.zeroKilled)/runs)
		}
	}
}

func buildLargeStrikeDogfight(tbfCount, sb2cCount, f6fCount, zeroStrength int, seed uint64) (*State, []*AirUnit, []*AirUnit, *AirCombatReport) {
	state := &State{
		RNGState:  seed,
		Year:      1944,
		Doctrines: map[string]string{"A": "us", "B": "japan"},
		Aircraft:  map[string]*AirUnit{},
	}
	attackers := []*AirUnit{}
	addAttacker := func(id, model, kind string, combat, strength int) {
		aircraft := &AirUnit{AircraftState: AircraftState{ID: id, Faction: "A", Model: model, Kind: kind, Status: "attack", TaskID: "strike", AirCombat: combat, Strength: strength}}
		state.Aircraft[id] = aircraft
		attackers = append(attackers, aircraft)
	}
	for index := 0; index < tbfCount; index++ {
		addAttacker(fmt.Sprintf("tbf-%02d", index), "TBF", "torpedo_bomber", 1, 3)
	}
	for index := 0; index < sb2cCount; index++ {
		addAttacker(fmt.Sprintf("sb2c-%02d", index), "SB2C-4 地狱俯冲者", "dive_bomber", 2, 2)
	}
	for index := 0; index < f6fCount; index++ {
		addAttacker(fmt.Sprintf("f6f-%02d", index), "F6F-5 地狱猫", "fighter", 5, 3)
	}
	defenders := []*AirUnit{}
	for index := 0; index < tbfCount+sb2cCount+f6fCount; index++ {
		id := fmt.Sprintf("zero-%02d", index)
		aircraft := &AirUnit{AircraftState: AircraftState{ID: id, Faction: "B", Kind: "fighter", Status: "cap", TaskID: "cap", AirCombat: 3, Strength: zeroStrength}}
		state.Aircraft[id] = aircraft
		defenders = append(defenders, aircraft)
	}
	return state, attackers, defenders, &AirCombatReport{}
}

func runLargeStrikeDogfight(tbfCount, sb2cCount, f6fCount, zeroStrength int, modern bool, seed uint64) (float64, float64, float64) {
	state, attackers, defenders, report := buildLargeStrikeDogfight(tbfCount, sb2cCount, f6fCount, zeroStrength, seed)
	if modern {
		resolveDogfight(state, attackers, defenders, report)
	} else {
		resolveLegacyDogfightForComparison(state, attackers, defenders, report)
	}
	remaining := func(kind string) float64 {
		count := 0
		for _, aircraft := range attackers {
			if aircraft.Kind == kind && operationalAircraft(state, aircraft) {
				count++
			}
		}
		return float64(count)
	}
	return remaining("torpedo_bomber"), remaining("dive_bomber"), float64(report.DefenderLosses)
}

func TestDogfightLargeHellcatStrikeSurvivors(t *testing.T) {
	disablePilotTrigger(t)
	const runs = 5000
	for _, zero := range []struct {
		name     string
		strength int
	}{{name: "A6M2 零战21", strength: 1}, {name: "A6M5 零战52", strength: 2}} {
		for _, modern := range []bool{false, true} {
			tbfRemaining, sb2cRemaining, zeroDestroyed := 0.0, 0.0, 0.0
			for seed := uint64(1); seed <= runs; seed++ {
				tbf, sb2c, destroyed := runLargeStrikeDogfight(10, 8, 6, zero.strength, modern, seed)
				tbfRemaining += tbf
				sb2cRemaining += sb2c
				zeroDestroyed += destroyed
			}
			rule := "旧规则"
			if modern {
				rule = "新规则"
			}
			t.Logf("%s，%s：平均可投弹 TBF %.2f/10，SB2C %.2f/8；零战击毁 %.2f/24",
				zero.name, rule, tbfRemaining/runs, sb2cRemaining/runs, zeroDestroyed/runs)
		}
	}
}

func TestDogfightUnescortedLargeStrikeSurvivors(t *testing.T) {
	disablePilotTrigger(t)
	const runs = 5000
	for _, zero := range []struct {
		name     string
		strength int
	}{{name: "A6M2 零战21", strength: 1}, {name: "A6M5 零战52", strength: 2}} {
		for _, modern := range []bool{false, true} {
			tbfRemaining, sb2cRemaining, zeroDestroyed := 0.0, 0.0, 0.0
			for seed := uint64(1); seed <= runs; seed++ {
				tbf, sb2c, destroyed := runLargeStrikeDogfight(12, 12, 0, zero.strength, modern, seed)
				tbfRemaining += tbf
				sb2cRemaining += sb2c
				zeroDestroyed += destroyed
			}
			rule := "旧规则"
			if modern {
				rule = "新规则"
			}
			t.Logf("无护航12TBF+12SB2C，%s，%s：平均可投弹 TBF %.2f/12，SB2C %.2f/12；零战击毁 %.2f/24",
				zero.name, rule, tbfRemaining/runs, sb2cRemaining/runs, zeroDestroyed/runs)
		}
	}
}

func runLargeEscortKillAttribution(zeroStrength int, seed uint64) (int, int, int) {
	state, attackers, defenders, report := buildLargeStrikeDogfight(10, 8, 6, zeroStrength, seed)
	pilotTiers := rollPilotTiers(state, attackers, defenders)
	defenderIDs := map[string]bool{}
	for _, aircraft := range defenders {
		defenderIDs[aircraft.ID] = true
	}
	fighterKills, diveBomberKills, torpedoBomberKills := 0, 0, 0
	attack := func(roll dogfightInitiative) {
		if defenderIDs[roll.aircraft.ID] {
			performAirAttack(state, roll.aircraft, attackers, 0, pilotTiers, map[string]bool{}, report, false)
			return
		}
		before := report.DefenderLosses
		performAirAttack(state, roll.aircraft, defenders, 0, pilotTiers, map[string]bool{}, report, true)
		if report.DefenderLosses == before {
			return
		}
		switch roll.aircraft.Kind {
		case "fighter":
			fighterKills++
		case "dive_bomber":
			diveBomberKills++
		case "torpedo_bomber":
			torpedoBomberKills++
		}
	}
	rolls := rollDogfightInitiative(state, attackers, defenders)
	for _, roll := range rolls {
		attack(roll)
	}
	for _, roll := range rolls {
		attack(roll)
	}
	return fighterKills, diveBomberKills, torpedoBomberKills
}

func TestDogfightEscortKillAttribution(t *testing.T) {
	disablePilotTrigger(t)
	const runs = 5000
	for _, zero := range []struct {
		name     string
		strength int
	}{{name: "A6M2 零战21", strength: 1}, {name: "A6M5 零战52", strength: 2}} {
		fighterKills, diveBomberKills, torpedoBomberKills := 0, 0, 0
		for seed := uint64(1); seed <= runs; seed++ {
			fighter, dive, torpedo := runLargeEscortKillAttribution(zero.strength, seed)
			fighterKills += fighter
			diveBomberKills += dive
			torpedoBomberKills += torpedo
		}
		t.Logf("6F6F+10TBF+8SB2C对24%s：平均击毁来自 F6F %.3f、SB2C %.3f、TBF %.3f，合计 %.3f",
			zero.name, float64(fighterKills)/runs, float64(diveBomberKills)/runs, float64(torpedoBomberKills)/runs,
			float64(fighterKills+diveBomberKills+torpedoBomberKills)/runs)
	}
}

func TestDogfightSingleEscortLargeStrikeSurvivors(t *testing.T) {
	disablePilotTrigger(t)
	const runs = 5000
	for _, zero := range []struct {
		name     string
		strength int
	}{{name: "A6M2 零战21", strength: 1}, {name: "A6M5 零战52", strength: 2}} {
		for _, modern := range []bool{false, true} {
			tbfRemaining, sb2cRemaining, zeroDestroyed := 0.0, 0.0, 0.0
			for seed := uint64(1); seed <= runs; seed++ {
				tbf, sb2c, destroyed := runLargeStrikeDogfight(12, 11, 1, zero.strength, modern, seed)
				tbfRemaining += tbf
				sb2cRemaining += sb2c
				zeroDestroyed += destroyed
			}
			rule := "旧规则"
			if modern {
				rule = "新规则"
			}
			t.Logf("单护航1F6F+12TBF+11SB2C，%s，%s：平均可投弹 TBF %.2f/12，SB2C %.2f/11；零战击毁 %.2f/24",
				zero.name, rule, tbfRemaining/runs, sb2cRemaining/runs, zeroDestroyed/runs)
		}
	}
}

func resolveDogfightWithoutEscortModifiersForComparison(state *State, attackers, defenders []*AirUnit, report *AirCombatReport) {
	pilotTiers := rollPilotTiers(state, attackers, defenders)
	defenderIDs := map[string]bool{}
	for _, aircraft := range defenders {
		defenderIDs[aircraft.ID] = true
	}
	hitUnits := map[string]bool{}
	rolls := rollDogfightInitiative(state, attackers, defenders)
	for _, roll := range rolls {
		if defenderIDs[roll.aircraft.ID] {
			performAirAttack(state, roll.aircraft, attackers, 0, pilotTiers, hitUnits, report, false)
		} else {
			performAirAttack(state, roll.aircraft, defenders, 0, pilotTiers, hitUnits, report, true)
		}
	}
	for _, roll := range rolls {
		if defenderIDs[roll.aircraft.ID] {
			performAirAttack(state, roll.aircraft, attackers, 0, pilotTiers, hitUnits, report, false)
		}
	}
	for _, aircraft := range attackers {
		if strikeBomber(aircraft) && operationalAircraft(state, aircraft) && !hitUnits[aircraft.ID] && !aircraft.Confusion && probabilityRoll(&state.RNGState) < 25 {
			aircraft.Confusion = true
		}
	}
	resolveAmmunition(state, attackers, defenders, report)
}

func runLargeStrikeWithoutEscortModifiers(tbfCount, sb2cCount, f6fCount, zeroStrength int, seed uint64) (float64, float64, float64) {
	state, attackers, defenders, report := buildLargeStrikeDogfight(tbfCount, sb2cCount, f6fCount, zeroStrength, seed)
	resolveDogfightWithoutEscortModifiersForComparison(state, attackers, defenders, report)
	remaining := func(kind string) float64 {
		count := 0
		for _, aircraft := range attackers {
			if aircraft.Kind == kind && operationalAircraft(state, aircraft) {
				count++
			}
		}
		return float64(count)
	}
	return remaining("torpedo_bomber"), remaining("dive_bomber"), float64(report.DefenderLosses)
}

func runLargeStrikeTwoRoundsWithoutEscortModifiers(tbfCount, sb2cCount, f6fCount, zeroStrength int, seed uint64) (float64, float64, float64) {
	state, attackers, defenders, report := buildLargeStrikeDogfight(tbfCount, sb2cCount, f6fCount, zeroStrength, seed)
	resolveDogfight(state, attackers, defenders, report)
	remaining := func(kind string) float64 {
		count := 0
		for _, aircraft := range attackers {
			if aircraft.Kind == kind && operationalAircraft(state, aircraft) {
				count++
			}
		}
		return float64(count)
	}
	return remaining("torpedo_bomber"), remaining("dive_bomber"), float64(report.DefenderLosses)
}

func TestDogfightWithoutEscortModifiers(t *testing.T) {
	disablePilotTrigger(t)
	const runs = 5000
	cases := []struct {
		escorts, tbf, sb2c int
	}{
		{escorts: 0, tbf: 12, sb2c: 12},
		{escorts: 1, tbf: 12, sb2c: 11},
		{escorts: 2, tbf: 11, sb2c: 11},
		{escorts: 4, tbf: 10, sb2c: 10},
		{escorts: 6, tbf: 10, sb2c: 8},
	}
	for _, zero := range []struct {
		name     string
		strength int
	}{{name: "A6M2 零战21", strength: 1}, {name: "A6M5 零战52", strength: 2}} {
		for _, test := range cases {
			tbfRemaining, sb2cRemaining, zeroDestroyed := 0.0, 0.0, 0.0
			for seed := uint64(1); seed <= runs; seed++ {
				tbf, sb2c, destroyed := runLargeStrikeWithoutEscortModifiers(test.tbf, test.sb2c, test.escorts, zero.strength, seed)
				tbfRemaining += tbf
				sb2cRemaining += sb2c
				zeroDestroyed += destroyed
			}
			t.Logf("取消无护航修正，%s：%dF6F+%dTBF+%dSB2C，可投弹 %.2f+%.2f=%.2f，零战击毁 %.2f",
				zero.name, test.escorts, test.tbf, test.sb2c, tbfRemaining/runs, sb2cRemaining/runs,
				(tbfRemaining+sb2cRemaining)/runs, zeroDestroyed/runs)
		}
	}
}

func TestDogfightEscortHeavyFormation(t *testing.T) {
	disablePilotTrigger(t)
	const runs = 5000
	for _, zero := range []struct {
		name     string
		strength int
	}{{name: "A6M2 零战21", strength: 1}, {name: "A6M5 零战52", strength: 2}} {
		for _, attackKind := range []string{"TBF", "SB2C"} {
			tbfRemaining, sb2cRemaining, zeroDestroyed := 0.0, 0.0, 0.0
			for seed := uint64(1); seed <= runs; seed++ {
				tbfCount, sb2cCount := 0, 0
				if attackKind == "TBF" {
					tbfCount = 1
				} else {
					sb2cCount = 1
				}
				tbf, sb2c, destroyed := runLargeStrikeDogfight(tbfCount, sb2cCount, 23, zero.strength, true, seed)
				tbfRemaining += tbf
				sb2cRemaining += sb2c
				zeroDestroyed += destroyed
			}
			t.Logf("23F6F+1%s对24%s：唯一攻击机可投弹率 %.1f%%，零战击毁 %.2f/24",
				attackKind, zero.name, 100*(tbfRemaining+sb2cRemaining)/runs, zeroDestroyed/runs)
		}
	}
}

func TestDogfightTwoRoundsEscortComparison(t *testing.T) {
	disablePilotTrigger(t)
	const runs = 5000
	cases := []struct {
		name           string
		tbf, sb2c, f6f int
	}{
		{name: "无护航", tbf: 12, sb2c: 12},
		{name: "1护航", tbf: 12, sb2c: 11, f6f: 1},
		{name: "6护航", tbf: 10, sb2c: 8, f6f: 6},
		{name: "23护航+1TBF", tbf: 1, f6f: 23},
		{name: "23护航+1SB2C", sb2c: 1, f6f: 23},
	}
	for _, zero := range []struct {
		name     string
		strength int
	}{{name: "A6M2 零战21", strength: 1}, {name: "A6M5 零战52", strength: 2}} {
		for _, test := range cases {
			tbfRemaining, sb2cRemaining, zeroDestroyed := 0.0, 0.0, 0.0
			for seed := uint64(1); seed <= runs; seed++ {
				tbf, sb2c, destroyed := runLargeStrikeTwoRoundsWithoutEscortModifiers(test.tbf, test.sb2c, test.f6f, zero.strength, seed)
				tbfRemaining += tbf
				sb2cRemaining += sb2c
				zeroDestroyed += destroyed
			}
			t.Logf("双方两轮且无护航修正，%s，%s：可投弹 TBF %.2f、SB2C %.2f、合计 %.2f；零战击毁 %.2f/24",
				zero.name, test.name, tbfRemaining/runs, sb2cRemaining/runs, (tbfRemaining+sb2cRemaining)/runs, zeroDestroyed/runs)
		}
	}
}
