package game

import (
	"encoding/json"
	"strings"
)

// Terrain 是地形。以前全代码拿字符串判断（== "island"、== "reef"），
// 拼错一个字母编译器不管、运行期默默当水面；现在是枚举。
type Terrain uint8

const (
	// TerrainWater 是零值：没写在地图里的格子都是水。剧本只列岛和浅滩，
	// 所以"查不到"和"是水"本来就是同一件事。
	TerrainWater Terrain = iota
	TerrainIsland
	TerrainShoal
)

func (terrain Terrain) String() string {
	switch terrain {
	case TerrainIsland:
		return "island"
	case TerrainShoal:
		return "shoal"
	}
	return "water"
}

// ParseTerrain 把内容文件里的地形名转成枚举。认不出来的按水处理，
// 和老代码"扫不到这个坐标就当 water"一致。
//
// 暗礁不是格子而是格子之间的边（见 ReefEdges），所以这里没有 reef；
// 旧存档里残存的 reef 格按水处理。
func ParseTerrain(name string) Terrain {
	switch name {
	case "island":
		return TerrainIsland
	case "shoal":
		return TerrainShoal
	}
	return TerrainWater
}

// board 是 MapDefinition 编译出来的地形表：按 Hex 直接索引。
//
// 只缓存**静态**内容（地形、暗礁边）。天气这类每回合会变的字段留在 Cells 里：
// 地图是场景级、跨房间共享的内容，把可变状态塞进来，每个房间、每份历史快照
// 都会跟着重写一遍。
type board struct {
	cells []Terrain // 索引 = int(hex)；行列都在 [1, Rows]×[1, Cols] 内
	// reefEdges 是暗礁边：两格之间一条红线，谁也不能跨过去。
	reefEdges map[reefEdge]struct{}
	// reefEnclosed 是被暗礁边四面围死的水格：谁也进不去，和陆地一样从可落点里排除。
	reefEnclosed map[Hex]struct{}
}

// reefEdge 是两个相邻格之间的一条边，a 恒小于 b，这样 from→to 和 to→from 查到同一条。
type reefEdge struct{ a, b Hex }

// parseReefEdge 解析 "0203-0204" 形式的暗礁边，坐标顺序不限。
func parseReefEdge(text string) (reefEdge, bool) {
	parts := strings.Split(strings.TrimSpace(text), "-")
	if len(parts) != 2 {
		return reefEdge{}, false
	}
	a, okA := HexOf(parts[0])
	b, okB := HexOf(parts[1])
	if !okA || !okB || a == b {
		return reefEdge{}, false
	}
	return normalizedReefEdge(a, b), true
}

func (edge reefEdge) String() string {
	return Hex(edge.a).String() + "-" + Hex(edge.b).String()
}

// compileBoard 把稀疏的 Cells 展开成按坐标索引的表，并把暗礁边编成哈希表。
// 越界或解析不了的格子直接跳过（它们本来也读不到）。
func compileBoard(gameMap MapDefinition) *board {
	if gameMap.Rows < 1 || gameMap.Cols < 1 {
		return nil
	}
	cells := make([]Terrain, (gameMap.Rows+1)*100+gameMap.Cols+1)
	for _, cell := range gameMap.Cells {
		hex, ok := HexOf(cell.Coord)
		if !ok || hex.Row() > gameMap.Rows || hex.Col() > gameMap.Cols {
			continue
		}
		cells[int(hex)] = ParseTerrain(cell.Terrain)
	}
	edges := map[reefEdge]struct{}{}
	for _, text := range gameMap.ReefEdges {
		if edge, ok := parseReefEdge(text); ok {
			edges[edge] = struct{}{}
		}
	}
	return &board{cells: cells, reefEdges: edges, reefEnclosed: compileReefEnclosed(edges, gameMap.Rows, gameMap.Cols)}
}

// compileReefEnclosed 找出被暗礁围死的水格。
//
// 从每条暗礁边的端点出发，沿没被封的边泛洪：一片区域如果每一格都贴着暗礁边，
// 说明它的边界全是暗礁，外面的船进不来、里面的船出不去，整片都按不可进入处理。
// 只要区域里有一格不挨暗礁的普通水格，这片就是开阔海，不算围死。
//
// 每片区域都要泛洪到底，不能碰到开阔水格就提前停：半途留下"已入队未探索"的格子，
// 下一片区域从它这儿穿不过去，结论会随遍历顺序随机翻转。
// 泛洪只看暗礁边不看地形：被岛和暗礁一起围住的水湾不在这里处理。
func compileReefEnclosed(edges map[reefEdge]struct{}, rows, cols int) map[Hex]struct{} {
	endpoints := map[Hex]struct{}{}
	for edge := range edges {
		endpoints[edge.a] = struct{}{}
		endpoints[edge.b] = struct{}{}
	}
	visited := map[Hex]struct{}{}
	enclosed := map[Hex]struct{}{}
	for seed := range endpoints {
		if _, done := visited[seed]; done {
			continue
		}
		visited[seed] = struct{}{}
		region := []Hex{seed}
		queue := []Hex{seed}
		open := false
		for len(queue) > 0 {
			current := queue[0]
			queue = queue[1:]
			if _, touchesReef := endpoints[current]; !touchesReef {
				open = true
			}
			for _, neighbor := range HexNeighbors(current, rows, cols) {
				if _, blocked := edges[normalizedReefEdge(current, neighbor)]; blocked {
					continue
				}
				if _, seen := visited[neighbor]; seen {
					continue
				}
				visited[neighbor] = struct{}{}
				region = append(region, neighbor)
				queue = append(queue, neighbor)
			}
		}
		if !open {
			for _, hex := range region {
				enclosed[hex] = struct{}{}
			}
		}
	}
	return enclosed
}

func normalizedReefEdge(a, b Hex) reefEdge {
	if a > b {
		a, b = b, a
	}
	return reefEdge{a, b}
}

// terrain 查一格的地形。
//
// 板子没编译过（测试里手搭的 MapDefinition 字面量）就退回扫 Cells：
// 行为一样，只是慢，正确性不受影响。
func (gameMap MapDefinition) terrain(hex Hex) Terrain {
	if gameMap.board != nil {
		if index := int(hex); index >= 0 && index < len(gameMap.board.cells) {
			return gameMap.board.cells[index]
		}
		return TerrainWater
	}
	// 兜底路径不能给每个格子分配一个 "0102" 字符串：解析成 Hex 再比，
	// 否则一条命令里的几千次查询会顺带几千次分配。
	for _, cell := range gameMap.Cells {
		parsed, ok := HexOf(cell.Coord)
		if ok && parsed == hex {
			return ParseTerrain(cell.Terrain)
		}
	}
	return TerrainWater
}

// ReefEdgeBlocked 判断 from → to 这条边是不是暗礁。两个方向查到同一条边。
func (gameMap MapDefinition) ReefEdgeBlocked(from, to string) bool {
	a, okA := HexOf(from)
	b, okB := HexOf(to)
	if !okA || !okB || a == b {
		return false
	}
	edge := normalizedReefEdge(a, b)
	if gameMap.board != nil {
		_, blocked := gameMap.board.reefEdges[edge]
		return blocked
	}
	// 兜底路径给手搭的 MapDefinition 字面量用：行为一样，只是慢。
	for _, text := range gameMap.ReefEdges {
		if parsed, ok := parseReefEdge(text); ok && parsed == edge {
			return true
		}
	}
	return false
}

// ReefEnclosed 判断这一格是不是被暗礁边围死了（范围内每条出边都是暗礁）。
// 围死的水格没人进得去、里面的船也出不来，所以部署、进场、通行都当它是陆地。
func (gameMap MapDefinition) ReefEnclosed(coord string) bool {
	hex, ok := HexOf(coord)
	if !ok {
		return false
	}
	if gameMap.board != nil {
		_, enclosed := gameMap.board.reefEnclosed[hex]
		return enclosed
	}
	edges := map[reefEdge]struct{}{}
	for _, text := range gameMap.ReefEdges {
		if edge, ok := parseReefEdge(text); ok {
			edges[edge] = struct{}{}
		}
	}
	_, enclosed := compileReefEnclosed(edges, gameMap.Rows, gameMap.Cols)[hex]
	return enclosed
}

// UnmarshalJSON 解完地图顺手把地形表编译出来。
//
// 放在这里是因为 State 是整份塞进 state_blob 的：房间每次从库里读出来都会
// 解一次地图，编译也就跟着发生一次，不用在 store 里再手动重建一遍缓存。
// 手搭的 MapDefinition 字面量没有这一步，走 terrain 的扫描兜底。
func (gameMap *MapDefinition) UnmarshalJSON(data []byte) error {
	// 用别名避免递归调用自己；别名没有方法，所以 json 不会再进来一次。
	type definition MapDefinition
	var decoded definition
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	*gameMap = MapDefinition(decoded)
	gameMap.board = compileBoard(*gameMap)
	return nil
}
