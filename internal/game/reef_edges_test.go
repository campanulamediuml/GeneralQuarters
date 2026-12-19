package game

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// reefTestState 是一张 5×5 空海图，只有 0303 上有一艘船，暗礁边由调用方给。
func reefTestState(edges ...string) State {
	gameMap := MapDefinition{Rows: 5, Cols: 5, ReefEdges: edges}
	gameMap.board = compileBoard(gameMap)
	unit := &Unit{ID: "dd", FleetID: "f", Faction: "A", Type: "DD", Name: "测试舰", Coord: "0303",
		Strength: 1, MaxStrength: 1, Card: ShipCard{SpeedClass: "normal"}}
	return State{Map: gameMap, Units: map[string]*Unit{unit.ID: unit}, RNGState: 7}
}

func TestReefEdgeBlocksMovementInBothDirections(t *testing.T) {
	state := reefTestState("0303-0302")
	unit := state.Units["dd"]
	for _, pair := range [][2]string{{"0303", "0302"}, {"0302", "0303"}} {
		if !state.Map.ReefEdgeBlocked(pair[0], pair[1]) {
			t.Fatalf("%s→%s 应被暗礁边拦住", pair[0], pair[1])
		}
		if fleetCanStep(state, pair[0], pair[1], false) {
			t.Fatalf("%s→%s 不应可通行", pair[0], pair[1])
		}
	}
	if state.Map.ReefEdgeBlocked("0303", "0304") || state.Map.ReefEnclosed("0303") {
		t.Fatal("只有一条暗礁边时，0303 不该被当成围死")
	}
	moves := LegalMoves(state, unit)
	if slices.Contains(moves, "0302") {
		t.Fatalf("legal_moves 不该包含暗礁对面的 0302：%v", moves)
	}
	if !slices.Contains(moves, "0304") {
		t.Fatalf("legal_moves 应包含 0304：%v", moves)
	}
	if err := ValidateOrder(state, "A", Order{Type: "SET_MOVE", UnitID: unit.ID, Coord: "0302"}); err == nil {
		t.Fatal("SET_MOVE 穿越暗礁边应被拒绝")
	}
	// 手搭字面量（没编译板子）和编译过的板子结论必须一致。
	literal := MapDefinition{Rows: 5, Cols: 5, ReefEdges: []string{"0302-0303"}}
	if !literal.ReefEdgeBlocked("0303", "0302") || literal.ReefEnclosed("0303") {
		t.Fatal("字面量地图的暗礁边判断和编译版不一致")
	}
}

func TestAutoNavRoutesAroundReefEdge(t *testing.T) {
	state := reefTestState("0303-0302")
	path, ok := shortestFleetPath(state, "0303", "0301", false)
	if !ok || len(path) != 3 {
		t.Fatalf("绕过暗礁边应走 3 格，实际 %v (%v)", path, ok)
	}
	previous := "0303"
	for _, step := range path {
		if state.Map.ReefEdgeBlocked(previous, step) {
			t.Fatalf("航线 %v 跨越了暗礁边 %s→%s", path, previous, step)
		}
		previous = step
	}
	// 撤离选格也不能穿暗礁边。
	unit := state.Units["dd"]
	if next := withdrawStep(state, unit); next == "0302" {
		t.Fatal("撤离走进了暗礁对面的格子")
	}
}

func TestReefEnclosedHexIsUnreachableAndNotDeployable(t *testing.T) {
	state := reefTestState("0202-0201", "0202-0203", "0202-0101", "0202-0301", "0202-0102", "0202-0302")
	if !state.Map.ReefEnclosed("0202") {
		t.Fatal("六面暗礁的 0202 应被围死")
	}
	for _, coord := range []string{"0201", "0303", "0102"} {
		if state.Map.ReefEnclosed(coord) {
			t.Fatalf("%s 不该被围死", coord)
		}
	}
	if fleetTerrainAllowsEntry(state.Map, "0202", false, false) {
		t.Fatal("被围死的格子不应可进入（部署与通行共用这条判定）")
	}
	if submarineCanEnter(state, "0202") {
		t.Fatal("潜艇不应能进入被围死的格子")
	}
	unit := state.Units["dd"]
	unit.Coord = "0202"
	if moves := LegalMoves(state, unit); len(moves) != 0 {
		t.Fatalf("困在暗礁里的船不该有合法移动：%v", moves)
	}
	unit.Coord = "0303"
	if _, ok := shortestFleetPath(state, "0303", "0202", false); ok {
		t.Fatal("不应存在开进围死水洼的航线")
	}
	if fleetTerrainAllowsEntry(state.Map, "0202", false, false) {
		t.Fatal("围死的格子不应是落点")
	}
}

// 机场格旁边的水如果被暗礁封死，不算开阔海洋：没有别的临水格就不能靠泊。
func TestCoastalAirfieldIgnoresReefEnclosedWater(t *testing.T) {
	// 机场 0202；0203 与 0102 是水，互相连通，但除此之外每条出边都是暗礁。
	gameMap := MapDefinition{Rows: 4, Cols: 4, Cells: []MapCell{{Coord: "0202", Terrain: "island"}}, ReefEdges: []string{
		"0203-0204", "0203-0103", "0203-0303", "0203-0302", "0202-0203",
		"0102-0101", "0102-0302", "0102-0103", "0102-0201", "0202-0102",
	}}
	for _, coord := range Neighbors("0202") {
		if coord == "0203" || coord == "0102" {
			continue
		}
		gameMap.Cells = append(gameMap.Cells, MapCell{Coord: coord, Terrain: "island"})
	}
	gameMap.board = compileBoard(gameMap)
	if !gameMap.ReefEnclosed("0203") || !gameMap.ReefEnclosed("0102") {
		t.Fatal("0203/0102 应是被暗礁围死的水洼")
	}
	if fleetTerrainAllowsEntry(gameMap, "0202", false, true) {
		t.Fatal("机场只临围死的水，不应算靠泊目标")
	}
	// 打开一条通向大海的边，就恢复成普通临水机场。
	gameMap.ReefEdges = slices.DeleteFunc(gameMap.ReefEdges, func(edge string) bool { return edge == "0203-0303" })
	gameMap.board = compileBoard(gameMap)
	if !fleetTerrainAllowsEntry(gameMap, "0202", false, true) {
		t.Fatal("水洼通海后机场应可进入")
	}
}

// 双格礁块的外轮廓围出的是两格水洼：两格都进不去，和单格一样按不可进入处理。
func TestReefEnclosedTwoHexPocket(t *testing.T) {
	state := reefTestState(
		"0202-0201", "0202-0101", "0202-0301", "0202-0102", "0202-0302",
		"0203-0204", "0203-0103", "0203-0303", "0203-0102", "0203-0302",
	)
	for _, coord := range []string{"0202", "0203"} {
		if !state.Map.ReefEnclosed(coord) {
			t.Fatalf("%s 应和邻格一起被围死", coord)
		}
		if fleetTerrainAllowsEntry(state.Map, coord, false, false) {
			t.Fatalf("%s 不应可进入", coord)
		}
	}
	if state.Map.ReefEdgeBlocked("0202", "0203") {
		t.Fatal("礁块内部的共用边不是暗礁")
	}
	if state.Map.ReefEnclosed("0102") || fleetTerrainAllowsEntry(state.Map, "0102", false, false) != true {
		t.Fatal("礁块外面的水格不应受影响")
	}
}

func TestSubmarinePatrolDoesNotCrossReefEdge(t *testing.T) {
	state := reefTestState("0303-0302", "0303-0304", "0303-0203", "0303-0204", "0303-0403", "0303-0404")
	sub := &Submarine{ID: "sub", Faction: "B", Coord: "0303", HomeCoord: "0303", Deployed: true}
	for i := 0; i < 300; i++ {
		patrolSubmarine(&state, sub)
		if sub.Coord != "0303" {
			t.Fatalf("潜艇巡逻穿过了暗礁边，来到 %s", sub.Coord)
		}
	}
	// 对照：没有暗礁时同样的巡逻会挪动。
	state = reefTestState()
	for i := 0; i < 300 && sub.Coord == "0303"; i++ {
		patrolSubmarine(&state, sub)
	}
	if sub.Coord == "0303" {
		t.Fatal("没有暗礁时潜艇应在 300 次巡逻里至少挪动过一次")
	}
}

func TestSubDeployRejectsReefEnclosedHex(t *testing.T) {
	state := reefTestState("0202-0201", "0202-0203", "0202-0101", "0202-0301", "0202-0102", "0202-0302")
	state.Phase = PhaseDeploy
	sub := &Submarine{ID: "sub", Faction: "B", Name: "伊号", Deployed: true}
	state.Submarines = map[string]*Submarine{sub.ID: sub}
	if err := validateSubDeploy(state, "B", Order{UnitID: sub.ID, Coord: "0202"}); err == nil {
		t.Fatal("潜艇不应能部署进被暗礁围死的格子")
	}
	if err := validateSubDeploy(state, "B", Order{UnitID: sub.ID, Coord: "0303"}); err != nil {
		t.Fatalf("开阔水面应可部署：%v", err)
	}
}

func TestMapLoadRejectsReefCellsAndBadEdges(t *testing.T) {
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
	write("units/custom.json", `{"id":"custom","version":1,"units":[],"aircraft":[]}`)
	defaults, err := filepath.Abs(filepath.Join("..", "..", "content", "units", AircraftDefaultsFile))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(defaults, filepath.Join(root, "units", AircraftDefaultsFile)); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, cells, edges, wantError string
	}{
		{name: "reef cell", cells: `[{"coord":"0101","terrain":"reef"}]`, edges: `[]`, wantError: "暗礁不再是整格地形"},
		{name: "non adjacent", cells: `[]`, edges: `["0101-0103"]`, wantError: "两个相邻且在图内的格子"},
		{name: "out of bounds", cells: `[]`, edges: `["0101-0104"]`, wantError: "两个相邻且在图内的格子"},
		{name: "same hex", cells: `[]`, edges: `["0101-0101"]`, wantError: "两个相邻且在图内的格子"},
		{name: "duplicate", cells: `[]`, edges: `["0101-0102","0102-0101"]`, wantError: "暗礁边重复"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			write("maps/_fixture/map.json", `{"id":"_fixture","version":1,"rows":3,"cols":3,"cells":`+tc.cells+`,"reef_edges":`+tc.edges+`}`)
			if _, _, _, err := LoadScenario(root, "_fixture"); err == nil || !strings.Contains(err.Error(), tc.wantError) {
				t.Fatalf("应报“%s”，实际 %v", tc.wantError, err)
			}
		})
	}
	// 合法写法：反序也会被规范成正序，重复的规范形式会被拒绝。
	write("maps/_fixture/map.json", `{"id":"_fixture","version":1,"rows":3,"cols":3,"cells":[],"reef_edges":["0201-0101","0101-0202"]}`)
	_, gameMap, _, err := LoadScenario(root, "_fixture")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(gameMap.ReefEdges, []string{"0101-0201", "0101-0202"}) {
		t.Fatalf("暗礁边应规范化：%v", gameMap.ReefEdges)
	}
	if !gameMap.ReefEdgeBlocked("0201", "0101") || gameMap.ReefEnclosed("0101") {
		t.Fatal("规范化后的边应可查询，且 0101 不该被围死")
	}
}
