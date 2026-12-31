package bot

import (
	"fmt"

	"generalquarters/internal/game"
)

type FleetAssignment struct {
	Role          string
	Area          string
	SearchCenter  string
	EscortFleetID string
	Objective     string
}

type Profile struct {
	Name                 string
	Campaign             string
	ReconGroups          int
	CAPPerCarrier        int
	MinimumStrike        int
	MaximumStrike        int
	NightSafetyMargin    int
	OpposingStrikeRadius int
	StrikeRangeMargin    int
	BomberReconLimit     int
	NightSeaplaneRecon   bool
	SearchHeadings       map[string][]string
	OperatingAreas       map[string]string
	PatrolAreas          map[string][]string
	ObjectiveAreas       map[string]string
	TargetValues         map[string]int
	FleetAssignments     map[string]FleetAssignment
}

type HeuristicStrategy struct {
	profile Profile
	// marianasJapanDoctrineOverride 非空时强制历史马里亚纳日军采用指定航母战术，用于对比测试。
	marianasJapanDoctrineOverride string
	// marianasJapanMemory 是本轮规划用到的记忆，供不带 memory 参数的目标选择函数读取战术状态。
	marianasJapanMemory *Memory
}

func NewStrategy(name string) (*HeuristicStrategy, error) {
	profile, err := profileByName(name)
	if err != nil {
		return nil, err
	}
	return &HeuristicStrategy{profile: profile}, nil
}

func (s *HeuristicStrategy) Name() string { return s.profile.Name }

func (s *HeuristicStrategy) ShouldEnter(snapshot *Snapshot, memory *Memory) bool {
	if s.midwayUS() {
		return s.midwayUSShouldEnter(snapshot, memory)
	}
	return true
}

func (s *HeuristicStrategy) Plan(snapshot *Snapshot, memory *Memory) []game.Order {
	memory.Update(snapshot)
	updateObjectiveEstimates(snapshot, memory)
	s.updateCoralJapanOperation(snapshot, memory)
	s.updateMarianasHistoricalJapanOperation(snapshot, memory)
	s.updateMarianasHistoricalUSOperation(snapshot, memory)
	memory.MarkTargeted(snapshot.Aviation.Tasks)
	if s.santaCruzJapan() {
		s.updateSantaCruzJapanOperation(snapshot, memory)
	}
	if snapshot.Phase == game.PhaseDeploy || snapshot.Entry.Deploying {
		memory.Rationale = "部署编队，并按战役计划布置潜艇巡逻线"
		if s.symmetricJapan() {
			memory.Rationale = "保持航母护航，组织水面炮击与雷击分队"
			return s.planSymmetricJapanDeployment(snapshot)
		}
		orders := s.planDeploymentWithMemory(snapshot, memory)
		if snapshot.Entry.Deploying {
			orders = append(orders, game.Order{Type: "CONFIRM_ENTRY"})
		}
		return orders
	}
	if snapshot.Entry.Locked {
		return nil
	}
	memory.Rationale = "保持推进、侦察和CAP"
	if target, ok := s.selectStrikeTarget(snapshot); ok {
		if target.supplyClearance {
			memory.Rationale = "优先用舰载机清除" + target.airfield.Name + "（" + target.airfield.Coord + "）的敌方滩头物资，同时维持CAP"
		} else if target.fleet.FleetID != "" {
			memory.Rationale = "优先评估对" + target.fleet.FleetName + "（" + target.fleet.FleetID + "）的空袭，同时维持侦察和CAP"
		} else {
			memory.Rationale = "优先压制敌方机场" + target.airfield.Name + "（" + target.airfield.Coord + "），同时维持侦察和CAP"
		}
	}
	if !serviceOpen(snapshot) {
		memory.Rationale = "航空作业窗口关闭，保持舰队行动并等待"
	}
	if s.santaCruzJapan() && memory.SantaCruzJapan != nil {
		memory.Rationale = santaCruzJapanPhaseRationale(memory.SantaCruzJapan.Phase)
	}
	if s.coralJapan() {
		memory.Rationale = coralJapanPhaseRationale(memory.CoralJapan)
	}
	if s.marianasHistoricalJapanSnapshot(snapshot) && memory.MarianasHistoricalJapan != nil {
		memory.Rationale = marianasHistoricalJapanRationale(memory.MarianasHistoricalJapan)
	}
	if s.marianasHistoricalUSSnapshot(snapshot) && memory.MarianasHistoricalUS != nil {
		memory.Rationale = marianasHistoricalUSRationale(memory.MarianasHistoricalUS)
	}
	if s.symmetricJapan() {
		memory.Rationale = symmetricJapanRationale(snapshot)
	}
	if s.symmetricUS() {
		memory.Rationale = symmetricUSRationale(snapshot)
	}
	used := map[string]bool{}
	orders := s.planMovement(snapshot, memory)
	orders = append(orders, s.planCarrierWindHeading(snapshot, memory)...)
	orders = append(orders, s.planRecon(snapshot, memory, used)...)
	if s.usesCampaignDoctrine() {
		orders = append(orders, s.planCAP(snapshot, used)...)
		orders = append(orders, s.planSurfaceCover(snapshot, memory, used)...)
		orders = append(orders, s.planCoralJapanBeachCover(snapshot, memory, used)...)
		orders = append(orders, s.planCoralJapanTransfers(snapshot, used)...)
		orders = append(orders, s.planSantaCruzUSTransfers(snapshot, used)...)
		orders = append(orders, s.planSantaCruzJapanTransfers(snapshot, used)...)
		orders = append(orders, s.planMarianasHistoricalJapanTransfers(snapshot, used)...)
		orders = append(orders, s.planStrikesWithMemory(snapshot, used, memory)...)
		orders = append(orders, s.planCoralUSTransfers(snapshot, used)...)
	} else {
		orders = append(orders, s.planStrikesWithMemory(snapshot, used, memory)...)
		orders = append(orders, s.planCAP(snapshot, used)...)
	}
	orders = append(orders, s.planExistingCycles(snapshot)...)
	return dropAirOrdersOnWithdrawingFleets(snapshot, orders)
}

func profileByName(name string) (Profile, error) {
	switch name {
	case "", "coral", "_coral_real":
		return Profile{
			Name: "coral", ReconGroups: 8, CAPPerCarrier: 2, MinimumStrike: 2, MaximumStrike: 16,
			SearchHeadings: map[string][]string{"A": {"E", "NE", "SE", "NW"}, "B": {"W", "SW", "NW", "SE"}},
			OperatingAreas: map[string]string{"A": "2119", "B": "1830"},
			PatrolAreas:    map[string][]string{"A": {"2119", "1722", "2416"}, "B": {"1830", "2234", "1426"}},
			ObjectiveAreas: map[string]string{"A": "2230", "B": "1611"},
			TargetValues:   map[string]int{"carrier": 120, "battleship": 60, "heavy_cruiser": 35},
		}, nil
	case "coral_japan":
		return Profile{
			Name: "coral_japan", Campaign: "coral_japan",
			ReconGroups: 12, CAPPerCarrier: 2, MinimumStrike: 3, MaximumStrike: 24,
			NightSafetyMargin: 6, OpposingStrikeRadius: 8, StrikeRangeMargin: 0, NightSeaplaneRecon: true,
			SearchHeadings: map[string][]string{"B": {"SE", "SW", "W"}},
			OperatingAreas: map[string]string{"B": "2232"},
			PatrolAreas:    map[string][]string{"B": {"2536", "2732", "2326", "2840"}},
			ObjectiveAreas: map[string]string{"B": "1611"},
			TargetValues:   map[string]int{"carrier": 120, "battleship": 60, "heavy_cruiser": 35},
			FleetAssignments: map[string]FleetAssignment{
				"MO":  {Role: "main", Area: "2232", SearchCenter: "2840"},
				"6S":  {Role: "escort_carrier", Area: "1424", SearchCenter: "2424", EscortFleetID: "6DS", Objective: "1611"},
				"6DS": {Role: "transport", Area: "1611", Objective: "1611"},
			},
		}, nil
	case "coral_us":
		return Profile{
			Name: "coral_us", Campaign: "coral_us",
			ReconGroups: 12, CAPPerCarrier: 3, MinimumStrike: 3, MaximumStrike: 24,
			NightSafetyMargin: 6, OpposingStrikeRadius: 10, StrikeRangeMargin: 0, BomberReconLimit: 2, NightSeaplaneRecon: true,
			SearchHeadings: map[string][]string{"A": {"NW", "NE", "E", "W"}},
			OperatingAreas: map[string]string{"A": "2420"},
			PatrolAreas:    map[string][]string{"A": {"2022", "2119", "2226", "2430", "1818", "2020"}},
			ObjectiveAreas: map[string]string{"A": "1611"},
			TargetValues:   map[string]int{"carrier": 120, "battleship": 60, "heavy_cruiser": 35},
			FleetAssignments: map[string]FleetAssignment{
				"TF17": {Role: "main", Area: "3638", SearchCenter: "2028", Objective: "1611"},
				"TF11": {Role: "main", Area: "3638", SearchCenter: "2232", Objective: "1611"},
				"TF44": {Role: "surface_raider", Area: "3634", SearchCenter: "1922", Objective: "1611"},
			},
		}, nil
	case "midway_japan":
		return Profile{
			Name: "midway_japan", Campaign: "midway_japan",
			ReconGroups: 12, CAPPerCarrier: 3, MinimumStrike: 3, MaximumStrike: 22,
			NightSafetyMargin: 6, OpposingStrikeRadius: 8, StrikeRangeMargin: 0, NightSeaplaneRecon: false,
			SearchHeadings: map[string][]string{"B": {"E", "NE", "SE"}},
			OperatingAreas: map[string]string{"B": "2446"},
			PatrolAreas:    map[string][]string{"B": {"1862", "2466", "3062"}},
			ObjectiveAreas: map[string]string{"B": "2458"},
			TargetValues:   map[string]int{"carrier": 120, "battleship": 60, "heavy_cruiser": 35},
			FleetAssignments: map[string]FleetAssignment{
				"KIDO_BUTAI": {Role: "main", Area: "2458", SearchCenter: "2462", Objective: "2458"},
				"KONDO":      {Role: "escort_carrier", Area: "2458", SearchCenter: "2458", EscortFleetID: "TANAKA", Objective: "2458"},
				"TANAKA":     {Role: "transport", Area: "2458", Objective: "2458"},
			},
		}, nil
	case "midway_us":
		return Profile{
			Name: "midway_us", Campaign: "midway_us",
			ReconGroups: 12, CAPPerCarrier: 3, MinimumStrike: 3, MaximumStrike: 32,
			NightSafetyMargin: 6, OpposingStrikeRadius: 10, StrikeRangeMargin: 0, BomberReconLimit: 2, NightSeaplaneRecon: true,
			SearchHeadings: map[string][]string{"A": {"W", "NW", "SW"}},
			OperatingAreas: map[string]string{"A": "1660"},
			PatrolAreas: map[string][]string{"A": {
				"1942", "2443", "2942", "1646", "2147", "2747",
				"3246", "1851", "2451", "3051", "2154", "2754",
			}},
			ObjectiveAreas: map[string]string{"A": "2458"},
			TargetValues:   map[string]int{"carrier": 120, "battleship": 60, "heavy_cruiser": 35},
			FleetAssignments: map[string]FleetAssignment{
				"TF16": {Role: "main", Area: "1660", SearchCenter: "2442", Objective: "2458"},
				"TF17": {Role: "main", Area: "1760", SearchCenter: "2442", Objective: "2458"},
			},
		}, nil
	case "santa_cruz_us":
		return Profile{
			Name: "santa_cruz_us", Campaign: "santa_cruz_us",
			ReconGroups: 16, CAPPerCarrier: 3, MinimumStrike: 3, MaximumStrike: 28,
			NightSafetyMargin: 6, OpposingStrikeRadius: 10, StrikeRangeMargin: 0, BomberReconLimit: 2, NightSeaplaneRecon: true,
			SearchHeadings: map[string][]string{"A": {"NW", "NE", "W"}},
			OperatingAreas: map[string]string{"A": "4147"},
			PatrolAreas: map[string][]string{"A": {
				"3220", "3423", "2916", "2221",
				"2624", "2431", "2834", "3235",
			}},
			ObjectiveAreas: map[string]string{"A": "3725"},
			TargetValues:   map[string]int{"carrier": 120, "battleship": 60, "heavy_cruiser": 35},
			FleetAssignments: map[string]FleetAssignment{
				"TF16":       {Role: "main", Area: "4647", SearchCenter: "2635", Objective: "3725"},
				"TF17":       {Role: "main", Area: "4648", SearchCenter: "2635", Objective: "3725"},
				"TF64":       {Role: "surface_raider", Area: "4833", SearchCenter: "3121", Objective: "3725"},
				"TF-COPAHEE": {Role: "ferry_carrier", Area: "4838", SearchCenter: "3535", Objective: "3725"},
				"TF62.4":     {Role: "transport", Area: "3725", Objective: "3725"},
				"TF-CONVOY":  {Role: "transport", Area: "3725", Objective: "3725"},
			},
		}, nil
	case "santa_cruz_japan":
		return Profile{
			Name: "santa_cruz_japan", Campaign: "santa_cruz_japan",
			ReconGroups: 16, CAPPerCarrier: 2, MinimumStrike: 3, MaximumStrike: 26,
			NightSafetyMargin: 6, OpposingStrikeRadius: 9, StrikeRangeMargin: 0, BomberReconLimit: 2, NightSeaplaneRecon: true,
			SearchHeadings: map[string][]string{"B": {"SE", "SW", "E"}},
			OperatingAreas: map[string]string{"B": "2634"},
			PatrolAreas: map[string][]string{"B": {
				"4340", "4038", "3736", "3538", "4643",
				"4533", "4229", "4028", "3927", "4735",
			}},
			ObjectiveAreas: map[string]string{"B": "3624"},
			TargetValues:   map[string]int{"carrier": 120, "battleship": 60, "heavy_cruiser": 35},
			FleetAssignments: map[string]FleetAssignment{
				"NAGUMO":        {Role: "main", Area: "1731", SearchCenter: "3937", Objective: "3725"},
				"CARVDIV2":      {Role: "carrier_div2", Area: "1222", SearchCenter: "3937", Objective: "3725"},
				"VANGUARD":      {Role: "vanguard", Area: "1729", SearchCenter: "3937", Objective: "3725"},
				"KONDO":         {Role: "kondo", Area: "1321", SearchCenter: "3725", Objective: "3725"},
				"TOKYO-EXPRESS": {Role: "transport", Area: "3624", Objective: "3624"},
				"RABAUL-CONVOY": {Role: "transport", Area: "3624", Objective: "3624"},
			},
		}, nil
	case "symmetric_japan", "_symmetric_japan":
		return Profile{
			Name: "symmetric_japan", Campaign: "symmetric_japan",
			// 航母白天守在屏卫距离、夜里拉开，美军打击半径够不着：CAP 只留薄薄一层（有来袭敌机时 planCAP 会加一倍）。
			ReconGroups: 12, CAPPerCarrier: 1, MinimumStrike: 8, MaximumStrike: 32,
			NightSafetyMargin: 6, OpposingStrikeRadius: 9, StrikeRangeMargin: 0, NightSeaplaneRecon: true,
			SearchHeadings: map[string][]string{"B": {"SE", "E", "NE", "SW"}},
			OperatingAreas: map[string]string{"B": "1717"},
			PatrolAreas:    map[string][]string{"B": {"1519", "1915", "1818", "1618"}},
			ObjectiveAreas: map[string]string{"B": symmetricJapanObjectiveCoord},
			TargetValues:   map[string]int{"carrier": 120, "battleship": 60, "heavy_cruiser": 35},
			// 任务区要填开阔水面：Bot 不把浅滩当目的地，填了也只能停在旁边。
			FleetAssignments: map[string]FleetAssignment{
				"B-CV1":   {Role: "main", Area: "1519", SearchCenter: "2526", Objective: symmetricJapanObjectiveCoord},
				"B-CV2":   {Role: "main", Area: "1915", SearchCenter: "2625", Objective: symmetricJapanObjectiveCoord},
				"B-SF":    {Role: "surface", Area: "1718", SearchCenter: "2525", Objective: symmetricJapanObjectiveCoord},
				"B-TORP":  {Role: "surface", Area: "2018", SearchCenter: "2626", Objective: symmetricJapanObjectiveCoord},
				"B-TORP2": {Role: "surface", Area: "1820", SearchCenter: "2726", Objective: symmetricJapanObjectiveCoord},
				"B-TORP3": {Role: "surface", Area: "1618", SearchCenter: "2526", Objective: symmetricJapanObjectiveCoord},
				"B-TR1":   {Role: "transport", Area: symmetricJapanObjectiveCoord, Objective: symmetricJapanObjectiveCoord},
				"B-TR2":   {Role: "transport", Area: symmetricJapanObjectiveCoord, Objective: symmetricJapanObjectiveCoord},
			},
		}, nil
	case "symmetric_us", "_symmetric_us":
		return Profile{
			Name: "symmetric_us", Campaign: "symmetric_us",
			// 美军倾向 CAP：平时每艘航母 6 架（日军 1 架）；侦察确认日军航母后加到 9 架，发现大机群全军升空（见 planCAP）。
			ReconGroups: 10, CAPPerCarrier: 6, MinimumStrike: 8, MaximumStrike: 24,
			NightSafetyMargin: 6, OpposingStrikeRadius: 11, StrikeRangeMargin: 1, NightSeaplaneRecon: true,
			SearchHeadings: map[string][]string{"A": {"NW", "W", "SW", "NE"}},
			OperatingAreas: map[string]string{"A": "2424"},
			PatrolAreas:    map[string][]string{"A": {"2522", "2226", "2323", "2426"}},
			ObjectiveAreas: map[string]string{"A": symmetricUSObjectiveCoord},
			TargetValues:   map[string]int{"carrier": 120, "battleship": 60, "heavy_cruiser": 35},
			// 每支战斗舰队都要有任务区：没有的会在四个巡逻点之间轮换，相隔 5–8 格、每 8 回合换一个，走到半路就掉头。
			FleetAssignments: map[string]FleetAssignment{
				"A-CV1": {Role: "main", Area: "2522", SearchCenter: "1515", Objective: symmetricUSObjectiveCoord},
				"A-CV2": {Role: "main", Area: "2226", SearchCenter: "1616", Objective: symmetricUSObjectiveCoord},
				"A-BB1": {Role: "surface", Area: "2424", SearchCenter: "1515", Objective: symmetricUSObjectiveCoord},
				"A-TR1": {Role: "transport", Area: symmetricUSObjectiveCoord, Objective: symmetricUSObjectiveCoord},
				"A-TR2": {Role: "transport", Area: symmetricUSObjectiveCoord, Objective: symmetricUSObjectiveCoord},
			},
		}, nil
	case "default":
		return Profile{
			Name: "default", ReconGroups: 6, CAPPerCarrier: 2, MinimumStrike: 2, MaximumStrike: 12,
			SearchHeadings: map[string][]string{"A": {"E", "NE", "SE"}, "B": {"W", "NW", "SW"}},
			OperatingAreas: map[string]string{}, ObjectiveAreas: map[string]string{},
			TargetValues: map[string]int{"carrier": 120, "battleship": 60, "heavy_cruiser": 35},
		}, nil
	case "marianas_japan":
		return Profile{
			Name: "marianas_japan", Campaign: "marianas_japan",
			ReconGroups: 14, CAPPerCarrier: 2, MinimumStrike: 3, MaximumStrike: 24,
			NightSafetyMargin: 8, OpposingStrikeRadius: 9, StrikeRangeMargin: 2, BomberReconLimit: 2, NightSeaplaneRecon: true,
			SearchHeadings: map[string][]string{"B": {"E", "NE", "SE"}},
			OperatingAreas: map[string]string{"B": "2555"},
			PatrolAreas:    map[string][]string{"B": {"1850", "2052", "3550", "3452"}},
			TargetValues:   map[string]int{"carrier": 120, "battleship": 60, "heavy_cruiser": 35},
			FleetAssignments: map[string]FleetAssignment{
				"TG1": {Role: "objective", Area: "3550", SearchCenter: "2863"},
				"TG2": {Role: "main", Area: "1850", SearchCenter: "3074"},
				"TG3": {Role: "main", Area: "2052", SearchCenter: "3074"},
				"TG4": {Role: "objective", Area: "3452", SearchCenter: "3162"},
				"TG5": {Role: "surface", Area: "3357", SearchCenter: "3162"},
			},
		}, nil
	case "marianas_us":
		return Profile{
			Name: "marianas_us", Campaign: "marianas_us",
			ReconGroups: 12, CAPPerCarrier: 2, MinimumStrike: 3, MaximumStrike: 24,
			NightSafetyMargin: 8, StrikeRangeMargin: 2,
			SearchHeadings: map[string][]string{"A": {"W", "NW", "SW"}},
			OperatingAreas: map[string]string{"A": "2555"},
			PatrolAreas:    map[string][]string{"A": {"1635", "2250", "3935", "3549"}},
			TargetValues:   map[string]int{"carrier": 120, "battleship": 60, "heavy_cruiser": 35},
			FleetAssignments: map[string]FleetAssignment{
				"TF58.1": {Role: "main", Area: "2353", SearchCenter: "4221"},
				"TF58.2": {Role: "main", Area: "3555", SearchCenter: "4221"},
				"TF58.3": {Role: "beach_support", Area: "2955", SearchCenter: "1023"},
				"TF58.4": {Role: "main", Area: "3250", SearchCenter: "4221"},
				"TF58.7": {Role: "surface_patrol", Area: "2957", SearchCenter: "1023"},
				"CVE1":   {Role: "landing_support", Area: "2755", SearchCenter: "1023", EscortFleetID: "TRN1", Objective: "2763"},
				"CVE2":   {Role: "landing_support", Area: "2955", SearchCenter: "1023", EscortFleetID: "TRN2", Objective: "2863"},
				"CVE3":   {Role: "landing_support", Area: "3155", SearchCenter: "4221", EscortFleetID: "TRN3", Objective: "3162"},
				"CVE4":   {Role: "landing_support", Area: "3055", SearchCenter: "4221"},
				"TF52":   {Role: "surface_patrol", Area: "2957", SearchCenter: "1023"},
				"TRN1":   {Role: "transport", Area: "2763"},
				"TRN2":   {Role: "transport", Area: "2863"},
				"TRN3":   {Role: "transport", Area: "3162"},
			},
		}, nil
	default:
		return Profile{}, fmt.Errorf("未知Bot策略变体：%s", name)
	}
}

func serviceOpen(snapshot *Snapshot) bool {
	return snapshot.Clock == nil || snapshot.Clock.ServiceOpen
}
