package game

import (
	"os"
	"path/filepath"
	"testing"
)

// macOS 拷过来的舰卡目录会带 ._xxx.json 资源分叉文件：必须跳过，否则一张卡解析失败整个目录都加载不出来，
// 剧本里引用具名舰（"ship": "shokaku"）就会报"单位定义不存在"。
func TestLoadShipCardsSkipsAppleDoubleFiles(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("._shokaku.json", "\x00\x05\x16\x07garbage")
	write(".hidden.json", `{"id": "hidden"}`)
	write("shokaku.json", `{"id": "shokaku", "name": "翔鹤"}`)
	if err := os.Mkdir(filepath.Join(dir, "nested.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	ships, err := loadShipCards(dir)
	if err != nil {
		t.Fatalf("loadShipCards 失败：%v", err)
	}
	if len(ships) != 1 || ships[0].ID != "shokaku" {
		t.Fatalf("应只加载 shokaku 一张卡，实际 %+v", ships)
	}
	// 真正的舰卡坏了要报错，不能悄悄当成没有舰卡。
	write("broken.json", "{not json")
	if _, err := loadShipCards(dir); err == nil {
		t.Fatal("舰卡解析失败时应返回错误")
	}
}

func TestLoadScenarioPropagatesShipCardErrors(t *testing.T) {
	content := t.TempDir()
	for _, path := range []string{"scenarios/_t", "maps/_t", "units/ships"} {
		if err := os.MkdirAll(filepath.Join(content, path), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path, body string) {
		if err := os.WriteFile(filepath.Join(content, path), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("scenarios/_t/scenario.json", `{"id": "_t", "units": "sandbox", "deployments": [{"ship": "shokaku"}]}`)
	write("maps/_t/map.json", `{"id": "_t", "rows": 2, "cols": 2}`)
	write("units/sandbox.json", `{"id": "sandbox", "version": 1, "units": [], "air": {}}`)
	write("units/aircraft_defaults.json", `{}`)
	write("units/ships/broken.json", "{not json")
	if _, _, _, err := LoadScenario(content, "_t"); err == nil {
		t.Fatal("舰卡目录解析失败时 LoadScenario 应报错，而不是悄悄丢掉所有具名舰卡")
	}
}
