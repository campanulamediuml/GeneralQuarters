package game

import "testing"

func TestManualCAPQueueLandsOnAvailableFleetCarrier(t *testing.T) {
	state := sandboxState(t)
	id := "b-cv-02-fighter-x1"
	originalID := "b-cv-02"
	setAircraftReady(&state, "cap", id)
	ApplyAirOrder(&state, Order{Type: "LAUNCH_CAP", AircraftID: id})
	AdvanceAviation(&state)

	plane := state.Aircraft[id]
	original := state.Units[originalID]
	original.Deck.Operation = "launch"
	state.Units["b-cv-03"].Card.HangarCapacity++
	aboardBefore := original.Card.Aircraft
	if err := ValidateAirOrder(state, "B", Order{Type: "RECOVER_AIR", AircraftID: id}); err != nil {
		t.Fatalf("原母舰正在起飞时仍应允许CAP进入舰队回收队列：%v", err)
	}
	ApplyAirOrder(&state, Order{Type: "RECOVER_AIR", AircraftID: id})
	if plane.Status != "recovery" || !plane.Returning || plane.CarrierID != originalID {
		t.Fatalf("进入队列时不应直接降落或改绑母舰：%+v", plane)
	}
	if original.Card.Aircraft != aboardBefore || original.Deck.Operation != "launch" {
		t.Fatal("进入等待队列不应改变原母舰的在舰机数或甲板作业")
	}
	view := VisibleAviation(state, "B")
	if len(view.LandingQueues) != 1 || len(view.LandingQueues[0].Aircraft) != 1 || view.LandingQueues[0].Aircraft[0].ID != id {
		t.Fatalf("等待降落的CAP应出现在舰队共享队列：%+v", view.LandingQueues)
	}

	AdvanceAviation(&state)
	if plane.CarrierID == originalID {
		t.Fatal("原母舰正在起飞时，飞机应分配给同舰队其他可用航母")
	}
	host := state.Units[plane.CarrierID]
	if host == nil || FleetKey(host) != FleetKey(original) {
		t.Fatalf("接收舰必须是原舰队的航母：%+v", host)
	}
	if plane.Status != "elevator" || plane.Returning {
		t.Fatalf("实际着舰后才应改绑接收舰并开始下降：%+v", plane)
	}
	if view := VisibleAviation(state, "B"); len(view.LandingQueues) != 0 {
		t.Fatalf("完成着舰后应离开等待降落队列：%+v", view.LandingQueues)
	}
}
