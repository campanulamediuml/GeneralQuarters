package game

import (
	"strings"
	"testing"
)

func claimState(t *testing.T, doctrines map[string]string) State {
	t.Helper()
	state := sandboxState(t)
	state.Doctrines = doctrines
	return state
}

var claimFleetTypes = []string{"CV", "CV", "CV", "BB", "CA", "CA", "DD", "DD"}

// 中立与美军：没有命中就没有宣称；真实击沉一定上报；宣称受目标规模限制（最多多 1 艘）。
func TestClaimedShipResultsInflateButStayBounded(t *testing.T) {
	for _, doctrine := range []string{"", "us"} {
		state := claimState(t, map[string]string{"B": doctrine})
		faction := "B"
		if doctrine == "" {
			faction = "C"
		}
		for seed := uint64(1); seed <= 200; seed++ {
			state.RNGState = seed * 9973
			claim := rollClaimedShipResults(&state, faction, 0, 0, 0, 12, len(claimFleetTypes), claimFleetTypes, "0608", nil)
			if claim.Sunk != 0 || claim.Crippled != 0 {
				t.Fatalf("[%s] 零命中不应产生宣称：sunk=%d crippled=%d", doctrine, claim.Sunk, claim.Crippled)
			}
		}
		for seed := uint64(1); seed <= 40; seed++ {
			state.RNGState = seed * 9973
			claim := rollClaimedShipResults(&state, faction, 2, 0, 2, 12, 5, claimFleetTypes, "0608", nil)
			if claim.Sunk < 2 {
				t.Fatalf("[%s] 真实击沉 2 艘时宣称不得少于 2：got=%d", doctrine, claim.Sunk)
			}
		}
		state.RNGState = 424242
		claim := rollClaimedShipResults(&state, faction, 10, 10, 10, 12, 3, claimFleetTypes[:3], "0608", nil)
		if claim.Sunk > 4 || claim.Crippled > 4 {
			t.Fatalf("[%s] 宣称应受目标规模限制：sunk=%d crippled=%d", doctrine, claim.Sunk, claim.Crippled)
		}
		total := 0
		for seed := uint64(1); seed <= 200; seed++ {
			state.RNGState = seed * 7919
			total += rollClaimedShipResults(&state, faction, 0, 6, 10, 12, 8, claimFleetTypes, "0608", nil).Sunk
		}
		if total == 0 {
			t.Fatalf("[%s] 6 次有效损伤在 200 次结算里完全没有被宣称击沉，注水没有生效", doctrine)
		}
	}
}

// 日军的战果宣称夸大得更严重：一发没命中也可能报功，报出来的整支编队"被打残"，
// 而且点名航母——目标只有 3 艘航母，也能报"命中航母四艘"甚至五艘。
func TestJapaneseClaimsExaggerateBeyondReality(t *testing.T) {
	state := claimState(t, map[string]string{"B": "japan", "A": "us"})

	// 没投弹就没有战果可吹。
	for seed := uint64(1); seed <= 100; seed++ {
		state.RNGState = seed
		if claim := rollClaimedShipResults(&state, "B", 0, 0, 0, 0, 8, claimFleetTypes, "0608", nil); claim.Sunk+claim.Crippled != 0 {
			t.Fatalf("没投弹不该报功：%+v", claim)
		}
	}
	// 美军零命中永远不报。
	for seed := uint64(1); seed <= 200; seed++ {
		state.RNGState = seed
		if claim := rollClaimedShipResults(&state, "A", 0, 0, 0, 12, 8, claimFleetTypes, "0608", nil); claim.Sunk+claim.Crippled != 0 {
			t.Fatalf("美军零命中不该报功：%+v", claim)
		}
	}

	claims, bigClaims, overReality := 0, 0, 0
	for seed := uint64(1); seed <= 1000; seed++ {
		state.RNGState = seed
		claim := rollClaimedShipResults(&state, "B", 0, 0, 0, 12, 8, claimFleetTypes, "0608", nil)
		if claim.Sunk+claim.Crippled == 0 {
			continue
		}
		claims++
		if claim.Sunk+claim.Crippled < 3 || claim.Sunk+claim.Crippled > 8+3 {
			t.Fatalf("零命中报功应为 3 到目标数+3 艘：%+v", claim)
		}
		if carriersNamed(claim.SunkTypes)+carriersNamed(claim.CrippledTypes) == 0 {
			t.Fatalf("打航母编队却一艘航母都没点名：%+v", claim)
		}
		if carriersNamed(claim.SunkTypes)+carriersNamed(claim.CrippledTypes) >= 4 {
			bigClaims++
		}
		if carriersNamed(claim.SunkTypes)+carriersNamed(claim.CrippledTypes) > 3 {
			overReality++
		}
		for _, group := range []struct {
			count int
			types map[string]int
		}{{claim.Sunk, claim.SunkTypes}, {claim.Crippled, claim.CrippledTypes}} {
			sum := 0
			for _, n := range group.types {
				sum += n
			}
			if sum != group.count {
				t.Fatalf("舰种明细应与宣称数量一致：%d vs %v", group.count, group.types)
			}
		}
	}
	// 零命中报功的概率是 50%：1000 个种子里 300–700 次；报出来的航母数 3–5 艘。
	if claims < 300 || claims > 700 {
		t.Fatalf("日军零命中报功概率应约 50%%，1000 个种子里 %d 次", claims)
	}
	if bigClaims < claims*2/5 {
		t.Fatalf("零命中报功里约一半应是「命中航母四艘以上」，%d 次里只有 %d 次", claims, bigClaims)
	}
	if overReality < claims*2/5 {
		t.Fatalf("目标只有 3 艘航母，日军宣称约一半应超过实际航母数，%d 次里只有 %d 次", claims, overReality)
	}

	// 目标里没有航母（战列舰编队）时，零命中报功不会凭空点出航母。
	battleshipFleet := []string{"BB", "BB", "CA", "DD", "DD"}
	for seed := uint64(1); seed <= 300; seed++ {
		state.RNGState = seed * 0x9E3779B97F4A7C15
		claim := rollClaimedShipResults(&state, "B", 0, 0, 0, 12, len(battleshipFleet), battleshipFleet, "0608", nil)
		if carriersNamed(claim.SunkTypes)+carriersNamed(claim.CrippledTypes) != 0 {
			t.Fatalf("打战列舰编队不该报命中航母：%+v", claim)
		}
	}

	// 有真实战果时，日军的宣称上限也比目标多 3 艘。
	state.RNGState = 424242
	claim := rollClaimedShipResults(&state, "B", 10, 10, 10, 12, 3, claimFleetTypes[:3], "0608", nil)
	if claim.Sunk > 6 || claim.Crippled > 6 {
		t.Fatalf("日军宣称上限应为目标数+3：%+v", claim)
	}
}

func TestClaimedShipResultsTextIsAttackerFavorable(t *testing.T) {
	text := claimedShipResultText(ShipClaim{Sunk: 3, Crippled: 2})
	if !strings.Contains(text, "宣称击沉敌舰3艘（）、重创2艘（）（未确认，需补充侦察核实）") {
		t.Fatalf("宣称文案不对：%q", text)
	}
	text = claimedShipResultText(ShipClaim{Sunk: 1, Crippled: 4, SunkTypes: map[string]int{"CV": 1}, CrippledTypes: map[string]int{"CVL": 3, "CA": 1}})
	if !strings.Contains(text, "宣称击沉敌舰1艘（航母1）、重创4艘（航母3、重巡洋舰1）") || !strings.Contains(text, "未确认") {
		t.Fatalf("宣称应按舰种点名航母：%q", text)
	}
	if claimedShipResultText(ShipClaim{}) != "" {
		t.Fatal("没有宣称就不该生成文案")
	}
	if text := claimTypeBreakdown(map[string]int{"DD": 2, "CV": 2, "BB": 1}); !strings.HasPrefix(text, "航母2") || !strings.Contains(text, "战列舰1") || !strings.HasSuffix(text, "驱逐舰2") {
		t.Fatalf("舰种明细顺序不对：%q", text)
	}
}

// 走真实的空袭流程：日军空袭一支美军航母编队，一发没命中也可能报「命中航母数艘」；
// 宣称只出现在日军自己的战报里，美军和观战者看到的仍是真实的 0 命中。
func TestJapaneseZeroHitStrikeClaimsCarriers(t *testing.T) {
	found := 0
	for seed := uint64(1); seed <= 200 && found < 3; seed++ {
		state := sandboxState(t)
		state.Doctrines = map[string]string{"A": "us", "B": "japan"}
		state.Aircraft = map[string]*AirUnit{
			"strike-a": {AircraftState: AircraftState{ID: "strike-a", Faction: "B", Model: "D3A", Kind: "dive_bomber", Loadout: LoadoutBomb, Status: "attack", Strength: 2, AirCombat: 2, AntiShip: 4, TaskID: "strike-a", TaskKind: "attack", Coord: "0608", TargetCoord: "0608", RemainingRange: 12, MaxRange: 12}, CarrierID: "b-cv-01"},
			"strike-b": {AircraftState: AircraftState{ID: "strike-b", Faction: "B", Model: "B5N", Kind: "torpedo_bomber", Loadout: LoadoutTorpedo, Status: "attack", Strength: 2, AirCombat: 2, AntiShip: 4, TaskID: "strike-a", TaskKind: "attack", Coord: "0608", TargetCoord: "0608", RemainingRange: 12, MaxRange: 12}, CarrierID: "b-cv-01"},
		}
		state.Units["a2-cv-01"].Coord = "0608"
		state.RNGState = seed
		events := resolveAirStrike(&state, "strike-a", "0608")
		if len(state.AirCombats) != 1 {
			t.Fatalf("没有生成空战报告：%+v", events)
		}
		raw := state.AirCombats[0]
		if raw.BombAttempts == 0 {
			// 被防空压得没能投弹：没有投弹就没有战果可吹。
			if raw.ClaimedSunk+raw.ClaimedCrippled != 0 {
				t.Fatalf("没投弹不该报功：%+v", raw.ClaimedSunkTypes)
			}
			continue
		}
		if raw.StrikeHits != 0 || raw.ClaimedSunk+raw.ClaimedCrippled == 0 {
			continue
		}
		found++
		for _, group := range []map[string]int{raw.ClaimedSunkTypes, raw.ClaimedCrippledTypes} {
			if group[""] != 0 {
				t.Fatalf("宣称里出现了没有舰种的舰船：%v", group)
			}
		}
		if raw.ClaimedStrikeHits < raw.ClaimedSunk+raw.ClaimedCrippled {
			t.Fatalf("零命中报功时目击命中数应撑得起宣称的舰船数：hits=%d claim=%d", raw.ClaimedStrikeHits, raw.ClaimedSunk+raw.ClaimedCrippled)
		}
		attackerText := ""
		for _, event := range events {
			if event.Type != "air_combat_resolved" {
				continue
			}
			switch event.Audience {
			case "B":
				attackerText = event.Text
			case "A", "spectator":
				if strings.Contains(event.Text, "宣称击沉敌舰") || strings.Contains(event.Text, "目击命中约") {
					t.Fatalf("日军的一面之词泄露给了 %s：%s", event.Audience, event.Text)
				}
			}
		}
		if !strings.Contains(attackerText, "宣称击沉敌舰") || !strings.Contains(attackerText, "航母") || !strings.Contains(attackerText, "未确认") {
			t.Fatalf("日军零命中报功的战报应点名航母并标注未确认：%q", attackerText)
		}
	}
	if found == 0 {
		t.Fatal("200 个种子里没有出现日军零命中报功的空袭")
	}
}
