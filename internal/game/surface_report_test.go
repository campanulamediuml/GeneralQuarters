package game

import (
	"fmt"
	"strings"
	"testing"
)

func surfaceReportFixture(t *testing.T) State {
	t.Helper()
	attacker := &Unit{
		ID: "a-bb", FleetID: "af", FleetName: "美军战队", Name: "华盛顿", Type: "BB", Faction: "A", Coord: "0101",
		Strength: 6, MaxStrength: 6,
		Card: ShipCard{Gunnery: 256, DamageControl: 10, SurfaceRadar: true, Picture: "bb.png"},
	}
	target := &Unit{
		ID: "b-ca", FleetID: "bf", FleetName: "日军战队", Name: "摩耶", Type: "CA", Faction: "B", Coord: "0101",
		Strength: 1, MaxStrength: 1,
		Card: ShipCard{DamageControl: 0, Picture: "ca.png"},
	}
	state := State{
		Turn: 7, RNGState: 42, Year: 1944,
		Doctrines: map[string]string{"A": "us", "B": "japan"},
		Contacts:  map[string]map[string]*FleetContact{},
		Units:     map[string]*Unit{attacker.ID: attacker, target.ID: target},
	}
	factions := map[string][]Unit{"A": {*attacker}, "B": {*target}}
	resolveSurfaceBattle(&state, "0101", factions, map[string]bool{"A": true, "B": true}, true)
	if state.Units[target.ID] != nil {
		t.Fatal("测试场景应击沉目标，才能验证战后状态")
	}
	if len(state.SurfaceBattleReports) != 1 {
		t.Fatalf("应生成一份炮战报告，实际 %d", len(state.SurfaceBattleReports))
	}
	return state
}

func surfaceFleetByFaction(t *testing.T, report SurfaceBattleReport, faction string) SurfaceFleetReport {
	t.Helper()
	for _, fleet := range report.Fleets {
		if fleet.Faction == faction {
			return fleet
		}
	}
	t.Fatalf("报告缺少阵营 %s：%+v", faction, report.Fleets)
	return SurfaceFleetReport{}
}

func TestSurfaceBattleReportRecordsActionsAndShipStates(t *testing.T) {
	state := surfaceReportFixture(t)
	report := state.SurfaceBattleReports[0]
	if report.ID != "surface-battle-7-1" || report.Turn != 7 || report.Coord != "0101" || !report.Ongoing || report.CanSurprise {
		t.Fatalf("报告基本信息错误：%+v", report)
	}
	if len(report.Fleets) != 2 || len(report.InitiativeOrder) != 2 || len(report.Actions) == 0 {
		t.Fatalf("报告缺少舰队、先手或炮击动作：%+v", report)
	}
	gunneryShots, gunneryHits := 0, 0
	for index, action := range report.Actions {
		if action.Sequence != index+1 || action.Phase != "gunnery" || action.Kind != "gunnery" {
			t.Fatalf("动作顺序或阶段错误：%+v", action)
		}
		if action.AttackerID != "a-bb" || action.TargetID != "b-ca" || action.Shots <= 0 || action.Hits <= 0 {
			t.Fatalf("炮击动作缺少攻击舰、目标或命中：%+v", action)
		}
		if action.TargetBefore == nil || action.TargetBefore.Strength != 1 || action.TargetAfter == nil || !action.TargetAfter.Sunk {
			t.Fatalf("炮击动作缺少目标战前/战后状态：%+v", action)
		}
		gunneryShots += action.Shots
		gunneryHits += action.Hits
	}
	if report.Totals.GunneryShots != gunneryShots || report.Totals.GunneryHits != gunneryHits || report.Totals.ShipsSunk != 1 {
		t.Fatalf("汇总与动作不一致：%+v", report.Totals)
	}
	enemy := surfaceFleetByFaction(t, report, "B")
	if len(enemy.Ships) != 1 || enemy.Ships[0].Before == nil || enemy.Ships[0].Before.Strength != 1 ||
		enemy.Ships[0].After == nil || !enemy.Ships[0].After.Sunk || enemy.Ships[0].After.Strength != 0 {
		t.Fatalf("沉船战后状态错误：%+v", enemy.Ships)
	}
	if enemy.Ships[0].Picture != "ca.png" || !strings.Contains(report.Summary, "沉没1艘") {
		t.Fatalf("报告应包含剪影素材和摘要：%+v", report)
	}
}

func TestSurfaceBattleReportRecordsSurpriseAndTorpedo(t *testing.T) {
	for seed := uint64(1); seed <= 200; seed++ {
		state := surpriseState(seed, true)
		state.Units["a1"].Strength, state.Units["a1"].MaxStrength = 40, 40
		state.Units["b1"].Strength, state.Units["b1"].MaxStrength = 40, 40
		events := resolveContacts(state)
		if !hasEvent(events, "surprise") {
			continue
		}
		if len(state.SurfaceBattleReports) != 1 {
			t.Fatalf("突袭炮战应生成一份报告，实际 %d", len(state.SurfaceBattleReports))
		}
		report := state.SurfaceBattleReports[0]
		if !report.CanSurprise || len(report.Fleets) != 2 {
			t.Fatalf("报告缺少突袭判定：%+v", report)
		}
		torpedoActions, gunneryActions := 0, 0
		for _, action := range report.Actions {
			switch action.Kind {
			case "torpedo":
				torpedoActions++
				if action.Phase != "surprise" && action.Phase != "surprise_second" && action.Phase != "failed_surprise_torpedo" {
					t.Fatalf("鱼雷动作阶段错误：%+v", action)
				}
				if action.Shots != 4 || action.TargetBefore == nil || action.TargetAfter == nil {
					t.Fatalf("鱼雷动作缺少齐射数或目标状态：%+v", action)
				}
			case "gunnery":
				gunneryActions++
			}
		}
		if torpedoActions == 0 || gunneryActions == 0 || report.Totals.TorpedoShots != torpedoActions*4 {
			t.Fatalf("报告未完整记录鱼雷和炮击：%+v", report)
		}
		attackerFound, targetFound := false, false
		for _, fleet := range report.Fleets {
			if !fleet.SurpriseChecked || fleet.SurpriseDie == 0 {
				t.Fatalf("舰队缺少突袭骰：%+v", fleet)
			}
			attackerFound = attackerFound || fleet.SurpriseAttacker
			targetFound = targetFound || fleet.Surprised
		}
		if !attackerFound || !targetFound {
			t.Fatalf("报告没有标出突袭双方：%+v", report.Fleets)
		}
		return
	}
	t.Fatal("200 个种子里没有覆盖突袭报告")
}

func TestSurfaceBattleReportPlayerProjectionAndSnapshots(t *testing.T) {
	state := surfaceReportFixture(t)
	state.Contacts["A"] = map[string]*FleetContact{"bf": {FleetID: "bf", Faction: "B", PublicID: "fleet_enemy_for_a"}}
	state.Contacts["B"] = map[string]*FleetContact{"af": {FleetID: "af", Faction: "A", PublicID: "fleet_enemy_for_b"}}

	a := VisibleSurfaceBattles(state, "A")[0]
	aEnemy := surfaceFleetByFaction(t, a, "B")
	if aEnemy.FleetID != "fleet_enemy_for_a" || aEnemy.FleetName != "敌方舰队" || aEnemy.TargetFleetID != "af" {
		t.Fatalf("敌方舰队身份投影错误：%+v", aEnemy)
	}
	if aEnemy.Ships[0].Name != "CA" || aEnemy.Ships[0].Before != nil || aEnemy.Ships[0].After != nil {
		t.Fatalf("敌方舰船仍带真实舰名或生命值：%+v", aEnemy.Ships[0])
	}
	if a.Fleets[0].TargetFleetID != "fleet_enemy_for_a" ||
		len(a.InitiativeOrder) != 2 || !((a.InitiativeOrder[0] == "af" && a.InitiativeOrder[1] == "fleet_enemy_for_a") ||
		(a.InitiativeOrder[1] == "af" && a.InitiativeOrder[0] == "fleet_enemy_for_a")) {
		t.Fatalf("关联舰队 ID 没有同步替换：%+v", a)
	}
	if a.Actions[0].TargetName != "CA" || a.Actions[0].TargetBefore != nil || a.Actions[0].TargetAfter != nil {
		t.Fatalf("炮击动作泄露敌方真实状态：%+v", a.Actions[0])
	}
	if a.Actions[0].AttackerName != "华盛顿" || a.Totals.ShipsSunk != 0 || strings.Contains(a.Summary, "摩耶") {
		t.Fatalf("己方视角摘要或舰名错误：%+v", a)
	}

	b := VisibleSurfaceBattles(state, "B")[0]
	bOwn := surfaceFleetByFaction(t, b, "B")
	bEnemy := surfaceFleetByFaction(t, b, "A")
	if bOwn.Ships[0].After == nil || !bOwn.Ships[0].After.Sunk || bEnemy.Ships[0].Before != nil {
		t.Fatalf("防守方应看到本方真实损失且看不到敌方内部状态：%+v", b)
	}
	if b.Actions[0].AttackerName != "BB" || b.Actions[0].TargetName != "摩耶" || b.Actions[0].TargetAfter == nil || b.Totals.ShipsSunk != 1 {
		t.Fatalf("防守方动作投影错误：%+v", b.Actions[0])
	}

	spectator := SpectatorSurfaceBattles(state)[0]
	if spectator.Fleets[1].Ships[0].Name != "摩耶" || spectator.Fleets[1].Ships[0].After == nil || spectator.Totals.ShipsSunk != 1 {
		t.Fatalf("观战报告应保留真实完整状态：%+v", spectator)
	}

	a.Fleets[0].Ships[0].After.Strength = 0
	spectator.Fleets[1].Ships[0].Before.Strength = 99
	spectator.Actions[0].TargetBefore.Strength = 99
	raw := state.SurfaceBattleReports[0]
	if raw.Fleets[0].Ships[0].After.Strength != 6 || raw.Fleets[1].Ships[0].Before.Strength != 1 || raw.Actions[0].TargetBefore.Strength != 1 {
		t.Fatal("修改玩家或观战投影不应回写原始炮战报告")
	}
}

func TestSurfaceBattleReportKeepsLatestTwenty(t *testing.T) {
	state := State{Units: map[string]*Unit{}}
	for index := 0; index < 25; index++ {
		appendSurfaceBattleReport(&state, SurfaceBattleReport{ID: fmt.Sprintf("battle-%d", index)})
	}
	if len(state.SurfaceBattleReports) != 20 || state.SurfaceBattleReports[0].ID != "battle-5" || state.SurfaceBattleReports[19].ID != "battle-24" {
		t.Fatalf("炮战报告应只保留最近 20 场：%+v", state.SurfaceBattleReports)
	}
}

func TestSurfaceShipSnapshotMarksZeroStrengthAsSunk(t *testing.T) {
	state := surfaceShipSnapshot(&Unit{Strength: 0, MaxStrength: 4})
	if !state.Sunk || state.Strength != 0 || state.MaxStrength != 4 {
		t.Fatalf("延迟沉没舰船应在快照中标记沉没：%+v", state)
	}
}
