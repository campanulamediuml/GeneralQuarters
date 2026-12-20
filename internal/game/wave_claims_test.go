package game

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func waveClaimFixture() (State, string, []Unit) {
	state := State{
		Turn:          10,
		RNGState:      99,
		ClaimRNGState: 77,
		Doctrines:     map[string]string{"A": "us", "B": "japan"},
		Units:         map[string]*Unit{},
	}
	ships := []Unit{
		{ID: "cv-1", Name: "CV One", Faction: "A", FleetID: "target", Type: "CV", Coord: "0101", Strength: 1000, MaxStrength: 1000, Card: ShipCard{HangarCapacity: 24}},
		{ID: "cv-2", Name: "CV Two", Faction: "A", FleetID: "target", Type: "CV", Coord: "0101", Strength: 1000, MaxStrength: 1000, Card: ShipCard{HangarCapacity: 24}},
		{ID: "cv-3", Name: "CV Three", Faction: "A", FleetID: "target", Type: "CV", Coord: "0101", Strength: 1000, MaxStrength: 1000, Card: ShipCard{HangarCapacity: 24}},
	}
	for index := range ships {
		unit := ships[index]
		state.Units[unit.ID] = &unit
	}
	return state, "target", ships
}

func TestJapaneseWaveClaimsRepeatAcrossWavesWithoutChangingRealLosses(t *testing.T) {
	state, fleetID, ships := waveClaimFixture()
	for wave := 1; wave <= 3; wave++ {
		result := applyJapaneseWaveShipClaims(&state, "B", fleetID, ships, 24, nil)
		if result.Sunk != 3 || result.SunkTypes["CV"] != 3 {
			t.Fatalf("第%d波应报沉3艘航母：%+v", wave, result)
		}
	}
	if got := len(state.ClaimedSinks["B"]); got != 9 {
		t.Fatalf("三波应保留9条独立击沉档案：%d", got)
	}
	if got := VisibleLosses(state, "B")["A"].ShipTotal; got != 9 {
		t.Fatalf("玩家敌损台账应累计9艘：%d", got)
	}
	if got := ReportedVictoryPoints(state, "B")["B"]; got != 216 {
		t.Fatalf("九次航母击沉汇报应累计216 VP：%.2f", got)
	}
	for _, ship := range ships {
		clearSunkClaim(&state, "B", ship.ID)
	}
	if len(state.ClaimedSinks["B"]) != 0 {
		t.Fatalf("核实应一起撤回同一舰船的重复虚报：%+v", state.ClaimedSinks["B"])
	}
	if got := ReportedVictoryPoints(state, "B")["B"]; got != 216 {
		t.Fatalf("核实不得扣减已汇报 VP：%.2f", got)
	}
	state.Outcome = &GameOutcome{}
	if got := ReportedVictoryPoints(state, "B")["B"]; got != 0 {
		t.Fatalf("终局只能保留真实 VP：%.2f", got)
	}
}

func TestJapaneseWaveClaimsTopUpAirStrikeByAttackerCount(t *testing.T) {
	state, fleetID, ships := waveClaimFixture()
	report := &AirCombatReport{AttackerFaction: "B", DefenderFaction: "A", AttackerCount: 30, BombAttempts: 30}
	applyStrikeShipClaims(&state, report, fleetID, ships)
	if got := report.ClaimedSunkTypes["CV"]; got != 4 {
		t.Fatalf("30个出击算子应至少报沉4艘航母：%d，报告=%+v", got, report)
	}
	for _, ship := range ships {
		if unit := state.Units[ship.ID]; unit == nil || unit.Strength != 1000 {
			t.Fatalf("虚报改变了真实舰船：%s=%+v", ship.ID, state.Units[ship.ID])
		}
	}
	state.Doctrines["B"] = "us"
	before := len(state.ClaimedSinks["B"])
	result := applyJapaneseWaveShipClaims(&state, "B", fleetID, ships, 30, nil)
	if result.Sunk != 0 || len(state.ClaimedSinks["B"]) != before {
		t.Fatalf("波次规模生成器只能用于日军：%+v", result)
	}
}

func TestWaveClaimGenerationAndProjectionNeverMutateRealShip(t *testing.T) {
	state, fleetID, ships := waveClaimFixture()
	radar := true
	target := state.Units["cv-1"]
	target.Damage = &ShipDamage{Fire: "small", Flooding: []int{2, 1}}
	target.Card.FireControlRadar = &radar
	target.Card.MoveCycle = []int{2, 3}
	target.Card.Supply.Blocked = []Weapon{WeaponTorpedo}
	ships[0] = *target
	before, err := json.Marshal(state.Units)
	if err != nil {
		t.Fatal(err)
	}
	realRNG := state.RNGState
	result := applyJapaneseWaveShipClaims(&state, "B", fleetID, ships, 30, nil)
	if result.Sunk != 4 {
		t.Fatalf("30个算子应生成4条报沉：%+v", result)
	}
	if state.RNGState != realRNG {
		t.Fatalf("虚报消耗了真实战斗 RNG：%d -> %d", realRNG, state.RNGState)
	}
	after, _ := json.Marshal(state.Units)
	if string(after) != string(before) {
		t.Fatalf("生成虚报写回真实舰船：\nbefore=%s\nafter=%s", before, after)
	}
	for _, claim := range state.ClaimedSinks["B"] {
		if claim.SourceShipID != "cv-1" {
			continue
		}
		claim.Card.MoveCycle[0] = 99
		*claim.Card.FireControlRadar = false
		claim.Card.Supply.Blocked[0] = WeaponBomb
		break
	}
	if target.Card.MoveCycle[0] != 2 || !*target.Card.FireControlRadar || target.Card.Supply.Blocked[0] != WeaponTorpedo {
		t.Fatalf("档案船卡与真实船卡共享引用：%+v", target.Card)
	}
	contact := state.Contacts["B"][fleetID]
	contact.ShipClaims = map[string]*ShipClaimState{
		"cv-1": {Tags: []string{"burning", "tilt"}, Hits: 15, Turn: state.Turn},
	}
	projected := applyShipClaimsToUnits(state, contact, ships)
	for index := range projected {
		if projected[index].ID != "cv-1" {
			continue
		}
		projected[index].Damage.Fire = "burning"
		projected[index].Damage.Flooding = append(projected[index].Damage.Flooding, 9)
	}
	after, _ = json.Marshal(state.Units)
	if string(after) != string(before) {
		t.Fatalf("投影修改写回真实舰船：\nbefore=%s\nafter=%s", before, after)
	}
}

func TestSurfaceBattleUsesJapaneseWaveClaims(t *testing.T) {
	state, _, targets := waveClaimFixture()
	attackers := make([]Unit, 0, 24)
	for index := 0; index < 24; index++ {
		unit := Unit{
			ID: fmt.Sprintf("dd-%02d", index), Name: fmt.Sprintf("DD %02d", index), Faction: "B", FleetID: "attackers",
			Type: "DD", Coord: "0101", Strength: 1000, MaxStrength: 1000,
		}
		if index == 0 {
			unit.Card.MainGunCount = 1
		}
		attackers = append(attackers, unit)
		stored := unit
		state.Units[unit.ID] = &stored
	}
	events := resolveSurfaceBattle(&state, "0101", map[string][]Unit{"A": targets, "B": attackers}, map[string]bool{"A": true, "B": true}, true)
	claims := []EngineEvent{}
	for _, event := range events {
		if event.Type == "surface_battle_claim" {
			claims = append(claims, event)
			if event.Audience != "B" {
				t.Fatalf("估算战报只能发给攻击方：%+v", event)
			}
		}
	}
	if len(claims) != 1 || !strings.Contains(claims[0].Text, "击沉敌舰3艘（航母3）") {
		t.Fatalf("24舰交战应报沉3艘航母：%+v", claims)
	}
	if got := VictoryPoints(state)["B"]; got != 0 {
		t.Fatalf("虚报不得进入客观真实 VP：%.2f", got)
	}
}

func TestReportedScoreNoteUsesObserverSummaryWording(t *testing.T) {
	state := State{}
	if got := ReportedScoreNote(state); got != "VP根据交战人员汇报和观察员核实汇总" {
		t.Fatalf("比分提示错误：%q", got)
	}
	state.Outcome = &GameOutcome{}
	if got := ReportedScoreNote(state); got != "" {
		t.Fatalf("终局不应继续显示估算提示：%q", got)
	}
}
