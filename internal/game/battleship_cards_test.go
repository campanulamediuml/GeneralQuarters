package game

import (
	"reflect"
	"testing"
)

// 战列舰生命按年代分档，战列巡洋舰最低：
// 大和级 9、依阿华级 8、条约舰（北卡罗来纳级、南达科他级、长门级）7、
// 日美老式战列舰（扶桑、伊势、宾夕法尼亚、新墨西哥、田纳西、科罗拉多）6、金刚级 5。
// 剪影必须用本级素材：北卡罗来纳级 BB7-1、南达科他级 BB7-2，不能混用。
var battleshipStrengthTiers = map[string]int{
	"大和级":    9,
	"依阿华级":   8,
	"北卡罗来纳级": 7,
	"南达科他级":  7,
	"长门级":    7,
	"扶桑级":    6,
	"伊势级":    6,
	"宾夕法尼亚级": 6,
	"新墨西哥级":  6,
	"田纳西级":   6,
	"科罗拉多级":  6,
	"金刚级":    5,
}

var battleshipClassPictures = map[string]string{
	"大和级":    "misc/image/ship/library/JAP_BB5_ship.png",
	"依阿华级":   "misc/image/ship/library/USA_BB8_ship.png",
	"北卡罗来纳级": "misc/image/ship/library/USA_BB7-1_ship.png",
	"南达科他级":  "misc/image/ship/library/USA_BB7-2_ship.png",
	"长门级":    "misc/image/ship/library/JAP_BB4_ship.png",
	"扶桑级":    "misc/image/ship/library/JAP_BB1_ship.png",
	"伊势级":    "misc/image/ship/library/JAP_BB2_ship.png",
	"宾夕法尼亚级": "misc/image/ship/library/USA_BB3_ship.png",
	"新墨西哥级":  "misc/image/ship/library/USA_BB4_ship.png",
	"田纳西级":   "misc/image/ship/library/USA_BB5_ship.png",
	"科罗拉多级":  "misc/image/ship/library/USA_BB6_ship.png",
	"金刚级":    "misc/image/ship/library/JAP_BC1_ship.png",
}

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

	for _, scenarioID := range []string{"_symmetric", "_marianas", "_marianas_historical", "_midway", "_santa_cruz", "_coral_real"} {
		units := scenarioUnits(scenarioID)
		for id, unit := range units {
			class := unit.Card.Class
			tier, ok := battleshipStrengthTiers[class]
			if !ok {
				continue
			}
			if unit.Strength != tier {
				t.Fatalf("%s %s（%s，%s）应为 %d 生命，实际 %d", scenarioID, unit.Name, id, class, tier, unit.Strength)
			}
			if picture := battleshipClassPictures[class]; unit.Picture != picture {
				t.Fatalf("%s %s（%s，%s）应使用本级剪影 %s，实际 %s", scenarioID, unit.Name, id, class, picture, unit.Picture)
			}
			if unit.Type == "BC" && class != "金刚级" || unit.Type == "BB" && class == "金刚级" && scenarioID != "_midway" {
				t.Fatalf("%s %s（%s）舰种 %s 与级别 %s 不符", scenarioID, unit.Name, id, unit.Type, class)
			}
			switch class {
			case "依阿华级":
				if unit.Card.DamageControl != 7 {
					t.Fatalf("%s %s（%s）应为 7 损管，实际 %d", scenarioID, unit.Name, id, unit.Card.DamageControl)
				}
				cycle := unit.Card.MoveCycle
				total := 0
				for _, step := range cycle {
					total += step
				}
				if len(cycle) == 0 {
					t.Fatalf("%s %s 缺少移动节奏", scenarioID, unit.Name)
				}
				knots := 75 * float64(len(cycle)) / float64(total)
				if knots < 32 || knots > 34 {
					t.Fatalf("%s %s 应约 33 节，实际 %.1f 节（cycle=%v）", scenarioID, unit.Name, knots, cycle)
				}
			case "北卡罗来纳级", "南达科他级":
				if unit.Card.DamageControl != 6 {
					t.Fatalf("%s %s（%s）应为 6 损管，实际 %d", scenarioID, unit.Name, id, unit.Card.DamageControl)
				}
			case "大和级":
				if unit.Card.MainGunCount != 9 || unit.Card.MainGunCaliber != 18 {
					t.Fatalf("%s %s 应为 9×18 寸，实际 %d×%.1f", scenarioID, unit.Name, unit.Card.MainGunCount, unit.Card.MainGunCaliber)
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
