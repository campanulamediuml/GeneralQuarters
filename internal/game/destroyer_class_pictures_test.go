package game

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 西姆斯级有自己的剪影，不再借用 USA_DD1 那张美军通用驱逐舰剪影；
// 反过来也别让别的舰级拿它来用。它的舰级在各单位库里写成“西姆斯级”或“西姆斯级驱逐舰”。
func TestSimsClassUsesItsOwnSilhouette(t *testing.T) {
	const picture = "misc/image/ship/library/uss-DD3-sims.png"
	if _, err := os.Stat(filepath.Join("..", "..", "content", picture)); err != nil {
		t.Fatalf("西姆斯级剪影文件不存在：%v", err)
	}
	checked := 0
	for _, scenarioID := range []string{"_symmetric", "_marianas", "_marianas_historical", "_midway", "_santa_cruz", "_coral_real"} {
		_, _, catalog, err := LoadScenario("../../content", scenarioID)
		if err != nil {
			t.Fatalf("加载 %s 失败：%v", scenarioID, err)
		}
		for _, unit := range catalog.Units {
			isSims := strings.HasPrefix(unit.Card.Class, "西姆斯级")
			switch {
			case isSims && unit.Picture != picture:
				t.Errorf("%s %s（%s，%s）是西姆斯级，应使用本级剪影 %s，实际 %s", scenarioID, unit.Name, unit.ID, unit.Card.Class, picture, unit.Picture)
			case !isSims && unit.Picture == picture:
				t.Errorf("%s %s（%s，%s）不是西姆斯级，不应使用西姆斯级剪影", scenarioID, unit.Name, unit.ID, unit.Card.Class)
			}
			if isSims {
				checked++
			}
		}
	}
	if checked == 0 {
		t.Fatal("没有在任何剧本里读到西姆斯级单位")
	}
}
