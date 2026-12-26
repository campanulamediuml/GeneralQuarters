# General Quarters API

本文描述当前服务端实现的 HTTP、WebSocket、命令和快照契约。游戏规则见 `content/docs/rulebook.md`，剧本说明见 `剧本/README.md` 与各剧本 `content/scenarios/<id>/brief.md`；本文不重复战斗公式。规则书与剧本公开说明也可通过 2.5 的只读接口获取。

- 在线速查：`GET /api/docs`
- 完整在线协议文档：`/api-docs`
- 本文档 Markdown：`GET /api/v1/api-docs`
- GQ 工具专用文档：`GET /api/v1/gq-api-docs`；`gq_api` 直接读取该文档，源文件为 `content/docs/gq-api.md`
- 大厅 HTTP 的机器可读定义：`GET /api/v1/openapi.yaml`；WebSocket 契约以本文为准
- 想快速知道“做某件事该发什么”：第 3.1 节操作索引；每个 key 的含义：第 3.2 节；WS 帧对照：第 6 节开头
- 架构与存储设计：`DESIGN.md`

## 1. 通用约定

### 1.1 会话与观战凭证

- 创建房间只初始化空房间，不建立玩家会话。以 `join_token` 和指定阵营加入成功后，服务端通过 HttpOnly Cookie `gq_session` 建立玩家会话。Cookie 路径为 `/`，有效期 30 天，SameSite 为 Lax；生产配置可启用 Secure。
- `room_id` 是房间标识，`player_id` 是玩家标识，`join_token` 是邀请及观战凭证。三者不能互相替代。
- A、B 阵营使用相同的加入接口，各最多一名玩家；创建者不会自动占据席位或成为房主。玩家接口要求会话属于路径中的房间。观战接口不使用玩家 Cookie，而用 `join_token` 认证。
- 邀请 token 共 12 位，请求和响应中可显示为 `XXXX-XXXX-XXXX`；服务端比较时会忽略连字符并统一大小写。

### 1.2 请求与响应

- 请求和成功响应使用 JSON。请求体及 WebSocket 单帧上限均为 1 MiB。
- HTTP API 响应在请求头 `Accept-Encoding` 允许时使用 gzip；WebSocket 通过握手协商 `permessage-deflate`，压缩快照、补丁和 RPC 消息。两种压缩均不改变 JSON 结构，不支持压缩的客户端仍按原格式通信。
- JSON 解码会拒绝未知字段。不要提交 `recon_radius` 等未在命令结构中定义的字段。
- 错误响应为：

```json
{
  "error": "人类可读说明",
  "error_code": "loadout_not_supplied",
  "error_params": {"where": "护航航母「马尼拉湾」", "weapon": "鱼雷"}
}
```

`error` 始终存在；`error_code` 和 `error_params` 仅在带码错误中出现。文案表位于 `content/misc/display.json` 的 `errors` 分组。

### 1.3 坐标、回合与命令 ID

- hex 坐标为 `ABCD`：前两位是行，后两位是列，例如 `0203`。地图行、列从 1 开始。
- `base_turn` 可选；大于 0 时必须等于当前回合，否则返回 409。它不是状态版本号。
- `command_id` 必填，最长 128 字节，在同一玩家的历史命令范围内唯一。
- 网络重试必须复用原来的 `command_id` 和完整请求体。相同 ID、相同命令返回首次回执；相同 ID、不同命令返回 400。
- 战斗阶段的规划命令按“房间、回合、玩家、单位或任务”保存，后写覆盖先写。立即生效命令不属于这套覆盖机制。

### 1.4 房间生命周期

双人房必须有两名玩家才能 ready 和推进回合；单人沙盒由唯一玩家推进。闲置房间连续 12 小时无活动且没有玩家在线时，服务端只释放内存 worker，不删除数据库中的房间、事件、快照或命令回执；后续请求会自动重载。重载竞争期间可能返回 503，重试即可。

闲置回收只释放内存。要彻底清掉一场对局（包括没打完的）使用 `DELETE /api/v1/rooms/{roomID}`，见 2.3。

## 2. HTTP 接口

HTTP 用于大厅创建、加入房间、解析观战 token，以及读取公开的历史回放。进入实时房间后，玩家状态、事件、命令、ready 和观战全部使用 WebSocket；服务端不提供实时房间对局的 HTTP 兼容接口。

| 方法 | 路径 | 认证 | 说明 |
|---|---|---|---|
| GET | `/healthz` | 无 | 返回 `{"status":"ok"}` |
| GET | `/api/docs` | 无 | 在线速查页 |
| GET | `/api/v1/openapi.yaml` | 无 | OpenAPI 3.0 定义 |
| POST | `/api/v1/rooms` | 无 | 创建不含玩家的空房间并返回邀请 token |
| POST | `/api/v1/rooms/join` | 无 | 使用邀请 token 和指定阵营加入并建立玩家会话 |
| GET | `/api/v1/watch/{token}` | token | 解析为 `{"room_id":"..."}`；无效 token 返回 404 |
| GET | `/api/v1/replays?limit=20` | 无 | 返回最近有玩家加入的对局，按最近活动排序；`limit` 为 1–50 |
| GET | `/api/v1/replays/{roomID}/turns/{turn}` | 无 | 返回指定回合的完整观战快照及截至该回合的战报 |
| DELETE | `/api/v1/rooms/{roomID}` | 房间 token 或本场对局的玩家会话 | 永久删除对局及其回放记录，打了一半的对局也能删 |
| GET | `/content/{path}` | 无 | 剧本引用的静态图片等资源 |

`/watch/{token}` 与 `/watch/{roomID}/{token}` 是前端 SPA 路由，不是 JSON API。`/replays` 和 `/replay/{roomID}` 同样是前端回放页面。

### 2.1 创建房间

```http
POST /api/v1/rooms
Content-Type: application/json
```

```json
{
  "scenario_id": "_coral_real",
  "solo": false,
  "bot_opponent": false
}
```

| 字段 | 必填 | 说明 |
|---|---|---|
| `scenario_id` | 否 | `_coral_real`（默认）、`_midway`、`_santa_cruz`、`_marianas_historical`、`_marianas` 或 `_symmetric` |
| `solo` | 否 | `true` 创建只允许一个玩家席位的单人沙盒；默认双人房 |
| `bot_opponent` | 否 | `true` 时玩家加入后由服务端启动另一阵营的 Bot；房间仍按双人 ready 规则推进，不能与 `solo` 同时启用 |

成功返回 201，不设置会话 Cookie，也不返回 `player_id`：

```json
{
  "room_id": "04ca6f34b85a65d2",
  "join_token": "7K4M-9Q2X-6T8P"
}
```

### 2.2 加入房间

```json
{
  "token": "7K4M-9Q2X-6T8P",
  "faction": "B",
  "name": "玩家B"
}
```

`token` 和 `faction` 必填，`faction` 只能是 `A` 或 `B`；`name` 可选。A、B 使用同一流程，允许 B 先加入。成功返回 200，并设置独立会话 Cookie：

```json
{"room_id":"04ca6f34b85a65d2","player_id":"...","faction":"B"}
```

加入响应不返回 `join_token`。token 无效、格式错误或阵营无效时返回 400；阵营已被占用或单人房已有唯一玩家时返回 409。已有玩家断线后可直接使用原会话 Cookie 重连；再次调用 join 时，若原 Cookie、房间和阵营一致，则幂等返回原席位，不新增玩家。新浏览器或其他会话不能只凭房间 token 接管已占用阵营。

### 2.3 历史回放与删除对局

回放列表返回 `room_id / scenario_id / turn / created_at / updated_at / players`。指定回合接口复用观战快照结构，并额外返回：

```json
"replay": {"earliest_turn": 1, "latest_turn": 12}
```

回放只读取 `turns` 表中的历史快照，不建立 WebSocket、不写入实时房间，也不返回 `join_token`。未来的回合和不存在的房间返回 404。快照包含双方完整编成、潜艇与战报，因此这些接口是公开的全知历史视图，不适用于仍需对参与者保密的实时信息。

房间和回放是同一份记录：没打完的对局同样出现在回放列表里，也可以删除。

```http
DELETE /api/v1/rooms/{roomID}
Content-Type: application/json

{"token": "7K4M-9Q2X-6T8P"}
```

| 字段 | 必填 | 说明 |
|---|---|---|
| `token` | 否 | 房间邀请 token，可带连字符。请求带着属于该房间的玩家会话 Cookie 时可以省略，凭会话删除 |

成功返回 200：

```json
{"deleted": true, "room_id": "04ca6f34b85a65d2"}
```

- 没有凭证、凭证不属于这场对局时返回 403；对局不存在或已被删除返回 404。回放列表是公开的，任何客户端都看得到对局，但只有持有房间 token 或本场对局玩家会话的客户端能删除。
- 删除不可恢复：房间、玩家与会话、命令回执、待结算命令、回合快照和战报一并清除，这一局的服务端托管 Bot 随之停止。
- 还在房间里的玩家连接会先收到一帧 `{"type":"room_deleted","error":"..."}`，随后以关闭码 4001 断开；观战连接同样断开。被删除对局的旧玩家会话立即失效。

### 2.4 快照与事件结构

以下结构通过 WebSocket RPC 获取，不是 HTTP 接口。`GET state` 返回第 5 节所述私有快照，`GET events` 返回：

```json
{
  "events": [
    {
      "id": 41,
      "turn": 3,
      "sequence": 2,
      "type": "unit_moved",
      "text": "...",
      "audience": "A",
      "created_at": "2026-01-01T04:00:00Z"
    }
  ]
}
```

数组只包含当前阵营可见的最近 100 条事件，并按事件 ID 升序返回。字段含义及“我方发现敌方／敌方发现我方”的判断方法见 5.3；`audience` 是可见范围，不是行动发起方。

## 2.5 公开文档与飞机属性

只读、无需会话。内容直接读数据目录，改文档后立即生效，不需要重启。

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/v1/rulebook` | 规则书全文：`{"document":"rulebook","markdown":"..."}` |
| GET | `/api/v1/api-docs` | 本文档的 Markdown 全文：`{"document":"api","markdown":"..."}`；供客户端开发者阅读 |
| GET | `/api/v1/gq-api-docs` | GQ 工具专用文档：`{"document":"gq-api","markdown":"..."}` |
| GET | `/api/v1/airplanes` | 飞机基础属性与逐挂载属性：`{"document":"airplanes","airplanes":[...],"count":N,"range_note":"..."}`；网页 `/airplanes` 与 `gq_airplanes` 共用此目录 |
| GET | `/api/v1/scenarios` | 公开剧本列表：`id/name/year/description/max_turns/map_rows/map_cols/has_brief`，按历史时间排序 |
| GET | `/api/v1/scenarios/{id}/brief` | 该剧本公开说明与双方开战前完整编成：`{"id","name","markdown","order_of_battle","note"}`；无说明返回 404，ID 非法返回 400 |

说明文件位置：规则书 `content/docs/rulebook.md`，API 文档 `content/docs/api.md`，剧本 `content/scenarios/<id>/brief.md`。这些接口提供公开文字和剧本初始编成；`order_of_battle` 不含部署坐标、实时位置、损伤或后续战斗变化，实时私有信息仍只通过玩家投影下发。

## 3. 命令 RPC

命令只能通过 WebSocket RPC `POST /api/v1/rooms/ROOM/commands` 提交（帧格式见 6.1；gqcli 对应 `gq_command`），请求体结构为：

```json
{
  "command_id": "01J...",
  "base_turn": 1,
  "type": "SET_MOVE",
  "unit_id": "a-flag",
  "coord": "0203"
}
```

成功只表示命令通过校验并被接受，响应不携带完整状态：

```json
{"accepted":true,"command_id":"01J...","turn":1}
```

`turn` 并非所有命令回执都包含。最新状态通过快照或补丁获取。无线电命令的“已接受”也不等于通信判定成功；结果在回合结算后通过事件和快照体现。

### 3.1 操作索引：想做某件事，发哪条命令

全部 29 条命令只有这一张入口表。"必填 / 可选"是服务端实际校验的结果；每条命令的约束与生效时机见 3.4–3.7。字段含义与取值来源见 3.2。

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

读状态、读战报、ready 和出击预估不是命令，是另外四个 WS RPC，见第 6 节的操作对照表。

### 3.2 字段速查：每个 key 的含义、用在哪、从哪里取

| key | 类型 | 用在哪些命令 | 含义与取值来源 |
|---|---|---|---|
| `type` | string | 全部命令 | 命令类型，必须大写（见 3.1）；未知类型返回 400 |
| `command_id` | string | 全部命令 | 必填，≤128 字节，同一玩家范围内唯一；重试沿用原 ID 和原请求体 |
| `base_turn` | integer | 全部命令、ready | 可选；大于 0 时必须等于当前回合，否则 409 |
| `unit_id` | string | 舰队命令、`DEPLOY_SUB` | 舰船 ID，不是 `fleet_id`。gqcli 取 `mine.unit` 的 key 或 `mine.fleet.members`；原始快照取 `fleets[].members[].id` / `units[].id`。任意一艘成员舰都代表整支舰队。`DEPLOY_SUB` 时取 `game.submarines[].id` |
| `target_unit_id` | string | `MERGE_FLEET` | 目标舰队中任意一艘舰的 ID |
| `coord` | string | 移动、部署、目标、目的地 | `ABCD` hex 坐标（行＋列，如 `0203`）。`SET_MOVE` 须在 `legal_moves` 内（部署阶段为 `deploy_zone`）；`SET_AUTO_NAV` 空串＝取消；侦察／打击／掩护／转场按各自规则校验 |
| `heading` | string | `SET_HEADING`、`LAUNCH_RECON` | `E/SE/SW/W/NW/NE`；舰队朝向或侦察扇面朝向 |
| `engagement` | string | `SET_AUTO_NAV`、`SET_ENGAGEMENT` | `aggressive` 逢敌必战 / `advantage` 优势交战 / `avoid` 避战；省略或空串＝恢复默认 `aggressive` |
| `assignments` | object | `REORGANIZE_HEX` | `{"舰船ID": "fleet_id"}`；必须恰好覆盖该 hex 内全部己方舰船，不能遗漏或多出 |
| `split_ids` | string[] | `SPLIT_FLEET` | 要拆出的舰船 ID；必须都属于 `unit_id` 所在舰队，不能重复 |
| `aircraft_id` | string | `SET_STRIKE_TARGET`、`SET_STRIKE_DISPERSION`、`PRIORITIZE_AIR_TASK`；其他航空命令可代替单个 `aircraft_ids` | 航空算子 ID；编队级命令填任务 ID，且只能填一个 |
| `aircraft_ids` | string[] | 批量航空命令、`SET_LOADOUT`、`SET_AIR_CYCLE` | 1–20 个航空算子 ID，不能重复。gqcli 取 `mine.air` 的 key，可按 `mission_id/carrier_id/base_id/idle` 过滤；原始快照取母舰、任务或机场算子数组 |
| `task_id` | string | 加入任务（`LAUNCH_RECON`、`LAUNCH_STRIKE`）；任务级命令；全部无线电命令 | 任务 ID。gqcli 取 `mine.mission` 的 key；原始快照取 `aviation.tasks[].id` / `ground_tasks[].id`。机场任务以 `af-` 开头，舰载任务以 `air-` 开头。加入已有编队时只接受未离场的侦察组／打击编队 |
| `task_kind` | string | `RETASK_AIR` | 改令目标：`attack` 或 `transfer` |
| `target_fleet_id` | string | `LAUNCH_STRIKE`、`SET_STRIKE_TARGET`、`LAUNCH_TRANSFER`、`RETASK_AIR`、`RETARGET_AIR`、`LAUNCH_COVER`、`strike_preview` | 目标 hex 上同时有机场和舰队时点名要打／要降／要掩护的 `fleet_id`（gqcli 敌方取 `enemy.fleet` 的公开 key，己方取 `mine.fleet` key；原始快照取 `fleets[].fleet_id`）；省略时按机场处理，不会自动改认同格舰队（`LAUNCH_COVER` 省略且格上有己方舰队时绑定 ID 最小的那支） |
| `sector_width` | integer | `LAUNCH_RECON` | `60` 或 `120`；只在新建侦察组时需要，加入已有组时继承原组参数 |
| `lane` | integer | `LAUNCH_RECON`、`LAUNCH_STRIKE` | 新建编队的面板栏位偏好，从 1 起；被占用时服务端挑最小空位，只是偏好不是约束 |
| `loadout` | string | `SET_LOADOUT` | 挂载 ID，只能取算子的 `loadout_options`；空串或省略＝卸弹。不要自行拼写旧挂载 ID |
| `disperse` | boolean | `SET_STRIKE_DISPERSION` | `true` 分批出击；`false` 或省略＝集中出击 |
| `cycle` | boolean | `SET_AIR_CYCLE` | `true` 开启自动循环；`false` 或省略＝关闭。是“设为”不是“取反” |

不要给命令补上表以外的字段（例如 `recon_radius`），JSON 解码会拒绝未知字段并返回 400。

### 3.3 生效时机

| 命令 | 提交时 | 回合结算时 |
|---|---|---|
| 战斗阶段 `SET_MOVE` | 保存规划，不移动舰队 | 执行位移 |
| 部署阶段或单方进场部署中的 `SET_MOVE` | 立即调整部署位置 | 不适用 |
| `CLEAR_MOVE` | 删除对应规划 | 不再执行被删除的规划 |
| 整编、拆分、航向、自动航行、交战设置、潜艇部署 | 立即修改状态 | 不重复执行 |
| 非无线电航空命令 | 立即修改任务或算子状态 | 推进整备、起降、飞行和战斗 |
| 无线电命令 | 保存规划并占用本回合通信机会 | 判定通信并成功时执行 |

玩家 ready 后，除 `SURRENDER` 外的本侧命令均被拒绝，不能用新命令自动取消 ready。

### 3.4 舰队、部署与潜艇命令

| 命令 | 必填 | 可选 | 说明 |
|---|---|---|---|
| `SET_MOVE` | `unit_id, coord` | — | 部署阶段放入合法部署格；战斗阶段规划移动到 `legal_moves` 中的相邻格。本回合已移动或仍在冷却的舰队被拒绝 |
| `CLEAR_MOVE` | `unit_id` | — | 撤销该舰船所在舰队本回合的移动规划 |
| `SET_HEADING` | `unit_id, heading` | — | 设置舰队朝向；每舰队每回合一次，且本回合已移动的舰队不能改（朝向由移动方向决定） |
| `SET_AUTO_NAV` | `unit_id` | `coord, engagement` | 设置自动航行目的地及交战策略；`coord` 空串取消自动航行。目的地须有可通行航线 |
| `SET_ENGAGEMENT` | `unit_id` | `engagement` | 只改交战策略，不改已有目的地；含航母舰队的限制由服务端校验 |
| `MERGE_FLEET` | `unit_id, target_unit_id` | — | 将源舰队并入目标舰船所在舰队；两队须同格且分属不同舰队，合并后仍受舰队规模与护航要求约束 |
| `REORGANIZE_HEX` | `coord, assignments` | — | 重编该 hex 的全部己方舰船；映射不得遗漏或包含其他单位 |
| `SPLIT_FLEET` | `unit_id, split_ids` | — | 将指定舰船拆成新舰队，留在原格；允许混乱舰队拆分，不附加整编移动锁，也不重置移动冷却或停留计时；拆出的分队与留下的主队都必须满足护航要求（每艘航母至少 1 艘护航舰、每 2 艘运输船至少 1 艘护航舰），否则 400 并说明缺多少护航舰 |
| `BEGIN_ENTRY` | — | — | 将本方全部待命舰队及所属舰载机转入单方进场部署；可发生在开局部署或战斗回合 |
| `CONFIRM_ENTRY` | — | — | 确认本次进场位置，退出单方部署并返回当前阶段；战斗中确认后本回合作业仍锁定，只能 ready |
| `SURRENDER` | — | — | 立即结束对局，对方获得战略胜利；`outcome.scores` 保留投降瞬间的当前 VP，不提前发放未完成投送目标的阻止分 |
| `DEPLOY_SUB` | `unit_id, coord` | — | 部署阶段摆放潜艇；`unit_id` 取 `submarines[].id`，预备艇不受玩家控制 |

`MERGE_FLEET` 与 `REORGANIZE_HEX` 在战斗阶段会使相关编队锁定移动 3 回合；混乱舰队不能合并或整编。部署阶段允许整编、合并和拆分，且不附加该锁。

单方进场部署不改变全局 `phase`，也不改变对手的命令或 ready 状态。`entry.deploying == true` 时，本方只能移动、整编、拆分本次进场舰队或提交 `CONFIRM_ENTRY`；未确认前不能 ready。战斗中确认后 `entry.locked == true`，本回合继续禁止所有作业命令，只能 ready 结束回合，下一回合自动解除；开局部署阶段确认不附加这个回合锁。进场开始和确认事件只发给本方，待命与部署中的舰队不会出现在对手视图。确认后返回原回合，舰队按通用侦察和战斗规则参与后续结算。启用 `entry_notice` 的剧本会向对手额外持久化一条 `enemy_entry_reported` 私密事件，只说明进场阵营，不包含坐标、数量或编成；战斗中确认时立即发送，开局部署期间确认时延迟到开战发送。

整编与拆分结果仍须满足剧本的舰队规模和护航要求。`REORGANIZE_HEX` 示例：

```json
{
  "command_id": "01J...",
  "base_turn": 1,
  "type": "REORGANIZE_HEX",
  "coord": "0302",
  "assignments": {
    "a-flag": "a-flag",
    "a-screen": "a-flag"
  }
}
```

### 3.5 航空命令

舰载与机场算子共用同一批航空命令，服务端按算子所属自动分流。gqcli 任务 ID 取 `mine.mission` 的 key；原始快照取 `aviation.tasks[].id` 或 `ground_tasks[].id`，由服务端生成。向已有侦察或打击编队加入飞机时使用 `task_id`。修改整个编队时，将任务 ID 放在 `aircraft_id` 中；机场编队级命令还应把同一个任务 ID 填入 `task_id`，确保服务端按岸基任务分流。客户端不应把任一成员飞机 ID 当作全组 ID 使用。

| 命令 | 必填 | 可选 | 说明 |
|---|---|---|---|
| `SET_LOADOUT` | `aircraft_ids` | `loadout` | 设置挂载；可用 ID 读取算子的 `loadout_options`，空串或省略卸弹。已升空、升降机上或排队下降的算子不能换弹；CAP／掩护／反潜中的算子不能挂武器 |
| `LIFT_TO_DECK` | `aircraft_ids` | — | 舰载算子排队上甲板；机场算子表示滑行到跑道。升降机不可用或算子带伤时被拒绝 |
| `RETURN_TO_HANGAR` | `aircraft_ids` | — | 取消未升空算子的任务或上甲板请求，并安排返回机库；空中算子不能直接撤回 |
| `RECOVER_AIR` | `aircraft_ids` | — | 只接受空中 CAP／空中掩护算子（立即生效，不走无线电判定）：CAP 取消任务并加入所属舰队共享的等待降落队列，下一回合结算时才分配可用航母并实际着舰，成功后才改绑接收舰；空中掩护在远离母舰的掩护点上空，取消任务后按航速逐格飞回母舰舰队再排队着舰，并关闭自动循环。侦察与攻击算子等任务完成或无线电召回 |
| `LAUNCH_CAP` | `aircraft_ids` | — | 战斗机执行 CAP；机场 CAP 只守本机场，远程掩护使用 `LAUNCH_COVER`。舰载 CAP 的母舰须属于同一舰队，同型算子 |
| `LAUNCH_COVER` | `aircraft_ids` | `coord, target_fleet_id` | 战斗机掩护指定己方舰队或己方机场，到位后等同于远程 CAP：参与该处舰队／机场防空与雷达引导前出拦截。掩护舰队时跟着舰队移动（`coord` 只作备用，服务端以 `target_fleet_id` 指向的舰队当前位置为准；省略 `target_fleet_id` 时绑定 `coord` 上 ID 最小的己方舰队，算子 `cover_fleet_id` 记录绑定），舰队全灭才停在原位待命；自动循环重新放飞时继续掩护同一支舰队。**空 hex 或敌方目标会被拒绝**。`coord` 留空时舰载编队先整备等选目标，机场编队默认掩护本机场 |
| `LAUNCH_RECON` | 新建：`aircraft_ids, heading, sector_width`；加入：`aircraft_ids, task_id` | `lane` | 新建扇面侦察；允许同舰队多母舰混编；加入已有组时继承其参数。单座飞机不能搜索；每舰队最多同时两个侦察组 |
| `LAUNCH_STRIKE` | `aircraft_ids` | `coord, target_fleet_id, task_id, lane` | 新建或加入打击编队；不带目标时建立准备打击（见下）。只能由舰载轰炸机与护航战斗机组成，母舰须同舰队 |
| `LAUNCH_ASW` | `aircraft_ids` | — | 非战斗机执行反潜巡逻 |
| `LAUNCH_TRANSFER` | `aircraft_ids` | `coord, target_fleet_id` | 转场到合法己方机场或具备接收条件的航母；舰船水机只能转场到己方水上飞机基地；可先建组再设目的地 |
| `SET_STRIKE_TARGET` | `aircraft_id=任务ID, coord` | `target_fleet_id`；机场编队另填 `task_id` | 设置未离场打击、掩护或转场编队的目标 |
| `SET_STRIKE_DISPERSION` | `aircraft_id=任务ID, disperse` | 机场编队另填 `task_id` | 设置集中或分批出击。集中等待全员升空，分批把每回合升空算子拆成独立波次；只有攻击编队可用 |
| `PRIORITIZE_AIR_TASK` | `aircraft_id=任务ID` | 机场编队另填 `task_id` | 将任务调整为所在舰队（机场编队为所在机场）的最高优先级，同舰队其他任务顺延一位；恰好一个任务 ID |
| `SET_AIR_CYCLE` | `aircraft_ids, cycle` | — | 设置 CAP、侦察、空中掩护或反潜巡逻的自动循环；可跨母舰一次点一批，没有可循环任务的算子在开启时被拒绝 |

`PREPARE_AIR` 与 `ARM_AIR` 已废弃，固定返回 400；整备用 `LIFT_TO_DECK` 或任务命令。

批量任务的主体、机型、作业阶段、母舰或机场限制不完全相同，均由服务端校验：同批算子须同作业阶段、不带伤不检修、尚未属于其他任务；机场算子还须同机场。攻击编队可以跨同一舰队的母舰并混合攻击机与护航战斗机；已离场编队不能再加入飞机。攻击任务栏只列尚未起飞的算子，已升空波次使用自己的任务 ID 在海图操作；集中出击时撤回全部剩余算子会让已升空部分立即离场。各分批波次分别结算 CAP、防空和投弹，所有波次的投弹算子均按相同舰种权重独立选船。侦察半径由服务端按机型和燃料计算，命令不接受 `recon_radius`。

美军 doctrine 下，开着自动循环的 CAP／空中掩护算子着舰后 `deck_cycle=true`：留在甲板上，下一回合 `status="service"`、`deck_service=true` 原地热加油整备，整备完成的当回合直接再次放飞，不经过升降机和机库。停在甲板上的这类算子不超过甲板长度（可以占满整张甲板）；超出的、飞机带伤、玩家关闭循环或当天来不及再飞一轮的，服务端撤回 `deck_cycle`，照常下降回机库。`aviation.deck_cycle` 表示本阵营是否采用这套循环。

航母提升和放飞是不同回合的作业。舰载与机场算子新编入 CAP、空中掩护、反潜或侦察任务时都会自动开启任务循环（`on_cycle=true`），落地后按原参数重新整备再出动；玩家用 `SET_AIR_CYCLE` 关掉后，落地不会自行恢复，只有重新编任务才会。`LAUNCH_*` 命令本身不读 `cycle` 字段。算子的 `deck_arrived=true` 表示刚完成提升或甲板整备，本次结算不能放飞；下一回合由服务端自动处理。返航算子的 `landing_wait=true` 表示刚抵达舰队上空、正在等待降落；实际着舰留到下一次航空推进，此时才按当前昼夜和备用油判定事故。甲板满、正在起飞或刚完成一批下降时，其余飞机继续排队耗油，不提前判着舰事故。下一回合即将入夜时，服务端拒绝新的直接起飞并暂停自动放飞；自动循环若排不下完整出击和回收流程，会留在机库等待。

通用副油箱的挂载 ID 为 `tank`，CAP、护航、侦察和转场共用，不再分别使用 `air+tank`、`recon+tank`、`transfer+tank`。纯副油箱（`tank`）的挂载航程系数为 `×1.5`，副油箱加挂炸弹/鱼雷/深弹（`bomb+tank`、`torpedo+tank`、`depth_charge+tank`）为 `×1.3`；只有 `transfer` 任务额外给予 `×1.5` 转场加成（纯副油箱转场合计 `×2.25`）。客户端应渲染服务端下发的 `loadout_options`，不要自行生成旧挂载 ID。机型是否有炸弹挂架由剧本的 `bomb_capable` 配置决定，再与母舰/机场的弹药限制取交集；战斗机只有 `bomb+tank`，没有重型炸弹 `bomb` 选项，直接提交也会被拒绝。

侦察任务（`LAUNCH_RECON`）默认自动配置 `tank`。美军 doctrine 下，舰载和陆基俯冲轰炸机（`kind="dive_bomber"`）在机库或机场手动选择 `bomb+tank` 后编入侦察任务时，服务端保留手动挂载且按该挂载航程折半计算 `recon_radius` 与 `recon_radius_limit`（不报挂载错配）；开启自动循环时通过 `cycle_loadout` 保持 `bomb+tank` 出击。跟踪敌方舰队至正常续航耗尽返航前、或在正常返航途中（未受损、未被 CAP 击退且未投弹）发现未被其他友军跟踪的落单敌方舰队时，会自动触发一次带弹侦察突袭并瞬间将目标点亮至 4 级情报（跳过前段 CAP 与重防空，依次结算进场轻防空、俯冲投弹、撤离轻防空，随后从可参战 CAP／空中掩护中随机抽取 1 个算子，以双骰劣势进行一轮 1v1 撤离截击（CAP 熟练度仍独立修正命中率，但不改变该劣势档位），产出 `armed_recon_strike` 事件与 `air_combats` 报告；同回合同一格不重复触发）；若中途被敌方 CAP 击退或打伤则不投弹。舰载和岸基侦察机在跟踪目标时都会在回合末接受 CAP 反制，普通扇面搜索不触发；这项攻击只使用基础、天气和 CAP 数量修正（1 格内可作战 CAP 只判定一次：100 − 75 × 0.97^(N−1)，再乘侦察机所在格目视天气，且只拦截已被发现的跟踪机），不吃雷达引导加成。

`cap` 与 `cover` 任务的算子不带弹药升空，默认挂载为 `tank`。带弹算子加入这两类任务时，服务端自动改为 `tank` 并让该算子重新整备 1 回合，同时返回一条 `air_loadout_mismatch` 提示（文案以“CAP/空中掩护不带弹药上天”开头）。对正在执行这两类任务的算子用 `SET_LOADOUT` 挂炸弹或鱼雷会被拒绝。

`LAUNCH_STRIKE` 不带 `coord` 和 `target_fleet_id`、要加入的编队也还没有目标时，建立的是**准备打击**：任务类型仍是 `attack`，但快照里 `staged=true` 且没有 `target_coord`。算子按打击任务自动配弹并照常整备，整备完留在机库；已经在甲板上挂好弹的算子原地待命。准备打击不提升、不放飞，因此不占放飞窗口和甲板起飞容量。用 `SET_STRIKE_TARGET` 选定目标后，编队才在之后的结算里进入升降机、甲板、放飞流程。客户端应把 `staged=true` 的编队显示为“准备打击 / 待选目标”，不要显示成“目标未设置的攻击编队”。

`SET_STRIKE_TARGET` 不会自动更换已有挂载。目标 hex 同时存在机场和舰队时，`target_fleet_id` 用来明确选择舰队；点选机场时必须省略，服务端不会自动改认同格舰队，后续情报跟踪也不会把机场目标切换成舰队。敌方机场可直接选择；己方机场只有在存在敌方滩头物资时才可作为清滩目标。清滩按对地命中判定，每次命中摧毁 1 点敌方物资，不结算己方 CAP、防空及其命中惩罚、设施、驻机损伤或战斗机扫射。转场目标遵循同样的点选规则；舰船水机选择舰队会被拒绝，选择己方水上飞机基地后在抵达时转为机场算子。已经升空的攻击编队改目标应使用 `RETARGET_AIR`，不要用它绕过无线电判定。

前端不得自行推算整备、升降机、跑道、扇面、发现、命中或夜间着舰结果。

### 3.6 无线电命令

无线电命令只提交任务 ID，不提交 `aircraft_ids`。每个空中编队每回合最多登记一次通信，无论最终成功或失败都消耗机会。

| 命令 | 必填 | 可选 | 说明 |
|---|---|---|---|
| `RECALL_AIR` | `task_id` | — | CAP、空中掩护、侦察、打击或转场编队返航，并取消自动循环；CAP／空中掩护只能召回，不能改任务或改目标 |
| `RETASK_AIR` | `task_id, task_kind, coord` | `target_fleet_id` | 打击与转场之间改令并使用新目标；`task_kind` 只能是 `attack` 或 `transfer` |
| `RETARGET_AIR` | `task_id, coord` | `target_fleet_id` | 打击或转场编队改目标，保留任务类型 |
| `CLEAR_MOVE` | `task_id` | — | 在结算前撤销该任务已登记的无线电规划 |

CAP 和侦察只能召回，不能在空中改任务或改目标。通信成功率和实际结果由服务端在回合结算时计算。基础成功率为 100%；美军 1941–1945 年每 hex 衰减依次为 10/8/6/4/2%，日军为 30/25/20/20/20%。编队全部由单座机组成时，美军衰减乘 1.5、日军乘 2；该修正只看座位数，不看战斗机／轰炸机分类。

### 3.7 常见命令错误

| 报错 | 原因与处理 |
|---|---|
| 不支持的命令类型 | `type` 拼错或没有大写；对照 3.1 |
| 单位不存在或不属于当前玩家 | `unit_id` 应是舰船 ID，不是 `fleet_id`，也不能是敌舰 |
| 航空命令至少需要一个航空算子 | 航空命令要带 `aircraft_ids`（或单个 `aircraft_id`） |
| 航空算子不存在或不属于当前玩家 | 算子 ID 取自本方 `aviation`／`ground_aircraft`，不是任务 ID |
| 要加入的航空任务不存在 | `task_id` 不对；机场任务以 `af-` 开头，舰载任务以 `air-` 开头 |
| 该航空任务不属于当前玩家 | 无线电命令只能发给本方空中编队 |
| 该编队本回合已经发过无线电 | 每编队每回合一次通信机会，下回合再发 |
| 侦察航向必须是…／侦察扇面只能选择… | 新建 `LAUNCH_RECON` 必须带 `heading` 和 `sector_width`（60 或 120） |
| 本回合已就绪，操作已锁定（409） | ready 后本侧只接受 `SURRENDER`，等下一回合 |
| `command_id`已被其他命令使用（400） | 同一 ID 配了不同的请求体；网络重试必须复用原 ID 和完全相同的请求体 |

## 4. Ready 与部署

```json
{"base_turn":1,"ready":true}
```

- 所有当前玩家 ready 后同步结算。结算成功时令回执中的 `turn` 为最新回合，双方 ready 自动清零。
- 战斗和部署阶段都只接受 `ready:true`；`ready:false` 返回 400，就绪后不会自动撤销。
- 双方完成部署后，`phase` 从 `deploy` 变为 `battle`，回合仍为 1。该次回执包含 `phase:"battle"`。
- 部署阶段只允许 `SET_MOVE`、`CLEAR_MOVE`、`MERGE_FLEET`、`REORGANIZE_HEX`、`SPLIT_FLEET`、`DEPLOY_SUB`、`BEGIN_ENTRY`、`CONFIRM_ENTRY` 和 `SURRENDER`。未部署完本方潜艇时不能完成部署。
- 单方进场部署期间必须先 `CONFIRM_ENTRY` 才能 ready；对手已经 ready 不妨碍本方开始和确认进场。战斗中确认后本回合只能 ready，不能继续提交作业命令。

回执示例：

```json
{"accepted":true,"phase":"battle","turn":1}
```

## 5. 私有快照

WebSocket `GET state` 的 RPC 响应体与玩家补丁的全量底座使用同一结构。

### 5.1 顶层字段

| 字段 | 内容 |
|---|---|
| `room_id, status, turn, phase, solo` | 房间标识、状态、当前回合、部署/战斗阶段、是否单人房 |
| `scenario, map, objectives, outcome` | 剧本摘要、地图（`rows/cols/cells`；`reef_edges` 是暗礁边列表，每项 `"0203-0204"` 表示这两格之间不可穿越，舰队与潜艇都适用）、胜利目标；对局未结束时 `outcome` 为 null |
| `you, players, join_token` | 当前玩家、房间玩家及在线/ready 状态；双方玩家都获得 `join_token`，可用于邀请和观战 |
| `orders, events` | 仅本玩家本回合的待结算命令；当前阵营可见事件 |
| `units, fleets` | 当前阵营可见舰船及舰队投影；己方包含完整卡面、`legal_moves` 与累计被命中次数 `torpedo_hits` / `bomb_hits` / `shell_hits`（鱼雷、航空炸弹、炮弹含岸炮；观测方视角下双方都保留），炮弹另按口径拆成 `shell_hits_by_caliber`（键为英寸口径字符串如 `"14"`、`"5.5"`，口径不明为 `"unknown"`），敌方按情报等级裁剪、命中计数与口径表清零 |
| `entry, deploy_zone` | 仅己方的待命/进场舰队摘要、单方部署状态，以及开局或进场时可用的部署区 |
| `aviation` | 舰载航空：`carriers` 为母舰设施与算子，`tasks` 为任务编队，`landing_queues` 为按 `fleet_id` 分组的共享等待降落队列 |
| `airfields, ground_air` | 可见机场，以及机场设施、容量和机场算子。机场上的 `coastal` / `coastal_caliber` 为岸炮门数与口径（英寸，按口径映射舰炮档次与射速，30% 基础命中），`coastal_fortified=true` 表示永备掩体岸炮（被岸轰/空袭命中仅 50% 概率摧毁 1 门，界面以橙色标出）；`supplies` 是机场所属方的物资（补给基地存货），`enemy_supplies` 是对方卸在这格上的滩头物资。`max_runways=0` 是没有跑道的空机场：不能起降，`picture` 为空 |
| `ground_aircraft, ground_tasks` | 机场算子的通用航空投影、机场任务编队 |
| `enemy_air` | 本回合实时探测到的敌方空中编队接触：`task_id` 是稳定、无语义的公开接触 ID，不包含 CAP、侦察、攻击或所属舰队等内部任务信息；始终只给规模档位 `size_band`（`small` 1–4 / `medium` 5–8 / `large` 9+），精确 `count` 在迷雾下恒为 0；未与我方 CAP 接敌前 `identified=false`，隐藏 `models`、`pictures`、`kind` 与 `target_coord`；当回合 CAP 接敌后 `identified=true` 并判明机型（`models`/`pictures`），数量仍只到档位。已脱离返航或飞出探测范围的编队不再可见 |
| `air_combats, sub_battles` | 当前阵营投影后的空战报告与潜艇战报。单场空战没有 `winner` 胜负字段。`attacker_count` / `defender_count` 只对己方保留精确数量，敌方数量为 0，并以 `attacker_size_band` / `defender_size_band` 给出 `small`（1–4）/ `medium`（5–8）/ `large`（9+）；无 CAP 时防守方规模档位为空。双方都看到己方真实飞机损失，敌方飞机损失直接显示为本方战果宣称，不再并列声称／核实两套字段。攻击方的 `strike_hits` 与 `target_allocations` 是飞行员申报的总命中和逐舰命中，`ships_hit`、`damage_hits` 与敌方机场精确设施变化不向其开放；防守方的这些字段则是己方真实受创，逐舰命中会移除攻击算子 ID、机型与逐机投弹次数，避免反推敌方精确编队。攻击编队全灭且无跟踪机时 `lost_contact=true`；清滩报告 `supply_strike=true`。防守方不返回真实防空数据（`aa_hits`、机场防空设施损失置 0），`attacker_losses` 是防空／CAP 申报击落。观战视图保留双方精确数量、真实命中与真实损失 |
| `surface_battle_reports` | 最近 20 场水面炮战的结构化报告；同一 hex 当回合的多舰队混战合并为一场，含参战舰队、突袭与先手、按顺序排列的炮击/鱼雷动作、舰船战前/战后状态和汇总。玩家与观战使用不同迷雾投影，详见 5.2 |
| `submarines, wreckages` | `submarines` 为部署阶段本方可部署潜艇或开战后正在追踪的敌方潜艇；`wreckages` 为本方沉船残骸与已被己方侦察确认的敌方海面残骸（含沉没格、舰名与舰种） |
| `fleet_stays, fleet_sessions` | 己方舰队上一回合位置、连续停留计时 |
| `shore_supplies, enemy_shore_supplies` | 己方投送到敌方机场的滩头物资、敌方卸在己方机场上的滩头物资（坐标 → 数量） |
| `base_supplies, enemy_base_supplies, supply_bases` | 己方补给基地存货、敌方补给基地存货（对局中按侦察快照冻结）；`supply_bases` 是剧本给各阵营指定的补给基地坐标 |
| `radio_used, radio_tasks` | 本方已通信任务 ID、当前可通信空中编队及状态 |
| `weather_cells, wind, night, clock` | 天气格、风场与舰队迎风关系、夜间标记、剧本时间线 |
| `losses, scores, score_breakdown, scores_final, scores_note` | 按迷雾裁剪的损失台账与战报累计制战果分（对局中敌方战果 = 飞行员每次报沉／报瘫的累计流水 `ship`/`crippled`，报瘫按机库一半计；核实不实只改情报不扣分，同一艘船可被报沉两次；没报过但经目视／残骸确认的真实战果照常计入；敌机直接通过敌方台账的 `aircraft_total` 显示我方累计击落数，不另发 `claimed_aircraft`；明细不标「未核实」）；终局后敌方台账公开 `aircraft_by_cause`（`air` 空战与防空击落 / `ground` 地面被毁 / `sunk` 随舰损失 / `other` 缺油与事故）及用于复盘对照的 `claimed_aircraft`，己方台账带 `opponent_claimed_aircraft`（敌方战报累计声称击落我方的算子数，仅终局后下发，用于与真实损失对照）、100% 真实 VP 与明细；`ships` 按 CV→CVL→CVE→BB→BC→CA→CL→DD→TRS 排列，同舰种按沉没回合先后，每条带 `turn` 与沉没前累计被命中的 `torpedo_hits` / `bomb_hits` / `shell_hits` 及按口径拆分的 `shell_hits_by_caliber`；`scores_final=true` 表示终局已 100% 确认并揭晓全部真实敌损；**投送分（`kind="supply"`，按单位计分的投送目标）对局中就是实时真实值**，不走战报累计；对局中 `scores_note` 提示「VP根据交战人员汇报和观察员核实汇总」（终局后为空） |
| `display` | 状态枚举和错误的展示文案字典 |

客户端不得假设未返回的敌舰、敌机或潜艇不存在，也不得用其他接口绕过战争迷雾。

### 5.2 常用结构

- `fleets[]` 以 `fleet_id` 为稳定编队标识，`id` 是当前代表舰 ID。成员位于 `members[]`；`count/strength/max_strength` 是服务端汇总值。
- `units[]` 与舰队成员使用舰船 ID。`card.main_gun_count` 与 `card.main_gun_caliber` 是当前主炮门数与口径（英寸），`damage.main_gun_loss` 是累计损毁门数；`card.fire_control_radar` 表示火控雷达（独立于 `card.surface_radar` 对海搜索雷达）。`card.speed_class` 是基础速度档，`effective_speed` 是计入损伤与断油后的当前速度档；`card.move_cycle`、`move_cooldown` 和 `legal_moves` 用于移动展示。
- 舰船燃料是可选机制：`card.fuel_capacity > 0` 时 `fuel` 为当前自身燃料，0 表示断油并按 8 节／极慢结算；容量未配置或为 0 表示不限燃料。油轮以 `card.oil_capacity` 启用可转运库存，`oil` 是当前库存。剧本部署的 `overrides.fuel_capacity` 可为单舰设置燃料上限，`initial_fuel` / `initial_oil` 可表示未整补进场，省略则默认装满，显式 0 表示空；超过对应上限会被拒绝。敌方视图不暴露实时燃料和油轮库存。
- 舰船 `damage.small_fire_turns` 和 `deck_damage_turns` 是跨回合损伤计时。小火禁止整备、升降机、起降、岸轰和卸载；甲板损伤只禁止升降机和起降，机库整备仍可继续。甲板损伤计时结束后，每回合以普通 DCT 判定修复。水面交战事件拆分为 `surprise_rolls`（突袭与鱼雷齐射）与 `initiative_rolls`（炮战先后手）；夜间日军雷击队突袭失败后的 25% 一轮鱼雷反击以 `surprise_failed_torpedo` 战报标记。受创舰撤离使用 `unit_detached`，随行的驱逐舰使用 `unit_escort_detached`，二者进入同一个新的撤离舰队。
- `surface_battle_reports[]` 的 `fleets[]` 记录舰队骰点、目标、阵位压制、混乱变化和 `ships[].before/after`；`actions[]` 按 `sequence` 排列，`phase` 为 `surprise` / `surprise_second` / `failed_surprise_torpedo` / `gunnery`，`kind` 为 `gunnery` / `torpedo`，每项含攻击舰、目标舰、射击数、命中数、命中率和目标状态变化。`initiative_order` 给出舰队出手顺序，`totals` 汇总射击与命中。报告没有 `winner` 字段，前端可按“突袭/雷击 → 先手与炮击 → 战后状态”播放。玩家报告中，己方舰船保留精确 `before/after`，敌方舰队使用当前公开接触 ID、泛化舰队名与舰种名，敌方精确状态及针对敌方的动作状态不返回；`totals.ships_sunk` 在玩家视角表示本方真实沉船数，观战视角表示双方真实沉船总数。`reported_sunk` / `reported_sunk_types` 只保留本方交战报告中的敌舰击沉数；观战报告保留双方完整真实状态和原始摘要。
- `scenario` 包含 `id/name/description`；部分剧本额外包含 `aircraft_loss_vp`（按阵营覆盖单个航空算子损失分值，例如圣克鲁斯日军损机记 0.5 VP）。
- 敌方 `fleets[]` 的 `fleet_id` 是观察方本次连续接触专用的中性随机公开 ID（如 `fleet_9f4c2a71d83b6e105ca8f720`），不包含内部编成或舰队用途；连续观测、持续跟踪以及旧情报尚未归零的衰减期间保持不变，情报归零、接触消失后重新发现会更换且不复用旧 ID。成员位于 `members[]`，以 `observed_tags` 与 `observed_hits` 表示当前可见的外部状态与累计命中；被报告击沉的舰不出现在成员里，`count` 为投影后艘数。gqcli `enemy.fleet` 的 `observed_damage_report` 用中性观测用语汇总这些状态，不暴露内部申报、虚报或核实标记。`contact_level/contact_size/contact_stale_turns/contact_confirmed/contact_bda_pending/contact_observed_turn` 描述情报等级、规模、过时回合、是否经多源/连续复核、是否需要补充侦察更新战损情报（BDA）及上次观测回合。未复核的 1–3 级初报可能存在数量或舰型误差；4 级成员卡面默认脱敏内部生命值与损管（`damage_masked=true`），改用外部目视战损档 `observed_damage`（`intact/light/heavy/crippled`）与肉眼可见状态。虚警接触与真实接触使用同样的中性公开 ID，不提供 `phantom` 或 `is_phantom` 等内部标签。
- 敌方 `airfields[]` 在对局中冻结在 `observed_turn` 侦察快照，遭空袭或岸轰后标 `bda_pending=true`，经补充侦察或近距目视复查后刷新。
- `aviation.carriers[]` 包含机库/甲板占用、作业状态、阻塞原因、升降机和算子。`aviation.landing_queues[].aircraft[]` 包含已经抵达舰队上空但尚未着舰的攻击、侦察和 CAP 等算子；其 `status="recovery"` 且 `returning=true`，等待期间不算入甲板或机库占用。实际着舰后离开队列并改绑 `carrier_id`。`aviation.tasks[]` 与 `ground_tasks[]` 包含任务阶段、完整算子、坐标、目标、优先级和返航预估；侦察任务没有飞机且未启用自动循环时会被删除，不返回 0/0 的空任务。`staged=true` 表示准备打击：还没选目标的打击编队，算子留在机库或甲板待命。算子 `ammo_out=true` 表示战斗机本次出动已打空弹药：本场空战后 `returning=true`，落地整备前不能分配任务（400）。空中的编队另带 `wind_kts`（当前航向上的风分量，节：顺风 +15、侧顺风 +5、侧逆风 −5、逆风 −15，返航按飞回起飞点的方向算）、`wind_label`（顺风/侧顺风/侧逆风/逆风，没有风向的剧本为空）和 `ground_kts`（编队地速 = 最慢成员巡航节速 + 风，0 = 没有飞机在空中），与 `turns_to_target/turns_to_landed` 的估算口径一致。
- `airfields[]` 与 `ground_air[]` 中，普通机场的 `runways` 是按设施生命值计算的可用跑道；`type="seaplane"` 时表示固定的水上起降通道数，不随 `strength` 降低。水上飞机在通道数大于 0 时可正常整备、起降、转场和循环，不触发普通机场的无跑道迫降损伤。
- 算子的 `loadout_options/loadout_label` 由服务端生成，`cycle_loadout` 记录自动循环保留的挂载（如美军带弹侦察的 `bomb+tank`）。`aircraft[].status` 是单个算子的作业状态，`tasks[].phase` 是编队阶段，两者不能混用。
- 侦察任务的逐机几何位于 `recon_sectors[]`；距离参考为 `distance_reference:{origin,max_distance,cells[]}`。`tasks[].retired=true` 表示合并舰队后已撤销的侦察模板：飞机仍会完成本次飞行，但该任务不再占用航空面板栏位。
- `clock` 包含 `day/time/night/service_open/launch_open/service_start/launch_start/recover_by/turn_minutes/night_in_turns`；剧本没有时间线时为 null。
- `wind` 包含盛行风 `wind`、逐格方向 `cells` 和己方舰队关系 `fleets`。方向数字 0–5 依次为 NE/E/SE/SW/W/NW，记录风的来向。
- `score_breakdown` 以得分阵营分组。损失条目的 `faction` 是损失所属方，因此会出现在对方的得分组中。投送条目的 `points` 可随当前滩头物资易手；`penalty_vp` 的初始持有分已包含在 `scores` 中，终局不会重复添加阻止分。
- `outcome` 包含 `winner/level/reason/scores/turn/turn_cap`；`turn_cap` 是布尔值，不是回合上限数字。

具体战斗数值和胜负公式以规则书及服务端结果为准，客户端不应另写一套。

### 5.3 战报与敌我视角：字段含义和常见事件

`events[]` 使用以下原始事件结构。本节描述 WebSocket 私有快照；gqcli 会过滤例行逐机事件并生成规范化聚合事件，见 5.4。

| 字段 | 含义 |
|---|---|
| `id` | 房间内单调递增的事件 ID，用于判断哪些事件是新增的；数组按旧到新排列 |
| `turn` | 事件所属的游戏回合，不是现实时间 |
| `sequence` | 同回合结算顺序；需要严格先后时结合 `id` 阅读 |
| `type` | 稳定的事件类型代码，应优先用它判断语义，不要只凭中文 `text` 猜 |
| `text` | 按接收者视角生成的人类可读摘要；其中的“敌方”是接收事件的这一方的对手 |
| `audience` | **可见范围，不是行动发起方**。`A`／`B` 表示只发给该阵营，`all` 表示双方公开，`spectator` 表示观战真实报告。玩家收到一条 `audience=you.faction` 的事件，既可能是本方行动，也可能是敌方对本方行动后的防守方通知 |
| `created_at` | 服务端写入事件的现实时间；游戏内日期与时刻看 `clock` |

判断敌我时先读 `you.faction`，再按下面的规则解释。不能用 `audience` 推断侦察机或攻击机属于哪一方。

| 事件类型／字段 | 在当前玩家私有视图中的含义 |
|---|---|
| `recon_contact` | **本方侦察机发现了敌方舰队**，或本方侦察获得新的舰队初报；不是敌方发现我方 |
| `recon_tracking` | 本方侦察机正在跟踪敌方舰队，以及本方情报等级是否提升 |
| `recon_step_searched`、`attack_recon_searched` | 本方侦察／攻击编队执行了搜索；搜索本身不代表发现目标 |
| `air_contact` | **本方雷达、侦察机或目视发现了敌方空中编队**；详细接触在 `enemy_air[]` |
| `visual_contact`、`surface_recon`、`contact` | 本方水面舰队或机场发现、接触敌方舰队 |
| `armed_recon_strike` | 本方带弹侦察机对敌方目标发动了突袭 |
| `recon_spotted` | **本方侦察机的位置被敌方发现**；这是本方侦察机暴露，不是本方发现了敌机 |
| `recon_intercepted` | **敌方 CAP 攻击了本方正在跟踪的侦察机**；结果可能是不受影响、撤退、损伤或摧毁 |
| `radar_contact` | 本方雷达截获了敌方来袭空袭编队；接收者是本次空袭的防守方 |
| `contact_stale`、`contact_decayed`、`contact_lost` | 本方对敌方舰队的接触情报正在过时、降级或丢失，不表示敌方情报发生同样变化 |
| `air_strike_resolved` | 一次空袭结算完成；谁是攻击方要结合对应 `air_combats[]` 的 `attacker_faction`，不能用接收事件的阵营判断 |

其他容易混淆的状态字段：

- `fleets[].faction`、`units[].faction`、`airfields[].faction` 是单位所属方；与 `you.faction` 比较才是敌我。敌方舰队的 `contact_level` 是**我方对它的了解程度**，不是敌方对我方的了解程度。
- `enemy_air[]` 只包含我方已经探测到的敌方空中编队；`identified` 表示是否经 CAP 接敌判明机型，`size_band` 是规模档位，迷雾下精确 `count=0`，不表示没有飞机。
- `air_combats[].attacker_faction` 是发动空袭的一方，`defender_faction` 是承受空袭的一方。`attacker_losses` 与 `defender_losses` 分别归属这两方；`detected=true` 表示**防守方提前发现了这次空袭**，不表示攻击方发现了防守方。与 `you.faction` 比较可确定自己的视角：攻击方看到飞行员申报命中，防守方看到本方真实受创；敌方精确算子数恒为 0，应读取对应的 `size_band`，不能把 0 当成没有飞机。
- 舰载 `aviation.tasks[]` 与机场 `ground_tasks[]` 在玩家视图中是本方任务；敌方空中编队应看 `enemy_air[]`，不要把两者混为一谈。
- 事件中没有独立的 `actor_faction` 字段。未列入上表时，应结合 `type`、接收者视角的 `text`、相关实体中的 `faction` 和 `you.faction` 判断；仍不确定时重读本节，不要编造行动归属。gqcli 用户应查 5.4 的规范化事件，不需要使用本节原始结构。

### 5.4 gqcli 规范化状态与聚合事件

gqcli 在本地把 5.1–5.3 的私有快照转换为 LLM 作战视图；不会取得额外敌情。默认 `gq_state` 返回：

| 根节点 | 内容 |
|---|---|
| `game` | 回合、阶段、时钟、目标、比分、命令、潜艇、残骸、无线电、`attention`、`note`、`plan_digest` |
| `map` | 地图元数据；逐格信息必须按坐标查询 |
| `mine` | `fleet/unit/air/mission/base` 己方实体 map、`counts` 和 `deck_cycle` |
| `enemy` | `fleet/air/base` 公开接触 map |
| `event` | `aircombat` 独立空战与 `airstrike` 空袭聚合事件 |

实体 map 的 key 就是查询 ID。舰队保存 `member_ids/mission_ids`，任务保存 `aircraft_ids/contacts`，飞机保存 `mission_id/carrier_id/base_id`，关联对象不重复嵌套。默认根简报不展开全部舰船和飞机；集合查询默认 `view="brief"`，可用 `view="full"`，单实体查询默认完整。

`mine.fleet` 平铺提供 `heading/wind_direction/wind_relation/wind_relation_label/deck_modifier/stop_penalty/underway/heading_changed/moved`。`deck_modifier` 是舰队统一的最终甲板修正，已经包含 `stop_penalty`；`heading_changed` 表示本回合是否已调向。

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

其他参数：`ids` 批量指定 key；`expand="members,missions"` 展开舰队，`expand="aircraft,contacts"` 展开任务；`kind/mission_id/carrier_id/base_id/idle/needs_attention` 过滤；`offset/limit` 按稳定 key 排序分页。`refresh=true` 只刷新本地快照，不改变返回结构。

侦察任务的 `contacts` 是当前跟踪引用，值为 `{kind,relation,observed_turn}`。接触详情到 `enemy` 查询；接触消失、重新发现后使用新公开 ID，不合并旧身份。`event.log` 保留 `id/turn/sequence/type/text`，删除私有视图已无意义的 `audience/created_at`；逐机命中、逐机投弹、抛挂载、常规降落、循环重启、重复空战／空袭摘要不进入该日志。

独立空中拦截使用 `event.aircombat`；对舰、对地、带弹侦察突袭以及带 CAP 的空袭使用 `event.airstrike`。同一次带 CAP 空袭只生成一个 `airstrike`，避免空战与投弹各报一次总损失。事件含 `id/engagement_id/turn/coord`，可含 `mission_id/target_id/summary` 和 `aircombat.occurred`。

双方航空结果位于 `result.mine.aircraft` 与 `result.enemy.aircraft`：

```json
{
  "mine": {"before":30,"destroyed":2,"damaged":1,"disengaged":3,"remaining":28},
  "enemy": {"size_band":"large","destroyed":8}
}
```

`remaining=before-destroyed`；`damaged` 是损伤退出，`disengaged` 是撤退或弹药耗尽等其他退出。本方数量为真实值；敌方只给当前视角的 `size_band/destroyed`，不提供精确剩余数。原始报告新增 `attacker_damaged/defender_damaged` 与 `attacker_withdrawn/defender_withdrawn`，供本方聚合使用，敌方损伤与退出数仍按迷雾清零。

空袭的 `ships.targets` 按舰船而非攻击算子汇总命中。攻方得到玩家视角命中与外部观测状态；守方得到己方真实 `before_strength/after_strength/sunk`。对地空袭的 `base` 给出命中、地面飞机与设施变化；攻方不会得到被迷雾屏蔽的精确设施真值。`summary` 最多是一行玩家视角摘要，不再是逐机文本列表。

`gq_wait` 返回 `changed_paths`，例如 `mine.mission.R3`、`mine.air.a1`、`enemy.fleet.fleet_9f4c2a71`、`event.airstrike.ac-42`；按路径拆成 `section+id` 查询即可。其 `event.aircombat/event.airstrike` 只含本次新增聚合事件，`event.log` 只含本次新增非例行战报。

## 6. WebSocket RPC

路径：`GET /ws`。升级时校验同源；没有 `Origin` 的非浏览器客户端可直接连接。所有 RPC 和推送均为文本帧。

进房后的每一次操作都对应下表中的一个 WS 帧；没有例外，也没有 HTTP 降级路径。命令 `type` 与字段见第 3 节。

| 想做的事 | 发送帧 | 回复 / 推送 | 详见 |
|---|---|---|---|
| 连接后建立补丁底座 | `rpc_request` `GET /api/v1/rooms/{room}/state` | `rpc_response` 200，`body` 为第 5 节私有快照 | 6.1 |
| 读取最近 100 条可见战报 | `rpc_request` `GET /api/v1/rooms/{room}/events` | `rpc_response` 200，`body.events[]` | 2.4 |
| 移动、整编、航空、无线电等全部命令 | `rpc_request` `POST /api/v1/rooms/{room}/commands`，`body` 为第 3 节命令 | `rpc_response` 200 `{"accepted":true,...}`；状态变化随后以 `state.patch` 推送 | 3、6.1 |
| 完成部署 / 结束回合 | `rpc_request` `POST /api/v1/rooms/{room}/ready`，`body {"base_turn":N,"ready":true}` | `rpc_response` 200 `{"accepted":true,"phase":...,"turn":...}`；双方 ready 后服务端结算并推送新回合补丁 | 4 |
| 出击前只读预估 | `rpc_request` `POST /api/v1/rooms/{room}/strike_preview` | `rpc_response` 200，时间表；不合法 409 | 6.1 |
| 接收状态变化 | 无需发送 | 服务端主动推 `{"type":"state","patch":{...}}` | 7 |
| 观战 | 连接 `GET /ws?mode=spectator` 后发 `{"type":"subscribe","room_id":...,"token":...}` | 首帧 `snapshot.view`，之后 `snapshot.patch` | 6.2 |
| 对局被删除 | 无需发送 | `{"type":"room_deleted","error":"..."}`，随后关闭码 4001 | 6.3 |

使用 gqcli／DSH 插件的客户端不直接拼这些帧，工具与帧的对应关系见 6.4。

### 6.1 玩家连接

玩家使用 `gq_session` Cookie 连接。可选查询参数 `room_id` 仅用于校验会话与房间是否一致，不匹配返回 403。

连接后先请求全量快照；服务端不会替玩家连接自动建立补丁底座：

```json
{
  "type": "rpc_request",
  "id": "req-17",
  "method": "GET",
  "path": "/api/v1/rooms/ROOM/state"
}
```

命令请求示例：

```json
{
  "type": "rpc_request",
  "id": "req-18",
  "method": "POST",
  "path": "/api/v1/rooms/ROOM/commands",
  "body": {
    "command_id": "01J...",
    "base_turn": 1,
    "type": "SET_MOVE",
    "unit_id": "a-flag",
    "coord": "0203"
  }
}
```

应答复用请求 `id`，`status` 使用对应 HTTP 状态码：

```json
{"type":"rpc_response","id":"req-18","status":200,"body":{"accepted":true,"command_id":"01J...","turn":1}}
```

RPC 限制：

- `id` 非空且不超过 128 字节，`path` 不超过 512 字节，不能带 query 或 fragment。
- `method` 只能是 GET 或 POST。
- 只允许当前房间的 `GET state`、`GET events`、`POST commands`、`POST ready`、`POST strike_preview`。
- 请求体规则、幂等、错误码与 HTTP 一致。
- 会话失效时，首个 RPC 会收到 401 响应，随后连接关闭；客户端应返回大厅重新加入。

**打击预估 `POST strike_preview`**（只读）：估一支打击编队“如果现在去打这个目标”的时间表，供客户端在下发目标之前弹窗确认。它不修改任何状态、不落库、不推送，目标不合法时返回 409，错误与 `SET_STRIKE_TARGET` 相同。

```json
{
  "type": "rpc_request",
  "id": "req-19",
  "method": "POST",
  "path": "/api/v1/rooms/ROOM/strike_preview",
  "body": { "task_id": "air-...", "coord": "1611", "target_fleet_id": "B2" }
}
```

`task_id` 与 `aircraft_ids` 二选一：前者估已有编队改打这个目标，后者估一批还没编队的算子（1–20 个）。`target_fleet_id` 可省略，含义同 `SET_STRIKE_TARGET`。响应：

```json
{
  "task_id": "air-...",
  "coord": "1611",
  "target_fleet_id": "B2",
  "turns_to_target": 3,
  "turns_to_landed": 8,
  "eta_target": "14:20",
  "eta_landed": "16:00",
  "lands_at_night": false,
  "turns_to_dark": 23,
  "night_safe": true
}
```

字段含义与任务卡上的 `turns_to_target/eta_target/eta_landed/lands_at_night` 一致；点名舰队时 `coord` 是情报上的最新位置。水上飞机基地的水上飞机返回基地不判夜间摔毁，其 `night_safe` 恒为 true；`lands_at_night` 仍只表示预计落地时刻处于夜间，不表示有夜间回收风险。这是回合尺度的粗略预估，随之后的操作和情报变化可能不准；确认出击仍需另行提交 `SET_STRIKE_TARGET`（空中编队用 `RETARGET_AIR`）。

### 6.2 观战连接

使用 `GET /ws?mode=spectator`。无 Cookie 连接也按观战流程处理。连接后 10 秒内第一条消息必须是：

```json
{"type":"subscribe","room_id":"ROOM","token":"XXXX-XXXX-XXXX"}
```

订阅失败返回 `{"type":"error","error":"..."}` 并关闭连接。成功后首帧为全量，之后为补丁：

```json
{"type":"snapshot","view":{}}
{"type":"snapshot","patch":{}}
```

观战视图合并双方合法视图，并标记 `spectator:true`。它不包含玩家私有 `orders` 或 `join_token`。持有观战 token 的只读视图额外包含 `submarines`，展示双方全部潜艇及实时位置；这不会改变玩家快照的隐蔽规则。观战连接不使用 RPC。

### 6.3 心跳、重连与队列

- 服务端每 30 秒发送 WebSocket ping；90 秒未收到 pong 会断开。
- 每条连接的发送队列为 32 帧；客户端读取过慢导致队列满时，服务端主动断开。
- 玩家重连后必须重新 `GET state`，以新快照作为补丁底座。不要在房间中轮询 HTTP 状态。
- 对局被删除时，服务端先发一帧 `{"type":"room_deleted","error":"..."}`，再以关闭码 4001（原因“对局已被删除”）关闭连接。客户端收到后应停止重连并退出房间，重连只会得到 401。

### 6.4 gqcli / DSH 插件工具对照

gqcli 是常驻进程，通过 stdio JSON Lines 收发请求；DSH 插件把每个方法包装成一个同名工具。插件自动补 `connection_id`，CLI 自动填 `base_turn`、生成并持久化 `command_id`、在本地合并补丁。模型只需要调用工具，不需要自己处理 Cookie、WS 帧和补丁。

| 工具 | 实际发出的请求 | 模型要填的 key | 详见 |
|---|---|---|---|
| `gq_connect` | `GET /healthz`（只检查连通） | `server`，可选 `connection_id` | 插件 README |
| `gq_create` | `POST /api/v1/rooms` | 可选 `scenario_id, solo, bot_opponent` | 2.1 |
| `gq_join` | `POST /api/v1/rooms/join`，保存 Cookie 后连 `GET /ws` 并取全量 | `token, faction`，可选 `name, new_game` | 2.2 |
| `gq_state` | 读本地规范化视图；`refresh=true` 时重新 `GET state` | 可选 `section, id, ids, view, expand, kind, mission_id, carrier_id, base_id, idle, needs_attention, after_id, offset, limit, refresh` | 5.4 |
| `gq_command` | `POST .../commands` | `type` ＋ 第 3 节对应命令的字段 | 3 |
| `gq_preview_strike` | `POST .../strike_preview` | `coord` ＋ `task_id` 或 `aircraft_ids`，可选 `target_fleet_id` | 6.1 |
| `gq_ready` | `POST .../ready`（固定 `ready:true`） | 可选 `ready` | 4 |
| `gq_wait` | 不发请求，等待 `state.patch`，返回 `changed_paths` 与聚合事件 | 可选 `timeout_ms` | 5.4、7 |
| `gq_api` | `GET /api/v1/gq-api-docs` | 可选 `command`（某条命令的字段说明）或 `section`（某节全文）；都不填返回操作索引与章节目录 | `gq-api.md` |
| `gq_rulebook` | `GET /api/v1/rulebook` | 可选 `section` | 2.5 |
| `gq_scenario` | `GET /api/v1/scenarios` 或 `.../{id}/brief` | 可选 `scenario_id` | 2.5 |
| `gq_airplanes` / `gq.airplanes` | `GET /api/v1/airplanes` | 可选 `id/model/faction/scenario_id/kind/loadout/view` | GQ 工具文档第 4 节 |
| `gq_readme` / `gq_playbook` | 不发请求（插件内置文档） | 无 | 插件 README |

`gq_state` 的 section 与实体结构见 5.4；旧 `summary/fleets/units/aviation/contacts/air_combats` 直查已移除。原始私有快照只作为本地规范化输入，不直接暴露给 LLM。

## 7. 状态补丁

玩家收到：

```json
{"type":"state","patch":{}}
```

补丁是同一客户端上一份投影与新投影的差异，不是按命令类型预定义的消息。没有变化时不推帧。

### 7.1 合并规则

1. 普通对象逐键递归合并，未出现的键保持原值。
2. 标量、普通数组以及不能安全增量表达的实体数组整块替换。
3. 实体数组的增量形式为：

```json
{
  "upsert": [{"fleet_id":"TF17","coord":"0203"}],
  "remove": ["TF44"]
}
```

实体主键依次取第一个非空字段：`id`、`unit_id`、`task_id`、`carrier_id`、`fleet_id`、`coord`。`upsert` 只含变化属性，必须合并进原实体，不能直接替换原对象。

4. 字符串键 map 的增删形式为：

```json
{"set":{"A":12.5},"remove":["B"]}
```

5. `null` 是真实业务值，不表示删除键。`0`、`false`、空字符串和空数组同样要照常覆盖。个别按所有权或可选性定义的字段可能不出现在全量快照中。
6. 实体数组只有在原顺序可保持且新元素追加到尾部时才使用增量；其他情况会重发整个数组。事件数组按旧到新排序，便于追加。

如果本地底座缺失、合并失败或曾跳过帧，应断开并重连，再获取全量快照。不能继续把后续补丁应用到可疑底座上。

## 8. 常见状态码

以下状态码用于大厅 HTTP 响应和 WebSocket `rpc_response.status`。旧房间 HTTP 路径一律返回 404，不应再用于重试或降级。

| 状态码 | 含义 |
|---|---|
| 200 | 请求或命令成功；也可能是幂等命令的首次回执 |
| 201 | 房间创建成功 |
| 400 | JSON、未知字段、参数、命令合法性或业务条件不满足 |
| 401 | 玩家 Cookie 缺失或会话失效 |
| 403 | 会话不属于该房间、RPC 路径不允许、观战 token 不正确、删除对局时缺少凭证或房间 token 不匹配 |
| 404 | 房间、玩家、接口或观战 token 不存在 |
| 409 | 阵营席位已占用、单人房已满、`base_turn` 与当前回合不一致、ready 后操作被锁、持久化结算冲突 |
| 500 | 状态读取、编码、结算或数据库内部错误 |
| 503 | 闲置房间正在重载；通常可直接重试 |
