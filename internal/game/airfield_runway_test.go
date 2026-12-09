package game

import (
	"strings"
	"testing"
)

// 规则书 222 行：飞机不能在无跑道的机场起飞，但可以降落，降落时 60% 迫降失败进入损伤状态。
// 这里顺带守住另一端：跑道被打光不能顺手把召回/取消任务也一起锁死。
func TestAirfieldWithoutRunwaysBlocksTakeoffButAllowsLanding(t *testing.T) {
	state := sandboxState(t)
	airfield := state.Airfields["af-a-lighthouse"]
	if airfield == nil {
		t.Fatal("缺少灯塔岛机场")
	}
	airfield.Strength = 0
	var parked *AirfieldAirUnit
	var airborne *AirfieldAirUnit
	for _, aircraft := range state.GroundAir {
		if aircraft.AirfieldID != airfield.ID {
			continue
		}
		if parked == nil {
			parked = aircraft
			continue
		}
		airborne = aircraft
		break
	}
	if parked == nil || airborne == nil {
		t.Fatal("灯塔岛机场缺少驻机")
	}
	airborne.Status = "cap"
	airborne.TaskID = "cap-test"
	airborne.TaskKind = "cap"

	// 起飞类命令被拒绝。
	err := ValidateGroundAirOrder(state, Order{Type: "LAUNCH_CAP", AircraftIDs: []string{parked.ID}})
	if err == nil || !strings.Contains(err.Error(), "已经没有可用跑道") {
		t.Fatalf("无跑道机场的起飞命令应被拒绝，实际 %v", err)
	}
	// 召回/取消任务只涉及降落或地面调度，不该被跑道锁死。
	if err := ValidateGroundAirOrder(state, Order{Type: "RECOVER_AIR", AircraftIDs: []string{airborne.ID}}); err != nil {
		t.Fatalf("RECOVER_AIR 在无跑道机场仍应允许：%v", err)
	}
	if err := ValidateGroundAirOrder(state, Order{Type: "RETURN_TO_HANGAR", AircraftIDs: []string{parked.ID}}); err != nil {
		t.Fatalf("RETURN_TO_HANGAR 在无跑道机场仍应允许：%v", err)
	}
}

// 无跑道迫降判定：60% 进入损伤状态但不直接摧毁机体。
func TestLandingWithoutRunwaysUsesDamageRoll(t *testing.T) {
	state := sandboxState(t)
	airfield := state.Airfields["af-a-lighthouse"]
	airfield.Strength = 0
	var aircraft *AirfieldAirUnit
	for _, unit := range state.GroundAir {
		if unit.AirfieldID == airfield.ID {
			aircraft = unit
			break
		}
	}
	if aircraft == nil {
		t.Fatal("灯塔岛机场没有驻机")
	}
	aircraft.Status = "cap"
	state.RNGState = 1 // 28.08 < 60：迫降失败
	events := landGroundAircraft(&state, aircraft, airfield)
	if !aircraft.Damaged {
		t.Fatal("迫降失败时应进入损伤状态")
	}
	if !hasEvent(events, "hard_landing") {
		t.Fatal("迫降失败应产生 hard_landing 战报")
	}

	aircraft.Damaged = false
	state.RNGState = 3 // 84.25 >= 60：安全落地
	events = landGroundAircraft(&state, aircraft, airfield)
	if aircraft.Damaged {
		t.Fatal("迫降判定通过时不应损伤")
	}
	if !hasEvent(events, "air_landed") {
		t.Fatal("安全落地应产生 air_landed 战报")
	}
}

func TestSeaplaneBaseKeepsOperatingLanesWithoutRunways(t *testing.T) {
	state := coralCombatState(t)
	base := state.Airfields["af-a-vila"]
	base.Strength = 0
	if got := RunwaysAvailable(base.Strength, base.Runways); got != 0 {
		t.Fatalf("测试前提应为 0 条可用跑道，实际 %d", got)
	}
	if got := airfieldOperatingLanes(base); got != base.Runways {
		t.Fatalf("水上起降通道不应随设施损伤减少：got %d want %d", got, base.Runways)
	}
	resetRunwayOperations(base)
	if len(base.RunwayOperations) != base.Runways {
		t.Fatalf("跑道作业应按水上起降通道初始化：%d/%d", len(base.RunwayOperations), base.Runways)
	}
	for _, contact := range VisibleAirfields(state, "A") {
		if contact.ID == base.ID && contact.Runways != base.Runways {
			t.Fatalf("界面水上起降位显示错误：%d/%d", contact.Runways, base.Runways)
		}
	}
}

func TestSeaplaneBaseWithoutRunwaysCanLaunch(t *testing.T) {
	state := coralCombatState(t)
	state.Timeline = nil
	state.Night = false
	base := state.Airfields["af-a-vila"]
	base.Strength = 0
	base.MaxStrength = 0
	pby := state.GroundAir["af-a-vila-pby-1"]
	order := Order{Type: "LAUNCH_RECON", AircraftIDs: []string{pby.ID}, Heading: "E", SectorWidth: 60}
	if err := ValidateGroundAirOrder(state, order); err != nil {
		t.Fatalf("跑道归零不应阻止水上飞机分配任务：%v", err)
	}
	ApplyGroundAirOrder(&state, order)
	for range 3 {
		AdvanceAirfields(&state)
	}
	if pby.Status != "recon" {
		t.Fatalf("水上飞机应完成整备并从海面起飞，实际状态 %s", pby.Status)
	}
}

func TestSeaplaneBaseWithoutRunwaysLandsWithoutDamage(t *testing.T) {
	state := coralCombatState(t)
	base := state.Airfields["af-a-vila"]
	base.Strength = 0
	pby := state.GroundAir["af-a-vila-pby-1"]
	pby.Status = "recon"
	pby.TaskID = "recon-test"
	pby.TaskKind = "recon"
	pby.Returning = true
	pby.Coord = base.Coord
	pby.MaxRange = 40
	pby.RemainingRange = 20
	state.RNGState = 1
	events := landGroundAircraftUsingRunway(&state, pby, base)
	if pby.Damaged || hasEvent(events, "hard_landing") {
		t.Fatalf("水面降落不应套用无跑道迫降损伤：%+v", events)
	}
	if pby.Status != "recovery" {
		t.Fatalf("水上飞机应正常进入回收状态，实际 %s", pby.Status)
	}
}

func TestSeaplaneBaseWithoutRunwaysAllowsCycleAndTransfer(t *testing.T) {
	state := coralCombatState(t)
	base := state.Airfields["af-a-vila"]
	base.Strength = 0
	pby := state.GroundAir["af-a-vila-pby-1"]
	pby.CycleKind = "recon"
	pby.CycleHeading = "E"
	if ok, reason := canRestartGroundCycle(state, pby); !ok {
		t.Fatalf("跑道归零不应中止水上飞机循环：%s", reason)
	}

	destination := state.Airfields["af-a-bowen"]
	destination.Coord = Neighbors(base.Coord)[0]
	destination.Strength = 0
	order := Order{Type: "LAUNCH_TRANSFER", AircraftIDs: []string{pby.ID}, Coord: destination.Coord}
	if err := ValidateGroundAirOrder(state, order); err != nil {
		t.Fatalf("跑道归零不应阻止水上飞机转场：%v", err)
	}
}

func TestSeaplaneDivertWithoutRunwaysAvoidsHardLanding(t *testing.T) {
	state := coralCombatState(t)
	base := state.Airfields["af-a-vila"]
	base.Strength = 0
	state.RNGState = 1
	aircraft := &AirUnit{AircraftState: AircraftState{ID: "diverted-pby", Faction: "A", Model: "PBY", Kind: "recon", Seaplane: true, MaxRange: 40}}
	if events := landAtAirfield(&state, aircraft, base); len(events) != 0 {
		t.Fatalf("白天水机备降不应产生事故：%+v", events)
	}
	if diverted := state.GroundAir[aircraft.ID]; diverted == nil || diverted.Damaged {
		t.Fatalf("水面备降不应套用无跑道迫降损伤：%+v", diverted)
	}
}
