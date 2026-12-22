package game

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

func contactCoords(state State) []string {
	set := map[string]bool{}
	for _, unit := range state.Units {
		set[unit.Coord] = true
	}
	coords := make([]string, 0, len(set))
	for coord := range set {
		coords = append(coords, coord)
	}
	sort.Strings(coords)
	return coords
}

func unitsAt(state State, coord string) []Unit {
	units := []Unit{}
	for _, unit := range state.Units {
		if unit.Coord == coord {
			units = append(units, *unit)
		}
	}
	sort.Slice(units, func(i, j int) bool { return units[i].ID < units[j].ID })
	return units
}

func detectContacts(state *State) []EngineEvent {
	events := detectVisualContacts(state)
	for _, coord := range contactCoords(*state) {
		members := unitsAt(*state, coord)
		factions := map[string][]Unit{}
		for _, unit := range members {
			factions[unit.Faction] = append(factions[unit.Faction], unit)
		}
		if len(factions) < 2 {
			continue
		}
		observers := make([]string, 0, len(factions))
		for observer := range factions {
			observers = append(observers, observer)
		}
		sort.Strings(observers)
		for _, observer := range observers {
			friendly := factions[observer]
			for _, enemy := range members {
				if enemy.Faction == observer {
					continue
				}
				recordContact(state, observer, FleetKey(&enemy), fleetMembers(state, FleetKey(&enemy)))
			}
			events = append(events, EngineEvent{Type: "contact", Audience: observer, Text: fmt.Sprintf("%s在%s与敌方舰队发生接触（%d艘己方舰船）", friendly[0].FleetName, coord, len(friendly))})
		}
	}
	return events
}

// detectVisualContacts 记录 1 hex 内的自动目视接触，并按统一节奏提升情报。
// VisibleUnits 会把这些舰队按真实坐标画出来，但如果不留接触记录，
// 玩家在地图上点得到目标、服务端却判定"没有情报不能盲打"，打击流程就断在这里。
func detectVisualContacts(state *State) []EngineEvent {
	events := []EngineEvent{}
	seen := map[string]bool{}
	// 按 ID 排序遍历：事件顺序和记录顺序必须可复现，否则同种子两局会对不上。
	for _, enemyID := range sortedUnitIDs(state.Units) {
		enemy := state.Units[enemyID]
		if enemy == nil {
			continue
		}
		fleetID := FleetKey(enemy)
		for _, friendlyID := range sortedUnitIDs(state.Units) {
			friendly := state.Units[friendlyID]
			if friendly == nil || friendly.Faction == enemy.Faction {
				continue
			}
			if Distance(friendly.Coord, enemy.Coord) > visualContactRange {
				continue
			}
			key := friendly.Faction + "|" + fleetID
			if seen[key] {
				continue
			}
			seen[key] = true
			members := fleetMembers(state, fleetID)
			if len(members) == 0 {
				continue
			}
			// 近距目视接触：按正常节奏每回合 +1 级（上限 4 级），且立即将初报转为已复核。
			level, fogEvents := recordContactWithSource(state, friendly.Faction, fleetID, members, ReconSource{
				ObserverID: friendly.ID,
				Kind:       "visual",
				AllowBDA:   true,
			})
			events = append(events, EngineEvent{Type: "visual_contact", Audience: friendly.Faction, Text: fmt.Sprintf("目视发现%s在%s（%d艘），情报等级升至%d", enemy.FleetName, enemy.Coord, len(members), level)})
			events = append(events, fogEvents...)
		}
	}
	return events
}

func resolveContacts(state *State) []EngineEvent {
	prior := map[string]map[string]bool{}
	for _, coord := range contactCoords(*state) {
		prior[coord] = map[string]bool{}
		for _, unit := range unitsAt(*state, coord) {
			enemies := []Unit{}
			for _, enemy := range unitsAt(*state, coord) {
				if enemy.Faction != unit.Faction {
					enemies = append(enemies, enemy)
				}
			}
			prior[coord][unit.Faction] = priorDetection(*state, unit.Faction, enemies)
		}
	}
	// 上一回合就在打炮战的 hex：这一回合原本在交战的舰队不算新来者，不能突袭。
	ongoing := state.SurfaceBattles
	state.SurfaceBattles = map[string]bool{}
	events := detectContacts(state)
	for _, coord := range contactCoords(*state) {
		members := unitsAt(*state, coord)
		factions := map[string][]Unit{}
		for _, unit := range members {
			factions[unit.Faction] = append(factions[unit.Faction], unit)
		}
		if len(factions) < 2 {
			continue
		}
		longRange, evasionEvents := resolveSurfaceEvasion(state, coord, factions, ongoing[coord])
		events = append(events, evasionEvents...)
		if len(factions) < 2 {
			continue
		}
		state.SurfaceBattles[coord] = true
		events = append(events, resolveSurfaceBattleAtRange(state, coord, factions, prior[coord], ongoing[coord], longRange)...)
	}
	return events
}

// aliveUnits 只留下还浮在水面的船；延迟沉没舰船即使尚未从地图移除，也会因强度为 0 被排除。
// 水面炮战和鱼雷的目标池用它刷新，0 强度舰船不能再承受后续命中。
func aliveUnits(state *State, units []Unit) []Unit {
	alive := make([]Unit, 0, len(units))
	for _, unit := range units {
		if current := state.Units[unit.ID]; current != nil && current.Strength > 0 {
			alive = append(alive, unit)
		}
	}
	return alive
}

func maxConfusion(members []Unit) int {
	confusion := 0
	for _, unit := range members {
		if unit.Confusion > confusion {
			confusion = unit.Confusion
		}
	}
	return confusion
}

// hasSurfaceRadar 判断舰队里是否还有可用的对海搜索雷达。
// 突袭判定的"对海雷达+1"是"先敌发现"的加成，属于搜索功能，所以火控雷达坏了不影响这里。
func hasSurfaceRadar(members []Unit) bool {
	for _, unit := range members {
		if unit.Card.SurfaceRadar && !EnsureDamage(&unit).SurfaceRadarDisabled {
			return true
		}
	}
	return false
}

// hasFireControlRadar 判断开火舰船的火控雷达是否还能给炮击加成。
// 搜索雷达损坏不影响命中率，只有火控雷达损坏才失去命中系数加成。
func hasFireControlRadar(unit *Unit) bool {
	if EnsureDamage(unit).FireControlRadarDisabled {
		return false
	}
	if unit.Card.FireControlRadar != nil {
		return *unit.Card.FireControlRadar
	}
	// 老存档没有这个字段：沿用旧语义（有对海雷达就算有火控）。
	return unit.Card.SurfaceRadar
}

// hasFleetFireControlRadar 判断舰队里是否还有可用的火控雷达。
func hasFleetFireControlRadar(members []Unit) bool {
	for i := range members {
		if hasFireControlRadar(&members[i]) {
			return true
		}
	}
	return false
}

func priorDetection(state State, observer string, enemies []Unit) bool {
	for _, enemy := range enemies {
		if contact := state.Contacts[observer][FleetKey(&enemy)]; contact != nil && contact.Level > 0 {
			return true
		}
	}
	return false
}

func isTorpedoSquadron(members []Unit) bool {
	if len(members) == 0 {
		return false
	}
	for _, unit := range members {
		switch unit.Type {
		case "TRS", "BB", "BC", "CV", "CVE", "CVL":
			return false
		}
	}
	return true
}

// carrierCount 返回舰队里的航母数量（CV/CVL/CVE），突袭判定每艘 -1。
func carrierCount(members []Unit) int {
	return countShipTypes(members, "CV", "CVE", "CVL")
}

// countShipTypes 数舰队里属于给定舰种的船；运输船和航母一样，突袭判定每艘 -1。
func countShipTypes(members []Unit, types ...string) int {
	count := 0
	for _, unit := range members {
		for _, typ := range types {
			if unit.Type == typ {
				count++
				break
			}
		}
	}
	return count
}

func surpriseScore(state *State, faction string, members, enemies []Unit, prior bool) (int, []string) {
	score, _, mods := surpriseRoll(state, faction, members, enemies, prior)
	return score, mods
}

// surpriseRoll 投突袭骰并返回（合计, 骰面, 修正）；骰面单独给战报用，让玩家能看出是骰差还是修正少。
func surpriseRoll(state *State, faction string, members, enemies []Unit, prior bool) (int, int, []string) {
	die := d6(state)
	score := die
	modifiers := []string{}
	rules := rulesFor(*state, faction)
	if rules.SurpriseEliteBonus > 0 {
		score += rules.SurpriseEliteBonus
		modifiers = append(modifiers, "精锐+1")
	}
	if rules.SurpriseNightBonus > 0 {
		score += rules.SurpriseNightBonus
		modifiers = append(modifiers, "夜战+1")
	}
	if rules.SurpriseTorpedoBonus > 0 {
		if isTorpedoSquadron(members) {
			score += rules.SurpriseTorpedoBonus
			modifiers = append(modifiers, fmt.Sprintf("雷击队+%d", rules.SurpriseTorpedoBonus))
		}
	}
	if rules.SurpriseRadarBonus > 0 && hasSurfaceRadar(members) {
		score += rules.SurpriseRadarBonus
		modifiers = append(modifiers, "对海雷达+1")
	}
	if carriers := carrierCount(members); carriers > 0 {
		score -= carriers
		modifiers = append(modifiers, fmt.Sprintf("航母-%d", carriers))
	}
	if transports := countShipTypes(members, "TRS"); transports > 0 {
		score -= transports
		modifiers = append(modifiers, fmt.Sprintf("运输船-%d", transports))
	}
	if rules.SurpriseYearBonus > 0 {
		score += rules.SurpriseYearBonus
		modifiers = append(modifiers, "年份+1")
	}
	if prior {
		score++
		modifiers = append(modifiers, "预先发现+1")
	}
	if maxConfusion(members) > 0 {
		score--
		modifiers = append(modifiers, "混乱-1")
	}
	return score, die, modifiers
}

// gunneryInitiativeScore 计算炮战先后手骰：1d6 + 日军夜间(+1) + 对海搜索雷达(+1) + 火控雷达(+1) + 混乱(-1)。
func gunneryInitiativeScore(state *State, faction string, members []Unit) (int, []string) {
	score, _, mods := gunneryInitiativeRoll(state, faction, members)
	return score, mods
}

// gunneryInitiativeRoll 投炮战先手骰并返回（合计, 骰面, 修正）。
func gunneryInitiativeRoll(state *State, faction string, members []Unit) (int, int, []string) {
	die := d6(state)
	score := die
	modifiers := []string{}
	if doctrineOf(*state, faction) == DoctrineJapan && state.Night {
		score++
		modifiers = append(modifiers, "夜间+1")
	}
	if hasSurfaceRadar(members) {
		score++
		modifiers = append(modifiers, "对海雷达+1")
	}
	if hasFleetFireControlRadar(members) {
		score++
		modifiers = append(modifiers, "火控雷达+1")
	}
	if maxConfusion(members) > 0 {
		score--
		modifiers = append(modifiers, "混乱-1")
	}
	return score, die, modifiers
}

func targetRow(unitType string) int {
	switch unitType {
	case "BB":
		return 0
	case "BC":
		return 1
	case "CV", "CVL", "CVE":
		return 2
	case "CA":
		return 3
	case "CL":
		return 4
	case "DD":
		return 5
	default:
		return 6
	}
}

func targetWeight(attacker, target string) int {
	row := targetRow(target)
	attacker = CarrierEquivalentType(attacker)
	table := map[string][7]int{
		"BB": {7, 7, 9, 7, 1, 1, 3},
		"BC": {5, 7, 9, 7, 3, 1, 3},
		"CA": {3, 3, 7, 5, 7, 7, 1},
		"CL": {1, 1, 1, 3, 7, 7, 1},
		"DD": {1, 1, 1, 1, 7, 7, 1},
		"CV": {1, 1, 1, 1, 3, 7, 1},
	}
	weights, ok := table[attacker]
	if !ok {
		return 1
	}
	return weights[row]
}

func selectWeightedTarget(state *State, attacker *Unit, enemies []Unit) *Unit {
	total := 0
	for _, target := range enemies {
		total += targetWeight(attacker.Type, target.Type)
	}
	if total == 0 {
		return nil
	}
	roll := int(nextUint64(&state.RNGState) % uint64(total))
	for index := range enemies {
		roll -= targetWeight(attacker.Type, enemies[index].Type)
		if roll < 0 {
			return state.Units[enemies[index].ID]
		}
	}
	return nil
}

func seaplaneSpotting(state State, attacker *Unit) bool {
	carrier := state.Units[attacker.ID]
	if carrier == nil {
		return false
	}
	for _, aircraft := range state.Aircraft {
		mother := state.Units[aircraft.CarrierID]
		if aircraft.Seaplane && aircraft.Status == "recon" && mother != nil && FleetKey(mother) == FleetKey(carrier) {
			return true
		}
	}
	return false
}

func gunneryChance(state State, attacker, target *Unit, enemies []Unit) float64 {
	chance := 25.0
	if seaplaneSpotting(state, attacker) {
		chance += 10
	}
	if EnsureDamage(target).Fire == "burning" {
		chance += 10
	}
	weather := weatherAt(state.Map, target.Coord)
	switch weather {
	case "rain":
		chance -= 5
	case "storm":
		chance -= 10
	}
	if chance < 0 {
		chance = 0
	}
	if maxConfusion(fleetMembers(&state, FleetKey(attacker))) > 0 {
		chance *= 0.75
	}
	if hasFireControlRadar(attacker) {
		chance *= 1.5
		if weather == "rain" || weather == "storm" {
			chance *= 1.5
		}
	}
	return math.Max(0, math.Min(100, chance))
}

type firingSlot struct {
	shipIndex int
	shotIndex int
	total     int
}

type volleySegment struct {
	weaponID      string
	weaponName    string
	weaponType    string
	weaponFaction string
	weaponFleetID string
	targetID      string
	targetName    string
	targetType    string
	targetFaction string
	targetFleetID string
	targetBefore  SurfaceShipState
	targetAfter   SurfaceShipState
	fired         int
	hits          int
	chance        float64
	damageEvents  []EngineEvent
}

// buildFiringSchedule 按队内各舰开火次数排出交错开火列表：
// 每艘舰的各发炮弹在 [0, 1) 上按 (2k+1)/(2*total) 均匀分布，同一时间点的多舰随机打散。
func buildFiringSchedule(state *State, shots []int) []int {
	totalShots := 0
	for _, n := range shots {
		totalShots += n
	}
	if totalShots == 0 {
		return nil
	}
	slots := make([]firingSlot, 0, totalShots)
	for shipIndex, count := range shots {
		for k := 0; k < count; k++ {
			slots = append(slots, firingSlot{shipIndex: shipIndex, shotIndex: k, total: count})
		}
	}
	sort.Slice(slots, func(i, j int) bool {
		lhs := (2*slots[i].shotIndex + 1) * slots[j].total
		rhs := (2*slots[j].shotIndex + 1) * slots[i].total
		if lhs != rhs {
			return lhs < rhs
		}
		return slots[i].shipIndex < slots[j].shipIndex
	})
	for start := 0; start < len(slots); {
		end := start + 1
		for end < len(slots) && (2*slots[end].shotIndex+1)*slots[start].total == (2*slots[start].shotIndex+1)*slots[end].total {
			end++
		}
		for i := end - 1; i > start; i-- {
			j := start + int(nextUint64(&state.RNGState)%uint64(i-start+1))
			slots[i], slots[j] = slots[j], slots[i]
		}
		start = end
	}
	order := make([]int, len(slots))
	for i, slot := range slots {
		order[i] = slot.shipIndex
	}
	return order
}

// shipFireRateMultiplier 返回舰种的射速补偿系数：
// BB/BC ×1.0，CA ×1.25，CL ×1.75，DD ×2.25。
func shipFireRateMultiplier(unitType string) float64 {
	switch unitType {
	case "BB", "BC":
		return 1.0
	case "CA":
		return 1.25
	case "CL":
		return 1.75
	case "DD":
		return 2.25
	default:
		return 1.0
	}
}

// shipHasMainGuns 判断舰船是否具备主炮开火能力（兼容只填旧 Gunnery 字段的测试桩与老存档）。
func shipHasMainGuns(unit *Unit) bool {
	return unit != nil && (unit.Card.MainGunCount > 0 || unit.Card.Gunnery > 0)
}

// shipBurning 起火燃烧的舰船主炮和鱼雷都无法开火；小型火灾不影响水面开火。
func shipBurning(unit *Unit) bool {
	return unit != nil && EnsureDamage(unit).Fire == "burning"
}

// shipExpectedShots 计算舰船本轮的期望开火次数（主炮门数 × 射速补偿，阵位被压住时减半）。
func shipExpectedShots(unit *Unit, halfGuns bool) float64 {
	if unit == nil {
		return 0
	}
	var shots float64
	if unit.Card.MainGunCount > 0 {
		shots = float64(unit.Card.MainGunCount) * shipFireRateMultiplier(unit.Type)
	} else if unit.Card.Gunnery > 0 {
		shots = float64(unit.Card.Gunnery)
	} else {
		return 0
	}
	if halfGuns {
		if unit.Card.MainGunCount == 0 && unit.Card.Gunnery == 1 {
			return 0
		}
		shots /= 2.0
	}
	return shots
}

// rollFractionalCount 将带小数的次数折算为整数：向下取整，小数部分按百分比概率额外 +1。
func rollFractionalCount(state *State, value float64) int {
	if value <= 0 {
		return 0
	}
	base := int(math.Floor(value))
	frac := (value - float64(base)) * 100
	if frac > 0 && probabilityRoll(&state.RNGState) < frac {
		base++
	}
	return base
}

// gunneryVolley 结算一支舰队的一轮齐射。halfGuns 为真时是被压住阵位的炮战：
// 开火次数减半（主炮门数 × 射速补偿 ÷ 2，小数部分按概率补 1）。
// 队内各舰先按开火次数排出交错列表并逐发轮流开火，每次命中立即结算损伤；
// 某舰当前锁定的目标被击沉后，下一次轮到该舰开火时自动转火同敌军舰队下一艘存活舰船。
func gunneryVolley(state *State, attackers, enemies []Unit, halfGuns bool) ([]Hit, []EngineEvent) {
	return gunneryVolleyAtRange(state, attackers, enemies, halfGuns, false)
}

func gunneryVolleyAtRange(state *State, attackers, enemies []Unit, halfGuns, longRange bool) ([]Hit, []EngineEvent) {
	hits, events, _ := gunneryVolleyDetailedAtRange(state, attackers, enemies, halfGuns, longRange)
	return hits, events
}

func gunneryVolleyDetailedAtRange(state *State, attackers, enemies []Unit, halfGuns, longRange bool) ([]Hit, []EngineEvent, []SurfaceBattleAction) {
	hits := []Hit{}
	events := []EngineEvent{}
	actions := []SurfaceBattleAction{}
	if len(aliveUnits(state, enemies)) == 0 {
		return hits, events, actions
	}
	label := ""
	if longRange {
		label = "（远距离）"
	}
	if halfGuns {
		label += "（阵位被压住，半数火炮）"
	}
	ships := make([]*Unit, 0, len(attackers))
	shots := make([]int, 0, len(attackers))
	for _, attacker := range attackers {
		weapon := state.Units[attacker.ID]
		if !shipHasMainGuns(weapon) {
			continue
		}
		if shipBurning(weapon) {
			events = append(events, EngineEvent{Type: "guns_silenced_by_fire", Audience: weapon.Faction, Text: weapon.Name + "起火燃烧，主炮无法开火"})
			continue
		}
		count := rollFractionalCount(state, shipExpectedShots(weapon, halfGuns))
		if count <= 0 {
			continue
		}
		ships = append(ships, weapon)
		shots = append(shots, count)
	}
	if len(ships) == 0 {
		return hits, events, actions
	}
	schedule := buildFiringSchedule(state, shots)
	targets := make([]*Unit, len(ships))
	activeSegs := make([]*volleySegment, len(ships))
	completed := make([]*volleySegment, 0, len(ships))
	for _, idx := range schedule {
		weapon := state.Units[ships[idx].ID]
		if weapon == nil {
			continue
		}
		target := targets[idx]
		if target == nil || state.Units[target.ID] == nil || state.Units[target.ID].Strength <= 0 {
			if activeSegs[idx] != nil && activeSegs[idx].fired > 0 {
				completed = append(completed, activeSegs[idx])
			}
			activeSegs[idx] = nil
			targets[idx] = nil
			alive := aliveUnits(state, enemies)
			if len(alive) == 0 {
				break
			}
			target = selectWeightedTarget(state, weapon, alive)
			if target == nil {
				break
			}
			targets[idx] = target
			targetBefore := surfaceShipSnapshot(target)
			activeSegs[idx] = &volleySegment{
				weaponID:      weapon.ID,
				weaponName:    weapon.Name,
				weaponType:    weapon.Type,
				weaponFaction: weapon.Faction,
				weaponFleetID: FleetKey(weapon),
				targetID:      target.ID,
				targetName:    target.Name,
				targetType:    target.Type,
				targetFaction: target.Faction,
				targetFleetID: FleetKey(target),
				targetBefore:  targetBefore,
				targetAfter:   targetBefore,
			}
		}
		seg := activeSegs[idx]
		chance := gunneryChance(*state, weapon, target, aliveUnits(state, enemies))
		if longRange {
			chance *= 0.5
		}
		seg.fired++
		seg.chance = chance
		if probabilityRoll(&state.RNGState) < chance {
			hit := Hit{AttackerID: weapon.ID, TargetID: target.ID, Cause: HitShell}
			hits = append(hits, hit)
			seg.hits++
			seg.damageEvents = append(seg.damageEvents, applyHits(state, []Hit{hit})...)
			seg.targetAfter = *surfaceShipAfter(state, seg.targetID, seg.targetBefore)
		}
	}
	for _, seg := range activeSegs {
		if seg != nil && seg.fired > 0 {
			completed = append(completed, seg)
		}
	}
	for _, seg := range completed {
		events = append(events, EngineEvent{
			Type:     "gunnery_volley",
			Audience: "all",
			Text:     fmt.Sprintf("%s%s炮击%s：%d次判定，命中率%.1f%%，命中%d次", seg.weaponName, label, seg.targetName, seg.fired, seg.chance, seg.hits),
		})
		events = append(events, seg.damageEvents...)
		actions = append(actions, SurfaceBattleAction{
			Kind:            "gunnery",
			AttackerFleetID: seg.weaponFleetID,
			AttackerID:      seg.weaponID,
			AttackerName:    seg.weaponName,
			AttackerType:    seg.weaponType,
			AttackerFaction: seg.weaponFaction,
			TargetFleetID:   seg.targetFleetID,
			TargetID:        seg.targetID,
			TargetName:      seg.targetName,
			TargetType:      seg.targetType,
			TargetFaction:   seg.targetFaction,
			Shots:           seg.fired,
			Hits:            seg.hits,
			ChancePercent:   seg.chance,
			HalfGuns:        halfGuns,
			LongRange:       longRange,
			TargetBefore:    surfaceShipStateCopy(&seg.targetBefore),
			TargetAfter:     surfaceShipStateCopy(&seg.targetAfter),
		})
	}
	return hits, events, actions
}

// torpedoChance 计算一次齐射的命中率：
// 基础 25%；慢速 +10、失去动力 +20、快速 -10、驱逐舰 -10、夜间 +10；
// 美军 1944 年以前 -20；己方处于混乱状态时命中率 ×0.75。
func torpedoChance(state State, weapon *Unit, target *Unit) float64 {
	chance := 25.0
	switch EffectiveSpeedClass(target) {
	case "slow":
		chance += 10
	case "fast":
		chance -= 10
	}
	if shipDisabled(target) {
		chance += 20
	}
	if target.Type == "DD" {
		chance -= 10
	}
	if state.Night {
		chance += 10
	}
	chance -= rulesFor(state, weapon.Faction).EarlyRadarPenalty
	if chance < 0 {
		chance = 0
	}
	if maxConfusion(fleetMembers(&state, FleetKey(weapon))) > 0 {
		chance *= 0.75
	}
	return math.Max(0, math.Min(100, chance))
}

func torpedoVolley(state *State, attackers, enemies []Unit) ([]Hit, []EngineEvent) {
	return torpedoVolleyAtRange(state, attackers, enemies, false)
}

func torpedoVolleyAtRange(state *State, attackers, enemies []Unit, longRange bool) ([]Hit, []EngineEvent) {
	hits, events, _ := torpedoVolleyDetailedAtRange(state, attackers, enemies, longRange)
	return hits, events
}

func torpedoVolleyDetailedAtRange(state *State, attackers, enemies []Unit, longRange bool) ([]Hit, []EngineEvent, []SurfaceBattleAction) {
	hits := []Hit{}
	events := []EngineEvent{}
	actions := []SurfaceBattleAction{}
	enemies = aliveUnits(state, enemies)
	if len(enemies) == 0 {
		return hits, events, actions
	}
	for _, attacker := range attackers {
		enemies = aliveUnits(state, enemies)
		if len(enemies) == 0 {
			break
		}
		weapon := state.Units[attacker.ID]
		if weapon == nil || weapon.Card.TorpedoSalvos <= 0 || EnsureDamage(weapon).TorpedoDisabled {
			continue
		}
		if shipBurning(weapon) {
			events = append(events, EngineEvent{Type: "torpedo_silenced_by_fire", Audience: weapon.Faction, Text: weapon.Name + "起火燃烧，无法发射鱼雷"})
			continue
		}
		target := enemies[nextUint64(&state.RNGState)%uint64(len(enemies))]
		targetBefore := surfaceShipSnapshot(&target)
		chance := torpedoChance(*state, weapon, &target)
		// 远距离交战压低命中率，但日军氧气鱼雷射程够远，不吃这一刀。
		if longRange && !rulesFor(*state, weapon.Faction).OxygenTorpedo {
			chance *= 0.5
		}
		weapon.Card.TorpedoSalvos--
		count := 0
		damageEvents := []EngineEvent{}
		for shot := 0; shot < 4; shot++ {
			if probabilityRoll(&state.RNGState) < chance {
				hit := Hit{AttackerID: weapon.ID, TargetID: target.ID, Cause: HitTorpedo}
				hits = append(hits, hit)
				count++
				damageEvents = append(damageEvents, applyHits(state, []Hit{hit})...)
			}
		}
		events = append(events, EngineEvent{Type: "torpedo_volley", Audience: "all", Text: fmt.Sprintf("%s向%s齐射4枚鱼雷：命中率%.1f%%，命中%d次", weapon.Name, target.Name, chance, count)})
		events = append(events, damageEvents...)
		actions = append(actions, SurfaceBattleAction{
			Kind:            "torpedo",
			AttackerFleetID: FleetKey(weapon),
			AttackerID:      weapon.ID,
			AttackerName:    weapon.Name,
			AttackerType:    weapon.Type,
			AttackerFaction: weapon.Faction,
			TargetFleetID:   FleetKey(&target),
			TargetID:        target.ID,
			TargetName:      target.Name,
			TargetType:      target.Type,
			TargetFaction:   target.Faction,
			Shots:           4,
			Hits:            count,
			ChancePercent:   chance,
			LongRange:       longRange,
			TargetBefore:    surfaceShipStateCopy(&targetBefore),
			TargetAfter:     surfaceShipAfter(state, target.ID, targetBefore),
		})
	}
	return hits, events, actions
}

// positionChancePerKnot 是目标每比己方快 1 节时压制阵位的概率（百分数，10 节及以上封顶 100%）。
const positionChancePerKnot = 10.0

func positionSeizeChance(attackerKnots, targetKnots int, targetCanFormLine bool) float64 {
	if !targetCanFormLine || targetKnots <= attackerKnots {
		return 0
	}
	chance := float64(targetKnots-attackerKnots) * positionChancePerKnot
	if chance > 100 {
		return 100
	}
	return chance
}

// fleetMovedThisTurn 判断一支舰队本回合有没有移动过：开进交战 hex 的新来者才算。
func fleetMovedThisTurn(state *State, members []Unit) bool {
	for _, member := range members {
		if unit := state.Units[member.ID]; unit != nil && unit.Moved {
			return true
		}
	}
	return false
}

// fleetCanFormLine 判断舰队能不能排出水面战列：有航母或运输船就压不住别人的阵位。
func fleetCanFormLine(members []Unit) bool {
	for _, member := range members {
		switch member.Type {
		case "CV", "CVL", "CVE", "TRS":
			return false
		}
	}
	return true
}

// fleetPositionKnots 取舰队里最慢那艘船的航速。
func fleetPositionKnots(state State, members []Unit) int {
	knots := -1
	for _, member := range members {
		unit := state.Units[member.ID]
		if unit == nil {
			continue
		}
		if k := FleetCycleKnots(state, unit); knots < 0 || k < knots {
			knots = k
		}
	}
	if knots < 0 {
		return 0
	}
	return knots
}

// battleFleet 是同格混战里的一支参战舰队：突袭、炮战先手、炮战对象、阵位和混乱都按它算。
type battleFleet struct {
	key      string
	faction  string
	name     string
	members  []Unit
	moved    bool
	line     bool
	knots    int
	surprise int
	score    int
	target   *battleFleet
	half     bool
}

// alive 返回舰队里还浮在水面上的舰船数。
func (f *battleFleet) alive(state *State) int {
	count := 0
	for _, member := range f.members {
		if state.Units[member.ID] != nil {
			count++
		}
	}
	return count
}

// aliveMembers 返回舰队里当前仍存活的舰船快照（顺序与原成员一致）。
func (f *battleFleet) aliveMembers(state *State) []Unit {
	alive := make([]Unit, 0, len(f.members))
	for _, member := range f.members {
		if unit := state.Units[member.ID]; unit != nil {
			alive = append(alive, *unit)
		}
	}
	return alive
}

// sortBattleFleetsRandomTies 按分数从高到低排序；点数相同的舰队使用对局 RNG 随机决定先后。
func sortBattleFleetsRandomTies(state *State, fleets []*battleFleet, scoreOf func(*battleFleet) int) {
	sort.SliceStable(fleets, func(i, j int) bool {
		si, sj := scoreOf(fleets[i]), scoreOf(fleets[j])
		if si != sj {
			return si > sj
		}
		return fleets[i].key < fleets[j].key
	})
	for start := 0; start < len(fleets); {
		end := start + 1
		base := scoreOf(fleets[start])
		for end < len(fleets) && scoreOf(fleets[end]) == base {
			end++
		}
		for i := end - 1; i > start; i-- {
			j := start + int(nextUint64(&state.RNGState)%uint64(i-start+1))
			fleets[i], fleets[j] = fleets[j], fleets[i]
		}
		start = end
	}
}

// battleFleetsOf 把同格一个阵营的舰船按舰队分组，按舰队 ID 排序。
func battleFleetsOf(state *State, faction string, units []Unit) []*battleFleet {
	order := []string{}
	byKey := map[string]*battleFleet{}
	for _, unit := range units {
		key := FleetKey(&unit)
		fleet := byKey[key]
		if fleet == nil {
			fleet = &battleFleet{key: key, faction: faction, name: unit.FleetName, moved: true}
			byKey[key] = fleet
			order = append(order, key)
		}
		fleet.members = append(fleet.members, unit)
		if !unit.Moved {
			fleet.moved = false
		}
	}
	sort.Strings(order)
	fleets := make([]*battleFleet, 0, len(order))
	for _, key := range order {
		fleet := byKey[key]
		if fleet.name == "" {
			fleet.name = fleet.members[0].Name
		}
		if fleet.name == "" {
			fleet.name = key
		}
		fleet.line = fleetCanFormLine(fleet.members)
		fleet.knots = fleetPositionKnots(*state, fleet.members)
		fleets = append(fleets, fleet)
	}
	return fleets
}

// torpedoReady 判断舰队里是否还有能发射鱼雷的舰船：突袭的全部效果就是一轮雷击，
// 没有鱼雷可射的舰队点数再高也不算突袭。
func torpedoReady(state *State, members []Unit) bool {
	for _, member := range members {
		unit := state.Units[member.ID]
		if unit != nil && unit.Card.TorpedoSalvos > 0 && !EnsureDamage(unit).TorpedoDisabled && !shipBurning(unit) {
			return true
		}
	}
	return false
}

func lowestSurpriseEnemy(state *State, fleet *battleFleet, ordered []*battleFleet) *battleFleet {
	low := (*battleFleet)(nil)
	lowCandidates := []*battleFleet{}
	for _, other := range ordered {
		if other.faction == fleet.faction || other.alive(state) == 0 {
			continue
		}
		if low == nil || other.surprise < low.surprise {
			low = other
			lowCandidates = []*battleFleet{other}
		} else if other.surprise == low.surprise {
			lowCandidates = append(lowCandidates, other)
		}
	}
	if len(lowCandidates) > 1 {
		low = lowCandidates[nextUint64(&state.RNGState)%uint64(len(lowCandidates))]
	}
	return low
}

// battleFleetLabels 给战报用的舰队名：名字唯一就用原名；同一格里有同名舰队时附上首舰名区分。
func battleFleetLabels(fleets []*battleFleet) map[string]string {
	counts := map[string]int{}
	for _, fleet := range fleets {
		counts[fleet.name]++
	}
	labels := make(map[string]string, len(fleets))
	for _, fleet := range fleets {
		label := fleet.name
		if counts[fleet.name] > 1 && len(fleet.members) > 0 && fleet.members[0].Name != "" {
			label = fleet.name + "·" + fleet.members[0].Name
		}
		labels[fleet.key] = label
	}
	return labels
}

// resolveSurfaceBattle 结算一个 hex 里的一轮水面混战。
//
// 流程拆成独立的两段：
//  1. 突袭判定（仅决定鱼雷齐射）：刚碰上或有新来者开进交战格时，每支舰队按 surpriseScore 投突袭骰；
//     全场点数最高且为新来者的舰队比最低敌军舰队高出阈值（白天 4、夜间 2）且有鱼雷时齐射鱼雷；
//     夜间未取得突袭的日军雷击队另有 25% 概率抢先齐射一轮。
//  2. 炮战先后手与交错开火：突袭结束后，各存活舰队独立投炮战先手骰
//     （1d6 + 日军夜间 +1 + 双方对海搜索雷达 +1 + 双方火控雷达 +1），点数相同随机决定先后；
//     按出手顺序依次随机选一支存活敌军舰队判阵位，队内各舰按开火次数排出交错列表轮流逐发开火。
func resolveSurfaceBattle(state *State, coord string, factions map[string][]Unit, prior map[string]bool, ongoing bool) []EngineEvent {
	return resolveSurfaceBattleAtRange(state, coord, factions, prior, ongoing, false)
}

func resolveSurfaceBattleAtRange(state *State, coord string, factions map[string][]Unit, prior map[string]bool, ongoing, longRange bool) []EngineEvent {
	names := make([]string, 0, len(factions))
	for faction := range factions {
		names = append(names, faction)
	}
	sort.Strings(names)
	if len(names) != 2 {
		return nil
	}
	left, right := names[0], names[1]
	events := []EngineEvent{}
	fleets := append(battleFleetsOf(state, left, factions[left]), battleFleetsOf(state, right, factions[right])...)
	report, fleetReportIndices := newSurfaceBattleReport(state, coord, fleets, ongoing, longRange)
	fleetReport := func(key string) *SurfaceFleetReport {
		return &report.Fleets[fleetReportIndices[key]]
	}
	enemyShips := func(faction string) []Unit {
		if faction == left {
			return factions[right]
		}
		return factions[left]
	}
	fresh := func(fleet *battleFleet) bool { return !ongoing || fleet.moved }
	hitShips := map[string]map[string]bool{}
	waveTargets := map[*battleFleet]*battleFleet{}
	for _, fleet := range fleets {
		hitShips[fleet.key] = map[string]bool{}
	}

	// 1 突袭判定（只决定鱼雷齐射）：仅在双方刚碰上或有舰队本回合开进来时判定。
	canSurprise := !ongoing
	if !canSurprise {
		for _, fleet := range fleets {
			if fleet.moved {
				canSurprise = true
				break
			}
		}
	}
	surprised := (*battleFleet)(nil)
	surpriseAttacker := (*battleFleet)(nil)
	if canSurprise && len(fleets) > 0 {
		report.CanSurprise = true
		// 同一格里有两支同名舰队时，战报用首舰名区分，免得两条「机动部队（甲）分队=…」分不清谁是谁。
		labels := battleFleetLabels(fleets)
		surpriseRolls := make([]string, 0, len(fleets))
		for _, fleet := range fleets {
			var die int
			var mods []string
			fleet.surprise, die, mods = surpriseRoll(state, fleet.faction, fleet.members, enemyShips(fleet.faction), prior[fleet.faction])
			entry := fleetReport(fleet.key)
			entry.SurpriseChecked = true
			entry.SurpriseDie = die
			entry.SurpriseScore = fleet.surprise
			entry.SurpriseModifiers = append([]string(nil), mods...)
			surpriseRolls = append(surpriseRolls, fmt.Sprintf("%s=%d（骰%d %v）", labels[fleet.key], fleet.surprise, die, mods))
		}
		events = append(events, EngineEvent{Type: "surprise_rolls", Audience: "all", Text: fmt.Sprintf("%s突袭判定：%s", coord, strings.Join(surpriseRolls, "，"))})
		surpriseOrder := append([]*battleFleet{}, fleets...)
		sortBattleFleetsRandomTies(state, surpriseOrder, func(f *battleFleet) int { return f.surprise })
		var top *battleFleet
		for _, fleet := range surpriseOrder {
			if fresh(fleet) {
				top = fleet
				break
			}
		}
		if top != nil {
			low := lowestSurpriseEnemy(state, top, surpriseOrder)
			threshold := 4
			if state.Night {
				threshold = 2
			}
			if low != nil && top.surprise-low.surprise >= threshold && torpedoReady(state, top.members) {
				surprised = low
				surpriseAttacker = top
				fleetReport(top.key).SurpriseAttacker = true
				fleetReport(low.key).Surprised = true
				events = append(events, EngineEvent{Type: "surprise", Audience: "all", Text: fmt.Sprintf("%s取得突袭优势，向%s齐射鱼雷", top.name, low.name)})
				waveTargets[top] = low
				torpedoHits, torpedoEvents, torpedoActions := torpedoVolleyDetailedAtRange(state, top.members, low.members, longRange)
				events = append(events, torpedoEvents...)
				report.addActions(torpedoActions, "surprise")
				for _, hit := range torpedoHits {
					hitShips[low.key][hit.TargetID] = true
				}
				// 夜里氧气鱼雷从远处就开始放：突袭方再补一轮，仍按剩余鱼雷库存结算。
				if state.Night && rulesFor(*state, top.faction).OxygenTorpedo && torpedoReady(state, top.members) && low.alive(state) > 0 {
					events = append(events, EngineEvent{Type: "surprise_second_torpedo", Audience: "all", Text: fmt.Sprintf("%s自远处持续放雷，再齐射一轮鱼雷", top.name)})
					torpedoHits, torpedoEvents, torpedoActions = torpedoVolleyDetailedAtRange(state, top.members, low.members, longRange)
					events = append(events, torpedoEvents...)
					report.addActions(torpedoActions, "surprise_second")
					for _, hit := range torpedoHits {
						hitShips[low.key][hit.TargetID] = true
					}
				}
			}
		}
		// 夜间未取得突袭的日军雷击队仍有 25% 概率抢先放雷；只打一轮，不附加被突袭混乱。
		if state.Night {
			for _, fleet := range fleets {
				chance := rulesFor(*state, fleet.faction).FailedSurpriseTorpedoChance
				if fleet == surpriseAttacker || !fresh(fleet) || chance <= 0 || !isTorpedoSquadron(fleet.members) || !torpedoReady(state, fleet.members) {
					continue
				}
				low := lowestSurpriseEnemy(state, fleet, surpriseOrder)
				if low == nil {
					continue
				}
				if probabilityRoll(&state.RNGState) >= chance {
					// 失败也记一笔：否则「日军雷击队夜里明明没拿到突袭、又没放雷」只能靠猜。
					events = append(events, EngineEvent{Type: "surprise_failed_torpedo_miss", Audience: "all", Text: fmt.Sprintf("%s夜袭抢放判定未过（%.0f%%），未能抢先放雷", fleet.name, chance*100)})
					continue
				}
				events = append(events, EngineEvent{Type: "surprise_failed_torpedo", Audience: "all", Text: fmt.Sprintf("%s未能取得突袭优势，仍抢先向%s齐射一轮鱼雷", fleet.name, low.name)})
				waveTargets[fleet] = low
				torpedoHits, torpedoEvents, torpedoActions := torpedoVolleyDetailedAtRange(state, fleet.members, low.members, longRange)
				events = append(events, torpedoEvents...)
				report.addActions(torpedoActions, "failed_surprise_torpedo")
				for _, hit := range torpedoHits {
					hitShips[low.key][hit.TargetID] = true
				}
			}
		}
	}

	// 2 炮战先后手判定：每支仍存活的舰队独立投 1d6（日军夜间+1，双方对海雷达+1、火控雷达+1），同分随机排序。
	gunneryOrder := make([]*battleFleet, 0, len(fleets))
	survivingFactions := map[string]bool{}
	for _, fleet := range fleets {
		if fleet.alive(state) > 0 {
			gunneryOrder = append(gunneryOrder, fleet)
			survivingFactions[fleet.faction] = true
		}
	}
	if len(survivingFactions) == 2 {
		rolls := make([]string, 0, len(gunneryOrder))
		labels := battleFleetLabels(gunneryOrder)
		for _, fleet := range gunneryOrder {
			aliveMembers := fleet.aliveMembers(state)
			fleet.line = fleetCanFormLine(aliveMembers)
			fleet.knots = fleetPositionKnots(*state, aliveMembers)
			var die int
			var mods []string
			fleet.score, die, mods = gunneryInitiativeRoll(state, fleet.faction, aliveMembers)
			entry := fleetReport(fleet.key)
			entry.InitiativeDie = die
			entry.InitiativeScore = fleet.score
			entry.InitiativeModifiers = append([]string(nil), mods...)
			rolls = append(rolls, fmt.Sprintf("%s=%d（骰%d %v）", labels[fleet.key], fleet.score, die, mods))
		}
		events = append(events, EngineEvent{Type: "initiative_rolls", Audience: "all", Text: fmt.Sprintf("%s炮战先手判定：%s", coord, strings.Join(rolls, "，"))})
		sortBattleFleetsRandomTies(state, gunneryOrder, func(f *battleFleet) int { return f.score })
		for _, fleet := range gunneryOrder {
			report.InitiativeOrder = append(report.InitiativeOrder, fleet.key)
		}

		living := func(fleet *battleFleet) []*battleFleet {
			enemies := []*battleFleet{}
			for _, other := range gunneryOrder {
				if other.faction != fleet.faction && other.alive(state) > 0 {
					enemies = append(enemies, other)
				}
			}
			return enemies
		}

		// 3 按炮战出手顺序：随机选一支敌军舰队 → 判阵位 → 队内按开火次数排出交错列表逐发开火。
		for _, fleet := range gunneryOrder {
			if fleet.alive(state) == 0 {
				continue
			}
			enemies := living(fleet)
			if len(enemies) == 0 {
				break
			}
			fleet.target = enemies[0]
			if len(enemies) > 1 {
				fleet.target = enemies[nextUint64(&state.RNGState)%uint64(len(enemies))]
			}
			waveTargets[fleet] = fleet.target
			fleetReport(fleet.key).TargetFleetID = fleet.target.key
			if chance := positionSeizeChance(fleet.knots, fleet.target.knots, fleet.target.line); chance > 0 {
				if chance >= 100 || probabilityRoll(&state.RNGState) < chance {
					fleet.half = true
					fleetReport(fleet.key).PositionSeized = true
					events = append(events, EngineEvent{Type: "position_seized", Audience: "all", Text: fmt.Sprintf("%s：%s（%d节）比%s（%d节）慢%d节（压制率%.0f%%），阵位被压住，本轮只有一半火炮能开火", coord, fleet.name, fleet.knots, fleet.target.name, fleet.target.knots, fleet.target.knots-fleet.knots, chance)})
				}
			}
			hits, volleyEvents, volleyActions := gunneryVolleyDetailedAtRange(state, fleet.aliveMembers(state), fleet.target.aliveMembers(state), fleet.half, longRange)
			events = append(events, volleyEvents...)
			report.addActions(volleyActions, "gunnery")
			if state.Night && len(hits) > 0 {
				markFleetBDAPending(state, fleet.faction, fleet.target.key)
			}
			for _, hit := range hits {
				hitShips[fleet.target.key][hit.TargetID] = true
			}
		}
	}
	for _, fleet := range fleets {
		target := waveTargets[fleet]
		if target == nil {
			continue
		}
		claims := applyJapaneseWaveShipClaims(state, fleet.faction, target.key, target.members, len(fleet.members), nil)
		entry := fleetReport(fleet.key)
		entry.ReportedSunk = claims.Sunk
		entry.ReportedSunkTypes = cloneIntMap(claims.SunkTypes)
		if claims.Sunk == 0 {
			continue
		}
		markFleetBDAPending(state, fleet.faction, target.key)
		events = append(events, EngineEvent{
			Type:     "surface_battle_claim",
			Audience: fleet.faction,
			Text:     fmt.Sprintf("%s%s交战报告：%s", coord, fleet.name, waveShipClaimText(claims)),
		})
	}
	// 混乱按舰队各自结算。
	for _, fleet := range fleets {
		delta := 1
		if fleet == surprised {
			delta += 2
		}
		if len(hitShips[fleet.key])*2 > len(fleet.members) {
			delta++
		}
		if fleet.target != nil {
			if targetAlive := fleet.target.alive(state); targetAlive == 0 {
				delta--
			} else if fleet.alive(state)*2 < targetAlive {
				delta++
			}
		}
		for _, member := range fleet.members {
			unit := state.Units[member.ID]
			if unit == nil {
				continue
			}
			unit.Confusion += delta
			if unit.Confusion < 0 {
				unit.Confusion = 0
			}
		}
		fleetReport(fleet.key).ConfusionDelta = delta
		events = append(events, EngineEvent{Type: "confusion", Audience: fleet.faction, Text: fmt.Sprintf("%s交战结束，混乱值变化%+d", fleet.name, delta)})
	}
	appendSurfaceBattleReport(state, report)
	return events
}
