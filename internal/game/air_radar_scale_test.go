package game

import (
	"math"
	"testing"
)

// 规则书 11.3：雷达发现率 = 表值 × 编队规模系数 × 天气。
func TestAirVisibilityFactor(t *testing.T) {
	for _, test := range []struct {
		count int
		want  float64
	}{{0, 0.1}, {1, 0.1}, {2, 0.1375}, {4, 0.1 + 0.75*(1-math.Pow(0.95, 3))}, {24, 0.1 + 0.75*(1-math.Pow(0.95, 23))}} {
		if got := airVisibilityFactor(test.count); math.Abs(got-test.want) > 1e-9 {
			t.Fatalf("%d 架的规模系数应为 %.6f，实际 %.6f", test.count, test.want, got)
		}
	}
}

func TestRadarDetectionChanceScalesWithFormationAndWeather(t *testing.T) {
	state := State{Map: MapDefinition{Rows: 1, Cols: 4, Clouds: string([]byte{0, 1, 2, 3})}}
	// 美军航母表值 90：单机晴天 9%，24 架 55.75%。
	if got := detectionChance(state, 90, true, 1, "0101"); math.Abs(got-9) > 1e-9 {
		t.Fatalf("有雷达晴天单机应为 9%%，实际 %.4f", got)
	}
	if got := detectionChance(state, 90, true, 24, "0101"); math.Abs(got-55.7534) > 1e-3 {
		t.Fatalf("有雷达晴天 24 架应为 55.75%%，实际 %.4f", got)
	}
	// 有雷达：多云 ×0.5、降雨 ×0.25、风暴 ×0.25。
	for coord, want := range map[string]float64{"0102": 4.5, "0103": 2.25, "0104": 2.25} {
		if got := detectionChance(state, 90, true, 1, coord); math.Abs(got-want) > 1e-9 {
			t.Fatalf("有雷达 %s 单机应为 %.2f%%，实际 %.4f", coord, want, got)
		}
	}
	// 没雷达：表值 30 → 单机 3%；多云 ×0.5、降雨 ×0.25、风暴 ×0.1。
	for coord, want := range map[string]float64{"0101": 3, "0102": 1.5, "0103": 0.75, "0104": 0.3} {
		if got := detectionChance(state, 30, false, 1, coord); math.Abs(got-want) > 1e-9 {
			t.Fatalf("无雷达 %s 单机应为 %.2f%%，实际 %.4f", coord, want, got)
		}
	}
}

// 停在舰队头顶（距离 0）的侦察机吃的是 1 hex 那一档，不是"雷达看不见"。
func TestRadarTreatsOverheadAsOneHex(t *testing.T) {
	state := sandboxState(t)
	for _, id := range []string{"a2-cv-01", "a-dd-01"} {
		unit := state.Units[id]
		if near, overhead := radarDetectionChance(state, unit, 1), radarDetectionChance(state, unit, 0); near != overhead {
			t.Fatalf("%s 头顶发现率应等于 1 hex 一档（%.0f），实际 %.0f", id, near, overhead)
		}
	}
	if noRadarChance(0) != 30 {
		t.Fatalf("无雷达单位对头顶目标应为 30%%，实际 %.0f", noRadarChance(0))
	}
	rules := rulesFor(state, "A")
	if near, overhead := rules.AirfieldRadarChance(1), rules.AirfieldRadarChance(0); near == 0 || near != overhead {
		t.Fatalf("机场头顶发现率应等于 1 hex 一档（%.0f），实际 %.0f", near, overhead)
	}
}

// 单艘美军战列舰头顶：单机约 9%，24 架约 55.7%——侦察机基本靠目视，大编队才吃满雷达。
func TestRadarDetectionRateByFormationSize(t *testing.T) {
	trials := 4000
	for _, test := range []struct {
		count int
		want  float64
	}{{1, 9}, {24, 55.7534}} {
		state := State{
			Doctrines: map[string]string{"A": DoctrineUS},
			Units:     map[string]*Unit{"bb": {ID: "bb", Faction: "A", Type: "BB", Coord: "0202", Card: ShipCard{AirRadar: true}}},
		}
		hits := 0
		for seed := uint64(1); seed <= uint64(trials); seed++ {
			state.RNGState = seed * 2654435761
			if detected, _ := rollRadarDetectionAt(&state, "A", "0202", test.count); detected {
				hits++
			}
		}
		got := float64(hits) / float64(trials) * 100
		if math.Abs(got-test.want) > 2 {
			t.Fatalf("%d 架在雷达舰头顶的发现率应约 %.1f%%，实际 %.1f%%", test.count, test.want, got)
		}
	}
}
