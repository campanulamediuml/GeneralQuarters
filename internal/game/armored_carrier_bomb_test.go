package game

import "testing"

func TestArmoredDeckPenetrationUsesFixedChance(t *testing.T) {
	const runs = 10000
	penetrationRate := func(dc int) float64 {
		card := factionProbeCard(dc, true, 20)
		penetrated := 0
		for run := 0; run < runs; run++ {
			state := &State{
				Units:     map[string]*Unit{},
				Aircraft:  map[string]*AirUnit{},
				RNGState:  uint64(run)*2654435761 + 19,
				Doctrines: map[string]string{"B": DoctrineJapan},
			}
			carrier := &Unit{ID: "cv", Faction: "B", Name: "大凤", Type: "CV", Strength: 12, MaxStrength: 12, Card: card}
			state.Units[carrier.ID] = carrier
			events := carrierDeckHitEffect(state, carrier, HitBomb, false, true)
			for _, event := range events {
				if event.Type == "hangar_penetrated" {
					penetrated++
				}
			}
		}
		return float64(penetrated) * 100 / runs
	}
	strong := penetrationRate(9)
	weak := penetrationRate(1)
	t.Logf("装甲航母本次甲板损伤后的穿透率：损管9 = %.2f%%，损管1 = %.2f%%", strong, weak)
	for _, got := range []float64{strong, weak} {
		if got < 4 || got > 6 {
			t.Fatalf("装甲航母穿透率应固定接近 5%%，实际 %.2f%%", got)
		}
	}
}
