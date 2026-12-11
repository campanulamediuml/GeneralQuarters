package game

import (
	"math"
	"testing"
)

// —— 水面对战验证 ——
//
// 不只看公式，而是跑真实的 resolveSurfaceBattle，统计"每次齐射的命中数"是否落在理论值附近。

// volleyHitRate 统计一艘船 n 次齐射的平均命中数，除以火炮点数得到每点命中率。
func volleyHitRate(t *testing.T, state *State, attacker *Unit, target *Unit, n int) float64 {
	t.Helper()
	state.Units = map[string]*Unit{attacker.ID: attacker, target.ID: target}
	state.Aircraft = map[string]*AirUnit{}
	hits := 0
	for i := 0; i < n; i++ {
		attacker.Strength = attacker.MaxStrength
		target.Strength = target.MaxStrength
		attacker.Damage = nil
		target.Damage = nil
		state.Units[attacker.ID] = attacker
		state.Units[target.ID] = target
		volley, _ := gunneryVolley(state, []Unit{*attacker}, []Unit{*target}, false)
		hits += len(volley)
	}
	return float64(hits) / float64(n) / float64(attacker.Card.Gunnery)
}

// 规则书 305 行：每点火炮提供一次基础 25% 的独立判定，无修正时实测应接近 25%。
func TestSurfaceGunneryBaseRate(t *testing.T) {
	state := State{Map: MapDefinition{}, Doctrines: map[string]string{"A": "us", "B": "japan"}, RNGState: 424242}
	attacker := &Unit{ID: "a", Faction: "A", Type: "BB", FleetID: "fa", Coord: "0101",
		Strength: 6, MaxStrength: 6, Card: ShipCard{Gunnery: 17, SpeedClass: "normal"}}
	target := &Unit{ID: "b", Faction: "B", Type: "BB", FleetID: "fb", Coord: "0101",
		Strength: 6, MaxStrength: 6, Card: ShipCard{SpeedClass: "normal", DamageControl: 10}}
	rate := volleyHitRate(t, &state, attacker, target, 3000)
	if math.Abs(rate-0.25) > 0.02 {
		t.Fatalf("基础命中率应接近 25%%，实测 %.3f", rate)
	}
}

// 规则书 310–312 行：靠下的单位打上方的单位要受罚，方向必须是单向的。
func TestSurfaceGunneryHasNoShipTypePenalty(t *testing.T) {
	state := State{Map: MapDefinition{}, Doctrines: map[string]string{"A": "us", "B": "japan"}}
	mk := func(id, typ, fleet string) *Unit {
		return &Unit{ID: id, Faction: "A", Type: typ, FleetID: fleet, Coord: "0101",
			Strength: 6, MaxStrength: 6, Card: ShipCard{Gunnery: 10}}
	}
	units := []*Unit{
		mk("bb", "BB", "f-bb"),
		mk("bc", "BC", "f-bc"),
		mk("ca", "CA", "f-ca"),
		mk("cl", "CL", "f-cl"),
		mk("dd", "DD", "f-dd"),
		mk("trs", "TRS", "f-trs"),
	}
	for _, attacker := range units {
		for _, target := range units {
			if got := gunneryChance(state, attacker, target, []Unit{*target}); math.Abs(got-25) > 0.01 {
				t.Fatalf("%s 打 %s 不应有舰种命中修正，实际 %.1f", attacker.Type, target.Type, got)
			}
		}
	}
}

func TestSurfaceGunneryActualHitsUnaffectedByShipSize(t *testing.T) {
	state := State{Map: MapDefinition{}, Doctrines: map[string]string{"A": "us", "B": "japan"}, RNGState: 777}
	cl := &Unit{ID: "cl", Faction: "A", Type: "CL", FleetID: "fa", Coord: "0101",
		Strength: 6, MaxStrength: 6, Card: ShipCard{Gunnery: 20, SpeedClass: "normal"}}
	bb := &Unit{ID: "bb", Faction: "B", Type: "BB", FleetID: "fb", Coord: "0101",
		Strength: 6, MaxStrength: 6, Card: ShipCard{SpeedClass: "normal", DamageControl: 10}}
	dd := &Unit{ID: "dd", Faction: "B", Type: "DD", FleetID: "fb", Coord: "0101",
		Strength: 6, MaxStrength: 6, Card: ShipCard{SpeedClass: "normal", DamageControl: 10}}
	vsBB := volleyHitRate(t, &state, cl, bb, 3000)
	vsDD := volleyHitRate(t, &state, cl, dd, 3000)
	if math.Abs(vsBB-0.25) > 0.03 || math.Abs(vsDD-0.25) > 0.03 {
		t.Fatalf("CL 打 BB 与打 DD 的实测命中率都应接近 25%%：打BB %.3f vs 打DD %.3f", vsBB, vsDD)
	}
}

// 火控雷达晴天最终 ×1.5（25% → 37.5%），降雨下再 ×1.5（20% → 45%），实测命中率都要跟上。
func TestSurfaceGunneryBonusesAffectActualHits(t *testing.T) {
	state := State{Map: MapDefinition{}, Doctrines: map[string]string{"A": "us", "B": "japan"}, RNGState: 999}
	attacker := &Unit{ID: "a", Faction: "A", Type: "BB", FleetID: "fa", Coord: "0101",
		Strength: 6, MaxStrength: 6, Card: ShipCard{Gunnery: 20, SpeedClass: "normal"}}
	target := &Unit{ID: "b", Faction: "B", Type: "BB", FleetID: "fb", Coord: "0101",
		Strength: 6, MaxStrength: 6, Card: ShipCard{SpeedClass: "normal", DamageControl: 10}}
	base := volleyHitRate(t, &state, attacker, target, 2500)
	attacker.Card.SurfaceRadar = true
	withRadar := volleyHitRate(t, &state, attacker, target, 2500)
	if math.Abs((withRadar-base)-0.125) > 0.03 {
		t.Fatalf("晴天火控雷达应 ×1.5（约 +12.5%%）：%.3f → %.3f", base, withRadar)
	}
	state.Map = MapDefinition{Cells: []MapCell{{Coord: "0101", Weather: "rain"}}}
	withRadarRain := volleyHitRate(t, &state, attacker, target, 2500)
	if math.Abs(withRadarRain-0.45) > 0.03 {
		t.Fatalf("降雨下火控雷达应 ×2.25（约 45%%）：实际 %.3f", withRadarRain)
	}
}

// 交战目标权重表：BB 打舰队时按 7/7/1/1 之类的权重分配。
func TestSurfaceTargetWeightsMatchTable(t *testing.T) {
	table := map[string]map[string]int{
		"BB": {"BB": 7, "BC": 7, "CV": 9, "CA": 7, "CL": 1, "DD": 1, "TRS": 3},
		"BC": {"BB": 5, "BC": 7, "CV": 9, "CA": 7, "CL": 3, "DD": 1, "TRS": 3},
		"CA": {"BB": 3, "BC": 3, "CV": 7, "CA": 5, "CL": 7, "DD": 7, "TRS": 1},
		"CL": {"BB": 1, "BC": 1, "CV": 1, "CA": 3, "CL": 7, "DD": 7, "TRS": 1},
		"DD": {"BB": 1, "BC": 1, "CV": 1, "CA": 1, "CL": 7, "DD": 7, "TRS": 1},
		"CV": {"BB": 1, "BC": 1, "CV": 1, "CA": 1, "CL": 3, "DD": 7, "TRS": 1},
	}
	for attacker, row := range table {
		for target, want := range row {
			if got := targetWeight(attacker, target); got != want {
				t.Fatalf("%s 打 %s 权重应为 %d，实际 %d", attacker, target, want, got)
			}
		}
	}
	// CVL/CVE 按 CV 结算（规则书 119 行）。
	if targetWeight("CVL", "BB") != 1 || targetWeight("CVE", "DD") != 7 {
		t.Fatal("轻航母应使用 CV 的攻击表")
	}
}

// 突袭判定：1942 年日军 +1、夜间日军 +1、美军 1943 后 +1（规则书 319–328 行）。
func TestSurpriseScoreModifiers(t *testing.T) {
	jp := []Unit{{ID: "b1", Faction: "B", Type: "DD", Card: ShipCard{Gunnery: 2}}}
	us := []Unit{{ID: "a1", Faction: "A", Type: "CL", Card: ShipCard{Gunnery: 2}}}
	state := State{RNGState: 1, Doctrines: map[string]string{"A": "us", "B": "japan"}, Year: 1942}
	score, mods := surpriseScore(&state, "B", jp, us, false)
	if score < 2 {
		t.Fatalf("1942 日军应有 d6+精锐+1，实际 %d（%v）", score, mods)
	}
	state.Night = true
	night, nightMods := surpriseScore(&state, "B", jp, us, false)
	if !(night >= score) {
		t.Fatalf("夜间日军应再加 1：%d → %d（%v）", score, night, nightMods)
	}
	state.Night = false
	state.Year = 1944
	usScore, usMods := surpriseScore(&state, "A", us, jp, false)
	if usScore < 2 {
		t.Fatalf("1943 年后的美军应有 d6+1，实际 %d（%v）", usScore, usMods)
	}
}
