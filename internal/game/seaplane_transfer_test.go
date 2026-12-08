package game

import (
	"strings"
	"testing"
)

func addTransferTestSeaplaneBase(t *testing.T, state *State, host *Unit) *Airfield {
	t.Helper()
	coord := ""
	for _, candidate := range Neighbors(host.Coord) {
		if inBounds(state.Map, candidate) && friendlyAirfieldAtCoord(*state, host.Faction, candidate) == nil {
			coord = candidate
			break
		}
	}
	if coord == "" {
		t.Fatal("找不到可用于转场测试的水上基地坐标")
	}
	base := &Airfield{
		ID: "transfer-seaplane-base", Faction: host.Faction, Name: "测试水上飞机基地", Coord: coord,
		Type: AirfieldSeaplane, Runways: 2, Strength: 10, MaxStrength: 10, HangarCapacity: AirfieldHangarUnlimited,
	}
	state.Airfields[base.ID] = base
	return base
}

func TestShipSeaplaneTransfersToSelectedSeaplaneBase(t *testing.T) {
	state := sandboxState(t)
	state.Timeline = nil
	plane := state.Aircraft["air-a-11"]
	if plane == nil || !plane.Seaplane {
		t.Fatal("找不到巡洋舰 SOC 水上飞机")
	}
	host := state.Units[plane.CarrierID]
	base := addTransferTestSeaplaneBase(t, &state, host)

	create := Order{Type: "LAUNCH_TRANSFER", AircraftID: plane.ID}
	if err := ValidateAirOrder(state, "A", create); err != nil {
		t.Fatalf("巡洋舰水机应能建立转场任务：%v", err)
	}
	ApplyAirOrder(&state, create)
	if plane.TaskKind != "transfer" || plane.TaskID == "" {
		t.Fatalf("水机转场任务没有建立：%+v", plane)
	}
	target := Order{Type: "SET_STRIKE_TARGET", AircraftID: plane.TaskID, TaskID: plane.TaskID, Coord: base.Coord}
	if err := ValidateAirOrder(state, "A", target); err != nil {
		t.Fatalf("己方水上飞机基地应接收巡洋舰水机：%v", err)
	}
	ApplyAirOrder(&state, target)
	if plane.TargetCoord != base.Coord || plane.TargetFleetID != "" {
		t.Fatalf("点选水上基地后不应自动改认舰队：%+v", plane)
	}
	if plane.Loadout != LoadoutTank {
		t.Fatalf("水机转场应使用副油箱，实际 %s", plane.Loadout)
	}

	plane.Status = "transfer"
	plane.Launched = true
	plane.Coord = base.Coord
	plane.OriginCoord = host.Coord
	plane.Returning = false
	plane.MaxRange = 20
	plane.RemainingRange = 20
	events := advanceTransfer(&state, plane)
	if state.Aircraft[plane.ID] != nil {
		t.Fatal("水机降落基地后不应继续留在舰载航空列表")
	}
	landed := state.GroundAir[plane.ID]
	if landed == nil || landed.AirfieldID != base.ID || landed.Status != "recovery" || !landed.Seaplane {
		t.Fatalf("水机没有正确进入水上基地回收状态：%+v", landed)
	}
	if !hasEvent(events, "air_landed_airfield") {
		t.Fatalf("转场降落应生成战报：%+v", events)
	}
}

func TestShipSeaplaneTransferRejectsWrongDestination(t *testing.T) {
	state := sandboxState(t)
	state.Timeline = nil
	plane := state.Aircraft["air-a-11"]
	host := state.Units[plane.CarrierID]
	base := addTransferTestSeaplaneBase(t, &state, host)
	orders := []Order{
		{Type: "LAUNCH_TRANSFER", AircraftID: plane.ID, Coord: host.Coord},
		{Type: "LAUNCH_TRANSFER", AircraftID: plane.ID, Coord: state.Airfields["af-a-lighthouse"].Coord},
		{Type: "LAUNCH_TRANSFER", AircraftID: plane.ID, Coord: base.Coord, TargetFleetID: "TG-A"},
	}
	for _, order := range orders {
		if err := ValidateAirOrder(state, "A", order); err == nil {
			t.Fatalf("水机转场到非水机基地应被拒绝：%+v", order)
		}
	}

	landplane := state.Aircraft["a2-cv-01-fighter-x1"]
	order := Order{Type: "LAUNCH_TRANSFER", AircraftID: landplane.ID, Coord: base.Coord}
	if err := ValidateAirOrder(state, "A", order); err == nil || !strings.Contains(err.Error(), "无法起降") {
		t.Fatalf("轮式飞机不应转场到水上飞机基地：%v", err)
	}
}
