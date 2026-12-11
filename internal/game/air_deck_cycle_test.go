package game

import (
	"reflect"
	"testing"
)

// deckCycleCAP 造一架正在返航、开着自动循环的 CAP 战斗机。
func deckCycleCAP(id, faction, model string, carrier *Unit) *AirUnit {
	aircraft := &AirUnit{AircraftState: AircraftState{ID: id, Faction: faction, Kind: "fighter", Model: model,
		Status: "cap", Strength: 2, AirCombat: 2, TaskID: "cap-" + carrier.ID, TaskKind: "cap",
		Coord: carrier.Coord, Returning: true, OnCycle: true, CycleKind: "cap", CycleTaskID: "cap-" + carrier.ID,
		PatrolCoord: carrier.Coord}, CarrierID: carrier.ID, OriginCarrierID: carrier.ID}
	aircraft.CyclePatrol = carrier.Coord
	aircraft.SetRange(3)
	return aircraft
}

// stepAviation 推进航空作业，记下这架算子每回合结算后的状态。
func stepAviation(state *State, aircraft *AirUnit, turns int) []string {
	steps := []string{}
	for turn := 0; turn < turns; turn++ {
		AdvanceAviation(state)
		if aircraft != nil {
			steps = append(steps, aircraft.Status)
		}
	}
	return steps
}

// 美军 CAP 循环：着舰 1 回合、甲板热加油整备 1 回合、第 3 回合再次升空，不经过升降机和机库。
func TestUSCAPCycleHotRefuelsOnDeck(t *testing.T) {
	state := sandboxState(t)
	carrier := state.Units["a2-cv-01"]
	cap := deckCycleCAP("us-cap-cycle", "A", "F4F", carrier)
	state.Aircraft = map[string]*AirUnit{cap.ID: cap}

	// 第 1 回合只抵达舰队上空排队，第 2 回合着舰。
	AdvanceAviation(&state)
	if cap.Status != "recovery" || cap.DeckCycle {
		t.Fatalf("抵达上空排队时还不算着舰：%s deck_cycle=%v", cap.Status, cap.DeckCycle)
	}
	AdvanceAviation(&state)
	if cap.Status != "recovery" || !cap.DeckCycle || airborne(cap) {
		t.Fatalf("美军循环 CAP 着舰后应留在甲板上：%s deck_cycle=%v", cap.Status, cap.DeckCycle)
	}
	AdvanceAviation(&state)
	if cap.Status != "service" || !cap.DeckService || cap.ServiceTurns != 1 {
		t.Fatalf("着舰次回合应在甲板上热加油整备：%s deck_service=%v turns=%d", cap.Status, cap.DeckService, cap.ServiceTurns)
	}
	if cap.ElevatorID != "" {
		t.Fatal("甲板循环不应经过升降机")
	}
	if deckUsed(state, carrier.ID) != 1 {
		t.Fatalf("甲板热加油的算子应占甲板位，实际占用 %d", deckUsed(state, carrier.ID))
	}
	AdvanceAviation(&state)
	if cap.Status != "cap" || cap.DeckCycle || cap.TaskKind != "cap" || !cap.OnCycle {
		t.Fatalf("整备完的当回合应直接再次放飞：%s deck_cycle=%v kind=%s", cap.Status, cap.DeckCycle, cap.TaskKind)
	}
	if cap.AvailableRange() != cap.MaxRange {
		t.Fatalf("甲板热加油整备后应加满油：%d/%d", cap.AvailableRange(), cap.MaxRange)
	}
}

// 日军（以及关闭甲板循环的阵营）照旧下降回机库，走机库整备→提升→甲板待命→放飞。
func TestJapanCAPCycleLowersToHangar(t *testing.T) {
	state := sandboxState(t)
	carrier := state.Units["b-cv-01"]
	cap := deckCycleCAP("jp-cap-cycle", "B", "A6M2", carrier)
	state.Aircraft = map[string]*AirUnit{cap.ID: cap}

	steps := stepAviation(&state, cap, 4)
	if want := []string{"recovery", "elevator", "service", "elevator"}; !reflect.DeepEqual(steps, want) {
		t.Fatalf("日军循环 CAP 应回机库整备，实际：%v", steps)
	}
	if cap.DeckCycle || cap.DeckService {
		t.Fatalf("日军 CAP 不应走甲板循环：deck_cycle=%v deck_service=%v", cap.DeckCycle, cap.DeckService)
	}
}

// 玩家关掉循环、或飞机带伤落地：照常下降回机库。
func TestDeckCycleNeedsCycleAndIntactPlane(t *testing.T) {
	cases := map[string]func(*State, *AirUnit){
		"关闭循环": func(state *State, cap *AirUnit) {
			order := Order{Type: "SET_AIR_CYCLE", AircraftID: cap.ID}
			if err := ValidateAirOrder(*state, "A", order); err != nil {
				t.Fatalf("取消循环的命令被拒绝：%v", err)
			}
			ApplyAirOrder(state, order)
		},
		"带伤落地": func(state *State, cap *AirUnit) { cap.Damaged = true },
	}
	for name, arrange := range cases {
		t.Run(name, func(t *testing.T) {
			state := sandboxState(t)
			carrier := state.Units["a2-cv-01"]
			cap := deckCycleCAP("us-cap-stop", "A", "F4F", carrier)
			state.Aircraft = map[string]*AirUnit{cap.ID: cap}
			arrange(&state, cap)

			steps := stepAviation(&state, cap, 3)
			if want := []string{"recovery", "elevator", "hangar"}; !reflect.DeepEqual(steps, want) {
				t.Fatalf("应照常下降回机库，实际：%v", steps)
			}
			if cap.Status != "hangar" || cap.DeckCycle {
				t.Fatalf("应停在机库等待，实际：%s deck_cycle=%v", cap.Status, cap.DeckCycle)
			}
		})
	}
}

// 玩家在飞机停在甲板上时关掉循环：它不再起飞，照常下降回机库。
func TestDeckCyclePlaneStopsWhenCycleIsTurnedOff(t *testing.T) {
	state := sandboxState(t)
	carrier := state.Units["a2-cv-01"]
	cap := deckCycleCAP("us-cap-back", "A", "F4F", carrier)
	state.Aircraft = map[string]*AirUnit{cap.ID: cap}
	stepAviation(&state, cap, 2)
	order := Order{Type: "SET_AIR_CYCLE", AircraftID: cap.ID}
	if err := ValidateAirOrder(state, "A", order); err != nil {
		t.Fatalf("取消循环的命令被拒绝：%v", err)
	}
	ApplyAirOrder(&state, order)
	steps := stepAviation(&state, cap, 3)
	if want := []string{"elevator", "hangar", "hangar"}; !reflect.DeepEqual(steps, want) {
		t.Fatalf("关闭循环后应下降回机库并停在机库，实际：%v", steps)
	}
	if cap.DeckCycle || cap.OnCycle {
		t.Fatalf("关闭循环后不应再走甲板循环：deck_cycle=%v on_cycle=%v", cap.DeckCycle, cap.OnCycle)
	}
}

// 甲板上等热加油的循环算子不超过半个甲板，多出来的照常下降回机库。
func TestDeckCycleParksAtMostHalfTheDeck(t *testing.T) {
	state := sandboxState(t)
	carrier := state.Units["a2-cv-01"]
	state.Aircraft = map[string]*AirUnit{}
	for index := 0; index < carrier.Deck.Length; index++ {
		cap := deckCycleCAP("us-cap-"+string(rune('a'+index)), "A", "F4F", carrier)
		state.Aircraft[cap.ID] = cap
	}
	stepAviation(&state, nil, 2)
	limit := carrier.Deck.Length / 2
	parked, lowered := 0, 0
	for _, cap := range state.Aircraft {
		if cap.DeckCycle {
			parked++
			if cap.Status != "recovery" || airborne(cap) {
				t.Fatalf("留在甲板的算子应在甲板上等整备：%s", cap.Status)
			}
		} else if cap.Status == "elevator" || cap.Status == "hangar" {
			lowered++
		}
	}
	if parked != limit {
		t.Fatalf("甲板长度 %d 应只留 %d 个循环算子，实际留下 %d 个", carrier.Deck.Length, limit, parked)
	}
	if parked+lowered != len(state.Aircraft) {
		t.Fatalf("其余算子应下降回机库：留下 %d、下降 %d、共 %d", parked, lowered, len(state.Aircraft))
	}
}
