package game

import (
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
		// 第一轮就可能抽到"严重进水"直接沉船，对峙不起来的种子不用来核对第二回合。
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

// scoresOf 从先手判定战报里取出每支舰队的点数。
func scoresOf(t *testing.T, events []EngineEvent) map[string]int {
	t.Helper()
	for _, event := range events {
		if event.Type != "initiative_rolls" {
			continue
		}
		scores := map[string]int{}
		for _, match := range initiativeScore.FindAllStringSubmatch(event.Text, -1) {
			scores[match[1]] = atoi(t, match[2])
		}
		return scores
	}
	t.Fatalf("没有先手判定战报：%v", events)
	return nil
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

// 多舰队：全场点数最高且刚开进来的舰队突袭，对象是点数最低的那支敌军舰队，
// 全部舰队按先手点数从高到低轮流炮击。
func TestSurpriseHitsLowestEnemyFleetAndFiresInDiceOrder(t *testing.T) {
	build := func(seed uint64) *State {
		state := surpriseState(seed, true)
		low := &Unit{ID: "a2", FleetID: "af2", FleetName: "低分队", Name: "低分重巡", Type: "CA", Faction: "A", Coord: "0101",
			Strength: 6, MaxStrength: 6, Confusion: 6,
			Card: ShipCard{Gunnery: 8, DamageControl: 6, SpeedClass: "normal", MoveCycle: []int{3}}}
		state.Units["a1"].FleetName, state.Units["a1"].Name = "高分队", "高分重巡"
		state.Units["a2"] = low
		return state
	}
	seen := 0
	for seed := uint64(1); seed <= 300; seed++ {
		events := resolveContacts(build(seed))
		scores := scoresOf(t, events)
		if scores["低分队"] >= scores["高分队"] {
			t.Fatalf("混乱 6 点的舰队应该总是点数最低：%v", scores)
		}
		if len(eventsOfType(events, "surprise")) == 0 {
			continue
		}
		seen++
		if scores["日军雷击队"] <= scores["高分队"] {
			t.Fatalf("不是全场最高点数的舰队不该突袭：%v", scores)
		}
		for _, event := range eventsOfType(events, "torpedo_volley") {
			if !strings.Contains(event.Text, "向低分重巡齐射") {
				t.Fatalf("突袭鱼雷只该射向点数最低的敌军舰队：%s", event.Text)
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
		// 有船被打沉的那一局，沉船后续的齐射被取消，不用来核对。
		if hasEvent(events, "unit_destroyed") {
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
		// 美军战列舰编队：雷达 + 年份，点数必定压过混乱 10 点的日军舰队。
		leader := state.Units["a1"]
		leader.Type, leader.Name = "BB", "美军战列"
		leader.Card.Gunnery, leader.Card.SurfaceRadar, leader.Moved = 20, true, true
		leader.Card.TorpedoSalvos = salvos
		state.Units["b1"].Moved, state.Units["b1"].Confusion = false, 10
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
