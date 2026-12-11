# GeneralQuarters

回合制海战沙盒：Go 服务端（结算、权威状态、WebSocket）+ Vue 前端（海图与算子），数据落在 SQLite。

## 运行

```bash
go test ./...
go run ./cmd/server            # 数据默认写到 ./data，监听 :8080
go run ./cmd/server -config ./generalquarters.json
```

配置优先级：默认值 < 配置文件 < 环境变量。配置文件按 `-config` → `GQ_CONFIG` → 当前目录的
`generalquarters.json` 依次查找，字段见 [`generalquarters.example.json`](generalquarters.example.json)；
`GQ_DATA_DIR`、`GQ_DB_PATH`、`GQ_LISTEN`、`PORT`、`GQ_SECURE_COOKIE`、`GQ_BACKUP_KEEP`、
`GQ_WEB_DIR`、`GQ_WATCH_HTML`、`GQ_TURN_COMPRESS_INTERVAL`、`GQ_TURN_COMPRESS_BATCH` 可以临时覆盖文件里的值。

数据目录里会有 `generalquarters.db`、启动快照备份 `backups/`（只保留最近 `backup_keep` 份，设为 `0` 就不备份）
和 `content/`（剧本、单位、地图、图片）。对舰投弹的逐骰诊断保存到 `logs/<对局token>/strike-rolls.jsonl`，每条带 token 和回合号，不进入战报或 WebSocket。这个目录可以直接挂到卷上。

`content/` 和前端 `web/dist` 都**不再编进二进制**，服务端启动时只检查它们存在：

```bash
mkdir -p data && rsync -a content/ data/content/
cd web && npm run build && cd ..
go run ./cmd/server -config ./generalquarters.json
```

缺 `content/scenarios|units|maps` 会直接拒绝启动并提示从仓库复制；缺前端产物同理。
好处是改剧本 JSON、换兵牌图片都不用重编译后端：图片由 `/content/` 静态目录直接读盘（刷新即可），
JSON 在每次建局/读取时从磁盘加载（新开房间就生效）。

临时文件（验证脚本、抓图、cookie jar、Chrome profile、临时数据目录）一律放仓库里的 `.gq/tmp/`，
不要写到 `/tmp`。`.gq/` 已经在 `.gitignore` 里：它同时放着本地配置、二进制和会话 cookie，本身就不进库，
所以临时产物随手丢进去即可，用完也不用担心污染提交。

### 改页面不用重启服务

前端产物一律从磁盘读（`web_dir`，不填就是 `web/dist`），只有 Go 代码需要重新编译重启。
本地配置一般长这样：

```json
{ "listen": ":8100", "web_dir": "web/dist" }
```

页面相关的改动都不用重启后端：

- 改 Vue/CSS：`cd web && npm run build`（不到 1 秒）→ 刷新浏览器。想连这一步都省，就挂着
  `npm run watch`（`vite build --watch`），存盘即重建，刷新即可见。
- 改观战页：和普通页面一样是 `/watch/:token` 路由（`views/WatchView.vue`），复用海图和兵牌，改完刷新即可。
- 真要改 .vue 还不想刷新，再 `npm run dev`（Vite 在 5173 热更新，把 `/api`、`/ws`、`/watch`、
  `/content` 代理给 8100）。

`web_dir` 留空时按 `web/dist` 处理；目录不存在会拒绝启动。观战链接是 `/watch/{token}`，
页面调 `/api/v1/watch/{token}` 解析房间，之后连 `/ws?mode=spectator` 收双方完整快照。部署/联调统一用 `http://127.0.0.1:8100`。

## 剧本

内置三套剧本，创建房间时用 `scenario_id` 选择：

- `_coral_real`（默认）：珊瑚海 1942 年 5 月，25 海里/hex，双方各一个部署区，适合航母小编队对局。
- `_marianas`：马里亚纳 1944 年 6 月（架空），89×60 图、360 回合上限、`fleet_max_ships` 45；美军 8 艘舰队航母（7 埃塞克斯 + 企业）+ 4 轻母 + 4 个护航航母群 + 第 52 特混舰队 8 艘老战列舰，另有三个登陆运输队要在塞班、天宁、关岛各投送 40 点物资；日军四支航母群（17 艘航母：甲/乙/丙/丁）+ 栗田第一游击部队（10 艘战列舰，含架空复活的陆奥）+ 岸基航空兵，共 70 艘。日军分 `1023`（甲/乙/丙）、`4221`（丁/栗田）两个部署区，00:00 开局、04:00 整备、05:30 开放起飞。
- `_symmetric`：对称海域 1943 年（架空），60×60 中央对称地图、240 回合上限；双方各有两支航母战斗群、三座大型普通机场和三座水上飞机基地，舰船、机库和机型性能保留美日差异。完整简报、编成与结算规则见 [剧本附录](剧本/README.md)。

剧本、单位与地图分别在 `content/scenarios/`、`content/units/`、`content/maps/`；新增剧本的字段见 [实现注记.md](实现注记.md) 与 [API.md](API.md)。

## 文档

- [规则书.md](规则书.md)：规则本身——判定怎么做、数值怎么取、边界条件是什么；首页“规则书”可在线阅读。
- [操作指引.md](操作指引.md)：创建房间、部署、回合推进、舰队和航空界面的实际操作；首页“操作指引”可在线阅读。
- [剧本附录](剧本/README.md)：珊瑚海、马里亚纳与对称海域的简报、胜负结算、舰队与航空编成、机场、部署区和特殊地形。
- [实现注记.md](实现注记.md)：调档记录、规则到代码的对应、剧本字段写法、内容管线。
- [DESIGN.md](DESIGN.md)：联机底座与前端结构；[API.md](API.md)：命令与快照字段；[TESTING.md](TESTING.md)：测试约定。

## DSH 双模型对战

DSH 插件位于 `tools/dsh-generalquarters`，CLI 入口为 `cmd/gqcli`。每次 `gq_connect` 创建一条独立连接并返回 `connection_id`，每条连接分别保存服务器地址、Cookie、WebSocket、全量私有快照、事件和命令日志。同一工作区可以连接多个服务器、同时加入多个房间；`gq_create/join/state/command/preview_strike/ready/wait` 用 `connection_id` 选择连接，省略时使用最近操作的连接。模型不能访问观战接口或任意 RPC。

构建并安装到 DSH Web profile：

```bash
mkdir -p .gq/bin
go build -o .gq/bin/gqcli ./cmd/gqcli
export GQ_CLI_PATH="$PWD/.gq/bin/gqcli"
export GQ_SERVER="http://127.0.0.1:8100"   # 未调用 gq_connect 时的兼容默认值
dsh plugin --profile web add "$PWD/tools/dsh-generalquarters"
```

双方先分别调用 `gq_connect`，例如 `{"server":"https://generalquarters.nat100.top/","connection_id":"remote"}`。随后 A 工作区用该连接调用 `gq_create` 并以阵营 A 执行 `gq_join`，把同一个 token 交给 B 工作区，由 B 以阵营 B 加入。也可以由用户建房后分发 token。连接地址按连接独立保存，切换服务器不需要修改 DSH 配置或重启。不要在两个工作区之间转发 `gq_state` 或 `gq_wait` 的内容。

CLI 收到 `state.patch` 后只把它当作变更通知，再拉取完整 `state` 替换本地快照，不实现补丁合并。`gq_wait` 返回变化 section 和新增战报；`gq_state` 默认返回摘要，可按 section 和实体 ID 查询，避免把完整地图和航空状态反复放进模型上下文。所有模型输出都会移除 `join_token`。`/api/v1/replays` 是公开的全知历史视图，参与实时对局的模型不得访问；插件不提供回放工具。

新连接在 `.gq/connections/<connection_id>/` 下保存连接配置、状态和历史；旧版 `.gq/dsh/` 作为默认旧连接继续恢复。CLI 独立运行时通过 `-state-dir` 指定目录，恢复身份时必须复用原目录，由 CLI 直接使用原 Cookie 重连；重复 join 仅在原会话、房间和阵营一致时幂等恢复原席位。需要开始下一局时，使用 `gq_join` 的 `new_game: true`：只归档当前连接的身份、快照和日志，不影响其他房间；加入失败会恢复原对局。`session.json` 含玩家 Cookie，`snapshot.json` 含原始私有视图，均按仅当前用户可读写保存，不应提供给其他阵营。

```bash
# CLI 的 stdio 请求/响应均为一行 JSON；stdout 不写日志
printf '%s\n' '{"id":"1","method":"gq_state","params":{}}' | \
  .gq/bin/gqcli -server http://127.0.0.1:8100 -state-dir .gq/dsh/player-a
```

插件桥测试：

```bash
cd tools/dsh-generalquarters && npm test
```

## 传统脚本 Bot

`cmd/gqbot` 是不依赖 LLM 的独立玩家进程，通过 `gqcli` 的 stdio JSON Lines 协议连接真实服务端。当前提供 `coral`（珊瑚海）、保守 `default`、`marianas_japan`（马里亚纳日军）与 `marianas_us`（马里亚纳美军）策略。通用底座负责部署、敌情跟踪、角色机动、侦察、CAP、空袭和恢复；舰载 CAP 分两批轮换，每批何时升空由 Bot 决定：只有空中未返航的算在岗，整备、提升和甲板上的算已在升空途中，返航和落地的不算；一支都没有时立即放飞，否则等最新一批飞掉一半站班续航再放下一批（每批不超过半数）。落地的 CAP 仍留在 CAP 编队里，该接班的保留自动循环或由 Bot 重新打开循环，不该接班的关掉循环留在机库，两批因此不会同时落地、同时升空；美军的 CAP／空中掩护循环走甲板热加油：落地后不下机库，下一回合在甲板上整备、当回合直接再次放飞，落地到升空由 5 回合缩短为 2 回合，甲板上这类飞机不超过半个甲板；对这类阵营 Bot 不再按住循环开关，新放的 CAP 保持自动循环，返航和落地的循环 CAP 都算升空途中，只在首批错开；日军仍走完整的机库流程和按住循环的轮换；还没轮到的空缺对应的战斗机留给 CAP，不被打击编队抽去当护航；日军变体有两路战役分工、登陆倒计时和舰载清滩，所有航母群统一按射程内滩头、CV/CVL/CVE、战列舰、其他舰队选择目标；波次不设固定数量，逐母舰按整备、升降机和包含风向修正的甲板容量安排批次，TG2/TG3 对同一目标按每回合 2 hex 飞行速度计算共同抵达回合，快队在地面等待，目标机动后重算；改换对舰/对地目标时会给未升空的不匹配算子换挂载并重新整备，另有挂弹护航、夜间水侦和栗田夜间突入；水面主队从 16:00 起把巡洋舰和驱逐舰拆成一支雷击队（不含战列舰、航母、运输船，先手拿“雷击队 +2”），夜间对 6 hex 内情报 2 级以上的敌舰队进退刷突袭（2 级只知道“那里有一支敌舰队”，冲到目视距离后按真实舰种重新判断；锁定后情报旧到 4 回合仍继续追）：冲进对方所在格判突袭、齐射鱼雷，打完一轮退到相邻一格，移动冷却结束再冲回来重新判定；运输队优先于航母编队，含战列舰、作战舰超过自己两倍或航速快到能压住自己阵位的敌舰队不打，目标所在格里有战列舰大队、或战列舰大队进到 2 hex 内时先拉开距离；鱼雷打光后回到夜间突滩；距天亮 6 回合起，按自身航速算得天亮前冲不进目标格就撤离（没有目标同样撤离），赶得到就打完这一轮再走，白天归队；栗田每回合统一仲裁机动意图，主力航母在 1 hex 内、护航航母在 2 hex 内时优先追击并中断原路线；除此之外只在 TF58.1/58.2 主力航母群进入 12 hex 内时反向撤离，TF58.3 与护航航母不影响其突进，平时向岛链前进并于 16:00 开始迂回接敌，夜间锁定物资至少 40 点的滩头，低于 40 后转向下一目标，并在黎明前 6 回合撤离；航母按敌我打击半径保持优势距离，并以最多两架 D4Y 补充专业侦察。美军变体则让三支主力在群岛西侧展开，TF58.1 到塞班西北、TF58.4 到关岛正西、TF58.2 到关岛以南，侦察朝西南的日军来袭方向（日军只从西南出发，不再搜索西北）；主力优先攻击航母、其次战列舰，但距任一目标岛不足 8 hex 的战列舰舰队优先于航母；打击半径外 6 hex 内出现情报 3 级以上且未过期的敌航母接触时，主力不再把轰炸机派去压机场，而是把一批飞机编入“准备打击”（照常整备、挂对舰挂载，整备完留在机库），接触进入打击范围当回合改目标出击，接触丢失后待命编队转去压制够得着的机场；TF58.3 与护航航母绑定所支援的登陆点并保持在滩头 4 hex 内，近处水面舰队优先于岛屿，没有近处舰队时持续压制岛屿，岛屿生命值低于 -5 后暂停作为压制目标、修复到 -5 或以上恢复，三支运输队分别驶向三座目标岛。滩头支援不再是死守站位：敌舰队进到 6 hex 内时护航航母群立即后撤脱离，TF58.3 只在白天对敌水面舰队保持 4 hex 对峙，夜间或面对敌航母同样后撤，敌舰离开后回到滩头 4 hex 内；战列舰大队沿岛链巡逻，巡逻点在登陆岛正西约 4 hex（含抖动为 3–5 hex），不再使用主力的远端巡逻点；敌水面舰队进到任一目标岛 8 hex 内时，TF58.3 前出对峙，TF52 与 TF58.7 前往拦截并逢敌必战，敌舰停在岛屿机场格里时直接开进该格接战（原有的近处普通拦截仍是优势交战），突滩舰队旁 4 hex 内有敌航母时不追；突滩舰队脱离目视后 6 回合内按航迹继续拦截，不在拦截和巡逻点之间来回折返。马里亚纳双方按舰队组织两个 120° 侦察扇面，均分舰队水侦，攻击机充足时每扇面至少两个攻击机算子；护航航母以 TBF 参与侦察，TF52 使用巡洋舰/战列舰水侦。母舰在在途打击期间优先稳定阵位，空袭保留 2 hex 机动余量；美军近处舰队目标出现时，可改派甲板或在途编队，返航算子不改派。美军主力航母围绕舰队目标、日军航母围绕滩头覆盖圈执行带持久化航路点的侧翼迂回，栗田舰队使用夜间接近航线。Bot 只读取本阵营私有快照，不访问观战或回放。

首页勾选“单人对战”即可由服务端自动启动另一阵营的 Bot，不需要手动运行下面的命令。该模式使用 `bot_opponent=true` 创建普通双人房；玩家离线时 Bot 暂停，重新进入房间后从服务端存档恢复。旧 API 的 `solo` 仍保留为兼容自测模式。

构建并加入一个房间：

```bash
go build -o .gq/bin/gqcli ./cmd/gqcli
go build -o .gq/bin/gqbot ./cmd/gqbot
.gq/bin/gqbot \
  -cli .gq/bin/gqcli \
  -server http://127.0.0.1:8100 \
  -state-dir .gq/bots/coral-b \
  -token 房间TOKEN \
  -faction B \
  -name '珊瑚海 Bot' \
  -profile coral
```

双 Bot 对战时，用同一个房间 token 分别启动两个进程，一方 `-faction A`，另一方 `-faction B`，并使用不同的 `state-dir`。人类玩家也可以占据其中一方。恢复中断的 Bot 时复用原 `state-dir` 并省略 `-token`，不要重复加入房间。调试时可用 `-turn-limit N` 在 N 次决策后退出。

每个状态目录包含 `decisions.jsonl`（每回合理由、命令和服务端拒绝原因）、`memory.json`（接触与任务记忆）以及 CLI 的私有快照和会话。快照与 `session.json` 含私有信息，不能转交对方。航母根据最后接触、估计航迹和空袭半径推进、保持或撤离，护航舰队围绕航母或运输队机动，运输队主动避战；机动意图持续数回合，避免因情报误差反复改变航线。侦察会并行补满各来源的任务栏，返航后按最新敌情重新选择扇面，不永久循环同一航线。空袭允许连续组织多波，在舰队接触与公开的大型/中型机场间按价值和航程选目标，不把主力机队消耗在低价值水机基地；空袭使用挂载后的最大正常作战半径，不用备用油规划出击。当前策略仍不使用复杂拆编队、佯攻或无线电协同。

## Docker 发布

开发机负责全部编译和自动化测试，生产镜像只打包 release 产物：

```bash
scripts/build-release.sh
```

该脚本只在开发机运行 `go test ./...`、前端生产构建及 Linux 二进制构建，产物位于 `artifacts/release/`。`Dockerfile` 不包含 Go、Node 或任何测试命令，只复制已经构建的二进制和 `web/dist`。

将 `artifacts/release/`、`content/`、`Dockerfile` 和发布配置同步到发布机后，发布机只需执行镜像打包与容器重建：

```bash
docker compose build general-quarters
docker compose up -d general-quarters
```

这里的镜像打包不编译业务代码，也不运行单元测试。发布后从开发机执行真实业务验收：

```bash
python3 scripts/release_smoke.py --server https://generalquarters.nat100.top
```

验收通过实际 HTTP 与 WebSocket 客户端完成健康检查、创建双人房、A/B 加入、观战 token 解析和双方部署快照读取，不调用测试框架。每次验收会创建一个新的验收房间。

`docker-compose.yml` 把宿主机的 `~/GeneralQuarterData` 挂到容器 `/data`，并通过
`generalquarters.docker.json` 提供配置（`GQ_CONFIG=/etc/gq/config.json`）。要换挂载点，
改那份 JSON 的 `data_dir`/`db_path` 即可，不必重写 compose 的环境变量；临时覆盖仍然可以用环境变量。
