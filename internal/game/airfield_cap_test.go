package game

import (
	"strings"
	"testing"
)

func TestGuestCAPOrderAndCombatPenalty(t *testing.T) {
	for _, test := range []struct {
		kind, model string
		want        bool
	}{
		{"fighter", "F4F", true},
		{"dive_bomber", "SBD-3 无畏", true},
		{"dive_bomber", "D4Y2 彗星", true},
		{"dive_bomber", "D3A1", false},
		{"torpedo_bomber", "TBF", false},
	} {
		if got := capEligible(test.kind, test.model); got != test.want {
			t.Errorf("%s %s 的 CAP 资格为 %v，期望 %v", test.kind, test.model, got, test.want)
		}
	}

	state := coralCombatState(t)
	state.Timeline = nil
	var ground *AirfieldAirUnit
	for _, aircraft := range state.GroundAir {
		if strings.HasPrefix(aircraft.Model, "SBD") && aircraft.TaskID == "" {
			ground = aircraft
			break
		}
	}
	if ground == nil {
		t.Fatal("找不到可测试的陆基 SBD")
	}
	if err := ValidateGroundAirOrder(state, Order{Type: "LAUNCH_CAP", AircraftIDs: []string{ground.ID}}); err != nil {
		t.Fatalf("陆基 SBD 应能客串 CAP：%v", err)
	}

	carrierState := sandboxState(t)
	carrierState.Timeline = nil
	var carrierSBD *AirUnit
	for _, aircraft := range carrierState.Aircraft {
		if strings.HasPrefix(aircraft.Model, "SBD") && aircraft.TaskID == "" && !aircraft.Seaplane {
			carrierSBD = aircraft
			break
		}
	}
	if carrierSBD == nil {
		t.Fatal("找不到可测试的舰载 SBD")
	}
	if err := ValidateAirOrder(carrierState, carrierSBD.Faction, Order{Type: "LAUNCH_CAP", AircraftIDs: []string{carrierSBD.ID}}); err != nil {
		t.Fatalf("舰载 SBD 应能客串 CAP：%v", err)
	}

	guest := &AirUnit{AircraftState: AircraftState{Kind: "dive_bomber", Model: ground.Model}}
	if got := guestCAPPenalty(state, guest, 1, 0); got != -1 {
		t.Fatalf("客串 CAP 应有 -1 对空修正，实际 %d", got)
	}
	if got := guestCAPPenalty(state, guest, 0, 1); got != 0 {
		t.Fatalf("敌方无护航且本方有战斗机协同时应免罚，实际 %d", got)
	}
}

// 规则书 211/212 行：CAP 只掩护自己所在 hex 及周围 1 hex；
// "派去其他友军上空"对应的是空中掩护任务（LAUNCH_COVER），会跟随被掩护舰队。
// 机场 CAP 不接受远程坐标，否则会出现"飞到远处守一个不会跟的空格"。
func TestGroundCAPRejectsRemotePatrolHex(t *testing.T) {
	state := sandboxState(t)
	var fighter *AirfieldAirUnit
	var airfield *Airfield
	for _, aircraft := range state.GroundAir {
		if aircraft.Kind != "fighter" || aircraft.TaskID != "" {
			continue
		}
		fighter = aircraft
		airfield = state.Airfields[aircraft.AirfieldID]
		break
	}
	if fighter == nil || airfield == nil {
		t.Fatal("沙盒里没有可用的战斗机")
	}

	// 远程 CAP 被拒绝，并提示改用 LAUNCH_COVER。
	err := ValidateGroundAirOrder(state, Order{Type: "LAUNCH_CAP", AircraftIDs: []string{fighter.ID}, Coord: "0101"})
	if err == nil || !strings.Contains(err.Error(), "LAUNCH_COVER") {
		t.Fatalf("远程 CAP 应被拒绝并提示空中掩护，实际 %v", err)
	}
	// 守本机场（留空或填本机场坐标）照常允许。
	if err := ValidateGroundAirOrder(state, Order{Type: "LAUNCH_CAP", AircraftIDs: []string{fighter.ID}}); err != nil {
		t.Fatalf("本机场 CAP 应允许：%v", err)
	}
	if err := ValidateGroundAirOrder(state, Order{Type: "LAUNCH_CAP", AircraftIDs: []string{fighter.ID}, Coord: airfield.Coord}); err != nil {
		t.Fatalf("本机场坐标 CAP 应允许：%v", err)
	}
}
