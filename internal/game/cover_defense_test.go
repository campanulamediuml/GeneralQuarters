package game

import (
	"fmt"
	"math"
	"testing"
)

func coverDefenseState(t *testing.T) (State, *Unit, *Unit, *AirUnit) {
	state := sandboxState(t)
	state.Turn = 5
	state.Timeline = nil
	state.Night = false
	carrier := state.Units["b-cv-01"]
	guarded := state.Units["b-cv-02"]
	if carrier == nil || guarded == nil {
		t.Fatal("沙盒缺少测试用航母")
	}
	carrier.Coord = "1010"
	guarded.Coord = "1111"
	guarded.FleetID = "TG-GUARDED"
	for id := range state.Units {
		if id != carrier.ID && id != guarded.ID {
			delete(state.Units, id)
		}
	}
	cover := &AirUnit{AircraftState: AircraftState{
		ID: "cover-1", Faction: "B", Kind: "fighter", Model: "A6M2", Status: "cover", Strength: 2, AirCombat: 4,
		Coord: "1111", TargetCoord: "1111", CoverFleetID: "TG-GUARDED", CoverUnitID: guarded.ID,
		TaskID: "cover-1", TaskKind: "cover", OriginCoord: "1010", RemainingRange: 20, MaxRange: 20,
	}, CarrierID: carrier.ID}
	state.Aircraft = map[string]*AirUnit{cover.ID: cover}
	return state, carrier, guarded, cover
}

// 空中掩护是远程 CAP：它在掩护舰队上空，就该在那支舰队被空袭时参战，而不是守着母舰坐标。
func TestCoverDefendsCoveredFleetNotCarrier(t *testing.T) {
	state, _, guarded, _ := coverDefenseState(t)
	if got := len(strikeCAPGroups(state, "B", guarded.Coord)); got != 1 {
		t.Fatalf("掩护舰队被空袭时掩护机应参战，实际 %d 组", got)
	}
	if got := len(strikeCAPGroups(state, "B", "1010")); got != 0 {
		t.Fatalf("掩护机不在母舰上空，不应隔空参战，实际 %d 组", got)
	}
	if got := len(capGroupsWithin(state, "B", guarded.Coord, 2)); got != 1 {
		t.Fatalf("雷达引导前出拦截应把掩护机算进去，实际 %d 组", got)
	}
	if reason := capUnavailableReason(state, "B", guarded.Coord); reason != "" {
		t.Fatalf("掩护机在目标上空时不应提示没有 CAP：%s", reason)
	}
	if got := len(airfieldCAPGroups(state, "B", guarded.Coord)); got != 1 {
		t.Fatalf("掩护机场时掩护机同样应参与防空，实际 %d 组", got)
	}

	attacker := &AirUnit{AircraftState: AircraftState{
		ID: "atk-1", Faction: "A", Kind: "dive_bomber", Model: "SBD", Status: "attack", Engaged: true,
		Strength: 2, AntiShip: 3, AirCombat: 1, Loadout: LoadoutBomb, TaskID: "atk-task", TaskKind: "attack",
		Coord: guarded.Coord, TargetCoord: guarded.Coord, TargetFleetID: guarded.FleetID,
		RemainingRange: 20, MaxRange: 20,
	}, CarrierID: "a-cv"}
	state.Aircraft[attacker.ID] = attacker
	resolveAirStrike(&state, "atk-task", guarded.Coord)
	if len(state.AirCombats) == 0 || state.AirCombats[len(state.AirCombats)-1].DefenderCount != 1 {
		t.Fatalf("空袭结算里应有 1 个掩护算子参战：%+v", state.AirCombats)
	}
}

// 掩护绑定的是舰队：被认领的那艘沉了，舰队还有别的舰就继续跟着；舰队全灭才解除。
func TestCoverFollowsFleetAfterBoundShipSinks(t *testing.T) {
	state, _, guarded, cover := coverDefenseState(t)
	escort := &Unit{ID: "b-dd-x", Faction: "B", Type: "DD", Coord: "1212", FleetID: guarded.FleetID}
	state.Units[escort.ID] = escort

	delete(state.Units, guarded.ID)
	if got := followCoverTarget(&state, &cover.AircraftState); got != escort.Coord {
		t.Fatalf("认领舰沉没后应跟随舰队其他舰：got=%s", got)
	}
	if cover.CoverFleetID != guarded.FleetID || cover.CoverUnitID != escort.ID {
		t.Fatalf("绑定应保持在原舰队：%+v", cover.AircraftState)
	}

	delete(state.Units, escort.ID)
	if got := followCoverTarget(&state, &cover.AircraftState); got != "" || cover.CoverFleetID != "" {
		t.Fatalf("舰队全灭后应解除绑定：got=%s fleet=%s", got, cover.CoverFleetID)
	}
}

// 同 hex 两支舰队时按 TargetFleetID 绑定，而不是取 ID 排序最小的那艘。
func TestBindCoverTargetPrefersFleetID(t *testing.T) {
	state, _, guarded, cover := coverDefenseState(t)
	other := &Unit{ID: "b-ca-a", Faction: "B", Type: "CA", Coord: guarded.Coord, FleetID: "TG-OTHER"}
	state.Units[other.ID] = other

	bindCoverTarget(state, &cover.AircraftState, guarded.Coord, "TG-GUARDED")
	if cover.CoverFleetID != "TG-GUARDED" {
		t.Fatalf("应按 TargetFleetID 绑定指定舰队：%s", cover.CoverFleetID)
	}
	bindCoverTarget(state, &cover.AircraftState, guarded.Coord, "")
	if cover.CoverFleetID != "TG-OTHER" {
		t.Fatalf("不带舰队 ID 时按掩护点上的舰队（ID 最小者）绑定：%s", cover.CoverFleetID)
	}
	bindCoverTarget(state, &cover.AircraftState, "2020", "")
	if cover.CoverFleetID != "" || cover.CoverUnitID != "" {
		t.Fatalf("空 hex 应是固定掩护点，不绑定：%+v", cover.AircraftState)
	}
}

// 自动循环重新放飞时仍绑定原掩护舰队，并飞到它现在的位置。
func TestCoverCycleRestartKeepsFleetBinding(t *testing.T) {
	state := sandboxState(t)
	carrier := state.Units["b-cv-01"]
	carrier.Coord = "1010"
	guarded := &Unit{ID: "b-ca-x", Faction: "B", Type: "CA", Coord: "1212", FleetID: "TG-GUARDED"}
	state.Units[guarded.ID] = guarded
	cover := &AirUnit{AircraftState: AircraftState{
		ID: "cover-cycle", Faction: "B", Kind: "fighter", Model: "A6M2", Status: "hangar", Strength: 2, AirCombat: 4,
		OnCycle: true, CycleKind: "cover", CycleTaskID: "cover-cycle", CycleTarget: "1111", CoverFleetID: "TG-GUARDED",
		Coord: carrier.Coord, RemainingRange: 20, MaxRange: 20,
	}, CarrierID: carrier.ID}
	state.Aircraft = map[string]*AirUnit{cover.ID: cover}

	restartCycledTask(&state, cover)

	if cover.Status != "service" {
		t.Fatalf("循环应重新进入整备：%s", cover.Status)
	}
	if cover.TargetCoord != guarded.Coord || cover.CoverFleetID != "TG-GUARDED" {
		t.Fatalf("重新放飞应继续掩护原舰队当前位置：target=%s fleet=%s", cover.TargetCoord, cover.CoverFleetID)
	}
}

// 掩护命令只能指向己方舰队或己方机场：空 hex 和敌方舰队都被拒绝，点名己方舰队时落到它现在的位置。
func TestCoverOrderRejectsEmptyHexAndEnemyFleet(t *testing.T) {
	state := sandboxState(t)
	carrier := state.Units["b-cv-01"]
	sibling := state.Units["b-cv-02"]
	enemy := state.Units["a2-cv-01"]
	plane := state.Aircraft["b-cv-01-fighter-x1"]
	if plane == nil {
		t.Fatal("沙盒缺少舰载战斗机")
	}
	plane.Status = "hangar"
	for id := range state.Units {
		if id != carrier.ID && id != sibling.ID && id != enemy.ID {
			delete(state.Units, id)
		}
	}
	for id, airfield := range state.Airfields {
		if airfield.Faction == "B" {
			delete(state.Airfields, id)
		}
	}
	empty := Neighbors(carrier.Coord)[0]
	sibling.Coord = Neighbors(carrier.Coord)[1]
	sibling.FleetID = "TG-COVER"

	rejected := []Order{
		{Type: "LAUNCH_COVER", AircraftIDs: []string{plane.ID}, Coord: empty},
		{Type: "LAUNCH_COVER", AircraftIDs: []string{plane.ID}, Coord: enemy.Coord},
		{Type: "LAUNCH_COVER", AircraftIDs: []string{plane.ID}, TargetFleetID: FleetKey(enemy)},
	}
	for _, order := range rejected {
		if err := ValidateAirOrder(state, "B", order); err == nil {
			t.Fatalf("应拒绝掩护空 hex / 敌方舰队：%+v", order)
		}
	}

	order := Order{Type: "LAUNCH_COVER", AircraftIDs: []string{plane.ID}, Coord: "0101", TargetFleetID: FleetKey(sibling)}
	if err := ValidateAirOrder(state, "B", order); err != nil {
		t.Fatalf("点名己方舰队应通过：%v", err)
	}
	ApplyAirOrder(&state, order)
	if plane.CoverFleetID != FleetKey(sibling) || plane.TargetCoord != sibling.Coord {
		t.Fatalf("应绑定己方舰队并落到它现在的位置：fleet=%s target=%s", plane.CoverFleetID, plane.TargetCoord)
	}
}

// 空中掩护和 CAP 一样可以召回：算子上的 RECOVER_AIR 立即生效，掩护机从掩护点逐格飞回母舰，
// 不能像母舰头上的 CAP 那样直接传回舰队降落队列；无线电 RTB 同样接受，改任务／改目标仍被拒绝。
func TestCoverCanBeRecalled(t *testing.T) {
	state := sandboxState(t)
	state.Turn = 5
	state.Timeline = nil
	state.Night = false
	carrier := state.Units["b-cv-01"]
	guarded := state.Units["b-cv-02"]
	carrier.Coord = "0501"
	guarded.Coord = "0508"
	carrier.FleetID = "TG-HOME"
	guarded.FleetID = "TG-GUARDED"
	for id := range state.Units {
		if id != carrier.ID && id != guarded.ID {
			delete(state.Units, id)
		}
	}
	state.Units["b-dd-home"] = &Unit{ID: "b-dd-home", Faction: "B", Type: "DD", Coord: carrier.Coord, FleetID: "TG-HOME"}
	state.Units["b-dd-guard"] = &Unit{ID: "b-dd-guard", Faction: "B", Type: "DD", Coord: guarded.Coord, FleetID: "TG-GUARDED"}
	cover := &AirUnit{AircraftState: AircraftState{
		ID: "cover-recall", Faction: "B", Kind: "fighter", Model: "A6M2", Status: "cover", Strength: 1, AirCombat: 4,
		Coord: guarded.Coord, TargetCoord: guarded.Coord, CoverFleetID: "TG-GUARDED", CoverUnitID: guarded.ID,
		TaskID: "cover-recall", TaskKind: "cover", OnCycle: true, CycleKind: "cover", CycleTaskID: "cover-recall", CycleTarget: guarded.Coord,
		OriginCoord: carrier.Coord, RemainingRange: 20, MaxRange: 20,
	}, CarrierID: carrier.ID}
	state.Aircraft = map[string]*AirUnit{cover.ID: cover}

	if err := validateRadioOrder(state, "B", Order{Type: "RECALL_AIR", TaskID: cover.TaskID}); err != nil {
		t.Fatalf("无线电 RTB 应接受空中掩护编队：%v", err)
	}
	if err := validateRadioOrder(state, "B", Order{Type: "RETASK_AIR", TaskID: cover.TaskID, TaskKind: "attack"}); err == nil {
		t.Fatal("空中掩护编队不应能改任务")
	}

	recall := Order{Type: "RECOVER_AIR", AircraftIDs: []string{cover.ID}}
	if err := ValidateAirOrder(state, "B", recall); err != nil {
		t.Fatalf("RECOVER_AIR 应接受空中掩护算子：%v", err)
	}
	ApplyAirOrder(&state, recall)
	if !cover.Returning || cover.OnCycle {
		t.Fatalf("召回后应处于返航并关闭循环：returning=%v cycle=%v", cover.Returning, cover.OnCycle)
	}
	if cover.Coord != guarded.Coord {
		t.Fatalf("掩护机在远处，召回不能瞬移回母舰：coord=%s", cover.Coord)
	}

	landed := false
	for turn := 0; turn < 10; turn++ {
		ResolveOrders(&state, nil)
		state.Turn++
		if cover.Coord == carrier.Coord && !airborne(cover) {
			landed = true
			break
		}
	}
	if !landed {
		t.Fatalf("召回的掩护机应飞回母舰着舰：status=%s coord=%s returning=%v", cover.Status, cover.Coord, cover.Returning)
	}
}

// 被掩护舰队移动时掩护机要跟上去：舰队每回合走 1 格，飞机在下一回合把掩护点更新到舰队新位置并追上；
// 追赶途中仍处在舰队 1 格内，敌机来袭照常参战。
func TestCoverFollowsMovingFleet(t *testing.T) {
	state := sandboxState(t)
	state.Turn = 5
	state.Timeline = nil
	state.Night = false
	carrier := state.Units["b-cv-01"]
	guarded := state.Units["b-cv-02"]
	carrier.Coord = "0101"
	guarded.Coord = "0108"
	carrier.FleetID = "TG-HOME"
	guarded.FleetID = "TG-GUARDED"
	for id := range state.Units {
		if id != carrier.ID && id != guarded.ID {
			delete(state.Units, id)
		}
	}
	state.Units["b-dd-home"] = &Unit{ID: "b-dd-home", Faction: "B", Type: "DD", Coord: carrier.Coord, FleetID: "TG-HOME"}
	state.Units["b-dd-guard"] = &Unit{ID: "b-dd-guard", Faction: "B", Type: "DD", Coord: guarded.Coord, FleetID: "TG-GUARDED"}
	cover := &AirUnit{AircraftState: AircraftState{
		ID: "cover-move", Faction: "B", Kind: "fighter", Model: "A6M2", Status: "cover", Strength: 1, AirCombat: 4,
		Coord: guarded.Coord, TargetCoord: guarded.Coord, CoverFleetID: "TG-GUARDED", CoverUnitID: guarded.ID,
		TaskID: "cover-move", TaskKind: "cover", OriginCoord: carrier.Coord, RemainingRange: 40, MaxRange: 40,
	}, CarrierID: carrier.ID}
	state.Aircraft = map[string]*AirUnit{cover.ID: cover}

	// 舰队沿第 1 行朝母舰方向走 4 格：0108 → 0104（受移动冷却限制，能走就走）。
	moves := 0
	for turn := 0; turn < 40 && moves < 4; turn++ {
		next := fmt.Sprintf("01%02d", 7-moves)
		var orders []Order
		order := Order{Type: "SET_MOVE", UnitID: guarded.ID, Coord: next}
		if ValidateOrder(state, "B", order) == nil {
			// 冷却结束、舰队又要走之前，掩护机必须已经追上舰队。
			if cover.Coord != guarded.Coord || cover.TargetCoord != guarded.Coord {
				t.Fatalf("第 %d 步前掩护机应已追上舰队：cover@%s target=%s fleet@%s", moves+1, cover.Coord, cover.TargetCoord, guarded.Coord)
			}
			orders = append(orders, order)
		}
		ResolveOrders(&state, orders)
		state.Turn++
		if len(orders) > 0 && guarded.Coord != next {
			t.Fatalf("第 %d 步舰队应走到 %s：%s", moves+1, next, guarded.Coord)
		}
		if len(orders) > 0 {
			moves++
			// 舰队刚走、飞机还没追上的这一回合，掩护机仍在舰队 1 格内，照样参战。
			if got := len(strikeCAPGroups(state, "B", guarded.Coord)); got != 1 {
				t.Fatalf("第 %d 步：舰队移动当回合掩护机应仍能参战（cover@%s fleet@%s）", moves, cover.Coord, guarded.Coord)
			}
		}
	}
	if moves < 4 {
		t.Fatalf("舰队应完成 4 格移动：%d", moves)
	}
	if cover.Returning {
		t.Fatalf("跟舰期间不应触发返航：range=%d", cover.Range())
	}
}

// 到位的掩护机和 CAP 一样拦截头顶已被发现的跟踪侦察机：同数量下拦截率相同，离开掩护点就不算。
func TestCoverInterceptsTrackingRecon(t *testing.T) {
	state, _, guarded, cover := coverDefenseState(t)
	recon := &AirUnit{AircraftState: AircraftState{
		ID: "recon-over", Faction: "A", Kind: "recon", Model: "SBD", Status: "recon", Strength: 1,
		Coord: guarded.Coord, TrackingFleetID: guarded.FleetID, TaskID: "recon-over", TaskKind: "recon",
		RemainingRange: 20, MaxRange: 20,
	}, CarrierID: "a-cv"}
	state.Aircraft[recon.ID] = recon

	if !reconInEnemyCAPRange(state, guarded.Coord, "B") {
		t.Fatal("掩护机头上应算作处于敌方 CAP 范围")
	}
	coverChance := reconCAPAttackChance(state, recon)
	if coverChance <= 0 {
		t.Fatal("掩护机应能参与拦截跟踪侦察机")
	}
	// 换成一架巡逻点在同一格的普通 CAP（CAP 的位置跟母舰走，这里不给它母舰、只给巡逻点）：
	// 数量相同，拦截率必须一致。
	delete(state.Aircraft, cover.ID)
	state.Aircraft["cap-ref"] = &AirUnit{AircraftState: AircraftState{
		ID: "cap-ref", Faction: "B", Kind: "fighter", Model: "A6M2", Status: "cap", Strength: 1, AirCombat: 4,
		PatrolCoord: guarded.Coord, TaskID: "cap-ref", TaskKind: "cap", RemainingRange: 20, MaxRange: 20,
	}}
	capChance := reconCAPAttackChance(state, recon)
	if math.Abs(coverChance-capChance) > 0.01 {
		t.Fatalf("同数量下掩护与 CAP 的拦截率应一致：cover=%.2f cap=%.2f", coverChance, capChance)
	}
	delete(state.Aircraft, "cap-ref")
	state.Aircraft[cover.ID] = cover
	cover.Status = "cover"
	cover.Coord = "1010"
	cover.Returning = false
	if reconInEnemyCAPRange(state, guarded.Coord, "B") || reconCAPAttackChance(state, recon) != 0 {
		t.Fatal("掩护机不在舰队 1 格内时不应参与拦截")
	}
}
