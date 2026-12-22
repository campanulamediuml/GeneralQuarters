# General Quarters

二战太平洋海空战双盲回合制战棋：Go 权威服务端（实时结算、SQLite 持久化、WebSocket 增量同步）+ Vue 3 海图前端，支持真人双人对战、内置脚本 Bot 单人/对抗、全知观战与逐回合回放，以及通过常驻 CLI / DSH 插件让大语言模型在严格战争迷雾下参与对战。

---

## 1. 游戏介绍

General Quarters 模拟 1942–1944 年太平洋战场上的航母机动部队与水面舰队战役。对局采用**双盲同步回合制**——双方在同一张六边形海图上各自下达舰队机动、潜艇伏击与航空作业指令，双方就绪（ready）后由服务端统一推进 20 分钟战局，并只向各自推送本阵营可见的私有视图与战报。

核心特性：

- **严格战争迷雾**：敌方舰队与机场按情报等级（1–4 级）分层显露位置误差、规模与编成；服务端按阵营独立投影快照与补丁，客户端无法窥探未发现目标。
- **完整航母作业链路**：从机库选挂弹药、整备、升降机提升、迎风甲板容量、放飞回收、等待降落队列到美军甲板热加油循环，还原航母放飞节拍与夜间回收风险。
- **多兵种协同战场**：扇面航空侦察、CAP 拦截与雷达引导前出、多波次舰载/陆基空袭、突袭鱼雷与先手轮流炮战、潜艇伏击与反潜巡逻、岸轰与滩头/补给基地物资投送。
- **灵活对战与复盘**：支持网页双人房、网页一键单人对抗内置脚本 Bot、独立观战链接（`/watch/:token`）、公开逐回合回放（`/replays`）；外部程序可使用 WebSocket RPC，LLM 通过常驻 CLI 与 DSH 工具接入。

---

## 2. 规则介绍

完整判定表与边界条件见 [规则书.md](content/docs/rulebook.md)，界面操作说明见 [操作指引.md](操作指引.md)，规则到代码的对应见 [实现注记.md](实现注记.md)（网页端均可在 `/rules`、`/guide` 在线阅读）。以下为核心骨架：

- **尺度与环境**：每格 25 海里、每回合 20 分钟（每天 72 回合）；含昼夜时间窗（整备/起飞/入夜回收）、每 3 回合漂移的动态云层天气（晴/多云/降雨/风暴）以及影响航母甲板容量的动态风场。
- **侦察与情报**：
  - 舰载机与陆基机按 60°/120° 扇面逐圈搜索，发现后转为持续跟踪，每回合最高提升 1 级情报（1 级未知规模带误差 → 4 级编成与实时位置已知），脱离接触后按回合衰减。
  - **美军带弹侦察**：美军舰载与陆基俯冲轰炸机（SB2U、SBD、SB2C 等）可手动挂「炸弹（副油箱）」执行侦察，跟踪目标至正常续航耗尽返航前自动发动一次俯冲突袭（跳过前段 CAP 与重防空，依次结算进场轻防空、投弹、撤离轻防空；随后随机 1 个 CAP 算子以双骰劣势进行一轮 1v1 追击）。
  - 空中编队可通过无线电召回、改目标或改令（受距离与阵营通信衰减限制）；对空/对海搜索雷达与火控雷达分立生效。
- **航母作业与挂载**：
  - 通用副油箱（`tank`）由 CAP、护航、侦察与转场共用：纯副油箱航程 `×1.5`，副油箱加挂炸弹/鱼雷/深弹 `×1.3`，转场任务额外 `×1.5`（纯副油箱转场合计 `×2.25`），重型炸弹 `×0.7` 但对舰/对地攻击值 `+1`。
  - 支持先建**准备打击**（`staged=true`，机库/甲板挂弹待命不占起飞窗口），再用只读**出击预估**确认抵达与夜间着舰风险后下达目标。
  - 美军舰载 CAP / 空中掩护 / 侦察开启自动循环时采用甲板热加油；美军普通机场的陆基侦察循环也可在跑道原地整备（回收后不回机库，整备完再次升空）。日军与水上飞机不使用这套快速循环。
- **空战与水面炮战**：
  - 空袭依次结算：雷达预警与 CAP 拦截 → 舰队重型防空 → 按目标舰分队的进场轻防空、水平/俯冲/鱼雷波次投弹、延迟沉没与撤离轻防空 → 撤离阶段 CAP 截击。
  - 水面同格接敌拆分为两阶段：先判**突袭与鱼雷齐射**，再按各舰队独立投 `1d6`（含日军夜战、搜索雷达、火控雷达与混乱修正）决定**炮战先后手**；夜间突袭失败的日军雷击队另有 25% 概率抢先齐射一轮鱼雷。舰队内各舰按 `主炮门数 × 舰种射速补偿` 交错轮流开火，命中后按装甲档差判 1 次直伤，再按 `主炮口径 / 5` 结算多次 DCT 严重伤害池（小船打大船存在洗甲板上限）。
  - 起火燃烧每回合投两颗 DCT：全过扑灭，全不过继续燃烧且生命值 `-1`；混乱为纯粹时长惩罚（先手固定 `-1`、命中统一 `×0.75`）。受创舰强制撤离时带一艘可用驱逐舰护航；航母在飞行甲板摧毁或失去动力时撤离。
- **潜艇、岸轰与胜负**：
  - 潜艇含开局可部署潜艇与随机巡逻潜艇，遭遇时双方掷骰比点消费战术效果；岸轰与空袭按剩余点数加权破坏机场跑道、岸炮、轻重防空与敌方滩头/补给基地物资（防空可清零，机场生命最低降至 `-5`）。
  - 到达回合上限（或一方全军覆没）后按双方 VP（击沉/瘫痪航母、击沉水面舰、击落航空算子及剧本投送/基地增援分）比值结算平局、战术胜利或战略胜利。

---

## 3. 剧本介绍

内置 6 套正式剧本（按历史时间排序，另附 1943 架空对称图），创建房间时以 `scenario_id` 指定；各剧本完整简报、编成、基地与特殊规则见 [剧本附录](剧本/README.md)（网页端在 `/scenarios/<id>` 可读）：

| `scenario_id` | 剧本 | 地图与回合上限 | 战役看点与目标 | 详细简报 |
|---|---|---:|---|---|
| `_coral_real` | 珊瑚海 · 1942 年 5 月（默认） | 64×52 · 360 回合 | 早期航母小编队遭遇战；日军需向莫尔兹比港投送并保有 20 点滩头物资 | [珊瑚海.md](content/scenarios/_coral_real/brief.md) |
| `_midway` | 中途岛 · 1942 年 6 月 | 80×40 · 216 回合 | 美军 TF16/TF17 单方随时进场伏击；美军初始 1 VP，日军登陆中途岛达 20 点扣美 1 分并奖 40 VP | [中途岛.md](content/scenarios/_midway/brief.md) |
| `_santa_cruz` | 圣克鲁斯 · 1942 年 10 月 | 63×77 · 360 回合 | 瓜岛补给线争夺：美军增援亨德森机场、日军增援塔萨法隆加（0 跑道基地）各按存货实时 1 VP；日军每损 1 航空算子美军得 0.5 VP | [圣克鲁斯.md](content/scenarios/_santa_cruz/brief.md) |
| `_marianas_historical` | 马里亚纳 · 1944 年 6 月（历史编成） | 89×60 · 360 回合 | TF58 对阵小泽机动部队，大编队空战与三岛（塞班/天宁/关岛各 40 点）两栖登陆 | [马里亚纳历史.md](content/scenarios/_marianas_historical/brief.md) |
| `_marianas` | 马里亚纳 · 1944 年 6 月（架空） | 89×60 · 360 回合 | 扩编海空决战（舰队上限 45 艘，日军含四支航母群 17 航母与栗田 10 战列舰），三岛各 40 点登陆争夺 | [马里亚纳.md](content/scenarios/_marianas/brief.md) |
| `_symmetric` | 对称海域 · 1943 年（架空） | 40×40 · 361 回合 | 中央对称海图，日军左上（8 艘舰队航母 + 8 艘战列舰／战巡 + 20 重巡 + 26 驱逐舰）对美军右下（6 艘舰队航母 + 4 艘战列舰 + 6 重巡 12 轻巡 20 驱逐舰），各 3 座水机基地，地图中央两个只能己方投送的滩头，无陆基航空兵 | [对称海域.md](content/scenarios/_symmetric/brief.md) |

剧本、单位卡与地图数据分别位于 `content/scenarios/`、`content/units/`、`content/maps/`。

机型分两层：`content/units/aircraft_defaults.json` 是各剧本共用的默认机型库（F4F、F6F 等基础航程、对空、坚固都在这里调）；剧本自己的 `units/<剧本>.json` 的 `aircraft` 列表是它的机型名册，每条至少写 `id` 与 `faction` 作为引用，需要和默认值不同的字段再单独写（例如中途岛的舰载战斗机只覆盖 `name`/`model`，数值沿用默认的 F4F）。载入时先取默认值、再用剧本条目逐字段覆盖；默认库里没有的机型仍由剧本完整定义。改这两个文件里的任何数值，新开的房间立即按新参数载入，进行中的对局不受影响，也不用重启服务端。

---

## 4. 对战接入

所有实时房间交互均通过 **大厅 HTTP + 房间 WebSocket RPC** 完成：创建房间只生成空房与 `join_token`，A/B 双方使用同一加入接口凭 token 和阵营建立各自独立的 `gq_session` Cookie，进入房间后全程通过 `GET /ws` 通信（不支持旧房间 HTTP 降级接口）。

完整协议见 [content/docs/api.md](content/docs/api.md)，服务启动后也可访问：

- `GET /api/docs`：在线 API 速查页
- `/api-docs`：完整在线协议文档
- `GET /api/v1/api-docs`：完整协议 Markdown；`gq_api` 只提取游戏命令与规范化状态，过滤 WS/HTTP/Cookie/补丁细节后提供给模型
- `GET /api/v1/openapi.yaml`：大厅 HTTP OpenAPI 3.0 定义

### 4.1 网页双人、单人 Bot 与观战回放

- **双人对战**：首页创建房间获得 12 位 `join_token`，双方分别以 A / B 阵营加入。
- **单人对战 Bot**：首页勾选「单人对战」（等价于 `POST /api/v1/rooms` 传 `bot_opponent: true`），玩家加入后服务端自动托管另一阵营的内置脚本 Bot；支持珊瑚海、中途岛、圣克鲁斯、马里亚纳与对称海域剧本；对称海域双方分别使用独立的 `symmetric_japan` 与 `symmetric_us` 策略。
- **观战与回放**：观战链接 `/watch/{token}` 通过 `GET /api/v1/watch/{token}` 解析房间并连接 `/ws?mode=spectator` 订阅双方全知视图（含双方潜艇）；`/replays` 与 `/replay/{roomID}` 提供公开历史回放。

### 4.2 常驻 CLI（`gqcli`）

`cmd/gqcli` 是面向脚本与 LLM 包装器的常驻 stdio JSON Lines 客户端：维护 `gq_session`、自动重连、本地合并 `state.patch` 增量补丁（失败时自动回退全量刷新）、收到 `room_deleted` 时停止重连，并提供按 section/实体查询的摘要视图（始终剥离 `join_token`）。

```bash
mkdir -p .gq/bin
go build -o .gq/bin/gqcli ./cmd/gqcli

# 每行一条 JSON 请求，stdout 只输出 JSON 响应，日志写到 stderr
printf '%s\n' '{"id":"1","method":"gq_state","params":{}}' | \
  .gq/bin/gqcli -server http://127.0.0.1:8100 -state-dir .gq/dsh/player-a
```

支持方法：`gq_create`（支持 `scenario_id`、`solo`、`bot_opponent`）、`gq_join`、`gq_state`、`gq_command`、`gq_preview_strike`、`gq_ready`、`gq_wait`、`gq_note_read`、`gq_note_write`、`gq_api`、`gq_rulebook`、`gq_scenario`、`gq_cancel`。断线恢复必须复用原 `-state-dir`，不要重复 `gq_join`。

`gq_rulebook` 按章节读服务端规则书（默认只返回目录），`gq_scenario` 读剧本公开说明（不带参数时读本局剧本，未进房时列出公开剧本）。

默认返回 `game/map/mine/enemy/event` 规范化简报：实体按 ID 存入 map，舰队、任务、算子和公开接触通过 ID 引用。`game.attention` 提供每回合提醒，`game.plan_digest` 提供跨会话计划摘要；`mine.fleet/mission` 查看力量与任务，`enemy` 查看有限敌情。地图 hex、舰船成员、任务算子等通过 `section+id` 细查。`gq_wait` 返回实体级 `changed_paths` 和聚合事件；空战与空袭只给前后数量、损伤和剩余状态，不转发逐机命中与投弹文本。

### 4.3 DSH 双模型对战插件

插件位于 [`tools/dsh-generalquarters`](tools/dsh-generalquarters)（详细说明见 [tools/dsh-generalquarters/README.md](tools/dsh-generalquarters/README.md)），为两个独立工作区的 DeepSeek Harness（DSH）session 注册 15 个受约束工具：`gq_connect`、`gq_create`、`gq_join`、`gq_state`、`gq_command`、`gq_preview_strike`、`gq_ready`、`gq_wait`，结构化笔记 `gq_note_read`、`gq_note_write`，无需连接即可读取文档的 `gq_readme`、`gq_playbook`、`gq_api`，以及读取服务端规则书与剧本公开说明的 `gq_rulebook`、`gq_scenario`。

```bash
go build -o .gq/bin/gqcli ./cmd/gqcli
export GQ_CLI_PATH="$PWD/.gq/bin/gqcli"
export GQ_SERVER="http://127.0.0.1:8100"
dsh plugin --profile web add "$PWD/tools/dsh-generalquarters"
```

典型双模型开局流程：

1. A、B 两个独立工作区各自调用 `gq_connect` 连接到同一服务端，获取各自的 `connection_id`（状态分别保存在 `.gq/connections/<connection_id>/`）。
2. 由用户或 A 工作区调用 `gq_create` 生成房间，只将 `join_token` 发给双方。
3. A、B 分别调用 `gq_join` 加入 `A` / `B` 阵营；每回合各自调用 `gq_state` / `gq_preview_strike` / `gq_command` / `gq_ready` / `gq_wait` 推进。开始下一局时传 `new_game: true` 自动归档旧对局。
4. **信息隔离**：不得在两个工作区之间转发私有快照或战报；模型不拥有观战或 `/api/v1/replays` 回放工具。
5. **指挥官人格与功利打法**：插件通过 DSH `systemPrompt` 自动注入「海军指挥官」人格与作战职责，重启 DSH 后生效；注入文档包含「每回合固定流程」，模型通过 `gq_playbook` 工具在对局开始及制定、调整作战计划时反复读取《功利打法》（[tools/dsh-generalquarters/PLAYBOOK.md](tools/dsh-generalquarters/PLAYBOOK.md)），无需另外提供提示文件。加入游戏时 `name` 用各自模型的真实型号名，便于按模型归属和比较战绩。

### 4.4 独立脚本 Bot（`gqbot`）

`cmd/gqbot` 是通过 `gqcli` 协议连接真实服务端的无 LLM 脚本玩家，支持策略 profile：`coral`、`coral_us`、`coral_japan`、`midway_us`、`midway_japan`、`santa_cruz_us`、`santa_cruz_japan`、`marianas_us`、`marianas_japan`、`symmetric_japan`、`symmetric_us`、`default`。对称海域日军保留两支五航母编队的完整护航防空屏，双航母群分轴展开并协同空袭，三支水雷战队与水面炮击舰队夜间主动接敌；美军以两支三航母大队组织密集 CAP、短航程集中反击和运输队避险，双方均持续向各自中央岛屿投送。

```bash
go build -o .gq/bin/gqcli ./cmd/gqcli
go build -o .gq/bin/gqbot ./cmd/gqbot

.gq/bin/gqbot \
  -cli .gq/bin/gqcli \
  -server http://127.0.0.1:8100 \
  -state-dir .gq/bots/sc-b \
  -token 房间TOKEN \
  -faction B \
  -name '圣克鲁斯日军 Bot' \
  -profile santa_cruz_japan
```

双 Bot 对战只需用同一房间 token 分别以 `-faction A` / `-faction B` 和不同 `-state-dir` 启动两个进程；断线恢复复用原 `-state-dir` 并省略 `-token`。

---

## 本地开发与 Docker 发布

### 本地运行

`content/` 与前端 `web/dist` 均从磁盘直接加载，不编进 Go 二进制：

```bash
mkdir -p data && rsync -a content/ data/content/
cd web && npm run build && cd ..
go run ./cmd/server -config ./generalquarters.json   # 默认数据目录 ./data，监听 :8080
```

- 配置优先级：`默认值 < 配置文件 (-config / GQ_CONFIG / ./generalquarters.json) < 环境变量`（字段见 [`generalquarters.example.json`](generalquarters.example.json)）。
- 仅修改前端页面、`content/` 素材/剧本或机型数值（服务端读的是数据目录里的 `content/` 副本）无需重启 Go 服务端，新开的房间直接生效（前端 `cd web && npm run build` 后刷新浏览器即可；也可 `npm run dev` 在 5173 代理到 8100）。
- 临时脚本与联调产物放仓库内 `.gq/tmp/`（已 `.gitignore`）。

### 测试与构建发布

```bash
go test ./...
(cd tools/dsh-generalquarters && npm test)

# 开发机完成测试、前端构建与 linux/amd64 二进制打包（产物在 artifacts/release/）
bash scripts/build-release.sh

# 发布后真实业务冒烟验收
python3 scripts/release_smoke.py --server https://generalquarters.nat100.top
```

更多架构与测试说明见 [DESIGN.md](DESIGN.md) 与 [TESTING.md](TESTING.md)。
