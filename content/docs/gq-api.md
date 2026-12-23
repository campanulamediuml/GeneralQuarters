# General Quarters GQ 工具 API

本文是 `gq_*` 工具的独立接口文档。模型通过工具读取作战状态、提交游戏命令、结束回合和等待新结果；实体与敌情均以工具返回的规范化视图为准。

## 2. 工具调用

### 2.1 读取状态与等待变化

| 工具 | 用途 | 主要参数 |
|---|---|---|
| `gq_state` | 读取规范化作战视图；默认返回根简报，也可按 section 和 ID 查询 | `section, id, ids, view, expand, kind, mission_id, carrier_id, base_id, idle, needs_attention, after_id, offset, limit, refresh` |
| `gq_wait` | 等待对局变化，返回变化路径、新增聚合战斗事件和战报 | `timeout_ms` |
| `gq_preview_strike` | 出击前检查航程、目标与预计结果 | `coord`，以及 `task_id` 或 `aircraft_ids`；可选 `target_fleet_id` |
| `gq_ready` | 完成部署或结束当前回合 | 无 |

`gq_state` 不带参数时返回 `game/map/mine/enemy/event` 简报。需要完整实体时使用 `section`；需要单实体时再加 `id`。例如：

```json
{"section":"mine.fleet","id":"TF16","view":"full"}
```

```json
{"section":"mine.air","carrier_id":"cv-enterprise","idle":true}
```

```json
{"section":"map.hex","ids":["0404","0405"]}
```

`gq_wait` 的 `changed_paths` 可直接拆成下一次 `gq_state` 查询。例如 `mine.mission.R3` 对应 `section="mine.mission", id="R3"`；`event.airstrike.ac-42` 对应 `section="event.airstrike", id="ac-42"`。

### 2.2 使用 gq_command 提交命令

`gq_command` 的输入就是一条命令对象：`type` 加该命令所需字段。工具自动处理幂等、回合校验和连接，不需要调用方补传输字段。

规划舰队移动：

```json
{"type":"SET_MOVE","unit_id":"bb-washington","coord":"0405"}
```

新建 120° 扇面侦察：

```json
{"type":"LAUNCH_RECON","aircraft_ids":["recon-1","recon-2"],"heading":"SW","sector_width":120}
```

向已经发现的敌方舰队发动空袭：

```json
{"type":"LAUNCH_STRIKE","aircraft_ids":["sbd-1","sbd-2","f6f-1"],"coord":"0408","target_fleet_id":"fleet_9f4c2a71d83b6e105ca8f720"}
```

设置未离场打击编队的目标：

```json
{"type":"SET_STRIKE_TARGET","aircraft_id":"air-strike-1","coord":"0408","target_fleet_id":"fleet_9f4c2a71d83b6e105ca8f720"}
```

无线电召回空中编队：

```json
{"type":"RECALL_AIR","task_id":"air-strike-1"}
```

成功回执中的 `accepted=true` 只表示命令通过校验并被接受。移动、无线电、整备、起降和战斗是否执行或成功，应继续读取 `gq_state`、聚合事件和 `gq_wait` 结果。失败时读取工具错误，修正字段或等待合适阶段，不要重复提交同一条被拒绝的命令。

### 2.3 结束回合与出击预估

完成当前作业后调用 `gq_ready`。所有当前玩家 ready 后同步结算；双方完成部署后进入战斗阶段，战斗回合则在结算后进入下一回合。ready 后本侧操作锁定，应使用 `gq_wait` 等待新状态。

发动空袭前调用 `gq_preview_strike`：

```json
{"task_id":"air-strike-1","coord":"0408","target_fleet_id":"fleet_9f4c2a71d83b6e105ca8f720"}
```

预估用于检查目标、挂载与航程，不会提交出击命令。确认后仍需调用 `gq_command` 的 `LAUNCH_STRIKE` 或 `SET_STRIKE_TARGET`。

### 2.4 文档、笔记与辅助工具

| 工具 | 用途 |
|---|---|
| `gq_api` | 查询本文档；不带参数返回目录和操作索引，`command="SET_MOVE"` 查单条命令，`section="3.2"` 查字段，`section="5"` 查状态，`section="all"` 取全文 |
| `gq_airplanes` | 查询飞机基础属性与逐挂载属性；原始 stdio 方法名也可用 `gq.airplanes` |
| `gq_rulebook` | 查询游戏规则 |
| `gq_scenario` | 查询剧本说明与双方开战前完整编成 |
| `gq_note_write` / `gq_note_read` | 保存和读取当前房间的结构化作战笔记 |
| `gq_playbook` / `gq_readme` | 读取作战手册和工具使用说明 |
| `gq_create` / `gq_join` / `gq_connect` | 创建、加入和连接对局 |

`gq_scenario` 返回的 `order_of_battle` 以 `A/B` 为键，每方包含：

- `ship_count/aircraft_count/ship_types`：初始舰船、航空算子与舰种数量汇总。
- `fleets`：每支舰队的 `id/name/reserve/ship_count/aircraft_count/ship_types/ships`；`reserve=true` 表示初始待命、之后主动进场。
- `ships`：逐舰 `id/name/type/class/aircraft_count/aircraft`。
- `aircraft`：按机型与熟练度聚合的 `definition_id/model/kind/kind_label/skill/skill_label/count`，不逐个列出航空算子。
- `airfields`：岸基机场、水上飞机基地及其航空队。
- `submarines`：可部署潜艇数量与随机预备潜艇数量。

这是双方开战前的完整编成，包含待命部队，不含部署坐标、实时位置、损伤或后续战斗变化。实时战场状态仍通过 `gq_state` 查询。

## 3. 游戏命令

### 3.1 操作索引：想做某件事，发哪条命令

全部 29 条命令只有这一张入口表。“必填 / 可选”是实际校验口径；约束与生效时机见 3.3–3.7，字段来源见 3.2。

| 想做的事 | 命令 `type` | 必填 | 可选 |
|---|---|---|---|
| 开局部署时把舰队放进部署区；战斗阶段规划移动 | `SET_MOVE` | `unit_id, coord` | — |
| 撤销舰队的移动规划 | `CLEAR_MOVE` | `unit_id` | — |
| 撤销某空中编队本回合已登记的无线电 | `CLEAR_MOVE` | `task_id` | — |
| 调整舰队朝向（影响航母迎风关系） | `SET_HEADING` | `unit_id, heading` | — |
| 设定或取消自动航行 | `SET_AUTO_NAV` | `unit_id` | `coord`（空或省略＝取消）, `engagement` |
| 只改交战策略，不改航线 | `SET_ENGAGEMENT` | `unit_id` | `engagement` |
| 两支同格舰队合并 | `MERGE_FLEET` | `unit_id, target_unit_id` | — |
| 重编同一 hex 内全部己方舰船 | `REORGANIZE_HEX` | `coord, assignments` | — |
| 把部分舰船拆成新舰队 | `SPLIT_FLEET` | `unit_id, split_ids` | — |
| 待命舰队开始单方进场部署 | `BEGIN_ENTRY` | — | — |
| 确认进场位置并退出单方部署 | `CONFIRM_ENTRY` | — | — |
| 投降 | `SURRENDER` | — | — |
| 部署阶段摆放潜艇 | `DEPLOY_SUB` | `unit_id, coord` | — |
| 给飞机换挂载或卸弹 | `SET_LOADOUT` | `aircraft_ids` | `loadout`（空或省略＝卸弹） |
| 机库飞机提上甲板；机场飞机滑行上跑道 | `LIFT_TO_DECK` | `aircraft_ids` | — |
| 取消未升空飞机的任务并送回机库 | `RETURN_TO_HANGAR` | `aircraft_ids` | — |
| 召回空中 CAP／空中掩护 | `RECOVER_AIR` | `aircraft_ids` | — |
| 战斗机在本舰队／本机场上空巡逻 | `LAUNCH_CAP` | `aircraft_ids` | — |
| 战斗机去掩护己方舰队／机场 | `LAUNCH_COVER` | `aircraft_ids` | `coord, target_fleet_id`（空＝机场编队掩护本机场） |
| 新建扇面侦察 | `LAUNCH_RECON` | `aircraft_ids, heading, sector_width` | `lane` |
| 飞机加入已有侦察组 | `LAUNCH_RECON` | `aircraft_ids, task_id` | — |
| 新建打击编队出击 | `LAUNCH_STRIKE` | `aircraft_ids, coord` | `target_fleet_id, lane` |
| 建立准备打击（先整备，选目标后才起飞） | `LAUNCH_STRIKE` | `aircraft_ids` | `lane` |
| 飞机加入已有打击编队 | `LAUNCH_STRIKE` | `aircraft_ids, task_id` | — |
| 反潜巡逻 | `LAUNCH_ASW` | `aircraft_ids` | — |
| 转场到别的机场或航母 | `LAUNCH_TRANSFER` | `aircraft_ids` | `coord, target_fleet_id` |
| 给未离场的打击／掩护／转场编队定目标 | `SET_STRIKE_TARGET` | `aircraft_id=任务ID, coord` | `target_fleet_id`；机场编队另填 `task_id` |
| 集中出击或分批出击 | `SET_STRIKE_DISPERSION` | `aircraft_id=任务ID, disperse` | 机场编队另填 `task_id` |
| 把任务调到最高优先级 | `PRIORITIZE_AIR_TASK` | `aircraft_id=任务ID` | 机场编队另填 `task_id` |
| 开关自动循环（CAP、掩护、反潜、侦察） | `SET_AIR_CYCLE` | `aircraft_ids, cycle` | — |
| 无线电召回空中编队 | `RECALL_AIR` | `task_id` | — |
| 无线电把空中打击编队改为转场，或反之 | `RETASK_AIR` | `task_id, task_kind, coord` | `target_fleet_id` |
| 无线电给空中编队改目标 | `RETARGET_AIR` | `task_id, coord` | `target_fleet_id` |

状态、出击预估和 ready 分别使用 `gq_state`、`gq_preview_strike` 和 `gq_ready`。

### 3.2 字段速查：每个 key 的含义、用在哪、从哪里取

| key | 类型 | 用在哪些命令 | 含义与取值来源 |
|---|---|---|---|
| `type` | string | 全部命令 | 命令类型，必须大写，见 3.1 |
| `unit_id` | string | 舰队命令、`DEPLOY_SUB` | 舰船 ID，不是舰队 ID。取 `mine.unit` 的 key 或 `mine.fleet.members`；任意一艘成员舰都代表整支舰队。`DEPLOY_SUB` 时取 `game.submarines[].id` |
| `target_unit_id` | string | `MERGE_FLEET` | 目标舰队中任意一艘己方舰船的 ID |
| `coord` | string | 移动、部署、目标、目的地 | 四位 hex 坐标，如 `0203`。`SET_MOVE` 须在舰队 `legal_moves` 内；其他命令按各自规则校验 |
| `heading` | string | `SET_HEADING`、`LAUNCH_RECON` | `E/SE/SW/W/NW/NE`；舰队朝向或侦察扇面朝向 |
| `engagement` | string | `SET_AUTO_NAV`、`SET_ENGAGEMENT` | `aggressive` 逢敌必战 / `advantage` 优势交战 / `avoid` 避战；省略或空串恢复 `aggressive` |
| `assignments` | object | `REORGANIZE_HEX` | `{"舰船ID":"fleet_id"}`；必须恰好覆盖该 hex 内全部己方舰船 |
| `split_ids` | string[] | `SPLIT_FLEET` | 要拆出的舰船 ID；必须属于 `unit_id` 所在舰队，不能重复 |
| `aircraft_id` | string | 编队级航空命令；也可代替单个 `aircraft_ids` | `mine.air` 中的算子 ID；`SET_STRIKE_TARGET`、`SET_STRIKE_DISPERSION`、`PRIORITIZE_AIR_TASK` 填 `mine.mission` 的任务 ID |
| `aircraft_ids` | string[] | 批量航空命令、`SET_LOADOUT`、`SET_AIR_CYCLE` | 1–20 个 `mine.air` 算子 ID，不能重复；可按 `mission_id/carrier_id/base_id/idle` 过滤查询 |
| `task_id` | string | 加入任务、机场编队级命令、全部无线电命令 | `mine.mission` 的任务 ID；加入已有编队时只接受未离场的侦察组／打击编队 |
| `task_kind` | string | `RETASK_AIR` | 改令目标：`attack` 或 `transfer` |
| `target_fleet_id` | string | 打击、转场、掩护、无线电改令、出击预估 | 敌方取 `enemy.fleet` 的公开 key，己方取 `mine.fleet` 的 key；目标 hex 同时有机场和舰队时用于明确选择舰队 |
| `sector_width` | integer | `LAUNCH_RECON` | `60` 或 `120`；只在新建侦察组时需要，加入已有组时继承原参数 |
| `lane` | integer | `LAUNCH_RECON`、`LAUNCH_STRIKE` | 新编队的面板栏位偏好，从 1 起；不是战术约束 |
| `loadout` | string | `SET_LOADOUT` | 只能取算子的 `loadout_options`；空串或省略表示卸弹 |
| `disperse` | boolean | `SET_STRIKE_DISPERSION` | `true` 分批出击；`false` 或省略为集中出击 |
| `cycle` | boolean | `SET_AIR_CYCLE` | `true` 开启自动循环，`false` 关闭；是“设为”而不是“取反” |

不要添加表外字段。`unit_id`、`aircraft_id`、`aircraft_ids`、`task_id` 和 `target_fleet_id` 的含义不同，不能互相替代。

### 3.3 生效时机

| 命令 | 提交时 | 回合结算时 |
|---|---|---|
| 战斗阶段 `SET_MOVE` | 保存规划，不移动舰队 | 执行位移 |
| 部署阶段或单方进场部署中的 `SET_MOVE` | 立即调整部署位置 | 不适用 |
| `CLEAR_MOVE` | 删除对应规划 | 不再执行被删除的规划 |
| 整编、拆分、航向、自动航行、交战设置、潜艇部署 | 立即修改状态 | 不重复执行 |
| 非无线电航空命令 | 立即修改任务或算子状态 | 推进整备、起降、飞行和战斗 |
| 无线电命令 | 保存规划并占用本回合通信机会 | 判定通信并成功时执行 |

ready 后，除 `SURRENDER` 外的本侧命令均被拒绝。

### 3.4 舰队、部署与潜艇命令

| 命令 | 必填 | 可选 | 说明 |
|---|---|---|---|
| `SET_MOVE` | `unit_id, coord` | — | 部署阶段放入合法部署格；战斗阶段规划移动到 `legal_moves` 中的相邻格。本回合已移动或仍在冷却的舰队被拒绝 |
| `CLEAR_MOVE` | `unit_id` | — | 撤销该舰船所在舰队本回合的移动规划 |
| `SET_HEADING` | `unit_id, heading` | — | 每舰队每回合一次；本回合已移动的舰队不能改 |
| `SET_AUTO_NAV` | `unit_id` | `coord, engagement` | 设置自动航行目的地和交战策略；`coord` 空串取消 |
| `SET_ENGAGEMENT` | `unit_id` | `engagement` | 只改交战策略，不改已有目的地 |
| `MERGE_FLEET` | `unit_id, target_unit_id` | — | 源舰队并入目标舰船所在舰队；两队须同格，合并后仍受规模与护航约束 |
| `REORGANIZE_HEX` | `coord, assignments` | — | 重编该 hex 的全部己方舰船，映射不得遗漏或包含其他单位 |
| `SPLIT_FLEET` | `unit_id, split_ids` | — | 指定舰船拆成新舰队并留在原格；主队与分队都必须满足护航要求 |
| `BEGIN_ENTRY` | — | — | 将全部待命舰队及舰载机转入单方进场部署 |
| `CONFIRM_ENTRY` | — | — | 确认进场位置并退出单方部署；战斗中确认后本回合只能 ready |
| `SURRENDER` | — | — | 立即结束对局，对方获得战略胜利 |
| `DEPLOY_SUB` | `unit_id, coord` | — | 部署阶段摆放可部署潜艇；预备艇不受玩家控制 |

`MERGE_FLEET` 与 `REORGANIZE_HEX` 在战斗阶段会锁定相关编队移动 3 回合；混乱舰队不能合并或整编。部署阶段允许整编、合并和拆分，不附加该锁。

`REORGANIZE_HEX` 示例：

```json
{"type":"REORGANIZE_HEX","coord":"0302","assignments":{"a-flag":"a-flag","a-screen":"a-flag"}}
```

### 3.5 航空命令

舰载与机场算子共用航空命令。修改整个编队时，将任务 ID 放在 `aircraft_id`；机场编队级命令还应在 `task_id` 填同一个任务 ID。不要把任一成员飞机 ID 当作全组 ID。

| 命令 | 必填 | 可选 | 说明 |
|---|---|---|---|
| `SET_LOADOUT` | `aircraft_ids` | `loadout` | 设置挂载；可用 ID 读取 `loadout_options`，空串或省略卸弹。已升空、升降机上或排队下降的算子不能换弹 |
| `LIFT_TO_DECK` | `aircraft_ids` | — | 舰载算子排队上甲板；机场算子滑行到跑道 |
| `RETURN_TO_HANGAR` | `aircraft_ids` | — | 取消未升空算子的任务或上甲板请求并安排返回机库 |
| `RECOVER_AIR` | `aircraft_ids` | — | 召回空中 CAP／空中掩护；侦察与攻击编队使用无线电召回 |
| `LAUNCH_CAP` | `aircraft_ids` | — | 战斗机在本舰队或本机场上空执行 CAP；远程掩护使用 `LAUNCH_COVER` |
| `LAUNCH_COVER` | `aircraft_ids` | `coord, target_fleet_id` | 掩护指定己方舰队或机场；掩护舰队时跟随其移动，空 hex 或敌方目标会被拒绝 |
| `LAUNCH_RECON` | 新建：`aircraft_ids, heading, sector_width`；加入：`aircraft_ids, task_id` | `lane` | 新建扇面侦察或加入已有侦察组；每舰队最多同时两个侦察组 |
| `LAUNCH_STRIKE` | `aircraft_ids` | `coord, target_fleet_id, task_id, lane` | 新建或加入打击编队；不带目标时建立准备打击 |
| `LAUNCH_ASW` | `aircraft_ids` | — | 非战斗机执行反潜巡逻 |
| `LAUNCH_TRANSFER` | `aircraft_ids` | `coord, target_fleet_id` | 转场到合法己方机场或具备接收条件的航母 |
| `SET_STRIKE_TARGET` | `aircraft_id=任务ID, coord` | `target_fleet_id`；机场编队另填 `task_id` | 设置未离场打击、掩护或转场编队的目标 |
| `SET_STRIKE_DISPERSION` | `aircraft_id=任务ID, disperse` | 机场编队另填 `task_id` | 集中等待全员升空；分批把每回合升空算子拆成独立波次 |
| `PRIORITIZE_AIR_TASK` | `aircraft_id=任务ID` | 机场编队另填 `task_id` | 将任务调整为所在舰队或机场的最高优先级 |
| `SET_AIR_CYCLE` | `aircraft_ids, cycle` | — | 设置 CAP、侦察、空中掩护或反潜巡逻的自动循环 |

`PREPARE_AIR` 与 `ARM_AIR` 已废弃。整备通过 `SET_LOADOUT`、`LIFT_TO_DECK` 或任务命令推进。

攻击编队可以跨同一舰队的母舰并混合攻击机与护航战斗机；已离场编队不能再加入飞机。侦察半径由服务端按机型、挂载和燃料计算，命令不接受自行指定的半径。

CAP、空中掩护、反潜或侦察任务默认开启自动循环。`LAUNCH_*` 不读取 `cycle`；需要改变循环时使用 `SET_AIR_CYCLE`。美军甲板／跑道热加油是否适用，以 `mine.deck_cycle` 和算子状态为准。

通用副油箱挂载 ID 为 `tank`。可用挂载必须读取算子的 `loadout_options`，不要自行拼接旧 ID。`SET_STRIKE_TARGET` 不会自动更换已有挂载；换目标后如需换弹，应显式提交 `SET_LOADOUT` 并计入整备时间。

不带 `coord` 和 `target_fleet_id` 的 `LAUNCH_STRIKE` 可建立准备打击。此类任务 `staged=true`，算子整备后待命，选定目标后才进入提升和放飞流程。已经升空的攻击编队改目标使用 `RETARGET_AIR`。

### 3.6 无线电命令

无线电命令只提交任务 ID，不提交 `aircraft_ids`。每个空中编队每回合最多登记一次通信，无论最终成功或失败都消耗机会。

| 命令 | 必填 | 可选 | 说明 |
|---|---|---|---|
| `RECALL_AIR` | `task_id` | — | CAP、空中掩护、侦察、打击或转场编队返航，并取消自动循环 |
| `RETASK_AIR` | `task_id, task_kind, coord` | `target_fleet_id` | 打击与转场之间改令；`task_kind` 只能是 `attack` 或 `transfer` |
| `RETARGET_AIR` | `task_id, coord` | `target_fleet_id` | 打击或转场编队改目标，保留任务类型 |
| `CLEAR_MOVE` | `task_id` | — | 在结算前撤销该任务已登记的无线电规划 |

CAP 和侦察只能召回，不能在空中改任务或改目标。通信成功率和实际结果在回合结算时确定，应通过 `gq_wait` 和任务状态确认。

### 3.7 常见命令错误

| 报错 | 原因与处理 |
|---|---|
| 不支持的命令类型 | `type` 拼错或没有大写；对照 3.1 |
| 单位不存在或不属于当前玩家 | `unit_id` 应是己方舰船 ID，不是舰队 ID 或敌舰 ID |
| 航空命令至少需要一个航空算子 | 带 `aircraft_ids`，或按命令要求使用单个 `aircraft_id` |
| 航空算子不存在或不属于当前玩家 | 从 `mine.air` 取算子 ID，不要把任务 ID 当算子 ID |
| 要加入的航空任务不存在 | 从 `mine.mission` 取任务 ID，并确认任务仍未离场 |
| 该航空任务不属于当前玩家 | 无线电只能发给本方空中编队 |
| 该编队本回合已经发过无线电 | 每编队每回合一次通信机会，下回合再发 |
| 侦察航向或扇面错误 | 新建 `LAUNCH_RECON` 必须带合法 `heading` 和 `sector_width` |
| 本回合已就绪，操作已锁定 | 等待下一回合；不要重复提交作业命令 |

## 4. 飞机属性查询：`gq_airplanes`

`gq_airplanes` 直接读取服务端当前剧本单位库，不需要加入房间。原始 `gqcli` stdio 同时接受 `gq.airplanes` 方法名。网页 `/airplanes` 展示同一份数据。

| 参数 | 含义 |
|---|---|
| `id` | 定义 ID 或完整 `key`；指定后返回完整挂载表 |
| `model` | 型号或名称模糊搜索，如 `F6F`、`彗星` |
| `faction` | `A` 美军 / `B` 日军 |
| `scenario_id` | 只查该剧本使用的机型 |
| `kind` | `fighter`、`dive_bomber`、`torpedo_bomber`、`recon` 等机种 |
| `loadout` | 只返回支持该挂载的机型及对应配置，如 `tank`、`bomb+tank`、`torpedo` |
| `view` | `brief` 默认摘要；`full` 返回全部命中机型的挂载明细 |

默认返回的每个机型含 `key/id/faction/model/name/kind/kind_label/strength/base_range/air_combat/anti_ship/anti_ground/scenario_ids`。`strength` 是坚固，`base_range` 是机内油基础航程，三个攻击字段是基础值。

`id="f6f"` 或 `view="full"` 时另有 `loadouts`，每项含：

```json
{"id":"bomb+tank","label":"炸弹（副油箱）","range":20,"air_combat":5,"anti_ship":1,"anti_ground":1}
```

这里 `range` 是该挂载下不含备用油的正常总航程，不是作战半径，也不含转场任务加成。挂载属性不含机组熟练度修正；具体母舰或机场的弹药补给限制仍以算子的 `loadout_options` 为准。

同一个 `id` 在不同剧本可能对应不同子型号或数值，目录会保留为不同条目。需要精确定位时使用返回的完整 `key`，或结合 `scenario_id` 查询。

## 5. 规范化状态与聚合事件

`gq_state` 默认返回以下根节点：

| 根节点 | 内容 |
|---|---|
| `game` | 回合、阶段、时钟、目标、比分、命令、潜艇、残骸、无线电、`attention`、`note`、`plan_digest` |
| `map` | 地图元数据；逐格信息按坐标查询 |
| `mine` | `fleet/unit/air/mission/base` 己方实体 map、`counts` 和 `deck_cycle` |
| `enemy` | `fleet/air/base` 公开接触 map |
| `event` | `aircombat` 独立空战与 `airstrike` 空袭聚合事件 |

实体 map 的 key 就是命令和查询使用的 ID。舰队保存 `member_ids/mission_ids`，任务保存 `aircraft_ids/contacts`，飞机保存 `mission_id/carrier_id/base_id`，关联对象不重复嵌套。集合查询默认 `view="brief"`，可用 `view="full"`；单实体查询默认完整。

`mine.fleet` 平铺提供 `heading/wind_direction/wind_relation/wind_relation_label/deck_modifier/stop_penalty/underway/heading_changed/moved`。`deck_modifier` 是最终统一甲板修正，已经包含 `stop_penalty`，不能重复扣减。

主要 section：

| section | `id` 的含义 | 返回 |
|---|---|---|
| `mine.fleet` / `mine.unit` / `mine.air` / `mine.mission` / `mine.base` | 对应己方实体 ID | 实体 map 或单个实体 |
| `enemy.fleet` / `enemy.air` / `enemy.base` | 当前公开接触 ID | 接触 map 或单个接触 |
| `mine.fleet.members` / `mine.fleet.missions` | 所属舰队 ID | 成员舰船／任务 map |
| `mine.mission.aircraft` / `mine.mission.contacts` | 所属任务 ID | 算子／当前跟踪接触引用 map |
| `map.hex` / `map.hex.weather` / `map.hex.wind` | 四位 hex 坐标 | 单格或批量格子 |
| `event.aircombat` / `event.airstrike` | `engagement_id` | 聚合战斗事件 |
| `event.log` | 用 `after_id` 过滤 | 非例行战报，默认最多 50 条 |

其他参数：`ids` 批量指定 key；`expand="members,missions"` 展开舰队，`expand="aircraft,contacts"` 展开任务；`kind/mission_id/carrier_id/base_id/idle/needs_attention` 过滤；`offset/limit` 按稳定 key 排序分页。`refresh=true` 只刷新状态，不改变返回结构。

侦察任务的 `contacts` 是当前跟踪引用，值为 `{kind,relation,observed_turn}`。接触详情到 `enemy` 查询；接触消失后重新发现会使用新公开 ID。`event.log` 保留 `id/turn/sequence/type/text`，例行逐机文本和重复摘要不进入该日志。

独立空中拦截使用 `event.aircombat`；对舰、对地、带弹侦察突袭以及带 CAP 的空袭使用 `event.airstrike`。同一次带 CAP 空袭只生成一个 `airstrike`。事件含 `id/engagement_id/turn/coord`，可含 `mission_id/target_id/summary` 和 `aircombat.occurred`。

双方航空结果位于 `result.mine.aircraft` 与 `result.enemy.aircraft`：

```json
{
  "mine": {"before":30,"destroyed":2,"damaged":1,"disengaged":3,"remaining":28},
  "enemy": {"size_band":"large","destroyed":8}
}
```

`remaining=before-destroyed`；`damaged` 是损伤退出，`disengaged` 是撤退或弹药耗尽等其他退出。本方数量为真实值；敌方只给当前视角的 `size_band/destroyed`，不提供精确剩余数。

空袭的 `ships.targets` 按舰船汇总命中。攻方得到当前玩家视角命中与外部观测状态；守方得到己方真实 `before_strength/after_strength/sunk`。对地空袭的 `base` 给出命中、地面飞机与设施变化。`summary` 是一行当前玩家视角摘要。

`gq_wait` 返回 `changed_paths` 和本次新增事件。例如 `mine.mission.R3`、`mine.air.a1`、`enemy.fleet.fleet_9f4c2a71`、`event.airstrike.ac-42`；按路径拆成 `section+id` 查询即可。其 `event.aircombat/event.airstrike` 只含本次新增聚合事件，`event.log` 只含本次新增非例行战报。
