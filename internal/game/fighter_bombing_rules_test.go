package game

import (
	"strings"
	"testing"
)

func TestFighterBombCapabilityAndAttackValues(t *testing.T) {
	for _, scenarioID := range []string{"_coral_real", "_midway", "_marianas", "_symmetric"} {
		t.Run(scenarioID, func(t *testing.T) {
			_, _, catalog, err := LoadScenario("../../content", scenarioID)
			if err != nil {
				t.Fatal(err)
			}
			fighters, capable := 0, 0
			for _, definition := range catalog.Air {
				if definition.Kind != "fighter" {
					continue
				}
				fighters++
				if definition.AntiGround != 0 || definition.AntiShip != 0 {
					t.Fatalf("%s基础对地/对舰应为0，实际%d/%d", definition.Model, definition.AntiGround, definition.AntiShip)
				}
				options := LoadoutOptionsFor(definition.Kind, false, definition.AntiGround, definition.AntiShip, definition.BombCapable, definition.TorpedoCapable)
				if containsLoadout(options, LoadoutBomb) {
					t.Fatalf("%s不应出现重型炸弹选项", definition.Model)
				}
				if err := ValidateLoadoutFor(definition.Kind, false, 0, 0, LoadoutBomb, definition.BombCapable, false); err == nil {
					t.Fatalf("%s不应通过重型炸弹校验", definition.Model)
				}
				if !definition.BombCapable {
					if containsLoadout(options, LoadoutBombTank) {
						t.Fatalf("%s没有炸弹挂架却出现普通炸弹", definition.Model)
					}
					continue
				}
				capable++
				if !containsLoadout(options, LoadoutBombTank) {
					t.Fatalf("%s应提供炸弹＋副油箱选项", definition.Model)
				}
				if err := ValidateLoadoutFor(definition.Kind, false, 0, 0, LoadoutBombTank, true, false); err != nil {
					t.Fatalf("%s基础攻击为0仍应能挂普通炸弹：%v", definition.Model, err)
				}
				if got := EffectiveAntiGround(definition.Kind, LoadoutBombTank, 0); got != 1 {
					t.Fatalf("%s普通炸弹对地应为1，实际%d", definition.Model, got)
				}
				if got := EffectiveAntiShip(definition.Kind, LoadoutBombTank, 0); got != 1 {
					t.Fatalf("%s普通炸弹对舰应为1，实际%d", definition.Model, got)
				}
				if reason := loadoutTaskMismatch(definition.Kind, "attack", StrikeTargetShip, LoadoutBombTank); reason != "" {
					t.Fatalf("挂弹战斗机被误报为护航：%s", reason)
				}
			}
			if fighters == 0 || capable == 0 {
				t.Fatalf("剧本应同时包含战斗机和可挂弹战斗机：%d/%d", fighters, capable)
			}
		})
	}
}

func TestZeroBombCapabilityDependsOnScenario(t *testing.T) {
	for _, test := range []struct {
		scenario string
		capable  bool
	}{
		{scenario: "_midway", capable: false},
		{scenario: "_marianas", capable: true},
	} {
		t.Run(test.scenario, func(t *testing.T) {
			_, _, catalog, err := LoadScenario("../../content", test.scenario)
			if err != nil {
				t.Fatal(err)
			}
			found := 0
			for _, definition := range catalog.Air {
				if definition.Kind != "fighter" || !strings.Contains(definition.Model, "零战") {
					continue
				}
				found++
				if definition.BombCapable != test.capable {
					t.Fatalf("%s bomb_capable=%v，期望%v", definition.Model, definition.BombCapable, test.capable)
				}
				options := LoadoutOptionsFor(definition.Kind, false, 0, 0, definition.BombCapable, false)
				if containsLoadout(options, LoadoutBombTank) != test.capable {
					t.Fatalf("%s普通炸弹选项与剧本能力不符：%v", definition.Model, options)
				}
			}
			if found == 0 {
				t.Fatal("剧本中没有找到零战")
			}
		})
	}
}
