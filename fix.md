# 变更评审问题清单

| # | 问题 | 严重度 | 修法确定性 | 拟修复方法 | 拟确认事项 |
|---|---|---|---|---|---|
| 1 | `lab/whitelist/store.go:151` `Add` 在 `uuid == nil` 分支未先校验/裁剪名称就请求 Mojang，非法名返回 404 且测试触发外网请求 | Blocker | 确定 | 分支前统一 `NormalizeName(name)`，失败返回 `ErrInvalidName`；两个分支复用规范化结果 | — |
| 2 | `routes/whitelist_routes/whitelist_routes_test.go:137-142` 仍断言「同名 active、不同 UUID → 409」，新语义返回 200 | Blocker | 确定 | 期望改为 200，并断言两条同名列存在、UUID 不同 | — |
| 3 | `lab/playerevents/store.go:175,206` 重试旧批次会把白名单名称回滚为更旧的值 | Major | 确定 | `latest` 只由 `fresh` 事件构造；写名前在同一事务内比较该 UUID 的 `MAX(occurred_at)`，不大于候选时间才更新 | — |
| 4 | `migrations/mysql/20261207081049_add_player_events.up.sql:10` 索引以 `uuid` 开头，`playerevents/count_history.go:27,41` 的 `occurred_at` 范围查询全表扫描 | Major | 确定 | 不手改已存在的 `20261207081049`：模型加 `index:idx_player_events_occurred_at` tag 后用 atlas 基于实体与现有迁移 diff 生成新的 `*_player_events_occurred_at_index.up.sql` / `.down.sql`，再更新 `atlas.sum` | — |
| 5 | `lab/playerevents/store.go:151` `occurred_at` 只校验 `IsZero`，未来/过旧时间缺少边界 | Major | 不修复 | 按决策不加时间范围校验，`Record` 保持现状；时间正确性由受控插件保证 | — |
| 6 | `lab/whitelist/store.go:279` `name <> ?` 走 `utf8mb4_general_ci`，仅大小写变化的改名被静默丢弃且仍计为已更新 | Minor | 确定 | 改为 `BINARY name <> ?`；`RefreshNames` 改用 `RowsAffected` 计数 | — |
| 7 | `lab/monitors/server_status.go:70` 查询活跃实例出错时写入伪 0 点，与 `StoreError` 保留旧值矛盾 | Minor | 确定 | `dao.GetActiveInstanceIpNonEmpty` 把「无活跃行」「IP 未分配」「DB 错误」都塌缩成同一个 error，但无活跃行可辨：仅当 `errors.Is(err, gorm.ErrRecordNotFound)` 时 `Append(now, 0)`，其余错误不写点（保留历史断点） | — |
| 8 | `routes/sample_routes/handle_get_player_count_history.go:28` 先定 `from=now-3h` 再解析 `to`，只传早于 3 小时前的 `to` 会 400 | Minor | 确定 | 先解析 `to`，`from` 默认取 `to-3h` | — |
| 9 | `docs/config.md:126` 声称 Mojang 查不到的 UUID 会记 warning，实际 `RefreshNames` 前置过滤了 `ErrPlayerNotFound` | Minor | 确定 | 文案改为「直接跳过、不告警」，或去掉过滤并在回调记录（二选一，默认改文案） | — |
| 10 | `lab/playerevents/online_dates.go:165` 未闭合会话只计入 login 当天，跨午夜在线时今日从 `onlineDates`/`joinStreak` 丢失（相对采样实现是回退） | Minor | 确定 | 未闭合会话按「允许跨一天」收尾：`end = min(now, dateOf(login)+2 天 - 1ns)`，再 `addRange(login, end)`；跨两天以上兜底到 login 次日末尾。同步改 `TestOnlineDatesUnclosedSessionOnlyLoginDay`，补「同日内」「跨一天」「跨两天以上」三例 | — |
| 11 | `routes/user_routes/handle_refresh_whitelist_name.go:33-35` `WhitelistUUID == nil` 分支不可达，与 `mid.Whitelisted()` 重复 | Nit | 确定 | 删除该守卫，保留 `GetUser`（后面取 `user.ID`）与中间件 | — |
| 12 | `migrations/README.md` 未记录新增的 `manual/`（不嵌入、不自动执行） | Nit | 确定 | 目录树补 `manual/` 条目，并在「数据迁移（SQL）」加一句手工执行说明 | — |
| 13 | `migrations/manual/player_events_import_20261207.sql:20` 头部指向不存在的「回填后核对」章节 | Nit | 确定 | 改为 `docs/DB.md`「发布窗口手工步骤」第 6 步「导入后核对」 | — |
| 14 | `lab/whitelist/mojang.go` `ResolveName` 未校验响应 `profile.ID` 与请求 UUID 一致 | Nit | 确定 | 规范化后比较 `profile.ID`，不一致返回错误 | — |
| 15 | `lab/monitors/monitors.go:GetPlayerCountRealtimeHistory` 与 `PlayerCountHistory` 的 nil 判断重复 | Nit | 确定 | 删除调用处的 `serverMonitor == nil`，保留方法自身的 nil 安全 | — |

待修 14 条（#1–#4、#6–#15）；`#5` 按决策不修复。
