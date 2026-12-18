package game

import (
	"fmt"
	"strings"
	"testing"
)

func TestClaimedShipResultsInflateButStayBounded(t *testing.T) {
	state := sandboxState(t)

	// 没有命中就没有宣称：注水不能把零战果变成战果。
	if sunk, crippled := rollClaimedShipResults(&state, 0, 0, 0, 5, "0608", nil); sunk != 0 || crippled != 0 {
		t.Fatalf("零命中不应产生宣称：sunk=%d crippled=%d", sunk, crippled)
	}

	// 真实击沉一定被宣称，且可能重复报功（大于真实数）。
	for i := 0; i < 40; i++ {
		state.RNGState = uint64(i+1) * 9973
		sunk, _ := rollClaimedShipResults(&state, 2, 0, 2, 5, "0608", nil)
		if sunk < 2 {
			t.Fatalf("真实击沉 2 艘时宣称不得少于 2：got=%d", sunk)
		}
	}

	// 上限：目标只有 3 艘时，宣称击沉最多 4（含重复报功），重创最多 3。
	state.RNGState = 424242
	sunk, crippled := rollClaimedShipResults(&state, 10, 10, 10, 3, "0608", nil)
	if sunk > 4 || crippled > 3 {
		t.Fatalf("宣称应受目标规模限制：sunk=%d crippled=%d", sunk, crippled)
	}

	// 命中但无真实击沉时，有效损伤/擦伤会被吹成击沉：统计上应明显大于 0。
	total := 0
	for i := 0; i < 200; i++ {
		state.RNGState = uint64(i+1) * 7919
		sunk, _ := rollClaimedShipResults(&state, 0, 6, 10, 8, "0608", nil)
		total += sunk
	}
	if total == 0 {
		t.Fatal("6 次有效损伤在 200 次结算里完全没有被宣称击沉，注水没有生效")
	}
}

func TestClaimedShipResultsTextIsAttackerFavorable(t *testing.T) {
	text := claimedShipResultText(3, 2)
	if !strings.Contains(text, "宣称击沉敌舰3艘") || !strings.Contains(text, "未确认") {
		t.Fatalf("宣称文案不对：%q", text)
	}
	if !strings.Contains(fmt.Sprintf("%s", text), "重创2艘") {
		t.Fatalf("宣称应包含重创数：%q", text)
	}
}
