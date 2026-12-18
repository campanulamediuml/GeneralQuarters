package game

import (
	"reflect"
	"testing"
)

// 衣阿华级是 33 节的超级战舰：8 生命 7 损管、依阿华级剪影；
// 南达科他级与北卡罗来纳级是 27 节上下的条约舰：6 生命 6 损管；武藏与大和同型同卡。
func TestBattleshipCardsAcrossScenarios(t *testing.T) {
	scenarioUnits := func(scenarioID string) map[string]UnitDefinition {
		t.Helper()
		_, _, catalog, err := LoadScenario("../../content", scenarioID)
		if err != nil {
			t.Fatalf("加载 %s 失败：%v", scenarioID, err)
		}
		units := map[string]UnitDefinition{}
		for _, unit := range catalog.Units {
			units[unit.ID] = unit
		}
		return units
	}

	for _, scenarioID := range []string{"_symmetric", "_marianas", "_marianas_historical"} {
		units := scenarioUnits(scenarioID)
		for id, unit := range units {
			class := unit.Card.Class
			switch class {
			case "依阿华级":
				if unit.Strength != 8 || unit.Card.DamageControl != 7 {
					t.Fatalf("%s %s（%s）应为 8 生命 7 损管，实际 %d/%d", scenarioID, unit.Name, id, unit.Strength, unit.Card.DamageControl)
				}
				if unit.Picture != "misc/image/ship/library/USA_BB8_ship.png" {
					t.Fatalf("%s %s 应用依阿华级素材，实际 %s", scenarioID, unit.Name, unit.Picture)
				}
				cycle := unit.Card.MoveCycle
				if len(cycle) == 0 {
					t.Fatalf("%s %s 缺少移动节奏", scenarioID, unit.Name)
				}
				total := 0
				for _, step := range cycle {
					total += step
				}
				knots := 75 * float64(len(cycle)) / float64(total)
				if knots < 32 || knots > 34 {
					t.Fatalf("%s %s 应约 33 节，实际 %.1f 节（cycle=%v）", scenarioID, unit.Name, knots, cycle)
				}
			case "南达科他级", "北卡罗来纳级":
				if unit.Strength != 6 || unit.Card.DamageControl != 6 {
					t.Fatalf("%s %s（%s）应为 6 生命 6 损管，实际 %d/%d", scenarioID, unit.Name, id, unit.Strength, unit.Card.DamageControl)
				}
			case "大和级":
				if unit.Strength != 8 || unit.Card.MainGunCount != 9 || unit.Card.MainGunCaliber != 18 {
					t.Fatalf("%s %s 应为 8 生命 9×18 寸，实际 %d、%d×%.1f", scenarioID, unit.Name, unit.Strength, unit.Card.MainGunCount, unit.Card.MainGunCaliber)
				}
				if unit.Picture != "misc/image/ship/library/JAP_BB5_ship.png" {
					t.Fatalf("%s %s 应用大和级素材，实际 %s", scenarioID, unit.Name, unit.Picture)
				}
			}
		}
	}

	// 对称海域的武藏过去被误写成南达科他级之外的"长门级"：必须与自身剧本里的大和完全同卡。
	units := scenarioUnits("_symmetric")
	yamato := units["sym-b-bb-01"]
	musashi := units["sym-b-bb-02"]
	if yamato.Name != "大和" || musashi.Name != "武藏" {
		t.Fatalf("对称海域战列舰编成变化：%s/%s", yamato.Name, musashi.Name)
	}
	if !reflect.DeepEqual(yamato.Card, musashi.Card) || yamato.Strength != musashi.Strength || yamato.Picture != musashi.Picture {
		t.Fatalf("武藏与大和应同型同卡：大和=%+v 武藏=%+v", yamato.Card, musashi.Card)
	}
}
