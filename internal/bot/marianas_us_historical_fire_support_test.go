package bot

import (
	"strings"
	"testing"

	"generalquarters/internal/game"
)

// TestMarianasHistoricalUSTF52FireSupportMatchup 整局对跑：TF52 和 TF58.7 都在投送窗口前进驻目标岛机场格并岸轰，
// 窗口前留在岛链屏哨点；TF58.7 仍优先拦截袭击舰队。
func TestMarianasHistoricalUSTF52FireSupportMatchup(t *testing.T) {
	scenario, gameMap, catalog, err := game.LoadScenario("../../content", "_marianas_historical")
	if err != nil {
		t.Fatalf("加载历史马里亚纳剧本失败：%v", err)
	}
	const seed = 42
	state, err := game.NewState(scenario, gameMap, catalog, seed)
	if err != nil {
		t.Fatal(err)
	}
	usBot, err := NewStrategy("marianas_us")
	if err != nil {
		t.Fatal(err)
	}
	jpBot := marianasStrategy(t)
	usMem := marianasHistoricalJapanMemory()
	jpMem := marianasHistoricalJapanMemory()
	for _, side := range []struct {
		faction string
		bot     *HeuristicStrategy
		memory  *Memory
	}{{"A", usBot, usMem}, {"B", jpBot, jpMem}} {
		for _, order := range side.bot.Plan(snapshotFromEngineState(state, side.faction), side.memory) {
			if err := applyBotOrderInSim(&state, side.faction, order); err != nil {
				t.Fatalf("部署命令被拒：%+v -> %v", order, err)
			}
		}
	}
	game.StartBattle(&state)
	objectives := map[string]bool{}
	for _, objective := range scenario.Objectives {
		if objective.Kind == game.ObjectiveSupplies && objective.Faction == "A" {
			objectives[objective.Coord] = true
		}
	}
	tf52OnBeachTurns, tf52FirstBeach := 0, 0
	bombards := map[string]int{}
	firstSupply := map[string]int{}
	rejected := 0
	for step := 0; step < 360 && state.Outcome == nil; step++ {
		usSnapshot := snapshotFromEngineState(state, "A")
		for _, order := range usBot.Plan(usSnapshot, usMem) {
			if err := applyBotOrderInSim(&state, "A", order); err != nil {
				rejected++
				if rejected <= 3 {
					t.Logf("回合%d美军命令被拒：%+v -> %v", state.Turn, order, err)
				}
			}
		}
		jpSnapshot := snapshotFromEngineState(state, "B")
		for _, order := range jpBot.Plan(jpSnapshot, jpMem) {
			if err := applyBotOrderInSim(&state, "B", order); err != nil {
				rejected++
				if rejected <= 3 {
					t.Logf("回合%d日军命令被拒：%+v -> %v", state.Turn, order, err)
				}
			}
		}
		events := game.ResolveOrders(&state, nil)
		for _, event := range events {
			if event.Type != "shore_bombardment" || event.Audience != "A" {
				continue
			}
			for _, name := range []string{"第52特混舰队", "第58.7战列舰大队"} {
				if strings.Contains(event.Text, name) {
					bombards[name]++
				}
			}
		}
		for coord := range objectives {
			if firstSupply[coord] == 0 && snapshotFromEngineState(state, "A").ShoreSupplies[coord] > 0 {
				firstSupply[coord] = state.Turn
			}
		}
		for _, unit := range state.Units {
			if unit.FleetID != "TF52" || unit.Strength <= 0 || !objectives[unit.Coord] {
				continue
			}
			tf52OnBeachTurns++
			if tf52FirstBeach == 0 {
				tf52FirstBeach = state.Turn
			}
			break
		}
		state.Turn++
	}
	finalSupplies := snapshotFromEngineState(state, "A").ShoreSupplies
	scores := game.VictoryPoints(state)
	t.Logf("历史马里亚纳 seed=%d turn=%d outcome=%+v VP(A=%.1f,B=%.1f) TF52进驻回合=%d 驻滩回合数=%d TF52岸轰=%d TF58.7岸轰=%d 首次投送=%v 最终投送=%v 拒绝=%d",
		seed, state.Turn, state.Outcome, scores["A"], scores["B"], tf52FirstBeach, tf52OnBeachTurns, bombards["第52特混舰队"], bombards["第58.7战列舰大队"], firstSupply, finalSupplies, rejected)
	if rejected > 0 {
		t.Fatalf("整局存在被拒绝命令：%d", rejected)
	}
	if bombards["第52特混舰队"] == 0 {
		t.Fatal("TF52 整局没有进行过一次火力压制岸轰")
	}
	if bombards["第58.7战列舰大队"] == 0 {
		t.Fatal("TF58.7 整局没有参加过一次火力压制岸轰")
	}
}
