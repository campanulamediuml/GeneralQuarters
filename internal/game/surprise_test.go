package game

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

// 先手与突袭：
//   - 同格每支舰队每回合都投先手骰，决定炮击顺序；
//   - 只有本回合开进这个 hex 的舰队能突袭，对象是点数最低的敌军舰队；
//   - 突袭没有冷却，停留不动的回合不判突袭，只是按先手点数轮流炮击。

func surpriseState(seed uint64, moved bool) *State {
	units := map[string]*Unit{
		"a1": {ID: "a1", FleetID: "af", FleetName: "美军分队", Name: "美军重巡", Type: "CA", Faction: "A", Coord: "0101",
			Strength: 6, MaxStrength: 6,
			Card: ShipCard{Gunnery: 8, DamageControl: 6, SpeedClass: "normal", MoveCycle: []int{3}}},
		"b1": {ID: "b1", FleetID: "bf", FleetName: "日军雷击队", Name: "日军驱逐", Type: "DD", Faction: "B", Coord: "0101",
			Strength: 2, MaxStrength: 2, Moved: moved,
			Card: ShipCard{Gunnery: 3, DamageControl: 3, SpeedClass: "fast", MoveCycle: []int{2}, TorpedoSalvos: 3}},
	}
	return &State{
		RNGState:      seed,
		Map:           MapDefinition{Rows: 2, Cols: 2},
		Contacts:      map[string]map[string]*FleetContact{},
		Doctrines:     map[string]string{"A": "us", "B": "japan"},
		FleetSessions: map[string]int{},
		Year:          1942,
		Night:         true,
		Units:         units,
	}
}

// 双方刚碰上时谁都可能突袭，站着没动的一方也算；
// 这个 hex 上一回合已经在炮战，之后没人开进来的回合不判突袭、不出鱼雷。
func TestSurpriseOnFirstContactButNotInOngoingBattle(t *testing.T) {
	first := 0
	for seed := uint64(1); seed <= 200; seed++ {
		state := surpriseState(seed, false)
		// 两艘都够耐打，保证第二回合双方还在同一个 hex 里对峙。
		state.Units["a1"].Strength, state.Units["a1"].MaxStrength = 40, 40
		state.Units["b1"].Strength, state.Units["b1"].MaxStrength = 40, 40
		if hasEvent(resolveContacts(state), "surprise") {
			first++
		}
		if !state.SurfaceBattles["0101"] {
			t.Fatal("打过炮战的 hex 要记下来，下一回合才知道这是已在进行的炮战")
		}
		// 第一轮就可能由鱼雷或其他致命损伤击沉舰船，对峙不起来的种子不用来核对第二回合。
		if state.Units["a1"] == nil || state.Units["b1"] == nil {
			continue
		}
		// 第二回合：双方贴着打、谁也没动。
		events := resolveContacts(state)
		if hasEvent(events, "surprise") || hasEvent(events, "torpedo_volley") {
			t.Fatalf("已在进行的炮战里没人开进来，不该突袭也不该出鱼雷：%v", events)
		}
		if !hasEvent(events, "initiative_rolls") {
			t.Fatal("停留不动的回合也要投先手骰决定炮击顺序")
		}
		if !hasEvent(events, "gunnery_volley") {
			t.Fatal("停留不动的回合仍然要打炮战")
		}
	}
	if first == 0 {
		t.Fatal("双方刚碰上的第一轮，没动的一方也该能突袭")
	}
}

// 雷击队开进交战 hex：点数压过对方就突袭，对象是那支敌军舰队。
func TestMovingFleetCanSurprise(t *testing.T) {
	surprises := 0
	for seed := uint64(1); seed <= 200; seed++ {
		for _, event := range resolveContacts(surpriseState(seed, true)) {
			if event.Type == "surprise" {
				surprises++
				if event.Text != "日军雷击队取得突袭优势，向美军分队齐射鱼雷" {
					t.Fatalf("突袭战报不对：%s", event.Text)
				}
			}
			if event.Type == "torpedo_volley" && !strings.Contains(event.Text, "向美军重巡齐射") {
				t.Fatalf("突袭鱼雷只该射向被突袭的舰队：%s", event.Text)
			}
		}
	}
	if surprises == 0 {
		t.Fatal("1942 年夜间雷击队这批种子下应该判得出突袭")
	}
}

// 突袭没有冷却：同一支部队下一次开进交战 hex 照样能再突袭。
func TestSurpriseHasNoCooldown(t *testing.T) {
	for seed := uint64(1); seed <= 200; seed++ {
		if !hasEvent(resolveContacts(surpriseState(seed, true)), "surprise") {
			continue
		}
		if !hasEvent(resolveContacts(surpriseState(seed, true)), "surprise") {
			t.Fatal("突袭不该有冷却：同样的接战第二次也应该能突袭")
		}
		return
	}
	t.Fatal("200 个种子里没有一个判出突袭")
}

var initiativeScore = regexp.MustCompile(`([^：，=]+)=(-?\d+)（`)

// scoresOfType 从指定类型的判定战报里取出每支舰队的点数。
func scoresOfType(t *testing.T, events []EngineEvent, eventType string) map[string]int {
	t.Helper()
	for _, event := range events {
		if event.Type != eventType {
			continue
		}
		scores := map[string]int{}
		for _, match := range initiativeScore.FindAllStringSubmatch(event.Text, -1) {
			scores[match[1]] = atoi(t, match[2])
		}
		return scores
	}
	t.Fatalf("没有 %s 判定战报：%v", eventType, events)
	return nil
}

// scoresOf 从炮战先手判定战报里取出每支舰队的点数。
func scoresOf(t *testing.T, events []EngineEvent) map[string]int {
	t.Helper()
	return scoresOfType(t, events, "initiative_rolls")
}

func atoi(t *testing.T, text string) int {
	t.Helper()
	value := 0
	for _, char := range strings.TrimPrefix(text, "-") {
		if char < '0' || char > '9' {
			t.Fatalf("不是数字：%q", text)
		}
		value = value*10 + int(char-'0')
	}
	if strings.HasPrefix(text, "-") {
		return -value
	}
	return value
}

func eventsOfType(events []EngineEvent, kind string) []EngineEvent {
	found := []EngineEvent{}
	for _, event := range events {
		if event.Type == kind {
			found = append(found, event)
		}
	}
	return found
}

// 夜间日军突袭：氧气鱼雷从远处就开始放，每艘带雷舰补第二轮；白天不补，美军不补，库存只够一轮的也只打一轮。
func TestNightJapaneseSurpriseFiresSecondTorpedoVolley(t *testing.T) {
	run := func(mutate func(state *State)) (int, bool, int) {
		for seed := uint64(1); seed <= 300; seed++ {
			state := surpriseState(seed, true)
			state.Units["a1"].Strength, state.Units["a1"].MaxStrength = 40, 40
			state.Units["b1"].Strength, state.Units["b1"].MaxStrength = 40, 40
			mutate(state)
			events := resolveContacts(state)
			if len(eventsOfType(events, "surprise")) == 0 {
				continue
			}
			return len(eventsOfType(events, "torpedo_volley")), hasEvent(events, "surprise_second_torpedo"), 3 - state.Units["b1"].Card.TorpedoSalvos
		}
		return 0, false, 0
	}
	if volleys, second, spent := run(func(*State) {}); volleys != 2 || !second || spent != 2 {
		t.Fatalf("夜间日军突袭应齐射两轮：volleys=%d second=%v spent=%d", volleys, second, spent)
	}
	if volleys, second, _ := run(func(state *State) { state.Night = false }); volleys != 1 || second {
		t.Fatalf("白天突袭只应齐射一轮：volleys=%d second=%v", volleys, second)
	}
	if volleys, second, _ := run(func(state *State) { state.Doctrines["B"] = DoctrineUS }); volleys != 1 || second {
		t.Fatalf("美军突袭只应齐射一轮：volleys=%d second=%v", volleys, second)
	}
	if volleys, second, _ := run(func(state *State) { state.Units["b1"].Card.TorpedoSalvos = 1 }); volleys != 1 || second {
		t.Fatalf("鱼雷只够一轮时不应补第二轮：volleys=%d second=%v", volleys, second)
	}
}

func TestNightFailedJapaneseTorpedoSquadronFiresOneVolley(t *testing.T) {
	run := func(mutate func(*State)) (int, int) {
		attempts, counterattacks := 0, 0
		for seed := uint64(1); seed <= 800; seed++ {
			state := surpriseState(seed, true)
			state.Units["a1"].Strength, state.Units["a1"].MaxStrength = 400, 400
			state.Units["b1"].Strength, state.Units["b1"].MaxStrength = 400, 400
			mutate(state)
			events := resolveContacts(state)
			japaneseSurprise := false
			for _, event := range eventsOfType(events, "surprise") {
				if strings.HasPrefix(event.Text, "日军雷击队取得突袭优势") {
					japaneseSurprise = true
				}
			}
			if japaneseSurprise {
				if hasEvent(events, "surprise_failed_torpedo") {
					t.Fatalf("已经突袭成功的日军不能再追加失败反击：%v", events)
				}
				continue
			}
			attempts++
			failed := eventsOfType(events, "surprise_failed_torpedo")
			if len(failed) == 0 {
				continue
			}
			counterattacks++
			if len(failed) != 1 || len(eventsOfType(events, "torpedo_volley")) != 1 {
				t.Fatalf("失败反击应只齐射一轮：%v", events)
			}
			if hasEvent(events, "surprise_second_torpedo") {
				t.Fatalf("失败反击不应触发氧气鱼雷第二轮：%v", events)
			}
			if spent := 3 - state.Units["b1"].Card.TorpedoSalvos; spent != 1 {
				t.Fatalf("失败反击应只消耗 1 点鱼雷库存，实际 %d", spent)
			}
		}
		return attempts, counterattacks
	}

	attempts, counterattacks := run(func(*State) {})
	rate := float64(counterattacks) / float64(attempts)
	if attempts == 0 || rate < 0.18 || rate > 0.32 {
		t.Fatalf("夜间日军雷击队突袭失败后的反击率应约 25%%：%d/%d=%.2f", counterattacks, attempts, rate)
	}
	for name, mutate := range map[string]func(*State){
		"白天不触发":   func(state *State) { state.Night = false },
		"非雷击队不触发": func(state *State) { state.Units["b1"].Type = "BB" },
		"美军不触发":   func(state *State) { state.Doctrines["B"] = DoctrineUS },
		"无鱼雷不触发":  func(state *State) { state.Units["b1"].Card.TorpedoSalvos = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			if _, count := run(mutate); count != 0 {
				t.Fatalf("该条件不应触发失败反击，实际 %d 次", count)
			}
		})
	}
}

// 多舰队：有突袭资格的舰队中点数最高者突袭，对象是点数最低的那支敌军舰队，
// 全部舰队按先手点数从高到低轮流炮击。
func TestSurpriseHitsLowestEnemyFleetAndFiresInDiceOrder(t *testing.T) {
	build := func(seed uint64) *State {
		state := surpriseState(seed, true)
		low := &Unit{ID: "a2", FleetID: "af2", FleetName: "低分队", Name: "低分重巡", Type: "CA", Faction: "A", Coord: "0101",
			Strength: 6, MaxStrength: 6, Confusion: 1,
			Card: ShipCard{Gunnery: 8, DamageControl: 6, SpeedClass: "normal", MoveCycle: []int{3}}}
		state.Units["a1"].FleetName, state.Units["a1"].Name = "高分队", "高分重巡"
		state.Units["a2"] = low
		return state
	}
	seen := 0
	for seed := uint64(1); seed <= 300; seed++ {
		events := resolveContacts(build(seed))
		surpriseScores := scoresOfType(t, events, "surprise_rolls")
		scores := scoresOf(t, events)
		if len(eventsOfType(events, "surprise")) == 0 {
			continue
		}
		seen++
		if surpriseScores["日军雷击队"] <= surpriseScores["高分队"] && surpriseScores["日军雷击队"] <= surpriseScores["低分队"] {
			t.Fatalf("不是全场最高突袭点数的舰队不该突袭：%v", surpriseScores)
		}
		lowestShip := "低分重巡"
		if surpriseScores["高分队"] < surpriseScores["低分队"] {
			lowestShip = "高分重巡"
		}
		if surpriseScores["高分队"] != surpriseScores["低分队"] {
			for _, event := range eventsOfType(events, "torpedo_volley") {
				if !strings.Contains(event.Text, "向"+lowestShip+"齐射") {
					t.Fatalf("突袭鱼雷只该射向突袭点数最低的敌军舰队（应为%s，分数%v）：%s", lowestShip, surpriseScores, event.Text)
				}
			}
		}
		// 炮击顺序：每支舰队第一次开火的位置按点数从高到低。
		order := []string{}
		firstVolley := map[string]int{}
		for index, event := range eventsOfType(events, "gunnery_volley") {
			ship := strings.TrimSuffix(event.Text[:strings.Index(event.Text, "炮击")], "（阵位被压住，半数火炮）")
			if ship != "低分重巡" && ship != "高分重巡" && ship != "日军驱逐" {
				t.Fatalf("认不出的开火舰船：%s", event.Text)
			}
			fleet := map[string]string{"低分重巡": "低分队", "高分重巡": "高分队", "日军驱逐": "日军雷击队"}[ship]
			if _, ok := firstVolley[fleet]; !ok {
				firstVolley[fleet] = index
				order = append(order, fleet)
			}
		}
		for i := 1; i < len(order); i++ {
			if scores[order[i-1]] < scores[order[i]] {
				t.Fatalf("炮击顺序该按先手点数从高到低：顺序 %v，点数 %v", order, scores)
			}
		}
	}
	if seen == 0 {
		t.Fatal("300 个种子里没有一次突袭")
	}
}

func TestOngoingBattleComparesOnlyFreshFleetsForSurprise(t *testing.T) {
	eligible := 0
	for seed := uint64(1); seed <= 1000; seed++ {
		state := surpriseState(seed, true)
		old := &Unit{
			ID: "b-old", FleetID: "b-old-fleet", FleetName: "旧舰队", Name: "旧舰队重巡",
			Type: "CA", Faction: "B", Coord: "0101", Strength: 40, MaxStrength: 40,
			Card: ShipCard{DamageControl: 6, SpeedClass: "normal"},
		}
		state.Units[old.ID] = old
		factions := map[string][]Unit{
			"A": {*state.Units["a1"]},
			"B": {*state.Units["b1"], *old},
		}
		events := resolveSurfaceBattle(state, "0101", factions, map[string]bool{}, true)
		scores := scoresOfType(t, events, "surprise_rolls")
		newScore, oldScore, enemyScore := scores["日军雷击队"], scores["旧舰队"], scores["美军分队"]
		if oldScore <= newScore || newScore-enemyScore < 2 {
			continue
		}
		eligible++
		if !hasEvent(events, "surprise") {
			t.Fatalf("种子 %d：旧舰队 %d 分不应遮蔽新舰队 %d 分的突袭资格（敌军 %d 分）", seed, oldScore, newScore, enemyScore)
		}
	}
	if eligible == 0 {
		t.Fatal("没有找到旧舰队分数高于合格新舰队的测试种子")
	}
}

// 每支舰队一轮只打它选定的那支敌军舰队，不会在同格里见谁打谁。
func TestEachFleetOnlyFiresAtItsChosenEnemyFleet(t *testing.T) {
	chosen := map[string]int{}
	complete := 0
	for seed := uint64(1); seed <= 150; seed++ {
		state := &State{RNGState: seed, Map: MapDefinition{Rows: 2, Cols: 2},
			Contacts:      map[string]map[string]*FleetContact{},
			Doctrines:     map[string]string{"A": "us", "B": "japan"},
			FleetSessions: map[string]int{},
			Units:         map[string]*Unit{}}
		for _, name := range []string{"甲", "乙", "丙"} {
			id := "a-" + name
			state.Units[id] = &Unit{ID: id, FleetID: "af", FleetName: "美军战队", Name: "美军" + name, Type: "BB", Faction: "A", Coord: "0101",
				Strength: 99, MaxStrength: 99, Card: ShipCard{Gunnery: 4, DamageControl: 6, SpeedClass: "normal", MoveCycle: []int{3}}}
		}
		for _, name := range []string{"丁", "戊"} {
			id := "b-" + name
			state.Units[id] = &Unit{ID: id, FleetID: "bf" + name, FleetName: "日军" + name, Name: "日军" + name, Type: "BB", Faction: "B", Coord: "0101",
				Strength: 99, MaxStrength: 99, Card: ShipCard{Gunnery: 4, DamageControl: 6, SpeedClass: "normal", MoveCycle: []int{3}}}
		}
		events := resolveContacts(state)
		// 有船被打沉或被打到起火燃烧的那一局，该船后续的齐射被取消，不用来核对。
		if hasEvent(events, "unit_destroyed") || hasEvent(events, "guns_silenced_by_fire") {
			continue
		}
		complete++
		volleys := eventsOfType(events, "gunnery_volley")
		if len(volleys) != 5 {
			t.Fatalf("没有船沉没时五艘战列舰都该各开一次炮，实际 %d", len(volleys))
		}
		targets := map[string]bool{}
		for _, event := range volleys {
			if !strings.HasPrefix(event.Text, "美军") {
				continue
			}
			target := event.Text[strings.Index(event.Text, "炮击")+len("炮击") : strings.Index(event.Text, "：")]
			targets[target] = true
		}
		if len(targets) != 1 {
			t.Fatalf("一支舰队一轮只该打选定的那支敌军舰队，实际打了 %v", targets)
		}
		for target := range targets {
			chosen[target]++
		}
	}
	if complete < 50 {
		t.Fatalf("没有船沉没的样本太少：%d", complete)
	}
	if len(chosen) != 2 {
		t.Fatalf("炮战对象是随机选的，150 个种子里两支敌军舰队都该被选中过：%v", chosen)
	}
}

// 突袭的全部效果就是雷击：没有可发射鱼雷的舰队点数再高也不算突袭。
func TestNoSurpriseWithoutTorpedoes(t *testing.T) {
	build := func(seed uint64, salvos int) *State {
		state := surpriseState(seed, true)
		state.Night, state.Year = false, 1944
		// 美军战列舰编队：雷达 + 年份（+2），日军改为带混乱的非雷击舰（-1），不让日军反向突袭。
		leader := state.Units["a1"]
		leader.Type, leader.Name = "BB", "美军战列"
		leader.Card.Gunnery, leader.Card.SurfaceRadar, leader.Moved = 20, true, true
		leader.Card.TorpedoSalvos = salvos
		enemy := state.Units["b1"]
		enemy.Type, enemy.Moved, enemy.Confusion = "BB", false, 2
		enemy.Card.TorpedoSalvos = 0
		return state
	}
	for seed := uint64(1); seed <= 100; seed++ {
		events := resolveContacts(build(seed, 0))
		if hasEvent(events, "surprise") || hasEvent(events, "torpedo_volley") {
			t.Fatalf("没有鱼雷的舰队不该突袭：%v", eventsOfType(events, "surprise"))
		}
	}
	surprised := false
	for seed := uint64(1); seed <= 100; seed++ {
		if hasEvent(resolveContacts(build(seed, 1)), "surprise") {
			surprised = true
		}
	}
	if !surprised {
		t.Fatal("带着鱼雷的同样局面应该能突袭")
	}
}

// 舰队里每有一艘航母，突袭点数 -1：带航母的编队仍能突袭（护航舰放雷），
// 但比同样编成、没有航母的舰队更难；两艘就是 -2。
func TestCarriersPenalizeSurprise(t *testing.T) {
	enemy := []Unit{{ID: "b1", Faction: "B", Type: "DD"}}
	fleet := func(types ...string) []Unit {
		members := []Unit{}
		for i, typ := range types {
			members = append(members, Unit{ID: fmt.Sprintf("a%d", i), Faction: "A", Type: typ, Card: ShipCard{TorpedoSalvos: 2}})
		}
		return members
	}
	state := State{RNGState: 7, Doctrines: map[string]string{"A": "us", "B": "japan"}, Year: 1944}
	plain, plainMods := surpriseScore(&state, "A", fleet("CA"), enemy, false)
	state.RNGState = 7
	one, oneMods := surpriseScore(&state, "A", fleet("CA", "CV"), enemy, false)
	state.RNGState = 7
	two, twoMods := surpriseScore(&state, "A", fleet("CA", "CVL", "CVE"), enemy, false)
	state.RNGState = 7
	cargo, cargoMods := surpriseScore(&state, "A", fleet("CA", "TRS", "TRS"), enemy, false)
	if one != plain-1 || two != plain-2 || cargo != plain-2 {
		t.Fatalf("每艘航母／运输船应使突袭点数 -1：无航母 %d（%v），1 艘 %d（%v），2 艘 %d（%v），2 运输船 %d（%v）", plain, plainMods, one, oneMods, two, twoMods, cargo, cargoMods)
	}
	if strings.Contains(strings.Join(plainMods, ","), "航母") || !strings.Contains(strings.Join(oneMods, ","), "航母-1") || !strings.Contains(strings.Join(twoMods, ","), "航母-2") || !strings.Contains(strings.Join(cargoMods, ","), "运输船-2") {
		t.Fatalf("战报修正项应标出航母扣分：%v / %v / %v", plainMods, oneMods, twoMods)
	}

	build := func(seed uint64, withCarrier bool) *State {
		state := surpriseState(seed, true)
		state.Night, state.Year = false, 1944
		// 美军重巡编队：对海雷达 + 年份（+2），日军改为带混乱的无鱼雷舰（-1），不让日军反向突袭。
		leader := state.Units["a1"]
		leader.Type, leader.Name = "CA", "美军重巡"
		leader.Card.SurfaceRadar, leader.Card.TorpedoSalvos, leader.Moved = true, 3, true
		enemy := state.Units["b1"]
		enemy.Type, enemy.Moved, enemy.Confusion = "BB", false, 2
		enemy.Card.TorpedoSalvos = 0
		if withCarrier {
			state.Units["a2"] = &Unit{ID: "a2", FleetID: "af", FleetName: "美军分队", Name: "美军航母", Type: "CV", Faction: "A", Coord: "0101",
				Strength: 6, MaxStrength: 6, Moved: true,
				Card: ShipCard{Gunnery: 0, DamageControl: 6, SpeedClass: "normal", MoveCycle: []int{3}}}
		}
		return state
	}
	count := func(withCarrier bool) int {
		n := 0
		for seed := uint64(1); seed <= 400; seed++ {
			for _, event := range eventsOfType(resolveContacts(build(seed, withCarrier)), "surprise") {
				if strings.HasPrefix(event.Text, "美军分队取得突袭优势") {
					n++
				}
			}
		}
		return n
	}
	plainWins, carrierWins := count(false), count(true)
	if plainWins == 0 || carrierWins == 0 {
		t.Fatalf("400 个种子里双方都该出现过突袭：无航母 %d，带航母 %d", plainWins, carrierWins)
	}
	if carrierWins >= plainWins {
		t.Fatalf("带航母的编队突袭次数应更少：无航母 %d，带航母 %d", plainWins, carrierWins)
	}
}

// 加入已在进行的炮战：只有开进来的舰队算新来者、能突袭，原本就在交战的舰队点数再高也不算。
// 双方刚碰上时没有这个限制，没动的舰队照样能突袭。
func TestOnlyNewcomerCanSurpriseInOngoingBattle(t *testing.T) {
	build := func(seed uint64, ongoing bool) *State {
		state := surpriseState(seed, true)
		// 原地不动的美军分队：对海雷达，点数 d6+2，骰子占优时能压过日军雷击队的 d6+3。
		stationary := state.Units["a1"]
		stationary.Card.SurfaceRadar, stationary.Card.TorpedoSalvos = true, 2
		// 另一支本回合开进来的美军舰队：点数 d6+1。
		state.Units["a2"] = &Unit{ID: "a2", FleetID: "af2", FleetName: "新到的美军", Name: "新到重巡", Type: "CA", Faction: "A", Coord: "0101",
			Strength: 6, MaxStrength: 6, Moved: true,
			Card: ShipCard{Gunnery: 8, DamageControl: 6, SpeedClass: "normal", MoveCycle: []int{3}}}
		if ongoing {
			state.SurfaceBattles = map[string]bool{"0101": true}
		}
		return state
	}
	inOngoing, inFresh, byStationary := 0, 0, 0
	for seed := uint64(1); seed <= 400; seed++ {
		for _, event := range eventsOfType(resolveContacts(build(seed, true)), "surprise") {
			inOngoing++
			if !strings.HasPrefix(event.Text, "新到的美军取得突袭优势") && !strings.HasPrefix(event.Text, "日军雷击队取得突袭优势") {
				t.Fatalf("已在进行的炮战里，原本就交战的舰队不该突袭：%s", event.Text)
			}
		}
		for _, event := range eventsOfType(resolveContacts(build(seed, false)), "surprise") {
			inFresh++
			if strings.HasPrefix(event.Text, "美军分队取得突袭优势") {
				byStationary++
			}
		}
	}
	if inOngoing == 0 || inFresh == 0 {
		t.Fatalf("400 个种子里没有一次突袭：已在进行 %d，刚碰上 %d", inOngoing, inFresh)
	}
	if byStationary == 0 {
		t.Fatal("双方刚碰上时，没动的舰队也该能突袭")
	}
}

// 先手骰没有"火炮优势"：炮再多也不加分，先手只看侦搜、训练和混乱。
func TestGunneryDoesNotAffectInitiative(t *testing.T) {
	state := State{RNGState: 9, Doctrines: map[string]string{"A": "us", "B": "japan"}, Year: 1944}
	enemy := []Unit{{ID: "b1", Faction: "B", Type: "DD", Card: ShipCard{Gunnery: 1}}}
	twin := state
	heavy, mods := surpriseScore(&state, "A", []Unit{{ID: "a1", Faction: "A", Type: "BB", Card: ShipCard{Gunnery: 100}}}, enemy, false)
	light, _ := surpriseScore(&twin, "A", []Unit{{ID: "a1", Faction: "A", Type: "DD", Card: ShipCard{Gunnery: 1}}}, enemy, false)
	if heavy != light {
		t.Fatalf("炮击值不该影响先手点数：重炮 %d，轻炮 %d（%v）", heavy, light, mods)
	}
	for _, mod := range mods {
		if strings.Contains(mod, "火炮优势") {
			t.Fatalf("不该再出现火炮优势修正：%v", mods)
		}
	}
}

// 炮战先手骰：1d6 + 日军夜间(+1) + 双方对海搜索雷达(+1) + 双方火控雷达(+1)，同分随机决定先后。
func TestGunneryInitiativeRulesAndRandomTies(t *testing.T) {
	fcFalse := false
	fcTrue := true
	check := func(faction string, night bool, members []Unit, wantBonus int) {
		t.Helper()
		sBase := State{RNGState: 99, Doctrines: map[string]string{"A": "us", "B": "japan"}, Year: 1942, Night: false}
		baseScore, _ := gunneryInitiativeScore(&sBase, "A", []Unit{{ID: "base", Faction: "A", Type: "DD", Card: ShipCard{FireControlRadar: &fcFalse}}})
		s := State{RNGState: 99, Doctrines: map[string]string{"A": "us", "B": "japan"}, Year: 1942, Night: night}
		got, mods := gunneryInitiativeScore(&s, faction, members)
		if got-baseScore != wantBonus {
			t.Fatalf("faction=%s night=%v 期望加成 +%d，实际 +%d（mods=%v）", faction, night, wantBonus, got-baseScore, mods)
		}
	}
	check("B", false, []Unit{{ID: "b", Faction: "B", Type: "DD", Card: ShipCard{FireControlRadar: &fcFalse}}}, 0)
	check("B", true, []Unit{{ID: "b", Faction: "B", Type: "DD", Card: ShipCard{FireControlRadar: &fcFalse}}}, 1)
	check("A", true, []Unit{{ID: "a", Faction: "A", Type: "CA", Card: ShipCard{SurfaceRadar: true, FireControlRadar: &fcFalse}}}, 1)
	check("A", true, []Unit{{ID: "a", Faction: "A", Type: "BB", Card: ShipCard{SurfaceRadar: true, FireControlRadar: &fcTrue}}}, 2)
	check("B", true, []Unit{{ID: "b", Faction: "B", Type: "BB", Card: ShipCard{SurfaceRadar: true, FireControlRadar: &fcTrue}}}, 3)
	check("A", false, []Unit{{ID: "a", Faction: "A", Type: "CA", Confusion: 1, Card: ShipCard{FireControlRadar: &fcFalse}}}, -1)
	check("A", false, []Unit{{ID: "a", Faction: "A", Type: "CA", Confusion: 10, Card: ShipCard{FireControlRadar: &fcFalse}}}, -1)
	check("A", true, []Unit{{ID: "a", Faction: "A", Type: "BB", Confusion: 4, Card: ShipCard{SurfaceRadar: true, FireControlRadar: &fcTrue}}}, 1)

	// 同分两支舰队应随机决定先后，两种先后次序都应出现。
	aFirst, bFirst := 0, 0
	for seed := uint64(1); seed <= 200; seed++ {
		state := &State{
			RNGState:      seed,
			Map:           MapDefinition{Rows: 2, Cols: 2},
			Contacts:      map[string]map[string]*FleetContact{},
			Doctrines:     map[string]string{"A": "us", "B": "japan"},
			FleetSessions: map[string]int{},
			Year:          1942,
			Night:         false,
			Units: map[string]*Unit{
				"a1": {ID: "a1", FleetID: "af", FleetName: "美军", Name: "美舰", Type: "BB", Faction: "A", Coord: "0101", Strength: 30, MaxStrength: 30, Card: ShipCard{Gunnery: 2, DamageControl: 10, FireControlRadar: &fcFalse}},
				"b1": {ID: "b1", FleetID: "bf", FleetName: "日军", Name: "日舰", Type: "BB", Faction: "B", Coord: "0101", Strength: 30, MaxStrength: 30, Card: ShipCard{Gunnery: 2, DamageControl: 10, FireControlRadar: &fcFalse}},
			},
		}
		events := resolveContacts(state)
		scores := scoresOf(t, events)
		if scores["美军"] != scores["日军"] {
			continue
		}
		volleys := eventsOfType(events, "gunnery_volley")
		if len(volleys) < 2 {
			continue
		}
		if strings.HasPrefix(volleys[0].Text, "美舰") {
			aFirst++
		} else if strings.HasPrefix(volleys[0].Text, "日舰") {
			bFirst++
		}
	}
	if aFirst == 0 || bFirst == 0 {
		t.Fatalf("炮战先手同分时应随机决定先后：美先=%d，日先=%d", aFirst, bFirst)
	}
}

// 战报要能看懂骰子：突袭/先手判定写出骰面和修正；日军雷击队夜里的 25% 抢放没过时也记一笔；
// 同一格有两支同名舰队时用首舰名区分。
func TestSurfaceRollLogsAreReadable(t *testing.T) {
	surpriseLogs, initiativeLogs, diceShown, misses := 0, 0, 0, 0
	for seed := uint64(1); seed <= 80; seed++ {
		state := surpriseState(seed, false)
		for _, event := range resolveContacts(state) {
			switch event.Type {
			case "surprise_rolls":
				surpriseLogs++
			case "initiative_rolls":
				initiativeLogs++
			case "surprise_failed_torpedo_miss":
				misses++
			}
			if (event.Type == "surprise_rolls" || event.Type == "initiative_rolls") && strings.Contains(event.Text, "骰") && strings.Contains(event.Text, "=") {
				diceShown++
			}
		}
	}
	if surpriseLogs == 0 || initiativeLogs == 0 || diceShown != surpriseLogs+initiativeLogs {
		t.Fatalf("突袭/先手判定都应写出骰面：surprise=%d initiative=%d shown=%d", surpriseLogs, initiativeLogs, diceShown)
	}
	if misses == 0 {
		t.Fatal("25% 抢放未过时应有 surprise_failed_torpedo_miss 战报")
	}

	state := surpriseState(7, false)
	state.Units["b2"] = &Unit{ID: "b2", FleetID: "bf2", FleetName: "日军雷击队", Name: "日军驱逐二号", Type: "DD", Faction: "B", Coord: "0101",
		Strength: 2, MaxStrength: 2, Card: ShipCard{Gunnery: 3, DamageControl: 3, SpeedClass: "fast", MoveCycle: []int{2}, TorpedoSalvos: 3}}
	events := resolveContacts(state)
	text := ""
	for _, event := range events {
		if event.Type == "surprise_rolls" {
			text = event.Text
		}
	}
	if !strings.Contains(text, "日军雷击队·日军驱逐=") || !strings.Contains(text, "日军雷击队·日军驱逐二号=") {
		t.Fatalf("同名舰队应按首舰名区分：%s", text)
	}
}
