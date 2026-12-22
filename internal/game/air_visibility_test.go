package game

import (
	"fmt"
	"strings"
	"testing"
)

// 雷达截获敌方编队后，在未与 CAP 接敌前只显示大/小编队，不暴露机型、精确数量与预定目标。
func TestRadarRevealsEnemyAirTaskAsSizeBandOnly(t *testing.T) {
	state := State{
		Turn:      3,
		Doctrines: map[string]string{"A": "us", "B": "japan"},
		Units: map[string]*Unit{
			"cv-a": {ID: "cv-a", Faction: "A", Type: "CV", Coord: "0202", Card: ShipCard{AirRadar: true}},
		},
		Aircraft: map[string]*AirUnit{
			"atk": {AircraftState: AircraftState{
				ID: "atk", Faction: "B", Kind: "dive_bomber", Model: "D3A", Picture: "misc/image/aircraft/d3a1.png",
				TaskID: "task-b", TaskKind: "attack", Status: "attack", Coord: "0203", TargetCoord: "0202", MaxRange: 10,
			}, CarrierID: "cv-b"},
		},
		Map:       MapDefinition{Rows: 7, Cols: 9},
		RNGState:  1,
		Airfields: map[string]*Airfield{},
	}
	found := false
	for i := 0; i < 40 && !found; i++ {
		detectAirTaskByRadar(&state, "A", state.Aircraft["atk"])
		found = len(VisibleEnemyAir(state, "A")) > 0
	}
	if !found {
		t.Fatal("近距离雷达始终没有发现敌方编队")
	}
	contact := VisibleEnemyAir(state, "A")[0]
	if !strings.HasPrefix(contact.TaskID, "air-contact-") || contact.TaskID == "task-b" || contact.Coord != "0203" || contact.SizeBand != AirSizeSmall || contact.Identified {
		t.Fatalf("未接敌雷达接触应为匿名、未识别小编队：%+v", contact)
	}
	if state.AirContacts["A"]["task-b"].TaskID != "task-b" {
		t.Fatal("公开接触 ID 不应改写引擎内部任务 ID")
	}
	if contact.Count != 0 || len(contact.Models) != 0 || len(contact.Pictures) != 0 || contact.Kind != "" || contact.TargetCoord != "" {
		t.Fatalf("未与 CAP 接敌不应泄露精确数量、机型、任务类型或预定目标：%+v", contact)
	}
	if len(VisibleEnemyAir(state, "B")) != 0 {
		t.Fatal("不应把己方编队当成敌方可见目标")
	}
}

func TestRadarRevealsLargeFormationAndDropsAfterLeavingRadar(t *testing.T) {
	state := State{
		Turn:      3,
		Doctrines: map[string]string{"A": "us", "B": "japan"},
		Units: map[string]*Unit{
			"cv-a": {ID: "cv-a", Faction: "A", Type: "CV", Coord: "0202", Card: ShipCard{AirRadar: true}},
		},
		Aircraft:  map[string]*AirUnit{},
		GroundAir: map[string]*AirfieldAirUnit{},
		Map:       MapDefinition{Rows: 12, Cols: 14},
		RNGState:  1,
		Airfields: map[string]*Airfield{},
	}
	for i := 0; i < 6; i++ {
		id := fmt.Sprintf("ground-%d", i)
		state.GroundAir[id] = &AirfieldAirUnit{
			AircraftState: AircraftState{
				ID: id, Faction: "B", Kind: "dive_bomber", Model: "D3A", Picture: "misc/image/aircraft/d3a1.png",
				TaskID: "ground-strike", TaskKind: "attack", Status: "attack", Coord: "0203", TargetCoord: "0202",
			},
			AirfieldID: "af-b",
		}
	}
	found := false
	for i := 0; i < 40 && !found; i++ {
		resolveAirVisibility(&state)
		found = len(VisibleEnemyAir(state, "A")) > 0
	}
	if !found {
		t.Fatal("岸基大编队没有进入雷达判定")
	}
	contact := VisibleEnemyAir(state, "A")[0]
	if contact.SizeBand != AirSizeMedium || contact.Identified || contact.Count != 0 || len(contact.Pictures) != 0 {
		t.Fatalf("5–8 算子未接敌应只报中编队且隐藏机型/数量：%+v", contact)
	}

	// 飞离雷达范围后下一回合不再追踪。
	state.Turn++
	for _, unit := range state.GroundAir {
		unit.Coord = "1113"
	}
	resolveAirVisibility(&state)
	if len(VisibleEnemyAir(state, "A")) != 0 {
		t.Fatalf("离开雷达范围后不应继续跟踪：%v", VisibleEnemyAir(state, "A"))
	}
}

// CAP 接敌后才判明机型与精确数量；接敌后脱离返航的编队（含全队返航或单机脱离）不再可见。
func TestCAPEngagementIdentifiesFormationAndHidesDisengagedReturners(t *testing.T) {
	state := State{
		Turn:      5,
		Doctrines: map[string]string{"A": "us", "B": "japan"},
		Units: map[string]*Unit{
			"cv-a": {ID: "cv-a", Faction: "A", Type: "CV", Coord: "0505", Card: ShipCard{AirRadar: true}},
		},
		Aircraft: map[string]*AirUnit{
			"cap-1": {AircraftState: AircraftState{
				ID: "cap-1", Faction: "A", Kind: "fighter", Model: "F4F", TaskID: "cap-a",
				TaskKind: "cap", Status: "cap", Coord: "0505", PatrolCoord: "0505", MaxRange: 10,
			}, CarrierID: "cv-a"},
		},
		Map:       MapDefinition{Rows: 12, Cols: 14},
		RNGState:  42,
		Airfields: map[string]*Airfield{},
	}
	attackers := []*AirUnit{}
	for i := 0; i < 6; i++ {
		id := fmt.Sprintf("b-atk-%d", i)
		u := &AirUnit{
			AircraftState: AircraftState{
				ID: id, Faction: "B", Kind: "dive_bomber", Model: "D3A1", Picture: "misc/image/aircraft/d3a1.png",
				TaskID: "wave-b", TaskKind: "attack", Status: "attack", Coord: "0507", TargetCoord: "0505", MaxRange: 10,
			},
			CarrierID: "cv-b",
		}
		state.Aircraft[id] = u
		attackers = append(attackers, u)
	}

	// CAP 与该编队接敌，且接敌中 2 架被打退转入返航脱离，4 架继续突防。
	recordCAPAirEngagement(&state, "A", attackers, "0507")
	attackers[0].Returning = true
	attackers[1].Returning = true
	resolveAirVisibility(&state)

	visible := VisibleEnemyAir(state, "A")
	if len(visible) != 1 {
		t.Fatalf("CAP 接敌且仍有未脱离编队时应可见 1 条接触，实际 %d", len(visible))
	}
	c := visible[0]
	// 接敌判明机型，但数量只给档位（6 个算子 → 中编队 5–8），不给精确数。
	if !c.Identified || c.DetectedBy != "cap" || c.Count != 0 || c.SizeBand != AirSizeMedium {
		t.Fatalf("CAP 接敌当回合应判明机型并只给规模档位：%+v", c)
	}
	if len(c.Models) != 1 || c.Models[0] != "D3A1" || len(c.Pictures) != 1 || c.Pictures[0] != "misc/image/aircraft/d3a1.png" {
		t.Fatalf("CAP 接敌当回合应判明机型与素材：%+v", c)
	}
	if c.TargetCoord != "" || c.Returning || c.Kind != "" || c.TaskID == "wave-b" || !strings.HasPrefix(c.TaskID, "air-contact-") {
		t.Fatalf("即使 CAP 接敌也不应泄露预定目标格、返航标记或内部任务身份：%+v", c)
	}

	// 全部脱离返航（即使坐标仍靠近我方雷达）：脱离出去的编队不再可见。
	for _, u := range attackers {
		u.Returning = true
	}
	resolveAirVisibility(&state)
	if len(VisibleEnemyAir(state, "A")) != 0 {
		t.Fatalf("接敌后全部脱离返航的编队不应继续可见：%v", VisibleEnemyAir(state, "A"))
	}
}

// 后台显式关闭空中迷雾时，保持旧的持续跟踪与全量投影行为。
func TestAirContactPersistsWhenAirFogDisabled(t *testing.T) {
	state := State{
		Turn:      1,
		Fog:       FogConfig{DisableAirCombatFog: true},
		Doctrines: map[string]string{"A": "us", "B": "japan"},
		Units:     map[string]*Unit{},
		Aircraft: map[string]*AirUnit{
			"atk": {AircraftState: AircraftState{ID: "atk", Faction: "B", Kind: "dive_bomber", Model: "SBD", TaskID: "t", TaskKind: "attack",
				Status: "attack", Coord: "0202", MaxRange: 10}},
		},
		Map:       MapDefinition{Rows: 7, Cols: 9},
		Airfields: map[string]*Airfield{},
	}
	if len(VisibleEnemyAir(state, "A")) != 0 {
		t.Fatal("未被发现时不应可见")
	}
	revealAirTask(&state, "A", state.Aircraft["atk"], "radar")
	state.Aircraft["atk"].Coord = "0709"
	refreshKnownAirContacts(&state)
	visible := VisibleEnemyAir(state, "A")
	if len(visible) != 1 || visible[0].Coord != "0709" || visible[0].Count != 1 {
		t.Fatalf("关闭空中迷雾时应维持旧持续跟踪：%+v", visible)
	}
}

// 目视接触：双方编队相邻时可见，但未 CAP 接敌前仅显示规模档位。
func TestVisualContactRevealsAdjacentTask(t *testing.T) {
	state := State{
		Turn:      2,
		Doctrines: map[string]string{"A": "us", "B": "japan"},
		Units:     map[string]*Unit{},
		Aircraft: map[string]*AirUnit{
			"a-cap": {AircraftState: AircraftState{ID: "a-cap", Faction: "A", Kind: "fighter", TaskID: "ta", TaskKind: "cap", Status: "cap", Coord: "0303", PatrolCoord: "0303"}},
			"b-atk": {AircraftState: AircraftState{ID: "b-atk", Faction: "B", Kind: "dive_bomber", Model: "D3A1", TaskID: "tb", TaskKind: "attack", Status: "attack", Coord: "0304"}},
		},
		Map:       MapDefinition{Rows: 7, Cols: 9},
		Airfields: map[string]*Airfield{},
	}
	if !visualContact(state, "A", state.Aircraft["b-atk"]) {
		t.Skip("两个 hex 不相邻")
	}
	resolveAirVisibility(&state)
	visible := VisibleEnemyAir(state, "A")
	if len(visible) != 1 {
		t.Fatalf("目视接触应发现编队，实际 %d", len(visible))
	}
	if visible[0].Identified || visible[0].SizeBand != AirSizeSmall || visible[0].Count != 0 {
		t.Fatalf("非交战目视应仅给规模档位：%+v", visible[0])
	}
}
