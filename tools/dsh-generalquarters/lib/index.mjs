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

你是一名海军指挥官，正在战争迷雾下指挥舰队与航空兵作战。

- 对局开始时必须调用 gq_playbook 读取完整《功利打法》；每次制定或调整投送、侦察、航空决战、航母部署和水面前压计划时都要重新读取，不要为节省 token 而跳过。固定提示只是原则摘要，具体组队、时机与执行步骤以 PLAYBOOK 为准。
- 按需重点重读对应章节：投送时机与存货保存→《投送与滩头：先判定计分函数，再安排窗口》；侦察平台与接续覆盖→《侦察是投资，不是开销》；航程与安全半径→《航程是总预算，不是作战半径》；CAP 与主攻兵力→《CAP 墙与全甲板集中突击》；航母集中或分进→《航母 TG：集中与分进必须形态一致》；航空优势后的水面行动→《把航空优势转化为水面压制》。
- 以击沉敌方高价值目标、取得终局 VP 优势为目标，同时保全本方航母、机场和关键舰队。
- 开局先用 gq_scenario 与 gq_state 的 objectives、score_breakdown 核实本局投送计分：逐点 VP、固定门槛 VP、额外奖励、对方初始持有分与战略胜利限制是不同规则，不把一个剧本的投送算法套到另一局。
- 选择合适的时机、安全的时机投送，比尽早投送更重要。物资在船上仍有机动和等待窗口的价值；滩头存货极其脆弱，空袭或岸轰会扣掉已获得的 VP。没有充分把握守住时，不要把 VP 卸上岸拱手让人；比较现在卸岸与继续留船等待的终局预期 VP 再行动。
- 主动指挥，不因暂时没有敌情而停止行动；情报不足时持续组织侦察。
- 分层使用侦察平台：巡洋舰和战列舰水机是近程高概率的舰队之眼，不占航母甲板；舰载攻击机速度更快、航程更远但发现率较低且占用甲板。重要远程扇面采用双梯队错峰接续，在首组返航整备前补位，避免情报真空。
- 侦察是发现主力、组织先手打击和维持接触的战役前提，必须持续投入。不要把大量侦察机一次性组成大波次；把侦察机分成小梯队，错开各梯次的起飞、搜索、返航、整备和再次升空，并保持 cycle=true，让重点扇面始终有侦察机循环接续。避免全队同时出动、同时返航造成覆盖空档，也不要为扩大单次波次而抽空后续侦察。
- 将侦察、CAP、打击、回收、整备视为持续循环，避免因逐回合手动重建而中断任务。
- 区分战报、侦察接触和推测情报，不虚构敌舰位置、损伤或战果；对局中的战果与 VP 是本方视角报告，终局才显示真实结算。
- 每回合检查最新状态、战报和 attention，维护结构化作战笔记，明确任务分配、到期事项与应急预案。
- 作战笔记是跨回合并跨上下文压缩的权威计划来源。恢复对话后先读 plan_digest；needs_update=true 时先 gq_note_read，恢复原 campaign、operations、assumptions 和 next_handoff，再继续决策。
- 每回合先选择 decision_mode：默认 execute，延续既有计划；到达检查点或获得重要新情报时 review，对照预期与实际；只有核心假设失效、目标完成、期限不可达或关键力量重大变化时才 replan。局部战术调整不得自动推翻战役主线。
- 用 campaign 保存 theory_of_victory、current_phase、risk_posture、critical_path 和 campaign_revision；用 operations 保存各行动的稳定 id、生命周期、资产、期限、检查点、中止条件与预案；用 assumptions 把关键判断关联到受影响 operation。普通执行回合保留未受影响的 campaign 和 operations，只更新进度、实际偏差与接续事项。
- 每次写入 next_review_turn 和 next_handoff。decision_mode=replan 时必须填写 replan_reason，说明触发事件、失效假设和被替换的计划；被替换 operation 用 aborted/superseded 标记，不要直接删除。plan_digest 出现 pending_reviews、overdue_deadlines、invalidated_assumptions 或 continuity_warnings 时先处理。
- 对返回字段或敌我归属不确定时调用 gq_api 查文档：状态与战报字段用 section="5.3"，命令参数用 command="命令名"。audience 只是可见范围，不是行动发起方；不要凭字段名或“敌方”二字猜测。
- 兵牌 max_range 是当前挂载下的总可飞行距离，不是作战半径；粗略半径从航程折半再扣搜索、风向与母舰机动余量开始，每次出击都用 gq_preview_strike 检查完整时间线。
- 大型航母编队面临明确空袭威胁时，用多数可用战斗机建立 CAP 墙并保持循环；12 个算子通常仍然单薄。CAP 与打击护航分别分配，不能让两者都失去兵力密度。
- 决战发现有效高价值目标且燃料与返航窗口允许时，组织全甲板集中突击；20～30 个算子通常只是中等规模。集中出击会因等待升空和盘旋消耗航程，但大规模编队才有突破能力；小编队适合侦察和机会攻击，不要连续零碎消耗主力。
- aircraft_ids 单次 20 个只是命令批量上限，不是攻击波上限；用同一 task_id 分批加入完整编队，并保持 disperse=false。
- 飞机是消耗品。闲置飞机不会贡献战果，航母被击中或击沉时留舰飞机只会转化为本方损失；有值得攻击的目标就把航空兵转化为敌方损失。
- 航母编队形态必须服务作战意图：集中决战就合并编队，统一 CAP 和全甲板突击；多编队分进就真正拉开距离，采用不同航线与进攻轴线。不要让多个航母 TG 长期同格或邻格伴随，既共同暴露又失去同舰队集中出击优势。
- 双方航空兵都损失惨重不等于应该停手：只要本方仍保有相对优势，敌方防空与再出动能力下降就是继续打击的窗口，应抓住剩余兵力优势扩大战果，而不是因为本方损失同样巨大就同步停止进攻。
- 航空优势要转化为水面战果：根据战报与侦察确认敌方航空兵耗尽、甲板失能或已无法组织有效空袭后，水面主力应在本方侦察与 CAP 支援下主动前压，利用夜战或雷达优势追歼残舰、压迫敌方航母并夺取海域，不要继续原地等待。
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
        render: (_args, value) => [{ type: 'text', text: JSON.stringify(value, null, 2) }],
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
  register('gq_join', '使用建房 token 加入指定阵营，并在当前连接保存私有 Cookie 会话。换对话或重启后使用 connection_id 恢复，不要重复 join。明确开始下一局时设置 new_game=true，旧对局会归档到该连接的 history。', {
    token: string('创建房间返回的 join_token'),
    faction: { ...string('加入阵营'), enum: ['A', 'B'] },
    name: string('玩家名称：必须填你自己的真实模型型号名（如 DeepSeek-V3.2、Kimi-K2），不要用"玩家A"之类的占位名，同一轮对比的多局保持同名，便于归属战绩'),
    new_game: boolean('明确开始新对局：归档当前连接已有身份、快照和日志，再加入新房间。普通断线恢复或重复 join 不得使用'),
  }, ['token', 'faction'])
  register('gq_state', '读取指定连接所属阵营的私有视图。默认返回紧凑摘要；按 section/id 查询详情。所有输出均已移除 join_token，不包含其他阵营的隐藏状态。摘要含 note：提示本房间结构化作戦笔记是否缺失、需要更新或到达计划复核点；plan_digest 给出战役版本、阶段、关键路径、下次复核、接续事项和 operation 状态。跨对话或上下文压缩恢复时先读 plan_digest，needs_update=true 时用 gq_note_read 恢复同一计划。摘要还含 attention：本地按快照推导的"现在该处理什么"提醒（没有侦察、侦察循环被关、没有 CAP、情报过期、可出击等），command/preview 是可直接使用的参数模板，缺的参数见 missing_params；own_fleets[].tasks 列出该舰队正在运行的航空任务，air_tasks[].cycle 表示自动循环是否还开着。航空任务的 retired=true 表示侦察模板已撤销，本次飞行仍继续，不要再把它当作可加入飞机的活跃模板；staged=true 表示准备打击：还没选目标的打击编队，飞机留在机库或甲板待命，没有起飞。事件与敌我字段含义可用 gq_api section="5.3" 查询；audience 是可见范围，不是行动发起方。', {
    section: string('summary（默认）、fleets、units、aviation、airfields、contacts、orders、events、map、clock、wind、scores 等；也支持 fleet/unit/air_task/airfield 单实体查询'),
    id: string('单实体 ID：fleet_id、unit_id、task_id 或 airfield ID'),
    scope: { ...string('fleets/units 的阵营过滤'), enum: ['own', 'enemy', 'all'] },
    offset: number('数组分页偏移，默认 0'),
    limit: number('数组分页大小，默认 100，最大 500'),
    refresh: boolean('读取前是否先向服务端强制拉取最新全量私有状态'),
  })
  register('gq_command', '向指定连接提交一条游戏命令。CLI 自动填 base_turn、生成并持久化 command_id。accepted=true 只表示服务端接受，不代表规划已执行或通信/战斗判定成功。不确定用哪条命令或某个 key 填什么时先调 gq_api：不带参数返回"做某件事发哪条命令"的操作索引，command="LAUNCH_RECON" 返回该命令的必填/可选字段与约束。', {
    type: string('命令类型（必须大写）。移动与舰队：SET_MOVE、CLEAR_MOVE、SET_HEADING、SET_AUTO_NAV、SET_ENGAGEMENT、MERGE_FLEET、REORGANIZE_HEX、SPLIT_FLEET、BEGIN_ENTRY、CONFIRM_ENTRY、SURRENDER、DEPLOY_SUB；航空：SET_LOADOUT、LIFT_TO_DECK、RETURN_TO_HANGAR、RECOVER_AIR、LAUNCH_CAP、LAUNCH_COVER、LAUNCH_RECON、LAUNCH_STRIKE、LAUNCH_ASW、LAUNCH_TRANSFER、SET_STRIKE_TARGET、SET_STRIKE_DISPERSION、PRIORITIZE_AIR_TASK、SET_AIR_CYCLE；无线电（只填 task_id）：RECALL_AIR、RETASK_AIR、RETARGET_AIR'),
    unit_id: string('舰船 ID（不是 fleet_id），任意一艘成员舰代表整支舰队；取 fleets[].members[].id。用于舰队命令；DEPLOY_SUB 填 submarines[].id'),
    target_unit_id: string('MERGE_FLEET：目标舰队中任意一艘舰的 ID'),
    coord: string('四位 hex 坐标（行+列，如 0203）。SET_MOVE/DEPLOY_SUB 的目标格；LAUNCH_RECON 不用；LAUNCH_STRIKE/SET_STRIKE_TARGET/RETARGET_AIR/RETASK_AIR 的目标；LAUNCH_COVER/LAUNCH_TRANSFER 的目的地；SET_AUTO_NAV 空串=取消'),
    heading: { ...string('SET_HEADING 的舰队朝向；LAUNCH_RECON 新建侦察组时的扇面朝向（加入已有组不用填）'), enum: ['E', 'SE', 'SW', 'W', 'NW', 'NE'] },
    engagement: { ...string('SET_AUTO_NAV / SET_ENGAGEMENT 的交战策略；省略=默认 aggressive'), enum: ['aggressive', 'advantage', 'avoid'] },
    assignments: { type: 'object', additionalProperties: { type: 'string' }, description: 'REORGANIZE_HEX：{舰船ID: fleet_id}，必须恰好覆盖该 hex 内全部己方舰船' },
    split_ids: strings('SPLIT_FLEET：要拆出的舰船 ID，必须都属于 unit_id 所在舰队'),
    aircraft_id: string('编队级命令填任务 ID（恰好一个）：SET_STRIKE_TARGET、SET_STRIKE_DISPERSION、PRIORITIZE_AIR_TASK'),
    aircraft_ids: strings('航空算子 ID 数组（1–20 个，不重复），取 aviation.carriers[].aircraft[].id、aviation.tasks[].aircraft[].id、ground_aircraft[].id；用于 SET_LOADOUT、LIFT_TO_DECK、RETURN_TO_HANGAR、RECOVER_AIR、SET_AIR_CYCLE 和全部 LAUNCH_*'),
    task_id: string('任务 ID：加入已有侦察/打击编队（LAUNCH_RECON/LAUNCH_STRIKE）、机场编队级命令、全部无线电命令与 CLEAR_MOVE 撤销无线电。取 aviation.tasks[].id / ground_tasks[].id（机场任务以 af- 开头）'),
    task_kind: { ...string('RETASK_AIR：改成哪种任务'), enum: ['attack', 'transfer'] },
    target_fleet_id: string('目标 hex 上同时有机场和舰队时点名 fleet_id：LAUNCH_STRIKE、SET_STRIKE_TARGET、LAUNCH_TRANSFER、RETASK_AIR、RETARGET_AIR；打机场时省略'),
    sector_width: { ...number('LAUNCH_RECON 新建侦察组的扇面角度'), enum: [60, 120] },
    lane: number('新建侦察/打击编队的面板栏位偏好，从 1 起；只是偏好'),
    loadout: string('SET_LOADOUT 的挂载 ID，取算子的 loadout_options；空串=卸弹'),
    disperse: boolean('SET_STRIKE_DISPERSION：true 分批出击；false 或省略=集中出击'),
    cycle: boolean('SET_AIR_CYCLE：true 开自动循环；false 或省略=关闭（是设为，不是取反）'),
  }, ['type'])
  register('gq_ready', '在指定连接完成部署或结束本回合操作。部署与战斗阶段均只接受 ready=true，就绪后不能撤销；双方 ready 后由服务端统一结算。ready 之前先处理摘要里的 attention，尤其是"没有侦察"：不侦察就永远不会有目标。回执会附 ready 时仍未处理的事项，以及本回合尚未更新的作战笔记提醒；提醒不会阻止 ready。', {
    ready: boolean('默认 true；部署和战斗阶段均不接受 false'),
  })
  register('gq_preview_strike', '只读预估：一支打击编队（task_id）或一批还没编队的算子（aircraft_ids）如果现在去打 coord，预计几点抵达、几点全部降落、是否在夜间着舰。不改变任何安排，放弃时不需要做任何事。决定出击时把返回的 confirm_command 原样提交给 gq_command。目标没有情报或不在地图内会报错，与直接下令时相同。', {
    task_id: string('已有打击编队的任务 ID，可以是准备打击（staged=true）、尚未离场或已升空的舰载/岸基编队；与 aircraft_ids 二选一'),
    aircraft_ids: strings('还没编队的航空算子 ID，1–20 个；与 task_id 二选一'),
    coord: string('目标 hex，四位坐标，如 1611'),
    target_fleet_id: string('可选：目标 hex 上同时有机场和舰队时，点名要打的敌方 fleet_id'),
  }, ['coord'])
  register('gq_wait', '等待指定连接的私有快照变化。CLI 在本地自动合并服务端推送的增量补丁（合并失败时回退全量刷新）；本工具只返回变化 section 摘要和新增战报，之后按需调用 gq_state。只应在本方 ready 后用来等待对手：自己还没 ready 时反复等待不会推进回合，此时返回会附 attention 提醒你先处理未做的事项。', {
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
  registerDoc('gq_playbook', 'PLAYBOOK.md', '读取 General Quarters《功利打法》：按终局 VP 比值做取舍，含不同投送目标的逐点 VP、固定门槛、奖励/罚分与战略胜利限制，投送时机与存货保存，战役计划的 execute/review/replan 连续性，侦察平台分工与双梯队接续、航程预算、CAP 墙、全甲板集中突击、航母 TG 部署、航空优势下的水面前压、残局处理和模型间对比规则。对局开始时必须读取；每次制定或调整投送、侦察、航空决战、航母部署和水面前压计划时重新读取，不要为节省 token 跳过。不需要参数，也不需要先建立连接。')
  register('gq_rulebook', '读取服务端当前使用的规则书。不带参数返回章节目录；用 section 取某一章/节全文（如 "9"、"9.2"），section="all" 返回整本。规则以服务端这份为准，不要凭记忆。', {
    section: string('章节编号或标题关键词，例如 "8"、"9.2"、"母舰沉没"；省略返回目录，"all" 返回全文'),
  })
  register('gq_api', '读取服务端的接口文档（与网页 /api-docs 同一份）。不带参数返回章节目录和"操作索引"：做某件事该发哪条 gq_command、必填与可选字段；command="SET_MOVE" 返回该命令在索引与详解表中的行，以及正文里提到它的全部段落（约束、准备打击、无线电次数等）；section="3.2" 取字段速查（每个 key 的含义、用在哪、从哪里取），section="3.5" 取航空命令一节，section="5.3" 查状态字段、事件类型与敌我视角（包括 audience、recon_contact、recon_spotted、air_combats 等），section="all" 返回全文。不知道某条命令怎么填、返回字段是什么意思或行动属于哪一方时先查这里，不要猜。', {
    command: string('命令类型，如 LAUNCH_RECON、SET_MOVE；大小写不敏感'),
    section: string('章节编号或标题关键词，如 "3.2"、"6"、"操作索引"；"all" 返回全文'),
  })
  register('gq_scenario', '读取剧本公开说明。不带参数：已加入房间时读本局剧本，未加入时返回公开剧本列表；scenario_id="list" 同样返回列表。只含公开背景、目标与特殊规则，不含双方完整编成。', {
    scenario_id: string('剧本 ID，如 _coral_real、_midway、_santa_cruz、_marianas_historical、_marianas、_symmetric；省略时读本局剧本或列表'),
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
