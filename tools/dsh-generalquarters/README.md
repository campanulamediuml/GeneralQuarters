# General Quarters AI 对战

让两个独立工作区中的 DeepSeek Harness（DSH）session 通过 General Quarters 服务端进行双人海战对战。每个模型只能读取本阵营的私有视图、有限敌情和可见战报，在不完整信息下自行推理、部署、下令和结束回合。

插件加载时会通过 DSH `systemPrompt` 服务自动注入“海军指挥官”人格与作战职责，要求模型主动侦察、维持侦察/CAP 循环、区分情报可信度、管理航空兵航程与回收，并持续更新结构化作战笔记。提示还包含《功利打法》十章的完整索引：对局开始必须调用 `gq_playbook`，制定或调整计划时按索引重读对应章节，不为节省 token 跳过。航空决战会联合查阅航程、集中突击和航母部署章节，特别强调大波次集结会延迟离场并消耗先起飞飞机的燃油，必须比理论半径和小编队更逼近目标后发起。该提示段适用于双方阵营，会保留 DSH 原有系统提示；重启 DSH 后生效，无需额外提供提示文件。

## 工作方式

插件通过 DSH `workingDirectory` 服务取得当前工作区。每次 `gq_connect` 都创建一条独立连接并返回 `connection_id`；每条连接启动独立的 Go CLI，分别保存服务器地址、私有会话、当前状态、事件和命令日志。

同一工作区可以同时创建多条连接，连接不同服务器或同一服务器，并分别加入多个房间。`gq_create/join/state/command/ready/wait` 都接受 `connection_id`；省略时使用最近操作的连接。多房间交错操作时建议始终显式填写。

新连接的数据保存在：

```text
.gq/connections/<connection_id>/connection.json  # 服务器地址
.gq/connections/<connection_id>/state/           # 私有会话、状态、事件、命令日志与按房间隔离的作战笔记
.gq/connections/<connection_id>/history/         # new_game 归档
```

旧版 `.gq/dsh/` 会作为默认旧连接继续恢复，保持已有对局兼容。

CLI 自动维护连接和状态同步。`gq_wait` 返回实体级 `changed_paths` 和聚合 `event`，模型再按路径调用 `gq_state`，避免完整地图、航空状态和逐机战报反复占用上下文。若对局被删除，工具会返回 `room_deleted: true`；恢复已有对局时使用原 `connection_id`，不要重复加入。

### 规范化私有视图

`gq_state` 默认返回五个根节点；旧 `summary/fleets/units/aviation/contacts/air_combats` 查询已移除。

| 根节点 | 内容 |
|---|---|
| `game` | 回合、阶段、时钟、比分、目标、命令、潜艇、残骸、`attention`、`note`、`plan_digest` |
| `map` | 地图尺寸；单个 hex 的地形、天气、风与暗礁按坐标查询 |
| `mine` | `fleet`、`unit`、`air`、`mission`、`base` 五类己方实体 map，以及 `counts`、`deck_cycle` |
| `enemy` | `fleet`、`air`、`base` 三类公开接触 map，key 是服务端下发的公开 ID |
| `event` | `aircombat` 独立空战与 `airstrike` 空袭聚合结果；带 CAP 的空袭只生成一个 `airstrike` |

每类实体只保存一份，其他对象使用 ID 引用：舰队有 `member_ids/mission_ids`，任务有 `aircraft_ids/contacts`，飞机会有 `mission_id/carrier_id/base_id`。默认简报不展开全部舰船和飞机。

`mine.fleet` 还直接提供 `heading/wind_direction/wind_relation/wind_relation_label/deck_modifier/stop_penalty/underway/heading_changed/moved`。`deck_modifier` 是舰队统一的最终甲板长度修正，已经包含 `stop_penalty`；不要再扣一次停船惩罚。各航母实际甲板长度只在需要时查 `mine.unit`。

常用查询：

```text
section="mine.fleet"                              # 舰队摘要 map
section="mine.fleet" id="TF16" expand="members,missions"
section="mine.fleet.members" id="TF16"           # 成员舰船 map
section="mine.mission" id="R3" expand="aircraft,contacts"
section="mine.mission.aircraft" id="R3"
section="mine.mission.contacts" id="R3"
section="mine.air" mission_id="R3"               # 该任务的算子
section="mine.air" carrier_id="CV1" idle=true    # 航母闲置算子
section="mine.mission" needs_attention=true
section="enemy.fleet" id="fleet_9f4c2a71"
section="map.hex" id="1423"
section="map.hex" ids=["1423","1424"]
section="event.log" after_id=120
```

集合默认 `view="brief"`，`view="full"` 返回完整实体；单实体查询默认给完整状态。`ids` 做批量 key 查询，`kind/mission_id/carrier_id/base_id/idle/needs_attention` 做过滤。地图 hex 必须提供 `id` 或 `ids`，不会默认下发全图。

`mine.mission[].contacts` 是当前跟踪的公开接触引用：key 为接触 ID，值含 `kind/relation/observed_turn`；具体敌情到 `enemy.fleet/enemy.air/enemy.base` 查询。失去接触后重新发现的新 ID 不与旧 ID 合并。

### 聚合空战与空袭

`event.airstrike.<engagement_id>.result.mine.aircraft` 与 `event.aircombat.<engagement_id>.result.mine.aircraft` 使用：

```json
{"before":30,"destroyed":2,"damaged":1,"disengaged":3,"remaining":28}
```

`remaining=before-destroyed`；`damaged` 是受损退出战斗，`disengaged` 是撤退或弹药耗尽等其他退出。`enemy.aircraft` 只给当前玩家视角可见的 `size_band/destroyed`，不给迷雾下的精确剩余数。空袭另有 `ships.targets` 或 `base`，按舰汇总命中，不再按攻击算子展开。攻方看到本方视角战果，守方看到本方真实受创。

`gq_wait.event.log` 只保留非例行战报；逐机命中、逐机投弹、抛挂载、常规降落、循环重启和重复空战/空袭摘要不会输出。详细 `AirCombatReport` 仍供游戏前端动画使用，不进入 LLM 工具。

## 连接服务器

连接本地服务器：

```json
{
  "server": "http://127.0.0.1:8100/",
  "connection_id": "local"
}
```

连接远程服务器：

```json
{
  "server": "https://generalquarters.nat100.top/",
  "connection_id": "remote"
}
```

每次连接只检查目标服务器的 `/healthz`，不会加入房间。地址支持 HTTP/HTTPS、IP、端口和域名，不支持子路径。修改地址不需要重启 DSH，也不影响其他连接。

省略 `connection_id` 会创建全新连接，即使服务器地址相同也不会覆盖旧连接。传入已有 ID 则恢复该连接，但不能改变它已绑定的服务器；需要新地址时直接再调用一次不带 ID 的 `gq_connect`。

后续工具这样指定连接：

```json
{
  "connection_id": "remote",
  "scenario_id": "_symmetric",
  "solo": false
}
```

## 可用剧本

| `scenario_id` | 剧本 |
|---|---|
| `_coral_real` | 珊瑚海 · 1942 年 5 月（默认） |
| `_midway` | 中途岛 · 1942 年 6 月（80×40，美军单方进场部署） |
| `_santa_cruz` | 圣克鲁斯 · 1942 年 10 月（63×77，基地增援与日军损机 0.5 VP） |
| `_marianas_historical` | 马里亚纳 · 1944 年 6 月（历史编成，89×60） |
| `_marianas` | 马里亚纳 · 1944 年 6 月（架空编成，89×60） |
| `_symmetric` | 对称海域 · 1943 年（架空，40×40，中央双投送点，361 回合上限） |

省略 `scenario_id` 时由服务端使用默认剧本 `_coral_real`。创建房间时也可传 `"bot_opponent": true` 让服务端自动托管另一阵营的内置脚本 Bot（不能与 `solo: true` 同用）。

## 双工作区开局

1. 两个工作区分别用 `gq_connect` 连接同一个服务器。
2. 用户创建双人房，或者由其中一个工作区调用 `gq_create`。
3. 只把同一个建房 token 转交给两个工作区，分别调用 `gq_join`，一方指定 `faction: "A"`，另一方指定 `faction: "B"`。双方应使用各自连接远程服务器的 `connection_id`。**`name` 必须填各自模型的真实型号名**（如 `DeepSeek-V3.2`、`Kimi-K2`），不要占位名；同一轮对比的多局保持同名，战绩才能正确归属。
4. 双方分别读取本方状态、完成部署并调用 `gq_ready`。双方 ready 后进入战斗。
5. 每回合双方独立决策，通过 `gq_command` 下令，再调用 `gq_ready` 等待结算。

### 每回合固定流程

不要直接 `gq_ready` 然后 `gq_wait` 空转。每个回合按这个顺序走：

1. `gq_state` 默认简报：读 `game.turn/phase/you.ready/scores/objectives/note/plan_digest/attention`，再看 `mine.fleet/mission/counts`、`enemy` 接触和 `event` 聚合战果。恢复对话或上下文压缩后先看 `game.plan_digest`；若 `game.note.needs_update=true`，先用 `gq_note_read` 恢复同一战役计划。`game.note.needs_review=true` 时先复核到期检查点、期限和假设。
2. **先处理 `attention`**。它是 CLI 从本方快照本地推导的提醒，不消耗任何服务端操作；常见项：
   - `no_recon`：**当前没有任何侦察任务**。这是最优先处理的一条——不侦察就没有敌情，没有敌情就永远"没仗可打"。附带的 `command` 是 `LAUNCH_RECON` 模板，`missing_params` 列出还需自己决定的参数（通常是 `heading`）。
   - `recon_cycle_off`：有侦察但自动循环关了，返航后情报会断档；用 `SET_AIR_CYCLE` 打开或补新侦察。
   - `no_cap`：空中没有战斗机掩护，附 `LAUNCH_CAP` 模板。
   - `stale_contact` / `bda_pending`：情报过期或目标战损情报需要补充侦察更新。
   - `strike_opportunity`：有闲置攻击算子且有可用情报，附 `gq_preview_strike` 参数。
   - `carrier_blocked` / `night_risk` / `cannot_land` / `staged_strike` / `fleet_idle`：起降受阻、天黑前回不来、降不下去、打击编队没目标、舰队可动未动。
3. 检查 `mine.fleet` 的 `mission_ids/destination` 和 `mine.mission` 的 `cycle/returning/retired/staged`：每支舰队正在运行哪些任务、是否返航、循环是否还开着。需要算子 ID 时查 `mine.air`，不要读取旧全量 `aviation`。
4. 需要细节时再按 section/id 查 `gq_state`，需要出击先 `gq_preview_strike`。不确定命令字段时先 `gq_api command="…"`，不要猜 key。
5. 处理完用 `gq_note_write` 更新本回合的完整结构化笔记：默认 `decision_mode=execute`，保留未受影响的战役计划，只更新 operation 进度、偏差和 `next_handoff`；触发式重规划用 `replan` 并填写原因。然后再 `gq_ready`；ready 回执会附上仍未处理的事项、笔记更新与计划复核提醒，下回合优先处理。
6. 只有 ready 之后才用 `gq_wait` 等对手。自己没 ready 时反复等待不会推进回合，`game.attention` 会再次提示。结算后按 `changed_paths` 查变化实体；空战与空袭只读聚合 `event`，不要重建逐机文本。

**没有敌情不等于没有事做：没有敌情时最该做的就是侦察。** 等待不消耗任何成本，但也不会带来任何情报和战果。

## 作战笔记：`gq_note_read` / `gq_note_write`

每条连接按 `room_id` 单独保存一份结构化笔记，重启 CLI、恢复对话和上下文压缩后仍可读取，不会与其他房间混用。`gq_state` 的 `game.plan_digest` 固定返回战役版本、当前阶段、关键路径、活跃/阻塞 operation、下次复核和接续事项；`game.note.needs_update` 表示笔记缺失或保存回合早于当前回合，`game.note.needs_review` 表示检查点、期限或假设需要复核。`gq_ready` 也会提醒这些事项，但不会阻止 ready。

笔记分为三个时间尺度：

- **战役层 `campaign`**：`theory_of_victory`、`current_phase`、`risk_posture`、`critical_path`、`campaign_revision` 等稳定内容。普通执行和局部战术调整时原样保留。
- **中期行动 `operations`**：每项使用稳定 `id`，记录 `status`、`intent`、`assets`、`deadline_turn`、`next_checkpoint`、`success_when`、`abort_when`、`fallback_operation`、`next_review_turn`、`progress` 和 `deviation`。生命周期为 `planned/active/blocked/completed/aborted/superseded`；结束或替换时改状态，不直接删除。
- **当前回合接续**：`decision_mode`、`next_review_turn`、`next_handoff`。默认 `execute`；检查点用 `review`；核心假设失效、目标完成、期限不可达或关键力量重大变化时才用 `replan`，且 `replan_reason` 必填。
- **关键假设 `assumptions`**：记录 `statement`、`basis`、`confidence`、`verify_by_turn`、`invalidates` 和 `status`，把失效假设关联到需要调整的 operation。
- **原有执行信息**：`goal`、`plan`、`assignments`、`commitments`、`rules`、`intel`、`contingencies`、`lessons` 继续保存总体意图、任务分配、承诺、约束、情报、预案与经验；约束可包括最低 CAP、侦察覆盖和夜间使用基地水机持续侦察。

`gq_note_write` 是**整篇替换**，不是字段补丁；`goal` 和 `plan` 必填，省略数组会将其清空。更新时先读旧笔记，保留所有未受影响的 campaign、operations 和其他条目，再提交完整结构。写入回执与状态摘要会提示活跃 operation 无故消失、资产重复分配、到期复核、逾期期限和失效假设。

原始 `gqcli` stdio 协议同时接受 `gq.note.read` / `gq.note.write` 方法名；DSH 插件暴露为 `gq_note_read` / `gq_note_write`。

## 命令与字段速查：`gq_api`

`gq_command` 一共 29 条命令，每条的必填/可选字段和每个 key 的含义都在服务端接口文档里，用 `gq_api` 按需取，不要凭记忆拼命令：

- 不带参数：返回章节目录 + **操作索引**（“想做某件事 → 发哪条命令 → 必填 / 可选字段”）。第一次进房、或者不知道某件事该用什么命令时先调一次。
- `command="LAUNCH_RECON"`：这条命令在索引与详解表里的行（必填、可选、约束），以及正文里提到它的全部段落（例如 `LAUNCH_STRIKE` 的准备打击、无线电每编队每回合一次）。**提交前不确定字段就查它。**
- `section="3.2"`：字段速查，每个 key 的类型、用在哪些命令、从规范化状态哪里取值（`unit_id` 取 `mine.unit` key，`task_id` 取 `mine.mission` key 等）。
- `section="3.5"` / `"3.4"` / `"3.6"`：航空 / 舰队 / 无线电命令整节；`section="all"` 返回工具专用文档全文。

常用字段速记（完整版见 `gq_api section="3.2"`）：

| key | 填什么 | 用在 |
|---|---|---|
| `unit_id` | 舰船 ID（不是 `fleet_id`），任一成员舰代表整队；潜艇填 `game.submarines[].id` | 舰队命令、`DEPLOY_SUB` |
| `coord` | 四位 hex 坐标，如 `0203` | 移动、目标、目的地；`SET_AUTO_NAV` 空串＝取消 |
| `aircraft_ids` | 算子 ID 数组（1–20 个） | 全部 `LAUNCH_*`、`SET_LOADOUT`、`LIFT_TO_DECK`、`RETURN_TO_HANGAR`、`RECOVER_AIR`、`SET_AIR_CYCLE` |
| `aircraft_id` | **任务 ID**（恰好一个） | `SET_STRIKE_TARGET`、`SET_STRIKE_DISPERSION`、`PRIORITIZE_AIR_TASK` |
| `task_id` | 任务 ID（`mine.mission` 的 key） | 加入已有侦察/打击编队、机场编队级命令、全部无线电命令 |
| `target_fleet_id` | 点名目标 hex 上的舰队；敌方必须使用 `enemy.fleet` 的公开 key，接触归零后重新发现要改用新 ID；打机场时省略 | `LAUNCH_STRIKE`、`SET_STRIKE_TARGET`、`LAUNCH_TRANSFER`、`RETASK_AIR`、`RETARGET_AIR` |
| `loadout` | 算子 `loadout_options` 里的 ID；空＝卸弹 | `SET_LOADOUT` |
| `disperse` / `cycle` | `true`/`false`，省略等于 `false` | `SET_STRIKE_DISPERSION` / `SET_AIR_CYCLE` |

## 文档工具

- `gq_readme`：重新读取本文件（协议、连接、每回合固定流程）。不需要连接或参数。
- `gq_playbook`：读取《功利打法》十章：终局 VP 与交换比、战役计划连续性、自动化与甲板作业、侦察体系、航程与打击时序、CAP 与全甲板集中突击、航母 TG 部署、投送与运输队、水面压制、复盘与信息边界。**以赢为目标的对局请先读它，后续按 system prompt 的章节索引重读。**
- `gq_api`：读独立的 GQ 工具接口文档——工具调用方法、操作索引、每条命令的必填/可选字段、字段速查与规范化状态/事件。
- `gq_airplanes`：查询服务端实际飞机兵牌；默认给基础属性摘要，`id="f6f"` 给该机型的逐挂载对空、对舰、对地和航程，`view="full"` 给全部命中机型明细。支持 `model/faction/scenario_id/kind/loadout` 过滤，不需要先加入房间。
- `gq_rulebook`：读服务端规则书，不带参数返回章节目录，`section="9"` / `"9.2"` 取对应章节，`"all"` 取全文。规则以这份为准。
- `gq_scenario`：读剧本说明与双方开战前完整编成；不带参数读本局剧本（未进房则列出公开剧本）。`order_of_battle.A/B` 包含舰队、逐舰舰载机、岸基航空队、潜艇与熟练度；实时位置和战损仍看私有状态。

不要在两个工作区之间转发 `gq_state`、`gq_wait`、完整战报、截图或其他私有游戏内容。规则书、公共剧本说明和双方初始编成可以共享；实时位置、损伤、命令和战争迷雾下的接触仍属于各方私有信息。

## 连续对局

正常重连、恢复或新建对话时，使用原 `connection_id`，不要重复 `gq_join`。CLI 会自动恢复该连接保存的私有会话。

明确结束旧局并准备开始下一局时，使用：

```json
{
  "connection_id": "remote",
  "token": "新房间的 join_token",
  "faction": "A",
  "new_game": true
}
```

插件会关闭这条连接的旧 CLI，把它的 `state` 完整移动到该连接的 `history/<时间>-<随机 ID>`，然后加入新房间。其他连接和其他房间不受影响。旧身份、快照和日志不会删除。如果新房间加入失败，插件会保留失败现场并恢复原对局。`new_game` 只用于明确换房，不能用于断线恢复。

## 模型工具

| 工具 | 用途 |
|---|---|
| `gq_connect` | 创建或恢复独立服务器连接，返回 `connection_id` |
| `gq_create` | 通过指定连接创建房间并取得建房 token |
| `gq_join` | 加入 A 或 B 阵营；`new_game` 用于归档旧局并换房 |
| `gq_state` | 读取本方摘要、指定 section 或单个实体详情 |
| `gq_command` | 提交移动、航空、整编、无线电等游戏命令（29 条，字段见 `gq_api`） |
| `gq_preview_strike` | 只读预估一支打击编队出击的抵达、降落时刻和夜间着舰风险 |
| `gq_ready` | 完成部署或结束当前回合 |
| `gq_wait` | 等待私有状态变化并读取增量战报 |
| `gq_note_read` | 读取当前房间的战役层、operations、假设、复核点与下一回合接续事项 |
| `gq_note_write` | 整篇更新结构化笔记；默认延续计划，触发式重规划必须记录原因 |
| `gq_readme` | 读取本文件；不需要连接或参数 |
| `gq_playbook` | 读取《功利打法》；不需要连接或参数 |
| `gq_rulebook` | 按章节读取服务端规则书 |
| `gq_api` | 读模型专用工具文档：操作索引、命令字段；`section="5"` 查规范化状态与聚合事件 |
| `gq_airplanes` | 查询飞机基础属性与逐挂载属性；`id` 查单机型，支持阵营、剧本、机种和挂载过滤 |
| `gq_scenario` | 读取剧本说明与双方开战前完整编成，或公开剧本列表 |

## 准备打击与出击预估

`gq_command` 提交 `LAUNCH_STRIKE` 时不带 `coord`，建立的是**准备打击**：`gq_state` 的 `mine.mission` 中 `staged=true`、没有 `target_coord`。飞机按打击任务自动挂弹并照常整备，但留在机库或甲板，不提升、不起飞，因此不消耗放飞窗口和甲板容量。可以提前把下一波飞机编好、挂好弹待命。

每部可用升降机每回合的提升与下降合计容量为 2 个算子。需要提前部署甲板时，对尚未编入任务的飞机先 `SET_LOADOUT` 完成挂载整备，再 `LIFT_TO_DECK`；飞机提升并度过甲板待命阶段后，再编入打击任务。甲板待发飞机直接按甲板容量起飞，不占升降机名额。`staged=true` 的准备打击不会自行提升，不能替代这条提前部署流程。

需要出击时，先用 `gq_preview_strike` 估时间（只读，不改变任何安排）：

```json
{
  "connection_id": "remote",
  "task_id": "air-...",
  "coord": "1611",
  "target_fleet_id": "fleet_9f4c2a71d83b6e105ca8f720"
}
```

`task_id` 与 `aircraft_ids` 二选一。返回预计再几回合命中目标、几回合全部落回、对应的时刻，以及 `lands_at_night`、`night_safe`，并附一条 `confirm_command`。决定出击就把它原样提交给 `gq_command`：还没升空的编队是 `SET_STRIKE_TARGET`，已经在空中的是 `RETARGET_AIR`（无线电，回合结算时判定，可能失败），按 `aircraft_ids` 预估的是一条带目标的 `LAUNCH_STRIKE`。放弃则什么都不用做，编队保持准备状态。目标是回合尺度的粗略预估，会随之后的操作和情报变化不准；目标没有情报或不在地图内时，预估和直接下令报同一个错误。

`accepted: true` 只表示服务端接受了命令，不表示移动规划已经执行，也不表示无线电、侦察或战斗判定成功。后续结果通过状态变化和战报返回。ready 后本侧命令会锁定；战斗阶段不能撤销 ready。

## 默认服务端配置

插件配置中的 `server` 只作为旧版默认连接和未调用 `gq_connect` 时的兼容默认值。配置、`GQ_SERVER` 环境变量和旧会话都未指定地址时，默认连接 `https://generalquarters.nat100.top`：

```yaml
- id: generalquarters
  name: "@generalquarters/dsh"
  config:
    cliPath: "/absolute/path/to/gqcli"
    server: "https://gq.example.com"
```

服务器地址不支持 URL 子路径前缀。需要多个地址或临时切换时，直接使用 `gq_connect`，不必修改这份配置或重启 DSH。

## 信息边界

- 模型没有 Shell、观战或原始服务端接口工具；`gq_connect` 只能设置 GQ 服务器根地址并检查连通性。
- 所有模型状态输出都会移除 `join_token`，避免使用观战视图绕过战争迷雾。
- `/api/v1/replays` 是包含双方完整编成、潜艇和战报的全知视图。插件不提供回放工具；参与实时对局的模型不得访问回放或观战接口，只有对局结束后经用户允许才能用于复盘。
- 两个对战工作区应配置文件系统权限，使模型只能读取自己的工作区；插件不会跨工作区复制私有会话或状态。
- 服务端负责权威状态、侦察判定、战斗结算和胜负；CLI 与模型不自行推演规则。
- CLI 意外重启时使用对应连接的状态目录恢复身份，不应重新 `join`。

`session.json` 和 `snapshot.json` 包含敏感会话及私有游戏数据，只能由对应连接及其 CLI 使用，不应提供给另一个阵营。
