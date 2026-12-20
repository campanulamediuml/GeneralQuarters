package game

import "testing"

// 阵营规则表锁定：这些数字是规则书里的国家差异，重构（比如把散落的 if 收进
// FactionRules）时必须逐项保持原样，不能顺手"统一"掉。
func TestFactionRuleTablesAreLocked(t *testing.T) {
	us := rulesForDoctrine("us", 1944, false)
	jp := rulesForDoctrine("japan", 1942, true)

	if us.RepairChance != 10 || jp.RepairChance != 3 {
		t.Fatalf("修复率 us=%v jp=%v", us.RepairChance, jp.RepairChance)
	}
	if us.DamagedNoLightLoadChance != 15 || jp.DamagedNoLightLoadChance != 50 {
		t.Fatalf("损伤后失去轻载加成的概率 us=%v jp=%v", us.DamagedNoLightLoadChance, jp.DamagedNoLightLoadChance)
	}
	if us.RadioPenaltyPerHex != 4 || jp.RadioPenaltyPerHex != 25 || us.RadioSingleSeatMultiplier != 1.5 || jp.RadioSingleSeatMultiplier != 2 {
		t.Fatalf("无线电惩罚 us=%v/%v jp=%v/%v", us.RadioPenaltyPerHex, us.RadioSingleSeatMultiplier, jp.RadioPenaltyPerHex, jp.RadioSingleSeatMultiplier)
	}
	if us.AirfieldRadar != [5]float64{100, 80, 60, 40, 20} {
		t.Fatalf("美军机场雷达表 %v", us.AirfieldRadar)
	}
	if jp.AirfieldRadar != [5]float64{80, 60, 40, 20, 0} {
		t.Fatalf("日军机场雷达表 %v", jp.AirfieldRadar)
	}
	if us.CapitalShipRadar != [5]float64{90, 70, 50, 30, 10} {
		t.Fatalf("美军主力舰雷达表 %v", us.CapitalShipRadar)
	}
	if jp.CapitalShipRadar != [5]float64{85, 65, 45, 25, 5} {
		t.Fatalf("日军主力舰雷达表 %v", jp.CapitalShipRadar)
	}
	// 弹药耗尽按开火次数消耗：美军每次开火 10%、日军 20%，与兵力比无关。
	if us.AmmunitionDepletionChance() != 10 || jp.AmmunitionDepletionChance() != 20 {
		t.Fatalf("每次开火弹药耗尽率 us=%v jp=%v", us.AmmunitionDepletionChance(), jp.AmmunitionDepletionChance())
	}
	if jp.DeckDestroyChance != 10 || us.DeckDestroyChance != 1 {
		t.Fatalf("甲板报废概率 us=%v jp=%v", us.DeckDestroyChance, jp.DeckDestroyChance)
	}
	if jp.ShortRangeEngagePenalty != 50 || us.ShortRangeEngagePenalty != 0 {
		t.Fatalf("航程不足惩罚 us=%v jp=%v", us.ShortRangeEngagePenalty, jp.ShortRangeEngagePenalty)
	}
	if !us.FleetLightAAMerge || jp.FleetLightAAMerge {
		t.Fatalf("航母轻防空并入：us=%v jp=%v", us.FleetLightAAMerge, jp.FleetLightAAMerge)
	}
	// 1942 年及以前的日军精锐机组：机型数据不动，熟练度升一档；攻击和侦察只使用升档后的系数。
	if jp.ElitePilotBonus != 1 || jp.SurpriseEliteBonus != 1 {
		t.Fatalf("日军精锐机组加成丢失：%+v", jp)
	}
	if jp.SurpriseNightBonus != 1 || jp.SurpriseTorpedoBonus != 2 {
		t.Fatalf("日军夜战/雷击队加成丢失：%+v", jp)
	}
	// 1944 年的美军：雷达火控惩罚消失，后期重型防空与年份加成生效。
	if us.EarlyRadarPenalty != 0 || us.HeavyAALateBonus != 2 || us.SurpriseYearBonus != 1 {
		t.Fatalf("1944 年美军加成不对：%+v", us)
	}
	if us.AirRadarReconDetectBonus != 20 {
		t.Fatalf("美军雷达发现侦察机的加成不对：%+v", us)
	}
}

// 年份/天色要进入规则解析：同一支军队在 1942 年和 1944 年不是同一套规则。
func TestFactionRuleYearAndNightGates(t *testing.T) {
	if early := rulesForDoctrine("japan", 1943, false); early.ElitePilotBonus != 0 {
		t.Fatalf("1943 年日军不该还有精锐机组加成：%+v", early)
	}
	if pre := rulesForDoctrine("us", 1943, false); pre.EarlyRadarPenalty != 20 {
		t.Fatalf("1943 年美军应有雷达火控惩罚，实际 %v", pre.EarlyRadarPenalty)
	}
	if day := rulesForDoctrine("japan", 1942, false); day.SurpriseNightBonus != 0 {
		t.Fatal("白天不该有夜战加成")
	}
	// 没配 doctrine 的势力走中立表：既没有美日特权，也不套用任何一方数值。
	neutral := rulesForDoctrine("", 1944, true)
	if neutral.ElitePilotBonus != 0 || neutral.SurpriseNightBonus != 0 || neutral.SurpriseYearBonus != 0 ||
		neutral.HeavyAALateBonus != 0 || neutral.FleetLightAAMerge || neutral.EarlyRadarPenalty != 0 {
		t.Fatalf("中立规则不该带阵营加成：%+v", neutral)
	}
	if neutral.AirfieldRadar != [5]float64{60, 40, 20, 0, 0} {
		t.Fatalf("中立机场雷达表 %v", neutral.AirfieldRadar)
	}
}

// 舰队重防空除数按阵营（美军 2、日军 4、中立 2）；雷达引导 CAP 的成功率按阵营与年份分表。
func TestHeavyAADivisorAndRadarCAPYearGate(t *testing.T) {
	if jp := rulesForDoctrine("japan", 1942, false); jp.HeavyAADivisor != 4 {
		t.Fatalf("日军重防空应除以 4，实际 %v", jp.HeavyAADivisor)
	}
	if us := rulesForDoctrine("us", 1942, false); us.HeavyAADivisor != 2 {
		t.Fatalf("美军重防空应除以 2，实际 %v", us.HeavyAADivisor)
	}
	if neutral := rulesForDoctrine("", 1942, false); neutral.HeavyAADivisor != 2 {
		t.Fatalf("中立重防空应除以 2，实际 %v", neutral.HeavyAADivisor)
	}
	years := []int{0, 1941, 1942, 1943, 1944, 1945, 1946}
	for doctrine, want := range map[string][7]float64{
		"us":    {100, 5, 10, 30, 60, 75, 75},
		"":      {100, 5, 10, 30, 60, 75, 75},
		"japan": {100, 2, 4, 6, 8, 10, 10},
	} {
		for index, year := range years {
			if got := rulesForDoctrine(doctrine, year, false).RadarCAPChance; got != want[index] {
				t.Fatalf("%s %d 年雷达引导成功率应为 %v，实际 %v", doctrine, year, want[index], got)
			}
		}
	}
	// 远距离交战的鱼雷减半只压美军。
	if !rulesForDoctrine("japan", 1942, false).OxygenTorpedo || rulesForDoctrine("us", 1944, false).OxygenTorpedo {
		t.Fatal("远距离鱼雷免减半应只属于日军")
	}
}

func TestVisibleFleetsHeavyAAUsesDoctrine(t *testing.T) {
	state := State{
		Doctrines: map[string]string{"A": "us", "B": "japan"},
		Units: map[string]*Unit{
			"a-bb-1": {ID: "a-bb-1", FleetID: "US", Faction: "A", Type: "BB", Coord: "0101", Card: ShipCard{HeavyAA: 12}},
			"a-ca-1": {ID: "a-ca-1", FleetID: "US", Faction: "A", Type: "CA", Coord: "0101", Card: ShipCard{HeavyAA: 8}},
			"b-bb-1": {ID: "b-bb-1", FleetID: "IJN", Faction: "B", Type: "BB", Coord: "0202", Card: ShipCard{HeavyAA: 20}},
		},
	}
	for _, test := range []struct {
		faction string
		want    float64
		divisor float64
	}{{"A", 10, 2}, {"B", 5, 4}} {
		fleets := VisibleFleets(state, test.faction)
		var fleet *FleetGroup
		for index := range fleets {
			if fleets[index].Faction == test.faction {
				fleet = &fleets[index]
				break
			}
		}
		if fleet == nil {
			t.Fatalf("%s 应有一支己方舰队，实际 %+v", test.faction, fleets)
		}
		if fleet.EffectiveHeavyAA != test.want || fleet.HeavyAADivisor != test.divisor {
			t.Fatalf("%s 有效重防空/除数应为 %.1f/%.1f，实际 %.1f/%.1f", test.faction, test.want, test.divisor, fleet.EffectiveHeavyAA, fleet.HeavyAADivisor)
		}
	}
}

// 对手阵营只在一处算：以前每个文件各写一遍 "B"; if faction=="B" {"A"}。
func TestOpposingFaction(t *testing.T) {
	if got := opposingFaction("A"); got != "B" {
		t.Fatalf("A 的对手应为 B，实际 %q", got)
	}
	if got := opposingFaction("B"); got != "A" {
		t.Fatalf("B 的对手应为 A，实际 %q", got)
	}
	if got := opposingFaction("C"); got != "" {
		t.Fatalf("未知阵营不该凭空造出对手，实际 %q", got)
	}
}
