---
title: 游戏插件接口
description: /plugin-v1 的 Bearer Token 认证、白名单轮询、ETag 304、玩家事件上报与部署安全要求。
---

# 游戏插件接口：白名单与玩家事件

游戏服务器插件通过本接口轮询当前启用中的白名单，不再直连数据库。后端不推送变更，插件按固定间隔
拉取全量名单并替换本地缓存。

插件同时通过 `POST /plugin-v1/player-events` 上报玩家登录/登出事件：后端持久化事件，并把事件里的
当前名称同步到白名单表，供下次轮询拿到新名称。

## 配置

```toml
[plugin]
enabled = true
token = "<openssl rand -hex 32 的输出>"
rate_limit_per_minute = 120
```

| 字段 | 默认值 | 说明 |
|---|---|---|
| `enabled` | `false` | 为 false 时不注册 `/plugin-v1`，访问返回 404 |
| `token` | 无 | Bearer Token；启用时必填且至少 32 个字符 |
| `rate_limit_per_minute` | 120 | 按来源地址限制的每分钟请求数；0 表示不限制 |

```bash
openssl rand -hex 32
```

token 相当于一个长期有效的密码，只保存在后端与插件各自的配置里。配置文件应设为 `0600`，
不要提交到仓库、写进 shell 历史或放进公开的备份目录。

修改 token 后需要重启后端；旧 token 立即失效。轮换期间插件会短暂收到 `401`，按下文建议保留
上一次成功名单即可。

## 认证

```http
GET /plugin-v1/whitelist
Authorization: Bearer <token>
```

- 只接受 `Authorization: Bearer`，不使用 Cookie、Session 或 CSRF Token。
- token 缺失或错误返回 `401`，并带 `WWW-Authenticate: Bearer realm="plugin"`。
- 有效 token 会直接放行，不区分具体调用方；任何拿到 token 的程序都能读取名单。
- 请求失败不会记录 token 本身。

## HTTPS 要求

必须通过 HTTPS 访问，并在插件侧校验证书。token 放在请求头里，明文 HTTP 会让链路上的任何
一方直接拿到它。

如果 TLS 在上游反向代理终止：

- 代理必须转发 `Authorization` 请求头；
- 代理访问日志不要记录 `Authorization`（nginx 默认不记录）；
- 不要缓存 `/plugin-v1` 的响应；
- 不要把 token 放进 URL 查询参数，查询串会进入访问日志和代理日志。

后端不会因为请求是明文就拒绝服务，部署时必须由网络与代理配置保证插件只走 HTTPS。

## GET /plugin-v1/whitelist

```bash
curl -H "Authorization: Bearer $PLUGIN_TOKEN" \
  https://mc.example.com/plugin-v1/whitelist
```

```json
{
  "data": {
    "entries": [
      {"uuid": "069a79f4-44e9-4726-a5be-fca90e38aaf5", "name": "Notch"}
    ]
  }
}
```

| 字段 | 说明 |
|---|---|
| `entries` | 全部 `active = 1` 的条目；没有条目时为空数组 |
| `entries[].uuid` | 小写虚线格式的 Minecraft UUID |
| `entries[].name` | 最近一次事件或定时刷新得到的当前名称；可能短暂滞后于 Mojang，仅用于展示与本地匹配，身份始终是 `uuid` |

条目按名称升序、同名时按 UUID 升序返回，保证同一份名单的 ETag 稳定。接口只返回启用条目，插件不需要再判断 `active`。

### ETag 与 304

响应带 `ETag`（条目内容哈希）和 `Cache-Control: no-store`。轮询时把上一次的 ETag 放进
`If-None-Match`：

```http
GET /plugin-v1/whitelist
Authorization: Bearer <token>
If-None-Match: "<上次的 ETag>"
```

名单没有变化时返回 `304 Not Modified`，没有响应体；有变化时返回 `200` 和新 ETag。插件可以
只在 `200` 时解析并替换本地名单。

### 错误

| 状态码 | 含义 |
|---|---|
| `200` | 返回当前名单 |
| `304` | `If-None-Match` 与当前名单一致 |
| `401` | token 缺失或错误 |
| `429` | 超过 `rate_limit_per_minute` |
| `500` | 服务端读取数据库失败 |

响应沿用项目约定：成功为 `{"data": ...}`，失败为 `{"details": "..."}`。

## POST /plugin-v1/player-events

插件在玩家登录、登出时上报事件。认证方式与白名单接口相同（Bearer Token），并共享同一个
`rate_limit_per_minute` 配额。

```bash
curl -X POST -H "Authorization: Bearer $PLUGIN_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"events":[{"uuid":"069a79f4-44e9-4726-a5be-fca90e38aaf5","name":"Notch","type":"login","occurred_at":"2026-12-07T12:00:00.123Z"}]}' \
  https://mc.example.com/plugin-v1/player-events
```

```json
{"data": {"accepted": 1}}
```

| 字段 | 说明 |
|---|---|
| `events` | 事件数组；一次最多 100 条，超过整批拒绝，插件应自行分批 |
| `events[].uuid` | Minecraft UUID；带或不带连字符都可以，服务端规范化为小写虚线格式 |
| `events[].name` | 事件发生时插件观察到的游戏名，1–16 位字母、数字或下划线 |
| `events[].type` | `login` 或 `logout` |
| `events[].occurred_at` | RFC3339 时间；服务端截断到毫秒 |

- 任一条不合法（空数组、超过 100 条、UUID/名称格式错误、未知 `type`、缺少 `occurred_at`）
  时整批拒绝，响应 `400`，不写入任何行。
- `(uuid, type, occurred_at)` 是唯一键：插件重试时对同一事件复用相同的 `occurred_at`，
  服务端按唯一键幂等，重复上报不会产生新行，`accepted` 仍返回本次提交的条数。
- 副作用：服务端用本次真正落库的事件中、同一 UUID `occurred_at` 最晚的那条事件的 `name` 更新白名单表
  对应行；重试的旧批次不改写名称，已存在更晚事件时也不会回退。UUID 不在白名单中时只记录事件，不新增行。
- 新落库的事件还会驱动群播报（`player_joined` / `player_left`）与存量人数历史；重试的重复事件
  不重复播报。
- 名称只是缓存：Mojang 侧的真实改名以插件事件或后台定时刷新为准，`GET /plugin-v1/whitelist`
  可能短暂返回旧名称。

| 状态码 | 含义 |
|---|---|
| `200` | 整批受理，`data.accepted` 为受理条数 |
| `400` | 请求体不是 JSON，或任一事件不合法；`details` 给出原因 |
| `401` | token 缺失或错误 |
| `429` | 超过 `rate_limit_per_minute` |
| `500` | 服务端写入失败 |

## 轮询建议

- 间隔 30–60 秒即可；白名单变更不需要秒级生效。
- 设置连接与读取超时，避免一次挂起的请求阻塞后续轮询。
- 轮询失败（网络错误、`401`、`429`、`5xx`）时保留上一次成功名单，不要因为后端暂时不可达
  就拒绝所有玩家登录；代价是新加的玩家要等下一次成功轮询后才能进入。
- 每次成功拿到 `200` 后用新名单整体替换本地缓存；`304` 不改变本地名单。

## 安全边界

token 是 bearer 凭证：它证明“持有这个字符串”，不证明“这是哪台机器上的插件”。如果 token
从插件配置、备份或日志中泄露，任何能访问该接口的人都能读取名单，也能伪造玩家事件、改写白名单里的当前名称。需要密码学意义上的调用方
身份时，应改用 mTLS 或按实例下发独立凭证；当前单游戏服的部署使用 bearer token。
