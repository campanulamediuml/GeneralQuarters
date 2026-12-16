package game

import (
	"strings"
	"testing"
)

// 防守方要能看到敌人卸在自家机场上的滩头物资：看不见数量，清滩机制就只有上帝视角能玩。
func TestVisibleEnemyShoreSuppliesOnOwnAirfield(t *testing.T) {
	state := coralCombatState(t)
	airfield := state.Airfields["af-a-moresby"]
	state.ShoreSupplies = map[string]int{
		"B|" + airfield.Coord: 20,
		"A|" + airfield.Coord: 3,
		"B|9999":              5,
	}
	got := VisibleEnemyShoreSupplies(state, "A")
	if got[airfield.Coord] != 20 || len(got) != 1 {
		t.Fatalf("防守方应只看到自家机场上的敌方物资：%+v", got)
	}
	if own := VisibleShoreSupplies(state, "A"); own[airfield.Coord] != 3 {
		t.Fatalf("自家滩头物资应保持原样：%+v", own)
	}
	if enemy := VisibleEnemyShoreSupplies(state, "B"); len(enemy) != 0 {
		t.Fatalf("进攻方不该靠这个字段看到别处的物资：%+v", enemy)
	}
}

// TestShoreBombardmentRequiresStayAndNoEnemy 岸轰条件：停留满 1 回合、有主炮、同 hex 无敌舰队、无混乱。
func TestShoreBombardmentRequiresStayAndNoEnemy(t *testing.T) {
	state := sandboxState(t)
	airfield := state.Airfields["af-b-sentry"]
	for _, unit := range state.Units {
		if FleetKey(unit) == "TG-A" {
			unit.Coord = airfield.Coord
		}
	}
	leader := state.Units["a-bb-01"]
	if canBombard(state, leader) != nil {
		t.Fatal("刚到该 hex 的舰队不应立即岸轰")
	}
	state.FleetStays = map[string]string{"TG-A": airfield.Coord}
	if canBombard(state, leader) != airfield {
		t.Fatal("停留满 1 回合且有主炮的舰队应能岸轰")
	}
	leader.Confusion = 4
	if canBombard(state, leader) != nil {
		t.Fatal("有混乱值的舰队不能岸轰")
	}
	leader.Confusion = 0
	state.Units["b-cv-01"].Coord = airfield.Coord
	if canBombard(state, leader) != nil {
		t.Fatal("同 hex 有敌舰队时不能岸轰")
	}
}

// 水上飞机基地锚在海上，没有跑道和固定设施可炸：舰队停在上面也不能岸轰。
func TestSeaplaneBaseImmuneToShoreBombardment(t *testing.T) {
	state := coralCombatState(t)
	base := state.Airfields["af-b-rabaul-seaplane"]
	if base == nil || base.Type != AirfieldSeaplane {
		t.Fatalf("缺少拉包尔水上飞机基地：%+v", base)
	}
	moveFleet := func(coord string) {
		for _, unit := range state.Units {
			if FleetKey(unit) == "TF44" {
				unit.Coord = coord
			}
		}
	}
	moveFleet(base.Coord)
	state.FleetStays = map[string]string{"TF44": base.Coord}
	leader := state.Units["a-cl-01"]
	if leader == nil {
		t.Fatal("找不到 TF44 旗舰")
	}
	if got := canBombard(state, leader); got != nil {
		t.Fatalf("水上飞机基地不应成为岸轰目标，实际选中 %s", got.ID)
	}
	// 同一支舰队挪到陆上机场格就该能轰，证明上面返回 nil 不是坐标不合法造成的。
	airfield := state.Airfields["af-b-rabaul"]
	moveFleet(airfield.Coord)
	state.FleetStays = map[string]string{"TF44": airfield.Coord}
	if got := canBombard(state, leader); got == nil || got.ID != airfield.ID {
		t.Fatalf("陆上机场应可岸轰，实际 %+v", got)
	}
}

// TestShoreBombardmentDamagesAirfieldAndChargesConfusion 岸轰命中扣机场生命值、摧毁地面飞机，并给舰队加 4 点混乱。
// 先把其他落点清零，让所有命中都落在跑道上（落点按剩余点数摇，见 airStrikeTargetRoll）。
func TestShoreBombardmentDamagesAirfieldAndChargesConfusion(t *testing.T) {
	state := sandboxState(t)
	airfield := state.Airfields["af-b-sentry"]
	for _, unit := range state.Units {
		if FleetKey(unit) == "TG-A" {
			unit.Coord = airfield.Coord
		}
	}
	state.FleetStays = map[string]string{"TG-A": airfield.Coord}
	airfield.Coastal = 0
	airfield.HeavyAA, airfield.LightAA = 0, 0
	airfield.Strength = 1
	before := airfield.Strength
	beforeGround := len(sortedGroundAirIDs(state, airfield.ID))
	// 用固定种子（52）保证本场齐射至少命中 2 次，否则断言"没掉血"会是测试本身失效。
	state.RNGState = 52
	events := resolveShoreBombardment(&state)
	if len(events) == 0 {
		t.Fatal("岸轰应产生战报")
	}
	if airfield.Strength >= before {
		t.Fatalf("岸轰应减少机场生命值：%d -> %d", before, airfield.Strength)
	}
	if airfield.Strength >= 0 {
		t.Fatalf("岸轰应能持续把机场生命值打到负数：%d", airfield.Strength)
	}
	if airfield.Coastal != 0 {
		t.Fatalf("岸炮已清零，命中不该再落回岸炮：%d", airfield.Coastal)
	}
	if len(sortedGroundAirIDs(state, airfield.ID)) > beforeGround {
		t.Fatal("岸轰不应增加地面飞机")
	}
	if state.Units["a-bb-01"].Confusion < 4 {
		t.Fatalf("岸轰后舰队应获得 4 点混乱，实际 %d", state.Units["a-bb-01"].Confusion)
	}
}

// TestShoreBombardmentStopsAtAirfieldFloor 岸轰对跑道的伤害有下限 -5：战列舰 2 点伤害打在 -4 上只扣 1，
// 之后命中仍算命中、战报里不再虚报机场伤害。
func TestShoreBombardmentStopsAtAirfieldFloor(t *testing.T) {
	state := sandboxState(t)
	airfield := state.Airfields["af-b-sentry"]
	for _, unit := range state.Units {
		if FleetKey(unit) == "TG-A" {
			unit.Coord = airfield.Coord
		}
	}
	state.FleetStays = map[string]string{"TG-A": airfield.Coord}
	airfield.Coastal = 0
	airfield.HeavyAA, airfield.LightAA = 0, 0
	airfield.Strength = airfieldMinStrength + 1
	state.RNGState = 52
	events := resolveShoreBombardment(&state)
	if airfield.Strength != airfieldMinStrength {
		t.Fatalf("岸轰最多把机场打到 %d：实际 %d", airfieldMinStrength, airfield.Strength)
	}
	reported := false
	for _, event := range events {
		if event.Type != "shore_bombardment" || event.Audience != airfield.Faction {
			continue
		}
		reported = true
		if !strings.Contains(event.Text, "机场生命值-1") {
			t.Fatalf("实际只扣 1 点，防守方战报应写机场生命值-1：%s", event.Text)
		}
	}
	if !reported {
		t.Fatal("岸轰应产生战报")
	}

	// 第二轮齐射：清掉混乱让舰队再打一次，命中照常，但机场已到下限，不再掉血。
	for _, unit := range state.Units {
		if FleetKey(unit) == "TG-A" {
			unit.Confusion = 0
		}
	}
	state.RNGState = 52
	events = resolveShoreBombardment(&state)
	if airfield.Strength != airfieldMinStrength {
		t.Fatalf("已到下限的机场不应再掉血：实际 %d", airfield.Strength)
	}
	fired := false
	for _, event := range events {
		if event.Type == "shore_bombardment" && event.Audience == airfield.Faction {
			fired = true
			if !strings.Contains(event.Text, "机场生命值-0") || strings.Contains(event.Text, "命中0次") {
				t.Fatalf("第二轮应有命中但没有扣到血，防守方战报应写命中且机场生命值-0：%s", event.Text)
			}
		}
	}
	if !fired {
		t.Fatal("第二轮齐射应产生战报")
	}
}

// TestBombardTargetWeightsFollowRemainingPoints 落点按岸炮:跑道剩余点数加权摇一次，不是一炮同时结算多项。
func TestBombardTargetWeightsFollowRemainingPoints(t *testing.T) {
	airfield := &Airfield{Coastal: 8, Strength: 15, HeavyAA: 0, LightAA: 0}
	var rng uint64 = 20261127
	const draws = 20000
	coastal := 0
	for i := 0; i < draws; i++ {
		if airStrikeTargetRoll(&rng, airfield, 0) == airStrikeCoastal {
			coastal++
		}
	}
	want := 8.0 / 23.0
	if share := float64(coastal) / draws; share < want-0.02 || share > want+0.02 {
		t.Fatalf("命中落在岸炮的比例应约 %.3f（8/23），实际 %.3f", want, share)
	}
	airfield.Coastal = 0
	for i := 0; i < 200; i++ {
		if airStrikeTargetRoll(&rng, airfield, 0) == airStrikeCoastal {
			t.Fatal("岸炮清零后不该再有命中落在岸炮上")
		}
	}
	airfield.Coastal, airfield.Strength = 8, 0
	for i := 0; i < 200; i++ {
		if airStrikeTargetRoll(&rng, airfield, 0) != airStrikeCoastal {
			t.Fatal("跑道打空后不该再有命中落在跑道上")
		}
	}
	airfield.Strength = -20
	for i := 0; i < 200; i++ {
		if airStrikeTargetRoll(&rng, airfield, 0) != airStrikeCoastal {
			t.Fatal("跑道已是负数且岸炮仍在时，落点权重不能变成负数")
		}
	}
}

// TestBombardHitOnCoastalSparesRunway 落在岸炮的命中只削岸炮：跑道不掉血、驻机不被摧毁。
func TestBombardHitOnCoastalSparesRunway(t *testing.T) {
	state := sandboxState(t)
	airfield := state.Airfields["af-b-sentry"]
	for _, unit := range state.Units {
		if FleetKey(unit) == "TG-A" {
			unit.Coord = airfield.Coord
		}
	}
	state.FleetStays = map[string]string{"TG-A": airfield.Coord}
	// 跑道和防空已经打空：岸炮未清零前，落点全在岸炮上。
	airfield.Strength = 0
	airfield.Coastal = 1000
	airfield.HeavyAA, airfield.LightAA = 0, 0
	beforeCoastal := airfield.Coastal
	beforeGround := len(sortedGroundAirIDs(state, airfield.ID))
	state.RNGState = 7
	resolveShoreBombardment(&state)
	if airfield.Coastal >= beforeCoastal {
		t.Fatalf("齐射应削减岸炮：%d -> %d", beforeCoastal, airfield.Coastal)
	}
	if airfield.Strength != 0 {
		t.Fatalf("跑道已打空，命中不该再伤跑道：%d", airfield.Strength)
	}
	if got := len(sortedGroundAirIDs(state, airfield.ID)); got != beforeGround {
		t.Fatalf("打岸炮不该摧毁驻机：%d -> %d", beforeGround, got)
	}
}

func TestBombardmentCanClearHeavyAndLightAA(t *testing.T) {
	for _, heavy := range []bool{true, false} {
		state := sandboxState(t)
		airfield := state.Airfields["af-b-sentry"]
		for _, unit := range state.Units {
			if FleetKey(unit) == "TG-A" {
				unit.Coord = airfield.Coord
			}
		}
		state.FleetStays = map[string]string{"TG-A": airfield.Coord}
		state.ShoreSupplies = map[string]int{}
		state.RNGState = 52
		airfield.Strength = airfieldMinStrength
		airfield.Coastal = 0
		airfield.HeavyAA, airfield.LightAA = 0, 0
		label := "轻防空"
		if heavy {
			airfield.HeavyAA = 0.5
			label = "重防空"
		} else {
			airfield.LightAA = 0.5
		}
		events := resolveShoreBombardment(&state)
		if airfield.HeavyAA != 0 || airfield.LightAA != 0 {
			t.Fatalf("岸轰命中%s后应清零：heavy=%.1f light=%.1f", label, airfield.HeavyAA, airfield.LightAA)
		}
		found := false
		for _, event := range events {
			if event.Type == "shore_bombardment" && strings.Contains(event.Text, label+"-1") {
				found = true
			}
		}
		if !found {
			t.Fatalf("岸轰战报应记录%s损失：%+v", label, events)
		}
	}
}

// 岸轰不是每回合都开火：停满一回合后开始，每次齐射给舰队 4 点混乱，
// 混乱每回合 -1，清零后才会再次开火。
func TestShoreBombardmentStartsAfterOneTurnAndRepeats(t *testing.T) {
	state := sandboxState(t)
	airfield := state.Airfields["af-b-sentry"]
	for _, unit := range state.Units {
		if FleetKey(unit) != "TG-A" {
			continue
		}
		unit.Coord = airfield.Coord
		unit.Destination = ""
		unit.MoveCooldown = 0
		unit.Confusion = 0
	}
	state.FleetStays = map[string]string{}
	fire := func(events []EngineEvent) bool {
		for _, event := range events {
			if event.Type == "shore_bombardment" {
				return true
			}
		}
		return false
	}
	// 第一回合刚到位：只记录停留位置，不开火。
	if events := ResolveOrders(&state, nil); fire(events) {
		t.Fatal("舰队刚进入机场 hex 的当回合不应岸轰")
	}
	// 第二回合仍在原地：开始岸轰，并获得 4 点混乱。
	if events := ResolveOrders(&state, nil); !fire(events) {
		t.Fatal("停满一回合后应开始岸轰")
	}
	if got := FleetConfusion(state, "TG-A"); got < 4 {
		t.Fatalf("岸轰后舰队应有 4 点混乱，实际 %d", got)
	}
	// 接下来三回合混乱还没清零，不能连续开火。
	for i := 0; i < 3; i++ {
		if events := ResolveOrders(&state, nil); fire(events) {
			t.Fatalf("混乱未清零时不应再次岸轰（第 %d 回合）", i+1)
		}
	}
	// 第四回合混乱归零，重新开火。
	if events := ResolveOrders(&state, nil); !fire(events) {
		t.Fatal("混乱清零后应再次岸轰")
	}
}

// TestAirfieldSortieBudget 跑道作业上限：每条可用跑道每回合 12 次起降，只有起飞/降落占名额；
// 机场被空袭打断的整备会占用一次通行名额（规则书 258、218 行）。
func TestAirfieldSortieBudget(t *testing.T) {
	state := sandboxState(t)
	airfield := state.Airfields["af-a-lighthouse"]
	// 跑道上的算子要起飞才占名额：预算为负（机场刚被打断作业）时必须留在跑道待命。
	plane := &AirfieldAirUnit{AircraftState: AircraftState{ID: "fuel-1", Faction: "A", Kind: "recon", Model: "F6F-5P", Status: "ready",
		TaskID: "af-recon", TaskKind: "recon", Heading: "E", SectorWidth: 60, ReconRadius: 4, MaxRange: 16, RemainingRange: 16}, AirfieldID: airfield.ID,
	}
	state.GroundAir = map[string]*AirfieldAirUnit{"fuel-1": plane}
	airfield.OpsRemaining = -1
	events := AdvanceAirfields(&state)
	if plane.Status != "ready" {
		t.Fatalf("跑道作业已满时应顺延，实际状态 %s", plane.Status)
	}
	if !hasEvent(events, "airfield_congested") {
		t.Fatal("起飞顺延应留一条跑道作业已满的战报")
	}
	// 每回合开始会按可用跑道重置名额：有空闲名额的下一回合就能起飞。
	airfield.OpsRemaining = 1
	AdvanceAirfields(&state)
	if plane.Status != "recon" {
		t.Fatalf("跑道有空闲作业名额时应起飞，实际状态 %s", plane.Status)
	}
	if want := RunwaysAvailable(airfield.Strength, airfield.Runways)*runwaySortiesPerTurn - 1; airfield.OpsRemaining != want {
		t.Fatalf("起飞应消耗一次跑道作业名额：剩余 %d，期望 %d", airfield.OpsRemaining, want)
	}
	// 打断整备只退回机库，不发生实际起飞，因此不消耗通行名额。
	airfield.RunwayOperations = nil
	airfield.OpsRemaining = 1
	plane.Status = "deck"
	interruptAirfieldOperations(&state, airfield)
	if airfield.OpsRemaining != 1 || plane.Status != "hangar" {
		t.Fatalf("受袭打断应退回机库且保留通行名额：ops=%d status=%s", airfield.OpsRemaining, plane.Status)
	}
}

// TestNightLandingOnCarrierIsRisky 夜航：夜间降落航母每个算子额外 70% 摔毁判定。
func TestNightLandingOnCarrierIsRisky(t *testing.T) {
	destroyed := 0
	for seed := uint64(1); seed <= 40; seed++ {
		state := sandboxState(t)
		state.Night = true
		aircraft := &AirUnit{AircraftState: AircraftState{ID: "night-land", Faction: "A", Kind: "dive_bomber", Model: "SB2C", Status: "cap",
			Strength: 2, RemainingRange: 6, MaxRange: 12, Returning: true, Coord: "0602"}, CarrierID: "a2-cv-01",
		}
		state.Aircraft = map[string]*AirUnit{aircraft.ID: aircraft}
		state.Units["a2-cv-01"].Deck.Operation = ""
		state.RNGState = seed
		advanceAircraftReturn(&state, aircraft)
		if state.RNGState != seed || aircraft.Status != "recovery" || !aircraft.LandingWait {
			t.Fatal("抵达舰队上空时只应入队，不应提前判夜间着舰事故")
		}
		advanceAircraftReturn(&state, aircraft)
		if _, still := state.Aircraft[aircraft.ID]; !still {
			destroyed++
		}
	}
	if destroyed < 15 || destroyed > 35 {
		t.Fatalf("夜间降落航母的摔毁比例应接近 70%%：40 次中 %d 次被摧毁", destroyed)
	}
}

// TestDayLandingOnCarrierIsSafe 白天同条件不应摔毁。
func TestDayLandingOnCarrierIsSafe(t *testing.T) {
	for seed := uint64(1); seed <= 20; seed++ {
		state := sandboxState(t)
		aircraft := &AirUnit{AircraftState: AircraftState{ID: "day-land", Faction: "A", Kind: "dive_bomber", Model: "SB2C", Status: "cap",
			Strength: 2, RemainingRange: 6, MaxRange: 12, Returning: true, Coord: "0602"}, CarrierID: "a2-cv-01",
		}
		state.Aircraft = map[string]*AirUnit{aircraft.ID: aircraft}
		state.Units["a2-cv-01"].Deck.Operation = ""
		state.RNGState = seed
		advanceAircraftReturn(&state, aircraft)
		advanceAircraftReturn(&state, aircraft)
		if _, still := state.Aircraft[aircraft.ID]; !still {
			t.Fatalf("白天实际降落不应摔毁（seed=%d）", seed)
		}
	}
}

// 回归：舰队在敌方机场卸完货后再岸轰，不能把自己投送的滩头物资当成敌方物资打掉。
// 规则书 520 行只允许摧毁"敌方投送"的滩头物资；旧实现按炮击方自己的阵营查库存，
// 于是日军在莫尔兹比卸下的 6 点货被自己一轮齐射清空。
func TestShoreBombardmentDoesNotDestroyOwnSupplies(t *testing.T) {
	state := sandboxState(t)
	airfield := state.Airfields["af-b-sentry"]
	for _, unit := range state.Units {
		if FleetKey(unit) == "TG-A" {
			unit.Coord = airfield.Coord
			unit.Confusion = 0
		}
	}
	state.FleetStays = map[string]string{"TG-A": airfield.Coord}
	key := "A|" + airfield.Coord
	state.ShoreSupplies = map[string]int{key: 6}
	state.RNGState = 52
	resolveShoreBombardment(&state)
	if got := state.ShoreSupplies[key]; got != 6 {
		t.Fatalf("岸轰摧毁了自己投送的滩头物资：期望 6，实际 %d", got)
	}
}

// 清滩：敌人在自家机场卸下滩头物资，守方舰队可以岸轰滩头清掉它们，
// 而且这一轮只打物资，不会炸自己的跑道和岸炮。
func TestShoreBombardmentClearsEnemySuppliesOnOwnAirfield(t *testing.T) {
	state := sandboxState(t)
	port := state.Airfields["af-a-lighthouse"]
	for _, unit := range state.Units {
		if FleetKey(unit) == "TG-A" {
			unit.Coord = port.Coord
			unit.Confusion = 0
		}
	}
	state.FleetStays = map[string]string{"TG-A": port.Coord}
	key := "B|" + port.Coord
	state.ShoreSupplies = map[string]int{key: 6}
	state.RNGState = 52
	strength := port.Strength
	resolveShoreBombardment(&state)
	if got := state.ShoreSupplies[key]; got >= 6 {
		t.Fatalf("守方岸轰应清掉敌方滩头物资：期望 <6，实际 %d", got)
	}
	if port.Strength != strength {
		t.Fatalf("清滩不应损坏自家机场：%d -> %d", strength, port.Strength)
	}
}
