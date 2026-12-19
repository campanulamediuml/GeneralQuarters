package bot

import "generalquarters/internal/game"

// dropAirOrdersOnWithdrawingFleets 把"强制撤离舰队上的航空算子"从航空命令里剔掉：
// 引擎对这类命令一律拒绝（撤离中的舰队不受玩家控制，RECOVER_AIR 除外），
// 各个规划器分别去判断母舰是否在撤离太散，这里在出口统一收口。
func dropAirOrdersOnWithdrawingFleets(snapshot *Snapshot, orders []game.Order) []game.Order {
	withdrawing := map[string]bool{}
	for _, fleet := range snapshot.Fleets {
		for _, member := range fleet.Members {
			if member.Withdrawing {
				withdrawing[member.ID] = true
			}
		}
	}
	if len(withdrawing) == 0 {
		return orders
	}
	carrierOf := map[string]string{}
	remember := func(list []game.AirUnit) {
		for _, aircraft := range list {
			carrierOf[aircraft.ID] = aircraft.CarrierID
		}
	}
	for _, carrier := range snapshot.Aviation.Carriers {
		remember(carrier.Aircraft)
	}
	for _, queue := range snapshot.Aviation.LandingQueues {
		remember(queue.Aircraft)
	}
	for _, task := range snapshot.Aviation.Tasks {
		remember(task.Aircraft)
	}
	result := make([]game.Order, 0, len(orders))
	for _, order := range orders {
		ids := order.AircraftIDs
		if len(ids) == 0 && order.AircraftID != "" {
			ids = []string{order.AircraftID}
		}
		if len(ids) > 0 && order.Type != "RECOVER_AIR" {
			kept := make([]string, 0, len(ids))
			for _, id := range ids {
				if !withdrawing[carrierOf[id]] {
					kept = append(kept, id)
				}
			}
			if len(kept) == 0 {
				continue
			}
			if len(order.AircraftIDs) > 0 {
				order.AircraftIDs = kept
			} else {
				order.AircraftID = kept[0]
			}
		}
		result = append(result, order)
	}
	return result
}
