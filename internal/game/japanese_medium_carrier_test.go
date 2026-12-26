package game

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

var (
	// japaneseMediumCarriers 是同一档的中型航母：飞龙、苍龙、云龙级，以及各自在船卡上印的升降机数
	// （云龙级是 2 台，设计时取消了中部升降机；飞龙、苍龙是 3 台）。
	japaneseMediumCarriers = map[string]int{"云龙": 2, "天城": 2, "葛城": 2, "阿苏": 2, "飞龙": 3, "苍龙": 3}
	// 这一档航母定下的数：2 生命、2 损管、甲板长度 7、机库 16 个算子。
	japaneseMediumCarrierStrength, japaneseMediumCarrierDamageControl = 2, 2
	japaneseMediumCarrierDeck, japaneseMediumCarrierHangar            = 7, 16
)

// 这些舰分布在马里亚纳、中途岛和对称海域三个单位库里，每个库里的船卡都得是同一套数。
func TestJapaneseMediumCarrierCatalogStats(t *testing.T) {
	root := filepath.Join("..", "..", "content", "units")
	checked := map[string]bool{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".json") {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var catalog struct {
			Units []struct {
				Name     string `json:"name"`
				Type     string `json:"type"`
				Strength int    `json:"strength"`
				Card     struct {
					DamageControl  int `json:"damage_control"`
					DeckCapacity   int `json:"deck_capacity"`
					HangarCapacity int `json:"hangar_capacity"`
					ElevatorCount  int `json:"elevator_count"`
				} `json:"card"`
			} `json:"units"`
		}
		if err := json.Unmarshal(raw, &catalog); err != nil {
			return err
		}
		for _, unit := range catalog.Units {
			elevators, ok := japaneseMediumCarriers[unit.Name]
			if !ok || unit.Type != "CV" {
				continue
			}
			card := unit.Card
			if unit.Strength != japaneseMediumCarrierStrength || card.DamageControl != japaneseMediumCarrierDamageControl ||
				card.DeckCapacity != japaneseMediumCarrierDeck || card.HangarCapacity != japaneseMediumCarrierHangar || card.ElevatorCount != elevators {
				t.Errorf("%s %s：生命 %d / 损管 %d / 甲板 %d / 机库 %d / 升降机 %d，期望 %d / %d / %d / %d / %d",
					filepath.Base(path), unit.Name, unit.Strength, card.DamageControl, card.DeckCapacity, card.HangarCapacity, card.ElevatorCount,
					japaneseMediumCarrierStrength, japaneseMediumCarrierDamageControl, japaneseMediumCarrierDeck, japaneseMediumCarrierHangar, elevators)
			}
			checked[unit.Name] = true
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for name := range japaneseMediumCarriers {
		if !checked[name] {
			t.Errorf("没有在 %s 下读到 %s", root, name)
		}
	}
}

// 单位库不等于对局里用到的数：剧本可以在部署项上覆盖机库、甲板、生命、损管和升降机，
// 中途岛就给每艘航母单写了机库。这里用引擎把每份剧本真实加载一遍，查这五艘舰实际生效的值。
func TestJapaneseMediumCarrierEffectiveStatsInEveryScenario(t *testing.T) {
	contentDir := filepath.Join("..", "..", "content")
	entries, err := os.ReadDir(filepath.Join(contentDir, "scenarios"))
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, entry := range entries {
		scenarioID := entry.Name()
		if !entry.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(contentDir, "scenarios", scenarioID, "scenario.json")); err != nil {
			continue
		}
		scenario, gameMap, catalog, err := LoadScenario(contentDir, scenarioID)
		if err != nil {
			t.Fatalf("载入 %s 失败：%v", scenarioID, err)
		}
		state, err := NewState(scenario, gameMap, catalog, 1)
		if err != nil {
			t.Fatalf("建立 %s 对局失败：%v", scenarioID, err)
		}
		carriers := map[string]*Unit{}
		for _, unit := range state.Units {
			if _, ok := japaneseMediumCarriers[unit.Name]; ok {
				carriers[unit.Name] = unit
			}
		}
		names := make([]string, 0, len(carriers))
		for name := range carriers {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			unit := carriers[name]
			found[name] = true
			card := unit.Card
			if unit.MaxStrength != japaneseMediumCarrierStrength || card.DamageControl != japaneseMediumCarrierDamageControl ||
				card.DeckCapacity != japaneseMediumCarrierDeck || card.HangarCapacity != japaneseMediumCarrierHangar || card.ElevatorCount != japaneseMediumCarriers[name] {
				t.Errorf("%s %s：生命 %d / 损管 %d / 甲板 %d / 机库 %d / 升降机 %d，期望 %d / %d / %d / %d / %d",
					scenarioID, name, unit.MaxStrength, card.DamageControl, card.DeckCapacity, card.HangarCapacity, card.ElevatorCount,
					japaneseMediumCarrierStrength, japaneseMediumCarrierDamageControl, japaneseMediumCarrierDeck, japaneseMediumCarrierHangar, japaneseMediumCarriers[name])
			}
		}
	}
	for name := range japaneseMediumCarriers {
		if !found[name] {
			t.Errorf("没有任何剧本部署 %s，生效值没查到", name)
		}
	}
}
