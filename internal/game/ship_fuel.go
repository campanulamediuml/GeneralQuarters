package game

import "fmt"

const (
	FuelExhaustedKnots = 8
	fuelRefuelDelay    = 3
	fuelRefuelPerTurn  = 5
)

// ShipFuelExhausted 只在船卡启用有限燃料时生效；未配置容量的 0 值表示无限燃料。
func ShipFuelExhausted(unit *Unit) bool {
	return unit != nil && unit.Card.FuelCapacity > 0 && unit.Fuel <= 0
}

func initialShipFuelAndOil(deployment Deployment, card ShipCard) (int, int, error) {
	if card.FuelCapacity < 0 {
		return 0, 0, fmt.Errorf("部署%s燃料上限不能为负数", deployment.ID)
	}
	if card.OilCapacity < 0 {
		return 0, 0, fmt.Errorf("部署%s油轮库存上限不能为负数", deployment.ID)
	}
	if card.FuelCapacity == 0 && deployment.InitialFuel != nil {
		return 0, 0, fmt.Errorf("部署%s未配置燃料上限，不能设置初始燃料", deployment.ID)
	}
	if card.OilCapacity == 0 && deployment.InitialOil != nil {
		return 0, 0, fmt.Errorf("部署%s未配置油轮库存上限，不能设置初始库存", deployment.ID)
	}
	fuel, oil := card.FuelCapacity, card.OilCapacity
	if deployment.InitialFuel != nil {
		fuel = *deployment.InitialFuel
	}
	if deployment.InitialOil != nil {
		oil = *deployment.InitialOil
	}
	if fuel < 0 || fuel > card.FuelCapacity {
		return 0, 0, fmt.Errorf("部署%s初始燃料必须在0到%d之间", deployment.ID, card.FuelCapacity)
	}
	if oil < 0 || oil > card.OilCapacity {
		return 0, 0, fmt.Errorf("部署%s初始油轮库存必须在0到%d之间", deployment.ID, card.OilCapacity)
	}
	return fuel, oil, nil
}

// resolveShipFuel 在回合末先扣除在航消耗，再结算锚地和油轮补给。
// WindPoints 只由实际航行持有；整编造成的移动锁不会烧油，也不妨碍停船补给。
func resolveShipFuel(state *State) []EngineEvent {
	events := []EngineEvent{}
	for _, id := range sortedUnitIDs(state.Units) {
		unit := state.Units[id]
		if unit == nil || unit.Card.FuelCapacity <= 0 || unit.WindPoints <= 0 || unit.Fuel <= 0 {
			continue
		}
		unit.Fuel--
		if unit.Fuel == 0 {
			events = append(events, EngineEvent{Type: "fuel_exhausted", Audience: unit.Faction, Text: fmt.Sprintf("%s燃料耗尽，航速降为%d节", unit.Name, FuelExhaustedKnots)})
		}
	}
	events = append(events, resolveAnchoredFuel(state)...)
	events = append(events, resolveOilerFuel(state)...)
	return events
}

// fleetReadyForRefuel 要求整支舰队在同一格停满三回合且全部停船。
// 拆分继承停留计数；合流后任何仍在航的成员都会阻止补给。
func fleetReadyForRefuel(state State, fleetID string) bool {
	if SessionOf(state, fleetID) < fuelRefuelDelay {
		return false
	}
	found := false
	for _, unit := range state.Units {
		if unit == nil || FleetKey(unit) != fleetID {
			continue
		}
		found = true
		if unit.WindPoints > 0 {
			return false
		}
	}
	return found
}

func fuelFleetIDs(state State) []string {
	seen := map[string]bool{}
	ids := []string{}
	for _, id := range sortedUnitIDs(state.Units) {
		unit := state.Units[id]
		if unit == nil {
			continue
		}
		fleetID := FleetKey(unit)
		if !seen[fleetID] {
			seen[fleetID] = true
			ids = append(ids, fleetID)
		}
	}
	return ids
}

func fuelFleetLeader(state State, fleetID string) *Unit {
	for _, id := range sortedUnitIDs(state.Units) {
		unit := state.Units[id]
		if unit != nil && FleetKey(unit) == fleetID {
			return unit
		}
	}
	return nil
}

func refillShipFuel(unit *Unit) int {
	if unit == nil || unit.Card.FuelCapacity <= 0 || unit.Fuel >= unit.Card.FuelCapacity {
		return 0
	}
	before := unit.Fuel
	unit.Fuel += fuelRefuelPerTurn
	if unit.Fuel > unit.Card.FuelCapacity {
		unit.Fuel = unit.Card.FuelCapacity
	}
	return unit.Fuel - before
}

func refillOilerStock(unit *Unit) int {
	if unit == nil || unit.Card.OilCapacity <= 0 || unit.Oil >= unit.Card.OilCapacity {
		return 0
	}
	before := unit.Oil
	unit.Oil += fuelRefuelPerTurn
	if unit.Oil > unit.Card.OilCapacity {
		unit.Oil = unit.Card.OilCapacity
	}
	return unit.Oil - before
}

// resolveAnchoredFuel 在剧本指定的锚地补给自身燃料，并为停靠油轮重新装油。
func resolveAnchoredFuel(state *State) []EngineEvent {
	events := []EngineEvent{}
	for _, fleetID := range fuelFleetIDs(*state) {
		leader := fuelFleetLeader(*state, fleetID)
		if leader == nil || !fleetReadyForRefuel(*state, fleetID) {
			continue
		}
		base := supplyBaseAt(*state, leader.Faction, leader.Coord)
		if base == nil || !fleetCanEnter(*state, leader.Coord, FleetHasCarrier(*state, fleetID)) {
			continue
		}
		fuelRestored, oilLoaded := 0, 0
		for _, member := range fleetMembers(state, fleetID) {
			ship := state.Units[member.ID]
			fuelRestored += refillShipFuel(ship)
			oilLoaded += refillOilerStock(ship)
		}
		if fuelRestored > 0 {
			events = append(events, EngineEvent{Type: "fuel_refueled", Audience: leader.Faction, Text: fmt.Sprintf("%s在%s补充燃料%d点", leader.FleetName, base.Name, fuelRestored)})
		}
		if oilLoaded > 0 {
			events = append(events, EngineEvent{Type: "oiler_reloaded", Audience: leader.Faction, Text: fmt.Sprintf("%s在%s装载可转运燃油%d点", leader.FleetName, base.Name, oilLoaded)})
		}
	}
	return events
}

// leastFueledShip 挑选同阵营、同格且舰队已停满三回合的有限燃料船中燃料最少的一艘；并列时按 ID 顺序。
func leastFueledShip(state State, oiler *Unit) *Unit {
	ready := map[string]bool{}
	var best *Unit
	for _, id := range sortedUnitIDs(state.Units) {
		ship := state.Units[id]
		if ship == nil || ship.ID == oiler.ID || ship.Faction != oiler.Faction || ship.Coord != oiler.Coord || ship.Card.FuelCapacity <= 0 || ship.Fuel >= ship.Card.FuelCapacity {
			continue
		}
		fleetID := FleetKey(ship)
		if _, ok := ready[fleetID]; !ok {
			ready[fleetID] = fleetReadyForRefuel(state, fleetID)
		}
		if !ready[fleetID] {
			continue
		}
		if best == nil || ship.Fuel < best.Fuel {
			best = ship
		}
	}
	return best
}

// resolveOilerFuel 让同格、同阵营且都停满三回合的油轮自动供油。
// 每艘油轮每回合只给同格燃料最少的一艘船补给至多 5 点，多艘油轮各自独立同时工作；
// 没有燃料上限的船不参与，油轮也不能凭空给自己转运燃油。
func resolveOilerFuel(state *State) []EngineEvent {
	events := []EngineEvent{}
	for _, id := range sortedUnitIDs(state.Units) {
		oiler := state.Units[id]
		if oiler == nil || oiler.Card.OilCapacity <= 0 || oiler.Oil <= 0 || !fleetReadyForRefuel(*state, FleetKey(oiler)) {
			continue
		}
		receiver := leastFueledShip(*state, oiler)
		if receiver == nil {
			continue
		}
		amount := fuelRefuelPerTurn
		if remaining := receiver.Card.FuelCapacity - receiver.Fuel; amount > remaining {
			amount = remaining
		}
		if amount > oiler.Oil {
			amount = oiler.Oil
		}
		receiver.Fuel += amount
		oiler.Oil -= amount
		events = append(events, EngineEvent{Type: "fuel_transferred", Audience: oiler.Faction, Text: fmt.Sprintf("%s为%s补充燃料%d点（油轮剩余%d点）", oiler.Name, receiver.Name, amount, oiler.Oil)})
	}
	return events
}
