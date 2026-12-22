package game

import (
	"strings"
	"testing"
)

func TestOwnAirfieldStrikeTargetRequiresEnemySupplies(t *testing.T) {
	state := sandboxState(t)
	state.ShoreSupplies = map[string]int{}
	airfield := state.Airfields["af-a-lighthouse"]
	if err := ValidateStrikeTarget(state, "A", airfield.Coord); err == nil {
		t.Fatal("没有敌方滩头物资的己方机场不应成为打击目标")
	}
	state.ShoreSupplies["A|"+airfield.Coord] = 4
	if err := ValidateStrikeTarget(state, "A", airfield.Coord); err == nil {
		t.Fatal("己方投送的物资不应把自己的机场变成清滩目标")
	}
	state.ShoreSupplies["B|"+airfield.Coord] = 3
	if err := ValidateStrikeTarget(state, "A", airfield.Coord); err != nil {
		t.Fatalf("有敌方滩头物资的己方机场应允许清滩：%v", err)
	}

	plane := state.Aircraft["a2-cv-01-dive_bomber-x1"]
	plane.TaskID = "supply-target"
	plane.TaskKind = "attack"
	plane.TargetCoord = airfield.Coord
	plane.TargetFleetID = ""
	if got := strikeTargetKind(state, plane); got != StrikeTargetAir {
		t.Fatalf("清滩应使用对地挂载，实际目标类型 %s", got)
	}
	applyLoadout(state, plane)
	if plane.Loadout.Weapon() != WeaponBomb {
		t.Fatalf("清滩默认挂载应为炸弹，实际 %s", plane.Loadout.Label())
	}
	order := Order{Type: "SET_STRIKE_TARGET", AircraftID: plane.ID, Coord: airfield.Coord}
	if err := ValidateAirOrder(state, "A", order); err != nil {
		t.Fatalf("实际 SET_STRIKE_TARGET 命令应允许清滩：%v", err)
	}
}

func TestSupplyStrikeHitRemovesOneEnemySupplyWithoutFriendlyDamage(t *testing.T) {
	for seed := uint64(1); seed <= 200; seed++ {
		state := sandboxState(t)
		state.RNGState = seed
		airfield := state.Airfields["af-a-lighthouse"]
		airfield.LightAA = 35
		for _, ground := range state.GroundAir {
			ground.Status = "hangar"
		}
		state.ShoreSupplies = map[string]int{}
		state.ShoreSupplies["A|"+airfield.Coord] = 4
		state.ShoreSupplies["B|"+airfield.Coord] = 2
		plane := &AirUnit{AircraftState: AircraftState{ID: "supply-bomber", Faction: "A", Model: "SBD", Kind: "dive_bomber", Skill: PilotRegular,
			Status: "attack", Strength: 2, AntiGround: 1, TaskID: "supply-strike", TaskKind: "attack",
			Loadout: LoadoutBombTank, Coord: airfield.Coord, TargetCoord: airfield.Coord, MaxRange: 12, RemainingRange: 12},
		}
		cap := &AirUnit{AircraftState: AircraftState{ID: "friendly-cap", Faction: "A", Model: "F4F", Kind: "fighter", Status: "cap", Strength: 2, TaskID: "friendly-cap", TaskKind: "cap", Coord: airfield.Coord}}
		state.Aircraft = map[string]*AirUnit{plane.ID: plane, cap.ID: cap}
		strength, coastal := airfield.Strength, airfield.Coastal
		groundBefore := len(sortedGroundAirIDs(state, airfield.ID))

		advanceAttack(&state, plane)
		if !plane.Engaged {
			t.Fatal("舰载机抵达己方机场后应接敌并准备清滩")
		}
		events := advanceAttack(&state, plane)
		if len(state.AirCombats) != 1 {
			t.Fatal("清滩空袭应生成战报")
		}
		chanceFound := false
		for _, event := range events {
			if event.Type == "ground_strike" && strings.Contains(event.Text, "命中率25.0%") {
				chanceFound = true
			}
		}
		if !chanceFound {
			t.Fatalf("己方轻型防空不应降低清滩命中率：%+v", events)
		}
		report := state.AirCombats[0]
		if report.StrikeHits == 0 {
			continue
		}
		if report.StrikeHits != 1 || report.SupplyLosses != 1 {
			t.Fatalf("1 点对地攻击命中时应只摧毁 1 点物资：%+v", report)
		}
		if got := shoreSupplies(state, "B", airfield.Coord); got != 1 {
			t.Fatalf("敌方物资应由 2 降为 1，实际 %d", got)
		}
		if got := shoreSupplies(state, "A", airfield.Coord); got != 4 {
			t.Fatalf("清滩不应摧毁己方物资，实际 %d", got)
		}
		if airfield.Strength != strength || airfield.Coastal != coastal || len(sortedGroundAirIDs(state, airfield.ID)) != groundBefore {
			t.Fatalf("清滩不应伤害己方机场或驻机：strength=%d coastal=%d ground=%d", airfield.Strength, airfield.Coastal, len(sortedGroundAirIDs(state, airfield.ID)))
		}
		if !report.SupplyStrike || report.AAHits != 0 || report.StrafeAttempts != 0 || report.AttackerLosses != 0 || cap.Damaged {
			t.Fatalf("清滩不应触发己方 CAP、防空或扫射：%+v cap=%+v", report, cap)
		}
		if !plane.Returning || !strings.Contains(report.Summary, "2→1") {
			t.Fatalf("清滩后应返航并记录物资变化：%+v %s", plane, report.Summary)
		}
		return
	}
	t.Fatal("200 个种子里没有一次清滩命中")
}

func TestSupplyStrikeExcessHitsDoNotDamageOwnAirfield(t *testing.T) {
	for seed := uint64(1); seed <= 200; seed++ {
		state := sandboxState(t)
		state.RNGState = seed
		airfield := state.Airfields["af-a-lighthouse"]
		state.ShoreSupplies = map[string]int{"B|" + airfield.Coord: 1}
		plane := &AirUnit{AircraftState: AircraftState{ID: "supply-bomber", Faction: "A", Model: "SBD", Kind: "dive_bomber", Skill: PilotRegular,
			Status: "attack", Strength: 2, AntiGround: 30, TaskID: "supply-strike", TaskKind: "attack",
			Loadout: LoadoutBombTank, Coord: airfield.Coord, TargetCoord: airfield.Coord, MaxRange: 12, RemainingRange: 12},
		}
		state.Aircraft = map[string]*AirUnit{plane.ID: plane}
		strength, coastal := airfield.Strength, airfield.Coastal
		resolveGroundStrike(&state, plane.TaskID, airfield.Coord)
		report := state.AirCombats[0]
		if report.StrikeHits < 2 {
			continue
		}
		if report.SupplyLosses != 1 || shoreSupplies(state, "B", airfield.Coord) != 0 {
			t.Fatalf("物资归零后的多余命中不应继续扣减：%+v", report)
		}
		if airfield.Strength != strength || airfield.Coastal != coastal || report.AirfieldRunwayHits != 0 || report.GroundLoss != 0 {
			t.Fatalf("多余命中不应转而伤害己方机场：%+v", report)
		}
		return
	}
	t.Fatal("200 个种子里没有一次产生多次清滩命中")
}

func TestGroundAircraftCanResolveSupplyStrike(t *testing.T) {
	state := coralCombatState(t)
	state.RNGState = 17
	airfield := state.Airfields["af-b-rabaul"]
	state.ShoreSupplies = map[string]int{"A|" + airfield.Coord: 3}
	plane := state.GroundAir["af-b-rabaul-g3m-1"]
	plane.TaskID = "ground-supply-strike"
	plane.TaskKind = "attack"
	plane.Status = "attack"
	plane.Coord = airfield.Coord
	plane.TargetCoord = airfield.Coord
	plane.TargetFleetID = ""
	plane.Loadout = LoadoutBombTank
	plane.SetRange(12)

	if !groundStrikeTargetPresent(state, plane.Faction, plane.TargetCoord) {
		t.Fatal("陆基攻击编队没有识别己方机场上的敌方物资")
	}
	if got := groundTaskTargetKind(state, plane); got != StrikeTargetAir {
		t.Fatalf("陆基清滩应使用对地目标类型，实际 %s", got)
	}
	// 第 1 回合抵达机场标记接敌，第 2 回合发起清滩空袭（规则书 11.2）。
	advanceGroundAttack(&state, plane)
	if !plane.Engaged {
		t.Fatal("陆基清滩抵达机场后应先标记接敌")
	}
	advanceGroundAttack(&state, plane)
	if len(state.AirCombats) != 1 || !state.AirCombats[0].SupplyStrike {
		t.Fatalf("陆基清滩没有进入物资空袭结算：%+v", state.AirCombats)
	}
	if !plane.Returning {
		t.Fatal("陆基清滩结束后应返航")
	}
	if got := shoreSupplies(state, "A", airfield.Coord); got != 3-state.AirCombats[0].SupplyLosses {
		t.Fatalf("陆基清滩物资回写错误：%d", got)
	}
}

func TestSelectedAirfieldDoesNotAutoTargetSameHexFleet(t *testing.T) {
	for _, airfieldID := range []string{"af-a-lighthouse", "af-b-sentry"} {
		state := sandboxState(t)
		airfield := state.Airfields[airfieldID]
		if airfield.Faction == "A" {
			state.ShoreSupplies = map[string]int{"B|" + airfield.Coord: 3}
		}
		state.Contacts["A"] = map[string]*FleetContact{
			"same-hex-fleet": {FleetID: "same-hex-fleet", Faction: "B", Level: 4, Coord: airfield.Coord},
		}

		plane := &AirUnit{AircraftState: AircraftState{ID: "carrier-strike", Faction: "A", TaskID: "carrier-strike", TaskKind: "attack"}}
		setStrikeTarget(&state, plane, "A", airfield.Coord)
		retargetStrikeToContact(&state, plane, []*AirUnit{plane})
		if plane.TargetFleetID != "" {
			t.Fatalf("点选机场%s后不应自动改打同格舰队：%+v", airfield.Name, plane)
		}

		ground := &AirfieldAirUnit{AircraftState: AircraftState{ID: "ground-strike", Faction: "A", TaskID: "ground-strike", TaskKind: "attack"}}
		setGroundStrikeTarget(&state, ground, "A", airfield.Coord)
		retargetGroundStrikeToContact(&state, ground, []*AirfieldAirUnit{ground})
		if ground.TargetFleetID != "" {
			t.Fatalf("陆基编队点选机场%s后不应自动改打同格舰队：%+v", airfield.Name, ground)
		}

		applyStrikeFleet(state, plane, "A", "same-hex-fleet")
		if plane.TargetFleetID != "same-hex-fleet" {
			t.Fatalf("显式点选舰队仍应攻击舰队：%+v", plane)
		}
	}
}
