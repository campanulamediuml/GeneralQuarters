package game

import "testing"

func carrierLandingDoctrineState(faction string) (State, *Unit, *Unit) {
	original := &Unit{ID: "cv-1", FleetID: "fleet", Faction: faction, Type: "CV", Name: "原母舰", Coord: "0101", Card: ShipCard{HangarCapacity: 10}, Deck: &FlightDeck{Length: 1}}
	alternate := &Unit{ID: "cv-2", FleetID: "fleet", Faction: faction, Type: "CV", Name: "僚舰", Coord: "0101", Card: ShipCard{HangarCapacity: 10}, Deck: &FlightDeck{Length: 6}}
	state := State{
		Units: map[string]*Unit{original.ID: original, alternate.ID: alternate}, Aircraft: map[string]*AirUnit{},
		Doctrines: map[string]string{"A": DoctrineUS, "B": DoctrineJapan},
	}
	return state, original, alternate
}

func TestAmericanRecoveryPrefersOriginalCarrier(t *testing.T) {
	state, original, alternate := carrierLandingDoctrineState("A")
	plane := &AirUnit{AircraftState: AircraftState{ID: "us-cap", Faction: "A", Model: "F4F", Status: "recovery", Coord: original.Coord, Returning: true}, CarrierID: original.ID, OriginCarrierID: original.ID}
	state.Aircraft[plane.ID] = plane
	for seed := uint64(1); seed <= 32; seed++ {
		state.RNGState = seed
		if host := landingCarrier(&state, plane, original); host != original {
			t.Fatalf("原母舰可降时应直接返回原母舰：%+v", host)
		}
	}
	_ = alternate
}

func TestAmericanDiversionRandomizesAvailableCarriers(t *testing.T) {
	state, original, alternate := carrierLandingDoctrineState("A")
	third := &Unit{ID: "cv-3", FleetID: "fleet", Faction: "A", Type: "CV", Name: "僚舰三", Coord: original.Coord, Card: ShipCard{HangarCapacity: 10}, Deck: &FlightDeck{Length: 6}}
	state.Units[third.ID] = third
	original.Deck.Operation = "launch"
	plane := &AirUnit{AircraftState: AircraftState{ID: "us-divert", Faction: "A", Model: "F6F", Status: "recovery", Coord: original.Coord, Returning: true, MaxRange: 10, RemainingRange: 5}, CarrierID: original.ID, OriginCarrierID: original.ID}
	state.Aircraft[plane.ID] = plane
	selected := map[string]int{}
	for seed := uint64(1); seed <= 32; seed++ {
		state.RNGState = seed
		host := landingCarrier(&state, plane, original)
		if host == nil {
			t.Fatalf("种子 %d 应有可用接收舰", seed)
		}
		selected[host.ID]++
	}
	if selected[original.ID] != 0 || selected[alternate.ID] == 0 || selected[third.ID] == 0 {
		t.Fatalf("原母舰没空时，美军应随机选择其他可用航母：%+v", selected)
	}
}

func TestAmericanTemporaryLandingBlocksUseSameFleetCarrier(t *testing.T) {
	blocks := map[string]func(*State, *Unit){
		"甲板占用":  func(state *State, carrier *Unit) { carrier.Deck.Length = 0 },
		"正在放飞":  func(state *State, carrier *Unit) { carrier.Deck.Operation = "launch" },
		"升降机节奏": func(state *State, carrier *Unit) { carrier.Deck.LoweringCompleted = true },
		"机库容量": func(state *State, carrier *Unit) {
			carrier.Card.HangarCapacity = 1
			state.Aircraft["aboard"] = &AirUnit{AircraftState: AircraftState{ID: "aboard", Faction: "A", Status: "hangar"}, CarrierID: carrier.ID}
		},
	}
	for name, block := range blocks {
		t.Run(name, func(t *testing.T) {
			state, original, alternate := carrierLandingDoctrineState("A")
			block(&state, original)
			plane := &AirUnit{AircraftState: AircraftState{ID: "us-temporary", Faction: "A", Model: "F6F", Status: "recovery", Coord: original.Coord, Returning: true}, CarrierID: original.ID, OriginCarrierID: original.ID, OriginFleetID: original.FleetID}
			state.Aircraft[plane.ID] = plane
			if host := landingCarrier(&state, plane, original); host != alternate {
				t.Fatalf("美军原母舰暂时不能降落时应使用同舰队其他航母：%+v", host)
			}
		})
	}
}

func TestAmericanRecoveryNeverUsesSeaplaneCruiser(t *testing.T) {
	state, original, alternate := carrierLandingDoctrineState("A")
	cruiser := &Unit{ID: "ca-1", FleetID: "fleet", Faction: "A", Type: "CA", Name: "重巡", Coord: original.Coord, Card: ShipCard{HangarCapacity: 100}, Deck: &FlightDeck{Length: 100}}
	state.Units[cruiser.ID] = cruiser
	original.Deck.Operation = "launch"
	plane := &AirUnit{AircraftState: AircraftState{ID: "us-sbd", Faction: "A", Model: "SBD", Kind: "dive_bomber", Status: "recovery", Coord: original.Coord, Returning: true, MaxRange: 10, RemainingRange: 5}, CarrierID: original.ID, OriginCarrierID: original.ID, OriginFleetID: original.FleetID}
	state.Aircraft[plane.ID] = plane

	if CanLandAircraft(state, cruiser) {
		t.Fatal("带水上飞机设施的重巡不能接收舰载机")
	}
	advanceAircraftReturn(&state, plane)
	if state.Aircraft[plane.ID] == nil || plane.CarrierID != alternate.ID {
		t.Fatalf("SBD 应备降同舰队航母，实际接收舰为 %s", plane.CarrierID)
	}
	if cruiser.Card.Aircraft != 0 {
		t.Fatalf("SBD 不应计入重巡在舰机数：%d", cruiser.Card.Aircraft)
	}
}

func TestRecoveryDoesNotDivertToAnotherFleetWhenOriginalIsBusy(t *testing.T) {
	state, original, alternate := carrierLandingDoctrineState("A")
	alternate.FleetID = "other-fleet"
	original.Deck.Operation = "launch"
	plane := &AirUnit{AircraftState: AircraftState{ID: "us-home", Faction: "A", Model: "F6F", Status: "recovery", Coord: original.Coord, Returning: true, MaxRange: 10, RemainingRange: 5}, CarrierID: original.ID, OriginCarrierID: original.ID, OriginFleetID: original.FleetID}
	state.Aircraft[plane.ID] = plane

	events := advanceAircraftReturn(&state, plane)
	if plane.CarrierID != original.ID || alternate.Card.Aircraft != 0 {
		t.Fatalf("原母舰暂时不能接收时仍应等待本舰队，不能直接改绑其他舰队航母：%+v", plane)
	}
	if !hasEvent(events, "air_landing_blocked") {
		t.Fatalf("应报告原母舰正在放飞，实际事件：%+v", events)
	}
}

func TestLostCarrierWaitsForOperationalFleetMateBeforeCrossFleetDiversion(t *testing.T) {
	for _, faction := range []string{"A", "B"} {
		t.Run(faction, func(t *testing.T) {
			state, original, alternate := carrierLandingDoctrineState(faction)
			other := &Unit{ID: "cv-other", FleetID: "other-fleet", Faction: faction, Type: "CV", Name: "其他舰队航母", Coord: original.Coord, Card: ShipCard{HangarCapacity: 10}, Deck: &FlightDeck{Length: 6}}
			state.Units[other.ID] = other
			EnsureDamage(original).Disabled = true
			alternate.Deck.Operation = "launch"
			plane := &AirUnit{AircraftState: AircraftState{ID: "wait-" + faction, Faction: faction, Model: "F6F", Status: "recovery", Coord: original.Coord, Returning: true, MaxRange: 10, RemainingRange: 5}, CarrierID: original.ID, OriginCarrierID: original.ID, OriginFleetID: original.FleetID}
			state.Aircraft[plane.ID] = plane

			advanceAircraftReturn(&state, plane)
			if plane.CarrierID != original.ID || other.Card.Aircraft != 0 {
				t.Fatalf("原舰队仍有可作业航母时应在该舰队等待且不改绑母舰，不能跨舰队备降：%+v", plane)
			}
		})
	}
}

func TestLostCarrierUsesOtherFleetOnlyWhenOriginalFleetCannotOperate(t *testing.T) {
	for _, faction := range []string{"A", "B"} {
		t.Run(faction, func(t *testing.T) {
			state, original, alternate := carrierLandingDoctrineState(faction)
			other := &Unit{ID: "cv-other", FleetID: "other-fleet", Faction: faction, Type: "CV", Name: "其他舰队航母", Coord: original.Coord, Card: ShipCard{HangarCapacity: 10}, Deck: &FlightDeck{Length: 6}}
			state.Units[other.ID] = other
			EnsureDamage(original).Disabled = true
			EnsureDamage(alternate).DeckDestroyed = true
			plane := &AirUnit{AircraftState: AircraftState{ID: "divert-" + faction, Faction: faction, Model: "F6F", Status: "recovery", Coord: original.Coord, Returning: true, MaxRange: 10, RemainingRange: 5}, CarrierID: original.ID, OriginCarrierID: original.ID, OriginFleetID: original.FleetID}
			if faction == "B" {
				plane.RemainingRange = 0
			}
			state.Aircraft[plane.ID] = plane

			advanceAircraftReturn(&state, plane)
			if plane.CarrierID != other.ID || other.Card.Aircraft != 1 {
				t.Fatalf("原舰队航母均失去航空能力后才应备降其他舰队：%+v", plane)
			}
		})
	}
}

func TestLaunchAfterReorganizationUsesCarrierCurrentFleet(t *testing.T) {
	state, original, alternate := carrierLandingDoctrineState("A")
	alternate.FleetID = "new-fleet"
	plane := &AirUnit{AircraftState: AircraftState{ID: "us-reorganized", Faction: "A", Model: "F6F", Status: "ready", TaskID: "cap", TaskKind: "cap"}, CarrierID: original.ID}
	state.Aircraft[plane.ID] = plane
	ApplyImmediateOrganization(&state, Order{Type: "MERGE_FLEET", UnitID: original.ID, TargetUnitID: alternate.ID})

	launchAirTask(&state, []*AirUnit{plane})
	if plane.OriginCarrierID != original.ID || plane.OriginFleetID != "new-fleet" {
		t.Fatalf("整编后出击应记录实际母舰及其当前舰队：%+v", plane)
	}
}

func TestCarrierRecoveryCapabilitiesFollowDoctrineInsteadOfFaction(t *testing.T) {
	state, original, alternate := carrierLandingDoctrineState("B")
	state.Doctrines["B"] = DoctrineUS
	original.Deck.Operation = "launch"
	plane := &AirUnit{AircraftState: AircraftState{ID: "swapped-us", Faction: "B", Model: "F6F", Status: "recovery", Coord: original.Coord, Returning: true, MaxRange: 10, RemainingRange: 5}, CarrierID: original.ID, OriginCarrierID: original.ID, OriginFleetID: original.FleetID}
	state.Aircraft[plane.ID] = plane
	if host := landingCarrier(&state, plane, original); host != alternate {
		t.Fatalf("B 阵营配置美军 doctrine 后应能换同舰队航母：%+v", host)
	}
	original.Deck.Operation = "recover"
	alternate.Deck.Operation = "launch"
	plane.Fuel.Reserve = -1
	if host := emergencyLandingCarrier(&state, plane, original); host != alternate {
		t.Fatalf("B 阵营配置美军 doctrine 后应能紧急备降同舰队航母：%+v", host)
	}

	state, original, alternate = carrierLandingDoctrineState("A")
	state.Doctrines["A"] = DoctrineJapan
	EnsureDamage(original).Disabled = true
	plane = &AirUnit{AircraftState: AircraftState{ID: "swapped-japan", Faction: "A", Model: "D3A1", Status: "recovery", Coord: original.Coord, Returning: true, Damaged: true, MaxRange: 10, RemainingRange: 0}, CarrierID: original.ID, OriginCarrierID: original.ID, OriginFleetID: original.FleetID}
	state.Aircraft[plane.ID] = plane
	events := advanceAircraftReturn(&state, plane)
	if state.Aircraft[plane.ID] != nil || !hasEvent(events, "damaged_diversion_crash") {
		t.Fatalf("A 阵营配置日军 doctrine 后受损异舰着舰应坠毁：%+v", events)
	}

	state, original, alternate = carrierLandingDoctrineState("C")
	delete(state.Doctrines, "A")
	delete(state.Doctrines, "B")
	original.Deck.Operation = "launch"
	plane = &AirUnit{AircraftState: AircraftState{ID: "neutral", Faction: "C", Status: "recovery", Coord: original.Coord, Returning: true}, CarrierID: original.ID, OriginCarrierID: original.ID}
	state.Aircraft[plane.ID] = plane
	if host := landingCarrier(&state, plane, original); host != nil {
		t.Fatalf("未配置 doctrine 的第三方不应自动获得美军换舰能力：%+v", host)
	}
	_ = alternate
}

func TestJapaneseRecoveryStillPrefersOriginalCarrier(t *testing.T) {
	state, original, alternate := carrierLandingDoctrineState("B")
	plane := &AirUnit{AircraftState: AircraftState{ID: "jp-cap", Faction: "B", Model: "A6M2", Status: "recovery", Coord: original.Coord, Returning: true}, CarrierID: original.ID, OriginCarrierID: original.ID}
	state.Aircraft[plane.ID] = plane
	if host := landingCarrier(&state, plane, original); host != original {
		t.Fatalf("日军原母舰可降时不应改降僚舰：got=%v want=%v", host, original)
	}
	_ = alternate
}

func TestJapaneseTemporaryLandingBlockWaitsForOriginalCarrier(t *testing.T) {
	state, original, alternate := carrierLandingDoctrineState("B")
	original.Deck.Operation = "launch"
	plane := &AirUnit{AircraftState: AircraftState{ID: "jp-wait", Faction: "B", Model: "A6M2", Status: "recovery", Coord: original.Coord, Returning: true, MaxRange: 10, RemainingRange: 5, Fuel: Fuel{Internal: 5, Reserve: ReserveRange}}, CarrierID: original.ID, OriginCarrierID: original.ID, OriginFleetID: original.FleetID}
	state.Aircraft[plane.ID] = plane

	advanceAircraftReturn(&state, plane)
	if plane.CarrierID != original.ID || alternate.Card.Aircraft != 0 || !plane.Returning {
		t.Fatalf("日军原母舰只是暂时不能降落时，主油未耗尽应原地等待：%+v", plane)
	}

	plane.Fuel.Internal = 0
	plane.RemainingRange = 0
	advanceAircraftReturn(&state, plane)
	if state.Aircraft[plane.ID] == nil || plane.CarrierID != alternate.ID {
		t.Fatalf("主油耗尽后，原母舰仍忙时应允许备降同舰队僚舰：%+v", plane)
	}
}

func TestJapaneseDamagedAircraftCrashesOnAlternateCarrier(t *testing.T) {
	state, original, alternate := carrierLandingDoctrineState("B")
	EnsureDamage(original).Disabled = true
	plane := &AirUnit{AircraftState: AircraftState{ID: "jp-damaged", Faction: "B", Model: "D3A1", Status: "recovery", Coord: original.Coord, Returning: true, Damaged: true, MaxRange: 10, RemainingRange: 0}, CarrierID: original.ID, OriginCarrierID: original.ID, OriginFleetID: original.FleetID}
	state.Aircraft[plane.ID] = plane

	events := advanceAircraftReturn(&state, plane)
	if state.Aircraft[plane.ID] != nil {
		t.Fatal("日军受损飞机在非出击母舰着舰时应坠毁")
	}
	if !hasEvent(events, "damaged_diversion_crash") {
		t.Fatalf("应生成受损备降坠毁战报：%+v", events)
	}
	if alternate.Card.Aircraft != 0 {
		t.Fatalf("坠毁飞机不应计入接收舰机库：%d", alternate.Card.Aircraft)
	}
}

func TestJapaneseDamagedAircraftCanLandOnOriginalCarrier(t *testing.T) {
	state, original, _ := carrierLandingDoctrineState("B")
	plane := &AirUnit{AircraftState: AircraftState{ID: "jp-home", Faction: "B", Model: "D3A1", Status: "recovery", Coord: original.Coord, Returning: true, Damaged: true, MaxRange: 10, RemainingRange: 5}, CarrierID: original.ID, OriginCarrierID: original.ID}
	state.Aircraft[plane.ID] = plane

	advanceAircraftReturn(&state, plane)
	if state.Aircraft[plane.ID] == nil || plane.CarrierID != original.ID {
		t.Fatal("日军受损飞机返回原母舰不应触发异舰坠毁")
	}
}

func TestJapaneseDamagedLegacyReturnKeepsOriginBeforeDiversion(t *testing.T) {
	state, original, _ := carrierLandingDoctrineState("B")
	plane := &AirUnit{AircraftState: AircraftState{ID: "jp-legacy", Faction: "B", Model: "B5N2", Status: "recovery", Coord: original.Coord, Returning: true, Damaged: true, MaxRange: 10, RemainingRange: 0}, CarrierID: original.ID, OriginFleetID: original.FleetID}
	state.Aircraft[plane.ID] = plane
	delete(state.Units, original.ID)

	events := advanceAircraftReturn(&state, plane)
	if state.Aircraft[plane.ID] != nil || !hasEvent(events, "damaged_diversion_crash") {
		t.Fatalf("旧存档也应在备降改绑前保留原母舰并判异舰坠毁：%+v", events)
	}
}

func TestJapaneseUndamagedAircraftCanUseAlternateCarrier(t *testing.T) {
	state, original, alternate := carrierLandingDoctrineState("B")
	EnsureDamage(original).Disabled = true
	plane := &AirUnit{AircraftState: AircraftState{ID: "jp-undamaged", Faction: "B", Model: "D3A1", Status: "recovery", Coord: original.Coord, Returning: true, MaxRange: 10, RemainingRange: 0}, CarrierID: original.ID, OriginCarrierID: original.ID, OriginFleetID: original.FleetID}
	state.Aircraft[plane.ID] = plane

	advanceAircraftReturn(&state, plane)
	if state.Aircraft[plane.ID] == nil || plane.CarrierID != alternate.ID {
		t.Fatal("日军未受损飞机在主油耗尽后应可备降僚舰")
	}
}

func TestJapaneseLostCarrierWaitsForZeroMainFuelThenUsesFreeFleetMate(t *testing.T) {
	state, original, busy := carrierLandingDoctrineState("B")
	free := &Unit{ID: "cv-3", FleetID: "fleet", Faction: "B", Type: "CV", Name: "空闲僚舰", Coord: original.Coord, Card: ShipCard{HangarCapacity: 10}, Deck: &FlightDeck{Length: 6}}
	state.Units[free.ID] = free
	delete(state.Units, original.ID)
	busy.Deck.Operation = "launch"
	plane := &AirUnit{
		AircraftState: AircraftState{
			ID: "jp-shared-queue", Faction: "B", Model: "D3A1", Status: "recovery", Coord: original.Coord,
			Returning: true, MaxRange: 10, RemainingRange: 2, Fuel: Fuel{Internal: 2, Reserve: ReserveRange},
		},
		CarrierID: original.ID, OriginCarrierID: original.ID, OriginFleetID: original.FleetID,
	}
	state.Aircraft[plane.ID] = plane

	events := advanceAircraftReturn(&state, plane)
	if state.Aircraft[plane.ID] == nil || plane.CarrierID != original.ID || free.Card.Aircraft != 0 {
		t.Fatalf("主油未耗尽时应保留原母舰并在舰队队列等待：%+v", plane)
	}
	if !hasEvent(events, "air_landing_blocked") {
		t.Fatalf("主油未耗尽时不应提前备降：%+v", events)
	}

	plane.Fuel.Internal = 0
	plane.RemainingRange = 0
	advanceAircraftReturn(&state, plane)
	if state.Aircraft[plane.ID] == nil || plane.CarrierID != free.ID || free.Card.Aircraft != 1 {
		t.Fatalf("主油耗尽后应改由当前空闲的僚舰接收，而非困在繁忙僚舰：%+v", plane)
	}
	if plane.Fuel.Reserve != ReserveRange {
		t.Fatalf("正常备降不应要求先烧备用油：%+v", plane.Fuel)
	}
}

func TestJapaneseZeroFuelDiversionRandomizesAvailableCarriers(t *testing.T) {
	selected := map[string]int{}
	for seed := uint64(1); seed <= 32; seed++ {
		state, original, _ := carrierLandingDoctrineState("B")
		third := &Unit{ID: "cv-3", FleetID: "fleet", Faction: "B", Type: "CV", Name: "僚舰三", Coord: original.Coord, Card: ShipCard{HangarCapacity: 10}, Deck: &FlightDeck{Length: 6}}
		state.Units[third.ID] = third
		EnsureDamage(original).Disabled = true
		state.RNGState = seed
		plane := &AirUnit{
			AircraftState: AircraftState{
				ID: "jp-random", Faction: "B", Model: "D3A1", Status: "recovery", Coord: original.Coord,
				Returning: true, MaxRange: 10, Fuel: Fuel{Reserve: ReserveRange},
			},
			CarrierID: original.ID, OriginCarrierID: original.ID, OriginFleetID: original.FleetID,
		}
		state.Aircraft[plane.ID] = plane
		advanceAircraftReturn(&state, plane)
		if state.Aircraft[plane.ID] == nil {
			t.Fatalf("种子 %d 的完好飞机应成功备降", seed)
		}
		selected[plane.CarrierID]++
	}
	if selected["cv-2"] == 0 || selected["cv-3"] == 0 {
		t.Fatalf("同队列的可用航母应随机接收，实际分布：%+v", selected)
	}
}

func TestJapaneseDamagedAircraftCanLandAtAirfieldWithMainFuel(t *testing.T) {
	state, original, _ := carrierLandingDoctrineState("B")
	airfield := &Airfield{ID: "af-japan", Faction: "B", Name: "日军机场", Type: AirfieldMedium, Coord: original.Coord, Runways: 1, Strength: 6, MaxStrength: 6}
	state.Airfields = map[string]*Airfield{airfield.ID: airfield}
	plane := &AirUnit{
		AircraftState: AircraftState{
			ID: "jp-airfield", Faction: "B", Model: "D3A1", Kind: "dive_bomber", Status: "transfer", TaskKind: "transfer",
			Coord: airfield.Coord, TargetCoord: airfield.Coord, Damaged: true, MaxRange: 10, RemainingRange: 5,
			Fuel: Fuel{Internal: 5, Reserve: ReserveRange},
		},
		CarrierID: original.ID, OriginCarrierID: original.ID, OriginFleetID: original.FleetID, Launched: true,
	}
	state.Aircraft[plane.ID] = plane

	events := advanceTransfer(&state, plane)
	landed := state.GroundAir[plane.ID]
	if landed == nil || landed.AirfieldID != airfield.ID || !landed.Damaged {
		t.Fatalf("日军受损飞机有主油时也应能直接降落机场并保留损伤：%+v，事件：%+v", landed, events)
	}
	if hasEvent(events, "damaged_diversion_crash") {
		t.Fatalf("机场着陆不应触发航母异舰坠毁：%+v", events)
	}
}

func TestLaunchRecordsSortieCarrier(t *testing.T) {
	state, original, _ := carrierLandingDoctrineState("B")
	plane := &AirUnit{AircraftState: AircraftState{ID: "jp-launch", Faction: "B", Model: "A6M2", Status: "ready", TaskID: "cap", TaskKind: "cap"}, CarrierID: original.ID}
	state.Aircraft[plane.ID] = plane
	launchAirTask(&state, []*AirUnit{plane})
	if plane.OriginCarrierID != original.ID || plane.OriginFleetID != original.FleetID {
		t.Fatalf("放飞时应记录本次出击母舰与舰队：%+v", plane)
	}
}
