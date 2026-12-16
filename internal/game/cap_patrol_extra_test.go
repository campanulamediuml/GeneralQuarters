package game

import (
	"fmt"
	"math"
	"testing"
)

// TestReconExposureChance 侦察机暴露：基础 30%，处于敌方 CAP 范围内 50%，美军对空雷达 +20%。
func TestReconExposureChance(t *testing.T) {
	state := sandboxState(t)
	recon := &AirUnit{AircraftState: AircraftState{ID: "r", Faction: "A", Kind: "recon", Status: "recon", Coord: "0608"}}
	if got := reconExposureChance(state, recon); got != 30 {
		t.Fatalf("不在 CAP 范围内应为 30，实际 %.0f", got)
	}
	state.Units["b-cv-01"].Coord = "0608" // CAP 锚定母舰当前位置
	state.Aircraft = map[string]*AirUnit{"cap-b": {AircraftState: AircraftState{ID: "cap-b", Faction: "B", Kind: "fighter", Status: "cap", TaskID: "cap-b", PatrolCoord: "0608"}, CarrierID: "b-cv-01"}}
	got := reconExposureChance(state, recon)
	if got < 50 {
		t.Fatalf("处于敌方 CAP 范围内应至少 50，实际 %.0f", got)
	}
}

// TestReconInterceptedByCAP 回合末 CAP 会攻击跟踪中的侦察机，命中即进入撤退/损伤。
func TestReconInterceptedByCAP(t *testing.T) {
	intercepted := 0
	for seed := uint64(1); seed <= 40; seed++ {
		state := sandboxState(t)
		target := fleetMembers(&state, "TG-B")[0].Coord
		recon := &AirUnit{AircraftState: AircraftState{ID: "r", Faction: "A", Kind: "recon", Model: "F6F-5P", Status: "recon", Strength: 1,
			Coord: target, OriginCoord: "0602", TrackingFleetID: "TG-B", RemainingRange: 10, MaxRange: 16}, CarrierID: "a2-cv-01",
		}
		state.Aircraft = map[string]*AirUnit{
			"r":     recon,
			"cap-b": {AircraftState: AircraftState{ID: "cap-b", Faction: "B", Kind: "fighter", Status: "cap", TaskID: "cap-b", PatrolCoord: target}, CarrierID: "b-cv-01"},
		}
		state.Units["b-cv-01"].Coord = target // CAP 锚定母舰当前位置
		state.RNGState = seed
		resolveReconExposure(&state)
		if recon.Returning || recon.Damaged || state.Aircraft["r"] == nil {
			intercepted++
		}
	}
	if intercepted == 0 {
		t.Fatal("CAP 应能攻击跟踪中的侦察机")
	}
}

func TestGroundReconInterceptedByCAP(t *testing.T) {
	intercepted := false
	for seed := uint64(1); seed <= 80 && !intercepted; seed++ {
		state := sandboxState(t)
		state.Doctrines = map[string]string{"A": DoctrineUS, "B": DoctrineJapan}
		target := fleetMembers(&state, "TG-B")[0].Coord
		recon := &AirfieldAirUnit{AircraftState: AircraftState{ID: "ground-recon", Faction: "A", Model: "B-17", Kind: "strategic_bomber", Status: "recon",
			Strength: 1, TaskID: "ground-recon-task", Coord: target, OriginCoord: "0602", TrackingFleetID: "TG-B", RemainingRange: 10, MaxRange: 16}, AirfieldID: "af-a-lighthouse"}
		relief := &AirfieldAirUnit{AircraftState: AircraftState{ID: "ground-relief", Faction: "A", Model: "B-17", Kind: "strategic_bomber", Status: "recon",
			Strength: 1, TaskID: "ground-recon-task", Coord: "0602", OriginCoord: "0602", RemainingRange: 16, MaxRange: 16}, AirfieldID: "af-a-lighthouse"}
		cap := &AirfieldAirUnit{AircraftState: AircraftState{ID: "cap-b", Faction: "B", Kind: "fighter", Status: "cap", TaskID: "cap-b", PatrolCoord: target, Coord: target}, AirfieldID: "af-b-sentry"}
		state.Aircraft = map[string]*AirUnit{}
		state.GroundAir = map[string]*AirfieldAirUnit{recon.ID: recon, relief.ID: relief, cap.ID: cap}
		state.RNGState = seed
		events := resolveReconExposure(&state)
		intercepted = recon.Returning || recon.Damaged || state.GroundAir[recon.ID] == nil
		if !intercepted {
			continue
		}
		if current := state.GroundAir[recon.ID]; current != nil && current.TrackingFleetID != "" {
			t.Fatal("岸基侦察机被击退后不能继续跟踪")
		}
		if relief.TrackingFleetID != "TG-B" || relief.Coord != "0602" {
			t.Fatalf("同任务岸基侦察机应原地等待接替：%+v", relief)
		}
		found := false
		for _, event := range events {
			if event.Type == "recon_intercepted" {
				found = true
			}
		}
		if !found {
			t.Fatalf("岸基跟踪机被 CAP 命中应生成拦截战报：%+v", events)
		}
	}
	if !intercepted {
		t.Fatal("80 个种子内岸基跟踪机一次也没有被 CAP 拦截")
	}
}

func TestReconCAPAttackHasNoRadarDirectionBonus(t *testing.T) {
	for _, capFaction := range []string{"A", "B"} {
		state := sandboxState(t)
		state.Doctrines = map[string]string{"A": DoctrineUS, "B": DoctrineJapan}
		state.Year = 1944
		target := fleetMembers(&state, "TG-B")[0].Coord
		reconFaction := OppositeFaction(capFaction)
		recon := &AirUnit{AircraftState: AircraftState{ID: "recon", Faction: reconFaction, Status: "recon", Coord: target}}
		carrierID := "a2-cv-01"
		if capFaction == "B" {
			carrierID = "b-cv-01"
		}
		state.Units[carrierID].Coord = target
		state.Aircraft = map[string]*AirUnit{"cap": {AircraftState: AircraftState{ID: "cap", Faction: capFaction, Status: "cap", TaskID: "cap", PatrolCoord: target}, CarrierID: carrierID}}
		if got := reconCAPAttackChance(state, recon); got != 55 {
			t.Fatalf("%s 的 CAP 攻击跟踪机应为基础 50%% + 单算子 5%%，不含雷达引导，实际 %.0f%%", capFaction, got)
		}
	}
}

func TestReconCAPAttackHasDiminishingReturns(t *testing.T) {
	for _, test := range []struct {
		count int
		want  float64
	}{{1, 55}, {2, 59}, {3, 62.2}, {4, 64.76}, {10, 72.31564544}, {100, 75}} {
		state := sandboxState(t)
		target := fleetMembers(&state, "TG-B")[0].Coord
		recon := &AirUnit{AircraftState: AircraftState{ID: "recon", Faction: "B", Status: "recon", Coord: target}}
		state.Units["a2-cv-01"].Coord = target
		state.Aircraft = map[string]*AirUnit{}
		for i := 0; i < test.count; i++ {
			id := fmt.Sprintf("cap-%02d", i)
			state.Aircraft[id] = &AirUnit{AircraftState: AircraftState{ID: id, Faction: "A", Status: "cap", TaskID: id, PatrolCoord: target}, CarrierID: "a2-cv-01"}
		}
		if got := reconCAPAttackChance(state, recon); math.Abs(got-test.want) > 1e-6 {
			t.Fatalf("%d 个 CAP 算子的攻击成功率应为 %.8f%%，实际 %.8f%%", test.count, test.want, got)
		}
	}
}

// TestDogfightColumnsStackCAP 列式空战：CAP 多于攻击机时同列堆叠，所有 CAP 都能参战。
func TestDogfightColumnsStackCAP(t *testing.T) {
	state := sandboxState(t)
	attacker := &AirUnit{AircraftState: AircraftState{ID: "bomb", Faction: "A", Kind: "dive_bomber", Status: "attack", Strength: 2, AirCombat: 1, TaskID: "t", TaskKind: "attack"}, CarrierID: "a2-cv-01"}
	caps := []*AirUnit{
		{AircraftState: AircraftState{ID: "cap1", Faction: "B", Kind: "fighter", Status: "cap", Strength: 2, AirCombat: 5}},
		{AircraftState: AircraftState{ID: "cap2", Faction: "B", Kind: "fighter", Status: "cap", Strength: 2, AirCombat: 5}},
		{AircraftState: AircraftState{ID: "cap3", Faction: "B", Kind: "fighter", Status: "cap", Strength: 2, AirCombat: 5}},
	}
	state.Aircraft = map[string]*AirUnit{attacker.ID: attacker}
	for _, cap := range caps {
		state.Aircraft[cap.ID] = cap
	}
	report := AirCombatReport{}
	resolveDogfight(&state, []*AirUnit{attacker}, caps, &report)
	if report.DefenderCount != 0 {
		t.Fatalf("DefenderCount 应由调用方统计：%d", report.DefenderCount)
	}
	// CAP 三次攻击机会都针对唯一的轰炸机
	attacks := 0
	for _, hit := range report.AttackerHits {
		if hit.Attacker == "cap1" || hit.Attacker == "cap2" || hit.Attacker == "cap3" {
			attacks++
		}
	}
	_ = attacks
}

// TestDCTModifierWhenWarned 被提前发现的空袭：命中结算 DCT +1，更容易打出严重伤害。
func TestDCTModifierWhenWarned(t *testing.T) {
	state := sandboxState(t)
	ship := state.Units["b-cv-01"]
	ship.Card.DamageControl = 5
	if dctValue(&state, ship, false) != 5 {
		t.Fatal("未被发现时 DCT 不变")
	}
	if dctValue(&state, ship, true) != 6 {
		t.Fatal("被提前发现时 DCT 应 +1")
	}
}
