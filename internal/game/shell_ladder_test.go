package game

import "testing"

func shellTestShip(id, typ string, strength, damageControl int) *Unit {
	return &Unit{ID: id, FleetID: "f", Name: typ, Type: typ, Faction: "A", Coord: "0101",
		Strength: strength, MaxStrength: strength,
		Card: ShipCard{DamageControl: damageControl}}
}

// 炮弹直击要害的概率只看双方装甲档次差：
// 高 2 档及以上 0%、高 1 档 2%、同档 4%、低 1 档 8%、低 2 档 16%、低 3 档 32%、低 4 档及以上 64%。
func TestShellDamageChanceByCaliberDifference(t *testing.T) {
	cases := []struct {
		attacker, target string
		want             float64
	}{
		{"BB", "BB", 4},
		{"BB", "BC", 8},
		{"BB", "CA", 16},
		{"BB", "CV", 16},
		{"BB", "CL", 32},
		{"BB", "CVL", 32},
		{"BB", "DD", 64},
		{"BB", "CVE", 64},
		{"BB", "TRS", 64},
		{"BC", "BB", 2},
		{"CA", "BC", 2},
		{"CA", "BB", 0},
		{"CA", "CA", 4},
		{"CA", "CL", 8},
		{"CA", "DD", 16},
		{"DD", "BB", 0},
		{"DD", "CL", 2},
		{"DD", "DD", 4},
		{"DD", "TRS", 8},
		{"CVE", "TRS", 4},
		{"CVE", "DD", 2},
		{"CVE", "BB", 0},
	}
	for _, c := range cases {
		attacker := shellTestShip("a", c.attacker, 6, 5)
		target := shellTestShip("t", c.target, 6, 5)
		if got := shellDamageChance(attacker, target); got != c.want {
			t.Fatalf("%s 打 %s 应为 %v%%，实际 %v%%", c.attacker, c.target, c.want, got)
		}
	}
}

// 战列舰打 1 点生命值的驱逐舰：一发 10%，打到底必然沉没。
func TestShellHitSinksWeakHull(t *testing.T) {
	state := &State{RNGState: 7, Doctrines: map[string]string{}}
	attacker := shellTestShip("a", "BB", 8, 10)
	target := shellTestShip("t", "DD", 1, 10)
	state.Units = map[string]*Unit{"a": attacker, "t": target}
	for hit := 0; hit < 200 && state.Units["t"] != nil; hit++ {
		applyHits(state, []Hit{{AttackerID: "a", TargetID: "t", Cause: HitShell}})
	}
	if state.Units["t"] != nil {
		t.Fatalf("驱逐舰挨了 200 发战列舰炮弹还没沉")
	}
}

// 驱逐舰还击战列舰：口径不够，打不掉生命值，只能靠 DCT。
func TestSmallCaliberCannotChipLargeHull(t *testing.T) {
	state := &State{RNGState: 13, Doctrines: map[string]string{}}
	attacker := shellTestShip("a", "DD", 2, 10)
	target := shellTestShip("t", "BB", 6, 10)
	state.Units = map[string]*Unit{"a": attacker, "t": target}
	for hit := 0; hit < 300; hit++ {
		applyHits(state, []Hit{{AttackerID: "a", TargetID: "t", Cause: HitShell}})
	}
	if state.Units["t"] == nil {
		t.Fatal("驱逐舰炮弹不该直接打沉战列舰")
	}
	if got := state.Units["t"].Strength; got != 6 {
		t.Fatalf("驱逐舰炮弹不该直接扣血：生命 %d", got)
	}
}

// 炸弹和鱼雷不走这条判定。
func TestNonShellHitsSkipCaliberCheck(t *testing.T) {
	state := &State{RNGState: 11, Doctrines: map[string]string{}}
	attacker := shellTestShip("a", "BB", 8, 10)
	target := shellTestShip("t", "TRS", 4, 10)
	state.Units = map[string]*Unit{"a": attacker, "t": target}
	for hit := 0; hit < 300; hit++ {
		applyHits(state, []Hit{{AttackerID: "a", TargetID: "t", Cause: HitBomb}})
	}
	if state.Units["t"] == nil || state.Units["t"].Strength != 4 {
		t.Fatal("炸弹不该吃炮弹的口径判定")
	}
}

// 小口径打不穿大船的船体：CA 的炮弹打不出战列舰的严重进水，CL/DD 连船体损伤都打不出。
func TestSmallCaliberCannotRollHeavyHullDamage(t *testing.T) {
	bb := shellTestShip("t", "BB", 8, 6)
	bc := shellTestShip("bc", "BC", 6, 5)
	ca := shellTestShip("ca", "CA", 6, 5)
	cl := shellTestShip("cl", "CL", 4, 5)
	dd := shellTestShip("dd", "DD", 2, 5)

	if table := severeDamageTableFrom(HitShell, bb, bc); !containsDamage(table, "severe_flooding") ||
		!containsDamage(table, "hull_damage") || !containsDamage(table, "ammo_explosion") {
		t.Fatal("战巡的炮弹该能打出战列舰的严重进水、船体损伤和弹药爆炸")
	}
	// 差 2 档：封严重进水、弹药爆炸、起火燃烧、损管降低，表长不变（替换为 no_effect 不缩小分母），船体损伤保留。
	fullTable := severeDamageTableFrom(HitShell, bb, bc)
	caTable := severeDamageTableFrom(HitShell, bb, ca)
	if len(caTable) != len(fullTable) {
		t.Fatalf("小口径豁免应保留表长不缩小分母：full=%d ca=%d", len(fullTable), len(caTable))
	}
	if containsDamage(caTable, "severe_flooding") ||
		containsDamage(caTable, "ammo_explosion") ||
		containsDamage(caTable, "burning") ||
		containsDamage(caTable, "dc_down") ||
		!containsDamage(caTable, "hull_damage") {
		t.Fatal("重巡打战列舰应封严重进水/弹药爆炸/起火燃烧/损管降低，保留船体损伤")
	}
	// 差 3 档以上：再封船体损伤与主炮毁坏，表长不变。
	bbWithGuns := shellTestShip("t-guns", "BB", 8, 6)
	bbWithGuns.Card.MainGunCount = 9
	fullWithGuns := severeDamageTableFrom(HitShell, bbWithGuns, bc)
	for _, attacker := range []*Unit{cl, dd} {
		table := severeDamageTableFrom(HitShell, bbWithGuns, attacker)
		if len(table) != len(fullWithGuns) {
			t.Fatalf("%s 打战列舰应保留表长：full=%d got=%d", attacker.Type, len(fullWithGuns), len(table))
		}
		if containsDamage(table, "severe_flooding") ||
			containsDamage(table, "hull_damage") ||
			containsDamage(table, "ammo_explosion") ||
			containsDamage(table, "burning") ||
			containsDamage(table, "dc_down") ||
			containsDamage(table, "main_gun_damage") {
			t.Fatalf("%s 的炮弹不该打出战列舰的严重进水/船体损伤/弹药爆炸/起火燃烧/损管降低/主炮毁坏", attacker.Type)
		}
	}
	// 鱼雷不设限：没有攻击方，也不看口径。
	if table := severeDamageTable(HitTorpedo, bb); !containsDamage(table, "severe_flooding") || !containsDamage(table, "hull_damage") {
		t.Fatal("鱼雷该能打出战列舰的严重进水和船体损伤")
	}
}

// 航母没有装甲防护，不吃小口径豁免：驱逐舰的炮弹照样能打出航母的严重进水和弹药爆炸。
func TestCarrierTakesFullTableFromSmallCaliber(t *testing.T) {
	carrier := shellTestShip("cv", "CV", 4, 4)
	carrier.Card.DamageControl = 4
	ca := shellTestShip("ca", "CA", 6, 5)
	dd := shellTestShip("dd", "DD", 2, 5)
	if table := severeDamageTableFrom(HitShell, carrier, dd); !containsDamage(table, "severe_flooding") ||
		!containsDamage(table, "ammo_explosion") || !containsDamage(table, "hull_damage") {
		t.Fatal("驱逐舰的炮弹该能打出航母的严重进水/弹药爆炸/船体损伤")
	}
	if table := severeDamageTableFrom(HitShell, carrier, ca); !containsDamage(table, "severe_flooding") {
		t.Fatal("重巡的炮弹当然也能打出航母的严重进水")
	}
}

// BC 比 BB 低一档，同一条规则平移到它身上：CA 打 BC 照常判定，CL 开始才封致命条目。
func TestBattlecruiserProtectionShiftsByOneTier(t *testing.T) {
	bcTarget := shellTestShip("t", "BC", 6, 5)
	ca := shellTestShip("ca", "CA", 6, 5)
	cl := shellTestShip("cl", "CL", 4, 5)
	dd := shellTestShip("dd", "DD", 2, 5)
	if table := severeDamageTableFrom(HitShell, bcTarget, ca); !containsDamage(table, "severe_flooding") ||
		!containsDamage(table, "ammo_explosion") || !containsDamage(table, "hull_damage") {
		t.Fatal("重巡打战巡应该照常判定：严重进水/弹药爆炸/船体损伤都还在")
	}
	if table := severeDamageTableFrom(HitShell, bcTarget, cl); containsDamage(table, "severe_flooding") ||
		containsDamage(table, "ammo_explosion") || !containsDamage(table, "hull_damage") {
		t.Fatal("轻巡打战巡：封严重进水和弹药爆炸，船体损伤保留")
	}
	if table := severeDamageTableFrom(HitShell, bcTarget, dd); containsDamage(table, "severe_flooding") ||
		containsDamage(table, "ammo_explosion") || containsDamage(table, "hull_damage") {
		t.Fatal("驱逐打战巡：三条都该封掉")
	}
}

func TestMainGunDamageRemovesOneGunFromFleet(t *testing.T) {
	state := State{}
	damaged := &Unit{ID: "bb-1", FleetID: "fleet", Type: "BB", Card: ShipCard{MainGunCount: 9}}
	other := &Unit{ID: "bb-2", FleetID: "fleet", Type: "BB", Card: ShipCard{MainGunCount: 9}}
	applySevereDamageResult(&state, damaged, "main_gun_damage")
	if damaged.Card.MainGunCount != 8 || other.Card.MainGunCount != 9 {
		t.Fatalf("主炮毁坏应只让被命中舰船主炮 -1：%d / %d", damaged.Card.MainGunCount, other.Card.MainGunCount)
	}
	fleetGuns := damaged.Card.MainGunCount + other.Card.MainGunCount
	if fleetGuns != 17 {
		t.Fatalf("舰队总主炮应从 18 降为 17，实际 %d", fleetGuns)
	}
	if got := shipExpectedShots(damaged, false); got != 8 {
		t.Fatalf("主炮损伤应立即减少开火次数：%v，期望 8", got)
	}
}

func TestMainGunCountAndFireRateMultiplier(t *testing.T) {
	cases := []struct {
		typ     string
		guns    int
		half    bool
		wantExp float64
	}{
		{"BB", 9, false, 9.0},
		{"BC", 8, false, 8.0},
		{"CA", 10, false, 12.5},
		{"CL", 7, false, 12.25},
		{"DD", 6, false, 13.5},
		{"BB", 9, true, 4.5},
		{"CA", 10, true, 6.25},
	}
	for _, c := range cases {
		u := &Unit{Type: c.typ, Card: ShipCard{MainGunCount: c.guns, MainGunCaliber: 8}}
		if got := shipExpectedShots(u, c.half); got != c.wantExp {
			t.Fatalf("%s %d门(half=%v) 期望开火次数应为 %.2f，实际 %.2f", c.typ, c.guns, c.half, c.wantExp, got)
		}
	}
}

func TestShellCaliberResolutions(t *testing.T) {
	state := &State{RNGState: 42}
	bb := &Unit{Type: "BB", Card: ShipCard{MainGunCount: 9, MainGunCaliber: 16}}
	dd5 := &Unit{Type: "DD", Card: ShipCard{MainGunCount: 6, MainGunCaliber: 5}}
	dd4 := &Unit{Type: "DD", Card: ShipCard{MainGunCount: 8, MainGunCaliber: 4}}
	sum16, sum5, sum4 := 0, 0, 0
	const trials = 2000
	for i := 0; i < trials; i++ {
		r16 := shellCaliberResolutions(state, bb)
		if r16 != 3 && r16 != 4 {
			t.Fatalf("16 寸炮结算次数只能是 3 或 4，实际 %d", r16)
		}
		sum16 += r16
		r5 := shellCaliberResolutions(state, dd5)
		if r5 != 1 {
			t.Fatalf("5 寸炮结算次数应固定为 1，实际 %d", r5)
		}
		sum5 += r5
		r4 := shellCaliberResolutions(state, dd4)
		if r4 != 0 && r4 != 1 {
			t.Fatalf("4 寸炮结算次数只能是 0 或 1，实际 %d", r4)
		}
		sum4 += r4
	}
	avg16 := float64(sum16) / trials
	avg4 := float64(sum4) / trials
	if avg16 < 3.12 || avg16 > 3.28 {
		t.Fatalf("16 寸炮平均结算次数应接近 3.2，实际 %.3f", avg16)
	}
	if avg4 < 0.72 || avg4 > 0.88 {
		t.Fatalf("4 寸炮平均结算次数应接近 0.8，实际 %.3f", avg4)
	}
}
