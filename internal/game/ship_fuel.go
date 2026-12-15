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

func fleetNeedsOilFrom(state State, fleetID, oilerID string) bool {
	for _, member := range fleetMembers(&state, fleetID) {
		ship := state.Units[member.ID]
		if ship != nil && ship.ID != oilerID && ship.Card.FuelCapacity > 0 && ship.Fuel < ship.Card.FuelCapacity {
			return true
		}
	}
	return false
}

// resolveOilerFuel 让同格、同阵营且都停满三回合的油轮自动供油。
// 每支受油舰队每回合只选一艘油轮，多艘油轮不叠加速度；油轮不能凭空给自己转运燃油。
func resolveOilerFuel(state *State) []EngineEvent {
	events := []EngineEvent{}
	for _, fleetID := range fuelFleetIDs(*state) {
		receiver := fuelFleetLeader(*state, fleetID)
		if receiver == nil || !fleetReadyForRefuel(*state, fleetID) {
			continue
		}
		var oiler *Unit
		for _, id := range sortedUnitIDs(state.Units) {
			candidate := state.Units[id]
			if candidate == nil || candidate.Faction != receiver.Faction || candidate.Coord != receiver.Coord || candidate.Card.OilCapacity <= 0 || candidate.Oil <= 0 {
				continue
			}
			if !fleetReadyForRefuel(*state, FleetKey(candidate)) || !fleetNeedsOilFrom(*state, fleetID, candidate.ID) {
				continue
			}
			oiler = candidate
			break
		}
		if oiler == nil {
			continue
		}
		transferred := 0
		for _, member := range fleetMembers(state, fleetID) {
			ship := state.Units[member.ID]
			if ship == nil || ship.ID == oiler.ID || ship.Card.FuelCapacity <= 0 || ship.Fuel >= ship.Card.FuelCapacity {
				continue
			}
			amount := fuelRefuelPerTurn
			if remaining := ship.Card.FuelCapacity - ship.Fuel; amount > remaining {
				amount = remaining
			}
			if amount > oiler.Oil {
				amount = oiler.Oil
			}
			ship.Fuel += amount
			oiler.Oil -= amount
			transferred += amount
			if oiler.Oil == 0 {
				break
			}
		}
		if transferred > 0 {
			events = append(events, EngineEvent{Type: "fuel_transferred", Audience: receiver.Faction, Text: fmt.Sprintf("%s由%s补充燃料%d点（油轮剩余%d点）", receiver.FleetName, oiler.Name, transferred, oiler.Oil)})
		}
	}
	return events
}
