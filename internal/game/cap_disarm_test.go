package game

import (
	"strings"
	"testing"
)

// CAP 与空中掩护不带弹药上天：默认挂载只有副油箱，战斗机也一样。
func TestPatrolTaskDefaultLoadoutCarriesNoOrdnance(t *testing.T) {
	kinds := []struct {
		kind                 string
		antiGround, antiShip int
	}{
		{"fighter", 0, 0},
		{"dive_bomber", 2, 2},
		{"torpedo_bomber", 2, 2},
		{"level_bomber", 3, 2},
	}
	for _, task := range []string{"cap", "cover"} {
		for _, item := range kinds {
			loadout := LoadoutForTaskFor(item.kind, false, item.antiGround, item.antiShip, task, StrikeTargetShip, true)
			if loadout.CarriesWeapon() {
				t.Fatalf("%s 执行 %s 的默认挂载不应带弹药，实际 %s", item.kind, task, loadout)
			}
			if loadout != LoadoutTank {
				t.Fatalf("%s 执行 %s 的默认挂载应为副油箱，实际 %s", item.kind, task, loadout)
			}
		}
	}
}

// 带弹的战斗机拖进 CAP：卸下炸弹换副油箱，重新整备一轮，不能带着炸弹升空。
func TestBombArmedFighterJoiningCAPUnloadsAndReservices(t *testing.T) {
	for _, status := range []string{"hangar", "ready"} {
		state := sandboxState(t)
		plane := state.Aircraft["a2-cv-01-fighter-x1"]
		plane.Status = status
		plane.Launched = false
		plane.LoadoutManual = true
		applyLoadoutChoice(plane, LoadoutBombTank)
		if status == "ready" {
			plane.ServiceTurns = 1
		}

		order := Order{Type: "LAUNCH_CAP", AircraftID: plane.ID}
		if err := ValidateAirOrder(state, "A", order); err != nil {
			t.Fatalf("%s 状态加入 CAP 失败：%v", status, err)
		}
		events := ApplyAirOrder(&state, order)

		if plane.Loadout != LoadoutTank {
			t.Fatalf("%s 状态：加入 CAP 应卸弹换副油箱，实际 %s", status, plane.Loadout)
		}
		if plane.LoadoutManual {
			t.Fatalf("%s 状态：卸弹后手动挂载标记应清掉", status)
		}
		if plane.Launched || plane.Status != "service" || serviceComplete(plane) {
			t.Fatalf("%s 状态：卸弹后应重新整备而不是升空：launched=%v status=%s service=%d", status, plane.Launched, plane.Status, plane.ServiceTurns)
		}
		if status == "ready" && !plane.DeckService {
			t.Fatal("甲板上卸弹应在甲板原地整备")
		}
		hinted := false
		for _, event := range events {
			if event.Type == "air_loadout_mismatch" && strings.Contains(event.Text, "炸弹/鱼雷已卸下") {
				hinted = true
			}
		}
		if !hinted {
			t.Fatalf("%s 状态：自动卸弹应提示一条：%+v", status, events)
		}
	}
}

// 空中掩护同理。
func TestBombArmedFighterJoiningCoverUnloads(t *testing.T) {
	state := sandboxState(t)
	plane := state.Aircraft["a2-cv-01-fighter-x1"]
	plane.Status = "hangar"
	plane.LoadoutManual = true
	applyLoadoutChoice(plane, LoadoutBombTank)

	fleet := ""
	for _, unit := range state.Units {
		if unit.Faction == "A" && unit.Coord != "" && unit.ID != plane.CarrierID {
			fleet = unit.Coord
			break
		}
	}
	order := Order{Type: "LAUNCH_COVER", AircraftID: plane.ID, Coord: fleet}
	if err := ValidateAirOrder(state, "A", order); err != nil {
		t.Fatalf("加入空中掩护失败：%v", err)
	}
	ApplyAirOrder(&state, order)
	if plane.TaskKind != "cover" || plane.Loadout != LoadoutTank || plane.Status != "service" {
		t.Fatalf("空中掩护应卸弹换副油箱并重新整备：task=%s loadout=%s status=%s", plane.TaskKind, plane.Loadout, plane.Status)
	}
}

// 正在执行 CAP/空中掩护的算子不能再挂炸弹或鱼雷；副油箱、对空照常，攻击任务不受影响。
func TestPatrolAircraftCannotBeArmedWithOrdnance(t *testing.T) {
	for _, task := range []string{"cap", "cover"} {
		state := sandboxState(t)
		plane := state.Aircraft["a2-cv-01-fighter-x1"]
		plane.TaskID = "patrol-t"
		plane.TaskKind = task
		plane.Status = "service"
		plane.Loadout = LoadoutTank

		for _, loadout := range []Loadout{LoadoutBombTank, LoadoutBomb} {
			err := ValidateOrder(state, "A", armOrder([]string{plane.ID}, loadout))
			if err == nil || !strings.Contains(err.Error(), "不能挂炸弹或鱼雷") {
				t.Fatalf("%s 任务挂 %s 应被拒绝，实际 err=%v", task, loadout, err)
			}
		}
		for _, loadout := range []Loadout{LoadoutTank, LoadoutAir} {
			if err := ValidateOrder(state, "A", armOrder([]string{plane.ID}, loadout)); err != nil {
				t.Fatalf("%s 任务挂 %s 不该被拒：%v", task, loadout, err)
			}
		}

		plane.TaskKind = "attack"
		if err := ValidateOrder(state, "A", armOrder([]string{plane.ID}, LoadoutBombTank)); err != nil {
			t.Fatalf("攻击任务的战斗机挂炸弹不该被拒：%v", err)
		}
	}
}

// 机场飞机走同一套规则：不能给巡逻中的算子挂弹，手动挂的弹药被 CAP 任务卸掉。
func TestGroundCAPUnloadsOrdnance(t *testing.T) {
	state := State{GroundAir: map[string]*AirfieldAirUnit{}}
	ground := &AirfieldAirUnit{AircraftState: AircraftState{ID: "g-cap", Faction: "A", Model: "P-40", Kind: "fighter",
		Status: "hangar", TaskID: "g-cap-t", TaskKind: "cap", Loadout: LoadoutBombTank, LoadoutManual: true,
		BombCapable: true, BaseRange: 10, MaxRange: 10, RemainingRange: 10}}
	state.GroundAir[ground.ID] = ground

	applyGroundLoadout(state, ground)
	if ground.Loadout != LoadoutTank || ground.LoadoutManual {
		t.Fatalf("机场 CAP 应卸弹换副油箱：%s manual=%v", ground.Loadout, ground.LoadoutManual)
	}

	err := validateLoadoutOrder(state, "A", armOrder([]string{ground.ID}, LoadoutBombTank))
	if err == nil || !strings.Contains(err.Error(), "不能挂炸弹或鱼雷") {
		t.Fatalf("给机场 CAP 算子挂炸弹应被拒绝，实际 err=%v", err)
	}

	// 带弹的机场飞机分到 CAP 任务时同样被任务卸掉，并且必须重新整备。
	ground.TaskKind = "attack"
	ground.LoadoutManual = true
	applyGroundLoadoutChoice(ground, LoadoutBombTank)
	ground.TaskKind = "cap"
	applyGroundLoadout(state, ground)
	if ground.Loadout != LoadoutTank || ground.LoadoutManual {
		t.Fatalf("带弹的机场飞机分到 CAP 应卸弹：%s manual=%v", ground.Loadout, ground.LoadoutManual)
	}
}

// 机场战斗机带弹时下达 CAP：走真实命令路径，卸弹、改副油箱、重新整备并给出提示。
func TestGroundBombArmedFighterJoiningCAPUnloads(t *testing.T) {
	state := coralCombatState(t)
	state.Timeline = nil
	p40 := state.GroundAir["af-a-moresby-p40-1"]
	if p40 == nil {
		t.Fatal("找不到莫尔兹比 P-40")
	}
	p40.Status = "hangar"
	p40.TaskID = ""
	p40.LoadoutManual = true
	applyGroundLoadoutChoice(p40, LoadoutBombTank)

	order := Order{Type: "LAUNCH_CAP", AircraftID: p40.ID}
	if err := ValidateGroundAirOrder(state, order); err != nil {
		t.Fatalf("机场战斗机加入 CAP 失败：%v", err)
	}
	events := ApplyGroundAirOrder(&state, order)

	if p40.TaskKind != "cap" || p40.Loadout != LoadoutTank || p40.LoadoutManual {
		t.Fatalf("机场 CAP 应卸弹换副油箱：task=%s loadout=%s manual=%v", p40.TaskKind, p40.Loadout, p40.LoadoutManual)
	}
	if p40.Status != "service" {
		t.Fatalf("卸弹后应重新整备，实际 %s", p40.Status)
	}
	hinted := false
	for _, event := range events {
		if event.Type == "air_loadout_mismatch" && strings.Contains(event.Text, "CAP/空中掩护不带弹药上天") {
			hinted = true
		}
	}
	if !hinted {
		t.Fatalf("自动卸弹应提示一条：%+v", events)
	}
}
