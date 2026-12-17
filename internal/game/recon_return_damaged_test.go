package game

import "testing"

// 被空战命中后（「撤退」= Maintenance=1，「损伤」= Damaged=true）的侦察机仍然要
// 每回合朝母舰飞并降落，不能因为带着这两个标记就永远停在原地。
func TestDamagedReconStillFliesHome(t *testing.T) {
	for _, tc := range []struct {
		name   string
		damage func(*AirUnit)
	}{
		{"retreat", func(a *AirUnit) { a.Maintenance = 1 }},
		{"damaged", func(a *AirUnit) { a.Damaged = true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := sandboxState(t)
			aircraft := state.Aircraft["b-cv-04-dive_bomber-x1"]
			carrier := state.Units[aircraft.CarrierID]
			row, col, err := ParseCoord(carrier.Coord)
			if err != nil {
				t.Fatal(err)
			}
			aircraft.Status = "recon"
			aircraft.Launched = true
			aircraft.TaskID = "recon-hit"
			aircraft.TaskKind = "recon"
			aircraft.Heading = "W"
			aircraft.SectorWidth = 60
			aircraft.ReconRadius = 3
			aircraft.OriginCoord = carrier.Coord
			aircraft.Coord = Coord(row, col-3)
			aircraft.ReconDistance = 3
			aircraft.Fuel = Fuel{Tank: 0, Internal: 12, Reserve: 4}
			aircraft.MaxRange = 16
			aircraft.SetRange(12)
			aircraft.Returning = true
			tc.damage(aircraft)

			start := aircraft.Coord
			for turn := 0; turn < 6; turn++ {
				AdvanceAviation(&state)
			}
			if state.Aircraft[aircraft.ID] == nil {
				t.Fatalf("%s：侦察机被删除了", tc.name)
			}
			if airborne(aircraft) {
				t.Fatalf("%s：带伤返航的侦察机 6 回合后仍停在 %s（起点 %s），没有回到母舰 %s 降落", tc.name, aircraft.Coord, start, carrier.Coord)
			}
		})
	}
}

// 陆基侦察机同理：带伤 / 撤退标记不能把它钉在原地。
func TestDamagedGroundReconStillFliesHome(t *testing.T) {
	for _, tc := range []struct {
		name   string
		damage func(*AirfieldAirUnit)
	}{
		{"retreat", func(a *AirfieldAirUnit) { a.Maintenance = 1 }},
		{"damaged", func(a *AirfieldAirUnit) { a.Damaged = true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := coralCombatState(t)
			state.Timeline = nil
			g4m := reconPlane(&state, "af-b-rabaul-g4m-1")
			base := airfieldFor(&state, g4m.AirfieldID)
			row, col, err := ParseCoord(base.Coord)
			if err != nil {
				t.Fatal(err)
			}
			g4m.Coord = Coord(row+3, col)
			g4m.ReconDistance = 3
			g4m.Returning = true
			tc.damage(g4m)

			start := g4m.Coord
			for turn := 0; turn < 4; turn++ {
				advanceGroundRecon(&state, g4m)
				if state.GroundAir[g4m.ID] == nil || !airborne(g4m) {
					return
				}
			}
			t.Fatalf("%s：带伤返航的陆基侦察机仍停在 %s（起点 %s），没有回到机场 %s", tc.name, g4m.Coord, start, base.Coord)
		})
	}
}
