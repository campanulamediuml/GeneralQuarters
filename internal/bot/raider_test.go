package bot

import (
	"sort"
	"testing"

	"generalquarters/internal/game"
)

func raiderShip(id, shipType, coord string, salvos int) game.Unit {
	return game.Unit{ID: id, Type: shipType, FleetID: "TG5", Faction: "B", Coord: coord, Strength: 4, MaxStrength: 4, Card: game.ShipCard{TorpedoSalvos: salvos, MoveCycle: []int{2}}}
}

func addSurfaceForce(snapshot *Snapshot, coord string) game.FleetGroup {
	members := []game.Unit{
		{ID: "bb", Type: "BB", FleetID: "TG5", Faction: "B", Coord: coord, Strength: 6, MaxStrength: 6, Card: game.ShipCard{MoveCycle: []int{3}}},
		raiderShip("ca", "CA", coord, 4),
		raiderShip("cl", "CL", coord, 2),
		raiderShip("dd", "DD", coord, 4),
	}
	fleet := game.FleetGroup{ID: "bb", FleetID: "TG5", FleetName: "第一游击部队", Faction: "B", Coord: coord, MoveKnots: 23, Members: members}
	snapshot.Fleets = append(snapshot.Fleets, fleet)
	return fleet
}

// splitRaider 把水面主队换成拆完以后的编成：主队只剩战列舰，巡洋舰和驱逐舰在分队里。
func splitRaider(snapshot *Snapshot, fleet game.FleetGroup, mainCoord, raiderCoord string, salvos int) (game.FleetGroup, game.FleetGroup) {
	snapshot.Fleets = snapshot.Fleets[:len(snapshot.Fleets)-1]
	main := game.FleetGroup{ID: "bb", FleetID: "TG5", FleetName: "第一游击部队", Faction: "B", Coord: mainCoord, MoveKnots: 23,
		Members: []game.Unit{{ID: "bb", Type: "BB", FleetID: "TG5", Faction: "B", Coord: mainCoord, Strength: 6, MaxStrength: 6, Card: game.ShipCard{MoveCycle: []int{3}}}}}
	raider := game.FleetGroup{ID: "ca", FleetID: "TG5-s1", FleetName: "第一游击部队分队", Faction: "B", Coord: raiderCoord, MoveKnots: 31,
		Members: []game.Unit{raiderShip("ca", "CA", raiderCoord, salvos), raiderShip("cl", "CL", raiderCoord, salvos), raiderShip("dd", "DD", raiderCoord, salvos)}}
	for index := range raider.Members {
		raider.Members[index].FleetID = "TG5-s1"
	}
	snapshot.Fleets = append(snapshot.Fleets, main, raider)
	return main, raider
}

func addRaiderContact(snapshot *Snapshot, id, coord string, level int, members ...game.Unit) game.FleetGroup {
	for index := range members {
		members[index].FleetID, members[index].Faction, members[index].Coord = id, "A", coord
	}
	fleet := game.FleetGroup{ID: id + "-1", FleetID: id, Faction: "A", Coord: coord, ContactLevel: level, Count: len(members), Members: members}
	for _, member := range members {
		switch member.Type {
		case "CV", "CVL", "CVE":
			fleet.ContactCapitals = append(fleet.ContactCapitals, "carrier")
		case "BB":
			fleet.ContactCapitals = append(fleet.ContactCapitals, "battleship")
		}
	}
	snapshot.Fleets = append(snapshot.Fleets, fleet)
	return fleet
}

func contactShips(shipType string, count int) []game.Unit {
	units := make([]game.Unit, 0, count)
	for index := 0; index < count; index++ {
		units = append(units, game.Unit{ID: string(rune('a' + index)), Type: shipType})
	}
	return units
}

// raiderOrders 跑一遍机动规划，只留下雷击队（首舰 ca）的命令。
func raiderOrders(t *testing.T, strategy *HeuristicStrategy, snapshot *Snapshot, memory *Memory) []game.Order {
	t.Helper()
	orders := []game.Order{}
	for _, order := range strategy.planMovement(snapshot, memory) {
		if order.UnitID == "ca" {
			orders = append(orders, order)
		}
	}
	return orders
}

func TestTorpedoSquadronSplitsOffCruisersAndDestroyersAtNightfall(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	snapshot.Clock = &Clock{Time: "15:40", LaunchStart: "05:30", TurnMinutes: 20, NightInTurns: 12, ServiceOpen: true, LaunchOpen: true}
	addSurfaceForce(snapshot, "3357")
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	for _, order := range strategy.planMovement(snapshot, memory) {
		if order.Type == "SPLIT_FLEET" {
			t.Fatalf("16:00 前水面主队应保持完整：%+v", order)
		}
	}

	snapshot.Clock.Time = "16:00"
	orders := strategy.planMovement(snapshot, memory)
	split := ordersOfType(orders, "SPLIT_FLEET")
	if len(split) != 1 || split[0].UnitID != "bb" {
		t.Fatalf("入夜窗口开始时应从栗田队拆出雷击队：%+v", orders)
	}
	got := append([]string(nil), split[0].SplitIDs...)
	sort.Strings(got)
	if len(got) != 3 || got[0] != "ca" || got[1] != "cl" || got[2] != "dd" {
		t.Fatalf("只应拆出巡洋舰和驱逐舰，战列舰留给主队：%v", got)
	}
	// 拆分立即生效，当回合不再给主队下航行命令，免得命令落到正要分出去的船上。
	for _, order := range orders {
		if order.Type == "SET_AUTO_NAV" && order.UnitID == "bb" {
			t.Fatalf("拆分当回合不应给主队下航行命令：%+v", order)
		}
	}

	// 拆完以后不重复拆；鱼雷打光、主队只剩巡洋舰时也不该再把主队拆空。
	snapshot.Fleets[0].Members = append([]game.Unit{}, snapshot.Fleets[0].Members[0])
	snapshot.Fleets = append(snapshot.Fleets, game.FleetGroup{ID: "ca", FleetID: "TG5-s1", Faction: "B", Coord: "3357", MoveKnots: 31,
		Members: []game.Unit{raiderShip("ca", "CA", "3357", 0), raiderShip("dd", "DD", "3357", 0)}})
	for index := range snapshot.Fleets[1].Members {
		snapshot.Fleets[1].Members[index].FleetID = "TG5-s1"
	}
	if orders := strategy.planMovement(snapshot, memory); len(ordersOfType(orders, "SPLIT_FLEET")) != 0 {
		t.Fatalf("已有雷击队时不应再拆：%+v", orders)
	}
	snapshot.Fleets = snapshot.Fleets[:1]
	snapshot.Fleets[0].Members = []game.Unit{raiderShip("ca", "CA", "3357", 4), raiderShip("dd", "DD", "3357", 4)}
	snapshot.Fleets[0].ID = "ca"
	if orders, _ := strategy.planTorpedoSquadronSplit(snapshot); len(orders) != 0 {
		t.Fatalf("拆分不该把主队拆空：%+v", orders)
	}
	snapshot.Fleets[0].Members[0].Card.TorpedoSalvos, snapshot.Fleets[0].Members[1].Card.TorpedoSalvos = 0, 0
	snapshot.Fleets[0].Members = append(snapshot.Fleets[0].Members, game.Unit{ID: "bb", Type: "BB", FleetID: "TG5", Faction: "B", Coord: "3357"})
	if orders, _ := strategy.planTorpedoSquadronSplit(snapshot); len(orders) != 0 {
		t.Fatalf("没有鱼雷的船不该拆成雷击队：%+v", orders)
	}
}

func TestTorpedoRunChargesVisibleTargetThenStepsOut(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	addSurfaceForce(snapshot, "3357")
	_, raider := splitRaider(snapshot, game.FleetGroup{}, "3357", "2030", 4)
	target := addRaiderContact(snapshot, "CVE1", "2032", 3, append(contactShips("CVE", 4), contactShips("DD", 6)...)...)
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	orders := raiderOrders(t, strategy, snapshot, memory)
	if len(orders) != 1 || orders[0].Coord != "2032" || orders[0].Engagement != "aggressive" {
		t.Fatalf("雷击队应逢敌必战地冲进护航航母群所在格：%+v", orders)
	}
	if intent := memory.Movements["TG5-s1"]; intent.Kind != "torpedo_run" || intent.TargetFleetID != "CVE1" {
		t.Fatalf("机动意图应为进退突袭：%+v", intent)
	}

	// 同格打完一轮：退到相邻一格，等冷却结束再冲回来。
	raider.Coord = "2032"
	for index := range raider.Members {
		raider.Members[index].Coord = "2032"
	}
	snapshot.Fleets[len(snapshot.Fleets)-2] = raider
	memory = &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	orders = raiderOrders(t, strategy, snapshot, memory)
	if len(orders) != 1 || orders[0].Coord == "2032" || game.Distance(orders[0].Coord, "2032") != 1 {
		t.Fatalf("同格交战后应退到相邻一格重新组织突袭：%+v", orders)
	}
	retreat := orders[0].Coord
	raider.Coord = retreat
	for index := range raider.Members {
		raider.Members[index].Coord = retreat
	}
	snapshot.Fleets[len(snapshot.Fleets)-2] = raider
	memory = &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	orders = raiderOrders(t, strategy, snapshot, memory)
	if len(orders) != 1 || orders[0].Coord != target.Coord {
		t.Fatalf("退出以后应再次冲回目标所在格：%+v", orders)
	}
}

func TestTorpedoRunSkipsFleetsItCannotFight(t *testing.T) {
	tests := []struct {
		name    string
		contact game.FleetGroup
	}{
		{name: "battleships", contact: game.FleetGroup{FleetID: "TF52", Coord: "2031", ContactLevel: 3, ContactCapitals: []string{"battleship"}, Members: contactShips("DD", 4)}},
		{name: "battleship type only", contact: game.FleetGroup{FleetID: "TF52", Coord: "2031", ContactLevel: 3, Members: append(contactShips("BB", 2), contactShips("DD", 4)...)}},
		{name: "too many escorts", contact: game.FleetGroup{FleetID: "CVE1", Coord: "2031", ContactLevel: 3, ContactCapitals: []string{"carrier"}, Members: append(contactShips("CVE", 4), contactShips("DD", 8)...)}},
		{name: "faster enemy", contact: game.FleetGroup{FleetID: "DD", Coord: "2031", ContactLevel: 4, MoveKnots: 37, Members: contactShips("DD", 4)}},
		{name: "out of range", contact: game.FleetGroup{FleetID: "CVE1", Coord: "2038", ContactLevel: 3, ContactCapitals: []string{"carrier"}, Members: contactShips("DD", 4)}},
		{name: "stale contact", contact: game.FleetGroup{FleetID: "CVE1", Coord: "2031", ContactLevel: 3, ContactStaleTurns: 3, ContactCapitals: []string{"carrier"}, Members: contactShips("DD", 4)}},
		{name: "level one", contact: game.FleetGroup{FleetID: "CVE1", Coord: "2031", ContactLevel: 1, Members: contactShips("DD", 4)}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			strategy := marianasStrategy(t)
			snapshot := marianasSnapshot()
			addSurfaceForce(snapshot, "3357")
			_, raider := splitRaider(snapshot, game.FleetGroup{}, "3357", "2030", 4)
			contact := test.contact
			contact.Faction = "A"
			snapshot.Fleets = append(snapshot.Fleets, contact)
			if _, ok := strategy.torpedoRunTarget(snapshot, &Memory{}, raider, MovementIntent{}); ok {
				t.Fatalf("不该把这支敌舰队当作突袭目标：%+v", contact)
			}
		})
	}
}

func TestTorpedoRunPrefersTransportsAndStopsWithoutTorpedoes(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	addSurfaceForce(snapshot, "3357")
	_, raider := splitRaider(snapshot, game.FleetGroup{}, "3357", "2030", 4)
	addRaiderContact(snapshot, "CVE1", "2031", 3, append(contactShips("CVE", 4), contactShips("DD", 6)...)...)
	transport := addRaiderContact(snapshot, "TRN1", "2033", 3, append(contactShips("TRS", 8), contactShips("DD", 4)...)...)
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	orders := raiderOrders(t, strategy, snapshot, memory)
	if len(orders) != 1 || orders[0].Coord != transport.Coord {
		t.Fatalf("运输队应优先于护航航母群：%+v", orders)
	}

	// 鱼雷打光：不再进退，回到水面部队的夜间打法，仍然冲运输队。
	for index := range raider.Members {
		raider.Members[index].Card.TorpedoSalvos = 0
	}
	snapshot.Fleets[1] = raider
	if _, ok := strategy.torpedoRunTarget(snapshot, &Memory{}, raider, MovementIntent{}); ok {
		t.Fatal("没有鱼雷就没有突袭可刷")
	}
	memory = &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	raiderOrders(t, strategy, snapshot, memory)
	intent := memory.Movements["TG5-s1"]
	if intent.Kind == "torpedo_run" || intent.RouteGoal != transport.Coord && intent.Destination != transport.Coord {
		t.Fatalf("鱼雷打光后应转为普通的夜间突滩：%+v", intent)
	}
}

func TestTorpedoSquadronRegroupsWithMainBodyByDay(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	snapshot.Clock = &Clock{Time: "10:00", LaunchStart: "05:30", TurnMinutes: 20, NightInTurns: 30, ServiceOpen: true, LaunchOpen: true}
	addSurfaceForce(snapshot, "3357")
	main, raider := splitRaider(snapshot, game.FleetGroup{}, "3357", "3245", 4)
	addRaiderContact(snapshot, "TRN1", "3246", 3, contactShips("TRS", 8)...)
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	orders := raiderOrders(t, strategy, snapshot, memory)
	if len(orders) != 1 || orders[0].Engagement == "aggressive" {
		t.Fatalf("白天雷击队不应主动求战：%+v", orders)
	}
	if game.Distance(orders[0].Coord, main.Coord) >= game.Distance(raider.Coord, main.Coord) {
		t.Fatalf("白天应向水面主队靠拢：%s → %s（主队 %s）", raider.Coord, orders[0].Coord, main.Coord)
	}
	if intent := memory.Movements["TG5-s1"]; intent.Kind == "torpedo_run" {
		t.Fatalf("白天不应执行进退突袭：%+v", intent)
	}
}

func TestTorpedoSquadronWithdrawsBeforeDawn(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	snapshot.Clock = &Clock{Time: "03:40", Night: true, LaunchStart: "05:30", TurnMinutes: 20, NightInTurns: 0}
	addSurfaceForce(snapshot, "3357")
	_, _ = splitRaider(snapshot, game.FleetGroup{}, "3357", "2764", 4)
	addRaiderContact(snapshot, "TRN1", "2763", 3, contactShips("TRS", 8)...)
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	raiderOrders(t, strategy, snapshot, memory)
	if intent := memory.Movements["TG5-s1"]; intent.Kind != "torpedo_run" {
		t.Fatalf("天亮前赶得到目标就应打完这一轮再走：%+v", intent)
	}

	// 只剩三回合，冲不进去了：中断突袭撤离。
	snapshot.Clock.Time = "04:40"
	memory = &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	raiderOrders(t, strategy, snapshot, memory)
	if intent := memory.Movements["TG5-s1"]; intent.Kind != "dawn_withdraw" {
		t.Fatalf("天亮前赶不到目标时应中断突袭撤离：%+v", intent)
	}

	// 目标还在四格外：同样来不及。
	snapshot.Clock.Time = "03:40"
	snapshot.Fleets[len(snapshot.Fleets)-1].Coord = "2760"
	memory = &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	raiderOrders(t, strategy, snapshot, memory)
	if intent := memory.Movements["TG5-s1"]; intent.Kind != "dawn_withdraw" {
		t.Fatalf("远处目标天亮前赶不到时应撤离：%+v", intent)
	}
	snapshot.Fleets[len(snapshot.Fleets)-1].Coord = "2763"

	snapshot.Clock.Time = "01:00"
	memory = &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	raiderOrders(t, strategy, snapshot, memory)
	if intent := memory.Movements["TG5-s1"]; intent.Kind != "torpedo_run" {
		t.Fatalf("距天亮尚早时应继续突袭：%+v", intent)
	}
}

// 运输队停在岸上机场格里卸货：这种格子通用可达性当成不可通行，雷击队必须照样冲得进去。
func TestTorpedoRunReachesTransportsOnShoreAirfield(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	snapshot.Map.Cells = []game.MapCell{{Coord: "2032", Terrain: "island"}}
	snapshot.Airfields = []game.Airfield{{ID: "guam", Faction: "A", Coord: "2032", Type: game.AirfieldLarge, Runways: 4}}
	addSurfaceForce(snapshot, "3357")
	splitRaider(snapshot, game.FleetGroup{}, "3357", "2030", 4)
	addRaiderContact(snapshot, "TRN3", "2032", 3, append(contactShips("TRS", 8), contactShips("DD", 4)...)...)
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	orders := raiderOrders(t, strategy, snapshot, memory)
	if len(orders) != 1 || orders[0].Coord != "2032" || orders[0].Engagement != "aggressive" {
		t.Fatalf("停在机场格里的运输队也应成为突袭目标：%+v", orders)
	}
}

func TestTorpedoSquadronKeepsAwayFromBattleshipFleets(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	addSurfaceForce(snapshot, "3357")
	_, raider := splitRaider(snapshot, game.FleetGroup{}, "3357", "2030", 4)
	line := addRaiderContact(snapshot, "TF52", "2032", 3, append(contactShips("BB", 7), contactShips("DD", 12)...)...)
	transport := addRaiderContact(snapshot, "TRN1", "2035", 3, append(contactShips("TRS", 8), contactShips("DD", 4)...)...)
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	orders := raiderOrders(t, strategy, snapshot, memory)
	if intent := memory.Movements["TG5-s1"]; intent.Kind != "night_withdraw" || len(orders) != 1 {
		t.Fatalf("战列舰大队进到 2 hex 内应先拉开距离：%+v / %+v", intent, orders)
	}
	if game.Distance(orders[0].Coord, line.Coord) <= game.Distance(raider.Coord, line.Coord) {
		t.Fatalf("脱离目的地应远离战列舰大队：%s", orders[0].Coord)
	}

	// 战列舰大队退到 3 格外：运输队可以打。
	line.Coord = "2033"
	for index := range line.Members {
		line.Members[index].Coord = "2033"
	}
	snapshot.Fleets[len(snapshot.Fleets)-2] = line
	memory = &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	orders = raiderOrders(t, strategy, snapshot, memory)
	if len(orders) != 1 || orders[0].Coord != transport.Coord || orders[0].Engagement != "aggressive" {
		t.Fatalf("战列舰大队拉开后应恢复对运输队的突袭：%+v", orders)
	}

	// 战列舰大队就停在运输队那一格：冲进去等于同时和它开战，这个目标作废。
	for _, hex := range []string{"2034", "2035"} {
		line.Coord = hex
		for index := range line.Members {
			line.Members[index].Coord = hex
		}
		snapshot.Fleets[len(snapshot.Fleets)-2] = line
		if target, ok := strategy.torpedoRunTarget(snapshot, &Memory{}, raider, MovementIntent{}); hex == "2035" && ok {
			t.Fatalf("和战列舰大队同格的运输队不该成为突袭目标：%+v", target)
		}
	}

	// 已经和目标同格、战列舰大队在 2 格内：照常退出来重整，而不是留在原地对轰。
	line.Coord = "2033"
	for index := range line.Members {
		line.Members[index].Coord = "2033"
	}
	snapshot.Fleets[len(snapshot.Fleets)-2] = line
	for index := range raider.Members {
		raider.Members[index].Coord = transport.Coord
	}
	raider.Coord = transport.Coord
	snapshot.Fleets[1] = raider
	memory = &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	orders = raiderOrders(t, strategy, snapshot, memory)
	if intent := memory.Movements["TG5-s1"]; intent.Kind != "torpedo_run" || len(orders) != 1 || orders[0].Coord == raider.Coord {
		t.Fatalf("与目标同格时应照常退到相邻一格：%+v / %+v", intent, orders)
	}
}

// 情报 2 级只知道"那里有一支敌舰队"，已经够发起突击。
func TestTorpedoRunLaunchesOnSecondLevelIntel(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	addSurfaceForce(snapshot, "3357")
	splitRaider(snapshot, game.FleetGroup{}, "3357", "2030", 4)
	// 2 级情报的投影只有一个占位算子，没有舰种。
	addRaiderContact(snapshot, "TRN3", "2033", 2, game.Unit{ID: "contact-TRN3-marker", Type: ""})
	snapshot.Fleets[len(snapshot.Fleets)-1].ContactSize, snapshot.Fleets[len(snapshot.Fleets)-1].Count = "large", 20
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	orders := raiderOrders(t, strategy, snapshot, memory)
	if len(orders) != 1 || orders[0].Coord != "2033" || orders[0].Engagement != "aggressive" {
		t.Fatalf("情报 2 级就应发起突袭：%+v", orders)
	}

	// 降到 1 级就不打了。
	snapshot.Fleets[len(snapshot.Fleets)-1].ContactLevel = 1
	if target, ok := strategy.torpedoRunTarget(snapshot, memory, snapshot.Fleets[1], MovementIntent{}); ok {
		t.Fatalf("情报 1 级不该发起突袭：%+v", target)
	}

	// 之前认出是战列舰大队的，掉回 2 级也照样躲。
	addRaiderContact(snapshot, "TF52", "2031", 2, game.Unit{ID: "contact-TF52-marker", Type: ""})
	memory.Contacts["TF52"] = ContactMemory{FleetID: "TF52", Coord: "2031", ContactLevel: 2, LastSeenTurn: snapshot.Turn, ContactCapitals: []string{"battleship"}}
	if !battleshipFleetNear(snapshot, memory, "2030", torpedoRunStandoff) {
		t.Fatal("凭接触记忆也应认出 2 格内的战列舰大队")
	}
	if intent := strategy.newTorpedoSquadronIntent(snapshot, memory, snapshot.Fleets[1], 0, MovementIntent{}); intent.Kind != "night_withdraw" {
		t.Fatalf("对 2 级情报的战列舰大队也应脱离：%+v", intent)
	}
}

// 运输队的情报旧了两三回合时，正在追它的雷击队不该掉头就走；没在追的舰队仍旧只认新鲜情报。
func TestTorpedoRunKeepsPursuingThroughStaleIntel(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	addSurfaceForce(snapshot, "3357")
	_, raider := splitRaider(snapshot, game.FleetGroup{}, "3357", "2030", 4)
	transport := addRaiderContact(snapshot, "TRN1", "2034", 3, append(contactShips("TRS", 8), contactShips("DD", 4)...)...)
	transport.ContactStaleTurns = 2
	snapshot.Fleets[len(snapshot.Fleets)-1] = transport
	if _, ok := strategy.torpedoRunTarget(snapshot, &Memory{}, raider, MovementIntent{}); ok {
		t.Fatal("情报过期 2 回合的舰队不该成为新目标")
	}
	pursuit := MovementIntent{Kind: movementTorpedoRun, TargetFleetID: "TRN1", Destination: "2034"}
	if target, ok := strategy.torpedoRunTarget(snapshot, &Memory{}, raider, pursuit); !ok || target.FleetID != "TRN1" {
		t.Fatalf("已经在追的目标情报旧几回合也应继续追：%+v %v", target, ok)
	}
	transport.ContactStaleTurns = torpedoRunPursuitStale + 1
	snapshot.Fleets[len(snapshot.Fleets)-1] = transport
	if _, ok := strategy.torpedoRunTarget(snapshot, &Memory{}, raider, pursuit); ok {
		t.Fatal("情报过期太久就该放弃")
	}
}

func TestTorpedoSquadronAnchorFallsBackToSurfaceArea(t *testing.T) {
	strategy := marianasStrategy(t)
	snapshot := marianasSnapshot()
	addSurfaceForce(snapshot, "3357")
	_, raider := splitRaider(snapshot, game.FleetGroup{}, "3357", "2030", 4)
	if anchor := strategy.torpedoSquadronAnchor(snapshot, raider); anchor != "3357" {
		t.Fatalf("主队还在时应以主队为锚点：%s", anchor)
	}
	snapshot.Fleets = snapshot.Fleets[1:]
	if anchor := strategy.torpedoSquadronAnchor(snapshot, raider); anchor != "3357" {
		t.Fatalf("主队打光后应回到水面部队的待机海域：%s", anchor)
	}
	memory := &Memory{Contacts: map[string]ContactMemory{}, Movements: map[string]MovementIntent{}}
	intent := strategy.newSurfaceWithdrawIntent(snapshot, memory, raider, MovementIntent{}, movementNightWithdraw)
	if intent.Destination == "" || intent.Destination == raider.Coord {
		t.Fatalf("没有主队时也应给出撤离目的地：%+v", intent)
	}
	if game.Distance(intent.Destination, "3357") >= game.Distance(raider.Coord, "3357") {
		t.Fatalf("撤离应朝待机海域方向：%s → %s", raider.Coord, intent.Destination)
	}
}

func TestMarianasJapanKeepsBattleshipsOutOfTorpedoSquadron(t *testing.T) {
	if torpedoSquadronFleet(game.FleetGroup{Members: []game.Unit{{Type: "CA"}, {Type: "BB"}}}) {
		t.Fatal("带战列舰的舰队不是雷击队")
	}
	if torpedoSquadronFleet(game.FleetGroup{Members: []game.Unit{{Type: "DD"}, {Type: "TRS"}}}) {
		t.Fatal("带运输船的舰队不是雷击队")
	}
	if !torpedoSquadronFleet(game.FleetGroup{Members: []game.Unit{{Type: "CA"}, {Type: "CL"}, {Type: "DD"}}}) {
		t.Fatal("巡洋舰和驱逐舰编队应是雷击队")
	}
}
