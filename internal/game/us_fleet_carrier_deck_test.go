package game

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type deckLengthUnit struct {
	ID      string `json:"id"`
	Faction string `json:"faction"`
	Type    string `json:"type"`
	Name    string `json:"name"`
	Card    struct {
		Class        string `json:"class"`
		DeckCapacity int    `json:"deck_capacity"`
	} `json:"card"`
}

// 美军舰队航母的甲板利用率高：埃塞克斯级、约克城级、列克星敦级的甲板长度是 10，
// 独立级和护航航母不跟着改，日军各型保持原值。
func TestUSFleetCarrierDeckLengths(t *testing.T) {
	root := filepath.Join("..", "..", "content", "units")
	fleetClasses := map[string]bool{"埃塞克斯级": true, "约克城级": true, "列克星敦级": true}
	checked := 0
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".json") {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		units := []deckLengthUnit{}
		// 单位库是带 units 列表的对象；具名舰卡（content/units/ships）是单个单位。
		var catalog struct {
			Units []deckLengthUnit `json:"units"`
		}
		if err := json.Unmarshal(raw, &catalog); err == nil && len(catalog.Units) > 0 {
			units = catalog.Units
		} else {
			single := deckLengthUnit{}
			if err := json.Unmarshal(raw, &single); err == nil && single.ID != "" {
				units = append(units, single)
			}
		}
		for _, unit := range units {
			rel, _ := filepath.Rel(root, path)
			class, deck := unit.Card.Class, unit.Card.DeckCapacity
			if class == "" || deck < 4 {
				continue
			}
			label := rel + " " + unit.Name + "（" + class + "）"
			switch {
			case fleetClasses[class]:
				if deck != 10 {
					t.Errorf("美军舰队航母的甲板长度应为 10：%s 实际 %d", label, deck)
				}
				checked++
			case unit.Faction == "A" && unit.Type == "CVL":
				if deck != 6 {
					t.Errorf("独立级不属于舰队航母，甲板长度应保持 6：%s 实际 %d", label, deck)
				}
			case unit.Faction == "A" && unit.Type == "CVE":
				if deck != 4 {
					t.Errorf("护航航母不属于舰队航母，甲板长度应保持 4：%s 实际 %d", label, deck)
				}
			case unit.Faction == "B":
				if deck > 8 {
					t.Errorf("日军航母的甲板长度不应改动：%s 实际 %d", label, deck)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked < 20 {
		t.Fatalf("应读到各剧本里的美军舰队航母，实际 %d 艘", checked)
	}
}
