package game

import (
	"fmt"
	"log"
	"math"
	"os"
	"sort"
	"strings"
)

var reconHeadings = map[string]float64{
	"E": 0, "SE": 60, "SW": 120, "W": 180, "NW": 240, "NE": 300,
}

func ValidReconHeading(heading string) bool {
	_, ok := reconHeadings[strings.ToUpper(heading)]
	return ok
}

func isSingleSeatAircraft(a *AircraftState) bool {
	if a == nil {
		return false
	}
	if a.SingleSeat != nil {
		return *a.SingleSeat
	}
	return a.Kind == "fighter"
}

func canSearch(aircraft AirUnit) bool {
	return !isSingleSeatAircraft(&aircraft.AircraftState)
}

// ReconRadiusLimit 是侦察机的最远搜索半径：按侦察任务“副油箱航程”的一半计算，
// 备用油只够回家，不能拿来搜索；转场任务加成不影响侦察半径。
func ReconRadiusLimit(aircraft AirUnit) int {
	base := aircraft.BaseRange
	if base <= 0 {
		base = aircraft.MaxRange
	}
	loadout := LoadoutForTaskFor(aircraft.Kind, aircraft.Seaplane, aircraft.AntiGround, aircraft.AntiShip, "recon", StrikeTargetShip, aircraft.TorpedoCapable)
	limit := SortieBaseRange(base, loadout) / 2
	if limit < 1 {
		return 1
	}
	return limit
}

func canArmedDiveBomberRecon(state State, faction, kind string, loadout Loadout) bool {
	return rulesFor(state, faction).ArmedDiveBomberRecon && kind == "dive_bomber" && loadout == LoadoutBombTank
}

func ReconRadiusFor(state State, aircraft AirUnit) int {
	if canArmedDiveBomberRecon(state, aircraft.Faction, aircraft.Kind, aircraft.Loadout) {
		base := aircraft.BaseRange
		if base <= 0 {
			base = aircraft.MaxRange
		}
		limit := SortieBaseRange(base, LoadoutBombTank) / 2
		if limit < 1 {
			return 1
		}
		return limit
	}
	return ReconRadiusLimit(aircraft)
}

// GroundReconRadius 是机场侦察机的固定搜索半径。
// 侦察半径不开放设置：命令里没有这个字段，一律取机型上限，
// 免得同一型飞机因为外部传入的数字不同而飞出两种距离。
func GroundReconRadius(aircraft *AirfieldAirUnit) int {
	if aircraft == nil {
		return 1
	}
	if aircraft.ReconRadiusLimit > 0 {
		return aircraft.ReconRadiusLimit
	}
	if aircraft.MaxRange > 1 {
		return aircraft.MaxRange / 2
	}
	return 1
}

func GroundReconRadiusFor(state State, aircraft *AirfieldAirUnit) int {
	if aircraft == nil {
		return 1
	}
	if canArmedDiveBomberRecon(state, aircraft.Faction, aircraft.Kind, aircraft.Loadout) {
		base := aircraft.BaseRange
		if base <= 0 {
			base = aircraft.MaxRange
		}
		limit := SortieBaseRange(base, LoadoutBombTank) / 2
		if limit < 1 {
			return 1
		}
		return limit
	}
	return GroundReconRadius(aircraft)
}

type sectorPoint struct {
	x float64
	y float64
}

// ReconSectorHexes 返回以 origin 为顶点、heading 为轴、width 为张角的楔形区域。
// 这就是实际会被判定的搜索范围：searchReconStep 每走一步扫掉「当前距离圈 + 下一距离圈」
// 落在本扇面内的全部格子，所以扇面宽度是真的覆盖差异，不是只影响概率的装饰。
func ReconSectorHexes(gameMap MapDefinition, origin, heading string, width, radius int) []string {
	scan := reconSectorScan(gameMap, origin, heading, width, radius)
	hexes := make([]string, len(scan))
	for index, item := range scan {
		hexes[index] = item.coord
	}
	return hexes
}

func ReconRingHexes(gameMap MapDefinition, origin, heading string, width, ring int) []string {
	outer := reconSectorScan(gameMap, origin, heading, width, ring)
	ringHexes := make([]string, 0, len(outer))
	for _, item := range outer {
		if item.ring == ring {
			ringHexes = append(ringHexes, item.coord)
		}
	}
	return ringHexes
}

// reconHex 是扇面扫描的一个结果：格子坐标 + 它落在第几圈。
type reconHex struct {
	coord string
	ring  int
}

// reconSectorScan 一次扫完整张地图，返回扇面内（1 ≤ 距离 ≤ radius）的全部格子。
// 输出顺序是行优先，和以前逐格扫地图的顺序一致。
//
// 以前每要一个距离圈就调一次 ReconSectorHexes，而它会把整张地图（珊瑚海 52×64）
// 从头扫一遍；UI 画侦察扇面又要把 1..radius 每一圈都取出来，于是一张侦察牌就是
// 十几次全图扫描。而每扫一格都要 Sprintf 一次坐标、再 Atoi 解析回来算距离——
// 观战快照 55 ms 里 68% 花在这上面。现在坐标和距离都用整数算，
// 只有真的落进扇面的格子才生成坐标串。
func reconSectorScan(gameMap MapDefinition, origin, heading string, width, radius int) []reconHex {
	heading = strings.ToUpper(heading)
	axis, ok := reconHeadings[heading]
	originRow, originCol, err := ParseCoord(origin)
	if !ok || err != nil || (width != 60 && width != 120) || radius < 1 {
		return nil
	}
	originX, originY := hexCenter(originRow, originCol)
	// 候选格只有"以 origin 为心、半径 radius 的圆盘"，不用扫整张地图：
	// 六向移动里行列每步最多变 1，所以半径 R 的圆盘一定落在 ±R 的行列方框内。
	rowLo, rowHi := originRow-radius, originRow+radius
	colLo, colHi := originCol-radius, originCol+radius
	if rowLo < 1 {
		rowLo = 1
	}
	if colLo < 1 {
		colLo = 1
	}
	if rowHi > gameMap.Rows {
		rowHi = gameMap.Rows
	}
	if colHi > gameMap.Cols {
		colHi = gameMap.Cols
	}
	if rowHi > 99 {
		rowHi = 99
	}
	if colHi > 99 {
		colHi = 99
	}
	// 角向预剪：格心到原点的连线离扇面轴线超过「半张角 + 该格自身的半张角」时，
	// 整格都不可能碰到扇面，连几何判定都不用做。
	// 判据用点积写，避免每格一次 atan2：设轴单位向量 u、半角余弦 c，
	// 点在扇面内等价于 dot(p,u) >= |p|·c；六边形内任一点离格心不超过 1，
	// 于是 dot+1 < (|p|-1)·c 时整格必然在外。
	axisRadians := axis * math.Pi / 180
	axisX, axisY := math.Cos(axisRadians), math.Sin(axisRadians)
	halfCos := math.Cos(float64(width) / 2 * math.Pi / 180)
	hexes := make([]reconHex, 0, 3*radius*(radius+1))
	for row := rowLo; row <= rowHi; row++ {
		for col := colLo; col <= colHi; col++ {
			ring := distanceRC(originRow, originCol, row, col)
			if ring < 1 || ring > radius {
				continue
			}
			x, y := hexCenter(row, col)
			dx, dy := x-originX, y-originY
			distance := math.Hypot(dx, dy)
			if distance > 2 && dx*axisX+dy*axisY+1 < (distance-1)*halfCos {
				continue
			}
			if !sectorIntersectsHex(sectorPoint{dx, dy}, axis, float64(width)) {
				continue
			}
			hexes = append(hexes, reconHex{coord: Coord(row, col), ring: ring})
		}
	}
	return hexes
}

const hexSqrt3 = 1.7320508075688772

func hexCenter(row, col int) (float64, float64) {
	x := hexSqrt3 * (float64(col) - 0.5)
	if row%2 == 1 {
		x += hexSqrt3 / 2
	}
	return x, 1.5 * float64(row-1)
}

// hexVertexOffsets 是六边形六个顶点相对格心的偏移。角度固定，算一次就够：
// sectorIntersectsHex 每格要试 6 个顶点，原来每格现算 6 组 sin/cos。
var hexVertexOffsets = func() [6]sectorPoint {
	var offsets [6]sectorPoint
	for index := range offsets {
		angle := float64(index*60-30) * math.Pi / 180
		offsets[index] = sectorPoint{math.Cos(angle), math.Sin(angle)}
	}
	return offsets
}()

func sectorIntersectsHex(center sectorPoint, axis, width float64) bool {
	var vertices [6]sectorPoint
	for index, offset := range hexVertexOffsets {
		vertices[index] = sectorPoint{center.x + offset.x, center.y + offset.y}
	}
	radius := math.Hypot(center.x, center.y) + 1.000001
	for _, vertex := range vertices {
		if math.Hypot(vertex.x, vertex.y) <= radius && angleInSector(vertex, axis, width) {
			return true
		}
	}
	for _, edgeAngle := range [2]float64{axis - width/2, axis + width/2} {
		radians := edgeAngle * math.Pi / 180
		rayEnd := sectorPoint{radius * math.Cos(radians), radius * math.Sin(radians)}
		for index, start := range vertices {
			if segmentsIntersect(sectorPoint{}, rayEnd, start, vertices[(index+1)%len(vertices)]) {
				return true
			}
		}
	}
	for index, start := range vertices {
		end := vertices[(index+1)%len(vertices)]
		if edgeCrossesSectorArc(start, end, radius, axis, width) {
			return true
		}
	}
	return false
}

func angleInSector(point sectorPoint, axis, width float64) bool {
	if math.Hypot(point.x, point.y) < 0.000001 {
		return true
	}
	angle := math.Atan2(point.y, point.x) * 180 / math.Pi
	delta := math.Mod(angle-axis+540, 360) - 180
	return math.Abs(delta) <= width/2+0.000001
}

func crossProduct(a, b sectorPoint) float64 {
	return a.x*b.y - a.y*b.x
}

func subtractPoint(a, b sectorPoint) sectorPoint {
	return sectorPoint{a.x - b.x, a.y - b.y}
}

func segmentsIntersect(a, b, c, d sectorPoint) bool {
	r := subtractPoint(b, a)
	s := subtractPoint(d, c)
	denominator := crossProduct(r, s)
	if math.Abs(denominator) < 0.0000001 {
		return false
	}
	ca := subtractPoint(c, a)
	t := crossProduct(ca, s) / denominator
	u := crossProduct(ca, r) / denominator
	return t >= -0.0000001 && t <= 1.0000001 && u >= -0.0000001 && u <= 1.0000001
}

func edgeCrossesSectorArc(start, end sectorPoint, radius, axis, width float64) bool {
	delta := subtractPoint(end, start)
	a := delta.x*delta.x + delta.y*delta.y
	if a < 0.0000001 {
		return false
	}
	b := 2 * (start.x*delta.x + start.y*delta.y)
	c := start.x*start.x + start.y*start.y - radius*radius
	discriminant := b*b - 4*a*c
	if discriminant < 0 {
		return false
	}
	root := math.Sqrt(discriminant)
	for _, t := range []float64{(-b - root) / (2 * a), (-b + root) / (2 * a)} {
		if t < 0 || t > 1 {
			continue
		}
		point := sectorPoint{start.x + t*delta.x, start.y + t*delta.y}
		if angleInSector(point, axis, width) {
			return true
		}
	}
	return false
}

func reconSpeed(state State, aircraft *AirUnit) int {
	return taskStepsThisTurn(state, aircraft)
}

// aircraftSpeed 是"执行任务时每回合能走几格"（规则书 200 行）：
// 水上飞机（含飞行艇）和双翼机 1 hex，其余 2 hex。
func advanceRecon(state *State, aircraft *AirUnit) []EngineEvent {
	carrier := state.Units[aircraft.CarrierID]
	if carrier == nil {
		// 母舰已沉没：侦察机转向最近的机场备降，而不是停在原任务里消耗燃料
		return advanceCarrierlessRecon(state, aircraft)
	}
	if aircraft.OriginCoord == "" {
		aircraft.OriginCoord = carrier.Coord
	}
	if aircraft.Coord == "" {
		aircraft.Coord = carrier.Coord
	}
	events := []EngineEvent{}
	if aircraft.TrackingFleetID != "" {
		trackedID := aircraft.TrackingFleetID
		members := fleetMembers(state, trackedID)
		if len(members) == 0 {
			wreckEvents := confirmWreckagesAtDirect(state, aircraft.Faction, trackedID, aircraft.Coord)
			if len(wreckEvents) > 0 {
				events = append(events, wreckEvents...)
				if state.Contacts[aircraft.Faction] != nil {
					delete(state.Contacts[aircraft.Faction], trackedID)
				}
			}
			aircraft.TrackingFleetID = ""
			aircraft.Returning = true
		} else {
			// 跟踪也是飞行：按机速朝被跟踪舰队推进，不能直接把自己的坐标改成对方的坐标。
			// 以前是瞬移——水侦一回合能"跳"3 格，返航时又要从对方位置往回飞，
			// 等于凭空多出一段根本没飞过的航程。
			steps := 0
			target := members[0].Coord
			for steps < reconSpeed(*state, aircraft) && aircraft.Coord != target {
				next := nextFlightCoord(*state, aircraft, target)
				if next == "" {
					break
				}
				aircraft.Coord = next
				aircraft.ReconDistance = Distance(aircraft.OriginCoord, aircraft.Coord)
				aircraft.Spend(1)
				steps++
			}
			if steps == 0 {
				// 已经和目标同格，或绕不过去：原地盘旋也烧 1 点油。
				aircraft.ReconDistance = Distance(aircraft.OriginCoord, aircraft.Coord)
				aircraft.Spend(1)
			}
			if aircraft.Range() <= Distance(aircraft.Coord, carrier.Coord) {
				trackedFleetID := aircraft.TrackingFleetID
				struck := false
				if aircraft.Coord == target && canTriggerArmedReconStrike(*state, aircraft) {
					strikeEvents := resolveArmedReconStrike(state, aircraft, trackedFleetID)
					events = append(events, strikeEvents...)
					struck = len(strikeEvents) > 0
					if state.Aircraft[aircraft.ID] == nil {
						return events
					}
				}
				aircraft.TrackingFleetID = ""
				aircraft.Returning = true
				text := aircraft.Model + "燃料达到返航余量，停止跟踪并返航"
				if struck {
					text = aircraft.Model + "完成带弹侦察突袭，返航"
				}
				events = append(events, EngineEvent{Type: "recon_returning", Audience: aircraft.Faction, Text: text})
				return events
			}
			if aircraft.Coord != target {
				return events
			}
			return append(events, resolveTracking(state, aircraft, members)...)
		}
	}

	steps := reconSpeed(*state, aircraft)
	// 同一回合内同一距离圈只判一次：每步都会扫「当前圈 + 下一圈」，
	// 不限重的话两格速度的飞机会把中间那圈再掷一遍骰子。
	scannedRings := map[int]bool{}
	for steps > 0 {
		if aircraft.Returning && aircraft.Coord == carrier.Coord {
			events = append(events, completeFleetArrival(state, aircraft, carrier)...)
			return events
		}
		if !aircraft.Returning && (aircraft.ReconDistance >= aircraft.ReconRadius || aircraft.Range() <= Distance(aircraft.Coord, carrier.Coord)) {
			aircraft.Returning = true
		}
		// 前方一格：去程沿航向，返程朝母舰。每步都判"自己所在 + 正前方"，
		// 所以出去一趟扫两遍、回来再扫两遍。
		forward := ""
		if aircraft.Returning {
			forward = nextFlightCoord(*state, aircraft, carrier.Coord)
		} else {
			forward = nextReconCoord(state.Map, aircraft.Coord, aircraft.Heading)
		}
		// 只在"这一步新被打中 / 新投完弹"时停下：下一步起照常朝母舰返航。
		// 之前就带着损伤或撤退标记的算子不能被拦住，否则它会永远悬在原地——
		// 不移动、不耗油、不降落，夜里地图上还挂着一堆侦察机。
		wasBombed := aircraft.Bombed
		wasDamaged := aircraft.Damaged
		wasMaintenance := aircraft.Maintenance
		events = append(events, searchReconStep(state, aircraft, forward, scannedRings)...)
		if state.Aircraft[aircraft.ID] == nil || aircraft.TrackingFleetID != "" {
			return events
		}
		if (!wasBombed && aircraft.Bombed) || (!wasDamaged && aircraft.Damaged) || aircraft.Maintenance > wasMaintenance {
			return events
		}
		if forward == "" {
			// 走到地图边缘或返航路径不可达：停止前进，耗一点油。
			aircraft.Returning = true
			aircraft.Spend(1)
			steps--
			continue
		}
		aircraft.Coord = forward
		aircraft.ReconDistance = Distance(aircraft.OriginCoord, forward)
		aircraft.Spend(1)
		steps--
	}
	if aircraft.Returning && aircraft.Coord == carrier.Coord {
		events = append(events, completeFleetArrival(state, aircraft, carrier)...)
	}
	return events
}

func nextReconCoord(gameMap MapDefinition, coord, heading string) string {
	row, col, err := ParseCoord(coord)
	if err != nil {
		return ""
	}
	// 六向偏移必须和 Neighbors/hexCenter 的奇偶行约定一致：奇数行整体右移半格，
	// 所以同一组 (dr,dc) 在两种行上的朝向不同。此前这里把奇偶两套偏移写反了，
	// 侦察机实际飞的是偏 60° 的方向，甚至一次跨两列、跳过了中间距离圈。
	delta := map[string][2]int{"E": {0, 1}, "W": {0, -1}}
	if row%2 == 1 {
		delta["NE"] = [2]int{-1, 1}
		delta["NW"] = [2]int{-1, 0}
		delta["SE"] = [2]int{1, 1}
		delta["SW"] = [2]int{1, 0}
	} else {
		delta["NE"] = [2]int{-1, 0}
		delta["NW"] = [2]int{-1, -1}
		delta["SE"] = [2]int{1, 0}
		delta["SW"] = [2]int{1, -1}
	}
	offset, ok := delta[strings.ToUpper(heading)]
	if !ok {
		return ""
	}
	next := Coord(row+offset[0], col+offset[1])
	if !inBounds(gameMap, next) {
		return ""
	}
	return next
}

func reconRecoveredEvent(aircraft *AirUnit, carrier *Unit) EngineEvent {
	return EngineEvent{Type: "recon_recovered", Audience: aircraft.Faction, Text: fmt.Sprintf("%s完成扇面侦察并降落在%s甲板，等待升降机下降", aircraft.Model, carrier.Name)}
}

// ReconScanBandHexes 返回这次出击实际会被判定的所有格子。
//
// 判定是"每一步扫自己所在格 + 正前方一格"（120° 再加前方左右斜格），所以真正覆盖的是
// 沿航线的一条带，不是以起点为顶点的楔形。UI 必须画这条带：
// 玩家按楔形罩过去会以为扫到了，实际航迹没踩上就永远判定不到。
func ReconScanBandHexes(gameMap MapDefinition, origin, heading string, width, radius int) []string {
	if radius < 1 || origin == "" {
		return []string{}
	}
	// 搜索带 = 扇面内每一圈整段弧的并集：飞机每飞到一圈就判一次那一圈，
	// 所以整趟侦察覆盖的就是整块扇形，而不是一条航迹线。
	// 并集就等于半径 radius 的扇面本身，扫一次即可，不用逐圈重扫整张地图。
	scan := reconSectorScan(gameMap, origin, heading, width, radius)
	out := make([]string, len(scan))
	for index, item := range scan {
		out[index] = item.coord
	}
	sort.Strings(out)
	return out
}

// ReconScannedRingHexes 返回编队此刻所在的这一"扫描带"：当前距离圈 + 下一距离圈里属于本扇面的格子。
// 供 UI 高亮本回合真正判定的范围，避免再出现"画的是一块、判定的是一条线"。
func ReconScannedRingHexes(gameMap MapDefinition, origin, coord, heading string, width, radius int) []string {
	if origin == "" || coord == "" {
		return []string{}
	}
	if radius <= 0 {
		radius = 99
	}
	ring := Distance(origin, coord)
	if ring > radius {
		return []string{}
	}
	scan := reconSectorScan(gameMap, origin, heading, width, radius)
	out := []string{}
	for _, item := range scan {
		if item.ring != ring && item.ring != ring+1 {
			continue
		}
		out = append(out, item.coord)
	}
	sort.Strings(out)
	return out
}

// reconRingsToScan 返回本步要判定的距离圈：当前圈 + 下一圈。
// 同一回合内一圈只判一次——两格速度的飞机会连续走两步，不做去重的话
// 中间那圈会在相邻两步各掷一次骰子，等于白拿一次发现判定（规则书 540 行）。
func reconRingsToScan(ring, radius int, scanned map[int]bool) []int {
	if radius <= 0 {
		radius = 99
	}
	out := []int{}
	for _, r := range []int{ring, ring + 1} {
		if r < 1 || r > radius || scanned[r] {
			continue
		}
		scanned[r] = true
		out = append(out, r)
	}
	return out
}

// searchReconStep 判定编队本步的搜索扇面。
//
// 规则书 571 行要求"飞出和返航时经过敌方舰队上空均可进行侦查判定"，这里按扇面展开做：
// 每走一步扫掉以起飞点为圆心、落在本机扇面内的「当前距离圈 + 下一距离圈」全部格子。
// 60° 是窄扇面、120° 是宽扇面（覆盖翻倍但发现率减半），宽度是真的覆盖差异，
// 而不是只影响概率的装饰；去程和返程都会重扫一遍。
func searchReconStep(state *State, aircraft *AirUnit, forward string, scannedRings map[int]bool) []EngineEvent {
	// 每步扫掉"当前距离圈 + 下一距离圈"里属于本扇面的整段弧。
	// 以前只判"本格 + 正前方一格"（120° 再加左右），等于沿航迹的一条 2–4 格窄带：
	// 战斗机从舰队旁边 2 格飞过去都发现不了，12 hex 距离上几乎永远接不了敌。
	// 每一圈只在飞越时判一次（去程一次、返程一次），同一格不会在相邻两步被反复掷骰。
	// 扇面圆心跟着舰队走：每回合用母舰当前 hex 当圆心，舰队挪一格就等于
	// 把整个搜索圈往前推了一格，相当于白扫一遍新的海域。
	// 以前圆心固定在被放飞时的位置，舰队推进后侦察机还在按老圆心扫老家。
	origin := aircraft.OriginCoord
	if carrier := state.Units[aircraft.CarrierID]; carrier != nil {
		origin = carrier.Coord
	}
	ring := Distance(origin, aircraft.Coord)
	coords := []string{}
	for _, r := range reconRingsToScan(ring, aircraft.ReconRadius, scannedRings) {
		coords = append(coords, ReconRingHexes(state.Map, origin, aircraft.Heading, aircraft.SectorWidth, r)...)
	}
	// 侦察诊断日志：为什么会扫不到（圆心/方位/半径圈/最近敌舰距离）。
	if os.Getenv("GQ_RECON_LOG") != "" {
		nearest, inside := 999, false
		for _, unit := range state.Units {
			if unit.Faction == aircraft.Faction {
				continue
			}
			if d := Distance(origin, unit.Coord); d < nearest {
				nearest = d
			}
		}
		for _, c := range coords {
			for _, unit := range state.Units {
				if unit.Faction != aircraft.Faction && unit.Coord == c {
					inside = true
				}
			}
		}
		log.Printf("recon %s faction=%s origin=%s plane=%s ring=%d sector=%d scanned=%d nearestEnemy=%d inArc=%v heading=%s",
			aircraft.Model, aircraft.Faction, origin, aircraft.Coord, ring, aircraft.SectorWidth, len(coords), nearest, inside, aircraft.Heading)
	}
	if len(coords) == 0 {
		return nil
	}
	sort.Strings(coords)
	inside := make(map[string]bool, len(coords))
	for _, coord := range coords {
		inside[coord] = true
	}
	groups := map[string][]Unit{}
	for _, unit := range state.Units {
		if unit.Faction != aircraft.Faction && inside[unit.Coord] {
			key := FleetKey(unit)
			groups[key] = append(groups[key], *unit)
		}
	}
	keys := make([]string, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	// 地图边缘时前方可能不可达，这时不要把空串写进战报。
	// 扇面全展开后一次可能覆盖十几格，战报只列前 10 格，避免刷屏。
	listed := coords
	if len(listed) > 24 {
		listed = listed[:24]
	}
	detail := strings.Join(listed, "、")
	if len(coords) > len(listed) {
		detail += fmt.Sprintf("等%d格", len(coords))
	}
	events := []EngineEvent{{Type: "recon_step_searched", Audience: aircraft.Faction, Text: fmt.Sprintf("%s扫描%s", aircraft.Model, detail)}}
	bestChance := -1.0
	bestFleet := ""
	bestReturnStrikeChance := -1.0
	bestReturnStrikeFleet := ""
	canReturnStrike := canTriggerReturningArmedReconStrike(*state, aircraft)
	foundAny := false
	for _, fleetID := range keys {
		members := groups[fleetID]
		sort.Slice(members, func(i, j int) bool { return members[i].ID < members[j].ID })
		chance := reconDetectionChance(*state, aircraft, members)
		roll := probabilityRoll(&state.RNGState)
		if roll >= chance {
			continue
		}
		foundAny = true
		level, fogEvents := recordContactWithSource(state, aircraft.Faction, fleetID, members, ReconSource{
			ObserverID: aircraft.ID,
			Kind:       "air_recon",
			Skill:      aircraft.Skill,
			AllowBDA:   true,
		})
		reportedCount := len(members)
		confirmTag := ""
		if c := state.Contacts[aircraft.Faction][fleetID]; c != nil {
			reportedCount = contactReportedCount(*c)
			if reconMisidentEnabled(*state) && level < intelMaxLevel {
				if c.Confirmed {
					confirmTag = "，已复核"
				} else {
					confirmTag = "，初报待核实"
				}
			}
		}
		events = append(events, EngineEvent{Type: "recon_contact", Audience: aircraft.Faction, Text: fmt.Sprintf("%s发现敌方舰队：%d艘，情报等级%d%s（发现率%.1f%%，判定%.1f）", members[0].Coord, reportedCount, level, confirmTag, chance, roll)})
		events = append(events, fogEvents...)
		// 正在返航的编队只记录情报、不重新转入跟踪：它的油已经不够再跟下去了，
		// 否则每经过一次敌舰格都会被重新锁定，永远回不了母舰。
		if !aircraft.Returning && bestChance < chance && !fleetTrackedByOther(state, aircraft, fleetID) {
			bestChance = chance
			bestFleet = fleetID
		}
		// 正常返航途中（未被击退/未受伤/未投弹）的美军带弹侦察机发现未被跟踪的落单舰队时，
		// 可顺手俯冲投弹并瞬间点亮目标 4 级情报；同回合同一格不重复被多架返航机排队突袭。
		if canReturnStrike && bestReturnStrikeChance < chance && !fleetTrackedByOther(state, aircraft, fleetID) && !armedReconStruckCoordThisTurn(*state, aircraft.Faction, members[0].Coord) {
			bestReturnStrikeChance = chance
			bestReturnStrikeFleet = fleetID
		}
	}
	events = append(events, clearPhantomContactsAt(state, aircraft.Faction, coords)...)
	events = append(events, observeWreckagesAt(state, aircraft.Faction, coords, false)...)
	if !foundAny && !aircraft.Returning {
		events = append(events, maybeSpawnPhantomContact(state, aircraft.Faction, aircraft.Model, coords, ring)...)
	}
	if bestFleet != "" {
		aircraft.TrackingFleetID = bestFleet
		aircraft.Returning = false
		members := fleetMembers(state, bestFleet)
		if len(members) > 0 {
			aircraft.Coord = members[0].Coord
			aircraft.ReconDistance = Distance(aircraft.OriginCoord, aircraft.Coord)
		}
		events = append(events, EngineEvent{Type: "recon_tracking", Audience: aircraft.Faction, Text: fmt.Sprintf("%s开始持续跟踪%s的敌方舰队", aircraft.Model, aircraft.Coord)})
	} else if bestReturnStrikeFleet != "" {
		members := fleetMembers(state, bestReturnStrikeFleet)
		if len(members) > 0 {
			aircraft.Coord = members[0].Coord
			aircraft.ReconDistance = Distance(aircraft.OriginCoord, aircraft.Coord)
			events = append(events, resolveArmedReconStrike(state, aircraft, bestReturnStrikeFleet)...)
		}
	}
	return append(events, discoverEnemyAirfieldsAt(state, groundAirView(aircraft), coords)...)
}

func containsCoord(list []string, coord string) bool {
	for _, item := range list {
		if item == coord {
			return true
		}
	}
	return false
}

// discoverEnemyAirfieldsAt 判定视野格内的敌方机场（机场固定不动，发现率固定 30%）。
func discoverEnemyAirfieldsAt(state *State, aircraft *AirfieldAirUnit, coords []string) []EngineEvent {
	inside := make(map[string]bool, len(coords))
	for _, coord := range coords {
		inside[coord] = true
	}
	events := []EngineEvent{}
	for _, id := range sortedAirfieldIDs(*state) {
		airfield := state.Airfields[id]
		if airfield == nil || airfield.Faction == aircraft.Faction || !inside[airfield.Coord] {
			continue
		}
		// 机场发现率固定 30%；水上飞机基地的水上飞机夜里出动时，这一项也跟着夜间侦察
		// 的"最终 ×50%"走（规则书"夜间航空行动"一节）。
		chance := 30.0
		if state.Night && fromSeaplaneBase(*state, aircraft) {
			chance *= 0.5
		}
		chance = pilotReconChance(chance, aircraft.Skill)
		if probabilityRoll(&state.RNGState) >= chance {
			continue
		}
		wasPending := false
		if existing := state.AirfieldContacts[aircraft.Faction][airfield.ID]; existing != nil {
			wasPending = existing.BDAPending
		}
		setAirfieldContact(state, aircraft.Faction, airfield)
		if wasPending {
			status := airfieldStatusLabel(airfield.Strength, airfield.MaxStrength, airfield.Runways)
			events = append(events, EngineEvent{Type: "airfield_bda", Audience: aircraft.Faction, Text: fmt.Sprintf("补充侦察拍回%s（%s）最新状态：可用跑道%d/%d，岸炮%d门，状态：%s", airfield.Name, airfield.Coord, airfieldOperatingLanes(airfield), airfield.Runways, airfield.Coastal, status)})
		} else {
			events = append(events, EngineEvent{Type: "airfield_discovered", Audience: aircraft.Faction, Text: fmt.Sprintf("在%s发现敌方机场%s（可用跑道%d/%d）", airfield.Coord, airfield.Name, airfieldOperatingLanes(airfield), airfield.Runways)})
		}
	}
	return events
}
func reconDetectionChance(state State, aircraft *AirUnit, members []Unit) float64 {
	chance := 25.0
	// 美军侦察基础值 +10%（无线电与情报体系），按 doctrine 取；日军为 0。
	chance += rulesFor(state, aircraft.Faction).ReconBaseBonus
	for _, unit := range members {
		if isCapitalShip(unit.Type) {
			chance += 5
		} else {
			chance++
		}
		// 规则书 542 行：漏油每艘 +10%、起火每艘 +20%。
		// 拖着油迹和黑烟的舰队在海上非常显眼，之前完全没实现这两项修正。
		if unit.Damage != nil {
			if unit.Damage.OilLeak {
				chance += 10
			}
			if unit.Damage.Fire != "" {
				chance += 20
			}
		}
	}
	if len(members) > 0 {
		// 天气不再扣点，只在最后乘一次系数（见下面的 weatherFactor）。
		// 规则书 543 行原值是每 hex -2%，实测太狠：8 格外基本搜不到，
		// 而整备 + 飞行 + 空袭这条链路根本来不及。这里下调为每 hex -1%，
		// 有效搜索半径从 6–8 格放宽到 12–15 格。
		// 母舰一直在动，用起飞点算会让航母一边前进一边给侦察机白送距离加成。
		origin := aircraft.OriginCoord
		if mother := state.Units[aircraft.CarrierID]; mother != nil {
			origin = mother.Coord
		}
		chance -= float64(Distance(origin, members[0].Coord))
		if contact := state.Contacts[aircraft.Faction][FleetKey(&members[0])]; contact != nil && contact.Level >= 1 {
			chance += 5
		}
	}
	// 水上飞机（含飞行艇）飞得慢，但驻空久、观察条件好：最终发现率 ×2。
	if aircraft.Seaplane {
		chance *= 2
	}
	if len(members) > 0 {
		// 天气只乘一次系数：多云 ×0.5、降雨 ×0.35、风暴 ×0.2。
		// 以前这里还按档扣 -5/-10/-15，等于把"看不清"罚两遍；只留系数更好算。
		chance *= weatherFactor(weatherAt(state.Map, members[0].Coord))
	}
	// 宽扇面对前置发现率折半，之后再应用熟练度倍率；
	// 同一熟练度下，120 度正好是同机种 60 度的一半（水上飞机的 ×2 也在被折的范围里）。
	if aircraft.SectorWidth == 120 {
		chance /= 2
	}
	return pilotReconChance(chance, aircraft.Skill)
}

func trackingReconChance(state State, aircraft Aircraft, members []Unit) float64 {
	chance := 50.0
	for _, unit := range members {
		if isCapitalShip(unit.Type) {
			chance += 2
		} else {
			chance++
		}
		if unit.Damage != nil {
			if unit.Damage.OilLeak {
				chance += 10
			}
			if unit.Damage.Fire != "" {
				chance += 20
			}
		}
	}
	chance *= weatherFactor(weatherAt(state.Map, members[0].Coord))
	if ground, ok := aircraft.(*AirfieldAirUnit); ok && state.Night && fromSeaplaneBase(state, ground) {
		chance *= 0.5
	}
	return pilotReconChance(chance, aircraft.Core().Skill)
}

func resolveTracking(state *State, aircraft *AirUnit, members []Unit) []EngineEvent {
	chance := trackingReconChance(*state, aircraft, members)
	roll := probabilityRoll(&state.RNGState)
	if roll >= chance {
		return []EngineEvent{{Type: "recon_tracking", Audience: aircraft.Faction, Text: aircraft.Model + "持续跟踪目标，本回合未能提升情报"}}
	}
	level, fogEvents := recordContactWithSource(state, aircraft.Faction, aircraft.TrackingFleetID, members, ReconSource{
		ObserverID: aircraft.ID,
		Kind:       "tracking",
		Skill:      aircraft.Skill,
		AllowBDA:   true,
	})
	events := []EngineEvent{{Type: "recon_tracking", Audience: aircraft.Faction, Text: fmt.Sprintf("%s持续跟踪%s的敌方舰队，情报等级提升至%d（成功率%.1f%%，判定%.1f）", aircraft.Model, members[0].Coord, level, chance, roll)}}
	events = append(events, fogEvents...)
	events = append(events, observeWreckagesAt(state, aircraft.Faction, []string{members[0].Coord}, false)...)
	return events
}

func isCapitalShip(shipType string) bool {
	return shipType == "BB" || shipType == "BC" || shipType == "CV" || shipType == "CVL" || shipType == "CVE"
}

func probabilityRoll(rng *uint64) float64 {
	return float64(nextUint64(rng)>>11) / float64(uint64(1)<<53) * 100
}

func fleetMembers(state *State, fleetID string) []Unit {
	members := []Unit{}
	for _, unit := range state.Units {
		if FleetKey(unit) == fleetID {
			members = append(members, *unit)
		}
	}
	sort.Slice(members, func(i, j int) bool { return members[i].ID < members[j].ID })
	return members
}

func fleetTrackedByOther(state *State, aircraft *AirUnit, fleetID string) bool {
	for _, other := range state.Aircraft {
		if other.ID != aircraft.ID && other.Faction == aircraft.Faction && other.Status == "recon" && other.TrackingFleetID == fleetID {
			return true
		}
	}
	// 岸基巡逻机也会跟踪：同一支舰队已经被机场侦察锁定时，舰载侦察不重复锁定。
	for _, other := range state.GroundAir {
		if other.Faction == aircraft.Faction && other.TrackingFleetID == fleetID && airborne(other) {
			return true
		}
	}
	return false
}

// upsertContact 拿到（必要时创建）一条情报记录，并把位置、编成、新鲜度刷新到最新。
// 等级由调用方决定：recordContact 每回合最多 +1，raiseContactToMax 直接拉满。
// 这里不动 DisplayCoord —— 显示位置的误差取决于等级，必须等调用方把等级定下来再算。
func upsertContact(state *State, observer, fleetID string, members []Unit) *FleetContact {
	if state.Contacts == nil {
		state.Contacts = map[string]map[string]*FleetContact{}
	}
	if state.Contacts[observer] == nil {
		state.Contacts[observer] = map[string]*FleetContact{}
	}
	contact := state.Contacts[observer][fleetID]
	if contact == nil {
		contact = &FleetContact{FleetID: fleetID}
		assignPublicFleetContactID(state, observer, contact)
		state.Contacts[observer][fleetID] = contact
	} else if contact.PublicID == "" {
		contact.PublicID = legacyPublicFleetContactID(*contact)
	}
	// 本回合拿到新情报，情报过时计数清零（规则书 589 行）。
	if state.IntelFresh == nil {
		state.IntelFresh = map[string]bool{}
	}
	if state.IntelRaised == nil {
		state.IntelRaised = map[string]bool{}
	}
	key := observer + "|" + fleetID
	state.IntelFresh[key] = true
	if state.IntelStaleTurns != nil {
		delete(state.IntelStaleTurns, key)
	}
	contact.StaleTurns = 0
	contact.Faction = members[0].Faction
	contact.Coord = members[0].Coord
	contact.Heading = members[0].Heading
	contact.Count = len(members)
	contact.Members = make([]Unit, len(members))
	copy(contact.Members, members)
	for index := range contact.Members {
		contact.Members[index].LegalMoves = nil
	}
	return contact
}

// recordContact 记一次"看见"：位置与编成刷新，情报等级每回合只 +1。
//
// 目视、舰队雷达、航空搜索、持续跟踪在同一回合可能同时成立（珊瑚海实测：一支舰队
// 贴近后 163 回合 1 级、164 回合 2 级、165 两源叠加直接到 4 级）。规则书 566 行的
// +1 是按回合算的，不是按"命中了几个侦查手段"累加，所以同一回合第二次以后的命中
// 只刷新位置、不再涨级——等级必须是 1-2-3-4 一级一级走。
func recordContact(state *State, observer, fleetID string, members []Unit) int {
	level, _ := recordContactWithSource(state, observer, fleetID, members, ReconSource{
		Kind:     "recon",
		Skill:    PilotRegular,
		AllowBDA: true,
	})
	return level
}

// recordContactWithSource 是带观测来源的完整发现/复核入口：
// 同时应用 Phase 4 初报误报/复核修正，以及 Phase 3 的补充侦察 BDA 战损确认。
func recordContactWithSource(state *State, observer, fleetID string, members []Unit, src ReconSource) (int, []EngineEvent) {
	if len(members) == 0 {
		return 0, nil
	}
	contact := upsertContact(state, observer, fleetID, members)
	key := observer + "|" + fleetID
	if !state.IntelRaised[key] {
		state.IntelRaised[key] = true
		if contact.Level < intelMaxLevel {
			contact.Level++
		}
	}
	// 有新情报才重新落定显示位置：等级提高时向真实位置收敛，坐标更新时跟着最后一次目击走。
	contact.DisplayCoord = projectedIntelCoord(*contact)
	events := applyReconObservationFog(state, observer, contact, members, src)
	events = append(events, reconcileFleetBDA(state, observer, contact, members, src.AllowBDA)...)
	return contact.Level, events
}

// raiseContactToMax 把情报直接拉满：空袭接敌、岸轰/卸载暴露这类事件不走 +1 的节奏。
// 必须直接写 4，不能循环调用 recordContact —— 后者每回合只升一级，循环会空转。
func raiseContactToMax(state *State, observer, fleetID string, members []Unit) int {
	level, _ := raiseContactToMaxWithSource(state, observer, fleetID, members, ReconSource{
		Kind:      "expose",
		Skill:     PilotRegular,
		DirectMax: true,
		AllowBDA:  false,
	})
	return level
}

func raiseContactToMaxWithSource(state *State, observer, fleetID string, members []Unit, src ReconSource) (int, []EngineEvent) {
	if len(members) == 0 {
		return 0, nil
	}
	contact := upsertContact(state, observer, fleetID, members)
	contact.Level = intelMaxLevel
	state.IntelRaised[observer+"|"+fleetID] = true
	// 满级情报误差为 0：显示位置就是真实位置。
	contact.DisplayCoord = members[0].Coord
	src.DirectMax = true
	events := applyReconObservationFog(state, observer, contact, members, src)
	if !src.AllowBDA {
		// 空袭/暴露刷新瞬间同步已知名单，便于下回合补充侦察或跟踪机复查对比沉没，但不跳过 BDA 直接确认。
		if len(contact.KnownShipIDs) == 0 {
			known := make([]string, 0, len(members))
			for _, m := range members {
				known = append(known, m.ID)
			}
			sort.Strings(known)
			contact.KnownShipIDs = known
		}
		return contact.Level, events
	}
	events = append(events, reconcileFleetBDA(state, observer, contact, members, true)...)
	return contact.Level, events
}

// refreshContactMembers 在启用 BDA 迷雾时仅刷新本回合实际被观测或持续盯梢的接触，
// 未获得新观测的接触冻结在上一次观测快照（不再自动同步敌舰离开后的位移或战斗沉没）。
//
// 被观测的接触同时逐舰核实飞行员的战果声称：被声称击沉的舰在核实前仍不出现在编队里，
// 所以编队规模按投影后的艘数记。返回核实产生的战报。
func refreshContactMembers(state *State) []EngineEvent {
	events := []EngineEvent{}
	fog := bdaFogEnabled(*state)
	// 按观测方、舰队 ID 排序遍历：下面的核实会对每条声称掷骰，map 的随机顺序会让
	// 同 seed 的两局把骰子落在不同的声称上，整局从此分叉（determinism 测试偶发失败）。
	observers := make([]string, 0, len(state.Contacts))
	for observer := range state.Contacts {
		observers = append(observers, observer)
	}
	sort.Strings(observers)
	for _, observer := range observers {
		fleets := state.Contacts[observer]
		fleetIDs := make([]string, 0, len(fleets))
		for fleetID := range fleets {
			fleetIDs = append(fleetIDs, fleetID)
		}
		sort.Strings(fleetIDs)
		for _, fleetID := range fleetIDs {
			contact := fleets[fleetID]
			if contact == nil || contact.Level <= 0 || contact.IsPhantom {
				continue
			}
			members := fleetMembers(state, fleetID)
			if len(members) == 0 {
				continue
			}
			if fog {
				// 先把档案里仍挂着的击沉声称挂回接触（接触丢过又重建的情况），
				// 这样哪怕本回合没有新观测，投影也不会让被报沉的舰提前冒出来。
				syncSunkClaimsToContact(*state, observer, contact, members)
			}
			key := observer + "|" + fleetID
			observed := !fog || state.IntelFresh[key] || reconTrackingFleetAtTarget(*state, observer, fleetID) || fleetHasVisualContact(*state, observer, members[0].Coord)
			if fog && contact.BDAPending && !reconTrackingFleetAtTarget(*state, observer, fleetID) && !fleetHasVisualContact(*state, observer, members[0].Coord) {
				// 刚被空袭但无跟踪机/水面目视的接触：保持冻结快照等待补充侦察，不泄露本回合空袭后的即时沉船减员。
				resetShipClaimObservation(contact)
				continue
			}
			if !observed {
				resetShipClaimObservation(contact)
				continue
			}
			display := intelDisplayCoord(*contact)
			if contact.Level >= intelMaxLevel {
				display = members[0].Coord
				contact.Coord = display
				contact.Heading = members[0].Heading
			}
			contact.DisplayCoord = display
			for index := range members {
				members[index].Coord = display
				members[index].LegalMoves = nil
			}
			contact.Count = len(members)
			contact.Members = members
			if fog {
				events = append(events, verifyShipClaims(state, observer, contact, members)...)
				contact.Count = len(applyShipClaimsToUnits(*state, contact, members))
			}
			// 打击编队的目标要用"玩家看到的那一格"。情报从 3 级升到 4 级时显示位置会从
			// 带误差的推定位置跳到真实最后位置，如果编队还写着旧 hex，面板和地图就会对不上
			// （玩家点的是 2025，任务卡写着 2021）。这里让编队目标跟着情报标记走。
			for _, aircraft := range state.Aircraft {
				if aircraft.Faction == observer && aircraft.TargetFleetID == fleetID && aircraft.TargetCoord != display {
					aircraft.TargetCoord = display
					aircraft.SearchTurns = 0
				}
			}
			// 机场打击编队同样跟着情报走：它们住在 GroundAir 里，以前这段只扫舰载机，
			// 于是陆攻的目标 hex 永远停在出航时那一格，情报更新了也不掉头。
			for _, aircraft := range state.GroundAir {
				if aircraft == nil || aircraft.Faction != observer || aircraft.TargetFleetID != fleetID {
					continue
				}
				if aircraft.TargetCoord == display {
					continue
				}
				aircraft.TargetCoord = display
			}
		}
	}
	return events
}

// resetShipClaimObservation 在跟踪断开时把声称的连续观测回合数清零：核实进度不跨断档累计。
func resetShipClaimObservation(contact *FleetContact) {
	if contact == nil {
		return
	}
	for _, claim := range contact.ShipClaims {
		claim.ObservedTurns = 0
	}
}

func fleetHasVisualContact(state State, observer, coord string) bool {
	if coord == "" {
		return false
	}
	for _, unit := range state.Units {
		if unit != nil && unit.Faction == observer && unit.Strength > 0 && Distance(unit.Coord, coord) <= visualContactRange {
			return true
		}
	}
	return false
}

func projectedContactUnits(contact FleetContact) []Unit {
	return projectedContactUnitsFor(State{Fog: FogConfig{DisableBDAFog: true}}, contact)
}

func projectedContactFleetID(contact FleetContact) string {
	return publicFleetContactID(contact)
}

func projectedContactUnitsFor(state State, contact FleetContact) []Unit {
	level := contact.Level
	heading := contact.Heading
	if heading == "" {
		heading = "NE"
	}
	fleetID := projectedContactFleetID(contact)
	fleetName := fmt.Sprintf("侦察接触 · 情报%d", level)
	if level >= 4 && len(contact.Members) > 0 {
		units := make([]Unit, len(contact.Members))
		for index := range units {
			// 深拷贝：成员快照里的 Damage/Deck 仍指向真实舰船，投影上任何改动都不能写穿。
			units[index] = cloneUnit(contact.Members[index])
		}
		for index := range units {
			units[index] = maskEnemyShipIdentity(units[index])
			units[index].FleetID = fleetID
			units[index].FleetName = fleetName
			units[index].ContactLevel = 4
			units[index].ContactStaleTurns = contact.StaleTurns
			units[index].LegalMoves = nil
			units[index].EffectiveSpeed = EffectiveSpeedClass(&units[index])
			units[index] = maskEnemyUnitForFog(state, units[index])
		}
		projected := contact
		return applyShipClaimsToUnits(state, &projected, units)
	}
	// 情报等级 < 4 时位置不可靠：按等级给出固定偏移（规则书 144–147 行）。
	display := intelDisplayCoord(contact)
	marker := Unit{FleetID: fleetID, FleetName: fleetName, Faction: contact.Faction, Coord: display, Heading: heading, ContactLevel: level, ContactStaleTurns: contact.StaleTurns}
	if level <= 2 {
		// 1 级只显示一个算子（连规模都不给）；2 级只给编队大小。
		marker.ID = fmt.Sprintf("contact-%s-marker", fleetID)
		marker.Name = "敌方舰队"
		return []Unit{marker}
	}
	// 3 级：船只类型可见（未复核初报按 ReportedTypes 展示），具体身份与属性仍然未知。
	types := contactReportedTypes(contact)
	count := contactReportedCount(contact)
	if len(types) > count {
		count = len(types)
	}
	units := make([]Unit, 0, count)
	for index := 0; index < count; index++ {
		unit := marker
		unit.ID = fmt.Sprintf("contact-%s-%02d", fleetID, index+1)
		unit.Name = "未知舰船"
		if index < len(types) {
			unit.Type = types[index]
		}
		units = append(units, unit)
	}
	return units
}

// contactSizeClass 把舰队规模折算成地图上显示的"小/中/大"（规则书 145 行）。
// contactSizeClass 把舰队规模折算成地图上显示的"小/中/大"。
// 规则口径：1–2 艘小型、3–5 艘中型、6 艘以上大型。
func contactSizeClass(count int) string {
	switch {
	case count <= 2:
		return "small"
	case count <= 5:
		return "medium"
	}
	return "large"
}

// —— 侦察机的暴露与 CAP 反制（规则书 551–559 行）——

// reconInEnemyCAPRange 判断某坐标是否处于指定阵营 CAP（含到位的空中掩护）的掩护范围内（巡逻点/前出点及 1 hex）。
func reconInEnemyCAPRange(state State, coord string, capFaction string) bool {
	found := false
	forEachAircraft(&state, func(aircraft Aircraft) {
		core := aircraft.Core()
		if core.Faction == capFaction && isCAPStatus(core.Status) && !core.Returning && Distance(capCoord(state, aircraft), coord) <= 1 {
			found = true
		}
	})
	return found
}

// reconExposureChance 侦察机被发现的概率：基础 30%，处于敌方 CAP 范围内 50%，敌方美军对空雷达额外 +20%。
func reconExposureChance(state State, recon Aircraft) float64 {
	enemy := opposingFaction(recon.Core().Faction)
	chance := 30.0
	if reconInEnemyCAPRange(state, recon.Core().Coord, enemy) {
		chance = 50
	}
	// 敌方对空雷达越成熟，侦察机越容易被抓到（美军 +20%）。
	if bonus := rulesFor(state, enemy).AirRadarReconDetectBonus; bonus > 0 {
		for _, unit := range state.Units {
			if unit.Faction == enemy && unit.Card.AirRadar && !EnsureDamage(unit).AirRadarDisabled {
				chance += bonus
				break
			}
		}
	}
	if chance > 100 {
		chance = 100
	}
	return chance
}

// reconSectorCoversCoord 按这架飞机当前实际使用的搜索扇面判断目标是否在覆盖范围内。
// 搜索时母舰移动会带动扇面顶点，因此接替判定也必须使用母舰当前位置。
func reconSectorCoversCoord(state *State, aircraft *AirUnit, coord string) bool {
	if aircraft == nil || aircraft.ReconRadius <= 0 {
		return false
	}
	origin := aircraft.OriginCoord
	if carrier := state.Units[aircraft.CarrierID]; carrier != nil {
		origin = carrier.Coord
	}
	return containsCoord(ReconSectorHexes(state.Map, origin, aircraft.Heading, aircraft.SectorWidth, aircraft.ReconRadius), coord)
}

func groundReconSectorCoversCoord(state *State, aircraft *AirfieldAirUnit, coord string) bool {
	if aircraft == nil || aircraft.ReconRadius <= 0 {
		return false
	}
	return containsCoord(ReconSectorHexes(state.Map, aircraft.OriginCoord, aircraft.Heading, aircraft.SectorWidth, aircraft.ReconRadius), coord)
}

// handoffReconTracking 在跟踪机被 CAP 击退后安排接替，不刷新情报或移动任何飞机。
// 优先使用同任务的全部空闲侦察机；没有时才使用扇面覆盖目标的其他任务空闲机。
func handoffReconTracking(state *State, recon Aircraft, fleetID string) []EngineEvent {
	if recon == nil || recon.Core() == nil || fleetID == "" {
		return nil
	}
	core := recon.Core()
	core.TrackingFleetID = ""
	members := fleetMembers(state, fleetID)
	if len(members) == 0 {
		return nil
	}
	ids := make([]string, 0, len(state.Aircraft))
	for id := range state.Aircraft {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	idle := make([]*AirUnit, 0)
	sameTask := make([]*AirUnit, 0)
	for _, id := range ids {
		other := state.Aircraft[id]
		if other == nil || other.ID == core.ID || other.Faction != core.Faction || other.Status != "recon" || other.Returning || other.TrackingFleetID != "" || !airborne(other) {
			continue
		}
		idle = append(idle, other)
		if core.TaskID != "" && other.TaskID == core.TaskID {
			sameTask = append(sameTask, other)
		}
	}
	groundIdle := make([]*AirfieldAirUnit, 0)
	groundSameTask := make([]*AirfieldAirUnit, 0)
	for _, id := range sortedGroundAirIDsAll(*state) {
		other := state.GroundAir[id]
		if other == nil || other.Faction != core.Faction || other.Status != "recon" || other.Returning || other.TrackingFleetID != "" || !airborne(other) {
			continue
		}
		groundIdle = append(groundIdle, other)
		if core.TaskID != "" && other.TaskID == core.TaskID {
			groundSameTask = append(groundSameTask, other)
		}
	}
	candidates := sameTask
	groundCandidates := groundSameTask
	if len(candidates)+len(groundCandidates) == 0 {
		for _, other := range idle {
			if other.TaskID == "" || other.TaskID == core.TaskID || !reconSectorCoversCoord(state, other, members[0].Coord) {
				continue
			}
			candidates = append(candidates, other)
		}
		for _, other := range groundIdle {
			if other.TaskID == "" || other.TaskID == core.TaskID || !groundReconSectorCoversCoord(state, other, members[0].Coord) {
				continue
			}
			groundCandidates = append(groundCandidates, other)
		}
	}
	events := make([]EngineEvent, 0, len(candidates)+len(groundCandidates))
	for _, other := range candidates {
		other.TrackingFleetID = fleetID
		events = append(events, EngineEvent{Type: "recon_relief", Audience: other.Faction, Text: fmt.Sprintf("%s从%s前往%s接替跟踪敌方舰队", other.Model, other.Coord, members[0].Coord)})
	}
	for _, other := range groundCandidates {
		other.TrackingFleetID = fleetID
		events = append(events, EngineEvent{Type: "recon_relief", Audience: other.Faction, Text: fmt.Sprintf("%s从%s前往%s接替跟踪敌方舰队", other.Model, other.Coord, members[0].Coord)})
	}
	return events
}

// reconCAPAttackChance 是 CAP（含到位的空中掩护）拦截头顶已被发现的跟踪机的成功率：1 格内的可作战 CAP 只做一次判定，
// 第一架 25%，之后每架吃掉剩余差距的 3%（渐近 100%），再乘侦察机所在格的目视天气系数。
func reconCAPAttackChance(state State, recon Aircraft) float64 {
	core := recon.Core()
	count := 0
	forEachAircraft(&state, func(cap Aircraft) {
		capCore := cap.Core()
		if capCore.Faction == opposingFaction(core.Faction) && isCAPStatus(capCore.Status) && !capCore.Returning && Distance(capCoord(state, cap), core.Coord) <= 1 {
			count++
		}
	})
	if count == 0 {
		return 0
	}
	chance := 100 - 75*math.Pow(0.97, float64(count-1))
	return min(100, max(0, applyWeatherToDetection(chance, weatherAt(state.Map, core.Coord))))
}

// resolveReconExposure 回合末处理跟踪中的舰载与岸基侦察机：暴露判定 + 敌方 CAP 尝试攻击。
func resolveReconExposure(state *State) []EngineEvent {
	events := []EngineEvent{}
	tracking := []Aircraft{}
	forEachAircraft(state, func(recon Aircraft) {
		if recon.Core().Status == "recon" {
			tracking = append(tracking, recon)
		}
	})
	sort.SliceStable(tracking, func(i, j int) bool { return tracking[i].Core().ID < tracking[j].Core().ID })
	for _, recon := range tracking {
		core := recon.Core()
		if core.TrackingFleetID == "" {
			continue
		}
		members := fleetMembers(state, core.TrackingFleetID)
		if len(members) == 0 || core.Coord != members[0].Coord {
			continue
		}
		enemy := opposingFaction(core.Faction)
		if probabilityRoll(&state.RNGState) <= reconExposureChance(*state, recon) {
			// 基础 30% 的暴露判定跟雷达无关（目视/无线电测向也可能暴露），
			// 所以文案不能写成"被雷达发现"——日军没有对空雷达也会收到这条。
			events = append(events, EngineEvent{Type: "recon_spotted", Audience: enemy, Text: "侦察机位置被发现：" + core.Coord})
		}
		if !reconInEnemyCAPRange(*state, core.Coord, enemy) {
			continue
		}
		// 只拦截已经被发现的跟踪机：雷达、目视或侦察扇面没照到的小编队，CAP 不知道去哪找。
		if !visibleAirTaskFaction(*state, enemy, recon) {
			continue
		}
		chance := reconCAPAttackChance(*state, recon)
		if probabilityRoll(&state.RNGState) > chance {
			continue
		}
		switch unit := recon.(type) {
		case *AirUnit:
			recordCAPAirEngagement(state, enemy, []*AirUnit{unit}, core.Coord)
		case *AirfieldAirUnit:
			projected := groundAirUnit(*state, unit)
			recordCAPAirEngagement(state, enemy, []*AirUnit{&projected}, core.Coord)
		}
		trackedFleetID := core.TrackingFleetID
		outcome, hitEvents := applyAircraftHit(state, recon)
		events = append(events, hitEvents...)
		if outcome != "" {
			events = append(events, EngineEvent{Type: "recon_intercepted", Audience: enemy, Text: "CAP 攻击跟踪中的侦察机：" + outcome})
		}
		if outcome != "" && outcome != "无效果" {
			events = append(events, handoffReconTracking(state, recon, trackedFleetID)...)
		}
	}
	return events
}
