package game

import (
	"fmt"
	"testing"
)

func factionProbeCard(dc int, armored bool, hangar int) ShipCard {
	return ShipCard{
		DamageControl:    dc,
		ArmoredCarrier:   armored,
		HangarCapacity:   hangar,
		DeckCapacity:     8,
		SpeedClass:       "fast",
		AirRadar:         true,
		SurfaceRadar:     true,
		FireControlRadar: boolPtr(true),
		MainGunCount:     0,
	}
}

func boolPtr(value bool) *bool { return &value }

func factionHangarHit(card ShipCard, faction string, doctrines map[string]string, aircraft int, armed bool, seed uint64) (int, int, bool) {
	state := &State{
		Units:     map[string]*Unit{},
		Aircraft:  map[string]*AirUnit{},
		RNGState:  seed,
		Doctrines: doctrines,
		Year:      1944,
	}
	carrier := &Unit{ID: "cv", Faction: faction, Name: "carrier", Type: "CV", Strength: 12, MaxStrength: 12, Card: card}
	state.Units[carrier.ID] = carrier
	for index := 0; index < aircraft; index++ {
		id := fmt.Sprintf("a%02d", index)
		plane := &AirUnit{AircraftState: AircraftState{ID: id, Faction: faction, Model: "B5N2", Kind: "torpedo_bomber", Status: "hangar", Strength: 1}, CarrierID: carrier.ID}
		if armed {
			plane.Loadout = LoadoutTorpedoTank
			plane.LoadoutManual = true
			plane.ServiceTurns = 1
		}
		state.Aircraft[id] = plane
	}
	syncArmedAircraft(state, nil)
	carrier.Card.Aircraft = aircraft
	before := carrier.Card.Aircraft
	applyGunOrBombHit(state, Hit{TargetID: carrier.ID, Cause: HitBomb})
	return before - carrier.Card.Aircraft, 12 - carrier.Strength, EnsureDamage(carrier).Fire == "burning"
}

// TestFactionHangarBombDifference 同样损管 4、同样挂弹被穿透：美军 CV 的 2 骰优势应比日军 CV 的普通单骰
// 出更少二次爆炸（日军航母不按阵营加劣势，差别只来自骰法档位）；装甲航母靠 5% 的穿透率少毁机。
func TestFactionHangarBombDifference(t *testing.T) {
	doctrines := map[string]string{"A": DoctrineUS, "B": DoctrineJapan}
	const runs = 10000
	type stat struct {
		aircraft float64
		strength float64
		burning  float64
	}
	measure := func(card ShipCard, faction string) stat {
		lost, strength, burning := 0, 0, 0
		for run := 0; run < runs; run++ {
			destroyed, delta, burned := factionHangarHit(card, faction, doctrines, 18, true, uint64(run)*2654435761+13)
			lost += destroyed
			strength += delta
			if burned {
				burning++
			}
		}
		return stat{
			aircraft: float64(lost) / runs,
			strength: float64(strength) / runs,
			burning:  float64(burning) * 100 / runs,
		}
	}
	us := measure(factionProbeCard(4, false, 24), "A")
	jp := measure(factionProbeCard(4, false, 18), "B")
	armored := measure(factionProbeCard(4, true, 20), "B")
	plain := measure(factionProbeCard(4, false, 20), "B")

	t.Logf("同样 DCT4：美军 CV 毁机 %.2f 结构 -%.2f 燃烧 %.1f%%；日军 CV 毁机 %.2f 结构 -%.2f 燃烧 %.1f%%",
		us.aircraft, us.strength, us.burning, jp.aircraft, jp.strength, jp.burning)
	t.Logf("日军装甲 CV 毁机 %.2f；普通 CV 毁机 %.2f", armored.aircraft, plain.aircraft)
	if jp.strength <= us.strength || jp.burning <= us.burning {
		t.Fatalf("美军 CV 的两骰优势应比日军 CV 的普通单骰造成更少二次爆炸：日军 %+v，美军 %+v", jp, us)
	}
	if armored.aircraft >= plain.aircraft*0.5 {
		t.Fatalf("装甲航母 5%% 穿透率应显著低于普通航母 25%%：%.2f vs %.2f", armored.aircraft, plain.aircraft)
	}
}
