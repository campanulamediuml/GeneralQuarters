package game

import (
	"fmt"
	"testing"
)

func TestCAPTargetsEscortsByWeight(t *testing.T) {
	state := &State{RNGState: 7, Aircraft: map[string]*AirUnit{}}
	fighter := &AirUnit{AircraftState: AircraftState{ID: "f", Faction: "A", Kind: "fighter"}}
	bomber := &AirUnit{AircraftState: AircraftState{ID: "b", Faction: "A", Kind: "dive_bomber"}}
	state.Aircraft["f"] = fighter
	state.Aircraft["b"] = bomber
	targets := []*AirUnit{fighter, bomber}
	picks := map[string]int{}
	for i := 0; i < 20000; i++ {
		picks[weightedOperationalAircraft(state, targets, capFighterTargetWeight).ID]++
	}
	ratio := float64(picks["f"]) / 20000
	if ratio < 0.64 || ratio > 0.69 {
		t.Fatalf("1护航+1轰炸机时护航被选中比例应约 2/3，实际 %.3f", ratio)
	}
	uniform := 0
	for i := 0; i < 20000; i++ {
		if weightedOperationalAircraft(state, targets, 1).ID == "f" {
			uniform++
		}
	}
	if r := float64(uniform) / 20000; r < 0.48 || r > 0.52 {
		t.Fatalf("权重 1 时应各半，实际 %.3f", r)
	}
}

func TestDogfightCAPPrefersEscorts(t *testing.T) {
	disablePilotTrigger(t)
	build := func(seed uint64) (*State, []*AirUnit, []*AirUnit, *AirCombatReport) {
		state := &State{RNGState: seed, Year: 1944, Doctrines: map[string]string{"A": "us", "B": "japan"}, Aircraft: map[string]*AirUnit{}}
		attackers := []*AirUnit{}
		for i := 0; i < 2; i++ {
			a := &AirUnit{AircraftState: AircraftState{ID: fmt.Sprintf("f%d", i), Faction: "A", Kind: "fighter", Status: "attack", AirCombat: 1, Strength: 3}}
			state.Aircraft[a.ID] = a
			attackers = append(attackers, a)
		}
		for i := 0; i < 4; i++ {
			a := &AirUnit{AircraftState: AircraftState{ID: fmt.Sprintf("b%d", i), Faction: "A", Kind: "torpedo_bomber", Status: "attack", AirCombat: 0, Strength: 3}}
			state.Aircraft[a.ID] = a
			attackers = append(attackers, a)
		}
		cap := &AirUnit{AircraftState: AircraftState{ID: "cap", Faction: "B", Kind: "fighter", Status: "cap", AirCombat: 9, Strength: 1}}
		state.Aircraft["cap"] = cap
		return state, attackers, []*AirUnit{cap}, &AirCombatReport{}
	}
	hit := func(state *State, list []*AirUnit, kind string) int {
		n := 0
		for _, a := range list {
			if a.Kind == kind && (!operationalAircraft(state, a)) {
				n++
			}
		}
		return n
	}
	fighterHits, bomberHits := 0, 0
	const runs = 6000
	for r := 0; r < runs; r++ {
		state, attackers, defenders, report := build(uint64(r)*31 + 5)
		resolveDogfight(state, attackers, defenders, report)
		fighterHits += hit(state, attackers, "fighter")
		bomberHits += hit(state, attackers, "torpedo_bomber")
	}
	// 2 护航 + 4 轰炸机、权重 2：护航占目标池 4/8，命中数应与轰炸机相当；纯随机只有 1/3 对 2/3。
	f, b := float64(fighterHits)/runs, float64(bomberHits)/runs
	if f < 0.85 {
		t.Fatalf("CAP 应明显偏向攻击护航机（期望约 0.95 次命中/局），实际 %.3f", f)
	}
	if f < b*0.8 {
		t.Fatalf("护航被命中 %.2f 应与轰炸机 %.2f 相当（纯随机只有其一半）", f, b)
	}
}
