package game

// AircraftState 是舰载机与岸基飞机共有的任务、燃料、挂载和战斗状态。
// 匿名字段让两类飞机保留现有字段访问与平铺 JSON，同时共用同一套算法。
type AircraftState struct {
	ID                 string  `json:"id"`
	DefinitionID       string  `json:"definition_id"`
	Faction            string  `json:"faction"`
	Model              string  `json:"model"`
	Kind               string  `json:"kind"`
	Skill              string  `json:"skill"`
	Picture            string  `json:"picture"`
	PictureMode        string  `json:"picture_mode"`
	Status             string  `json:"status"`
	Strength           int     `json:"strength"`
	MaxRange           int     `json:"max_range"`
	BaseRange          int     `json:"base_range"`
	Fuel               Fuel    `json:"fuel"`
	Loadout            Loadout `json:"loadout"`
	TankDropped        bool    `json:"tank_dropped"`
	Bombed             bool    `json:"bombed"`
	LoadoutManual      bool    `json:"loadout_manual"`
	Unloading          bool    `json:"unloading"`
	RemainingRange     int     `json:"remaining_range"`
	AirCombat          int     `json:"air_combat"`
	AntiShip           int     `json:"anti_ship"`
	AntiShipTorpedo    int     `json:"anti_ship_torpedo,omitempty"` // 挂鱼雷专用的对舰值；0 表示机型没单独设置（该字段出现之前的老存档也是 0），挂鱼雷仍用 AntiShip
	AntiGround         int     `json:"anti_ground"`
	BombCapable        bool    `json:"bomb_capable"`
	AirfieldOnly       bool    `json:"airfield_only"`
	TorpedoCapable     bool    `json:"torpedo_capable"`
	HighAltitudeBomber bool    `json:"high_altitude_bomber"`
	Seaplane           bool    `json:"seaplane"`
	Biplane            bool    `json:"biplane,omitempty"`
	// CruiseKts 是巡航节速（JSON 可配，没配按机型默认：普通 150、水机 125、双翼机 75）；
	// SpeedAcc 是小数速度的凑整累加器，SpeedTurn/SpeedSteps 保证同一回合内步数只算一次。
	CruiseKts        int    `json:"cruise_kts,omitempty"`
	SpeedAcc         int    `json:"speed_acc,omitempty"`
	SpeedTurn        int    `json:"speed_turn,omitempty"`
	SpeedSteps       int    `json:"speed_steps,omitempty"`
	SingleSeat       *bool  `json:"single_seat,omitempty"`
	TaskID           string `json:"task_id"`
	TaskKind         string `json:"task_kind"`
	Priority         int    `json:"priority"`
	TaskLane         int    `json:"task_lane"`
	Coord            string `json:"coord"`
	OriginCoord      string `json:"origin_coord"`
	TargetCoord      string `json:"target_coord"`
	TargetFleetID    string `json:"target_fleet_id"`
	CoverUnitID      string `json:"cover_unit_id"`
	PatrolCoord      string `json:"patrol_coord"`
	Heading          string `json:"heading"`
	SectorWidth      int    `json:"sector_width"`
	ReconRadius      int    `json:"recon_radius"`
	ReconDistance    int    `json:"recon_distance"`
	ReconRadiusLimit int    `json:"recon_radius_limit"`
	Returning        bool   `json:"returning"`
	Engaged          bool   `json:"engaged"`
	// Striking 是接敌之后的第二步：编队已经进入目标上空，下一回合才发起空袭（规则书 11.2）。
	// Engaged 只表示“接敌成功、下一步进入目标上空”；两个标记都只在 Engaged 为真时有意义。
	Striking          bool   `json:"striking"`
	SearchHeading     string `json:"search_heading"`
	SearchTurns       int    `json:"search_turns"`
	WarnedIntercept   bool   `json:"warned_intercept"`
	OpportunityAttack bool   `json:"opportunity_attack"`
	// CoverFleetID 是掩护对象舰队（FleetKey）：舰队里某艘沉了仍跟随舰队其他舰，舰队全灭才解除。
	CoverFleetID string `json:"cover_fleet_id,omitempty"`
	// AmmoOut 表示这架战斗机本次出动已经打空弹药：仍随队飞行、仍是敌方目标，
	// 但开火不再造成命中；本场空战结束就脱离返航，落地整备后才清掉。
	AmmoOut bool `json:"ammo_out,omitempty"`
	// LossCause 记录算子被摧毁的原因（air 空战与防空击落 / ground 地面被毁 / sunk 随舰损失 / other 缺油与事故），
	// 只用于终局损失台账拆分，不参与任何结算。
	LossCause       string  `json:"loss_cause,omitempty"`
	TrackingFleetID string  `json:"tracking_fleet_id"`
	Damaged         bool    `json:"damaged"`
	Maintenance     int     `json:"maintenance"`
	OnCycle         bool    `json:"on_cycle"`
	CycleKind       string  `json:"cycle_kind"`
	CycleTaskID     string  `json:"cycle_task_id"`
	CycleHeading    string  `json:"cycle_heading"`
	CycleSector     int     `json:"cycle_sector"`
	CycleTarget     string  `json:"cycle_target"`
	CycleLoadout    Loadout `json:"cycle_loadout"`
	CycleOptOut     bool    `json:"cycle_opt_out"`
	DeckCycle       bool    `json:"deck_cycle"`
	NightWarned     bool    `json:"night_warned"`
	// Disperse 只控制攻击任务是否分批升空，不影响投弹目标权重。
	Disperse bool `json:"disperse"`
}

// Aircraft 让任务、接敌和可见性算法同时接受舰载机与岸基飞机。
type Aircraft interface {
	Core() *AircraftState
	Range() int
	ReturnDistance(State) int
}

func (a *AirUnit) Core() *AircraftState {
	if a == nil {
		return nil
	}
	return &a.AircraftState
}

func (a *AirfieldAirUnit) Core() *AircraftState {
	if a == nil {
		return nil
	}
	return &a.AircraftState
}

func aircraftTaskMembers(state *State, taskID string) []Aircraft {
	members := []Aircraft{}
	forEachTaskAircraft(state, taskID, func(aircraft Aircraft) {
		members = append(members, aircraft)
	})
	return members
}

func forEachTaskAircraft(state *State, taskID string, visit func(Aircraft)) {
	forEachAircraft(state, func(aircraft Aircraft) {
		if aircraft.Core().TaskID == taskID {
			visit(aircraft)
		}
	})
}

func forEachAircraft(state *State, visit func(Aircraft)) {
	for _, id := range sortedAirUnitIDs(*state) {
		if aircraft := state.Aircraft[id]; aircraft != nil {
			visit(aircraft)
		}
	}
	for _, id := range sortedGroundAirIDsAll(*state) {
		if aircraft := state.GroundAir[id]; aircraft != nil {
			visit(aircraft)
		}
	}
}
