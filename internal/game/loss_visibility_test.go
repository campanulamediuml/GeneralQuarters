package game

import "testing"

// TestEnemyAircraftLossesHiddenUntilEnd 对局进行中，敌方飞机损失不下发：
// 沉船是公开事件，但飞机损失（随舰沉没、机库被炸、燃油耗尽）对方看不见，
// 累计台账会暴露其剩余航空力量。终局后才公开。
func TestEnemyAircraftLossesHiddenUntilEnd(t *testing.T) {
	state := sandboxState(t)
	ship := state.Units["a2-cv-01"]
	RecordShipLoss(&state, ship)
	ledger := ledgerFor(&state, "A")
	ledger.Aircraft = append(ledger.Aircraft, AircraftLoss{Model: "F6F 地狱猫", Kind: "fighter", Count: 3})
	ledger.AircraftTotal = 3

	// 日军视角：经 BDA 确认的敌方沉船可见，但仍看不到真实敌方飞机损失。
	confirmEnemyShipLoss(&state, "B", ship.ID)
	view := VisibleLosses(state, "B")
	if len(view["A"].Ships) != 1 {
		t.Fatalf("经确认的敌方沉船应当下发：%+v", view["A"])
	}
	if len(view["A"].Aircraft) != 0 || view["A"].AircraftTotal != 0 {
		t.Fatalf("对局未结束时不应下发敌方飞机损失：%+v", view["A"])
	}
	// 美军视角：自己的飞机损失照常可见。
	own := VisibleLosses(state, "A")
	if len(own["A"].Aircraft) != 1 || own["A"].AircraftTotal != 3 {
		t.Fatalf("己方损失应完整下发：%+v", own["A"])
	}

	// 终局：公开双方。
	state.Outcome = &GameOutcome{Reason: "test"}
	final := VisibleLosses(state, "B")
	if len(final["A"].Aircraft) != 1 || final["A"].AircraftTotal != 3 {
		t.Fatalf("终局后应公开敌方飞机损失：%+v", final["A"])
	}
}

// TestEnemyLossNamesRevealedAfterEnd 敌方的舰名属于身份迷雾：对局中经确认的敌方沉船、
// 瘫痪航母只给舰种；终局结算页要能直接对出"对方损失的是哪几艘"，对局结束后才公开真实舰名。
func TestEnemyLossNamesRevealedAfterEnd(t *testing.T) {
	state := sandboxState(t)
	ship := state.Units["a2-cv-01"]
	if ship.Name == "" || ship.Type == "" || ship.Name == ship.Type {
		t.Fatalf("测试用的舰船要有不同于舰种的舰名：%+v", ship)
	}
	RecordShipLoss(&state, ship)
	RecordCrippledCarrier(&state, ship, "飞行甲板摧毁")
	confirmEnemyShipLoss(&state, "B", ship.ID)
	confirmEnemyCarrierCrippled(&state, "B", ship.ID)

	during := VisibleLosses(state, "B")["A"]
	if len(during.Ships) != 1 || len(during.Crippled) != 1 {
		t.Fatalf("经 BDA 确认的敌方沉船 / 瘫痪航母应当下发：%+v", during)
	}
	if during.Ships[0].Name != ship.Type || during.Crippled[0].Name != ship.Type {
		t.Fatalf("对局中敌方沉船 / 瘫痪航母只应给舰种：%+v", during)
	}

	state.Outcome = &GameOutcome{Reason: "test"}
	final := VisibleLosses(state, "B")["A"]
	if final.Ships[0].Name != ship.Name || final.Crippled[0].Name != ship.Name {
		t.Fatalf("终局后应公开敌方沉船 / 瘫痪航母的真实舰名：%+v", final)
	}
	if ledger := state.Losses["A"]; ledger.Ships[0].Name != ship.Name || ledger.Crippled[0].Name != ship.Name {
		t.Fatal("公开只作用于下发副本，不应改写台账本身")
	}
}
