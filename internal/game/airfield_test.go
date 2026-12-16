package game

import (
	"fmt"
	"strings"
	"testing"
)

// TestAirfieldsDeployWithGroundAircraft 机场在剧本里正确落盘：生命值 = 跑道 × 5，可用跑道由生命值推导。
func TestAirfieldsDeployWithGroundAircraft(t *testing.T) {
	state := sandboxState(t)
	airfield := state.Airfields["af-a-lighthouse"]
	if airfield == nil {
		t.Fatal("沙盒剧本应部署灯塔岛机场")
	}
	if airfield.MaxStrength != airfield.Runways*5 || airfield.Strength != airfield.MaxStrength {
		t.Fatalf("机场生命值应为跑道数×5：%+v", airfield)
	}
	if len(sortedGroundAirIDs(state, airfield.ID)) == 0 {
		t.Fatal("机场应带地面飞机")
	}
}

// TestRunwaysDerivedFromStrength 规则：可用跑道 = min(初始跑道, max(生命值,0)/5 向上取整)。
func TestRunwaysDerivedFromStrength(t *testing.T) {
	cases := []struct{ strength, max, want int }{
		{15, 3, 3}, {14, 3, 3}, {11, 3, 3}, {10, 3, 2}, {6, 3, 2}, {5, 3, 1}, {1, 3, 1}, {0, 3, 0}, {-4, 3, 0},
	}
	for _, c := range cases {
		if got := RunwaysAvailable(c.strength, c.max); got != c.want {
			t.Fatalf("生命值 %d/跑道 %d：可用跑道应为 %d，实际 %d", c.strength, c.max, c.want, got)
		}
	}
}

// 敌方机场在 BDA 迷雾下冻结在侦察快照：未经侦察不实时透出损毁，补充侦察拍图后返回最新状态。
func TestVisibleAirfieldsReportDamageToEnemy(t *testing.T) {
	state := sandboxState(t)
	airfield := state.Airfields["af-b-sentry"]
	airfield.Strength = 4
	airfield.HeavyAA = 2
	airfield.LightAA = 3
	airfield.Coastal = 6
	for _, contact := range VisibleAirfields(state, "A") {
		if contact.ID != airfield.ID {
			continue
		}
		if contact.Strength == 4 {
			t.Fatalf("未侦察前不应实时泄露敌方机场最新损毁：%d/%d", contact.Strength, contact.MaxStrength)
		}
	}
	setAirfieldContact(&state, "A", airfield)
	for _, contact := range VisibleAirfields(state, "A") {
		if contact.ID != airfield.ID {
			continue
		}
		if contact.Strength != 4 || contact.MaxStrength != 15 {
			t.Fatalf("侦察复查后敌方机场生命值应为 4/15，实际 %d/%d", contact.Strength, contact.MaxStrength)
		}
		if contact.Runways != 1 || contact.MaxRunways != 3 {
			t.Fatalf("4 点生命值应剩 1/3 条跑道，实际 %d/%d", contact.Runways, contact.MaxRunways)
		}
		if contact.HeavyAA != 2 || contact.LightAA != 3 {
			t.Fatalf("敌方机场防空应为 2/3，实际 %v/%v", contact.HeavyAA, contact.LightAA)
		}
		if contact.Coastal != 6 {
			t.Fatalf("敌方机场岸炮应为 6，实际 %d", contact.Coastal)
		}
		if contact.HangarUsed == 0 {
			t.Fatal("敌方机场应返回机库占用数")
		}
		return
	}
	t.Fatal("没有找到 af-b-sentry 的可见机场")
}

// TestAirfieldBusycycle 机场整备三回合：service → deck → ready → 起飞。
func TestAirfieldBusycycle(t *testing.T) {
	state := sandboxState(t)
	aircraft := state.GroundAir["af-b-fighter-1"]
	if aircraft == nil {
		t.Fatal("B 机场应有战斗机")
	}
	order := Order{Type: "LAUNCH_CAP", AircraftID: aircraft.ID}
	if err := ValidateOrder(state, "B", order); err != nil {
		t.Fatalf("机场CAP命令应合法：%v", err)
	}
	ApplyGroundAirOrder(&state, order)
	if aircraft.Status != "service" {
		t.Fatalf("分配任务后应进入整备：%s", aircraft.Status)
	}
	AdvanceAirfields(&state)
	if aircraft.Status != "deck" {
		t.Fatalf("第一回合推进后应滑行到跑道：%s", aircraft.Status)
	}
	// 第二回合：滑行到跑道 → 待命 → 自动起飞（同一次推进里连推两步，
	// 与航母 launchReadyTasks 的行为一致，不需要玩家再下一条命令）
	AdvanceAirfields(&state)
	if aircraft.Status != "cap" || aircraft.Coord != "0207" {
		t.Fatalf("整备完成的机场编队应当自动起飞：status=%s coord=%s", aircraft.Status, aircraft.Coord)
	}
}

func TestThreeRunwaysLaunch36AircraftPerTurn(t *testing.T) {
	airfield := &Airfield{ID: "af", Faction: "A", Name: "三跑道机场", Coord: "0101", Type: AirfieldLarge, Runways: 3, Strength: 15, MaxStrength: 15, HangarCapacity: AirfieldHangarUnlimited}
	state := State{Airfields: map[string]*Airfield{"af": airfield}, GroundAir: map[string]*AirfieldAirUnit{}}
	for index := 0; index < 37; index++ {
		id := fmt.Sprintf("f4f-%02d", index+1)
		state.GroundAir[id] = &AirfieldAirUnit{AircraftState: AircraftState{ID: id, Faction: "A", Model: "F4F", Kind: "fighter", Status: "ready", TaskID: "cap", TaskKind: "cap"}, AirfieldID: airfield.ID}
	}

	AdvanceAirfields(&state)
	airborneCount := 0
	for _, aircraft := range state.GroundAir {
		if aircraft.Status == "cap" {
			airborneCount++
		}
	}
	if airborneCount != 36 || airfield.OpsRemaining != 0 {
		t.Fatalf("三条跑道首回合应起飞 36 个算子：升空=%d 剩余额度=%d", airborneCount, airfield.OpsRemaining)
	}
	if state.GroundAir["f4f-37"].Status != "ready" {
		t.Fatalf("第 37 个算子应等待下一回合，实际 %s", state.GroundAir["f4f-37"].Status)
	}

	AdvanceAirfields(&state)
	if state.GroundAir["f4f-37"].Status != "cap" {
		t.Fatalf("第 37 个算子应在下一回合起飞，实际 %s", state.GroundAir["f4f-37"].Status)
	}
}

func TestRunwaysHaveIndependentLaunchAndRecoveryDirections(t *testing.T) {
	airfield := &Airfield{ID: "af", Faction: "A", Name: "三跑道机场", Coord: "0101", Type: AirfieldLarge, Runways: 3, Strength: 15, MaxStrength: 15, HangarCapacity: AirfieldHangarUnlimited}
	state := State{Airfields: map[string]*Airfield{"af": airfield}, GroundAir: map[string]*AirfieldAirUnit{}}
	for index := 0; index < 24; index++ {
		id := fmt.Sprintf("cap-%02d", index+1)
		state.GroundAir[id] = &AirfieldAirUnit{AircraftState: AircraftState{ID: id, Faction: "A", Model: "F4F", Kind: "fighter", Status: "ready", TaskID: "cap", TaskKind: "cap", MaxRange: 30, RemainingRange: 30}, AirfieldID: airfield.ID}
	}
	for index := 0; index < 13; index++ {
		id := fmt.Sprintf("recon-%02d", index+1)
		state.GroundAir[id] = &AirfieldAirUnit{AircraftState: AircraftState{ID: id, Faction: "A", Model: "SOC", Kind: "recon", Status: "recon", TaskID: "recon", TaskKind: "recon", Coord: airfield.Coord, OriginCoord: airfield.Coord, Returning: true, MaxRange: 30, RemainingRange: 30}, AirfieldID: airfield.ID}
	}

	AdvanceAirfields(&state)
	AdvanceGroundAir(&state)

	landed := 0
	waiting := 0
	for _, aircraft := range state.GroundAir {
		if aircraft.Kind != "recon" {
			continue
		}
		if aircraft.Status == "recovery" {
			landed++
		} else if aircraft.Status == "recon" && aircraft.Returning {
			waiting++
		}
	}
	if landed != 12 || waiting != 1 {
		t.Fatalf("两条跑道起飞后，第三条应降落 12 个并让第 13 个等待：降落=%d 等待=%d", landed, waiting)
	}
	if airfield.OpsRemaining != 0 {
		t.Fatalf("三条跑道各完成一回合作业后总额度应为 0，实际 %d", airfield.OpsRemaining)
	}
}

func TestImmediateGroundLaunchConsumesRunwayAllowance(t *testing.T) {
	airfield := &Airfield{ID: "af", Faction: "A", Name: "三跑道机场", Coord: "0101", Type: AirfieldLarge, Runways: 3, Strength: 15, MaxStrength: 15, HangarCapacity: AirfieldHangarUnlimited, OpsRemaining: 1}
	state := State{Airfields: map[string]*Airfield{"af": airfield}, GroundAir: map[string]*AirfieldAirUnit{}}
	for _, id := range []string{"f4f-1", "f4f-2"} {
		state.GroundAir[id] = &AirfieldAirUnit{AircraftState: AircraftState{ID: id, Faction: "A", Model: "F4F", Kind: "fighter", Status: "ready"}, AirfieldID: airfield.ID}
	}

	for _, id := range []string{"f4f-1", "f4f-2"} {
		order := Order{Type: "LAUNCH_CAP", AircraftID: id}
		if err := ValidateGroundAirOrder(state, order); err != nil {
			t.Fatalf("跑道待命飞机分配 CAP 不应被拒：%v", err)
		}
		ApplyGroundAirOrder(&state, order)
	}
	if state.GroundAir["f4f-1"].Status != "cap" || airfield.OpsRemaining != 0 {
		t.Fatalf("首个立即起飞应消耗一次额度：status=%s ops=%d", state.GroundAir["f4f-1"].Status, airfield.OpsRemaining)
	}
	if state.GroundAir["f4f-2"].Status != "ready" {
		t.Fatalf("额度耗尽后不应继续立即起飞，实际 %s", state.GroundAir["f4f-2"].Status)
	}
}

// TestAirStrikeTargetWeightsFollowRemainingPoints 空袭落点按五类设施的剩余点数加权，驻机不进入权重。
func TestAirStrikeTargetWeightsFollowRemainingPoints(t *testing.T) {
	state := sandboxState(t)
	airfield := state.Airfields["af-b-sentry"]
	airfield.Strength = 15
	airfield.HeavyAA = 3.5
	airfield.LightAA = 4.5
	weights := map[airStrikeTarget]float64{
		airStrikeRunway:  15,
		airStrikeCoastal: float64(airfield.Coastal),
		airStrikeHeavyAA: airfield.HeavyAA,
		airStrikeLightAA: airfield.LightAA,
	}
	total := 0.0
	for _, weight := range weights {
		total += weight
	}
	var rng uint64 = 20261127
	const draws = 60000
	counts := map[airStrikeTarget]int{}
	for i := 0; i < draws; i++ {
		counts[airStrikeTargetRoll(&rng, airfield, 0)]++
	}
	for target, weight := range weights {
		want := weight / total
		if share := float64(counts[target]) / draws; share < want-0.02 || share > want+0.02 {
			t.Fatalf("落点 %v 比例应约 %.3f，实际 %.3f", target, want, share)
		}
	}
	airfield.Coastal = 0
	airfield.HeavyAA = 0
	airfield.LightAA = 0
	counts = map[airStrikeTarget]int{}
	for i := 0; i < 2000; i++ {
		counts[airStrikeTargetRoll(&rng, airfield, 0)]++
	}
	if counts[airStrikeCoastal] != 0 || counts[airStrikeRunway] != 2000 {
		t.Fatalf("其他目标清零后应全部落跑道：%+v", counts)
	}
	airfield.Strength = 0
	if got := airStrikeTargetRoll(&rng, airfield, 0); got != airStrikeRunway {
		t.Fatalf("所有目标都归零时仍应能命中严重破坏的机场：%v", got)
	}
}

func TestGroundStrikeCanDestroyHeavyAndLightAA(t *testing.T) {
	for _, heavy := range []bool{true, false} {
		foundHit := false
		label := "轻防空"
		if heavy {
			label = "重防空"
		}
		for seed := uint64(1); seed <= 200; seed++ {
			state := sandboxState(t)
			state.RNGState = seed
			state.ShoreSupplies = map[string]int{}
			airfield := state.Airfields["af-b-sentry"]
			airfield.Strength = 0
			airfield.Coastal = 0
			airfield.HeavyAA = 0
			airfield.LightAA = 0.5
			if heavy {
				airfield.HeavyAA = 0.5
				airfield.LightAA = 0
			}
			plane := &AirUnit{AircraftState: AircraftState{ID: "aa-target-bomber", Faction: "A", Kind: "dive_bomber", Model: "SB2C", Status: "attack",
				Strength: 2, AntiGround: 1, TaskID: "aa-target-strike", TaskKind: "attack", Loadout: LoadoutBombTank,
				Coord: airfield.Coord, TargetCoord: airfield.Coord, RemainingRange: 8, MaxRange: 12}}
			state.Aircraft = map[string]*AirUnit{plane.ID: plane}
			resolveGroundStrike(&state, plane.TaskID, airfield.Coord)
			report := state.AirCombats[0]
			if report.StrikeHits == 0 {
				continue
			}
			foundHit = true
			if report.StrikeHits != 1 || airfield.HeavyAA != 0 || airfield.LightAA != 0 {
				t.Fatalf("%s被命中后应清零：hits=%d heavy=%.1f light=%.1f", label, report.StrikeHits, airfield.HeavyAA, airfield.LightAA)
			}
			if heavy && (report.AirfieldHeavyAA != 1 || report.AirfieldLightAA != 0) {
				t.Fatalf("重防空损失记录错误：%+v", report)
			}
			if !heavy && (report.AirfieldHeavyAA != 0 || report.AirfieldLightAA != 1) {
				t.Fatalf("轻防空损失记录错误：%+v", report)
			}
			if airfield.Strength != 0 || airfield.Coastal != 0 || !strings.Contains(report.Summary, label+"-1") {
				t.Fatalf("命中%s不应波及其他设施，且战报应记录损失：%+v", label, report)
			}
			break
		}
		if !foundHit {
			t.Fatalf("200 个种子里没有命中%s", label)
		}
	}
}

// TestGroundStrikeDamageAirfield 对地空袭：命中减少机场生命值、摧毁地面飞机、生成对地报告。
func TestGroundStrikeDamageAirfield(t *testing.T) {
	state := sandboxState(t)
	airfield := state.Airfields["af-b-sentry"]
	before := airfield.Strength
	beforeGround := len(sortedGroundAirIDs(state, airfield.ID))
	attackers := map[string]*AirUnit{}
	for index, id := range []string{"atk-1", "atk-2", "atk-3"} {
		attackers[id] = &AirUnit{AircraftState: AircraftState{ID: id, Faction: "A", Kind: "dive_bomber", Model: "SB2C", Status: "attack",
			Strength: 2, AirCombat: 1, AntiShip: 4, AntiGround: 4, TaskID: "ground-task", TaskKind: "attack", Loadout: LoadoutBombTank,
			Coord: airfield.Coord, TargetCoord: airfield.Coord, RemainingRange: 8, MaxRange: 12}, CarrierID: "a2-cv-01",
		}
		_ = index
	}
	state.Aircraft = attackers
	state.RNGState = 20241116
	events := resolveGroundStrike(&state, "ground-task", airfield.Coord)
	if len(state.AirCombats) != 1 {
		t.Fatalf("应生成对地报告：%v", state.AirCombats)
	}
	report := state.AirCombats[0]
	if report.Target != string(StrikeTargetAir) || report.TargetName != airfield.Name {
		t.Fatalf("报告目标类型错误：%+v", report)
	}
	if report.BombAttempts == 0 {
		t.Fatalf("应记录投弹次数：%+v", report)
	}
	if airfield.Strength != before-report.AirfieldRunwayHits {
		t.Fatalf("机场生命值应只被落跑道的命中扣减：before=%d after=%d 落跑道=%d", before, airfield.Strength, report.AirfieldRunwayHits)
	}
	if report.AirfieldRunwayHits+report.AirfieldCoastal+report.AirfieldHeavyAA+report.AirfieldLightAA != report.StrikeHits {
		t.Fatalf("每次投弹命中应只结算一个落点：跑道%d 岸炮%d 重防空%d 轻防空%d 总命中%d", report.AirfieldRunwayHits, report.AirfieldCoastal, report.AirfieldHeavyAA, report.AirfieldLightAA, report.StrikeHits)
	}
	if report.AirfieldRunwayHits > 0 && beforeGround > 0 && report.GroundLoss == 0 {
		t.Fatal("有跑道命中且有地面飞机时，应附带摧毁至多1个地面算子")
	}
	if report.GroundLoss > report.AirfieldRunwayHits+report.StrafeHits {
		t.Fatalf("地面飞机损失只能来自跑道命中和扫射：驻机%d 跑道%d 扫射%d", report.GroundLoss, report.AirfieldRunwayHits, report.StrafeHits)
	}
	if report.GroundLoss > beforeGround {
		t.Fatalf("摧毁的地面飞机不能超过原有数量：%d/%d", report.GroundLoss, beforeGround)
	}
	if len(events) == 0 {
		t.Fatal("对地空袭应产生战报")
	}
}

func TestAirfieldLossesDestroyOnlyGroundedAircraft(t *testing.T) {
	state := State{GroundAir: map[string]*AirfieldAirUnit{}}
	airfield := &Airfield{ID: "af"}
	airborneStatuses := []string{"cap", "asw", "cover", "recon", "attack_holding", "attack", "transfer"}
	groundStatuses := []string{"hangar", "service", "deck", "ready", "recovery"}
	for _, status := range airborneStatuses {
		state.GroundAir["air-"+status] = &AirfieldAirUnit{AircraftState: AircraftState{ID: "air-" + status, Status: status}, AirfieldID: airfield.ID}
	}
	for _, status := range groundStatuses {
		state.GroundAir["ground-"+status] = &AirfieldAirUnit{AircraftState: AircraftState{ID: "ground-" + status, Status: status}, AirfieldID: airfield.ID}
	}
	if destroyed := destroyGroundAircraft(&state, airfield, len(state.GroundAir)); destroyed != len(groundStatuses) {
		t.Fatalf("应摧毁全部%d个地面算子，实际%d", len(groundStatuses), destroyed)
	}
	for _, status := range airborneStatuses {
		if state.GroundAir["air-"+status] == nil {
			t.Fatalf("空中%s算子不应被地面损失抽中", status)
		}
	}
	for _, status := range groundStatuses {
		if state.GroundAir["ground-"+status] != nil {
			t.Fatalf("地面%s算子应能被摧毁", status)
		}
	}
}

// TestAttackRoutesToAirfield 打击目标 hex 上有敌方机场时，空袭走对地结算而不是对舰。
func TestAttackRoutesToAirfield(t *testing.T) {
	state := sandboxState(t)
	airfield := state.Airfields["af-b-sentry"]
	aircraft := &AirUnit{AircraftState: AircraftState{ID: "route-1", Faction: "A", Kind: "dive_bomber", Model: "SB2C", Status: "attack",
		Strength: 2, AntiGround: 4, TaskID: "route-task", TaskKind: "attack", Coord: airfield.Coord, TargetCoord: airfield.Coord, RemainingRange: 8, MaxRange: 12}, CarrierID: "a2-cv-01",
	}
	state.Aircraft = map[string]*AirUnit{aircraft.ID: aircraft}
	state.RNGState = 7
	if strikeAirfieldAt(state, "A", airfield.Coord) == nil {
		t.Fatal("B 机场应能被 A 的对地目标识别")
	}
	resolveGroundStrike(&state, "route-task", airfield.Coord)
	if len(state.AirCombats) != 1 || state.AirCombats[0].Target != string(StrikeTargetAir) {
		t.Fatalf("存在机场时应走对地空袭：%+v", state.AirCombats)
	}
}

func TestLostFleetTargetSearchesInsteadOfSwitchingToAirfield(t *testing.T) {
	state := sandboxState(t)
	airfield := state.Airfields["af-b-sentry"]
	aircraft := &AirUnit{AircraftState: AircraftState{ID: "route-stale", Faction: "A", Kind: "dive_bomber", Model: "SB2C", Status: "attack",
		Strength: 2, AntiGround: 4, TaskID: "route-stale", TaskKind: "attack", Coord: airfield.Coord, TargetCoord: airfield.Coord,
		TargetFleetID: "destroyed-fleet", Loadout: LoadoutBombTank, RemainingRange: 20, MaxRange: 24,

		Engaged: true}, CarrierID: "a2-cv-01",
	}
	state.Aircraft = map[string]*AirUnit{aircraft.ID: aircraft}
	state.RNGState = 7

	events := advanceAttack(&state, aircraft)
	if aircraft.Engaged {
		t.Fatalf("舰队目标消失后不得直接接敌同格机场：%+v", aircraft)
	}
	if aircraft.Range() >= 20 {
		t.Fatalf("自由搜索必须消耗航程：%+v", aircraft)
	}
	if len(state.AirCombats) != 0 {
		t.Fatalf("不得擅自把舰队目标改成机场：%+v", state.AirCombats)
	}
	targetLost := false
	for _, event := range events {
		if event.Type == "attack_target_lost" {
			targetLost = true
		}
	}
	if !targetLost {
		t.Fatalf("舰队目标消失应产生丢失目标事件：%+v", events)
	}
}

// TestGroundStrikeStopsAtAirfieldFloor 空袭对跑道的伤害有下限：机场生命值已到 -5 时，
// 落跑道的命中照常命中、照常摧毁驻机，但生命值不再下降。
func TestGroundStrikeStopsAtAirfieldFloor(t *testing.T) {
	state := sandboxState(t)
	airfield := state.Airfields["af-b-sentry"]
	airfield.Coastal = 0
	airfield.HeavyAA = 0
	airfield.LightAA = 0
	airfield.Strength = airfieldMinStrength
	attackers := map[string]*AirUnit{}
	for _, id := range []string{"atk-1", "atk-2", "atk-3", "atk-4", "atk-5", "atk-6"} {
		attackers[id] = &AirUnit{AircraftState: AircraftState{ID: id, Faction: "A", Kind: "dive_bomber", Model: "SB2C", Status: "attack",
			Strength: 2, AirCombat: 1, AntiShip: 4, AntiGround: 4, TaskID: "ground-task", TaskKind: "attack", Loadout: LoadoutBombTank,
			Coord: airfield.Coord, TargetCoord: airfield.Coord, RemainingRange: 8, MaxRange: 12}, CarrierID: "a2-cv-01"}
	}
	state.Aircraft = attackers
	state.RNGState = 20241116
	resolveGroundStrike(&state, "ground-task", airfield.Coord)
	if len(state.AirCombats) != 1 {
		t.Fatalf("应生成对地报告：%v", state.AirCombats)
	}
	report := state.AirCombats[0]
	if report.AirfieldRunwayHits == 0 {
		t.Fatal("本回合没有落跑道的命中，测试没有覆盖到下限")
	}
	if airfield.Strength != airfieldMinStrength {
		t.Fatalf("机场生命值不应低于 %d：实际 %d", airfieldMinStrength, airfield.Strength)
	}
	if report.AirfieldAfter != airfieldMinStrength || report.AirfieldBefore != airfieldMinStrength {
		t.Fatalf("报告前后生命值应都是 %d：%d→%d", airfieldMinStrength, report.AirfieldBefore, report.AirfieldAfter)
	}
}
