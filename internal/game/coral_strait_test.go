package game

import "testing"

// 珊瑚海 1919/1920、1924/1925 原是两块暗礁格，现在是沿第 19 行北边界画的红色锯齿线：
// 线本身不占格子，线两侧都是水；1921 浅滩、1922 开阔水面是两段线之间的海峡。
// 浅滩只挡含航母的编队，所以运输船有 1921、1922 两条路，航母编队只剩 1922 一个口子。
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
	// 暗礁线：原暗礁格的北边界（NW+NE 两条边首尾相接）都是红线，从北面跨不进来。
	for _, edge := range [][2]string{{"1919", "1819"}, {"1919", "1820"}, {"1920", "1820"}, {"1920", "1821"}, {"1924", "1824"}, {"1924", "1825"}, {"1925", "1825"}, {"1925", "1826"}} {
		if !state.Map.ReefEdgeBlocked(edge[0], edge[1]) || !state.Map.ReefEdgeBlocked(edge[1], edge[0]) {
			t.Fatalf("%s-%s 应是暗礁边", edge[0], edge[1])
		}
	}
	// 线下的格子是水：东西向、往南都通；海峡两侧没有暗礁。
	for _, edge := range [][2]string{{"1919", "1920"}, {"1924", "1925"}, {"1919", "2019"}, {"1925", "2026"}, {"1921", "1821"}, {"1922", "1822"}, {"1921", "1922"}, {"1923", "1823"}} {
		if state.Map.ReefEdgeBlocked(edge[0], edge[1]) {
			t.Fatalf("%s-%s 不该是暗礁边", edge[0], edge[1])
		}
	}
	// 暗礁线不是圈：没有格子被围死，线下的暗礁格从南面能进。
	for row := 15; row <= 23; row++ {
		for col := 15; col <= 30; col++ {
			if state.Map.ReefEnclosed(Coord(row, col)) {
				t.Fatalf("%s 不该被暗礁围死", Coord(row, col))
			}
		}
	}
	for _, coord := range []string{"1919", "1920", "1924", "1925"} {
		if !fleetTerrainAllowsEntry(state.Map, coord, false, false) || !fleetTerrainAllowsEntry(state.Map, coord, true, false) {
			t.Fatalf("暗礁线下的 %s 是水面，谁都该能进", coord)
		}
	}
	// 海峡走法：运输船 1821→1921（浅滩）、航母编队 1821→1921 被浅滩拦下，1822→1922 对谁都通。
	if fleetTerrainAllowsEntry(state.Map, "1921", true, false) {
		t.Fatal("航母编队可以进浅滩 1921，浅滩没拦住航母")
	}
}
