package game

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 九七舰攻、九九舰爆的基础航程在各剧本里统一为 17。这两型是日军早期的主力攻击机，
// 珊瑚海、中途岛、圣克鲁斯、马里亚纳和对战沙盒各有一份定义，改一处容易漏掉其余的。
func TestJapaneseEarlyAttackAircraftRange(t *testing.T) {
	root := filepath.Join("..", "..", "content", "units")
	checked := 0
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".json") {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var catalog struct {
			Aircraft []struct {
				ID    string `json:"id"`
				Model string `json:"model"`
				Range int    `json:"range"`
			} `json:"aircraft"`
		}
		if err := json.Unmarshal(raw, &catalog); err != nil {
			return err
		}
		for _, aircraft := range catalog.Aircraft {
			if !strings.Contains(aircraft.Model, "九七舰攻") && !strings.Contains(aircraft.Model, "九九舰爆") {
				continue
			}
			checked++
			if aircraft.Range != 17 {
				t.Errorf("%s %s 的基础航程应为 17，实际 %d", path, aircraft.Model, aircraft.Range)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked < 12 {
		t.Fatalf("应读到各剧本里的九七舰攻和九九舰爆，实际 %d 条", checked)
	}
}
