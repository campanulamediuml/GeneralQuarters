package game

import (
	"encoding/json"
	"testing"
)

func shipFuelTestUnit(id, fleetID string) *Unit {
	return &Unit{
		ID: id, FleetID: fleetID, FleetName: fleetID, Name: id, Type: "CA", Faction: "A", Coord: "0202",
		Strength: 4, MaxStrength: 4, Heading: "E",
		Card: ShipCard{SpeedClass: "normal", DamageControl: 5, MoveCycle: []int{2, 3}},
	}
}

func countEvents(events []EngineEvent, kind string) int {
	count := 0
	for _, event := range events {
		if event.Type == kind {
			count++
		}
	}
	return count
}

func TestScenarioInitialFuelAndOilWireIntoState(t *testing.T) {
	scenario, gameMap, catalog, err := LoadScenario("../../content", "_symmetric")
	if err != nil {
		t.Fatal(err)
	}
	deployment := &scenario.Deployments[0]
	for index := range catalog.Units {
		if catalog.Units[index].ID == deployment.Unit {
			catalog.Units[index].Card.FuelCapacity = 20
			catalog.Units[index].Card.OilCapacity = 40
		}
	}
	initialFuel, initialOil := 7, 11
	deployment.InitialFuel = &initialFuel
	deployment.InitialOil = &initialOil
	state, err := NewState(scenario, gameMap, catalog, 42)
	if err != nil {
		t.Fatal(err)
	}
	unit := state.Units[deployment.ID]
	if unit.Fuel != 7 || unit.Oil != 11 || unit.Card.FuelCapacity != 20 || unit.Card.OilCapacity != 40 {
		t.Fatalf("剧本初始燃料/库存没有进入舰船状态：%+v", unit)
	}
	encoded, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	var restored State
	if err := json.Unmarshal(encoded, &restored); err != nil {
		t.Fatal(err)
	}
	if got := restored.Units[unit.ID]; got.Fuel != 7 || got.Oil != 11 {
		t.Fatalf("存档往返后燃料/库存丢失：%+v", got)
	}
}

func TestInitialShipFuelDefaultsAndValidation(t *testing.T) {
	fuel, oil, err := initialShipFuelAndOil(Deployment{ID: "full"}, ShipCard{FuelCapacity: 20, OilCapacity: 40})
	if err != nil || fuel != 20 || oil != 40 {
		t.Fatalf("未指定初始值时应默认装满：fuel=%d oil=%d err=%v", fuel, oil, err)
	}
	zero, tooMuchFuel, tooMuchOil := 0, 21, 41
	fuel, oil, err = initialShipFuelAndOil(Deployment{ID: "empty", InitialFuel: &zero, InitialOil: &zero}, ShipCard{FuelCapacity: 20, OilCapacity: 40})
	if err != nil || fuel != 0 || oil != 0 {
		t.Fatalf("显式 0 应表示断油/空库存：fuel=%d oil=%d err=%v", fuel, oil, err)
	}
	for _, test := range []struct {
		name       string
		deployment Deployment
		card       ShipCard
	}{
		{"初始燃料超过上限", Deployment{ID: "bad", InitialFuel: &tooMuchFuel}, ShipCard{FuelCapacity: 20}},
		{"初始库存超过上限", Deployment{ID: "bad", InitialOil: &tooMuchOil}, ShipCard{OilCapacity: 40}},
		{"无限燃料船不能设初始值", Deployment{ID: "bad", InitialFuel: &zero}, ShipCard{}},
		{"非油轮不能设库存", Deployment{ID: "bad", InitialOil: &zero}, ShipCard{}},
		{"燃料上限不能为负", Deployment{ID: "bad"}, ShipCard{FuelCapacity: -1}},
		{"库存上限不能为负", Deployment{ID: "bad"}, ShipCard{OilCapacity: -1}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, _, err := initialShipFuelAndOil(test.deployment, test.card); err == nil {
				t.Fatal("无效配置没有被拒绝")
			}
		})
	}
}

func TestShipFuelConsumptionAndExhaustedSpeed(t *testing.T) {
	ship := shipFuelTestUnit("ca", "CA")
	ship.Card.FuelCapacity = 3
	ship.Fuel = 3
	ship.WindPoints = 3
	ship.MoveCooldown = 3
	unlimited := shipFuelTestUnit("dd", "DD")
	unlimited.Type = "DD"
	unlimited.WindPoints = 3
	state := State{Units: map[string]*Unit{ship.ID: ship, unlimited.ID: unlimited}}

	resolveShipFuel(&state)
	if ship.Fuel != 2 {
		t.Fatalf("移动当回合应消耗 1 点，实际 %d", ship.Fuel)
	}
	for _, want := range []int{1, 0} {
		AdvanceMovementCooldown(&state)
		events := resolveShipFuel(&state)
		if ship.Fuel != want {
			t.Fatalf("在航消耗错误：期望 %d，实际 %d", want, ship.Fuel)
		}
		if want == 0 && !hasEvent(events, "fuel_exhausted") {
			t.Fatalf("燃料耗尽应产生战报：%+v", events)
		}
	}
	AdvanceMovementCooldown(&state)
	resolveShipFuel(&state)
	if ship.Fuel != 0 || ship.MoveCooldown != 0 || ship.WindPoints != 0 {
		t.Fatalf("停船回合不该继续消耗：fuel=%d cooldown=%d wind=%d", ship.Fuel, ship.MoveCooldown, ship.WindPoints)
	}
	if EffectiveSpeedClass(ship) != "very_slow" || CycleKnots(ShipMoveCycle(ship)) != FuelExhaustedKnots {
		t.Fatalf("断油后应为极慢 / 8 节：class=%s cycle=%v", EffectiveSpeedClass(ship), ShipMoveCycle(ship))
	}
	if unlimited.Fuel != 0 || EffectiveSpeedClass(unlimited) != "normal" {
		t.Fatalf("未配置容量的舰船应保持无限燃料和原航速：%+v", unlimited)
	}
	ship.Fuel = 1
	if EffectiveSpeedClass(ship) != "normal" || CycleKnots(ShipMoveCycle(ship)) != 30 {
		t.Fatalf("补到至少 1 点后应恢复原有航速：class=%s cycle=%v", EffectiveSpeedClass(ship), ShipMoveCycle(ship))
	}
	ship.Fuel = 3
	ship.MoveCooldown = 3
	resolveShipFuel(&state)
	if ship.Fuel != 3 {
		t.Fatalf("整编造成的移动锁不应烧油：%d", ship.Fuel)
	}
}

func TestExhaustedShipDragsFleetToEightKnots(t *testing.T) {
	fast := shipFuelTestUnit("fast", "FLEET")
	empty := shipFuelTestUnit("empty", "FLEET")
	empty.Card.FuelCapacity = 10
	empty.Fuel = 0
	state := State{Units: map[string]*Unit{fast.ID: fast, empty.ID: empty}}
	if got := FleetCycleKnots(state, fast); got != FuelExhaustedKnots {
		t.Fatalf("混合舰队应由断油的最慢成员拖至 8 节，实际 %d", got)
	}
	empty.Fuel = 1
	if got := FleetCycleKnots(state, fast); got != 30 {
		t.Fatalf("补油后舰队应恢复 30 节，实际 %d", got)
	}
}

func TestAnchoredFuelRequiresThreeStoppedSessions(t *testing.T) {
	state, base, ship := resupplyState(t, 2)
	ship.Card.Cargo = 0
	ship.Card.FuelCapacity = 12
	ship.Fuel = 1
	resolveShipFuel(&state)
	if ship.Fuel != 1 {
		t.Fatalf("停满三回合前不应补给：%d", ship.Fuel)
	}
	state.FleetSessions[FleetKey(ship)] = 3
	events := resolveShipFuel(&state)
	if ship.Fuel != 6 || !hasEvent(events, "fuel_refueled") {
		t.Fatalf("锚地应补充 5 点：fuel=%d events=%+v", ship.Fuel, events)
	}
	resolveShipFuel(&state)
	resolveShipFuel(&state)
	if ship.Fuel != 12 {
		t.Fatalf("补给不得超过船卡上限：%d", ship.Fuel)
	}
	ship.Fuel = 1
	ship.WindPoints = 2
	events = resolveShipFuel(&state)
	if ship.Fuel != 0 || hasEvent(events, "fuel_refueled") {
		t.Fatalf("在航应消耗且打断补给：fuel=%d events=%+v", ship.Fuel, events)
	}
	ship.WindPoints = 0
	ship.MoveCooldown = 3
	resolveShipFuel(&state)
	if ship.Fuel != 5 {
		t.Fatalf("整编移动锁不妨碍停船补给：%d", ship.Fuel)
	}
	ship.Fuel = 0
	state.SupplyBases = nil
	resolveShipFuel(&state)
	if ship.Fuel != 0 {
		t.Fatalf("普通机场不是带锚燃料基地：%d", ship.Fuel)
	}
	if base == nil {
		t.Fatal("测试基地不存在")
	}
}

func TestAnchoredFuelRunsThroughTurnPipeline(t *testing.T) {
	state, _, ship := resupplyState(t, 2)
	ship.Card.Cargo = 0
	ship.Card.FuelCapacity = 5
	ship.Fuel = 0
	events := ResolveOrders(&state, nil)
	if ship.Fuel != 5 || !hasEvent(events, "fuel_refueled") {
		t.Fatalf("完整回合应在第三个停留回合补给：fuel=%d events=%+v", ship.Fuel, events)
	}
}

func oilTransferState() (State, *Unit, *Unit, *Unit) {
	receiver := shipFuelTestUnit("receiver", "RECEIVERS")
	receiver.FleetName = "受油舰队"
	receiver.Card.FuelCapacity = 12
	receiver.Fuel = 1
	oilerA := shipFuelTestUnit("oiler-a", "OILERS-A")
	oilerA.Type = "TRS"
	oilerA.Card.OilCapacity = 20
	oilerA.Oil = 12
	oilerA.Card.FuelCapacity = 10
	oilerA.Fuel = 10
	oilerB := shipFuelTestUnit("oiler-b", "OILERS-B")
	oilerB.Type = "TRS"
	oilerB.Card.OilCapacity = 20
	oilerB.Oil = 9
	state := State{
		Units:         map[string]*Unit{receiver.ID: receiver, oilerA.ID: oilerA, oilerB.ID: oilerB},
		FleetSessions: map[string]int{"RECEIVERS": 3, "OILERS-A": 3, "OILERS-B": 3},
		FleetStays:    map[string]string{"RECEIVERS": "0202", "OILERS-A": "0202", "OILERS-B": "0202"},
	}
	return state, receiver, oilerA, oilerB
}

func TestEachOilerRefuelsOneLeastFueledShipInParallel(t *testing.T) {
	state, receiver, oilerA, oilerB := oilTransferState()
	second := shipFuelTestUnit("receiver-b", "RECEIVERS")
	second.Card.FuelCapacity = 12
	second.Fuel = 5
	unlimited := shipFuelTestUnit("receiver-c", "RECEIVERS")
	state.Units[second.ID] = second
	state.Units[unlimited.ID] = unlimited
	events := resolveShipFuel(&state)
	if receiver.Fuel != 6 || second.Fuel != 10 || oilerA.Oil != 7 || oilerB.Oil != 4 || !hasEvent(events, "fuel_transferred") {
		t.Fatalf("两艘油轮应分别为燃料最少的两艘船各补 5 点：receiver=%d second=%d oil=%d/%d events=%+v", receiver.Fuel, second.Fuel, oilerA.Oil, oilerB.Oil, events)
	}
	if countEvents(events, "fuel_transferred") != 2 {
		t.Fatalf("每艘油轮应各产生一条转运战报：%+v", events)
	}
	resolveShipFuel(&state)
	resolveShipFuel(&state)
	if receiver.Fuel != 12 || second.Fuel != 12 || oilerA.Oil != 1 || oilerB.Oil != 2 {
		t.Fatalf("后续回合应继续补最少者并受库存与上限约束：receiver=%d second=%d oil=%d/%d", receiver.Fuel, second.Fuel, oilerA.Oil, oilerB.Oil)
	}
	if unlimited.Fuel != 0 {
		t.Fatalf("不限燃料的船不应参与油轮补给：%d", unlimited.Fuel)
	}
	if events := resolveShipFuel(&state); hasEvent(events, "fuel_transferred") {
		t.Fatalf("没有待补舰船时不应产生战报：%+v", events)
	}
}

func TestOilersStackOnTheOnlyThirstyShip(t *testing.T) {
	state, receiver, oilerA, oilerB := oilTransferState()
	resolveShipFuel(&state)
	if receiver.Fuel != 11 || oilerA.Oil != 7 || oilerB.Oil != 4 {
		t.Fatalf("同格只有一艘待补船时两艘油轮应依次给它补给：receiver=%d oil=%d/%d", receiver.Fuel, oilerA.Oil, oilerB.Oil)
	}
}

func TestOilerAndReceiverMustBothBeStopped(t *testing.T) {
	state, receiver, oilerA, oilerB := oilTransferState()
	receiver.WindPoints = 1
	resolveShipFuel(&state)
	if receiver.Fuel != 0 || oilerA.Oil != 12 || oilerB.Oil != 9 {
		t.Fatalf("受油舰队在航时不应接受补给：receiver=%d oil=%d/%d", receiver.Fuel, oilerA.Oil, oilerB.Oil)
	}
	state, receiver, oilerA, oilerB = oilTransferState()
	oilerA.WindPoints = 1
	resolveShipFuel(&state)
	if receiver.Fuel != 6 || oilerA.Oil != 12 || oilerB.Oil != 4 {
		t.Fatalf("在航油轮不应供油，应由另一艘停船油轮供油：receiver=%d oil=%d/%d", receiver.Fuel, oilerA.Oil, oilerB.Oil)
	}
	delete(state.Units, oilerB.ID)
	receiver.Fuel = 1
	resolveShipFuel(&state)
	if receiver.Fuel != 1 || oilerA.Oil != 12 {
		t.Fatalf("唯一油轮在航时不应发生转运：receiver=%d oil=%d", receiver.Fuel, oilerA.Oil)
	}
}

func TestOilerCannotRefuelItselfAwayFromBase(t *testing.T) {
	_, _, oiler, _ := oilTransferState()
	oiler.Fuel = 0
	state := State{
		Units:         map[string]*Unit{oiler.ID: oiler},
		FleetSessions: map[string]int{"OILERS-A": 3},
		FleetStays:    map[string]string{"OILERS-A": "0202"},
	}
	resolveShipFuel(&state)
	if oiler.Fuel != 0 || oiler.Oil != 12 {
		t.Fatalf("油轮不能用转运库存凭空给自身加油：fuel=%d oil=%d", oiler.Fuel, oiler.Oil)
	}
}

func TestAnchoredBaseReloadsOilerStock(t *testing.T) {
	state, _, oiler := resupplyState(t, 3)
	oiler.Card.Cargo = 0
	oiler.Card.FuelCapacity = 10
	oiler.Fuel = 0
	oiler.Card.OilCapacity = 20
	oiler.Oil = 2
	events := resolveShipFuel(&state)
	if oiler.Fuel != 5 || oiler.Oil != 7 {
		t.Fatalf("锚地应同时补充油轮自身燃料和可转运库存：fuel=%d oil=%d", oiler.Fuel, oiler.Oil)
	}
	if !hasEvent(events, "fuel_refueled") || !hasEvent(events, "oiler_reloaded") {
		t.Fatalf("自身补给与装油应分别留下战报：%+v", events)
	}
}

func TestEnemyFuelAndOilAreMasked(t *testing.T) {
	ship := shipFuelTestUnit("enemy", "ENEMY")
	ship.Faction = "B"
	ship.Card.FuelCapacity = 20
	ship.Fuel = 0
	ship.Card.OilCapacity = 30
	ship.Oil = 9
	state := State{}
	masked := maskEnemyUnitForFog(state, *ship)
	if masked.Fuel != 0 || masked.Oil != 0 || masked.Card.FuelCapacity != 0 || masked.Card.OilCapacity != 0 {
		t.Fatalf("敌方后勤状态不应泄露：%+v", masked)
	}
	if EffectiveSpeedClass(ship) != "very_slow" {
		t.Fatal("脱敏不应改写引擎中的原始舰船")
	}
}
