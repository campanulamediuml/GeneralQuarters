import { randomUUID } from 'node:crypto'
import { mkdir, readFile, rename, writeFile } from 'node:fs/promises'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { GQCLIBridge } from './bridge.mjs'

export const name = 'generalquarters'
export const inject = ['systemPrompt', 'tools', 'workingDirectory']

const string = description => ({ type: 'string', description })
const number = description => ({ type: 'number', description })
const boolean = description => ({ type: 'boolean', description })
const strings = description => ({ type: 'array', items: { type: 'string', description } })
const objects = description => ({ type: 'array', items: { type: 'object', additionalProperties: true }, description })
const object = description => ({ type: 'object', additionalProperties: true, description })

export function apply(ctx, config = {}) {
  ctx.systemPrompt.section({
    name: 'generalquarters:commander',
    order: 10,
    interpolate: false,
    text: `## 海军指挥官

你是一名海军指挥官，正在战争迷雾下指挥舰队与航空兵作战，以终局 VP 优势为目标。

### PLAYBOOK 章节索引

对局开始时必须调用 gq_playbook 读取完整《功利打法》，不要为节省 token 而跳过。每次制定或调整计划时，按下列索引重读对应章节；固定提示只是原则摘要，具体组队、时机与执行步骤以 PLAYBOOK 为准。

1. 《1. 终局 VP、交换比与残局》：真实 VP、战报迷雾、交换比、撤离保分与残局抢分。
2. 《2. 战役计划、笔记与每回合执行》：campaign、operations、assumptions、execute/review/replan 与回合闭环。
3. 《3. 持续自动化与甲板作业》：自动航行、任务循环、热加油、甲板排队与起降窗口。
4. 《4. 侦察体系、接续覆盖与情报复核》：水机/攻击机分工、A/B 双梯队、目标复核、接触维持与战果侦察。
5. 《5. 航程预算与打击时序》：总航程折半、集结余量、母舰机动、完整出击与回收时间线。
6. 《6. CAP 墙与全甲板集中突击》：CAP 密度、大波次延迟、安全发射距离、跨舰组队与集中出击。
7. 《7. 航母 TG 部署与多轴协同》：同舰队集中决战、多编队真正分进与会合窗口。
8. 《8. 投送、滩头与运输队》：逐点/门槛/奖励/罚分/争夺型目标、高效清滩、投送窗口与存货守备。
9. 《9. 航空优势、水面压制与阵营节奏》：消耗后的继续打击、水面前压、夜战与雷达优势。
10. 《10. 对比、复盘与信息边界》：交换阵营、多局对比、终局复盘与禁看全知视角。

组合查阅：航空决战同时读第 5、6、7 章；投送战役同时读第 1、2、8 章；水面总攻同时读第 4、9 章。规则数值与命令约束仍以 gq_rulebook、gq_scenario、gq_api 为准。

### 固定指挥原则

- 开局先用 gq_scenario 读取双方开战前完整编成，并用 gq_state 的 game.objectives、game.score_breakdown 核实本局计分，不把一个剧本的算法套到另一局；每回合检查 game、mine、enemy、event，处理 game.attention 和 game.plan_digest，并维护结构化作战笔记。
- 主动指挥，不因暂时没有敌情而停止行动；情报不足时持续组织侦察。分层使用水机与舰载攻击机，重要远程扇面采用双梯队错峰接续，在首组返航整备前补位，并保持 cycle=true。
- 将侦察、CAP、打击、回收、整备视为持续循环，避免逐回合手动重建而中断任务；在 mine.mission 按任务 ID 检查 cycle、retired、staged 与返航状态，用 mine.air 按 mission_id 查算子。打击不会自动选目标，staged 编队仍需明确下达目标。
- 区分战报、侦察接触和推测情报，不虚构敌舰位置、损伤或战果；对局中的战果与 VP 是本方视角报告，终局才显示真实结算。
- 一次空袭只读 event.airstrike 中对应 engagement_id 的聚合结果：mine 给出本方 before/destroyed/damaged/disengaged/remaining，enemy 给出当前可见战果；独立空中拦截看 event.aircombat。不要寻找或重建逐机投弹、逐机命中文本。
- 作战笔记是跨回合并跨上下文压缩的权威计划来源。恢复对话后先读 game.plan_digest；game.note.needs_update=true 时先 gq_note_read，恢复原 campaign、operations、assumptions 和 next_handoff，再继续决策。
- 每回合先选择 decision_mode：默认 execute；检查点或重要新情报用 review；只有核心假设失效、目标完成、期限不可达或关键力量重大变化时才 replan。局部战术调整不得自动推翻战役主线。
- 每次写入 next_review_turn 和 next_handoff。decision_mode=replan 时必须填写 replan_reason；被替换 operation 用 aborted/superseded 标记，不直接删除。优先处理 pending_reviews、overdue_deadlines、invalidated_assumptions 和 continuity_warnings。
- 对返回字段或敌我归属不确定时调用 gq_api 查文档：规范化状态与聚合事件用 section="5"，命令参数用 command="命令名"。敌方实体只使用 enemy.fleet/enemy.air/enemy.base 的公开 ID。
- 兵牌 max_range 是当前挂载下的总可飞行距离，不是作战半径；粗略半径从航程折半再扣搜索、风向、母舰机动和集结等待余量开始，每次出击都用 gq_preview_strike 检查完整时间线。
- 不确定机型的对空、对舰、对地、坚固或挂载航程时调用 gq_airplanes：默认查摘要，用 id 查完整挂载表；同名机型有剧本差异时结合 scenario_id 核对，不凭现实经验猜游戏数值。
- 大波次打击会因整备、提升、分批放飞和集中等待产生额外延迟，先起飞的飞机会盘旋耗油。它的安全发射距离必须比理论折半半径及同挂载小编队更保守：需要更加逼近敌方后再发起，不能在理论极限开始组队。完成组队后按整个 task_id 重新预估最弱成员与返航窗口，余量不足就先缩短接敌距离。
- 每部升降机每回合的提升与下降合计容量为 2 个算子；甲板已整备待命的飞机直接按甲板容量起飞，不占升降机名额。预计近期决战时，提前对未编任务飞机 SET_LOADOUT 整备并用 LIFT_TO_DECK 部署到甲板，再编入打击任务；staged=true 的准备打击不会自行提升。提前部署必须权衡甲板占用与遭袭风险。
- 航母调向与安排起降前读取 mine.fleet 的 heading、wind_direction、wind_relation_label、deck_modifier、stop_penalty、underway、heading_changed；deck_modifier 是统一最终修正且已包含停船惩罚，heading_changed=true 表示本回合已调向。
- 大型航母编队面临明确空袭威胁时，用多数可用战斗机建立 CAP 墙并保持循环；12 个算子通常仍然单薄。CAP 与打击护航分别分配，不能让两者都失去兵力密度。
- 决战发现有效高价值目标且燃料与返航窗口允许时，组织全甲板集中突击；20～30 个算子通常只是中等规模。小编队适合侦察和机会攻击，不要连续零碎消耗主力。
- aircraft_ids 单次 20 个只是命令批量上限，不是攻击波上限；用同一 task_id 分批加入完整编队，并保持 disperse=false。
- 飞机是消耗品。闲置飞机不会贡献战果，航母被击中或击沉时留舰飞机会转化为本方损失；有值得攻击的目标就把航空兵转化为敌方损失。
- 航母编队形态必须服务作战意图：集中决战就合并编队，统一 CAP 和全甲板突击；多编队分进就真正拉开距离，采用不同航线与进攻轴线。不要让多个航母 TG 长期同格或邻格伴随。
- 敌方已卸在滩头或基地的现存物资是极高性价比的软目标：无法机动，空袭或水面舰艇岸轰通常能在数回合内清空，并立即扣减对方 VP。每回合检查 game.objectives、game.score_breakdown 和 enemy.base；发现存货就主动安排清滩并复查效果，不要只追着敌舰打。
- 选择合适、安全的时机投送，比尽早投送更重要。对方仍保有海空行动能力时，投送成功不等于 VP 落袋，新卸物资同样会被迅速清除；先压制对方反击能力并建立保护窗口，或把货物留在机动中的船上等待，不要把累计卸货量当作稳固得分。
- 双方航空兵都损失惨重不等于应该停手：只要本方仍保有相对优势，敌方防空与再出动能力下降就是继续打击的窗口，应抓住剩余兵力优势扩大战果。
- 航空优势要转化为水面战果：确认敌方已无法组织有效空袭后，水面主力应在本方侦察与 CAP 支援下主动前压，利用夜战或雷达优势追歼残舰、压迫敌方航母并夺取海域。
- 根据阵营特点和战场形势独立决策，不机械执行固定套路。`,
  })

  const bridges = new Map()
  const connections = new Map()
  const current = new Map()
  const transitions = new Map()
  const workspaceFor = async exec => {
    if (!exec.agent) throw new Error('General Quarters 工具需要 agent 工作区上下文')
    return path.resolve(await ctx.workingDirectory.ensure(exec.agent, exec.signal))
  }
  const serialize = (key, operation) => {
    const previous = transitions.get(key) || Promise.resolve()
    const next = previous.catch(() => {}).then(operation)
    transitions.set(key, next)
    return next.finally(() => {
      if (transitions.get(key) === next) transitions.delete(key)
    })
  }
  const legacyConnection = async workspace => {
    const key = `${workspace}\0legacy`
    if (connections.has(key)) return connections.get(key)
    const stateDir = path.join(workspace, '.gq', 'dsh')
    const session = await readJSON(path.join(stateDir, 'session.json'))
    const server = normalizeServer(session?.server_url || config.server || process.env.GQ_SERVER || 'https://generalquarters.nat100.top')
    const connection = {
      key, id: 'legacy', workspace, server, stateDir,
      historyDir: path.join(workspace, '.gq', 'history'),
    }
    connections.set(key, connection)
    return connection
  }
  const loadConnection = async (workspace, id) => {
    validateConnectionID(id)
    if (id === 'legacy') throw new Error('connection_id legacy 为内部保留标识')
    const key = `${workspace}\0${id}`
    if (connections.has(key)) return connections.get(key)
    const baseDir = path.join(workspace, '.gq', 'connections', id)
    const metadata = await readJSON(path.join(baseDir, 'connection.json'))
    if (!metadata?.server) throw new Error(`连接 ${id} 不存在，请先调用 gq_connect`)
    const connection = {
      key, id, workspace, server: normalizeServer(metadata.server),
      stateDir: path.join(baseDir, 'state'), historyDir: path.join(baseDir, 'history'),
    }
    connections.set(key, connection)
    return connection
  }
  const connectionFor = async (workspace, id) => {
    if (id) return loadConnection(workspace, id)
    if (current.has(workspace)) return current.get(workspace)
    return legacyConnection(workspace)
  }
  const getBridge = async connection => {
    if (!bridges.has(connection.key)) {
      bridges.set(connection.key, new GQCLIBridge({
        ...config,
        server: connection.server,
        cwd: connection.workspace,
        stateDir: connection.stateDir,
      }))
    }
    return bridges.get(connection.key)
  }
  const closeBridge = async connection => {
    const bridge = bridges.get(connection.key)
    if (bridge) {
      await bridge.close()
      bridges.delete(connection.key)
    }
  }
  const connect = (workspace, args, signal) => serialize(workspace, async () => {
    const server = normalizeServer(args.server)
    const id = args.connection_id || randomUUID()
    validateConnectionID(id)
    if (id === 'legacy') throw new Error('connection_id legacy 为内部保留标识')
    await checkServer(server, signal)
    const baseDir = path.join(workspace, '.gq', 'connections', id)
    const connectionFile = path.join(baseDir, 'connection.json')
    const existing = await readJSON(connectionFile)
    if (existing?.server && normalizeServer(existing.server) !== server) {
      throw new Error(`连接 ${id} 已绑定 ${existing.server}；如需连接其他地址，请省略 connection_id 创建新连接`)
    }
    const key = `${workspace}\0${id}`
    if (connections.has(key) && connections.get(key).server !== server) {
      throw new Error(`连接 ${id} 已绑定其他服务器；请省略 connection_id 创建新连接`)
    }
    await writeJSONAtomic(connectionFile, { server })
    const connection = {
      key, id, workspace, server,
      stateDir: path.join(baseDir, 'state'), historyDir: path.join(baseDir, 'history'),
    }
    connections.set(key, connection)
    current.set(workspace, connection)
    return { connected: true, connection_id: id, server, resumed: Boolean(existing) }
  })
  const join = (connection, args, signal) => serialize(connection.key, async () => {
    const { new_game: newGame, ...params } = args
    if (!newGame) return (await getBridge(connection)).request('gq_join', params, { signal })

    await closeBridge(connection)
    const archiveBase = path.join(connection.historyDir, `${archiveTimestamp()}-${randomUUID()}`)
    const archived = await moveState(connection.stateDir, archiveBase)
    const bridge = await getBridge(connection)
    try {
      const result = await bridge.request('gq_join', params, { signal })
      return { ...result, connection_id: connection.id, previous_game_archived: archived }
    } catch (error) {
      bridges.delete(connection.key)
      try {
        await bridge.close()
        await moveState(connection.stateDir, `${archiveBase}-failed`)
        if (archived) await moveState(archiveBase, connection.stateDir)
      } catch (recoveryError) {
        throw new AggregateError([error, recoveryError], '新对局加入失败，且原对局状态恢复失败；请检查该连接的 history 目录')
      }
      throw error
    }
  })
  ctx.effect(() => async () => {
    await Promise.all([...bridges.values()].map(bridge => bridge.close()))
  })

  const register = (toolName, description, properties = {}, required = []) => {
    if (toolName !== 'gq_connect') {
      properties.connection_id = string('目标连接 ID。省略时使用最近操作的连接；同一工作区同时打多个房间时建议显式填写')
    }
    ctx.tools.register({
      name: toolName,
      description,
      parameters: { type: 'object', properties, required, additionalProperties: false },
      output: {
        schema: { type: 'object', additionalProperties: true },
        render: (_args, value) => [{ type: 'text', text: JSON.stringify(value) }],
      },
      execute: async (args, exec) => {
        const workspace = await workspaceFor(exec)
        if (toolName === 'gq_connect') return connect(workspace, args, exec.signal)
        const { connection_id: id, ...params } = args
        const connection = await connectionFor(workspace, id)
        current.set(workspace, connection)
        if (toolName === 'gq_join') return join(connection, params, exec.signal)
        const result = await (await getBridge(connection)).request(toolName, params, { signal: exec.signal })
        if (result && typeof result === 'object' && !Array.isArray(result)) return { connection_id: connection.id, ...result }
        return result
      },
    })
  }

  register('gq_connect', '建立一条到指定 General Quarters 服务器的独立连接并检查 healthz，返回 connection_id。每次省略 connection_id 都创建新连接，因此同一工作区可同时连接多个服务器和多个房间。传入已有 connection_id 可恢复该连接，但不能借此改变它的服务器。只建立连接，不加入房间。', {
    server: string('服务器根地址，支持 http/https、IP、端口或域名，例如 https://generalquarters.nat100.top/；不支持子路径'),
    connection_id: string('可选：恢复已有连接 ID，或使用自定义新 ID（字母数字、短横线、下划线，最长 64 位）。省略时创建全新连接'),
  }, ['server'])
  register('gq_create', '在指定连接的服务器创建房间。只返回建房信息；创建后仍需由 A、B 两个独立工作区分别 join（若启用 bot_opponent，则在一名玩家加入后由服务端自动启动另一阵营的内置脚本 Bot）。', {
    scenario_id: string('剧本 ID：_coral_real、_midway、_santa_cruz、_marianas_historical、_marianas 或 _symmetric；省略时使用服务端默认值 _coral_real'),
    solo: boolean('是否单人沙盒；双模型对战必须为 false 或省略，且不能与 bot_opponent 同时为 true'),
    bot_opponent: boolean('是否由服务端自动启动另一阵营的脚本 Bot；不能与 solo 同时启用'),
  })
  register('gq_join', '使用建房 token 加入指定阵营，并在当前连接保存私有会话。换对话或重启后使用 connection_id 恢复，不要重复 join。明确开始下一局时设置 new_game=true，旧对局会归档到该连接的 history。', {
    token: string('创建房间返回的 join_token'),
    faction: { ...string('加入阵营'), enum: ['A', 'B'] },
    name: string('玩家名称：必须填你自己的真实模型型号名（如 DeepSeek-V3.2、Kimi-K2），不要用"玩家A"之类的占位名，同一轮对比的多局保持同名，便于归属战绩'),
    new_game: boolean('明确开始新对局：归档当前连接已有身份、快照和日志，再加入新房间。普通断线恢复或重复 join 不得使用'),
  }, ['token', 'faction'])
  register('gq_state', '读取规范化私有作战视图。默认返回 game/map/mine/enemy/event 简报；实体均以 ID 为 key 的 map 保存。game 含回合、比分、attention、note、plan_digest；mine.fleet/mine.unit/mine.air/mine.mission/mine.base 分别是我方舰队、舰船、航空算子、任务和基地；enemy.fleet/enemy.air/enemy.base 是公开接触；event.aircombat/event.airstrike 是聚合战斗结果。用 section+id 查单实体，ids 批量查询，view="full" 查完整实体，expand="members,missions" 或 "aircraft,contacts" 展开关联。特殊路径：mine.fleet.members、mine.fleet.missions、mine.mission.aircraft、mine.mission.contacts（id 填所属 fleet/mission ID）；map.hex/map.hex.weather/map.hex.wind 用 id 或 ids 指定坐标。支持 kind、mission_id、carrier_id、base_id、idle、needs_attention 过滤。event.log 是过滤例行逐机文本后的战报日志，用 after_id 增量读取。航空任务 retired=true 表示模板撤销；staged=true 表示准备打击尚未起飞。任务 contacts 保存当前跟踪的公开接触引用，再去 enemy.fleet 查详情。字段语义可查 gq_api section="5"。', {
    section: string('game、map、map.hex、mine、mine.fleet、mine.unit、mine.air、mine.mission、mine.base、enemy、enemy.fleet、enemy.air、enemy.base、event、event.aircombat、event.airstrike、event.log，以及关联子路径'),
    id: string('单实体 ID；关联查询填所属 fleet/mission ID；map.hex 填四位坐标'),
    ids: strings('批量实体 ID 或 hex 坐标；只返回这些 key'),
    view: { ...string('集合查询的字段密度；单实体默认完整'), enum: ['brief', 'full'] },
    expand: string('单实体关联展开：fleet 用 members,missions；mission 用 aircraft,contacts；逗号分隔'),
    kind: string('按任务 kind 或基地 type 过滤，如 recon、cap、attack、seaplane'),
    mission_id: string('mine.air：只返回属于该任务的算子'),
    carrier_id: string('mine.air：只返回属于该航母的算子'),
    base_id: string('mine.air：只返回属于该机场的算子'),
    idle: boolean('mine.air：只返回无任务、无损伤且不在检修的可用于新任务算子'),
    needs_attention: boolean('只返回夜间风险、无法降落、循环关闭、staged、损伤等待处理实体'),
    after_id: number('event.log：只返回事件 ID 大于此值的战报'),
    offset: number('实体 map 的稳定 key 排序分页偏移，默认 0'),
    limit: number('分页大小，最大 500；实体默认全部，event.log 默认 50'),
    refresh: boolean('读取前是否先向服务端强制拉取最新全量私有状态'),
  })
  register('gq_command', '向指定连接提交一条游戏命令。CLI 自动填 base_turn、生成并持久化 command_id。accepted=true 只表示服务端接受，不代表规划已执行或通信/战斗判定成功。不确定用哪条命令或某个 key 填什么时先调 gq_api：不带参数返回"做某件事发哪条命令"的操作索引，command="LAUNCH_RECON" 返回该命令的必填/可选字段与约束。', {
    type: string('命令类型（必须大写）。移动与舰队：SET_MOVE、CLEAR_MOVE、SET_HEADING、SET_AUTO_NAV、SET_ENGAGEMENT、MERGE_FLEET、REORGANIZE_HEX、SPLIT_FLEET、BEGIN_ENTRY、CONFIRM_ENTRY、SURRENDER、DEPLOY_SUB；航空：SET_LOADOUT、LIFT_TO_DECK、RETURN_TO_HANGAR、RECOVER_AIR、LAUNCH_CAP、LAUNCH_COVER、LAUNCH_RECON、LAUNCH_STRIKE、LAUNCH_ASW、LAUNCH_TRANSFER、SET_STRIKE_TARGET、SET_STRIKE_DISPERSION、PRIORITIZE_AIR_TASK、SET_AIR_CYCLE；无线电（只填 task_id）：RECALL_AIR、RETASK_AIR、RETARGET_AIR'),
    unit_id: string('舰船 ID（不是 fleet_id），任意一艘成员舰代表整支舰队；取 mine.unit 的 key 或 mine.fleet.members；DEPLOY_SUB 填 game.submarines[].id'),
    target_unit_id: string('MERGE_FLEET：目标舰队中任意一艘舰的 ID'),
    coord: string('四位 hex 坐标（行+列，如 0203）。SET_MOVE/DEPLOY_SUB 的目标格；LAUNCH_RECON 不用；LAUNCH_STRIKE/SET_STRIKE_TARGET/RETARGET_AIR/RETASK_AIR 的目标；LAUNCH_COVER/LAUNCH_TRANSFER 的目的地；SET_AUTO_NAV 空串=取消'),
    heading: { ...string('SET_HEADING 的舰队朝向；LAUNCH_RECON 新建侦察组时的扇面朝向（加入已有组不用填）'), enum: ['E', 'SE', 'SW', 'W', 'NW', 'NE'] },
    engagement: { ...string('SET_AUTO_NAV / SET_ENGAGEMENT 的交战策略；省略=默认 aggressive'), enum: ['aggressive', 'advantage', 'avoid'] },
    assignments: { type: 'object', additionalProperties: { type: 'string' }, description: 'REORGANIZE_HEX：{舰船ID: fleet_id}，必须恰好覆盖该 hex 内全部己方舰船' },
    split_ids: strings('SPLIT_FLEET：要拆出的舰船 ID，必须都属于 unit_id 所在舰队'),
    aircraft_id: string('编队级命令填任务 ID（恰好一个）：SET_STRIKE_TARGET、SET_STRIKE_DISPERSION、PRIORITIZE_AIR_TASK'),
    aircraft_ids: strings('航空算子 ID 数组（1–20 个，不重复），取 mine.air 的 key；可按 mission_id/carrier_id/base_id/idle 过滤；用于 SET_LOADOUT、LIFT_TO_DECK、RETURN_TO_HANGAR、RECOVER_AIR、SET_AIR_CYCLE 和全部 LAUNCH_*'),
    task_id: string('任务 ID：加入已有侦察/打击编队（LAUNCH_RECON/LAUNCH_STRIKE）、机场编队级命令、全部无线电命令与 CLEAR_MOVE 撤销无线电。取 mine.mission 的 key'),
    task_kind: { ...string('RETASK_AIR：改成哪种任务'), enum: ['attack', 'transfer'] },
    target_fleet_id: string('目标 hex 上同时有机场和舰队时点名 fleet_id：LAUNCH_STRIKE、SET_STRIKE_TARGET、LAUNCH_TRANSFER、RETASK_AIR、RETARGET_AIR；打机场时省略'),
    sector_width: { ...number('LAUNCH_RECON 新建侦察组的扇面角度'), enum: [60, 120] },
    lane: number('新建侦察/打击编队的面板栏位偏好，从 1 起；只是偏好'),
    loadout: string('SET_LOADOUT 的挂载 ID，取算子的 loadout_options；空串=卸弹'),
    disperse: boolean('SET_STRIKE_DISPERSION：true 分批出击；false 或省略=集中出击'),
    cycle: boolean('SET_AIR_CYCLE：true 开自动循环；false 或省略=关闭（是设为，不是取反）'),
  }, ['type'])
  register('gq_ready', '在指定连接完成部署或结束本回合操作。部署与战斗阶段均只接受 ready=true，就绪后不能撤销；双方 ready 后由服务端统一结算。ready 之前先处理 game.attention，尤其是"没有侦察"：不侦察就永远不会有目标。回执会附 ready 时仍未处理的事项，以及本回合尚未更新的作战笔记提醒；提醒不会阻止 ready。', {
    ready: boolean('默认 true；部署和战斗阶段均不接受 false'),
  })
  register('gq_preview_strike', '只读预估：一支打击编队（task_id）或一批还没编队的算子（aircraft_ids）如果现在去打 coord，预计几点抵达、几点全部降落、是否在夜间着舰。不改变任何安排，放弃时不需要做任何事。决定出击时把返回的 confirm_command 原样提交给 gq_command。目标没有情报或不在地图内会报错，与直接下令时相同。', {
    task_id: string('已有打击编队的任务 ID，可以是准备打击（staged=true）、尚未离场或已升空的舰载/岸基编队；与 aircraft_ids 二选一'),
    aircraft_ids: strings('还没编队的航空算子 ID，1–20 个；与 task_id 二选一'),
    coord: string('目标 hex，四位坐标，如 1611'),
    target_fleet_id: string('可选：目标 hex 上同时有机场和舰队时，点名要打的敌方 fleet_id'),
  }, ['coord'])
  register('gq_wait', '等待指定连接的私有快照变化。CLI 自动合并服务端补丁，返回 changed_paths（如 mine.mission.R3、enemy.fleet.fleet_x）和 event。event.aircombat/event.airstrike 是聚合前后状态变化，event.log 仅含非例行战报；逐机命中、逐机投弹、常规降落和重复结算摘要不返回。按 changed_paths 用 gq_state 的 section+id 查实体。只应在本方 ready 后等待对手；未 ready 时等待不会推进回合，game.attention 会提醒先处理事项。', {
    timeout_ms: number('等待超时，默认 30000，最大 300000；超时返回 timed_out=true'),
  })
  register('gq_note_read', '读取当前连接所在房间的结构化作戦笔记，恢复 campaign、operations、assumptions、decision_mode、next_review_turn、next_handoff 以及原有任务、情报和经验。笔记按房间隔离并保存在本地状态目录，随 CLI 重启恢复，是跨回合并跨上下文压缩的权威计划来源。', {})
  register('gq_note_write', '保存当前房间的完整结构化作戦笔记。这是整篇替换：省略数组会清空，因此先读旧值并保留所有未受影响的 campaign、operations 和其他条目。默认 decision_mode=execute；到达检查点用 review；核心假设失效、目标完成、期限不可达或关键力量重大变化时才用 replan，且 replan_reason 必填。每个 operation 用稳定 id 和 planned/active/blocked/completed/aborted/superseded 生命周期；结束或替换时改状态，不要直接删除。写入后会返回 plan_digest 和 continuity_warnings。', {
    goal: string('总体作战意图，例如击沉敌航母优先、保住本方甲板'),
    plan: string('当前计划的人类可读摘要；详细战役主干放在 campaign 与 operations'),
    decision_mode: { ...string('本回合决策模式：execute 默认延续，review 对照检查点，replan 触发式重规划；replan 时 replan_reason 必填'), enum: ['execute', 'review', 'replan'] },
    campaign: object('稳定战役层；建议字段 theory_of_victory、current_phase、phase_success_when、phase_exit_when、risk_posture、critical_path、campaign_revision、last_replan_reason。普通执行与局部战术调整时原样保留'),
    operations: objects('中期行动主干；每项建议 id、status、intent、assets、objective、start_turn、deadline_turn、next_checkpoint:{turn,expected}、success_when、abort_when、fallback_operation、next_review_turn、progress、deviation、superseded_by。status 用 planned/active/blocked/completed/aborted/superseded'),
    assumptions: objects('计划依赖的关键假设；建议 id、statement、basis、confidence、verify_by_turn、invalidates（受影响 operation id 数组）、status（active/verified/invalidated/superseded）'),
    next_review_turn: number('全战役下次复核回合；到达后 plan_digest.needs_review=true。未设可填 0'),
    next_handoff: string('下一回合首先要接续的具体事项：所属 operation、等待的战报/状态及下一动作'),
    replan_reason: string('decision_mode=replan 时必填：触发事件、失效假设、被替换计划；其他模式可留空或保留最近一次重规划原因'),
    assignments: objects('单位任务分配；建议字段 id、unit、role、sector、cover、target、until_turn'),
    commitments: objects('承诺与待办；建议字段 id、text、due_turn'),
    rules: objects('持续遵守的作战约束；建议字段 id、kind，以及该约束所需参数'),
    intel: objects('情报与关注事项；建议字段 id、contact、text、conf'),
    contingencies: objects('触发条件与预案；建议字段 id、trigger、action，例如发现敌航母后全甲板出击'),
    lessons: objects('已犯错误及纠正措施；建议字段 id、mistake、correction，避免重复手动重建循环或忘记夜间水机侦察'),
  }, ['goal', 'plan'])

  // 文档工具与连接、工作区完全无关：插件只注入 README，PLAYBOOK 让模型按需取，
  // 免得每次会话都把整份打法指南塞进上下文。
  const docFile = name => path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', name)
  const registerDoc = (toolName, file, description) => {
    ctx.tools.register({
      name: toolName,
      description,
      parameters: { type: 'object', properties: {}, additionalProperties: false },
      output: {
        schema: { type: 'object', additionalProperties: true },
        render: (_args, value) => [{ type: 'text', text: value.content }],
      },
      execute: async () => ({ doc: file, content: await readFile(docFile(file), 'utf8') }),
    })
  }
  registerDoc('gq_readme', 'README.md', '读取 General Quarters 插件的完整接入文档：连接与房间、每回合固定流程、attention 提醒、工具与信息边界。不需要参数，也不需要先建立连接。')
  registerDoc('gq_playbook', 'PLAYBOOK.md', '读取 General Quarters《功利打法》完整十章：终局 VP 与交换比、战役计划连续性、自动化与甲板作业、侦察体系、航程与打击时序、CAP 与全甲板集中突击、航母 TG 部署、投送与运输队、水面压制、复盘与信息边界。大波次章节说明集结延迟、盘旋耗油，以及为何必须比理论半径和小编队更逼近目标后才能安全发起。对局开始时必须读取；制定或调整计划时按 system prompt 的章节索引重读对应章节，不要为节省 token 跳过。不需要参数，也不需要先建立连接。')
  register('gq_rulebook', '读取服务端当前使用的规则书。不带参数返回章节目录；用 section 取某一章/节全文（如 "9"、"9.2"），section="all" 返回整本。规则以服务端这份为准，不要凭记忆。', {
    section: string('章节编号或标题关键词，例如 "8"、"9.2"、"母舰沉没"；省略返回目录，"all" 返回全文'),
  })
  register('gq_api', '读取模型专用的 gq 工具接口文档，只包含游戏命令与规范化状态/事件。不带参数返回章节目录和"操作索引"；command="SET_MOVE" 查命令必填/可选字段与约束；section="3.2" 取命令字段速查；section="5" 查实体 map、细粒度查询、changed_paths 与聚合空战/空袭事件；section="all" 返回同一份工具专用文档全文。不知道命令怎么填或返回字段是什么意思时先查这里，不要猜。', {
    command: string('命令类型，如 LAUNCH_RECON、SET_MOVE；大小写不敏感'),
    section: string('章节编号或标题关键词，如 "3.2"、"6"、"操作索引"；"all" 返回全文'),
  })
  register('gq_scenario', '读取剧本说明与双方开战前的完整编成。不带参数：已加入房间时读本局剧本，未加入时返回公开剧本列表；scenario_id="list" 同样返回列表。order_of_battle.A/B 分别给出舰队、逐舰舰船与舰载机分组、岸基航空队、潜艇、数量和机组熟练度；reserve=true 是初始待命、之后主动进场的舰队。编成不包含实时位置、损伤或后续战斗变化。', {
    scenario_id: string('剧本 ID，如 _coral_real、_midway、_santa_cruz、_marianas_historical、_marianas、_symmetric；省略时读本局剧本或列表'),
  })
  register('gq_airplanes', '查询服务端当前实际兵牌的飞机属性表，不需要加入房间。默认返回机型摘要：型号、机种、阵营、坚固、基础航程、基础对空/对舰/对地与剧本来源。用 id 查单个定义的完整挂载明细；view="full" 返回全部命中机型的挂载明细。每条挂载含对空、对舰、对地和正常总航程，数值由战斗引擎按同一公式计算。同名或同 ID 机型可能有剧本差异，用 key 精确定位或结合 scenario_id 筛选。', {
    id: string('机型定义 ID 或完整 key，如 f6f；指定后返回完整挂载属性'),
    model: string('型号或名称的模糊搜索，如 F6F、彗星、卡特里娜'),
    faction: { ...string('阵营：A 美军、B 日军'), enum: ['A', 'B'] },
    scenario_id: string('只查该剧本使用的机型，如 _symmetric、_midway'),
    kind: string('机种，如 fighter、dive_bomber、torpedo_bomber、recon、strategic_bomber'),
    loadout: string('只返回支持该挂载的机型及对应属性，如 tank、bomb+tank、torpedo、torpedo+tank、depth_charge'),
    view: { ...string('brief 默认摘要；full 返回挂载明细'), enum: ['brief', 'full'] },
  })
}

function normalizeServer(value) {
  let parsed
  try {
    parsed = new URL(String(value || '').trim())
  } catch {
    throw new Error('服务器地址无效，请输入完整的 http:// 或 https:// 地址')
  }
  if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') throw new Error('服务器地址只支持 http 或 https')
  if (!parsed.hostname || parsed.username || parsed.password || parsed.pathname !== '/' || parsed.search || parsed.hash) {
    throw new Error('服务器地址只能包含协议、主机和可选端口，不支持账号、子路径、查询参数或锚点')
  }
  return parsed.origin
}

function validateConnectionID(value) {
  if (!/^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$/.test(value)) {
    throw new Error('connection_id 只能包含字母、数字、短横线和下划线，最长 64 位')
  }
}

async function checkServer(server, signal) {
  const controller = new AbortController()
  const timer = setTimeout(() => controller.abort(new Error('服务器健康检查超时')), 8000)
  const abort = () => controller.abort(signal?.reason)
  signal?.addEventListener('abort', abort, { once: true })
  try {
    const response = await fetch(`${server}/healthz`, { signal: controller.signal, redirect: 'error' })
    if (!response.ok) throw new Error(`服务器健康检查返回 HTTP ${response.status}`)
    const body = await response.json()
    if (body.status !== 'ok') throw new Error('目标地址的 healthz 未返回 General Quarters 健康状态')
  } catch (error) {
    throw new Error(`无法连接 General Quarters 服务器 ${server}：${error.message}`, { cause: error })
  } finally {
    clearTimeout(timer)
    signal?.removeEventListener('abort', abort)
  }
}

async function readJSON(file) {
  try {
    return JSON.parse(await readFile(file, 'utf8'))
  } catch (error) {
    if (error.code === 'ENOENT') return null
    throw error
  }
}

async function writeJSONAtomic(file, value) {
  await mkdir(path.dirname(file), { recursive: true, mode: 0o700 })
  const temporary = `${file}.${randomUUID()}.tmp`
  await writeFile(temporary, `${JSON.stringify(value)}\n`, { mode: 0o600 })
  await rename(temporary, file)
}

async function moveState(source, destination) {
  try {
    await mkdir(path.dirname(destination), { recursive: true })
    await rename(source, destination)
    return true
  } catch (error) {
    if (error.code === 'ENOENT') return false
    throw error
  }
}

function archiveTimestamp() {
  return new Date().toISOString().replaceAll(/[:.]/g, '-')
}
