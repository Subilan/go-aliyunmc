---
title: 配置结构与参数
description: config 包的分节映射、加载校验顺序，以及阿里云和实例筛选参数的取值影响。
---

# 配置结构与参数

## 文件与加载

配置文件位于 `$GO_ALIYUNMC_STATE_DIR/config`，未设置该变量时为本目录下的 `config`。

| 文件 | 内容 | 加载入口 |
|---|---|---|
| `store.toml` | 数据库连接 | `config.MustLoadStore()`，`migrate` 与 `create_user` 使用 |
| `config.toml` | 其余全部配置 | `config.MustLoad()`，`run` 使用 |

`loadFile()` 的顺序固定为严格解码、填默认值、校验。解码禁止未知键，配置里拼错或残留已删除的字段会直接报错。`defaults.Set` 只填零值，配置里显式写过的值不会被覆盖。字段约束写在 `validate` tag 上。

可以使用 `check_config` 按指定标准校验任意路径上的单个文件；路径不受 `$GO_ALIYUNMC_STATE_DIR/config` 或文件名限制：

```bash
./aliyunmc check_config config /path/to/candidate.toml
./aliyunmc check_config store /path/to/database-settings
```

第一个参数选择 `config` 或 `store` 标准，第二个参数是待校验文件路径。校验只读取该文件，并使用与运行时相同的加载和校验流程。

`config.Get()` 返回进程内唯一且只读的配置，未加载时 panic。需要默认值兜底的库函数使用 `config.TryGet()`，测试与特殊入口使用 `config.Set()`。

## 分节映射

TOML 分节与 Go 类型的对应关系：

- 类型名是分节路径的驼峰形式，`[monitors.file_sync]` 对应 `MonitorsFileSync`
- 聚合字段名是顶层分节名，结构体字段名是该节里的键
- `config.Get().Monitors.FileSync.PollIntervalSec` 对应 `[monitors.file_sync]` 里的 `poll_interval_sec`
- 每个类型上方注明它对应的 TOML 路径

`config` 包负责配置的结构定义与加载。连库、创建客户端、加载 Casbin、读取私钥等副作用由各功能包自己负责，功能包只通过 `config.Get()` 读取配置。

## 阿里云参数

`[aliyun]` 与 `[aliyun.ecs]` 的字段大多直接对应 `CreateInstance` 的参数，取值参考 https://api.aliyun.com/api/Ecs/2014-05-26/CreateInstance。

### 地域

`region_id` 决定实例与 OSS 的内网连通性。实例与 bucket 不在同一地域时无法内网传输，而归档依赖内网传输。内网速度通常超过 100MB/s 且不计流量，一个常规大小的存档在 1 至 2 分钟内可以传完。系统默认且仅支持内网传输，所以地域一开始就要确定。更换地域需要新建 bucket 并走公网迁移，会产生流量费用，速度取决于两边带宽。不同地域的抢占式实例库存也有差异。

### 中止动作

`spot_interruption_behavior` 取 `Stop` 或 `Terminate`。

- `Stop` 让实例进入节省停机模式，CPU 与内存释放，云盘保留并继续计费。库存短缺时数据不会丢失，推荐使用。
- `Terminate` 直接释放实例并删除全部数据。使用它必须配置合理的备份与归档间隔，否则会大幅回档。

### 安全组

`security_group_id` 对应的安全组需要放行服务所在 IP 到 25565 与 25575 端口，否则后端无法 Ping 服务器、查询状态或发送 RCON 指令。其他端口的放行需求同样在安全组内设置。

安全组说明见 https://help.aliyun.com/zh/ecs/user-guide/overview-44。

### 其他字段

- `prod_password` 是生产用户 `mc` 的密码，该用户在部署时创建。根用户只在部署阶段使用。
- `system_disk.category` 与 `data_disk.category` 通常使用 `cloud_essd`。可选值包括 `cloud_efficiency`、`cloud_ssd`、`cloud_essd`、`cloud`、`cloud_auto`、`cloud_essd_entry`，取值不当可能导致创建失败。

## 最佳实例筛选

`[monitors.best_ecs_candidate.filters]` 控制候选实例的过滤。

| 字段 | 作用 |
|---|---|
| `max_trade_price` | 可接受的最高交易价格，单位 CNY，超过该值的实例被筛除 |
| `instance_type_exclusion` | 对实例规格名生效的正则，匹配的规格被筛除 |

规格排除主要用于去掉性能不佳或对 Minecraft 无意义的规格，例如共享型 `ecs.e*` 与大数据型 `ecs.d*`。常见配置：

```toml
instance_type_exclusion = "^ecs\\.(e|s6|xn4|n4|mn4|e4|t|d).*$"
```

`mem_choices` 与 `cpu_core_count_choices` 不提供默认值，必须显式配置，并且应使用常见的内存大小和与内存比匹配的 vCPU 数量。

## 网络、代理与 Cookie

`[base]` 的 `trusted_proxies` 决定是否采信反向代理传来的客户端 IP。留空表示不信任任何代理头，
此时 `ClientIP()` 恒为直连地址；如果服务部署在反向代理之后，必须把代理的 IP/CIDR 写进这个列表，
否则登录限流会把所有用户当成同一个 IP，审计与登录记录也会失真。不要把该字段配置为 `0.0.0.0/0`，
那会让 `X-Forwarded-For` 可被客户端伪造，从而绕过 IP 限流。

`[base.tls].enabled` 为真时 Cookie 自动带 `Secure`。如果 TLS 在上游反向代理终止，请设置
`secure_cookie = true`，避免浏览器把登录 Cookie 发送到明文连接。

## 机器人参数

`[bot]` 控制内网机器人接口，接入方式见 [机器人接入](bot-integration.md)。

| 字段 | 默认值 | 说明 |
|---|---|---|
| `enabled` | `false` | 为 false 时不注册 `/bot-v1` |
| `rate_limit_per_minute` | 120 | 每分钟请求数；0 表示不限制 |

`[bot.api]` 是后端调用机器人 HTTP 接口的连接配置。机器人固定监听本机，只有端口需要配置：

| 字段 | 默认值 | 说明 |
|---|---|---|
| `port` | 8081 | 机器人 HTTP 接口端口 |

出站调用的接入方式见 [机器人消息推送](bot-message-api.md)。

## 插件参数

`[plugin]` 控制游戏服务器插件读取白名单与上报玩家事件的接口，接入方式见 [游戏插件接口](plugin-api.md)。

| 字段 | 默认值 | 说明 |
|---|---|---|
| `enabled` | `false` | 为 false 时不注册 `/plugin-v1` |
| `token` | 无 | Bearer Token；启用时必填且至少 32 个字符，建议用 `openssl rand -hex 32` 生成 |
| `rate_limit_per_minute` | 120 | 按来源地址限制的每分钟请求数；0 表示不限制 |

接口必须通过 HTTPS 访问，token 等同于密码，配置文件权限应为 `0600`。

## 白名单名称刷新

`[monitors.whitelist_names]` 控制后台按 UUID 向 Mojang 全量刷新白名单名称。UUID 是不变的身份，
名称只是会过期的快照：插件上报的玩家事件会即时更新名称，本监控负责兜底补齐插件漏报或后端停机
期间发生的改名。

| 字段 | 默认值 | 说明 |
|---|---|---|
| `enabled` | `true` | 是否启用定时刷新 |
| `interval_hours` | `6` | 全量刷新间隔（小时），最小 `1` |

启动后立即刷新一次，之后按间隔重复。刷新覆盖全部白名单行（含 `active = false` 的行），
只更新名称有变化的行；Mojang 查不到的 UUID 直接跳过，其余失败记录 warning，单个失败不会中断整轮刷新。

## 论坛参数

`[forum]` 控制论坛上传与正文限制：

| 字段 | 默认值 | 说明 |
|---|---|---|
| `upload_dir` | `""` | 留空时为 `$STATE_DIR/state/forum/uploads` |
| `max_upload_bytes` | 10 MiB | 正文图片上限 |
| `max_avatar_bytes` | 2 MiB | 头像上限 |
| `max_background_bytes` | 8 MiB | 主页背景上限 |
| `max_thread_html_bytes` | 128 KiB | 主题正文 HTML 上限 |
| `max_reply_html_bytes` | 64 KiB | 跟帖正文 HTML 上限 |
| `max_image_pixels` | 24000000 | 单张图片总像素上限 |
| `max_images_per_post` | 20 | 单篇图片数上限 |
| `max_mentions_per_post` | 20 | 单篇提及数上限 |
| `max_tags_per_post` | 20 | 单篇主题标签数上限，`0` 表示不限制 |
| `max_quote_refs_per_post` | 20 | 单篇正文楼层引用数上限，`0` 表示不限制 |
| `like_notification_cooldown_minutes` | 10 | 点赞通知抑制窗口（分钟），`0` 表示不抑制 |
| `user_quota_bytes` | 256 MiB | 每用户上传占用上限，`0` 表示不限制 |
| `storage_quota_bytes` | 1 GiB | 论坛上传文件总占用上限，`0` 表示不限制 |

`[forum.rate_limit]` 控制进程内限流，`enabled=false` 时全部关闭；其余字段均为“每分钟每用户”
（登录为每 IP+username，另有 `login_ip_per_minute` 限制单 IP 的总登录尝试）的请求数；
`edit_per_minute` 控制主题/跟帖编辑。
默认值见 `examples/config.toml`。

论坛写接口会校验 `Origin`：同源请求直接放行，跨源请求必须出现在 `[base.cors] allow_origins` 中；
该列表中的 `*` 不会被当作通配。JSON 写接口要求 `Content-Type: application/json`，请求体上限
按 `max_thread_html_bytes` 推导（至少 1 MiB）。

## 示例配置

`examples/config.toml` 与 `examples/store.toml` 由结构体 tag 生成：

```bash
make gen-config
```

`comment` tag 变成注释，`default` tag 变成默认值，`commented` 选项把必须自行填写的字段注释掉，例如凭证、密钥路径与资源 ID。

数据库配置与迁移见 [数据库变更与迁移](DB.md)。
