package game

import "testing"

// levelContactState 造一个"我方 A 有一支舰队、敌方 B 一支舰队"的最小状态。
// 情报里记的坐标故意和真实坐标不同，用来验证刷新规则。
func levelContactState(level int) State {
	return State{
		Units: map[string]*Unit{
			"a1": {ID: "a1", FleetID: "TF1", FleetName: "TF1", Faction: "A", Coord: "0304", Name: "旗舰", Type: "CA", Strength: 4, MaxStrength: 4},
			"b1": {ID: "b1", FleetID: "MO", FleetName: "MO", Faction: "B", Coord: "0808", Name: "瑞鹤", Type: "CV", Strength: 4, MaxStrength: 4},
		},
		Contacts: map[string]map[string]*FleetContact{
			"A": {"MO": {
				FleetID: "MO", Faction: "B", Level: level,
				Coord: "0707", DisplayCoord: "0707",
				Members: []Unit{{ID: "b1", FleetID: "MO", FleetName: "MO", Faction: "B", Coord: "0707", Name: "瑞鹤", Type: "CV"}},
			}},
		},
	}
}

// TestLevel4ContactTracksRealPosition 有新观测（本回合刷新/跟踪机在格）时，4 级情报跟随真实位置；
// 脱离观测后则冻结在上一次快照，不再静默透视敌舰位移。
func TestLevel4ContactTracksRealPosition(t *testing.T) {
	state := levelContactState(intelMaxLevel)
	// 无新观测时保持冻结在最后观测格 0707。
	refreshContactMembers(&state)
	if contact := state.Contacts["A"]["MO"]; contact.Coord != "0707" || contact.DisplayCoord != "0707" {
		t.Fatalf("脱离观测的 4 级情报应冻结在 0707：Coord=%s DisplayCoord=%s", contact.Coord, contact.DisplayCoord)
	}
	// 本回合获得新观测（IntelFresh）后更新到真实位置 0808。
	state.IntelFresh = map[string]bool{"A|MO": true}
	refreshContactMembers(&state)
	contact := state.Contacts["A"]["MO"]
	if contact.Coord != "0808" || contact.DisplayCoord != "0808" {
		t.Fatalf("获得新观测的 4 级情报应跟到真实位置 0808：Coord=%s DisplayCoord=%s", contact.Coord, contact.DisplayCoord)
	}
	if len(contact.Members) != 1 || contact.Members[0].Coord != "0808" {
		t.Fatalf("4 级情报的舰船投影也应在真实位置：%+v", contact.Members)
	}
	units := projectedContactUnits(*contact)
	if len(units) != 1 || units[0].Coord != "0808" {
		t.Fatalf("地图投影应画在真实位置：%+v", units)
	}
}

// TestLowLevelContactStaysFrozen 1–3 级仍然停在最后发现位置（误差按等级收敛），
// 否则"情报不全"就没有代价了。
func TestLowLevelContactStaysFrozen(t *testing.T) {
	state := levelContactState(2)
	refreshContactMembers(&state)
	contact := state.Contacts["A"]["MO"]
	if contact.DisplayCoord != "0707" || contact.Members[0].Coord != "0707" {
		t.Fatalf("2 级情报应停在最后发现位置 0707，实际 DisplayCoord=%s 舰船=%s", contact.DisplayCoord, contact.Members[0].Coord)
	}
}
