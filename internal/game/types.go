package game

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// HangarAdvantageLevel 仅用于兼容旧船卡和存档；机库爆炸 DCT 现在按阵营、舰种和装甲属性决定。
type HangarAdvantageLevel int

func (l *HangarAdvantageLevel) UnmarshalJSON(data []byte) error {
	switch string(data) {
	case "true":
		*l = 2
		return nil
	case "false", "null":
		*l = 0
		return nil
	}
	var level int
	if err := json.Unmarshal(data, &level); err != nil {
		return err
	}
	*l = HangarAdvantageLevel(level)
	return nil
}

func (l HangarAdvantageLevel) MarshalJSON() ([]byte, error) {
	return json.Marshal(int(l))
}

type MapCell struct {
	Coord   string `json:"coord"`
	Terrain string `json:"terrain"`
	Weather string `json:"weather"`
	Name    string `json:"name"`
}

type MapDefinition struct {
	ID      string    `json:"id"`
	Version int       `json:"version"`
	Name    string    `json:"name"`
	Rows    int       `json:"rows"`
	Cols    int       `json:"cols"`
	Cells   []MapCell `json:"cells"`
	// ReefEdges 是暗礁：格子之间的红色边缘，写成 "0203-0204"（两格相邻，顺序不限）。
	// 舰队和潜艇都不能跨越；暗礁不占格子，格子本身仍是水。
	ReefEdges []string `json:"reef_edges,omitempty"`
	// Clouds 是天气层：行优先、每格一个字节，记这个 hex 压了几层云。
	// 0 晴 / 1 多云 / 2 降雨 / 3 层及以上风暴——层数没有上限，云飘过来叠多少算多少，
	// 每层各自独立移动，不会因为"目标格已经有云"就消散。
	// 开局只铺 1–3 层是为了顺手造出四种天气；之后全靠云自己飘。
	// 字节存层数，前端拿到的是档位串（见 CloudCells），二者别混。
	Clouds string `json:"clouds"`
	// board 是载入时编译出来的地形表（见 board.go）：运行期查地形不再扫 Cells。
	// 不进 JSON——UnmarshalJSON 解完会重新编译，所以从库里读出来也是就绪的。
	board *board
}

// MapForView 返回给前端的海图定义：天气层是服务端内部记账（每格一个字节的层数），
// 不进视图——前端看图只认 weather_cells 的档位串，别把控制字符塞进 JSON 里。
func MapForView(gameMap MapDefinition) MapDefinition {
	gameMap.Clouds = ""
	return gameMap
}

// DeployZone 是一个阵营的开局部署区：锚点 hex + 半径（六边形距离）。
// 区内的格子按地形过滤（暗礁/陆地/机场格按舰种规则排除），舰队在这些格子里随机出生。
type DeployZone struct {
	Faction string `json:"faction"`
	Anchor  string `json:"anchor"`
	Radius  int    `json:"radius"`
	// Group 非空时只供声明同一 zone_group 的舰队使用；留空保持阵营通用区兼容。
	Group string `json:"group,omitempty"`
}

type Deployment struct {
	ID   string `json:"id"`
	Unit string `json:"unit"`
	// Reserve 为 true 时，舰船与所属舰载机先作为待命部队保存；所属阵营之后用 BEGIN_ENTRY 主动进场。
	Reserve bool `json:"reserve,omitempty"`
	// Fixed 为 true 时保留 coord，且开局部署阶段禁止调整位置；开战后恢复正常移动。
	Fixed bool `json:"fixed,omitempty"`
	// ZoneGroup 限定舰队只能使用同 group 的部署区；留空使用本阵营全部区域。
	ZoneGroup string `json:"zone_group,omitempty"`
	// Ship 指向 content/units/ships/<ship>.json 的具名舰卡（如 "lexington"）；
	// 写了 Ship 就用那张卡，Unit 只作为回退的舰级模板。
	Ship    string `json:"ship"`
	Faction string `json:"faction"`
	Name    string `json:"name"`
	Coord   string `json:"coord"`
	// Coords 是随机出生区：写一组候选 hex，部署时按种子随机挑一个（同一舰队共用）。
	// 用于"双方随机搜索遭遇"的测试剧本。
	Coords []string `json:"coords"`
	// Box 是矩形随机出生区：按行列给一个范围，引擎自己展开成候选 hex（跳过陆地、暗礁和不可通行的格）。
	// 珊瑚海这种"日军在索罗门群岛方向、美军在新赫布里底方向随机出现"的剧本用它，
	// 免得把几十个候选 hex 一条条抄进 JSON。coord 与 coords 都为空时才生效。
	Box *DeployBox `json:"box"`
	// Near 让舰队贴着另一支已部署舰队生成（例如 TF44 在 TF17 西北 10 hex 内）。
	// 只有同一舰队的第一艘舰会选取坐标，后续舰沿用 fleetHomes。
	Near           *DeploymentNear `json:"near"`
	FleetID        string          `json:"fleet_id"`
	FleetName      string          `json:"fleet_name"`
	HangarCapacity int             `json:"hangar_capacity"`
	// InitialFuel / InitialOil 表示舰船进场时剩余的自身燃料和油轮可转运库存。
	// nil 表示装满对应船卡上限；只有船卡配置了对应容量时才能设置。
	InitialFuel *int `json:"initial_fuel,omitempty"`
	InitialOil  *int `json:"initial_oil,omitempty"`
	// Overrides 是剧本对单舰属性的覆盖：只覆盖显式写了的字段，没写的沿用单位库。
	// 珊瑚海这类"史实编成"需要按真实参数微调单舰（例如四艘航母统一甲板长度 8），
	// 与其为每艘舰复制一份单位定义，不如在部署里写覆盖。
	Overrides *DeploymentOverrides `json:"overrides"`
}

// DeploymentNear 是相对另一支舰队的出生区。
type DeploymentNear struct {
	FleetID     string `json:"fleet_id"`
	Direction   string `json:"direction"`
	MinDistance int    `json:"min_distance"`
	MaxDistance int    `json:"max_distance"`
}

// DeployBox 是矩形随机出生区，行列都是 1 起的包含边界。
type DeployBox struct {
	RowMin int `json:"row_min"`
	RowMax int `json:"row_max"`
	ColMin int `json:"col_min"`
	ColMax int `json:"col_max"`
}

// DeploymentOverrides 是单舰属性覆盖。全部用指针，nil 表示"沿用单位库"。
type DeploymentOverrides struct {
	Strength        *int                  `json:"strength"`
	DeckLength      *int                  `json:"deck_length"`
	HangarCapacity  *int                  `json:"hangar_capacity"`
	ElevatorCount   *int                  `json:"elevator_count"`
	HeavyAA         *float64              `json:"heavy_aa"`
	LightAA         *float64              `json:"light_aa"`
	MainGunCount    *int                  `json:"main_gun_count"`
	MainGunCaliber  *int                  `json:"main_gun_caliber"`
	DamageControl   *int                  `json:"damage_control"`
	SpeedClass      *string               `json:"speed_class"`
	Gunnery         *int                  `json:"gunnery"`
	ArmoredCarrier  *bool                 `json:"armored_carrier"`
	HangarAdvantage *HangarAdvantageLevel `json:"hangar_advantage"`
	FuelCapacity    *int                  `json:"fuel_capacity"`
}

type AirDeployment struct {
	ID      string `json:"id"`
	Unit    string `json:"unit"`
	Carrier string `json:"carrier"`
	// Skill 是这架舰载机的飞行员熟练度（rookie/regular/veteran/ace，留空按普通）。
	Skill string `json:"skill"`
}

type ScenarioDefinition struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
	Name    string `json:"name"`
	Map     string `json:"map"`
	// Units 指向单位库文件名（content/units/<Units>.json），为空时用 sandbox。
	Units       string `json:"units"`
	Description string `json:"description"`
	Year        int    `json:"year"`
	Night       bool   `json:"night"`
	// DayHours / TurnsPerDay 开启昼夜循环：开局时刻（小时，可带小数）与每天回合数。
	// TurnsPerDay 为 0 时不循环，夜间状态固定为 Night 字段（兼容老剧本）。
	DayHours    float64 `json:"day_hours"`
	TurnsPerDay int     `json:"turns_per_day"`
	Wind        string  `json:"wind"`
	// WindKnots 是风速（节），作用于飞机地速：顺风 +W、斜后 +W/3、斜前 −W/3、顶风 −W。
	// 0 表示用默认 15 节；剧本没有风向时不起作用。
	WindKnots int `json:"wind_knots,omitempty"`
	// WeatherTurns 是天气刷新间隔（0 = 静态天气）。
	WeatherTurns int               `json:"weather_turns"`
	Doctrines    map[string]string `json:"doctrines"`
	// DeployZones 是开局部署区：每方可配置多个锚点 + 半径，舰队在区内随机出生，
	// 部署阶段也只能在可用区内调整。没有配部署区的剧本直接进第 1 回合。
	DeployZones    []DeployZone         `json:"deploy_zones"`
	Deployments    []Deployment         `json:"deployments"`
	AirDeployments []AirDeployment      `json:"air_deployments"`
	Airfields      []AirfieldDefinition `json:"airfields"`
	// MaxTurns 是剧本回合上限，到达上限后按目标点判定胜负；0 表示不限。
	MaxTurns int `json:"max_turns"`
	// Objectives 是剧本胜利条件（DESIGN.md 49 行）。
	Objectives []Objective `json:"objectives"`
	// AircraftLossVP 覆盖单方航空算子损失给对方带来的 VP（键为损失方阵营 "A"/"B"）；
	// 未配置或 <= 0 时按通用规则每个航空算子 0.25 分计算。
	AircraftLossVP map[string]float64 `json:"aircraft_loss_vp,omitempty"`
	Timeline       *Timeline          `json:"timeline"`
	// FleetMaxShips 是整编时一支舰队允许的最大舰船数；0 表示按规则书的 20 艘。
	// 马里亚纳这种航母特混大队开局就 29 艘，剧本里放宽到 40 才有拆编的空间。
	FleetMaxShips int `json:"fleet_max_ships"`
	// UnloadInterval 是运输船卸货间隔；0 表示默认 3 回合。
	UnloadInterval int `json:"unload_interval,omitempty"`
	// EntryNotice 在待命舰队确认进场后向对手发送战略通报；是否附带概略方位由 EntryContactLevel 决定。
	EntryNotice bool `json:"entry_notice,omitempty"`
	// EntryContactLevel 让对手在进场时获得至少该等级的全部进场方舰队情报；0 表示不自动提供情报。
	EntryContactLevel int `json:"entry_contact_level,omitempty"`
	// DeployMinCarrierDistance 限制某阵营在开局/进场部署时，任意两支含航母编队之间的最小六边形距离（0 = 不限）。
	DeployMinCarrierDistance map[string]int `json:"deploy_min_carrier_distance,omitempty"`
	// WithdrawDirections 是各阵营的撤离方向（E/W/NE/…）：仅剩航母的编队或运输队卸空后，
	// 都朝这个方向驶向地图边缘。没配的阵营退回"离开地图中心"的通用逻辑。
	WithdrawDirections map[string]string `json:"withdraw_directions"`
	// SupplyBases 是各阵营的带锚补给基地（阵营 → 己方机场坐标）：运输船停留满卸载间隔后卸货，
	// 停船舰队与油轮也在这里补充燃料。没配的阵营没有补给基地，运输船只能往敌方机场投送。
	SupplyBases map[string][]string `json:"supply_bases,omitempty"`
	// Submarines 是剧本给各阵营配置的潜艇（【猎杀潜航】模块）：部署阶段自由摆 N 艘，
	// 另有 3 艘随机撒在地图里的预备潜艇。没配就是没有潜艇的常规对局。
	Submarines []SubmarineDeployment `json:"submarines"`
}

// SubmarineDeployment 是剧本里的潜艇编制：一个阵营 N 艘，共用一套卡面。
// 每艘潜艇按 Count 展开成独立的运行期单位（名字自动带 1、2… 序号）。
type SubmarineDeployment struct {
	Faction string `json:"faction"`
	// Count 是可部署的潜艇数（N），由剧本决定。
	Count int `json:"count"`
	// Name 是名称前缀；Count > 1 时自动变成"名称1、名称2"。
	Name    string `json:"name"`
	Picture string `json:"picture"`
	// MoveInterval 是随机巡逻节奏（每 N 回合挪 1 hex），留空按 6。
	MoveInterval int `json:"move_interval"`
}

// Submarine 是运行期的潜艇。它不属于任何舰队，也不进 state.Units：
// 潜艇战按自己的规则结算，不参与水面炮战、航空攻击和情报体系。
type Submarine struct {
	ID      string `json:"id"`
	Faction string `json:"faction"`
	Name    string `json:"name"`
	Picture string `json:"picture"`
	// Coord 为空表示部署阶段还没落位（Deployed=false）。
	Coord string `json:"coord"`
	// HomeCoord 是初始部署落点，随机巡逻不能离开其周围 2 hex。
	HomeCoord string `json:"home_coord"`
	// Reserve 是开局随机撒在地图里的预备潜艇：连本方也看不到、不能摆位。
	Reserve  bool `json:"reserve"`
	Deployed bool `json:"deployed"`
	// FirstMoveTurn 是开战时掷出的 1d6：第一次巡逻发生在第几回合。
	FirstMoveTurn int `json:"first_move_turn"`
	MoveInterval  int `json:"move_interval"`
	// Discovered 表示潜艇已经被某支舰队发现：只对该阵营显示，并被钉在原地。
	Discovered     bool   `json:"discovered"`
	DiscoveredBy   string `json:"discovered_by"`
	TrackedFleetID string `json:"tracked_fleet_id"`
}

// SubmarineBattle 是一次潜艇战的完整战报：交战双方的舰队与潜艇已经同格遭遇，
// 所以这张战报对两边公开。潜艇的实时位置仍然只在被发现后对舰队方显示。
type SubmarineBattle struct {
	ID               string `json:"id"`
	Turn             int    `json:"turn"`
	Coord            string `json:"coord"`
	SubmarineID      string `json:"submarine_id"`
	SubmarineName    string `json:"submarine_name"`
	SubmarineFaction string `json:"submarine_faction"`
	FleetID          string `json:"fleet_id"`
	FleetName        string `json:"fleet_name"`
	FleetFaction     string `json:"fleet_faction"`
	// SubRoll / FleetRoll 是双方加完修正的 d10 结果；SubPoints / FleetPoints 是差额归谁。
	SubRoll     int `json:"sub_roll"`
	FleetRoll   int `json:"fleet_roll"`
	SubPoints   int `json:"sub_points"`
	FleetPoints int `json:"fleet_points"`
	// PointsLeft 是执行一次最高档效果后剩余、且不再使用的点数。
	PointsLeft int `json:"points_left"`
	// Effects 是本次执行的效果文案。
	Effects []string `json:"effects"`
	// 鱼雷：打了几发、命中几次、打的谁。
	TorpedoShots     int    `json:"torpedo_shots"`
	TorpedoHits      int    `json:"torpedo_hits"`
	TorpedoShip      string `json:"torpedoed_ship,omitempty"`
	TorpedoShipType  string `json:"torpedoed_ship_type,omitempty"`
	TorpedoShipSunk  bool   `json:"torpedoed_ship_sunk"`
	SubmarineSunk    bool   `json:"submarine_sunk"`
	SubmarineEscaped bool   `json:"submarine_escaped"`
	Discovered       bool   `json:"discovered"`
	Summary          string `json:"summary"`
}

type UnitDefinition struct {
	ID string `json:"id"`
	// Faction 为空表示通用定义。美日同型舰船的角色卡不同（目前主要差在防空值），
	// 所以同一个 ID 允许多份按阵营区分的定义，部署时按所属阵营取用。
	Faction  string `json:"faction"`
	Type     string `json:"type"`
	Name     string `json:"name"`
	Strength int    `json:"strength"`
	// Picture 是兵牌剪影，相对 content/ 的路径，例如 misc/image/ship/new_orleans.png。
	// 素材放数据目录而不是打进前端包：换图、加船都不用重新构建前端。
	Picture string   `json:"picture"`
	Card    ShipCard `json:"card"`
}

type ShipCard struct {
	// Class 是舰级（"埃塞克斯级"、"克利夫兰级"…）。舰名会跨舰级重名——1942 年的
	// 阿斯托里亚是新奥尔良级重巡，1944 年那条是克利夫兰级轻巡——所以名册和兵牌都得
	// 带上舰级才分得清。为空时前端只显示舰种。
	Class string `json:"class"`
	// Picture 由舰船卡注入（来自 units/ships/*.json 顶层的 picture 字段），
	// 前端拿它当剪影蒙版；为空时回落到内置的按舰名映射。
	Picture string `json:"picture"`
	// Nation 是可选的国别标识（目前用于澳大利亚舰船的土黄色兵牌）；为空时按阵营上色。
	Nation         string  `json:"nation"`
	Gunnery        int     `json:"gunnery"`
	DamageControl  int     `json:"damage_control"`
	MainGunCount   int     `json:"main_gun_count"`
	MainGunCaliber float64 `json:"main_gun_caliber"`
	HeavyAA        float64 `json:"heavy_aa"`
	LightAA        float64 `json:"light_aa"`
	SurfaceRadar   bool    `json:"surface_radar"`
	AirRadar       bool    `json:"air_radar"`
	// FireControlRadar 是火控雷达（Mk.8 这类）：炮击最终命中率 ×1.5（降雨/风暴下再 ×1.5），对海搜索看 SurfaceRadar。
	// 用指针是为了区分"老存档没写"（nil → 回落到 SurfaceRadar）和"明确没有"（false）。
	FireControlRadar *bool  `json:"fire_control_radar,omitempty"`
	SpeedClass       string `json:"speed_class"`
	TorpedoSalvos    int    `json:"torpedo_salvos"`
	Aircraft         int    `json:"aircraft"`
	HangarCapacity   int    `json:"hangar_capacity"`
	DeckCapacity     int    `json:"deck_capacity"`
	ElevatorCount    int    `json:"elevator_count"`
	DepthCharges     int    `json:"depth_charges"`
	Cargo            int    `json:"cargo"`
	// FuelCapacity 是舰船自身燃料上限；0 / 未配置表示本场战役不限燃料。
	FuelCapacity int `json:"fuel_capacity,omitempty"`
	// OilCapacity 是油轮可转运给其他舰船的燃油库存上限，与自身燃料和运输货物分开。
	OilCapacity    int  `json:"oil_capacity,omitempty"`
	ArmoredCarrier bool `json:"armored_carrier"`
	// HangarAdvantage 仅为旧船卡和存档保留；不再影响机库爆炸判定。
	HangarAdvantage HangarAdvantageLevel `json:"hangar_advantage"`
	HistoricalLoss  string               `json:"historical_loss"`
	// Supply 是这条船的弹药供给：例如护航航母（CVE）不提供鱼雷，
	// 停在它上面的鱼雷机就只能挂炸弹/侦察。
	Supply Supply `json:"supply"`
	// MoveCycle 是这级舰的移动节奏：一圈里第 i 格要等 cycle[i] 回合再走下一格。
	// 25 海里/hex、20 分钟/回合，平均 N 回合走一格就是 75/N 节，所以固定的整数周期只能落
	// 在 37.5/25/12.5/8.3 节这几档上；交替周期把航速填细：[2,3] 平均 2.5 → 30 节，
	// [4,4,4,3] 平均 3.75 → 20 节，[6,6,6,7] 平均 6.25 → 12 节。为空时按 speed_class 老四档兜底。
	MoveCycle []int `json:"move_cycle"`
}

type AircraftDefinition struct {
	ID string `json:"id"`
	// Faction 为空表示通用机型。美日机型的航程与型号不同，同 ID 可有多份定义。
	Faction string `json:"faction"`
	Name    string `json:"name"`
	Model   string `json:"model"`
	Kind    string `json:"kind"`
	// Picture 是航空算子图片，相对 content/ 的路径，例如 misc/image/aircraft/f6f.png。
	// 与舰船一致：素材放数据目录，换图、加机型不用重新构建前端；为空时前端回退到内置矢量剪影。
	Picture string `json:"picture"`
	// PictureMode 决定前端怎么画这张图：空/image = 原样显示彩图，mask = 只取 alpha 当单色剪影。
	PictureMode string `json:"picture_mode"`
	Strength    int    `json:"strength"`
	Range       int    `json:"range"`
	AirCombat   int    `json:"air_combat"`
	AntiShip    int    `json:"anti_ship"`
	AntiGround  int    `json:"anti_ground"`
	// BombCapable 是剧本配置的炸弹挂架能力，与基础攻击值和补给点弹药限制相互独立。
	BombCapable bool `json:"bomb_capable"`
	Seaplane    bool `json:"seaplane"`
	// 空军型：只能从机场起降，不能部署到航母上
	AirfieldOnly bool `json:"airfield_only"`
	// TorpedoCapable：该机型有鱼雷挂架（B-26 这类中型轰炸机也能挂鱼雷）。
	TorpedoCapable bool `json:"torpedo_capable"`
	// HighAltitudeBomber：挂炸弹攻击舰船时按高空轰炸结算，免疫轻防空但吃高空命中惩罚。
	HighAltitudeBomber bool `json:"high_altitude_bomber"`
	// Biplane：双翼机，默认巡航 75 节（每回合 1 hex，规则书 9.8）。
	Biplane bool `json:"biplane,omitempty"`
	// CruiseKts：巡航节速，25 海里/hex、20 分钟/回合时 75 节 = 每回合 1 hex；
	// 没配时普通飞机 150、水上飞机 125、双翼机 75。
	CruiseKts int `json:"cruise_kts,omitempty"`
	// SingleSeat：是否单座；为空时战斗机默认单座、其他机型默认多座。单座飞机不能执行侦察任务。
	SingleSeat *bool `json:"single_seat,omitempty"`
}

// AirfieldType 是机场规模：小型 / 中型 / 大型，决定能起降哪些机型；
// 水上飞机基地是另一类，只能操作水上飞机（带浮筒或飞行艇）。
type AirfieldType string

const (
	// AirfieldSeaplane 是水上飞机基地：锚泊在海上，只收水上飞机。
	AirfieldSeaplane AirfieldType = "seaplane"
	AirfieldSmall    AirfieldType = "small"
	AirfieldMedium   AirfieldType = "medium"
	AirfieldLarge    AirfieldType = "large"
)

// NormalizeAirfieldType 把旧剧本/旧存档里的类型名映射到现在的三档规模。
// 早期写的是野战/重型/大型对应的 field/heavy/major，"重型"是错别字，规则里就是中型。
func NormalizeAirfieldType(airfieldType AirfieldType) AirfieldType {
	switch strings.ToLower(strings.TrimSpace(string(airfieldType))) {
	case "field", "small":
		return AirfieldSmall
	case "heavy", "medium":
		return AirfieldMedium
	case "major", "large":
		return AirfieldLarge
	case "seaplane":
		return AirfieldSeaplane
	}
	return airfieldType
}

// AirfieldPicture 返回机场算子中间的标识图片（规则书 92 行"机场标识图片"）。
// 三种规模各有一张跑道符号：小型一条、中型两条、大型三条；水机基地没有跑道，返回空串由前端退化。
// 剧本可以用 definition.picture 覆盖，单独给某个机场画一张图标。
func AirfieldPicture(airfieldType AirfieldType, override string) string {
	if strings.TrimSpace(override) != "" {
		return override
	}
	switch NormalizeAirfieldType(airfieldType) {
	case AirfieldSmall:
		return "misc/image/airfield/small.png"
	case AirfieldMedium:
		return "misc/image/airfield/medium.png"
	case AirfieldLarge:
		return "misc/image/airfield/large.png"
	case AirfieldSeaplane:
		// 水机基地没有跑道，用一张水上飞机停泊的圆形徽章，和三条跑道符号分开。
		return "misc/image/airfield/seaplane.png"
	}
	return ""
}

// AirfieldDefinition 是剧本里部署的机场：跑道数、是否带雷达、防空与岸防值。
type AirfieldDefinition struct {
	ID      string       `json:"id"`
	Faction string       `json:"faction"`
	Name    string       `json:"name"`
	Coord   string       `json:"coord"`
	Type    AirfieldType `json:"type"`
	// Picture 可覆盖按规模自动选的机场标识图片（相对 content/ 的路径）。
	Picture          string  `json:"picture"`
	Runways          int     `json:"runways"`
	Radar            bool    `json:"radar"`
	HeavyAA          float64 `json:"heavy_aa"`
	LightAA          float64 `json:"light_aa"`
	Coastal          int     `json:"coastal"`
	CoastalCaliber   float64 `json:"coastal_caliber"`
	CoastalFortified bool    `json:"coastal_fortified,omitempty"`
	// HangarCapacity 是停机上限（航空算子数），剧本可覆盖；留空时按初始跑道数 ×6 推导。
	// 航母有独立机库容量，机场以前完全没有上限，转场可以把一堆飞机堆进同一个机场。
	HangarCapacity int      `json:"hangar_capacity"`
	Aircraft       []string `json:"aircraft"`
	// Supply 是这个机场的弹药供给：剧本可以写"这个基地不给鱼雷挂载"。
	Supply Supply `json:"supply"`
}

// RunwayOperation 是一条可用跑道在本回合的作业方向与剩余额度。
type RunwayOperation struct {
	Direction string `json:"direction"`
	Remaining int    `json:"remaining"`
}

// Airfield 是运行时的机场状态。生命值 = 初始跑道数 × 5；普通机场的可用跑道由生命值推导，
// 水上飞机基地的 Runways 表示固定的水上起降通道数，不随生命值下降。
type Airfield struct {
	ID      string       `json:"id"`
	Faction string       `json:"faction"`
	Name    string       `json:"name"`
	Coord   string       `json:"coord"`
	Type    AirfieldType `json:"type"`
	Picture string       `json:"picture"`
	Runways int          `json:"runways"`
	// HangarCapacity 是这个机场能停放的航空算子上限（含在外执行任务、返航后仍要落回来的）。
	// 转场进入已满的机场会被拒绝；返航/备降不受限，避免自家飞机被容量卡在天上。
	HangarCapacity   int     `json:"hangar_capacity"`
	Strength         int     `json:"strength"`
	MaxStrength      int     `json:"max_strength"`
	Radar            bool    `json:"radar"`
	HeavyAA          float64 `json:"heavy_aa"`
	LightAA          float64 `json:"light_aa"`
	Coastal          int     `json:"coastal"`
	CoastalCaliber   float64 `json:"coastal_caliber"`
	CoastalFortified bool    `json:"coastal_fortified,omitempty"`
	// 本回合剩余的总起降次数由 RunwayOperations 汇总；保留该字段兼容旧存档与快照。
	OpsRemaining int `json:"ops_remaining"`
	// 每条跑道或水上起降通道独立选择 launch 或 recovery，每回合最多 12 个算子。
	RunwayOperations []RunwayOperation `json:"runway_operations,omitempty"`
	// Supply 是这个机场的弹药供给（剧本可配"不提供某种挂载"）。
	Supply Supply `json:"supply"`
	// 敌方机场投影使用这些字段标记情报时点和待核实战损；机场真实状态本身始终为零值。
	ContactLevel int  `json:"contact_level,omitempty"`
	ObservedTurn int  `json:"observed_turn,omitempty"`
	StaleTurns   int  `json:"stale_turns,omitempty"`
	BDAPending   bool `json:"bda_pending,omitempty"`
}

// runwaySortiesPerTurn 是每条跑道每回合最多支持的起降算子数。
const runwaySortiesPerTurn = 12

// AirfieldAirUnit 是机场上的飞机算子，状态与舰载机保持同一套命名：
// hangar（机库整备）→ service（整备中）→ deck（滑行到跑道）→ ready（可起飞）→ cap/recon/attack_holding/attack → recovery。
type AirfieldAirUnit struct {
	AircraftState
	AirfieldID string `json:"airfield_id"`
	// ForwardCoord 是雷达引导前出的接敌点：拦截结算时记下，下一回合从这里逐格飞回岗位。
	ForwardCoord string `json:"forward_coord,omitempty"`
	// DeckService 表示美军循环侦察机正在跑道原地热加油整备。
	DeckService bool `json:"deck_service"`
}

// AirfieldAirStatus 是前端航空面板用的机场整备状态。
type AirfieldAirStatus struct {
	UnitID           string       `json:"unit_id"`
	Faction          string       `json:"faction"`
	Name             string       `json:"name"`
	Type             AirfieldType `json:"type"`
	Picture          string       `json:"picture"`
	Coord            string       `json:"coord"`
	Strength         int          `json:"strength"`
	MaxStrength      int          `json:"max_strength"`
	MaxRunways       int          `json:"max_runways"`
	Runways          int          `json:"runways"`
	Radar            bool         `json:"radar"`
	HeavyAA          float64      `json:"heavy_aa"`
	LightAA          float64      `json:"light_aa"`
	Coastal          int          `json:"coastal"`
	CoastalCaliber   float64      `json:"coastal_caliber"`
	CoastalFortified bool         `json:"coastal_fortified,omitempty"`
	HangarUsed       int          `json:"hangar_used"`
	HangarCapacity   int          `json:"hangar_capacity"`
	// EnemySupplies 是敌方卸在本机场的滩头物资：只要有货，维修就停摆，炮击清空后才恢复维修。
	EnemySupplies int `json:"enemy_supplies"`
	// Supplies 是本机场作为补给基地囤着的己方物资，会被敌方炮击或空袭摧毁。
	Supplies int `json:"supplies"`
	// SupplyDamage 是这批物资永久打掉的生命值：清滩之后也修不回来，维修上限 = MaxStrength - SupplyDamage。
	SupplyDamage int               `json:"supply_damage"`
	Aircraft     []AirfieldAirUnit `json:"aircraft"`
}

// PictureOrDefault 让老存档（还没有 picture 字段）也能拿到按规模算出来的机场标识图片。
// 没有跑道的普通机场不套"一条/两条/三条跑道"的规模图标：剧本没单独给图就留空，由前端画空机场。
func (a Airfield) PictureOrDefault() string {
	if NormalizeAirfieldType(a.Type) != AirfieldSeaplane && a.Runways == 0 && strings.TrimSpace(a.Picture) == "" {
		return ""
	}
	return AirfieldPicture(a.Type, a.Picture)
}

// RunwaysAvailable 按规则书计算可用跑道：min(初始跑道, max(生命值,0)/5 向上取整)。
func RunwaysAvailable(current, max int) int {
	if current <= 0 {
		return 0
	}
	available := (current + 4) / 5
	if available > max {
		available = max
	}
	return available
}

// HardensFor 判断机场能否起降某机型：
//
//	小型 = 只能战斗机；中型 = 除战略轰炸机外全部；大型 = 全部；
//	水上飞机基地只能操作水上飞机（带浮筒或飞行艇），反过来轮式飞机也不能进水机基地。
//
// 规则书 98 行：中型机场的跑道长度不够 B-17 这一档起降，只有大型机场能放。
func (a Airfield) HardensFor(aircraftKind string, seaplane bool) bool {
	switch NormalizeAirfieldType(a.Type) {
	case AirfieldSeaplane:
		return seaplane
	case AirfieldSmall:
		return !seaplane && aircraftKind == "fighter"
	case AirfieldMedium:
		return !seaplane && aircraftKind != "strategic_bomber"
	default:
		return !seaplane
	}
}

type UnitCatalog struct {
	ID      string               `json:"id"`
	Version int                  `json:"version"`
	Units   []UnitDefinition     `json:"units"`
	Air     []AircraftDefinition `json:"aircraft"`
}

type AircraftElevator struct {
	ID          string   `json:"id"`
	Kind        string   `json:"kind"`
	Capacity    int      `json:"capacity"`
	Status      string   `json:"status"`
	TaskID      string   `json:"task_id"`
	AircraftIDs []string `json:"aircraft_ids"`
}

type FlightDeck struct {
	Length    int                 `json:"length"`
	Operation string              `json:"operation"`
	Elevators []*AircraftElevator `json:"elevators"`
	// BaseLength 是真实甲板长度（标准整备停机区）；Length 是经风向与在航状态修正后的本回合等效作业长度（dummy）。
	BaseLength int `json:"base_length"`
	// OverparkLocked 表示上回合遗留的逆风超停（deckUsed > BaseLength）尚未降回机库，解锁前禁止起降。
	OverparkLocked bool `json:"overpark_locked,omitempty"`
	// LoweringCompleted 只在本回合结算内使用：下降完成后，下一批飞机从下一回合开始着舰。
	LoweringCompleted bool `json:"-"`
	// LandedThisTurn 只在本回合结算内使用：记录本回合已经着舰的算子数。
	LandedThisTurn int `json:"-"`
	// AccidentSuspendTurns 记录甲板着舰事故导致的暂停作业剩余回合数（规则书 9.4）。
	AccidentSuspendTurns int `json:"accident_suspend_turns,omitempty"`
}

type ShipDamage struct {
	Fire string `json:"fire"`
	// SmallFireHits 记录本回合内已经触发过几次小型火灾：第二次触发即升级为起火燃烧。
	// SmallFireTurns 是还需要完整经历的后续回合数；新小火为 1，因此到再下一回合开始才扑灭。
	SmallFireHits  int `json:"small_fire_hits"`
	SmallFireTurns int `json:"small_fire_turns"`
	// Flooding 每项记录剩余完整回合数；新进水为 2，回合末递减，降至 0 时修复。
	Flooding []int `json:"flooding"`
	Disabled bool  `json:"disabled"`
	// MainGunLoss 累计本场战斗损毁的主炮门数；与剩余门数相加得到交战前的初始门数。
	MainGunLoss int  `json:"main_gun_loss"`
	Tilt        bool `json:"tilt"`
	OilLeak     bool `json:"oil_leak"`
	// OilLeakTurns 是漏油修复判定的倒计时：漏油后每 3 回合掷一次 d10，
	// 小于等于当前损管值即修复；失败则重置为 3 再等一轮。
	OilLeakTurns int  `json:"oil_leak_turns"`
	DeckDamaged  bool `json:"deck_damaged"`
	// DeckDamageTurns 是开始 DCT 修复前还要完整经历的后续回合数；新损伤为 1。
	DeckDamageTurns int  `json:"deck_damage_turns"`
	DeckDestroyed   bool `json:"deck_destroyed"`
	ElevatorDamage  int  `json:"elevator_damage"`
	TorpedoDisabled bool `json:"torpedo_disabled"`
	// 对海雷达有两种损坏，各管一摊：搜索雷达提供侦查/突袭判定，火控雷达提供炮击命中加成。
	// 规则书原来把"火控雷达损坏"和"对海搜索雷达损坏"写成都失去对海雷达加成，
	// 这里拆开，让命中率只受火控影响、搜索相关判定只受搜索雷达影响。
	SurfaceRadarDisabled     bool `json:"surface_radar_disabled"`
	FireControlRadarDisabled bool `json:"fire_control_radar_disabled"`
	AirRadarDisabled         bool `json:"air_radar_disabled"`
	SonarDisabled            bool `json:"sonar_disabled"`
}

type Unit struct {
	ID           string `json:"id"`
	DefinitionID string `json:"definition_id"`
	FleetID      string `json:"fleet_id"`
	FleetName    string `json:"fleet_name"`
	Name         string `json:"name"`
	Type         string `json:"type"`
	Faction      string `json:"faction"`
	Coord        string `json:"coord"`
	Heading      string `json:"heading"`
	Strength     int    `json:"strength"`
	MaxStrength  int    `json:"max_strength"`
	// TorpedoHits / BombHits / ShellHits 累计本舰被鱼雷、航空炸弹、炮弹命中的次数，只用于战果与卡片标注，不参与结算；
	// 敌舰视图由 maskEnemyUnitForFog 清零，不随目视泄露战损。
	TorpedoHits int `json:"torpedo_hits"`
	BombHits    int `json:"bomb_hits"`
	ShellHits   int `json:"shell_hits"`
	// ShellHitsByCaliber 按口径（英寸）拆分的炮弹命中次数，键如 "14"、"5.5"，口径不明时为 "unknown"。
	ShellHitsByCaliber map[string]int `json:"shell_hits_by_caliber,omitempty"`
	Moved              bool           `json:"moved"`
	MoveCooldown       int            `json:"move_cooldown"`
	// WindPoints 是移动后获得的在航操作点数（等于移动冷却回合数），到下一个可移动回合归零。
	// 开局部署后默认为 0（停船状态）；没有操作点数时甲板作业长度按停船扣减。
	WindPoints int `json:"wind_points"`
	// StopTurns 是已经连续停船的回合数（不含归零当回合）；移动后清零，调整朝向不清零。
	StopTurns int `json:"stop_turns"`
	// Fuel 是当前自身燃料；只有 Card.FuelCapacity > 0 时启用，0 是合法的断油状态。
	Fuel int `json:"fuel"`
	// Oil 是油轮当前可转运库存；只有 Card.OilCapacity > 0 时启用。
	Oil int `json:"oil"`
	// CyclePos 是整支舰队在移动节奏里走到第几格：交替周期靠它决定这次挂几回合冷却。
	// 队内所有船共用同一个值，移动时一起推进。
	CyclePos int `json:"cycle_pos"`
	// DeployFixed 固定舰只在开局部署阶段禁止拖动，开战后不影响正常机动。
	DeployFixed bool `json:"deploy_fixed,omitempty"`
	// DeployZoneGroup 限定部署阶段可拖动的区域，开战后不影响正常机动。
	DeployZoneGroup string `json:"deploy_zone_group,omitempty"`
	Confusion       int    `json:"confusion"`
	ContactLevel    int    `json:"contact_level"`
	// ContactStaleTurns 是这条情报已经连续几回合没更新（0 = 本回合刚刷新）。
	// 事件里一直有"情报已过期N回合"的文字，但机器玩家读不到。
	ContactStaleTurns int         `json:"contact_stale_turns"`
	Card              ShipCard    `json:"card"`
	Damage            *ShipDamage `json:"damage"`
	Deck              *FlightDeck `json:"deck"`
	LegalMoves        []string    `json:"legal_moves"`
	// EffectiveSpeed 是算上进水层数之后的实际航速档位（fast/normal/slow/very_slow/disabled）。
	// 卡面 speed_class 是设计值，玩家需要看的是"现在到底跑多快"：兵牌上的白条就按它画。
	EffectiveSpeed string `json:"effective_speed"`
	// Withdrawing 表示这艘船处于强制撤离状态，不受玩家控制，每回合按自身航速自动驶向地图边缘
	Withdrawing bool `json:"withdrawing"`
	// Destination / Engagement 是自动航行目的地与接敌、规避设置。
	// 整支舰队共用，写在队内首舰上。
	Destination string `json:"destination"`
	Engagement  string `json:"engagement"`
	// ObservedDamage 是敌方 4 级目视/侦察所见的外部战损档（intact / light / heavy / crippled）；
	// DamageMasked 为 true 时表示内部精确生命值与损管细节已脱敏。
	ObservedDamage string `json:"observed_damage,omitempty"`
	DamageMasked   bool   `json:"damage_masked,omitempty"`
	// ClaimedTags / ClaimedHits 在内部记录战果申报来源；公开 JSON 使用中性名称，
	// 玩家看到的是当前可信的观测状态，不应从字段名识别后台的申报与核实机制。
	ClaimedTags []string `json:"observed_tags,omitempty"`
	ClaimedHits int      `json:"observed_hits,omitempty"`
}

type DistanceHex struct {
	Coord    string `json:"coord"`
	Distance int    `json:"distance"`
}

type DistanceReference struct {
	Origin      string        `json:"origin"`
	MaxDistance int           `json:"max_distance"`
	Cells       []DistanceHex `json:"cells"`
}

type FleetGroup struct {
	ID           string `json:"id"`
	FleetID      string `json:"fleet_id"`
	FleetName    string `json:"fleet_name"`
	Name         string `json:"name"`
	Type         string `json:"type"`
	Faction      string `json:"faction"`
	Coord        string `json:"coord"`
	Heading      string `json:"heading"`
	Strength     int    `json:"strength"`
	MaxStrength  int    `json:"max_strength"`
	Moved        bool   `json:"moved"`
	Withdrawing  bool   `json:"withdrawing"`
	MoveCooldown int    `json:"move_cooldown"`
	WindPoints   int    `json:"wind_points"`
	Underway     bool   `json:"underway"`
	MoveInterval int    `json:"move_interval"`
	// MoveKnots 是按移动节奏折算出来的平均航速，面板上直接显示"约 N 节"。
	MoveKnots int   `json:"move_knots"`
	MoveCycle []int `json:"move_cycle"`
	// EffectiveHeavyAA 与 HeavyAADivisor 由服务端按舰队 doctrine 计算，玩家与观战面板共用同一口径。
	EffectiveHeavyAA float64 `json:"effective_heavy_aa"`
	HeavyAADivisor   float64 `json:"heavy_aa_divisor"`
	Confusion        int     `json:"confusion"`
	ContactLevel     int     `json:"contact_level"`
	// ContactStaleTurns 是这条情报已经连续几回合没更新（0 = 本回合刚刷新）。
	ContactStaleTurns int    `json:"contact_stale_turns"`
	ContactSize       string `json:"contact_size"`
	// ContactCapitals 是情报 3 级能看出的主力舰类别：carrier / battleship / heavy_cruiser。
	ContactCapitals     []string `json:"contact_capitals"`
	ContactConfirmed    bool     `json:"contact_confirmed,omitempty"`
	ContactBDAPending   bool     `json:"contact_bda_pending,omitempty"`
	ContactObservedTurn int      `json:"contact_observed_turn,omitempty"`
	LegalMoves          []string `json:"legal_moves"`
	Count               int      `json:"count"`
	// Destination / Engagement 是这个舰队自己的自动航行与接敌、规避设置。
	Destination       string             `json:"destination"`
	Engagement        string             `json:"engagement"`
	Members           []Unit             `json:"members"`
	DistanceReference *DistanceReference `json:"distance_reference"`
}

type AirUnit struct {
	AircraftState
	CarrierID string `json:"carrier_id"`
	Name      string `json:"name"`
	// LoadoutOptions 是给界面用的挂载选项：服务端按"机型能力 ∩ 当前补给点"算好下发，
	// 前端只渲染，不再自己复制机种规则。只由视图层填，引擎判定走 SupplyOfAircraft。
	LoadoutOptions []LoadoutOption `json:"loadout_options,omitempty"`
	// LoadoutLabel 是当前挂载的中文名：同样由服务端给，前端不再维护 id→名字的映射表。
	LoadoutLabel string `json:"loadout_label,omitempty"`
	Launched     bool   `json:"launched"`
	// DeckArrived 表示算子刚完成提升或甲板整备；本次结算只待命，下一回合才能放飞。
	DeckArrived bool `json:"deck_arrived"`
	// LandingWait 表示算子刚抵达舰队上空；下一次返航推进才分配母舰、判着舰风险并实际降落。
	LandingWait bool   `json:"landing_wait"`
	ElevatorID  string `json:"elevator_id"`
	// OriginCarrierID 记录本次出击的母舰；备降改绑 CarrierID 后仍能识别异舰着舰。
	OriginCarrierID string `json:"origin_carrier_id,omitempty"`
	// OriginFleetID 在母舰沉没后保留原舰队身份，备降时优先选择该舰队的其他航母。
	OriginFleetID string `json:"origin_fleet_id,omitempty"`
	// CannotLand 表示转场/备降的算子到了目标位置却降不下去（舰队机库已满），
	// 只能挂在天上等玩家改转场目标。
	CannotLand bool `json:"cannot_land"`
	// DivertAirfield 是"母舰沉没或甲板彻底报废"之后选定的备降机场：
	// 算子自己一格一格飞过去，到了才降落，不做瞬移。
	DivertAirfield string `json:"divert_airfield"`
	Confusion      bool   `json:"confusion"`
	// ServiceTurns 记录机库加油整备已经消耗的回合数（规则书 240–244 行：整备、提升、起飞各 1 回合）。
	ServiceTurns int `json:"service_turns"`
	// PatrolCoord 是 CAP 的巡逻空域（默认为母舰格）；ForwardCoord 是雷达引导前出的接敌点。
	// 掩护范围 = 巡逻点/前出点及其周围 1 hex（共 7 格），不对外绘制范围。
	ForwardCoord string `json:"forward_coord"`
	CyclePatrol  string `json:"cycle_patrol"`
	// InterceptedThisTurn 只用于界面提示"这架 CAP 本回合已经打过"，
	// 不再限制参战次数：CAP 一直在目标上空，直到被击中或弹药耗尽才退出。
	InterceptedThisTurn bool `json:"intercepted_this_turn"`
	// Armed 表示这架飞机已经整备完毕（挂好弹、加好油），属于"整装待发"：
	// 机库里或甲板上被炸弹命中的整装待发飞机会被摧毁（规则书 421–423 行）。
	// 由 aircraftReady 统一推导：有挂载 + 整备回合走完 + 没损伤/检修，和具体任务无关。
	Armed bool `json:"armed"`
	// DeckService 表示这架飞机正在甲板上整备：status 仍然是 service，
	// 但作业位置在甲板（占甲板位、不占机库位），整备完成后直接转成 deck 待发。
	// 空载算子拖上甲板后再选挂载，走的就是这条路径。
	DeckService bool `json:"deck_service"`
	// LiftRequested 表示玩家已经把机库里的算子拖进甲板栏，等升降机把它提上去。
	// 整备还没走完的算子会把请求留在那里，整备一完成就排队提升。
	LiftRequested bool `json:"lift_requested"`
	// ReturnToAirfield 是编队选定的备降机场；为空则返航回母舰（规则书 202–205 行）
	ReturnToAirfield string `json:"return_to_airfield"`
}

type ReconSector struct {
	AircraftID        string             `json:"aircraft_id"`
	Status            string             `json:"status"`
	OriginCoord       string             `json:"origin_coord"`
	CurrentCoord      string             `json:"current_coord"`
	Heading           string             `json:"heading"`
	SectorWidth       int                `json:"sector_width"`
	ReconRadius       int                `json:"recon_radius"`
	ReconDistance     int                `json:"recon_distance"`
	Returning         bool               `json:"returning"`
	TrackingFleetID   string             `json:"tracking_fleet_id"`
	CannotLand        bool               `json:"cannot_land"`
	SectorHexes       []string           `json:"sector_hexes"`
	CurrentRingHexes  []string           `json:"current_ring_hexes"`
	DistanceReference *DistanceReference `json:"distance_reference"`
}

type ReconTaskTemplate struct {
	ID          string `json:"id"`
	Faction     string `json:"faction"`
	FleetID     string `json:"fleet_id"`
	Heading     string `json:"heading"`
	SectorWidth int    `json:"sector_width"`
	ReconRadius int    `json:"recon_radius"`
	Priority    int    `json:"priority"`
	Lane        int    `json:"lane"`
}

type AirTask struct {
	ID            string    `json:"id"`
	Kind          string    `json:"kind"`
	Phase         string    `json:"phase"`
	Name          string    `json:"name"`
	CarrierID     string    `json:"carrier_id"`
	CarrierIDs    []string  `json:"carrier_ids"`
	FleetID       string    `json:"fleet_id"`
	AircraftIDs   []string  `json:"aircraft_ids"`
	Aircraft      []AirUnit `json:"aircraft"`
	AirborneCount int       `json:"airborne_count"`
	Priority      int       `json:"priority"`
	// Lane 是这支编队在面板里占的栏位（1 起；0 = 老存档没记过，前端按位置兜底）。
	Lane          int    `json:"lane"`
	QueuePosition int    `json:"queue_position"`
	OriginCoord   string `json:"origin_coord"`
	CurrentCoord  string `json:"current_coord"`
	TargetCoord   string `json:"target_coord"`
	// Disperse 表示分批出击：每回合升空的算子独立组成攻击波次。
	Disperse      bool   `json:"disperse"`
	Faction       string `json:"faction"`
	Detected      bool   `json:"detected"`
	Engaged       bool   `json:"engaged"`
	Heading       string `json:"heading"`
	SectorWidth   int    `json:"sector_width"`
	ReconRadius   int    `json:"recon_radius"`
	ReconDistance int    `json:"recon_distance"`
	Returning     bool   `json:"returning"`
	// Retired 标记合并舰队时被撤销的侦察任务：当前飞机仍飞到任务结束，但不再出现在航空任务面板。
	Retired          bool     `json:"retired"`
	TrackingFleetID  string   `json:"tracking_fleet_id"`
	CannotLand       bool     `json:"cannot_land"`
	SectorHexes      []string `json:"sector_hexes"`
	CurrentRingHexes []string `json:"current_ring_hexes"`
	// ReturnTurns 是这支编队"走完任务再落回母舰"还要几个回合（含排队着舰余量）。
	// 前端拿它和 clock.night_in_turns 一比，就能在天黑前提醒玩家"这波回不来了"。
	ReturnTurns int `json:"return_turns"`
	// NightSafe 是显式布尔值：false 正是最要紧的那个值（这波天黑前回不来）。
	// 视图里的字段一律显式下发，不做"零值就省略"（那是补丁/快照对不上的老坑）。
	NightSafe bool `json:"night_safe"`
	// TurnsToDark / NightMargin 是给机器玩家算账用的：距天黑还剩几回合、返航后富余几回合。
	// NightMargin < 0 等于"走完任务再回来就摸黑了"。没有昼夜循环的剧本里 TurnsToDark = -1。
	TurnsToDark int `json:"turns_to_dark"`
	NightMargin int `json:"night_margin"`
	// —— 攻击编队的到点/落舰预估（前端弹窗直接显示，见 strike_timeline.go）——
	// TurnsToTarget：从现在到空袭真正打在目标上的回合数；TurnsToLanded：到最后一架落回来的回合数。
	TurnsToTarget int `json:"turns_to_target"`
	TurnsToLanded int `json:"turns_to_landed"`
	// ETATarget / ETALanded 是同一笔账换算成的当天时刻（"HH:MM"）。没有昼夜循环的剧本里为空串。
	ETATarget string `json:"eta_target"`
	ETALanded string `json:"eta_landed"`
	// LandsAtNight：按预估，落舰那一刻已经在夜间（夜间着舰航母 70%、机场 20% 摔毁）。
	LandsAtNight bool `json:"lands_at_night"`
	// WindKts / WindLabel / GroundKts 是编队卡上的"顺风 +15 · 地速 160 节"：风分量与地速的口径
	// 和实际推进（taskStepsThisTurn）一致——最慢成员的巡航节速加上当前航段上的风；返航按飞回起飞点算。
	// 只对空中的编队有意义（GroundKts=0 表示没有飞机在天上），没有风向数据的剧本 WindLabel 为空。
	WindKts   int    `json:"wind_kts"`
	WindLabel string `json:"wind_label,omitempty"`
	GroundKts int    `json:"ground_kts"`
	// Staged：准备打击。打击编队还没选目标——算子照常整备，但留在机库/甲板，
	// 选定目标之后才提升、放飞。这种编队的任务类型仍是 attack，只是没有目标。
	Staged            bool               `json:"staged"`
	ReconSectors      []ReconSector      `json:"recon_sectors"`
	DistanceReference *DistanceReference `json:"distance_reference"`
}

type AviationView struct {
	Carriers      []CarrierAirStatus  `json:"carriers"`
	Tasks         []AirTask           `json:"tasks"`
	LandingQueues []FleetLandingQueue `json:"landing_queues"`
	// DeckCycle：本阵营的 CAP／空中掩护／侦察循环走甲板或跑道热加油（回收后不回机库）。
	DeckCycle bool `json:"deck_cycle"`
}

type FleetLandingQueue struct {
	FleetID  string    `json:"fleet_id"`
	Aircraft []AirUnit `json:"aircraft"`
}

type CarrierAirStatus struct {
	UnitID         string `json:"unit_id"`
	Faction        string `json:"faction"`
	Name           string `json:"name"`
	Type           string `json:"type"`
	HangarUsed     int    `json:"hangar_used"`
	HangarCapacity int    `json:"hangar_capacity"`
	DeckLength     int    `json:"deck_length"`
	DeckCapacity   int    `json:"deck_capacity"`
	DeckUsed       int    `json:"deck_used"`
	LaunchUsed     int    `json:"launch_used"`
	Operation      string `json:"operation"`
	// BlockedReason 说明这艘航空舰当前为什么不能起降（倾斜、起火、甲板摧毁、甲板满……）。
	// 空串表示正常。之前这些状态只体现在"命令被拒"里，玩家看不到原因。
	BlockedReason string `json:"blocked_reason"`
	// PreventedBy 指出挡路的具体来源（例如甲板上占位的无目标攻击编队）。
	PreventedBy string             `json:"prevented_by"`
	Elevators   []AircraftElevator `json:"elevators"`
	Aircraft    []AirUnit          `json:"aircraft"`
}

type FleetContact struct {
	FleetID  string `json:"fleet_id"`
	PublicID string `json:"public_id,omitempty"`
	Faction  string `json:"faction"`
	Level    int    `json:"level"`
	Coord    string `json:"coord"`
	// DisplayCoord 是玩家在地图上看到的"最后已知位置"（带情报误差）。
	// 情报衰减只降 Level、不改这里，所以标记不会随着等级下降自己漂移（规则书 593 行）。
	DisplayCoord string `json:"display_coord"`
	Heading      string `json:"heading"`
	Count        int    `json:"count"`
	Members      []Unit `json:"members"`
	// StaleTurns 是这条情报已经连续几个回合没更新（0 = 本回合刚刷新）。
	// 事件里早就有"情报已过期N回合"的文字，但 AI 读不到；这里给结构化字段。
	StaleTurns       int      `json:"stale_turns"`
	ObservedTurn     int      `json:"observed_turn,omitempty"`
	Confirmed        bool     `json:"confirmed,omitempty"`
	ReportCount      int      `json:"report_count,omitempty"`
	ReportedCount    int      `json:"reported_count,omitempty"`
	ReportedTypes    []string `json:"reported_types,omitempty"`
	Misidentified    bool     `json:"-"`
	BDAPending       bool     `json:"bda_pending,omitempty"`
	KnownShipIDs     []string `json:"known_ship_ids,omitempty"`
	LastObserverID   string   `json:"last_observer_id,omitempty"`
	LastObserverTurn int      `json:"last_observer_turn,omitempty"`
	IsPhantom        bool     `json:"is_phantom,omitempty"`
	ExpiresTurn      int      `json:"expires_turn,omitempty"`
	// ShipClaims 是观测方对编队内各舰的声称战果（按舰船 ID），由空袭生成，侦察核实后清除。
	ShipClaims map[string]*ShipClaimState `json:"ship_claims,omitempty"`
}

// ShipClaimState 是观测方对一艘敌舰的"飞行员战果报告"：真实可见战果与虚报混在一起，
// 被连续观测时按阵营逐回合核实，核实前叠在该舰的投影上。
type ShipClaimState struct {
	Sunk bool     `json:"sunk,omitempty"`
	Tags []string `json:"tags,omitempty"`
	// Crippled 表示飞行员报了这艘航母"甲板摧毁／瘫痪"：参考分按机库一半累计，敌舰卡画甲板摧毁，核实不实才撤。
	Crippled bool `json:"crippled,omitempty"`
	// Hits 是历次空袭累计的声称命中发数。
	Hits int `json:"hits,omitempty"`
	// ObservedTurns 是生成或追加声称以来被连续观测的回合数；跟踪断开时清零。
	ObservedTurns int `json:"observed_turns,omitempty"`
	Turn          int `json:"turn,omitempty"`
}

// StrikeTarget 是本次空袭的目标类型：舰船（对舰攻击）或机场（对地攻击）。
type StrikeTarget string

const (
	StrikeTargetShip  StrikeTarget = "ship"
	StrikeTargetGroup StrikeTarget = "group"
	StrikeTargetAir   StrikeTarget = "airfield"
)

// AirHitDetail 记录一次命中落在哪架攻击机上，用来在对舰/对地动画里把损失画到具体飞机上。
// outcome 取值为撤退、损伤、摧毁、无效果，与航空损伤表一致。
type AirHitDetail struct {
	Attacker string `json:"attacker"`
	Model    string `json:"model"`
	Outcome  string `json:"outcome"`
}

// AirShipCard 是被攻击舰队在打击报告里的舰船快照，动画按它画出舰队全部船只。
type AirShipCard struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Type     string `json:"type"`
	Strength int    `json:"strength"`
	// Picture 是舰船卡的素材路径：空战动画里的舰船剪影要用同一批资源，
	// 否则战报画面只能画内置手绘剪影，和地图兵牌长得不一样。
	Picture string `json:"picture"`
}

// StrikeAllocation 记录一个攻击算子最终分配到哪艘舰、对它有几次命中。
type StrikeAllocation struct {
	Attacker string `json:"attacker"`
	Model    string `json:"model"`
	ShipID   string `json:"ship_id"`
	ShipName string `json:"ship_name"`
	Hits     int    `json:"hits"`
	// Attempts 是这个算子实际投出的炸弹/鱼雷次数（对舰攻击值）。
	// 分配了目标但还没投弹就被轻防空打掉的算子 Hits 和 Attempts 都是 0，
	// 战报据此能区分"没投弹"和"投了没中"。
	Attempts int `json:"attempts"`
}

type AirCombatReport struct {
	ID              string   `json:"id"`
	Turn            int      `json:"turn"`
	Coord           string   `json:"coord"`
	Target          string   `json:"target"`
	TargetName      string   `json:"target_name"`
	AttackerFaction string   `json:"attacker_faction"`
	DefenderFaction string   `json:"defender_faction"`
	AttackerModels  []string `json:"attacker_models"`
	DefenderModels  []string `json:"defender_models"`
	// AttackerPictures / DefenderPictures 与上面两个机型名一一对应，
	// 前端空战动画直接显示算子图片，缺图时再回退到内置矢量剪影。
	AttackerPictures []string `json:"attacker_pictures"`
	DefenderPictures []string `json:"defender_pictures"`
	AttackerCount    int      `json:"attacker_count"`
	DefenderCount    int      `json:"defender_count"`
	// 玩家视角只保留己方精确数量；敌方数量为 0，改用 small / medium / large 规模档位。
	AttackerSizeBand string `json:"attacker_size_band,omitempty"`
	DefenderSizeBand string `json:"defender_size_band,omitempty"`
	AttackerLosses   int    `json:"attacker_losses"`
	DefenderLosses   int    `json:"defender_losses"`
	// Disabled 是"退出战斗但没被击落"的算子：损伤、撤退、弹药耗尽。
	// 损失数只统计被摧毁的，两者分开，避免战报把驱散说成击落。
	AttackerDisabled  int `json:"attacker_disabled"`
	DefenderDisabled  int `json:"defender_disabled"`
	AttackerDamaged   int `json:"attacker_damaged"`
	DefenderDamaged   int `json:"defender_damaged"`
	AttackerWithdrawn int `json:"attacker_withdrawn"`
	DefenderWithdrawn int `json:"defender_withdrawn"`
	// disabledSeen 防止同一架飞机在一次交战中因多次命中被重复计入"退出战斗"。
	disabledSeen map[string]bool `json:"-"`
	AAHits       int             `json:"aa_hits"`
	StrikeHits   int             `json:"strike_hits"`
	// DamageHits 是"命中并且真的打掉强度"的次数：命中之后还要过损管判定，
	// 没过损管的命中只降防空、砸甲板，不掉强度。战报里两个数分开显示，避免看着像一码事。
	DamageHits int `json:"damage_hits"`
	// 对舰：被命中的舰船数量与命中次数；对地：机场损失与地面飞机损失
	ShipsHit int `json:"ships_hit"`
	ShipHits int `json:"ship_hits"`
	// 对舰：命中次数；参与投弹的算子和投弹尝试次数，0 命中也说明"确实投了弹"
	Bombers      []AirHitDetail `json:"bombers"`
	BombAttempts int            `json:"bomb_attempts"`
	// 对地：不挂弹的护航战斗机按固定 1 点强度扫射，命中后按地面飞机强度判损伤或摧毁。
	StrafeAttempts int `json:"strafe_attempts"`
	StrafeHits     int `json:"strafe_hits"`
	// 对舰：被攻击舰队的船只清单，以及每个算子的目标分配和命中次数
	Ships             []AirShipCard      `json:"ships"`
	TargetAllocations []StrikeAllocation `json:"target_allocations"`
	// 对地：AirfieldHit 是命中总数，真正扣机场生命值的是 AirfieldRunwayHits；
	// 跑道命中附带地面飞机损失，岸炮与轻重防空命中分别削减对应点数。
	AirfieldHit        int `json:"airfield_hits"`
	AirfieldRunwayHits int `json:"airfield_runway_hits"`
	AirfieldCoastal    int `json:"airfield_coastal"`
	AirfieldHeavyAA    int `json:"airfield_heavy_aa"`
	AirfieldLightAA    int `json:"airfield_light_aa"`
	GroundLoss         int `json:"ground_losses"`
	GroundDamaged      int `json:"ground_damaged"`
	// 清滩空袭只摧毁敌方卸在己方机场的物资，不结算己方设施与驻机损伤。
	SupplyStrike bool `json:"supply_strike"`
	SupplyBefore int  `json:"supply_before"`
	SupplyAfter  int  `json:"supply_after"`
	SupplyLosses int  `json:"supply_losses"`
	// Detected 表示本次空袭已被目标方雷达提前发现（被截获时空袭命中的 DCT +1，规则书 408 行）
	Detected              bool           `json:"detected"`
	Airfield              *AirShipCard   `json:"airfield"`
	AirfieldBefore        int            `json:"airfield_before"`
	AirfieldAfter         int            `json:"airfield_after"`
	AirfieldRunwaysBefore int            `json:"airfield_runways_before"`
	AirfieldRunwaysAfter  int            `json:"airfield_runways_after"`
	AttackerHits          []AirHitDetail `json:"attacker_hits"`
	ClaimedAttackerLosses int            `json:"claimed_attacker_losses,omitempty"`
	ClaimedDefenderLosses int            `json:"claimed_defender_losses,omitempty"`
	ClaimedGroundLosses   int            `json:"claimed_ground_losses,omitempty"`
	ClaimedStrikeHits     int            `json:"claimed_strike_hits,omitempty"`
	// ClaimedTargetAllocations 按舰汇总本次飞行员申报命中，供攻击方动画替换真实逐舰命中。
	ClaimedTargetAllocations []StrikeAllocation `json:"claimed_target_allocations,omitempty"`
	// ClaimedSunk 是内部报告里攻击方报沉的舰数，用于生成玩家视角的击沉结果与战果分；
	// 玩家结构化投影会清零，观战保留原始报告。
	ClaimedSunk int `json:"claimed_sunk,omitempty"`
	// ClaimedSunkTypes 是内部报告里报沉舰船按舰种的明细（CV/CVL/CVE 分别计）。
	ClaimedSunkTypes map[string]int `json:"claimed_sunk_types,omitempty"`
	// ClaimedTagCounts 是内部报告里本次空袭新追加的战果条目数（小型火灾 / 起火燃烧 / 弹药库爆炸 / 进水倾斜）。
	ClaimedTagCounts     map[string]int `json:"claimed_tag_counts,omitempty"`
	EnemyLossesEstimated bool           `json:"enemy_losses_estimated,omitempty"`
	BDAPending           bool           `json:"bda_pending,omitempty"`
	LostContact          bool           `json:"lost_contact,omitempty"`
	AttackerSummary      string         `json:"attacker_summary,omitempty"`
	DefenderSummary      string         `json:"defender_summary,omitempty"`
	Summary              string         `json:"summary"`
}

// FogConfig 是后台内部迷雾特性开关（不向玩家暴露模式切换）。
// 零值代表游戏本体默认行为（全部开启）；仅在后台显式关闭时回退旧行为。
type FogConfig struct {
	DisableConfirmedVP   bool `json:"disable_confirmed_vp,omitempty"`
	DisableAirCombatFog  bool `json:"disable_air_combat_fog,omitempty"`
	DisableBDAFog        bool `json:"disable_bda_fog,omitempty"`
	DisableReconMisident bool `json:"disable_recon_misident,omitempty"`
}

// ConfirmedEnemyLosses 记录某观测方已确认的敌方舰船战果（经残骸格或 4 级补充侦察 BDA 核实）。
type ConfirmedEnemyLosses struct {
	Ships    map[string]bool `json:"ships,omitempty"`
	Crippled map[string]bool `json:"crippled,omitempty"`
}

// SunkClaim 是观测方档案里的一条击沉声称：记下舰名、舰种和当时的船卡，
// 这样即使之后接触丢失、甚至该舰真的沉了，对局中仍能按它的舰种计分，直到核实。
type SunkClaim struct {
	ShipName string `json:"ship_name"`
	ShipType string `json:"ship_type"`
	// SourceShipID 把重复报沉的独立战报关联回真实舰船；地图投影仍只使用该真实 ID。
	SourceShipID string   `json:"source_ship_id,omitempty"`
	Card         ShipCard `json:"card"`
	Turn         int      `json:"turn"`
}

// ClaimTallyLine 是战报计分板上的一笔：kind 为 ship（报沉，按舰种整舰分）或 crippled（报瘫航母，按机库一半）。
type ClaimTallyLine struct {
	Kind     string  `json:"kind"`
	ShipID   string  `json:"ship_id"`
	ShipName string  `json:"ship_name"`
	ShipType string  `json:"ship_type"`
	Points   float64 `json:"points"`
	Turn     int     `json:"turn"`
}

// Wreckage 是舰船沉没后在沉没海域留下的海面油污与漂浮残骸记录。
// 补充侦察或水面舰经过该格发现残骸后，即可确认该敌舰已被击沉并计入已确认 VP。
type Wreckage struct {
	ID          string          `json:"id"`
	ShipID      string          `json:"ship_id"`
	ShipName    string          `json:"ship_name"`
	ShipType    string          `json:"ship_type"`
	Faction     string          `json:"faction"`
	FleetID     string          `json:"fleet_id"`
	Coord       string          `json:"coord"`
	Turn        int             `json:"turn"`
	ExpiresTurn int             `json:"expires_turn"`
	Card        ShipCard        `json:"card"`
	ObservedBy  map[string]bool `json:"observed_by,omitempty"`
}

type State struct {
	ScenarioID   string `json:"scenario_id"`
	ScenarioName string `json:"scenario_name"`
	Description  string `json:"description"`
	Year         int    `json:"year"`
	Night        bool   `json:"night"`
	// DayHours / TurnsPerDay：开启昼夜循环时的开局时刻与每天回合数（0 表示固定昼夜）。
	DayHours    float64 `json:"day_hours"`
	TurnsPerDay int     `json:"turns_per_day"`
	// WeatherTurns 是天气刷新间隔（0 = 静态天气）。
	WeatherTurns int               `json:"weather_turns"`
	Doctrines    map[string]string `json:"doctrines"`
	// WithdrawDirections 是剧本给的撤离方向；退避队每回合朝它走一格（马里亚纳：美军 E、日军 W）。
	WithdrawDirections map[string]string                      `json:"withdraw_directions"`
	SupplyBases        map[string][]string                    `json:"supply_bases"`
	Map                MapDefinition                          `json:"map"`
	Units              map[string]*Unit                       `json:"units"`
	Aircraft           map[string]*AirUnit                    `json:"aircraft"`
	ReconTasks         map[string]*ReconTaskTemplate          `json:"recon_tasks"`
	RetiredReconTasks  map[string]bool                        `json:"retired_recon_tasks"`
	Airfields          map[string]*Airfield                   `json:"airfields"`
	AirfieldContacts   map[string]map[string]*AirfieldContact `json:"airfield_contacts"`
	// 每个舰队上一回合结束时所在的 hex，用于判断"停留满 1 回合"（岸轰条件）
	FleetStays          map[string]string                   `json:"fleet_stays"`
	GroundAir           map[string]*AirfieldAirUnit         `json:"ground_aircraft"`
	Contacts            map[string]map[string]*FleetContact `json:"contacts"`
	FleetContactSerials map[string]int                      `json:"fleet_contact_serials,omitempty"`
	AirCombats          []AirCombatReport                   `json:"air_combats"`
	// RadioUsed 记录本回合已经发射过无线电的编队（任务 ID）：每个空中编队每回合各只有一次机会，
	// 发射后不论成败都记在这里（规则书 601 行）。键是任务 ID，值是所属阵营。
	RadioUsed map[string]string `json:"radio_used"`
	// DeferCooldown 表示本回合已经用"立即移动"下达过规划航线，结算时不再额外递减冷却
	DeferCooldown bool `json:"defer_cooldown"`
	// Wind 是剧本给定的盛行风向（NE/E/SE/SW/W/NW），决定甲板长度修正（规则书 815–825 行）
	Wind string `json:"wind"`
	// WindKnots 是飞机地速计算用的风速（节）；0 按默认 15 节。
	WindKnots int `json:"wind_knots,omitempty"`
	// WindField 是每 hex 的风向场（windfield.go）：盛行风 + 三层长波谐波。
	// 有它就用坐标查风，没有（老存档 / 没设风向的剧本）就退回 Wind 的单一风向。
	WindField *WindField `json:"wind_field"`
	// WindNextTurn 是下一次风向场推进的回合号：每 6–12 回合缓慢挪一次，
	// 不是每回合都动（甲板修正每回合抖一下只会让玩家莫名其妙）。
	WindNextTurn int `json:"wind_next_turn"`
	// HeadingChanged 记录本回合已经调整过朝向的舰队（每回合每队一次）
	HeadingChanged map[string]bool `json:"heading_changed"`
	// TurnMovingFleets 仅在单回合结算/预览期间标记本回合计划移动（SET_MOVE 或自动航行）的舰队。
	TurnMovingFleets map[string]bool `json:"-"`
	// IntelFresh 记录本回合是否获得过某舰队的新情报（键为 "观察者|舰队"），用于情报过时判定
	IntelFresh map[string]bool `json:"intel_fresh"`
	// IntelRaised 记录本回合哪些"观察者|舰队"已经升过级：同回合目视/雷达/搜索/跟踪
	// 可能同时命中，等级只能 +1，靠它去重。
	IntelRaised map[string]bool `json:"intel_raised"`
	// IntelStaleTurns 记录"脱离接触"后当前等级已经撑了几个回合：
	// 4/3/2/1 级各撑 3 回合，到期降一级并清零重新计时
	IntelStaleTurns map[string]int `json:"intel_stale_turns"`
	// Losses 是战果台账：每方沉没的舰船与按机型聚合的飞机损失（战果页面用）
	Losses map[string]*LossLedger `json:"losses"`
	// AircraftRoster 是回合开始时的在编算子快照，用于回合结束对账出飞机损失
	AircraftRoster map[string]AirUnit `json:"-"`
	// EngageTried 记录本回合已经做过接敌判定的攻击编队（任务 ID），避免同编队重复判定
	EngageTried map[string]bool `json:"engage_tried"`
	// AirAttackedFleets 记录本回合遭到敌方空袭的舰队 → 回合号：
	// 空袭回合该舰队暂停起飞与降落，整备和升降机提升不受影响。
	AirAttackedFleets map[string]int `json:"air_attacked_fleets,omitempty"`
	// AirAttackedAirfields 记录本回合遭到敌方空袭的机场 → 回合号：
	// 空袭回合该机场暂停起飞与降落，整备和滑行不受影响。
	AirAttackedAirfields map[string]int `json:"air_attacked_airfields,omitempty"`
	// FleetSessions 是舰队在同一 hex 的连续停留回合数：岸轰要 1 回合，运输卸载要 3 回合
	FleetSessions map[string]int `json:"fleet_sessions"`
	// SurfaceBattles 是本回合发生过水面炮战的 hex。下一回合再结算时，这些 hex 里原本就在
	// 交战的舰队不算新来者、不能突袭，只有开进来的舰队能。
	SurfaceBattles map[string]bool `json:"surface_battles"`
	// SurfaceBattleReports 保存最近的水面炮战结构化战报，供玩家投影、观战和前端动画使用。
	SurfaceBattleReports []SurfaceBattleReport `json:"surface_battle_reports"`
	// SurfaceBattleSerial 是持久化的战报序号；生成战报 ID 不消耗战斗随机数。
	SurfaceBattleSerial int `json:"surface_battle_serial,omitempty"`
	// ShoreSupplies 是已经卸到岸上的物资，键为 "阵营|坐标"
	ShoreSupplies map[string]int `json:"shore_supplies"`
	// 胜利条件（DESIGN.md 49 行）：剧本目标 + 回合上限，结算后统一判定。
	Objectives     []Objective        `json:"objectives"`
	AircraftLossVP map[string]float64 `json:"aircraft_loss_vp,omitempty"`
	MaxTurns       int                `json:"max_turns"`
	// FleetMaxShips 是本局一支舰队的舰船上限（来自剧本，0 表示 20）。
	FleetMaxShips int `json:"fleet_max_ships"`
	// UnloadInterval 是运输船卸货间隔；0 表示默认 3 回合。
	UnloadInterval int `json:"unload_interval,omitempty"`
	// Turn 是当前回合号（1 起），由服务端每回合结算后递增；引擎内部的胜负判定要用到它。
	Turn int `json:"turn"`
	// AirContacts 是"某个阵营本回合探测到的敌方飞行编队"（键：观察者 → 任务 ID）。
	AirContacts map[string]map[string]*AirContact `json:"air_contacts"`
	// AirContactSeed 只用于把内部航空任务和舰队接触 ID 转成稳定且无任务/编成语义的公开随机 ID。
	AirContactSeed uint64 `json:"air_contact_seed,omitempty"`
	// AirCAPEngagements 记录本回合我方 CAP 与敌方飞行编队接敌时判明的机型与规模（键：观察者 → 任务 ID）。
	AirCAPEngagements map[string]map[string]*AirCAPEngagement `json:"air_cap_engagements,omitempty"`
	// Submarines 是运行时潜艇：部署阶段各阵营只看得见自己那几艘，开战后从双方视图里
	// 消失，只有被发现时才对舰队方显示。
	Submarines map[string]*Submarine `json:"submarines"`
	// SubBattles 是潜艇战战报：交战双方的舰队与潜艇已经同格遭遇，所以双方都可见。
	SubBattles []SubmarineBattle `json:"sub_battles"`
	// 初始舰船数（按阵营），用于"击沉 N 艘"这类目标。
	InitialShipCounts map[string]int `json:"initial_ship_counts"`
	// Phase 是开局阶段标记："deploy" 表示还在部署（双方都在区内摆船，没人打完），
	// "battle"（或老存档的空值）表示正常对局。部署阶段不结算回合，双方都点部署完毕才进第 1 回合。
	Phase string `json:"phase"`
	// DeployZones 是双方的开局与进场部署区（锚点 + 半径），布局验证和地图高亮都靠它。
	DeployZones []DeployZone `json:"deploy_zones"`
	// ReserveUnits / ReserveAircraft 是尚未进场的待命部队，不参与任何战场结算。
	ReserveUnits    map[string]*Unit    `json:"reserve_units,omitempty"`
	ReserveAircraft map[string]*AirUnit `json:"reserve_aircraft,omitempty"`
	// EntryDeployments 记录各阵营正在部署的进场舰船 ID；全局 Phase 仍保持 battle，对手不受影响。
	EntryDeployments map[string][]string `json:"entry_deployments,omitempty"`
	// EntryCompletedTurns 记录战斗中确认进场的回合；该回合剩余时间禁止作业，只能结束回合。
	EntryCompletedTurns map[string]int `json:"entry_completed_turns,omitempty"`
	// EntryNotice 开启确认进场后的敌方战略通报；开局部署期间确认的通报暂存到开战时发送。
	EntryNotice bool `json:"entry_notice,omitempty"`
	// EntryContactLevel 是进场后提供给对手的最低情报等级，沿用该等级的稳定位置误差。
	EntryContactLevel   int             `json:"entry_contact_level,omitempty"`
	PendingEntryNotices map[string]bool `json:"pending_entry_notices,omitempty"`
	// DeployMinCarrierDistance 是开局/进场部署时，各阵营含航母编队之间必须保持的最小六边形距离。
	DeployMinCarrierDistance map[string]int `json:"deploy_min_carrier_distance,omitempty"`
	// Outcome 是当前对局结果：为空表示仍在进行。
	Outcome         *GameOutcome                     `json:"outcome"`
	Fog             FogConfig                        `json:"fog,omitempty"`
	AirClaims       map[string]int                   `json:"air_claims,omitempty"`
	ConfirmedLosses map[string]*ConfirmedEnemyLosses `json:"confirmed_losses,omitempty"`
	// ClaimedSinks 是观测方档案里仍挂着的"敌舰已被我击沉"声称（按舰船 ID）：
	// 敌损台账与敌舰投影从这里读，不随接触丢失而消失，核实不实或确认沉没时才移除。
	ClaimedSinks map[string]map[string]*SunkClaim `json:"claimed_sinks,omitempty"`
	// ClaimTally 是观测方战报计分板的累计流水：飞行员每报一次击沉／瘫痪就记一笔，
	// 核实不实也不扣回（同一艘船可以被"击沉"两次），终局才换成真实台账。
	ClaimTally map[string][]ClaimTallyLine `json:"claim_tally,omitempty"`
	Wreckages  map[string]*Wreckage        `json:"wreckages,omitempty"`
	// FlightTaskSequence 是持久化的任务编号；相同命令序列必须生成相同任务 ID，保证结算可重放。
	FlightTaskSequence uint64 `json:"flight_task_sequence,omitempty"`
	RNGState           uint64 `json:"rng_state"`
	// ClaimRNGState 是战果宣称（空战击落注水、空袭命中注水、虚构战果）专用的随机流，
	// 与真实结算的 RNGState 分离：飞行员报多少不会推移后续真实判定的骰子序列。
	ClaimRNGState uint64            `json:"claim_rng_state,omitempty"`
	Definitions   map[string]string `json:"definition_versions"`
	// DeferredSink 为 true 时，舰船沉没先记进 PendingSinks，等这一轮投弹全部落下再真正移除。
	// 对舰攻击按"一轮投弹里所有炸弹都会砸上去"结算：半路打沉不打断这一轮，
	// 沉没只影响它后面的那轮轻防空、以及后面对其他舰的攻击。
	DeferredSink     bool              `json:"-"`
	PendingSinks     []*Unit           `json:"-"`
	PendingSinkCause map[string]string `json:"-"`
	// ActiveStrikeSurvivors 记录当前正在结算空袭中是否有攻击机存活，用于判断殉爆目击确认。
	ActiveStrikeHasWitness bool            `json:"-"`
	ShoreBombardedFleets   map[string]bool `json:"-"`
	Timeline               *Timeline       `json:"timeline"`
}

type Order struct {
	Type         string   `json:"type"`
	UnitID       string   `json:"unit_id"`
	TargetUnitID string   `json:"target_unit_id"`
	AircraftID   string   `json:"aircraft_id"`
	AircraftIDs  []string `json:"aircraft_ids"`
	TaskID       string   `json:"task_id"`
	Coord        string   `json:"coord"`
	// TargetFleetID 用于 SET_STRIKE_TARGET / LAUNCH_STRIKE：同一 hex 同时有敌方机场和舰队时，
	// 显式指定打哪支舰队；为空时保持旧的“机场优先”行为。
	TargetFleetID string            `json:"target_fleet_id"`
	Heading       string            `json:"heading"`
	SectorWidth   int               `json:"sector_width"`
	Assignments   map[string]string `json:"assignments"`
	// SplitIDs 只用于舰队拆分（SPLIT_FLEET）：选中要拆成新舰队的舰船。
	SplitIDs []string `json:"split_ids"`
	// TaskKind 只用于无线电改令（RETASK_AIR）：打算换成哪种任务。
	TaskKind string `json:"task_kind"`
	// Loadout 只用于换挂载命令（SET_LOADOUT）。
	Loadout string `json:"loadout"`
	// Lane 只在新建打击/侦察编队时用：前端想把它放进面板的第几栏（1 起）。
	// 为空或那一栏已经被占时由服务端挑最小空位，所以这个字段是可选的偏好，不是约束。
	Lane int `json:"lane"`
	// Disperse 用于出击组织方式（SET_STRIKE_DISPERSION）：true = 分批出击，
	// 每回合升空的算子立即独立离场；false = 集中出击，等待任务全员升空。
	Disperse bool `json:"disperse"`
	// Cycle 用于任务循环开关（SET_AIR_CYCLE）：true = 开启自动循环，false = 取消。
	// 语义是"设为"而不是"取反"，重复提交同一条命令不会来回翻转。
	Cycle bool `json:"cycle"`
	// Engagement 用于自动航行的交战设置（SET_AUTO_NAV / SET_ENGAGEMENT）：
	// aggressive=逢敌必战，advantage=优势交战，avoid=避免近战（规则书 362–370 行）。
	Engagement string `json:"engagement"`
}

type StrikeRollAttempt struct {
	Attack int       `json:"attack"`
	Rolls  []float64 `json:"rolls"`
	Hit    bool      `json:"hit"`
}

type StrikeRollLog struct {
	AttackerID      string              `json:"attacker_id"`
	AttackerModel   string              `json:"attacker_model"`
	AttackerFaction string              `json:"attacker_faction"`
	TaskID          string              `json:"task_id"`
	TargetID        string              `json:"target_id"`
	TargetName      string              `json:"target_name"`
	TargetFleetID   string              `json:"target_fleet_id"`
	TargetFleetName string              `json:"target_fleet_name"`
	Coord           string              `json:"coord"`
	Loadout         Loadout             `json:"loadout"`
	Skill           string              `json:"skill"`
	Confusion       bool                `json:"confusion"`
	Night           bool                `json:"night"`
	BaseAttack      int                 `json:"base_attack"`
	AttackValue     int                 `json:"attack_value"`
	PilotTriggered  bool                `json:"pilot_triggered"`
	Chance          float64             `json:"chance_percent"`
	Dice            int                 `json:"dice_per_attack"`
	DiceTier        int                 `json:"dice_tier"`
	Advantage       bool                `json:"advantage"`
	Attempts        []StrikeRollAttempt `json:"attempts"`
	Hits            int                 `json:"hits"`
}

type EngineEvent struct {
	Type       string         `json:"type"`
	Text       string         `json:"text"`
	Audience   string         `json:"audience"`
	StrikeRoll *StrikeRollLog `json:"-"`
}

func ParseCoord(coord string) (int, int, error) {
	if len(coord) != 4 {
		return 0, 0, fmt.Errorf("坐标必须为ABCD格式")
	}
	row, errRow := strconv.Atoi(coord[:2])
	col, errCol := strconv.Atoi(coord[2:])
	if errRow != nil || errCol != nil || row < 1 || col < 1 {
		return 0, 0, fmt.Errorf("无效hex坐标")
	}
	return row, col, nil
}

// Coord 把行列号拼成四字符 hex 坐标（行、列各两位，不足补零）。
//
// 没用 fmt.Sprintf：这是全模拟里调用最密的函数之一，侦察扇面、距离环、航迹展开
// 都在内层循环里按格调它。手写两位拼接比格式化快一个数量级，分配从 3 次降到 1 次。
// 只有两位装不下的越界行列（≥100）才退回格式化，保持原有的十进制输出。
func Coord(row, col int) string {
	if row < 100 && col < 100 && row >= 0 && col >= 0 {
		buf := [4]byte{
			byte('0' + row/10%10), byte('0' + row%10),
			byte('0' + col/10%10), byte('0' + col%10),
		}
		return string(buf[:])
	}
	return fmt.Sprintf("%02d%02d", row, col)
}

func Neighbors(coord string) []string {
	row, col, err := ParseCoord(coord)
	if err != nil {
		return nil
	}
	deltas := [][2]int{{0, -1}, {0, 1}, {-1, 0}, {1, 0}}
	if row%2 == 0 {
		deltas = append(deltas, [2]int{-1, -1}, [2]int{1, -1})
	} else {
		deltas = append(deltas, [2]int{-1, 1}, [2]int{1, 1})
	}
	result := make([]string, 0, 6)
	for _, delta := range deltas {
		r, c := row+delta[0], col+delta[1]
		if r > 0 && c > 0 {
			result = append(result, Coord(r, c))
		}
	}
	return result
}

func offsetCube(row, col int) (int, int, int) {
	zeroCol := col - 1
	zeroRow := row - 1
	x := zeroCol - (zeroRow+(zeroRow&1))/2
	z := zeroRow
	y := -x - z
	return x, y, z
}

// distanceRC 是 Distance 的整数版：已经拿到行列号时直接用，省掉两次坐标串解析。
// 扇面扫描、距离环、距离参照表都在内层循环里算距离，走这里能省掉每格一次 Atoi。
func distanceRC(ar, ac, br, bc int) int {
	ax, ay, az := offsetCube(ar, ac)
	bx, by, bz := offsetCube(br, bc)
	dx, dy, dz := ax-bx, ay-by, az-bz
	if dx < 0 {
		dx = -dx
	}
	if dy < 0 {
		dy = -dy
	}
	if dz < 0 {
		dz = -dz
	}
	if dx > dy && dx > dz {
		return dx
	}
	if dy > dz {
		return dy
	}
	return dz
}

func Distance(a, b string) int {
	ar, ac, errA := ParseCoord(a)
	br, bc, errB := ParseCoord(b)
	if errA != nil || errB != nil {
		return 999
	}
	return distanceRC(ar, ac, br, bc)
}

func BuildDistanceReference(gameMap MapDefinition, origin string, maxDistance int) *DistanceReference {
	originRow, originCol, err := ParseCoord(origin)
	if err != nil || maxDistance < 1 {
		return nil
	}
	reference := &DistanceReference{Origin: origin, MaxDistance: maxDistance, Cells: []DistanceHex{}}
	// 距离用整数算：原来每格都把坐标拼成串再解析回去，一张图就是 2×3328 次 Atoi。
	for row := 1; row <= gameMap.Rows; row++ {
		for col := 1; col <= gameMap.Cols; col++ {
			distance := distanceRC(originRow, originCol, row, col)
			if distance <= maxDistance {
				reference.Cells = append(reference.Cells, DistanceHex{Coord: Coord(row, col), Distance: distance})
			}
		}
	}
	return reference
}

// Timeline 是剧本自带的作战时间线：一回合多少分钟、哪天几点开始整备/放飞/必须回收。
// 不同战役的窗口不一样（珊瑚海 04:00 整备、05:20 升空、19:40 全员回收），所以不能写死在引擎里。
type Timeline struct {
	TurnMinutes  int    `json:"turn_minutes"`
	ServiceStart string `json:"service_start"`
	LaunchStart  string `json:"launch_start"`
	RecoverBy    string `json:"recover_by"`
}
