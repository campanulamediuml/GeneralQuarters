package game

import "testing"

// TestJoinReconGroupInheritsParams 回归：向已有侦察组加飞机时只提交 task_id，
// 不重复抄 heading/sector_width，服务端必须继承原组参数（API.md 的约定）。
func TestJoinReconGroupInheritsParams(t *testing.T) {
	state := sandboxState(t)
	first := Order{Type: "LAUNCH_RECON", AircraftID: "b-cv-01-dive_bomber-x1", Heading: "W", SectorWidth: 60}
	if err := ValidateAirOrder(state, "B", first); err != nil {
		t.Fatalf("首架侦察机校验失败：%v", err)
	}
	ApplyAirOrder(&state, first)
	leader := state.Aircraft["b-cv-01-dive_bomber-x1"]
	join := Order{Type: "LAUNCH_RECON", AircraftID: "b-cv-01-torpedo_bomber-x1", TaskID: leader.TaskID}
	if err := ValidateAirOrder(state, "B", join); err != nil {
		t.Fatalf("只带 task_id 加入侦察组应被接受，实际被拒：%v", err)
	}
	ApplyAirOrder(&state, join)
	member := state.Aircraft["b-cv-01-torpedo_bomber-x1"]
	if member.Heading != leader.Heading || member.SectorWidth != leader.SectorWidth || member.TaskID != leader.TaskID {
		t.Fatalf("加入的算子应继承原组航向/扇面：%+v vs %+v", member, leader)
	}
	// 半径不继承：它是各机型自己的最大搜索半径，由该机型的基础航程和挂载算出。
	if member.ReconRadius != ReconRadiusLimit(*member) {
		t.Fatalf("半径应等于该机型上限 %d，实际 %d", ReconRadiusLimit(*member), member.ReconRadius)
	}
}

// TestNewReconGroupStillRequiresHeading 新建侦察组仍然必须给航向和扇面。
func TestNewReconGroupStillRequiresHeading(t *testing.T) {
	state := sandboxState(t)
	order := Order{Type: "LAUNCH_RECON", AircraftID: "b-cv-01-dive_bomber-x1"}
	if err := ValidateAirOrder(state, "B", order); err == nil {
		t.Fatal("新建侦察组不带航向应被拒绝")
	}
}

// TestJoinReconGroupAfterLeaderSunk 回归：侦察组里第一架飞机的母舰已经沉了，再往这个组里加飞机
// 必须被拒绝，而不是解引用空指针崩溃。以前这里直接拿母舰算舰队键，任何玩家都能触发。
func TestJoinReconGroupAfterLeaderSunk(t *testing.T) {
	state := sandboxState(t)
	// 夹具里每艘航母自成一队；先让两艘同队，才有“同一舰队的侦察组”可加。
	state.Units["b-cv-01"].FleetID = "b-fleet"
	state.Units["b-cv-02"].FleetID = "b-fleet"
	leaderID := "b-cv-01-dive_bomber-x1"
	ApplyAirOrder(&state, Order{Type: "LAUNCH_RECON", AircraftID: leaderID, Heading: "W", SectorWidth: 60})
	taskID := state.Aircraft[leaderID].TaskID
	if taskID == "" {
		t.Fatal("侦察组没有建起来")
	}
	if err := ValidateAirOrder(state, "B", Order{Type: "LAUNCH_RECON", AircraftID: "b-cv-02-dive_bomber-x1", TaskID: taskID}); err != nil {
		t.Fatalf("母舰都在时同舰队的飞机应能加入侦察组：%v", err)
	}

	// 组里第一架的母舰沉了。
	delete(state.Units, "b-cv-01")
	err := ValidateAirOrder(state, "B", Order{Type: "LAUNCH_RECON", AircraftID: "b-cv-02-dive_bomber-x2", TaskID: taskID})
	if err == nil || err.Error() != "只能加入同一舰队的侦察组" {
		t.Fatalf("母舰沉了的侦察组应拒绝加入，实际：%v", err)
	}
	if FleetKey(nil) != "" {
		t.Fatal("FleetKey(nil) 应返回空串")
	}
}

func TestTaskLeaderFleetTreatsSunkCarrierAsUnknown(t *testing.T) {
	state := sandboxState(t)
	leader := state.Aircraft["b-cv-01-dive_bomber-x1"]
	if fleet, ok := taskLeaderFleet(state, []*AirUnit{leader}); !ok || fleet != FleetKey(state.Units["b-cv-01"]) {
		t.Fatalf("母舰在时应给出母舰的舰队键，实际 %q %v", fleet, ok)
	}
	delete(state.Units, leader.CarrierID)
	if fleet, ok := taskLeaderFleet(state, []*AirUnit{leader}); ok || fleet != "" {
		t.Fatalf("母舰沉了应返回 false，实际 %q %v", fleet, ok)
	}
	if _, ok := taskLeaderFleet(state, nil); ok {
		t.Fatal("空组应返回 false")
	}
}
