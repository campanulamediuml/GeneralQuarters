package game

import (
	"fmt"
	"sort"
	"strings"
)

func airCombatChance(attacker, defender int) float64 {
	difference := attacker - defender
	switch {
	case difference < -3:
		return 5
	case difference == -3:
		return 10
	case difference == -2:
		return 15
	case difference == -1:
		return 20
	case difference == 0:
		return 25
	case difference == 1:
		return 35
	case difference == 2:
		return 45
	case difference == 3:
		return 55
	case difference == 4:
		return 65
	case difference == 5:
		return 75
	case difference == 6:
		return 85
	default:
		return 95
	}
}

// pilotTriggerRate 是临场发挥触发率（%）。变量形式供回归测试固定为必触发或不触发。
var pilotTriggerRate = 50.0

func pilotTrigger(state *State) bool {
	if pilotTriggerRate <= 0 {
		return false
	}
	if pilotTriggerRate >= 100 {
		return true
	}
	return probabilityRoll(&state.RNGState) < pilotTriggerRate
}

func markFleetUnderAirAttack(state *State, fleetID string) {
	if state == nil || fleetID == "" {
		return
	}
	if state.AirAttackedFleets == nil {
		state.AirAttackedFleets = map[string]int{}
	}
	state.AirAttackedFleets[fleetID] = state.Turn
}

func fleetUnderAirAttack(state State, fleetID string) bool {
	if fleetID == "" || state.AirAttackedFleets == nil {
		return false
	}
	turn, ok := state.AirAttackedFleets[fleetID]
	return ok && turn == state.Turn
}

func markAirfieldUnderAirAttack(state *State, airfieldID string) {
	if state == nil || airfieldID == "" {
		return
	}
	if state.AirAttackedAirfields == nil {
		state.AirAttackedAirfields = map[string]int{}
	}
	state.AirAttackedAirfields[airfieldID] = state.Turn
}

func airfieldUnderAirAttack(state State, airfieldID string) bool {
	if airfieldID == "" || state.AirAttackedAirfields == nil {
		return false
	}
	turn, ok := state.AirAttackedAirfields[airfieldID]
	return ok && turn == state.Turn
}

func operationalAircraft(state *State, aircraft *AirUnit) bool {
	return aircraft != nil && state.Aircraft[aircraft.ID] != nil && !aircraft.Returning
}

func activeAircraft(state *State, aircraftList []*AirUnit) []*AirUnit {
	result := []*AirUnit{}
	for _, aircraft := range aircraftList {
		if operationalAircraft(state, aircraft) {
			result = append(result, aircraft)
		}
	}
	return result
}

// shipCards 生成报告的舰队舰船清单：敌方可见舰船对外只给类型，本级对接"动画至少能画出全部船只"。
func shipCards(ships []Unit) []AirShipCard {
	cards := make([]AirShipCard, 0, len(ships))
	for _, ship := range ships {
		cards = append(cards, AirShipCard{ID: ship.ID, Name: ship.Name, Type: ship.Type, Strength: ship.Strength, Picture: ship.Card.Picture})
	}
	return cards
}

// pictureCardsFor 只取图片路径，给那些已经有机型名列表的地方用。
func pictureCardsFor(aircraftList []*AirUnit) []string {
	_, pictures := aircraftModelCards(aircraftList)
	return pictures
}

// aircraftModelCards 返回去重、排序后的机型名，以及一一对应的算子图片路径。
// 前端空战动画按机型显示新算子图（content/misc/image/aircraft/*.png），
// 只给机型名的话前端只能退回内置矢量剪影。
func aircraftModelCards(aircraftList []*AirUnit) ([]string, []string) {
	type card struct {
		model   string
		picture string
	}
	seen := map[string]bool{}
	cards := []card{}
	for _, aircraft := range aircraftList {
		if aircraft == nil || seen[aircraft.Model] {
			continue
		}
		seen[aircraft.Model] = true
		cards = append(cards, card{aircraft.Model, aircraft.Picture})
	}
	sort.Slice(cards, func(i, j int) bool { return cards[i].model < cards[j].model })
	models := make([]string, 0, len(cards))
	pictures := make([]string, 0, len(cards))
	for _, item := range cards {
		models = append(models, item.model)
		pictures = append(pictures, item.picture)
	}
	return models, pictures
}

func aircraftModels(aircraftList []*AirUnit) []string {
	seen := map[string]bool{}
	models := []string{}
	for _, aircraft := range aircraftList {
		if !seen[aircraft.Model] {
			seen[aircraft.Model] = true
			models = append(models, aircraft.Model)
		}
	}
	sort.Strings(models)
	return models
}

func rollAircraftHitOutcome(state *State, strength int) string {
	retreatChance := []int{0, 20, 30, 40, 40}
	damageChance := []int{0, 20, 30, 30, 20}
	destroyChance := []int{0, 60, 40, 30, 20}
	if strength < 1 {
		strength = 1
	}
	if strength > 4 {
		strength = 4
	}
	roll := probabilityRoll(&state.RNGState)
	switch {
	case roll < float64(retreatChance[strength]):
		return "撤退"
	case roll < float64(retreatChance[strength]+damageChance[strength]):
		return "损伤"
	case roll < float64(retreatChance[strength]+damageChance[strength]+destroyChance[strength]):
		return "摧毁"
	default:
		return "无效果"
	}
}

func applyAircraftHit(state *State, aircraft Aircraft) (string, []EngineEvent) {
	if aircraft == nil || aircraft.Core() == nil {
		return "", nil
	}
	core := aircraft.Core()
	var present *AircraftState
	switch unit := aircraft.(type) {
	case *AirUnit:
		if state.Aircraft[core.ID] != nil {
			present = &unit.AircraftState
		}
	case *AirfieldAirUnit:
		if state.GroundAir[core.ID] != nil {
			present = &unit.AircraftState
		}
	}
	if present == nil || core.Returning {
		return "", nil
	}
	outcome := rollAircraftHitOutcome(state, core.Strength)
	events := []EngineEvent{}
	switch outcome {
	case "撤退":
		core.Returning = true
		core.OpportunityAttack = false
		core.Maintenance = 1
		events = append(events, jettisonAircraftLoadout(aircraft, true)...)
	case "损伤":
		core.Returning = true
		core.OpportunityAttack = false
		core.Damaged = true
		lightLoad := probabilityRoll(&state.RNGState) >= rulesFor(*state, core.Faction).DamagedNoLightLoadChance
		events = append(events, jettisonAircraftLoadout(aircraft, lightLoad)...)
	case "摧毁":
		noteAircraftLossCause(state, core.ID, LossCauseAir)
		switch aircraft.(type) {
		case *AirUnit:
			delete(state.Aircraft, core.ID)
		case *AirfieldAirUnit:
			delete(state.GroundAir, core.ID)
		}
	}
	if outcome == "无效果" {
		return outcome, nil
	}
	events = append(events, EngineEvent{Type: "aircraft_hit", Audience: core.Faction, Text: fmt.Sprintf("%s航空算子被命中：%s", core.Model, outcome)})
	return outcome, events
}

func randomOperationalAircraft(state *State, candidates []*AirUnit) *AirUnit {
	active := activeAircraft(state, candidates)
	if len(active) == 0 {
		return nil
	}
	return active[nextUint64(&state.RNGState)%uint64(len(active))]
}

// weightedOperationalAircraft 在仍可作战的候选中按权重随机选目标：战斗机权重 fighterWeight，其余 1。
func weightedOperationalAircraft(state *State, candidates []*AirUnit, fighterWeight int) *AirUnit {
	active := activeAircraft(state, candidates)
	if len(active) == 0 {
		return nil
	}
	total := 0
	for _, aircraft := range active {
		weight := 1
		if aircraft.Kind == "fighter" {
			weight = fighterWeight
		}
		total += weight
	}
	// xorshift 的低位周期短，按权重取模时用高位，避免相邻种子落在同一目标上。
	roll := int((nextUint64(&state.RNGState) >> 11) % uint64(total))
	for _, aircraft := range active {
		weight := 1
		if aircraft.Kind == "fighter" {
			weight = fighterWeight
		}
		if roll < weight {
			return aircraft
		}
		roll -= weight
	}
	return active[len(active)-1]
}

// guestCAPPenalty 判断客串 CAP 的空战值惩罚（规则书 804–807 行）：
// SBD/D4Y 这类俯冲轰炸机可以客串 CAP，此时空战值 -1；但如果对方攻击编队没有护航战斗机，
// 且本方有真正的战斗机协同 CAP，客串 CAP 不受此惩罚。
func guestCAPPenalty(state State, interceptor *AirUnit, escorts, ownFighters int) int {
	if interceptor == nil || interceptor.Kind != "dive_bomber" {
		return 0
	}
	if escorts == 0 && ownFighters > 0 {
		return 0
	}
	return -1
}

// capFighterTargetWeight 是 CAP 选择目标时护航战斗机的权重，攻击机权重为 1。
const capFighterTargetWeight = 2

func performAirAttack(state *State, attacker *AirUnit, targets []*AirUnit, attackerBonus int, diceTiers map[string]DiceTier, hitUnits map[string]bool, report *AirCombatReport, attackerSide bool) []EngineEvent {
	return performAirAttackWeighted(state, attacker, targets, attackerBonus, diceTiers, hitUnits, report, attackerSide, 1)
}

func performAirAttackWeighted(state *State, attacker *AirUnit, targets []*AirUnit, attackerBonus int, diceTiers map[string]DiceTier, hitUnits map[string]bool, report *AirCombatReport, attackerSide bool, fighterWeight int) []EngineEvent {
	if !operationalAircraft(state, attacker) {
		return nil
	}
	target := weightedOperationalAircraft(state, targets, fighterWeight)
	if target == nil {
		return nil
	}
	// 开火之后判弹药：打空的这一次本身有效，从下一次开火起才无效。
	events := expendAmmunition(state, attacker, report, attackerSide)
	chance := airCombatChance(attacker.AirCombat+attackerBonus, target.AirCombat)
	chance, _ = rollPilotAttackChance(state, attacker.Skill, chance)
	if hit, _ := rollDiceTier(state, chance, diceTiers[attacker.ID]); !hit {
		return events
	}
	hitUnits[target.ID] = true
	outcome, hitEvents := applyAircraftHit(state, target)
	// 只有"被摧毁"才算损失；撤退/损伤是退出战斗、不是被击落。
	// 统一走 recordAircraftLoss，这样同一架飞机的多次命中不会被重复计数。
	recordAircraftLoss(report, target, outcome, !attackerSide)
	return append(events, hitEvents...)
}

// ammunitionDepletionChance 是战斗机每次开火后打空弹药的概率，
// 各阵营写在 FactionRules.AmmunitionDepletion（日军打空得更快）。
func ammunitionDepletionChance(state State, faction string) float64 {
	return rulesFor(state, faction).AmmunitionDepletionChance()
}

// expendAmmunition 在一架战斗机真的开火之后判它是否打空：每架每次开火独立判定，
// 轰炸机不判。打空的飞机标记 AmmoOut，本场空战结束后由 withdrawEmptyFighters 送回。
func expendAmmunition(state *State, attacker *AirUnit, report *AirCombatReport, attackerSide bool) []EngineEvent {
	if attacker.Kind != "fighter" || attacker.AmmoOut || !operationalAircraft(state, attacker) {
		return nil
	}
	if probabilityRoll(&state.RNGState) >= ammunitionDepletionChance(*state, attacker.Faction) {
		return nil
	}
	attacker.AmmoOut = true
	// 弹药耗尽返航不是战损：单独计数、按机去重，不进 Losses。
	recordAircraftLoss(report, attacker, "弹药耗尽", attackerSide)
	return []EngineEvent{{Type: "air_ammunition_empty", Audience: attacker.Faction, Text: attacker.Model + "弹药耗尽，本场空战后脱离返航"}}
}

// withdrawEmptyFighters 在一场空战结束后让打空的战斗机脱离返航：
// 第一轮就打空的飞机第二轮仍在场（仍是敌方目标，只是开火无效），打完才走。
func withdrawEmptyFighters(attackers, defenders []*AirUnit) {
	for _, group := range [][]*AirUnit{attackers, defenders} {
		for _, aircraft := range group {
			if aircraft != nil && aircraft.AmmoOut && !aircraft.Returning {
				aircraft.Returning = true
				aircraft.OpportunityAttack = false
			}
		}
	}
}

func resolveDogfight(state *State, attackers, defenders []*AirUnit, report *AirCombatReport) []EngineEvent {
	return resolveDogfightPhase(state, attackers, defenders, report, false)
}

func resolveWithdrawalDogfight(state *State, attackers, defenders []*AirUnit, report *AirCombatReport) []EngineEvent {
	return resolveDogfightPhase(state, attackers, defenders, report, true)
}

func resolveArmedReconWithdrawalDogfight(state *State, attackers, defenders []*AirUnit, report *AirCombatReport) []EngineEvent {
	return resolveDogfightPhaseWithCAPDisadvantage(state, attackers, defenders, report, true, true)
}

type dogfightInitiative struct {
	aircraft   *AirUnit
	score      int
	tieBreaker uint64
}

func rollDogfightInitiative(state *State, attackers, defenders []*AirUnit) []dogfightInitiative {
	rolls := make([]dogfightInitiative, 0, len(attackers)+len(defenders))
	for _, aircraft := range attackers {
		rolls = append(rolls, dogfightInitiative{aircraft: aircraft, score: d6(state) + aircraft.AirCombat, tieBreaker: nextUint64(&state.RNGState)})
	}
	for _, aircraft := range defenders {
		rolls = append(rolls, dogfightInitiative{aircraft: aircraft, score: d6(state) + aircraft.AirCombat, tieBreaker: nextUint64(&state.RNGState)})
	}
	sort.Slice(rolls, func(i, j int) bool {
		if rolls[i].score != rolls[j].score {
			return rolls[i].score > rolls[j].score
		}
		if rolls[i].tieBreaker != rolls[j].tieBreaker {
			return rolls[i].tieBreaker > rolls[j].tieBreaker
		}
		return rolls[i].aircraft.ID < rolls[j].aircraft.ID
	})
	return rolls
}

// resolveDogfightPhase 全体以 1d6+对空值决定统一行动顺序，并从对方整个参战编队按权重随机选目标
// （CAP 对护航战斗机权重 capFighterTargetWeight、攻击机 1）。
// 遭遇空战中双方均按相同先攻行动两轮，撤离空战只有一轮。
func resolveDogfightPhase(state *State, attackers, defenders []*AirUnit, report *AirCombatReport, withdrawal bool) []EngineEvent {
	return resolveDogfightPhaseWithCAPDisadvantage(state, attackers, defenders, report, withdrawal, false)
}

func resolveDogfightPhaseWithCAPDisadvantage(state *State, attackers, defenders []*AirUnit, report *AirCombatReport, withdrawal, capDisadvantage bool) []EngineEvent {
	if report.AttackerHits == nil {
		report.AttackerHits = []AirHitDetail{}
	}
	events := []EngineEvent{}
	// 规则书 48 行：遭遇敌人并爆发空战后抛弃副油箱，扣除副油箱内剩余航程。
	for _, group := range [][]*AirUnit{attackers, defenders} {
		for _, aircraft := range group {
			if aircraft == nil || aircraft.Returning {
				continue
			}
			if wasted := dropTank(aircraft); wasted > 0 {
				events = append(events, EngineEvent{Type: "tank_dropped", Audience: aircraft.Faction, Text: fmt.Sprintf("%s爆发空战，抛弃副油箱（损失%d航程）", aircraft.Model, wasted)})
			}
		}
	}
	if !withdrawal && len(defenders) > 0 {
		for _, aircraft := range attackers {
			if aircraft == nil || aircraft.Returning || aircraft.Kind != "fighter" || aircraft.Loadout.Weapon() != WeaponBomb {
				continue
			}
			aircraft.Loadout = LoadoutNone
			aircraft.OpportunityAttack = false
			events = append(events, EngineEvent{Type: "bomb_jettisoned", Audience: aircraft.Faction, Text: aircraft.Model + "遭遇CAP，抛弃炸弹转入空战"})
			for index := 0; index < len(report.Bombers); {
				if report.Bombers[index].Attacker != aircraft.ID {
					index++
					continue
				}
				report.Bombers = append(report.Bombers[:index], report.Bombers[index+1:]...)
			}
		}
	}
	hitUnits := map[string]bool{}
	diceTiers := map[string]DiceTier{}
	if capDisadvantage {
		for _, aircraft := range defenders {
			diceTiers[aircraft.ID] = DiceTier2Disadvantage
		}
	}
	defenderIDs := map[string]bool{}
	escorts, ownFighters := 0, 0
	for _, aircraft := range attackers {
		if aircraft.Kind == "fighter" {
			escorts++
		}
	}
	for _, aircraft := range defenders {
		defenderIDs[aircraft.ID] = true
		if aircraft.Kind == "fighter" {
			ownFighters++
		}
	}
	rolls := rollDogfightInitiative(state, attackers, defenders)
	attack := func(roll dogfightInitiative) {
		// 已经打空的飞机仍按先攻顺序"出手"占一个行动位、仍在敌方目标池里，只是打不出命中。
		if roll.aircraft.AmmoOut {
			return
		}
		if defenderIDs[roll.aircraft.ID] {
			bonus := guestCAPPenalty(*state, roll.aircraft, escorts, ownFighters)
			events = append(events, performAirAttackWeighted(state, roll.aircraft, attackers, bonus, diceTiers, hitUnits, report, false, capFighterTargetWeight)...)
			return
		}
		events = append(events, performAirAttack(state, roll.aircraft, defenders, 0, diceTiers, hitUnits, report, true)...)
	}
	for _, roll := range rolls {
		attack(roll)
	}
	if !withdrawal {
		for _, roll := range rolls {
			attack(roll)
		}
	}
	for _, aircraft := range attackers {
		if !strikeBomber(aircraft) {
			continue
		}
		if operationalAircraft(state, aircraft) && !hitUnits[aircraft.ID] && !aircraft.Confusion && probabilityRoll(&state.RNGState) < 25 {
			aircraft.Confusion = true
			events = append(events, EngineEvent{Type: "air_confusion", Audience: aircraft.Faction, Text: aircraft.Model + "在空战中被打散编队"})
		}
	}
	withdrawEmptyFighters(attackers, defenders)
	return events
}

// isCAPStatus 空中掩护到位后就是远程 CAP：所有"CAP 能做什么"的判定（防空参战、雷达前出、
// 拦截跟踪侦察机、主动回收）都同时认 cap 和 cover，别再各处手写两个状态漏掉一个。
func isCAPStatus(status string) bool {
	return status == "cap" || status == "cover"
}

// capCoord 是 CAP 当前实际所在空域：前出中优先用前出点；空中掩护真实逐格飞到掩护点，
// 在哪就在哪参战（以前也回落到母舰坐标，掩护别支舰队时它永远够不着目标，母舰被炸时反而隔空参战）；
// 其余回落到岗位。
func capCoord(state State, aircraft Aircraft) string {
	if unit, ok := aircraft.(*AirUnit); ok {
		if unit.ForwardCoord != "" {
			return unit.ForwardCoord
		}
		if unit.Status == "cover" {
			return unit.Coord
		}
	}
	return capPatrolCoord(state, aircraft)
}

// capPatrolCoord 是 CAP 的空中岗位：前出接敌后要回到的那一格。
// 舰载 CAP 待命永远守在母舰头上（覆盖周围 1 hex）：舰队机动后巡逻空域跟着走，
// 否则舰队开出去几格，CAP 还留在放飞时旧位置，等于舰队裸奔。
// 空中掩护是真实逐格飞到掩护点的远程 CAP：岗位是掩护点，不跟母舰走。
// 机场 CAP／掩护的岗位是任务指定的目标空域（陆基投影的 CarrierID 是机场 ID，Units 里查不到）。
func capPatrolCoord(state State, aircraft Aircraft) string {
	core := aircraft.Core()
	if unit, ok := aircraft.(*AirUnit); ok {
		if unit.Status == "cover" || state.Units[unit.CarrierID] == nil {
			if unit.TargetCoord != "" {
				return unit.TargetCoord
			}
		}
		if carrier := state.Units[unit.CarrierID]; carrier != nil {
			return carrier.Coord
		}
	}
	if core.PatrolCoord != "" {
		return core.PatrolCoord
	}
	return core.Coord
}

// capForwardInterceptNeed 返回 CAP 前出到 coord 接敌、再飞回岗位、之后照常回家所需的主油航程。
// 去程从算子当前实际空域起算：上一波拦截还没飞回岗位的 CAP 再接一次，不能按岗位重复计费。
func capForwardInterceptNeed(state State, aircraft *AirUnit, coord string) int {
	outbound := Distance(capCoord(state, aircraft), coord)
	back := Distance(coord, capPatrolCoord(state, aircraft))
	home := 0
	if hasRTBDestination(state, aircraft) {
		home = rtbDistanceFrom(state, aircraft, capPatrolCoord(state, aircraft))
	}
	return outbound + back + home
}

// canForwardIntercept 判断 CAP 是否还烧得起一趟前出拦截（规则书 210 行）。
// 普通 CAP 巡逻在主油只够回家时就自动回收；雷达前出不能绕过这条线把已经该回家的
// 战斗机再派出去两格——去程、回程和回到岗位后的返航都要由主油覆盖，不能动用备用油。
func canForwardIntercept(state State, aircraft *AirUnit, coord string) bool {
	return aircraft.AvailableRange() >= capForwardInterceptNeed(state, aircraft, coord)
}

// capUnavailableReason 解释目标上空为什么没有可作战 CAP。
func capUnavailableReason(state State, defender, coord string) string {
	inAir, returning, far := 0, 0, 0
	for _, aircraft := range state.Aircraft {
		if aircraft.Faction != defender || !isCAPStatus(aircraft.Status) {
			continue
		}
		inAir++
		if aircraft.Returning {
			returning++
			continue
		}
		if Distance(capCoord(state, aircraft), coord) > 1 {
			far++
		}
	}
	switch {
	case inAir == 0:
		return "目标上空没有 CAP：本舰队当前没有升空的战斗机在执勤"
	case returning == inAir:
		return fmt.Sprintf("目标上空没有 CAP：%d 个战斗机算子都在返航途中", inAir)
	case far > 0:
		return fmt.Sprintf("目标上空没有 CAP：%d 个战斗机算子距目标超过 1 hex", far)
	}
	return ""
}

func strikeCAPGroups(state State, defender, coord string) [][]*AirUnit {
	groups := map[string][]*AirUnit{}
	for _, aircraft := range state.Aircraft {
		// 空中掩护（cover）到位后等同于该 hex 的 CAP，一起参与防守。
		// CAP 会一直守在目标上空打，直到被击中或弹药耗尽才退出——不按"本回合已经
		// 前出拦截过"排除，否则同一队战斗机一回合只肯打一次，第二波来了就干看着。
		if aircraft.Faction == defender && isCAPStatus(aircraft.Status) && !aircraft.Returning && aircraft.TaskID != "" && Distance(capCoord(state, aircraft), coord) <= 1 {
			groups[aircraft.TaskID] = append(groups[aircraft.TaskID], aircraft)
		}
	}
	ids := make([]string, 0, len(groups))
	for id := range groups {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		left := capCoord(state, groups[ids[i]][0])
		right := capCoord(state, groups[ids[j]][0])
		if Distance(left, coord) == Distance(right, coord) {
			return ids[i] < ids[j]
		}
		return Distance(left, coord) < Distance(right, coord)
	})
	result := make([][]*AirUnit, 0, len(ids))
	for _, id := range ids {
		sort.Slice(groups[id], func(i, j int) bool { return groups[id][i].ID < groups[id][j].ID })
		result = append(result, groups[id])
	}
	return result
}

func aaHitChance(state State, coord string, heavy bool, faction string) float64 {
	chance := 3.0
	switch weatherAt(state.Map, coord) {
	case "rain":
		chance--
	case "storm":
		chance -= 2
	}
	if heavy {
		chance += rulesFor(state, faction).HeavyAALateBonus
	}
	return chance
}

// recordAirHit 把一次命中明细写进报告（包含"无效果"），前端据此把撤退/损伤/击落画到具体飞机上。
// recordAircraftLoss 统一记航空战损：只有被摧毁算 Losses，损伤/撤退/弹药耗尽算 Disabled。
// airLossText 把战报口径写清楚："损失"只算被摧毁，退出战斗（损伤/撤退/弹药耗尽）单独说。
func airLossText(report *AirCombatReport, attacker bool) string {
	losses, disabled := report.DefenderLosses, report.DefenderDisabled
	if attacker {
		losses, disabled = report.AttackerLosses, report.AttackerDisabled
	}
	if disabled > 0 {
		return fmt.Sprintf("损失%d（另%d个算子退出战斗）", losses, disabled)
	}
	return fmt.Sprintf("损失%d", losses)
}

func recordAircraftLoss(report *AirCombatReport, aircraft *AirUnit, outcome string, attacker bool) {
	if report == nil || aircraft == nil {
		return
	}
	switch outcome {
	case "摧毁":
		if attacker {
			report.AttackerLosses++
		} else {
			report.DefenderLosses++
		}
	case "损伤", "撤退", "弹药耗尽":
		// 同一架飞机一次交战里可能挨 CAP、重防空、轻防空好几下，Disabled 按机去重，
		// 否则战报里"退出战斗"会比真实架数多一两架。
		if report.disabledSeen == nil {
			report.disabledSeen = map[string]bool{}
		}
		if report.disabledSeen[aircraft.ID] {
			return
		}
		report.disabledSeen[aircraft.ID] = true
		if attacker {
			report.AttackerDisabled++
			if outcome == "损伤" {
				report.AttackerDamaged++
			} else {
				report.AttackerWithdrawn++
			}
		} else {
			report.DefenderDisabled++
			if outcome == "损伤" {
				report.DefenderDamaged++
			} else {
				report.DefenderWithdrawn++
			}
		}
	}
}

func recordAirHit(report *AirCombatReport, aircraft *AirUnit, outcome string) {
	if report == nil || aircraft == nil || outcome == "" {
		return
	}
	report.AttackerHits = append(report.AttackerHits, AirHitDetail{Attacker: aircraft.ID, Model: aircraft.Model, Outcome: outcome})
}

func confuseRandomAircraft(state *State, candidates []*AirUnit) {
	eligible := []*AirUnit{}
	for _, aircraft := range candidates {
		if operationalAircraft(state, aircraft) && !aircraft.Confusion {
			eligible = append(eligible, aircraft)
		}
	}
	if len(eligible) > 0 && probabilityRoll(&state.RNGState) < 5 {
		eligible[nextUint64(&state.RNGState)%uint64(len(eligible))].Confusion = true
	}
}

// effectiveFleetHeavyAA 把整支舰队的重防空相加后按阵营除以 2（美军）或 4（日军）。
func effectiveFleetHeavyAA(state State, defenders []Unit) float64 {
	total := 0.0
	faction := ""
	for _, unit := range defenders {
		total += unit.Card.HeavyAA
		faction = unit.Faction
	}
	return total / rulesFor(state, faction).HeavyAADivisor
}

func resolveHeavyAA(state *State, attackers []*AirUnit, defenders []Unit, coord string, report *AirCombatReport) []EngineEvent {
	events := []EngineEvent{}
	heavy := effectiveFleetHeavyAA(*state, defenders)
	faction := ""
	for _, unit := range defenders {
		faction = unit.Faction
	}
	chance := aaHitChance(*state, coord, true, faction)
	hits := 0
	// 防空值支持小数：整数部分逐点判定，小数部分按对应百分比概率追加一次判定。
	shots := rollFractionalCount(state, heavy)
	for ; shots > 0; shots-- {
		if probabilityRoll(&state.RNGState) < chance {
			target := randomOperationalAircraft(state, attackers)
			if target == nil {
				break
			}
			hits++
			report.AAHits++
			outcome, hitEvents := applyAircraftHit(state, target)
			recordAirHit(report, target, outcome)
			recordAircraftLoss(report, target, outcome, true)
			events = append(events, hitEvents...)
		} else {
			confuseRandomAircraft(state, attackers)
		}
	}
	if heavy > 0 {
		text := fmt.Sprintf("舰队重型防空命中率%.1f%%，命中%d次", chance, hits)
		if state.Fog.DisableAirCombatFog || len(attackers) == 0 {
			events = append(events, EngineEvent{Type: "heavy_aa", Audience: "all", Text: text})
		} else {
			// 真实命中数只给攻击方（那是他们自己的损失）和观战者；防守方只拿声称击落，否则「防空命中 3、声称击落 15」当场穿帮。
			events = append(events,
				EngineEvent{Type: "heavy_aa", Audience: attackers[0].Faction, Text: text},
				EngineEvent{Type: "heavy_aa", Audience: "spectator", Text: text})
		}
	}
	return events
}

// carrierLightAABoost 返回美军航母"并入舰队最高轻防空"的那部分加成（规则书 882 行）。
// 规则书 149 行：CVL/CVE 在空袭结算中视为 CV，所以轻航母同样享受。
func carrierLightAABoost(state State, target *Unit) float64 {
	if CarrierEquivalentType(target.Type) != "CV" || !rulesFor(state, target.Faction).FleetLightAAMerge {
		return 0
	}
	highest := 0.0
	targetFleet := FleetKey(target)
	for _, unit := range state.Units {
		if unit.Faction == target.Faction && unit.Coord == target.Coord && FleetKey(unit) == targetFleet && unit.ID != target.ID && unit.Card.LightAA > highest {
			highest = unit.Card.LightAA
		}
	}
	return highest
}

// lightAAValue 是"某一架飞机单独承受本舰轻防空"时的点数：鱼雷机翻倍。
// 实际结算不按单架飞机掷骰（那样一队飞机打一艘船会重复掷好几遍），
// 这个函数只保留给规则对照和测试用。
func lightAAValue(state State, attacker *AirUnit, target *Unit) float64 {
	value := target.Card.LightAA
	if isTorpedoAttack(attacker) {
		value *= 2
	}
	return value + carrierLightAABoost(state, target)
}

// lightAAPoolValue 是一艘舰对"正在攻击自己的整队飞机"结算时用的轻防空点数：
// 美军航母并入舰队最高轻防空。骰子数不因复合编队缩水——缩的是命中率。
func lightAAPoolValue(state State, target *Unit) float64 {
	return target.Card.LightAA + carrierLightAABoost(state, target)
}

// lightAAHitChance 是单次轻防空判定的命中率。
//
// 规则书 712 行：轻型防空面对复合编队时"最终结算值×0.5"，所以减半排在最后，
// 叠完天气、年份、鱼雷机翻倍之后再整体砍一半。鱼雷机等效点数翻倍在目标池
// 合并成一副骰子后落到命中率上，因此"鱼雷机 ×2、复合编队 ×0.5"互相抵消。
func lightAAHitChance(state State, target *Unit, plane *AirUnit, mixed bool) float64 {
	chance := aaHitChance(state, target.Coord, false, target.Faction)
	if isTorpedoAttack(plane) {
		chance *= 2
	}
	if mixed {
		chance *= 0.5
	}
	return chance
}

// resolveLightAAPool 结算一艘舰对"正在攻击自己的整队飞机"的轻型防空。
//
// 规则书 683 行：每一点防空值都是一次独立判定，命中后从"正在攻击本舰的算子"里随机取一架，
// 撤退/损伤/摧毁的算子立刻退出目标池，后面的骰子不再把它算进去（掷出无效果则留在池里继续挨判定）。
// 之前是按"每架攻击机各掷一轮本舰全值"结算的：五架飞机打一艘船，防空骰子会多出五倍。
func resolveLightAAPool(state *State, attackers []*AirUnit, target *Unit, mixed bool, report *AirCombatReport) []EngineEvent {
	if target == nil || len(attackers) == 0 {
		return nil
	}
	events := []EngineEvent{}
	value := lightAAPoolValue(*state, target)
	// 小数防空：整数部分逐点判定，小数部分按百分比概率追加一次判定。
	shots := rollFractionalCount(state, value)
	for ; shots > 0; shots-- {
		pool := activeAircraft(state, attackers)
		if len(pool) == 0 {
			break
		}
		plane := pool[nextUint64(&state.RNGState)%uint64(len(pool))]
		// 规则书 734 行：轻型防空值不影响高空投弹的轰炸机——要求在高空投弹，小口径炮够不着。
		// 战略/重型/中型/水平轰炸机挂炸弹时都算；B-26 挂鱼雷、鱼雷机挂炸弹是低空突击，照打。
		// 骰子选中它们时这一发作废（也不产生混乱判定），骰数本身不变。
		if ignoresLightAA(plane) {
			continue
		}
		// 规则书 673、712 行：鱼雷机翻倍、复合编队减半，都落在这一颗骰子的命中率上。
		hitChance := lightAAHitChance(*state, target, plane, mixed)
		if probabilityRoll(&state.RNGState) < hitChance {
			report.AAHits++
			outcome, hitEvents := applyAircraftHit(state, plane)
			recordAirHit(report, plane, outcome)
			recordAircraftLoss(report, plane, outcome, true)
			events = append(events, hitEvents...)
		} else {
			confuseRandomAircraft(state, attackers)
		}
	}
	return events
}

func strikeShipWeight(unitType string) int {
	switch CarrierEquivalentType(unitType) {
	case "BB", "BC":
		return 10
	case "CV":
		return 100
	case "CA":
		return 3
	case "CL", "DD":
		return 1
	case "TRS":
		return 11
	default:
		return 1
	}
}

// selectStrikeShip 让每个投弹算子独立按舰种权重选择目标。
func selectStrikeShip(state *State, attacker *AirUnit, ships []Unit) *Unit {
	total := 0
	for _, ship := range ships {
		total += strikeShipWeight(ship.Type)
	}
	if total == 0 {
		return nil
	}
	roll := int(nextUint64(&state.RNGState) % uint64(total))
	for index := range ships {
		roll -= strikeShipWeight(ships[index].Type)
		if roll < 0 {
			return state.Units[ships[index].ID]
		}
	}
	return nil
}

// strikeHitChance 是对舰投弹的基础命中率：规则书 11.5 修正表的加减和机型系数，不含熟练度。
func strikeHitChance(state State, attacker *AirUnit, target *Unit, mixed, capRemaining bool) float64 {
	chance := 25.0
	if !capRemaining {
		chance += 5
	}
	if mixed {
		chance += 10
	}
	// 目标航速：慢船更好打、快船更难打。EffectiveSpeedClass 只返回 very_slow/slow/normal/fast，
	// 之前多写的 very_fast 分支不存在，且 fast 会落进 very_slow 的 +5 里，方向正好反了。
	switch EffectiveSpeedClass(target) {
	case "slow", "very_slow":
		chance += 5
	case "fast":
		chance -= 5
	}
	if shipDisabled(target) {
		chance += 10
	}
	if target.Type == "DD" {
		chance -= 5
	}
	chance -= float64(int(target.Card.LightAA/7) * 5)
	// 规则书 697–699 行：多云只压战略轰炸机，降雨对所有机种 -10%；对舰攻击表里没有风暴那一档。
	switch weatherAt(state.Map, target.Coord) {
	case "cloud":
		if isStrategicBomber(attacker) {
			chance -= 5
		}
	case "rain":
		chance -= 10
	}
	if attacker.Confusion {
		chance -= 5
	}
	// 水平轰炸对舰惩罚：普通中型轰炸机（B-25）×0.75，鱼雷机挂炸弹 ×0.8；
	// 高空机（战略轰炸机、B-26 挂炸弹）÷2。
	switch {
	case isHighAltitudeBomber(attacker):
		chance /= 2
	case torpedoBomberBombAttack(attacker):
		chance *= torpedoBomberBombShipPenalty
	case isLevelBomber(attacker) && !isTorpedoAttack(attacker):
		chance *= levelBomberShipPenalty
	}
	// 削减和加成做完后夹到 5%–75%；熟练度那一层在 strikeAttackChance 里再夹一次。
	return clampStrikeHitChance(chance)
}

// 对舰投弹的命中率界限：鱼雷、炸弹的所有削减和加成（含熟练度的临场发挥）做完之后，
// 单次命中率最低 5%、最高 75%（规则书 11.5）。只管对舰投弹，空战和对地攻击不套用。
const (
	strikeHitChanceFloor   = 5.0
	strikeHitChanceCeiling = 75.0
)

func clampStrikeHitChance(chance float64) float64 {
	if chance < strikeHitChanceFloor {
		return strikeHitChanceFloor
	}
	if chance > strikeHitChanceCeiling {
		return strikeHitChanceCeiling
	}
	return chance
}

// strikeAttackChance 是对舰投弹每一次判定实际用的命中率：基础命中率先判 50% 临场发挥，
// 触发后按熟练度乘成（新手 ×0.8、老兵 ×1.25、王牌 ×1.5），最后同样夹到 5%–75%。
func strikeAttackChance(state *State, attacker *AirUnit, base float64) (float64, bool) {
	chance, triggered := rollPilotAttackChance(state, attacker.Skill, base)
	return clampStrikeHitChance(chance), triggered
}

// levelBomberShipPenalty 是普通中型轰炸机（B-25）做水平轰炸攻击舰船时的命中率系数。
// 规则书只给了战略轰炸机"除以 2"，中型机没有数值；这里取 0.75。
// 带 high_altitude_bomber 标记的 B-26 挂炸弹时不走这个系数，而是按高空机减半。
const levelBomberShipPenalty = 0.75

// torpedoBomberBombShipPenalty 是鱼雷机挂炸弹进行低空水平反舰投弹的命中率系数。
const torpedoBomberBombShipPenalty = 0.8

// isStrategicBomber 识别战略轰炸机：按机种常量判断，没有常量时退回机型/型号关键字。
// 注意这里不再按 "G4M" 命中：一式陆攻是鱼雷机，把它算成战略轰炸机会让它
// 所有对舰雷击命中率被腰斩，而它恰恰是日军陆基航空队的主力。
func isStrategicBomber(aircraft *AirUnit) bool {
	if aircraft == nil {
		return false
	}
	return strategicBomberModel(aircraft.Kind, aircraft.Model)
}

// strategicBomberModel 是舰载/陆基两种算子共用的战略轰炸机判定：
// 海上算子和机场算子用同一套机种常量与机型名，所以天气修正不该各判一套。
func strategicBomberModel(kind, model string) bool {
	if kind == "strategic_bomber" {
		return true
	}
	upper := strings.ToUpper(model)
	return strings.Contains(upper, "B-17") || strings.Contains(upper, "B-24") || strings.Contains(upper, "B-29")
}

// isStrategicGroundBomber 是机场算子（对地攻击）版本的战略轰炸机判定。
func isStrategicGroundBomber(aircraft *AirfieldAirUnit) bool {
	if aircraft == nil {
		return false
	}
	return strategicBomberModel(aircraft.Kind, aircraft.Model)
}

// isTorpedoAttack 识别这一次出击是否按鱼雷机结算：只有真正挂着鱼雷才算。
//
// 鱼雷机挂炸弹出击时按普通轰炸机结算——不吃鱼雷机的轻防空翻倍，也不按雷击算伤害，
// 但它仍是低空小轰炸机，轻防空照样打得到（这点和战略/中型轰炸机的高空投弹不同）。
// B-26 这类带鱼雷挂架的机型同样只在挂鱼雷时算；挂炸弹走高空。
// 旧存档/构造夹具没有挂载信息（空字符串）时退回机种判定。
func isTorpedoAttack(aircraft *AirUnit) bool {
	if aircraft == nil {
		return false
	}
	if aircraft.Loadout == "" {
		return aircraft.Kind == "torpedo_bomber"
	}
	if aircraft.Loadout.Weapon() != WeaponTorpedo {
		return false
	}
	return aircraft.Kind == "torpedo_bomber" || aircraft.TorpedoCapable
}

// isHighAltitudeBomber 识别"对舰命中率吃战略轰炸机减半惩罚"的高空机：
// 战略轰炸机始终算；B-26 这类带 high_altitude_bomber 标记的机型只在挂炸弹时算。
// 轻防空免疫是另一条判定（更宽，含中型/水平轰炸机），见 ignoresLightAA。
// torpedoBomberBombAttack 判断这次对舰投弹是不是"鱼雷机挂炸弹"。
func torpedoBomberBombAttack(aircraft *AirUnit) bool {
	if aircraft == nil || aircraft.Kind != "torpedo_bomber" {
		return false
	}
	return aircraft.Loadout != LoadoutNone && aircraft.Loadout.Weapon() == WeaponBomb
}

func strikeBaseDiceTier(state State, attacker *AirUnit) DiceTier {
	tier := DiceTierNormal
	if state.Night {
		tier = tier.Shift(-1)
	}
	return tier
}

// 保留旧测试辅助入口；实际战斗统一使用 DiceTier。
func strikeRollHits(state *State, chance float64, dice int) bool {
	hit, _ := rollStrikeDetailed(state, chance, dice)
	return hit
}

func rollStrikeDetailed(state *State, chance float64, dice int) (bool, []float64) {
	if dice < 1 {
		dice = 1
	}
	return rollDiceTier(state, chance, DiceTier(1-dice))
}

func isHighAltitudeBomber(aircraft *AirUnit) bool {
	if aircraft == nil {
		return false
	}
	if isStrategicBomber(aircraft) {
		return true
	}
	return aircraft.HighAltitudeBomber && aircraft.Loadout.Weapon() == WeaponBomb
}

// ignoresLightAA 判定轻防空打不到的高空投弹机。
//
// 战略轰炸机始终算；重型/中型/水平轰炸机（B-25、B-26 这一档）挂炸弹时算——
// 它们在高空投弹，25mm 这类小口径炮够不着，只有重型防空能打。B-26 挂鱼雷、
// 鱼雷机挂炸弹都不算：那都是低空突击，轻防空照样打得到。
//
// 这里只管轻防空免疫；对舰命中率的折减（战略 ÷2、中型 ×0.75）仍由
// strikeHitChance 单独判定，两者不绑定。
func ignoresLightAA(aircraft *AirUnit) bool {
	if aircraft == nil {
		return false
	}
	if isStrategicBomber(aircraft) {
		return true
	}
	if aircraft.Loadout.Weapon() != WeaponBomb {
		return false
	}
	return aircraft.HighAltitudeBomber || isLevelBomber(aircraft)
}

// isLevelBomber 识别普通水平轰炸中型/重型轰炸机（B-25 这一档）。
// B-26 挂炸弹时由 isHighAltitudeBomber 先行拦截，不落到这个 0.75 系数。
func isLevelBomber(aircraft *AirUnit) bool {
	if aircraft == nil {
		return false
	}
	switch aircraft.Kind {
	case "level_bomber", "medium_bomber", "heavy_bomber":
		return true
	}
	return false
}

// selectStrikeTarget 按交战权重给一个算子挑目标舰，已经沉没的船不参与（规则书 637 行）。
func selectStrikeTarget(state *State, attacker *AirUnit, ships []Unit) *Unit {
	remaining := make([]Unit, 0, len(ships))
	for _, ship := range ships {
		if state.Units[ship.ID] != nil {
			remaining = append(remaining, ship)
		}
	}
	return selectStrikeShip(state, attacker, remaining)
}

// bombWavePriority 决定投弹波的顺序：水平轰炸 → 俯冲轰炸 → 鱼雷。
//
// 这个顺序本身就是战术：先到的波次打掉轻防空、点起火，后到的波次就打得更准
// （规则书：目标燃烧 +10%、轻防空值每被打中一次 -10%），鱼雷机负责收人头。
func bombWavePriority(aircraft *AirUnit) int {
	if aircraft == nil {
		return 1
	}
	if isTorpedoAttack(aircraft) {
		return 2
	}
	if isHighAltitudeBomber(aircraft) || isLevelBomber(aircraft) {
		return 0
	}
	// 挂弹战斗机按炸弹波处理，不是单独的"战斗机波"；不挂弹的不会进 bombers。
	return 1
}

// strikeBomber 判断这架飞机这次是否携带弹药参与投弹：
// 轰炸机按机种；战斗机只有挂炸弹时才算投弹，挂对空/侦察的是护航。
func strikeBomber(aircraft *AirUnit) bool {
	if aircraft == nil {
		return false
	}
	if aircraft.Kind != "fighter" {
		return true
	}
	return aircraft.Loadout.Weapon() == WeaponBomb
}

// resolveBombingWave 结算一次对舰攻击，顺序是：
//
//	重防空（由调用方在空袭开始时对整支机队结算一次）
//	→ 机队按目标分配拆成"攻击各舰的小分队"
//	→ 每支小分队先吃该舰一轮轻防空（目标池就是这支小队）
//	→ 小队内部按 水平 → 俯冲 → 鱼雷 依次投弹
//	→ 投弹后这支小队穿过弹幕，再吃一轮轻防空
//
// 全程用的都是实时值：这一舰的轻防空被命中一次就 -10%，舰沉了立刻退出，
// 小队里被打掉/撤退/损伤的算子马上不再投弹，美军航母并入的是当时同格最高的轻防空。
// 复合编队缩的是这一轮判定的命中率，不是骰子数（规则书 712 行）。
func resolveBombingWave(state *State, bombers []*AirUnit, ships []Unit, mixed, capRemaining bool, report *AirCombatReport) []EngineEvent {
	events := []EngineEvent{}
	order := []string{}
	groups := map[string][]*AirUnit{}
	for _, aircraft := range bombers {
		if !operationalAircraft(state, aircraft) || !strikeBomber(aircraft) {
			continue
		}
		target := selectStrikeTarget(state, aircraft, ships)
		if target == nil {
			continue
		}
		if _, ok := groups[target.ID]; !ok {
			order = append(order, target.ID)
		}
		groups[target.ID] = append(groups[target.ID], aircraft)
		report.TargetAllocations = append(report.TargetAllocations, StrikeAllocation{Attacker: aircraft.ID, Model: aircraft.Model, ShipID: target.ID, ShipName: target.Name})
	}
	for _, shipID := range order {
		attackers := groups[shipID]
		ship := state.Units[shipID]
		if ship == nil {
			continue
		}
		// 重防空已经在目标分配之前按整支舰队结算过一次，这里只剩逐舰的轻防空。
		// 进场轻防空：这一舰对本小分队掷一副骰子。
		events = append(events, resolveLightAAPool(state, attackers, ship, mixed, report)...)
		// 小队内部仍按波次投弹：水平轰炸 → 俯冲轰炸 → 鱼雷。
		wave := make([]*AirUnit, 0, len(attackers))
		wave = append(wave, attackers...)
		sort.SliceStable(wave, func(i, j int) bool {
			return bombWavePriority(wave[i]) < bombWavePriority(wave[j])
		})
		// 这一轮投弹里所有炸弹都会砸在同一艘舰上：半路打沉不打断本轮，
		// 沉没先挂起，等这支小队投完再处理（规则书"沉不沉影响的是第二轮轻防空"）。
		state.DeferredSink = true
		for _, attacker := range wave {
			if !operationalAircraft(state, attacker) {
				continue
			}
			unit := state.Units[shipID]
			if unit == nil {
				// 舰在本次攻击之前就不在了（例如被同一回合的炮战打沉）：改打还浮着的舰。
				if unit = selectStrikeTarget(state, attacker, ships); unit == nil {
					continue
				}
			}
			events = append(events, resolveBombingOn(state, attacker, unit, mixed, capRemaining, report)...)
		}
		events = append(events, flushDeferredSinks(state)...)
		// 撤离轻防空：幸存算子穿过弹幕再吃一轮；这一轮已经把它打沉了就没有第二轮了。
		if unit := state.Units[shipID]; unit != nil {
			events = append(events, resolveLightAAPool(state, attackers, unit, mixed, report)...)
		}
	}
	return events
}

// resolveBombingOn 结算单个算子对指定舰的投弹；轻防空由 resolveBombingWave 按舰统一掷。
func resolveBombingOn(state *State, attacker *AirUnit, target *Unit, mixed, capRemaining bool, report *AirCombatReport) []EngineEvent {
	if !operationalAircraft(state, attacker) || !strikeBomber(attacker) || target == nil {
		return nil
	}
	events := []EngineEvent{}
	baseAttack := EffectiveAntiShipFor(attacker.Kind, attacker.Loadout, attacker.AntiShip, attacker.AntiShipTorpedo)
	antiShip := baseAttack
	if antiShip <= 0 {
		return nil
	}
	if attacker.Confusion && antiShip > 0 {
		antiShip--
	}
	chance := strikeHitChance(*state, attacker, target, mixed, capRemaining)
	tier := strikeBaseDiceTier(*state, attacker)
	pilotTriggered := false
	dice, advantage := tier.rollSpec()
	attackValue := antiShip
	rollLog := &StrikeRollLog{
		AttackerID: attacker.ID, AttackerModel: attacker.Model, AttackerFaction: attacker.Faction, TaskID: attacker.TaskID,
		TargetID: target.ID, TargetName: target.Name, TargetFleetID: target.FleetID, TargetFleetName: target.FleetName, Coord: target.Coord,
		Loadout: attacker.Loadout, Skill: attacker.Skill, Confusion: attacker.Confusion, Night: state.Night,
		BaseAttack: baseAttack, AttackValue: attackValue, PilotTriggered: pilotTriggered, Chance: chance, Dice: dice, DiceTier: int(tier), Advantage: advantage,
		Attempts: []StrikeRollAttempt{},
	}
	hits := 0
	// 记录尝试次数，即使 0 命中也要让战报/动画知道"确实投弹了"，而不是看起来漏结算。
	report.BombAttempts += antiShip
	for index := range report.TargetAllocations {
		if report.TargetAllocations[index].Attacker == attacker.ID {
			report.TargetAllocations[index].Attempts = antiShip
		}
	}
	for ; antiShip > 0; antiShip-- {
		attackChance, triggered := strikeAttackChance(state, attacker, chance)
		pilotTriggered = pilotTriggered || triggered
		hit, rolls := rollDiceTier(state, attackChance, tier)
		rollLog.Attempts = append(rollLog.Attempts, StrikeRollAttempt{Attack: len(rollLog.Attempts) + 1, Rolls: rolls, Hit: hit})
		if !hit {
			continue
		}
		hits++
		report.StrikeHits++
		report.ShipHits++
		// 被雷达截获的空袭：命中结算的 DCT 临时 +1（规则书 408 行）
		warned := report.Detected
		strengthBefore := 0
		if unit := state.Units[target.ID]; unit != nil {
			strengthBefore = unit.Strength
		}
		if isTorpedoAttack(attacker) {
			events = append(events, applyTorpedoHit(state, Hit{AttackerID: attacker.ID, TargetID: target.ID, Cause: HitTorpedo, Warned: warned})...)
		} else {
			events = append(events, applyGunOrBombHit(state, Hit{AttackerID: attacker.ID, TargetID: target.ID, Cause: HitBomb, Warned: warned})...)
		}
		// 命中 ≠ 损伤：没过损管判定的命中只削弱防空、砸甲板，不掉强度。
		if unit := state.Units[target.ID]; unit == nil || unit.Strength < strengthBefore {
			report.DamageHits++
		}
		// 目标沉没后剩余攻击值不再投弹，否则会继续对已移除的单位结算损伤和战报
		if state.Units[target.ID] == nil {
			break
		}
	}
	for index := range report.TargetAllocations {
		if report.TargetAllocations[index].Attacker == attacker.ID {
			report.TargetAllocations[index].Hits += hits
		}
	}
	rollLog.PilotTriggered = pilotTriggered
	rollLog.Hits = hits
	events = append(events, EngineEvent{Type: "strike_roll_log", StrikeRoll: rollLog})
	tierNote := ""
	if tier != DiceTierNormal {
		tierNote = fmt.Sprintf("（%s）", tier.String())
	}
	events = append(events, victimAndSpectatorEvents(*state, "strike_bombing", target.Faction, fmt.Sprintf("%s攻击%s：命中率%.1f%%，命中%d次%s", attacker.Model, target.Name, chance, hits, tierNote))...)
	// 规则书 83 行：携带炸弹或鱼雷的飞机攻击后变为轻载，剩余航程 +20%。
	markBombed(attacker)
	return events
}

func survivingAttackers(state *State, attackers []*AirUnit) int {
	n := 0
	for _, a := range attackers {
		if a != nil && state.Aircraft[a.ID] != nil {
			n++
		}
	}
	return n
}

func resolveAirStrike(state *State, taskID, coord string) []EngineEvent {
	members := taskAircraft(*state, taskID)
	attackers := []*AirUnit{}
	for _, aircraft := range members {
		// 已接敌的编队直接按 TargetCoord 结算空袭：接敌判定是对着 TargetCoord 做的，
		// 但编队可能停在接敌时的格子上，不能再用 Coord == coord 过滤。
		onTarget := aircraft.Coord == coord || aircraft.Engaged
		if aircraft.Status == "attack" && !aircraft.Returning && onTarget {
			attackers = append(attackers, aircraft)
		}
	}
	if len(attackers) == 0 {
		return nil
	}
	faction := attackers[0].Faction
	// 空袭打的是"一支舰队"，不是一整格：打击编队认领了哪支舰队就只打哪支。
	// 同格的其他舰队既不会被挑作目标，也不会把重防空借出来——防空只对自己这支舰队生效。
	targetFleet := ""
	for _, aircraft := range attackers {
		if aircraft.TargetFleetID != "" {
			targetFleet = aircraft.TargetFleetID
			break
		}
	}
	ships := []Unit{}
	for _, unit := range unitsAt(*state, coord) {
		if unit.Faction == faction {
			continue
		}
		if targetFleet != "" && FleetKey(&unit) != targetFleet {
			continue
		}
		ships = append(ships, unit)
	}
	// 未指定目标舰队时（如旧存档或机会攻击），才匹配同格敌舰；
	// 明确指定了目标舰队且该舰队已离开或被歼灭时，不得擅自转打同格其他未指定舰队（规则书 9.11、11.5）。
	if len(ships) == 0 && targetFleet == "" {
		for _, unit := range unitsAt(*state, coord) {
			if unit.Faction != faction {
				ships = append(ships, unit)
			}
		}
	}
	if len(ships) == 0 {
		return nil
	}
	fleetID := FleetKey(&ships[0])
	markFleetUnderAirAttack(state, fleetID)
	// 空袭成功接敌时情报直接拉到 4（规则书 624 行）：这条不是"看见一次 +1"的节奏，
	// 用 raiseContactToMax 一次写满，不能循环调 recordContact（后者每回合只升一级）。
	raiseContactToMax(state, faction, fleetID, ships)
	// 陆基 CAP / 空中掩护住在 state.GroundAir 里，防守判定只扫 state.Aircraft，
	// 不投影进来就会出现"机场战斗机看着舰队挨炸"。
	restoreDefenders := projectDefendingGroundAir(state, ships[0].Faction, coord, 1)
	defer restoreDefenders()
	groups := strikeCAPGroups(*state, ships[0].Faction, coord)
	// 防守方明明有 CAP 却没来参战时说明原因（在返航、距离太远、或者还没起飞），
	// 否则玩家只能看到 defender_count=0，以为防御失效了。
	var capNote []EngineEvent
	if len(groups) == 0 {
		if reason := capUnavailableReason(*state, ships[0].Faction, coord); reason != "" {
			capNote = append(capNote, EngineEvent{Type: "air_cap_unavailable", Audience: ships[0].Faction, Text: reason})
		}
	}
	attackerModels, attackerPictures := aircraftModelCards(attackers)
	report := AirCombatReport{Coord: coord, AttackerFaction: faction, DefenderFaction: ships[0].Faction, AttackerModels: attackerModels, AttackerPictures: attackerPictures, AttackerCount: len(attackers)}
	// 任一攻击机曾被雷达截获，即视为"来袭机群已被提前发现"
	for _, aircraft := range attackers {
		if aircraft.WarnedIntercept {
			report.Detected = true
			break
		}
	}
	// "已被提前发现"只属于这一次空袭：结算完就清掉。以前从不清零，同一架飞机
	// 只要被雷达发现过一次，之后每一波出击都让对面白拿损管 +1。
	for _, aircraft := range attackers {
		aircraft.WarnedIntercept = false
	}
	// bombs 单独统计"参与投弹的算子"：挂弹战斗机也算，不挂弹的护航战斗机不计入
	for _, aircraft := range attackers {
		if strikeBomber(aircraft) && operationalAircraft(state, aircraft) {
			report.Bombers = append(report.Bombers, AirHitDetail{Attacker: aircraft.ID, Model: aircraft.Model})
		}
	}
	defenders := []*AirUnit{}
	for _, group := range groups {
		defenders = append(defenders, group...)
		report.DefenderCount += len(group)
	}
	report.DefenderModels, report.DefenderPictures = aircraftModelCards(defenders)
	if len(defenders) > 0 {
		recordCAPAirEngagement(state, ships[0].Faction, attackers, coord)
	}
	report.Target = string(StrikeTargetGroup)
	report.TargetName = "混合舰队"
	if len(ships) == 1 {
		report.Target = string(StrikeTargetShip)
		report.TargetName = ships[0].Name
	}
	events := append([]EngineEvent{}, capNote...)
	for _, group := range groups {
		events = append(events, resolveDogfight(state, attackers, group, &report)...)
	}
	bombers := []*AirUnit{}
	mixedKinds := map[string]bool{}
	for _, aircraft := range attackers {
		if !strikeBomber(aircraft) {
			continue
		}
		bombers = append(bombers, aircraft)
		// 规则书 11.5：水平／战略轰炸机、俯冲轰炸机、鱼雷机中任意两种混编 +10%。
		switch {
		case isTorpedoAttack(aircraft):
			mixedKinds["torpedo"] = true
		case aircraft.Kind == "dive_bomber":
			mixedKinds["dive"] = true
		case isHighAltitudeBomber(aircraft) || isLevelBomber(aircraft) || aircraft.Kind == "level_bomber" || aircraft.Kind == "strategic_bomber" || aircraft.Kind == "medium_bomber":
			mixedKinds["level"] = true
		}
	}
	mixed := len(mixedKinds) > 1
	// 规则书 865 行：重型防空从“当前参与空袭的算子”里随机选目标——护航战斗机同样会被打，
	// 而不是只有投弹的轰炸机挨打。
	// 双方一致：整支舰队的重防空值相加后对整支来袭机队结算一次。阵营差别只在命中率
	// （美军后期 +2%，VT 引信与雷达火控），不在"能不能合并"。
	events = append(events, resolveHeavyAA(state, attackers, ships, coord, &report)...)
	capRemaining := false
	for _, group := range groups {
		if len(activeAircraft(state, group)) > 0 {
			capRemaining = true
			break
		}
	}
	// 目标分配前先给每艘舰备好报告条目，让动画能画出"舰队全部舰船"（即使某艘没被炸到）
	report.Ships = shipCards(ships)
	state.ActiveStrikeHasWitness = len(activeAircraft(state, attackers)) > 0
	events = append(events, resolveBombingWave(state, bombers, ships, mixed, capRemaining, &report)...)
	state.ActiveStrikeHasWitness = false
	for _, group := range groups {
		events = append(events, resolveWithdrawalDogfight(state, attackers, group, &report)...)
	}
	// 对舰攻击即使目标上空没有 CAP 也要生成报告：舰队防空 + 投弹同样是一场有结果的交战，
	// 前端据此播放对舰攻击动画。此前只有出现过 CAP 才出报告，真实对局里基本看不到。
	report.ID = fmt.Sprintf("air-combat-%x", nextUint64(&state.RNGState))
	fleetHits := 0
	for _, unit := range ships {
		if state.Units[unit.ID] == nil || state.Units[unit.ID].Strength < unit.Strength {
			fleetHits++
		}
	}
	report.ShipsHit = fleetHits
	if bdaFogEnabled(*state) && !report.SupplyStrike {
		applyStrikeShipClaims(state, &report, fleetID, ships)
	}
	lostContact := bdaFogEnabled(*state) && survivingAttackers(state, attackers) == 0 && !reconTrackingFleetAtTarget(*state, faction, fleetID)
	report.LostContact = lostContact
	if bdaFogEnabled(*state) && report.BombAttempts > 0 {
		report.BDAPending = true
		markFleetBDAPending(state, faction, fleetID)
	}
	if report.DefenderCount > 0 {
		report.Summary = fmt.Sprintf("%s空战：攻击方%s，%s；防空命中%d，投弹命中%d", coord, airLossText(&report, true), airLossText(&report, false), report.AAHits, report.StrikeHits)
	} else if report.BombAttempts == 0 {
		report.Summary = fmt.Sprintf("%s空袭%s：防空命中%d，攻击机全部被压制未投弹，攻击方%s", coord, report.TargetName, report.AAHits, airLossText(&report, true))
	} else {
		report.Summary = fmt.Sprintf("%s空袭%s：防空命中%d，投弹%d次命中%d次、其中有效损伤%d次（%d艘舰掉强度），攻击方%s", coord, report.TargetName, report.AAHits, report.BombAttempts, report.StrikeHits, report.DamageHits, fleetHits, airLossText(&report, true))
	}
	report.Turn = state.Turn
	finalizeAirCombatFog(state, &report, attackers, defenders, true, func(r *AirCombatReport) (string, string) {
		var atkText, defText string
		shipClaim := ""
		if bdaFogEnabled(*state) && r.Target != string(StrikeTargetAir) && !r.SupplyStrike && r.BombAttempts > 0 {
			shipClaim = "，" + claimedShipResultText(r)
		}
		if r.LostContact {
			atkText = fmt.Sprintf("%s空袭%s：攻击编队全部失联，未能传回空袭战果报告（攻击方%s）", coord, r.TargetName, airLossText(r, true))
		} else if r.DefenderCount > 0 {
			if bdaFogEnabled(*state) {
				atkText = fmt.Sprintf("%s空战：攻击方%s，%s；防空命中%d，投弹命中%d次%s", coord, airLossText(r, true), claimedByAttackerText(r.ClaimedDefenderLosses), r.AAHits, r.ClaimedStrikeHits, shipClaim)
			} else {
				atkText = fmt.Sprintf("%s空战：攻击方%s，%s；防空命中%d，投弹命中%d%s", coord, airLossText(r, true), claimedByAttackerText(r.ClaimedDefenderLosses), r.AAHits, r.StrikeHits, shipClaim)
			}
		} else if r.BombAttempts == 0 {
			atkText = fmt.Sprintf("%s空袭%s：防空命中%d，攻击机全部被压制未投弹，攻击方%s", coord, r.TargetName, r.AAHits, airLossText(r, true))
		} else if bdaFogEnabled(*state) {
			atkText = fmt.Sprintf("%s空袭%s：防空命中%d，投弹%d次，命中%d次%s，攻击方%s", coord, r.TargetName, r.AAHits, r.BombAttempts, r.ClaimedStrikeHits, shipClaim, airLossText(r, true))
		} else {
			atkText = fmt.Sprintf("%s空袭%s：防空命中%d，投弹%d次命中%d次、其中有效损伤%d次（%d艘舰掉强度），攻击方%s", coord, r.TargetName, r.AAHits, r.BombAttempts, r.StrikeHits, r.DamageHits, fleetHits, airLossText(r, true))
		}

		if r.DefenderCount > 0 {
			defText = fmt.Sprintf("%s空战：攻击方%s，%s；投弹命中%d", coord, claimedByDefenderText(r.ClaimedAttackerLosses, r.DefenderCount > 0), airLossText(r, false), r.StrikeHits)
		} else if r.BombAttempts == 0 {
			defText = fmt.Sprintf("%s空袭%s：攻击机全部被压制未投弹，%s", coord, r.TargetName, claimedByDefenderText(r.ClaimedAttackerLosses, r.DefenderCount > 0))
		} else {
			defText = fmt.Sprintf("%s空袭%s：投弹%d次命中%d次、其中有效损伤%d次（%d艘舰掉强度），%s", coord, r.TargetName, r.BombAttempts, r.StrikeHits, r.DamageHits, fleetHits, claimedByDefenderText(r.ClaimedAttackerLosses, r.DefenderCount > 0))
		}
		return atkText, defText
	})
	state.AirCombats = append(state.AirCombats, report)
	if len(state.AirCombats) > 20 {
		state.AirCombats = state.AirCombats[len(state.AirCombats)-20:]
	}
	events = append(events, airCombatResolvedEvents(*state, report)...)
	for _, aircraft := range attackers {
		if state.Aircraft[aircraft.ID] != nil {
			aircraft.Returning = true
			aircraft.OpportunityAttack = false
		}
	}
	defMsg := fmt.Sprintf("%s空袭结算完成：投弹命中%d，幸存攻击机开始返航", coord, report.StrikeHits)
	if state.Fog.DisableAirCombatFog {
		defMsg = fmt.Sprintf("%s空袭结算完成：防空命中%d，投弹命中%d，幸存攻击机开始返航", coord, report.AAHits, report.StrikeHits)
	}
	if bdaFogEnabled(*state) {
		atkMsg := fmt.Sprintf("%s空袭结算完成：防空命中%d，投弹命中%d次，幸存攻击机开始返航", coord, report.AAHits, report.ClaimedStrikeHits)
		if report.LostContact {
			atkMsg = fmt.Sprintf("%s空袭编队全部失联，未能传回战果报告", coord)
		}
		events = append(events, EngineEvent{Type: "air_strike_resolved", Audience: faction, Text: atkMsg})
		events = append(events, victimAndSpectatorEvents(*state, "air_strike_resolved", report.DefenderFaction, defMsg)...)
	} else {
		realMsg := fmt.Sprintf("%s空袭结算完成：防空命中%d，投弹命中%d，幸存攻击机开始返航", coord, report.AAHits, report.StrikeHits)
		if state.Fog.DisableAirCombatFog {
			events = append(events, EngineEvent{Type: "air_strike_resolved", Audience: "all", Text: realMsg})
		} else {
			events = append(events,
				EngineEvent{Type: "air_strike_resolved", Audience: faction, Text: realMsg},
				EngineEvent{Type: "air_strike_resolved", Audience: report.DefenderFaction, Text: defMsg},
				EngineEvent{Type: "air_strike_resolved", Audience: "spectator", Text: realMsg})
		}
	}
	return events
}

func armedReconReady(state State, faction, kind string, loadout Loadout, antiShip int, bombed, damaged bool, maintenance int) bool {
	if state.Night || bombed || damaged || maintenance > 0 {
		return false
	}
	if !canArmedDiveBomberRecon(state, faction, kind, loadout) {
		return false
	}
	return EffectiveAntiShip(kind, loadout, antiShip) > 0
}

func canTriggerArmedReconStrike(state State, aircraft *AirUnit) bool {
	if aircraft == nil || aircraft.Returning {
		return false
	}
	return armedReconReady(state, aircraft.Faction, aircraft.Kind, aircraft.Loadout, aircraft.AntiShip, aircraft.Bombed, aircraft.Damaged, aircraft.Maintenance)
}

func canTriggerReturningArmedReconStrike(state State, aircraft *AirUnit) bool {
	if aircraft == nil || !aircraft.Returning {
		return false
	}
	return armedReconReady(state, aircraft.Faction, aircraft.Kind, aircraft.Loadout, aircraft.AntiShip, aircraft.Bombed, aircraft.Damaged, aircraft.Maintenance)
}

func canTriggerArmedGroundReconStrike(state State, aircraft *AirfieldAirUnit) bool {
	if aircraft == nil || aircraft.Returning {
		return false
	}
	return armedReconReady(state, aircraft.Faction, aircraft.Kind, aircraft.Loadout, aircraft.AntiShip, aircraft.Bombed, aircraft.Damaged, aircraft.Maintenance)
}

func canTriggerReturningArmedGroundReconStrike(state State, aircraft *AirfieldAirUnit) bool {
	if aircraft == nil || !aircraft.Returning {
		return false
	}
	return armedReconReady(state, aircraft.Faction, aircraft.Kind, aircraft.Loadout, aircraft.AntiShip, aircraft.Bombed, aircraft.Damaged, aircraft.Maintenance)
}

// armedReconStruckCoordThisTurn 防止同一回合多架返航带弹侦察机对同一格落单舰队排队白嫖突袭。
func armedReconStruckCoordThisTurn(state State, faction, coord string) bool {
	for _, report := range state.AirCombats {
		if report.Turn == state.Turn && report.AttackerFaction == faction && report.Coord == coord && strings.Contains(report.Summary, "带弹侦察突袭") {
			return true
		}
	}
	return false
}

// resolveArmedReconStrike 结算美军带弹侦察俯冲轰炸机突袭（跟踪返航前或正常返航途中发现落单舰队）：
// 瞬间点亮目标 4 级情报，跳过前段 CAP 拦截与舰队重防空，直接走 进场轻防空 → 俯冲投弹 → 撤离轻防空 → 单机 CAP 双骰劣势截击。
func resolveArmedReconStrike(state *State, aircraft *AirUnit, targetFleetID string) []EngineEvent {
	if aircraft == nil || state.Aircraft[aircraft.ID] == nil {
		return nil
	}
	if !armedReconReady(*state, aircraft.Faction, aircraft.Kind, aircraft.Loadout, aircraft.AntiShip, aircraft.Bombed, aircraft.Damaged, aircraft.Maintenance) {
		return nil
	}
	coord := aircraft.Coord
	ships := []Unit{}
	for _, unit := range unitsAt(*state, coord) {
		if unit.Faction == aircraft.Faction {
			continue
		}
		if targetFleetID != "" && FleetKey(&unit) != targetFleetID {
			continue
		}
		ships = append(ships, unit)
	}
	if len(ships) == 0 {
		return nil
	}
	returningTrigger := aircraft.Returning
	if returningTrigger {
		// 正常返航途中顺手俯冲：临时置回非返航态以复用 operationalAircraft 链路（进场轻防空打退会立刻重新置回 Returning=true）。
		aircraft.Returning = false
	}
	fleetID := FleetKey(&ships[0])
	markFleetUnderAirAttack(state, fleetID)
	raiseContactToMax(state, aircraft.Faction, fleetID, ships)

	restoreDefenders := projectDefendingGroundAir(state, ships[0].Faction, coord, 1)
	defer restoreDefenders()
	groups := strikeCAPGroups(*state, ships[0].Faction, coord)
	defenders := []*AirUnit{}
	for _, group := range groups {
		defenders = append(defenders, group...)
	}
	if len(defenders) > 1 {
		defenders = []*AirUnit{randomOperationalAircraft(state, defenders)}
	}

	attackers := []*AirUnit{aircraft}
	attackerModels, attackerPictures := aircraftModelCards(attackers)
	report := AirCombatReport{
		Coord:            coord,
		AttackerFaction:  aircraft.Faction,
		DefenderFaction:  ships[0].Faction,
		AttackerModels:   attackerModels,
		AttackerPictures: attackerPictures,
		AttackerCount:    1,
		Bombers:          []AirHitDetail{{Attacker: aircraft.ID, Model: aircraft.Model}},
		DefenderCount:    len(defenders),
		Ships:            shipCards(ships),
		Target:           string(StrikeTargetGroup),
		TargetName:       "混合舰队",
		Turn:             state.Turn,
	}
	report.DefenderModels, report.DefenderPictures = aircraftModelCards(defenders)
	if len(ships) == 1 {
		report.Target = string(StrikeTargetShip)
		report.TargetName = ships[0].Name
	}

	strikeText := fmt.Sprintf("%s在%s返航前对%s发动带弹侦察俯冲突袭", aircraft.Model, coord, report.TargetName)
	if returningTrigger {
		strikeText = fmt.Sprintf("%s在%s返航途中发现%s，顺手发动带弹侦察俯冲突袭", aircraft.Model, coord, report.TargetName)
	}
	events := []EngineEvent{{
		Type:     "armed_recon_strike",
		Audience: aircraft.Faction,
		Text:     strikeText,
	}}
	// 跳过前段 CAP 与舰队重防空：resolveBombingWave 内部按序结算进场轻防空 → 俯冲投弹 → 撤离轻防空。
	events = append(events, resolveBombingWave(state, attackers, ships, false, false, &report)...)
	// 投弹并穿过撤离轻防空后，随机一个 CAP 算子借云层追击，以双骰劣势打一轮 1v1。
	if len(defenders) > 0 && operationalAircraft(state, aircraft) {
		recordCAPAirEngagement(state, report.DefenderFaction, attackers, coord)
		events = append(events, resolveArmedReconWithdrawalDogfight(state, attackers, defenders, &report)...)
	}

	report.ID = fmt.Sprintf("air-combat-%x", nextUint64(&state.RNGState))
	fleetHits := 0
	for _, unit := range ships {
		if state.Units[unit.ID] == nil || state.Units[unit.ID].Strength < unit.Strength {
			fleetHits++
		}
	}
	report.ShipsHit = fleetHits
	if bdaFogEnabled(*state) && !report.SupplyStrike {
		applyStrikeShipClaims(state, &report, fleetID, ships)
	}
	report.LostContact = bdaFogEnabled(*state) && survivingAttackers(state, attackers) == 0 && !reconTrackingFleetAtTarget(*state, aircraft.Faction, fleetID)
	if bdaFogEnabled(*state) && report.BombAttempts > 0 {
		report.BDAPending = true
		markFleetBDAPending(state, aircraft.Faction, fleetID)
	}
	if report.DefenderCount > 0 {
		report.Summary = fmt.Sprintf("%s带弹侦察突袭%s：轻防空命中%d，投弹%d次命中%d次（%d艘舰掉强度），撤离遭单机CAP劣势截击（攻击方%s，%s）",
			coord, report.TargetName, report.AAHits, report.BombAttempts, report.StrikeHits, fleetHits, airLossText(&report, true), airLossText(&report, false))
	} else {
		report.Summary = fmt.Sprintf("%s带弹侦察突袭%s：轻防空命中%d，投弹%d次命中%d次（%d艘舰掉强度），攻击方%s",
			coord, report.TargetName, report.AAHits, report.BombAttempts, report.StrikeHits, fleetHits, airLossText(&report, true))
	}
	finalizeAirCombatFog(state, &report, attackers, defenders, true, func(r *AirCombatReport) (string, string) {
		var atkText, defText string
		shipClaim := ""
		if bdaFogEnabled(*state) && r.Target != string(StrikeTargetAir) && !r.SupplyStrike && r.BombAttempts > 0 {
			shipClaim = "，" + claimedShipResultText(r)
		}
		if r.LostContact {
			atkText = fmt.Sprintf("%s带弹侦察突袭%s：侦察机失联，未能传回战果报告（攻击方%s）", coord, r.TargetName, airLossText(r, true))
		} else if r.DefenderCount > 0 {
			if bdaFogEnabled(*state) {
				atkText = fmt.Sprintf("%s带弹侦察突袭%s：轻防空命中%d，投弹%d次命中%d次%s，撤离遭单机CAP劣势截击（攻击方%s，%s）",
					coord, r.TargetName, r.AAHits, r.BombAttempts, r.ClaimedStrikeHits, shipClaim, airLossText(r, true), claimedByAttackerText(r.ClaimedDefenderLosses))
			} else {
				atkText = fmt.Sprintf("%s带弹侦察突袭%s：轻防空命中%d，投弹%d次命中%d次（%d艘舰掉强度），撤离遭单机CAP劣势截击（攻击方%s，%s）",
					coord, r.TargetName, r.AAHits, r.BombAttempts, r.StrikeHits, fleetHits, airLossText(r, true), claimedByAttackerText(r.ClaimedDefenderLosses))
			}
		} else if bdaFogEnabled(*state) {
			atkText = fmt.Sprintf("%s带弹侦察突袭%s：轻防空命中%d，投弹%d次命中%d次%s，攻击方%s",
				coord, r.TargetName, r.AAHits, r.BombAttempts, r.ClaimedStrikeHits, shipClaim, airLossText(r, true))
		} else {
			atkText = fmt.Sprintf("%s带弹侦察突袭%s：轻防空命中%d，投弹%d次命中%d次（%d艘舰掉强度），攻击方%s",
				coord, r.TargetName, r.AAHits, r.BombAttempts, r.StrikeHits, fleetHits, airLossText(r, true))
		}
		if r.DefenderCount > 0 {
			defText = fmt.Sprintf("%s带弹侦察突袭%s：投弹%d次命中%d次（%d艘舰掉强度），撤离遭单机CAP劣势截击（攻击方%s，%s）",
				coord, r.TargetName, r.BombAttempts, r.StrikeHits, fleetHits, claimedByDefenderText(r.ClaimedAttackerLosses, r.DefenderCount > 0), airLossText(r, false))
		} else {
			defText = fmt.Sprintf("%s带弹侦察突袭%s：投弹%d次命中%d次（%d艘舰掉强度），攻击方%s",
				coord, r.TargetName, r.BombAttempts, r.StrikeHits, fleetHits, claimedByDefenderText(r.ClaimedAttackerLosses, r.DefenderCount > 0))
		}
		return atkText, defText
	})
	state.AirCombats = append(state.AirCombats, report)
	if len(state.AirCombats) > 20 {
		state.AirCombats = state.AirCombats[len(state.AirCombats)-20:]
	}
	events = append(events, airCombatResolvedEvents(*state, report)...)
	if state.Aircraft[aircraft.ID] != nil {
		aircraft.Returning = true
		aircraft.OpportunityAttack = false
		aircraft.TrackingFleetID = ""
	}
	return events
}

func aircraftModelsFromNames(models []string) []string {
	seen := map[string]bool{}
	result := []string{}
	for _, model := range models {
		if !seen[model] {
			seen[model] = true
			result = append(result, model)
		}
	}
	sort.Strings(result)
	return result
}

// landingFailureChance 把备用油透支程度换算成着舰失败概率（规则书 71–76 行）：
// 备用航程不属于正常航程，只在主油耗尽后动用，记账可以为负数；-1 起每多透支 1 格，
// 失败率按 10% → 30% → 50% → 70% → 100% 递增。
func landingFailureChance(reserve int) float64 {
	switch {
	case reserve >= 0:
		return 0
	case reserve == -1:
		return 10
	case reserve == -2:
		return 30
	case reserve == -3:
		return 50
	case reserve == -4:
		return 70
	default:
		return 100
	}
}

// triggerDeckCrashAccident 结算规则书 9.4 甲板事故：
// 剩余航程 <= -2 的飞机降落失败撞上甲板时，摧毁甲板上随机 1–2 个航空算子，并使航母暂停作业 1 回合。
func triggerDeckCrashAccident(state *State, carrier *Unit) []EngineEvent {
	if state == nil || carrier == nil || carrier.Deck == nil || !IsCarrier(carrier) {
		return nil
	}
	onDeck := []string{}
	for _, id := range sortedAirUnitIDs(*state) {
		a := state.Aircraft[id]
		if a == nil || a.CarrierID != carrier.ID {
			continue
		}
		if a.Status == "deck" || a.Status == "ready" || a.Status == "recovery" || (a.Status == "service" && a.DeckService) {
			onDeck = append(onDeck, id)
		}
	}
	destroyed := 0
	if len(onDeck) > 0 {
		want := 1 + int(nextUint64(&state.RNGState)%2)
		if want > len(onDeck) {
			want = len(onDeck)
		}
		for i := 0; i < want; i++ {
			pick := int(nextUint64(&state.RNGState) % uint64(len(onDeck)))
			victimID := onDeck[pick]
			onDeck = append(onDeck[:pick], onDeck[pick+1:]...)
			noteAircraftLossCause(state, victimID, LossCauseAir)
			delete(state.Aircraft, victimID)
			destroyed++
		}
	}
	// 本回合余下阶段立即停摆，回合末递减 1 后下一整回合仍保持暂停作业（共暂停 1 个完整回合）。
	carrier.Deck.AccidentSuspendTurns = 2
	carrier.Deck.Operation = "recover"
	if destroyed > 0 {
		return []EngineEvent{{Type: "deck_crash_accident", Audience: carrier.Faction, Text: fmt.Sprintf("%s发生严重甲板着舰事故，摧毁甲板上%d个航空算子并暂停作业 1 回合", carrier.Name, destroyed)}}
	}
	return []EngineEvent{{Type: "deck_crash_accident", Audience: carrier.Faction, Text: fmt.Sprintf("%s发生严重甲板着舰事故，暂停作业 1 回合", carrier.Name)}}
}

// resolveLandingRisk 在着舰前结算备用油透支。crashed 为 true 表示算子已经在着舰时损失，
// 调用方不能再继续走落地流程。host 非空且为航母时，剩余航程 <= -2 着舰失败会触发甲板事故（规则书 9.4）。
func resolveLandingRisk(state *State, aircraft *AirUnit, host *Unit) (bool, []EngineEvent) {
	if state == nil || aircraft == nil {
		return false, nil
	}
	reserve := aircraft.ReserveLeft()
	chance := landingFailureChance(reserve)
	if chance <= 0 {
		return false, nil
	}
	model := aircraft.Model
	if probabilityRoll(&state.RNGState) >= chance {
		return false, []EngineEvent{{Type: "air_landing_overdue", Audience: aircraft.Faction, Text: fmt.Sprintf("%s备用油透支（剩余%d），仍安全着舰（失败率%.0f%%）", model, reserve, chance)}}
	}
	// 摔毁的算子从来没有真正上舰：它在放飞时就已经从 Card.Aircraft 里扣掉了，
	// 这里再加回去等于凭空多出一架，机库计数会一路涨到"21/18"，还会挡住后续转场和回收。
	noteAircraftLossCause(state, aircraft.ID, LossCauseOther)
	delete(state.Aircraft, aircraft.ID)
	events := []EngineEvent{{Type: "air_landing_crash", Audience: aircraft.Faction, Text: fmt.Sprintf("%s备用油透支（剩余%d），着舰失败，算子损毁", model, reserve)}}
	if host != nil && IsCarrier(host) && !aircraft.Seaplane && reserve <= -2 {
		events = append(events, triggerDeckCrashAccident(state, host)...)
	}
	return true, events
}

// resolveGroundLandingRisk 是机场飞机的同一套判定。
func resolveGroundLandingRisk(state *State, aircraft *AirfieldAirUnit) (bool, []EngineEvent) {
	if state == nil || aircraft == nil {
		return false, nil
	}
	reserve := aircraft.ReserveLeft()
	chance := landingFailureChance(reserve)
	if chance <= 0 {
		return false, nil
	}
	model := aircraft.Model
	if probabilityRoll(&state.RNGState) >= chance {
		return false, []EngineEvent{{Type: "air_landing_overdue", Audience: aircraft.Faction, Text: fmt.Sprintf("%s备用油透支（剩余%d），仍安全着舰（失败率%.0f%%）", model, reserve, chance)}}
	}
	delete(state.GroundAir, aircraft.ID)
	return true, []EngineEvent{{Type: "air_landing_crash", Audience: aircraft.Faction, Text: fmt.Sprintf("%s备用油透支（剩余%d），着陆失败，算子损毁", model, reserve)}}
}

// nightGroundLandingCrash 夜间降落机场：每个算子额外 20% 摔毁（规则书 535 行）。
// 结算顺序按规则书 80 行：航程不足 → 跑道状况 → 夜间降落，所以它排在最后。
func nightGroundLandingCrash(state *State, aircraft *AirfieldAirUnit) (bool, []EngineEvent) {
	if state == nil || aircraft == nil || !state.Night {
		return false, nil
	}
	// 水上飞机基地不判这道：水机贴着水面降落，没有"冲出道面"这回事（规则书
	// "夜间航空行动"一节）。舰队带的水侦不在这个函数里，照旧按舰上回收判。
	if fromSeaplaneBase(*state, aircraft) {
		return false, nil
	}
	if probabilityRoll(&state.RNGState) >= 20 {
		return false, nil
	}
	model := aircraft.Model
	delete(state.GroundAir, aircraft.ID)
	return true, []EngineEvent{{Type: "night_landing_crash", Audience: aircraft.Faction, Text: model + "夜间降落失败，冲出跑道"}}
}

func advanceAircraftReturn(state *State, aircraft *AirUnit) (result []EngineEvent) {
	pending := []EngineEvent{}
	defer func() { result = append(pending, result...) }()
	if events, attacked := resolveReturnOpportunity(state, aircraft); attacked {
		return events
	} else {
		pending = append(pending, events...)
	}
	if aircraft.OriginCarrierID == "" {
		aircraft.OriginCarrierID = aircraft.CarrierID
	}
	// 母舰彻底没了（沉没/甲板报废）之后选定的备降机场：自己飞过去，到了才降落。
	if aircraft.DivertAirfield != "" {
		return advanceAirfieldDivert(state, aircraft)
	}
	carrier := state.Units[aircraft.CarrierID]
	homeFleet := aircraft.OriginFleetID
	if carrier != nil {
		homeFleet = FleetKey(carrier)
	}
	carrierLost := carrier == nil
	if carrier != nil && ((!aircraft.Seaplane && aviationBlockReason(*state, carrier) != "") ||
		(aircraft.Seaplane && carrier.Damage != nil && carrier.Damage.DeckDestroyed)) {
		carrierLost = true
	}
	if carrierLost {
		carrier = nil
		// 原母舰失去航空能力后仍先留原舰队。只要原舰队还有能作业的航母，
		// 即使它暂时甲板已满或正在放飞，也把它作为等待点，不立即跨舰队备降。
		// CarrierID 仍指向出击母舰，实际着舰时才改绑接收舰。
		if !aircraft.Seaplane {
			if host := operationalFleetCarrier(state, aircraft, homeFleet); host != nil {
				if available := altLanding(state, aircraft); available != nil && FleetKey(available) == homeFleet {
					host = available
				}
				carrier = host
			}
		}
	}
	if carrier == nil {
		// 原舰队已无可用航空平台，才寻找其他舰队；远处的航母需要自己逐格飞过去。
		if host := altLanding(state, aircraft); host != nil {
			carrier = host
		}
	}
	if carrier == nil {
		// 一艘能收的航母都没有了，才谈备降机场——而且是自己飞过去，到了才落地。
		if aircraft.DivertAirfield == "" {
			if airfield := alternateAirfield(state, aircraft); airfield != nil {
				aircraft.DivertAirfield = airfield.ID
				aircraft.TargetCoord = airfield.Coord
			}
		}
		if aircraft.DivertAirfield != "" {
			return advanceAirfieldDivert(state, aircraft)
		}
		aircraft.Status = "recovery"
		aircraft.Returning = true
		aircraft.TrackingFleetID = ""
		if aircraft.Range() > 0 {
			aircraft.Spend(1)
		}
		if aircraft.Range() > 0 {
			return []EngineEvent{{Type: "air_loiter", Audience: aircraft.Faction, Text: fmt.Sprintf("%s失去母舰且无可用甲板，在空中盘旋（剩余航程%d）", aircraft.Model, aircraft.Range())}}
		}
		noteAircraftLossCause(state, aircraft.ID, LossCauseOther)
		delete(state.Aircraft, aircraft.ID)
		return []EngineEvent{{Type: "air_destroyed", Audience: aircraft.Faction, Text: aircraft.Model + "失去母舰且无可用甲板或机场，燃油耗尽，航空算子被摧毁"}}
	}
	for steps := 0; steps < aircraftStepsThisTurn(*state, &aircraft.AircraftState) && aircraft.Coord != carrier.Coord; steps++ {
		next := nextFlightCoord(*state, aircraft, carrier.Coord)
		if next == "" {
			break
		}
		aircraft.Coord = next
		aircraft.Spend(1)
		if events, attacked := resolveReturnOpportunity(state, aircraft); attacked {
			return events
		} else {
			pending = append(pending, events...)
		}
	}
	if aircraft.Coord != carrier.Coord {
		return nil
	}
	if aircraft.Status != "recovery" {
		// 航母飞机抵达后等待一回合；水上飞机直接由本舰吊车回收。
		return completeFleetArrival(state, aircraft, carrier)
	}
	aircraft.LandingWait = false
	host := landingCarrier(state, aircraft, carrier)
	emergencyEvents := []EngineEvent{}
	if host == nil {
		if emerg := emergencyLandingCarrier(state, aircraft, carrier); emerg != nil {
			host = emerg
			host.Deck.Operation = "recover"
			emergencyEvents = append(emergencyEvents, EngineEvent{
				Type:     "emergency_recovery",
				Audience: aircraft.Faction,
				Text:     fmt.Sprintf("%s燃油告急（剩余%d），打断%s起飞作业执行紧急回收", aircraft.Model, aircraft.ReserveLeft(), host.Name),
			})
		}
	}
	if host == nil {
		// 没有实际接收舰时不判事故。只在永久失去甲板时启动备降，其余情况继续盘旋耗油。
		landIfCapacity(state, aircraft, carrier)
		reason := landingBlockReason(*state, carrier)
		if aircraft.Seaplane {
			reason = seaplaneLandingBlockReason(*state, carrier)
		}
		if reason == "" {
			reason = "舰队暂无可用甲板或机库空位"
		}
		aircraft.Spend(1)
		return []EngineEvent{{Type: "air_landing_blocked", Audience: aircraft.Faction, Text: fmt.Sprintf("%s无法降落%s：%s（剩余航程%d）", aircraft.Model, carrier.Name, reason, aircraft.Range())}}
	}
	if rulesFor(*state, aircraft.Faction).DamagedDiversionCrash && aircraft.Damaged && host.ID != aircraft.OriginCarrierID {
		model := aircraft.Model
		noteAircraftLossCause(state, aircraft.ID, LossCauseOther)
		delete(state.Aircraft, aircraft.ID)
		return append(emergencyEvents, EngineEvent{Type: "damaged_diversion_crash", Audience: aircraft.Faction, Text: fmt.Sprintf("%s受损，备降非出击母舰%s时因舰务协同失败坠毁", model, host.Name)})
	}
	// 规则书 8.3：降落顺序为 备用油 → 跑道/甲板 → 夜间，算子被摧毁后停止后续判定。
	crashed, riskEvents := resolveLandingRisk(state, aircraft, host)
	if crashed {
		return append(emergencyEvents, riskEvents...)
	}
	// 夜航摔毁判定（规则书 5.5）：夜间实际着舰时每个算子额外 70% 摔毁。
	// 舰队自带的水上飞机也走这条；水上飞机基地的回场由 landAtAirfield 单独处理。
	if state.Night && probabilityRoll(&state.RNGState) < 70 {
		model := aircraft.Model
		noteAircraftLossCause(state, aircraft.ID, LossCauseOther)
		delete(state.Aircraft, aircraft.ID)
		return append(append(emergencyEvents, riskEvents...), EngineEvent{Type: "night_landing_crash", Audience: aircraft.Faction, Text: model + "夜间降落失败，撞上甲板"})
	}
	aircraft.CarrierID = host.ID
	landOnCarrier(state, aircraft, host)
	aircraft.OriginCarrierID = host.ID
	aircraft.Confusion = false
	if aircraft.TaskKind == "recon" {
		return append(append(emergencyEvents, riskEvents...), reconRecoveredEvent(aircraft, host))
	}
	riskEvents = append(emergencyEvents, riskEvents...)
	landing := "，等待升降机下降"
	if aircraft.DeckCycle {
		landing = "，留在甲板热加油整备"
	}
	return append(riskEvents, EngineEvent{Type: "air_landed", Audience: aircraft.Faction, Text: strings.Join([]string{aircraft.Model, "返航", host.Name, landing}, "")})
}

func VisibleAirCombats(state State, faction string) []AirCombatReport {
	reports := []AirCombatReport{}
	for _, report := range state.AirCombats {
		if report.AttackerFaction == faction || report.DefenderFaction == faction {
			reports = append(reports, maskAirCombatShipIdentities(state, faction, filterReportFor(state, report, faction)))
		}
	}
	return reports
}

// playerCombatReportProjection 只保留玩家视角已经换算完成的战果，不在投影里并列另一套声称／核实口径。
func playerCombatReportProjection(report AirCombatReport) AirCombatReport {
	report.ClaimedAttackerLosses = 0
	report.ClaimedDefenderLosses = 0
	report.ClaimedGroundLosses = 0
	report.ClaimedStrikeHits = 0
	report.ClaimedTargetAllocations = nil
	report.ClaimedSunk = 0
	report.ClaimedSunkTypes = nil
	report.ClaimedTagCounts = nil
	report.EnemyLossesEstimated = false
	report.BDAPending = false
	report.AttackerSummary = ""
	report.DefenderSummary = ""
	return report
}

func aggregateReportedShipHits(allocations []StrikeAllocation) []StrikeAllocation {
	aggregated := []StrikeAllocation{}
	indices := map[string]int{}
	for _, allocation := range allocations {
		if allocation.Hits <= 0 {
			continue
		}
		index, ok := indices[allocation.ShipID]
		if !ok {
			index = len(aggregated)
			indices[allocation.ShipID] = index
			aggregated = append(aggregated, StrikeAllocation{ShipID: allocation.ShipID, ShipName: allocation.ShipName})
		}
		aggregated[index].Hits += allocation.Hits
	}
	return aggregated
}

// filterReportFor 按视角投影空战报告：
// 双方都只看到己方真实损机与精确编队数量，敌方数量只给规模档位，敌方损失替换为玩家视角的击落数；
// 防守方保留己方各舰真实命中，攻击方对敌舰/敌机场只得到飞行员申报，观战保留客观真值。
func filterReportFor(state State, report AirCombatReport, faction string) AirCombatReport {
	if report.AttackerFaction == faction && report.DefenderFaction != faction {
		hasCAP := report.DefenderCount > 0
		report.AttackerSizeBand = airSizeBand(report.AttackerCount)
		report.DefenderSizeBand = ""
		if hasCAP {
			report.DefenderSizeBand = airSizeBand(report.DefenderCount)
		}
		report.DefenderCount = 0
		if !state.Fog.DisableAirCombatFog {
			if hasCAP {
				report.DefenderLosses = report.ClaimedDefenderLosses
				report.DefenderDisabled = 0
				report.DefenderDamaged = 0
				report.DefenderWithdrawn = 0
			}
			if report.Target == string(StrikeTargetAir) && !report.SupplyStrike {
				report.GroundLoss = report.ClaimedGroundLosses
				report.GroundDamaged = 0
			}
			report.ClaimedAttackerLosses = 0
		}
		if bdaFogEnabled(state) && !report.SupplyStrike {
			if report.LostContact {
				report.StrikeHits = 0
				report.ShipHits = 0
				report.ShipsHit = 0
				report.DamageHits = 0
				report.AirfieldHit = 0
				report.GroundLoss = 0
				report.TargetAllocations = nil
			} else {
				report.StrikeHits = report.ClaimedStrikeHits
				report.ShipHits = report.ClaimedStrikeHits
				report.DamageHits = 0
				report.ShipsHit = 0
				report.TargetAllocations = append([]StrikeAllocation(nil), report.ClaimedTargetAllocations...)
				report.BDAPending = report.BombAttempts > 0
			}
			if len(report.Ships) > 0 {
				maskedShips := make([]AirShipCard, len(report.Ships))
				copy(maskedShips, report.Ships)
				for i := range maskedShips {
					maskedShips[i].Strength = 0
				}
				report.Ships = maskedShips
			}
			if report.Target == string(StrikeTargetAir) {
				if !report.LostContact {
					report.AirfieldHit = report.ClaimedStrikeHits
				}
				report.AirfieldRunwayHits = 0
				report.AirfieldCoastal = 0
				report.AirfieldHeavyAA = 0
				report.AirfieldLightAA = 0
				report.AirfieldBefore = 0
				report.AirfieldAfter = 0
				report.AirfieldRunwaysBefore = 0
				report.AirfieldRunwaysAfter = 0
				report.SupplyBefore = 0
				report.SupplyAfter = 0
				report.SupplyLosses = 0
				if report.Airfield != nil {
					afCopy := *report.Airfield
					afCopy.Strength = 0
					report.Airfield = &afCopy
				}
			}
		}
		if (!state.Fog.DisableAirCombatFog || bdaFogEnabled(state)) && report.AttackerSummary != "" {
			report.Summary = report.AttackerSummary
		}
		return playerCombatReportProjection(report)
	}
	if report.DefenderFaction == faction && report.AttackerFaction != faction {
		report.DefenderSizeBand = ""
		if report.DefenderCount > 0 {
			report.DefenderSizeBand = airSizeBand(report.DefenderCount)
		}
		report.AttackerSizeBand = ""
		if report.AttackerCount > 0 {
			report.AttackerSizeBand = airSizeBand(report.AttackerCount)
		}
		report.AttackerCount = 0
		report.TargetAllocations = aggregateReportedShipHits(report.TargetAllocations)
		report.Bombers = nil
		if !state.Fog.DisableAirCombatFog {
			report.AttackerHits = nil
			if !report.SupplyStrike {
				report.AttackerLosses = report.ClaimedAttackerLosses
				report.AttackerDisabled = 0
				report.AttackerDamaged = 0
				report.AttackerWithdrawn = 0
				// 防守方不看真实防空命中与重/轻防空击落明细，只拿玩家视角的击落数；否则拿命中数一对照就穿帮。
				report.AAHits = 0
				report.AirfieldHeavyAA = 0
				report.AirfieldLightAA = 0
			}
			report.ClaimedDefenderLosses = 0
			report.ClaimedGroundLosses = 0
			report.ClaimedSunk = 0
			report.ClaimedSunkTypes = nil
			report.ClaimedTagCounts = nil
			if report.DefenderSummary != "" {
				report.Summary = report.DefenderSummary
			}
		}
		report.BDAPending = false
		report.LostContact = false
		return playerCombatReportProjection(report)
	}
	return report
}
