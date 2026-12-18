package game

import (
	"strings"
	"testing"
)

// TestShipLossRecordedOnSink 舰船沉没必须进战果台账（含回合与舰种），
// 之前沉船只是从 state 里删掉，玩家再也看不到这一局打掉了什么。
func TestShipLossRecordedOnSink(t *testing.T) {
	state := sandboxState(t)
	unit := state.Units["b-ca-01"]
	state.Turn = 12
	damageStrength(&state, unit, 99)

	ledger := VisibleLosses(state, "B")["B"]
	if len(ledger.Ships) != 1 {
		t.Fatalf("己方台账应记录 1 艘沉船，实际 %d", len(ledger.Ships))
	}
	if ledger.Ships[0].Name != unit.Name || ledger.Ships[0].Turn != 12 {
		t.Fatalf("沉船记录不对：%+v", ledger.Ships[0])
	}
	if ledger.Ships[0].Type != "CA" {
		t.Fatalf("沉船应保留舰种，实际 %q", ledger.Ships[0].Type)
	}
	if len(VisibleLosses(state, "A")["B"].Ships) != 0 {
		t.Fatalf("未经 BDA 确认前，对手不应直接看到敌方沉船")
	}
	confirmEnemyShipLoss(&state, "A", unit.ID)
	if len(VisibleLosses(state, "A")["B"].Ships) != 1 {
		t.Fatalf("经 BDA 确认后，对手应看到 1 艘沉船")
	}
}

// TestAircraftLossAggregatedByModel 回合结束对账：消失的算子按机型累加。
func TestAircraftLossAggregatedByModel(t *testing.T) {
	state := sandboxState(t)
	snapshotAircraftRoster(&state)

	ids := sortedAirUnitIDs(state)
	if len(ids) == 0 {
		t.Fatal("沙盒里应该有航空算子")
	}
	removedID := ids[0]
	victim := state.Aircraft[removedID]
	model, faction := victim.Model, victim.Faction
	delete(state.Aircraft, removedID)
	settleAircraftLosses(&state)

	ledger := VisibleLosses(state, faction)[faction]
	total := 0
	found := false
	for _, item := range ledger.Aircraft {
		total += item.Count
		if item.Model == model {
			found = true
		}
	}
	if total != 1 || !found {
		t.Fatalf("应按机型记录 1 架损失（%s），实际 %+v", model, ledger.Aircraft)
	}
	// 对账过一次就不该重复计数
	settleAircraftLosses(&state)
	if got := VisibleLosses(state, faction)[faction].AircraftTotal; got != 1 {
		t.Fatalf("重复对账不应重复计数，实际 %d", got)
	}
}

// TestLossesExposedForBothSides 快照里双方都要有战果账（空账也要有，前端不用判空）。
func TestLossesExposedForBothSides(t *testing.T) {
	state := sandboxState(t)
	losses := VisibleLosses(state, "A")
	for _, side := range []string{"A", "B"} {
		if _, ok := losses[side]; !ok {
			t.Fatalf("阵营 %s 缺少战果账", side)
		}
	}
}

// TestShipLossCarriesTorpedoAndBombHits 沉船记录带下沉没前累计的中雷 / 中炸弹 / 中炮弹次数，炮弹按口径拆分。
func TestShipLossCarriesTorpedoAndBombHits(t *testing.T) {
	state := sandboxState(t)
	unit := state.Units["b-ca-01"]
	state.Units["a-ca-99"] = &Unit{ID: "a-ca-99", Faction: "A", Type: "CA", Name: "测试重巡", Card: ShipCard{MainGunCaliber: 8}}
	state.Turn = 7
	applyHits(&state, []Hit{
		{AttackerType: "SS", TargetID: unit.ID, Cause: HitTorpedo},
		{AttackerType: "SS", TargetID: unit.ID, Cause: HitTorpedo},
		{AttackerType: "DB", TargetID: unit.ID, Cause: HitBomb},
		{AttackerID: "a-ca-99", TargetID: unit.ID, Cause: HitShell},
		{AttackerID: "a-ca-99", TargetID: unit.ID, Cause: HitShell},
		{AttackerType: "BB", AttackerCaliber: 14, TargetID: unit.ID, Cause: HitShell},
		{AttackerType: "DD", AttackerCaliber: 5, TargetID: unit.ID, Cause: HitShell},
		{AttackerType: "DD", AttackerCaliber: 5, TargetID: unit.ID, Cause: HitShell},
	})
	damageStrength(&state, unit, 99)

	ships := VisibleLosses(state, "B")["B"].Ships
	if len(ships) != 1 {
		t.Fatalf("己方台账应记录 1 艘沉船，实际 %d", len(ships))
	}
	if ships[0].TorpedoHits != 2 || ships[0].BombHits != 1 || ships[0].ShellHits != 5 {
		t.Fatalf("沉船应记录中雷 2、中炸弹 1、中炮弹 5，实际 雷%d 炸%d 炮%d", ships[0].TorpedoHits, ships[0].BombHits, ships[0].ShellHits)
	}
	want := map[string]int{"8": 2, "14": 1, "5": 2}
	if len(ships[0].ShellHitsByCaliber) != len(want) {
		t.Fatalf("炮弹口径统计应为 %v，实际 %v", want, ships[0].ShellHitsByCaliber)
	}
	for key, count := range want {
		if ships[0].ShellHitsByCaliber[key] != count {
			t.Fatalf("口径 %s 应命中 %d 次，实际 %d（全表 %v）", key, count, ships[0].ShellHitsByCaliber[key], ships[0].ShellHitsByCaliber)
		}
	}
}

// TestUnitHitCountersMaskedForEnemy 己方卡片能看到自己被什么命中；满级情报的敌舰视图必须把这些计数清零。
func TestUnitHitCountersMaskedForEnemy(t *testing.T) {
	state := sandboxState(t)
	unit := state.Units["b-ca-01"]
	applyHits(&state, []Hit{
		{AttackerType: "SS", TargetID: unit.ID, Cause: HitTorpedo},
		{AttackerType: "DB", TargetID: unit.ID, Cause: HitBomb},
		{AttackerType: "CA", AttackerCaliber: 8, TargetID: unit.ID, Cause: HitShell},
		{AttackerType: "CA", AttackerCaliber: 8, TargetID: unit.ID, Cause: HitShell},
	})
	if unit.TorpedoHits != 1 || unit.BombHits != 1 || unit.ShellHits != 2 {
		t.Fatalf("己方计数应为 雷1 炸1 炮2，实际 雷%d 炸%d 炮%d", unit.TorpedoHits, unit.BombHits, unit.ShellHits)
	}
	if len(unit.ShellHitsByCaliber) != 1 || unit.ShellHitsByCaliber["8"] != 2 {
		t.Fatalf("己方口径统计应为 8 英寸×2，实际 %v", unit.ShellHitsByCaliber)
	}
	for _, view := range VisibleUnits(state, "B") {
		if view.ID == unit.ID && (view.TorpedoHits != 1 || view.BombHits != 1 || view.ShellHits != 2 || view.ShellHitsByCaliber["8"] != 2) {
			t.Fatalf("己方视图应保留命中计数与口径，实际 雷%d 炸%d 炮%d %v", view.TorpedoHits, view.BombHits, view.ShellHits, view.ShellHitsByCaliber)
		}
	}
	// 克隆必须深拷贝口径表：改副本不能回写到原舰。
	cloned := cloneUnit(*unit)
	cloned.ShellHitsByCaliber["8"] = 99
	if unit.ShellHitsByCaliber["8"] != 2 {
		t.Fatalf("cloneUnit 不应共享口径统计表，原舰被改成 %d", unit.ShellHitsByCaliber["8"])
	}
	masked := maskEnemyUnitForFog(state, cloneUnit(*unit))
	if masked.TorpedoHits != 0 || masked.BombHits != 0 || masked.ShellHits != 0 || masked.ShellHitsByCaliber != nil {
		t.Fatalf("敌舰视图不应泄露命中计数，实际 雷%d 炸%d 炮%d %v", masked.TorpedoHits, masked.BombHits, masked.ShellHits, masked.ShellHitsByCaliber)
	}
}

// TestShellHitUnknownCaliber 口径追溯不到的炮弹命中记到 unknown 键下，总数照常累计。
func TestShellHitUnknownCaliber(t *testing.T) {
	state := sandboxState(t)
	unit := state.Units["b-ca-01"]
	applyHits(&state, []Hit{{TargetID: unit.ID, Cause: HitShell}})
	if unit.ShellHits != 1 || unit.ShellHitsByCaliber[CaliberUnknownKey] != 1 {
		t.Fatalf("应记录炮弹 1 次、口径未知 1 次，实际 炮%d %v", unit.ShellHits, unit.ShellHitsByCaliber)
	}
	if CaliberKey(5.5) != "5.5" || CaliberKey(14) != "14" {
		t.Fatalf("口径键格式应为 5.5 / 14，实际 %q / %q", CaliberKey(5.5), CaliberKey(14))
	}
}

// TestShipLossesSortedByType 台账按 CV→CVL→CVE→BB→BC→CA→CL→DD→TRS 排列，同舰种按沉没回合。
func TestShipLossesSortedByType(t *testing.T) {
	state := sandboxState(t)
	ledger := ledgerFor(&state, "A")
	ledger.Ships = []ShipLoss{
		{Turn: 6, Name: "DD-2", Type: "DD"}, {Turn: 1, Name: "TRS-1", Type: "TRS"},
		{Turn: 5, Name: "DD-1", Type: "DD"}, {Turn: 2, Name: "CA-1", Type: "CA"},
		{Turn: 9, Name: "CV-1", Type: "CV"}, {Turn: 3, Name: "BB-1", Type: "BB"},
		{Turn: 4, Name: "CVE-1", Type: "CVE"},
	}
	ledger.ShipTotal = len(ledger.Ships)

	want := []string{"CV-1", "CVE-1", "BB-1", "CA-1", "DD-1", "DD-2", "TRS-1"}
	for name, ships := range map[string][]ShipLoss{
		"VisibleLosses":   VisibleLosses(state, "A")["A"].Ships,
		"SpectatorLosses": SpectatorLosses(state)["A"].Ships,
	} {
		got := make([]string, 0, len(ships))
		for _, ship := range ships {
			got = append(got, ship.Name)
		}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("%s 排序不对：得到 %v，期望 %v", name, got, want)
		}
	}
	if ledger.Ships[0].Name != "DD-2" {
		t.Fatalf("排序只作用于下发副本，不应改写台账本身，实际首条 %s", ledger.Ships[0].Name)
	}
}
