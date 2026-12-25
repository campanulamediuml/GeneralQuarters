package game

import "sort"

// —— 战果台账（损失情况）——
//
// 舰船沉没时直接记账；飞机损失用"回合结束对账"的方式统计：
// 每回合开始记下全部在编算子，结算后消失的算子记为损失。
// 这样不用在十几个 delete(state.Aircraft) 的地方各埋一次钩子，也不会漏。

// ShipLoss 是一艘沉没舰船的记录。
type ShipLoss struct {
	Turn  int    `json:"turn"`
	ID    string `json:"id"`
	Name  string `json:"name"`
	Type  string `json:"type"`
	Fleet string `json:"fleet"`
	// TorpedoHits / BombHits / ShellHits 是沉没前累计被鱼雷、航空炸弹、炮弹命中的次数（战果页面标注用）；
	// ShellHitsByCaliber 把炮弹按口径（英寸）拆开。
	TorpedoHits        int            `json:"torpedo_hits,omitempty"`
	BombHits           int            `json:"bomb_hits,omitempty"`
	ShellHits          int            `json:"shell_hits,omitempty"`
	ShellHitsByCaliber map[string]int `json:"shell_hits_by_caliber,omitempty"`
	// Card 是沉没那一刻的舰船卡：战果页面要按原样画兵牌，
	// 不能拿一张全零的占位卡拉倒（会显示成 0 强度、0-0 防空）。
	Card ShipCard `json:"card"`
}

// shipLossRank 是战果页面的舰种排序：CV、CVL、CVE、BB、BC、CA、CL、DD、TRS，未知舰种排最后。
func shipLossRank(unitType string) int {
	switch unitType {
	case "CV":
		return 0
	case "CVL":
		return 1
	case "CVE":
		return 2
	case "BB":
		return 3
	case "BC":
		return 4
	case "CA":
		return 5
	case "CL":
		return 6
	case "DD":
		return 7
	case "TRS":
		return 8
	}
	return 9
}

// sortShipLosses 按舰种排序，同舰种内保持沉没回合先后。
// sunkShipInLosses 判断某艘舰是否已在损失列表里（已确认条目），避免声称重复列一行。
func sunkShipInLosses(losses []ShipLoss, shipID string) bool {
	for _, loss := range losses {
		if loss.ID == shipID {
			return true
		}
	}
	return false
}

func sortShipLosses(ships []ShipLoss) {
	sort.SliceStable(ships, func(i, j int) bool {
		ri, rj := shipLossRank(ships[i].Type), shipLossRank(ships[j].Type)
		if ri != rj {
			return ri < rj
		}
		if ships[i].Turn != ships[j].Turn {
			return ships[i].Turn < ships[j].Turn
		}
		return ships[i].Name < ships[j].Name
	})
}

// CrippledCarrier 是一艘"丧失作战能力但还浮着"的航母：
// 飞行甲板被摧毁、结构损失超过 80%、或失去动力，三者任一成立即算瘫痪。
// 它不进沉船台账（船还在、还有分数价值），所以单独记一笔，并且只记第一次：
// 甲板摧毁不可逆，但失去动力和进水会被损管修回来，战果分不能跟着来回跳。
type CrippledCarrier struct {
	Turn   int    `json:"turn"`
	ID     string `json:"id"`
	Name   string `json:"name"`
	Type   string `json:"type"`
	Fleet  string `json:"fleet"`
	Reason string `json:"reason"`
	// Card 是瘫痪那一刻的卡面快照：机库容量就是战果分的一半，后面改卡不能改历史分数。
	Card ShipCard `json:"card"`
}

// AircraftLoss 是按机型聚合的飞机损失。
type AircraftLoss struct {
	Model string `json:"model"`
	Kind  string `json:"kind"`
	Count int    `json:"count"`
}

// LossLedger 是一个阵营的战果账。
type LossLedger struct {
	Ships    []ShipLoss     `json:"ships"`
	Aircraft []AircraftLoss `json:"aircraft"`
	// Crippled 是失去作战能力但没沉的航母（按机库容量的一半计战果分）。
	Crippled      []CrippledCarrier `json:"crippled"`
	ShipTotal     int               `json:"ship_total"`
	AircraftTotal int               `json:"aircraft_total"`
	// AircraftByCause 按损失原因拆分（air 空战与防空击落 / ground 地面被毁 / sunk 随舰损失 / other 缺油与事故）。
	// 终局面板用它把"我方声称击落"和可归因于空战的敌方损失放在一起对照。
	AircraftByCause map[string]int `json:"aircraft_by_cause,omitempty"`
	// ClaimedAircraft 仅在终局后的观测敌方台账时填充，与真实的 AircraftTotal 并列复盘。
	// 对局中的敌方 AircraftTotal 已按玩家视角换成击落报告数，不再另发一套声称字段。
	ClaimedAircraft int `json:"claimed_aircraft,omitempty"`
	// OpponentClaimedAircraft 仅在终局后的己方台账上填充：敌方战报累计声称击落我方的航空算子数，
	// 与我方真实 AircraftTotal 并列复盘。
	OpponentClaimedAircraft int `json:"opponent_claimed_aircraft,omitempty"`
}

func ensureLosses(state *State) map[string]*LossLedger {
	if state.Losses == nil {
		state.Losses = map[string]*LossLedger{}
	}
	return state.Losses
}

func ledgerFor(state *State, faction string) *LossLedger {
	ledgers := ensureLosses(state)
	ledger := ledgers[faction]
	if ledger == nil {
		ledger = &LossLedger{}
		ledgers[faction] = ledger
	}
	return ledger
}

// RecordShipLoss 记录一艘沉没的舰船（由 sinkUnit 调用）。
func RecordShipLoss(state *State, unit *Unit) {
	if state == nil || unit == nil {
		return
	}
	turn := state.Turn
	for _, existing := range ledgerFor(state, unit.Faction).Ships {
		if existing.ID == unit.ID {
			return
		}
	}
	ledger := ledgerFor(state, unit.Faction)
	ledger.Ships = append(ledger.Ships, ShipLoss{
		Turn: turn, ID: unit.ID, Name: unit.Name, Type: unit.Type, Fleet: unit.FleetName,
		TorpedoHits: unit.TorpedoHits, BombHits: unit.BombHits, Card: unit.Card,
		ShellHits: unit.ShellHits, ShellHitsByCaliber: copyShellHitsByCaliber(unit.ShellHitsByCaliber),
	})
	ledger.ShipTotal = len(ledger.Ships)
}

// RecordCrippledCarrier 把一艘丧失作战能力的航母记进台账；已经记过的返回 false。
// 调用方负责给出原因（甲板摧毁 / 结构损失超过 80% / 失去动力）。
func RecordCrippledCarrier(state *State, unit *Unit, reason string) bool {
	if state == nil || unit == nil || reason == "" {
		return false
	}
	ledger := ledgerFor(state, unit.Faction)
	for _, existing := range ledger.Crippled {
		if existing.ID == unit.ID {
			return false
		}
	}
	ledger.Crippled = append(ledger.Crippled, CrippledCarrier{
		Turn: state.Turn, ID: unit.ID, Name: unit.Name, Type: unit.Type,
		Fleet: unit.FleetName, Reason: reason, Card: unit.Card,
	})
	return true
}

// recordAircraftLossEntry 按机型累加一架损失。
// 损失原因：只用于终局台账拆分，不参与结算。未标注的算子按缺油与事故记。
const (
	LossCauseAir    = "air"
	LossCauseGround = "ground"
	LossCauseSunk   = "sunk"
	LossCauseOther  = "other"
)

// noteAircraftLossCause 在算子被移除前记下原因；花名册里没有这个算子（转场清理、部署重排）时不做任何事。
func noteAircraftLossCause(state *State, id, cause string) {
	if state == nil || id == "" || state.AircraftRoster == nil {
		return
	}
	if entry, ok := state.AircraftRoster[id]; ok && entry.LossCause == "" {
		entry.LossCause = cause
		state.AircraftRoster[id] = entry
	}
}

func recordAircraftLossEntry(state *State, aircraft *AirUnit) {
	if state == nil || aircraft == nil {
		return
	}
	ledger := ledgerFor(state, aircraft.Faction)
	cause := aircraft.LossCause
	if cause == "" {
		cause = LossCauseOther
	}
	if ledger.AircraftByCause == nil {
		ledger.AircraftByCause = map[string]int{}
	}
	ledger.AircraftByCause[cause]++
	for index := range ledger.Aircraft {
		if ledger.Aircraft[index].Model == aircraft.Model && ledger.Aircraft[index].Kind == aircraft.Kind {
			ledger.Aircraft[index].Count++
			ledger.AircraftTotal++
			return
		}
	}
	ledger.Aircraft = append(ledger.Aircraft, AircraftLoss{Model: aircraft.Model, Kind: aircraft.Kind, Count: 1})
	ledger.AircraftTotal++
}

// snapshotAircraftRoster 在回合开始时把当前在编算子记进花名册（只补新出现的，不删除）。
// 已有同名 ID 直接跳过，避免把上一回合的存活状态覆盖掉。
func snapshotAircraftRoster(state *State) {
	if state == nil {
		return
	}
	if state.AircraftRoster == nil {
		state.AircraftRoster = map[string]AirUnit{}
	}
	for id, aircraft := range state.Aircraft {
		if aircraft == nil {
			continue
		}
		if _, exists := state.AircraftRoster[id]; exists {
			continue
		}
		state.AircraftRoster[id] = *aircraft
	}
	// 陆基算子住在 GroundAir，不在 state.Aircraft 里。以前花名册漏了它们，
	// 机场飞机被击落或在地面被炸都不会进损失台账——赢了也拿不到那 0.25 分。
	for id, ground := range state.GroundAir {
		if ground == nil {
			continue
		}
		if _, exists := state.AircraftRoster[id]; exists {
			continue
		}
		state.AircraftRoster[id] = groundAirUnit(*state, ground)
	}
}

// settleAircraftLosses 在回合结束时对账：花名册里有、当前不在编的算子记为损失。
func settleAircraftLosses(state *State) {
	if state == nil || state.AircraftRoster == nil {
		return
	}
	ids := make([]string, 0, len(state.AircraftRoster))
	for id := range state.AircraftRoster {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if _, alive := state.Aircraft[id]; alive {
			continue
		}
		// 转场到机场的算子只是换了所在位置（舰载机 → 机场地面算子），
		// 飞机还在、还能再出动，不能算击毁。以前这里只查 state.Aircraft，
		// 一次备降就把整队飞机记成战损，还白送对方战果分。
		if _, onGround := state.GroundAir[id]; onGround {
			delete(state.AircraftRoster, id)
			continue
		}
		gone := state.AircraftRoster[id]
		recordAircraftLossEntry(state, &gone)
		delete(state.AircraftRoster, id)
	}
}

// VisibleLosses 返回按阵营分组的损失台账：
// 己方损失完整公开；对局中的敌方 AircraftTotal 是玩家视角的击落报告数，
// 终局结算时才公开敌方真实损机并与对局中的报告数并列对照。
// 敌方的舰名同理：对局中换成舰种，终局后才公开。
func VisibleLosses(state State, faction string) map[string]LossLedger {
	out := map[string]LossLedger{}
	finished := state.Outcome != nil
	// A、B 两方固定都要走一遍：还没有任何真实损失的阵营，被报沉的敌舰也可能已经挂在声称档案里。
	ledgers := map[string]*LossLedger{}
	for side, ledger := range state.Losses {
		ledgers[side] = ledger
	}
	for _, side := range []string{"A", "B"} {
		if _, ok := ledgers[side]; !ok {
			ledgers[side] = nil
		}
	}
	for side, ledger := range ledgers {
		if ledger == nil {
			ledger = &LossLedger{}
		}
		copied := LossLedger{ShipTotal: ledger.ShipTotal, AircraftTotal: ledger.AircraftTotal}
		copied.Ships = append(copied.Ships, ledger.Ships...)
		copied.Aircraft = append(copied.Aircraft, ledger.Aircraft...)
		copied.Crippled = append(copied.Crippled, ledger.Crippled...)
		if finished || side == faction {
			for cause, count := range ledger.AircraftByCause {
				if copied.AircraftByCause == nil {
					copied.AircraftByCause = map[string]int{}
				}
				copied.AircraftByCause[cause] = count
			}
		}
		if side != faction {
			if finished {
				copied.ClaimedAircraft = state.AirClaims[faction]
			} else {
				copied.Aircraft = nil
				copied.AircraftTotal = state.AirClaims[faction]
				if bdaFogEnabled(state) {
					confirmedShips := make([]ShipLoss, 0, len(copied.Ships))
					for _, s := range copied.Ships {
						if isEnemyShipLossConfirmed(state, faction, s.ID) {
							confirmedShips = append(confirmedShips, s)
						}
					}
					confirmedCrippled := make([]CrippledCarrier, 0, len(copied.Crippled))
					for _, c := range copied.Crippled {
						if isEnemyCarrierCrippledConfirmed(state, faction, c.ID) {
							confirmedCrippled = append(confirmedCrippled, c)
						}
					}
					// 飞行员报沉的舰也列进敌方损失（声称制）：它同时在对局中计分，核实不实才一起消失。
					for _, id := range claimedSunkShipIDs(state, faction) {
						if sunkShipInLosses(confirmedShips, id) {
							continue
						}
						claim := state.ClaimedSinks[faction][id]
						fleet := ""
						if unit := state.Units[id]; unit != nil {
							fleet = unit.FleetName
						}
						confirmedShips = append(confirmedShips, ShipLoss{Turn: claim.Turn, ID: id, Name: claim.ShipName, Type: claim.ShipType, Fleet: fleet, Card: claim.Card})
					}
					copied.Ships = confirmedShips
					copied.ShipTotal = len(confirmedShips)
					copied.Crippled = confirmedCrippled
				}
			}
		}
		if finished && side == faction {
			copied.OpponentClaimedAircraft = state.AirClaims[OppositeFaction(faction)]
		}
		sort.SliceStable(copied.Aircraft, func(i, j int) bool {
			if copied.Aircraft[i].Count == copied.Aircraft[j].Count {
				return copied.Aircraft[i].Model < copied.Aircraft[j].Model
			}
			return copied.Aircraft[i].Count > copied.Aircraft[j].Count
		})
		// 敌方的舰名属于身份迷雾：对局中沉船、瘫痪航母都只给舰种，免得从台账倒推敌人的编成。
		// 终局结算页要对出"对方损失的是哪几艘"，对局一结束就公开真实舰名。
		if side != faction && !finished {
			for index := range copied.Ships {
				copied.Ships[index].Name = copied.Ships[index].Type
			}
			for index := range copied.Crippled {
				copied.Crippled[index].Name = copied.Crippled[index].Type
			}
		}
		sortShipLosses(copied.Ships)
		out[side] = copied
	}
	for _, side := range []string{"A", "B"} {
		if _, ok := out[side]; !ok {
			empty := LossLedger{}
			if side != faction {
				if finished {
					empty.ClaimedAircraft = state.AirClaims[faction]
				} else {
					empty.AircraftTotal = state.AirClaims[faction]
				}
			}
			out[side] = empty
		}
	}
	return out
}

// SpectatorLosses 返回观战视角的完整真实台账，并在每方台账附上对手声称的击落数。
func SpectatorLosses(state State) map[string]LossLedger {
	out := map[string]LossLedger{}
	for _, side := range []string{"A", "B"} {
		ledger := state.Losses[side]
		copied := LossLedger{ClaimedAircraft: state.AirClaims[OppositeFaction(side)]}
		if ledger != nil {
			copied.ShipTotal = ledger.ShipTotal
			copied.AircraftTotal = ledger.AircraftTotal
			copied.Ships = append(copied.Ships, ledger.Ships...)
			copied.Aircraft = append(copied.Aircraft, ledger.Aircraft...)
			copied.Crippled = append(copied.Crippled, ledger.Crippled...)
			for cause, count := range ledger.AircraftByCause {
				if copied.AircraftByCause == nil {
					copied.AircraftByCause = map[string]int{}
				}
				copied.AircraftByCause[cause] = count
			}
			sort.SliceStable(copied.Aircraft, func(i, j int) bool {
				if copied.Aircraft[i].Count == copied.Aircraft[j].Count {
					return copied.Aircraft[i].Model < copied.Aircraft[j].Model
				}
				return copied.Aircraft[i].Count > copied.Aircraft[j].Count
			})
			sortShipLosses(copied.Ships)
		}
		out[side] = copied
	}
	return out
}

// copyShellHitsByCaliber 复制按口径拆分的炮弹命中表；空表保持 nil，台账里不序列化。
func copyShellHitsByCaliber(source map[string]int) map[string]int {
	if source == nil {
		return nil
	}
	copied := make(map[string]int, len(source))
	for key, count := range source {
		copied[key] = count
	}
	return copied
}
