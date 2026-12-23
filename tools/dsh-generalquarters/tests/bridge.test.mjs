import test from 'node:test'
import assert from 'node:assert/strict'
import { mkdir, mkdtemp, readFile, readdir, rm, writeFile } from 'node:fs/promises'
import http from 'node:http'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { GQCLIBridge, GQCLIError } from '../lib/bridge.mjs'
import { apply } from '../lib/index.mjs'

const directory = path.dirname(fileURLToPath(import.meta.url))
const fakeCLI = path.join(directory, 'fake-cli.mjs')

async function fixture(t) {
  const stateRoot = await mkdtemp(path.join(directory, '.bridge-test-'))
  const bridge = new GQCLIBridge({ cliPath: process.execPath, cliArgs: [fakeCLI], stateRoot })
  t.after(async () => {
    await bridge.close()
    await rm(stateRoot, { recursive: true, force: true })
  })
  return bridge
}

function pluginContext(workspaces = {}) {
  const tools = []
  const systemPromptSections = []
  let dispose
  const ctx = {
    systemPrompt: { section: definition => systemPromptSections.push(definition) },
    tools: { register: definition => tools.push(definition) },
    effect: callback => { dispose = callback() },
    workingDirectory: {
      ensure: async agent => {
        const workspace = workspaces[agent.id]
        if (!workspace) throw new Error(`未知测试工作区：${agent.id}`)
        return workspace
      },
    },
  }
  return { ctx, tools, systemPromptSections, dispose: () => dispose() }
}

function execution(workspace, session = 'session-a') {
  return {
    agent: { id: workspace, session: { id: session } },
    signal: new AbortController().signal,
  }
}

async function healthServer(t) {
  const server = http.createServer((request, response) => {
    if (request.url === '/healthz') {
      response.writeHead(200, { 'Content-Type': 'application/json' })
      response.end('{"status":"ok"}')
      return
    }
    response.writeHead(404)
    response.end()
  })
  await new Promise(resolve => server.listen(0, '127.0.0.1', resolve))
  t.after(async () => {
    server.closeAllConnections()
    await new Promise(resolve => server.close(resolve))
  })
  const address = server.address()
  return `http://127.0.0.1:${address.port}`
}

test('bridge 未配置服务器时默认连接正式服务器', async t => {
  const previous = process.env.GQ_SERVER
  delete process.env.GQ_SERVER
  t.after(() => {
    if (previous === undefined) delete process.env.GQ_SERVER
    else process.env.GQ_SERVER = previous
  })
  const bridge = await fixture(t)
  assert.equal(bridge.server, 'https://generalquarters.nat100.top')
})

test('常驻进程复用且并发响应按 id 匹配', async t => {
  const bridge = await fixture(t)
  const [slow, fast] = await Promise.all([
    bridge.request('echo', { value: 'slow', delay: 40 }),
    bridge.request('echo', { value: 'fast', delay: 1 }),
  ])
  assert.equal(slow.params.value, 'slow')
  assert.equal(fast.params.value, 'fast')
  assert.equal(slow.pid, fast.pid)
  assert.equal(bridge.pending.size, 0)
})

test('服务端错误保留 error_code', async t => {
  const bridge = await fixture(t)
  await assert.rejects(bridge.request('error'), error => {
    assert.ok(error instanceof GQCLIError)
    assert.equal(error.details.error_code, 'invalid_order')
    return true
  })
})

test('gq_wait 类长请求可取消且不影响后续调用', async t => {
  const bridge = await fixture(t)
  const controller = new AbortController()
  const waiting = bridge.request('slow', {}, { signal: controller.signal, timeoutMS: 5000 })
  controller.abort()
  await assert.rejects(waiting)
  const response = await bridge.request('echo', { value: 'after-abort' })
  assert.equal(response.params.value, 'after-abort')
})

test('进程崩溃后用同一状态目录重启', async t => {
  const bridge = await fixture(t)
  const stateDir = bridge.stateDir
  const first = await bridge.request('echo', {})
  await assert.rejects(bridge.request('crash'), /gqcli 退出/)
  const second = await bridge.request('echo', {})
  assert.notEqual(first.pid, second.pid)
  assert.equal(bridge.stateDir, stateDir)
})

test('DSH 插件注入海军指挥官人格并注册受约束的 GQ 工具', async () => {
  const { ctx, tools, systemPromptSections, dispose } = pluginContext()
  apply(ctx, { cliPath: process.execPath, cliArgs: [fakeCLI] })
  assert.deepEqual(systemPromptSections.map(({ name, order, interpolate }) => ({ name, order, interpolate })), [
    { name: 'generalquarters:commander', order: 10, interpolate: false },
  ])
  const commander = systemPromptSections[0].text
  assert.match(commander, /你是一名海军指挥官/)
  assert.match(commander, /持续组织侦察/)
  assert.match(commander, /对局开始时必须调用 gq_playbook/)
  assert.match(commander, /不要为节省 token 而跳过/)
  assert.match(commander, /《9\. 航空优势、水面压制与阵营节奏》/)
  assert.match(commander, /PLAYBOOK 章节索引/)
  assert.match(commander, /大波次打击会因整备、提升、分批放飞和集中等待产生额外延迟/)
  assert.match(commander, /每部升降机每回合的提升与下降合计容量为 2 个算子/)
  assert.match(commander, /staged=true 的准备打击不会自行提升/)
  assert.match(commander, /需要更加逼近敌方后再发起/)
  assert.match(commander, /按整个 task_id 重新预估/)
  assert.match(commander, /维护结构化作战笔记/)
  assert.match(commander, /plan_digest/)
  assert.match(commander, /decision_mode/)
  assert.match(commander, /decision_mode=replan/)
  assert.match(commander, /replan_reason/)
  assert.match(commander, /局部战术调整不得自动推翻战役主线/)
  assert.match(commander, /game\.objectives、game\.score_breakdown 核实本局计分/)
  assert.match(commander, /对返回字段或敌我归属不确定时调用 gq_api/)
  assert.match(commander, /section="5"/)
  assert.match(commander, /event\.airstrike/)
  assert.match(commander, /双梯队错峰接续/)
  assert.match(commander, /总可飞行距离，不是作战半径/)
  assert.match(commander, /全甲板集中突击/)
  assert.match(commander, /航母编队形态必须服务作战意图/)
  assert.match(commander, /双方航空兵都损失惨重不等于应该停手/)
  assert.match(commander, /航空优势要转化为水面战果/)
  assert.match(commander, /现存物资是极高性价比的软目标/)
  assert.match(commander, /通常能在数回合内清空/)
  assert.match(commander, /发现存货就主动安排清滩并复查效果/)
  assert.match(commander, /投送成功不等于 VP 落袋/)
  assert.match(commander, /根据阵营特点和战场形势独立决策/)
  const playbookText = await readFile(path.join(directory, '..', 'PLAYBOOK.md'), 'utf8')
  const chapters = [...playbookText.matchAll(/^## (\d+)\. (.+)$/gm)].map(match => ({
    number: Number(match[1]),
    title: `${match[1]}. ${match[2]}`,
  }))
  assert.deepEqual(chapters.map(chapter => chapter.number), [1, 2, 3, 4, 5, 6, 7, 8, 9, 10])
  for (const chapter of chapters) assert.ok(commander.includes(`《${chapter.title}》`), `system prompt 缺少章节索引：${chapter.title}`)
  assert.deepEqual(tools.map(tool => tool.name).sort(), [
    'gq_airplanes', 'gq_api', 'gq_command', 'gq_connect', 'gq_create', 'gq_join', 'gq_note_read', 'gq_note_write', 'gq_playbook', 'gq_preview_strike', 'gq_readme', 'gq_ready', 'gq_rulebook', 'gq_scenario', 'gq_state', 'gq_wait',
  ])
  const preview = tools.find(tool => tool.name === 'gq_preview_strike')
  assert.deepEqual(preview.parameters.required, ['coord'])
  assert.match(preview.parameters.properties.task_id.description, /staged=true/)
  assert.match(preview.description, /不改变任何安排/)
  for (const tool of tools) {
    assert.equal(tool.parameters.additionalProperties, false)
    assert.equal(typeof tool.execute, 'function')
    assert.equal(tool.output.schema.type, 'object')
  }
  const join = tools.find(tool => tool.name === 'gq_join')
  assert.equal(join.parameters.properties.new_game.type, 'boolean')
  const create = tools.find(tool => tool.name === 'gq_create')
  assert.match(create.parameters.properties.scenario_id.description, /_symmetric/)
  const connectionLess = ['gq_connect', 'gq_readme', 'gq_playbook']
  assert.ok(tools.filter(tool => !connectionLess.includes(tool.name)).every(tool => tool.parameters.properties.connection_id))
  assert.doesNotMatch(tools.find(tool => tool.name === 'gq_state').parameters.properties.section.description, /full/)
  assert.match(tools.find(tool => tool.name === 'gq_connect').parameters.properties.server.description, /nat100\.top/)
  const api = tools.find(tool => tool.name === 'gq_api')
  assert.match(api.description, /操作索引/)
  assert.match(api.description, /必填/)
  assert.deepEqual(Object.keys(api.parameters.properties).sort(), ['command', 'connection_id', 'section'])
  const command = tools.find(tool => tool.name === 'gq_command')
  assert.match(command.description, /gq_api/)
  assert.match(command.parameters.properties.unit_id.description, /不是 fleet_id/)
  assert.match(command.parameters.properties.aircraft_id.description, /任务 ID/)
  const airplanes = tools.find(tool => tool.name === 'gq_airplanes')
  assert.match(airplanes.description, /完整挂载明细/)
  assert.deepEqual(Object.keys(airplanes.parameters.properties).sort(), ['connection_id', 'faction', 'id', 'kind', 'loadout', 'model', 'scenario_id', 'view'])
  assert.match(commander, /gq_airplanes/)
  assert.match(commander, /gq_scenario 读取双方开战前完整编成/)
  const noteWrite = tools.find(tool => tool.name === 'gq_note_write')
  assert.deepEqual(noteWrite.parameters.required, ['goal', 'plan'])
  assert.deepEqual(Object.keys(noteWrite.parameters.properties).sort(), [
    'assignments', 'assumptions', 'campaign', 'commitments', 'connection_id', 'contingencies', 'decision_mode', 'goal',
    'intel', 'lessons', 'next_handoff', 'next_review_turn', 'operations', 'plan', 'replan_reason', 'rules',
  ])
  assert.match(noteWrite.description, /整篇替换/)
  assert.match(noteWrite.description, /replan_reason 必填/)
  assert.deepEqual(noteWrite.parameters.properties.decision_mode.enum, ['execute', 'review', 'replan'])
  assert.match(noteWrite.parameters.properties.operations.description, /deadline_turn/)
  assert.match(noteWrite.parameters.properties.assumptions.description, /invalidates/)
  const stateTool = tools.find(tool => tool.name === 'gq_state')
  assert.match(stateTool.description, /event\.airstrike/)
  assert.match(stateTool.description, /changed_paths|plan_digest/)
  for (const key of ['ids', 'view', 'expand', 'kind', 'mission_id', 'carrier_id', 'base_id', 'idle', 'needs_attention', 'after_id']) {
    assert.ok(stateTool.parameters.properties[key], `gq_state 缺少 ${key}`)
  }
  assert.ok(!stateTool.parameters.properties.scope)
  assert.match(tools.find(tool => tool.name === 'gq_wait').description, /changed_paths/)
  await dispose()
})

test('文档工具无需连接即可读取 README 与 PLAYBOOK', async () => {
  const { ctx, tools, dispose } = pluginContext()
  apply(ctx, { cliPath: process.execPath, cliArgs: [fakeCLI] })
  for (const name of ['gq_readme', 'gq_playbook']) {
    const tool = tools.find(item => item.name === name)
    assert.deepEqual(tool.parameters.properties, {})
    // 不传 exec：文档工具不碰工作区、不启动 CLI、不检查服务器。
    const result = await tool.execute({})
    assert.equal(result.doc, name === 'gq_readme' ? 'README.md' : 'PLAYBOOK.md')
    assert.ok(result.content.length > 1000)
    if (name === 'gq_readme') {
      for (const forbidden of ['WebSocket', 'state.patch', 'wss', 'Cookie', '原始 RPC']) {
        assert.ok(!result.content.includes(forbidden), `gq_readme 不应包含传输细节：${forbidden}`)
      }
    }
    assert.equal(tool.output.render({}, result)[0].text, result.content)
  }
  const readme = await tools.find(item => item.name === 'gq_readme').execute({})
  assert.match(readme.content, /gq_playbook/)
  assert.match(readme.content, /gq_note_read/)
  assert.match(readme.content, /systemPrompt/)
  assert.match(readme.content, /海军指挥官/)
  assert.match(readme.content, /夜间使用基地水机持续侦察/)
  const playbook = await tools.find(item => item.name === 'gq_playbook').execute({})
  assert.match(playbook.content, /终局 VP 比值/)
  assert.match(playbook.content, /永远不要投降/)
  assert.match(playbook.content, /补侦察/)
  assert.match(playbook.content, /水上飞机是舰队之眼/)
  assert.match(playbook.content, /## 4\. 侦察体系、接续覆盖与情报复核/)
  assert.match(playbook.content, /同扇面双梯队/)
  assert.match(playbook.content, /单条命令的批量上限/)
  assert.match(playbook.content, /## 7\. 航母 TG 部署与多轴协同/)
  assert.match(playbook.content, /## 9\. 航空优势、水面压制与阵营节奏/)
  assert.match(playbook.content, /双方航空兵都损失惨重，不等于双方应该同时停手/)
  assert.match(playbook.content, /大波次打击会引入额外延迟/)
  assert.match(playbook.content, /大波次的安全发射距离会比按总航程折半得到的估计更近/)
  assert.match(playbook.content, /应当在计划攻击距离之外继续逼近敌方/)
  assert.match(playbook.content, /完成组队后必须按\*\*整个 `task_id`\*\* 重新执行 `gq_preview_strike`/)
  assert.match(playbook.content, /per_unit_vp > 0/)
  assert.match(playbook.content, /bonus_vp=true/)
  assert.match(playbook.content, /penalty_vp > 0/)
  assert.match(playbook.content, /contested_vp=true/)
  assert.match(playbook.content, /中途岛是 20 点门槛给日军额外 40 VP/)
  assert.match(playbook.content, /圣克鲁斯和对称海域是现存物资逐点计分/)
  assert.match(playbook.content, /清滩是高效压制对方得分的行动/)
  assert.match(playbook.content, /通常能在数回合内显著削减乃至清空存货/)
  assert.match(playbook.content, /supplies_before\/supplies_after\/supplies_destroyed/)
  assert.match(playbook.content, /对方仍保有海空行动能力时，投送成功不等于得分已经保住/)
  assert.match(playbook.content, /投送 operation 的 `success_when` 不能只写“卸够数量”/)
  assert.match(playbook.content, /## 2\. 战役计划、笔记与每回合执行/)
  assert.match(playbook.content, /replan_reason/)
  await dispose()
})

test('插件包含 DSH 可读取的中文简介和详情文档', async () => {
  const manifest = JSON.parse(await readFile(path.join(directory, '..', 'package.json'), 'utf8'))
  const locale = JSON.parse(await readFile(path.join(directory, '..', 'locale', 'zh.json'), 'utf8'))
  const detail = await readFile(path.join(directory, '..', locale.meta.detail), 'utf8')
  assert.match(manifest.description, /双模型盲棋对战/)
  assert.match(locale.meta.description, /独立 DSH 工作区/)
  assert.match(detail, /双工作区开局/)
  assert.match(detail, /不要在两个工作区之间转发/)
  assert.match(detail, /new_game/)
  assert.match(detail, /参与实时对局的模型不得访问回放或观战接口/)
  assert.match(detail, /`_symmetric`/)
  assert.match(detail, /gq_connect/)
  assert.match(detail, /同一工作区可以同时创建多条连接/)
  assert.ok(manifest.files.includes('README.md'))
  assert.ok(manifest.files.includes('PLAYBOOK.md'))
  assert.ok(manifest.files.includes('locale'))
  const playbook = await readFile(path.join(directory, '..', 'PLAYBOOK.md'), 'utf8')
  assert.match(playbook, /终局 VP 比值/)
})

test('工作区而非 session ID 决定常驻 CLI 和身份目录', async t => {
  const root = await mkdtemp(path.join(directory, '.workspace-test-'))
  const workspaceA = path.join(root, 'commander-a')
  const workspaceB = path.join(root, 'commander-b')
  await Promise.all([mkdir(workspaceA), mkdir(workspaceB)])
  const { ctx, tools, dispose } = pluginContext({ a: workspaceA, b: workspaceB })
  apply(ctx, {
    cliPath: process.execPath,
    cliArgs: [fakeCLI],
    stateRoot: path.join(root, 'must-not-be-used'),
  })
  t.after(async () => {
    await dispose()
    await rm(root, { recursive: true, force: true })
  })
  const create = tools.find(tool => tool.name === 'gq_create')
  const [a, b, resumed] = await Promise.all([
    create.execute({}, execution('a', 'old-session')),
    create.execute({}, execution('b', 'other-session')),
    create.execute({}, execution('a', 'new-session')),
  ])
  assert.equal(a.pid, resumed.pid)
  assert.notEqual(a.pid, b.pid)
  assert.equal(a.cwd, workspaceA)
  assert.equal(b.cwd, workspaceB)
  assert.equal(a.server, process.env.GQ_SERVER || 'https://generalquarters.nat100.top')
  assert.equal(a.stateDir, path.join(workspaceA, '.gq', 'dsh'))
  assert.equal(b.stateDir, path.join(workspaceB, '.gq', 'dsh'))
})

test('new_game 归档旧对局，加入失败恢复原身份', async t => {
  const root = await mkdtemp(path.join(directory, '.new-game-test-'))
  const workspace = path.join(root, 'commander')
  await mkdir(workspace)
  const { ctx, tools, dispose } = pluginContext({ a: workspace })
  apply(ctx, { cliPath: process.execPath, cliArgs: [fakeCLI] })
  t.after(async () => {
    await dispose()
    await rm(root, { recursive: true, force: true })
  })
  const join = tools.find(tool => tool.name === 'gq_join')
  const state = tools.find(tool => tool.name === 'gq_state')
  const first = await join.execute({ token: 'one', faction: 'A' }, execution('a'))
  await writeFile(path.join(first.stateDir, 'events.jsonl'), '{"id":1}\n')
  await assert.rejects(
    join.execute({ token: 'ignored', faction: 'B' }, execution('a', 'new-session')),
    /已加入房间/,
  )

  const second = await join.execute({ token: 'two', faction: 'A', new_game: true }, execution('a', 'new-session'))
  assert.equal(second.previous_game_archived, true)
  assert.equal(second.room_id, 'room-two')
  const history = await readdir(path.join(workspace, '.gq', 'history'))
  const firstArchive = history.find(name => !name.endsWith('-failed'))
  assert.ok(firstArchive)
  assert.equal(
    JSON.parse(await readFile(path.join(workspace, '.gq', 'history', firstArchive, 'session.json'), 'utf8')).room_id,
    'room-one',
  )
  assert.equal(await readFile(path.join(workspace, '.gq', 'history', firstArchive, 'events.jsonl'), 'utf8'), '{"id":1}\n')

  await assert.rejects(
    join.execute({ token: 'fail', faction: 'A', new_game: true }, execution('a')),
    /测试加入失败/,
  )
  assert.ok(history.length > 0)
  const restored = await state.execute({}, execution('a', 'after-failed-switch'))
  assert.equal(restored.session.room_id, 'room-two')
  const historyAfterFailure = await readdir(path.join(workspace, '.gq', 'history'))
  assert.ok(historyAfterFailure.some(name => name.endsWith('-failed')))
})


test('gq_connect 在同一工作区保持多服务器多房间并可恢复', async t => {
  const root = await mkdtemp(path.join(directory, '.connect-test-'))
  const workspace = path.join(root, 'commander')
  await mkdir(workspace)
  const [serverA, serverB] = await Promise.all([healthServer(t), healthServer(t)])
  const first = pluginContext({ a: workspace })
  apply(first.ctx, { cliPath: process.execPath, cliArgs: [fakeCLI] })
  const second = pluginContext({ a: workspace })
  t.after(async () => {
    await first.dispose()
    await second.dispose()
    await rm(root, { recursive: true, force: true })
  })
  const tool = (harness, name) => harness.tools.find(item => item.name === name)

  const local = await tool(first, 'gq_connect').execute({ server: serverA, connection_id: 'local' }, execution('a'))
  const remote = await tool(first, 'gq_connect').execute({ server: `${serverB}/`, connection_id: 'remote' }, execution('a'))
  assert.equal(local.server, serverA)
  assert.equal(remote.server, serverB)
  const roomA = await tool(first, 'gq_create').execute({ connection_id: 'local' }, execution('a'))
  const roomB = await tool(first, 'gq_create').execute({ connection_id: 'remote' }, execution('a'))
  assert.equal(roomA.server, serverA)
  assert.equal(roomB.server, serverB)
  await tool(first, 'gq_join').execute({ connection_id: 'local', token: 'one', faction: 'A' }, execution('a'))
  await tool(first, 'gq_join').execute({ connection_id: 'remote', token: 'two', faction: 'A' }, execution('a'))
  assert.equal((await tool(first, 'gq_state').execute({ connection_id: 'local' }, execution('a'))).session.room_id, 'room-one')
  assert.equal((await tool(first, 'gq_state').execute({ connection_id: 'remote' }, execution('a'))).session.room_id, 'room-two')
  await assert.rejects(
    tool(first, 'gq_connect').execute({ server: serverB, connection_id: 'local' }, execution('a')),
    /已绑定/,
  )
  await first.dispose()

  apply(second.ctx, { cliPath: process.execPath, cliArgs: [fakeCLI] })
  assert.equal((await tool(second, 'gq_state').execute({ connection_id: 'local' }, execution('a', 'new-session'))).session.room_id, 'room-one')
  assert.equal((await tool(second, 'gq_state').execute({ connection_id: 'remote' }, execution('a', 'new-session'))).session.room_id, 'room-two')
  const another = await tool(second, 'gq_connect').execute({ server: serverB }, execution('a'))
  assert.notEqual(another.connection_id, remote.connection_id)
  const currentRoom = await tool(second, 'gq_create').execute({}, execution('a'))
  assert.equal(currentRoom.server, serverB)
  assert.equal(currentRoom.connection_id, another.connection_id)
})
