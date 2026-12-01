package game

import "testing"

func TestEntryDeploymentFlow(t *testing.T) {
	scenario := ScenarioDefinition{
		ID: "_entry", Name: "进场测试", Year: 1942,
		Doctrines:   map[string]string{"A": "us", "B": "japan"},
		EntryNotice: true,
		DeployZones: []DeployZone{{Faction: "A", Anchor: "0505", Radius: 2}, {Faction: "B", Anchor: "2020", Radius: 2}},
		Deployments: []Deployment{
			{ID: "a-cv", Faction: "A", Unit: "cv", FleetID: "TF16", FleetName: "第16特混舰队", Reserve: true},
			{ID: "b-dd", Faction: "B", Unit: "dd", FleetID: "JP", FleetName: "日军"},
		},
		AirDeployments: []AirDeployment{{ID: "a-f1", Unit: "fighter", Carrier: "a-cv"}},
	}
	catalog := UnitCatalog{Units: []UnitDefinition{
		{ID: "cv", Type: "CV", Name: "航母", Strength: 4, Card: ShipCard{HangarCapacity: 2, DeckCapacity: 4, SpeedClass: "normal"}},
		{ID: "dd", Type: "DD", Name: "驱逐舰", Strength: 3, Card: ShipCard{SpeedClass: "normal"}},
	}, Air: []AircraftDefinition{{ID: "fighter", Name: "战斗机", Kind: "fighter", Strength: 2, Range: 4}}}
	state, err := NewState(scenario, MapDefinition{Rows: 24, Cols: 24}, catalog, 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Units) != 1 || len(state.ReserveUnits) != 1 || len(state.ReserveAircraft) != 1 {
		t.Fatalf("待命部队没有与战场分离：%+v / %+v", state.Units, state.ReserveUnits)
	}
	if outcome := EvaluateOutcome(state); outcome != nil {
		t.Fatalf("美军待命舰队仍应算存活，不应提前判负：%+v", outcome)
	}
	if err := ValidateOrder(state, "B", Order{Type: "BEGIN_ENTRY"}); err == nil {
		t.Fatal("没有待命舰队的阵营不该能进场")
	}
	StartBattle(&state)
	events := BeginEntryDeployment(&state, "A")
	if len(events) != 1 || events[0].Audience != "A" {
		t.Fatalf("进场事件只能发给己方：%+v", events)
	}
	if state.Phase != PhaseBattle || !InEntryDeployment(state, "A") {
		t.Fatalf("单方进场不该改变全局阶段：%s", state.Phase)
	}
	if len(state.Units) != 2 || len(state.Aircraft) != 1 || len(state.ReserveUnits) != 0 || len(state.ReserveAircraft) != 0 {
		t.Fatal("进场时舰船与舰载机没有一起转入战场")
	}
	if got := len(VisibleUnits(state, "A")); got != 1 {
		t.Fatalf("己方应看到进场航母，实际%d", got)
	}
	if got := VisibleUnits(state, "B"); len(got) != 1 || got[0].ID != "b-dd" {
		t.Fatalf("确认前对手不该看到进场舰队：%+v", got)
	}
	target := ""
	for _, coord := range DeployMoves(state, state.Units["a-cv"]) {
		if coord != state.Units["a-cv"].Coord {
			target = coord
			break
		}
	}
	if target == "" {
		t.Fatal("进场部署区没有可调整落点")
	}
	order := Order{Type: "SET_MOVE", UnitID: "a-cv", Coord: target}
	if err := ValidateOrder(state, "A", order); err != nil {
		t.Fatalf("进场舰队应能在部署区拖动：%v", err)
	}
	ApplyDeployMove(&state, order)
	if state.Units["a-cv"].Coord != target {
		t.Fatal("进场部署移动没有生效")
	}
	if err := ValidateOrder(state, "A", Order{Type: "LAUNCH_CAP", AircraftIDs: []string{"a-f1"}}); err == nil {
		t.Fatal("确认进场前不该能组织航空作业")
	}
	events = ConfirmEntryDeployment(&state, "A")
	if len(events) != 2 || events[0].Audience != "A" {
		t.Fatalf("确认事件只应额外增加一条敌方通报：%+v", events)
	}
	notice := events[1]
	if notice.Type != "enemy_entry_reported" || notice.Audience != "B" || notice.Text != "情报通报：美军舰队已进入作战海域，具体位置与编成不明，请组织侦察" {
		t.Fatalf("日军应收到不含位置与编成的美军进场通报：%+v", notice)
	}
	if InEntryDeployment(state, "A") {
		t.Fatal("确认后应退出单方部署")
	}
	if err := ValidateOrder(state, "A", Order{Type: "BEGIN_ENTRY"}); err == nil {
		t.Fatal("同一批待命舰队不能重复进场")
	}
	if !EntryTurnLocked(state, "A") {
		t.Fatal("确认进场后应锁定本回合作业")
	}
	if err := ValidateOrder(state, "A", Order{Type: "LAUNCH_CAP", AircraftIDs: []string{"a-f1"}}); err == nil {
		t.Fatal("确认进场后的当回合仍不该能组织航空作业")
	}
	state.Turn++
	if EntryTurnLocked(state, "A") {
		t.Fatal("进入下一回合后应解除进场作业锁")
	}
	if err := ValidateOrder(state, "A", Order{Type: "LAUNCH_CAP", AircraftIDs: []string{"a-f1"}}); err != nil {
		t.Fatalf("下一回合应恢复航空作业：%v", err)
	}

	initial, err := NewState(scenario, MapDefinition{Rows: 24, Cols: 24}, catalog, 8)
	if err != nil {
		t.Fatal(err)
	}
	BeginEntryDeployment(&initial, "A")
	if events := ConfirmEntryDeployment(&initial, "A"); len(events) != 1 || events[0].Audience != "A" {
		t.Fatalf("开局确认时只应通知己方，敌方通报应等到开战：%+v", events)
	}
	if !initial.PendingEntryNotices["A"] {
		t.Fatal("开局确认的敌方通报没有暂存")
	}
	if initial.Phase != PhaseDeploy {
		t.Fatal("开局点击进场不应提前结束双方部署阶段")
	}
	startEvents := StartBattle(&initial)
	if len(initial.PendingEntryNotices) != 0 {
		t.Fatal("开战后应清空已发送的进场通报")
	}
	foundNotice := false
	for _, event := range startEvents {
		if event.Type == "enemy_entry_reported" && event.Audience == "B" {
			foundNotice = true
		}
	}
	if !foundNotice {
		t.Fatalf("开战时日军没有收到开局进场通报：%+v", startEvents)
	}
	if len(initial.Units) != 2 || len(initial.Aircraft) != 1 {
		t.Fatal("开局进场后舰船和舰载机没有保留到第1回合")
	}
}
