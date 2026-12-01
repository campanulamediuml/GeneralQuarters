package bot

import (
	"fmt"

	"generalquarters/internal/game"
)

type Profile struct {
	Name           string
	ReconGroups    int
	CAPPerCarrier  int
	MinimumStrike  int
	MaximumStrike  int
	SearchHeadings map[string][]string
	OperatingAreas map[string]string
	PatrolAreas    map[string][]string
	ObjectiveAreas map[string]string
	TargetValues   map[string]int
}

type HeuristicStrategy struct {
	profile Profile
}

func NewStrategy(name string) (*HeuristicStrategy, error) {
	profile, err := profileByName(name)
	if err != nil {
		return nil, err
	}
	return &HeuristicStrategy{profile: profile}, nil
}

func (s *HeuristicStrategy) Name() string { return s.profile.Name }

func (s *HeuristicStrategy) Plan(snapshot *Snapshot, memory *Memory) []game.Order {
	memory.Update(snapshot)
	memory.MarkTargeted(snapshot.Aviation.Tasks)
	if snapshot.Phase == game.PhaseDeploy || snapshot.Entry.Deploying {
		memory.Rationale = "在合法区域部署编队与潜艇"
		orders := s.planDeployment(snapshot)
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
		if target.fleet.FleetID != "" {
			memory.Rationale = "优先评估对" + target.fleet.FleetName + "（" + target.fleet.FleetID + "）的空袭，同时维持侦察和CAP"
		} else {
			memory.Rationale = "优先压制敌方机场" + target.airfield.Name + "（" + target.airfield.Coord + "），同时维持侦察和CAP"
		}
	}
	if !serviceOpen(snapshot) {
		memory.Rationale = "航空作业窗口关闭，保持舰队行动并等待"
	}
	used := map[string]bool{}
	orders := s.planMovement(snapshot, memory)
	orders = append(orders, s.planRecon(snapshot, memory, used)...)
	orders = append(orders, s.planStrikes(snapshot, used)...)
	orders = append(orders, s.planCAP(snapshot, used)...)
	orders = append(orders, planExistingCycles(snapshot)...)
	return orders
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
	case "default":
		return Profile{
			Name: "default", ReconGroups: 6, CAPPerCarrier: 2, MinimumStrike: 2, MaximumStrike: 12,
			SearchHeadings: map[string][]string{"A": {"E", "NE", "SE"}, "B": {"W", "NW", "SW"}},
			OperatingAreas: map[string]string{}, ObjectiveAreas: map[string]string{},
			TargetValues: map[string]int{"carrier": 120, "battleship": 60, "heavy_cruiser": 35},
		}, nil
	default:
		return Profile{}, fmt.Errorf("未知Bot策略变体：%s", name)
	}
}

func serviceOpen(snapshot *Snapshot) bool {
	return snapshot.Clock == nil || snapshot.Clock.ServiceOpen
}
