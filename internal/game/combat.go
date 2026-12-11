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
			// 目视只是"确认这里有敌人"，情报等级仍按正常节奏每回合 +1 级（上限 4 级），
			// 不直接跳满：等级决定成员表能不能看全，位置则按真实坐标记录，
			// 这样"地图上画出来的位置"和"能点打击的位置"始终是同一个 hex。
			level := recordContact(state, friendly.Faction, fleetID, members)
			events = append(events, EngineEvent{Type: "visual_contact", Audience: friendly.Faction, Text: fmt.Sprintf("目视发现%s在%s（%d艘），情报等级升至%d", enemy.FleetName, enemy.Coord, len(members), level)})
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
		state.SurfaceBattles[coord] = true
		events = append(events, resolveSurfaceBattle(state, coord, factions, prior[coord], ongoing[coord])...)
	}
	return events
}

// aliveUnits 只留下还浮在水面的船：沉没的舰在 state.Units 里已经没有了。
// 舰队对轰的目标池用它刷新——被打沉的舰一旦退出就不再吃炮弹，
// 否则开火舰船会"选中"一艘已经沉掉的船，整轮齐射白白浪费。
func aliveUnits(state *State, units []Unit) []Unit {
	alive := make([]Unit, 0, len(units))
	for _, unit := range units {
		if state.Units[unit.ID] != nil {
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
// 搜索雷达损坏不影响命中率，只有火控雷达损坏才扣掉这 10%。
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

func priorDetection(state State, observer string, enemies []Unit) bool {
	for _, enemy := range enemies {
		if contact := state.Contacts[observer][FleetKey(&enemy)]; contact != nil && contact.Level > 0 {
			return true
		}
	}
	return false
}

func surpriseScore(state *State, faction string, members, enemies []Unit, prior bool) (int, []string) {
	score := d6(state)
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
		torpedoFleet := true
		for _, unit := range members {
			switch unit.Type {
			case "TRS", "BB", "BC", "CV", "CVE", "CVL":
				torpedoFleet = false
			}
		}
		if torpedoFleet {
			score += rules.SurpriseTorpedoBonus
			modifiers = append(modifiers, fmt.Sprintf("雷击队+%d", rules.SurpriseTorpedoBonus))
		}
	}
	if rules.SurpriseRadarBonus > 0 && hasSurfaceRadar(members) {
		score += rules.SurpriseRadarBonus
		modifiers = append(modifiers, "对海雷达+1")
	}
	if rules.SurpriseYearBonus > 0 {
		score += rules.SurpriseYearBonus
		modifiers = append(modifiers, "年份+1")
	}
	if prior {
		score++
		modifiers = append(modifiers, "预先发现+1")
	}
	confusion := maxConfusion(members)
	score -= confusion
	if confusion > 0 {
		modifiers = append(modifiers, fmt.Sprintf("混乱-%d", confusion))
	}
	return score, modifiers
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
	if hasFireControlRadar(attacker) {
		chance += 10
	}
	if seaplaneSpotting(state, attacker) {
		chance += 10
	}
	if EnsureDamage(target).Fire == "burning" {
		chance += 10
	}
	// 规则书 310–312 行："表中靠下的单位攻击上方 1 行 / 2~3 行 / 超过 3 行"分别 -5 / -10 / -15。
	// 表里行号越大越靠下（BB=0 … TRS=6），所以"目标在攻击者上方几行"= 目标行 - 攻击者行。
	// 之前写成 攻击者行 - 目标行，BB(0) 打 DD(5) 得到 -5，三个正数分支全部落空，
	// 于是"以小博大/力不从心/螳臂当车"从来没生效过——统计测试抓到的就是这个。
	// 行号越大越靠下，所以"目标在攻击者上方"= 攻击者行号 > 目标行号。
	upward := targetRow(attacker.Type) - targetRow(target.Type)
	switch {
	case upward == 1:
		chance -= 5
	case upward >= 2 && upward <= 3:
		chance -= 10
	case upward > 3:
		chance -= 15
	}
	switch weatherAt(state.Map, target.Coord) {
	case "rain":
		chance -= 5
	case "storm":
		chance -= 10
	}
	confusionDifference := maxConfusion(fleetMembers(&state, FleetKey(attacker))) - maxConfusion(enemies)
	if confusionDifference > 0 {
		chance -= 5 * float64(confusionDifference)
	}
	return math.Max(0, math.Min(100, chance))
}

// gunneryVolley 结算一轮齐射。halfGuns 为真时是被压住阵位的第一轮炮战：
// 只有一半火炮能开火，每艘船的炮击值向下取整（炮击值 1 的船这一轮打不出来）。
// 每次命中立即结算损伤；下一艘开火前刷新存活目标，沉没攻击方不会留下待结算命中。
func gunneryVolley(state *State, attackers, enemies []Unit, halfGuns bool) ([]Hit, []EngineEvent) {
	hits := []Hit{}
	events := []EngineEvent{}
	enemies = aliveUnits(state, enemies)
	if len(enemies) == 0 {
		return hits, events
	}
	for _, attacker := range attackers {
		enemies = aliveUnits(state, enemies)
		if len(enemies) == 0 {
			break
		}
		weapon := state.Units[attacker.ID]
		if weapon == nil || weapon.Card.Gunnery <= 0 {
			continue
		}
		target := selectWeightedTarget(state, weapon, enemies)
		if target == nil {
			continue
		}
		// 炮击值为 0 的船（航母）不参加炮战：以前航母卡上被填了 Gunnery=4，
		// 于是"列克星敦炮击妙高：4 次判定"这种战报会出现。炮击值才是权威，主炮数只用于展示。
		if weapon.Card.Gunnery <= 0 {
			continue
		}
		shots := weapon.Card.Gunnery
		if halfGuns {
			shots /= 2
		}
		if shots <= 0 {
			continue
		}
		chance := gunneryChance(*state, weapon, target, enemies)
		count := 0
		damageEvents := []EngineEvent{}
		for shot := 0; shot < shots; shot++ {
			if probabilityRoll(&state.RNGState) < chance {
				hit := Hit{AttackerID: weapon.ID, TargetID: target.ID, Cause: HitShell}
				hits = append(hits, hit)
				count++
				damageEvents = append(damageEvents, applyHits(state, []Hit{hit})...)
			}
		}
		label := ""
		if halfGuns {
			label = "（阵位被压住，半数火炮）"
		}
		events = append(events, EngineEvent{Type: "gunnery_volley", Audience: "all", Text: fmt.Sprintf("%s%s炮击%s：%d次判定，命中率%.1f%%，命中%d次", weapon.Name, label, target.Name, shots, chance, count)})
		events = append(events, damageEvents...)
	}
	return hits, events
}

// torpedoChance 计算一次齐射的命中率（规则书 336–343 行）：
// 基础 25%；慢速 +10、失去动力 +20、快速 -10、驱逐舰 -10、夜间 +10；
// 美军 1944 年以前 -20；己方混乱每点 -5。
func torpedoChance(state State, weapon *Unit, target *Unit) float64 {
	chance := 25.0
	switch EffectiveSpeedClass(target) {
	case "slow":
		chance += 10
	case "fast":
		chance -= 10
	}
	if EnsureDamage(target).Disabled {
		chance += 20
	}
	if target.Type == "DD" {
		chance -= 10
	}
	if state.Night {
		chance += 10
	}
	chance -= rulesFor(state, weapon.Faction).EarlyRadarPenalty
	chance -= 5 * float64(maxConfusion(fleetMembers(&state, FleetKey(weapon))))
	return math.Max(0, math.Min(100, chance))
}

func torpedoVolley(state *State, attackers, enemies []Unit) ([]Hit, []EngineEvent) {
	hits := []Hit{}
	events := []EngineEvent{}
	enemies = aliveUnits(state, enemies)
	if len(enemies) == 0 {
		return hits, events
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
		target := enemies[nextUint64(&state.RNGState)%uint64(len(enemies))]
		chance := torpedoChance(*state, weapon, &target)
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
	}
	return hits, events
}

// positionSpeedGap 是抢到阵位所需的航速差（节）：差不到这个数就算咬住了。
const positionSpeedGap = 5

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

// battleFleet 是同格混战里的一支参战舰队：先手骰、突袭、炮战对象、阵位和混乱都按它算。
type battleFleet struct {
	key     string
	faction string
	name    string
	members []Unit
	moved   bool
	line    bool
	knots   int
	score   int
	target  *battleFleet
	half    bool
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
		if unit != nil && unit.Card.TorpedoSalvos > 0 && !EnsureDamage(unit).TorpedoDisabled {
			return true
		}
	}
	return false
}

// resolveSurfaceBattle 结算一个 hex 里的一轮水面混战。
//
// 同格每支舰队各自投先手骰（规则书 5.2 的修正）：
//   - 双方刚碰上时（这个 hex 上一回合没有炮战），全场点数最高的舰队比点数最低的敌军舰队
//     高出阈值（白天 4、夜间 2）就突袭成功，对那支敌军舰队齐射一轮鱼雷；
//   - 加入已在进行的炮战时，只有本回合开进来的舰队算新来者、能突袭；没人开进来的回合不判突袭；
//   - 每支舰队随机选一支敌军舰队作为炮战对象，并对它判阵位（与是否移动无关）：
//     比对象慢 positionSpeedGap 节以上时，本轮只有一半火炮能开火；
//   - 全部舰队按先手点数从高到低轮流炮击。
func resolveSurfaceBattle(state *State, coord string, factions map[string][]Unit, prior map[string]bool, ongoing bool) []EngineEvent {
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
	enemyShips := func(faction string) []Unit {
		if faction == left {
			return factions[right]
		}
		return factions[left]
	}
	// 1 先手骰
	rolls := make([]string, 0, len(fleets))
	for _, fleet := range fleets {
		var mods []string
		fleet.score, mods = surpriseScore(state, fleet.faction, fleet.members, enemyShips(fleet.faction), prior[fleet.faction])
		rolls = append(rolls, fmt.Sprintf("%s=%d（%v）", fleet.name, fleet.score, mods))
	}
	events = append(events, EngineEvent{Type: "initiative_rolls", Audience: "all", Text: fmt.Sprintf("%s先手判定：%s", coord, strings.Join(rolls, "，"))})
	sort.SliceStable(fleets, func(i, j int) bool {
		if fleets[i].score != fleets[j].score {
			return fleets[i].score > fleets[j].score
		}
		return fleets[i].key < fleets[j].key
	})
	// 2 突袭：对象是点数最低的敌军舰队。加入已在进行的炮战时，只有本回合开进来的舰队算新来者。
	// 双方刚碰上的话，站着没动的一方照样能突袭。
	fresh := func(fleet *battleFleet) bool { return !ongoing || fleet.moved }

	living := func(fleet *battleFleet) []*battleFleet {
		enemies := []*battleFleet{}
		for _, other := range fleets {
			if other.faction != fleet.faction && other.alive(state) > 0 {
				enemies = append(enemies, other)
			}
		}
		return enemies
	}
	hitShips := map[string]map[string]bool{}
	for _, fleet := range fleets {
		hitShips[fleet.key] = map[string]bool{}
	}
	surprised := (*battleFleet)(nil)
	if len(fleets) > 0 && fresh(fleets[0]) {
		top := fleets[0]
		low := (*battleFleet)(nil)
		for _, other := range fleets {
			if other.faction == top.faction {
				continue
			}
			if low == nil || other.score < low.score {
				low = other
			}
		}
		threshold := 4
		if state.Night {
			threshold = 2
		}
		if low != nil && top.score-low.score >= threshold && torpedoReady(state, top.members) {
			surprised = low
			events = append(events, EngineEvent{Type: "surprise", Audience: "all", Text: fmt.Sprintf("%s取得突袭优势，向%s齐射鱼雷", top.name, low.name)})
			torpedoHits, torpedoEvents := torpedoVolley(state, top.members, low.members)
			events = append(events, torpedoEvents...)
			for _, hit := range torpedoHits {
				hitShips[low.key][hit.TargetID] = true
			}
		}
	}
	// 3 选炮战对象；4 每支舰队对选定的对象判阵位，和谁开进来无关。
	for _, fleet := range fleets {
		enemies := living(fleet)
		if len(enemies) == 0 {
			continue
		}
		fleet.target = enemies[0]
		if len(enemies) > 1 {
			fleet.target = enemies[nextUint64(&state.RNGState)%uint64(len(enemies))]
		}
		if fleet.target.line && fleet.target.knots-fleet.knots >= positionSpeedGap {
			fleet.half = true
			events = append(events, EngineEvent{Type: "position_seized", Audience: "all", Text: fmt.Sprintf("%s：%s（%d节）比%s（%d节）慢%d节以上，阵位被压住，本轮只有一半火炮能开火", coord, fleet.name, fleet.knots, fleet.target.name, fleet.target.knots, positionSpeedGap)})
		}
	}
	// 5 按先手点数轮流炮击；对象打光了就换一支还浮着的敌军舰队。
	for _, fleet := range fleets {
		if fleet.alive(state) == 0 {
			continue
		}
		if fleet.target == nil || fleet.target.alive(state) == 0 {
			enemies := living(fleet)
			if len(enemies) == 0 {
				break
			}
			fleet.target = enemies[nextUint64(&state.RNGState)%uint64(len(enemies))]
		}
		hits, volleyEvents := gunneryVolley(state, fleet.members, fleet.target.members, fleet.half)
		events = append(events, volleyEvents...)
		for _, hit := range hits {
			hitShips[fleet.target.key][hit.TargetID] = true
		}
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
		events = append(events, EngineEvent{Type: "confusion", Audience: fleet.faction, Text: fmt.Sprintf("%s交战结束，混乱值变化%+d", fleet.name, delta)})
	}
	return events
}
