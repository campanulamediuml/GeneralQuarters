package game

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestPhase3ShipSinkRequiresBDAOrWreckageForVP(t *testing.T) {
	state := sandboxState(t)
	state.Turn = 5
	state.Night = true // 避免昼间近距目视干扰
	target := state.Units["b-ca-01"]
	if target == nil {
		t.Fatal("缺少 b-ca-01")
	}
	coord := target.Coord
	shipID := target.ID
	shipVP := float64(ShipVictoryPoints(target.Type, target.Card))

	events := sinkUnit(&state, target)
	if len(state.Wreckages) == 0 {
		t.Fatal("舰船沉没后应留下残骸记录 Wreckage")
	}
	// 受击方 B 应收到沉没事件，攻击方 A 在无目击确认时不应直接收到。
	sawB, sawA := false, false
	for _, ev := range events {
		if ev.Type == "unit_destroyed" {
			if ev.Audience == "B" {
				sawB = true
			}
			if ev.Audience == "A" || ev.Audience == "all" {
				sawA = true
			}
		}
	}
	if !sawB || sawA {
		t.Fatalf("无目击确认沉没应仅通知受击方 B：sawB=%v sawA=%v events=%+v", sawB, sawA, events)
	}
	if vp := ReportedVictoryPoints(state, "A")["A"]; vp != 0 {
		t.Fatalf("未做 BDA 确认前，A 的战果分不应计入该沉船：got=%.2f", vp)
	}
	if losses := VisibleLosses(state, "A")["B"]; len(losses.Ships) != 0 {
		t.Fatalf("未做 BDA 确认前，A 台账不应显示敌方沉船：%+v", losses.Ships)
	}
	if wrecks := VisibleWreckages(state, "A"); len(wrecks) != 0 {
		t.Fatalf("未侦察发现残骸前，A 不应看到敌方残骸：%+v", wrecks)
	}

	// 白天派补充侦察扫过残骸格，确认击沉并计入已确认 VP。
	state.Night = false
	state.Turn = 6
	var confirmEvents []EngineEvent
	for i := 0; i < 20 && len(confirmEvents) == 0; i++ {
		confirmEvents = observeWreckagesAt(&state, "A", []string{coord}, false)
	}
	if len(confirmEvents) == 0 || confirmEvents[0].Type != "bda_wreckage_confirmed" {
		t.Fatalf("补充侦察扫过残骸格应确认沉船：%+v", confirmEvents)
	}
	if vp := ReportedVictoryPoints(state, "A")["A"]; vp != shipVP {
		t.Fatalf("残骸 BDA 确认后应计入战果分：got=%.2f want=%.2f", vp, shipVP)
	}
	if losses := VisibleLosses(state, "A")["B"]; len(losses.Ships) != 1 || losses.Ships[0].ID != shipID {
		t.Fatalf("残骸 BDA 确认后应进入 A 可见敌损台账：%+v", losses.Ships)
	}
	if wrecks := VisibleWreckages(state, "A"); len(wrecks) != 1 || wrecks[0].ShipID != shipID {
		t.Fatalf("发现残骸后 A 地图视图应可见该残骸：%+v", wrecks)
	}
}

func TestPhase3DaytimeSurfaceWitnessConfirmsSinkImmediately(t *testing.T) {
	state := sandboxState(t)
	state.Night = false
	target := state.Units["b-ca-01"]
	witness := state.Units["a2-cv-01"]
	if target == nil || witness == nil {
		t.Fatal("缺少测试舰船")
	}
	witness.Coord = target.Coord
	shipVP := float64(ShipVictoryPoints(target.Type, target.Card))

	events := sinkUnit(&state, target)
	sawAConfirm := false
	for _, ev := range events {
		if ev.Type == "unit_destroyed" && ev.Audience == "A" && strings.Contains(ev.Text, "昼间近距目视确认") {
			sawAConfirm = true
		}
	}
	if !sawAConfirm {
		t.Fatalf("昼间同格目视应立即给攻击方发确认沉没事件：%+v", events)
	}
	if vp := ReportedVictoryPoints(state, "A")["A"]; vp != shipVP {
		t.Fatalf("昼间当场目视确认后应立即计入已确认 VP：got=%.2f want=%.2f", vp, shipVP)
	}
}

func TestPhase3EnemyFleetSnapshotFreezesMasksDamageAndReconcilesBDA(t *testing.T) {
	state := sandboxState(t)
	state.Turn = 10
	state.Night = true // 仅测补充侦察 BDA 链路
	cv := state.Units["b-cv-01"]
	if cv == nil {
		t.Fatal("缺少 b-cv-01")
	}
	fleetID := FleetKey(cv)
	members := fleetMembers(&state, fleetID)
	if len(members) < 2 {
		t.Fatalf("测试需要至少 2 艘舰的编队，实际 %d", len(members))
	}

	// 建立 4 级接触并记录 KnownShipIDs。
	raiseContactToMaxWithSource(&state, "A", fleetID, members, ReconSource{
		ObserverID: "recon-1",
		Kind:       "air_recon",
		Skill:      PilotRegular,
		AllowBDA:   true,
	})
	// 对其中一艘船打成轻伤、另一艘沉没，并挂上 BDAPending。
	var sunkShip *Unit
	var damagedShip *Unit
	for _, m := range members {
		u := state.Units[m.ID]
		if u == nil {
			continue
		}
		if u.ID == cv.ID {
			damagedShip = u
		} else if sunkShip == nil {
			sunkShip = u
		}
	}
	damagedShip.Strength = max(1, damagedShip.MaxStrength-1)
	EnsureDamage(damagedShip).Fire = "burning"
	EnsureDamage(damagedShip).DeckDestroyed = true
	AwardCrippledCarriers(&state)
	sinkUnit(&state, sunkShip)
	markFleetBDAPending(&state, "A", fleetID)

	// 无新观测时 refreshContactMembers 冻结快照：仍保留原成员数，未泄露沉船。
	state.IntelFresh = map[string]bool{}
	refreshContactMembers(&state)
	if got := len(state.Contacts["A"][fleetID].Members); got != len(members) {
		t.Fatalf("无补充侦察前接触快照应冻结，不应泄露沉船减员：got=%d want=%d", got, len(members))
	}

	// 4 级投影应脱敏内部精确 HP 与损管，给出外部目视战损档。
	var seenDamaged *Unit
	for _, u := range VisibleUnits(state, "A") {
		if u.ID == damagedShip.ID {
			copied := u
			seenDamaged = &copied
			break
		}
	}
	if seenDamaged == nil || !seenDamaged.DamageMasked {
		t.Fatalf("敌方 4 级投影应开启外部战损脱敏：%+v", seenDamaged)
	}
	if seenDamaged.Strength != 0 || seenDamaged.Card.DamageControl != 0 {
		t.Fatalf("脱敏后不应泄露精确生命值与损管值：str=%d dc=%d", seenDamaged.Strength, seenDamaged.Card.DamageControl)
	}

	// 下一回合派补充侦察完成 4 级复查：自动对比名单确认沉船与瘫痪航母，并清除 BDAPending。
	state.Turn = 11
	aliveNow := fleetMembers(&state, fleetID)
	_, bdaEvents := recordContactWithSource(&state, "A", fleetID, aliveNow, ReconSource{
		ObserverID: "recon-2",
		Kind:       "air_recon",
		Skill:      PilotRegular,
		AllowBDA:   true,
	})
	if state.Contacts["A"][fleetID].BDAPending {
		t.Fatal("4 级补充侦察复查后应清除 BDAPending")
	}
	if !isEnemyShipLossConfirmed(state, "A", sunkShip.ID) {
		t.Fatalf("4 级补充侦察对比名单后应确认 %s 已沉没：events=%+v", sunkShip.ID, bdaEvents)
	}
	if !isEnemyCarrierCrippledConfirmed(state, "A", damagedShip.ID) {
		t.Fatalf("4 级补充侦察复查后应确认航母 %s 丧失战力：events=%+v", damagedShip.ID, bdaEvents)
	}
	wantVP := float64(ShipVictoryPoints(sunkShip.Type, sunkShip.Card)) + CrippledCarrierVictoryPoints(damagedShip.Card)
	if gotVP := ReportedVictoryPoints(state, "A")["A"]; gotVP != wantVP {
		t.Fatalf("BDA 确认后战果分应同时计入沉船与瘫痪航母：got=%.2f want=%.2f", gotVP, wantVP)
	}
}

func TestPhase3AirfieldBDASnapshotFreezesUntilRecon(t *testing.T) {
	state := sandboxState(t)
	state.Turn = 4
	af := state.Airfields["af-b-sentry"]
	if af == nil {
		t.Fatal("缺少 af-b-sentry")
	}
	// 先做一次战前侦察快照。
	setAirfieldContact(&state, "A", af)
	beforeStr := af.Strength

	// 发动对地空袭：只保留跑道落点，确保机场真实掉血，但 A 的机场视图应冻结在战前快照并标上 BDAPending。
	af.Coastal = 0
	af.HeavyAA, af.LightAA = 0, 0
	state.ShoreSupplies = map[string]int{}
	state.Aircraft = map[string]*AirUnit{
		"atk-1": {AircraftState: AircraftState{
			ID: "atk-1", Faction: "A", Kind: "dive_bomber", Model: "SB2C", Status: "attack",
			Strength: 2, AirCombat: 1, AntiShip: 4, AntiGround: 6, TaskID: "g-1", TaskKind: "attack",
			Loadout: LoadoutBombTank, Coord: af.Coord, TargetCoord: af.Coord, RemainingRange: 10, MaxRange: 12,
		}, CarrierID: "a2-cv-01"},
		"atk-2": {AircraftState: AircraftState{
			ID: "atk-2", Faction: "A", Kind: "dive_bomber", Model: "SB2C", Status: "attack",
			Strength: 2, AirCombat: 1, AntiShip: 4, AntiGround: 6, TaskID: "g-1", TaskKind: "attack",
			Loadout: LoadoutBombTank, Coord: af.Coord, TargetCoord: af.Coord, RemainingRange: 10, MaxRange: 12,
		}, CarrierID: "a2-cv-01"},
	}
	state.RNGState = 20241116
	resolveGroundStrike(&state, "g-1", af.Coord)
	if af.Strength >= beforeStr {
		t.Fatalf("测试需确保机场真实掉血：before=%d after=%d", beforeStr, af.Strength)
	}

	var frozen *AirfieldContact
	for _, c := range VisibleAirfields(state, "A") {
		if c.ID == af.ID {
			copied := c
			frozen = &copied
			break
		}
	}
	if frozen == nil || !frozen.BDAPending || frozen.Strength != beforeStr {
		t.Fatalf("空袭后未复查前敌方机场快照应冻结且标 BDAPending：%+v (real=%d)", frozen, af.Strength)
	}

	// 攻击方看到的空战报告也应隐藏精确跑道扣血。
	atkReports := VisibleAirCombats(state, "A")
	if len(atkReports) != 1 || atkReports[0].BDAPending || atkReports[0].ClaimedStrikeHits != 0 || atkReports[0].AirfieldBefore != 0 || atkReports[0].AirfieldAfter != 0 ||
		atkReports[0].AirfieldHeavyAA != 0 || atkReports[0].AirfieldLightAA != 0 {
		t.Fatalf("攻击方对地报告应隐藏精确设施毁伤，直接显示战果且不带另一套声称字段：%+v", atkReports)
	}

	// 补充侦察复查后刷新为真实损毁，清除 BDAPending。
	state.Turn = 6
	bdaEvents := refreshAirfieldContactBDA(&state, "A", af, "补充侦察")
	if len(bdaEvents) == 0 || bdaEvents[0].Type != "airfield_bda" {
		t.Fatalf("补充侦察复查应发出 airfield_bda 事件：%+v", bdaEvents)
	}
	for _, c := range VisibleAirfields(state, "A") {
		if c.ID == af.ID {
			if c.BDAPending || c.Strength != af.Strength || c.ObservedTurn != 6 {
				t.Fatalf("复查后应刷新真实生命值并清零 BDAPending：%+v (real=%d)", c, af.Strength)
			}
		}
	}
}

func TestPhase4ReconMisidentificationAndFollowUpCorrection(t *testing.T) {
	// 反复尝试种子，验证单机 3 级初报会出现舰型/数量误报，且第二架补充侦察可复核修正并播报 recon_corrected。
	sawMisident := false
	sawCorrection := false
	for seed := uint64(1); seed <= 60; seed++ {
		state := sandboxState(t)
		state.Turn = 3
		state.Night = true // 提升初报误报率以快速命中
		members := []Unit{
			{ID: "trs-1", FleetID: "CONVOY", FleetName: "补给船队", Name: "油船1", Type: "TRS", Faction: "B", Coord: "0505"},
			{ID: "trs-2", FleetID: "CONVOY", FleetName: "补给船队", Name: "油船2", Type: "TRS", Faction: "B", Coord: "0505"},
			{ID: "dd-1", FleetID: "CONVOY", FleetName: "补给船队", Name: "护航驱逐", Type: "DD", Faction: "B", Coord: "0505"},
		}
		state.RNGState = seed
		// 预设已到 2 级但未复核，本次初报升至 3 级触发舰型判定。
		state.Contacts = map[string]map[string]*FleetContact{
			"A": {"CONVOY": {FleetID: "CONVOY", Faction: "B", Level: 2, Coord: "0505", Confirmed: false}},
		}
		level, _ := recordContactWithSource(&state, "A", "CONVOY", members, ReconSource{
			ObserverID: "scout-1",
			Kind:       "air_recon",
			Skill:      PilotRookie,
			AllowBDA:   true,
		})
		if level != 3 {
			continue
		}
		contact := state.Contacts["A"]["CONVOY"]
		if contact.Confirmed || !contact.Misidentified {
			continue
		}
		sawMisident = true

		// 地图投影与 VisibleFleets 应与初报一致，且标注未证实。
		fleets := VisibleFleets(state, "A")
		var f *FleetGroup
		for i := range fleets {
			if fleets[i].FleetID == publicFleetContactID(*contact) {
				f = &fleets[i]
				break
			}
		}
		if f == nil || f.ContactConfirmed {
			t.Fatalf("未复核初报在 VisibleFleets 中应标 contact_confirmed=false：%+v", f)
		}

		// 派第二架不同侦察机复核，应修正误报并播报 recon_corrected。
		_, corrEvents := recordContactWithSource(&state, "A", "CONVOY", members, ReconSource{
			ObserverID: "scout-2",
			Kind:       "air_recon",
			Skill:      PilotRegular,
			AllowBDA:   true,
		})
		if !contact.Confirmed || contact.Misidentified {
			t.Fatalf("第二架补充侦察后应转为已复核并消除误报：confirmed=%v misident=%v", contact.Confirmed, contact.Misidentified)
		}
		for _, ev := range corrEvents {
			if ev.Type == "recon_corrected" && ev.Audience == "A" {
				sawCorrection = true
			}
		}
		if sawCorrection {
			break
		}
	}
	if !sawMisident || !sawCorrection {
		t.Fatalf("应观测到单机初报误报与补充侦察修正：sawMisident=%v sawCorrection=%v", sawMisident, sawCorrection)
	}
}

func TestPhase4PhantomContactClearedByFollowUpRecon(t *testing.T) {
	state := sandboxState(t)
	state.Turn = 8
	coords := []string{"0404", "0405", "0505"}
	// 远圈 ring >= 10 反复掷骰直到触发一次 4% 虚警。
	var spawned []EngineEvent
	for seed := uint64(1); seed <= 500 && len(spawned) == 0; seed++ {
		state.RNGState = seed
		spawned = maybeSpawnPhantomContact(&state, "A", "PBY", coords, 12)
	}
	if len(spawned) == 0 {
		t.Fatal("远圈搜索应能在若干种子内触发极低概率 1 级虚警")
	}
	projected, err := json.Marshal(VisibleFleets(state, "A"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(projected), "phantom") || strings.Contains(string(projected), "is_phantom") {
		t.Fatalf("玩家投影不得暴露虚警内部标签：%s", projected)
	}
	// 同阵营全图至多 1 个虚警：再次尝试不得重复生成。
	if dup := maybeSpawnPhantomContact(&state, "A", "PBY", coords, 12); len(dup) != 0 {
		t.Fatalf("同阵营同时不应超过 1 个虚警：%+v", dup)
	}
	// 补充侦察再扫该片海域应立即解除虚警。
	cleared := clearPhantomContactsAt(&state, "A", coords)
	if len(cleared) != 1 || cleared[0].Type != "recon_false_alarm" {
		t.Fatalf("补充侦察复查应解除虚警并播报 recon_false_alarm：%+v", cleared)
	}
	for _, c := range state.Contacts["A"] {
		if c != nil && c.IsPhantom {
			t.Fatalf("虚警解除后不应残留：%+v", c)
		}
	}
}
