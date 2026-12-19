package game

import (
	"fmt"
	"strings"
	"testing"
)

// 空袭后飞行员报沉一艘实际浮着的舰：对局中的战果分立即按舰种计分、敌损台账列出它；
// 补充侦察核实不实只改情报（舰重新出现、台账移除），计分板上那一笔不扣回。
func TestClaimedSinkScoresImmediatelyAndVerificationKeepsScore(t *testing.T) {
	state := sandboxState(t)
	state.Doctrines = map[string]string{"A": "us", "B": "japan"}
	fleetID, target, members := enemyFleetAround(&state, t, "b-ca-01")
	shipVP := float64(ShipVictoryPoints(target.Type, target.Card))

	state.Turn = 10
	raiseContactToMax(&state, "A", fleetID, members)
	contact := state.Contacts["A"][fleetID]
	syncSunkClaimsToContact(state, "A", contact, members)
	if len(contact.ShipClaims) != 0 || ReportedVictoryPoints(state, "A")["A"] != 0 {
		t.Fatalf("没有声称时不该计分：%v claims=%v", ReportedVictoryPoints(state, "A"), contact.ShipClaims)
	}

	registerSunkClaim(&state, "A", *target)
	syncSunkClaimsToContact(state, "A", contact, members)
	if contact.ShipClaims[target.ID] == nil || !contact.ShipClaims[target.ID].Sunk {
		t.Fatalf("档案里的击沉声称应挂到接触上：%+v", contact.ShipClaims)
	}
	if got := ReportedVictoryPoints(state, "A")["A"]; got != shipVP {
		t.Fatalf("报沉即应按舰种计分：got=%.2f want=%.2f", got, shipVP)
	}
	foundLine := false
	for _, line := range ReportedScoreBreakdown(state, "A")["A"] {
		if line.ShipID == target.ID {
			foundLine = true
			if strings.Contains(line.Text, "未核实") || strings.Contains(line.Text, "声称") {
				t.Fatalf("得分明细不该标注未核实：%+v", line)
			}
		}
	}
	if !foundLine {
		t.Fatal("得分明细应列出这艘被报沉的敌舰")
	}
	losses := VisibleLosses(state, "A")["B"]
	if len(losses.Ships) != 1 || losses.Ships[0].ID != target.ID || losses.ShipTotal != 1 {
		t.Fatalf("敌方损失台账应列出被报沉的舰：%+v", losses.Ships)
	}

	// 连续观测直到核实：舰还浮着 → 从台账消失、战报写明击沉不实，但分数不扣。
	corrected := ""
	for step := 1; step <= 60 && corrected == ""; step++ {
		state.Turn = 10 + step
		for _, event := range verifyShipClaims(&state, "A", contact, members) {
			if event.Type == "bda_claim_corrected" {
				corrected = event.Text
			}
		}
	}
	if corrected == "" || !strings.Contains(corrected, "击沉不实") || strings.Contains(corrected, "扣除") {
		t.Fatalf("虚报击沉被核实时应发出更正战报，且不再提扣分：%q", corrected)
	}
	if got := ReportedVictoryPoints(state, "A")["A"]; got != shipVP {
		t.Fatalf("核实不实不改计分板：got=%.2f want=%.2f", got, shipVP)
	}
	if losses := VisibleLosses(state, "A")["B"]; len(losses.Ships) != 0 {
		t.Fatalf("核实不实后台账不该再列这艘舰：%+v", losses.Ships)
	}
	if len(claimedSunkShipIDs(state, "A")) != 0 {
		t.Fatalf("档案应清空：%v", state.ClaimedSinks)
	}
	// 同一艘船再被报沉一次：计分板再记一笔（沉两次），终局才按真实台账算。
	registerSunkClaim(&state, "A", *target)
	if got := ReportedVictoryPoints(state, "A")["A"]; got != 2*shipVP {
		t.Fatalf("再次报沉应再计一笔：got=%.2f want=%.2f", got, 2*shipVP)
	}
	state.Outcome = &GameOutcome{}
	if final := FinalVictoryPoints(state)["A"]; final >= 2*shipVP {
		t.Fatalf("终局按真实台账结算，虚报归零：final=%.2f", final)
	}
	for _, line := range FinalScoreBreakdown(state)["A"] {
		if line.Kind == "ship" || line.Kind == "crippled" {
			t.Fatalf("终局明细不应残留战报流水：%+v", line)
		}
	}
}

// 飞行员报"航母甲板摧毁／瘫痪"：参考分按机库一半累计；核实不实不扣回，核实属实也不重复计。
func TestClaimedCrippledCarrierScoresHalfHangar(t *testing.T) {
	state := sandboxState(t)
	state.Doctrines = map[string]string{"A": "us", "B": "japan"}
	cv := state.Units["b-cv-01"]
	fleetID, _, members := enemyFleetAround(&state, t, cv.ID)
	half := CrippledCarrierVictoryPoints(cv.Card)
	state.Turn = 10
	raiseContactToMax(&state, "A", fleetID, members)
	contact := state.Contacts["A"][fleetID]
	contact.ShipClaims = map[string]*ShipClaimState{cv.ID: {Crippled: true, Tags: []string{"deck_destroyed"}, Hits: 2, Turn: state.Turn}}
	registerCrippledClaim(&state, "A", *cv)
	if got := ReportedVictoryPoints(state, "A")["A"]; got != half {
		t.Fatalf("报瘫即按机库一半计分：got=%.2f want=%.2f", got, half)
	}
	// 敌舰卡画上甲板摧毁，但只是投影，不碰真实舰船。
	found := false
	for _, unit := range applyShipClaimsToUnits(state, contact, members) {
		if unit.ID != cv.ID {
			continue
		}
		found = true
		if unit.Damage == nil || !unit.Damage.DeckDestroyed {
			t.Fatalf("被报瘫的航母投影应画甲板摧毁：%+v", unit.Damage)
		}
	}
	if !found {
		t.Fatal("被报瘫的航母应留在投影里")
	}
	if cv.Damage != nil && cv.Damage.DeckDestroyed {
		t.Fatal("声称写穿了真实舰船")
	}
	// 甲板完好：核实后情报撤回、分数不动。
	corrected := ""
	for step := 1; step <= 60 && corrected == ""; step++ {
		state.Turn = 10 + step
		for _, event := range verifyShipClaims(&state, "A", contact, members) {
			if event.Type == "bda_claim_corrected" {
				corrected = event.Text
			}
		}
	}
	if !strings.Contains(corrected, "瘫痪不实") {
		t.Fatalf("应发出瘫痪不实的更正：%q", corrected)
	}
	if contact.ShipClaims[cv.ID] != nil || cv.Damage != nil && cv.Damage.DeckDestroyed {
		t.Fatalf("核实后声称应撤回且不得写穿真实损伤：claims=%+v damage=%+v", contact.ShipClaims, cv.Damage)
	}
	if got := ReportedVictoryPoints(state, "A")["A"]; got != half {
		t.Fatalf("核实不实不改计分板：got=%.2f want=%.2f", got, half)
	}
	// 真的瘫痪了：核实确认进真实台账，仍只计一笔。
	EnsureDamage(cv).DeckDestroyed = true
	AwardCrippledCarriers(&state)
	registerCrippledClaim(&state, "A", *cv)
	state.Turn = 80
	raiseContactToMax(&state, "A", fleetID, fleetMembers(&state, fleetID))
	contact = state.Contacts["A"][fleetID]
	contact.ShipClaims = map[string]*ShipClaimState{cv.ID: {Crippled: true, Tags: []string{"deck_destroyed"}, Turn: state.Turn}}
	for step := 1; step <= 60 && contact.ShipClaims[cv.ID] != nil; step++ {
		state.Turn = 80 + step
		verifyShipClaims(&state, "A", contact, fleetMembers(&state, fleetID))
	}
	if !isEnemyCarrierCrippledConfirmed(state, "A", cv.ID) {
		t.Fatal("真瘫的航母核实后应确认")
	}
	if got := ReportedVictoryPoints(state, "A")["A"]; got != 2*half {
		t.Fatalf("确认瘫痪不重复计：got=%.2f want=%.2f", got, 2*half)
	}
}

// 真沉了并被报沉：对局中先按声称计分；核实确认后转真实台账，分数不变、不重复计。
func TestClaimedSinkConfirmedKeepsScoreWithoutDoubleCounting(t *testing.T) {
	state := sandboxState(t)
	state.Doctrines = map[string]string{"A": "us", "B": "japan"}
	target := state.Units["b-ca-01"]
	shipVP := float64(ShipVictoryPoints(target.Type, target.Card))
	state.Turn = 10
	registerSunkClaim(&state, "A", *target)
	RecordShipLoss(&state, target)
	if got := ReportedVictoryPoints(state, "A")["A"]; got != shipVP {
		t.Fatalf("真沉并报沉应对局中计分：got=%.2f want=%.2f", got, shipVP)
	}
	confirmEnemyShipLoss(&state, "A", target.ID)
	if got := ReportedVictoryPoints(state, "A")["A"]; got != shipVP {
		t.Fatalf("确认后应只计一次：got=%.2f want=%.2f", got, shipVP)
	}
	if len(claimedSunkShipIDs(state, "A")) != 0 {
		t.Fatalf("确认后档案里的声称应移除：%v", state.ClaimedSinks)
	}
	losses := VisibleLosses(state, "A")["B"]
	if len(losses.Ships) != 1 || losses.Ships[0].ID != target.ID {
		t.Fatalf("确认后台账应恰好一条：%+v", losses.Ships)
	}
}

// 接触丢失（情报过期删除 contact）不等于核实：声称留在档案里继续计分；
// 重新探测到该舰队时声称自动挂回新接触，舰继续被隐藏，直到核实。
func TestClaimedSinkSurvivesContactLossAndResyncsOnRedetect(t *testing.T) {
	state := sandboxState(t)
	state.Doctrines = map[string]string{"A": "us", "B": "japan"}
	fleetID, target, members := enemyFleetAround(&state, t, "b-ca-01")
	shipVP := float64(ShipVictoryPoints(target.Type, target.Card))
	state.Turn = 10
	raiseContactToMax(&state, "A", fleetID, members)
	registerSunkClaim(&state, "A", *target)
	syncSunkClaimsToContact(state, "A", state.Contacts["A"][fleetID], members)

	// 情报耗尽：contact 被整个删掉。
	delete(state.Contacts["A"], fleetID)
	if got := ReportedVictoryPoints(state, "A")["A"]; got != shipVP {
		t.Fatalf("接触丢失不该扣分（还没核实）：got=%.2f want=%.2f", got, shipVP)
	}

	// 重新探测：新接触没有声称表，刷新成员时从档案挂回。
	// 把声称的生成回合对齐到本回合，核实骰从下一回合才开始（生成声称的回合不掷）。
	state.Turn = 15
	raiseContactToMax(&state, "A", fleetID, members)
	state.ClaimedSinks["A"][target.ID].Turn = state.Turn
	contact := state.Contacts["A"][fleetID]
	if contact.ShipClaims != nil && len(contact.ShipClaims) != 0 {
		t.Fatalf("前提：重建的接触不该带旧声称：%v", contact.ShipClaims)
	}
	refreshContactMembers(&state)
	if contact.ShipClaims[target.ID] == nil {
		t.Fatalf("重新探测后声称应挂回接触：%+v", contact.ShipClaims)
	}
	for _, unit := range applyShipClaimsToUnits(state, contact, members) {
		if unit.ID == target.ID {
			t.Fatal("核实前被报沉的舰不该重新出现在投影里")
		}
	}

	// 再挨一次空袭：同一艘船不会被重复报沉。
	report := &AirCombatReport{ID: "r2", AttackerFaction: "A", DefenderFaction: "B"}
	applyStrikeShipClaims(&state, report, fleetID, members)
	if report.ClaimedSunk != 0 {
		t.Fatalf("档案里已报沉的舰不应被再报一次：%d", report.ClaimedSunk)
	}
	if got := ReportedVictoryPoints(state, "A")["A"]; got != shipVP {
		t.Fatalf("重复空袭不该重复计分：got=%.2f want=%.2f", got, shipVP)
	}

	// 之后持续跟踪、逐回合掷核实骰：舰还浮着，最终扣回。
	for step := 1; step <= 60 && len(claimedSunkShipIDs(state, "A")) > 0; step++ {
		state.Turn = 15 + step
		raiseContactToMax(&state, "A", fleetID, members)
		refreshContactMembers(&state)
	}
	if got := ReportedVictoryPoints(state, "A")["A"]; got != shipVP {
		t.Fatalf("重新跟踪核实不实也不扣回：got=%.2f want=%.2f", got, shipVP)
	}
}

// 真实空袭生成声称时同步写入档案（接触上的声称只是显示层）。
func TestStrikeClaimsRegisterInArchive(t *testing.T) {
	registered := false
	for seed := uint64(1); seed <= 300 && !registered; seed++ {
		state := sandboxState(t)
		state.Doctrines = map[string]string{"A": "us", "B": "japan"}
		fleetID, _ := strikeFleet(&state, t)
		state.Aircraft = japaneseStrike("strike-a")
		state.RNGState = seed
		resolveAirStrike(&state, "strike-a", "0608")
		contact := state.Contacts["B"][fleetID]
		if contact == nil {
			continue
		}
		for shipID, claim := range contact.ShipClaims {
			if !claim.Sunk {
				continue
			}
			archive := state.ClaimedSinks["B"][shipID]
			if archive == nil || archive.ShipName != state.Units[shipID].Name || archive.Turn != state.Turn {
				t.Fatalf("接触上的击沉声称应同步进档案：%s=%+v archive=%+v", shipID, claim, archive)
			}
			registered = true
		}
		for shipID := range state.ClaimedSinks["B"] {
			if contact.ShipClaims[shipID] == nil || !contact.ShipClaims[shipID].Sunk {
				t.Fatalf("档案里的声称应同时挂在接触上：%s", shipID)
			}
		}
	}
	if !registered {
		t.Fatal("300 个种子里没有出现报沉的空袭")
	}
}

// enemyFleetAround 返回包含 shipID 的那支敌方舰队（美军观测）：舰队 key、目标舰指针和成员快照。
func enemyFleetAround(state *State, t *testing.T, shipID string) (string, *Unit, []Unit) {
	t.Helper()
	target := state.Units[shipID]
	if target == nil {
		t.Fatalf("缺少 %s", shipID)
	}
	fleetID := FleetKey(target)
	members := fleetMembers(state, fleetID)
	if len(members) == 0 {
		t.Fatalf("%s 所在舰队没有成员", shipID)
	}
	return fleetID, target, members
}

// 投影只画不改：把声称的火灾／倾斜叠到敌舰投影上时，绝不能碰到真实舰船的损伤
// （Unit 是值拷贝，但 Damage 是指针，曾经直接写穿，虚报把活舰烧沉）。
func TestShipClaimsProjectionNeverTouchesRealDamage(t *testing.T) {
	state := sandboxState(t)
	target := state.Units["b-ca-01"]
	target.Damage = &ShipDamage{Flooding: []int{2, 1}}
	before := fmt.Sprintf("%+v", *target.Damage)
	contact := &FleetContact{ShipClaims: map[string]*ShipClaimState{
		target.ID: {Tags: []string{"burning", "tilt", "small_fire", "ammo_explosion"}, Hits: 3},
	}}
	projected := applyShipClaimsToUnits(state, contact, []Unit{*target})
	if len(projected) != 1 {
		t.Fatalf("没被报沉的舰应留在投影里：%+v", projected)
	}
	if projected[0].Damage == nil || projected[0].Damage.Fire != "burning" || !projected[0].Damage.Tilt {
		t.Fatalf("投影上应画出声称的起火与倾斜：%+v", projected[0].Damage)
	}
	if projected[0].Damage == target.Damage {
		t.Fatal("投影的 Damage 必须是深拷贝，不能和真实舰船共用指针")
	}
	if got := fmt.Sprintf("%+v", *target.Damage); got != before {
		t.Fatalf("声称战果写穿了真实损伤：before=%s after=%s", before, got)
	}
	// 投影上追加进水也不能改到真实列表（切片共用底层数组）。
	projected[0].Damage.Flooding = append(projected[0].Damage.Flooding, 9)
	if got := fmt.Sprintf("%+v", *target.Damage); got != before {
		t.Fatalf("投影上改 Flooding 影响到了真实舰船：%s", got)
	}
}

// 被报沉的舰之后拆分去了别的舰队：观测原舰队时不能因为"它不在编队里"就确认击沉，
// 声称留在档案里继续计分，由新舰队的接触接手核实。
func TestClaimedSinkShipMovedToAnotherFleetIsNotConfirmed(t *testing.T) {
	state := sandboxState(t)
	state.Doctrines = map[string]string{"A": "us", "B": "japan"}
	fleetID, target, members := enemyFleetAround(&state, t, "b-ca-01")
	shipVP := float64(ShipVictoryPoints(target.Type, target.Card))
	state.Turn = 10
	raiseContactToMax(&state, "A", fleetID, members)
	registerSunkClaim(&state, "A", *target)
	contact := state.Contacts["A"][fleetID]
	syncSunkClaimsToContact(state, "A", contact, members)

	// 目标舰拆到另一支舰队，原舰队剩下成员被持续观测。
	target.FleetID = "TG-B-2"
	remaining := fleetMembers(&state, fleetID)
	for step := 1; step <= 60 && contact.ShipClaims[target.ID] != nil; step++ {
		state.Turn = 10 + step
		verifyShipClaims(&state, "A", contact, remaining)
	}
	if contact.ShipClaims[target.ID] != nil {
		t.Fatalf("原舰队观测足够回合后应把这条声称交出去：%+v", contact.ShipClaims)
	}
	if isEnemyShipLossConfirmed(state, "A", target.ID) {
		t.Fatal("舰还活着（只是换了舰队），不能被确认击沉")
	}
	if got := ReportedVictoryPoints(state, "A")["A"]; got != shipVP {
		t.Fatalf("声称应仍在档案里计分：got=%.2f want=%.2f", got, shipVP)
	}

	// 新舰队的接触刷新时从档案接手，核实后才发现舰其实浮着 → 扣回。
	newFleet := FleetKey(target)
	state.Turn = 80
	raiseContactToMax(&state, "A", newFleet, fleetMembers(&state, newFleet))
	newContact := state.Contacts["A"][newFleet]
	for step := 1; step <= 60 && len(claimedSunkShipIDs(state, "A")) > 0; step++ {
		state.Turn = 80 + step
		syncSunkClaimsToContact(state, "A", newContact, fleetMembers(&state, newFleet))
		verifyShipClaims(&state, "A", newContact, fleetMembers(&state, newFleet))
	}
	if got := ReportedVictoryPoints(state, "A")["A"]; got != shipVP {
		t.Fatalf("新舰队核实不实也不扣回：got=%.2f want=%.2f", got, shipVP)
	}
}

// 舰队拆分时战果声称跟着舰走，两个接触不能共用同一张 ShipClaims 表。
func TestSplitFleetContactsPartitionsShipClaims(t *testing.T) {
	state := sandboxState(t)
	stay, move := state.Units["b-ca-01"], state.Units["b-ca-02"]
	contact := &FleetContact{FleetID: "TG-B", Faction: "B", Level: 4, Count: 2, Members: []Unit{*stay, *move},
		ShipClaims: map[string]*ShipClaimState{
			stay.ID: {Sunk: true, Turn: 3},
			move.ID: {Tags: []string{"burning"}, Hits: 2, Turn: 3},
		}}
	state.Contacts = map[string]map[string]*FleetContact{"A": {"TG-B": contact}}
	splitFleetContacts(&state, "TG-B", "TG-B-2", "第二舰队", []string{move.ID}, 1)
	old, fresh := state.Contacts["A"]["TG-B"], state.Contacts["A"]["TG-B-2"]
	if old.ShipClaims[stay.ID] == nil || old.ShipClaims[move.ID] != nil || len(old.ShipClaims) != 1 {
		t.Fatalf("留下舰的声称应留在原接触：%+v", old.ShipClaims)
	}
	if fresh.ShipClaims[move.ID] == nil || fresh.ShipClaims[stay.ID] != nil || len(fresh.ShipClaims) != 1 {
		t.Fatalf("拆出舰的声称应跟到新接触：%+v", fresh.ShipClaims)
	}
	delete(fresh.ShipClaims, move.ID)
	if old.ShipClaims[stay.ID] == nil {
		t.Fatal("两个接触共用了 ShipClaims 表")
	}
}

// 战果宣称走独立的随机流：飞行员报多少都不消耗真实结算的骰子序列。
func TestClaimRollsUseSeparateRNGStream(t *testing.T) {
	state := sandboxState(t)
	state.Doctrines = map[string]string{"A": "us", "B": "japan"}
	state.RNGState = 777
	state.ClaimRNGState = 0
	before := state.RNGState
	rollClaimedAirLosses(&state, "A", 3, 1, 10, true)
	rollClaimedHits(&state, "A", 2)
	fleetID, _, members := enemyFleetAround(&state, t, "b-ca-01")
	report := &AirCombatReport{ID: "r", AttackerFaction: "A", DefenderFaction: "B"}
	for _, ship := range members {
		report.TargetAllocations = append(report.TargetAllocations, StrikeAllocation{ShipID: ship.ID, Hits: 2})
	}
	applyStrikeShipClaims(&state, report, fleetID, members)
	if state.RNGState != before {
		t.Fatalf("声称掷骰消耗了真实结算随机流：%d -> %d", before, state.RNGState)
	}
	if state.ClaimRNGState == 0 || state.ClaimRNGState == claimStreamSeed(before^0x51ed270b) {
		t.Fatalf("声称随机流应已被推进：claim=%d", state.ClaimRNGState)
	}
	// 真实结算照常推进自己的流。
	nextUint64(&state.RNGState)
	if state.RNGState == before {
		t.Fatal("真实随机流应正常推进")
	}
	if state.ClaimRNGState != state.RNGState {
		t.Log("两条流独立：ok")
	}
}
