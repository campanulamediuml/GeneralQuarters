package bot

import (
	"generalquarters/internal/game"
)

// symmetricBeachTransportRadius 是对方运输队离投送点多近就算“正在投送”。
const symmetricBeachTransportRadius = 2

// symmetricBeachClearance 是对称海域水面编队去对方投送点岸轰清滩的意图（规则书 12.3、12.4）。
// 值得去的条件：已知的存货大于 0；或者还没到跟前、对方的运输队正停在投送点附近——侦察迷雾下存货只是上次拍到的快照，
// 运输队来了就意味着马上有货，到了 1 格内会自动刷新快照。已经到跟前时快照是准的，没货就是没货，不在岸炮底下干等。
// 只派一支：含战列舰的优先（最扛得住岸炮、一轮打得最多），其次离得最近的。
// 一轮岸轰后舰队有 4 回合混乱，混乱没清就不能再轰；混乱中的不派，还在格子里的交给原逻辑走人。
// 到了格子里就停住（Hold），让引擎在停满一回合后自动岸轰。
func (s *HeuristicStrategy) symmetricBeachClearance(snapshot *Snapshot, fleet game.FleetGroup, objective string) (MovementIntent, bool) {
	distance := game.Distance(fleet.Coord, objective)
	targeted := snapshot.EnemyBaseSupplies[objective] > 0 || distance > 1 && symmetricTransportNear(snapshot, objective)
	if fleet.Confusion > 0 || !targeted {
		return MovementIntent{}, false
	}
	if s.symmetricBeachClearer(snapshot, objective) != fleet.FleetID {
		return MovementIntent{}, false
	}
	intent := MovementIntent{Kind: movementShoreBombard, Destination: objective, ReplanTurn: snapshot.Turn + 1}
	intent.Hold = distance == 0
	return intent, true
}

// symmetricTransportNear 判断有没有对方运输队的新鲜接触停在投送点附近。
// 接触可能只带“含运输船”的标签、不带成员列表（低情报等级），两样都认。
func symmetricTransportNear(snapshot *Snapshot, objective string) bool {
	for _, contact := range snapshot.Contacts() {
		if !symmetricJapanFreshContact(contact) || !(fleetHasTransport(contact) || fleetHasCapitalContact(contact, "transport")) {
			continue
		}
		if game.Distance(contact.Coord, objective) <= symmetricBeachTransportRadius {
			return true
		}
	}
	return false
}

// symmetricBeachClearer 挑出该去清滩的那支水面编队：不含航母、运输船和撤退中的，要有主炮，混乱中的不算。
// 排序键是（不含战列舰、离投送点的距离、舰队 ID），第一个是最该去的。
func (s *HeuristicStrategy) symmetricBeachClearer(snapshot *Snapshot, objective string) string {
	best, bestRank, bestDistance := "", 1, 0
	for _, fleet := range snapshot.OwnFleets() {
		carrier, transport, withdrawing := fleetRole(fleet)
		if carrier || transport || withdrawing || fleet.Confusion > 0 || !symmetricFleetHasGuns(fleet) {
			continue
		}
		rank := 1
		if symmetricFleetHasBattleship(fleet) {
			rank = 0
		}
		distance := game.Distance(fleet.Coord, objective)
		if best == "" || rank < bestRank || rank == bestRank && (distance < bestDistance || distance == bestDistance && fleet.FleetID < best) {
			best, bestRank, bestDistance = fleet.FleetID, rank, distance
		}
	}
	return best
}

func symmetricFleetHasGuns(fleet game.FleetGroup) bool {
	for index := range fleet.Members {
		if fleet.Members[index].Card.MainGunCount > 0 || fleet.Members[index].Card.Gunnery > 0 {
			return true
		}
	}
	return false
}

// symmetricFleetHasBattleship 把战列巡洋舰也算上：金刚级的 14 寸主炮和战列舰是一个档次。
func symmetricFleetHasBattleship(fleet game.FleetGroup) bool {
	for index := range fleet.Members {
		switch fleet.Members[index].Type {
		case "BB", "BC":
			return true
		}
	}
	return false
}
