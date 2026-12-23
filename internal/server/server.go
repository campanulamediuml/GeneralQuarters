package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"generalquarters/internal/game"
	"generalquarters/internal/store"
	"github.com/bytedance/sonic"
	"github.com/gorilla/websocket"
)

// Server 只放"跨房间、但不属于任何一局"的东西：持久化、连接路由、房间表、配置。
//
// 对局状态一律在 roomActor 里：不同房间之间不共享任何可变状态，也没有任何一把锁
// 保护"对局"这件事本身。包级的可变变量在这个包里是不允许的——真要跨房间共享，
// 那它得是不可变的（编译期常量、嵌入资源、查表用的固定表）。
type Server struct {
	store      *store.Store
	contentDir string
	// display 是展示文案字典（content/misc/display.json）：随每份视图下发给前端查表，
	// 前端不再自己写一份"舰种/状态/损伤 → 中文"的映射。
	display       game.Display
	hub           *hub
	actors        sync.Map
	spectators    sync.Map
	secure        bool
	logDir        string
	bots          *botManager
	fog           game.FogConfig
	resolveOrders func(*game.State, []game.Order) []game.EngineEvent
	// 观战页已经是前端 SPA 路由（/watch/{token}），服务端只负责把 token 解析成 room_id。
}

// roomKind 是房间 worker 能受理的消息种类。
//
// 房间的规则是串行的：一条消息读到的就是上一条消息留下的状态，胜负、油量、
// 侦察、待结算命令都在同一个 goroutine 里一环扣一环地变。所以这里不需要
// 版本号、锁、合并窗口——需要的只是"按到达顺序一条一条处理"，
// 以及一份只有 worker 自己能碰的视图缓存（补丁的顺序就是这么来的）。
type roomKind int

const (
	msgState         roomKind = iota // 拉全量：同时记成这名玩家这一侧的底座
	msgEvents                        // 拉战报
	msgCommand                       // 提交命令
	msgReady                         // 完成部署
	msgJoin                          // 加入房间
	msgConnect                       // 连接上线 / 离线
	msgSettle                        // 巡检补结算
	msgPublish                       // 合并后的私有视图刷新
	msgStrikePreview                 // 打击目标的只读预估：不改状态、不推送
	msgDelete                        // 删除对局：连同回放记录一起永久清除
)

func (kind roomKind) String() string {
	switch kind {
	case msgState:
		return "state"
	case msgEvents:
		return "events"
	case msgCommand:
		return "command"
	case msgReady:
		return "ready"
	case msgJoin:
		return "join"
	case msgConnect:
		return "connect"
	case msgSettle:
		return "settle"
	case msgPublish:
		return "publish"
	case msgStrikePreview:
		return "strike_preview"
	case msgDelete:
		return "delete"
	}
	return "unknown"
}

// roomMsg 是一条房间消息：它带够处理这条消息所需的全部输入，worker 按 kind 分派。
// 会产出应答的几种把结果送回 reply（HTTP）或直接入到发起连接的 send（WebSocket）——
// 两者都由 worker 自己做，所以"先入队的全量、后入队的补丁"这个顺序天然成立。
type roomMsg struct {
	kind   roomKind
	roomID string
	// player 是这条消息的身份（已经过 HTTP / WebSocket 鉴权）。
	player store.Player
	// body 是 POST 的请求体原文；命令和 ready 用。
	body []byte
	// token / faction / name / playerID / session 是加入房间用的：加入也必须串行，
	// 否则两个请求能同时抢同一个阵营席位。
	token    string
	faction  string
	name     string
	playerID string
	session  string
	// connected 是这条消息要求玩家变成上线（true）还是离线。
	connected bool
	// client + rpcID：WebSocket 请求。应答由 worker 写进这条连接的 send。
	client *wsClient
	rpcID  string
	// reply：HTTP 请求。worker 处理完把结果放进来就关闭它。
	reply chan roomReply
}

// roomReply 是一条房间消息的结果：状态码 + 已经编码好的 JSON。
type roomReply struct {
	status int
	body   []byte
	// session 只在加入房间时用：HTTP 侧要拿它去种 Cookie。
	session string
}

// wantsReply 说明这条消息要不要给发起方一个答复。
// 连接上下线、巡检结算都是单向的：它们的结果本身就是推送。
func (msg roomMsg) wantsReply() bool {
	return msg.reply != nil || (msg.client != nil && msg.rpcID != "")
}

// answer 把结果送回发起方。只有 worker 会调用它。
func (msg roomMsg) answer(reply roomReply) {
	if msg.reply != nil {
		msg.reply <- reply
		close(msg.reply)
		return
	}
	if msg.client == nil || msg.rpcID == "" {
		return
	}
	frame, err := json.Marshal(wsResponse{Type: "rpc_response", ID: msg.rpcID, Status: reply.status, Body: reply.body})
	if err != nil {
		return
	}
	if !msg.client.enqueue(frame) {
		_ = msg.client.conn.Close()
	}
}

// roomJSON / roomError 是房间消息的两种应答。
func roomJSON(status int, value any) roomReply {
	body, err := json.Marshal(value)
	if err != nil {
		return roomReply{status: http.StatusInternalServerError, body: []byte("{\"error\":\"响应编码失败\"}")}
	}
	return roomReply{status: status, body: body}
}

func roomError(status int, message string) roomReply {
	return roomJSON(status, errorResponse{Error: message})
}

// codedError 把带错误码的引擎错误翻成统一响应：文本按内容表渲染，同时附上 code/params。
func (s *Server) SetFogConfig(fog game.FogConfig) {
	s.fog = fog
}

func (s *Server) codedError(status int, err error) roomReply {
	response := errorResponse{Error: err.Error()}
	if coded, ok := game.AsCoded(err); ok {
		response.ErrorCode = coded.Code
		response.ErrorParams = coded.Params
		if text, rendered := s.display.RenderError(coded.Code, coded.Params); rendered {
			response.Error = text
		}
	}
	return roomJSON(status, response)
}

type roomActor struct {
	msgs chan roomMsg
	// done 关掉之后 worker 退出，投递给它的消息一律被拒。
	// 房间被清理器回收时要靠它把这条 goroutine 和它手里那份 146KB 状态一起放掉：
	// 只从 actors 里删掉引用是不够的，阻塞在 msgs 上的 goroutine 仍然攥着整个房间。
	done      chan struct{}
	stopping  chan struct{}
	lifecycle sync.RWMutex
	stopOnce  sync.Once
	start     sync.Once
	// apply 处理一条消息。生产里它就是 Server.applyRoomMsg；
	// 单元测试会换成自己的实现，用来验证"串行"和"panic 之后还能继续"。
	apply func(roomMsg) roomReply
	// views 是这个房间上一次推给每个玩家的视图。
	// 只由 worker 自己读写，所以不需要锁：这也是补丁顺序天然正确的原因。
	views roomViews
	// room / players 是这个房间在内存里的真值。worker 是唯一的写者，
	// 所以读一律读这里，只有写才过库：以前每条消息都要把 146KB 的 state_blob
	// 从 SQLite 读回来重新解析一遍，读到的却是它自己上一次刚写进去的东西。
	room    store.Room
	players []store.Player
	loaded  bool
	// meta 是这个房间 diff 用的类型元数据缓存。只有 worker 自己读写，所以不需要锁。
	meta                  diffCache
	publishTimer          *time.Timer
	publishDirty          bool
	publishSpectatorDirty bool
}

// roomViews 按玩家缓存上一份推出去的视图，用来算下一次的补丁。
// 同一玩家开两个窗口共享一份：补丁相对"他这一侧上次看到的"，而不是相对每条连接。
type roomViews struct {
	players map[string]map[string]any
}

func newRoomActor(server *Server) *roomActor {
	actor := &roomActor{
		msgs:     make(chan roomMsg, 128),
		done:     make(chan struct{}),
		stopping: make(chan struct{}),
		views:    roomViews{players: map[string]map[string]any{}},
		meta:     newDiffCache(),
	}
	if server != nil {
		actor.apply = server.applyRoomMsg
	}
	return actor
}

// run 是房间唯一的一条处理循环：取消息、处理、应答。所有对权威状态的修改、
// 所有推送都发生在这一个 goroutine 里，所以两条消息之间不可能交错。
func (a *roomActor) run() {
	for {
		select {
		case msg := <-a.msgs:
			a.handle(msg)
		case <-a.done:
			for {
				select {
				case msg := <-a.msgs:
					a.handle(msg)
				default:
					return
				}
			}
		}
	}
}

func (a *roomActor) handle(msg roomMsg) {
	reply := a.applySafely(msg)
	if msg.wantsReply() {
		msg.answer(reply)
	}
}

// shutdown 停掉这条 worker。重复调用安全；已经进来的消息会先处理完再退出。
func (a *roomActor) shutdown() {
	a.stopOnce.Do(func() {
		close(a.stopping)
		a.lifecycle.Lock()
		close(a.done)
		a.lifecycle.Unlock()
	})
}

// send 投递一条消息。关闭与投递使用同一把生命周期锁，已接受的消息一定会被 worker 排空。
func (a *roomActor) send(msg roomMsg) bool {
	a.lifecycle.RLock()
	defer a.lifecycle.RUnlock()
	return a.sendLocked(msg)
}

func (a *roomActor) sendLocked(msg roomMsg) bool {
	select {
	case <-a.stopping:
		return false
	default:
	}
	select {
	case a.msgs <- msg:
		return true
	case <-a.stopping:
		return false
	}
}

func (a *roomActor) post(msg roomMsg) (accepted, full bool) {
	a.lifecycle.RLock()
	defer a.lifecycle.RUnlock()
	select {
	case <-a.stopping:
		return false, false
	default:
	}
	select {
	case a.msgs <- msg:
		return true, false
	default:
		return false, true
	}
}

// applySafely 让一条消息的 panic 只作废它自己：记录日志、回 500，
// 房间继续处理后面的消息。否则一次越界就能把整个房间永久卡死。
func (a *roomActor) applySafely(msg roomMsg) (reply roomReply) {
	defer func() {
		if recovered := recover(); recovered != nil {
			log.Printf("房间 %s 处理 %s 异常：%v\n%s", msg.roomID, msg.kind, recovered, debug.Stack())
			reply = roomError(http.StatusInternalServerError, "房间处理异常")
		}
	}()
	if a.apply == nil {
		return roomReply{}
	}
	return a.apply(msg)
}

// actorRoom 取房间在内存里的真值，第一次访问时从库里读一次。
// 只能从 worker 里调：它是懒加载，语义上属于这个房间的 goroutine 私有的状态。
func (s *Server) actorRoom(roomID string) (*roomActor, error) {
	actor := s.roomActor(roomID)
	if actor.loaded {
		return actor, nil
	}
	ctx := context.Background()
	room, err := s.store.Room(ctx, roomID)
	if err != nil {
		// 房间已经被清理器删掉了：把这个空壳 actor 从 actors 里摘掉并停掉，
		// 否则以后每条针对它的请求都会先造一个新壳，内存里堆一串没有房间的 worker。
		s.actors.Delete(roomID)
		actor.shutdown()
		return nil, err
	}
	players, err := s.store.Players(ctx, roomID)
	if err != nil {
		return nil, err
	}
	// 老存档的补丁都在这里做，只跑一次（第一次访问房间时）：
	//   - weather_turns：NewState 以前漏拷这个字段，天气层一直是空的；
	//   - card.picture：素材路径必须由后端下发，老卡上的 picture 是空的，
	//     以前靠前端按舰名硬编码的图片表兜底，那张表要删掉。
	if scenario, _, catalog, loadErr := game.LoadScenario(s.contentDir, room.State.ScenarioID); loadErr == nil {
		if room.State.WeatherTurns == 0 && room.State.Map.Clouds == "" && scenario.WeatherTurns > 0 {
			room.State.WeatherTurns = scenario.WeatherTurns
			game.EnsureWeather(&room.State)
		}
		game.BackfillCardPictures(&room.State, catalog)
		// 旧剧本/旧存档里机场类型可能是 field/heavy/major：载入时归一一次，
		// 前端只认 small/medium/large/seaplane，不再自己兜一层兼容。
		for _, airfield := range room.State.Airfields {
			if airfield != nil {
				airfield.Type = game.NormalizeAirfieldType(airfield.Type)
			}
		}
	}
	actor.room, actor.players, actor.loaded = room, players, true
	return actor, nil
}

// setReady / setConnected 把刚落库的标记同步进内存：
// 下一次投影读的是内存，漏同步的话玩家会一直看到旧的准备/在线状态。
func (a *roomActor) setReady(playerID string, ready bool) {
	for index := range a.players {
		if a.players[index].ID == playerID {
			a.players[index].Ready = ready
			return
		}
	}
}

func (a *roomActor) clearReady() {
	for index := range a.players {
		a.players[index].Ready = false
	}
}

func (a *roomActor) setConnected(playerID string, connected bool) {
	for index := range a.players {
		if a.players[index].ID == playerID {
			a.players[index].Connected = connected
			return
		}
	}
}

// applyRoomMsg 是房间 worker 的分派表：一个房间能发生的事就这几种，全在这里。
func (s *Server) applyRoomMsg(msg roomMsg) roomReply {
	switch msg.kind {
	case msgState:
		return s.doState(msg)
	case msgEvents:
		return s.doEvents(msg)
	case msgCommand:
		return s.doCommand(msg)
	case msgReady:
		return s.doReady(msg)
	case msgJoin:
		return s.doJoin(msg)
	case msgConnect:
		s.doConnect(msg)
	case msgSettle:
		s.doSettle(msg)
	case msgPublish:
		s.doPublish(msg)
	case msgStrikePreview:
		return s.doStrikePreview(msg)
	case msgDelete:
		return s.doDelete(msg)
	}
	return roomReply{}
}

type strikePreviewRequest struct {
	TaskID        string   `json:"task_id"`
	AircraftIDs   []string `json:"aircraft_ids"`
	Coord         string   `json:"coord"`
	TargetFleetID string   `json:"target_fleet_id"`
}

// doStrikePreview 只读：估一支打击编队"如果现在去打这个目标"的时间表。
// 它排在房间 worker 里是为了和命令读同一份状态，但既不落库也不推送——
// 玩家点"取消"时什么都不用撤。
func (s *Server) doStrikePreview(msg roomMsg) roomReply {
	var request strikePreviewRequest
	if len(msg.body) > 0 {
		if err := decodeBody(msg.body, &request); err != nil {
			return roomError(http.StatusBadRequest, err.Error())
		}
	}
	if len(request.AircraftIDs) > 20 {
		return roomError(http.StatusBadRequest, "aircraft_ids一次最多20个")
	}
	actor, err := s.actorRoom(msg.roomID)
	if err != nil {
		return roomError(http.StatusNotFound, "房间不存在")
	}
	player, found := findPlayer(actor.players, msg.player.ID)
	if !found {
		return roomError(http.StatusNotFound, "玩家不存在")
	}
	preview, err := game.PreviewStrike(actor.room.State, player.Faction, request.TaskID, request.AircraftIDs, request.Coord, request.TargetFleetID)
	if err != nil {
		return s.codedError(http.StatusConflict, err)
	}
	return roomJSON(http.StatusOK, preview)
}

type createRoomRequest struct {
	ScenarioID string `json:"scenario_id"`
	// Solo 是单人房：只允许一个玩家席位，一名玩家 ready 就结算。
	// 双人对局必须两个人都在、都 ready，否则房间会"自己跟自己跑"。
	Solo        bool `json:"solo,omitempty"`
	BotOpponent bool `json:"bot_opponent,omitempty"`
}

type joinRoomRequest struct {
	Token   string `json:"token"`
	Faction string `json:"faction"`
	Name    string `json:"name"`
}

type commandRequest struct {
	CommandID string `json:"command_id"`
	// BaseTurn：客户端提交这条命令时看到的回合号。只用来拒绝"回合已经结算"的过期提交；
	// 同回合内的重复操作一律接受（后写的覆盖先写的），不需要也不应该比对版本号。
	// 0 表示没带（老客户端/脚本），不做回合校验。
	BaseTurn      int               `json:"base_turn"`
	Type          string            `json:"type"`
	UnitID        string            `json:"unit_id"`
	TargetUnitID  string            `json:"target_unit_id"`
	AircraftID    string            `json:"aircraft_id"`
	AircraftIDs   []string          `json:"aircraft_ids"`
	TaskID        string            `json:"task_id"`
	Coord         string            `json:"coord"`
	TargetFleetID string            `json:"target_fleet_id"`
	Heading       string            `json:"heading"`
	SectorWidth   int               `json:"sector_width"`
	Assignments   map[string]string `json:"assignments"`
	SplitIDs      []string          `json:"split_ids"`
	TaskKind      string            `json:"task_kind"`
	Loadout       string            `json:"loadout"`
	// Lane：新建打击/侦察编队时前端想放进面板的第几栏（1 起），可选的偏好。
	Lane int `json:"lane"`
	// Disperse：SET_STRIKE_DISPERSION 用（true=分批出击）。
	Disperse bool `json:"disperse"`
	// Cycle：SET_AIR_CYCLE 用（true=开启自动任务循环，false=取消）。
	Cycle bool `json:"cycle"`
	// Engagement：SET_AUTO_NAV / SET_ENGAGEMENT 用（aggressive/advantage/avoid）。
	Engagement string `json:"engagement"`
}

// deleteRoomRequest 是删除对局的请求体：token 是房间邀请 token，可以不带——
// 当前会话就是这场对局的玩家时，凭会话 Cookie 也能删。
type deleteRoomRequest struct {
	Token string `json:"token"`
}

type readyRequest struct {
	// BaseTurn 见 commandRequest：只拦"回合已结算"的过期 ready，不比对版本号。
	BaseTurn int  `json:"base_turn"`
	Ready    bool `json:"ready"`
}

type roomResponse struct {
	RoomID    string `json:"room_id"`
	PlayerID  string `json:"player_id,omitempty"`
	Faction   string `json:"faction,omitempty"`
	JoinToken string `json:"join_token,omitempty"`
}

type errorResponse struct {
	Error string `json:"error"`
	// ErrorCode / ErrorParams 让客户端按同一份文案表本地化；
	// Error 仍然按内容表渲染好下发，老客户端不用改。
	ErrorCode   string            `json:"error_code,omitempty"`
	ErrorParams map[string]string `json:"error_params,omitempty"`
}

func New(store *store.Store, contentDir string, secureCookie bool, logDir string) *Server {
	display, displayErr := game.LoadDisplay(contentDir)
	if displayErr != nil {
		log.Printf("读取展示文案失败：%v", displayErr)
	}
	s := &Server{store: store, contentDir: contentDir, secure: secureCookie, logDir: logDir, display: display, resolveOrders: game.ResolveOrders, bots: newBotManager(store, logDir)}
	s.hub = newHub()
	// 进程刚起来，谁都不在线：库里留着的 connected=1 全是上一次的残留，先清零。
	// 不清的话，"没人在线"这个条件永远不成立，闲置房间一个也回收不掉。
	if err := store.ResetConnections(context.Background()); err != nil {
		log.Printf("清零在线标记失败：%v", err)
	}
	return s
}

func (s *Server) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/rooms", s.createRoom)
	mux.HandleFunc("POST /api/v1/rooms/join", s.joinRoom)
	mux.HandleFunc("GET /api/v1/rulebook", s.rulebookDoc)
	mux.HandleFunc("GET /api/v1/api-docs", s.apiDocs)
	mux.HandleFunc("GET /api/v1/gq-api-docs", s.gqAPIDocs)
	mux.HandleFunc("GET /api/v1/airplanes", s.airplaneCatalog)
	mux.HandleFunc("GET /api/v1/scenarios", s.listScenarioDocs)
	mux.HandleFunc("GET /api/v1/scenarios/{id}/brief", s.scenarioBriefDoc)
	mux.HandleFunc("GET /api/v1/watch/", s.resolveWatchRoom)
	mux.HandleFunc("GET /api/v1/replays", s.listReplays)
	mux.HandleFunc("GET /api/v1/replays/{roomID}/turns/{turn}", s.replayTurn)
	mux.HandleFunc("DELETE /api/v1/rooms/{roomID}", s.deleteRoom)
	mux.HandleFunc("GET /ws", s.webSocket)
	// content/ 下的静态素材（兵牌剪影等）：路径由舰船卡的 picture 字段给出，
	// 例如 /content/misc/image/ship/new_orleans.png。换图只要替换数据目录里的文件，
	// 既不用重新构建前端，也不用重启（FileServer 每次读盘）。
	mux.Handle("GET /content/", http.StripPrefix("/content/", http.FileServer(http.Dir(s.contentDir))))
}

func (s *Server) createRoom(w http.ResponseWriter, r *http.Request) {
	var request createRoomRequest
	if err := decodeJSON(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if request.ScenarioID == "" {
		request.ScenarioID = "_coral_real"
	}
	scenario, gameMap, catalog, err := game.LoadScenario(s.contentDir, request.ScenarioID)
	if err != nil {
		writeError(w, http.StatusBadRequest, "载入剧本失败："+err.Error())
		return
	}
	seed, err := randomUint64()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "随机数初始化失败")
		return
	}
	state, err := game.NewState(scenario, gameMap, catalog, seed)
	if err != nil {
		writeError(w, http.StatusBadRequest, "剧本校验失败："+err.Error())
		return
	}
	state.Fog = s.fog
	if request.Solo && request.BotOpponent {
		writeError(w, http.StatusBadRequest, "solo与bot_opponent不能同时启用")
		return
	}
	if request.BotOpponent {
		if _, _, err := botExecutables(); err != nil {
			writeError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
	}
	roomID, _ := randomHex(8)
	joinToken, _ := randomToken(12)
	// 创建只初始化空房间；A/B 都通过同一个加入接口取得对称的玩家会话。
	room := store.Room{ID: roomID, JoinToken: joinToken, Status: "running", Turn: 1, Version: 1, State: state, Solo: request.Solo}
	if err := s.store.CreateRoom(r.Context(), room); err != nil {
		writeError(w, http.StatusInternalServerError, "创建房间失败")
		return
	}
	if request.BotOpponent {
		if err := s.bots.request(roomID, joinToken, request.ScenarioID); err != nil {
			writeError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
	}
	writeJSON(w, http.StatusCreated, roomResponse{RoomID: roomID, JoinToken: formatToken(joinToken)})
}

func (s *Server) joinRoom(w http.ResponseWriter, r *http.Request) {
	var request joinRoomRequest
	if err := decodeJSON(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	token := game.NormalizeToken(request.Token)
	if len(token) != 12 {
		writeError(w, http.StatusBadRequest, "请输入12位房间token")
		return
	}
	faction := strings.ToUpper(strings.TrimSpace(request.Faction))
	if faction != "A" && faction != "B" {
		writeError(w, http.StatusBadRequest, "阵营必须是 A 或 B")
		return
	}
	roomID, err := s.store.RoomIDByToken(r.Context(), token)
	if err != nil {
		writeError(w, http.StatusBadRequest, "房间token无效")
		return
	}
	if player, ok := s.webSocketPlayer(r); ok && player.RoomID == roomID && player.Faction == faction {
		s.bots.humanJoined(roomID, faction)
		writeJSON(w, http.StatusOK, roomResponse{RoomID: player.RoomID, PlayerID: player.ID, Faction: player.Faction})
		return
	}
	playerID, _ := randomHex(12)
	session, _ := randomHex(32)
	// 加入也走房间队列：席位判断和落库必须原子，否则两个请求能同时抢一个阵营。
	reply := s.askRoom(roomMsg{kind: msgJoin, roomID: roomID, token: token, faction: faction, name: request.Name, playerID: playerID, session: session})
	if reply.status != http.StatusOK {
		writeRoomReply(w, reply)
		return
	}
	s.setSessionCookie(w, session)
	s.bots.humanJoined(roomID, faction)
	writeRoomReply(w, reply)
}

// deleteRoom 永久删除一场对局和它的回放记录。房间和回放是同一份记录，所以没打完的对局也能删：
// 还在房间里的玩家会被请出，这一局的 Bot 和观战一并停掉。
//
// 凭证二选一：房间邀请 token，或者本浏览器里这场对局的玩家会话。回放列表是公开的，
// 不能让任何看得到列表的人都把别人的对局删掉。
func (s *Server) deleteRoom(w http.ResponseWriter, r *http.Request) {
	roomID := r.PathValue("roomID")
	var request deleteRoomRequest
	if r.ContentLength != 0 {
		body, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, 1<<20))
		if err != nil {
			writeError(w, http.StatusBadRequest, "请求体无效")
			return
		}
		if len(bytes.TrimSpace(body)) > 0 {
			if err := decodeBody(body, &request); err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
		}
	}
	token := game.NormalizeToken(request.Token)
	// 会话就是这场对局的玩家：不必再报 token。
	if player, ok := s.webSocketPlayer(r); !ok || player.RoomID != roomID {
		joinToken, err := s.store.RoomJoinToken(r.Context(), roomID)
		if err == sql.ErrNoRows {
			writeError(w, http.StatusNotFound, "对局不存在")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "读取对局失败")
			return
		}
		if token == "" {
			writeError(w, http.StatusForbidden, "只有持有房间 token 或本场对局玩家会话的人才能删除对局")
			return
		}
		if token != joinToken {
			writeError(w, http.StatusForbidden, "房间 token 不正确：只有持有 token 的人才能删除这场对局")
			return
		}
	}
	writeRoomReply(w, s.askRoom(roomMsg{kind: msgDelete, roomID: roomID}))
}

// doDelete 在房间 worker 里删除对局：排在它前面的命令先处理完，之后的消息一律被拒，
// 所以不会出现"删完又被一条迟到的命令写回去"。
func (s *Server) doDelete(msg roomMsg) roomReply {
	actor, err := s.actorRoom(msg.roomID)
	if err != nil {
		return roomError(http.StatusNotFound, "对局不存在")
	}
	if err := s.store.DeleteRoom(context.Background(), msg.roomID); err != nil {
		return roomError(http.StatusInternalServerError, "删除对局失败")
	}
	s.bots.stop(msg.roomID)
	if s.logDir != "" {
		_ = os.RemoveAll(filepath.Join(s.logDir, "bots", msg.roomID))
	}
	if worker, ok := s.spectators.LoadAndDelete(msg.roomID); ok {
		worker.(*spectatorWorker).stop()
	}
	s.hub.closeRoomDeleted(msg.roomID)
	if actor.publishTimer != nil {
		actor.publishTimer.Stop()
	}
	// 先从表里摘掉再停 worker：摘掉之后针对这个房间的请求会落到一个新 actor 上，
	// 它从库里读不到房间，会自己报"对局不存在"并退出。
	if s.actors.CompareAndDelete(msg.roomID, actor) {
		actor.shutdown()
	}
	log.Printf("对局 %s 已被删除（房间、回合快照与战报一并清除）", msg.roomID)
	return roomJSON(http.StatusOK, map[string]any{"deleted": true, "room_id": msg.roomID})
}

// doJoin 在房间 worker 里加入：阵营席位判断和落库是同一个串行动作。
func (s *Server) doJoin(msg roomMsg) roomReply {
	// 先加载再落库：加入之后 players 里会多一条，接进内存比再读一次库省事也省一次查询。
	actor, err := s.actorRoom(msg.roomID)
	if err != nil {
		return roomError(http.StatusNotFound, "房间不存在")
	}
	player, err := s.store.JoinRoom(context.Background(), msg.token, msg.faction, strings.TrimSpace(msg.name), msg.playerID, hashToken(msg.session))
	if err != nil {
		if errors.Is(err, store.ErrFactionOccupied) || errors.Is(err, store.ErrRoomFull) {
			return roomError(http.StatusConflict, err.Error())
		}
		return roomError(http.StatusBadRequest, err.Error())
	}
	actor.players = append(actor.players, player)
	s.schedulePublish(actor)
	body, err := json.Marshal(roomResponse{RoomID: player.RoomID, PlayerID: player.ID, Faction: player.Faction})
	if err != nil {
		return roomError(http.StatusInternalServerError, "响应编码失败")
	}
	return roomReply{status: http.StatusOK, body: body, session: msg.session}
}

// doConnect 记录玩家上下线，并推给对手（双方的 players 里都带在线状态）。
func (s *Server) doConnect(msg roomMsg) {
	if err := s.store.SetConnected(context.Background(), msg.playerID, msg.connected); err == nil {
		if actor, err := s.actorRoom(msg.roomID); err == nil {
			actor.setConnected(msg.playerID, msg.connected)
			s.schedulePublish(actor)
		}
	}
}

// commandFingerprint 把一条命令的可识别字段拼成指纹：用来区分"同一命令重试"和
// "复用 command_id 的另一条命令"。只取业务字段，不含 command_id / base_turn。
func commandFingerprint(request commandRequest) string {
	assignments := ""
	if len(request.Assignments) > 0 {
		encoded, _ := json.Marshal(request.Assignments)
		assignments = string(encoded)
	}
	parts := []string{
		request.Type, request.UnitID, request.TargetUnitID, request.AircraftID,
		strings.Join(request.AircraftIDs, ","), request.TaskID, request.Coord, request.TargetFleetID, request.Heading,
		strconv.Itoa(request.SectorWidth),
		strings.Join(request.SplitIDs, ","), assignments,
		request.TaskKind, request.Loadout, strconv.Itoa(request.Lane), strconv.FormatBool(request.Disperse), request.Engagement, strconv.FormatBool(request.Cycle),
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(sum[:8])
}

// doCommand 在房间 worker 里处理一条命令：校验、落库、必要时立刻改权威状态，
// 最后把这次变更推出去。因为它跑在 worker 里，"两条并发命令谁先生效"
// 和"先落库再推送"都是这一条队列说了算。
func (s *Server) doCommand(msg roomMsg) roomReply {
	ctx := context.Background()
	roomID, player := msg.roomID, msg.player
	var request commandRequest
	if err := decodeBody(msg.body, &request); err != nil {
		return roomError(http.StatusBadRequest, err.Error())
	}
	if request.CommandID == "" || len(request.CommandID) > 128 {
		return roomError(http.StatusBadRequest, "command_id无效")
	}
	fingerprint := commandFingerprint(request)
	if response, stored, found, err := s.store.CommandResponse(ctx, player.ID, request.CommandID); err == nil && found {
		// 同一个 command_id 必须是同一条命令：客户端重启后从 1 重新计数的情况下，
		// 沿用旧 ID 提交新命令以前会静默返回旧回执（HTTP 200），新命令被吞掉。
		if stored != "" && stored != fingerprint {
			return roomError(http.StatusBadRequest, "command_id已被其他命令使用，请换一个新的ID")
		}
		return roomReply{status: http.StatusOK, body: []byte(response)}
	}
	actor, err := s.actorRoom(roomID)
	if err != nil {
		return roomError(http.StatusNotFound, "房间不存在")
	}
	room := actor.room
	// 身份用房间内存里的记录：连接是几分钟前建的，用连接上那份旧的 ready
	// 会绕过"就绪即冻结"，换过阵营之后也会按老阵营校验命令。
	fresh, found := findPlayer(actor.players, player.ID)
	if !found {
		return roomError(http.StatusNotFound, "玩家不存在")
	}
	player = fresh
	if room.State.Outcome != nil {
		return roomError(http.StatusBadRequest, "对局已经结束："+room.State.Outcome.Reason)
	}
	// 就绪即冻结：点"完成部署"那一刻本回合的操作就锁死了，之后服务端拒绝任何修改。
	// 投降是唯一例外：它已经不需要修改本回合命令，且必须能在等待对手时结束对局。
	// 以前这里会自动把 ready 撤回再接受命令，等于"准备"完全没有约束力：
	// 玩家点了准备还能继续改，对手以为局面定了，结算出来的却是改过的版本。
	deployPhase := game.InDeployPhase(room.State)
	entryPhase := game.InEntryDeployment(room.State, player.Faction)
	// 点过"部署完毕"就是部署结束，和回合内的"就绪"一样锁死操作。
	// 以前部署阶段特意允许再拖一次并顺手撤回 ready，结果玩家点了部署完毕、
	// 手滑挪了一下舰队，准备状态就被无声撤掉了。
	if player.Ready && request.Type != "SURRENDER" {
		if deployPhase {
			return roomError(http.StatusConflict, "部署已经完成：点过「部署完毕」后操作就锁定了，等对手也点完进入第 1 回合")
		}
		return roomError(http.StatusConflict, "本回合已就绪，操作已锁定：双方就绪后由服务器统一结算，下一回合才能再操作")
	}
	// 同回合内的操作本来就该互相覆盖：订单按 (room, turn, player, unit) 落库，后写的顶掉先写的。
	// 唯一必须拒绝的是"回合已经结算完"——那说明这条命令是基于上一回合的战场做的决定，
	// 落到新回合会错误地执行（比如把已经开出去的舰再挪一次）。
	if request.BaseTurn > 0 && request.BaseTurn != room.Turn {
		return roomError(http.StatusConflict, "本回合已经结算：请基于当前回合重新操作")
	}
	order := game.Order{Type: request.Type, UnitID: request.UnitID, TargetUnitID: request.TargetUnitID, AircraftID: request.AircraftID, AircraftIDs: request.AircraftIDs, TaskID: request.TaskID, Coord: game.NormalizeToken(request.Coord), TargetFleetID: request.TargetFleetID, Heading: strings.ToUpper(request.Heading), SectorWidth: request.SectorWidth, Assignments: request.Assignments, SplitIDs: request.SplitIDs, TaskKind: strings.ToLower(request.TaskKind), Loadout: strings.ToLower(request.Loadout), Lane: request.Lane, Disperse: request.Disperse, Engagement: strings.ToLower(request.Engagement), Cycle: request.Cycle}
	if err := game.ValidateOrder(room.State, player.Faction, order); err != nil {
		// 带码的错误交给统一渲染：文案来自 content 的错误表，前端也能拿 code 自己翻。
		return s.codedError(http.StatusBadRequest, err)
	}
	// 无线电机会在提交时就要扣：同一回合里重复给同一个编队发命令必须立刻被拒绝，
	// 不能等到结算阶段才丢弃（那样玩家会以为第二次也发出去了）。
	if game.IsRadioOrder(order.Type) {
		if used := pendingRadioTask(ctx, s.store, roomID, room.Turn, player.ID, order.TaskID); used {
			return roomError(http.StatusBadRequest, "该编队本回合已经发过无线电，不能再通信")
		}
	}
	if game.IsImmediateOrder(order.Type) || order.Type == "MERGE_FLEET" || order.Type == "REORGANIZE_HEX" || game.IsAirOrder(order.Type) || order.Type == "SET_HEADING" || order.Type == "SET_LOADOUT" || order.Type == "SET_AUTO_NAV" || order.Type == "SET_ENGAGEMENT" {
		room, err = cloneRoom(room)
		if err != nil {
			return roomError(http.StatusInternalServerError, "复制房间状态失败")
		}
		var events []game.EngineEvent
		switch order.Type {
		case "SET_HEADING":
			events = game.SetFleetHeading(&room.State, game.FleetKey(room.State.Units[order.UnitID]), order.Heading)
		case "SET_LOADOUT":
			events = game.ApplyLoadoutOrder(&room.State, order)
		case "SET_AUTO_NAV":
			events = game.ApplyNavOrder(&room.State, order)
		case "SET_ENGAGEMENT":
			events = game.ApplyEngagementOrder(&room.State, order)
		case "DEPLOY_SUB":
			events = game.ApplySubDeploy(&room.State, order)
		case "SPLIT_FLEET":
			events = game.ApplySplitFleet(&room.State, order)
		case "BEGIN_ENTRY":
			events = game.BeginEntryDeployment(&room.State, player.Faction)
		case "CONFIRM_ENTRY":
			events = game.ConfirmEntryDeployment(&room.State, player.Faction)
		case "SURRENDER":
			events = game.Surrender(&room.State, player.Faction)
		case "SET_MOVE":
			if deployPhase || entryPhase {
				// 部署阶段是自由摆放：整支舰队立刻挪过去，不排进本回合计划。
				events = game.ApplyDeployMove(&room.State, order)
				break
			}
			// 移动命令走下面 SaveOrder 的"本回合规划"通道，真正的位移在回合结算里执行。
			return s.savePlannedOrder(ctx, actor, msg, request, order)
		case "LAUNCH_CAP", "LAUNCH_ASW", "LAUNCH_RECON", "LAUNCH_STRIKE", "LAUNCH_COVER", "LAUNCH_TRANSFER", "PREPARE_AIR", "LIFT_TO_DECK", "RETURN_TO_HANGAR", "RECOVER_AIR", "PRIORITIZE_AIR_TASK", "SET_STRIKE_TARGET", "SET_STRIKE_DISPERSION", "ARM_AIR", "SET_AIR_CYCLE":
			if game.IsAirfieldOrder(room.State, order) {
				events = game.ApplyGroundAirOrder(&room.State, order)
			} else {
				events = game.ApplyAirOrder(&room.State, order)
			}
			if order.Type == "SET_STRIKE_DISPERSION" {
				log.Printf("DEBUG dispersion order %+v events=%d", order, len(events))
			}
		default:
			events = game.ApplyImmediateOrganization(&room.State, order)
		}
		response, _ := json.Marshal(map[string]any{"accepted": true, "command_id": request.CommandID, "turn": room.Turn})
		room, err = s.store.ApplyImmediate(ctx, room, player.ID, request.CommandID, fingerprint, string(response), room.State, events)
		if err != nil {
			return roomError(http.StatusConflict, "命令结算失败："+err.Error())
		}
		actor.room = room
		s.schedulePublish(actor)
		return roomReply{status: http.StatusOK, body: response}
	}
	response, _ := json.Marshal(map[string]any{"accepted": true, "command_id": request.CommandID})
	if err := s.store.SaveOrder(ctx, roomID, room.Turn, player.ID, request.CommandID, order, string(response), fingerprint); err != nil {
		return roomError(http.StatusInternalServerError, "保存命令失败")
	}
	s.schedulePublish(actor)
	return roomReply{status: http.StatusOK, body: response}
}

// pendingRadioTask 检查本回合是否已经有无线电命令发给了同一个编队。
// 幂等重试在外层 CommandResponse 就命中了，走不到这里，所以不必区分 command_id。
func pendingRadioTask(ctx context.Context, s *store.Store, roomID string, turn int, playerID, taskID string) bool {
	records, err := s.Orders(ctx, roomID, turn, playerID)
	if err != nil {
		return false
	}
	for _, record := range records {
		if record.Order.TaskID == taskID && game.IsRadioOrder(record.Order.Type) {
			return true
		}
	}
	return false
}

// savePlannedOrder 把版本、幂等回执和待结算命令作为一个事务保存。
func (s *Server) savePlannedOrder(ctx context.Context, actor *roomActor, msg roomMsg, request commandRequest, order game.Order) roomReply {
	response, _ := json.Marshal(map[string]any{"accepted": true, "command_id": request.CommandID, "turn": actor.room.Turn})
	room, err := s.store.SavePlannedOrder(ctx, actor.room, msg.player.ID, request.CommandID, order, string(response), commandFingerprint(request))
	if err != nil {
		return roomError(http.StatusInternalServerError, "保存命令失败："+err.Error())
	}
	actor.room = room
	s.schedulePublish(actor)
	return roomReply{status: http.StatusOK, body: response}
}

func cloneRoom(room store.Room) (store.Room, error) {
	type roomStateSnapshot struct {
		State          game.State              `json:"state"`
		AircraftRoster map[string]game.AirUnit `json:"aircraft_roster"`
		DeferredSink   bool                    `json:"deferred_sink"`
		PendingSinks   []*game.Unit            `json:"pending_sinks"`
	}
	snapshot := roomStateSnapshot{
		State: room.State, AircraftRoster: room.State.AircraftRoster,
		DeferredSink: room.State.DeferredSink, PendingSinks: room.State.PendingSinks,
	}
	data, err := sonic.ConfigFastest.Marshal(snapshot)
	if err != nil {
		return room, err
	}
	var cloned roomStateSnapshot
	if err := sonic.ConfigFastest.Unmarshal(data, &cloned); err != nil {
		return room, err
	}
	cloned.State.AircraftRoster = cloned.AircraftRoster
	cloned.State.DeferredSink = cloned.DeferredSink
	cloned.State.PendingSinks = cloned.PendingSinks
	room.State = cloned.State
	return room, nil
}

// resolveRoomTurn 包一层 panic 兜底：出错时不得提交部分结算后的状态。
func (s *Server) resolveRoomTurn(state *game.State, orders []game.Order) (events []game.EngineEvent, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			log.Printf("回合结算异常：%v\n%s", recovered, debug.Stack())
			events = nil
			err = fmt.Errorf("回合结算异常：%v", recovered)
		}
	}()
	return s.resolveOrders(state, orders), nil
}

// StartTurnReconciler 周期巡检"所有玩家都已 ready、房间却没动"的对局。
// 重启会把 ready 标记留在库里，但不会再有新的 ready 请求触发结算，
// handleReady 里的结算逻辑永远等不到第二次触发——T108 卡住就是这个原因。
func (s *Server) StartTurnReconciler(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(20 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.settleStalledRooms(ctx)
			}
		}
	}()
}

// idleRoomAfter 是房间常驻内存的闲置上限：12 小时没人连、也没出过命令，就把内存里这份放掉。
// 一个房间常驻内存的不只是 146KB 的状态：还有整份战报、视图缓存、diff 元数据和一条 worker
// goroutine，攒多了进程只会越来越胖。**库里的记录一律保留**：房间、事件、回合快照、指令回执
// 都是复盘用的，下次打开房间时按 state_blob 重新载入，跟一直挂着没有区别。
const idleRoomAfter = 12 * time.Hour

// StartRoomJanitor 周期释放闲置房间占的内存：停掉 worker、断开还挂在上面的连接，
// 但一行数据库记录都不删。
func (s *Server) StartRoomJanitor(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.sweepIdleRooms(ctx)
			}
		}
	}()
}

// sweepIdleRooms 只释放内存，不动数据库：对战日志、回合快照和事件都留着复盘用，
// 房间下次被打开时会从 state_blob 重新载入。判定条件是"超过 idleRoomAfter 没活动"
// 且"现在没有玩家在线"（有人的房间哪怕一整天没出命令也不清）。
func (s *Server) sweepIdleRooms(ctx context.Context) {
	ids, err := s.store.IdleRoomIDs(ctx, idleRoomAfter)
	if err != nil {
		log.Printf("巡检闲置房间失败：%v", err)
		return
	}
	for _, roomID := range ids {
		// 先原子地摘掉，再停 worker：摘掉之后新消息会落到一个新 actor 上按需从库里重载，
		// 而不是投进一条正在退出的 worker。
		value, ok := s.actors.LoadAndDelete(roomID)
		if !ok {
			continue // 本来就不在内存里，没东西可放
		}
		if actor, alive := value.(*roomActor); alive {
			actor.shutdown()
		}
		s.hub.closeRoom(roomID, "房间闲置太久，内存已释放；刷新页面会从存档重新载入")
		log.Printf("释放闲置房间 %s 的内存（超过 %s 没有活动，存档与对战日志保留）", roomID, idleRoomAfter)
	}
}

// stalledReadyAfter 是允许的静止时间：正常结算就在 ready 请求里完成，
// 超过这个时间还没推进，说明触发结算的请求已经丢了。
const stalledReadyAfter = 45 * time.Second

func (s *Server) settleStalledRooms(ctx context.Context) {
	rooms, err := s.store.StalledReadyRooms(ctx, stalledReadyAfter)
	if err != nil {
		return
	}
	for _, room := range rooms {
		// 单向消息：补结算的结果本身就是推送，不需要应答。
		s.postRoom(roomMsg{kind: msgSettle, roomID: room.ID})
	}
}

// doSettle 在房间 worker 里补一次结算：双方都已 ready 但没人再触发结算
// （进程重启后就是这样），由巡检捡起来。
func (s *Server) doSettle(msg roomMsg) {
	ctx := context.Background()
	roomID := msg.roomID
	actor, err := s.actorRoom(roomID)
	if err != nil || actor.room.Status != "running" || actor.room.State.Outcome != nil {
		return
	}
	room := actor.room
	if len(actor.players) == 0 || (!room.Solo && len(actor.players) < 2) {
		return
	}
	for _, player := range actor.players {
		if !player.Ready {
			return
		}
	}
	if game.InDeployPhase(room.State) {
		// 部署阶段就卡在这里：双方都点了部署完毕、但触发的那条请求丢了（比如重启）。
		room, err = cloneRoom(room)
		if err != nil {
			return
		}
		events := game.StartBattle(&room.State)
		started, err := s.store.StartBattle(ctx, room, room.State, events)
		if err != nil {
			return
		}
		actor.room = started
		actor.clearReady()
		log.Printf("房间 %s 双方已点部署完毕但没开战，巡检已开始第 1 回合", roomID)
		s.schedulePublish(actor)
		return
	}
	records, err := s.store.Orders(ctx, roomID, room.Turn, "")
	if err != nil {
		return
	}
	orders := make([]game.Order, 0, len(records))
	for _, record := range records {
		orders = append(orders, record.Order)
	}
	room, err = cloneRoom(room)
	if err != nil {
		return
	}
	room.State.Turn = room.Turn
	events, err := s.resolveRoomTurn(&room.State, orders)
	if err != nil {
		return
	}
	room.State.Turn = room.Turn + 1
	resolved, err := s.storeResolvedRoom(ctx, room, events)
	if err != nil {
		return
	}
	actor.room = resolved
	actor.clearReady()
	log.Printf("房间 %s 双方已 ready 但停在第 %d 回合，巡检已自动结算", roomID, room.Turn)
	s.schedulePublish(actor)
}

// doReady 处理"完成部署"。它可能顺手结算整个回合：双方都 ready 时，
// 命令在同一条队列里取出来、按顺序执行，然后统一推送。
func (s *Server) doReady(msg roomMsg) roomReply {
	ctx := context.Background()
	roomID, player := msg.roomID, msg.player
	var request readyRequest
	if err := decodeBody(msg.body, &request); err != nil {
		return roomError(http.StatusBadRequest, err.Error())
	}
	actor, err := s.actorRoom(roomID)
	if err != nil {
		return roomError(http.StatusNotFound, "房间不存在")
	}
	room := actor.room
	if request.BaseTurn > 0 && request.BaseTurn != room.Turn {
		return roomError(http.StatusConflict, "本回合已经结算：请基于当前回合重新操作")
	}
	deployPhase := game.InDeployPhase(room.State)
	// 就绪必须不可逆：ready 之后不能再改主意，也不能用 ready:false 解锁。
	// 需要改部署就等本回合结算。前端已经没有撤销按钮，脚本也必须遵守同一规则。
	// 部署阶段是例外：还没开战，"部署完毕"必须能撤回，否则改个阵型就卡死了。
	if !request.Ready && !deployPhase {
		return roomError(http.StatusBadRequest, "ready 一旦提交不可撤销；请等待本回合结算")
	}
	if room.State.Outcome != nil {
		return roomError(http.StatusBadRequest, "对局已经结束："+room.State.Outcome.Reason)
	}
	if request.Ready && game.InEntryDeployment(room.State, player.Faction) {
		return roomError(http.StatusBadRequest, "进场舰队尚未确认：请先调整位置并点击「确认进场」")
	}
	// 双人对局不能一个人自己跟自己跑：对手没进房就直接拒绝 ready，
	// 而不是"单人 ready 就结算"把十几个回合跑掉（那样回合、油量、侦察全白给）。
	if !room.Solo {
		if len(actor.players) < 2 {
			return roomError(http.StatusBadRequest, "这是双人对局，对手还没进房：把房间 token 发给他，两名玩家都到齐后回合才会推进")
		}
	}
	// 潜艇没摆完不能点"部署完毕"：开战后就摆不了了，漏掉的艇会被随机撒到海里。
	if deployPhase && request.Ready {
		if remaining := game.UndeployedSubmarines(room.State, player.Faction); remaining > 0 {
			return roomError(http.StatusBadRequest, fmt.Sprintf("还有%d艘潜艇没有部署：先摆好再点「部署完毕」", remaining))
		}
		if err := game.ValidateDeploySpacing(room.State, player.Faction); err != nil {
			return roomError(http.StatusBadRequest, err.Error())
		}
	}
	if err := s.store.SetReady(ctx, player.ID, request.Ready); err != nil {
		return roomError(http.StatusInternalServerError, "准备状态保存失败")
	}
	actor.setReady(player.ID, request.Ready)
	allReady := len(actor.players) > 0
	for _, item := range actor.players {
		allReady = allReady && item.Ready
	}
	if allReady && deployPhase {
		// 双方都点过"部署完毕"：结束部署，进入第 1 回合。部署不算回合，回合号保持 1。
		room, err = cloneRoom(room)
		if err != nil {
			return roomError(http.StatusInternalServerError, "复制房间状态失败")
		}
		events := game.StartBattle(&room.State)
		started, err := s.store.StartBattle(ctx, room, room.State, events)
		if err != nil {
			return roomError(http.StatusConflict, "开战失败："+err.Error())
		}
		actor.room = started
		actor.clearReady()
		s.schedulePublish(actor)
		return roomJSON(http.StatusOK, map[string]any{"accepted": true, "phase": started.State.Phase, "turn": started.Turn})
	}
	if allReady {
		records, err := s.store.Orders(ctx, roomID, room.Turn, "")
		if err != nil {
			return roomError(http.StatusInternalServerError, "读取命令失败")
		}
		orders := make([]game.Order, 0, len(records))
		for _, record := range records {
			orders = append(orders, record.Order)
		}
		// 引擎内部的回合号与服务端的房间回合保持一致，胜利条件的回合上限要用它。
		room, err = cloneRoom(room)
		if err != nil {
			return roomError(http.StatusInternalServerError, "复制房间状态失败")
		}
		room.State.Turn = room.Turn
		events, err := s.resolveRoomTurn(&room.State, orders)
		if err != nil {
			return roomError(http.StatusInternalServerError, "回合结算失败，请重试")
		}
		room.State.Turn = room.Turn + 1
		resolved, err := s.storeResolvedRoom(ctx, room, events)
		if err != nil {
			return roomError(http.StatusConflict, err.Error())
		}
		room = resolved
		actor.room = resolved
		// 结算会把库里的 ready 清 0，内存这份要同步清掉，否则下一回合
		// "只有一个人 ready"时会被上一回合的残留骗成双方就绪，多跑一回合。
		actor.clearReady()
	}
	if allReady {
		s.schedulePublish(actor)
	} else {
		s.schedulePlayerPublish(actor)
	}
	// ready 的响应只是一条回执：状态由推送下发，不用为改一个标记回 150 KB 全量。
	return roomJSON(http.StatusOK, map[string]any{"accepted": true, "turn": room.Turn})
}

// doState 投影某个玩家的私有视图，并把它记成这名玩家这一侧的底座。
// 这份全量和之后的补丁由同一个 goroutine 先后入队，所以补丁不可能排在它前面。
func (s *Server) doState(msg roomMsg) roomReply {
	ctx := context.Background()
	actor, err := s.actorRoom(msg.roomID)
	if err != nil {
		return roomError(http.StatusNotFound, "房间不存在")
	}
	player, found := findPlayer(actor.players, msg.player.ID)
	if !found {
		return roomError(http.StatusNotFound, "玩家不存在")
	}
	view, err := s.privateView(ctx, actor.room, actor.players, player)
	if err != nil {
		return roomError(http.StatusInternalServerError, err.Error())
	}
	actor.views.players[player.ID] = view
	if msg.client != nil {
		// 这条连接现在有底座了：从这一帧之后的补丁才允许推给它。
		// 全量和补丁由同一个 worker goroutine 先后入队，所以顺序天然是"先底座、后补丁"。
		msg.client.synced.Store(true)
	}
	return roomJSON(http.StatusOK, view)
}

// playersSnapshot 拷贝一份玩家记录给视图用。
// 视图会作为"上一帧"缓存下来参与补丁 diff，直接放房间内存里的那个切片的话，
// 上下线改的是同一块内存，补丁就会把变化算成"没变"，玩家看不到对手上线/离线。
func playersSnapshot(players []store.Player) []store.Player {
	if players == nil {
		return nil
	}
	copied := make([]store.Player, len(players))
	copy(copied, players)
	return copied
}

// findPlayer 按 ID 取玩家：投影一律用库里最新的记录，不用连接上缓存的那份
// （改名、换阵营之后不该继续按老记录投影）。
func findPlayer(players []store.Player, playerID string) (store.Player, bool) {
	for _, player := range players {
		if player.ID == playerID {
			return player, true
		}
	}
	return store.Player{}, false
}

// privateView 生成某个玩家的阵营私有视图。HTTP/WS 的 state 请求和服务端主动推送
// 共用这一条路径：两边投影不一致的话，玩家会看到"推一版、拉一版"的界面抖。
func (s *Server) privateView(ctx context.Context, room store.Room, players []store.Player, player store.Player) (map[string]any, error) {
	orders, err := s.store.Orders(ctx, room.ID, room.Turn, player.ID)
	if err != nil {
		return nil, fmt.Errorf("读取命令失败")
	}
	events, err := s.store.Events(ctx, room.ID, player.Faction)
	if err != nil {
		return nil, fmt.Errorf("读取战报失败")
	}
	for _, item := range players {
		if item.ID == player.ID {
			player = item
		}
	}
	ownOrders := make([]game.Order, 0, len(orders))
	for _, record := range orders {
		ownOrders = append(ownOrders, record.Order)
	}
	viewState := room.State
	windPreview := game.PlannedWindPreview(viewState, ownOrders)
	scenarioInfo := map[string]any{"id": room.State.ScenarioID, "name": room.State.ScenarioName, "description": room.State.Description}
	if len(room.State.AircraftLossVP) > 0 {
		scenarioInfo["aircraft_loss_vp"] = room.State.AircraftLossVP
	}
	response := map[string]any{
		"room_id": room.ID, "status": room.Status, "turn": room.Turn,
		"scenario": scenarioInfo,
		"map":      game.MapForView(room.State.Map), "units": game.VisibleUnits(viewState, player.Faction), "fleets": game.VisibleFleets(windPreview, player.Faction),
		"aviation":               game.VisibleAviation(windPreview, player.Faction),
		"airfields":              game.VisibleAirfields(room.State, player.Faction),
		"ground_air":             game.VisibleGroundAir(room.State, player.Faction),
		"ground_tasks":           game.GroundAviationView(room.State, player.Faction).Tasks,
		"ground_aircraft":        game.GroundAircraftView(room.State, player.Faction),
		"air_combats":            game.VisibleAirCombats(room.State, player.Faction),
		"surface_battle_reports": game.VisibleSurfaceBattles(room.State, player.Faction),
		"fleet_stays":            game.VisibleFleetStays(room.State, player.Faction),
		"fleet_sessions":         game.VisibleFleetSessions(room.State, player.Faction),
		"shore_supplies":         game.VisibleShoreSupplies(room.State, player.Faction),
		"enemy_shore_supplies":   game.VisibleEnemyShoreSupplies(room.State, player.Faction),
		"base_supplies":          game.VisibleBaseSupplies(room.State, player.Faction),
		"enemy_base_supplies":    game.VisibleEnemyBaseSupplies(room.State, player.Faction),
		"radio_used":             game.VisibleRadioUsage(room.State, player.Faction),
		"radio_tasks":            game.AirborneRadioTasks(room.State, player.Faction),
		"wind":                   game.VisibleWind(windPreview, player.Faction),
		// weather_cells：行优先、每格一个字符 '0'..'3'（晴/多云/降雨/风暴）。
		// 内部记的是层数，4 层以上一律按风暴显示，所以这里要过一遍 CloudCells。
		"weather_cells": game.CloudCells(room.State.Map),
		// deploy_zone 在开局部署或己方单方进场时下发；entry 只包含己方的待命/进场编成。
		"phase":       room.State.Phase,
		"deploy_zone": game.DeployZoneView(room.State, player.Faction),
		"entry":       game.EntryDeploymentView(room.State, player.Faction),
		// submarines：部署阶段是本方还没摆完的可部署潜艇；开战后只剩被本方发现的敌方潜艇。
		"submarines":  game.VisibleSubmarines(room.State, player.Faction),
		"sub_battles": game.VisibleSubBattlesFor(room.State, player.Faction),
		"wreckages":   game.VisibleWreckages(room.State, player.Faction),
		"night":       room.State.Night,
		"clock":       game.Clock(room.State),
		"enemy_air":   game.VisibleEnemyAir(room.State, player.Faction),
		"losses":      game.VisibleLosses(room.State, player.Faction),
		// scores / score_breakdown 是玩家视角的战报累计战果分：击沉、重创与击落的敌舰敌机
		// 都按玩家认定结果计入；终局结算后才换成 100% 真实的完整比分。
		"scores":          game.ReportedVictoryPoints(room.State, player.Faction),
		"score_breakdown": game.ReportedScoreBreakdown(room.State, player.Faction),
		"scores_final":    room.State.Outcome != nil,
		// scores_note：对局中说明比分按战报累计，终局才按真实损失结算。
		"scores_note": game.ReportedScoreNote(room.State),
		"outcome":     room.State.Outcome,
		"objectives":  room.State.Objectives,
		// supply_bases：各阵营接收运输投送并提供燃料补给的带锚基地；没配补给基地的剧本是空表。
		"supply_bases": nonNilSupplyBases(room.State.SupplyBases),
		"you":          player, "players": playersSnapshot(players), "orders": ownOrders, "events": privateEvents(room.State, player.Faction, events),
		// display 是枚举 → 文案的字典：由内容目录提供，前端只按状态查表渲染。
		"display": s.display,
		// solo 让前端把"完成部署"换成"等待对手进房"，别让玩家点了才发现结算不了。
		"solo": room.Solo,
		// 这里不要放 server_time 之类每次都变的字段：推送靠"和上一帧逐字节相同就不发"
		// 去掉空转，混进一个时间戳，判重就永远命中不了，等于白算一遍。
	}
	// 双方玩家都可以邀请另一方或分享观战链接；席位不再附属于特殊房主。
	response["join_token"] = formatToken(room.JoinToken)
	return response, nil
}

func (s *Server) doEvents(msg roomMsg) roomReply {
	actor, err := s.actorRoom(msg.roomID)
	if err != nil {
		return roomError(http.StatusNotFound, "房间不存在")
	}
	events, err := s.store.Events(context.Background(), msg.roomID, msg.player.Faction)
	if err != nil {
		return roomError(http.StatusInternalServerError, "读取战报失败")
	}
	return roomJSON(http.StatusOK, map[string]any{"events": privateEvents(actor.room.State, msg.player.Faction, events)})
}

func (s *Server) setSessionCookie(w http.ResponseWriter, session string) {
	http.SetCookie(w, &http.Cookie{Name: "gq_session", Value: session, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: s.secure, MaxAge: 30 * 24 * 3600})
}

// roomActor 取（必要时创建）房间的 worker。房间状态只由它的 goroutine 改。
// roomActor 取（必要时创建）房间的 worker。房间状态只由它的 goroutine 改。
// closeRoom 断开这个房间的所有连接（玩家和观战者）。房间被回收时不能让人挂在一个
// 已经不存在的房间上看空海图，让他们重连、拿到"房间不存在"再回首页。
func (h *hub) closeRoom(roomID, message string) {
	h.mu.RLock()
	clients := make([]*wsClient, 0, len(h.clients[roomID]))
	for client := range h.clients[roomID] {
		clients = append(clients, client)
	}
	h.mu.RUnlock()
	for _, client := range clients {
		client.fail(message)
	}
}

// closeRoomDeletedCode / closeRoomDeletedReason 是"对局已删除"的 WebSocket 关闭码和原因。
// 关闭帧的正文最多 123 字节，原因只放一句短的，完整说明走 room_deleted 那条消息。
const (
	closeRoomDeletedCode   = 4001
	closeRoomDeletedReason = "对局已被删除"
)

// closeRoomDeleted 断开这个房间的所有连接，并明确告诉它们"这场对局已被删除"。
// 用单独的帧类型而不是普通错误：玩家客户端看到它就不再重连（重连只会一遍遍撞上"房间不存在"）。
func (h *hub) closeRoomDeleted(roomID string) {
	frame, err := json.Marshal(map[string]any{"type": "room_deleted", "error": "这场对局已被删除，房间和战报记录已永久移除"})
	if err != nil {
		return
	}
	h.mu.RLock()
	clients := make([]*wsClient, 0, len(h.clients[roomID]))
	for client := range h.clients[roomID] {
		clients = append(clients, client)
	}
	h.mu.RUnlock()
	for _, client := range clients {
		if client.enqueue(frame) {
			client.closeAfterFlush(closeRoomDeletedCode, closeRoomDeletedReason)
		} else {
			_ = client.conn.Close()
		}
	}
}

func (s *Server) roomActor(roomID string) *roomActor {
	value, ok := s.actors.Load(roomID)
	if !ok {
		value, _ = s.actors.LoadOrStore(roomID, newRoomActor(s))
	}
	actor := value.(*roomActor)
	actor.start.Do(func() { go actor.run() })
	return actor
}

// publishRoom 在房间 worker 里调用：把这次变更投影成每个玩家 / 观战者的可见视图，
// 和上一次推出去的那份做 diff，只把变了的部分发出去。
//
// 玩家视图必须在房间 worker 里生成并更新底座，保证全量和补丁顺序。
// 观战只接收非阻塞刷新信号，由独立 worker 读库、投影和广播。
func (s *Server) schedulePublish(actor *roomActor) {
	s.schedulePublishFor(actor, true)
}

func (s *Server) schedulePlayerPublish(actor *roomActor) {
	s.schedulePublishFor(actor, false)
}

func (s *Server) schedulePublishFor(actor *roomActor, spectator bool) {
	actor.publishDirty = true
	actor.publishSpectatorDirty = actor.publishSpectatorDirty || spectator
	if actor.publishTimer != nil {
		return
	}
	actor.publishTimer = time.AfterFunc(15*time.Millisecond, func() {
		actor.send(roomMsg{kind: msgPublish, roomID: actor.room.ID})
	})
}

func (s *Server) doPublish(msg roomMsg) {
	actor, err := s.actorRoom(msg.roomID)
	if err != nil {
		return
	}
	actor.publishTimer = nil
	if !actor.publishDirty {
		return
	}
	actor.publishDirty = false
	spectator := actor.publishSpectatorDirty
	actor.publishSpectatorDirty = false
	s.publishRoom(msg.roomID)
	if spectator {
		s.publishSpectator(msg.roomID)
	}
}

func (s *Server) publishRoom(roomID string) {
	ctx := context.Background()
	actor, err := s.actorRoom(roomID)
	if err != nil {
		return
	}
	room, players := actor.room, actor.players
	for _, player := range players {
		view, err := s.privateView(ctx, room, players, player)
		if err != nil {
			continue
		}
		previous, exists := actor.views.players[player.ID]
		if !exists {
			// 这个玩家还没有底座（客户端刚连上、还没拉全量）。那一拉会把它记下来。
			continue
		}
		if patch := diffViewWith(actor.meta, previous, view); patch != any(patchNone) {
			if frame, err := json.Marshal(map[string]any{"type": "state", "patch": patch}); err == nil {
				s.hub.deliverPlayer(roomID, player.ID, frame)
			}
		}
		actor.views.players[player.ID] = view
	}
}

// askRoom 把一条消息交给房间 worker 并等它的应答。HTTP 入口用它；
// WebSocket 不等——应答由 worker 直接写进那条连接的 send。
func (s *Server) askRoom(msg roomMsg) roomReply {
	reply := make(chan roomReply, 1)
	msg.reply = reply
	if !s.roomActor(msg.roomID).send(msg) {
		return roomError(http.StatusServiceUnavailable, "房间已释放内存，正在重新载入，请重试")
	}
	return <-reply
}

// postRoom 把一条不需要应答的消息交给房间 worker。队列满了就丢掉这条：
// 在线状态这类消息会被下一次连接或推送纠正，不值得为它阻塞一个 socket goroutine。
// 离线通知是例外：清理器关闭连接后它才发出，绝不能为这条通知重新创建刚回收的 actor。
func (s *Server) postRoom(msg roomMsg) {
	if msg.kind == msgConnect && !msg.connected {
		if value, ok := s.actors.Load(msg.roomID); ok {
			accepted, full := value.(*roomActor).post(msg)
			if accepted {
				return
			}
			if full {
				log.Printf("房间 %s 的消息队列已满，丢弃 %s", msg.roomID, msg.kind)
			}
		}
		if err := s.store.SetConnected(context.Background(), msg.playerID, false); err != nil {
			log.Printf("房间 %s 的玩家离线状态落库失败：%v", msg.roomID, err)
		}
		return
	}
	if _, full := s.roomActor(msg.roomID).post(msg); full {
		log.Printf("房间 %s 的消息队列已满，丢弃 %s", msg.roomID, msg.kind)
	}
}

func decodeJSON(r *http.Request, target any) error {
	defer r.Body.Close()
	decoder := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("请求JSON无效")
	}
	return nil
}

// decodeBody 解一条已经读成字节的请求体（WebSocket 的 body、HTTP 读出来的 body）。
// 规矩和 decodeJSON 一样：拒未知字段。
func decodeBody(body []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("请求JSON无效")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, errorResponse{Error: message})
}

// writeRoomReply 把房间 worker 的应答写回 HTTP。
func writeRoomReply(w http.ResponseWriter, reply roomReply) {
	status := reply.status
	if status == 0 {
		status = http.StatusInternalServerError
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(reply.body)
}

func randomHex(bytes int) (string, error) {
	data := make([]byte, bytes)
	if _, err := rand.Read(data); err != nil {
		return "", err
	}
	return hex.EncodeToString(data), nil
}

func randomUint64() (uint64, error) {
	value, err := randomHex(8)
	if err != nil {
		return 0, err
	}
	var result uint64
	for _, char := range value {
		result = result*16 + uint64(strings.IndexRune("0123456789abcdef", char))
	}
	return result, nil
}

func randomToken(length int) (string, error) {
	const alphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"
	result := make([]byte, length)
	data := make([]byte, length)
	if _, err := rand.Read(data); err != nil {
		return "", err
	}
	for index := range result {
		result[index] = alphabet[int(data[index])%len(alphabet)]
	}
	return string(result), nil
}

func formatToken(token string) string {
	if len(token) != 12 {
		return token
	}
	return token[:4] + "-" + token[4:8] + "-" + token[8:]
}

func hashToken(token string) string {
	hash := sha256.Sum256([]byte(token))
	return hex.EncodeToString(hash[:])
}

type hub struct {
	mu      sync.RWMutex
	clients map[string]map[*wsClient]bool
}

// wsClient 是一条连接的全部状态：一个出口 chan、一个身份。
// readLoop 只管把消息丢进房间 worker，writeLoop 只管把 chan 里的帧写出去，
// 中间只有这个 chan。
type wsClient struct {
	conn *websocket.Conn
	// send 里放要写到这条连接的帧：RPC 应答、补丁、错误。
	// 顺序由房间 worker 的先后决定；塞不进去或写失败就断开这条连接，让他重连拉全量。
	send      chan []byte
	roomID    string
	playerID  string
	spectator bool
	// synced 表示这条连接已经自己拉过一份全量底座。
	// 没有底座就不能收补丁：刷新页面时服务端还留着上一条连接的底座，
	// 一上来就推差异会让客户端"收到补丁但没有底座"，然后关连接重连，永远同步不上。
	synced atomic.Bool
	// closing 关掉之后写泵把 send 里剩下的帧写完再断开。通知入队后直接关连接是不行的：
	// 那一帧多半还排在 send 里没写出去，连接一关对方什么都收不到。
	closing   chan struct{}
	closeOnce sync.Once
	// closeCode / closeReason 是写完通知后发出的 WebSocket 关闭帧。只掐 TCP 是不够的：
	// 紧挨着断开的那条消息，有的客户端会直接丢掉。
	closeCode   int
	closeReason string
}

// closeAfterFlush 让写泵写完已排队的帧，发一帧关闭帧，再断开这条连接。
func (c *wsClient) closeAfterFlush(code int, reason string) {
	c.closeCode, c.closeReason = code, reason
	c.closeOnce.Do(func() { close(c.closing) })
}

// enqueue 把一帧塞进连接的出口。塞不进去说明对端已经读不动了：直接断开，
// 让他重连重新拉全量，比收一半补丁、拿着错的底座继续跑要好。
func (c *wsClient) enqueue(frame []byte) bool {
	select {
	case c.send <- frame:
		return true
	default:
		return false
	}
}

// fail 推一条错误帧再断开。
func (c *wsClient) fail(message string) {
	if frame, err := json.Marshal(map[string]any{"type": "error", "error": message}); err == nil {
		c.enqueue(frame)
	}
	_ = c.conn.Close()
}

type wsRequest struct {
	Type   string          `json:"type"`
	ID     string          `json:"id"`
	Method string          `json:"method"`
	Path   string          `json:"path"`
	Body   json.RawMessage `json:"body,omitempty"`
}

type wsResponse struct {
	Type   string          `json:"type"`
	ID     string          `json:"id"`
	Status int             `json:"status"`
	Body   json.RawMessage `json:"body"`
}

func newHub() *hub { return &hub{clients: map[string]map[*wsClient]bool{}} }

func (h *hub) add(client *wsClient) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.clients[client.roomID] == nil {
		h.clients[client.roomID] = map[*wsClient]bool{}
	}
	h.clients[client.roomID][client] = true
}

func (h *hub) remove(client *wsClient) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.clients[client.roomID], client)
	if len(h.clients[client.roomID]) == 0 {
		delete(h.clients, client.roomID)
	}
}

func (h *hub) spectatorCount(roomID string) int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	count := 0
	for client := range h.clients[roomID] {
		if client.spectator {
			count++
		}
	}
	return count
}

// deliver 把一帧丢给房间里符合条件的连接。
//
// 塞不进去说明这条连接已经跟不上（对端不读了），直接断开：它重连时会重新拉一份
// 全量，比让它收一半补丁、拿着错的底座继续跑要好。绝不能在这里阻塞——worker
// 一阻塞，整个房间（另一个玩家的命令、结算、巡检）就全停了。
// deliver 把一帧丢给房间里某类连接（某个玩家的连接 / 全部观战连接）。
//
// 塞不进去说明这条连接已经跟不上（对端不读了），直接断开：它重连时会重新拉一份
// 全量，比让它收一半补丁、拿着错的底座继续跑要好。绝不能在这里阻塞——worker
// 一阻塞，整个房间（另一个玩家的命令、结算、巡检）就全停了。
func (h *hub) deliver(roomID, playerID string, spectator bool, frame []byte) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for client := range h.clients[roomID] {
		if client.spectator != spectator {
			continue
		}
		if playerID != "" && client.playerID != playerID {
			continue
		}
		// 这条连接还没拉过底座：补丁对它没有意义（会在客户端那里找不到合并目标）。
		if !client.synced.Load() {
			continue
		}
		if !client.enqueue(frame) {
			_ = client.conn.Close()
		}
	}
}

// deliverPlayer 只给某个玩家的连接；deliverSpectators 只给观战连接。
func (h *hub) deliverPlayer(roomID, playerID string, frame []byte) {
	h.deliver(roomID, playerID, false, frame)
}

func (h *hub) deliverSpectators(roomID string, frame []byte) {
	h.deliver(roomID, "", true, frame)
}

// rpcFailure 是 WebSocket RPC 在校验阶段就被拒掉的原因。
type rpcFailure struct {
	status  int
	message string
}

// roomMsgOfRPC 把一条 WebSocket RPC 翻译成房间消息。校验都在这里做；
// 通过之后它就只是队列里的一条消息——读状态、提命令、点 ready 和 HTTP
// 打进来的是同一种东西，走同一张分派表。
func (s *Server) roomMsgOfRPC(client *wsClient, player store.Player, request wsRequest) (roomMsg, *rpcFailure) {
	if request.ID == "" || len(request.ID) > 128 || request.Method == "" || len(request.Path) > 512 || len(request.Body) > 1<<20 {
		return roomMsg{}, &rpcFailure{status: http.StatusBadRequest, message: "无效的 WebSocket 请求"}
	}
	parsed, err := url.ParseRequestURI(request.Path)
	if err != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return roomMsg{}, &rpcFailure{status: http.StatusBadRequest, message: "不允许的 WebSocket 路径"}
	}
	parts := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	if len(parts) != 5 || parts[0] != "api" || parts[1] != "v1" || parts[2] != "rooms" || parts[3] != player.RoomID {
		return roomMsg{}, &rpcFailure{status: http.StatusForbidden, message: "WebSocket 请求必须属于当前房间"}
	}
	msg := roomMsg{roomID: player.RoomID, player: player, client: client, rpcID: request.ID}
	switch {
	case request.Method == http.MethodGet && parts[4] == "state":
		msg.kind = msgState
	case request.Method == http.MethodGet && parts[4] == "events":
		msg.kind = msgEvents
	case request.Method == http.MethodPost && parts[4] == "commands":
		msg.kind, msg.body = msgCommand, request.Body
	case request.Method == http.MethodPost && parts[4] == "ready":
		msg.kind, msg.body = msgReady, request.Body
	case request.Method == http.MethodPost && parts[4] == "strike_preview":
		msg.kind, msg.body = msgStrikePreview, request.Body
	default:
		return roomMsg{}, &rpcFailure{status: http.StatusForbidden, message: "不允许通过 WebSocket 调用此接口"}
	}
	return msg, nil
}

// replyRPCError 把校验失败回给客户端。它不碰房间状态，readLoop 自己就能答。
func replyRPCError(client *wsClient, id string, failure *rpcFailure) {
	body, err := json.Marshal(errorResponse{Error: failure.message})
	if err != nil {
		return
	}
	frame, err := json.Marshal(wsResponse{Type: "rpc_response", ID: id, Status: failure.status, Body: body})
	if err != nil {
		return
	}
	if !client.enqueue(frame) {
		_ = client.conn.Close()
	}
}

func (s *Server) webSocket(w http.ResponseWriter, r *http.Request) {
	player, playerAuthed := s.webSocketPlayer(r)
	if r.URL.Query().Get("mode") == "spectator" {
		playerAuthed = false
	}
	if playerAuthed && r.URL.Query().Get("room_id") != "" && r.URL.Query().Get("room_id") != player.RoomID {
		http.Error(w, "当前会话不属于此房间", http.StatusForbidden)
		return
	}
	upgrader := websocket.Upgrader{EnableCompression: true, CheckOrigin: func(r *http.Request) bool {
		origin := r.Header.Get("Origin")
		if origin == "" {
			return true
		}
		parsed, err := url.Parse(origin)
		return err == nil && strings.EqualFold(parsed.Host, r.Host)
	}}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	conn.SetReadLimit(1 << 20)
	client := &wsClient{conn: conn, send: make(chan []byte, 32), closing: make(chan struct{})}
	if playerAuthed {
		client.roomID, client.playerID = player.RoomID, player.ID
	} else {
		_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
		// 无 Cookie 连接有两种意图：观战（第一条是 subscribe）和玩家会话过期
		// （客户端不假思索先发 rpc_request）。以前后者会被当成"观战订阅无效"直接关掉，
		// 前端只能看到断线重连，永远不知道该回首页重新加入。
		var first struct {
			Type   string `json:"type"`
			ID     string `json:"id"`
			RoomID string `json:"room_id"`
			Token  string `json:"token"`
		}
		if err := conn.ReadJSON(&first); err != nil {
			_ = conn.Close()
			return
		}
		if first.Type == "rpc_request" {
			body := json.RawMessage(`{"error":"请先创建或加入房间"}`)
			_ = conn.WriteJSON(wsResponse{Type: "rpc_response", ID: first.ID, Status: http.StatusUnauthorized, Body: body})
			_ = conn.Close()
			return
		}
		if first.Type != "subscribe" || first.RoomID == "" || len(first.RoomID) > 128 {
			_ = conn.WriteJSON(map[string]any{"type": "error", "error": "观战订阅请求无效"})
			_ = conn.Close()
			return
		}
		joinToken, err := s.store.RoomJoinToken(r.Context(), first.RoomID)
		if err != nil || game.NormalizeToken(first.Token) != joinToken {
			_ = conn.WriteJSON(map[string]any{"type": "error", "error": "观战 token 不正确或房间不存在"})
			_ = conn.Close()
			return
		}
		// token 只在这一步校验一次：连接建立之后它就是这条订阅的身份，
		// 后续快照由写泵自己按房间投影，不必每次都带着 token 重走一遍 HTTP 鉴权。
		client.roomID, client.spectator = first.RoomID, true
	}
	_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))
	conn.SetPongHandler(func(string) error { return conn.SetReadDeadline(time.Now().Add(90 * time.Second)) })
	s.hub.add(client)
	if client.spectator {
		// 观战不走 RPC 拉取：首帧全量由独立观战 worker 直接入到这条连接。
		// 观战者也刷新房间的活动时间，免得有人在看的房间被当成僵尸房回收。
		_ = s.store.TouchRoom(context.Background(), client.roomID)
		s.joinSpectator(client)
	} else {
		// 玩家：在线状态变了要推给对手；自己的底座等他发 GET state 时再记。
		s.postRoom(roomMsg{kind: msgConnect, roomID: client.roomID, playerID: client.playerID, connected: true})
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			messageType, payload, err := conn.ReadMessage()
			if err != nil {
				return
			}
			if client.spectator || messageType != websocket.TextMessage {
				continue
			}
			var request wsRequest
			if err := json.Unmarshal(payload, &request); err != nil || request.Type != "rpc_request" {
				continue
			}
			// readLoop 只入队，不等结果：应答和补丁都由 worker 按处理顺序
			// 写进 send，所以补丁不可能跑到它的底座前面。
			if msg, failure := s.roomMsgOfRPC(client, player, request); failure != nil {
				replyRPCError(client, request.ID, failure)
			} else if !s.roomActor(client.roomID).send(msg) {
				replyRPCError(client, request.ID, &rpcFailure{status: http.StatusServiceUnavailable, message: "房间已释放内存，正在重新载入，请重试"})
			}
		}
	}()
	ticker := time.NewTicker(30 * time.Second)
	defer func() {
		ticker.Stop()
		s.hub.remove(client)
		if client.spectator {
			s.stopSpectatorIfEmpty(client.roomID)
		} else {
			s.postRoom(roomMsg{kind: msgConnect, roomID: client.roomID, playerID: client.playerID, connected: false})
		}
		_ = conn.Close()
	}()
	// writeLoop 只做一件事：把 chan 里的帧按序写出去。
	// 写失败、连接断了，就直接返回——客户端会重连并重新拉一份全量，
	// 所以这里不需要任何"跳过这一帧继续"的分支。
	for {
		select {
		case message := <-client.send:
			_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := conn.WriteMessage(websocket.TextMessage, message); err != nil {
				return
			}
		case <-ticker.C:
			_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		case <-client.closing:
			// 带着最后一条通知断开：把已经排队的帧写完再走（defer 负责关连接）。
			for {
				select {
				case message := <-client.send:
					_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
					if err := conn.WriteMessage(websocket.TextMessage, message); err != nil {
						return
					}
				default:
					_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
					_ = conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(client.closeCode, client.closeReason))
					return
				}
			}
		case <-done:
			return
		}
	}
}

func (s *Server) webSocketPlayer(r *http.Request) (store.Player, bool) {
	cookie, err := r.Cookie("gq_session")
	if err != nil {
		return store.Player{}, false
	}
	player, err := s.store.PlayerBySession(r.Context(), hashToken(cookie.Value))
	return player, err == nil
}

// nonNilSupplyBases 把剧本的补给基地表整理成一定能序列化成 JSON 对象的形式：
// 老剧本和老存档没有这张表，直接下发 null 会让按对象遍历的客户端出错。
func nonNilSupplyBases(bases map[string][]string) map[string][]string {
	if bases == nil {
		return map[string][]string{}
	}
	return bases
}
