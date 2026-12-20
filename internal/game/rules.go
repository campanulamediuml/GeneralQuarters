package game

import "math"

// —— 阵营规则（doctrine）——
//
// 舰船和飞机的差异是**数据**（content/units 里每张卡自带数值），但还有一类差异是
// "这个国家怎么打仗"：修复率、无线电衰减、机场雷达表、夜战加成、每场空战的弹药耗尽率、
// 雷击火控成熟度……这些不是某艘船或某种飞机的属性，而是国家的。
//
// 以前这类规则散在十几个文件里，各写一遍 `Doctrines[faction] == "japan"` 或者干脆
// `Faction == "B"`。两个国家时能跑，但加第三个国家就得翻遍代码；更糟的是
// 同一个规则在两条代码路径上各写一份（夜间 70% 摔毁只写在航母降落里，
// 机场降落那条漏了 20%）——抽象缺失就会这样漏。
//
// 现在统一解析成一份 FactionRules，调用点只读字段：规则怎么变都改这一个文件。
// 注意 doctrine 来自剧本（`doctrines: {"A":"us","B":"japan"}`），不能拿内部代号 A/B 当国家。
const (
	DoctrineUS    = "us"
	DoctrineJapan = "japan"
)

// FactionRules 是一个阵营在当前剧本、当前年份、当前天色下的规则参数。
//
// 和年份/天色有关的项在解析时就结算好（例如"1944 年前的雷达火控惩罚"），
// 调用点不需要再判一次年份。
type FactionRules struct {
	Doctrine string

	// RepairChance 是损伤算子回机库后每回合的修复概率（%）。
	RepairChance float64
	// DamagedNoLightLoadChance 是损伤算子抛弃挂载后不获得轻载航程加成的概率（%）。
	DamagedNoLightLoadChance float64
	// RadioPenaltyPerHex 是无线电每 1hex 距离的成功率惩罚（%），按阵营和年份查表。
	RadioPenaltyPerHex float64
	// RadioSingleSeatMultiplier 是纯单座机编队额外承受的距离衰减系数。
	RadioSingleSeatMultiplier float64

	// AirfieldRadar 是机场对空雷达按距离 1..5 的探测率（%）。
	AirfieldRadar [5]float64
	// CapitalShipRadar 是航母/战列舰对空雷达按距离 1..5 的探测率（%）。
	CapitalShipRadar [5]float64
	// OtherRadar 是其余带雷达舰船的表；NoRadar 是没装雷达的单位 1hex 内的发现率。
	OtherRadar [5]float64
	NoRadar    [5]float64

	// AmmunitionDepletion 是战斗机每次开火后打空弹药的概率（%），
	// 每架每次开火独立判定：一场空战两轮就是两次，多波次来袭一场一场累积，日军打空得更快。
	AmmunitionDepletion float64

	// ElitePilotBonus：开战初期精锐机组，1942 年及以前日军机组掷 DC 时升一档（不改卡面数值）。
	ElitePilotBonus int
	// ReconBaseBonus：侦查看家的基础发现率加成（%）。美军无线电/雷达与情报体系更好，
	// 规则书给侦察基础值 +10%；日军为 0。
	ReconBaseBonus float64
	// AirRadarReconDetectBonus：本方对空雷达让敌方侦察机更容易被发现的加成（%）。
	AirRadarReconDetectBonus float64
	// ShortRangeEngagePenalty：攻击队剩余航程不足以返航时的突袭成功率惩罚（%）。
	ShortRangeEngagePenalty float64

	// DeckDestroyChance：非装甲航母被炮弹或炸弹命中后，独立判定甲板彻底报废的概率（%）。
	DeckDestroyChance float64
	// EarlyRadarPenalty：雷达火控还不成熟的年份里，雷击命中率的惩罚（%）。
	EarlyRadarPenalty float64
	// HeavyAALateBonus：后期重型防空命中率加成（%）。
	HeavyAALateBonus float64
	// HeavyAADivisor：舰队重型防空全队相加后的除数（美军 2，日军 4）。
	HeavyAADivisor float64
	// RadarCAPChance：雷达已截获的来袭编队每回合触发雷达引导 CAP 前出的概率（%），按阵营与年份查表；
	// 剧本未声明年份时不做判定。
	RadarCAPChance float64
	// OxygenTorpedo：日军九三式氧气鱼雷的射程优势——远距离交战时鱼雷命中率不吃 ×0.5，
	// 夜间突袭成功时从远处就开始放雷，齐射两轮。
	OxygenTorpedo bool
	// FleetLightAAMerge：航母能否并入同格舰队的最高轻防空。
	FleetLightAAMerge bool
	// DeckCycle：CAP／空中掩护／侦察的循环算子回收后留在甲板或跑道热加油整备，再直接放飞；
	// 关闭时走机库整备、提升或滑行、甲板或跑道待命、放飞的完整流程。
	DeckCycle bool
	// ArmedDiveBomberRecon：美军特色带弹侦察，俯冲轰炸机可挂炸弹（副油箱）执行扇面侦察，
	// 跟踪敌舰队至正常续航耗尽返航前俯冲投弹（跳过前段 CAP 与重防空，投弹后仅吃撤离轻防空与随机单机 CAP 的双骰劣势截击）。
	ArmedDiveBomberRecon bool
	// FleetCarrierRecovery：原母舰暂时不能降落时可换同舰队航母，紧急回收也可打断其起飞。
	FleetCarrierRecovery bool
	// DamagedDiversionCrash：受损飞机在实际降落到非出击母舰时因舰务协同失败坠毁。
	DamagedDiversionCrash bool

	// 水面战先手（突袭）判定里的阵营加成，单位是点数。
	SurpriseEliteBonus   int
	SurpriseNightBonus   int
	SurpriseTorpedoBonus int
	SurpriseRadarBonus   int
	SurpriseYearBonus    int
	// FailedSurpriseTorpedoChance：夜间日军雷击队突袭失败后仍抢先齐射一轮鱼雷的概率（%）。
	FailedSurpriseTorpedoChance float64
	// 战果宣称的夸大程度（战果迷雾）。每次空战、每次空袭各摇一个 [ClaimKillMin, ClaimKillMax] 的系数，
	// 乘在击落数或命中数上；ClaimMissHitChance 是没被命中的目标舰仍被报"命中"的概率（%）；
	// ClaimFakeDamageChance 是每艘被声称命中的舰被追加一条虚构战果（火灾/弹药爆炸/倾斜/沉没）的概率（%）；
	// ClaimVerifyBase / ClaimVerifyStep 是被侦察机或水面目视连续观测时，声称被核实为真实战果的基础概率（%）
	// 与每多观测一回合的增量（%）；最终成功率再乘观测机组的熟练度和目标所在格的天气、天色系数。
	// ClaimKillFloor 是空战声称里与真实战果无关的那层虚报：每次交战额外报「参战敌机数 × ClaimKillFloor」个击落
	// （小数部分按概率进位），打不下来也照报；日军明显比美军严重。
	ClaimKillMin          float64
	ClaimKillMax          float64
	ClaimKillFloor        float64
	ClaimMissHitChance    float64
	ClaimFakeDamageChance float64
	ClaimVerifyBase       float64
	ClaimVerifyStep       float64
}

// opposingFaction 返回对手阵营。规则里"敌方雷达/敌方 CAP"都得靠它，
// 不要在各处写 `enemy := "B"; if faction == "B" { enemy = "A" }`。
func opposingFaction(faction string) string {
	switch faction {
	case "A":
		return "B"
	case "B":
		return "A"
	}
	return ""
}

// doctrineOf 取阵营的 doctrine；剧本没配时返回空串（走中立规则）。
func doctrineOf(state State, faction string) string {
	if state.Doctrines == nil {
		return ""
	}
	return state.Doctrines[faction]
}

// rulesFor 解析某阵营在当前剧本/年份/天色下的规则参数。
func rulesFor(state State, faction string) FactionRules {
	return rulesForDoctrine(doctrineOf(state, faction), state.Year, state.Night)
}

// rulesForDoctrine 是规则表的唯一来源：国家差异和年份、天色的耦合都在这里结算。
func rulesForDoctrine(doctrine string, year int, night bool) FactionRules {
	// 默认（未配置 doctrine 的第三方/沙盘势力）走中立表：
	// 不做任何阵营加成，也不套用美日任何一方的特权。
	rules := FactionRules{
		Doctrine:                  doctrine,
		RepairChance:              10,
		DamagedNoLightLoadChance:  15,
		RadioPenaltyPerHex:        10,
		RadioSingleSeatMultiplier: 2,
		AirfieldRadar:             [5]float64{60, 40, 20, 0, 0},
		CapitalShipRadar:          [5]float64{60, 40, 20, 0, 0},
		OtherRadar:                [5]float64{60, 40, 20, 0, 0},
		NoRadar:                   [5]float64{30, 0, 0, 0, 0},
		AmmunitionDepletion:       10,
		DeckDestroyChance:         1,
		HeavyAADivisor:            2,
		RadarCAPChance:            100,
		ClaimKillMin:              1,
		ClaimKillMax:              1.5,
		ClaimMissHitChance:        20,
		ClaimFakeDamageChance:     25,
		ClaimVerifyBase:           50,
		ClaimVerifyStep:           25,
	}
	switch doctrine {
	case DoctrineJapan:
		rules.RepairChance = 3
		rules.DamagedNoLightLoadChance = 50
		rules.RadioPenaltyPerHex = 20
		rules.AirfieldRadar = [5]float64{80, 60, 40, 20, 0}
		rules.CapitalShipRadar = [5]float64{85, 65, 45, 25, 5}
		rules.AmmunitionDepletion = 20
		rules.ShortRangeEngagePenalty = 50
		rules.DeckDestroyChance = 10
		rules.SurpriseTorpedoBonus = 2
		rules.FailedSurpriseTorpedoChance = 25
		rules.HeavyAADivisor = 4
		rules.OxygenTorpedo = true
		rules.DamagedDiversionCrash = true
		// 日军飞行队的战果宣称夸大得更严重：一夜之间能"击沉"几十艘航母，第二天还能再报几十艘；
		// 判读能力弱，战果核实也更慢。
		rules.ClaimKillMin = 2
		rules.ClaimKillMax = 15
		rules.ClaimKillFloor = 0.3
		rules.ClaimMissHitChance = 50
		rules.ClaimFakeDamageChance = 50
		rules.ClaimVerifyBase = 25
		rules.ClaimVerifyStep = 12.5
		if night {
			rules.SurpriseNightBonus = 1
		}
		if year > 0 && year <= 1942 {
			// 开战初期的精锐机组：机型本身的数值不动，出手时给一次加成。
			rules.ElitePilotBonus = 1
			rules.SurpriseEliteBonus = 1
		}
	case DoctrineUS, "usa":
		rules.RepairChance = 10
		rules.RadioPenaltyPerHex = 10
		rules.AirfieldRadar = [5]float64{100, 80, 60, 40, 20}
		rules.CapitalShipRadar = [5]float64{90, 70, 50, 30, 10}
		rules.AirRadarReconDetectBonus = 20
		// 美军侦察基础值 +10%：舰载机、陆基侦察机、水面舰队瞭望三个入口共用这一个字段。
		rules.ReconBaseBonus = 10
		rules.DeckDestroyChance = 1
		rules.FleetLightAAMerge = true
		// 美军航母与机场的甲板/跑道热加油：循环值班的战斗机和侦察机回收后原地整备。
		rules.DeckCycle = true
		rules.ArmedDiveBomberRecon = true
		rules.FleetCarrierRecovery = true
		rules.SurpriseRadarBonus = 1
		rules.ClaimKillMin = 1
		rules.ClaimKillMax = 2
		rules.ClaimKillFloor = 0.08
		rules.ClaimMissHitChance = 10
		rules.ClaimFakeDamageChance = 10
		if year > 0 && year < 1944 {
			rules.EarlyRadarPenalty = 20
		}
		if year >= 1943 {
			rules.SurpriseYearBonus = 1
			rules.HeavyAALateBonus = 2
		}
	}
	rules.RadioPenaltyPerHex = radioPenaltyFor(doctrine, year)
	if doctrine == DoctrineUS || doctrine == "usa" {
		rules.RadioSingleSeatMultiplier = 1.5
	}
	// 雷达引导 CAP 的成熟度按阵营分表，只看年份：截获来袭编队后还要过这一道才会前出。
	rules.RadarCAPChance = radarCAPChanceFor(doctrine, year)
	return rules
}

func radioPenaltyFor(doctrine string, year int) float64 {
	if year <= 0 {
		if doctrine == DoctrineJapan {
			return 20
		}
		return 10
	}
	if doctrine == DoctrineJapan {
		switch {
		case year <= 1941:
			return 30
		case year == 1942:
			return 25
		default:
			return 20
		}
	}
	switch {
	case year <= 1941:
		return 10
	case year == 1942:
		return 8
	case year == 1943:
		return 6
	case year == 1944:
		return 4
	default:
		return 2
	}
}

// radarCAPChanceFor 是雷达引导 CAP 前出的年度成功率表（%）。
// 美军：1941 5% / 1942 10% / 1943 30% / 1944 60% / 1945 起 75%。
// 日军：1941–1945 每年 +2%（2/4/6/8/10%），1945 以后沿用 10%。
// 未声明年份（0）不做判定，视为 100%；未配置 doctrine 的势力走美军表。
func radarCAPChanceFor(doctrine string, year int) float64 {
	if year <= 0 {
		return 100
	}
	if doctrine == DoctrineJapan {
		chance := 2 * float64(year-1940)
		return math.Min(10, math.Max(2, chance))
	}
	switch {
	case year <= 1941:
		return 5
	case year == 1942:
		return 10
	case year == 1943:
		return 30
	case year == 1944:
		return 60
	default:
		return 75
	}
}

// AmmunitionDepletionChance 是战斗机每次开火后打空弹药的概率（%）。
// 不看兵力比：一场两轮的空战每架最多判两次，多波次空袭靠开火次数把 CAP 和护航一层层耗空。
func (r FactionRules) AmmunitionDepletionChance() float64 {
	return r.AmmunitionDepletion
}

// AirfieldRadarChance 返回机场对空雷达在某个距离上的探测率（%）。
func (r FactionRules) AirfieldRadarChance(distance int) float64 {
	if distance == 0 {
		distance = 1
	}
	if distance < 1 || distance > 5 {
		return 0
	}
	value := r.AirfieldRadar[distance-1]
	return math.Min(100, math.Max(0, value))
}
