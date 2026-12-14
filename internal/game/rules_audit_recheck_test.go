package game

import "testing"

func TestNewFloodingSurvivesInflictingTurn(t *testing.T) {
	unit := &Unit{ID: "dd", FleetID: "fleet", Faction: "A", Type: "DD", Strength: 2, MaxStrength: 2, Card: ShipCard{DamageControl: 5}}
	state := State{Units: map[string]*Unit{unit.ID: unit}}

	applySevereDamageResult(&state, unit, "flooding")
	AdvanceShipConditions(&state)
	ResolveTurnEndFlooding(&state)
	if len(unit.Damage.Flooding) != 1 {
		t.Fatalf("新进水即使产生于损管阶段之前，也不能在当回合末修复：%+v", unit.Damage.Flooding)
	}

	AdvanceShipConditions(&state)
	ResolveTurnEndFlooding(&state)
	if len(unit.Damage.Flooding) != 0 {
		t.Fatalf("进水应在下一回合结束时修复：%+v", unit.Damage.Flooding)
	}
}

func TestGroundStrikeSearchUsesRandomForwardDirections(t *testing.T) {
	seen := map[string]bool{}
	for seed := uint64(1); seed <= 32; seed++ {
		plane := &AirfieldAirUnit{AircraftState: AircraftState{
			ID: "ground-search", Faction: "B", Model: "G4M", Kind: "torpedo_bomber",
			Status: "attack", TaskID: "task", TaskKind: "attack", Coord: "0404",
			OriginCoord: "0404", TargetCoord: "0404", Heading: "E", MaxRange: 100, RemainingRange: 100,
		}}
		state := State{
			Map:       MapDefinition{Rows: 12, Cols: 12},
			GroundAir: map[string]*AirfieldAirUnit{plane.ID: plane},
			RNGState:  seed,
		}
		groundStrikeSearch(&state, plane, 1)
		seen[plane.Coord] = true
	}
	if len(seen) != 3 {
		t.Fatalf("陆基搜索应在正前方和两个斜前方之间随机选择，实际只出现 %d 个落点：%v", len(seen), seen)
	}
}

func TestEngageModifiersOnlyUseTargetFleet(t *testing.T) {
	state := State{
		Map: MapDefinition{Rows: 5, Cols: 5, Cells: []MapCell{{Coord: "0202", Terrain: "sea", Weather: "storm"}}},
		Units: map[string]*Unit{
			"target": {ID: "target", FleetID: "F-target", Faction: "B", Type: "DD", Coord: "0202"},
			"other":  {ID: "other", FleetID: "F-other", Faction: "B", Type: "BB", Coord: "0202", Damage: &ShipDamage{Fire: "burning", OilLeak: true}},
		},
	}
	atk := []*AirUnit{{AircraftState: AircraftState{ID: "a1", Faction: "A", Coord: "0203"}}}
	if got := engageChanceAgainstFleet(state, "A", "0203", "F-target", "0202", atk); got != 26 {
		t.Fatalf("接敌修正只能读取指定目标舰队，风暴下应为 20+1+5=26%%，实际 %.1f%%", got)
	}
}

func TestDivertAirfieldChecksAircraftTypeAndNativeRunways(t *testing.T) {
	airfield := &Airfield{ID: "af", Faction: "A", Type: AirfieldMedium, Runways: 1, Strength: 5, MaxStrength: 5}
	state := State{Airfields: map[string]*Airfield{airfield.ID: airfield}, GroundAir: map[string]*AirfieldAirUnit{}}
	strategic := &AirUnit{AircraftState: AircraftState{ID: "b17", Faction: "A", Kind: "strategic_bomber"}}
	if airfieldCanAccept(&state, airfield, strategic) {
		t.Fatal("中型机场不应接收战略轰炸机备降")
	}
	dive := &AirUnit{AircraftState: AircraftState{ID: "sbd", Faction: "A", Kind: "dive_bomber"}}
	if !airfieldCanAccept(&state, airfield, dive) {
		t.Fatal("中型机场应接收俯冲轰炸机备降")
	}
	airfield.Strength = 0
	if !airfieldCanAccept(&state, airfield, dive) {
		t.Fatal("原本有跑道但受损的机场仍应允许迫降")
	}
	airfield.Runways = 0
	if airfieldCanAccept(&state, airfield, dive) {
		t.Fatal("天生 0 跑道的纯空基地不应接收舰载机")
	}
}

func TestCarrierTransferUsesAirfieldLandingGates(t *testing.T) {
	airfield := &Airfield{
		ID: "af", Faction: "A", Name: "测试机场", Type: AirfieldMedium, Coord: "0101",
		Runways: 1, Strength: 10, MaxStrength: 10,
		RunwayOperations: []RunwayOperation{{Direction: runwayDirectionRecovery, Remaining: 1}}, OpsRemaining: 1,
	}
	plane := &AirUnit{AircraftState: AircraftState{
		ID: "transfer", Faction: "A", Model: "SBD", Kind: "dive_bomber", Status: "transfer",
		Coord: airfield.Coord, TargetCoord: airfield.Coord, MaxRange: 10, RemainingRange: 10,
	}}
	state := State{
		Turn: 3, Airfields: map[string]*Airfield{airfield.ID: airfield}, Aircraft: map[string]*AirUnit{plane.ID: plane},
		GroundAir: map[string]*AirfieldAirUnit{}, AirAttackedAirfields: map[string]int{airfield.ID: 3},
	}
	if events := advanceTransfer(&state, plane); !hasEvent(events, "airfield_landing_delayed") {
		t.Fatalf("普通转场在遭空袭机场应暂停降落：%+v", events)
	}
	if state.GroundAir[plane.ID] != nil || !plane.CannotLand {
		t.Fatal("遭空袭暂停时飞机应继续在空中等待")
	}

	state.Turn = 4
	airfield.RunwayOperations[0].Remaining = 0
	airfield.OpsRemaining = 0
	if events := advanceTransfer(&state, plane); !hasEvent(events, "airfield_congested") {
		t.Fatalf("普通转场应受降落跑道容量限制：%+v", events)
	}
	if state.GroundAir[plane.ID] != nil {
		t.Fatal("跑道作业已满时不应直接落地")
	}

	airfield.RunwayOperations[0].Remaining = 1
	airfield.OpsRemaining = 1
	if events := advanceTransfer(&state, plane); !hasEvent(events, "air_landed_airfield") {
		t.Fatalf("跑道恢复作业后转场应正常降落：%+v", events)
	}
	if state.GroundAir[plane.ID] == nil {
		t.Fatal("跑道恢复后飞机应转为机场地面算子")
	}
}

func TestLandAtAirfieldPreservesDamageAndMaintenance(t *testing.T) {
	airfield := &Airfield{ID: "af", Faction: "A", Type: AirfieldLarge, Coord: "0101", Runways: 1, Strength: 10, MaxStrength: 10}
	plane := &AirUnit{AircraftState: AircraftState{
		ID: "damaged", Faction: "A", Model: "SBD", Kind: "dive_bomber", Status: "recovery",
		Coord: airfield.Coord, MaxRange: 10, RemainingRange: 10, Damaged: true, Maintenance: 1,
	}}
	state := State{Airfields: map[string]*Airfield{airfield.ID: airfield}, Aircraft: map[string]*AirUnit{plane.ID: plane}, GroundAir: map[string]*AirfieldAirUnit{}}
	landAtAirfield(&state, plane, airfield)
	landed := state.GroundAir[plane.ID]
	if landed == nil || !landed.Damaged || landed.Maintenance != 1 {
		t.Fatalf("转场落地必须保留原有损伤与检修状态：%+v", landed)
	}
}

func TestWindPointsEqualMoveCooldownIncludingPlannedMove(t *testing.T) {
	state, carrier := windUnderwayState("para", false)
	carrier.Card.MoveCycle = []int{3}
	if cooldown := ApplyMoveCooldown(&state, carrier); cooldown != 3 || carrier.WindPoints != cooldown {
		t.Fatalf("移动后操作点数应等于冷却回合数：cooldown=%d windPoints=%d", cooldown, carrier.WindPoints)
	}

	state, carrier = windUnderwayState("para", false)
	carrier.Card.MoveCycle = []int{3}
	prepareWindAndHeadingForTurn(&state, []Order{{Type: "SET_MOVE", UnitID: carrier.ID, Coord: "0102"}})
	if carrier.WindPoints != 3 {
		t.Fatalf("规划移动预结算的操作点数也应等于冷却回合数 3，实际 %d", carrier.WindPoints)
	}
}
