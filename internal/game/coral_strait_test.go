package game

import "testing"

// 珊瑚海 1919/1920、1924/1925 两块暗礁（外轮廓红线，格子本身是水）、1921 浅滩、1922 开阔水面：
// 暗礁围死的水洼谁都进不去，浅滩只挡含航母的编队，所以运输船有 1921、1922 两条路，
// 航母编队只剩 1922 一个口子。
func TestCoralStraitPassage(t *testing.T) {
	scenario, gameMap, catalog, err := LoadScenario("../../content", "_coral_real")
	if err != nil {
		t.Fatalf("加载剧本失败：%v", err)
	}
	state, err := NewState(scenario, gameMap, catalog, 42)
	if err != nil {
		t.Fatalf("建局失败：%v", err)
	}

	wantTerrain := map[string]Terrain{
		"1919": TerrainWater,
		"1920": TerrainWater,
		"1921": TerrainShoal,
		"1922": TerrainWater,
		"1924": TerrainWater,
		"1925": TerrainWater,
	}
	for coord, want := range wantTerrain {
		if got := terrainAt(state.Map, coord); got != want {
			t.Fatalf("%s 地形是 %s，期望 %s", coord, got, want)
		}
	}

	// 运输船（不含航母的编队）：1921、1922 都能过。
	for _, coord := range []string{"1921", "1922"} {
		if !fleetTerrainAllowsEntry(state.Map, coord, false, false) {
			t.Fatalf("运输队进不了 %s", coord)
		}
	}
	// 航母编队：只有 1922 能过，浅滩 1921 挡下。
	if !fleetTerrainAllowsEntry(state.Map, "1922", true, false) {
		t.Fatal("航母编队进不了 1922，水道断头了")
	}
	if fleetTerrainAllowsEntry(state.Map, "1921", true, false) {
		t.Fatal("航母编队可以进浅滩 1921，浅滩没拦住航母")
	}
	// 暗礁外轮廓：相邻两格共用边不画线，其余每条边都是红线。
	for _, edge := range [][2]string{{"1919", "1820"}, {"1919", "2019"}, {"1920", "1921"}, {"1924", "1923"}, {"1925", "1926"}, {"1921", "1920"}} {
		if !state.Map.ReefEdgeBlocked(edge[0], edge[1]) || !state.Map.ReefEdgeBlocked(edge[1], edge[0]) {
			t.Fatalf("%s-%s 应是暗礁边", edge[0], edge[1])
		}
	}
	if state.Map.ReefEdgeBlocked("1919", "1920") || state.Map.ReefEdgeBlocked("1924", "1925") {
		t.Fatal("同一块暗礁内部的共用边不该是红线")
	}
	// 浅滩和开阔水面之间没有暗礁。
	if state.Map.ReefEdgeBlocked("1922", "1921") {
		t.Fatal("1921-1922 不该是暗礁边")
	}
	// 暗礁围死的水洼对谁都是死路。
	for _, coord := range []string{"1919", "1920", "1924", "1925"} {
		if !state.Map.ReefEnclosed(coord) {
			t.Fatalf("%s 应被暗礁围死", coord)
		}
		if fleetTerrainAllowsEntry(state.Map, coord, false, false) {
			t.Fatalf("运输队能进暗礁 %s", coord)
		}
		if fleetTerrainAllowsEntry(state.Map, coord, true, false) {
			t.Fatalf("航母编队能进暗礁 %s", coord)
		}
	}
}
