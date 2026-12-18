package game

import (
	"os"
	"path/filepath"
	"testing"
)

// TestAircraftDefaultsSharedAcrossScenarios 正式默认机型库里的 F6F / F4F 是各剧本共用的底数：
// 珊瑚海、中途岛、马里亚纳的 units 文件只留引用，载入后拿到的就是默认值；剧本自带的机型不受影响。
func TestAircraftDefaultsSharedAcrossScenarios(t *testing.T) {
	cases := []struct {
		scenario string
		id       string
		want     AircraftDefinition
		ownID    string
		own      AircraftDefinition
	}{
		{"_coral_real", "fighter",
			AircraftDefinition{Model: "F4F 野猫", Name: "战斗机", Kind: "fighter", Range: 13, Strength: 2, AirCombat: 2, BombCapable: true},
			"dive_bomber", AircraftDefinition{Model: "SBD 无畏", Range: 14, Strength: 2}},
		{"_midway", "f4f3",
			AircraftDefinition{Model: "F4F-3 野猫", Name: "陆基战斗机", Kind: "fighter", Range: 13, Strength: 2, AirCombat: 2, BombCapable: true, AirfieldOnly: true},
			"f2a", AircraftDefinition{Model: "F2A-3 水牛", Range: 11, Strength: 2}},
		{"_marianas_historical", "f6f",
			AircraftDefinition{Model: "F6F-5 地狱猫", Name: "战斗机", Kind: "fighter", Range: 15, Strength: 3, AirCombat: 5, BombCapable: true, Picture: "misc/image/aircraft/f6f.png"},
			"fm2", AircraftDefinition{Model: "FM-2 野猫", Range: 16, Strength: 3}},
	}
	for _, tc := range cases {
		_, _, catalog, err := LoadScenario(filepath.Join("..", "..", "content"), tc.scenario)
		if err != nil {
			t.Fatalf("载入 %s 失败：%v", tc.scenario, err)
		}
		index, err := indexAircraftDefinitions(catalog)
		if err != nil {
			t.Fatal(err)
		}
		got, ok := index.lookup("A", tc.id)
		if !ok {
			t.Fatalf("%s 应从默认机型库拿到 %s", tc.scenario, tc.id)
		}
		if got.Model != tc.want.Model || got.Name != tc.want.Name || got.Kind != tc.want.Kind || got.Range != tc.want.Range ||
			got.Strength != tc.want.Strength || got.AirCombat != tc.want.AirCombat || got.BombCapable != tc.want.BombCapable ||
			got.AirfieldOnly != tc.want.AirfieldOnly || (tc.want.Picture != "" && got.Picture != tc.want.Picture) {
			t.Fatalf("%s 的 %s 应为 %+v，实际 %+v", tc.scenario, tc.id, tc.want, got)
		}
		own, ok := index.lookup("A", tc.ownID)
		if !ok || own.Model != tc.own.Model || own.Range != tc.own.Range || own.Strength != tc.own.Strength {
			t.Fatalf("%s 自带的 %s 不应被默认库改写，实际 %+v", tc.scenario, tc.ownID, own)
		}
	}
	// 中途岛的舰载战斗机沿用默认数值，只把名称改成 F4F-4。
	_, _, midway, err := LoadScenario(filepath.Join("..", "..", "content"), "_midway")
	if err != nil {
		t.Fatal(err)
	}
	index, _ := indexAircraftDefinitions(midway)
	fighter, _ := index.lookup("A", "fighter")
	if fighter.Model != "F4F-4 野猫" || fighter.Name != "舰载战斗机" || fighter.Range != 13 || fighter.Strength != 2 || fighter.Kind != "fighter" || !fighter.BombCapable {
		t.Fatalf("中途岛战斗机应只覆盖名称、其余沿用默认值，实际 %+v", fighter)
	}
}

// TestAircraftDefaultsPartialOverride 剧本条目只写要改的字段时，其余字段沿用默认值；
// 没写进剧本的默认机型不进目录。
func TestAircraftDefaultsPartialOverride(t *testing.T) {
	root := aircraftDefaultsRoot(t, true, `[{
  "id": "f6f", "faction": "A", "range": 12, "model": "F6F-5 地狱猫"
 }]`)
	_, _, catalog, err := LoadScenario(root, "_fixture")
	if err != nil {
		t.Fatal(err)
	}
	index, err := indexAircraftDefinitions(catalog)
	if err != nil {
		t.Fatal(err)
	}
	f6f, ok := index.lookup("A", "f6f")
	if !ok {
		t.Fatal("剧本引用了 f6f，合并后应存在")
	}
	if f6f.Range != 12 || f6f.Model != "F6F-5 地狱猫" {
		t.Fatalf("剧本条目应覆盖航程与型号，实际 %+v", f6f)
	}
	if f6f.Name != "战斗机" || f6f.Strength != 3 || f6f.AirCombat != 5 || !f6f.BombCapable || f6f.Picture != "misc/image/aircraft/f6f.png" || f6f.Kind != "fighter" {
		t.Fatalf("剧本没写的字段应沿用默认值，实际 %+v", f6f)
	}
	for _, id := range []string{"fighter", "f4f3"} {
		if _, ok := index.lookup("A", id); ok {
			t.Fatalf("剧本没引用的默认机型 %s 不应进入目录", id)
		}
	}
}

// TestAircraftDefaultsOptionalAndValidated 没有默认库时按旧方式工作；默认库写坏、条目重复、
// 引用找不到默认定义都要报错，而不是带病开局。
func TestAircraftDefaultsOptionalAndValidated(t *testing.T) {
	full := `[{"id":"f6f","faction":"A","name":"战斗机","model":"F6F-5","kind":"fighter","strength":3,"range":17,"air_combat":5}]`
	reference := `[{"id":"f6f","faction":"A"}]`

	_, _, catalog, err := LoadScenario(aircraftDefaultsRoot(t, false, full), "_fixture")
	if err != nil {
		t.Fatalf("没有默认库时应正常载入：%v", err)
	}
	if len(catalog.Air) != 1 || catalog.Air[0].Range != 17 {
		t.Fatalf("没有默认库时机型应原样保留，实际 %+v", catalog.Air)
	}
	if _, _, _, err := LoadScenario(aircraftDefaultsRoot(t, false, reference), "_fixture"); err == nil {
		t.Fatal("没有默认库时只写引用的机型应报错")
	}

	root := aircraftDefaultsRoot(t, true, full)
	writeDefaults(t, root, `{"aircraft": [`)
	if _, _, _, err := LoadScenario(root, "_fixture"); err == nil {
		t.Fatal("默认库写坏时应报错")
	}
	writeDefaults(t, root, `{"aircraft":[{"id":"f6f","faction":"A"},{"id":"f6f","faction":"A","range":15}]}`)
	if _, _, _, err := LoadScenario(root, "_fixture"); err == nil {
		t.Fatal("默认机型重复时应报错")
	}
	writeDefaults(t, root, `{"aircraft":[{"id":"f4f","faction":"A","range":13}]}`)
	_, _, catalog, err = LoadScenario(root, "_fixture")
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog.Air) != 1 || catalog.Air[0].Range != 17 || catalog.Air[0].ID != "f6f" {
		t.Fatalf("未被引用的默认机型不应影响剧本机型，实际 %+v", catalog.Air)
	}
	if _, _, _, err := LoadScenario(aircraftDefaultsRoot(t, true, `[{"id":"nosuch","faction":"A"}]`), "_fixture"); err == nil {
		t.Fatal("引用的机型在默认库里没有定义时应报错")
	}
	writeDefaults(t, root, `{"aircraft":[{"id":"f6f","faction":"A","name":"战斗机","model":"F6F-5 地狱猫","kind":"fighter","strength":3,"range":15,"air_combat":5}]}`)
	_, _, catalog, err = LoadScenario(aircraftDefaultsRoot(t, true, reference), "_fixture")
	if err != nil {
		t.Fatal(err)
	}
	if catalog.Air[0].Range != 15 || catalog.Air[0].Name != "战斗机" {
		t.Fatalf("纯引用应完整拿到默认定义，实际 %+v", catalog.Air[0])
	}
}

// aircraftDefaultsRoot 搭一个最小内容目录：剧本只引用一份自定义单位文件，
// units/ 里只放这份文件，默认机型库按需以软链接入（withDefaults），舰船卡不需要。
func aircraftDefaultsRoot(t *testing.T, withDefaults bool, aircraft string) string {
	t.Helper()
	root := t.TempDir()
	write := func(rel, text string) {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("scenarios/_fixture/scenario.json", `{"id":"_fixture","version":1,"units":"custom","deployments":[]}`)
	write("maps/_fixture/map.json", `{"id":"_fixture","version":1,"rows":2,"cols":2,"cells":[]}`)
	write("units/custom.json", `{"id":"custom","version":1,"units":[],"aircraft":`+aircraft+`}`)
	if withDefaults {
		defaults, err := filepath.Abs(filepath.Join("..", "..", "content", "units", AircraftDefaultsFile))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(defaults, filepath.Join(root, "units", AircraftDefaultsFile)); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// writeDefaults 把默认机型库换成给定内容，专供校验用例。
func writeDefaults(t *testing.T, root, text string) {
	t.Helper()
	path := filepath.Join(root, "units", AircraftDefaultsFile)
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}
