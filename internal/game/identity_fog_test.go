package game

import (
	"strings"
	"testing"
)

func identityFogState() State {
	own := Unit{ID: "a-cv", FleetID: "A1", Name: "企业", Type: "CV", Faction: "A", Coord: "0101", Strength: 10, MaxStrength: 10}
	enemy := Unit{ID: "b-cv", FleetID: "B1", Name: "赤城", Type: "CV", Faction: "B", Coord: "3030", Strength: 10, MaxStrength: 10}
	return State{
		Fog:   FogConfig{DisableConfirmedVP: true, DisableAirCombatFog: true, DisableBDAFog: true},
		Units: map[string]*Unit{"a-cv": &own, "b-cv": &enemy},
		Contacts: map[string]map[string]*FleetContact{
			"A": {"B1": {FleetID: "B1", Faction: "B", Level: 4, Coord: "3030", DisplayCoord: "3030", Count: 1, Members: []Unit{enemy}}},
		},
		Losses: map[string]*LossLedger{
			"A": {Ships: []ShipLoss{{ID: "a-old", Name: "企业", Type: "CV"}}},
			"B": {Ships: []ShipLoss{{ID: "b-old", Name: "赤城", Type: "CV"}}, Crippled: []CrippledCarrier{{ID: "b-bb", Name: "大和", Type: "BB"}}},
		},
		Wreckages: map[string]*Wreckage{
			"wreck-b": {ID: "wreck-b", ShipID: "b-old", ShipName: "赤城", ShipType: "CV", Faction: "B", ObservedBy: map[string]bool{"A": true}},
		},
		AirCombats: []AirCombatReport{{
			ID: "strike-1", Target: "group", TargetName: "赤城", AttackerFaction: "A", DefenderFaction: "B",
			Ships:             []AirShipCard{{ID: "b-cv", Name: "赤城", Type: "CV"}},
			TargetAllocations: []StrikeAllocation{{ShipID: "b-cv", ShipName: "赤城", Hits: 1}},
			Summary:           "空袭赤城", AttackerSummary: "空袭赤城", DefenderSummary: "赤城遭空袭",
		}},
	}
}

func TestPrivateProjectionsMaskEnemyShipIdentity(t *testing.T) {
	state := identityFogState()
	units := VisibleUnits(state, "A")
	names := map[string]string{}
	for _, unit := range units {
		names[unit.ID] = unit.Name
	}
	if names["a-cv"] != "企业" || names["b-cv"] != "CV" {
		t.Fatalf("舰船投影身份错误：%+v", names)
	}
	if state.Units["b-cv"].Name != "赤城" || state.Contacts["A"]["B1"].Members[0].Name != "赤城" {
		t.Fatal("私有投影修改了真实舰船或接触快照")
	}

	losses := VisibleLosses(state, "A")
	if losses["A"].Ships[0].Name != "企业" || losses["B"].Ships[0].Name != "CV" || losses["B"].Crippled[0].Name != "BB" {
		t.Fatalf("损失台账脱敏错误：%+v", losses)
	}
	if state.Losses["B"].Ships[0].Name != "赤城" || state.Losses["B"].Crippled[0].Name != "大和" {
		t.Fatal("损失台账投影写回了真实状态")
	}

	wrecks := VisibleWreckages(state, "A")
	if len(wrecks) != 1 || wrecks[0].ShipName != "CV" || state.Wreckages["wreck-b"].ShipName != "赤城" {
		t.Fatalf("残骸脱敏错误或写回真实状态：%+v", wrecks)
	}
	spectatorWrecks := SpectatorWreckages(state)
	if len(spectatorWrecks) != 1 || spectatorWrecks[0].ShipName != "赤城" {
		t.Fatalf("观战残骸应保留真实舰名：%+v", spectatorWrecks)
	}
}

func TestAirCombatAndScoreTextMaskEnemyShipIdentity(t *testing.T) {
	state := identityFogState()
	report := VisibleAirCombats(state, "A")[0]
	if report.TargetName != "CV" || report.Ships[0].Name != "CV" || report.TargetAllocations[0].ShipName != "CV" {
		t.Fatalf("空战结构化舰名未脱敏：%+v", report)
	}
	if strings.Contains(report.Summary, "赤城") || !strings.Contains(report.Summary, "CV") {
		t.Fatalf("空战文本未脱敏：%s", report.Summary)
	}
	if report.AttackerSummary != "" || report.DefenderSummary != "" {
		t.Fatalf("玩家投影不应附带其他视角的原始战报：%+v", report)
	}
	if state.AirCombats[0].Ships[0].Name != "赤城" || state.AirCombats[0].TargetAllocations[0].ShipName != "赤城" {
		t.Fatal("空战投影写回了真实报告")
	}
	spectator := SpectatorAirCombats(state)[0]
	if spectator.TargetName != "赤城" || spectator.Ships[0].Name != "赤城" || spectator.TargetAllocations[0].ShipName != "赤城" {
		t.Fatalf("观战空战报告应保留真实舰名：%+v", spectator)
	}

	breakdown := ReportedScoreBreakdown(state, "A")
	if text := breakdown["A"][0].Text; strings.Contains(text, "赤城") || !strings.Contains(text, "CV") {
		t.Fatalf("得分明细未脱敏：%s", text)
	}
	if text := MaskEnemyShipText(state, "A", "企业与赤城交战，随后大和撤离"); text != "企业与CV交战，随后BB撤离" {
		t.Fatalf("私有战报文本脱敏错误：%s", text)
	}
}
