package game

import (
	"fmt"
	"sort"
)

// —— Phase 3：舰队与机场毁伤迷雾 + 补充侦察 BDA 确认 ——

const wreckageDurationTurns = 24

func bdaFogEnabled(state State) bool {
	return !state.Fog.DisableBDAFog
}

func ensureConfirmedLosses(state *State, observer string) *ConfirmedEnemyLosses {
	if state == nil || observer == "" {
		return nil
	}
	if state.ConfirmedLosses == nil {
		state.ConfirmedLosses = map[string]*ConfirmedEnemyLosses{}
	}
	entry := state.ConfirmedLosses[observer]
	if entry == nil {
		entry = &ConfirmedEnemyLosses{
			Ships:    map[string]bool{},
			Crippled: map[string]bool{},
		}
		state.ConfirmedLosses[observer] = entry
	}
	if entry.Ships == nil {
		entry.Ships = map[string]bool{}
	}
	if entry.Crippled == nil {
		entry.Crippled = map[string]bool{}
	}
	return entry
}

func isEnemyShipLossConfirmed(state State, observer, shipID string) bool {
	if state.Outcome != nil || !bdaFogEnabled(state) {
		return true
	}
	entry := state.ConfirmedLosses[observer]
	if entry == nil || entry.Ships == nil {
		return false
	}
	return entry.Ships[shipID]
}

func isEnemyCarrierCrippledConfirmed(state State, observer, shipID string) bool {
	if state.Outcome != nil || !bdaFogEnabled(state) {
		return true
	}
	entry := state.ConfirmedLosses[observer]
	if entry == nil || entry.Crippled == nil {
		return false
	}
	return entry.Crippled[shipID]
}

// confirmEnemyShipLoss 把一艘真实已沉没的敌舰标记为 observer 已确认击沉。
// 首次确认返回 true，已确认过返回 false。
func confirmEnemyShipLoss(state *State, observer, shipID string) bool {
	if state == nil || observer == "" || shipID == "" {
		return false
	}
	entry := ensureConfirmedLosses(state, observer)
	if entry.Ships[shipID] {
		return false
	}
	entry.Ships[shipID] = true
	return true
}

// confirmEnemyCarrierCrippled 把一艘真实已瘫痪的敌方航母标记为 observer 已确认瘫痪。
func confirmEnemyCarrierCrippled(state *State, observer, shipID string) bool {
	if state == nil || observer == "" || shipID == "" {
		return false
	}
	entry := ensureConfirmedLosses(state, observer)
	if entry.Crippled[shipID] {
		return false
	}
	entry.Crippled[shipID] = true
	return true
}

// recordWreckage 在舰船沉没时于沉没格留下漂浮残骸与油污记录，供补充侦察或水面舰经过时 BDA 确认。
func recordWreckage(state *State, unit *Unit) *Wreckage {
	if state == nil || unit == nil {
		return nil
	}
	if state.Wreckages == nil {
		state.Wreckages = map[string]*Wreckage{}
	}
	id := "wreck-" + unit.ID
	if existing := state.Wreckages[id]; existing != nil {
		return existing
	}
	turn := state.Turn
	if turn <= 0 {
		turn = 1
	}
	wreck := &Wreckage{
		ID:          id,
		ShipID:      unit.ID,
		ShipName:    unit.Name,
		ShipType:    unit.Type,
		Faction:     unit.Faction,
		FleetID:     FleetKey(unit),
		Coord:       unit.Coord,
		Turn:        turn,
		ExpiresTurn: turn + wreckageDurationTurns,
		Card:        unit.Card,
		ObservedBy:  map[string]bool{unit.Faction: true},
	}
	state.Wreckages[id] = wreck
	return wreck
}

// decayWreckages 清理超过漂浮存续期的残骸标记（已确认记录永久保留在 ConfirmedLosses）。
func decayWreckages(state *State) {
	if state == nil || len(state.Wreckages) == 0 {
		return
	}
	for id, wreck := range state.Wreckages {
		if wreck == nil || (wreck.ExpiresTurn > 0 && state.Turn > wreck.ExpiresTurn) {
			delete(state.Wreckages, id)
		}
	}
}

// hasDaytimeSurfaceWitness 判断沉没瞬间是否有敌方水面舰在同格昼间近距目视。
func hasDaytimeSurfaceWitness(state State, sunk *Unit) bool {
	if sunk == nil || state.Night {
		return false
	}
	enemy := OppositeFaction(sunk.Faction)
	for _, unit := range state.Units {
		if unit == nil || unit.Faction != enemy || unit.Strength <= 0 {
			continue
		}
		if unit.Coord == sunk.Coord {
			return true
		}
	}
	return false
}

// hasExplosionAirWitness 判断空袭当场殉爆沉没时，白天是否有幸存己方飞机或现场跟踪机目击。
func hasExplosionAirWitness(state State, sunk *Unit, cause string) bool {
	if sunk == nil || state.Night {
		return false
	}
	if cause != "ammo_explosion" && cause != "avgas_explosion" && cause != "torpedo_explosion" {
		return false
	}
	enemy := OppositeFaction(sunk.Faction)
	if state.ActiveStrikeHasWitness {
		return true
	}
	return reconTrackingFleetAtTarget(state, enemy, FleetKey(sunk))
}

// observeWreckagesAt 在侦察机扫描、打击编队掠过或水面舰近距巡逻时，检查覆盖格内是否有敌方沉船残骸。
// 发现残骸即可直接确认敌舰沉没并计入已确认 VP（完美解决整支敌舰队全灭后确认战果的问题）。
func observeWreckagesAt(state *State, observer string, coords []string, surface bool) []EngineEvent {
	if state == nil || observer == "" || len(coords) == 0 || len(state.Wreckages) == 0 {
		return nil
	}
	inside := make(map[string]bool, len(coords))
	for _, c := range coords {
		inside[c] = true
	}
	ids := make([]string, 0, len(state.Wreckages))
	for id := range state.Wreckages {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	events := []EngineEvent{}
	for _, id := range ids {
		wreck := state.Wreckages[id]
		if wreck == nil || wreck.Faction == observer || !inside[wreck.Coord] {
			continue
		}
		if wreck.ObservedBy != nil && wreck.ObservedBy[observer] && isEnemyShipLossConfirmed(*state, observer, wreck.ShipID) {
			continue
		}
		chance := 70.0
		if surface {
			chance = 90.0
		}
		if state.Night {
			chance *= 0.35
		}
		chance *= weatherFactor(weatherAt(state.Map, wreck.Coord))
		if chance < 10 {
			chance = 10
		}
		if probabilityRoll(&state.RNGState) >= chance {
			continue
		}
		if wreck.ObservedBy == nil {
			wreck.ObservedBy = map[string]bool{}
		}
		wreck.ObservedBy[observer] = true
		if confirmEnemyShipLoss(state, observer, wreck.ShipID) {
			events = append(events, EngineEvent{
				Type:     "bda_wreckage_confirmed",
				Audience: observer,
				Text:     fmt.Sprintf("补充侦察在%s发现海面油污与漂浮残骸，确认击沉%s（%s）", wreck.Coord, wreck.ShipName, wreck.ShipType),
			})
		}
	}
	return events
}

// confirmWreckagesAtDirect 在跟踪机扑空发现目标已全灭等高确定场景下，于原海域直接复核残骸。
func confirmWreckagesAtDirect(state *State, observer, fleetID, coord string) []EngineEvent {
	if state == nil || observer == "" || len(state.Wreckages) == 0 {
		return nil
	}
	ids := make([]string, 0, len(state.Wreckages))
	for id := range state.Wreckages {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	events := []EngineEvent{}
	for _, id := range ids {
		wreck := state.Wreckages[id]
		if wreck == nil || wreck.Faction == observer {
			continue
		}
		if wreck.FleetID != fleetID && (coord == "" || Distance(wreck.Coord, coord) > 1) {
			continue
		}
		if wreck.ObservedBy == nil {
			wreck.ObservedBy = map[string]bool{}
		}
		wreck.ObservedBy[observer] = true
		if confirmEnemyShipLoss(state, observer, wreck.ShipID) {
			events = append(events, EngineEvent{
				Type:     "bda_wreckage_confirmed",
				Audience: observer,
				Text:     fmt.Sprintf("复查原接触海域%s发现海面残骸与油污，确认击沉%s（%s）", wreck.Coord, wreck.ShipName, wreck.ShipType),
			})
		}
	}
	return events
}

// markFleetBDAPending 在敌舰队遭到我方打击后，把对应接触标为“战损待补充侦察核实”。
func markFleetBDAPending(state *State, attacker, fleetID string) {
	if state == nil || attacker == "" || fleetID == "" || !bdaFogEnabled(*state) {
		return
	}
	if state.Contacts[attacker] == nil {
		return
	}
	if contact := state.Contacts[attacker][fleetID]; contact != nil {
		contact.BDAPending = true
	}
}

// markAirfieldBDAPending 在敌方机场遭到我方空袭或岸轰后，把敌方机场接触标为“战损待侦察复查”。
func markAirfieldBDAPending(state *State, attacker string, airfield *Airfield) {
	if state == nil || attacker == "" || airfield == nil || airfield.Faction == attacker || !bdaFogEnabled(*state) {
		return
	}
	if state.AirfieldContacts == nil {
		state.AirfieldContacts = map[string]map[string]*AirfieldContact{}
	}
	if state.AirfieldContacts[attacker] == nil {
		state.AirfieldContacts[attacker] = map[string]*AirfieldContact{}
	}
	contact := state.AirfieldContacts[attacker][airfield.ID]
	if contact == nil {
		// 保留打击前的战前默认快照，不立即泄露打击后的真实损毁。
		snap := defaultEnemyAirfieldSnapshot(airfield)
		contact = &snap
		state.AirfieldContacts[attacker][airfield.ID] = contact
	}
	contact.BDAPending = true
}

// reconcileFleetBDA 在观测方对敌方舰队完成一次真实的新观测（侦察、跟踪、水面目视）时执行 BDA 核实：
//   - 达到 4 级：核对上次已知成员名单与当前存活名单，确认沉没的舰船与外部可见瘫痪航母，并清除 BDAPending；
//   - 达到 3 级且此前 BDAPending：核实当前编队残余规模提示。
func reconcileFleetBDA(state *State, observer string, contact *FleetContact, members []Unit, allowConfirm bool) []EngineEvent {
	if state == nil || contact == nil || !bdaFogEnabled(*state) || !allowConfirm {
		return nil
	}
	events := []EngineEvent{}
	enemy := contact.Faction
	if enemy == "" && len(members) > 0 {
		enemy = members[0].Faction
	}
	if contact.Level < intelMaxLevel {
		if contact.Level == 3 && contact.BDAPending && len(contact.KnownShipIDs) > 0 && len(members) < len(contact.KnownShipIDs) {
			events = append(events, EngineEvent{
				Type:     "bda_partial",
				Audience: observer,
				Text:     fmt.Sprintf("补充侦察发现%s敌舰队规模缩减（当前约%d艘），需4级贴近复核具体战损", contact.Coord, len(members)),
			})
		}
		return events
	}

	alive := make(map[string]bool, len(members))
	for _, m := range members {
		alive[m.ID] = true
	}

	// 1. 对比上次 4 级已知名单：已真实沉没的船，经本次 4 级复查确认不在队中 → 转为已确认击沉。
	sunkByID := map[string]ShipLoss{}
	if ledger := state.Losses[enemy]; ledger != nil {
		for _, loss := range ledger.Ships {
			sunkByID[loss.ID] = loss
		}
	}
	for _, knownID := range contact.KnownShipIDs {
		if alive[knownID] {
			continue
		}
		if loss, sunk := sunkByID[knownID]; sunk {
			if confirmEnemyShipLoss(state, observer, loss.ID) {
				events = append(events, EngineEvent{
					Type:     "bda_ship_confirmed",
					Audience: observer,
					Text:     fmt.Sprintf("补充侦察复查%s编队确认：%s（%s）已沉没", contact.Coord, loss.Name, loss.Type),
				})
			}
		}
	}

	// 2. 复查存活成员：若有真实已瘫痪的敌方航母（甲板摧毁/重创>80%/失去动力），4 级目视可见外部瘫痪特征 → 确认瘫痪。
	crippledByID := map[string]CrippledCarrier{}
	if ledger := state.Losses[enemy]; ledger != nil {
		for _, c := range ledger.Crippled {
			crippledByID[c.ID] = c
		}
	}
	for _, m := range members {
		if c, ok := crippledByID[m.ID]; ok {
			if confirmEnemyCarrierCrippled(state, observer, c.ID) {
				events = append(events, EngineEvent{
					Type:     "bda_carrier_crippled",
					Audience: observer,
					Text:     fmt.Sprintf("补充侦察复查确认：%s已丧失作战能力（%s）", c.Name, c.Reason),
				})
			}
		}
	}

	// 3. 更新已知名单，清除待核实角标。
	known := make([]string, 0, len(members))
	for _, m := range members {
		known = append(known, m.ID)
	}
	sort.Strings(known)
	contact.KnownShipIDs = known
	if contact.BDAPending {
		contact.BDAPending = false
		if len(events) == 0 {
			events = append(events, EngineEvent{
				Type:     "bda_completed",
				Audience: observer,
				Text:     fmt.Sprintf("补充侦察完成对%s敌舰队的战损评估（当前存活%d艘）", contact.Coord, len(members)),
			})
		}
	}
	return events
}

// observedDamageGrade 把敌舰的真实内部损毁折算成侦察机/望远镜可见的外部战损档。
func observedDamageGrade(unit Unit) string {
	if carrierCrippledReason(unit) != "" || (unit.Damage != nil && unit.Damage.Disabled) {
		return "crippled"
	}
	if unit.MaxStrength > 0 {
		lost := unit.MaxStrength - unit.Strength
		if lost*2 >= unit.MaxStrength {
			return "heavy"
		}
		if lost > 0 {
			return "light"
		}
	}
	if unit.Damage != nil && (unit.Damage.Fire != "" || unit.Damage.OilLeak || unit.Damage.Tilt || unit.Damage.DeckDamaged || unit.Damage.DeckDestroyed) {
		return "light"
	}
	return "intact"
}

// maskEnemyUnitForFog 对展示给敌方的 4 级舰船投影做战损脱敏：
// 保留肉眼可见的外部表象（起火、漏油、倾斜、甲板大洞、失去动力）与外部战损档，
// 隐藏精确剩余 HP、内部损管值、进水层数及雷达/升降机/声呐损坏细节。
func maskEnemyUnitForFog(state State, unit Unit) Unit {
	if !bdaFogEnabled(state) {
		return unit
	}
	unit.ObservedDamage = observedDamageGrade(unit)
	unit.DamageMasked = true
	unit.Strength = 0
	unit.MaxStrength = 0
	unit.Card.DamageControl = 0
	// 燃料与油轮库存是内部后勤状态，不随外部目视战损泄露。
	unit.Fuel = 0
	unit.Oil = 0
	unit.StopTurns = 0
	// 累计中雷 / 中弹次数是战损明细，和生命值一样不随目视泄露。
	unit.TorpedoHits = 0
	unit.BombHits = 0
	unit.ShellHits = 0
	unit.ShellHitsByCaliber = nil
	unit.Card.FuelCapacity = 0
	unit.Card.OilCapacity = 0
	if unit.Damage != nil {
		visibleDamage := &ShipDamage{
			Fire:          unit.Damage.Fire,
			OilLeak:       unit.Damage.OilLeak,
			Tilt:          unit.Damage.Tilt,
			DeckDestroyed: unit.Damage.DeckDestroyed,
			Disabled:      unit.Damage.Disabled,
		}
		if visibleDamage.Fire == "" && !visibleDamage.OilLeak && !visibleDamage.Tilt && !visibleDamage.DeckDestroyed && !visibleDamage.Disabled {
			unit.Damage = nil
		} else {
			unit.Damage = visibleDamage
		}
	}
	return unit
}

// rollClaimedStrikeHits 生成攻击方飞行员回报的目击命中估测（真实命中 ±1 轻微误差，0 命中偶发近失弹误报）。
func rollClaimedStrikeHits(state *State, actualHits, attempts int, coord string) int {
	if state == nil || attempts <= 0 {
		return 0
	}
	if !bdaFogEnabled(*state) {
		return actualHits
	}
	weather := weatherAt(state.Map, coord)
	badVis := state.Night || weather == "rain" || weather == "storm"
	claimed := actualHits
	roll := probabilityRoll(&state.RNGState)
	if actualHits == 0 {
		falseChance := 12.0
		if badVis {
			falseChance = 22.0
		}
		if roll < falseChance {
			claimed = 1
		}
	} else {
		overChance := 25.0
		underChance := 10.0
		if badVis {
			overChance = 35.0
			underChance = 15.0
		}
		if roll < overChance {
			claimed++
		} else if roll < overChance+underChance && claimed > 0 {
			claimed--
		}
	}
	if claimed > attempts {
		claimed = attempts
	}
	return claimed
}

// defaultEnemyAirfieldSnapshot 生成敌方机场从未被我方侦察时的战前基础快照（仅含已知战略参数，不泄露实时损毁与存货）。
func defaultEnemyAirfieldSnapshot(airfield *Airfield) AirfieldContact {
	if airfield == nil {
		return AirfieldContact{}
	}
	maxStr := airfield.MaxStrength
	if maxStr <= 0 && airfield.Runways > 0 {
		maxStr = airfield.Runways * 5
	}
	return AirfieldContact{
		ID:             airfield.ID,
		Name:           airfield.Name,
		Faction:        airfield.Faction,
		Coord:          airfield.Coord,
		Type:           NormalizeAirfieldType(airfield.Type),
		Picture:        airfield.PictureOrDefault(),
		Runways:        airfield.Runways,
		MaxRunways:     airfield.Runways,
		Strength:       maxStr,
		MaxStrength:    maxStr,
		Radar:          airfield.Radar,
		HeavyAA:        airfield.HeavyAA,
		LightAA:        airfield.LightAA,
		Coastal:        airfield.Coastal,
		CoastalCaliber: coastalGunCaliber(airfield),
		ContactLevel:   1,
		ObservedTurn:   0,
		ObservedStatus: airfieldStatusLabel(maxStr, maxStr, airfield.Runways),
	}
}

func airfieldStatusLabel(strength, maxStrength, maxRunways int) string {
	if maxRunways <= 0 {
		return "基地"
	}
	if strength <= 0 {
		return "瘫痪"
	}
	if maxStrength > 0 && strength*2 <= maxStrength {
		return "重创"
	}
	if strength < maxStrength {
		return "受损"
	}
	return "完好"
}

// snapshotAirfieldForContact 把机场此刻的真实状态拍进 AirfieldContact 快照（在侦察或近距目视时调用）。
func snapshotAirfieldForContact(state State, airfield *Airfield, contact *AirfieldContact) {
	if airfield == nil || contact == nil {
		return
	}
	contact.ID = airfield.ID
	contact.Name = airfield.Name
	contact.Faction = airfield.Faction
	contact.Coord = airfield.Coord
	contact.Type = NormalizeAirfieldType(airfield.Type)
	contact.Picture = airfield.PictureOrDefault()
	contact.MaxRunways = airfield.Runways
	contact.Runways = airfieldOperatingLanes(airfield)
	contact.Strength = airfield.Strength
	contact.MaxStrength = airfield.MaxStrength
	contact.Radar = airfield.Radar
	contact.HeavyAA = airfield.HeavyAA
	contact.LightAA = airfield.LightAA
	contact.Coastal = airfield.Coastal
	contact.CoastalCaliber = coastalGunCaliber(airfield)
	contact.CoastalFortified = airfield.CoastalFortified && airfield.Coastal > 0
	contact.HangarUsed = groundedAirCount(state, airfield.ID)
	contact.Supplies = shoreSupplies(state, airfield.Faction, airfield.Coord)
	contact.EnemySupplies = enemySuppliesAt(state, airfield)
	turn := state.Turn
	if turn <= 0 {
		turn = 1
	}
	contact.ObservedTurn = turn
	contact.StaleTurns = 0
	contact.BDAPending = false
	contact.ObservedStatus = airfieldStatusLabel(airfield.Strength, airfield.MaxStrength, airfield.Runways)
}

// VisibleWreckages 返回当前阵营可见的海面沉船残骸列表（己方沉船残骸 + 已被己方侦察确认的敌方残骸）。
func VisibleWreckages(state State, faction string) []Wreckage {
	if len(state.Wreckages) == 0 {
		return []Wreckage{}
	}
	finished := state.Outcome != nil
	ids := make([]string, 0, len(state.Wreckages))
	for id := range state.Wreckages {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]Wreckage, 0)
	for _, id := range ids {
		wreck := state.Wreckages[id]
		if wreck == nil {
			continue
		}
		if finished || wreck.Faction == faction || (wreck.ObservedBy != nil && wreck.ObservedBy[faction]) {
			copied := *wreck
			copied.ObservedBy = nil
			out = append(out, copied)
		}
	}
	return out
}

// SpectatorWreckages 返回观战视角的全部未过期沉船残骸列表。
func SpectatorWreckages(state State) []Wreckage {
	if len(state.Wreckages) == 0 {
		return []Wreckage{}
	}
	ids := make([]string, 0, len(state.Wreckages))
	for id := range state.Wreckages {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]Wreckage, 0, len(ids))
	for _, id := range ids {
		wreck := state.Wreckages[id]
		if wreck == nil {
			continue
		}
		copied := *wreck
		copied.ObservedBy = nil
		out = append(out, copied)
	}
	return out
}

// victimAndSpectatorEvents 在启用 BDA 迷雾时，把详细战损事件限制为受击方可见（观战者通过 AllEvents 自动可见，不重复发第二条）。
func victimAndSpectatorEvents(state State, eventType, victimFaction, text string) []EngineEvent {
	if !bdaFogEnabled(state) || victimFaction == "" {
		return []EngineEvent{{Type: eventType, Audience: "all", Text: text}}
	}
	return []EngineEvent{
		{Type: eventType, Audience: victimFaction, Text: text},
	}
}
