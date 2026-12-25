package game

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// 漏油只有鱼雷命中才可能抽到：别的来源抽到它等于白给一条结果。
func TestSevereDamageTableBySource(t *testing.T) {
	carrier := &Unit{ID: "cv", Type: "CV", Card: ShipCard{HangarCapacity: 2}}
	destroyer := &Unit{ID: "dd", Type: "DD", Card: ShipCard{TorpedoSalvos: 3}}
	// 漏油来自鱼雷和炮弹；炸弹、火灾不该抽到它。
	for _, cause := range []HitCause{HitBomb, HitFire} {
		for _, unit := range []*Unit{carrier, destroyer} {
			if table := severeDamageTable(cause, unit); containsDamage(table, "oil_leak") {
				t.Fatalf("%s 命中不该抽到漏油：%v", cause, table)
			}
		}
	}
	for _, cause := range []HitCause{HitTorpedo, HitShell} {
		if table := severeDamageTable(cause, destroyer); !containsDamage(table, "oil_leak") {
			t.Fatalf("%s 命中必须能抽到漏油：%v", cause, table)
		}
	}
	// 漏油会让火灾条目各多一份。
	leaking := &Unit{ID: "dd2", Type: "DD", Card: destroyer.Card, Damage: &ShipDamage{OilLeak: true}}
	dry := severeDamageTable(HitShell, destroyer)
	wet := severeDamageTable(HitShell, leaking)
	if len(wet) != len(dry)+2 {
		t.Fatalf("漏油应让表多两条火灾条目：dry=%d wet=%d", len(dry), len(wet))
	}
	countFire := func(table []string) int {
		count := 0
		for _, item := range table {
			if item == "small_fire" || item == "burning" {
				count++
			}
		}
		return count
	}
	if got := countFire(wet); got != countFire(dry)+2 {
		t.Fatalf("火灾条目应各多一份：dry=%d wet=%d", countFire(dry), got)
	}

	// 额外表仍然按船型和装备拼。
	if table := severeDamageTable(HitBomb, carrier); !containsDamage(table, "hangar_damage") || !containsDamage(table, "deck_destroyed") {
		t.Fatalf("航母额外表缺失：%v", table)
	}
	if table := severeDamageTable(HitBomb, destroyer); containsDamage(table, "hangar_damage") || !containsDamage(table, "sonar_damage") {
		t.Fatalf("驱逐舰的表不该有航母条目、必须有声呐：%v", table)
	}
}

func TestSevereFloodingOnlyInTorpedoDamagePool(t *testing.T) {
	unit := &Unit{ID: "bb", Type: "BB", Strength: 6}
	for _, cause := range []HitCause{HitShell, HitBomb, HitFire} {
		if table := severeDamageTable(cause, unit); containsDamage(table, "severe_flooding") {
			t.Fatalf("%s 伤害池不应包含严重进水：%v", cause, table)
		}
	}
	if table := severeDamageTable(HitTorpedo, unit); !containsDamage(table, "severe_flooding") {
		t.Fatalf("鱼雷伤害池必须保留严重进水：%v", table)
	}
}

func containsDamage(table []string, want string) bool {
	for _, item := range table {
		if item == want {
			return true
		}
	}
	return false
}

func TestTransportCargoLossOnEveryHit(t *testing.T) {
	for _, cause := range []HitCause{HitShell, HitBomb, HitTorpedo} {
		t.Run(string(cause), func(t *testing.T) {
			transport := &Unit{ID: "trs", Name: "运输船", Type: "TRS", Faction: "A", Strength: 20, MaxStrength: 20,
				Card: ShipCard{Cargo: 6, DamageControl: 99}}
			state := State{RNGState: 7, Units: map[string]*Unit{transport.ID: transport}}
			// 剩余货物按 int 截断：6 → 3 → 1 → 0，只剩 1 点时被命中即打光。
			for _, want := range []int{3, 1, 0} {
				var events []EngineEvent
				if cause == HitTorpedo {
					events = applyTorpedoHit(&state, Hit{TargetID: transport.ID, Cause: cause})
				} else {
					events = applyGunOrBombHit(&state, Hit{TargetID: transport.ID, Cause: cause})
				}
				if transport.Card.Cargo != want {
					t.Fatalf("每次命中都应损失当前货物的一半：实际%d，期望%d", transport.Card.Cargo, want)
				}
				cargoEvents := 0
				for _, event := range events {
					if event.Type == "cargo_loss" {
						cargoEvents++
					}
					if event.Type == "critical_damage" && strings.Contains(event.Text, "物资") {
						t.Fatalf("货物损失不应再进入严重伤害战报：%+v", event)
					}
				}
				if cargoEvents != 1 {
					t.Fatalf("每次命中应有一条直接货物损失战报，实际%d：%+v", cargoEvents, events)
				}
			}
			if table := severeDamageTable(cause, transport); containsDamage(table, "cargo_loss") {
				t.Fatalf("严重伤害表不应再包含货物损失：%v", table)
			}
		})
	}
}

func TestArmoredCarrierDeckDamageChance(t *testing.T) {
	armored := &Unit{ID: "cv", Type: "CV", Card: ShipCard{ArmoredCarrier: true}}
	normal := &Unit{ID: "cv2", Type: "CV"}
	for _, cause := range []HitCause{HitBomb, HitShell} {
		if got := deckDamageChance(armored); got != 25 {
			t.Fatalf("装甲航母吃%s应为 25%%，实际 %v", cause, got)
		}
		if got := deckDamageChance(normal); got != 75 {
			t.Fatalf("普通航母吃%s应为 75%%，实际 %v", cause, got)
		}
	}
}

func TestShellAndBombCanDestroyReadyDeckAircraft(t *testing.T) {
	build := func(seed uint64) (*State, *Unit) {
		carrier := &Unit{ID: "cv", FleetID: "cv", Name: "航母", Type: "CV", Faction: "A", Strength: 5, MaxStrength: 5, Card: ShipCard{DamageControl: 10, HangarCapacity: 2, Aircraft: 2}}
		state := &State{RNGState: seed, Doctrines: map[string]string{"A": DoctrineUS}, Units: map[string]*Unit{"cv": carrier}, Aircraft: map[string]*AirUnit{
			"cv-f1": {AircraftState: AircraftState{ID: "cv-f1", Status: "deck", Loadout: LoadoutBomb}, CarrierID: "cv", Armed: true},
			"cv-f2": {AircraftState: AircraftState{ID: "cv-f2", Status: "ready", Loadout: LoadoutTank}, CarrierID: "cv", Armed: true},
		}}
		return state, carrier
	}
	for _, cause := range []HitCause{HitBomb, HitShell} {
		sawLoss, sawNoLoss := false, false
		for seed := uint64(1); seed <= 100 && (!sawLoss || !sawNoLoss); seed++ {
			state, carrier := build(seed)
			applyGunOrBombHit(state, Hit{TargetID: "cv", Cause: cause})
			if carrier.Card.Aircraft == 0 {
				sawLoss = true
			} else if carrier.Card.Aircraft == 2 {
				sawNoLoss = true
			}
		}
		if !sawLoss || !sawNoLoss {
			t.Fatalf("%s应在且仅在摇出甲板损伤时摧毁甲板飞机：loss=%v noLoss=%v", cause, sawLoss, sawNoLoss)
		}
	}
}

// 机库的额外 DCT 只抽那张三选一小表：航空燃油爆炸、弹药爆炸、小型火灾。
func TestHangarExplosionTableIsThreeEntries(t *testing.T) {
	want := map[string]bool{"avgas_explosion": true, "ammo_explosion": true, "small_fire": true}
	if len(hangarExplosionTable) != len(want) {
		t.Fatalf("机库爆炸表应为 3 条，实际 %v", hangarExplosionTable)
	}
	for _, item := range hangarExplosionTable {
		if !want[item] {
			t.Fatalf("机库爆炸表混进了别的条目：%v", hangarExplosionTable)
		}
	}
}

func TestDeckHitDestroysReadyAircraftWithoutAutomaticFire(t *testing.T) {
	carrier := &Unit{ID: "cv", Name: "航母", Type: "CV", Faction: "A", Strength: 6, MaxStrength: 6, Card: ShipCard{Aircraft: 2}}
	state := &State{RNGState: 11, Doctrines: map[string]string{"A": DoctrineUS}, Units: map[string]*Unit{"cv": carrier}, Aircraft: map[string]*AirUnit{
		"deck-1": {AircraftState: AircraftState{ID: "deck-1", Status: "deck", Model: "SBD", Loadout: LoadoutBomb}, CarrierID: "cv", Armed: true},
		"deck-2": {AircraftState: AircraftState{ID: "deck-2", Status: "ready", Model: "F4F", Loadout: LoadoutTank}, CarrierID: "cv", Armed: true},
	}}
	carrierDeckHitEffect(state, carrier, HitBomb, false, true)
	if len(state.Aircraft) != 0 || carrier.Card.Aircraft != 0 {
		t.Fatalf("甲板损伤应摧毁至多 2 个整装待发算子：%d / %d", len(state.Aircraft), carrier.Card.Aircraft)
	}
	if fire := EnsureDamage(carrier).Fire; fire != "" {
		t.Fatalf("甲板飞机损失本身不应再自动点火：%q", fire)
	}
}

func TestHangarPenetrationChance(t *testing.T) {
	deckWith := func(loadout Loadout) []*AirUnit {
		return []*AirUnit{{AircraftState: AircraftState{Loadout: loadout}}}
	}
	for _, test := range []struct {
		name    string
		armored bool
		deck    []*AirUnit
		want    float64
	}{
		{name: "普通无实弹", deck: deckWith(LoadoutTank), want: 25},
		{name: "装甲无实弹", armored: true, deck: deckWith(LoadoutTank), want: 5},
		{name: "普通挂炸弹", deck: deckWith(LoadoutBombTank), want: 37.5},
		{name: "普通挂鱼雷", deck: deckWith(LoadoutTorpedo), want: 37.5},
		{name: "普通挂深弹", deck: deckWith(LoadoutDepthCharge), want: 37.5},
		{name: "装甲挂实弹", armored: true, deck: deckWith(LoadoutBomb), want: 7.5},
	} {
		t.Run(test.name, func(t *testing.T) {
			carrier := &Unit{Card: ShipCard{ArmoredCarrier: test.armored}}
			if got := hangarPenetrationChance(carrier, test.deck); got != test.want {
				t.Fatalf("穿透率=%v，期望 %v", got, test.want)
			}
		})
	}
}

func TestHangarPenetrationDestroysTwoToFourAircraft(t *testing.T) {
	seen := map[int]bool{}
	for seed := uint64(1); seed <= 200; seed++ {
		carrier := &Unit{ID: "cv", Name: "航母", Type: "CV", Faction: "A", Strength: 12, MaxStrength: 12, Card: ShipCard{Aircraft: 8}}
		state := &State{RNGState: seed, Doctrines: map[string]string{"A": DoctrineUS}, Units: map[string]*Unit{"cv": carrier}, Aircraft: map[string]*AirUnit{}}
		for index := 0; index < 8; index++ {
			id := fmt.Sprintf("a%d", index)
			state.Aircraft[id] = &AirUnit{AircraftState: AircraftState{ID: id, Status: "hangar"}, CarrierID: "cv"}
		}
		events := carrierDeckHitEffect(state, carrier, HitShell, false, true)
		penetrated := false
		for _, event := range events {
			penetrated = penetrated || event.Type == "hangar_penetrated"
			if event.Type == "critical_damage" {
				t.Fatalf("未挂实弹的机库不应触发二次爆炸：%+v", events)
			}
		}
		if !penetrated {
			continue
		}
		lost := 8 - carrier.Card.Aircraft
		seen[lost] = true
		if lost < 2 || lost > 4 {
			t.Fatalf("穿透后应摧毁 2–4 个算子，实际 %d", lost)
		}
		if fire := EnsureDamage(carrier).Fire; fire != "" {
			t.Fatalf("未挂实弹的机库不应自动起火：%q", fire)
		}
	}
	for _, want := range []int{2, 3, 4} {
		if !seen[want] {
			t.Fatalf("200 个种子中没有覆盖摧毁 %d 个算子：%v", want, seen)
		}
	}
}

func TestArmedHangarTriggersSmallFireAndExplosionDCT(t *testing.T) {
	for seed := uint64(1); seed <= 100; seed++ {
		carrier := &Unit{ID: "cv", Name: "航母", Type: "CV", Faction: "B", Strength: 12, MaxStrength: 12, Card: ShipCard{DamageControl: 0, Aircraft: 8}}
		state := &State{RNGState: seed, Doctrines: map[string]string{"B": DoctrineJapan}, Units: map[string]*Unit{"cv": carrier}, Aircraft: map[string]*AirUnit{}}
		for index := 0; index < 8; index++ {
			id := fmt.Sprintf("a%d", index)
			state.Aircraft[id] = &AirUnit{AircraftState: AircraftState{ID: id, Status: "hangar", Loadout: LoadoutTorpedo}, CarrierID: "cv", Armed: true}
		}
		events := carrierDeckHitEffect(state, carrier, HitBomb, false, true)
		penetrated, severe := false, 0
		for _, event := range events {
			penetrated = penetrated || event.Type == "hangar_penetrated"
			if event.Type == "critical_damage" {
				severe++
			}
		}
		if !penetrated {
			continue
		}
		if EnsureDamage(carrier).Fire == "" {
			t.Fatal("挂实弹的机库被穿透后应引起小型火灾")
		}
		if severe != 1 {
			t.Fatalf("损管 0 时应恰好追加一次失败的机库爆炸 DCT，实际 %d", severe)
		}
		return
	}
	t.Fatal("100 个种子中没有出现机库穿透")
}

// TestHangarDCTByCarrierType 机库爆炸 DCT：美军舰队航母 2 骰优势，装甲航母 2 骰劣势（两次必须全过），
// 其余（含日军航母）都是普通单骰——各舰的差别来自损管值，不按阵营加劣势。
func TestHangarDCTByCarrierType(t *testing.T) {
	for _, test := range []struct {
		name     string
		doctrine string
		shipType string
		armored  bool
		want     DiceTier
	}{
		{name: "美军舰队航母", doctrine: DoctrineUS, shipType: "CV", want: DiceTier2Advantage},
		{name: "美军轻航母", doctrine: DoctrineUS, shipType: "CVL", want: DiceTierNormal},
		{name: "美军护航航母", doctrine: DoctrineUS, shipType: "CVE", want: DiceTierNormal},
		{name: "日军舰队航母不加劣势", doctrine: DoctrineJapan, shipType: "CV", want: DiceTierNormal},
		{name: "日军轻航母不加劣势", doctrine: DoctrineJapan, shipType: "CVL", want: DiceTierNormal},
		{name: "日军装甲航母两次必须全过", doctrine: DoctrineJapan, shipType: "CV", armored: true, want: DiceTier2Disadvantage},
		{name: "美军装甲航母也是劣势，盖过舰种优势", doctrine: DoctrineUS, shipType: "CV", armored: true, want: DiceTier2Disadvantage},
		{name: "其他阵营", shipType: "CV", want: DiceTierNormal},
	} {
		t.Run(test.name, func(t *testing.T) {
			state := &State{Doctrines: map[string]string{"A": test.doctrine}}
			carrier := &Unit{Faction: "A", Type: test.shipType, Card: ShipCard{ArmoredCarrier: test.armored}}
			if got := hangarDCTTier(state, carrier); got != test.want {
				t.Fatalf("机库 DCT=%s，期望 %s", got, test.want)
			}
		})
	}
}

// 旧船卡和旧存档里还留着 hangar_advantage（数字，更早的是布尔）。这个字段已经删掉、不参与结算：
// 解码时直接忽略，进行中的对局照常恢复，机库爆炸的骰法也不看它。
func TestLegacyHangarAdvantageFieldIsIgnored(t *testing.T) {
	for _, test := range []struct {
		name     string
		card     string
		doctrine string
		want     DiceTier
	}{
		{name: "数字写法", card: `{"hangar_advantage": 3}`, doctrine: DoctrineJapan, want: DiceTierNormal},
		{name: "布尔写法", card: `{"hangar_advantage": true}`, doctrine: DoctrineJapan, want: DiceTierNormal},
		{name: "装甲航母的劣势来自装甲", card: `{"armored_carrier": true, "hangar_advantage": 0}`, doctrine: DoctrineJapan, want: DiceTier2Disadvantage},
	} {
		t.Run(test.name, func(t *testing.T) {
			var card ShipCard
			if err := json.Unmarshal([]byte(test.card), &card); err != nil {
				t.Fatalf("旧船卡解码失败：%v", err)
			}
			carrier := &Unit{Faction: "A", Type: "CV", Card: card}
			if got := hangarDCTTier(&State{Doctrines: map[string]string{"A": test.doctrine}}, carrier); got != test.want {
				t.Fatalf("机库 DCT=%s，期望 %s", got, test.want)
			}
		})
	}
}

// 漏油每 3 回合掷一次 d10：≤ 当前损管值即修复，失败再等 3 回合。
func TestOilLeakRepairCycle(t *testing.T) {
	build := func(damageControl int) (*State, *Unit) {
		unit := &Unit{ID: "ca", FleetID: "ca", Name: "重巡", Type: "CA", Faction: "A", Strength: 5, MaxStrength: 5, Card: ShipCard{DamageControl: damageControl}}
		unit.Damage = &ShipDamage{OilLeak: true, OilLeakTurns: 3}
		state := &State{RNGState: 7, Units: map[string]*Unit{"ca": unit}}
		return state, unit
	}

	// 损管 10：必过。第 3 个损管阶段才修复。
	state, unit := build(10)
	AdvanceShipConditions(state)
	AdvanceShipConditions(state)
	if !unit.Damage.OilLeak {
		t.Fatal("漏油不满 3 回合不该修复")
	}
	AdvanceShipConditions(state)
	if unit.Damage.OilLeak {
		t.Fatal("第 3 回合损管判定成功应修复漏油")
	}

	// 损管 0：永远过不了，失败后重置为 3 再等一轮。
	state, unit = build(0)
	for turn := 0; turn < 6; turn++ {
		AdvanceShipConditions(state)
	}
	if !unit.Damage.OilLeak {
		t.Fatal("损管 0 时漏油不可能修好")
	}
	if unit.Damage.OilLeakTurns <= 0 || unit.Damage.OilLeakTurns > 3 {
		t.Fatalf("失败后倒计时应重置到 1..3，实际 %d", unit.Damage.OilLeakTurns)
	}
}
