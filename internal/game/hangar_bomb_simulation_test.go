package game

import (
	"fmt"
	"testing"
)

func probeCarrierHangar(count, dc int, armed bool, seed uint64) (*State, *Unit) {
	state := &State{Units: map[string]*Unit{}, Aircraft: map[string]*AirUnit{}, RNGState: seed, Doctrines: map[string]string{"B": DoctrineJapan}}
	carrier := &Unit{
		ID: "cv", Faction: "B", Name: "翔鹤", Type: "CV", Strength: 12, MaxStrength: 12,
		Card: ShipCard{HangarCapacity: count, DeckCapacity: 8, DamageControl: dc},
	}
	state.Units[carrier.ID] = carrier
	for index := 0; index < count; index++ {
		id := fmt.Sprintf("a%02d", index)
		plane := &AirUnit{AircraftState: AircraftState{ID: id, Faction: "B", Model: "B5N2 九七舰攻",
			Kind: "torpedo_bomber", Status: "hangar", Strength: 1}, CarrierID: carrier.ID,
		}
		if armed {
			plane.Loadout = LoadoutTorpedoTank
			plane.LoadoutManual = true
			plane.ServiceTurns = 1
		}
		state.Aircraft[id] = plane
	}
	syncArmedAircraft(state, nil)
	carrier.Card.Aircraft = count
	return state, carrier
}

func TestHangarBombLossesAndSecondaryExplosion(t *testing.T) {
	const runs = 10000
	type result struct {
		aircraft    float64
		strength    float64
		burningRate float64
	}
	measure := func(armed bool) result {
		lost, strength, burning := 0, 0, 0
		for run := 0; run < runs; run++ {
			state, carrier := probeCarrierHangar(18, 3, armed, uint64(run)*2654435761+7)
			beforeAircraft, beforeStrength := carrier.Card.Aircraft, carrier.Strength
			applyGunOrBombHit(state, Hit{TargetID: carrier.ID, Cause: HitBomb})
			lost += beforeAircraft - carrier.Card.Aircraft
			strength += beforeStrength - carrier.Strength
			if EnsureDamage(carrier).Fire == "burning" {
				burning++
			}
		}
		return result{
			aircraft:    float64(lost) / runs,
			strength:    float64(strength) / runs,
			burningRate: float64(burning) * 100 / runs,
		}
	}
	armed := measure(true)
	empty := measure(false)
	t.Logf("DCT=3、机库 18 架，每发航弹：挂实弹 毁机 %.2f 结构 -%.2f 燃烧 %.1f%%；未挂实弹 毁机 %.2f 结构 -%.2f 燃烧 %.1f%%",
		armed.aircraft, armed.strength, armed.burningRate, empty.aircraft, empty.strength, empty.burningRate)
	for name, got := range map[string]float64{"挂实弹": armed.aircraft, "未挂实弹": empty.aircraft} {
		if got < 0.4 || got > 0.8 {
			t.Fatalf("%s机库每发平均毁机应约为 75%%×25%%×3，实际 %.2f", name, got)
		}
	}
	if armed.strength <= empty.strength || armed.burningRate <= empty.burningRate {
		t.Fatalf("挂实弹机库应追加小火和二次爆炸：armed=%+v empty=%+v", armed, empty)
	}
}
