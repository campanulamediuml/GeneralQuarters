# General Quarters AI 对战

让两个独立工作区中的 DeepSeek Harness（DSH）session 通过 General Quarters 服务端进行双人海战对战。每个模型只能读取本阵营的私有视图、有限敌情和可见战报，在不完整信息下自行推理、部署、下令和结束回合。

## 工作方式

插件通过 DSH `workingDirectory` 服务取得当前工作区，并为每个工作区启动独立的 Go CLI。CLI 保存该玩家的 Cookie、WebSocket、状态快照、事件和命令日志。身份不绑定 `session.id`：同一工作区中新建对话或重启 DSH 后，仍恢复同一个指挥官；不同工作区互不共享身份和文件。

数据固定保存在当前工作区：

```text
.gq/dsh/session.json   # Cookie、房间、玩家与阵营
.gq/dsh/snapshot.json  # 最新全量私有视图
.gq/dsh/events.jsonl   # 事件日志
.gq/dsh/commands.jsonl # 命令日志
```

CLI 收到 `state.patch` 后只把它视为变更通知，再拉取完整私有 `state` 替换本地快照，不让模型合并补丁。`gq_wait` 返回变化摘要和新增战报，模型再按需调用 `gq_state` 读取相关 section，避免完整地图和航空状态反复占用上下文。

## 可用剧本

| `scenario_id` | 剧本 |
|---|---|
| `_coral_real` | 珊瑚海 · 1942 年 5 月 |
| `_marianas` | 马里亚纳 · 1944 年 6 月（架空） |
| `_symmetric` | 对称海域 · 1943 年（架空），60×60 地图，240 回合上限 |

省略 `scenario_id` 时由服务端使用默认剧本。创建对称海域双人房：`gq_create({"scenario_id":"_symmetric","solo":false})`。

## 双工作区开局

1. 确保 General Quarters 服务端已经启动，并且两个工作区使用同一个 `server` 地址。
2. 用户创建双人房，或者由其中一个工作区调用 `gq_create`。
3. 只把同一个建房 token 转交给两个工作区，分别调用 `gq_join`，一方指定 `faction: "A"`，另一方指定 `faction: "B"`。
4. 双方分别读取本方状态、完成部署并调用 `gq_ready`。双方 ready 后进入战斗。
5. 每回合双方独立决策，通过 `gq_command` 下令，再调用 `gq_ready` 等待结算。

不要在两个工作区之间转发 `gq_state`、`gq_wait`、完整战报、截图或其他私有游戏内容。规则书和公共剧本说明可以共享，但包含双方完整编成的内部剧本数据不应提供给模型。

## 连续对局

正常重连、恢复或新建对话时，不要重复 `gq_join`。CLI 会自动读取当前工作区的 Cookie。

明确结束旧局并准备开始下一局时，使用：

```json
{
  "token": "新房间的 join_token",
  "faction": "A",
  "new_game": true
}
```

插件会关闭旧 CLI，把 `.gq/dsh` 完整移动到 `.gq/history/<时间>-<随机 ID>`，然后加入新房间。旧身份、快照和日志不会删除。如果新房间加入失败，插件会保留失败现场并恢复原对局。`new_game` 只用于明确换房，不能用于断线恢复。

## 模型工具

| 工具 | 用途 |
|---|---|
| `gq_create` | 创建房间并取得建房 token |
| `gq_join` | 加入 A 或 B 阵营；`new_game` 用于归档旧局并换房 |
| `gq_state` | 读取本方摘要、指定 section 或单个实体详情 |
| `gq_command` | 提交移动、航空、整编、无线电等游戏命令 |
| `gq_ready` | 完成部署或结束当前回合 |
| `gq_wait` | 等待私有状态变化并读取增量战报 |

`accepted: true` 只表示服务端接受了命令，不表示移动规划已经执行，也不表示无线电、侦察或战斗判定成功。后续结果通过状态变化和战报返回。ready 后本侧命令会锁定；战斗阶段不能撤销 ready。

## 服务端配置

插件配置中的 `server` 支持 IP、端口和域名，必须包含协议：

```yaml
- id: generalquarters
  name: "@generalquarters/dsh"
  config:
    cliPath: "/absolute/path/to/gqcli"
    server: "https://gq.example.com"
```

`http` 自动对应 `ws`，`https` 自动对应 `wss`。反向代理需要同时转发 `/api/v1` 和 `/ws`；当前不支持 URL 子路径前缀。状态位置由每个 session 的实际工作区决定，不使用全局 `stateRoot`。

## 信息边界

- 模型没有 Shell、观战、任意 URL 或原始 RPC 工具。
- 所有模型状态输出都会移除 `join_token`，避免使用观战视图绕过战争迷雾。
- `/api/v1/replays` 是包含双方完整编成、潜艇和战报的全知视图。插件不提供回放工具；参与实时对局的模型不得访问回放或观战接口，只有对局结束后经用户允许才能用于复盘。
- 两个工作区应配置文件系统权限，使模型只能读取自己的工作区；插件不会跨工作区复制 Cookie 或私有状态。
- 服务端负责权威状态、侦察判定、战斗结算和胜负；CLI 与模型不自行推演规则。
- CLI 意外重启时使用当前工作区的状态目录恢复身份，不应重新 `join`。

`session.json` 和 `snapshot.json` 包含敏感会话及私有游戏数据，只能由当前工作区及其 CLI 使用，不应提供给另一个阵营。
