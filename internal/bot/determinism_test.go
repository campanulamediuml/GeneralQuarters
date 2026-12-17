package bot

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"

	"generalquarters/internal/game"
)

// 同一个 seed、同一套 bot，两次完整对局必须逐回合得到完全相同的状态。
// 曾经有几处按 map 顺序遍历再掷骰 / 挑飞机的代码，让"固定 seed"的战局每次都分叉，
// 对局测试变成抽签，回放也对不上。这里不追求结果，只要求可复现。
func TestMarianasHistoricalMatchupIsDeterministic(t *testing.T) {
	const seed = 42
	first := runDeterministicMatchup(t, seed)
	second := runDeterministicMatchup(t, seed)
	for turn := range first {
		if first[turn] != second[turn] {
			t.Fatalf("seed=%d 第 %d 回合结算后状态不一致：同 seed 对局必须可复现", seed, turn+1)
		}
	}
}

// runDeterministicMatchup 跑完整局，返回每回合结算后的状态哈希。
func runDeterministicMatchup(t *testing.T, seed uint64) []string {
	t.Helper()
	scenario, gameMap, catalog, err := game.LoadScenario("../../content", "_marianas_historical")
	if err != nil {
		t.Fatalf("加载历史马里亚纳剧本失败：%v", err)
	}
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
	sides := []struct {
		faction string
		bot     *HeuristicStrategy
		memory  *Memory
	}{{"A", usBot, usMem}, {"B", jpBot, jpMem}}
	for _, side := range sides {
		for _, order := range side.bot.Plan(snapshotFromEngineState(state, side.faction), side.memory) {
			if err := applyBotOrderInSim(&state, side.faction, order); err != nil {
				t.Fatalf("部署命令被拒：%+v -> %v", order, err)
			}
		}
	}
	game.StartBattle(&state)
	hashes := []string{}
	for step := 0; step < 360 && state.Outcome == nil; step++ {
		for _, side := range sides {
			for _, order := range side.bot.Plan(snapshotFromEngineState(state, side.faction), side.memory) {
				if err := applyBotOrderInSim(&state, side.faction, order); err != nil {
					t.Fatalf("回合%d%s命令被拒：%+v -> %v", state.Turn, side.faction, order, err)
				}
			}
		}
		game.ResolveOrders(&state, nil)
		state.Turn++
		raw, err := json.Marshal(state)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(raw)
		hashes = append(hashes, hex.EncodeToString(sum[:]))
	}
	return hashes
}
